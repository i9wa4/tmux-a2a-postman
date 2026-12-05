package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"syscall"
	"time"

	"github.com/i9wa4/tmux-a2a-postman/internal/binding"
)

const (
	taskSnapshotName = "tasks.json"
	taskIntentName   = "task-intent.json"
	taskBodiesName   = "task-bodies"
	maxTaskSnapshot  = 16 << 20
)

var (
	ErrTaskUnauthorized        = errors.New("task actor is not the current assignee")
	ErrTaskStale               = errors.New("task revision is stale")
	ErrTaskInconsistent        = errors.New("task record is inconsistent")
	ErrTaskNeedsReconciliation = errors.New("task intent needs reconciliation")
	ErrTaskAlreadyExists       = errors.New("task ID is already registered")
)

// TaskStore composes the existing verified workspace lock with an independently
// verified Logbook root for internal task body, grant, and registration operations.
type TaskStore struct {
	Workspace        Store
	LogbookRoot      string
	checkpoint       func(string) error                  // deterministic interruption points for tests
	writeIntentBytes func(*os.File, []byte) (int, error) // partial temp writes in tests
	syncBodyParent   func(*os.Root) error                // injected directory sync failure in tests
}

type TaskBodyRef struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// TaskGrant remains an acceptor-issued fact after a parent body edit. Its
// parent revision and digest then fail current-grant eligibility checks.
type TaskGrant struct {
	Issuer           string `json:"issuer"`
	IssuerRole       string `json:"issuer_role"`
	Workspace        string `json:"workspace"`
	ParentID         string `json:"parent_id"`
	ParentRevision   uint64 `json:"parent_revision"`
	ParentBodySHA256 string `json:"parent_body_sha256"`
	ChildID          string `json:"child_id"`
	ChildBodySHA256  string `json:"child_body_sha256"`
	Assignee         string `json:"assignee"`
	Acceptor         string `json:"acceptor"`
}

// CurrentFor reports eligibility from the committed parent revision and body.
// Historical grants remain recorded when either value changes.
func (g TaskGrant) CurrentFor(parent TaskRecord) bool {
	return g.ParentID == parent.ID && g.ParentRevision == parent.Revision && g.ParentBodySHA256 == parent.Body.SHA256
}

type TaskRecord struct {
	ID                 string      `json:"id"`
	ParentID           string      `json:"parent_id,omitempty"`
	Revision           uint64      `json:"revision"`
	Lifecycle          string      `json:"lifecycle"`
	Assignee           string      `json:"assignee"`
	Acceptor           string      `json:"acceptor"`
	Body               TaskBodyRef `json:"body"`
	EligibleSubmission *uint64     `json:"eligible_submission,omitempty"`
	Grants             []TaskGrant `json:"grants,omitempty"`
	LastOperationID    string      `json:"last_operation_id"`
	UpdatedAt          time.Time   `json:"updated_at"`
}

type TaskInspection struct {
	Record        TaskRecord
	Body          []byte
	PendingIntent bool
}

type TaskUpdateResult struct {
	Record      TaskRecord
	OperationID string
	Committed   bool
	Pending     bool
}

// TaskReconcileResult reports the visible outcome of one durable intent. Pending
// means the intent still blocks subsequent writers, even for a known outcome.
type TaskReconcileResult struct {
	TaskID           string
	OperationID      string
	ExpectedRevision uint64
	TargetRevision   uint64
	Outcome          string
	Pending          bool
}

type taskSnapshot struct {
	Version int                   `json:"version"`
	Tasks   map[string]TaskRecord `json:"tasks"`
}

type taskIntent struct {
	Version        int         `json:"version"`
	Kind           string      `json:"kind,omitempty"`
	TaskID         string      `json:"task_id"`
	ParentID       string      `json:"parent_id,omitempty"`
	OperationID    string      `json:"operation_id"`
	Expected       uint64      `json:"expected_revision"`
	Target         uint64      `json:"target_revision"`
	ExpectedSHA256 string      `json:"expected_record_sha256"`
	TargetSHA256   string      `json:"target_record_sha256"`
	Body           TaskBodyRef `json:"body"`
}

