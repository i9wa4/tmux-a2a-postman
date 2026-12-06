package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/i9wa4/tmux-a2a-postman/internal/workspace"
)

func operatorLine(t *testing.T, f *publicApprovalFixture) (string, string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	command := f.child(ctx, "", "get-status-oneline", "--config", f.config)
	var out, diagnostic bytes.Buffer
	command.Stdout, command.Stderr = &out, &diagnostic
	err := command.Run()
	return out.String(), diagnostic.String(), err
}

func statusTree(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		key, _ := filepath.Rel(root, path)
		value := fmt.Sprintf("%s/%d/%d", info.Mode(), info.Size(), info.ModTime().UnixNano())
		if !entry.IsDir() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += fmt.Sprintf("/%x", sha256.Sum256(raw))
		}
		result[key] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestStatusOnelineColdPaneCandidatesDoNotInitializeState(t *testing.T) {
	f := newPublicApprovalFixture(t)
	raw, err := os.ReadFile(f.config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.config, append([]byte("---\nskill_path: /nonexistent/status-must-not-open-catalogs\n---\n"), raw...), 0o600); err != nil {
		t.Fatal(err)
	}
	line, diagnostic, err := operatorLine(t, f)
	if err == nil || line != "?\n" || diagnostic != "" {
		t.Fatal(line, diagnostic, err)
	}
	if _, err := os.Stat(f.stateHome); !os.IsNotExist(err) {
		t.Fatal("operator initialized application state", err)
	}
}

