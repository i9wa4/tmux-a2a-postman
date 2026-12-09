package cli

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	helpdata "github.com/i9wa4/tmux-panepals/help"

	"github.com/i9wa4/tmux-panepals/internal/config"
	"github.com/i9wa4/tmux-panepals/internal/workspace"
)

func TestLocalTimestampShowsOffsetAcrossDateAndDSTBoundaries(t *testing.T) {
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ recorded, want string }{
		{"2026-01-01T01:30:00Z", "2025-12-31T20:30:00-05:00"},
		{"2026-03-08T06:59:59Z", "2026-03-08T01:59:59-05:00"},
		{"2026-03-08T07:00:00Z", "2026-03-08T03:00:00-04:00"},
		{"2026-11-01T05:30:00Z", "2026-11-01T01:30:00-04:00"},
		{"2026-11-01T06:30:00Z", "2026-11-01T01:30:00-05:00"},
		{"2026-11-01T06:30:00.123456789Z", "2026-11-01T01:30:00.123456789-05:00"},
	} {
		if got := localTimestamp(tc.recorded, newYork); got != tc.want {
			t.Fatalf("local timestamp for %s: got %s, want %s", tc.recorded, got, tc.want)
		}
	}
	if got := localTimestamp("2026-01-01T00:00:00Z", time.UTC); got != "2026-01-01T00:00:00+00:00" {
		t.Fatal("UTC display requires an explicit numeric offset", got)
	}
	if got := localTimestamp("", newYork); got != "unavailable" {
		t.Fatal("empty legacy timestamp was not identified", got)
	}
	if got := localTimestamp("not-a-time", newYork); got != "invalid timestamp" {
		t.Fatal("malformed timestamp was not identified", got)
	}
}

func TestRecipientContextUsesLocalDisplayOnlyForHumanFields(t *testing.T) {
	location := time.FixedZone("JST", 9*60*60)
	msg := workspace.Message{ID: "m-20260101T000000.000000000Z-aA09Zz", From: "worker", To: "peer", CreatedAt: "2026-01-01T00:00:00Z"}
	policy := config.RecipientPolicy{Footer: "Sent {timestamp}"}
	rendered := renderRecipientContextDirectoryWithNoticeAtLocation(policy, config.WorkspaceTopology{}, "", "session", msg, nil, "", location)
	if !strings.Contains(rendered, "Timestamp: `2026-01-01T09:00:00+09:00`") || !strings.Contains(rendered, "Sent 2026-01-01T09:00:00+09:00") {
		t.Fatal("recipient context did not localize both human-facing fields", rendered)
	}
	if msg.CreatedAt != "2026-01-01T00:00:00Z" {
		t.Fatal("rendering changed canonical UTC metadata")
	}
	for _, tc := range []struct{ recorded, want string }{{"", "unavailable"}, {"bad <timestamp>", "invalid timestamp"}} {
		msg.CreatedAt = tc.recorded
		rendered = renderRecipientContextDirectoryWithNoticeAtLocation(policy, config.WorkspaceTopology{}, "", "session", msg, nil, "", location)
		if !strings.Contains(rendered, "Timestamp: `"+tc.want+"`") || !strings.Contains(rendered, "Sent "+tc.want) || strings.Contains(rendered, tc.recorded+"`") && tc.recorded != "" {
			t.Fatalf("recipient context mishandled %q: %s", tc.recorded, rendered)
		}
	}
}

