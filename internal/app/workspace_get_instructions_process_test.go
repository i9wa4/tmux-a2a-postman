package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestGetInstructionsSinglePaneReadOnlyAndIdentity(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux unavailable")
	}
	dir, err := os.MkdirTemp("/tmp", "panepals-own-role-")
	if err != nil {
		t.Fatal(err)
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	home, state := filepath.Join(dir, "home"), filepath.Join(dir, "state")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "panepals.md")
	content := "## `edges`\n```mermaid\ngraph LR\nworker --- peer\n```\n## `common_template`\nCOMMON_SCOPE\n## `worker`\n### `role`\nWorker.\n### Contract\nOWN_SCOPE\n## `peer`\n### `role`\nPeer summary.\n### Contract\nPEER_SECRET\n"
	if err := os.WriteFile(config, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "s")
	tmux := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "tmux", append([]string{"-S", socket}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("owned tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	pane := tmux("-f", "/dev/null", "new-session", "-d", "-s", "solo", "-c", home, "-P", "-F", "#{pane_id}", "exec sleep 120")
	t.Cleanup(func() { _ = exec.Command("tmux", "-S", socket, "kill-server").Run() })
	tmux("select-pane", "-t", pane, "-T", "worker")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, string, error) {
		t.Helper()
		raw, _ := json.Marshal(args)
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, self, "-test.run=^TestIssue937PublicCLIChild$")
		cmd.Dir = home
		cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "XDG_STATE_HOME="+state, "PANEPALS_CONFIG=", "TMUX="+socket+",0,0", "TMUX_PANE="+pane, "POSTMAN_TEST_PUBLIC_ARGS="+string(raw))
		var out, diagnostic bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diagnostic
		err := cmd.Run()
		if ctx.Err() != nil {
			t.Fatalf("CLI timed out: %v", args)
		}
		return out.String(), diagnostic.String(), err
	}
	before := statusTree(t, home)
	got, diagnostic, err := run("get-instructions", "--config", config)
	if err != nil || diagnostic != "" {
		t.Fatalf("single pane failed: %s %s %v", got, diagnostic, err)
	}
	for _, want := range []string{"Configuration: `" + config + "`", "Session: `solo`", "Role: `worker`", "COMMON_SCOPE", "OWN_SCOPE", "Peer summary.", "not verified live peers"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q: %s", want, got)
		}
	}
	for _, forbidden := range []string{"PEER_SECRET", "# Message", "Message ID:", "Reply required:", "## Sender Message", " --to "} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("leaked %q: %s", forbidden, got)
		}
	}
	if !reflect.DeepEqual(before, statusTree(t, home)) {
		t.Fatal("role read changed home/config files")
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("role read created workspace state", err)
	}
	// The built-in team names its own roles, so title the pane with one of them.
	tmux("select-pane", "-t", pane, "-T", "builder")
	builtin, diagnostic, err := run("get-instructions")
	tmux("select-pane", "-t", pane, "-T", "worker")
	if err != nil || diagnostic != "" || !strings.Contains(builtin, "Configuration: builtin default `panepals.md`") || !strings.Contains(builtin, "Role: `builder`") {
		t.Fatalf("builtin role read failed: %s %s %v", builtin, diagnostic, err)
	}
	if !reflect.DeepEqual(before, statusTree(t, home)) {
		t.Fatal("builtin role read changed home/config files")
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("builtin role read created workspace state", err)
	}
	// The absent peer must not be treated as a verified live contact.
	if strings.Contains(got, "live peer: peer") {
		t.Fatal(got)
	}
	tmux("select-pane", "-t", pane, "-T", "unconfigured")
	if out, _, err := run("get-instructions", "--config", config); err == nil || out != "" {
		t.Fatal("wrong pane accepted", out, err)
	}
	tmux("select-pane", "-t", pane, "-T", "worker")
	duplicate := tmux("split-window", "-d", "-t", pane, "-c", home, "-P", "-F", "#{pane_id}", "exec sleep 120")
	tmux("select-pane", "-t", duplicate, "-T", "worker")
	if out, _, err := run("get-instructions", "--config", config); err == nil || out != "" {
		t.Fatal("ambiguous role accepted", out, err)
	}
	tmux("kill-pane", "-t", duplicate)
	if out, _, err := run("get-instructions", "--config", filepath.Join(dir, "missing.md")); err == nil || out != "" {
		t.Fatal("missing explicit config accepted", out, err)
	}
	if err := os.WriteFile(config, []byte("not valid panepals configuration"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, _, err := run("get-instructions", "--config", config); err == nil || out != "" {
		t.Fatal("invalid config accepted", out, err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("failed role read created workspace state", err)
	}
}

// An invalid or foreign pane identity is refused with no output and no state.
func TestGetInstructionsRefusesInvalidOrForeignPaneIdentity(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux unavailable")
	}
	dir, err := os.MkdirTemp("/tmp", "panepals-own-role-")
	if err != nil {
		t.Fatal(err)
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	home, state := filepath.Join(dir, "home"), filepath.Join(dir, "state")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "panepals.md")
	content := "## `edges`\n```mermaid\ngraph LR\nworker --- peer\n```\n## `worker`\n### `role`\nWorker.\n### Contract\nOWN_SCOPE\n## `peer`\n### `role`\nPeer summary.\n### Contract\nPEER_SECRET\n"
	if err := os.WriteFile(config, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	newServer := func(name string) (socket, pane string) {
		socket = filepath.Join(dir, name)
		run := func(args ...string) string {
			t.Helper()
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, "tmux", append([]string{"-S", socket}, args...)...).CombinedOutput()
			if err != nil {
				t.Fatalf("owned tmux %v: %v: %s", args, err, out)
			}
			return strings.TrimSpace(string(out))
		}
		pane = run("-f", "/dev/null", "new-session", "-d", "-s", "solo", "-c", home, "-P", "-F", "#{pane_id}", "exec sleep 120")
		t.Cleanup(func() { _ = exec.Command("tmux", "-S", socket, "kill-server").Run() })
		run("select-pane", "-t", pane, "-T", "worker")
		return socket, pane
	}
	socket, pane := newServer("s")
	foreignSocket, _ := newServer("f")
	// Give the foreign server two more panes so it owns a pane id (%2) that does
	// not exist on the caller's server.
	for i := 0; i < 2; i++ {
		if out, err := exec.Command("tmux", "-S", foreignSocket, "split-window", "-d", "-t", "solo", "-c", home, "exec sleep 120").CombinedOutput(); err != nil {
			t.Fatalf("foreign split: %v: %s", err, out)
		}
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run := func(paneEnv string) (string, error) {
		t.Helper()
		raw, _ := json.Marshal([]string{"get-instructions", "--config", config})
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, self, "-test.run=^TestIssue937PublicCLIChild$")
		cmd.Dir = home
		env := append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "XDG_STATE_HOME="+state, "PANEPALS_CONFIG=", "TMUX="+socket+",0,0", "POSTMAN_TEST_PUBLIC_ARGS="+string(raw))
		if paneEnv != "-unset-" {
			env = append(env, "TMUX_PANE="+paneEnv)
		}
		cmd.Env = env
		var out bytes.Buffer
		cmd.Stdout = &out
		err := cmd.Run()
		if ctx.Err() != nil {
			t.Fatalf("CLI timed out for TMUX_PANE=%q", paneEnv)
		}
		return out.String(), err
	}
	// Baseline: the real pane works, so each refusal below is about the identity.
	if out, err := run(pane); err != nil || !strings.Contains(out, "Role: `worker`") {
		t.Fatalf("baseline failed: %s %v", out, err)
	}
	before := statusTree(t, home)
	for _, tc := range []struct{ name, pane string }{
		{"unset", "-unset-"},
		{"empty", ""},
		{"not a native id", "worker"},
		{"missing percent", "0"},
		{"nonexistent", "%999"},
		{"foreign server pane", "%2"},
	} {
		if out, err := run(tc.pane); err == nil || out != "" {
			t.Fatalf("%s: TMUX_PANE=%q accepted or printed output: %q %v", tc.name, tc.pane, out, err)
		}
	}
	if !reflect.DeepEqual(before, statusTree(t, home)) {
		t.Fatal("refused identity changed home/config files")
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("refused identity created workspace state", err)
	}
}
