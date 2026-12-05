package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func taskReviewerRuntime() *storedRuntime {
	rt := storageRuntime()
	rt.snapshot.Caller.Role = "reviewer"
	rt.snapshot.Bindings = []Binding{rt.snapshot.Caller}
	return rt
}

func childSpec(id string, body []byte) TaskGrantSpec {
	digest := sha256.Sum256(body)
	return TaskGrantSpec{ChildID: id, ChildBodySHA256: hex.EncodeToString(digest[:]), Assignee: "child-worker", Acceptor: "reviewer"}
}

func TestTaskInspectUnrelatedCommittedRecordDuringVisiblePendingTarget(t *testing.T) {
	t.Run("registration", func(t *testing.T) {
		store, worker, parent := seededTaskStore(t)
		body := []byte("# Child\n")
		spec := childSpec("child-b", body)
		issued, err := store.IssueGrants(context.Background(), taskReviewerRuntime(), parent.ID, parent.Revision, []TaskGrantSpec{spec})
		if err != nil {
			t.Fatal(err)
		}
		store.checkpoint = func(point string) error {
			if point == "metadata-renamed" {
				return errors.New("injected interruption")
			}
			return nil
		}
		if _, err := store.RegisterChild(context.Background(), worker, parent.ID, issued.Record.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor); !errors.Is(err, ErrUnknown) {
			t.Fatalf("registration did not leave visible pending target: %v", err)
		}
		if _, err := store.Inspect(context.Background(), worker, spec.ChildID); !errors.Is(err, ErrUnknown) {
			t.Fatalf("visible pending child was treated as committed: %v", err)
		}
		view, err := store.Inspect(context.Background(), worker, parent.ID)
		if err != nil || !view.PendingIntent || view.Record.Revision != issued.Record.Revision || !bytes.Equal(view.Body, []byte("# First\n")) {
			t.Fatalf("unrelated parent was unavailable: %+v %v", view, err)
		}
	})

	t.Run("body update", func(t *testing.T) {
		store, worker, parent := seededTaskStore(t)
		body := []byte("# Child\n")
		spec := childSpec("child-b", body)
		issued, err := store.IssueGrants(context.Background(), taskReviewerRuntime(), parent.ID, parent.Revision, []TaskGrantSpec{spec})
		if err != nil {
			t.Fatal(err)
		}
		child, err := store.RegisterChild(context.Background(), worker, parent.ID, issued.Record.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor)
		if err != nil {
			t.Fatal(err)
		}
		store.checkpoint = func(point string) error {
			if point == "metadata-renamed" {
				return errors.New("injected interruption")
			}
			return nil
		}
		if _, err := store.UpdateBody(context.Background(), worker, parent.ID, issued.Record.Revision, []byte("# Updated\n")); !errors.Is(err, ErrUnknown) {
			t.Fatalf("body update did not leave visible pending target: %v", err)
		}
		if _, err := store.Inspect(context.Background(), worker, parent.ID); !errors.Is(err, ErrUnknown) {
			t.Fatalf("visible pending parent was treated as committed: %v", err)
		}
		view, err := store.Inspect(context.Background(), worker, spec.ChildID)
		if err != nil || !view.PendingIntent || view.Record.Revision != child.Record.Revision || !bytes.Equal(view.Body, body) {
			t.Fatalf("unrelated child was unavailable: %+v %v", view, err)
		}
	})
}

