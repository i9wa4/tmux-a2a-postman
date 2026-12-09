package workspace

import (
	"context"
	"errors"
	"os"
)

// RemoteRecipient names the virtual correspondent behind the configured
// external binding. It exists only for the verified interface node.
const RemoteRecipient = "remote"

const (
	remoteMessageState = "message"
	remoteReplyState   = "reply"
)

// remoteConversation reports whether an outgoing external record is ordinary
// conversation. Such records never close or supersede a done, blocked or
// pending report.
func remoteConversation(state string) bool {
	return state == remoteMessageState || state == remoteReplyState
}

// remoteProjection is the exact text published to the external outbox for
// conversation. Keeping it in one function makes the projection a one-line
// change if a machine-readable header is ever needed.
func remoteProjection(msg Message) string { return msg.Body }

// SendRemote commits a fresh ordinary message to the external binding's
// virtual recipient and publishes its text to the outbox. It starts a new
// exchange and creates no reply obligation or notification.
func (m Mail) SendRemote(ctx context.Context, rt ExternalRuntime, b ExternalBinding, body string) (Message, error) {
	return m.publishRemote(ctx, rt, b, "", body)
}

// ReplyRemote answers one claimed inbound message of this binding. The record
// keeps the claimed message ID and inbound file name for correlation.
func (m Mail) ReplyRemote(ctx context.Context, rt ExternalRuntime, b ExternalBinding, to, body string) (Message, error) {
	if to == "" {
		return Message{}, errors.New("remote reply requires one claimed message ID")
	}
	return m.publishRemote(ctx, rt, b, to, body)
}

func (m Mail) publishRemote(ctx context.Context, rt ExternalRuntime, b ExternalBinding, sourceID, body string) (Message, error) {
	var result Message
	initial, err := rt.Snapshot(ctx)
	if err != nil {
		return result, err
	}
	if err = b.verify(rt, initial); err != nil {
		return result, err
	}
	if err := m.separateExternalRoot(b); err != nil {
		return result, err
	}
	root, lock, err := openExternalRoot(b)
	if err != nil {
		return result, err
	}
	defer func() { _ = lock.Close(); _ = root.Close() }()
	err = m.Store.WithVerified(ctx, rt, func(ws *os.Root, s Snapshot) error {
		if err := b.verify(rt, s); err != nil {
			return err
		}
		if err := m.recover(ws); err != nil {
			return err
		}
		x := &ExternalMessage{Binding: b.key(), Direction: "out", State: remoteMessageState, Filename: "remote.md"}
		if sourceID != "" {
			sources, err := claimedReplySources(ws, b.Node, []string{sourceID})
			if err != nil {
				return err
			}
			source := sources[0]
			if source.External == nil || source.External.Direction != "in" || source.External.Binding != b.key() {
				return errors.New("reply source is not this external binding's claimed mail")
			}
			x.State, x.ExchangeID, x.Filename, x.SourceMessageID = remoteReplyState, source.External.ExchangeID, source.External.Filename, source.ID
		}
		identity, err := newAvailableMailIdentity(ws)
		if err != nil {
			return err
		}
		if x.ExchangeID == "" {
			x.ExchangeID = identity.ID
		}
		result = Message{ID: identity.ID, From: b.Node, To: externalRole(b.key()), External: x, CreatedAt: identity.CreatedAt, Body: body}
		if err := validateMessage(result); err != nil {
			return err
		}
		if sourceID != "" {
			// An exact rerun of the same reply is idempotent.
			reports, err := externalReports(ctx, ws, b)
			if err != nil {
				return err
			}
			for i := range reports {
				if sameExternalAction(reports[i], result) {
					result = reports[i]
					return nil
				}
			}
			result, err = resumeExternalDraft(ctx, ws, result)
			if err != nil {
				return err
			}
		}
		return m.begin(ws, mailTransaction{Version: 1, Kind: "send", Message: result, Body: body})
	})
	if err != nil {
		return result, err
	}
	if err := m.step("remote-committed"); err != nil {
		return result, err
	}
	outbox, err := privateDir(root, "outbox", false)
	if err != nil {
		return result, err
	}
	defer func() { _ = outbox.Close() }()
	return result, ensureExternalText(outbox, result.ID+".md", []byte(remoteProjection(result)))
}
