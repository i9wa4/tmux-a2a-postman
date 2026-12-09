package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func topologyFixture(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "panepals.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestWorkspaceTopologyReadsReviewerWithoutCatalogSideEffects(t *testing.T) {
	path := topologyFixture(t, "---\ninterface_node: worker\nskill_path: /nonexistent/issue937-do-not-open-catalog\n---\n## `edges`\n```mermaid\ngraph LR\nworker --- approver:::command_approver_node\n```\n## `worker`\n### `role`\nWorker\n## `approver`\nApprover\n")
	got, err := LoadWorkspaceTopology(context.Background(), path)
	if err != nil || got.Reviewer != "approver" || got.InterfaceNode != "worker" ||
		len(got.Nodes) != 2 || len(got.Edges["worker"]) != 1 {
		t.Fatal(got, err)
	}
	// Configuration symlinks are distinct from the strict runtime-record rules.
	alias := filepath.Join(t.TempDir(), "panepals.md")
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	linked, err := LoadWorkspaceTopology(context.Background(), alias)
	if err != nil || linked.Reviewer != got.Reviewer {
		t.Fatal(linked, err)
	}
}

func TestWorkspaceTopologyAcceptsExistingTemplateSections(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("testdata", "panepals-with-templates.md"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := LoadWorkspaceTopology(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"agent", "approver", "builder", "builder-alt", "coordinator", "diplomat", "messenger", "review-lead", "review-peer"}
	if !slices.Equal(got.Nodes, want) || got.Reviewer != "approver" || got.InterfaceNode != "messenger" || !slices.Contains(got.Edges["coordinator"], "builder") {
		t.Fatal("template sections changed routing or role discovery", got)
	}
}

func TestWorkspaceTopologyReservedSectionsDoNotDeclareAuthority(t *testing.T) {
	for _, section := range []string{"common_template", "message_footer"} {
		t.Run(section, func(t *testing.T) {
			// Mixed-case numbered headings use the existing heading normalization.
			content := "## 1. `" + strings.ToUpper(section) + "`\n```mermaid\ngraph LR\nworker --- impostor:::command_approver_node\n```\n## 2. `worker`\nWorker\n"
			got, err := LoadWorkspaceTopology(context.Background(), topologyFixture(t, content))
			if err != nil || !slices.Equal(got.Nodes, []string{"worker"}) || got.Reviewer != "" || len(got.Edges) != 0 {
				t.Fatal("presentation prose became topology", got, err)
			}
			for _, invalid := range []string{
				content + "## 3. `" + section + "`\nDuplicate reserved section\n",
				content + "## `unrecognized_template`\nNot a reserved section\n",
				content + "## `edges`\n```mermaid\ngraph LR\nworker --- " + section + "\n```\n",
			} {
				if _, err := LoadWorkspaceTopology(context.Background(), topologyFixture(t, invalid)); err == nil {
					t.Fatal("invalid or ambiguous topology accepted", invalid)
				}
			}
		})
	}
}

func TestWorkspaceTopologyVerifiedAbsenceAndUnknownInputs(t *testing.T) {
	absent := topologyFixture(t, "## `worker`\nWorker\n")
	got, err := LoadWorkspaceTopology(context.Background(), absent)
	if err != nil || got.Reviewer != "" || len(got.Nodes) != 1 {
		t.Fatal(got, err)
	}
	for _, content := range []string{
		"---\ninterface_node: &node worker\nreply_command: *node\n---\n## `worker`\nWorker\n",
		"---\ninterface_node: worker\nInterface_Node: worker\n---\n## `worker`\nWorker\n",
		"---\n\"command_approver_node\": reviewer\n---\n## `worker`\nWorker\n",
		"## `edges`\n```mermaid\ngraph LR\nclass worker\n```\n## `worker`\nWorker\n",
		"## `edges`\n```mermaid\ngraph LR\nworker --- reviewer::: command_approver_node\n```\n",
		"## `edges`\n```mermaid\ngraph LR\nworker --- bad_role\n```\n",
		"---\ninterface_node: worker\n",
		"## `edges`\n```mermaid\ngraph LR\nworker --- approver:::command_approver_node\n",
		"## `edges`\n```mermaid\ngraph LR\nworker --- a:::command_approver_node\nworker --- b:::command_approver_node\n```\n",
		"## `edges`\n```mermaid\ngraph LR\nclass missing command_approver_node\n```\n## `worker`\nworker\n",
		"## `../worker`\nworker\n",
		"## `worker`\na\n## `worker`\nb\n",
		"## `edges`\n```mermaid\ngraph LR\nworker --> approver:::command_approver_node\n```\n",
		"---\ncommand_approver_node: approver\n---\n## `worker`\nworker\n",
		"## `edges`\n```mermaid\ngraph LR\n```\n```mermaid\ngraph LR\n```\n",
	} {
		path := topologyFixture(t, content)
		if _, err := LoadWorkspaceTopology(context.Background(), path); err == nil {
			t.Fatal("unknown parsed as absence", content)
		}
	}
	if _, err := LoadWorkspaceTopology(context.Background(), filepath.Join(t.TempDir(), "missing.md")); err == nil {
		t.Fatal("missing parsed as absence")
	}
	if _, err := LoadWorkspaceTopology(context.Background(), "relative.md"); err == nil {
		t.Fatal("relative input")
	}
	if _, err := LoadWorkspaceTopology(context.Background(), t.TempDir()); err == nil {
		t.Fatal("directory parsed as absence")
	}
}

func TestWorkspaceTopologyBoundsAndCancellation(t *testing.T) {
	for _, content := range []string{strings.Repeat("x", 1024*1024+1), strings.Repeat("x", 64*1024+1)} {
		if _, err := LoadWorkspaceTopology(context.Background(), topologyFixture(t, content)); err == nil {
			t.Fatal("unbounded input")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := LoadWorkspaceTopology(ctx, topologyFixture(t, "")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestWorkspaceTreeIsRejected(t *testing.T) {
	for _, key := range []string{"workspace_tree", "Workspace_Tree"} {
		path := topologyFixture(t, "---\ninterface_node: worker\n"+key+": []\n---\n## `worker`\nWorker\n")
		if _, err := LoadWorkspaceTopology(context.Background(), path); err == nil {
			t.Fatal("retired route declaration accepted", key)
		}
	}
}

func TestWorkspaceTopologyReservesRemoteForTheExternalBinding(t *testing.T) {
	external := "interface_node: worker\nexternal_mailbox_root: /var/tmp/panepals-ext\nexternal_workspace: ~/repo\nexternal_session: team\n"
	nodes := "## `edges`\n```mermaid\ngraph LR\nworker --- remote\n```\n## `worker`\nWorker\n## `remote`\nRemote\n"
	if _, err := LoadWorkspaceTopology(context.Background(), topologyFixture(t, "---\n"+external+"---\n"+nodes)); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("remote node accepted beside an external binding: %v", err)
	}
	// Without a binding the name is not special.
	if _, err := LoadWorkspaceTopology(context.Background(), topologyFixture(t, "---\ninterface_node: worker\n---\n"+nodes)); err != nil {
		t.Fatalf("remote node rejected without a binding: %v", err)
	}
}
