package config

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestBuiltinSourceIsPortableAndExplicitFileIsComplete(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "absent", "panepals.md")
	source := Source{Path: path, Builtin: true}
	topology, err := source.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(topology.Nodes) != 8 || topology.Reviewer != "approver" || topology.InterfaceNode != "coordinator" {
		t.Fatal(topology)
	}
	if !slices.Contains(topology.Edges["review-peer"], "approver") || slices.Contains(topology.Edges["agent"], "approver") {
		t.Fatal("unexpected builtin approval routes", topology.Edges)
	}
	policy, err := topology.RecipientPolicy(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range topology.Nodes {
		if name == "agent" {
			continue
		}
		if policy.Nodes[name].Instructions == "" || policy.Nodes[name].Role == "" {
			t.Fatal("missing established role", name)
		}
	}
	if !strings.Contains(policy.Common, "Use English unless your role specifies otherwise") ||
		!strings.Contains(policy.Common, "For ordinary native mail, use\n`send-heredoc` directly") ||
		!strings.Contains(policy.Common, "Execution requests use\n`approve-execution` or `decline-execution`") ||
		!strings.Contains(policy.Common, "external inbound requests use\n`channel-report-heredoc`") ||
		!strings.Contains(policy.Common, "Run other shell\ncommands through `execute-heredoc`") ||
		!strings.Contains(policy.Common, "omitting arguments, heredoc body, secrets\nand private paths") ||
		strings.Contains(policy.Common, "Run shell commands through `execute-heredoc`") ||
		!strings.Contains(policy.Nodes["coordinator"].Instructions, "Own completion of this session") ||
		!strings.Contains(policy.Nodes["messenger"].Instructions, "Relay requests and follow-ups") ||
		!strings.Contains(policy.Nodes["approver"].Instructions, "Apply human authorization supplied with the request") {
		t.Fatal("builtin direct interface or optional messenger guidance missing")
	}
	for _, text := range []string{"panepals-records", "subagent-review", "development-workflow", "git-github-operations", "stay-lazy", "panepals-send-message"} {
		if !strings.Contains(policy.Catalog, text) {
			t.Fatal("unreachable builtin procedure", text)
		}
	}
	presets, err := topology.LaunchPresets()
	if err != nil {
		t.Fatal(err)
	}
	if len(presets) != 3 {
		t.Fatal("unexpected builtin preset set", presets)
	}
	reviewPreset := presets["env-a"]
	if len(reviewPreset.Columns) != 2 || len(reviewPreset.Columns[1].Panes) != 3 {
		t.Fatal("unexpected builtin review preset", reviewPreset)
	}
	reviewRole := reviewPreset.Columns[1].Panes[2].Role
	if reviewRole == "" || reviewRole == topology.Reviewer ||
		!slices.Contains(topology.Edges[reviewRole], topology.Reviewer) ||
		slices.Contains(topology.Edges["agent"], topology.Reviewer) {
		t.Fatal("unexpected builtin approval routes", topology.Edges)
	}
	dev := presets["dev"]
	if len(dev.Columns) != 2 || len(dev.Columns[0].Panes) != 1 || len(dev.Columns[1].Panes) != 1 ||
		dev.Columns[0].Panes[0] != (LaunchPane{Title: "editor"}) ||
		dev.Columns[1].Panes[0] != (LaunchPane{Title: "agent", Role: "agent", Command: "codex --yolo --no-alt-screen --no-daemon --model gpt-6-sol --config model_reasoning_effort=medium"}) {
		t.Fatal("builtin dev differs from original two-pane layout", dev)
	}
	for name, want := range map[string][][]string{
		"env-a": {
			{"messenger|codex --yolo --no-alt-screen --no-daemon --model gpt-6-luna --config model_reasoning_effort=high", "coordinator|codex --yolo --no-alt-screen --no-daemon --model gpt-6-sol --config model_reasoning_effort=high", "builder|codex --yolo --no-alt-screen --no-daemon --model gpt-6-sol --config model_reasoning_effort=medium", "builder-alt|codex --yolo --no-alt-screen --no-daemon --model gpt-6-sol --config model_reasoning_effort=medium"},
			{"approver|codex --yolo --no-alt-screen --no-daemon --model gpt-6-luna --config model_reasoning_effort=high", "review-lead|codex --yolo --no-alt-screen --no-daemon --model gpt-6-sol --config model_reasoning_effort=high", "review-peer|codex --yolo --no-alt-screen --no-daemon --model gpt-5.6-sol --config model_reasoning_effort=high"},
		},
		"env-b": {
			{"messenger|codex --yolo --no-alt-screen --no-daemon --model gpt-6-luna --config model_reasoning_effort=high", "coordinator|codex --yolo --no-alt-screen --no-daemon --model gpt-6-sol --config model_reasoning_effort=medium", "builder|codex --yolo --no-alt-screen --no-daemon --model gpt-6-luna --config model_reasoning_effort=high", "builder-alt|claude --allow-dangerously-skip-permissions --dangerously-skip-permissions --model sonnet --effort medium"},
			{"approver|codex --yolo --no-alt-screen --no-daemon --model gpt-6-luna --config model_reasoning_effort=high", "review-lead|codex --yolo --no-alt-screen --no-daemon --model gpt-6-sol --config model_reasoning_effort=high", "review-peer|claude --allow-dangerously-skip-permissions --dangerously-skip-permissions --model \"opus[1m]\" --effort medium"},
		},
	} {
		var got [][]string
		for _, column := range presets[name].Columns {
			var panes []string
			for _, pane := range column.Panes {
				panes = append(panes, pane.Role+"|"+pane.Command)
			}
			got = append(got, panes)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatal("builtin seven-role layout changed", name, got)
		}
	}
	if _, err := os.Lstat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("loading builtin created user config", err)
	}
	if _, err := (Source{Path: path}).Load(ctx); err == nil {
		t.Fatal("explicit missing file fell back")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	raw := "## `edges`\n```mermaid\ngraph LR\nx --- y\n```\n## `x`\nOnly my custom role.\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Load(ctx); err == nil {
		t.Fatal("pinned builtin silently switched to appeared file")
	}
	custom, err := (Source{Path: path}).Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := custom.RecipientPolicy(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(custom.Nodes) != 2 || custom.Reviewer != "" || cp.Common != "" || cp.Catalog != "" || custom.BuiltinBundleID() != "" {
		t.Fatal("implicit builtin merge", custom, cp)
	}
	link := filepath.Join(t.TempDir(), "nix-managed.md")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := (Source{Path: link}).Load(ctx); err != nil {
		t.Fatal("valid configuration symlink rejected", err)
	}
}

func TestBuiltinSourceRejectsExistingEntriesAndCancellation(t *testing.T) {
	for _, kind := range []string{"directory", "invalid", "dangling", "unreadable"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "panepals.md")
			switch kind {
			case "directory":
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
			case "invalid":
				if err := os.WriteFile(path, []byte("## `edges`\n```mermaid\ngraph LR\nbad.name --- b\n```\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "unreadable":
				if err := os.WriteFile(path, []byte("## `builder`\nCustom\n"), 0o000); err != nil {
					t.Fatal(err)
				}
			case "dangling":
				if err := os.Symlink(path+".missing", path); err != nil {
					t.Fatal(err)
				}
			}
			for _, builtin := range []bool{false, true} {
				if kind == "unreadable" && !builtin && os.Geteuid() == 0 {
					continue
				}
				if _, err := (Source{Path: path, Builtin: builtin}).Load(context.Background()); err == nil {
					t.Fatal("invalid entry accepted", builtin)
				}
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Source{Path: filepath.Join(t.TempDir(), "absent"), Builtin: true}).Load(ctx); err == nil {
		t.Fatal("cancelled builtin accepted")
	}
}
