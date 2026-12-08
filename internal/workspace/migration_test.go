package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/i9wa4/tmux-panepals/internal/config"
)

func writeMigrationFixture(t *testing.T, path string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	switch item := value.(type) {
	case []byte:
		raw = item
	default:
		var err error
		raw, err = json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMigratedConfigChangesOnlyRoleSyntax(t *testing.T) {
	legacy := "---\ninterface_node: orchestrator\npresets:\n  dev:\n    columns:\n      - panes:\n          - role: worker\n            command: echo worker tmux-a2a-postman\nskill_path: /tmp/tmux-a2a-postman/postman.md\n---\n" +
		"## 1. `edges`\n```mermaid\ngraph LR\norchestrator --- worker\nclass worker interface_node\n```\n" +
		"## 2. `worker`\nWorker must read postman.md and use tmux-a2a-postman. Ask guardian for review.\n"
	want := "---\ninterface_node: coordinator\npresets:\n  dev:\n    columns:\n      - panes:\n          - role: builder\n            command: echo worker tmux-a2a-postman\nskill_path: /tmp/tmux-a2a-postman/postman.md\n---\n" +
		"## 1. `edges`\n```mermaid\ngraph LR\ncoordinator --- builder\nclass builder interface_node\n```\n" +
		"## 2. `builder`\nWorker must read postman.md and use tmux-a2a-postman. Ask guardian for review.\n"
	if got := migratedConfig(legacy); got != want {
		t.Fatalf("config migration changed prose or missed topology:\n%s", got)
	}
}

func TestMigratedArchivePreservesSenderBodyAndRecipientContext(t *testing.T) {
	p, _, _ := legacyMigrationFixture(t)
	contextText := "Recipient worker: read postman.md; reply with tmux-a2a-postman.\n"
	msg := Message{
		ID: "m-20261120T140002.000000000Z-Ab12Cd", From: "orchestrator", To: "worker", NeedsReply: true, InputRequestID: "ireq_2123456789abcdef0123456789abcdef", CreatedAt: "2026-11-20T14:00:02Z", Body: "Sender says worker and $HOME\n", GuidanceVersion: 2,
		Context: &ArchiveContext{Version: 1, Bytes: len(contextText), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(contextText))), Markdown: contextText},
	}
	raw, err := encodeMessage(msg)
	if err != nil {
		t.Fatal(err)
	}
	migrated, err := migratedFile(filepath.Join("repo", "agents", "worker", "inbox", msg.ID+".md"), raw, p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeArchive(migrated)
	if err != nil {
		t.Fatal(err)
	}
	if got.From != "coordinator" || got.To != "builder" || got.Body != msg.Body || got.Context == nil || got.Context.Markdown != contextText || got.Context.SHA256 != msg.Context.SHA256 || got.Context.Bytes != len(contextText) {
		t.Fatalf("archive text or identity changed: %+v", got)
	}
	if !strings.HasSuffix(string(migrated), contextText+msg.Body) {
		t.Fatal("archived context and sender body bytes changed")
	}
}

func legacyMigrationFixture(t *testing.T) (MigrationPaths, Message, Message) {
	t.Helper()
	base := t.TempDir()
	p := MigrationPaths{
		LegacyState:  filepath.Join(base, "state", "tmux-a2a-postman"),
		State:        filepath.Join(base, "state", "panepals"),
		LegacyConfig: filepath.Join(base, "config", "tmux-a2a-postman", "postman.md"),
		Config:       filepath.Join(base, "config", "panepals", "panepals.md"),
	}
	if err := os.MkdirAll(p.LegacyState, 0o700); err != nil {
		t.Fatal(err)
	}
	writeMigrationFixture(t, p.LegacyConfig, []byte("## `edges`\n```mermaid\ngraph LR\norchestrator --- worker\n```\n## 1. `worker`\nImplement task.\n"))
	root := filepath.Join(p.LegacyState, "repo")
	writeMigrationFixture(t, filepath.Join(root, "workspace.json"), workspaceRecord{1, "~/repo", "repo"})
	owner := Owner{Server: filepath.Join(base, "stopped.sock"), Incarnation: "99999999:1:1:1:1", Session: "$1", Pane: "%1"}
	writeMigrationFixture(t, filepath.Join(root, "runtime", "binding.json"), runtimeRecord{Version: 1, Owner: owner, Bindings: []Binding{{Role: "worker", Owner: owner}}})
	read := Message{ID: "m-20261120T140000.000000000Z-Ab12Cd", From: "orchestrator", To: "worker", NeedsReply: true, InputRequestID: "ireq_0123456789abcdef0123456789abcdef", CreatedAt: "2026-11-20T14:00:00Z", Body: "literal sender body: worker and $HOME\n", GuidanceVersion: 2}
	pending := Message{Kind: "execution-request", ID: "m-20261120T140001.000000000Z-Ab12Cd", From: "worker", To: "approver", NeedsReply: true, InputRequestID: "ireq_1123456789abcdef0123456789abcdef", CreatedAt: "2026-11-20T14:00:01Z", Body: "printf pending\n", GuidanceVersion: 2}
	for _, pair := range []struct {
		path string
		msg  Message
	}{
		{filepath.Join(root, "agents", "worker", "read", read.ID+".md"), read},
		{filepath.Join(root, "agents", "orchestrator", "sent", read.ID+".md"), read},
		{filepath.Join(root, "agents", "approver", "inbox", pending.ID+".md"), pending},
		{filepath.Join(root, "agents", "worker", "sent", pending.ID+".md"), pending},
	} {
		raw, err := encodeMessage(pair.msg)
		if err != nil {
			t.Fatal(err)
		}
		writeMigrationFixture(t, pair.path, raw)
	}
	writeMigrationFixture(t, filepath.Join(root, "agents", "worker", "read", read.ID+".pop.json"), ClaimReceipt{Version: 1, ID: read.ID, Role: "worker", ClaimedAt: "2026-11-20T14:00:02Z"})
	writeMigrationFixture(t, filepath.Join(root, "agents", "approver", "executions", "decisions", "by-message", pending.ID+".json"), map[string]any{"message_id": pending.ID, "from": "worker", "to": "approver", "decision": "reserved"})
	if err := os.MkdirAll(filepath.Join(p.LegacyState, "locks"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeMigrationFixture(t, filepath.Join(p.LegacyState, "locks", "repo.lock"), []byte(""))
	if err := os.Symlink("repo", filepath.Join(p.LegacyState, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(p.LegacyState, "repo", "agents", "worker"), filepath.Join(p.LegacyState, "builder-alias")); err != nil {
		t.Fatal(err)
	}
	return p, read, pending
}

func TestMigrateLegacyOfflinePreservesPendingCorrelationAndPaths(t *testing.T) {
	p, read, pending := legacyMigrationFixture(t)
	modes, err := scanLegacy(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := restoreLegacy(p.LegacyState, modes); err != nil {
			t.Error(err)
		}
	}()
	if err := MigrateLegacyOffline(p); err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacyOffline(p); err != nil {
		t.Fatalf("rerun was not idempotent: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(p.State, "repo", "agents", "builder", "read", read.ID+".md"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeArchive(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != read.ID || got.From != "coordinator" || got.To != "builder" || got.InputRequestID != read.InputRequestID || got.Body != read.Body || got.GuidanceVersion != 3 {
		t.Fatalf("migrated read mail lost identity or body: %+v", got)
	}
	raw, err = os.ReadFile(filepath.Join(p.State, "repo", "agents", "builder", "read", read.ID+".pop.json"))
	if err != nil {
		t.Fatal(err)
	}
	var receipt ClaimReceipt
	if json.Unmarshal(raw, &receipt) != nil || receipt.ID != read.ID || receipt.Role != "builder" {
		t.Fatalf("migrated receipt lost correlation: %+v", receipt)
	}
	raw, err = os.ReadFile(filepath.Join(p.State, "repo", "agents", "approver", "inbox", pending.ID+".md"))
	if err != nil {
		t.Fatal(err)
	}
	got, err = DecodeArchive(raw)
	if err != nil || got.ID != pending.ID || got.From != "builder" || got.To != "approver" {
		t.Fatalf("pending approval lost route: %+v, %v", got, err)
	}
	raw, err = os.ReadFile(filepath.Join(p.State, "repo", "agents", "approver", "executions", "decisions", "by-message", pending.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"from":"builder"`) || !strings.Contains(string(raw), pending.ID) {
		t.Fatal("reserved decision lost exact message correlation")
	}
	raw, err = os.ReadFile(filepath.Join(p.State, "migration.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest migrationManifest
	if json.Unmarshal(raw, &manifest) != nil || !manifest.Completed || manifest.Source != p.LegacyState || manifest.Destination != p.State || manifest.SourceSHA256 == "" || manifest.DestinationSHA256 == "" {
		t.Fatalf("invalid provenance: %+v", manifest)
	}
	if info, err := os.Lstat(p.LegacyState); err != nil || info.Mode().Perm()&0o200 != 0 {
		t.Fatalf("legacy root remains writable: %v", err)
	}
	if info, err := os.Lstat(filepath.Join(p.State, "repo", "agents", "builder", "read", read.ID+".md")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("migrated mail is not private: %v", err)
	}
	expectedAlias, err := filepath.EvalSymlinks(filepath.Join(p.State, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	if target, err := filepath.EvalSymlinks(filepath.Join(p.State, "alias")); err != nil || target != expectedAlias {
		t.Fatalf("workspace alias changed: %q, %v", target, err)
	}
	expectedBuilder, err := filepath.EvalSymlinks(filepath.Join(p.State, "repo", "agents", "builder"))
	if err != nil {
		t.Fatal(err)
	}
	if target, err := filepath.EvalSymlinks(filepath.Join(p.State, "builder-alias")); err != nil || target != expectedBuilder {
		t.Fatalf("absolute role alias did not move with new tree: %q, %v", target, err)
	}
	if raw, err := os.ReadFile(p.Config); err != nil || !strings.Contains(string(raw), "coordinator --- builder") {
		t.Fatalf("config role map absent: %v", err)
	}
}

func TestDefaultStateRootRejectsDamagedMigrationBeforeActivation(t *testing.T) {
	for _, mode := range []string{"missing", "altered"} {
		t.Run(mode, func(t *testing.T) {
			p, _, pending := legacyMigrationFixture(t)
			modes, err := scanLegacy(p)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = restoreLegacy(p.LegacyState, modes) }()
			if err := MigrateLegacyOffline(p); err != nil {
				t.Fatal(err)
			}
			mail := filepath.Join(p.State, "repo", "agents", "approver", "inbox", pending.ID+".md")
			if mode == "missing" {
				err = os.Remove(mail)
			} else {
				err = os.WriteFile(mail, []byte("damaged"), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DefaultStateRoot(filepath.Dir(p.State), filepath.Dir(p.State)); err == nil || !strings.Contains(err.Error(), "destination changed before activation") {
				t.Fatalf("damaged migration activated: %v", err)
			}
		})
	}
}

func TestDefaultStateRootRejectsMissingMigrationConfigBeforeActivation(t *testing.T) {
	p, _, _ := legacyMigrationFixture(t)
	defer cleanMigrationFixture(t, p)
	if err := MigrateLegacyOffline(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.Config); err != nil {
		t.Fatal(err)
	}
	for _, activate := range []bool{false, true} {
		var err error
		if activate {
			_, err = ActivateDefaultStateRoot(filepath.Dir(p.State), filepath.Dir(p.State))
		} else {
			_, err = DefaultStateRoot(filepath.Dir(p.State), filepath.Dir(p.State))
		}
		if err == nil || !strings.Contains(err.Error(), "completed migration config unavailable before activation") {
			t.Fatalf("missing config accepted with activation=%v: %v", activate, err)
		}
	}
}

func TestDefaultStateRootRejectsChangedMigrationConfigBeforeActivation(t *testing.T) {
	p, _, _ := legacyMigrationFixture(t)
	defer cleanMigrationFixture(t, p)
	if err := MigrateLegacyOffline(p); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(p.Config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Config, append(config, []byte("\nchanged\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, activate := range []bool{false, true} {
		var err error
		if activate {
			_, err = ActivateDefaultStateRoot(filepath.Dir(p.State), filepath.Dir(p.State))
		} else {
			_, err = DefaultStateRoot(filepath.Dir(p.State), filepath.Dir(p.State))
		}
		if err == nil || !strings.Contains(err.Error(), "completed migration config changed before activation") {
			t.Fatalf("changed config accepted with activation=%v: %v", activate, err)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(p.State, "migration.json"))
	if err != nil {
		t.Fatal(err)
	}
	var record migrationManifest
	if err := json.Unmarshal(manifest, &record); err != nil || record.Activated {
		t.Fatalf("changed config activated migration: %+v, %v", record, err)
	}
}

func TestDefaultStateRootActivatesIntactMigration(t *testing.T) {
	p, _, pending := legacyMigrationFixture(t)
	modes, err := scanLegacy(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restoreLegacy(p.LegacyState, modes) }()
	if err := MigrateLegacyOffline(p); err != nil {
		t.Fatal(err)
	}
	if got, err := ActivateDefaultStateRoot(filepath.Dir(p.State), filepath.Dir(p.State)); err != nil || got != p.State {
		t.Fatalf("intact migration did not activate: %q, %v", got, err)
	}
	raw, err := os.ReadFile(filepath.Join(p.State, "migration.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest migrationManifest
	if err := json.Unmarshal(raw, &manifest); err != nil || !manifest.Activated {
		t.Fatalf("activation marker missing: %+v, %v", manifest, err)
	}
	mail := filepath.Join(p.State, "repo", "agents", "approver", "inbox", pending.ID+".md")
	read := filepath.Join(p.State, "repo", "agents", "approver", "read", pending.ID+".md")
	if err := os.MkdirAll(filepath.Dir(read), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(mail, read); err != nil {
		t.Fatal(err)
	}
	writeMigrationFixture(t, strings.TrimSuffix(read, ".md")+".pop.json", ClaimReceipt{Version: 1, ID: pending.ID, Role: "approver", ClaimedAt: "2026-11-20T14:01:00Z"})
	if got, err := DefaultStateRoot(filepath.Dir(p.State), filepath.Dir(p.State)); err != nil || got != p.State {
		t.Fatalf("normal mail claim blocked after activation: %q, %v", got, err)
	}
}

func TestMigrateLegacyOfflineRetriesAfterInterruptedConfigWrite(t *testing.T) {
	const childPath = "PANEPALS_TEST_INTERRUPTED_CONFIG_PATH"
	if path := os.Getenv(childPath); path != "" {
		_, _ = publishMigrationConfigWithHook(path, []byte("complete"), func(file *os.File) error {
			if _, err := file.Write([]byte("partial")); err != nil {
				return err
			}
			os.Exit(42)
			return nil
		})
		os.Exit(1)
	}
	p, _, _ := legacyMigrationFixture(t)
	defer cleanMigrationFixture(t, p)
	cmd := exec.Command(os.Args[0], "-test.run=^TestMigrateLegacyOfflineRetriesAfterInterruptedConfigWrite$")
	cmd.Env = append(os.Environ(), childPath+"="+p.Config)
	if err := cmd.Run(); err == nil {
		t.Fatal("interrupted writer unexpectedly completed")
	} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 42 {
		t.Fatalf("interrupted writer exit = %v", err)
	}
	if _, err := os.Lstat(p.Config); !os.IsNotExist(err) {
		t.Fatalf("partial config was published: %v", err)
	}
	if err := MigrateLegacyOffline(p); err != nil {
		t.Fatalf("retry after interrupted config stage: %v", err)
	}
	if raw, err := os.ReadFile(p.Config); err != nil || !strings.Contains(string(raw), "coordinator --- builder") {
		t.Fatalf("retry did not publish a complete config: %v", err)
	}
	if _, err := os.ReadFile(filepath.Join(p.State, "migration.json")); err != nil {
		t.Fatalf("retry did not publish manifest: %v", err)
	}
}

func TestMigrateLegacyOfflineRequiresStatusReregistration(t *testing.T) {
	p, _, _ := legacyMigrationFixture(t)
	defer cleanMigrationFixture(t, p)
	legacyRoot := filepath.Join(p.LegacyState, "repo")
	raw, err := os.ReadFile(filepath.Join(legacyRoot, "runtime", "binding.json"))
	if err != nil {
		t.Fatal(err)
	}
	var runtime runtimeRecord
	if err := json.Unmarshal(raw, &runtime); err != nil {
		t.Fatal(err)
	}
	oldTopology, err := config.LoadWorkspaceTopology(context.Background(), p.LegacyConfig)
	if err != nil {
		t.Fatal(err)
	}
	oldRecord := statusConfigRecord{Version: 1, Binding: runtime.Bindings[0], Path: p.LegacyConfig, Fingerprint: StatusConfigFingerprint(oldTopology)}
	oldPath := filepath.Join(legacyRoot, "runtime", "status-config-p1.json")
	writeMigrationFixture(t, oldPath, oldRecord)
	if err := MigrateLegacyOffline(p); err != nil {
		t.Fatal(err)
	}
	newRoot := filepath.Join(p.State, "repo")
	if _, err := os.Lstat(filepath.Join(newRoot, "runtime", "status-config-p1.json")); !os.IsNotExist(err) {
		t.Fatalf("stale legacy registration migrated: %v", err)
	}
	if _, err := os.ReadFile(oldPath); err != nil {
		t.Fatalf("legacy registration was lost: %v", err)
	}
	newTopology, err := config.LoadWorkspaceTopology(context.Background(), p.Config)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(newRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	binding := runtime.Bindings[0]
	binding.Role = "builder"
	if _, _, err := readStatusScope(context.Background(), root, []Binding{binding}); !errors.Is(err, errMissingConfigProvenance) {
		t.Fatalf("unregistered migrated status = %v", err)
	}
	fingerprint := StatusConfigFingerprint(newTopology)
	if err := saveStatusConfig(root, Snapshot{Caller: binding, ConfigPath: p.Config, ConfigFingerprint: fingerprint}); err != nil {
		t.Fatal(err)
	}
	scope, _, err := readStatusScope(context.Background(), root, []Binding{binding})
	if err != nil || scope == nil || scope.Fingerprint != fingerprint {
		t.Fatalf("re-registered status = %+v, %v", scope, err)
	}
}

func TestMigrateLegacyOfflineRejectsConfigInsideState(t *testing.T) {
	for _, configPath := range []string{"same", "nested"} {
		t.Run(configPath, func(t *testing.T) {
			p, _, _ := legacyMigrationFixture(t)
			if configPath == "same" {
				p.Config = p.State
			} else {
				p.Config = filepath.Join(p.State, "config", "panepals.md")
			}
			if err := MigrateLegacyOffline(p); err == nil {
				t.Fatal("overlapping config destination migrated")
			}
			if _, err := os.Lstat(p.State); !os.IsNotExist(err) {
				t.Fatalf("new root appeared after failure: %v", err)
			}
			if info, err := os.Lstat(p.LegacyState); err != nil || info.Mode().Perm() != 0o700 {
				t.Fatalf("legacy root frozen after failure: %v", err)
			}
		})
	}
}

func TestMigrateLegacyOfflineRejectsSymlinkStateRoot(t *testing.T) {
	p, _, _ := legacyMigrationFixture(t)
	realRoot := p.LegacyState + "-real"
	if err := os.Rename(p.LegacyState, realRoot); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realRoot, p.LegacyState); err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacyOffline(p); err == nil {
		t.Fatal("symlink legacy root migrated")
	}
	if _, err := os.Lstat(p.State); !os.IsNotExist(err) {
		t.Fatalf("new root appeared after failure: %v", err)
	}
	if info, err := os.Lstat(p.LegacyState); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("legacy symlink changed after failure: %v", err)
	}
	if info, err := os.Lstat(realRoot); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("legacy target frozen after failure: %v", err)
	}
}

func TestMigrateLegacyOfflineRejectsBadArchiveWithoutPublishing(t *testing.T) {
	p, _, _ := legacyMigrationFixture(t)
	writeMigrationFixture(t, filepath.Join(p.LegacyState, "repo", "agents", "worker", "inbox", "bad.md"), []byte("invalid archive"))
	if err := MigrateLegacyOffline(p); err == nil {
		t.Fatal("invalid archive migrated")
	}
	if _, err := os.Lstat(p.State); !os.IsNotExist(err) {
		t.Fatalf("new root appeared after failure: %v", err)
	}
	if info, err := os.Lstat(p.LegacyState); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("legacy root unusable after failure: %v", err)
	}
}

func TestMigrateLegacyOfflineRefusesConcurrentDestination(t *testing.T) {
	for _, kind := range []string{"empty-directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			p, _, _ := legacyMigrationFixture(t)
			var before os.FileInfo
			var linkTarget string
			err := migrateLegacyOffline(p, func() error {
				if kind == "empty-directory" {
					if err := os.Mkdir(p.State, 0o700); err != nil {
						return err
					}
				} else {
					linkTarget = filepath.Join(filepath.Dir(p.State), "other-state")
					if err := os.Mkdir(linkTarget, 0o700); err != nil {
						return err
					}
					if err := os.Symlink(linkTarget, p.State); err != nil {
						return err
					}
				}
				var statErr error
				before, statErr = os.Lstat(p.State)
				return statErr
			}, nil)
			if err == nil {
				t.Fatal("migration replaced destination created during staging")
			}
			after, err := os.Lstat(p.State)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("concurrent destination inode changed: %v", err)
			}
			if kind == "symlink" {
				got, err := os.Readlink(p.State)
				if err != nil || got != linkTarget {
					t.Fatalf("concurrent destination symlink changed: %q, %v", got, err)
				}
			}
			if info, err := os.Lstat(p.LegacyState); err != nil || info.Mode().Perm() != 0o700 {
				t.Fatalf("legacy state did not remain active: %v", err)
			}
			if _, err := os.Lstat(p.Config); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("migration-owned config was not cleaned up: %v", err)
			}
		})
	}
}

func TestMigrateLegacyOfflineRestoresOldModesOnPublishFailure(t *testing.T) {
	p, _, _ := legacyMigrationFixture(t)
	injected := errors.New("injected publication failure")
	if err := migrateLegacyOffline(p, func() error { return injected }, nil); !errors.Is(err, injected) {
		t.Fatalf("publication failure = %v", err)
	}
	if _, err := os.Lstat(p.State); !os.IsNotExist(err) {
		t.Fatalf("destination appeared after failure: %v", err)
	}
	if _, err := os.Lstat(p.Config); !os.IsNotExist(err) {
		t.Fatalf("new config appeared after failure: %v", err)
	}
	if info, err := os.Lstat(p.LegacyState); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("legacy root was not restored: %v", err)
	}
}

func TestMigrateLegacyOfflineRetriesPostpublicationSyncFailure(t *testing.T) {
	p, _, _ := legacyMigrationFixture(t)
	defer cleanMigrationFixture(t, p)
	injected := errors.New("injected parent sync failure")
	syncCalls := 0
	syncParent := func(state string) error {
		syncCalls++
		if syncCalls == 1 {
			return injected
		}
		return syncMigrationParent(state)
	}
	if err := migrateLegacyOffline(p, nil, syncParent); !errors.Is(err, injected) {
		t.Fatalf("postpublication sync failure = %v", err)
	}
	before, err := os.Lstat(p.State)
	if err != nil || !before.IsDir() {
		t.Fatalf("published destination missing after sync failure: %v", err)
	}
	if _, err := os.ReadFile(p.Config); err != nil {
		t.Fatalf("migration config removed after publication: %v", err)
	}
	if info, err := os.Lstat(p.LegacyState); err != nil || info.Mode().Perm() != 0o500 {
		t.Fatalf("legacy source thawed after publication: %v", err)
	}
	if err := migrateLegacyOffline(p, nil, syncParent); err != nil {
		t.Fatalf("completed migration retry failed: %v", err)
	}
	if syncCalls != 2 {
		t.Fatalf("parent sync calls = %d, want 2", syncCalls)
	}
	if after, err := os.Lstat(p.State); err != nil || !os.SameFile(before, after) {
		t.Fatalf("retry replaced published destination: %v", err)
	}
	if err := RollbackLegacyOffline(p); err != nil {
		t.Fatalf("rollback after sync retry failed: %v", err)
	}
}

func TestFreezeLegacyKeepsRootWritableUntilAllEntriesFrozen(t *testing.T) {
	root := filepath.Join(t.TempDir(), "legacy")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o700) })
	modes := map[string]uint32{".": 0o700, "missing-top-level": 0o600}
	if err := freezeLegacy(root, modes); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing top-level failure, got %v", err)
	}
	if info, err := os.Lstat(root); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("root frozen before top-level entry: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "missing-top-level"), []byte("ready"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := freezeLegacy(root, modes); err != nil {
		t.Fatalf("partial freeze did not resume: %v", err)
	}
	if info, err := os.Lstat(root); err != nil || info.Mode().Perm() != 0o500 {
		t.Fatalf("root not frozen after retry: %v", err)
	}
	if info, err := os.Lstat(filepath.Join(root, "missing-top-level")); err != nil || info.Mode().Perm() != 0o400 {
		t.Fatalf("top-level entry not frozen before root: %v", err)
	}
}

func TestLegacyPathsDeepestFirstPutsRootLast(t *testing.T) {
	modes := map[string]uint32{".": 0o700, "second": 0o600, "first": 0o600, filepath.Join("first", "child"): 0o600}
	got := strings.Join(legacyPathsDeepestFirst(modes), ",")
	want := strings.Join([]string{filepath.Join("first", "child"), "first", "second", "."}, ",")
	if got != want {
		t.Fatalf("legacy order = %q, want %q", got, want)
	}
}

func TestRestoreLegacyKeepsRootFrozenUntilAllEntriesRestored(t *testing.T) {
	root := filepath.Join(t.TempDir(), "legacy")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o700) })
	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatal(err)
	}
	modes := map[string]uint32{".": 0o700, "missing-top-level": 0o600}
	if err := restoreLegacy(root, modes); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing top-level failure, got %v", err)
	}
	if info, err := os.Lstat(root); err != nil || info.Mode().Perm() != 0o500 {
		t.Fatalf("root restored before top-level entry: %v", err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "missing-top-level"), []byte("restored"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatal(err)
	}
	if err := restoreLegacy(root, modes); err != nil {
		t.Fatalf("partial restoration did not resume: %v", err)
	}
	if info, err := os.Lstat(root); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("root not restored after retry: %v", err)
	}
}

func TestRollbackLegacyOfflineResumesAfterConfigRemovalFailure(t *testing.T) {
	p, _, _ := legacyMigrationFixture(t)
	defer cleanMigrationFixture(t, p)
	if err := MigrateLegacyOffline(p); err != nil {
		t.Fatal(err)
	}
	injected := errors.New("injected config removal failure")
	if err := rollbackLegacyOffline(p, func(string) error { return injected }); !errors.Is(err, injected) {
		t.Fatalf("config removal failure = %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(p.State, "migration.json"))
	if err != nil {
		t.Fatal(err)
	}
	var record migrationManifest
	if err := json.Unmarshal(raw, &record); err != nil || record.Completed {
		t.Fatalf("failed rollback marker not invalidated: %+v, %v", record, err)
	}
	for _, root := range []string{p.LegacyState, p.State} {
		if info, err := os.Lstat(root); err != nil || info.Mode().Perm()&0o200 != 0 {
			t.Fatalf("rollback failure left writable root %s: %v", root, err)
		}
	}
	if _, err := os.Lstat(p.Config); err != nil {
		t.Fatalf("config unexpectedly removed: %v", err)
	}
	if err := RollbackLegacyOffline(p); err != nil {
		t.Fatalf("interrupted rollback did not resume: %v", err)
	}
	if info, err := os.Lstat(p.LegacyState); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("legacy root not restored on retry: %v", err)
	}
	if _, err := os.Lstat(p.Config); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("migration-created config retained on retry: %v", err)
	}
}

func TestRollbackLegacyOfflineRetainsPreexistingConfig(t *testing.T) {
	p, _, _ := legacyMigrationFixture(t)
	defer cleanMigrationFixture(t, p)
	legacyConfig, err := os.ReadFile(p.LegacyConfig)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte(migratedConfig(string(legacyConfig)))
	writeMigrationFixture(t, p.Config, want)
	if err := MigrateLegacyOffline(p); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(p.State, "migration.json"))
	if err != nil {
		t.Fatal(err)
	}
	var record migrationManifest
	if err := json.Unmarshal(raw, &record); err != nil || record.ConfigCreated {
		t.Fatalf("preexisting config marked as created: %+v, %v", record, err)
	}
	if err := RollbackLegacyOffline(p); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(p.Config); err != nil || string(got) != string(want) {
		t.Fatalf("preexisting config removed or changed: %v", err)
	}
}

func TestRollbackLegacyOfflineRequiresUnchangedDestination(t *testing.T) {
	p, read, _ := legacyMigrationFixture(t)
	defer cleanMigrationFixture(t, p)
	if err := MigrateLegacyOffline(p); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.State, "repo", "agents", "builder", "read", read.ID+".md")
	if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RollbackLegacyOffline(p); err == nil {
		t.Fatal("rollback accepted changed migrated mail")
	}
	if info, err := os.Lstat(p.LegacyState); err != nil || info.Mode().Perm()&0o200 != 0 {
		t.Fatalf("legacy root activated after refused rollback: %v", err)
	}
}

func TestRollbackLegacyOfflineRestoresSourceAndInvalidatesMarker(t *testing.T) {
	p, _, _ := legacyMigrationFixture(t)
	defer cleanMigrationFixture(t, p)
	if err := MigrateLegacyOffline(p); err != nil {
		t.Fatal(err)
	}
	if err := RollbackLegacyOffline(p); err != nil {
		t.Fatal(err)
	}
	if err := RollbackLegacyOffline(p); err != nil {
		t.Fatalf("rollback retry = %v", err)
	}
	if info, err := os.Lstat(p.LegacyState); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("old state not restored: %v", err)
	}
	if info, err := os.Lstat(p.State); err != nil || info.Mode().Perm()&0o200 != 0 {
		t.Fatalf("new state remains writable: %v", err)
	}
	if _, err := os.Lstat(p.Config); !os.IsNotExist(err) {
		t.Fatalf("new config retained after rollback: %v", err)
	}
	if err := MigrateLegacyOffline(p); err == nil {
		t.Fatal("rerun accepted a rolled-back destination")
	}
}

func cleanMigrationFixture(t *testing.T, p MigrationPaths) {
	t.Helper()
	for _, root := range []string{p.LegacyState, p.State} {
		_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if entry.IsDir() {
				_ = os.Chmod(path, 0o700)
			} else if entry.Type().IsRegular() {
				_ = os.Chmod(path, 0o600)
			}
			return nil
		})
	}
}
