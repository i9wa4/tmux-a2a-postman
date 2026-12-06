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
		"- child alpha at ` ~/repo/alpha `: not attested yet (new pane, not attested yet)",
		"- child (unnamed session) at ` ~/repo/beta `: timeout (timed out while verifying this peer)",
		"Contacts below an unverified contact are not listed.",
	} {
		if !strings.Contains(notice, want) {
			t.Fatalf("notice lacks %q:\n%s", want, notice)
		}
	}
}

func TestContactCodeSpanEscapesUntrustedPaths(t *testing.T) {
	got := contactCodeSpan("~/a`b``c\x1b[31m\r\n\u202e\u2066x")
	for _, bad := range []string{"\x1b", "\r", "\n", "\u202e", "\u2066"} {
		if strings.Contains(got, bad) {
			t.Fatalf("raw control or bidi character %q survived: %q", bad, got)
		}
	}
	if !strings.HasPrefix(got, "``` ") || !strings.HasSuffix(got, " ```") {
		t.Fatalf("fence is not longer than the longest backtick run: %q", got)
	}
	for _, want := range []string{"\\u{001B}", "\\u{000D}", "\\u{000A}", "\\u{202E}", "\\u{2066}"} {
		if !strings.Contains(got, want) {
			t.Fatalf("escape %q missing: %q", want, got)
		}
	}
}
