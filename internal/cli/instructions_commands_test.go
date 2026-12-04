package cli

import (
	"strings"
	"testing"

	"github.com/i9wa4/tmux-a2a-postman/internal/config"
)

func TestOwnInstructionsReuseRecipientPolicyWithoutMailFields(t *testing.T) {
	policy := config.RecipientPolicy{Common: "### Shared\nCOMMON", Catalog: "### Available Skills\n\n- `selected`: description", Nodes: map[string]config.RecipientRole{
		"worker": {Instructions: "### `role`\nOwn role.\n### Contract\nWORKER_SECRET"},
		"peer":   {Role: "Peer summary.", Instructions: "PEER_SECRET"},
	}}
	topology := config.WorkspaceTopology{Nodes: []string{"worker", "peer"}, Edges: map[string][]string{"worker": {"peer"}}}
	text := renderOwnInstructions(policy, topology, config.Source{Path: "/tmp/postman.md"}, "session", "worker")
	for _, want := range []string{"Configuration: `/tmp/postman.md`", "Session: `session`", "Role: `worker`", "COMMON", "WORKER_SECRET", "- `selected`: description", "- peer: Peer summary.", "configured routes, not verified live peers"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q from own instructions:\n%s", want, text)
		}
	}
	for _, forbidden := range []string{"PEER_SECRET", "# Message", "From:", "To:", "Message ID:", "Reply required:", "## Sender Message", "send-heredoc --to"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("mail or other-role field %q leaked:\n%s", forbidden, text)
		}
	}
}