func TestStatusOnelineReadsAllSessionsAndWindowsWithoutMutatingMail(t *testing.T) {
	f := newPublicApprovalFixture(t)
	childRoot := filepath.Join(f.home, "child")
	if err := os.Mkdir(childRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	child := f.tmux("new-session", "-d", "-s", "child", "-c", childRoot, "-P", "-F", "#{pane_id}", "exec sleep 120")
	f.tmux("select-pane", "-t", child, "-T", "worker")
	other := f.tmux("new-window", "-d", "-t", "work:", "-c", filepath.Join(f.home, "work"), "-P", "-F", "#{pane_id}", "exec sleep 120")
	f.tmux("select-pane", "-t", other, "-T", "other")
	configuration := "## `edges`\n```mermaid\ngraph LR\nworker --- peer\nworker --- other\n```\n"
	if err := os.WriteFile(f.config, []byte(configuration), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := f.run(f.peer, "unread request\n", "send-heredoc", "--config", f.config, "--to", "worker"); err != nil || !output.Success {
		t.Fatal(output, err)
	}
	for _, pane := range []string{other, child} {
		if output, err := f.run(pane, "", "pop", "--config", f.config); err != nil || !output.Success {
			t.Fatal(output, err)
		}
	}
	before := statusTree(t, f.stateRoot())
	for range 2 {
		line, diagnostic, err := operatorLine(t, f)
		if err != nil || line != "[0]⬛🖤:⚫ [1]⚫\n" {
			t.Fatal(line, diagnostic, err)
		}
	}
	if after := statusTree(t, f.stateRoot()); !reflect.DeepEqual(before, after) {
		t.Fatal("status refresh changed saved mail, ownership or capture state")
	}
	if err := os.WriteFile(filepath.Join(f.box("worker", "inbox"), "invalid-entry"), []byte("private malformed fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	refreshPublicStatus(t, f)
	line, diagnostic, err := operatorLine(t, f)
	if err != nil || line != "[0]?🖤:⚫ [1]⚫ [partial]\n" || diagnostic != "" {
		t.Fatal("partial read corrupted another node/session", line, diagnostic, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	detail, err := f.child(ctx, "", "get-status", "--config", f.config).CombinedOutput()
	if err != nil || !bytes.Contains(detail, []byte("unexpected mailbox entry")) {
		t.Fatal("saved status lost the detailed reason", string(detail), err)
	}
}

func TestStatusOnelineExactOutputMatrix(t *testing.T) {
	f := newPublicApprovalFixture(t)
	for _, pane := range []string{f.worker, f.peer} {
		if output, err := f.run(pane, "", "pop", "--config", f.config); err != nil || !output.Success {
			t.Fatal(output, err)
		}
	}
	refreshPublicStatus(t, f)
	paths, err := filepath.Glob(filepath.Join(f.stateRoot(), "%status", "*", "status.json"))
	if err != nil || len(paths) != 1 {
		t.Fatal("expected one saved status", paths, err)
	}
	path := paths[0]
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var baseline workspace.ServerStatus
	if err := json.Unmarshal(raw, &baseline); err != nil {
		t.Fatal(err)
	}
	panes := baseline.Sessions[0].Windows[0].Panes
	if len(panes) != 2 || panes[0].Status == nil || panes[1].Status == nil {
		t.Fatal("expected two attributed fixture panes")
	}
	now := time.Now().UTC()
	fresh := now.Format(time.RFC3339Nano)
	zero := 0
	for i := range panes {
		status := panes[i].Status
		status.UnreadCount, status.InboundCount, status.OutboundCount = &zero, &zero, &zero
		status.LastCaptureAt, status.LastScreenChangeAt = &fresh, &fresh
		status.Reason = ""
	}
	baseline.Sessions[0].Windows[0].Panes = panes
	baseline.Coverage = workspace.StatusCoverage{Enumerated: 2, Captured: 2, Complete: true}
	write := func(snapshot workspace.ServerStatus) {
		t.Helper()
		encoded, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(encoded, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	combined := func() (string, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		out, err := f.child(ctx, "", "get-status-oneline", "--config", f.config).CombinedOutput()
		return string(out), err
	}
	check := func(label, expected string, wantError bool) {
		t.Helper()
		line, diagnostic, err := operatorLine(t, f)
		if line != expected || diagnostic != "" || (err != nil) != wantError {
			t.Fatalf("%s stdout=%q stderr=%q err=%v", label, line, diagnostic, err)
		}
		out, combinedErr := combined()
		if out != expected || (combinedErr != nil) != wantError {
			t.Fatalf("%s combined=%q err=%v", label, out, combinedErr)
		}
	}
	write(baseline)
	check("normal", "[0]🟢🟢\n", false)

	unattributed := baseline
	unattributed.Sessions = append([]workspace.StatusSession(nil), baseline.Sessions...)
	unattributed.Sessions[0].Windows = append([]workspace.StatusWindow(nil), baseline.Sessions[0].Windows...)
	unattributed.Sessions[0].Windows[0].Panes = append([]workspace.StatusPane(nil), panes...)
	unattributed.Sessions[0].Windows[0].Panes[1].Status = nil
	unattributed.Sessions[0].Windows[0].Panes[1].Workspace = ""
	unattributed.Sessions[0].Windows[0].Panes[1].Reason = "workspace attribution: outside canonical home"
	write(unattributed)
	check("healthy row plus unattributed pane", "[0]🟢 [partial]\n", false)

	attributionUnavailable := baseline
	attributionUnavailable.Sessions = append([]workspace.StatusSession(nil), baseline.Sessions...)
	attributionUnavailable.Sessions[0].Windows = append([]workspace.StatusWindow(nil), baseline.Sessions[0].Windows...)
	attributionUnavailable.Sessions[0].Windows[0].Panes = append([]workspace.StatusPane(nil), panes...)
	attributionUnavailable.Sessions[0].Windows[0].Panes[1].Status = nil
	attributionUnavailable.Sessions[0].Windows[0].Panes[1].Reason = "configuration attribution unavailable"
	if attributionUnavailable.Sessions[0].Windows[0].Panes[1].Workspace == "" {
		t.Fatal("expected a saved workspace for attribution regression")
	}
	write(attributionUnavailable)
	check("saved workspace with pane reason and no status", "[0]🟢 [partial]\n", false)

	stale := baseline
	stale.Sessions = append([]workspace.StatusSession(nil), baseline.Sessions...)
	stale.Sessions[0].Windows = append([]workspace.StatusWindow(nil), baseline.Sessions[0].Windows...)
	stale.Sessions[0].Windows[0].Panes = append([]workspace.StatusPane(nil), panes...)
	old := now.Add(-3 * time.Minute).Format(time.RFC3339Nano)
	first := *panes[0].Status
	first.LastCaptureAt, first.LastScreenChangeAt = &old, &old
	stale.Sessions[0].Windows[0].Panes[0].Status = &first
	write(stale)
	check("stale", "[0]⚫🟢\n", false)

	unknown := stale
	unknown.Sessions = append([]workspace.StatusSession(nil), stale.Sessions...)
	unknown.Sessions[0].Windows = append([]workspace.StatusWindow(nil), stale.Sessions[0].Windows...)
	unknown.Sessions[0].Windows[0].Panes = append([]workspace.StatusPane(nil), panes...)
	first = *panes[0].Status
	first.UnreadCount = nil
	unknown.Sessions[0].Windows[0].Panes[0].Status = &first
	write(unknown)
	check("unknown count", "[0]?🟢\n", false)

	partial := unknown
	partial.Sessions = append([]workspace.StatusSession(nil), unknown.Sessions...)
	partial.Sessions[0].Windows = append([]workspace.StatusWindow(nil), unknown.Sessions[0].Windows...)
	partial.Sessions[0].Windows[0].Panes = append([]workspace.StatusPane(nil), panes...)
	partial.Sessions[0].Windows[0].Panes[1].Status = nil
	partial.Sessions[0].Windows[0].Panes[1].Reason = "capture unavailable"
	partial.Coverage = workspace.StatusCoverage{Enumerated: 2, Captured: 1, Unavailable: 1, Complete: false, Reason: "capture unavailable"}
	write(partial)
	check("healthy row plus unavailable pane", "[0]🟢 [partial]\n", false)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	detail, detailErr := f.child(ctx, "", "get-status", "--config", f.config).CombinedOutput()
	cancel()
	if detailErr != nil || !bytes.Contains(detail, []byte(`"complete":false`)) || !bytes.Contains(detail, []byte("capture unavailable")) {
		t.Fatalf("detailed getter changed: %v %s", detailErr, detail)
	}

	// A saved node reason alone marks the line partial, even with complete
	// coverage and no pane reason (the Status.Reason rule).
	nodeReason := baseline
	nodeReason.Sessions = append([]workspace.StatusSession(nil), baseline.Sessions...)
	nodeReason.Sessions[0].Windows = append([]workspace.StatusWindow(nil), baseline.Sessions[0].Windows...)
	nodeReason.Sessions[0].Windows[0].Panes = append([]workspace.StatusPane(nil), panes...)
	reasoned := *panes[0].Status
	reasoned.Reason = "native process identity changed"
	nodeReason.Sessions[0].Windows[0].Panes[0].Status = &reasoned
	write(nodeReason)
	check("node reason only", "[0]🟢🟢 [partial]\n", false)

	// A saved snapshot with no sessions is unavailable: `?` only, nonzero, silent.
	empty := baseline
	empty.Sessions = nil
	write(empty)
	check("no sessions", "?\n", true)

	if err := os.WriteFile(path, []byte("{\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check("corrupt", "?\n", true)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check("missing", "?\n", true)
}

func TestStatusOnelineRenamedOrReplacedPaneCannotKeepHealthyCounts(t *testing.T) {
	f := newPublicApprovalFixture(t)
	if output, err := f.run(f.peer, "", "pop", "--config", f.config); err != nil || !output.Success {
		t.Fatal(output, err)
	}
	if output, err := f.run(f.worker, "", "pop", "--config", f.config); err != nil || !output.Success {
		t.Fatal(output, err)
	}
	f.tmux("select-pane", "-t", f.worker, "-T", "editor")
	refreshPublicStatus(t, f)
	line, diagnostic, err := operatorLine(t, f)
	if err != nil || line != "[0]?⚫ [partial]\n" || diagnostic != "" {
		t.Fatal(line, diagnostic, err)
	}
	f.tmux("select-pane", "-t", f.worker, "-T", "worker")
	f.tmux("respawn-pane", "-k", "-t", f.worker, "exec sleep 120")
	refreshPublicStatus(t, f)
	line, diagnostic, err = operatorLine(t, f)
	if err != nil || line != "[0]?⚫ [partial]\n" {
		t.Fatal("pane replacement reused an old role identity", line, diagnostic, err)
	}
	if output, err := f.run(f.worker, "", "pop", "--config", f.config); err != nil || !output.Success {
		t.Fatal(output, err)
	}
	line, diagnostic, err = operatorLine(t, f)
	if err != nil || line != "[0]⚫⚫\n" {
		t.Fatal("verified replacement did not retain known mailbox facts with unknown activity", line, diagnostic, err)
	}
}

func TestStatusOnelineActualTmuxStatusJobAndEmojiPresentation(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	f := newPublicApprovalFixture(t)
	wrong := newPublicApprovalFixture(t)
	rebuilt := newRebuiltCLIFixture(t)
	if output, err := f.run(f.peer, "unread request\n", "send-heredoc", "--config", f.config, "--to", "worker"); err != nil || !output.Success {
		t.Fatal(output, err)
	}
	before := statusTree(t, f.stateRoot())
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, python, "scripts/validation/status-oneline-smoke.py",
		"--postman", rebuilt.bin, "--socket", f.socket, "--wrong-socket", wrong.socket,
		"--config", f.config, "--home", f.home, "--state", f.stateHome,
		"--output", filepath.Join(rebuilt.dir, "tmux-status-terminal.log"))
	command.Dir = repositorySource(t)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("real status job: %v\n%s", err, out)
	}
	if after := statusTree(t, f.stateRoot()); !reflect.DeepEqual(before, after) {
		t.Fatal("actual status job mutated mail/capture/binding files")
	}
}

func TestStatusOnelineUnconfiguredSessionsStayVisibleAndConfigIsNotRead(t *testing.T) {
	f := newPublicApprovalFixture(t)
	for _, pane := range []string{f.worker, f.peer} {
		f.tmux("select-pane", "-t", pane, "-T", "unrelated")
	}
	refreshPublicStatus(t, f)
	line, diagnostic, err := operatorLine(t, f)
	if err != nil || line != "[0] [partial]\n" || diagnostic != "" {
		t.Fatal(line, diagnostic, err)
	}
	if err := os.Remove(f.config); err != nil {
		t.Fatal(err)
	}
	line, diagnostic, err = operatorLine(t, f)
	if err != nil || line != "[0] [partial]\n" || diagnostic != "" {
		t.Fatal(line, diagnostic, err)
	}
}

// Only an unavailable cache is silent. A bad flag or malformed TMUX is a caller
// error: the visible line stays `?`, but the error is reported on stderr.
func TestStatusOnelineUsageAndEnvironmentErrorsAreNotSilent(t *testing.T) {
	f := newPublicApprovalFixture(t)
	run := func(label string, mutate func(*exec.Cmd), args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		command := f.child(ctx, "", append([]string{"get-status-oneline"}, args...)...)
		if mutate != nil {
			mutate(command)
		}
		var out, diagnostic bytes.Buffer
		command.Stdout, command.Stderr = &out, &diagnostic
		err := command.Run()
		if err == nil || out.String() != "?\n" || diagnostic.Len() == 0 {
			t.Fatalf("%s stdout=%q stderr=%q err=%v", label, out.String(), diagnostic.String(), err)
		}
	}
	run("bad flag", nil, "--no-such-flag")
	run("positional argument", nil, "extra")
	run("malformed TMUX", func(command *exec.Cmd) {
		command.Env = append(command.Env, "TMUX=not-a-socket")
	}, "--config", f.config)
}