// UpdateBody changes exactly one existing open task. The caller supplies only
// the task ID, expected revision and authored text; authority and operation ID
// come from fresh runtime evidence and the store, respectively.
func (s TaskStore) UpdateBody(ctx context.Context, rt Runtime, id string, expected uint64, body []byte) (TaskUpdateResult, error) {
	var result TaskUpdateResult
	if !validTaskOperationID(id) || expected == 0 || !validTaskBody(body) {
		return result, errors.New("invalid task body update request")
	}
	err := s.Workspace.WithVerified(ctx, rt, func(ws *os.Root, actor Snapshot) error {
		current, err := readTaskSnapshot(ws)
		if err != nil {
			return err
		}
		if pending, err := readTaskIntent(ws); err != nil {
			return err
		} else if pending != nil {
			return ErrTaskNeedsReconciliation
		}
		record, ok := current.Tasks[id]
		if !ok || !validTaskRecord(id, record) {
			return ErrTaskInconsistent
		}
		if err := verifyTaskBodyEditor(actor, record); err != nil {
			return err
		}
		if record.Revision != expected {
			return ErrTaskStale
		}
		if record.Lifecycle != "open" {
			return errors.New("closed task cannot update its body")
		}
		bodyRoot, err := s.openTaskBodyDir(id)
		if err != nil {
			return err
		}
		defer func() { _ = bodyRoot.Close() }()
		prior, err := readTaskBodyReference(bodyRoot, id, record.Body)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrTaskInconsistent, err)
		}
		if bytes.Equal(prior, body) {
			result.Record = record
			return nil
		}
		if record.Revision == ^uint64(0) {
			return errors.New("task revision exhausted")
		}
		opID, err := newTaskOperationID()
		if err != nil {
			return err
		}
		digestBytes := sha256.Sum256(body)
		digest := hex.EncodeToString(digestBytes[:])
		bodyName := opID + "-" + digest + ".md"
		candidate := record
		candidate.Revision++
		candidate.Body = TaskBodyRef{Path: taskBodyPath(id, bodyName), SHA256: digest}
		candidate.EligibleSubmission = nil
		candidate.LastOperationID = opID
		candidate.UpdatedAt = time.Now().UTC()
		next := taskSnapshot{Version: current.Version, Tasks: make(map[string]TaskRecord, len(current.Tasks))}
		for key, saved := range current.Tasks {
			next.Tasks[key] = saved
		}
		next.Tasks[id] = candidate
		encoded, err := encodeTaskSnapshot(next)
		if err != nil {
			return err
		}
		expectedDigest, err := taskRecordSHA256(record)
		if err != nil {
			return err
		}
		targetDigest, err := taskRecordSHA256(candidate)
		if err != nil {
			return err
		}
		intent := taskIntent{
			Version: 1, TaskID: id, OperationID: opID,
			Expected: expected, Target: candidate.Revision,
			ExpectedSHA256: expectedDigest, TargetSHA256: targetDigest, Body: candidate.Body,
		}
		intentBytes, err := json.Marshal(intent)
		if err != nil || len(intentBytes)+1 > 64*1024 {
			return errors.New("task intent exceeds 64 KiB")
		}
		result.OperationID = opID
		// Publication can be uncertain after rename or directory sync errors.
		result.Pending = true
		if err := s.persistIntent(ws, append(intentBytes, '\n')); err != nil {
			return fmt.Errorf("%w: intent write: %v", ErrUnknown, err)
		}
		if err := s.at("intent-durable"); err != nil {
			return fmt.Errorf("%w: %v", ErrUnknown, err)
		}
		if _, _, err := writeTaskBodyRevision(bodyRoot, opID, body); err != nil {
			return fmt.Errorf("%w: body write: %v", ErrUnknown, err)
		}
		if err := s.at("body-durable"); err != nil {
			return fmt.Errorf("%w: %v", ErrUnknown, err)
		}
		if err := writeTaskSnapshot(ws, encoded, s.at); err != nil {
			return fmt.Errorf("%w: metadata replacement: %v", ErrUnknown, err)
		}
		result.Record = candidate
		result.Committed = true
		if err := s.at("metadata-committed"); err != nil {
			return fmt.Errorf("committed; intent cleanup deferred: %w", err)
		}
		if err := s.clearTaskIntent(ws, intent, append(intentBytes, '\n')); err != nil {
			return fmt.Errorf("committed; intent cleanup uncertain: %w", err)
		}
		result.Pending = false
		return nil
	})
	return result, err
}

