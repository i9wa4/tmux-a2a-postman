package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func TestWorkspaceCommandsConfirmTheirOwnPaneBeforeActing(t *testing.T) {
	f := newPublicApprovalFixture(t)
	cfg := []string{"send-heredoc", "--config", f.config, "--to", "peer"}

	// Started by the test process, outside the pane's process tree.
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	outside := f.child(ctx, f.worker, cfg...)
	outside.Env = append(outside.Env, "PANEPALS_CALLER_PANE_CHECK=enforce")
	outside.Stdin = strings.NewReader("outside body")
	var out, diagnostic bytes.Buffer
	outside.Stdout, outside.Stderr = &out, &diagnostic
	if err := outside.Run(); err == nil {
		t.Fatal("command outside its pane acted", out.String())
	}
	if !strings.Contains(out.String()+diagnostic.String(), "must run in its own tmux pane") {
		t.Fatal("missing clear refusal", out.String(), diagnostic.String())
	}
	if _, err := os.Stat(f.stateRoot()); !os.IsNotExist(err) {
		t.Fatal("refused command initialized state", err)
	}

	// The default mode records the result and continues.
	warned, err := f.run(f.worker, "default mode body", cfg...)
	if err != nil || !warned.Success {
		t.Fatal(warned, err)
	}

	// Started inside the pane through nested process wrappers.
	probe := f.child(ctx, f.worker, cfg...)
	extra := probe.Env[len(os.Environ()):]
	var words []string
	for _, entry := range extra {
		words = append(words, shellQuote(entry))
	}
	words = append(words, "PANEPALS_CALLER_PANE_CHECK=enforce", shellQuote(f.self), shellQuote("-test.run=^TestIssue937PublicCLIChild$"))
	result := filepath.Join(f.home, "inside.json")
	status := filepath.Join(f.home, "inside.rc")
	script := "printf 'inside body' | env " + strings.Join(words, " ") + " > " + shellQuote(result) + " 2> " + shellQuote(result+".err") + "; echo $? > " + shellQuote(status) + "; sleep 60"
	f.tmux("respawn-pane", "-k", "-t", f.worker, "sh", "-c", script)
	f.tmux("select-pane", "-t", f.worker, "-T", "worker")
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(status); err == nil {
			break
		}
		if time.Now().After(deadline) {
			raw, _ := os.ReadFile(result)
			t.Fatal("command in pane did not finish", string(raw))
		}
		time.Sleep(50 * time.Millisecond)
	}
	code, err := os.ReadFile(status)
	raw, readErr := os.ReadFile(result)
	if err != nil || readErr != nil || strings.TrimSpace(string(code)) != "0" {
		t.Fatal("command in its pane was refused", string(code), string(raw))
	}
	var sent protocolOutput
	if json.Unmarshal(raw, &sent) != nil || !sent.Success {
		t.Fatal("command in its pane did not act", string(raw))
	}
}