func TestDirectoryContactsMatchNearestLiveInterfaceRoutes(t *testing.T) {
	topology := config.WorkspaceTopology{InterfaceNode: "messenger", Edges: map[string][]string{"messenger": {"worker"}}}
	interfaces := []workspace.DirectoryInterface{
		{Session: "top", Root: "~/github.com", InterfaceRole: "messenger"},
		{Session: "child", Root: "~/github.com/repo", InterfaceRole: "messenger"},
		{Session: "leaf", Root: "~/github.com/repo/sub", InterfaceRole: "messenger"},
		{Session: "sibling", Root: "~/github.com/other", InterfaceRole: "messenger"},
	}
	if got := recipientAddressesDirectory(topology, "child", "messenger", interfaces); !slices.Equal(got, []string{"leaf:messenger", "top:messenger", "worker"}) {
		t.Fatal("directory contacts do not match direct routes", got)
	}
	if got := recipientAddressesDirectory(topology, "top", "messenger", interfaces); !slices.Equal(got, []string{"child:messenger", "sibling:messenger", "worker"}) {
		t.Fatal("parent contact hints skipped a live level", got)
	}
	if got := recipientAddressesDirectory(topology, "child", "worker", interfaces); len(got) != 0 {
		t.Fatal("non-interface role gained directory contacts", got)
	}
}

func TestDirectoryContactLabelsUseVerifiedDirectRelationship(t *testing.T) {
	topology := config.WorkspaceTopology{InterfaceNode: "gateway", Edges: map[string][]string{"gateway": {"worker"}}}
	interfaces := []workspace.DirectoryInterface{
		{Session: "top", Root: "~/github.com", InterfaceRole: "messenger"},
		{Session: "middle", Root: "~/github.com/repo", InterfaceRole: "gateway"},
		{Session: "alpha", Root: "~/github.com/repo/alpha", InterfaceRole: "agent"},
		{Session: "beta", Root: "~/github.com/repo/beta", InterfaceRole: "relay"},
		{Session: "leaf", Root: "~/github.com/repo/alpha/leaf", InterfaceRole: "agent"},
		{Session: "sibling", Root: "~/github.com/other", InterfaceRole: "agent"},
		{Session: "prefix", Root: "~/github.com/repository", InterfaceRole: "agent"},
	}
	msg := workspace.Message{ID: "m-0123456789abcdef0123456789abcdef", From: "worker", To: "gateway"}
	got := renderRecipientContextDirectory(config.RecipientPolicy{}, topology, "", "middle", msg, interfaces)
	for _, want := range []string{"- top:messenger (parent)", "- alpha:agent (child)", "- beta:relay (child)", "- worker"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing contact %q in %s", want, got)
		}
	}
	for _, excluded := range []string{"leaf:agent", "sibling:agent", "prefix:agent", "- worker (parent)", "- worker (child)"} {
		if strings.Contains(got, excluded) {
			t.Fatalf("non-direct contact %q in %s", excluded, got)
		}
	}
	for _, unsafe := range [][]workspace.DirectoryInterface{
		{{Session: "middle", Root: "~/github.com/repo", InterfaceRole: "gateway"}, {Session: "top", Root: "~/github.com", InterfaceRole: "messenger"}, {Session: "top", Root: "~/github.com/other", InterfaceRole: "messenger"}},
		{{Session: "top", Root: "~/github.com", InterfaceRole: "messenger"}},
	} {
		got := renderRecipientContextDirectory(config.RecipientPolicy{}, topology, "", "middle", msg, unsafe)
		if strings.Contains(got, "(parent)") || strings.Contains(got, "(child)") {
			t.Fatal("unverified or ambiguous interfaces received labels", got)
		}
	}
}

func TestExecutionContextShowsFixedDecisionActionsAndNoOrdinaryReply(t *testing.T) {
	msg := workspace.Message{ID: "m-0123456789abcdef0123456789abcdef", From: "builder", To: "approver", Kind: "execution-request", NeedsReply: true, GuidanceVersion: 3}
	text := renderRecipientContext(config.RecipientPolicy{}, config.WorkspaceTopology{}, "/tmp/config 'quoted'.md", "session", msg)
	for _, want := range []string{"approve-execution --config '", "decline-execution --config '", " --to " + msg.ID, "The requesting CLI waits"} {
		if !strings.Contains(text, want) {
			t.Fatalf("execution context missing %q", want)
		}
	}
	if strings.Contains(text, "send-heredoc") || !strings.Contains(text, "'\"'\"'") {
		t.Fatal("typed approval used ordinary reply guidance or lost shell quoting", text)
	}
}

