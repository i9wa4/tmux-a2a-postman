package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/i9wa4/tmux-a2a-postman/internal/config"
	"github.com/i9wa4/tmux-a2a-postman/internal/helpdocs"
)

func TestStatusFingerprintSeparatesAuthoredPolicyFromRoutingTopology(t *testing.T) {
	path := filepath.Join(t.TempDir(), "postman.md")
	base := "---\ninterface_node: worker\n---\n## `edges`\n```mermaid\ngraph LR\nworker --- approver\n```\n## `worker`\nWorker instructions\n## `approver`\nApprover instructions\n"
	load := func(content string) config.WorkspaceTopology {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		topology, err := (config.Source{Path: path}).Load(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return topology
	}
	first := load(base)
	heartbeatChange := load(strings.Replace(base, "interface_node: worker", "interface_node: worker\ndaemon:\n  defaults:\n    heartbeat:\n      every: 2m\n      body: Check work.\n", 1))
	if StatusConfigFingerprint(first) != StatusConfigFingerprint(heartbeatChange) || first.PolicyIdentity() == heartbeatChange.PolicyIdentity() {
		t.Fatal("heartbeat defaults changed routing registration or did not change authored policy")
	}
	authoredChange := load(strings.Replace(base, "Worker instructions", "Updated worker instructions", 1))
	if StatusConfigFingerprint(first) != StatusConfigFingerprint(authoredChange) || first.PolicyIdentity() == authoredChange.PolicyIdentity() {
		t.Fatal("authored-only change altered routing identity or kept policy identity")
	}
	structuralChange := load(strings.Replace(base, "interface_node: worker", "interface_node: approver", 1))
	if StatusConfigFingerprint(first) == StatusConfigFingerprint(structuralChange) {
		t.Fatal("interface change retained routing identity")
	}
	returned, err := (config.Source{Path: filepath.Join(t.TempDir(), "absent.md"), Builtin: true}).Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bundled, err := fs.ReadFile(helpdocs.Assets(), "config/postman.md")
	if err != nil {
		t.Fatal(err)
	}
	customCopy := load(string(bundled))
	if StatusConfigFingerprint(returned) != StatusConfigFingerprint(customCopy) || returned.PolicyIdentity() == customCopy.PolicyIdentity() {
		t.Fatal("bundle provenance changed routing identity or lost authored identity")
	}
}

func TestCustomV1StatusRegistrationRequiresExactTopology(t *testing.T) {
	f := newTmuxFixture(t)
	m := mailFixture(t)
	rt := configuredStatusFixture(t, f, m)
	snapshot, err := rt.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	name, err := Name(snapshot.Root)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.Store.StateRoot, name, "runtime", "status-config-p"+f.pane[1:]+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record statusConfigRecord
	if err := json.Unmarshal(data, &record); err != nil || record.Version != 1 || record.Builtin {
		t.Fatal("custom operation did not retain v1 registration", err, record)
	}
	original, err := os.ReadFile(rt.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rt.ConfigPath, append(append([]byte{}, original...), []byte("## `worker`\nUpdated instructions\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := m.Store.readStatusAttribution(context.Background(), snapshot.Root, snapshot.Caller.Owner, snapshot.Bindings); err != nil {
		t.Fatal("authored-only custom change altered v1 routing identity", err)
	}
	if err := os.WriteFile(rt.ConfigPath, []byte(strings.Replace(string(original), "worker --- approver", "worker --- third", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := m.Store.readStatusAttribution(context.Background(), snapshot.Root, snapshot.Caller.Owner, snapshot.Bindings); err == nil {
		t.Fatal("edited custom topology retained v1 status provenance")
	}
}

func TestDirectoryRouteAcceptsPinnedBuiltinParentAndRejectsStalePane(t *testing.T) {
	f := newTmuxFixture(t)
	childRoot := filepath.Join(f.repo, "child")
	if err := os.Mkdir(childRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	childPane := f.run(t, "new-session", "-d", "-s", "child", "-c", childRoot,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	for _, pane := range []string{f.pane, childPane} {
		f.run(t, "select-pane", "-t", pane, "-T", "orchestrator")
	}
	ctx := context.Background()
	configPath := filepath.Join(f.home, "absent-postman.md")
	topology, err := (config.Source{Path: configPath, Builtin: true}).Load(ctx)
	if err != nil || topology.InterfaceNode != "orchestrator" {
		t.Fatalf("built-in directory interface: %q %v", topology.InterfaceNode, err)
	}
	adapter := f.adapter()
	adapter.Roles = topology.Nodes
	adapter.ConfigPath, adapter.BuiltinConfig = configPath, true
	adapter.ConfigFingerprint = StatusConfigFingerprint(topology)
	store := Store{StateRoot: filepath.Join(f.home, "state")}
	for _, pane := range []string{f.pane, childPane} {
		registerDirectoryPane(t, store, adapter, pane)
	}
	parentName, err := Name("~/repo")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.StateRoot, parentName, "runtime", "status-config-p"+f.pane[1:]+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record statusConfigRecord
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	if record.Version != 3 || record.Fingerprint != StatusConfigFingerprint(topology) {
		t.Fatal("normal operation did not write structural v3 registration", record)
	}
	write := func() {
		t.Helper()
		data, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	record.Version = 2
	record.Fingerprint = "sha256:819dd379f45c6df17bc9a2129648c769e68449804a73ff16a51f3f59052aa3e4"
	write()
	adapter.Pane = childPane
	if _, err := store.VerifiedDirectoryInterfacesOnRoute(ctx, adapter, "orchestrator", "~/repo"); err == nil {
		t.Fatal("prior v2 built-in registration was accepted without normal re-registration")
	}
	record.Fingerprint = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	write()
	if _, err := store.VerifiedDirectoryInterfacesOnRoute(ctx, adapter, "orchestrator", "~/repo"); err == nil {
		t.Fatal("foreign v2 built-in registration was accepted")
	}
	record.Fingerprint = legacyBuiltinStatusFingerprint(topology)
	write()
	interfaces, err := store.VerifiedDirectoryInterfacesOnRoute(ctx, adapter, "orchestrator", "~/repo")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := DirectDirectoryPeer(interfaces, "child", "one")
	if err != nil || selected.Root != "~/repo" {
		t.Fatalf("current-legacy v2 parent route: %+v %v", selected, err)
	}
	if selected.Runtime.tmux.ConfigFingerprint != StatusConfigFingerprint(topology) {
		t.Fatal("verified v2 route did not expose structural identity")
	}
	adapter.Pane = f.pane
	registerDirectoryPane(t, store, adapter, f.pane)
	data, err = os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &record) != nil || record.Version != 3 {
		t.Fatal("normal operation did not re-register built-in v3", err, record)
	}
	adapter.Pane = childPane
	record.Fingerprint = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	write()
	if _, err := store.VerifiedDirectoryInterfacesOnRoute(ctx, adapter, "orchestrator", "~/repo"); err == nil {
		t.Fatal("tampered v3 built-in registration was accepted")
	}
	record.Fingerprint = StatusConfigFingerprint(topology)
	write()
	child, err := adapter.NamedCaller(ctx)
	if err != nil {
		t.Fatal(err)
	}
	parent := selected.Runtime
	mail := Mail{Store: store}
	request, err := mail.SendCrossWithReply(ctx, child, parent.WithDirectoryRoute(), "handoff", "", "", true)
	if err != nil || request.ID == "" {
		t.Fatalf("pinned parent mail: %+v %v", request, err)
	}
	if _, err := mail.Claim(ctx, parent, request.ID); err != nil {
		t.Fatal(err)
	}
	record.Binding.PanePID = "999999"
	write()
	if _, err := store.VerifiedDirectoryInterfacesOnRoute(ctx, adapter, "orchestrator", "~/repo"); err == nil {
		t.Fatal("stale parent pane provenance admitted")
	}
}

func directoryConfiguredAdapter(t *testing.T, f tmuxFixture) Tmux {
	t.Helper()
	path := filepath.Join(f.home, "directory-postman.md")
	content := "---\ninterface_node: worker\n---\n## `edges`\n```mermaid\ngraph LR\nworker --- approver\n```\n## `worker`\nWorker\n## `approver`\nApprover\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	topology, err := (config.Source{Path: path}).Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	adapter := f.adapter()
	adapter.ConfigPath = path
	adapter.ConfigFingerprint = StatusConfigFingerprint(topology)
	return adapter
}

func registerDirectoryPane(t *testing.T, store Store, adapter Tmux, pane string) {
	t.Helper()
	adapter.Pane = pane
	if err := store.WithVerified(context.Background(), adapter, func(*os.Root, Snapshot) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func markFormerDirectoryRuntime(t *testing.T, store Store, home, root string) (string, []byte) {
	t.Helper()
	canonical, err := CanonicalRoot(root, home)
	if err != nil {
		t.Fatal(err)
	}
	name, err := Name(canonical)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.StateRoot, name, "runtime", "binding.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var former runtimeRecord
	if err := json.Unmarshal(data, &former); err != nil {
		t.Fatal(err)
	}
	former.Owner.Session = "$999"
	for i := range former.Bindings {
		former.Bindings[i].Owner.Session = "$999"
	}
	data, err = json.Marshal(former)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, data
}

func removeDirectoryProvenance(t *testing.T, store Store, home, root, pane string) {
	t.Helper()
	canonical, err := CanonicalRoot(root, home)
	if err != nil {
		t.Fatal(err)
	}
	name, err := Name(canonical)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.StateRoot, name, "runtime", "status-config-p"+strings.TrimPrefix(pane, "%")+".json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func TestDirectoryRouteUnknownProvenanceIsScopedToAddressedCorridor(t *testing.T) {
	t.Run("off-route sibling allows exact exchange", func(t *testing.T) {
		f := newTmuxFixture(t)
		alphaRoot, betaRoot := filepath.Join(f.repo, "alpha"), filepath.Join(f.repo, "beta")
		for _, root := range []string{alphaRoot, betaRoot} {
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		alphaPane := f.run(t, "new-session", "-d", "-s", "alpha", "-c", alphaRoot,
			"-P", "-F", "#{pane_id}", "exec sleep 120")
		betaPane := f.run(t, "new-session", "-d", "-s", "beta", "-c", betaRoot,
			"-P", "-F", "#{pane_id}", "exec sleep 120")
		for _, pane := range []string{alphaPane, betaPane} {
			f.run(t, "select-pane", "-t", pane, "-T", "worker")
		}
		ctx := context.Background()
		adapter := directoryConfiguredAdapter(t, f)
		m := Mail{Store: Store{StateRoot: filepath.Join(f.home, "state")}}
		for _, pane := range []string{f.pane, alphaPane, betaPane} {
			registerDirectoryPane(t, m.Store, adapter, pane)
		}
		removeDirectoryProvenance(t, m.Store, f.home, betaRoot, betaPane)
		parent, err := adapter.NamedCaller(ctx)
		if err != nil {
			t.Fatal(err)
		}
		alpha, err := adapter.FindNamedPeer(ctx, "alpha", "worker")
		if err != nil {
			t.Fatal(err)
		}
		beta, err := adapter.FindNamedPeer(ctx, "beta", "worker")
		if err != nil {
			t.Fatal(err)
		}
		request, err := m.SendCrossWithReply(ctx, parent, alpha.WithDirectoryRoute(), "task", "", "", true)
		if err != nil || request.ID == "" {
			t.Fatal("off-route beta vetoed alpha", request, err)
		}
		if _, err := m.Claim(ctx, alpha, request.ID); err != nil {
			t.Fatal(err)
		}
		answer, err := m.SendCrossReply(ctx, alpha, parent.WithDirectoryRoute(), []string{request.ID}, "answer")
		if err != nil || len(answer.Replies) != 1 || answer.Replies[0].MessageID != request.ID {
			t.Fatal("exact alpha reply failed", answer, err)
		}
		if _, err := m.Claim(ctx, parent, answer.ID); err != nil {
			t.Fatal(err)
		}
		betaSnapshot, err := beta.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Store.VerifiedDirectoryInterfacesOnRoute(ctx, adapter, "worker", betaSnapshot.Root); err == nil {
			t.Fatal("unknown beta became a verified route")
		}
	})
	t.Run("unknown intermediate rejects before durable mail", func(t *testing.T) {
		f := newTmuxFixture(t)
		middleRoot := filepath.Join(f.repo, "middle")
		alphaRoot := filepath.Join(middleRoot, "alpha")
		if err := os.MkdirAll(alphaRoot, 0o700); err != nil {
			t.Fatal(err)
		}
		middlePane := f.run(t, "new-session", "-d", "-s", "middle", "-c", middleRoot,
			"-P", "-F", "#{pane_id}", "exec sleep 120")
		alphaPane := f.run(t, "new-session", "-d", "-s", "alpha", "-c", alphaRoot,
			"-P", "-F", "#{pane_id}", "exec sleep 120")
		for _, pane := range []string{middlePane, alphaPane} {
			f.run(t, "select-pane", "-t", pane, "-T", "worker")
		}
		ctx := context.Background()
		adapter := directoryConfiguredAdapter(t, f)
		m := Mail{Store: Store{StateRoot: filepath.Join(f.home, "state")}}
		for _, pane := range []string{f.pane, middlePane, alphaPane} {
			registerDirectoryPane(t, m.Store, adapter, pane)
		}
		removeDirectoryProvenance(t, m.Store, f.home, middleRoot, middlePane)
		parent, err := adapter.NamedCaller(ctx)
		if err != nil {
			t.Fatal(err)
		}
		alpha, err := adapter.FindNamedPeer(ctx, "alpha", "worker")
		if err != nil {
			t.Fatal(err)
		}
		before := directoryTestFiles(t, m.Store.StateRoot)
		rejected, err := m.SendCrossWithReply(ctx, parent, alpha.WithDirectoryRoute(), "shortcut", "", "", true)
		if err == nil || rejected.ID != "" {
			t.Fatal("unknown intermediate admitted route", rejected, err)
		}
		if after := directoryTestFiles(t, m.Store.StateRoot); !slices.Equal(before, after) {
			t.Fatal("pre-stage rejection changed durable files", before, after)
		}
	})
}

func TestDirectoryRouteIgnoresOrdinaryUnregisteredIntermediatePane(t *testing.T) {
	f := newTmuxFixture(t)
	middleRoot := filepath.Join(f.repo, "a")
	childRoot := filepath.Join(middleRoot, "b")
	if err := os.MkdirAll(childRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	middlePane := f.run(t, "new-session", "-d", "-s", "ordinary", "-c", middleRoot,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	childPane := f.run(t, "new-session", "-d", "-s", "child", "-c", childRoot,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	f.run(t, "select-pane", "-t", middlePane, "-T", "shell")
	f.run(t, "select-pane", "-t", childPane, "-T", "worker")
	ctx := context.Background()
	adapter := directoryConfiguredAdapter(t, f)
	m := Mail{Store: Store{StateRoot: filepath.Join(f.home, "state")}}
	for _, pane := range []string{f.pane, childPane} {
		registerDirectoryPane(t, m.Store, adapter, pane)
	}
	parent, err := adapter.NamedCaller(ctx)
	if err != nil {
		t.Fatal(err)
	}
	child, err := adapter.FindNamedPeer(ctx, "child", "worker")
	if err != nil {
		t.Fatal(err)
	}
	request, err := m.SendCrossWithReply(ctx, parent, child.WithDirectoryRoute(), "task", "", "", true)
	if err != nil || request.ID == "" {
		t.Fatal("ordinary unregistered pane blocked child task", request, err)
	}
	if _, err := m.Claim(ctx, child, request.ID); err != nil {
		t.Fatal(err)
	}
	answer, err := m.SendCrossReply(ctx, child, parent.WithDirectoryRoute(), []string{request.ID}, "answer")
	if err != nil || len(answer.Replies) != 1 || answer.Replies[0].MessageID != request.ID {
		t.Fatal("ordinary unregistered pane blocked exact reply", answer, err)
	}
	if _, err := m.Claim(ctx, parent, answer.ID); err != nil {
		t.Fatal(err)
	}

	f.run(t, "select-pane", "-t", middlePane, "-T", "worker")
	registerDirectoryPane(t, m.Store, adapter, middlePane)
	removeDirectoryProvenance(t, m.Store, f.home, middleRoot, middlePane)
	before := directoryTestFiles(t, m.Store.StateRoot)
	rejected, err := m.SendCrossWithReply(ctx, parent, child.WithDirectoryRoute(), "blocked", "", "", true)
	if err == nil || rejected.ID != "" {
		t.Fatal("registered but stale intermediate admitted mail", rejected, err)
	}
	if after := directoryTestFiles(t, m.Store.StateRoot); !slices.Equal(before, after) {
		t.Fatal("stale intermediate changed durable files", before, after)
	}
}

func TestRecipientDirectoryIgnoresDormantFormerHomeAncestor(t *testing.T) {
	f := newTmuxFixture(t)
	childRoot := filepath.Join(f.repo, "child")
	if err := os.Mkdir(childRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	homePane := f.run(t, "new-session", "-d", "-s", "home-shell", "-c", f.home,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	childPane := f.run(t, "new-session", "-d", "-s", "child", "-c", childRoot,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	f.run(t, "select-pane", "-t", homePane, "-T", "worker")
	f.run(t, "select-pane", "-t", childPane, "-T", "worker")
	ctx := context.Background()
	adapter := directoryConfiguredAdapter(t, f)
	store := Store{StateRoot: filepath.Join(f.home, "state")}
	for _, pane := range []string{f.pane, childPane, homePane} {
		registerDirectoryPane(t, store, adapter, pane)
	}
	path, data := markFormerDirectoryRuntime(t, store, f.home, f.home)
	f.run(t, "select-pane", "-t", homePane, "-T", "shell")
	parent, err := adapter.NamedCaller(ctx)
	if err != nil {
		t.Fatal(err)
	}
	interfaces, err := store.VerifiedDirectoryInterfacesFrom(ctx, parent)
	if err != nil {
		t.Fatal("dormant HOME registration vetoed parent contacts", err)
	}
	if len(interfaces) != 2 {
		t.Fatalf("want parent and child, got %+v", interfaces)
	}
	if _, err := DirectDirectoryPeer(interfaces, "one", "child"); err != nil {
		t.Fatal("direct child contact missing", err)
	}
	child, err := adapter.FindNamedPeer(ctx, "child", "worker")
	if err != nil {
		t.Fatal(err)
	}
	mail := Mail{Store: store}
	request, err := mail.SendCrossWithReply(ctx, child, parent.WithDirectoryRoute(), "question", "", "", true)
	if err != nil || request.ID == "" {
		t.Fatal("dormant HOME registration blocked child request", request, err)
	}
	if _, err := mail.Claim(ctx, parent, request.ID); err != nil {
		t.Fatal(err)
	}
	answer, err := mail.SendCrossReply(ctx, parent, child.WithDirectoryRoute(), []string{request.ID}, "answer")
	if err != nil || len(answer.Replies) != 1 || answer.Replies[0].MessageID != request.ID {
		t.Fatal("dormant HOME registration blocked exact reply", answer, err)
	}
	if _, err := mail.Claim(ctx, child, answer.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(append([]byte{}, data...), []byte("{}")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.VerifiedDirectoryInterfacesFrom(ctx, parent); err == nil {
		t.Fatal("trailing JSON entered former-runtime exception")
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	f.run(t, "select-pane", "-t", homePane, "-T", "worker")
	if _, err := store.VerifiedDirectoryInterfacesFrom(ctx, parent); err == nil {
		t.Fatal("plausible stale HOME interface was accepted")
	}
}

func TestRecipientDirectoryRejectsDormantNestedAncestorBeforeFartherParent(t *testing.T) {
	f := newTmuxFixture(t)
	middleRoot := filepath.Join(f.repo, "middle")
	leafRoot := filepath.Join(middleRoot, "leaf")
	if err := os.MkdirAll(leafRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	middlePane := f.run(t, "new-session", "-d", "-s", "middle", "-c", middleRoot,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	leafPane := f.run(t, "new-session", "-d", "-s", "leaf", "-c", leafRoot,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	for _, pane := range []string{middlePane, leafPane} {
		f.run(t, "select-pane", "-t", pane, "-T", "worker")
	}
	adapter := directoryConfiguredAdapter(t, f)
	store := Store{StateRoot: filepath.Join(f.home, "state")}
	for _, pane := range []string{f.pane, middlePane, leafPane} {
		registerDirectoryPane(t, store, adapter, pane)
	}
	markFormerDirectoryRuntime(t, store, f.home, middleRoot)
	f.run(t, "select-pane", "-t", middlePane, "-T", "shell")
	leaf, err := adapter.FindNamedPeer(context.Background(), "leaf", "worker")
	if err != nil {
		t.Fatal(err)
	}
	if contacts, err := store.VerifiedDirectoryInterfacesFrom(context.Background(), leaf); err == nil {
		t.Fatalf("nested former ancestor hid farther live parent: %+v", contacts)
	}
}

func TestDirectDirectoryPeerUsesComponentsAndNearestLiveLevel(t *testing.T) {
	base := []DirectoryInterface{
		{Session: "parent", Root: "~/github.com"},
		{Session: "child", Root: "~/github.com/repo"},
		{Session: "leaf", Root: "~/github.com/repo/sub"},
		{Session: "sibling", Root: "~/github.com/other"},
		{Session: "prefix", Root: "~/github.com/repository"},
	}
	for _, pair := range [][2]string{{"parent", "child"}, {"child", "parent"}, {"child", "leaf"}} {
		if got, err := DirectDirectoryPeer(base, pair[0], pair[1]); err != nil || got.Session != pair[1] {
			t.Fatalf("direct route %v: %+v %v", pair, got, err)
		}
	}
	for _, pair := range [][2]string{{"parent", "leaf"}, {"leaf", "parent"}, {"child", "sibling"}, {"child", "prefix"}, {"parent", "parent"}, {"parent", "missing"}} {
		if _, err := DirectDirectoryPeer(base, pair[0], pair[1]); err == nil {
			t.Fatalf("invalid route %v accepted", pair)
		}
	}
	withoutMiddle := append([]DirectoryInterface{}, base[0], base[2])
	if got, err := DirectDirectoryPeer(withoutMiddle, "parent", "leaf"); err != nil || got.Session != "leaf" {
		t.Fatalf("nearest live ancestor: %+v %v", got, err)
	}
	if !directoryContains("~", "~/github.com") || directoryContains("~/github.com", "~/github.com") || directoryContains("~/github.com/repo", "~/github.com/repository") {
		t.Fatal("directory component boundary was not respected")
	}
	for _, duplicate := range []DirectoryInterface{{Session: "child", Root: "~/elsewhere"}, {Session: "other", Root: "~/github.com/repo"}} {
		if _, err := DirectDirectoryPeer(append(append([]DirectoryInterface{}, base...), duplicate), "parent", "child"); err == nil {
			t.Fatal("ambiguous directory interface accepted", duplicate)
		}
	}
}

func TestDirectoryInterfacesVerifyNativeRootsAndRejectAmbiguity(t *testing.T) {
	f := newTmuxFixture(t)
	childRoot := filepath.Join(f.repo, "child")
	leafRoot := filepath.Join(childRoot, "leaf")
	for _, root := range []string{childRoot, leafRoot} {
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct{ name, root string }{{"child", childRoot}, {"leaf", leafRoot}} {
		pane := f.run(t, "new-session", "-d", "-s", item.name, "-c", item.root,
			"-P", "-F", "#{pane_id}", "exec sleep 120")
		f.run(t, "select-pane", "-t", pane, "-T", "worker")
	}
	ctx := context.Background()
	interfaces, err := f.adapter().DirectoryInterfaces(ctx, "worker")
	if err != nil || len(interfaces) != 3 {
		t.Fatalf("native interfaces: %+v %v", interfaces, err)
	}
	if _, err := DirectDirectoryPeer(interfaces, "one", "leaf"); err == nil {
		t.Fatal("grandchild route skipped a live interface")
	}
	selected, err := DirectDirectoryPeer(interfaces, "one", "child")
	if err != nil || selected.Root != "~/repo/child" {
		t.Fatalf("verified child route: %+v %v", selected, err)
	}
	unrelated := f.run(t, "new-session", "-d", "-s", "unrelated space", "-c", f.home,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	f.run(t, "select-pane", "-t", unrelated, "-T", "ordinary")
	interfaces, err = f.adapter().DirectoryInterfaces(ctx, "worker")
	if err != nil || len(interfaces) != 3 {
		t.Fatalf("unrelated native name blocked valid interfaces: %+v %v", interfaces, err)
	}
	if selected, err := DirectDirectoryPeer(interfaces, "one", "child"); err != nil || selected.Session != "child" {
		t.Fatalf("unrelated native name blocked direct route: %+v %v", selected, err)
	}
	if _, err := f.adapter().FindNamedPeer(ctx, "child", "worker"); err != nil {
		t.Fatalf("unrelated native name blocked target lookup: %v", err)
	}
	if _, err := f.adapter().FindNamedPeer(ctx, "unrelated space", "worker"); err == nil {
		t.Fatal("Postman-disallowed target address accepted")
	}
	// Older tmux versions can expose tabs in session names. This version
	// rejects them on creation, so substitute that one native name lookup.
	tabSession := f.run(t, "display-message", "-p", "-t", unrelated, "#{session_id}")
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal(err)
	}
	proxyDir := t.TempDir()
	proxy := "#!/bin/sh\ncase \"$*\" in\n" +
		"  *list-sessions*session_name*) exit 91 ;;\n" +
		"  *display-message*\"$POSTMAN_TAB_SESSION\"*session_name*) printf '%s\\tunrelated\\tname\\n' \"$POSTMAN_TAB_SESSION\"; exit 0 ;;\n" +
		"esac\nexec \"$POSTMAN_REAL_TMUX\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(proxyDir, "tmux"), []byte(proxy), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POSTMAN_TAB_SESSION", tabSession)
	t.Setenv("POSTMAN_REAL_TMUX", realTmux)
	t.Setenv("PATH", proxyDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if interfaces, err := f.adapter().DirectoryInterfaces(ctx, "worker"); err != nil || len(interfaces) != 3 {
		t.Fatalf("unrelated tabbed native name blocked valid interfaces: %+v %v", interfaces, err)
	}
	if _, err := f.adapter().FindNamedPeer(ctx, "child", "worker"); err != nil {
		t.Fatalf("unrelated tabbed native name blocked target lookup: %v", err)
	}
	f.run(t, "select-pane", "-t", unrelated, "-T", "worker")
	if _, err := f.adapter().DirectoryInterfaces(ctx, "worker"); err == nil {
		t.Fatal("tabbed native name with selected interface was accepted")
	}
	f.run(t, "select-pane", "-t", unrelated, "-T", "ordinary")
	alias := filepath.Join(f.home, "alias")
	if err := os.Symlink(childRoot, alias); err != nil {
		t.Fatal(err)
	}
	duplicate := f.run(t, "new-session", "-d", "-s", "duplicate", "-c", alias,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	f.run(t, "select-pane", "-t", duplicate, "-T", "worker")
	if _, err := f.adapter().DirectoryInterfaces(ctx, "worker"); err == nil {
		t.Fatal("symlink alias of canonical interface root accepted")
	}
	f.run(t, "kill-session", "-t", "duplicate")
	second := f.run(t, "split-window", "-d", "-t", "child", "-c", childRoot,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	f.run(t, "select-pane", "-t", second, "-T", "worker")
	if _, err := f.adapter().DirectoryInterfaces(ctx, "worker"); err == nil {
		t.Fatal("ambiguous live interface role accepted")
	}
}

func TestDirectoryRouteRecheckedBeforePublication(t *testing.T) {
	for _, tc := range []struct {
		name, change string
		reply        bool
	}{
		{"new endpoint moved", "move", false},
		{"new intermediate appeared", "middle", false},
		{"reply endpoint moved", "move", true},
		{"reply intermediate appeared", "middle", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTmuxFixture(t)
			branchRoot := filepath.Join(f.repo, "branch")
			childRoot := filepath.Join(branchRoot, "leaf")
			otherRoot := filepath.Join(f.repo, "other")
			for _, root := range []string{childRoot, otherRoot} {
				if err := os.MkdirAll(root, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			canonicalOtherRoot, err := filepath.EvalSymlinks(otherRoot)
			if err != nil {
				t.Fatal(err)
			}
			childPane := f.run(t, "new-session", "-d", "-s", "child", "-c", childRoot,
				"-P", "-F", "#{pane_id}", "exec env HISTFILE=/dev/null sh -i")
			f.run(t, "select-pane", "-t", childPane, "-T", "worker")
			ctx := context.Background()
			adapter := directoryConfiguredAdapter(t, f)
			parent, err := adapter.NamedCaller(ctx)
			if err != nil {
				t.Fatal(err)
			}
			child, err := adapter.FindNamedPeer(ctx, "child", "worker")
			if err != nil {
				t.Fatal(err)
			}
			m := Mail{Store: Store{StateRoot: filepath.Join(f.home, "state")}}
			registerDirectoryPane(t, m.Store, adapter, f.pane)
			registerDirectoryPane(t, m.Store, adapter, childPane)
			source, destination := parent, child.WithDirectoryRoute()
			var request Message
			if tc.reply {
				request, err = m.SendCrossWithReply(ctx, source, destination, "question", "", "", true)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := m.Claim(ctx, child, request.ID); err != nil {
					t.Fatal(err)
				}
				source, destination = child, parent.WithDirectoryRoute()
			}
			var beforeFiles []string
			m.afterStep = func(step string) error {
				if step != "cross-before-publish" {
					return nil
				}
				beforeFiles = directoryTestFiles(t, m.Store.StateRoot)
				switch tc.change {
				case "move":
					f.run(t, "send-keys", "-l", "-t", childPane, "cd "+otherRoot)
					f.run(t, "send-keys", "-t", childPane, "C-m")
					deadline := time.Now().Add(time.Second)
					for time.Now().Before(deadline) {
						if f.run(t, "display-message", "-p", "-t", childPane, "#{pane_current_path}") == canonicalOtherRoot {
							return nil
						}
						time.Sleep(10 * time.Millisecond)
					}
					t.Fatalf("owned child pane did not change root: got %q, want %q",
						f.run(t, "display-message", "-p", "-t", childPane, "#{pane_current_path}"), canonicalOtherRoot)
				case "middle":
					pane := f.run(t, "new-session", "-d", "-s", "middle", "-c", branchRoot,
						"-P", "-F", "#{pane_id}", "exec sleep 120")
					f.run(t, "select-pane", "-t", pane, "-T", "worker")
					registerDirectoryPane(t, m.Store, adapter, pane)
					beforeFiles = directoryTestFiles(t, m.Store.StateRoot)
				}
				return nil
			}
			var rejected Message
			if tc.reply {
				rejected, err = m.SendCrossReply(ctx, source, destination, []string{request.ID}, "answer")
			} else {
				rejected, err = m.SendCrossWithReply(ctx, source, destination, "question", "", "", true)
			}
			if err == nil || rejected.ID != "" {
				t.Fatalf("pre-stage rejection exposed a recovery ID: %+v %v", rejected, err)
			}
			if afterFiles := directoryTestFiles(t, m.Store.StateRoot); !slices.Equal(beforeFiles, afterFiles) {
				t.Fatalf("pre-stage rejection changed durable files: before=%v after=%v", beforeFiles, afterFiles)
			}
			if tc.reply {
				childName, err := Name("~/repo/branch/leaf")
				if err != nil {
					t.Fatal(err)
				}
				for _, suffix := range []string{".md", ".pop.json"} {
					path := filepath.Join(m.Store.StateRoot, childName, "agents", "worker", "read", request.ID+suffix)
					if _, err := os.Stat(path); err != nil {
						t.Fatalf("original claimed reply obligation missing at %s: %v", path, err)
					}
				}
			}
		})
	}
}

func directoryTestFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			files = append(files, relative)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestDirectoryRouteRetainsRecoveryIdentityAfterStage(t *testing.T) {
	f := newTmuxFixture(t)
	childRoot := filepath.Join(f.repo, "child")
	if err := os.Mkdir(childRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	childPane := f.run(t, "new-session", "-d", "-s", "child", "-c", childRoot,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	f.run(t, "select-pane", "-t", childPane, "-T", "worker")
	ctx := context.Background()
	adapter := directoryConfiguredAdapter(t, f)
	parent, err := adapter.NamedCaller(ctx)
	if err != nil {
		t.Fatal(err)
	}
	child, err := adapter.FindNamedPeer(ctx, "child", "worker")
	if err != nil {
		t.Fatal(err)
	}
	m := Mail{Store: Store{StateRoot: filepath.Join(f.home, "state")}}
	registerDirectoryPane(t, m.Store, adapter, f.pane)
	registerDirectoryPane(t, m.Store, adapter, childPane)
	m.afterStep = func(step string) error {
		if step == "cross-intent" {
			return errors.New("injected interruption after durable intent")
		}
		return nil
	}
	interrupted, err := m.SendCrossWithReply(ctx, parent, child.WithDirectoryRoute(), "question", "", "", true)
	if err == nil || interrupted.ID == "" {
		t.Fatalf("post-stage interruption lost recovery identity: %+v %v", interrupted, err)
	}
	sourceName, err := Name("~/repo")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(m.Store.StateRoot, sourceName, "agents", "worker", "draft", interrupted.ID+".md"),
		filepath.Join(m.Store.StateRoot, sourceName, "transactions", "cross_send-"+interrupted.ID+".json"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("recovery identity lacks durable artifact %s: %v", path, err)
		}
	}
}

// One unattested child must not hide the verified parent and other children.
// The unverified peer is reported with a reason and is never a route (#1080).
func TestDirectoryViewDegradesPerPeer(t *testing.T) {
	f := newTmuxFixture(t)
	roots := map[string]string{"parent": f.home}
	for _, name := range []string{"c1", "c2", "c3"} {
		roots[name] = filepath.Join(f.repo, name)
		if err := os.Mkdir(roots[name], 0o700); err != nil {
			t.Fatal(err)
		}
	}
	panes := map[string]string{}
	for name, root := range roots {
		panes[name] = f.run(t, "new-session", "-d", "-s", name, "-c", root,
			"-P", "-F", "#{pane_id}", "exec sleep 120")
		f.run(t, "select-pane", "-t", panes[name], "-T", "worker")
	}
	ctx := context.Background()
	adapter := directoryConfiguredAdapter(t, f)
	store := Store{StateRoot: filepath.Join(f.home, "state")}
	registerDirectoryPane(t, store, adapter, f.pane)
	for _, pane := range panes {
		registerDirectoryPane(t, store, adapter, pane)
	}
	view, err := store.VerifiedDirectoryView(ctx, adapter, "worker")
	if err != nil || len(view.Interfaces) != 5 || len(view.Unverified) != 0 {
		t.Fatalf("fully attested view: %+v %v", view, err)
	}
	f.run(t, "respawn-pane", "-k", "-t", panes["c2"], "-c", roots["c2"], "exec sleep 120")
	view, err = store.VerifiedDirectoryView(ctx, adapter, "worker")
	if err != nil {
		t.Fatal("one unattested child wiped the whole view", err)
	}
	var verified []string
	for _, candidate := range view.Interfaces {
		verified = append(verified, candidate.Session)
	}
	sort.Strings(verified)
	if strings.Join(verified, ",") != "c1,c3,one,parent" {
		t.Fatal("verified peers were dropped", verified)
	}
	if len(view.Unverified) != 1 {
		t.Fatalf("unverified peers: %+v", view.Unverified)
	}
	peer := view.Unverified[0]
	if peer.Session != "c2" || peer.Relation != "child" || peer.State != DirectoryPeerNotAttested ||
		!strings.Contains(peer.Reason, "not attested yet") {
		t.Fatalf("unattested child not reported with its reason: %+v", peer)
	}
	// Send-time verification stays strict: the unverified child is not a route.
	if _, err := store.VerifiedDirectoryInterfacesOnRoute(ctx, adapter, "worker", "~/repo/c2"); err == nil {
		t.Fatal("unverified child became a usable route")
	}
	strict, err := store.VerifiedDirectoryInterfaces(ctx, adapter, "worker")
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range strict {
		if candidate.Session == "c2" {
			t.Fatal("strict enumeration listed an unverified child")
		}
	}
}

// A peer that is still being verified when the advisory deadline passes is
// reported as a timeout, and the peers verified before it stay listed (#1080).
func TestDirectoryViewReportsTimeoutPerPeer(t *testing.T) {
	f := newTmuxFixture(t)
	panes, ids := map[string]string{}, map[string]string{}
	for _, name := range []string{"c1", "c2", "c3"} {
		root := filepath.Join(f.repo, name)
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatal(err)
		}
		panes[name] = f.run(t, "new-session", "-d", "-s", name, "-c", root,
			"-P", "-F", "#{pane_id}", "exec sleep 120")
		f.run(t, "select-pane", "-t", panes[name], "-T", "worker")
		ids[name] = f.run(t, "display-message", "-p", "-t", name, "#{session_id}")
	}
	// A pane that was never registered is not a peer, even after the deadline.
	plainRoot := filepath.Join(f.repo, "c4")
	if err := os.Mkdir(plainRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	plainPane := f.run(t, "new-session", "-d", "-s", "plain", "-c", plainRoot,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	f.run(t, "select-pane", "-t", plainPane, "-T", "shell")
	adapter := directoryConfiguredAdapter(t, f)
	store := Store{StateRoot: filepath.Join(f.home, "state")}
	registerDirectoryPane(t, store, adapter, f.pane)
	for _, pane := range panes {
		registerDirectoryPane(t, store, adapter, pane)
	}
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal(err)
	}
	shimDir := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *display-message*\"-t $POSTMAN_TEST_SLOW\"*) sleep 4;; esac\nexec \"$POSTMAN_REAL_TMUX\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shimDir, "tmux"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POSTMAN_REAL_TMUX", realTmux)
	t.Setenv("POSTMAN_TEST_SLOW", ids["c2"])
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	scans := 0
	store.onRegistrationScan = func() { scans++ }
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	view, err := store.VerifiedDirectoryView(ctx, adapter, "worker")
	if err != nil {
		t.Fatal("a slow peer wiped the whole view", err)
	}
	// Several groups are left after the deadline (c2, c3 and the never-registered
	// c4), yet the registration state is read at most once for all of them.
	if scans != 1 {
		t.Fatalf("post-deadline registration scans: got %d want exactly 1", scans)
	}
	listed := map[string]bool{}
	for _, candidate := range view.Interfaces {
		listed[candidate.Session] = true
	}
	if !listed["c1"] || !listed["one"] || listed["c2"] || listed["c3"] {
		t.Fatalf("peers verified before the deadline were not kept exactly: %v", listed)
	}
	timedOut := map[string]bool{}
	for _, peer := range view.Unverified {
		if peer.State != DirectoryPeerTimeout || peer.Relation != "child" {
			t.Fatalf("unexpected unverified peer: %+v", peer)
		}
		timedOut[peer.Root] = true
	}
	if timedOut["~/repo/c4"] {
		t.Fatal("a never-registered pane group was reported as a timeout", view.Unverified)
	}
	if !timedOut["~/repo/c2"] || !timedOut["~/repo/c3"] {
		t.Fatalf("slow and later peers were not reported as timeouts: %+v", view.Unverified)
	}
}

// viewChild starts a registered child interface under the fixture repository.
func viewChild(t *testing.T, f tmuxFixture, adapter Tmux, store Store, name, rel string) (root, pane string) {
	t.Helper()
	root = filepath.Join(f.repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	pane = f.run(t, "new-session", "-d", "-s", name, "-c", root,
		"-P", "-F", "#{pane_id}", "exec sleep 120")
	f.run(t, "select-pane", "-t", pane, "-T", "worker")
	registerDirectoryPane(t, store, adapter, pane)
	return root, pane
}

func unverifiedPeer(view DirectoryView, root string) (DirectoryPeerStatus, bool) {
	for _, peer := range view.Unverified {
		if peer.Root == root {
			return peer, true
		}
	}
	return DirectoryPeerStatus{}, false
}

// A child whose registration is stale (its team exited) is shown as unverified
// and still hides its subtree: a live grandchild is not offered as a route (#1080).
func TestDirectoryViewStaleChildStillHidesLiveGrandchild(t *testing.T) {
	f := newTmuxFixture(t)
	ctx := context.Background()
	adapter := directoryConfiguredAdapter(t, f)
	store := Store{StateRoot: filepath.Join(f.home, "state")}
	registerDirectoryPane(t, store, adapter, f.pane)
	childRoot, _ := viewChild(t, f, adapter, store, "child", "c")
	viewChild(t, f, adapter, store, "grandchild", "c/g")
	view, err := store.VerifiedDirectoryView(ctx, adapter, "worker")
	if err != nil || len(view.Unverified) != 0 {
		t.Fatalf("registered tree: %+v %v", view, err)
	}
	// The child team exits; an ordinary shell now runs in its directory.
	f.run(t, "kill-session", "-t", "child")
	f.run(t, "new-session", "-d", "-s", "ordinary", "-c", childRoot, "exec sleep 120")
	f.run(t, "select-pane", "-t", "ordinary", "-T", "shell")
	view, err = store.VerifiedDirectoryView(ctx, adapter, "worker")
	if err != nil {
		t.Fatal("a stale child wiped the view", err)
	}
	peer, ok := unverifiedPeer(view, "~/repo/c")
	if !ok || peer.Relation != "child" || peer.Reason != "registration stale" {
		t.Fatalf("stale child not shown as unverified: %+v", view.Unverified)
	}
	for _, candidate := range view.Interfaces {
		if candidate.Session == "grandchild" {
			t.Fatal("grandchild below a stale child was offered as a route")
		}
	}
	if _, ok := unverifiedPeer(view, "~/repo/c/g"); ok {
		t.Fatal("grandchild below an unverified child was listed")
	}
}

// A former-ancestor peer whose verification hits a deadline is reported as a
// timeout, not as "registration stale": the real cause must reach the report.
func TestDirectoryViewStaleChildDeadlineReadsAsTimeout(t *testing.T) {
	f := newTmuxFixture(t)
	ctx := context.Background()
	adapter := directoryConfiguredAdapter(t, f)
	store := Store{StateRoot: filepath.Join(f.home, "state")}
	registerDirectoryPane(t, store, adapter, f.pane)
	childRoot, _ := viewChild(t, f, adapter, store, "child", "c")
	f.run(t, "kill-session", "-t", "child")
	f.run(t, "new-session", "-d", "-s", "ordinary", "-c", childRoot, "exec sleep 120")
	f.run(t, "select-pane", "-t", "ordinary", "-T", "shell")

	// Without the hook the same state is the stale registration of the test above.
	view, err := store.VerifiedDirectoryView(ctx, adapter, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if peer, ok := unverifiedPeer(view, "~/repo/c"); !ok || peer.Reason != "registration stale" {
		t.Fatalf("baseline is not a stale registration: %+v", view.Unverified)
	}

	store.afterAttribution = func(root string, err error) error {
		if root == "~/repo/c" && err != nil {
			return context.DeadlineExceeded
		}
		return err
	}
	view, err = store.VerifiedDirectoryView(ctx, adapter, "worker")
	if err != nil {
		t.Fatal(err)
	}
	peer, ok := unverifiedPeer(view, "~/repo/c")
	if !ok || peer.State != DirectoryPeerTimeout || peer.Reason != "timed out while verifying this peer" || peer.Relation != "child" {
		t.Fatalf("deadline on a stale peer = %+v, want timeout", view.Unverified)
	}
}

func TestDirectoryViewReportsAmbiguousRoleAndUnverifiableRegistration(t *testing.T) {
	f := newTmuxFixture(t)
	ctx := context.Background()
	adapter := directoryConfiguredAdapter(t, f)
	store := Store{StateRoot: filepath.Join(f.home, "state")}
	registerDirectoryPane(t, store, adapter, f.pane)
	ambiguousRoot, ambiguousPane := viewChild(t, f, adapter, store, "ambiguous", "a")
	tamperedRoot, tamperedPane := viewChild(t, f, adapter, store, "tampered", "t")
	viewChild(t, f, adapter, store, "good", "g")
	// A second pane takes the interface role after registration.
	extra := f.run(t, "split-window", "-d", "-t", ambiguousPane, "-c", ambiguousRoot, "-P", "-F", "#{pane_id}", "exec sleep 120")
	f.run(t, "select-pane", "-t", extra, "-T", "worker")
	canonical, err := CanonicalRoot(tamperedRoot, f.home)
	if err != nil {
		t.Fatal(err)
	}
	name, err := Name(canonical)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.StateRoot, name, "runtime", "status-config-p"+strings.TrimPrefix(tamperedPane, "%")+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	record["fingerprint"] = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	if raw, err = json.Marshal(record); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	view, err := store.VerifiedDirectoryView(ctx, adapter, "worker")
	if err != nil {
		t.Fatal("unverifiable peers wiped the view", err)
	}
	if peer, ok := unverifiedPeer(view, "~/repo/a"); !ok || peer.Reason != "more than one pane holds the interface role" {
		t.Fatalf("ambiguous role not reported: %+v", view.Unverified)
	}
	if peer, ok := unverifiedPeer(view, "~/repo/t"); !ok || peer.State != DirectoryPeerUnknown || peer.Reason != "registration cannot be verified" {
		t.Fatalf("unverifiable registration not reported: %+v", view.Unverified)
	}
	listed := map[string]bool{}
	for _, candidate := range view.Interfaces {
		listed[candidate.Session] = true
	}
	if !listed["good"] || !listed["one"] || listed["ambiguous"] || listed["tampered"] {
		t.Fatalf("verified peers were not kept exactly: %v", listed)
	}
}

func TestDirectoryViewReportsPaneSnapshotFailurePerPeer(t *testing.T) {
	f := newTmuxFixture(t)
	ctx := context.Background()
	adapter := directoryConfiguredAdapter(t, f)
	store := Store{StateRoot: filepath.Join(f.home, "state")}
	registerDirectoryPane(t, store, adapter, f.pane)
	_, brokenPane := viewChild(t, f, adapter, store, "broken", "b")
	viewChild(t, f, adapter, store, "good", "g")
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal(err)
	}
	shimDir := t.TempDir()
	// Only calls that name the broken pane fail: enumeration and the other peers
	// are unaffected, so this isolates the per-peer pane identity check.
	script := "#!/bin/sh\ncase \"$*\" in *\" $POSTMAN_TEST_FAIL \"*|*\" $POSTMAN_TEST_FAIL\") exit 1;; esac\nexec \"$POSTMAN_REAL_TMUX\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shimDir, "tmux"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POSTMAN_REAL_TMUX", realTmux)
	t.Setenv("POSTMAN_TEST_FAIL", brokenPane)
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	view, err := store.VerifiedDirectoryView(ctx, adapter, "worker")
	if err != nil {
		t.Fatal("one peer's pane failure wiped the view", err)
	}
	if peer, ok := unverifiedPeer(view, "~/repo/b"); !ok || peer.State != DirectoryPeerUnknown || peer.Reason != "pane identity cannot be verified" {
		t.Fatalf("pane identity failure not reported: %+v", view.Unverified)
	}
	listed := map[string]bool{}
	for _, candidate := range view.Interfaces {
		listed[candidate.Session] = true
	}
	if !listed["good"] || listed["broken"] {
		t.Fatalf("verified peers were not kept exactly: %v", listed)
	}
}

// The single post-deadline listing may skip a group only when the old per-group
// attribution read would have said "unregistered". Anything else, including a
// failed listing, must stay unknown so it is reported as a timeout (#1080).
func TestRegisteredWorkspaceNamesNeverTurnsUnknownIntoUnregistered(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	state := filepath.Join(home, "state")
	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}
	store := Store{StateRoot: state}
	roots := map[string]string{
		"registered": "~/repo/reg", "unregistered": "~/repo/none",
		"symlink": "~/repo/link", "file": "~/repo/file",
	}
	nameOf := func(root string) string {
		t.Helper()
		name, err := Name(root)
		if err != nil {
			t.Fatal(err)
		}
		return name
	}
	if err := os.Mkdir(filepath.Join(state, nameOf(roots["registered"])), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, filepath.Join(state, nameOf(roots["symlink"]))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, nameOf(roots["file"])), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	owner := Owner{Server: "s", Incarnation: "1:1", Session: "$0"}
	// skip reports the listing's decision, oldSays the old per-group read's.
	check := func(label string, store Store, wantListError bool) {
		t.Helper()
		names, listErr := store.registeredWorkspaceNames()
		if (listErr != nil) != wantListError {
			t.Fatalf("%s: listing error %v, want error=%v", label, listErr, wantListError)
		}
		for kind, root := range roots {
			_, _, _, readErr := store.readStatusAttribution(ctx, root, owner, nil)
			oldSaysUnregistered := errors.Is(readErr, errUnregisteredWorkspace)
			skip := listErr == nil && !names[nameOf(root)]
			if skip && !oldSaysUnregistered {
				t.Fatalf("%s/%s: listing would skip a group the old read reports as %v", label, kind, readErr)
			}
			if kind == "unregistered" && listErr == nil && !skip {
				t.Fatalf("%s/%s: a never-registered group was not skipped", label, kind)
			}
		}
	}
	check("safe root", store, false)
	// A root that is absent or unsafe is unknown for the old read; so is the listing.
	check("absent root", Store{StateRoot: filepath.Join(home, "absent")}, true)
	unsafe := filepath.Join(home, "unsafe")
	if err := os.Mkdir(unsafe, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unsafe, 0o777); err != nil {
		t.Fatal(err)
	}
	check("unsafe root", Store{StateRoot: unsafe}, true)
}
