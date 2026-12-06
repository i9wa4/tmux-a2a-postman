package workspace

import (
	"fmt"
	"sort"
	"strings"
)

// Graph link states. "observed" is deliberately not "verified": verification
// happens only at send time, and an observed link never authorizes a send.
const (
	GraphObserved  = "observed"
	GraphUnknown   = "unknown"
	GraphAmbiguous = "ambiguous"

	GraphLinkInSession   = "in-session"
	GraphLinkParentChild = "parent-child"

	// GraphInterfaceUnknown is shown when a session's interface node cannot be
	// attributed from saved status. The role is never guessed.
	GraphInterfaceUnknown = "unknown"

	// GraphNote is carried in every JSON document so the limit travels with the data.
	GraphNote = "observed is not verified: this derived view of the saved status never authorizes a send; routes are verified at send time"
)

// TeamGraph is a non-authoritative derived view of one saved server status
// (#1157). Every field comes from the snapshot's saved rows; it adds no
// authority and AuthorizesSend is always false.
type TeamGraph struct {
	Version        int            `json:"version"`
	Server         StatusServer   `json:"server"`
	AsOf           string         `json:"as_of"`
	Coverage       StatusCoverage `json:"coverage"`
	AuthorizesSend bool           `json:"authorizes_send"`
	Note           string         `json:"note"`
	Sessions       []GraphSession `json:"sessions"`
	Links          []GraphLink    `json:"links"`
}

// GraphSession is never dropped, even when its configuration cannot be
// attributed; State and Reason then explain why.
type GraphSession struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Root      string   `json:"root,omitempty"`
	Interface string   `json:"interface_node"`
	Nodes     []string `json:"nodes"`
	State     string   `json:"state"`
	Reason    string   `json:"reason,omitempty"`
	Parent    string   `json:"parent,omitempty"`
	Children  []string `json:"children"`
}

// GraphLink connects two nodes of one session (in-session; From/To are node
// names) or two sessions (parent-child; From/To are session names, and From is
// "?" when no single enclosing session can be named).
type GraphLink struct {
	Kind    string `json:"kind"`
	Session string `json:"session"`
	From    string `json:"from"`
	To      string `json:"to"`
	State   string `json:"state"`
	Reason  string `json:"reason,omitempty"`
}

// LinkVerifier is the seam for send-time style per-link verification, planned
// with the directory-verification work in #1080 (Postman: contacts list drops a
// child). This projection does not implement it. The link's Kind says whether
// From/To are node names (in-session) or session names (parent-child).
type LinkVerifier interface {
	VerifyLink(link GraphLink) (state, reason string)
}

type graphView struct {
	session  StatusSession
	root     string
	rootNote string // why this session's root is ambiguous
	scope    *StatusScope
	// paneRoots are the distinct pane workspaces; for a session whose own
	// root cannot be named they bound where it might sit.
	paneRoots []string
	scopeErr  string
	ifaceOK   bool
	ifaceWhy  string
}