func TestBuiltinCommonKeepsTypedResponsesSeparateFromOrdinaryMail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent", "postman.md")
	topology, err := (config.Source{Path: path, Builtin: true}).Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	policy, err := topology.RecipientPolicy(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(policy.Common, "For ordinary native mail") ||
		!strings.Contains(policy.Common, "Execution requests use") ||
		!strings.Contains(policy.Common, "external inbound requests use") {
		t.Fatal("bundled common contract does not scope direct sends", policy.Common)
	}
	base := workspace.Message{ID: "m-0123456789abcdef0123456789abcdef", From: "builder", To: "approver", NeedsReply: true, GuidanceVersion: 3}
	for _, tc := range []struct {
		name     string
		message  workspace.Message
		want     string
		unwanted string
	}{
		{"ordinary mail", base, "Invoke `send-heredoc` directly for new mail and exact-ID replies", "approve-execution --to"},
		{"execution request", func() workspace.Message { msg := base; msg.Kind = "execution-request"; return msg }(), "approve-execution --config", "Invoke `send-heredoc` directly for new mail and exact-ID replies"},
		{"external inbound", func() workspace.Message {
			msg := base
			msg.External = &workspace.ExternalMessage{Direction: "in"}
			return msg
		}(), "channel-report-heredoc --config", "Invoke `send-heredoc` directly for new mail and exact-ID replies"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rendered := renderRecipientContext(policy, topology, path, "session", tc.message)
			guidance := strings.SplitN(rendered, "## Delivery and Reply Guidance", 2)
			if len(guidance) != 2 || !strings.Contains(guidance[1], tc.want) || strings.Contains(guidance[1], tc.unwanted) {
				t.Fatal("wrong response procedure in rendered context", rendered)
			}
		})
	}
}

func TestConfiguredFooterUsesFreshRequestTargetAfterOrdinaryReply(t *testing.T) {
	const id = "m-0123456789abcdef0123456789abcdef"
	path := "/tmp/postman config 'quoted'.md"
	policy := config.RecipientPolicy{Footer: "Continue with {reply_command} {reply_arguments}."}
	base := workspace.Message{ID: id, From: "peer", To: "builder", CreatedAt: "2026-01-01T00:00:00Z", GuidanceVersion: 3}
	for _, tc := range []struct {
		name string
		msg  workspace.Message
	}{
		{"combined reply", func() workspace.Message {
			msg := base
			msg.Replies = []workspace.ReplyReference{{MessageID: "m-abcdef0123456789abcdef0123456789"}}
			return msg
		}()},
		{"legacy reply", func() workspace.Message {
			msg := base
			msg.ReplyTo = "m-abcdef0123456789abcdef0123456789"
			return msg
		}()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rendered := renderRecipientContext(policy, config.WorkspaceTopology{}, path, "session", tc.msg)
			footer := strings.Split(rendered, "### Configured guidance\n\n")[1]
			normalized := strings.Join(strings.Fields(footer), " ")
			if !strings.Contains(normalized, "send-heredoc --config "+contextShellWord(path)+" --to <configured-role>") ||
				regexp.MustCompile(`--to\s+`+regexp.QuoteMeta(id)+`\b`).MatchString(footer) {
				t.Fatal("configured footer invites reply to reply", footer)
			}
		})
	}
	request := base
	request.NeedsReply = true
	request.InputRequestID = "ireq_0123456789abcdef0123456789abcdef"
	rendered := renderRecipientContext(policy, config.WorkspaceTopology{}, path, "session", request)
	footer := strings.Split(rendered, "### Configured guidance\n\n")[1]
	if !strings.Contains(strings.Join(strings.Fields(footer), " "), "Continue with panepals send-heredoc --config "+contextShellWord(path)+" --to "+id) {
		t.Fatal("configured footer lost original request exact reply", rendered)
	}
}