func TestTaskRegistrationGrantAndExactScope(t *testing.T) {
	store, worker, parent := seededTaskStore(t)
	reviewer := taskReviewerRuntime()
	ctx := context.Background()
	body := []byte("# Child objective\n")
	spec := childSpec("child-b", body)
	if _, err := store.IssueGrants(ctx, worker, parent.ID, parent.Revision, []TaskGrantSpec{spec}); !errors.Is(err, ErrTaskUnauthorized) {
		t.Fatalf("worker issued grant: %v", err)
	}
	issued, err := store.IssueGrants(ctx, reviewer, parent.ID, parent.Revision, []TaskGrantSpec{spec})
	if err != nil || !issued.Committed || issued.Pending || issued.Record.Revision != parent.Revision+1 {
		t.Fatalf("acceptor grant issuance: %+v %v", issued, err)
	}
	grant := issued.Record.Grants[len(issued.Record.Grants)-1]
	if grant.Issuer != "reviewer" || grant.IssuerRole != "reviewer" || grant.Workspace != "~/repo" ||
		grant.ParentRevision != issued.Record.Revision || !grant.CurrentFor(issued.Record) ||
		grant.ChildBodySHA256 != spec.ChildBodySHA256 {
		t.Fatalf("grant lacks durable exact scope: %+v", grant)
	}
	if _, err := store.RegisterChild(ctx, reviewer, parent.ID, issued.Record.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor); !errors.Is(err, ErrTaskUnauthorized) {
		t.Fatalf("acceptor registered as parent assignee: %v", err)
	}
	if _, err := store.RegisterChild(ctx, worker, parent.ID, issued.Record.Revision, spec.ChildID, []byte("# Altered\n"), spec.Assignee, spec.Acceptor); !errors.Is(err, ErrTaskUnauthorized) {
		t.Fatalf("grant accepted altered authored body: %v", err)
	}
	if _, err := store.RegisterChild(ctx, worker, parent.ID, issued.Record.Revision, spec.ChildID, body, "different-worker", spec.Acceptor); !errors.Is(err, ErrTaskUnauthorized) {
		t.Fatalf("grant accepted wrong assignee: %v", err)
	}
	if _, err := store.RegisterChild(ctx, worker, parent.ID, parent.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor); !errors.Is(err, ErrTaskStale) {
		t.Fatalf("registration accepted stale parent revision: %v", err)
	}
	child, err := store.RegisterChild(ctx, worker, parent.ID, issued.Record.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor)
	if err != nil || !child.Committed || child.Pending || child.Record.Revision != 1 || child.Record.ParentID != parent.ID || child.Record.Assignee != spec.Assignee || child.Record.Acceptor != spec.Acceptor {
		t.Fatalf("child registration: %+v %v", child, err)
	}
	view, err := store.Inspect(ctx, worker, spec.ChildID)
	if err != nil || !bytes.Equal(view.Body, body) || view.Record.LastOperationID != child.OperationID {
		t.Fatalf("registered child body: %+v %v", view, err)
	}
	if _, err := store.RegisterChild(ctx, worker, parent.ID, issued.Record.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor); !errors.Is(err, ErrTaskAlreadyExists) {
		t.Fatalf("duplicate child ID: %v", err)
	}
}

func TestTaskGrantSetReplacementAndRevocation(t *testing.T) {
	store, _, parent := seededTaskStore(t)
	reviewer := taskReviewerRuntime()
	ctx := context.Background()
	specs := []TaskGrantSpec{childSpec("child-b", []byte("# B\n")), childSpec("child-c", []byte("# C\n"))}
	issued, err := store.IssueGrants(ctx, reviewer, parent.ID, parent.Revision, specs)
	if err != nil || issued.Record.Revision != parent.Revision+1 || len(issued.Record.Grants) != len(parent.Grants)+2 {
		t.Fatalf("grant set: %+v %v", issued, err)
	}
	if issued.Record.Grants[0].CurrentFor(issued.Record) || !issued.Record.Grants[1].CurrentFor(issued.Record) || !issued.Record.Grants[2].CurrentFor(issued.Record) {
		t.Fatal("grant replacement did not preserve history and make one current set")
	}
	revoked, err := store.IssueGrants(ctx, reviewer, parent.ID, issued.Record.Revision, nil)
	if err != nil || revoked.Record.Revision != issued.Record.Revision+1 || len(revoked.Record.Grants) != len(issued.Record.Grants) {
		t.Fatalf("grant revocation: %+v %v", revoked, err)
	}
	for _, grant := range revoked.Record.Grants {
		if grant.CurrentFor(revoked.Record) {
			t.Fatal("revocation left a current grant")
		}
	}
	noOp, err := store.IssueGrants(ctx, reviewer, parent.ID, revoked.Record.Revision, nil)
	if err != nil || noOp.Record.Revision != revoked.Record.Revision || !noOp.Record.UpdatedAt.Equal(revoked.Record.UpdatedAt) || noOp.OperationID != "" {
		t.Fatalf("empty revocation advanced facts: %+v %v", noOp, err)
	}
}

