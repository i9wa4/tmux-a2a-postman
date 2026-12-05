package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/i9wa4/tmux-a2a-postman/internal/binding"
)

// TaskGrantSpec contains only the exact child scope chosen by the acceptor.
// Issuer, workspace, parent revision and parent body are captured under lock.
type TaskGrantSpec struct {
	ChildID         string
	ChildBodySHA256 string
	Assignee        string
	Acceptor        string
}

func verifyTaskAcceptor(actor Snapshot, record TaskRecord) error {
	if actor.Caller.Role != record.Acceptor || record.Assignee == record.Acceptor {
		return ErrTaskUnauthorized
	}
	for _, current := range actor.Bindings {
		if current.Role == record.Acceptor && current == actor.Caller {
			return nil
		}
	}
	return ErrTaskUnauthorized
}

func validTaskGrantSpec(spec TaskGrantSpec) bool {
	return validTaskOperationID(spec.ChildID) && validSHA256(spec.ChildBodySHA256) &&
		binding.ValidateNodeName(spec.Assignee) && binding.ValidateNodeName(spec.Acceptor) &&
		spec.Assignee != spec.Acceptor
}

func verifyCurrentChildGrant(parent TaskRecord, workspace, childID, bodyDigest, assignee, acceptor string) error {
	found := false
	for _, grant := range parent.Grants {
		if grant.CurrentFor(parent) && grant.Issuer == parent.Acceptor && grant.IssuerRole == parent.Acceptor &&
			grant.Workspace == workspace && grant.ParentID == parent.ID && grant.ChildID == childID &&
			grant.ChildBodySHA256 == bodyDigest && grant.Assignee == assignee && grant.Acceptor == acceptor {
			if found {
				return ErrTaskInconsistent
			}
			found = true
		}
	}
	if !found {
		return ErrTaskUnauthorized
	}
	return nil
}

// IssueGrants appends one set of acceptor-issued child scopes. An empty set
// revokes the current set by advancing the parent revision; historical grants
// remain in metadata and become ineligible at the new revision.
func (s TaskStore) IssueGrants(ctx context.Context, rt Runtime, parentID string, expected uint64, specs []TaskGrantSpec) (TaskUpdateResult, error) {
	var result TaskUpdateResult
	if !validTaskOperationID(parentID) || expected == 0 || len(specs) > 1024 {
		return result, errors.New("invalid task grant request")
	}
	seen := make(map[string]bool, len(specs))
	for _, spec := range specs {
		if !validTaskGrantSpec(spec) || spec.ChildID == parentID || seen[spec.ChildID] {
			return result, errors.New("invalid or duplicate child grant scope")
		}
		seen[spec.ChildID] = true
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
		parent, ok := current.Tasks[parentID]
		if !ok || !validTaskRecord(parentID, parent) {
			return ErrTaskInconsistent
		}
		if err := verifyTaskAcceptor(actor, parent); err != nil {
			return err
		}
		if parent.Revision != expected {
			return ErrTaskStale
		}
		if parent.Lifecycle != "open" {
			return errors.New("closed parent cannot issue child grants")
		}
		for _, spec := range specs {
			if _, exists := current.Tasks[spec.ChildID]; exists {
				return ErrTaskAlreadyExists
			}
		}
		bodyRoot, err := s.openTaskBodyDir(parentID)
		if err != nil {
			return err
		}
		defer func() { _ = bodyRoot.Close() }()
		if _, err := readTaskBodyReference(bodyRoot, parentID, parent.Body); err != nil {
			return fmt.Errorf("%w: parent body: %v", ErrTaskInconsistent, err)
		}
		currentGrant := false
		for _, grant := range parent.Grants {
			if grant.CurrentFor(parent) && grant.Issuer == parent.Acceptor && grant.IssuerRole == parent.Acceptor && grant.Workspace == actor.Root {
				currentGrant = true
				break
			}
		}
		if len(specs) == 0 && !currentGrant {
			result.Record = parent
			return nil
		}
		if parent.Revision == ^uint64(0) {
			return errors.New("task revision exhausted")
		}
		opID, err := newTaskOperationID()
		if err != nil {
			return err
		}
		candidate := parent
		candidate.Revision++
		candidate.LastOperationID = opID
		candidate.UpdatedAt = time.Now().UTC()
		candidate.EligibleSubmission = nil
		candidate.Grants = append([]TaskGrant(nil), parent.Grants...)
		for _, spec := range specs {
			candidate.Grants = append(candidate.Grants, TaskGrant{
				Issuer: actor.Caller.Role, IssuerRole: actor.Caller.Role, Workspace: actor.Root,
				ParentID: parentID, ParentRevision: candidate.Revision, ParentBodySHA256: parent.Body.SHA256,
				ChildID: spec.ChildID, ChildBodySHA256: spec.ChildBodySHA256,
				Assignee: spec.Assignee, Acceptor: spec.Acceptor,
			})
		}
		next := taskSnapshot{Version: current.Version, Tasks: make(map[string]TaskRecord, len(current.Tasks))}
		for key, value := range current.Tasks {
			next.Tasks[key] = value
		}
		next.Tasks[parentID] = candidate
		encoded, err := encodeTaskSnapshot(next)
		if err != nil {
			return err
		}
		expectedDigest, err := taskRecordSHA256(parent)
		if err != nil {
			return err
		}
		targetDigest, err := taskRecordSHA256(candidate)
		if err != nil {
			return err
		}
		intent := taskIntent{
			Version: 1, Kind: "grant", TaskID: parentID, OperationID: opID,
			Expected: expected, Target: candidate.Revision, ExpectedSHA256: expectedDigest,
			TargetSHA256: targetDigest, Body: candidate.Body,
		}
		intentBytes, err := encodeTaskIntent(intent)
		if err != nil {
			return err
		}
		result.OperationID, result.Pending = opID, true
		if err := s.persistIntent(ws, intentBytes); err != nil {
			return fmt.Errorf("%w: grant intent: %v", ErrUnknown, err)
		}
		if err := s.at("grant-intent-durable"); err != nil {
			return fmt.Errorf("%w: %v", ErrUnknown, err)
		}
		if err := writeTaskSnapshot(ws, encoded, s.at); err != nil {
			return fmt.Errorf("%w: grant metadata: %v", ErrUnknown, err)
		}
		result.Record, result.Committed = candidate, true
		if err := s.at("grant-metadata-committed"); err != nil {
			return fmt.Errorf("committed; grant intent cleanup deferred: %w", err)
		}
		if err := s.clearTaskIntent(ws, intent, intentBytes); err != nil {
			return fmt.Errorf("committed; grant intent cleanup uncertain: %w", err)
		}
		result.Pending = false
		return nil
	})
	return result, err
}

