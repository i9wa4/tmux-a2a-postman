package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func slipList(t *testing.T, m Mail, role, tray string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(m.Store.StateRoot, "repo", "agents", role, tray))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || info.Size() != 0 {
			t.Fatal("slip is not empty", entry.Name(), err)
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names
}

func wantSlips(t *testing.T, m Mail, role, tray string, ids ...string) {
	t.Helper()
	sort.Strings(ids)
	got := slipList(t, m, role, tray)
	if len(got) != len(ids) {
		t.Fatalf("%s/%s: got %v, want %v", role, tray, got, ids)
	}
	for i := range ids {
		if got[i] != ids[i] {
			t.Fatalf("%s/%s: got %v, want %v", role, tray, got, ids)
		}
	}
}

func TestTraySlipsFollowSendClaimAndReply(t *testing.T) {
	m := mailFixture(t)
	request := sendStateMessage(t, m, "worker", "peer", "question\n", "", "", true)
	wantSlips(t, m, "worker", trayAwaitingReply, request.ID)
	wantSlips(t, m, "peer", trayToReply)
	// Unclaimed mail is still counted, from the inbox.
	if n := nodeFacts(t, m, "peer"); *n.InboundCount != 1 {
		t.Fatal(n)
	}
	claimStateMessage(t, m, "peer", request.ID)
	wantSlips(t, m, "peer", trayToReply, request.ID)
	if n := nodeFacts(t, m, "peer"); *n.InboundCount != 1 {
		t.Fatal(n)
	}
	answer, err := m.SendReply(context.Background(), mailRuntime("peer"), []string{request.ID}, "answer\n")
	if err != nil {
		t.Fatal(err)
	}
	wantSlips(t, m, "peer", trayToReply)
	wantSlips(t, m, "worker", trayAwaitingReply, request.ID)
	// The answer waits unclaimed in the requester's inbox: no longer awaiting.
	if n := nodeFacts(t, m, "worker"); *n.OutboundCount != 0 || *n.UnreadCount != 1 {
		t.Fatal(n)
	}
	claimStateMessage(t, m, "worker", answer.ID)
	wantSlips(t, m, "worker", trayAwaitingReply)
	if n := nodeFacts(t, m, "worker"); *n.OutboundCount != 0 || *n.InboundCount != 0 {
		t.Fatal(n)
	}
}

func TestTrayNoSlipForMailThatNeedsNoReply(t *testing.T) {
	m := mailFixture(t)
	msg := sendStateMessage(t, m, "worker", "peer", "fyi\n", "", "", false)
	claimStateMessage(t, m, "peer", msg.ID)
	wantSlips(t, m, "worker", trayAwaitingReply)
	wantSlips(t, m, "peer", trayToReply)
}

func TestTrayCombinedReplyRemovesEachReferencedSlip(t *testing.T) {
	m := mailFixture(t)
	first := sendStateMessage(t, m, "worker", "peer", "first", "", "", true)
	second := sendStateMessage(t, m, "worker", "peer", "second", "", "", true)
	third := sendStateMessage(t, m, "worker", "peer", "third", "", "", true)
	for _, id := range []string{first.ID, second.ID, third.ID} {
		claimStateMessage(t, m, "peer", id)
	}
	reply, err := m.SendReply(context.Background(), mailRuntime("peer"), []string{first.ID, second.ID}, "both\n")
	if err != nil {
		t.Fatal(err)
	}
	wantSlips(t, m, "peer", trayToReply, third.ID)
	claimStateMessage(t, m, "worker", reply.ID)
	wantSlips(t, m, "worker", trayAwaitingReply, third.ID)
	if n := nodeFacts(t, m, "worker"); *n.OutboundCount != 1 {
		t.Fatal(n)
	}
}

func TestTrayFailedDeliveryLeavesNoSlip(t *testing.T) {
	m := mailFixture(t)
	if _, err := m.Send(context.Background(), mailRuntime("worker"), "nobody", "lost\n", "", true); err == nil {
		t.Fatal("send to an unknown role succeeded")
	}
	wantSlips(t, m, "worker", trayAwaitingReply)
	wantSlips(t, m, "nobody", trayToReply)
}

