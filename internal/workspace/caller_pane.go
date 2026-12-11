package workspace

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// PaneCheck is the result of confirming that a command runs inside its pane.
type PaneCheck string

const (
	// PaneVerified means the command descends from the pane's own process.
	PaneVerified PaneCheck = "verified"
	// PaneOutside means the process ancestry does not reach the pane process.
	PaneOutside PaneCheck = "outside"
	// PaneUnavailable means the process table could not give a trustworthy answer.
	PaneUnavailable PaneCheck = "unavailable"
)

// ErrProcessGone reports that a process is not in the process table.
var ErrProcessGone = errors.New("process not found")

// maxPaneAncestry bounds the parent walk, which also stops a cyclic table.
const maxPaneAncestry = 64

// ProcessInfo is one process-table row. Start is only comparable between rows
// of the same table: clock ticks on Linux, seconds since the epoch elsewhere.
type ProcessInfo struct {
	PPID  int
	Start int64
}

// ProcessTable looks up one process. It returns ErrProcessGone when the process
// does not exist, and any other error when the table cannot be read.
type ProcessTable interface {
	Lookup(pid int) (ProcessInfo, error)
}

// CheckCallerPane walks from self through parent processes and confirms that
// the walk reaches panePID. A matching PID must also have started no later than
// the process below it, so a recycled PID cannot match. Outside Linux the start
// time has one-second resolution, so a PID reused within the same second as its
// supposed child is not caught by that comparison. A parent that has exited
// leaves the process re-parented outside the pane, which is reported as outside.
func CheckCallerPane(table ProcessTable, self, panePID int) (PaneCheck, error) {
	if table == nil || self <= 0 || panePID <= 0 {
		return PaneUnavailable, errors.New("invalid process identity")
	}
	current, err := table.Lookup(self)
	if err != nil {
		return PaneUnavailable, fmt.Errorf("read caller process: %w", err)
	}
	pid := self
	for hops := 0; hops < maxPaneAncestry; hops++ {
		if pid == panePID {
			return PaneVerified, nil
		}
		parent := current.PPID
		if parent <= 1 || parent == pid {
			return PaneOutside, nil
		}
		next, err := table.Lookup(parent)
		switch {
		case errors.Is(err, ErrProcessGone):
			return PaneOutside, nil
		case err != nil:
			return PaneUnavailable, fmt.Errorf("read parent process: %w", err)
		case next.Start > current.Start:
			// A parent cannot start after its child; the PID was reused.
			return PaneOutside, nil
		}
		pid, current = parent, next
	}
	return PaneOutside, nil
}

// SystemProcessTable reads the operating system's process table without new
// dependencies: /proc on Linux and the ps command elsewhere.
type SystemProcessTable struct {
	ctx   context.Context
	cache map[int]ProcessInfo
	read  bool
}

// NewSystemProcessTable returns a table whose reads honor ctx.
func NewSystemProcessTable(ctx context.Context) *SystemProcessTable {
	return &SystemProcessTable{ctx: ctx}
}

func (t *SystemProcessTable) Lookup(pid int) (ProcessInfo, error) {
	if runtime.GOOS == "linux" {
		return readProcStat(pid)
	}
	if !t.read {
		table, err := readPSTable(t.ctx)
		if err != nil {
			return ProcessInfo{}, err
		}
		t.cache, t.read = table, true
	}
	info, ok := t.cache[pid]
	if !ok {
		return ProcessInfo{}, ErrProcessGone
	}
	return info, nil
}

// readPSTable runs ps in the C locale. ps prints the start time with the
// user's locale (for example ja_JP.UTF-8 changes the day and month names), which
// parsePS cannot read; without LC_ALL=C every lookup would be unavailable.
func readPSTable(ctx context.Context) (map[int]ProcessInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/ps", "-A", "-o", "pid=,ppid=,lstart=")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("read process table: %w", err)
	}
	return parsePS(bytes.NewReader(out))
}

func readProcStat(pid int) (ProcessInfo, error) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if errors.Is(err, os.ErrNotExist) {
		return ProcessInfo{}, ErrProcessGone
	}
	if err != nil {
		return ProcessInfo{}, err
	}
	return parseProcStat(string(raw))
}

// parseProcStat reads /proc/<pid>/stat. The command name is parenthesized and
// may itself contain spaces and parentheses, so fields count from the last ')'.
func parseProcStat(line string) (ProcessInfo, error) {
	end := strings.LastIndexByte(line, ')')
	if end < 0 {
		return ProcessInfo{}, errors.New("malformed process stat")
	}
	fields := strings.Fields(line[end+1:])
	// fields[0] is state, fields[1] the parent PID, fields[19] the start time.
	if len(fields) < 20 {
		return ProcessInfo{}, errors.New("malformed process stat")
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil || ppid < 0 {
		return ProcessInfo{}, errors.New("malformed process stat")
	}
	start, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil || start < 0 {
		return ProcessInfo{}, errors.New("malformed process stat")
	}
	return ProcessInfo{PPID: ppid, Start: start}, nil
}

// maxPSRows bounds the ps output accepted from a single read.
const maxPSRows = 1 << 20

// parsePS reads `ps -A -o pid=,ppid=,lstart=` rows such as
// "  123   1 Mon Dec  8 22:54:48 2026". The start time is a local wall-clock
// reading, which is enough to order a parent before its child.
func parsePS(r io.Reader) (map[int]ProcessInfo, error) {
	table := map[int]ProcessInfo{}
	scanner := bufio.NewScanner(io.LimitReader(r, 64<<20))
	for rows := 0; scanner.Scan(); rows++ {
		if rows > maxPSRows {
			return nil, errors.New("process table is too large")
		}
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 7 {
			return nil, errors.New("malformed process table row")
		}
		pid, pidErr := strconv.Atoi(fields[0])
		ppid, ppidErr := strconv.Atoi(fields[1])
		started, timeErr := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(fields[2:], " "), time.Local)
		if pidErr != nil || ppidErr != nil || timeErr != nil || pid <= 0 || ppid < 0 {
			return nil, errors.New("malformed process table row")
		}
		table[pid] = ProcessInfo{PPID: ppid, Start: started.Unix()}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return table, nil
}