// BuildTeamGraph derives sessions, in-session links and parent/child links from
// one saved status. A parent is the nearest session root that strictly contains
// the child's root, using directoryContains. Differences from send: send
// enumerates live interfaces natively and fails on any shared root; this view
// reads saved rows, shows a shared root as ambiguous, and only an attributed
// live interface can be a parent. A shorter enclosing root is never skipped to
// reach a more distant, better-attributed one.
func BuildTeamGraph(status ServerStatus) TeamGraph {
	graph := TeamGraph{
		Version: 1, Server: status.Server, AsOf: status.AsOf, Coverage: status.Coverage,
		Note: GraphNote, Sessions: []GraphSession{}, Links: []GraphLink{},
	}
	views := make([]graphView, 0, len(status.Sessions))
	for _, s := range status.Sessions {
		views = append(views, newGraphView(s))
	}
	byRoot := map[string][]int{}
	for i, v := range views {
		if v.root != "" {
			byRoot[v.root] = append(byRoot[v.root], i)
		}
	}
	for _, same := range byRoot {
		if len(same) > 1 {
			for _, i := range same {
				views[i].rootNote = "ambiguous: workspace root " + views[i].root + " is shared by several sessions"
			}
		}
	}
	parents := map[string]string{}
	var parentLinks []GraphLink
	for _, v := range views {
		if v.root == "" {
			continue
		}
		if v.rootNote != "" {
			parentLinks = append(parentLinks, GraphLink{Kind: GraphLinkParentChild, Session: v.session.Name, From: "?", To: v.session.Name, State: GraphAmbiguous, Reason: v.rootNote})
			continue
		}
		nearest := ""
		for root := range byRoot {
			if directoryContains(root, v.root) && len(root) > len(nearest) {
				nearest = root
			}
		}
		// A session without a nameable root may still sit between the child
		// and its apparent parent; send would block, so never link past it.
		if blockers := rootlessBetween(views, v, nearest); len(blockers) > 0 {
			from := "?"
			if nearest != "" && len(byRoot[nearest]) == 1 {
				from = views[byRoot[nearest][0]].session.Name
			}
			parentLinks = append(parentLinks, GraphLink{
				Kind: GraphLinkParentChild, Session: v.session.Name, From: from, To: v.session.Name, State: GraphUnknown,
				Reason: "session " + strings.Join(blockers, ", ") + " has panes in a workspace between the parent and this child but no single attributed root, so the parent cannot be confirmed",
			})
			continue
		}
		if nearest == "" {
			continue
		}
		candidates := byRoot[nearest]
		if len(candidates) > 1 {
			names := make([]string, 0, len(candidates))
			for _, i := range candidates {
				names = append(names, views[i].session.Name)
			}
			sort.Strings(names)
			parentLinks = append(parentLinks, GraphLink{
				Kind: GraphLinkParentChild, Session: v.session.Name, From: "?", To: v.session.Name, State: GraphAmbiguous,
				Reason: "ambiguous: nearest enclosing workspace root " + nearest + " is shared by sessions " + strings.Join(names, ", "),
			})
			continue
		}
		parent := views[candidates[0]]
		link := GraphLink{Kind: GraphLinkParentChild, Session: v.session.Name, From: parent.session.Name, To: v.session.Name, State: GraphObserved}
		switch {
		case !parent.ifaceOK:
			link.State = GraphUnknown
			link.Reason = "nearest enclosing session " + parent.session.Name + " has no attributed live interface, so it is not treated as a parent: " + parent.reasonOrDefault()
		case !v.ifaceOK:
			// Parent/Children list observed edges only; this edge is unknown,
			// so it appears only in links[] with its state and reason.
			link.State = GraphUnknown
			link.Reason = v.session.Name + ": " + v.reasonOrDefault()
		default:
			parents[v.session.ID] = parent.session.ID
		}
		parentLinks = append(parentLinks, link)
	}
	children := map[string][]string{}
	for _, v := range views {
		if p, ok := parents[v.session.ID]; ok {
			children[p] = append(children[p], v.session.ID)
		}
	}
	for _, v := range views {
		gs := GraphSession{
			ID: v.session.ID, Name: v.session.Name, Root: v.root, Interface: GraphInterfaceUnknown,
			Nodes: []string{}, State: GraphUnknown, Parent: parents[v.session.ID], Children: children[v.session.ID],
		}
		if gs.Children == nil {
			gs.Children = []string{}
		}
		switch {
		case v.rootNote != "":
			gs.State, gs.Reason = GraphAmbiguous, v.rootNote
		case v.scope == nil:
			gs.Reason = v.scopeErr
		default:
			gs.Interface = v.scope.Interface
			gs.Nodes = graphNodes(v.scope)
			if v.ifaceOK {
				gs.State = GraphObserved
			} else {
				gs.Reason = v.ifaceWhy
			}
		}
		graph.Sessions = append(graph.Sessions, gs)
		if v.scope != nil {
			graph.Links = append(graph.Links, inSessionLinks(v)...)
		}
	}
	graph.Links = append(graph.Links, parentLinks...)
	return graph
}

// rootlessBetween names sessions with no single root whose pane workspaces lie
// within the nearest enclosing root (or anywhere, when none) and contain the
// child. Both ends are inclusive: a pane exactly at the parent's or the child's
// root makes send fail as ambiguous, so it must never read as observed.
func rootlessBetween(views []graphView, child graphView, nearest string) []string {
	var names []string
	for _, o := range views {
		if o.root != "" || o.session.ID == child.session.ID {
			continue
		}
		for _, r := range o.paneRoots {
			if (r == child.root || directoryContains(r, child.root)) && (nearest == "" || r == nearest || directoryContains(nearest, r)) {
				names = append(names, o.session.Name)
				break
			}
		}
	}
	sort.Strings(names)
	return names
}

func (v graphView) reasonOrDefault() string {
	if v.ifaceWhy != "" {
		return v.ifaceWhy
	}
	if v.scopeErr != "" {
		return v.scopeErr
	}
	return "interface not attributed in this snapshot"
}

