package workspace

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// ExternalReport is one retained interface report for a bridge to publish.
// SourceFile is the channel file name of the claimed request it answers; it is
// empty for a report without one.
type ExternalReport struct {
	ID         string
	State      string
	Body       string
	SourceFile string
	// Fresh is a message sent to the virtual recipient that answers no claimed
	// request. CreatedAt is its commit time.
	Fresh     bool
	CreatedAt time.Time
}

// DeliverExternalInput publishes one complete request text into the binding's
// external inbox under the channel's write rules and root lock. It reports
// whether it wrote the file. A name that was already delivered (still in
// inbox/, or archived in read/) is left alone, so a repeat or an edited source
// text is never delivered twice. Callers still run intake afterwards.
func (m Mail) DeliverExternalInput(ctx context.Context, rt ExternalRuntime, b ExternalBinding, name string, text []byte) (bool, error) {
	if !externalFilename(name) || !strings.HasSuffix(name, ".md") {
		return false, errors.New("invalid external filename")
	}
	if len(text) < 1 || len(text) > 32*1024 || !utf8.Valid(text) || bytes.IndexByte(text, 0) >= 0 {
		return false, errors.New("external input must be 1..32768 UTF-8 bytes without NUL")
	}
	initial, err := rt.Snapshot(ctx)
	if err != nil {
		return false, err
	}
	if err := b.verify(rt, initial); err != nil {
		return false, err
	}
	if err := m.separateExternalRoot(b); err != nil {
		return false, err
	}
	root, lock, err := openExternalRoot(b)
	if err != nil {
		return false, err
	}
	defer func() { _ = lock.Close(); _ = root.Close() }()
	read, err := privateDir(root, "read", false)
	if err != nil {
		return false, err
	}
	defer func() { _ = read.Close() }()
	if _, err := read.Lstat(name); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	inbox, err := privateDir(root, "inbox", false)
	if err != nil {
		return false, err
	}
	defer func() { _ = inbox.Close() }()
	if _, err := inbox.Lstat(name); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := ensureExternalText(inbox, name, text); err != nil {
		return false, err
	}
	return true, nil
}

// ExternalReports lists the binding's retained reports, oldest first, through
// the verified mail store rather than the exported outbox files.
func (m Mail) ExternalReports(ctx context.Context, rt ExternalRuntime, b ExternalBinding) ([]ExternalReport, error) {
	var out []ExternalReport
	err := m.Store.WithVerified(ctx, rt, func(ws *os.Root, s Snapshot) error {
		if err := b.verify(rt, s); err != nil {
			return err
		}
		if err := m.recover(ws); err != nil {
			return err
		}
		reports, err := externalReports(ctx, ws, b)
		if err != nil {
			return err
		}
		for _, report := range reports {
			created, _ := time.Parse(time.RFC3339Nano, report.CreatedAt)
			out = append(out, ExternalReport{
				ID: report.ID, State: report.External.State, Body: report.Body, SourceFile: report.External.Filename,
				Fresh: report.External.State == remoteMessageState, CreatedAt: created,
			})
		}
		return nil
	})
	return out, err
}
