package workspace

import (
	"context"
	"errors"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/i9wa4/tmux-a2a-postman/internal/binding"
)

// DirectoryPeerState is why a configured parent or child is, or is not, a
// verified contact. Only DirectoryPeerVerified peers are usable routes.
type DirectoryPeerState string

const (
	DirectoryPeerVerified    DirectoryPeerState = "verified"
	DirectoryPeerNotAttested DirectoryPeerState = "not attested yet"
	DirectoryPeerUnknown     DirectoryPeerState = "liveness unknown"
	DirectoryPeerTimeout     DirectoryPeerState = "timeout"
)

// DirectoryPeerStatus is a pure per-peer result: the peer, its state and a
// short reason. Session may be empty when the native name could not be read.
type DirectoryPeerStatus struct {
	Session  string
	Root     string
	Relation string // "parent" or "child" of the caller
	State    DirectoryPeerState
	Reason   string
}

// DirectoryView lists every verified interface and, separately, each nearby
// peer that could not be verified. Unverified peers are never routes. A peer
// that fails verification still blocks deeper descendants from this view.
type DirectoryView struct {
	Interfaces []DirectoryInterface
	Unverified []DirectoryPeerStatus
}

// VerifiedDirectoryInterfaces uses the caller's loaded configuration for its
// own interface and each peer workspace's current registered configuration for
// its interface. A pane title or the caller's interface role cannot designate
// a peer interface on its own. Any unverifiable peer fails the whole call.
func (s Store) VerifiedDirectoryInterfaces(ctx context.Context, t Tmux, sourceRole string) ([]DirectoryInterface, error) {
	view, err := s.verifiedDirectoryInterfaces(ctx, t, sourceRole, "", false)
	return view.Interfaces, err
}

// VerifiedDirectoryView is the advisory-contacts counterpart: one unverifiable
// peer is reported with a state and reason instead of hiding every contact.
// Native enumeration or caller failures still return an error. Send-time route
// verification keeps using the strict functions.
func (s Store) VerifiedDirectoryView(ctx context.Context, t Tmux, sourceRole string) (DirectoryView, error) {
	return s.verifiedDirectoryInterfaces(ctx, t, sourceRole, "", true)
}

// VerifiedDirectoryInterfacesOnRoute verifies only roots on the addressed
// native corridor. Unrelated siblings and never-registered panes cannot veto
// a send; registered but stale intermediate roots block publication.
func (s Store) VerifiedDirectoryInterfacesOnRoute(ctx context.Context, t Tmux, sourceRole, targetRoot string) ([]DirectoryInterface, error) {
	if targetRoot == "" {
		return nil, ErrUnknown
	}
	view, err := s.verifiedDirectoryInterfaces(ctx, t, sourceRole, targetRoot, false)
	return view.Interfaces, err
}

