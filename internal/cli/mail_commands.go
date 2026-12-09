package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/i9wa4/tmux-panepals/internal/diagnostic"
	"github.com/i9wa4/tmux-panepals/internal/displaytime"
	"github.com/i9wa4/tmux-panepals/internal/githubsync"
	"github.com/i9wa4/tmux-panepals/internal/messageid"
	"github.com/i9wa4/tmux-panepals/internal/workspace"
)

type mailOutput struct {
	trace             *diagnostic.Recorder
	facts             diagnostic.Facts
	RefreshEligible   bool                    `json:"-"`
	Workspace         string                  `json:"workspace"`
	AsOf              string                  `json:"as_of"`
	DisplayAsOf       string                  `json:"display_as_of,omitempty"`
	DisplayCreatedAt  string                  `json:"display_created_at,omitempty"`
	Success           bool                    `json:"success"`
	Self              workspace.NodeStatus    `json:"self"`
	MarkdownPath      **string                `json:"markdown_absolute_path,omitempty"`
	Instruction       string                  `json:"instruction,omitempty"`
	Notification      *workspace.NoticeResult `json:"notification,omitempty"`
	RecoveryMessageID string                  `json:"recovery_message_id,omitempty"`
	Reason            string                  `json:"reason,omitempty"`
}

func finishMail(c *workspaceCommand, out *mailOutput, operationErr error) (retErr error) {
	trace := out.trace
	defer func() { trace.End(diagnostic.ErrorOutcome(retErr), out.facts); diagnosticWarning(os.Stderr, trace) }()
	out.Success = operationErr == nil
	out.AsOf = time.Now().UTC().Format(time.RFC3339Nano)
	if c != nil {
		if out.RefreshEligible {
			result := c.refreshStatusAfterOperation()
			out.facts.Capture = result.Status
		}

		out.Workspace, out.AsOf, out.Self = collectPostOperationSelf(c, trace)
	} else if operationErr != nil {
		out.Self.Reason = operationErr.Error()
	}
	if display, err := displaytime.FromRFC3339(out.AsOf, time.Local); err == nil {
		out.DisplayAsOf = display
	}
	if operationErr != nil {
		out.Reason = operationErr.Error()
	}
	operation := "mail"
	claimed := false
	if out.MarkdownPath != nil {
		operation = "pop"
		claimed = *out.MarkdownPath != nil
	}
	out.Instruction = resultGuidance(out.Self, operation, out.Success, claimed, out.Instruction, false, false)
	outputSpan := trace.Start("result_output")
	writeErr := json.NewEncoder(os.Stdout).Encode(out)
	outputSpan.Error(writeErr)
	if err := writeErr; err != nil {
		return err
	}
	if operationErr != nil {
		return reportedError{operationErr}
	}
	return nil
}

func RunWorkspacePop(args []string) (retErr error) {
	trace := invocationDiagnostic("pop")
	var c *workspaceCommand
	var path *string
	out := mailOutput{MarkdownPath: &path, trace: trace, facts: diagnostic.Facts{Mail: "not_attempted", Capture: "not_attempted", Notification: "not_attempted"}}
	defer func() { retErr = finishMail(c, &out, retErr) }()
	f := newWorkspaceFlags("pop")
	configPath, err := f.source(args)
	if err != nil {
		return err
	}
	if f.fs.NArg() != 0 {
		return errors.New("pop takes no positional arguments")
	}
	ctx, cancel := context.WithTimeout(diagnostic.With(context.Background(), trace), 10*time.Second)
	defer cancel()
	opened, err := openWorkspaceCommand(ctx, configPath)
	if err != nil {
		return err
	}
	c = &opened
	c.attachDiagnostic(ctx, trace)
	out.RefreshEligible = true
	mailSpan := trace.Start("mail_operation")
	var claim *workspace.Claimed
	err = retryWorkspaceAdmission(ctx, func() (bool, error) {
		var err error
		claim, err = c.mail.Claim(ctx, c.boundRuntime(), "")
		return claim == nil, err
	})
	mailSpan.Error(err)
	out.facts.Mail = "empty"
	if err != nil {
		out.facts.Mail = "unknown"
	}
	if claim != nil {
		out.facts.Mail = "claimed"
		noteMessage(trace, claim.Message, c.caller.Caller.Role)
		path = &claim.Path
		if display, err := displaytime.FromRFC3339(claim.Message.CreatedAt, time.Local); err == nil {
			out.DisplayCreatedAt = display
		}
		quotedPath := "'" + strings.ReplaceAll(claim.Path, "'", "'\\''") + "'"
		out.Instruction = "Read the complete file by running `cat " + quotedPath + "` directly through EOF. Do not use `execute` for this read."
	}
	return err
}