// RegisterChild creates exactly one child from a current, exact-scope grant.
// Top-level creation has no entry point until a trusted human receipt exists.
func (s TaskStore) RegisterChild(ctx context.Context, rt Runtime, parentID string, parentRevision uint64, childID string, body []byte, assignee, acceptor string) (TaskUpdateResult, error) {
	var result TaskUpdateResult
	if !validTaskOperationID(parentID) || !validTaskOperationID(childID) || parentID == childID ||
		parentRevision == 0 || !validTaskBody(body) ||
		!binding.ValidateNodeName(assignee) || !binding.ValidateNodeName(acceptor) || assignee == acceptor {
		return result, errors.New("invalid child registration request")
	}
	bodyHash := sha256.Sum256(body)
	bodyDigest := hex.EncodeToString(bodyHash[:])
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
		if _, exists := current.Tasks[childID]; exists {
			return ErrTaskAlreadyExists
		}
		parent, ok := current.Tasks[parentID]
		if !ok || !validTaskRecord(parentID, parent) {
			return ErrTaskInconsistent
		}
		if err := verifyTaskBodyEditor(actor, parent); err != nil {
			return err
		}
		if parent.Revision != parentRevision {
			return ErrTaskStale
		}
		if parent.Lifecycle != "open" {
			return errors.New("closed parent cannot register child")
		}
		if err := verifyCurrentChildGrant(parent, actor.Root, childID, bodyDigest, assignee, acceptor); err != nil {
			return err
		}
		parentRoot, err := s.openTaskBodyDir(parentID)
		if err != nil {
			return err
		}
		defer func() { _ = parentRoot.Close() }()
		if _, err := readTaskBodyReference(parentRoot, parentID, parent.Body); err != nil {
			return fmt.Errorf("%w: parent body: %v", ErrTaskInconsistent, err)
		}
		opID, err := newTaskOperationID()
		if err != nil {
			return err
		}
		bodyName := opID + "-" + bodyDigest + ".md"
		child := TaskRecord{
			ID: childID, ParentID: parentID, Revision: 1, Lifecycle: "open", Assignee: assignee,
			Acceptor: acceptor, Body: TaskBodyRef{Path: taskBodyPath(childID, bodyName), SHA256: bodyDigest},
			LastOperationID: opID, UpdatedAt: time.Now().UTC(),
		}
		next := taskSnapshot{Version: current.Version, Tasks: make(map[string]TaskRecord, len(current.Tasks)+1)}
		for key, value := range current.Tasks {
			next.Tasks[key] = value
		}
		next.Tasks[childID] = child
		encoded, err := encodeTaskSnapshot(next)
		if err != nil {
			return err
		}
		parentDigest, err := taskRecordSHA256(parent)
		if err != nil {
			return err
		}
		childDigest, err := taskRecordSHA256(child)
		if err != nil {
			return err
		}
		intent := taskIntent{
			Version: 1, Kind: "register", TaskID: childID, ParentID: parentID,
			OperationID: opID, Expected: parentRevision, Target: 1,
			ExpectedSHA256: parentDigest, TargetSHA256: childDigest, Body: child.Body,
		}
		intentBytes, err := encodeTaskIntent(intent)
		if err != nil {
			return err
		}
		result.OperationID, result.Pending = opID, true
		if err := s.persistIntent(ws, intentBytes); err != nil {
			return fmt.Errorf("%w: registration intent: %v", ErrUnknown, err)
		}
		if err := s.at("registration-intent-durable"); err != nil {
			return fmt.Errorf("%w: %v", ErrUnknown, err)
		}
		childRoot, err := s.taskBodyDir(childID, true)
		if err != nil {
			return fmt.Errorf("%w: child body directory: %v", ErrUnknown, err)
		}
		defer func() { _ = childRoot.Close() }()
		if _, _, err := writeTaskBodyRevision(childRoot, opID, body); err != nil {
			return fmt.Errorf("%w: child body: %v", ErrUnknown, err)
		}
		if err := s.at("registration-body-durable"); err != nil {
			return fmt.Errorf("%w: %v", ErrUnknown, err)
		}
		if err := writeTaskSnapshot(ws, encoded, s.at); err != nil {
			return fmt.Errorf("%w: registration metadata: %v", ErrUnknown, err)
		}
		result.Record, result.Committed = child, true
		if err := s.at("registration-metadata-committed"); err != nil {
			return fmt.Errorf("committed; registration intent cleanup deferred: %w", err)
		}
		if err := s.clearTaskIntent(ws, intent, intentBytes); err != nil {
			return fmt.Errorf("committed; registration intent cleanup uncertain: %w", err)
		}
		result.Pending = false
		return nil
	})
	return result, err
}

