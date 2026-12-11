package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/i9wa4/tmux-panepals/internal/workspace"
)

type paneTable map[int]workspace.ProcessInfo

func (t paneTable) Lookup(pid int) (workspace.ProcessInfo, error) {
	info, ok := t[pid]
	if !ok {
		return workspace.ProcessInfo{}, workspace.ErrProcessGone
	}
	return info, nil
}

type unreadableTable struct{}

func (unreadableTable) Lookup(int) (workspace.ProcessInfo, error) {
	return workspace.ProcessInfo{}, errors.New("table unreadable")
}

func TestParseCallerPaneMode(t *testing.T) {
	for value, want := range map[string]callerPaneMode{"": callerPaneWarn, "warn": callerPaneWarn, "enforce": callerPaneEnforce} {
		if got, err := parseCallerPaneMode(value); err != nil || got != want {
			t.Fatalf("%q: got %v, %v", value, got, err)
		}
	}
	for _, bad := range []string{"off", "ENFORCE", "1", " warn"} {
		if _, err := parseCallerPaneMode(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestConfirmCallerPaneByMode(t *testing.T) {
	inside := paneTable{10: {PPID: 1, Start: 1}, 20: {PPID: 10, Start: 2}}
	outside := paneTable{10: {PPID: 1, Start: 1}, 30: {PPID: 1, Start: 1}}
	pane := workspace.Binding{PanePID: "10"}
	ctx := context.Background()
	cases := []struct {
		name    string
		table   workspace.ProcessTable
		self    int
		caller  workspace.Binding
		mode    callerPaneMode
		wantErr bool
	}{
		{"inside, warn", inside, 20, pane, callerPaneWarn, false},
		{"inside, enforce", inside, 20, pane, callerPaneEnforce, false},
		{"outside, warn continues", outside, 30, pane, callerPaneWarn, false},
		{"outside, enforce refuses", outside, 30, pane, callerPaneEnforce, true},
		{"unreadable table, warn continues", unreadableTable{}, 20, pane, callerPaneWarn, false},
		{"unreadable table, enforce refuses", unreadableTable{}, 20, pane, callerPaneEnforce, true},
		{"unknown pane process, warn continues", inside, 20, workspace.Binding{PanePID: "x"}, callerPaneWarn, false},
		{"unknown pane process, enforce refuses", inside, 20, workspace.Binding{PanePID: ""}, callerPaneEnforce, true},
	}
	for _, c := range cases {
		err := confirmCallerPane(ctx, c.table, c.self, c.caller, c.mode)
		if (err != nil) != c.wantErr {
			t.Fatalf("%s: got %v", c.name, err)
		}
	}
}