// ReconcileBody classifies a pending body intent under fresh verified authority.
// It makes no metadata transition: it only proves a visible committed or
// aborted outcome and durably removes the intent after that proof.
func (s TaskStore) ReconcileBody(ctx context.Context, rt Runtime, id string, expected uint64) (TaskReconcileResult, error) {
	return s.reconcileExisting(ctx, rt, id, expected, "")
}

// ReconcileGrants classifies an acceptor-issued grant replacement after restart.
func (s TaskStore) ReconcileGrants(ctx context.Context, rt Runtime, id string, expected uint64) (TaskReconcileResult, error) {
	return s.reconcileExisting(ctx, rt, id, expected, "grant")
}

func (s TaskStore) reconcileExisting(ctx context.Context, rt Runtime, id string, expected uint64, kind string) (TaskReconcileResult, error) {
	var result TaskReconcileResult
	if !validTaskOperationID(id) || expected == 0 {
		return result, errors.New("invalid task reconciliation request")
	}
	err := s.Workspace.WithVerified(ctx, rt, func(ws *os.Root, actor Snapshot) error {
		intent, err := readTaskIntent(ws)
		if err != nil {
			return err
		}
		if intent == nil {
			return ErrTaskNeedsReconciliation
		}
		result = TaskReconcileResult{
			TaskID: intent.TaskID, OperationID: intent.OperationID,
			ExpectedRevision: intent.Expected, TargetRevision: intent.Target,
			Outcome: "unknown", Pending: true,
		}
		if intent.TaskID != id || intent.Expected != expected || intent.Kind != kind {
			return ErrTaskStale
		}
		snapshot, err := readTaskSnapshot(ws)
		if err != nil {
			return fmt.Errorf("%w: read task snapshot: %v", ErrUnknown, err)
		}
		record, ok := snapshot.Tasks[id]
		if !ok || !validTaskRecord(id, record) {
			return ErrTaskInconsistent
		}
		if kind == "grant" {
			if err := verifyTaskAcceptor(actor, record); err != nil {
				return err
			}
		} else if err := verifyTaskBodyEditor(actor, record); err != nil {
			return err
		}
		if err := syncDirectory(ws); err != nil {
			return fmt.Errorf("%w: sync task metadata: %v", ErrUnknown, err)
		}
		digest, err := taskRecordSHA256(record)
		if err != nil {
			return fmt.Errorf("%w: hash task record: %v", ErrUnknown, err)
		}
		bodyRoot, err := s.openTaskBodyDir(id)
		if err != nil {
			return fmt.Errorf("%w: open task body: %v", ErrUnknown, err)
		}
		defer func() { _ = bodyRoot.Close() }()
		switch {
		case digest == intent.TargetSHA256 && record.Revision == intent.Target &&
			record.LastOperationID == intent.OperationID && record.Body == intent.Body:
			result.Outcome = "committed"
		case digest == intent.ExpectedSHA256 && record.Revision == intent.Expected:
			result.Outcome = "aborted"
		default:
			return ErrTaskInconsistent
		}
		if _, err := readTaskBodyReference(bodyRoot, id, record.Body); err != nil {
			result.Outcome = "unknown"
			return fmt.Errorf("%w: committed body verification: %v", ErrUnknown, err)
		}
		encoded, err := json.Marshal(intent)
		if err != nil {
			result.Outcome = "unknown"
			return fmt.Errorf("%w: encode task intent: %v", ErrUnknown, err)
		}
		if err := s.clearTaskIntent(ws, *intent, append(encoded, '\n')); err != nil {
			return fmt.Errorf("%w: task intent cleanup: %v", ErrUnknown, err)
		}
		result.Pending = false
		return nil
	})
	return result, err
}

