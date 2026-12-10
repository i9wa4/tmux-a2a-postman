package workspace

import (
	"context"
	"errors"
	"os"
	"sort"
)

// RebuiltTrays reports what a person-run rebuild changed.
type RebuiltTrays struct {
	ToReplyAdded         int `json:"to_reply_added"`
	ToReplyRemoved       int `json:"to_reply_removed"`
	AwaitingReplyAdded   int `json:"awaiting_reply_added"`
	AwaitingReplyRemoved int `json:"awaiting_reply_removed"`
}

// RebuildTrays is the only code that lists read/ and sent/ for the trays. A
// person runs it for the caller's own mailbox; no daemon, status refresh, send
// or POP calls it. It reads the mail once, then adds the slips that are missing
// and removes the stale ones, so that the trays match the mail.
//
//   - to-reply: a claimed reply-required request in read/ that no mail in sent/
//     answers.
//   - awaiting-reply: a reply-required request in sent/ that no claimed mail in
//     read/ answers.
func (m Mail) RebuildTrays(ctx context.Context, rt Runtime) (RebuiltTrays, error) {
	var result RebuiltTrays
	err := m.Store.WithVerified(ctx, rt, func(ws *os.Root, s Snapshot) error {
		if err := m.recover(ws); err != nil {
			return err
		}
		role := s.Caller.Role
		if !slipRole(role) {
			return errors.New("external transport roles have no trays")
		}
		scan := func(root *os.Root) ([]os.DirEntry, error) { return statusEntries(ctx, root) }
		read, err := readBoxEntries(ctx, ws, role, "read", scan, nil, true)
		if err != nil {
			return err
		}
		sent, err := readBoxEntries(ctx, ws, role, "sent", scan, nil, true)
		if err != nil {
			return err
		}
		readAnswers, err := indexAnswers(ctx, read)
		if err != nil {
			return err
		}
		sentAnswers, err := indexAnswers(ctx, sent)
		if err != nil {
			return err
		}
		wantToReply, wantAwaiting := map[string]bool{}, map[string]bool{}
		for _, req := range read {
			if !req.NeedsReply {
				continue
			}
			answered, err := hasExactAnswer(ctx, req, sentAnswers)
			if err != nil {
				return err
			}
			if !answered {
				wantToReply[req.ID] = true
			}
		}
		for _, req := range sent {
			if !req.NeedsReply {
				continue
			}
			answered, err := hasExactAnswer(ctx, req, readAnswers)
			if err != nil {
				return err
			}
			if !answered {
				wantAwaiting[req.ID] = true
			}
		}
		if result.ToReplyAdded, result.ToReplyRemoved, err = syncTray(ctx, ws, role, trayToReply, wantToReply); err != nil {
			return err
		}
		result.AwaitingReplyAdded, result.AwaitingReplyRemoved, err = syncTray(ctx, ws, role, trayAwaitingReply, wantAwaiting)
		return err
	})
	return result, err
}

// syncTray makes one tray hold exactly the wanted slips.
func syncTray(ctx context.Context, ws *os.Root, role, tray string, want map[string]bool) (added, removed int, err error) {
	have, err := slipNames(ctx, ws, role, tray)
	if err != nil {
		return 0, 0, err
	}
	present := map[string]bool{}
	var stale []string
	for _, id := range have {
		present[id] = true
		if !want[id] {
			stale = append(stale, id)
		}
	}
	missing := make([]string, 0, len(want))
	for id := range want {
		if !present[id] {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	for _, id := range missing {
		if err := addSlip(ws, role, tray, id); err != nil {
			return added, removed, err
		}
		added++
	}
	if err := removeSlips(ws, role, tray, stale); err != nil {
		return added, removed, err
	}
	return added, len(stale), nil
}
