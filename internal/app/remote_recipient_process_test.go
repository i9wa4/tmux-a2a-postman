package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/i9wa4/tmux-panepals/internal/workspace"
)

// A new message to `remote` needs the Issue claim that github-sync writes; with
// it, the exact body is published to the channel outbox and nothing waits.
func TestRemoteNewMessageNeedsAClaimThenPublishesTheBody(t *testing.T) {
	f := newPublicApprovalFixture(t)
	childRoot := filepath.Join(f.home, "work", "child")
	if err := os.MkdirAll(childRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	child := f.tmux("new-session", "-d", "-s", "child", "-c", childRoot, "-P", "-F", "#{pane_id}", "exec sleep 120")
	f.tmux("select-pane", "-t", child, "-T", "messenger")
	root := filepath.Join(f.home, "child-external")
	configPath := filepath.Join(f.home, "child-external.md")
	content := "---\ninterface_node: messenger\nexternal_mailbox_root: " + root + "\nexternal_workspace: ~/work/child\nexternal_session: child\n---\n## `edges`\n```mermaid\ngraph LR\nmessenger --- helper\n```\n## `messenger`\nMessenger\n## `helper`\nHelper\n"
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if result, err := f.run(child, "", "channel-sync", "--config", configPath); err != nil || !result.Success {
		t.Fatal("provision the binding", result, err)
	}
	outbox := func() []string {
		entries, err := os.ReadDir(filepath.Join(root, "outbox"))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		return names
	}
	// No Issue is bound yet: fail at once, publish nothing.
	result, err := f.run(child, "hello remote", "send-heredoc", "--config", configPath, "--to", "remote")
	if err == nil || result.Success || !strings.Contains(result.Reason, "no Issue is bound yet; run github-sync ISSUE_URL first") {
		t.Fatal("unbound send was not refused", result, err)
	}
	if names := outbox(); len(names) != 0 {
		t.Fatalf("unbound send published %v", names)
	}
	// github-sync's claim file for this binding makes the recipient usable.
	binding := workspace.ExternalBinding{Root: root, Workspace: "~/work/child", Session: "child", Node: "messenger"}
	claimDir := filepath.Join(f.stateHome, "panepals", "github-sync", "bindings")
	if err := os.MkdirAll(claimDir, 0o700); err != nil {
		t.Fatal(err)
	}
	claim := `{"version": 1, "issue_url": "https://github.com/o/r/issues/7"}` + "\n"
	if err := os.WriteFile(filepath.Join(claimDir, binding.Key()+".json"), []byte(claim), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err = f.run(child, "hello remote", "send-heredoc", "--config", configPath, "--to", "remote")
	if err != nil || !result.Success {
		t.Fatal("claimed send failed", result, err)
	}
	names := outbox()
	if len(names) != 1 {
		t.Fatalf("outbox %v", names)
	}
	if text, err := os.ReadFile(filepath.Join(root, "outbox", names[0])); err != nil || string(text) != "hello remote" {
		t.Fatalf("outbox text %q %v", text, err)
	}
}