// clearTaskIntent restores the exact intent if cleanup durability is uncertain.
// A fresh store then continues to block writers while reconciliation retries.
func (s TaskStore) clearTaskIntent(ws *os.Root, intent taskIntent, encoded []byte) error {
	if err := ws.Remove(taskIntentName); err != nil {
		return err // the original intent remains authoritative
	}
	var cleanupErr error
	if err := s.at("intent-cleanup-dir-sync"); err != nil {
		cleanupErr = err
	} else {
		cleanupErr = syncDirectory(ws)
	}
	if cleanupErr == nil {
		return nil
	}
	// Removal may have reached disk despite sync failure. Restore an intent
	// before releasing the workspace lock, including after process restart.
	if err := s.persistIntent(ws, encoded); err != nil {
		return fmt.Errorf("cleanup sync failed (%v); intent restoration failed: %w", cleanupErr, err)
	}
	confirmed, err := readTaskIntent(ws)
	if err != nil || confirmed == nil || *confirmed != intent {
		return fmt.Errorf("cleanup sync failed (%v); restored intent not verifiable: %w", cleanupErr, ErrTaskInconsistent)
	}
	return cleanupErr
}

// Inspect uses the same read model as future list/board operations. It never
// creates a task record, repairs an intent or regenerates a projection.
func (s TaskStore) Inspect(ctx context.Context, rt Runtime, id string) (TaskInspection, error) {
	var result TaskInspection
	if !validTaskOperationID(id) {
		return result, errors.New("invalid task ID")
	}
	err := s.Workspace.withView(ctx, rt, func(ws *os.Root, _ Snapshot) error {
		snapshot, err := readTaskSnapshot(ws)
		if err != nil {
			return err
		}
		intent, err := readTaskIntent(ws)
		if err != nil {
			return err
		}
		if intent != nil {
			current, ok := snapshot.Tasks[intent.TaskID]
			if intent.Kind == "register" && !ok {
				parent, exists := snapshot.Tasks[intent.ParentID]
				if !exists || parent.Revision != intent.Expected {
					return ErrTaskInconsistent
				}
				digest, err := taskRecordSHA256(parent)
				if err != nil || digest != intent.ExpectedSHA256 {
					return ErrTaskInconsistent
				}
			} else {
				if !ok {
					return ErrTaskInconsistent
				}
				digest, err := taskRecordSHA256(current)
				if err != nil {
					return err
				}
				if digest == intent.TargetSHA256 && current.Revision == intent.Target && current.LastOperationID == intent.OperationID {
					if id == intent.TaskID {
						return ErrUnknown // visible target has not had its directory sync confirmed
					}
					// An unrelated committed record remains readable during recovery.
				} else if intent.Kind == "register" || digest != intent.ExpectedSHA256 || current.Revision != intent.Expected {
					return ErrTaskInconsistent
				}
			}
			result.PendingIntent = true
		}
		record, ok := snapshot.Tasks[id]
		if !ok || !validTaskRecord(id, record) {
			return ErrTaskInconsistent
		}
		bodyRoot, err := s.openTaskBodyDir(id)
		if err != nil {
			return err
		}
		defer func() { _ = bodyRoot.Close() }()
		body, err := readTaskBodyReference(bodyRoot, id, record.Body)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrTaskInconsistent, err)
		}
		result.Record, result.Body = record, body
		return nil
	})
	return result, err
}

