package workspace

import (
	"encoding/json"
	"strings"
	"testing"
)

func graphPane(title, root string, scope *StatusScope, status *NodeStatus, reason string) StatusPane {
	return StatusPane{ID: "%" + title, Title: title, Workspace: root, Scope: scope, Status: status, Reason: reason}
}

func graphSession(id, name string, panes ...StatusPane) StatusSession {
	return StatusSession{ID: id, Name: name, Windows: []StatusWindow{{Panes: panes}}}
}

func TestTeamGraphKeepsUnattributedChildWithReason(t *testing.T) {
	scope := &StatusScope{Edges: map[string][]string{"interface": {"worker"}}, Interface: "interface"}
	parent := graphSession("$0", "root",
		graphPane("interface", "~/a", scope, &NodeStatus{Node: "interface"}, ""),
		graphPane("worker", "~/a", scope, &NodeStatus{Node: "worker"}, ""))
	child := graphSession("$1", "leaf", graphPane("shell", "~/a/leaf", nil, nil, "configuration attribution unavailable: workspace owner liveness is unknown"))
	g := BuildTeamGraph(ServerStatus{AsOf: "t", Sessions: []StatusSession{parent, child}})
	if len(g.Sessions) != 2 {
		t.Fatalf("session dropped: %+v", g.Sessions)
	}
	leaf := g.Sessions[1]
	// Parent/Children list observed edges only; the unknown edge lives in links[].
	if leaf.Interface != GraphInterfaceUnknown || leaf.Parent != "" || leaf.State != GraphUnknown {
		t.Fatalf("leaf = %+v", leaf)
	}
	if g.Sessions[0].State != GraphObserved || len(g.Sessions[0].Children) != 0 {
		t.Fatalf("parent = %+v", g.Sessions[0])
	}
	var pc, in *GraphLink
	for i := range g.Links {
		switch g.Links[i].Kind {
		case GraphLinkParentChild:
			pc = &g.Links[i]
		case GraphLinkInSession:
			in = &g.Links[i]
		}
	}
	if pc == nil || pc.State != GraphUnknown || pc.Reason != "leaf: configuration attribution unavailable: workspace owner liveness is unknown" {
		t.Fatalf("parent-child link = %+v", pc)
	}
	if in == nil || in.State != GraphObserved {
		t.Fatalf("in-session link = %+v", in)
	}
}

func TestTeamGraphNearestParentAndStrictContainment(t *testing.T) {
	mk := func(id, name, root string) StatusSession {
		s := &StatusScope{Edges: map[string][]string{}, Interface: "i"}
		return graphSession(id, name, graphPane("i", root, s, &NodeStatus{Node: "i"}, ""))
	}
	g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{
		mk("$0", "top", "~/a"), mk("$1", "mid", "~/a/b"), mk("$2", "low", "~/a/b/c"), mk("$3", "sibling", "~/ab"),
	}})
	want := map[string]string{"$0": "", "$1": "$0", "$2": "$1", "$3": ""}
	for _, s := range g.Sessions {
		if s.Parent != want[s.ID] {
			t.Fatalf("%s parent = %q want %q", s.Name, s.Parent, want[s.ID])
		}
	}
}

func TestTeamGraphSharedRootIsAmbiguous(t *testing.T) {
	mk := func(id, name string) StatusSession {
		s := &StatusScope{Edges: map[string][]string{}, Interface: "i"}
		return graphSession(id, name, graphPane("i", "~/a", s, &NodeStatus{Node: "i"}, ""))
	}
	g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{mk("$0", "x"), mk("$1", "y")}})
	for _, s := range g.Sessions {
		if s.State != GraphAmbiguous || s.Parent != "" {
			t.Fatalf("session = %+v", s)
		}
	}
}

func TestTeamGraphInSessionLinkUnknownWhenEndpointHasNoLiveRow(t *testing.T) {
	scope := &StatusScope{Edges: map[string][]string{"interface": {"worker"}}, Interface: "interface"}
	s := graphSession("$0", "s",
		graphPane("interface", "~/a", scope, &NodeStatus{Node: "interface"}, ""),
		graphPane("worker", "~/a", scope, &NodeStatus{Node: "worker", Reason: "context deadline exceeded"}, ""))
	g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{s}})
	if len(g.Links) != 1 || g.Links[0].State != GraphUnknown || g.Links[0].Reason != "worker: context deadline exceeded" {
		t.Fatalf("links = %+v", g.Links)
	}
}

