package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultStateRootRequiresCompletedLegacyMigration(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	xdg := filepath.Join(base, "state")
	legacy := filepath.Join(xdg, "tmux-a2a-postman")
	current := filepath.Join(xdg, "panepals")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := DefaultStateRoot(home, xdg); err == nil || !strings.Contains(err.Error(), "explicit offline PanePals migration") {
		t.Fatalf("legacy state was not blocked: %v", err)
	}
	if err := os.MkdirAll(current, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyHash, err := migrationDigest(legacy)
	if err != nil {
		t.Fatal(err)
	}
	currentHash, err := migrationDigest(current)
	if err != nil {
		t.Fatal(err)
	}
	record, err := json.Marshal(migrationManifest{Version: 1, Source: legacy, Destination: current, SourceSHA256: legacyHash, DestinationSHA256: currentHash, Completed: true})
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(current, "migration.json")
	if err := os.WriteFile(marker, record, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := DefaultStateRoot(home, xdg); err != nil || got != current {
		t.Fatalf("valid migration was not accepted: %q, %v", got, err)
	}
	if err := os.Chmod(marker, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DefaultStateRoot(home, xdg); err == nil {
		t.Fatal("public migration marker was accepted")
	}
}