func verifyTaskBodyEditor(actor Snapshot, record TaskRecord) error {
	if actor.Caller.Role != record.Assignee || record.Assignee == record.Acceptor {
		return ErrTaskUnauthorized
	}
	for _, current := range actor.Bindings {
		if current.Role == record.Assignee && current == actor.Caller {
			return nil
		}
	}
	return ErrTaskUnauthorized
}

func (s TaskStore) at(point string) error {
	if s.checkpoint != nil {
		return s.checkpoint(point)
	}
	return nil
}

// persistIntent never writes partial bytes at the authoritative name. The
// temp is unreferenced until a synced rename makes a complete v1 intent visible.
func (s TaskStore) persistIntent(root *os.Root, encoded []byte) error {
	temp, err := randomName()
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(temp) }()
	file, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	var n int
	if s.writeIntentBytes != nil {
		n, err = s.writeIntentBytes(file, encoded)
	} else {
		n, err = file.Write(encoded)
	}
	if err == nil && n != len(encoded) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := s.at("intent-temp-durable"); err != nil {
		return err
	}
	if err := root.Rename(temp, taskIntentName); err != nil {
		return err
	}
	if err := s.at("intent-renamed"); err != nil {
		return err
	}
	return syncDirectory(root)
}

func (s TaskStore) openTaskBodyDir(id string) (*os.Root, error) {
	return s.taskBodyDir(id, false)
}

func (s TaskStore) taskBodyDir(id string, create bool) (*os.Root, error) {
	if !filepath.IsAbs(s.LogbookRoot) || filepath.Clean(s.LogbookRoot) != s.LogbookRoot || !validTaskOperationID(id) {
		return nil, ErrUnknown
	}
	before, err := os.Lstat(s.LogbookRoot)
	if err != nil || !stateRootInfo(before) {
		return nil, ErrUnknown
	}
	root, err := os.OpenRoot(s.LogbookRoot)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		return nil, ErrUnknown
	}
	tasks, err := privateDir(root, taskBodiesName, false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tasks.Close() }()
	body, err := privateDir(tasks, id, create)
	if err != nil {
		return nil, err
	}
	if create {
		sync := s.syncBodyParent
		if sync == nil {
			sync = syncDirectory
		}
		if err := sync(tasks); err != nil {
			_ = body.Close()
			return nil, err
		}
	}
	return body, nil
}

func taskBodyPath(id, name string) string { return path.Join(taskBodiesName, id, name) }

func readTaskBodyReference(root *os.Root, id string, ref TaskBodyRef) ([]byte, error) {
	name := path.Base(ref.Path)
	if ref.Path != taskBodyPath(id, name) {
		return nil, ErrTaskInconsistent
	}
	return readTaskBodyRevision(root, name, ref.SHA256)
}

func validTaskRecord(id string, rec TaskRecord) bool {
	if rec.ID != id || !validTaskOperationID(id) || rec.Revision == 0 ||
		(rec.ParentID != "" && (!validTaskOperationID(rec.ParentID) || rec.ParentID == id)) ||
		(rec.Lifecycle != "open" && rec.Lifecycle != "closed") ||
		!binding.ValidateNodeName(rec.Assignee) || !binding.ValidateNodeName(rec.Acceptor) ||
		rec.Assignee == rec.Acceptor || rec.UpdatedAt.IsZero() || !validTaskOperationID(rec.LastOperationID) {
		return false
	}
	name := path.Base(rec.Body.Path)
	return rec.Body.Path == taskBodyPath(id, name) && validTaskBodyName(name, rec.Body.SHA256)
}