func TestTeamGraphPassesCoverageThrough(t *testing.T) {
	g := BuildTeamGraph(ServerStatus{AsOf: "x", Coverage: StatusCoverage{Complete: false, Reason: "bounded"}})
	if g.AsOf != "x" || g.Coverage.Complete || g.Coverage.Reason != "bounded" || g.Sessions == nil || g.Links == nil {
		t.Fatalf("graph = %+v", g)
	}
}

func scopedSession(id, name, root string) StatusSession {
	s := &StatusScope{Edges: map[string][]string{}, Interface: "i"}
	return graphSession(id, name, graphPane("i", root, s, &NodeStatus{Node: "i"}, ""))
}

func linkFor(g TeamGraph, to string) *GraphLink {
	for i := range g.Links {
		if g.Links[i].Kind == GraphLinkParentChild && g.Links[i].To == to {
			return &g.Links[i]
		}
	}
	return nil
}

func TestTeamGraphParentIsAmbiguousPastSharedNearestRoot(t *testing.T) {
	g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{
		scopedSession("$0", "A", "~/a"), scopedSession("$1", "B", "~/a/b"),
		scopedSession("$2", "C", "~/a/b"), scopedSession("$3", "D", "~/a/b/c"),
	}})
	var d GraphSession
	for _, s := range g.Sessions {
		if s.Name == "D" {
			d = s
		}
	}
	l := linkFor(g, "D")
	if d.Parent != "" || l == nil || l.State != GraphAmbiguous || l.From != "?" || !strings.Contains(l.Reason, "B, C") {
		t.Fatalf("D = %+v link = %+v", d, l)
	}
}

func TestTeamGraphUnattributedSessionIsNotAParent(t *testing.T) {
	top := scopedSession("$0", "top", "~/a")
	mid := graphSession("$1", "mid", graphPane("sh", "~/a/m", nil, nil, "configuration attribution unavailable: workspace owner liveness is unknown"))
	low := scopedSession("$2", "low", "~/a/m/l")
	g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{top, mid, low}})
	for _, s := range g.Sessions {
		if s.Name == "low" && s.Parent != "" {
			t.Fatalf("low skipped past unattributed mid to %q", s.Parent)
		}
		if s.Name == "top" && len(s.Children) != 0 {
			t.Fatalf("top children = %v", s.Children)
		}
	}
	l := linkFor(g, "low")
	if l == nil || l.State != GraphUnknown || l.From != "mid" || !strings.Contains(l.Reason, "not treated as a parent") {
		t.Fatalf("low link = %+v", l)
	}
	if m := linkFor(g, "mid"); m == nil || m.State != GraphUnknown || m.From != "top" {
		t.Fatalf("mid link = %+v", m)
	}
}

func TestTeamGraphJSONCarriesNonAuthorizationNote(t *testing.T) {
	raw, err := json.Marshal(BuildTeamGraph(ServerStatus{AsOf: "t", Server: StatusServer{PID: 7}}))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if v, ok := out["authorizes_send"].(bool); !ok || v {
		t.Fatalf("authorizes_send = %v in %s", out["authorizes_send"], raw)
	}
	if n, _ := out["note"].(string); n != GraphNote || !strings.Contains(n, "never authorizes a send") {
		t.Fatalf("note = %q", n)
	}
	server, _ := out["server"].(map[string]any)
	if out["version"] != float64(1) || server["pid"] != float64(7) {
		t.Fatalf("missing version/server.pid in %s", raw)
	}
}

func TestTeamGraphInterfaceMatchesStatusNodeNotTitle(t *testing.T) {
	scope := &StatusScope{Edges: map[string][]string{}, Interface: "interface"}
	// Title says interface but the attributed status row names another node.
	s := graphSession("$0", "s", graphPane("interface", "~/a", scope, &NodeStatus{Node: "worker"}, ""))
	g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{s}})
	if g.Sessions[0].State == GraphObserved {
		t.Fatalf("interface matched on title: %+v", g.Sessions[0])
	}
}