// graphPaneLive is the single liveness rule for every endpoint: the pane is
// neither dead nor linked and has an attributed status row with no reason.
func graphPaneLive(p StatusPane) (bool, string) {
	switch {
	case p.Dead || p.Linked:
		return false, "pane is dead or linked"
	case p.Status == nil:
		if p.Reason != "" {
			return false, p.Reason
		}
		return false, "no attributed status row"
	case p.Status.Reason != "":
		return false, p.Status.Reason
	case p.Reason != "":
		return false, p.Reason
	}
	return true, ""
}

func newGraphView(s StatusSession) graphView {
	v := graphView{session: s}
	roots := map[string]bool{}
	fingerprints := map[string]bool{}
	var firstReason string
	var scopePanes []StatusPane
	for _, w := range s.Windows {
		for _, p := range w.Panes {
			if p.Workspace != "" {
				roots[p.Workspace] = true
			}
			if firstReason == "" {
				firstReason = paneReason(p)
			}
			if p.Scope != nil {
				fingerprints[p.Scope.Fingerprint] = true
				if v.scope == nil {
					v.scope = p.Scope
				}
				scopePanes = append(scopePanes, p)
			}
		}
	}
	if len(fingerprints) > 1 {
		v.scope = nil
		v.scopeErr = "conflicting saved configuration scopes in one session"
	}
	if v.scope == nil && v.scopeErr == "" {
		v.scopeErr = firstReason
		if v.scopeErr == "" {
			v.scopeErr = "no saved configuration scope for this session"
		}
	}
	// A scoped session's root is its interface pane's workspace; otherwise a
	// single common pane workspace stands in, so unattributed sessions still link.
	if v.scope != nil {
		var matches []StatusPane
		for _, p := range scopePanes {
			if p.Status != nil && p.Status.Node == v.scope.Interface {
				matches = append(matches, p)
			}
		}
		switch {
		case len(matches) == 1:
			// The one interface row fixes the session's location even when it
			// is not live, so the session cannot be skipped as rootless.
			v.root = matches[0].Workspace
			if ok, why := graphPaneLive(matches[0]); ok {
				v.ifaceOK = true
			} else {
				v.ifaceWhy = fmt.Sprintf("interface node %q: %s", v.scope.Interface, why)
			}
		case len(matches) > 1:
			v.ifaceWhy = fmt.Sprintf("interface node %q has several status rows in this session", v.scope.Interface)
		default:
			v.ifaceWhy = fmt.Sprintf("interface node %q has no attributed status row in this snapshot", v.scope.Interface)
		}
	}
	for r := range roots {
		v.paneRoots = append(v.paneRoots, r)
	}
	sort.Strings(v.paneRoots)
	if v.root == "" && len(roots) == 1 {
		for r := range roots {
			v.root = r
		}
	} else if v.root == "" && len(roots) > 1 {
		v.rootNote = "ambiguous: session panes span several workspace roots"
	}
	if !v.ifaceOK && v.ifaceWhy == "" {
		v.ifaceWhy = v.scopeErr
	}
	return v
}

func paneReason(p StatusPane) string {
	if p.Reason != "" {
		return p.Reason
	}
	if p.Status != nil {
		return p.Status.Reason
	}
	return ""
}

func graphNodes(scope *StatusScope) []string {
	set := map[string]bool{}
	for from, tos := range scope.Edges {
		set[from] = true
		for _, to := range tos {
			set[to] = true
		}
	}
	if scope.Interface != "" {
		set[scope.Interface] = true
	}
	nodes := make([]string, 0, len(set))
	for n := range set {
		nodes = append(nodes, n)
	}
	sort.Strings(nodes)
	return nodes
}

func inSessionLinks(v graphView) []GraphLink {
	live := map[string]string{} // node -> "" when live, else reason
	for _, w := range v.session.Windows {
		for _, p := range w.Panes {
			if p.Status == nil || p.Status.Node == "" {
				continue
			}
			node := p.Status.Node
			if ok, why := graphPaneLive(p); !ok {
				live[node] = why
			} else if _, seen := live[node]; !seen {
				live[node] = ""
			}
		}
	}
	froms := make([]string, 0, len(v.scope.Edges))
	for from := range v.scope.Edges {
		froms = append(froms, from)
	}
	sort.Strings(froms)
	var links []GraphLink
	for _, from := range froms {
		tos := append([]string(nil), v.scope.Edges[from]...)
		sort.Strings(tos)
		for _, to := range tos {
			link := GraphLink{Kind: GraphLinkInSession, Session: v.session.Name, From: from, To: to, State: GraphObserved}
			for _, end := range []string{from, to} {
				why, ok := live[end]
				if !ok {
					why = "no live status row for this node in this snapshot"
				}
				if !ok || why != "" {
					link.State, link.Reason = GraphUnknown, end+": "+why
					break
				}
			}
			links = append(links, link)
		}
	}
	return links
}
