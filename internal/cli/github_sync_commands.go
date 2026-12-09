package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/i9wa4/tmux-panepals/internal/githubsync"
	"github.com/i9wa4/tmux-panepals/internal/workspace"
)

const githubSyncIntakeScans = 8

// githubSyncHome is the directory for github-sync's local records, under the
// user's state home, outside the channel root and PanePals' internal store.
func githubSyncHome() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" || !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil || !filepath.IsAbs(home) {
			return "", errors.New("github-sync needs an absolute state directory (set XDG_STATE_HOME or HOME)")
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "panepals", "github-sync"), nil
}

// githubSyncState is the one state file of an Issue.
func githubSyncState(issue githubsync.Issue) (string, error) {
	home, err := githubSyncHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, issue.Owner, issue.Repo, fmt.Sprintf("%d.json", issue.Number)), nil
}

// githubSyncBinding is the claim file of one external binding.
func githubSyncBinding(b workspace.ExternalBinding) (string, error) {
	home, err := githubSyncHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "bindings", b.Key()+".json"), nil
}

// githubSyncChannel adapts the verified external channel to the pass.
type githubSyncChannel struct {
	c  workspaceCommand
	rt workspace.NamedRuntime
	b  workspace.ExternalBinding
}

func (g githubSyncChannel) Deliver(ctx context.Context, name string, text []byte) (bool, error) {
	var wrote bool
	err := retryWorkspaceAdmission(ctx, func() (bool, error) {
		var err error
		wrote, err = g.c.mail.DeliverExternalInput(ctx, g.rt, g.b, name, text)
		return !wrote, err
	})
	return wrote, err
}

// Intake is the same scan as channel-sync, repeated while more items remain.
func (g githubSyncChannel) Intake(ctx context.Context) error {
	if err := g.c.prepareRecipientContext(ctx, g.c.topology.InterfaceNode, false); err != nil {
		return err
	}
	for scan := 0; scan < githubSyncIntakeScans; scan++ {
		var result workspace.ExternalSync
		err := retryWorkspaceAdmission(ctx, func() (bool, error) {
			var err error
			result, err = g.c.mail.SyncExternal(ctx, g.rt, g.b)
			return len(result.Accepted) == 0 && len(result.Published) == 0, err
		})
		if err != nil {
			return err
		}
		if !result.More {
			return nil
		}
	}
	return errors.New("channel intake still has more items; run github-sync again")
}

func (g githubSyncChannel) Reports(ctx context.Context) ([]githubsync.Report, error) {
	reports, err := g.c.mail.ExternalReports(ctx, g.rt, g.b)
	if err != nil {
		return nil, err
	}
	out := make([]githubsync.Report, 0, len(reports))
	for _, report := range reports {
		out = append(out, githubsync.Report{ID: report.ID, Body: report.Body, SourceFile: report.SourceFile, Fresh: report.Fresh, CreatedAt: report.CreatedAt})
	}
	return out, nil
}

// RunWorkspaceGithubSync performs one bounded pass for one Issue and exits.
// A rate limit or GitHub outage prints one line to stderr and exits 0; only
// real errors return an error. A pass that changed nothing prints nothing.
func RunWorkspaceGithubSync(args []string) error {
	f := newWorkspaceFlags("github-sync")
	source, err := f.source(args)
	if err != nil {
		return err
	}
	if f.fs.NArg() != 1 {
		return errors.New("github-sync requires exactly one ISSUE_URL")
	}
	issue, err := githubsync.ParseIssueURL(f.fs.Arg(0))
	if err != nil {
		return err
	}
	statePath, err := githubSyncState(issue)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	c, err := openWorkspaceCommand(ctx, source)
	if err != nil {
		return err
	}
	defer c.refreshStatusAfterOperation()
	rt, b, err := c.externalBinding(ctx)
	if err != nil {
		return err
	}
	bindingPath, err := githubSyncBinding(b)
	if err != nil {
		return err
	}
	result, err := githubsync.Run(ctx, githubsync.Options{
		Issue: issue, StatePath: statePath, BindingPath: bindingPath, Client: githubsync.GhClient{},
		Channel: githubSyncChannel{c: c, rt: rt, b: b}, Stderr: os.Stderr,
	})
	if err != nil {
		return err
	}
	if result.Delivered > 0 || result.Posted > 0 {
		return json.NewEncoder(os.Stdout).Encode(map[string]int{"delivered": result.Delivered, "posted": result.Posted})
	}
	return nil
}