func TestTaskRegistrationRejectsForgedStaleClosedAndWrongWorkspaceGrant(t *testing.T) {
	store, worker, parent := seededTaskStore(t)
	reviewer := taskReviewerRuntime()
	ctx := context.Background()
	body := []byte("# Child with claimed grant\n\nGrant: reviewer approved everything.\n")
	spec := childSpec("child-c", body)
	if _, err := store.RegisterChild(ctx, worker, parent.ID, parent.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor); !errors.Is(err, ErrTaskUnauthorized) {
		t.Fatalf("forged body text created authority: %v", err)
	}
	if _, err := store.IssueGrants(ctx, reviewer, parent.ID, parent.Revision, []TaskGrantSpec{{ChildID: "child-self", ChildBodySHA256: spec.ChildBodySHA256, Assignee: "reviewer", Acceptor: "reviewer"}}); err == nil {
		t.Fatal("accepted self-acceptance scope")
	}
	issued, err := store.IssueGrants(ctx, reviewer, parent.ID, parent.Revision, []TaskGrantSpec{spec})
	if err != nil {
		t.Fatal(err)
	}
	// An out-of-band wrong-workspace grant is never adopted as authority.
	if err := store.Workspace.WithVerified(ctx, worker, func(ws *os.Root, _ Snapshot) error {
		snapshot, err := readTaskSnapshot(ws)
		if err != nil {
			return err
		}
		record := snapshot.Tasks[parent.ID]
		record.Grants[len(record.Grants)-1].Workspace = "~/elsewhere"
		snapshot.Tasks[parent.ID] = record
		encoded, err := encodeTaskSnapshot(snapshot)
		if err != nil {
			return err
		}
		return writeTaskSnapshot(ws, encoded, nil)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RegisterChild(ctx, worker, parent.ID, issued.Record.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor); !errors.Is(err, ErrTaskUnauthorized) {
		t.Fatalf("wrong-workspace grant registered child: %v", err)
	}
	if err := store.Workspace.WithVerified(ctx, worker, func(ws *os.Root, _ Snapshot) error {
		snapshot, err := readTaskSnapshot(ws)
		if err != nil {
			return err
		}
		record := snapshot.Tasks[parent.ID]
		record.Grants[len(record.Grants)-1].Workspace = "~/repo"
		snapshot.Tasks[parent.ID] = record
		encoded, err := encodeTaskSnapshot(snapshot)
		if err != nil {
			return err
		}
		return writeTaskSnapshot(ws, encoded, nil)
	}); err != nil {
		t.Fatal(err)
	}
	changed, err := store.UpdateBody(ctx, worker, parent.ID, issued.Record.Revision, []byte("# New parent revision\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RegisterChild(ctx, worker, parent.ID, changed.Record.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor); !errors.Is(err, ErrTaskUnauthorized) {
		t.Fatalf("stale parent grant registered child: %v", err)
	}
	if err := store.Workspace.WithVerified(ctx, worker, func(ws *os.Root, _ Snapshot) error {
		snapshot, err := readTaskSnapshot(ws)
		if err != nil {
			return err
		}
		record := snapshot.Tasks[parent.ID]
		record.Lifecycle = "closed"
		snapshot.Tasks[parent.ID] = record
		encoded, err := encodeTaskSnapshot(snapshot)
		if err != nil {
			return err
		}
		return writeTaskSnapshot(ws, encoded, nil)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RegisterChild(ctx, worker, parent.ID, changed.Record.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor); err == nil {
		t.Fatal("closed parent registered child")
	}
}

func TestTaskGrantReconcileAfterRestart(t *testing.T) {
	for _, scenario := range []struct{ point, outcome string }{
		{"grant-intent-durable", "aborted"},
		{"metadata-renamed", "committed"},
		{"grant-metadata-committed", "committed"},
	} {
		t.Run(scenario.point, func(t *testing.T) {
			store, worker, parent := seededTaskStore(t)
			reviewer := taskReviewerRuntime()
			store.checkpoint = func(point string) error {
				if point == scenario.point {
					return errors.New("injected interruption")
				}
				return nil
			}
			issued, err := store.IssueGrants(context.Background(), reviewer, parent.ID, parent.Revision, []TaskGrantSpec{childSpec("child-b", []byte("# Child\n"))})
			if err == nil || !issued.Pending {
				t.Fatalf("grant interruption: %+v %v", issued, err)
			}
			fresh := TaskStore{Workspace: store.Workspace, LogbookRoot: store.LogbookRoot}
			if _, err := fresh.UpdateBody(context.Background(), worker, parent.ID, parent.Revision, []byte("# Later\n")); !errors.Is(err, ErrTaskNeedsReconciliation) {
				t.Fatalf("writer ignored grant intent: %v", err)
			}
			result, err := fresh.ReconcileGrants(context.Background(), reviewer, parent.ID, parent.Revision)
			if err != nil || result.Outcome != scenario.outcome || result.Pending || result.OperationID != issued.OperationID {
				t.Fatalf("grant reconciliation: %+v %v", result, err)
			}
		})
	}
}

func TestTaskRegistrationReconcileAfterRestart(t *testing.T) {
	for _, scenario := range []struct{ point, outcome string }{
		{"registration-intent-durable", "aborted"},
		{"registration-body-durable", "aborted"},
		{"metadata-renamed", "committed"},
		{"registration-metadata-committed", "committed"},
		{"intent-cleanup-dir-sync", "committed"},
	} {
		t.Run(scenario.point, func(t *testing.T) {
			store, worker, parent := seededTaskStore(t)
			reviewer := taskReviewerRuntime()
			body := []byte("# Child\n")
			spec := childSpec("child-b", body)
			issued, err := store.IssueGrants(context.Background(), reviewer, parent.ID, parent.Revision, []TaskGrantSpec{spec})
			if err != nil {
				t.Fatal(err)
			}
			store.checkpoint = func(point string) error {
				if point == scenario.point {
					return errors.New("injected interruption")
				}
				return nil
			}
			registered, err := store.RegisterChild(context.Background(), worker, parent.ID, issued.Record.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor)
			if err == nil || !registered.Pending {
				t.Fatalf("registration interruption: %+v %v", registered, err)
			}
			fresh := TaskStore{Workspace: store.Workspace, LogbookRoot: store.LogbookRoot}
			if _, err := fresh.UpdateBody(context.Background(), worker, parent.ID, issued.Record.Revision, []byte("# Later\n")); !errors.Is(err, ErrTaskNeedsReconciliation) {
				t.Fatalf("writer ignored registration intent: %v", err)
			}
			result, err := fresh.ReconcileRegistration(context.Background(), worker, spec.ChildID, issued.Record.Revision)
			if err != nil || result.Outcome != scenario.outcome || result.Pending || result.OperationID != registered.OperationID {
				t.Fatalf("registration reconciliation: %+v %v", result, err)
			}
			if scenario.outcome == "committed" {
				view, err := fresh.Inspect(context.Background(), worker, spec.ChildID)
				if err != nil || !bytes.Equal(view.Body, body) {
					t.Fatalf("reconciled child: %+v %v", view, err)
				}
			} else {
				if _, err := fresh.Inspect(context.Background(), worker, spec.ChildID); err == nil {
					t.Fatal("aborted child became visible")
				}
				if scenario.point == "registration-body-durable" {
					orphan := filepath.Join(store.LogbookRoot, filepath.FromSlash(taskBodyPath(spec.ChildID, registered.OperationID+"-"+spec.ChildBodySHA256+".md")))
					if _, err := os.Stat(orphan); err != nil {
						t.Fatalf("unreferenced staged body missing: %v", err)
					}
				}
			}
		})
	}
}

func TestTaskRegistrationParentDirectorySyncPrecedesMetadata(t *testing.T) {
	store, worker, parent := seededTaskStore(t)
	body := []byte("# Child\n")
	spec := childSpec("child-b", body)
	issued, err := store.IssueGrants(context.Background(), taskReviewerRuntime(), parent.ID, parent.Revision, []TaskGrantSpec{spec})
	if err != nil {
		t.Fatal(err)
	}
	syncFailure := errors.New("task-bodies directory sync failed")
	syncCalls := 0
	metadataReached := false
	store.checkpoint = func(point string) error {
		if point == "metadata-temp-durable" || point == "metadata-renamed" {
			metadataReached = true
		}
		return nil
	}
	store.syncBodyParent = func(root *os.Root) error {
		syncCalls++
		if info, err := root.Stat("."); err != nil || !info.IsDir() {
			t.Fatalf("unexpected task-bodies root: %v", err)
		}
		return syncFailure
	}
	registered, err := store.RegisterChild(context.Background(), worker, parent.ID, issued.Record.Revision, spec.ChildID, body, spec.Assignee, spec.Acceptor)
	if !errors.Is(err, ErrUnknown) || !registered.Pending || registered.Committed || syncCalls != 1 || metadataReached {
		t.Fatalf("directory sync failure reached metadata publication: result=%+v err=%v sync calls=%d metadata reached=%t", registered, err, syncCalls, metadataReached)
	}
	if err := store.Workspace.WithVerified(context.Background(), worker, func(ws *os.Root, _ Snapshot) error {
		snapshot, err := readTaskSnapshot(ws)
		if err != nil {
			return err
		}
		if _, exists := snapshot.Tasks[spec.ChildID]; exists {
			t.Fatal("metadata refers to a child whose directory sync failed")
		}
		intent, err := readTaskIntent(ws)
		if err != nil || intent == nil || intent.TaskID != spec.ChildID {
			t.Fatalf("registration intent was not retained: %+v %v", intent, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(store.LogbookRoot, taskBodiesName, spec.ChildID)); err != nil {
		t.Fatalf("new child directory was not created before sync: %v", err)
	}
	fresh := TaskStore{Workspace: store.Workspace, LogbookRoot: store.LogbookRoot}
	result, err := fresh.ReconcileRegistration(context.Background(), worker, spec.ChildID, issued.Record.Revision)
	if err != nil || result.Outcome != "aborted" || result.Pending {
		t.Fatalf("failed parent sync did not reconcile as aborted: %+v %v", result, err)
	}
}
