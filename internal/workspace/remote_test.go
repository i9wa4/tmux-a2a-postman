package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func remoteReports(t *testing.T, m Mail, rt ExternalRuntime, b ExternalBinding) []Message {
	t.Helper()
	var reports []Message
	err := m.Store.WithVerified(context.Background(), rt, func(ws *os.Root, _ Snapshot) error {
		var err error
		reports, err = externalReports(context.Background(), ws, b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return reports
}

func readOutbox(t *testing.T, b ExternalBinding, id string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(b.Root, "outbox", id+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRemoteSendStartsFreshExchangeWithBodyOnlyOutbox(t *testing.T) {
	ctx := context.Background()
	m, rt, b := externalFixture(t)
	first, err := m.SendRemote(ctx, rt, b, "hello\nthere\n")
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.SendRemote(ctx, rt, b, "hello\nthere\n")
	if err != nil || second.ID == first.ID {
		t.Fatalf("equal bodies must be independent messages: %v", err)
	}
	if got := readOutbox(t, b, first.ID); got != "hello\nthere\n" {
		t.Fatalf("outbox text %q", got)
	}
	if first.NeedsReply || first.External.State != "message" || first.External.ExchangeID != first.ID || first.External.SourceMessageID != "" {
		t.Fatalf("unexpected record %#v", first.External)
	}
	if first.To != externalRole(b.key()) || first.From != b.Node {
		t.Fatalf("unexpected route %s -> %s", first.From, first.To)
	}
	if got := len(remoteReports(t, m, rt, b)); got != 2 {
		t.Fatalf("expected two retained out records, got %d", got)
	}
}

func TestRemoteReplyKeepsSourceMetadataAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	m, rt, b := externalFixture(t)
	publishExternal(t, b, "123.md", "question\n")
	if _, err := m.SyncExternal(ctx, rt, b); err != nil {
		t.Fatal(err)
	}
	claim := claimExternal(t, m, rt)
	reply, err := m.ReplyRemote(ctx, rt, b, claim.Message.ID, "answer\n")
	if err != nil {
		t.Fatal(err)
	}
	x := reply.External
	if x.State != "reply" || x.SourceMessageID != claim.Message.ID || x.Filename != "123.md" || x.ExchangeID != claim.Message.External.ExchangeID {
		t.Fatalf("lost correlation: %#v", x)
	}
	if got := readOutbox(t, b, reply.ID); got != "answer\n" {
		t.Fatalf("outbox text %q", got)
	}
	again, err := m.ReplyRemote(ctx, rt, b, claim.Message.ID, "answer\n")
	if err != nil || again.ID != reply.ID {
		t.Fatalf("rerun not idempotent: %v", err)
	}
	other, err := m.ReplyRemote(ctx, rt, b, claim.Message.ID, "second thought\n")
	if err != nil || other.ID == reply.ID {
		t.Fatalf("changed text must be a new reply: %v", err)
	}
}

func TestRemoteConversationNeverClosesOrSupersedesReports(t *testing.T) {
	ctx := context.Background()
	m, rt, b := externalFixture(t)
	publishExternal(t, b, "request-1.md", "work\n")
	if _, err := m.SyncExternal(ctx, rt, b); err != nil {
		t.Fatal(err)
	}
	claim := claimExternal(t, m, rt)
	scope := externalHash("scope")
	if _, err := m.ReportExternal(ctx, rt, b, claim.Message.ID, "pending", scope, "Need a decision"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SendRemote(ctx, rt, b, "unrelated chat\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ReplyRemote(ctx, rt, b, claim.Message.ID, "chat reply\n"); err != nil {
		t.Fatal(err)
	}
	sync, err := m.SyncExternal(ctx, rt, b)
	if err != nil || len(sync.Pending) != 1 || sync.Pending[0].ApproveFilename == "" {
		t.Fatalf("pending decision lost: %#v %v", sync.Pending, err)
	}
	if _, err := m.ReportExternal(ctx, rt, b, claim.Message.ID, "done", "", "Finished"); err != nil {
		t.Fatalf("terminal report blocked by conversation: %v", err)
	}
	if _, err := m.ReplyRemote(ctx, rt, b, claim.Message.ID, "after terminal\n"); err != nil {
		t.Fatalf("reply after terminal must be allowed: %v", err)
	}
	if _, err := m.ReportExternal(ctx, rt, b, claim.Message.ID, "blocked", "", "changed"); err == nil {
		t.Fatal("conversation reopened a terminal exchange")
	}
}

func TestRemoteCrashBeforeOutboxIsRecoveredByCatchUp(t *testing.T) {
	ctx := context.Background()
	m, rt, b := externalFixture(t)
	m.afterStep = func(step string) error {
		if step == "remote-committed" {
			return errors.New("crash before outbox")
		}
		return nil
	}
	msg, err := m.SendRemote(ctx, rt, b, "lost?\n")
	if err == nil || msg.ID == "" {
		t.Fatal("fault not exercised")
	}
	if _, err := os.Stat(filepath.Join(b.Root, "outbox", msg.ID+".md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("outbox written despite crash")
	}
	recovered, err := Mail{Store: m.Store}.SyncExternal(ctx, rt, b)
	if err != nil || len(recovered.Published) != 1 {
		t.Fatalf("recovery: %#v %v", recovered, err)
	}
	if got := readOutbox(t, b, msg.ID); got != "lost?\n" {
		t.Fatalf("outbox text %q", got)
	}
}

func TestRemoteIsVisibleOnlyToTheVerifiedInterface(t *testing.T) {
	ctx := context.Background()
	m, rt, b := externalFixture(t)
	other := b
	other.Node = "child"
	if _, err := m.SendRemote(ctx, rt, other, "x"); err == nil {
		t.Fatal("non-interface node reached remote")
	}
	wrongSession := b
	wrongSession.Session = "other"
	if _, err := m.SendRemote(ctx, rt, wrongSession, "x"); err == nil {
		t.Fatal("foreign session reached remote")
	}
	if _, err := m.ReplyRemote(ctx, rt, b, "m-20000101T000000.000000000Z-AAAAAA", "x"); err == nil {
		t.Fatal("reply to an unclaimed ID accepted")
	}
	if _, err := m.ReplyRemote(ctx, rt, b, "", "x"); err == nil {
		t.Fatal("empty reply ID accepted")
	}
	if got := len(remoteReports(t, m, rt, b)); got != 0 {
		t.Fatalf("rejected sends left %d records", got)
	}
}
