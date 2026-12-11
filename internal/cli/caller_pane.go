package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/i9wa4/tmux-panepals/internal/diagnostic"
	"github.com/i9wa4/tmux-panepals/internal/workspace"
)

// callerPaneModeEnv selects what a failed pane confirmation does.
const callerPaneModeEnv = "PANEPALS_CALLER_PANE_CHECK"

type callerPaneMode int

const (
	// callerPaneWarn records the result in diagnostics and continues.
	callerPaneWarn callerPaneMode = iota
	// callerPaneEnforce refuses a command that is not running in its pane.
	callerPaneEnforce
)

func parseCallerPaneMode(value string) (callerPaneMode, error) {
	switch value {
	case "", "warn":
		return callerPaneWarn, nil
	case "enforce":
		return callerPaneEnforce, nil
	}
	return callerPaneWarn, fmt.Errorf("%s must be warn or enforce", callerPaneModeEnv)
}

// confirmCallerPane checks that this process runs inside the pane that the
// command resolved. The pane's process ID comes from the identity snapshot, so
// the check adds no tmux call. The result is always recorded in diagnostics.
func confirmCallerPane(ctx context.Context, table workspace.ProcessTable, self int, caller workspace.Binding, mode callerPaneMode) error {
	span := diagnostic.From(ctx).Start("caller_pane")
	pane, err := paneProcessID(caller)
	var result workspace.PaneCheck
	if err == nil {
		result, err = workspace.CheckCallerPane(table, self, pane)
	} else {
		result = workspace.PaneUnavailable
	}
	switch {
	case result == workspace.PaneVerified:
		span.End("ok")
		return nil
	case mode == callerPaneWarn && result == workspace.PaneOutside:
		span.End("advisory")
		return nil
	case mode == callerPaneWarn:
		span.End("unavailable")
		return nil
	case result == workspace.PaneOutside:
		span.End("rejected")
		return errors.New("this command must run in its own tmux pane")
	}
	span.End("unavailable")
	return fmt.Errorf("cannot confirm that this command runs in its own tmux pane: %w", err)
}

func paneProcessID(caller workspace.Binding) (int, error) {
	pid, err := strconv.Atoi(caller.PanePID)
	if err != nil || pid <= 0 {
		return 0, errors.New("pane process is unknown")
	}
	return pid, nil
}

// verifyCallerPane applies confirmCallerPane to this process using the
// operating system's process table and the configured mode.
func verifyCallerPane(ctx context.Context, caller workspace.Binding) error {
	mode, err := parseCallerPaneMode(os.Getenv(callerPaneModeEnv))
	if err != nil {
		return err
	}
	return confirmCallerPane(ctx, workspace.NewSystemProcessTable(ctx), os.Getpid(), caller, mode)
}
