package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// childOutput runs one public CLI invocation and returns both streams.
// Mail commands report a refusal as JSON on stdout and execute reports it on
// stderr, so a refusal is read from both streams together.
func (f *publicApprovalFixture) childOutput(stdin string, args ...string) (stdout, stderr string, err error) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := f.child(ctx, f.worker, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, diagnostic bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diagnostic
	err = cmd.Run()
	return out.String(), out.String() + diagnostic.String(), err
}

func (f *publicApprovalFixture) sentCount(role string) int {
	f.t.Helper()
	entries, err := os.ReadDir(f.box(role, "sent"))
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return len(entries)
}

func TestSendRequiresBodyFileAndNeverReadsStandardInput(t *testing.T) {
	f := newPublicApprovalFixture(t)
	f.writeConfig(false)
	_, diagnostic, err := f.childOutput("a body on standard input\n", "send", "--config", f.config, "--to", "peer")
	if err == nil || !strings.Contains(diagnostic, "--body-file") {
		t.Fatalf("send without --body-file must be refused and name the flag: %v %s", err, diagnostic)
	}
	_, diagnostic, err = f.childOutput("", "send", "--config", f.config, "--body-file", f.bodyFile("x\n"))
	if err == nil || !strings.Contains(diagnostic, "--to") {
		t.Fatalf("send without --to must be refused: %v %s", err, diagnostic)
	}
	if n := f.sentCount("worker"); n != 0 {
		t.Fatalf("a refused send created %d sent copies", n)
	}
	// A body on standard input is ignored when --body-file is given.
	out, _, err := f.childOutput("ignored standard input\n", "send", "--config", f.config, "--to", "peer", "--body-file", f.bodyFile("from the file\n"))
	if err != nil || !strings.Contains(out, `"success":true`) {
		t.Fatalf("send failed: %v %s", err, out)
	}
	if sent := f.sent("worker", "from the file\n"); sent.Body != "from the file\n" {
		t.Fatal("the body must come from the file", sent)
	}
}

func TestBodyFileOutsideConfiguredPlacesIsRefusedAndNamesThem(t *testing.T) {
	f := newPublicApprovalFixture(t)
	allowed, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	config := "---\nbody_file_places:\n  - " + allowed + "\n---\n## `edges`\n```mermaid\ngraph LR\nworker --- peer\n```\n## `worker`\nWorker\n## `peer`\nPeer\n"
	if err := os.WriteFile(f.config, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := f.bodyFile("outside the configured place\n")
	_, diagnostic, err := f.childOutput("", "send", "--config", f.config, "--to", "peer", "--body-file", outside)
	if err == nil || !strings.Contains(diagnostic, "not in an allowed place") || !strings.Contains(diagnostic, "allowed places: "+allowed) {
		t.Fatalf("a file outside the configured places must be refused with the places named: %v %s", err, diagnostic)
	}
	inside := filepath.Join(allowed, "inside.md")
	if err := os.WriteFile(inside, []byte("inside the configured place\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, err := f.childOutput("", "send", "--config", f.config, "--to", "peer", "--body-file", inside)
	if err != nil || !strings.Contains(out, `"success":true`) {
		t.Fatalf("a file in the configured place must be sent: %v %s", err, out)
	}
	if _, err := os.Stat(inside); err != nil {
		t.Fatal("the command must not move or delete the body file", err)
	}
	for _, args := range [][]string{
		{"execute", "--config", f.config, "--reason", "why", "--body-file", outside},
		{"channel-report", "--config", f.config, "--to", "m-0123456789abcdef0123456789abcdef", "--state", "done", "--body-file", outside},
	} {
		_, diagnostic, err = f.childOutput("", args...)
		if err == nil || !strings.Contains(diagnostic, "allowed places: "+allowed) {
			t.Fatalf("%s must apply the same place rule: %v %s", args[0], err, diagnostic)
		}
	}
}

func TestOldHeredocCommandsStillWorkAndPrintOneNotice(t *testing.T) {
	f := newPublicApprovalFixture(t)
	f.writeConfig(false)
	out, diagnostic, err := f.childOutput("sent through the old command\n", "send-heredoc", "--config", f.config, "--to", "peer")
	if err != nil || !strings.Contains(out, `"success":true`) {
		t.Fatalf("send-heredoc must keep working: %v %s %s", err, out, diagnostic)
	}
	notice := "send-heredoc is replaced by `panepals send --to <target> --body-file <absolute path>`"
	if strings.Count(diagnostic, notice) != 1 || !strings.Contains(diagnostic, "panepals: "+notice+"; the old command is kept for one release\n") {
		t.Fatalf("exactly one notice naming the new form is expected: %q", diagnostic)
	}
	if sent := f.sent("worker", "sent through the old command\n"); sent.Body != "sent through the old command\n" {
		t.Fatal("old command changed the body", sent)
	}
	// The old command does not accept the new flag.
	_, _, err = f.childOutput("x\n", "send-heredoc", "--config", f.config, "--to", "peer", "--body-file", f.bodyFile("y\n"))
	if err == nil {
		t.Fatal("send-heredoc must not accept --body-file")
	}
	_, diagnostic, err = f.childOutput("printf old-form", "execute-heredoc", "--config", f.config, "--reason", "old form still runs")
	if err == nil && !strings.Contains(diagnostic, "execute-heredoc is replaced by `panepals execute --reason '<why>' --body-file <absolute path>`") {
		t.Fatalf("execute-heredoc must print its notice: %q", diagnostic)
	}
	if err != nil && !strings.Contains(diagnostic, "execute-heredoc is replaced by") {
		t.Fatalf("execute-heredoc must print its notice even on failure: %q", diagnostic)
	}
}

func TestMissingConfiguredPlaceIsReportedAndEmptyListNamesTheKey(t *testing.T) {
	f := newPublicApprovalFixture(t)
	allowed, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(allowed, "no-such-place")
	frontmatter := func(places ...string) string {
		text := "---\nbody_file_places:\n"
		for _, place := range places {
			text += "  - " + place + "\n"
		}
		return text + "---\n## `edges`\n```mermaid\ngraph LR\nworker --- peer\n```\n## `worker`\nWorker\n## `peer`\nPeer\n"
	}
	body := filepath.Join(allowed, "inside.md")
	if err := os.WriteFile(body, []byte("inside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.config, []byte(frontmatter(missing, allowed)), 0o600); err != nil {
		t.Fatal(err)
	}
	out, combined, err := f.childOutput("", "send", "--config", f.config, "--to", "peer", "--body-file", body)
	if err != nil || !strings.Contains(out, `"success":true`) || strings.Count(combined, "body_file_places entry "+missing+" does not exist or is not a directory and is ignored") != 1 {
		t.Fatalf("the missing place must be named once and the send must still work: %v %q", err, combined)
	}
	if err := os.WriteFile(f.config, []byte(frontmatter(missing)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, combined, err = f.childOutput("", "send", "--config", f.config, "--to", "peer", "--body-file", body)
	if err == nil || !strings.Contains(combined, "fix the body_file_places key") {
		t.Fatalf("with no place left the refusal must name the key: %v %q", err, combined)
	}
}
