package cli

import (
	"context"
	"errors"
	"time"

	"github.com/i9wa4/tmux-panepals/internal/diagnostic"
	"github.com/i9wa4/tmux-panepals/internal/workspace"
)

// RunWorkspaceRebuildTrays is the person-run repair for the reply trays. It is
// the only command that lists the caller's read/ and sent/ mail for them, and
// nothing calls it automatically.
func RunWorkspaceRebuildTrays(args []string) (retErr error) {
	trace := invocationDiagnostic("rebuild-trays")
	var c *workspaceCommand
	out := mailOutput{trace: trace, facts: diagnostic.Facts{Mail: "not_attempted", Capture: "not_attempted", Notification: "not_attempted"}}
	defer func() { retErr = finishMail(c, &out, retErr) }()
	f := newWorkspaceFlags("rebuild-trays")
	source, err := f.source(args)
	if err != nil {
		return err
	}
	if f.fs.NArg() != 0 {
		return errors.New("rebuild-trays takes no positional arguments")
	}
	ctx, cancel := context.WithTimeout(diagnostic.With(context.Background(), trace), 60*time.Second)
	defer cancel()
	opened, err := openWorkspaceCommand(ctx, source)
	if err != nil {
		return err
	}
	c = &opened
	c.attachDiagnostic(ctx, trace)
	var rebuilt workspace.RebuiltTrays
	err = retryWorkspaceAdmission(ctx, func() (bool, error) {
		var rebuildErr error
		rebuilt, rebuildErr = c.mail.RebuildTrays(ctx, c.boundRuntime())
		return false, rebuildErr
	})
	if err == nil {
		out.Rebuilt = &rebuilt
		out.facts.Mail = "rebuilt"
	} else {
		out.facts.Mail = "unknown"
	}
	return err
}