func TestRecipientContextHeadingHierarchyPreservesTemplateSubsections(t *testing.T) {
	common := "### Core contract\nShared policy.\n#### Exceptions\nExplicit authority applies.\n```markdown\n# literal fenced heading\n## another literal heading\n```"
	role := "### `role`\nCommand approval owner.\n### Contract\nRead the exact request.\n#### Decision\nChoose the fixed helper."
	policy := config.RecipientPolicy{
		Common:  common,
		Catalog: "### Available Skills\n\n- `postman-usage`: mailbox handling\n",
		Nodes:   map[string]config.RecipientRole{"approver": {Instructions: role}},
	}
	msg := workspace.Message{ID: "m-0123456789abcdef0123456789abcdef", From: "builder", To: "approver", Kind: "execution-request", NeedsReply: true, GuidanceVersion: 3}
	text := renderRecipientContext(policy, config.WorkspaceTopology{}, "/tmp/panepals.md", "session", msg)
	want := []string{"# Message", "## Recipient Instructions", "### Common contract", "#### Core contract", "##### Exceptions", "### Available Skills", "### approver instructions", "#### `role`", "#### Contract", "##### Decision", "## Delivery and Reply Guidance", "## Sender Message"}
	headings := recipientHeadingLines(text)
	assertRecipientHeadingHierarchy(t, headings)
	if !slices.Equal(headings, want) || !strings.Contains(text, "```markdown\n# literal fenced heading\n## another literal heading\n```") {
		t.Fatal("generated hierarchy changed template structure or fenced bytes", headings, text)
	}
}

func recipientHeadingLines(text string) []string {
	var headings []string
	inFence := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "```") {
			inFence = !inFence
		} else if !inFence && strings.HasPrefix(line, "#") {
			headings = append(headings, line)
		}
	}
	return headings
}

func assertRecipientHeadingHierarchy(t *testing.T, headings []string) {
	t.Helper()
	h1, previous := 0, 0
	for _, heading := range headings {
		level := len(heading) - len(strings.TrimLeft(heading, "#"))
		if level == 1 {
			h1++
		}
		if level > previous+1 {
			t.Fatal("generated headings skip a level", headings)
		}
		previous = level
	}
	if h1 != 1 {
		t.Fatal("generated recipient context must have one H1", headings)
	}
}

// Fenced examples are opaque to the repository formatter; validate their
// Markdown structure explicitly as well as the actual renderer output above.
func TestRecipientMarkdownDocumentedExampleHasOneTitle(t *testing.T) {
	raw, err := helpdata.Content.ReadFile("recipient-markdown.md")
	if err != nil {
		t.Fatal(err)
	}
	_, example, ok := strings.Cut(string(raw), "````markdown\n")
	if !ok {
		t.Fatal("missing documented recipient example")
	}
	example, _, ok = strings.Cut(example, "\n````")
	if !ok {
		t.Fatal("unclosed documented recipient example")
	}
	assertRecipientHeadingHierarchy(t, recipientHeadingLines(example))
}

func TestRemoteContactIsListedOnlyForTheConfiguredInterface(t *testing.T) {
	topology := config.WorkspaceTopology{InterfaceNode: "messenger", ExternalRoot: "/var/tmp/ext", Edges: map[string][]string{"messenger": {"worker"}, "worker": {"messenger"}}}
	if got := recipientAddresses(topology, "messenger"); !slices.Equal(got, []string{"remote", "worker"}) {
		t.Fatal("interface lacks the remote contact", got)
	}
	if got := recipientAddresses(topology, "worker"); !slices.Equal(got, []string{"messenger"}) {
		t.Fatal("non-interface node can see remote", got)
	}
	topology.ExternalRoot = ""
	if got := recipientAddresses(topology, "messenger"); !slices.Equal(got, []string{"worker"}) {
		t.Fatal("remote listed without an external binding", got)
	}
}