func TestTraySlipsSurviveInterruptedSendAndClaim(t *testing.T) {
	failure := errors.New("simulated interruption")
	for _, point := range []string{"send-intent", "send-inbox", "send-sent"} {
		t.Run(point, func(t *testing.T) {
			m := mailFixture(t)
			m.afterStep = func(step string) error {
				if step == point {
					return failure
				}
				return nil
			}
			msg, err := m.Send(context.Background(), mailRuntime("worker"), "peer", "q", "", true)
			if !errors.Is(err, failure) {
				t.Fatal(err)
			}
			m.afterStep = nil
			for i := 0; i < 2; i++ { // replay is idempotent
				if err := m.Recover(context.Background(), mailRuntime("worker")); err != nil {
					t.Fatal(err)
				}
				wantSlips(t, m, "worker", trayAwaitingReply, msg.ID)
			}
		})
	}
	for _, point := range []string{"claim-intent", "claim-archived", "claim-receipt"} {
		t.Run(point, func(t *testing.T) {
			m := mailFixture(t)
			msg := sendMail(t, m)
			m.afterStep = func(step string) error {
				if step == point {
					return failure
				}
				return nil
			}
			if _, err := m.Claim(context.Background(), mailRuntime("peer"), msg.ID); !errors.Is(err, failure) {
				t.Fatal(err)
			}
			m.afterStep = nil
			for i := 0; i < 2; i++ {
				if err := m.Recover(context.Background(), mailRuntime("peer")); err != nil {
					t.Fatal(err)
				}
				wantSlips(t, m, "peer", trayToReply, msg.ID)
			}
		})
	}
}

func TestStatusNeverOpensReadOrSent(t *testing.T) {
	m := mailFixture(t)
	request := sendStateMessage(t, m, "worker", "peer", "q", "", "", true)
	claimStateMessage(t, m, "peer", request.ID)
	// Break both archives: any read of them would now fail or change the count.
	for _, p := range [][2]string{{"worker", "sent"}, {"peer", "read"}} {
		dir := filepath.Join(m.Store.StateRoot, "repo", "agents", p[0], p[1])
		if err := os.WriteFile(filepath.Join(dir, "not-a-mail-file"), []byte("junk"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, role := range []string{"worker", "peer"} {
		if n := nodeFacts(t, m, role); n.Reason != "" {
			t.Fatal("status read an archive", role, n)
		}
	}
	if n := nodeFacts(t, m, "worker"); *n.OutboundCount != 1 {
		t.Fatal(n)
	}
	if n := nodeFacts(t, m, "peer"); *n.InboundCount != 1 || n.LastPopAt == nil {
		t.Fatal(n)
	}
}

func TestSummariesSelfOutputAddsTrayKeysOnly(t *testing.T) {
	m := mailFixture(t)
	_ = sendMail(t, m)
	_, _, nodes, err := m.Summaries(context.Background(), mailRuntime("worker"), []string{"worker"})
	if err != nil || nodes[0].ToReplyCount == nil || nodes[0].AwaitingReplyCount == nil || *nodes[0].AwaitingReplyCount != 1 {
		t.Fatal(nodes, err)
	}
	if err := m.Store.withView(context.Background(), mailRuntime("worker"), func(ws *os.Root, _ Snapshot) error {
		if node := nodeSummary(context.Background(), ws, "worker"); node.ToReplyCount != nil || node.AwaitingReplyCount != nil {
			t.Fatal("saved status node carries the self-output keys", node)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRebuildTraysRebuildsFromScratchAndFixesDrift(t *testing.T) {
	m := mailFixture(t)
	open := sendStateMessage(t, m, "worker", "peer", "open", "", "", true)
	answered := sendStateMessage(t, m, "worker", "peer", "answered", "", "", true)
	claimStateMessage(t, m, "peer", open.ID)
	claimStateMessage(t, m, "peer", answered.ID)
	reply, err := m.SendReply(context.Background(), mailRuntime("peer"), []string{answered.ID}, "done\n")
	if err != nil {
		t.Fatal(err)
	}
	claimStateMessage(t, m, "worker", reply.ID)
	wantSlips(t, m, "peer", trayToReply, open.ID)
	wantSlips(t, m, "worker", trayAwaitingReply, open.ID)
	// Drift: an upgrade-era state with no slips at all, and one stale slip.
	for _, p := range [][2]string{{"peer", trayToReply}, {"worker", trayAwaitingReply}} {
		dir := filepath.Join(m.Store.StateRoot, "repo", "agents", p[0], p[1])
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	stale := filepath.Join(m.Store.StateRoot, "repo", "agents", "peer", trayToReply, answered.ID)
	if err := os.WriteFile(stale, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := m.RebuildTrays(context.Background(), mailRuntime("peer"))
	if err != nil || got != (RebuiltTrays{ToReplyAdded: 1, ToReplyRemoved: 1}) {
		t.Fatal(got, err)
	}
	wantSlips(t, m, "peer", trayToReply, open.ID)
	got, err = m.RebuildTrays(context.Background(), mailRuntime("worker"))
	if err != nil || got != (RebuiltTrays{AwaitingReplyAdded: 1}) {
		t.Fatal(got, err)
	}
	wantSlips(t, m, "worker", trayAwaitingReply, open.ID)
	if got, err = m.RebuildTrays(context.Background(), mailRuntime("worker")); err != nil || got != (RebuiltTrays{}) {
		t.Fatal("second rebuild changed something", got, err)
	}
}