func (s Store) verifiedDirectoryInterfaces(ctx context.Context, t Tmux, sourceRole, targetRoot string, degrade bool) (DirectoryView, error) {
	if !binding.ValidateNodeName(sourceRole) || !slices.Contains(t.Roles, sourceRole) || t.ConfigFingerprint == "" {
		return DirectoryView{}, ErrUnknown
	}
	caller, err := t.NamedCaller(ctx)
	if err != nil {
		return DirectoryView{}, err
	}
	origin, err := caller.Snapshot(ctx)
	if err != nil {
		return DirectoryView{}, err
	}
	out, err := tmuxOutput(ctx, t.Socket, "list-sessions", "-F", "#{session_id}")
	if err != nil {
		return DirectoryView{}, err
	}
	type nativeGroup struct {
		sessionID, root string
		bindings        []Binding
	}
	var groupsToVerify []nativeGroup
	for _, sessionID := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if !nativeID(sessionID, '$') {
			return DirectoryView{}, ErrUnknown
		}
		panes, err := tmuxOutput(ctx, t.Socket, "list-panes", "-s", "-t", sessionID,
			"-F", "#{session_id}\t#{pane_id}\t#{pane_title}\t#{pane_dead}\t#{pane_pid}\t#{pane_current_path}")
		if err != nil {
			return DirectoryView{}, err
		}
		groups := map[string][]Binding{}
		for _, line := range strings.Split(strings.TrimSuffix(panes, "\n"), "\n") {
			parts := strings.Split(line, "\t")
			if len(parts) != 6 || parts[0] != sessionID || !nativeID(parts[1], '%') ||
				!positivePID(parts[4]) || (parts[3] != "0" && parts[3] != "1") {
				return DirectoryView{}, ErrUnknown
			}
			if parts[3] == "1" || !binding.ValidateNodeName(parts[2]) {
				continue
			}
			root, err := CanonicalRoot(parts[5], t.Home)
			if err != nil {
				continue
			}
			owner := origin.Caller.Owner
			owner.Session, owner.Pane = sessionID, parts[1]
			groups[root] = append(groups[root], Binding{Role: parts[2], Owner: owner, PanePID: parts[4]})
		}
		for root, native := range groups {
			if targetRoot == "" {
				if root != origin.Root && !directoryContains(root, origin.Root) && !directoryContains(origin.Root, root) {
					continue
				}
			} else {
				onRoute := root == origin.Root || root == targetRoot ||
					directoryContains(origin.Root, root) && directoryContains(root, targetRoot) ||
					directoryContains(targetRoot, root) && directoryContains(root, origin.Root)
				if !onRoute {
					continue
				}
			}
			groupsToVerify = append(groupsToVerify, nativeGroup{sessionID, root, native})
		}
	}
	if targetRoot == "" {
		// Visit the immediate ancestor first and descendants from shallow to
		// deep. A confirmed or unavailable intermediate owns its subtree, so
		// deeper registrations cannot become direct contacts or veto this view.
		sort.Slice(groupsToVerify, func(i, j int) bool {
			a, b := groupsToVerify[i], groupsToVerify[j]
			class := func(root string) int {
				switch {
				case root == origin.Root:
					return 0
				case directoryContains(root, origin.Root):
					return 1
				default:
					return 2
				}
			}
			ca, cb := class(a.root), class(b.root)
			if ca != cb {
				return ca < cb
			}
			if len(a.root) != len(b.root) {
				if ca == 1 {
					return len(a.root) > len(b.root)
				}
				return len(a.root) < len(b.root)
			}
			return a.sessionID < b.sessionID
		})
	}
	var interfaces []DirectoryInterface
	seenNames, seenRoots := map[string]bool{}, map[string]bool{}
	var childFrontier []string
	parentFrontier := ""
	var unverified []DirectoryPeerStatus
	var registered map[string]bool
	var registeredErr error
	// markUnverified records a nearby peer that cannot be verified, only for the
	// advisory view. It applies the same frontier a verified peer would, so a
	// blocked intermediate still hides deeper descendants.
	markUnverified := func(sessionID, root string, state DirectoryPeerState, reason string, cause error) bool {
		if !degrade || targetRoot != "" || root == origin.Root {
			return false
		}
		if cause != nil && (errors.Is(cause, context.DeadlineExceeded) || ctx.Err() != nil) {
			state, reason = DirectoryPeerTimeout, "timed out while verifying this peer"
		}
		relation := "child"
		if directoryContains(root, origin.Root) {
			relation = "parent"
			parentFrontier = root
		} else {
			childFrontier = append(childFrontier, root)
		}
		name, nameErr := nativeSessionName(ctx, t.Socket, sessionID)
		if nameErr != nil {
			name = ""
		}
		unverified = append(unverified, DirectoryPeerStatus{Session: name, Root: root, Relation: relation, State: state, Reason: reason})
		return true
	}
	for _, group := range groupsToVerify {
		sessionID, root, native := group.sessionID, group.root, group.bindings
		if targetRoot == "" {
			if directoryContains(root, origin.Root) && parentFrontier != "" && root != parentFrontier {
				continue
			}
			blocked := false
			for _, frontier := range childFrontier {
				if directoryContains(frontier, root) {
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
			if degrade && ctx.Err() != nil {
				// After the deadline no per-peer work remains: one directory listing
				// of the state root (read at most once) tells which roots were ever
				// registered, and everything else is an in-memory lookup. A group that
				// was never registered is not a peer to report.
				if registered == nil {
					registered, registeredErr = s.registeredWorkspaceNames()
				}
				if name, nameErr := Name(root); registeredErr == nil && nameErr == nil && !registered[name] {
					continue
				}
				if markUnverified(sessionID, root, DirectoryPeerTimeout, "", ctx.Err()) {
					continue
				}
			}
		}
		role := sourceRole
		peer := t
		var saved runtimeRecord
		if sessionID != origin.Caller.Owner.Session || root != origin.Root {
			var scope *StatusScope
			var roles []string
			saved, scope, roles, err = s.readStatusAttribution(ctx, root,
				Owner{Server: origin.Caller.Owner.Server, Incarnation: origin.Caller.Owner.Incarnation, Session: sessionID}, native)
			if s.afterAttribution != nil {
				err = s.afterAttribution(root, err)
			}
			if errors.Is(err, errUnregisteredWorkspace) {
				if root == targetRoot {
					return DirectoryView{}, ErrUnknown // An addressed interface must be registered.
				}
				continue // An ordinary pane without registration is not an interface.
			}
			if targetRoot == "" && errors.Is(err, errMissingConfigProvenance) {
				if liveSavedRole(saved, native) && markUnverified(sessionID, root, DirectoryPeerNotAttested, "new pane, not attested yet", nil) {
					continue
				}
				if directoryContains(origin.Root, root) {
					childFrontier = append(childFrontier, root)
				} else if directoryContains(root, origin.Root) {
					parentFrontier = root
				}
				continue // No current configuration means this sibling is not a verified contact.
			}
			if targetRoot == "" && root == "~" && err != nil && directoryContains(root, origin.Root) &&
				formerAncestorWithoutLiveRole(saved, native) {
				continue // An old registration cannot turn ordinary ancestor panes into an interface.
			}
			if degrade && err != nil && !errors.Is(err, errMissingConfigProvenance) &&
				formerAncestorWithoutLiveRole(saved, native) &&
				markUnverified(sessionID, root, DirectoryPeerUnknown, "registration stale", err) {
				continue // Shown as unverified, with the same frontier as any other unverified peer.
			}
			if err != nil || scope == nil || !binding.ValidateNodeName(scope.Interface) {
				if markUnverified(sessionID, root, DirectoryPeerUnknown, "registration cannot be verified", err) {
					continue
				}
				return DirectoryView{}, ErrUnknown
			}
			role = scope.Interface
			peer.Roles, peer.ConfigPath, peer.BuiltinConfig, peer.ConfigFingerprint = roles, scope.Config, scope.Builtin, scope.Fingerprint
		}
		var selected Binding
		ambiguous := false
		for _, candidate := range native {
			if candidate.Role != role {
				continue
			}
			if selected.Owner.valid() {
				ambiguous = true
				break
			}
			selected = candidate
		}
		if ambiguous {
			if markUnverified(sessionID, root, DirectoryPeerUnknown, "more than one pane holds the interface role", nil) {
				continue
			}
			return DirectoryView{}, errors.New("ambiguous interface role binding")
		}
		if !selected.Owner.valid() {
			continue
		}
		if sessionID != origin.Caller.Owner.Session || root != origin.Root {
			if !slices.Contains(saved.Bindings, selected) {
				if markUnverified(sessionID, root, DirectoryPeerNotAttested, "new pane, not attested yet", nil) {
					continue
				}
				return DirectoryView{}, ErrUnknown
			}
		}
		name, err := nativeSessionName(ctx, t.Socket, sessionID)
		if err != nil || seenNames[name] || seenRoots[root] {
			if markUnverified(sessionID, root, DirectoryPeerUnknown, "session name or directory is not unique", err) {
				continue
			}
			return DirectoryView{}, ErrUnknown
		}
		peer.Pane = selected.Owner.Pane
		runtime := NamedRuntime{peer, name, role, selected.Owner.Server, selected.Owner.Incarnation, sessionID, selected.PanePID, false}
		fresh, err := runtime.Snapshot(ctx)
		if err != nil || fresh.Root != root {
			if markUnverified(sessionID, root, DirectoryPeerUnknown, "pane identity cannot be verified", err) {
				continue
			}
			return DirectoryView{}, ErrUnknown
		}
		seenNames[name], seenRoots[root] = true, true
		interfaces = append(interfaces, DirectoryInterface{Session: name, Root: root, Runtime: runtime, InterfaceRole: role})
		if targetRoot == "" {
			if directoryContains(origin.Root, root) {
				childFrontier = append(childFrontier, root)
			} else if directoryContains(root, origin.Root) {
				parentFrontier = root
			}
		}
	}
	return DirectoryView{Interfaces: interfaces, Unverified: unverified}, nil
}

// liveSavedRole reports whether a native pane now holds a role that the saved
// registration names, so a registration that lost its attestation is a real
// peer and not leftover state from a team that has exited.
func liveSavedRole(saved runtimeRecord, native []Binding) bool {
	for _, former := range saved.Bindings {
		for _, current := range native {
			if current.Role == former.Role {
				return true
			}
		}
	}
	return false
}

// A former runtime can leave private records at HOME after its team exits.
// Only an ancestor with no native pane bearing any of its registered roles is
// ordinary now; a plausible live interface still fails closed on stale state.
func formerAncestorWithoutLiveRole(saved runtimeRecord, native []Binding) bool {
	if saved.Version != 1 || !saved.Owner.valid() || len(saved.Bindings) == 0 ||
		len(native) == 0 || sameRuntime(saved.Owner, native[0].Owner) ||
		ValidateBindings(saved.Bindings) != nil {
		return false
	}
	for _, former := range saved.Bindings {
		if !sameRuntime(saved.Owner, former.Owner) {
			return false
		}
		for _, current := range native {
			if current.Role == former.Role {
				return false
			}
		}
	}
	return true
}

// VerifiedDirectoryInterfacesFrom enumerates direct-route candidates from a
// previously verified peer's own interface and configuration. Recipient
// contact guidance must use this view, since a sender below one child cannot
// see the recipient parent's other children from its own root.
func (s Store) VerifiedDirectoryInterfacesFrom(ctx context.Context, source NamedRuntime) ([]DirectoryInterface, error) {
	if _, err := source.Snapshot(ctx); err != nil {
		return nil, err
	}
	return s.VerifiedDirectoryInterfaces(ctx, source.tmux, source.role)
}

// VerifiedDirectoryViewFrom is VerifiedDirectoryInterfacesFrom with per-peer
// degradation for advisory contact guidance.
func (s Store) VerifiedDirectoryViewFrom(ctx context.Context, source NamedRuntime) (DirectoryView, error) {
	if _, err := source.Snapshot(ctx); err != nil {
		return DirectoryView{}, err
	}
	return s.VerifiedDirectoryView(ctx, source.tmux, source.role)
}

// registeredWorkspaceNames lists the workspace directories under the state
// root in one bounded read, with the same root safety checks as an attribution
// read. It performs no per-workspace file access.
func (s Store) registeredWorkspaceNames() (map[string]bool, error) {
	if s.onRegistrationScan != nil {
		s.onRegistrationScan()
	}
	names := map[string]bool{}
	// Every failure here is "unknown", never "nothing registered": the caller may
	// skip a group only when this listing positively shows no entry for it.
	info, err := os.Lstat(s.StateRoot)
	if err != nil {
		return nil, err
	}
	if !stateRootInfo(info) {
		return nil, ErrUnknown
	}
	base, err := os.OpenRoot(s.StateRoot)
	if err != nil {
		return nil, err
	}
	defer func() { _ = base.Close() }()
	opened, err := base.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return nil, ErrUnknown
	}
	dir, err := base.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		// Any entry counts, whatever its type: a symlink or file here is not
		// "never registered", and the per-peer path reports it as unverified.
		names[entry.Name()] = true
	}
	return names, nil
}
