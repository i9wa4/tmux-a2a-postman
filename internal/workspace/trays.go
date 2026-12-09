package workspace

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"time"
)

// Each role mailbox has two trays of empty slips beside inbox/, read/ and
// sent/. A slip is an empty file named by a message ID; mail never moves into
// a tray. Status counts the slips, so it never has to read read/ or sent/.
//
//   - to-reply/: one slip for each reply-required mail the role has claimed
//     and has not answered yet.
//   - awaiting-reply/: one slip for each reply-required mail the role sent
//     and has not had answered.
//
// Slips change only at the publish and archive steps that the send and claim
// journals already replay, and both changes are idempotent. The trays start
// empty on upgrade; a person-run refill rebuilds them from read/ and sent/.
const (
	trayToReply       = "to-reply"
	trayAwaitingReply = "awaiting-reply"
)

// slipRole reports whether a role has trays. The external transport role has
// no pane that could claim or answer mail, so it never holds slips.
func slipRole(role string) bool { return !strings.HasPrefix(role, "external-") }

// answeredIDs lists the request IDs a message answers.
func answeredIDs(msg Message) []string {
	var ids []string
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	add(msg.ReplyTo)
	for _, ref := range msg.Replies {
		add(ref.MessageID)
	}
	return ids
}

// addSlip creates an empty slip; an existing slip is left as it is.
func addSlip(ws *os.Root, role, tray, id string) error {
	if !messageID(id) {
		return errors.New("invalid slip message ID")
	}
	dir, err := mailBox(ws, role, tray)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	file, err := dir.OpenFile(id, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	switch {
	case errors.Is(err, os.ErrExist):
		return nil
	case err != nil:
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return syncDirectory(dir)
}

// removeSlips deletes the named slips that exist.
func removeSlips(ws *os.Root, role, tray string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	dir, err := mailBox(ws, role, tray)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	removed := false
	for _, id := range ids {
		if !messageID(id) {
			return errors.New("invalid slip message ID")
		}
		switch err := dir.Remove(id); {
		case err == nil:
			removed = true
		case errors.Is(err, os.ErrNotExist):
		default:
			return err
		}
	}
	if removed {
		return syncDirectory(dir)
	}
	return nil
}

// slipsAfterSend is the last step of publishing msg from its sender's side.
func slipsAfterSend(ws *os.Root, msg Message) error {
	if !slipRole(msg.From) {
		return nil
	}
	if msg.NeedsReply {
		if err := addSlip(ws, msg.From, trayAwaitingReply, msg.ID); err != nil {
			return err
		}
	}
	return removeSlips(ws, msg.From, trayToReply, answeredIDs(msg))
}

// slipsAfterClaim is the last step of archiving a claimed msg for its reader.
func slipsAfterClaim(ws *os.Root, msg Message) error {
	if !slipRole(msg.To) {
		return nil
	}
	if msg.NeedsReply {
		if err := addSlip(ws, msg.To, trayToReply, msg.ID); err != nil {
			return err
		}
	}
	return removeSlips(ws, msg.To, trayAwaitingReply, answeredIDs(msg))
}

// slipNames lists a tray's slips. A missing tray is empty, which is how every
// mailbox starts. Any entry that is not a message ID is reported rather than
// counted.
func slipNames(ctx context.Context, ws *os.Root, role, tray string) ([]string, error) {
	dir, err := openOwnBox(ws, role, tray)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	entries, err := statusEntries(ctx, dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !messageID(entry.Name()) {
			return nil, errors.New("unexpected tray entry")
		}
		names = append(names, entry.Name())
	}
	return names, nil
}

// readBoxPopTime is the last POP time: the directory time of read/, which
// every claim changes when it archives mail and writes its receipt. It costs
// one stat and a one-entry listing, and is nil when read/ is empty.
func readBoxPopTime(ws *os.Root, role string) (*string, error) {
	dir, err := openOwnBox(ws, role, "read")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	f, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if names, err := f.Readdirnames(1); len(names) == 0 {
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		return nil, nil
	}
	value := info.ModTime().UTC().Format(time.RFC3339Nano)
	return &value, nil
}