func readHeredoc(stdin io.Reader) (string, error) {
	if defaultStdinIsTerminal(stdin) {
		return "", sendHeredocBodySourceError()
	}
	body, err := io.ReadAll(io.LimitReader(stdin, 60*1024+1))
	if err != nil {
		return "", err
	}
	if len(body) == 0 || len(body) > 60*1024 {
		return "", errors.New("quoted heredoc body must contain 1 to 61440 bytes")
	}
	if !utf8.Valid(body) {
		return "", errors.New("heredoc body must be valid UTF-8")
	}
	return string(body), nil
}

func replyTarget(value string) ([]string, bool, error) {
	if !strings.HasPrefix(value, "m-") && !strings.Contains(value, ",") {
		return nil, false, nil
	}
	ids := strings.Split(value, ",")
	if len(ids) > workspace.MaxCombinedReplies {
		return nil, true, errors.New("at most 16 reply IDs are supported")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !messageid.Valid(id) || seen[id] {
			return nil, true, errors.New("invalid or duplicate reply ID")
		}
		seen[id] = true
	}
	return ids, true, nil
}

// RunWorkspaceSendHeredoc is the old form, kept for one release.
func RunWorkspaceSendHeredoc(args []string) error {
	oldCommandNotice("send-heredoc", "send --to <target> --body-file <absolute path>")
	return runWorkspaceSend("send-heredoc", args, false)
}

// RunWorkspaceSend sends the Markdown file named by --body-file.
func RunWorkspaceSend(args []string) error {
	return runWorkspaceSend("send", args, true)
}