func sessionByName(t *testing.T, g TeamGraph, name string) GraphSession {
	t.Helper()
	for _, s := range g.Sessions {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no session %q in %+v", name, g.Sessions)
	return GraphSession{}
}

func TestTeamGraphRootlessSessionBetweenBlocksObservedLink(t *testing.T) {
	top := scopedSession("$0", "top", "~/a")
	// No scope and panes in two roots: its location is unknown, but one root
	// lies between top and low, so send would be blocked.
	rootless := graphSession("$1", "rootless",
		graphPane("sh", "~/a/x", nil, nil, "configuration attribution unavailable: workspace owner liveness is unknown"),
		graphPane("sh2", "~/z", nil, nil, ""))
	low := scopedSession("$2", "low", "~/a/x/low")
	g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{top, rootless, low}})
	if s := sessionByName(t, g, "low"); s.Parent != "" {
		t.Fatalf("low linked past rootless session: %+v", s)
	}
	l := linkFor(g, "low")
	if l == nil || l.State != GraphUnknown || l.From != "top" || l.Session != "low" || !strings.Contains(l.Reason, "rootless") {
		t.Fatalf("link = %+v", l)
	}
}

func TestTeamGraphSingleNonLiveInterfaceRowStillFixesRoot(t *testing.T) {
	scope := &StatusScope{Edges: map[string][]string{}, Interface: "i"}
	mid := graphSession("$1", "mid",
		graphPane("i", "~/a/m", scope, &NodeStatus{Node: "i", Reason: "interface pane is not attested"}, ""),
		graphPane("other", "~/elsewhere", nil, nil, ""))
	g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{scopedSession("$0", "top", "~/a"), mid, scopedSession("$2", "low", "~/a/m/low")}})
	if m := sessionByName(t, g, "mid"); m.Root != "~/a/m" || m.State != GraphUnknown {
		t.Fatalf("mid = %+v", m)
	}
	if l := linkFor(g, "low"); l == nil || l.State != GraphUnknown || l.From != "mid" || l.Session != "low" {
		t.Fatalf("low link = %+v", l)
	}
	if sessionByName(t, g, "low").Parent != "" {
		t.Fatal("low skipped past the not-attested mid session")
	}
}

func TestTeamGraphParentChildLinksNameTheChildSession(t *testing.T) {
	g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{
		scopedSession("$0", "top", "~/a"), scopedSession("$1", "kid", "~/a/k"),
		scopedSession("$2", "x", "~/b"), scopedSession("$3", "y", "~/b"),
	}})
	for _, l := range g.Links {
		if l.Kind == GraphLinkParentChild && l.Session != l.To {
			t.Fatalf("link.session must be the child: %+v", l)
		}
	}
	if l := linkFor(g, "kid"); l == nil || l.State != GraphObserved || l.From != "top" {
		t.Fatalf("kid link = %+v", l)
	}
}

func TestTeamGraphConflictingScopesAreUnknown(t *testing.T) {
	a := &StatusScope{Fingerprint: "a", Interface: "i", Edges: map[string][]string{}}
	b := &StatusScope{Fingerprint: "b", Interface: "i", Edges: map[string][]string{}}
	s := graphSession("$0", "s", graphPane("i", "~/a", a, &NodeStatus{Node: "i"}, ""), graphPane("j", "~/a", b, &NodeStatus{Node: "j"}, ""))
	got := sessionByName(t, BuildTeamGraph(ServerStatus{Sessions: []StatusSession{s}}), "s")
	if got.State != GraphUnknown || got.Interface != GraphInterfaceUnknown || got.Reason != "conflicting saved configuration scopes in one session" {
		t.Fatalf("session = %+v", got)
	}
}

func TestTeamGraphMultiRootPanesAreAmbiguousWithoutRoot(t *testing.T) {
	s := graphSession("$0", "s", graphPane("a", "~/a", nil, nil, ""), graphPane("b", "~/b", nil, nil, ""))
	got := sessionByName(t, BuildTeamGraph(ServerStatus{Sessions: []StatusSession{s}}), "s")
	if got.Root != "" || got.State != GraphAmbiguous || !strings.Contains(got.Reason, "span several workspace roots") {
		t.Fatalf("session = %+v", got)
	}
}

func TestTeamGraphSeveralInterfaceRowsAreNotObserved(t *testing.T) {
	scope := &StatusScope{Edges: map[string][]string{}, Interface: "i"}
	s := graphSession("$0", "s",
		graphPane("i", "~/a", scope, &NodeStatus{Node: "i"}, ""), graphPane("i2", "~/a", scope, &NodeStatus{Node: "i"}, ""))
	got := sessionByName(t, BuildTeamGraph(ServerStatus{Sessions: []StatusSession{s}}), "s")
	if got.State == GraphObserved || !strings.Contains(got.Reason, "several status rows") {
		t.Fatalf("session = %+v", got)
	}
}

