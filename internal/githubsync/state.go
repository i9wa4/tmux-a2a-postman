package githubsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// State is the only local record for one Issue. Message-to-comment
// correspondence lives here, never in a visible comment.
type State struct {
	Version           int               `json:"version"`
	Initialized       bool              `json:"initialized"`
	LastSeenID        int64             `json:"last_seen_id"`
	LastSeenCreatedAt string            `json:"last_seen_created_at,omitempty"`
	ETag              string            `json:"etag,omitempty"`
	ETagURL           string            `json:"etag_url,omitempty"`
	ETagFull          bool              `json:"etag_full,omitempty"`
	NotBefore         string            `json:"not_before,omitempty"`
	FirstRunAt        string            `json:"first_run_at,omitempty"`
	Delivered         map[string]bool   `json:"delivered"`
	Unposted          map[string]bool   `json:"unposted"`
	Posted            map[string]int64  `json:"posted"`
	Pending           map[string]string `json:"pending"`
}

func newState() State {
	return State{Version: 1, Delivered: map[string]bool{}, Unposted: map[string]bool{}, Posted: map[string]int64{}, Pending: map[string]string{}}
}

// lockState takes the per-Issue lock; the returned func releases it.
func lockState(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("another github-sync owns this Issue's state")
		}
		return nil, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}

func loadState(path string) (State, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return newState(), nil
	}
	if err != nil {
		return State{}, err
	}
	st := newState()
	if err := json.Unmarshal(raw, &st); err != nil || st.Version != 1 {
		return State{}, errors.New("github-sync state file is unreadable; inspect it, do not delete it blindly")
	}
	if st.Delivered == nil {
		st.Delivered = map[string]bool{}
	}
	if st.Unposted == nil {
		st.Unposted = map[string]bool{}
	}
	if st.Posted == nil {
		st.Posted = map[string]int64{}
	}
	if st.Pending == nil {
		st.Pending = map[string]string{}
	}
	return st, nil
}

// saveState writes the state file atomically.
func saveState(path string, st State) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(raw, '\n'))
}

// writeAtomic writes a temporary file, syncs it, renames it into place and
// syncs the directory. The file is private (0600).
func writeAtomic(path string, raw []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	err = tmp.Chmod(0o600)
	if err == nil {
		_, err = tmp.Write(raw)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		_ = os.Remove(name)
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}

type claim struct {
	Version  int    `json:"version"`
	IssueURL string `json:"issue_url"`
	// ClaimedAt is when the claim file was created. Claim files written before
	// it existed lack it; ReadClaim then uses the file's modification time.
	ClaimedAt string `json:"claimed_at,omitempty"`
}

// claimBinding makes the first Issue run on a binding its only Issue. A later
// run with another Issue is refused; the same Issue continues. There is no
// release step: removing the claim file switches Issues.
func claimBinding(path string, issue Issue, now time.Time) error {
	unlock, err := lockState(path)
	if err != nil {
		return err
	}
	defer unlock()
	held, at, err := ReadClaim(path)
	if errors.Is(err, os.ErrNotExist) {
		out, err := json.MarshalIndent(claim{Version: 1, IssueURL: issue.URL(), ClaimedAt: now.UTC().Format(time.RFC3339Nano)}, "", "  ")
		if err != nil {
			return err
		}
		return writeAtomic(path, append(out, '\n'))
	}
	if err != nil {
		return err
	}
	if held != issue.URL() {
		return fmt.Errorf("this interface binding is claimed by %s; github-sync will not run for %s (to switch Issues, remove the claim file %s)", held, issue.URL(), path)
	}
	// An older claim file lacks claimed_at. The same Issue's run records it,
	// using the time ReadClaim derived from the file, not now, so the cutoff
	// does not move.
	if raw, err := os.ReadFile(path); err == nil && !strings.Contains(string(raw), `"claimed_at"`) {
		out, err := json.MarshalIndent(claim{Version: 1, IssueURL: held, ClaimedAt: at.UTC().Format(time.RFC3339Nano)}, "", "  ")
		if err != nil {
			return err
		}
		return writeAtomic(path, append(out, '\n'))
	}
	return nil
}

// ReadClaim returns the Issue URL an external binding is claimed by and when
// the claim was made. It returns an error wrapping os.ErrNotExist when no
// Issue has claimed it yet; it never writes. A claim file without claimed_at
// (written by an earlier version) reports its modification time: the file is
// written once, and the claim writer adds claimed_at from that time on the
// next run for the same Issue, so a later touch can only make the time later,
// which means fewer messages posted, never more.
func ReadClaim(path string) (string, time.Time, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", time.Time{}, err
	}
	unreadable := fmt.Errorf("the binding claim file %s is unreadable; inspect it, do not delete it blindly", path)
	var held claim
	if err := json.Unmarshal(raw, &held); err != nil || held.Version != 1 || held.IssueURL == "" {
		return "", time.Time{}, unreadable
	}
	if held.ClaimedAt != "" {
		at, err := time.Parse(time.RFC3339Nano, held.ClaimedAt)
		if err != nil {
			return "", time.Time{}, unreadable
		}
		return held.IssueURL, at, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", time.Time{}, err
	}
	return held.IssueURL, info.ModTime(), nil
}
