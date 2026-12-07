package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/i9wa4/tmux-a2a-postman/internal/workspace"
)

// parseGraphArgs accepts --json (also --json=true/false) and the common
// --config, which is never opened. It rejects duplicates and positionals.
func parseGraphArgs(args []string) (asJSON bool, err error) {
	fs := flag.NewFlagSet("get-graph", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&asJSON, "json", false, "emit JSON")
	_ = fs.String("config", "", "accepted for compatibility; status uses saved per-workspace configuration provenance")
	if err = ValidateFlagDuplicates(fs, args); err != nil {
		return asJSON, err
	}
	if err = fs.Parse(args); err != nil {
		return asJSON, err
	}
	if fs.NArg() != 0 {
		return asJSON, errors.New("get-graph takes no positional arguments")
	}
	return asJSON, nil
}

// RunWorkspaceGetGraph renders the team graph from the saved server status. It
// is an observation: it never refreshes, probes tmux or opens a mailbox, and it
// sees only the saved snapshot of the selected tmux server.
func RunWorkspaceGetGraph(args []string) error {
	return runGraph(os.Stdout, args, readSavedStatus, time.Now().UTC())
}

func readSavedStatus() (workspace.ServerStatus, error) {
	store, server, _, err := statusEnvironment()
	if err != nil {
		return workspace.ServerStatus{}, err
	}
	_, snapshot, err := store.ReadServerStatus(server)
	return snapshot, err
}

func runGraph(w io.Writer, args []string, read func() (workspace.ServerStatus, error), now time.Time) error {
	asJSON, err := parseGraphArgs(args)
	var snapshot workspace.ServerStatus
	if err == nil {
		snapshot, err = read()
	}
	if err != nil {
		if asJSON {
			if writeErr := json.NewEncoder(w).Encode(map[string]any{"status": "unavailable", "reason": err.Error()}); writeErr != nil {
				return writeErr
			}
		} else {
			_, _ = fmt.Fprintln(w, "unavailable: "+safeText(err.Error()))
		}
		return err
	}
	graph := workspace.BuildTeamGraph(snapshot)
	if asJSON {
		return json.NewEncoder(w).Encode(graph)
	}
	_, err = io.WriteString(w, RenderTeamGraph(graph, now))
	return err
}

// safeText escapes control characters, invalid bytes and invisible format
// characters, so names or reasons read from saved status cannot inject
// terminal escape sequences, reorder text with bidirectional controls or split
// a line with a line or paragraph separator.
func safeText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, "\\x%02x", s[i]) // An invalid byte keeps its own value.
		case r < 0x20, r == 0x7f, r >= 0x80 && r < 0xa0:
			fmt.Fprintf(&b, "\\x%02x", r&0xff)
		case unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp):
			fmt.Fprintf(&b, "\\u{%04X}", r)
		default:
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

// RenderTeamGraph prints a readable tree. The header always carries as_of and
// coverage so stale or partial data never reads as complete. Every dynamic
// string is escaped with safeText.
func RenderTeamGraph(g workspace.TeamGraph, now time.Time) string {
	var b strings.Builder
	// An unparseable or future as_of must not look like a fresh snapshot.
	age := " (age unknown)"
	if at, err := time.Parse(time.RFC3339Nano, g.AsOf); err == nil && !at.After(now) {
		age = fmt.Sprintf(" (%s ago)", now.Sub(at).Round(time.Second))
	}
	fmt.Fprintf(&b, "team graph as_of %s%s\n", safeText(g.AsOf), age)
	if g.Coverage.Complete {
		fmt.Fprintf(&b, "coverage: complete (%d panes)\n", g.Coverage.Enumerated)
	} else {
		fmt.Fprintf(&b, "coverage: PARTIAL (complete=false) - %s (%d of %d panes captured, %d unavailable)\n",
			safeText(g.Coverage.Reason), g.Coverage.Captured, g.Coverage.Enumerated, g.Coverage.Unavailable)
	}
	b.WriteString("note: " + workspace.GraphNote + "\n")
	b.WriteString("note: this shows only the saved snapshot of this tmux server\n")
	if len(g.Sessions) == 0 {
		b.WriteString("no sessions in the saved snapshot\n")
		return b.String()
	}
	b.WriteString("\nsessions\n")
	byID := map[string]workspace.GraphSession{}
	for _, s := range g.Sessions {
		byID[s.ID] = s
	}
	for _, s := range g.Sessions {
		fmt.Fprintf(&b, "- %s (%s) root=%s interface=%s [%s]", safeText(s.Name), safeText(s.ID), safeText(orDash(s.Root)), safeText(s.Interface), s.State)
		if s.Reason != "" {
			fmt.Fprintf(&b, " - %s", safeText(s.Reason))
		}
		b.WriteByte('\n')
		if p, ok := byID[s.Parent]; ok {
			fmt.Fprintf(&b, "    parent: %s\n", safeText(p.Name))
		}
		if len(s.Children) > 0 {
			names := make([]string, 0, len(s.Children))
			for _, c := range s.Children {
				names = append(names, safeText(byID[c].Name))
			}
			fmt.Fprintf(&b, "    children: %s\n", strings.Join(names, ", "))
		}
		if len(s.Nodes) > 0 {
			nodes := make([]string, 0, len(s.Nodes))
			for _, n := range s.Nodes {
				nodes = append(nodes, safeText(n))
			}
			fmt.Fprintf(&b, "    nodes: %s\n", strings.Join(nodes, ", "))
		}
	}
	b.WriteString("\nlinks\n")
	if len(g.Links) == 0 {
		b.WriteString("- none\n")
	}
	for _, l := range g.Links {
		scope := ""
		if l.Kind == workspace.GraphLinkInSession {
			scope = " in " + safeText(l.Session)
		}
		fmt.Fprintf(&b, "- %s%s: %s -> %s [%s]", l.Kind, scope, safeText(l.From), safeText(l.To), l.State)
		if l.Reason != "" {
			fmt.Fprintf(&b, " - %s", safeText(l.Reason))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