// ReconcileRegistration proves a child creation or absence while the exact
// registration intent still blocks every shared metadata writer.
func (s TaskStore) ReconcileRegistration(ctx context.Context, rt Runtime, childID string, parentRevision uint64) (TaskReconcileResult, error) {
	var result TaskReconcileResult
	if !validTaskOperationID(childID) || parentRevision == 0 {
		return result, errors.New("invalid registration reconciliation request")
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
			ExpectedRevision: intent.Expected, TargetRevision: intent.Target, Outcome: "unknown", Pending: true,
		}
		if intent.Kind != "register" || intent.TaskID != childID || intent.Expected != parentRevision {
			return ErrTaskStale
		}
		snapshot, err := readTaskSnapshot(ws)
		if err != nil {
			return fmt.Errorf("%w: read registration snapshot: %v", ErrUnknown, err)
		}
		parent, ok := snapshot.Tasks[intent.ParentID]
		if !ok || !validTaskRecord(intent.ParentID, parent) {
			return ErrTaskInconsistent
		}
		if err := verifyTaskBodyEditor(actor, parent); err != nil {
			return err
		}
		if parent.Revision != intent.Expected {
			return ErrTaskInconsistent
		}
		parentDigest, err := taskRecordSHA256(parent)
		if err != nil || parentDigest != intent.ExpectedSHA256 {
			return ErrTaskInconsistent
		}
		if err := syncDirectory(ws); err != nil {
			return fmt.Errorf("%w: sync registration metadata: %v", ErrUnknown, err)
		}
		parentRoot, err := s.openTaskBodyDir(intent.ParentID)
		if err != nil {
			return fmt.Errorf("%w: open parent body: %v", ErrUnknown, err)
		}
		defer func() { _ = parentRoot.Close() }()
		if _, err := readTaskBodyReference(parentRoot, intent.ParentID, parent.Body); err != nil {
			return fmt.Errorf("%w: parent body: %v", ErrUnknown, err)
		}
		if child, exists := snapshot.Tasks[childID]; exists {
			digest, err := taskRecordSHA256(child)
			if err != nil || !validTaskRecord(childID, child) || digest != intent.TargetSHA256 ||
				child.ParentID != intent.ParentID || child.Revision != 1 || child.LastOperationID != intent.OperationID || child.Body != intent.Body {
				return ErrTaskInconsistent
			}
			if err := verifyCurrentChildGrant(parent, actor.Root, childID, child.Body.SHA256, child.Assignee, child.Acceptor); err != nil {
				return err
			}
			childRoot, err := s.openTaskBodyDir(childID)
			if err != nil {
				return fmt.Errorf("%w: open child body: %v", ErrUnknown, err)
			}
			defer func() { _ = childRoot.Close() }()
			if _, err := readTaskBodyReference(childRoot, childID, child.Body); err != nil {
				return fmt.Errorf("%w: child body: %v", ErrUnknown, err)
			}
			result.Outcome = "committed"
		} else {
			result.Outcome = "aborted"
		}
		encoded, err := encodeTaskIntent(*intent)
		if err != nil {
			result.Outcome = "unknown"
			return err
		}
		if err := s.clearTaskIntent(ws, *intent, encoded); err != nil {
			return fmt.Errorf("%w: registration cleanup: %v", ErrUnknown, err)
		}
		result.Pending = false
		return nil
	})
	return result, err
}

func encodeTaskIntent(intent taskIntent) ([]byte, error) {
	encoded, err := json.Marshal(intent)
	if err != nil || len(encoded)+1 > 64*1024 {
		return nil, errors.New("task intent exceeds 64 KiB")
	}
	return append(encoded, '\n'), nil
}
