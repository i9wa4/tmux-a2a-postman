package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/i9wa4/tmux-a2a-postman/internal/workspace"
)

func TestRenderTeamGraphShowsPartialCoverageAndReasons(t *testing.T) {
	g := workspace.TeamGraph{
		AsOf:     "2026-12-06T09:00:00Z",
		Coverage: workspace.StatusCoverage{Complete: false, Reason: "mail snapshot exceeds bounded scan", Enumerated: 3, Captured: 2, Unavailable: 1},
		Sessions: []workspace.GraphSession{{ID: "$0", Name: "leaf", Interface: "unknown", State: "unknown", Reason: "context deadline exceeded", Nodes: []string{}, Children: []string{}}},
		Links:    []workspace.GraphLink{},
	}
	out := RenderTeamGraph(g, time.Date(2026, 12, 6, 9, 1, 0, 0, time.UTC))
	for _, want := range []string{"as_of 2026-12-06T09:00:00Z (1m0s ago)", "coverage: PARTIAL (complete=false) - mail snapshot exceeds bounded scan", "not verified", "leaf ($0)", "interface=unknown [unknown] - context deadline exceeded"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestGetGraphDispatchUsesCommonConfigAndOwnHandler(t *testing.T) {
	var got []string
	result := Dispatch("get-graph", []string{"--json"}, Config{ConfigPath: "/private/postman.md"}, Handlers{
		GetGraph: func(args []string) error { got = args; return nil },
	})
	if result.Err != nil || strings.Join(got, " ") != "--config /private/postman.md --json" {
		t.Fatalf("result=%+v args=%v", result, got)
	}
}

func TestParseGraphArgs(t *testing.T) {
	for _, tc := range []struct {
		args []string
		json bool
		ok   bool
	}{
		{nil, false, true},
		{[]string{"--json"}, true, true},
		{[]string{"--json=true"}, true, true},
		{[]string{"--json=false"}, false, true},
		{[]string{"--config", "/x", "--json"}, true, true},
		{[]string{"--json=maybe"}, false, false},
		{[]string{"--json", "--json"}, true, false},
		{[]string{"extra"}, false, false},
		{[]string{"--nope"}, false, false},
	} {
		got, err := parseGraphArgs(tc.args)
		if (err == nil) != tc.ok || (tc.ok && got != tc.json) {
			t.Fatalf("%v: json=%v err=%v", tc.args, got, err)
		}
	}
}

func TestRenderTeamGraphEscapesControlCharacters(t *testing.T) {
	g := workspace.TeamGraph{
		AsOf:     "x",
		Coverage: workspace.StatusCoverage{Complete: true},
		Sessions: []workspace.GraphSession{{ID: "$0", Name: "evil\x1b[31m\nname", Interface: "unknown", State: "unknown", Reason: "bad\x07", Nodes: []string{}, Children: []string{}}},
		Links:    []workspace.GraphLink{{Kind: "in-session", Session: "s", From: "a\x1b", To: "b", State: "unknown", Reason: "r\r"}},
	}
	out := RenderTeamGraph(g, time.Now())
	if strings.ContainsAny(out, "\x1b\x07\r") || strings.Contains(out, "evil\x1b") || !strings.Contains(out, "evil\\x1b[31m\\x0aname") {
		t.Fatalf("unescaped output:\n%q", out)
	}
	if !strings.Contains(out, "only the saved snapshot of this tmux server") {
		t.Fatalf("missing snapshot caveat:\n%s", out)
	}
}

func TestSafeTextEscapesBidiSeparatorsAndInvalidBytes(t *testing.T) {
	// A right-to-left override, line and paragraph separators and zero-width
	// characters can reorder, split or hide a session name; an invalid byte
	// must keep its own value rather than print as U+FFFD's low byte.
	// \xff and \xc3 differ from the low byte of U+FFFD (0xfd), so the old
	// handling, which printed 0xfd for every invalid byte, fails this test.
	got := safeText("a" + string(rune(0x202e)) + "b" + string(rune(0x2028)) + "c" + string(rune(0x2029)) + "d" + string(rune(0x200b)) + "e\xfff\xc3")
	for _, bad := range []rune{0x202e, 0x2028, 0x2029, 0x200b} {
		if strings.ContainsRune(got, bad) {
			t.Fatalf("raw character U+%04X survived: %q", bad, got)
		}
	}
	for _, want := range []string{"\\u{202E}", "\\u{2028}", "\\u{2029}", "\\u{200B}", "e\\xfff\\xc3"} {
		if !strings.Contains(got, want) {
			t.Fatalf("escape %q missing: %q", want, got)
		}
	}
	// A real U+FFFD in the text is valid UTF-8 and must stay U+FFFD.
	if replacement := string(rune(0xfffd)); safeText("x"+replacement+"y") != "x"+replacement+"y" {
		t.Fatalf("a real U+FFFD was rewritten: %q", safeText("x"+replacement+"y"))
	}
	if safeText("Zoë-東京_1") != "Zoë-東京_1" {
		t.Fatal("ordinary names must pass through unchanged")
	}
}

func TestRenderTeamGraphSaysWhenAgeIsUnknown(t *testing.T) {
	now := time.Date(2026, 12, 6, 9, 0, 30, 0, time.UTC)
	for _, asOf := range []string{"not-a-time", "", "2026-12-06T10:00:00Z"} {
		g := workspace.TeamGraph{AsOf: asOf, Coverage: workspace.StatusCoverage{Complete: true}}
		if out := RenderTeamGraph(g, now); !strings.Contains(out, "(age unknown)") {
			t.Fatalf("as_of %q: age not marked unknown:\n%s", asOf, out)
		}
	}
	g := workspace.TeamGraph{AsOf: "2026-12-06T09:00:00Z", Coverage: workspace.StatusCoverage{Complete: true}}
	if out := RenderTeamGraph(g, now); !strings.Contains(out, "(30s ago)") || strings.Contains(out, "age unknown") {
		t.Fatalf("a valid past as_of must show its age:\n%s", out)
	}
}

func TestRunGraphJSONAndTextWriters(t *testing.T) {
	status := workspace.ServerStatus{AsOf: "2026-12-06T09:00:00Z", Server: workspace.StatusServer{PID: 42}, Coverage: workspace.StatusCoverage{Complete: true, Enumerated: 1}}
	read := func() (workspace.ServerStatus, error) { return status, nil }
	var out bytes.Buffer
	if err := runGraph(&out, []string{"--json"}, read, time.Now()); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil || doc["authorizes_send"] != false || doc["as_of"] != status.AsOf {
		t.Fatalf("json = %s err=%v", out.String(), err)
	}
	out.Reset()
	if err := runGraph(&out, nil, read, time.Date(2026, 12, 6, 9, 0, 30, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"coverage: complete (1 panes)", "no sessions in the saved snapshot", "(30s ago)"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "PARTIAL") {
		t.Fatalf("complete coverage rendered as partial:\n%s", out.String())
	}
}

func TestRunGraphUnavailableAndArgumentErrors(t *testing.T) {
	boom := errors.New("saved status is missing\x1b[2J")
	read := func() (workspace.ServerStatus, error) { return workspace.ServerStatus{}, boom }
	var out bytes.Buffer
	if err := runGraph(&out, nil, read, time.Now()); !errors.Is(err, boom) || out.String() != "unavailable: saved status is missing\\x1b[2J\n" {
		t.Fatalf("text: err=%v out=%q", err, out.String())
	}
	out.Reset()
	if err := runGraph(&out, []string{"--json"}, read, time.Now()); err == nil || !strings.Contains(out.String(), `"status":"unavailable"`) {
		t.Fatalf("json: err=%v out=%q", err, out.String())
	}
	out.Reset()
	called := false
	if err := runGraph(&out, []string{"extra"}, func() (workspace.ServerStatus, error) { called = true; return workspace.ServerStatus{}, nil }, time.Now()); err == nil || called {
		t.Fatalf("positional argument accepted: err=%v called=%v", err, called)
	}
}

func TestRunWorkspaceGetGraphIsReadOnlyAndUnavailableWithoutTmux(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", home+"/state")
	t.Setenv("TMUX", "")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdout
	os.Stdout = w
	runErr := RunWorkspaceGetGraph(nil)
	os.Stdout = saved
	_ = w.Close()
	var out bytes.Buffer
	_, _ = out.ReadFrom(r)
	if runErr == nil || !strings.HasPrefix(out.String(), "unavailable: ") {
		t.Fatalf("err=%v out=%q", runErr, out.String())
	}
	entries, _ := os.ReadDir(home)
	if len(entries) != 0 {
		t.Fatalf("get-graph created state: %v", entries)
	}
}

func TestRenderTeamGraphPrintsParentAndChildrenOnlyForObservedEdges(t *testing.T) {
	scope := &workspace.StatusScope{Edges: map[string][]string{}, Interface: "i"}
	scoped := func(id, name, root string) workspace.StatusSession {
		return workspace.StatusSession{ID: id, Name: name, Windows: []workspace.StatusWindow{{Panes: []workspace.StatusPane{
			{ID: "%" + id, Title: "i", Workspace: root, Scope: scope, Status: &workspace.NodeStatus{Node: "i"}},
		}}}}
	}
	unattributed := workspace.StatusSession{ID: "$2", Name: "leaf", Windows: []workspace.StatusWindow{{Panes: []workspace.StatusPane{
		{ID: "%2", Title: "sh", Workspace: "~/a/leaf", Reason: "context deadline exceeded"},
	}}}}
	g := workspace.BuildTeamGraph(workspace.ServerStatus{Sessions: []workspace.StatusSession{scoped("$0", "top", "~/a"), scoped("$1", "kid", "~/a/kid"), unattributed}})
	out := RenderTeamGraph(g, time.Now())
	if strings.Count(out, "    parent: top\n") != 1 || strings.Count(out, "    children: kid\n") != 1 {
		t.Fatalf("observed edge not shown exactly once:\n%s", out)
	}
	if strings.Contains(out, "children: kid, leaf") || strings.Contains(out, "children: leaf") {
		t.Fatalf("unknown edge printed in children:\n%s", out)
	}
	if !strings.Contains(out, "parent-child: top -> leaf [unknown] - leaf: context deadline exceeded") {
		t.Fatalf("unknown link missing from links:\n%s", out)
	}
}
