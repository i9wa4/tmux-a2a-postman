package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/i9wa4/tmux-panepals/internal/config"
	"github.com/i9wa4/tmux-panepals/internal/workspace"
)

func TestFailedNativeVerificationLeavesMigrationUnactivated(t *testing.T) {
	home := t.TempDir()
	xdg := filepath.Join(home, "state")
	legacy := filepath.Join(xdg, "tmux-a2a-postman")
	current := filepath.Join(xdg, "panepals")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(legacy, 0o700) })
	paths := workspace.MigrationPaths{
		LegacyState:  legacy,
		State:        current,
		LegacyConfig: filepath.Join(home, "config", "tmux-a2a-postman", "postman.md"),
		Config:       filepath.Join(home, "config", "panepals", "panepals.md"),
	}
	if err := workspace.MigrateLegacyOffline(paths); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", xdg)
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	source := config.Source{Path: paths.Config, Builtin: true}
	if _, err := openWorkspaceCommand(context.Background(), source); err == nil || !strings.Contains(err.Error(), "TMUX must contain") {
		t.Fatalf("expected native verification failure, got %v", err)
	}
	if _, _, _, err := statusContext("get-status", nil); err == nil || !strings.Contains(err.Error(), "TMUX") {
		t.Fatalf("expected status native context failure, got %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(current, "migration.json"))
	if err != nil {
		t.Fatal(err)
	}
	var marker struct {
		Activated bool `json:"activated"`
	}
	if err := json.Unmarshal(raw, &marker); err != nil || marker.Activated {
		t.Fatalf("failed verification activated migration: %+v, %v", marker, err)
	}
	if err := os.WriteFile(filepath.Join(current, "unexpected"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.DefaultStateRoot(home, xdg); err == nil || !strings.Contains(err.Error(), "destination changed before activation") {
		t.Fatalf("tampered migration passed after failed verification: %v", err)
	}
}
