package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/i9wa4/tmux-panepals/internal/githubsync"
	"github.com/i9wa4/tmux-panepals/internal/workspace"
)

func TestGithubSyncStatePathIsPerIssueUnderTheStateHome(t *testing.T) {
	issue, err := githubsync.ParseIssueURL("https://github.com/o/r/issues/12")
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	got, err := githubSyncState(issue)
	if want := filepath.Join(state, "panepals", "github-sync", "o", "r", "12.json"); err != nil || got != want {
		t.Fatalf("got %q want %q (%v)", got, want, err)
	}
	t.Setenv("XDG_STATE_HOME", "relative/state")
	t.Setenv("HOME", state)
	got, err = githubSyncState(issue)
	if want := filepath.Join(state, ".local", "state", "panepals", "github-sync", "o", "r", "12.json"); err != nil || got != want {
		t.Fatalf("fallback got %q want %q (%v)", got, want, err)
	}
}

func TestGithubSyncRejectsBadArgumentsBeforeTouchingAnything(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"https://github.com/o/r/issues/1", "extra"},
		{"https://github.com/o/r/pull/1"},
		{"http://github.com/o/r/issues/1"},
		{"https://github.com/o/r/issues/1#issuecomment-2"},
		{"--unknown", "https://github.com/o/r/issues/1"},
	} {
		if err := RunWorkspaceGithubSync(args); err == nil {
			t.Errorf("args %q accepted", args)
		}
	}
	if err := RunWorkspaceGithubSync([]string{"https://github.com/o/r/pull/1"}); err == nil || !strings.Contains(err.Error(), "ISSUE_URL") {
		t.Errorf("unhelpful error: %v", err)
	}
}

func TestGithubSyncBindingClaimPathIsNamedByTheBindingKey(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	b := workspace.ExternalBinding{Root: "/srv/channel", Workspace: "~/repo", Session: "team", Node: "worker"}
	got, err := githubSyncBinding(b)
	if want := filepath.Join(state, "panepals", "github-sync", "bindings", b.Key()+".json"); err != nil || got != want {
		t.Fatalf("got %q want %q (%v)", got, want, err)
	}
	other := b
	other.Session = "other"
	if again, _ := githubSyncBinding(other); again == got {
		t.Fatal("different bindings share a claim file")
	}
}