func runWorkspaceSend(name string, args []string, fromFile bool) (retErr error) {
	trace := invocationDiagnostic(name)
	var c *workspaceCommand
	out := mailOutput{trace: trace, facts: diagnostic.Facts{Mail: "not_attempted", Capture: "not_attempted", Notification: "not_attempted"}}
	defer func() { retErr = finishMail(c, &out, retErr) }()
	f := newWorkspaceFlags(name)
	to := f.fs.String("to", "", "recipient node, interface route, or claimed message IDs")
	bodyFile := bodyFileFlag(f, fromFile)
	configPath, err := f.source(args)
	if err != nil {
		return err
	}
	if *to == "" || f.fs.NArg() != 0 || (fromFile && *bodyFile == "") {
		return errors.New(name + " requires --to" + bodyFileRequirement(fromFile) + " and no positional arguments")
	}
	ids, isReply, err := replyTarget(*to)
	if err != nil {
		return err
	}
	var body string
	if !fromFile {
		body, err = readHeredoc(os.Stdin)
		trace.Add("body_bytes", int64(len(body)), 0)
		if err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(diagnostic.With(context.Background(), trace), 10*time.Second)
	defer cancel()
	opened, err := openWorkspaceCommand(ctx, configPath)
	if err != nil {
		return err
	}
	c = &opened
	c.attachDiagnostic(ctx, trace)
	if fromFile {
		body, err = readBodyFile(*bodyFile, c.topology.BodyFilePlaces)
		trace.Add("body_bytes", int64(len(body)), 0)
		if err != nil {
			return err
		}
	}
	remoteReply := false
	if isReply {
		sources, err := c.mail.ReplySources(ctx, c.boundRuntime(), ids)
		if err != nil {
			return err
		}
		first := sources[0]
		remoteReply = first.External != nil && first.External.Direction == "in"
		*to = first.From
		if first.FromSession != "" {
			*to = first.FromSession + ":" + first.From
		}
	}
	if remoteReply || (!isReply && *to == workspace.RemoteRecipient) {
		return c.sendRemote(ctx, trace, &out, isReply, ids, body)
	}
	recipient := *to
	if _, role, cross := strings.Cut(*to, ":"); cross {
		recipient = role
	}
	crossSession := strings.Contains(*to, ":")
	if !crossSession {
		if err := c.prepareRecipientContext(ctx, recipient, false); err != nil {
			return err
		}
	}
	mailSpan := trace.Start("mail_operation")
	defer func() { mailSpan.Error(retErr) }()
	var msg workspace.Message
	if crossSession {
		caller, err := c.namedCaller(ctx)
		if err != nil {
			return err
		}
		snapshot, err := caller.Snapshot(ctx)
		if err != nil {
			return err
		}
		if strings.Count(*to, ":") != 1 || snapshot.Caller.Role != c.topology.InterfaceNode {
			return errors.New("recipient is not a directory interface")
		}
		session, role, _ := strings.Cut(*to, ":")
		targetRoot, routeErr := c.runtime.NativePeerRoot(ctx, session, role)
		if routeErr != nil {
			return fmt.Errorf("locate native recipient: %w", routeErr)
		}
		interfaces, routeErr := c.mail.Store.VerifiedDirectoryInterfacesOnRoute(ctx, c.runtime, c.topology.InterfaceNode, targetRoot)
		if routeErr != nil {
			return fmt.Errorf("verify addressed directory route: %w", routeErr)
		}
		selected, routeErr := workspace.DirectDirectoryPeer(interfaces, caller.Name(), session)
		if routeErr != nil {
			return routeErr
		}
		if role != selected.Role() {
			return errors.New("recipient is not the verified directory interface")
		}
		if err := c.prepareRecipientContext(ctx, recipient, true, interfaces); err != nil {
			return err
		}
		peer := selected.Runtime.WithDirectoryRoute()
		out.RefreshEligible = true
		err = retryWorkspaceAdmission(ctx, func() (bool, error) {
			var err error
			if isReply {
				msg, err = c.mail.SendCrossReply(ctx, caller, peer, ids, body)
			} else {
				msg, err = c.mail.SendCrossWithReply(ctx, caller, peer, body, "", "", true)
			}
			return msg.ID == "", err
		})
		if err == nil {
			notice := c.mail.Store.NotifyCommittedAfterCommit(ctx, caller, peer, msg)
			out.facts.Notification = notice.Status
			if notice.Status != "accepted" {
				out.Notification = &notice
			}
		}
		retErr = err
	} else {
		if !c.permits(*to) {
			return errors.New("recipient is not a configured outgoing edge")
		}
		out.RefreshEligible = true
		err = retryWorkspaceAdmission(ctx, func() (bool, error) {
			var err error
			if isReply {
				msg, err = c.mail.SendReply(ctx, c.boundRuntime(), ids, body)
			} else {
				msg, err = c.mail.Send(ctx, c.boundRuntime(), *to, body, "", true)
			}
			return msg.ID == "", err
		})
		if err == nil {
			notice := c.mail.Store.NotifyCommittedAfterCommit(ctx, c.boundRuntime(), c.runtime, msg)
			out.facts.Notification = notice.Status
			if notice.Status != "accepted" {
				out.Notification = &notice
			}
		}
		retErr = err
	}
	noteMessage(trace, msg, c.caller.Caller.Role)
	if retErr == nil {
		out.facts.Mail = "committed"
	} else {
		out.facts.Mail = "unknown"
	}
	if retErr != nil && msg.ID != "" {
		out.RecoveryMessageID = msg.ID
	}
	return retErr
}

// sendRemote handles the virtual `remote` recipient. It is visible only to the
// verified interface node, publishes to the external outbox, and never
// notifies a pane.
func (c *workspaceCommand) sendRemote(ctx context.Context, trace *diagnostic.Recorder, out *mailOutput, isReply bool, ids []string, body string) (retErr error) {
	if isReply && len(ids) != 1 {
		return errors.New("a reply to remote accepts exactly one claimed message ID")
	}
	// Other nodes get the same answer as for any unconfigured recipient.
	if c.topology.ExternalRoot == "" || c.caller.Caller.Role != c.topology.InterfaceNode {
		return errors.New("recipient is not a configured outgoing edge")
	}
	rt, b, err := c.externalBinding(ctx)
	if err != nil {
		return err
	}
	if !isReply {
		// A new message needs an Issue to go to; nothing waits unaddressed.
		claimPath, err := githubSyncBinding(b)
		if err != nil {
			return err
		}
		if _, _, err := githubsync.ReadClaim(claimPath); errors.Is(err, os.ErrNotExist) {
			return errors.New("no Issue is bound yet; run github-sync ISSUE_URL first")
		} else if err != nil {
			return err
		}
	}
	span := trace.Start("mail_operation")
	defer func() { span.Error(retErr) }()
	out.RefreshEligible = true
	var msg workspace.Message
	retErr = retryWorkspaceAdmission(ctx, func() (bool, error) {
		var err error
		if isReply {
			msg, err = c.mail.ReplyRemote(ctx, rt, b, ids[0], body)
		} else {
			msg, err = c.mail.SendRemote(ctx, rt, b, body)
		}
		return msg.ID == "", err
	})
	noteMessage(trace, msg, c.caller.Caller.Role)
	if retErr == nil {
		out.facts.Mail = "committed"
	} else {
		out.facts.Mail = "unknown"
	}
	if retErr != nil && msg.ID != "" {
		out.RecoveryMessageID = msg.ID
	}
	return retErr
}
