package workspace

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

type fakeProcessTable map[int]ProcessInfo

func (t fakeProcessTable) Lookup(pid int) (ProcessInfo, error) {
	info, ok := t[pid]
	if !ok {
		return ProcessInfo{}, ErrProcessGone
	}
	return info, nil
}

type failingProcessTable struct{ failAt int }

func (t failingProcessTable) Lookup(pid int) (ProcessInfo, error) {
	if pid == t.failAt {
		return ProcessInfo{}, errors.New("table unreadable")
	}
	return ProcessInfo{PPID: t.failAt, Start: 10}, nil
}

func TestCheckCallerPaneAcceptsDescendants(t *testing.T) {
	// 100 is the pane process; 200 a nested shell; 300 a wrapper; 400 the command.
	table := fakeProcessTable{
		100: {PPID: 1, Start: 10},
		200: {PPID: 100, Start: 20},
		300: {PPID: 200, Start: 30},
		400: {PPID: 300, Start: 30},
	}
	for name, self := range map[string]int{"the pane process itself": 100, "a nested shell": 200, "a wrapped command": 400} {
		got, err := CheckCallerPane(table, self, 100)
		if err != nil || got != PaneVerified {
			t.Fatalf("%s: got %v, %v", name, got, err)
		}
	}
}

func TestCheckCallerPaneReportsProcessesOutsideThePane(t *testing.T) {
	table := fakeProcessTable{
		1:   {PPID: 0, Start: 1},
		50:  {PPID: 1, Start: 5},   // a sibling tree under the init process
		60:  {PPID: 50, Start: 6},  // the command, started elsewhere
		100: {PPID: 1, Start: 10},  // the pane process
		70:  {PPID: 999, Start: 7}, // parent already exited
	}
	for name, self := range map[string]int{"another tree": 60, "re-parented process": 70} {
		got, err := CheckCallerPane(table, self, 100)
		if err != nil || got != PaneOutside {
			t.Fatalf("%s: got %v, %v", name, got, err)
		}
	}
}

func TestCheckCallerPaneRejectsReusedPaneProcessID(t *testing.T) {
	// A process later given the pane's PID started after its supposed child.
	table := fakeProcessTable{
		100: {PPID: 1, Start: 500},
		200: {PPID: 100, Start: 20},
	}
	got, err := CheckCallerPane(table, 200, 100)
	if err != nil || got != PaneOutside {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestCheckCallerPaneStopsOnCyclesAndDeepChains(t *testing.T) {
	cycle := fakeProcessTable{2: {PPID: 3, Start: 1}, 3: {PPID: 2, Start: 1}}
	if got, err := CheckCallerPane(cycle, 2, 100); err != nil || got != PaneOutside {
		t.Fatalf("cycle: got %v, %v", got, err)
	}
	deep := fakeProcessTable{}
	for pid := 2; pid < 300; pid++ {
		deep[pid] = ProcessInfo{PPID: pid + 1, Start: 1}
	}
	if got, err := CheckCallerPane(deep, 2, 299); err != nil || got != PaneOutside {
		t.Fatalf("chain beyond the bound: got %v, %v", got, err)
	}
}

func TestCheckCallerPaneReportsUnreadableTable(t *testing.T) {
	got, err := CheckCallerPane(failingProcessTable{failAt: 200}, 300, 100)
	if err == nil || got != PaneUnavailable {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := CheckCallerPane(nil, 300, 100); err == nil || got != PaneUnavailable {
		t.Fatalf("nil table: got %v, %v", got, err)
	}
	if got, err := CheckCallerPane(fakeProcessTable{}, 300, 100); err == nil || got != PaneUnavailable {
		t.Fatalf("missing caller: got %v, %v", got, err)
	}
	if got, err := CheckCallerPane(fakeProcessTable{}, 0, 100); err == nil || got != PaneUnavailable {
		t.Fatalf("invalid identity: got %v, %v", got, err)
	}
}

func TestParseProcStatHandlesCommandNamesWithSpacesAndParentheses(t *testing.T) {
	line := "4242 (odd) name (x)) S 777 4242 4242 34816 4242 4194304 100 0 0 0 1 2 0 0 20 0 1 0 9876543 1000 100 18446744073709551615"
	info, err := parseProcStat(line)
	if err != nil || info.PPID != 777 || info.Start != 9876543 {
		t.Fatalf("got %+v, %v", info, err)
	}
	for _, bad := range []string{"", "1 (a) S", "1 (a) S x 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1", "1 a S 2"} {
		if _, err := parseProcStat(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestParsePSReadsProcessRows(t *testing.T) {
	table, err := parsePS(strings.NewReader("    1     0 Mon Dec  7 09:00:01 2026\n  123     1 Tue Dec  8 22:54:48 2026\n\n"))
	if err != nil || len(table) != 2 || table[123].PPID != 1 {
		t.Fatalf("got %v, %v", table, err)
	}
	if table[123].Start-table[1].Start != int64((37*time.Hour + 54*time.Minute + 47*time.Second).Seconds()) {
		t.Fatalf("start times do not order: %v", table)
	}
	// The Japanese-locale row has the same seven fields but is not parseable;
	// the provider avoids it by running ps with LC_ALL=C.
	for _, bad := range []string{"123 1 not a time at all", "x 1 Tue Dec  8 22:54:48 2026", "123 1 Tue Dec 8", "123 1 火 12/ 8 23:30:00 2026"} {
		if _, err := parsePS(strings.NewReader(bad)); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

// The real ps provider must not depend on the user's locale: ps prints start
// times with locale-specific names, which would make every lookup unavailable.
func TestReadPSTableIgnoresTheUserLocale(t *testing.T) {
	if _, err := os.Stat("/bin/ps"); err != nil {
		t.Skip("/bin/ps unavailable")
	}
	t.Setenv("LANG", "ja_JP.UTF-8")
	t.Setenv("LC_ALL", "ja_JP.UTF-8")
	table, err := readPSTable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	self, ok := table[os.Getpid()]
	if !ok || self.PPID != os.Getppid() || self.Start <= 0 {
		t.Fatalf("own process not read correctly: %+v (found %v)", self, ok)
	}
	if got, err := CheckCallerPane(NewSystemProcessTable(context.Background()), os.Getpid(), os.Getpid()); err != nil || got != PaneVerified {
		t.Fatalf("got %v, %v", got, err)
	}
}
