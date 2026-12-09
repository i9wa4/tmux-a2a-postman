package githubsync

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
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

// saveState writes a temporary file, syncs it, renames it into place and syncs
// the directory.
func saveState(path string, st State) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(name, path); err != nil {
		cleanup()
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}
