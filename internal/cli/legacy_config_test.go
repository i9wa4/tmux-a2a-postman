package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultConfigRequiresLegacyMigration(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("PANEPALS_CONFIG", "")
	legacy := filepath.Join(base, "tmux-a2a-postman", "postman.md")
	current := filepath.Join(base, "panepals", "panepals.md")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := newWorkspaceFlags("pop").parse(nil); err == nil || !strings.Contains(err.Error(), "migrate it explicitly") {
		t.Fatalf("legacy config was not blocked: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(current), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(current, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := newWorkspaceFlags("pop").parse(nil); err != nil || got != current {
		t.Fatalf("new config was not selected: %q, %v", got, err)
	}
	if got, err := newWorkspaceFlags("pop").parse([]string{"--config", legacy}); err != nil || got != legacy {
		t.Fatalf("explicit config was not respected: %q, %v", got, err)
	}
}