func taskRecordSHA256(record TaskRecord) (string, error) {
	encoded, err := json.Marshal(record)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func encodeTaskSnapshot(snapshot taskSnapshot) ([]byte, error) {
	if snapshot.Version != 1 || snapshot.Tasks == nil {
		return nil, ErrTaskInconsistent
	}
	for id, rec := range snapshot.Tasks {
		if !validTaskRecord(id, rec) {
			return nil, ErrTaskInconsistent
		}
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	encoded = append(encoded, '\n')
	if len(encoded) > maxTaskSnapshot {
		return nil, errors.New("task snapshot exceeds 16 MiB")
	}
	return encoded, nil
}

func readTaskSnapshot(root *os.Root) (taskSnapshot, error) {
	var snapshot taskSnapshot
	f, err := root.OpenFile(taskSnapshotName, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return snapshot, err
	}
	defer func() { _ = f.Close() }()
	before, err := f.Stat()
	if err != nil || !privateInfo(before, false) || before.Size() < 1 || before.Size() > maxTaskSnapshot {
		return snapshot, ErrTaskInconsistent
	}
	data, err := io.ReadAll(io.LimitReader(f, maxTaskSnapshot+1))
	if err != nil || len(data) > maxTaskSnapshot {
		return snapshot, ErrTaskInconsistent
	}
	after, err := f.Stat()
	if err != nil {
		return snapshot, err
	}
	pathInfo, err := root.Lstat(taskSnapshotName)
	if err != nil || !os.SameFile(before, pathInfo) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return snapshot, ErrTaskInconsistent
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&snapshot) != nil || decoder.Decode(new(any)) != io.EOF {
		return taskSnapshot{}, ErrTaskInconsistent
	}
	if _, err := encodeTaskSnapshot(snapshot); err != nil {
		return taskSnapshot{}, fmt.Errorf("%w: %v", ErrTaskInconsistent, err)
	}
	return snapshot, nil
}

func writeTaskSnapshot(root *os.Root, encoded []byte, checkpoint func(string) error) error {
	temp, err := randomName()
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(temp) }()
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(encoded)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if checkpoint != nil {
		if err := checkpoint("metadata-temp-durable"); err != nil {
			return err
		}
	}
	if err := root.Rename(temp, taskSnapshotName); err != nil {
		return err
	}
	if checkpoint != nil {
		if err := checkpoint("metadata-renamed"); err != nil {
			return err
		}
	}
	return syncDirectory(root)
}

func readTaskIntent(root *os.Root) (*taskIntent, error) {
	var intent taskIntent
	if err := readJSON(root, taskIntentName, &intent); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: unreadable task intent: %v", ErrTaskInconsistent, err)
	}
	if intent.Version != 1 || !validTaskOperationID(intent.TaskID) || !validTaskOperationID(intent.OperationID) ||
		intent.Expected == 0 ||
		!validTaskBodyName(path.Base(intent.Body.Path), intent.Body.SHA256) ||
		intent.Body.Path != taskBodyPath(intent.TaskID, path.Base(intent.Body.Path)) ||
		!validSHA256(intent.ExpectedSHA256) || !validSHA256(intent.TargetSHA256) {
		return nil, ErrTaskInconsistent
	}
	switch intent.Kind {
	case "", "grant":
		if intent.ParentID != "" || intent.Expected == ^uint64(0) || intent.Target != intent.Expected+1 {
			return nil, ErrTaskInconsistent
		}
	case "register":
		if !validTaskOperationID(intent.ParentID) || intent.ParentID == intent.TaskID || intent.Target != 1 {
			return nil, ErrTaskInconsistent
		}
	default:
		return nil, ErrTaskInconsistent
	}
	return &intent, nil
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && hex.EncodeToString(decoded) == value
}

func newTaskOperationID() (string, error) {
	name, err := randomName()
	if err != nil {
		return "", err
	}
	return "op-" + name[len(".new-"):], nil
}
