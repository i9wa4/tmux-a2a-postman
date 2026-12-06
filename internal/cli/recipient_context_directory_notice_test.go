package cli

import (
	"strings"
	"testing"

	"github.com/i9wa4/tmux-a2a-postman/internal/workspace"
)

func TestUnverifiedContactsNoticeNamesPeerStateAndHiddenDescendants(t *testing.T) {
	if got := unverifiedContactsNotice(nil); got != "" {
		t.Fatal("no unverified peer produced a notice", got)
	}
	notice := unverifiedContactsNotice([]workspace.DirectoryPeerStatus{
		{Session: "alpha", Root: "~/repo/alpha", Relation: "child", State: workspace.DirectoryPeerNotAttested, Reason: "new pane, not attested yet"},
		{Root: "~/repo/beta", Relation: "child", State: workspace.DirectoryPeerTimeout, Reason: "timed out while verifying this peer"},
	})
	for _, want := range []string{
		"not usable routes",
		"- child alpha at ~/repo/alpha: not attested yet (new pane, not attested yet)",
		"- child (unnamed session) at ~/repo/beta: timeout (timed out while verifying this peer)",
		"Contacts below an unverified contact are not listed.",
	} {
		if !strings.Contains(notice, want) {
			t.Fatalf("notice lacks %q:\n%s", want, notice)
		}
	}
}
