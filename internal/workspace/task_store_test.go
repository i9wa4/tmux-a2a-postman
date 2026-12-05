package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func seededTaskStore(t *testing.T) (TaskStore, *storedRuntime, TaskRecord) {
	t.Helper()
	base := t.TempDir()
	store := TaskStore{
		Workspace:   Store{StateRoot: filepath.Join(base, "state")},
		LogbookRoot: filepath.Join(base, "logbook"),
	}
	if err := os.Mkdir(store.LogbookRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(store.LogbookRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	tasks, err := privateDir(root, taskBodiesName, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tasks.Close() })
	if err := syncDirectory(root); err != nil {
		t.Fatal(err)
	}
	bodyDir, err := privateDir(tasks, "task-a", true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bodyDir.Close() })
	if err := syncDirectory(tasks); err != nil {
		t.Fatal(err)
	}
	name, digest, err := writeTaskBodyRevision(bodyDir, "op-seed", []byte("# First\n"))
	if err != nil {
		t.Fatal(err)
	}
	record := TaskRecord{
		ID: "task-a", Revision: 1, Lifecycle: "open", Assignee: "worker", Acceptor: "reviewer",
		Body:               TaskBodyRef{Path: taskBodyPath("task-a", name), SHA256: digest},
		EligibleSubmission: new(uint64), LastOperationID: "op-seed", UpdatedAt: time.Now().UTC(),
	}
	*record.EligibleSubmission = 1
	record.Grants = []TaskGrant{{
		Issuer: "reviewer", IssuerRole: "reviewer", Workspace: "~/repo",
		ParentID: record.ID, ParentRevision: record.Revision, ParentBodySHA256: record.Body.SHA256,
		ChildID: "task-child", ChildBodySHA256: digest, Assignee: "worker", Acceptor: "reviewer",
	}}
	runtime := storageRuntime()
	encoded, err := encodeTaskSnapshot(taskSnapshot{Version: 1, Tasks: map[string]TaskRecord{record.ID: record}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Workspace.WithVerified(context.Background(), runtime, func(ws *os.Root, _ Snapshot) error {
		return writeTaskSnapshot(ws, encoded, nil)
	}); err != nil {
		t.Fatal(err)
	}
	return store, runtime, record
}

func TestTaskStoreUpdateBodyPreservesGrantFactAndRejectsStaleOrNoOp(t *testing.T) {
	store, runtime, before := seededTaskStore(t)
	ctx := context.Background()
	unchanged, err := store.UpdateBody(ctx, runtime, before.ID, before.Revision, []byte("# First\n"))
	if err != nil || unchanged.OperationID != "" || unchanged.Record.Revision != 1 || unchanged.Pending {
		t.Fatalf("no-op changed revision or intent: %+v %v", unchanged, err)
	}
	updated, err := store.UpdateBody(ctx, runtime, before.ID, before.Revision, []byte("# Second\n"))
	if err != nil || !updated.Committed || updated.Pending || updated.Record.Revision != 2 {
		t.Fatalf("update: %+v %v", updated, err)
	}
	if updated.Record.EligibleSubmission != nil || !reflect.DeepEqual(updated.Record.Grants, before.Grants) {
		t.Fatal("body update changed historical grant or retained submission")
	}
	if !before.Grants[0].CurrentFor(before) || updated.Record.Grants[0].CurrentFor(updated.Record) {
		t.Fatal("old grant remains eligible after parent body revision")
	}
	view, err := store.Inspect(ctx, runtime, before.ID)
	if err != nil || view.PendingIntent || view.Record.Revision != 2 || !bytes.Equal(view.Body, []byte("# Second\n")) {
		t.Fatalf("inspect committed body: %+v %v", view, err)
	}
	if _, err := store.UpdateBody(ctx, runtime, before.ID, before.Revision, []byte("# Third\n")); !errors.Is(err, ErrTaskStale) {
		t.Fatalf("stale revision: %v", err)
	}
}

func TestTaskStoreNativeActorMustMatchAssignee(t *testing.T) {
	_, runtime, record := seededTaskStore(t)
	if err := verifyTaskBodyEditor(runtime.snapshot, record); err != nil {
		t.Fatal(err)
	}
	runtime.snapshot.Caller.Role = "reviewer"
	if err := verifyTaskBodyEditor(runtime.snapshot, record); !errors.Is(err, ErrTaskUnauthorized) {
		t.Fatalf("accepted caller with different native role: %v", err)
	}
	second := record
	second.Acceptor = second.Assignee
	if err := verifyTaskBodyEditor(storageRuntime().snapshot, second); !errors.Is(err, ErrTaskUnauthorized) {
		t.Fatalf("accepted same assignee and acceptor: %v", err)
	}
}

func TestTaskStoreInterruptionClassification(t *testing.T) {
	for _, point := range []string{"intent-renamed", "intent-durable", "body-durable", "metadata-temp-durable", "metadata-renamed"} {
		t.Run(point, func(t *testing.T) {
			store, runtime, before := seededTaskStore(t)
			store.checkpoint = func(at string) error {
				if at == point {
					return errors.New("injected interruption")
				}
				return nil
			}
			result, err := store.UpdateBody(context.Background(), runtime, before.ID, before.Revision, []byte("# Second\n"))
			if !errors.Is(err, ErrUnknown) || !result.Pending || result.OperationID == "" || result.Committed {
				t.Fatalf("interrupted transaction: %+v %v", result, err)
			}
			if _, err := store.UpdateBody(context.Background(), runtime, before.ID, before.Revision, []byte("# Third\n")); !errors.Is(err, ErrTaskNeedsReconciliation) {
				t.Fatalf("pending intent admitted writer: %v", err)
			}
			view, err := store.Inspect(context.Background(), runtime, before.ID)
			if point == "metadata-renamed" {
				if !errors.Is(err, ErrUnknown) {
					t.Fatalf("renamed target was reported durable: %+v %v", view, err)
				}
			} else if err != nil || !view.PendingIntent || view.Record.Revision != before.Revision || !bytes.Equal(view.Body, []byte("# First\n")) {
				t.Fatalf("old committed body unavailable under pending intent: %+v %v", view, err)
			}
		})
	}
}

func TestTaskStoreInspectRejectsCorruptCommittedBody(t *testing.T) {
	store, runtime, record := seededTaskStore(t)
	path := filepath.Join(store.LogbookRoot, filepath.FromSlash(record.Body.Path))
	if err := os.WriteFile(path, []byte("# Corrupt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Inspect(context.Background(), runtime, record.ID); !errors.Is(err, ErrTaskInconsistent) {
		t.Fatalf("accepted corrupt committed body: %v", err)
	}
}

func TestTaskStorePartialIntentFailureReportsPossiblePending(t *testing.T) {
	store, runtime, before := seededTaskStore(t)
	store.writeIntentBytes = func(file *os.File, _ []byte) (int, error) {
		n, err := file.Write([]byte("{"))
		if err != nil {
			return n, err
		}
		if err := file.Sync(); err != nil {
			return n, err
		}
		return n, errors.New("injected write or sync error after partial temp creation")
	}
	result, err := store.UpdateBody(context.Background(), runtime, before.ID, before.Revision, []byte("# Second\n"))
	if !errors.Is(err, ErrUnknown) || !result.Pending || result.Committed || result.OperationID == "" {
		t.Fatalf("partial intent failure lost uncertainty: %+v %v", result, err)
	}
	workspaceDir := filepath.Join(store.Workspace.StateRoot, "repo")
	if _, statErr := os.Stat(filepath.Join(workspaceDir, taskIntentName)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("partial temp became an authoritative intent: %v", statErr)
	}
	entries, err := os.ReadDir(workspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".new-") {
			t.Fatalf("partial intent temp left behind: %s", entry.Name())
		}
	}
	store.writeIntentBytes = nil
	if retry, err := store.UpdateBody(context.Background(), runtime, before.ID, before.Revision, []byte("# Second\n")); err != nil || !retry.Committed {
		t.Fatalf("retry after pre-publication failure: %+v %v", retry, err)
	}
}

func TestTaskStoreCommittedTargetWithIntentNeedsReconciliationToInspect(t *testing.T) {
	store, runtime, before := seededTaskStore(t)
	store.checkpoint = func(point string) error {
		if point == "metadata-committed" {
			return errors.New("injected intent cleanup failure")
		}
		return nil
	}
	result, err := store.UpdateBody(context.Background(), runtime, before.ID, before.Revision, []byte("# Second\n"))
	if err == nil || !result.Committed || !result.Pending || result.Record.Revision != before.Revision+1 {
		t.Fatalf("cleanup failure lost known commit: %+v %v", result, err)
	}
	// The updater saw a synced commit, but read-only Inspect has no durable
	// evidence of that sync in the intent. It remains unknown until authorized
	// reconciliation syncs and classifies the visible target.
	if _, err := store.Inspect(context.Background(), runtime, before.ID); !errors.Is(err, ErrUnknown) {
		t.Fatalf("inspect treated target plus intent as confirmed durable: %v", err)
	}
	if _, err := store.UpdateBody(context.Background(), runtime, before.ID, result.Record.Revision, []byte("# Third\n")); !errors.Is(err, ErrTaskNeedsReconciliation) {
		t.Fatalf("new writer passed committed target with pending intent: %v", err)
	}
}

func TestTaskStoreReconcileBodyAfterRestart(t *testing.T) {
	for _, scenario := range []struct {
		point   string
		outcome string
		body    string
	}{
		{"body-durable", "aborted", "# First\n"},
		{"metadata-temp-durable", "aborted", "# First\n"},
		{"metadata-renamed", "committed", "# Second\n"},
		{"metadata-committed", "committed", "# Second\n"},
	} {
		t.Run(scenario.point, func(t *testing.T) {
			store, runtime, before := seededTaskStore(t)
			store.checkpoint = func(point string) error {
				if point == scenario.point {
					return errors.New("injected interruption")
				}
				return nil
			}
			updated, err := store.UpdateBody(context.Background(), runtime, before.ID, before.Revision, []byte("# Second\n"))
			if err == nil || !updated.Pending {
				t.Fatalf("interruption did not retain intent: %+v %v", updated, err)
			}
			fresh := TaskStore{Workspace: store.Workspace, LogbookRoot: store.LogbookRoot}
			if _, err := fresh.UpdateBody(context.Background(), runtime, before.ID, before.Revision, []byte("# Third\n")); !errors.Is(err, ErrTaskNeedsReconciliation) {
				t.Fatalf("fresh writer ignored intent: %v", err)
			}
			result, err := fresh.ReconcileBody(context.Background(), runtime, before.ID, before.Revision)
			if err != nil || result.Outcome != scenario.outcome || result.Pending || result.OperationID != updated.OperationID {
				t.Fatalf("reconciliation: %+v %v", result, err)
			}
			view, err := fresh.Inspect(context.Background(), runtime, before.ID)
			if err != nil || view.PendingIntent || !bytes.Equal(view.Body, []byte(scenario.body)) {
				t.Fatalf("inspect after reconciliation: %+v %v", view, err)
			}
		})
	}
}

func TestTaskStoreCleanupSyncFailureRestoresIntent(t *testing.T) {
	store, runtime, before := seededTaskStore(t)
	store.checkpoint = func(point string) error {
		if point == "intent-cleanup-dir-sync" {
			return errors.New("injected directory sync failure")
		}
		return nil
	}
	updated, err := store.UpdateBody(context.Background(), runtime, before.ID, before.Revision, []byte("# Second\n"))
	if err == nil || !updated.Committed || !updated.Pending {
		t.Fatalf("cleanup failure lost committed pending status: %+v %v", updated, err)
	}
	fresh := TaskStore{Workspace: store.Workspace, LogbookRoot: store.LogbookRoot}
	if _, err := fresh.UpdateBody(context.Background(), runtime, before.ID, updated.Record.Revision, []byte("# Third\n")); !errors.Is(err, ErrTaskNeedsReconciliation) {
		t.Fatalf("fresh writer passed uncertain cleanup: %v", err)
	}
	result, err := fresh.ReconcileBody(context.Background(), runtime, before.ID, before.Revision)
	if err != nil || result.Outcome != "committed" || result.Pending {
		t.Fatalf("reconcile restored intent: %+v %v", result, err)
	}
}

func TestTaskStoreReconcileRejectsWrongActorAndCorruptBody(t *testing.T) {
	store, runtime, before := seededTaskStore(t)
	store.checkpoint = func(point string) error {
		if point == "metadata-renamed" {
			return errors.New("injected interruption")
		}
		return nil
	}
	_, err := store.UpdateBody(context.Background(), runtime, before.ID, before.Revision, []byte("# Second\n"))
	if !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	fresh := TaskStore{Workspace: store.Workspace, LogbookRoot: store.LogbookRoot}
	if _, err := fresh.ReconcileBody(context.Background(), runtime, before.ID, before.Revision+1); !errors.Is(err, ErrTaskStale) {
		t.Fatalf("accepted wrong expected revision: %v", err)
	}
	wrongActor := storageRuntime()
	wrongActor.snapshot.Caller.Role = "reviewer"
	if _, err := fresh.ReconcileBody(context.Background(), wrongActor, before.ID, before.Revision); err == nil {
		t.Fatalf("accepted wrong native actor: %v", err)
	}
	// The interruption preceded result.Record assignment. Recover the target
	// path from the durable intent before corrupting its immutable bytes.
	wsPath := filepath.Join(store.Workspace.StateRoot, "repo", taskIntentName)
	data, err := os.ReadFile(wsPath)
	if err != nil {
		t.Fatal(err)
	}
	var intent taskIntent
	if err := json.Unmarshal(data, &intent); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.LogbookRoot, filepath.FromSlash(intent.Body.Path)), []byte("# Corrupt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := fresh.ReconcileBody(context.Background(), runtime, before.ID, before.Revision)
	if !errors.Is(err, ErrUnknown) || !result.Pending || result.Outcome != "unknown" {
		t.Fatalf("corrupt body was classified: %+v %v", result, err)
	}
	if _, err := fresh.UpdateBody(context.Background(), runtime, before.ID, before.Revision+1, []byte("# Third\n")); !errors.Is(err, ErrTaskNeedsReconciliation) {
		t.Fatalf("writer passed corrupt pending intent: %v", err)
	}
}

func TestTaskSnapshotSerializedSizeBoundary(t *testing.T) {
	_, _, record := seededTaskStore(t)
	record.Grants[0].Issuer = "x"
	snapshot := taskSnapshot{Version: 1, Tasks: map[string]TaskRecord{record.ID: record}}
	base, err := encodeTaskSnapshot(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	padding := maxTaskSnapshot - len(base)
	if padding <= 0 {
		t.Fatal("fixture exceeds snapshot limit")
	}
	record.Grants[0].Issuer = strings.Repeat("x", padding+1)
	snapshot.Tasks[record.ID] = record
	if exact, err := encodeTaskSnapshot(snapshot); err != nil || len(exact) != maxTaskSnapshot {
		t.Fatalf("exact 16 MiB snapshot: %d %v", len(exact), err)
	}
	record.Grants[0].Issuer += "x"
	snapshot.Tasks[record.ID] = record
	if _, err := encodeTaskSnapshot(snapshot); err == nil {
		t.Fatal("accepted snapshot above 16 MiB")
	}
}