func TestTeamGraphDeadAndLinkedPanesAreNeverLive(t *testing.T) {
	for _, mutate := range []func(*StatusPane){func(p *StatusPane) { p.Dead = true }, func(p *StatusPane) { p.Linked = true }} {
		scope := &StatusScope{Edges: map[string][]string{"i": {"w"}}, Interface: "i"}
		iface := graphPane("i", "~/a", scope, &NodeStatus{Node: "i"}, "")
		worker := graphPane("w", "~/a", scope, &NodeStatus{Node: "w"}, "")
		mutate(&worker)
		g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{graphSession("$0", "s", iface, worker)}})
		if len(g.Links) != 1 || g.Links[0].State != GraphUnknown || g.Links[0].Reason != "w: pane is dead or linked" {
			t.Fatalf("links = %+v", g.Links)
		}
		dead := iface
		mutate(&dead)
		if s := sessionByName(t, BuildTeamGraph(ServerStatus{Sessions: []StatusSession{graphSession("$0", "s", dead)}}), "s"); s.State == GraphObserved {
			t.Fatalf("dead/linked interface observed: %+v", s)
		}
	}
}

func TestTeamGraphHomeRootContainsChildren(t *testing.T) {
	g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{scopedSession("$0", "home", "~"), scopedSession("$1", "kid", "~/k")}})
	if sessionByName(t, g, "kid").Parent != "$0" {
		t.Fatalf("sessions = %+v", g.Sessions)
	}
}

func TestTeamGraphUnattributedSessionKeepsRowReasonVerbatim(t *testing.T) {
	const why = "configuration attribution unavailable: workspace owner liveness is unknown"
	s := graphSession("$0", "leaf", graphPane("sh", "~/l", nil, nil, why))
	got := sessionByName(t, BuildTeamGraph(ServerStatus{Sessions: []StatusSession{s}}), "leaf")
	if got.Reason != why || got.State != GraphUnknown {
		t.Fatalf("session = %+v", got)
	}
}

func TestTeamGraphRootlessPaneAtParentOrChildRootIsNeverObserved(t *testing.T) {
	for name, rootless := range map[string][]StatusPane{
		"at the parent root": {graphPane("sh", "~/a", nil, nil, ""), graphPane("sh2", "~/b", nil, nil, "")},
		"at the child root":  {graphPane("sh", "~/a/d", nil, nil, ""), graphPane("sh2", "~/b", nil, nil, "")},
	} {
		t.Run(name, func(t *testing.T) {
			g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{
				scopedSession("$0", "A", "~/a"), graphSession("$1", "O", rootless...), scopedSession("$2", "D", "~/a/d"),
			}})
			l := linkFor(g, "D")
			if l == nil || l.State != GraphUnknown || !strings.Contains(l.Reason, "O") {
				t.Fatalf("link = %+v", l)
			}
			if sessionByName(t, g, "D").Parent != "" {
				t.Fatalf("D got a parent despite the rootless session: %+v", g.Sessions)
			}
		})
	}
}

// Parent and Children are observed edges only: an unknown or ambiguous parent
// edge never appears there, and stays in links[] with its state and reason.
func TestTeamGraphParentChildrenListOnlyObservedEdges(t *testing.T) {
	const why = "configuration attribution unavailable: workspace owner liveness is unknown"
	top := scopedSession("$0", "top", "~/a")
	ok := scopedSession("$1", "ok", "~/a/ok")
	unknown := graphSession("$2", "unk", graphPane("sh", "~/a/unk", nil, nil, why))
	g := BuildTeamGraph(ServerStatus{Sessions: []StatusSession{top, ok, unknown}})
	if got := sessionByName(t, g, "top").Children; len(got) != 1 || got[0] != "$1" {
		t.Fatalf("top children = %v, want only the observed child $1", got)
	}
	if p := sessionByName(t, g, "ok").Parent; p != "$0" {
		t.Fatalf("observed child parent = %q", p)
	}
	if p := sessionByName(t, g, "unk").Parent; p != "" {
		t.Fatalf("unknown edge leaked into Parent: %q", p)
	}
	if l := linkFor(g, "unk"); l == nil || l.State != GraphUnknown || l.From != "top" || l.Reason != "unk: "+why {
		t.Fatalf("unknown link = %+v", l)
	}
	if l := linkFor(g, "ok"); l == nil || l.State != GraphObserved {
		t.Fatalf("observed link = %+v", l)
	}
}
