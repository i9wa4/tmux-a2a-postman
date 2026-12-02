package app

import (
	"os"
	"path/filepath"
	"testing"
)

// Ordinary mail must still make a complete exact round trip when the
// configured command approver has no live pane. Execution approval is a
// separate operation; this exchange never invokes execute-heredoc.
func TestDirectMailRoundTripWithoutLiveApprover(t *testing.T) {
	f := newPublicApprovalFixture(t)
	logbook := filepath.Join(f.home, "logbook")
	t.Setenv("POSTMAN_LOGBOOK_ROOT", logbook)
	work := filepath.Join(f.home, "work")
	recipient := f.tmux("split-window", "-d", "-t", f.worker, "-c", work, "-P", "-F", "#{pane_id}", "exec sleep 120")
	f.tmux("select-pane", "-t", recipient, "-T", "recipient")
	config := "## `edges`\n```mermaid\ngraph LR\nworker --- recipient\nworker --- peer:::command_approver_node\n```\n## `worker`\nWorker\n## `recipient`\nRecipient\n## `peer`\nApprover\n"
	if err := os.WriteFile(f.config, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	f.tmux("kill-pane", "-t", f.peer)

	requestBody := "ordinary direct request\n"
	requestResult, err := f.run(f.worker, requestBody, "send-heredoc", "--config", f.config, "--to", "recipient")
	if err != nil || !requestResult.Success {
		t.Fatal("node-addressed send waited for unavailable approver", requestResult, err)
	}
	claimed, err := f.run(recipient, "", "pop", "--config", f.config)
	if err != nil || !claimed.Success || claimed.MarkdownPath == nil {
		t.Fatal("recipient POP", claimed, err)
	}
	request := readProtocolArchive(t, *claimed.MarkdownPath)
	if request.Body != requestBody || request.From != "worker" || request.To != "recipient" {
		t.Fatal("request content or route", request)
	}
	// The shared human-decision record is optional for ordinary mail. A
	// malformed record must not turn the exact reply into an execution request.
	if err := os.MkdirAll(logbook, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logbook, "approvals.md"), []byte("malformed approval metadata\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	replyBody := "ordinary direct exact reply\n"
	replyResult, err := f.run(recipient, replyBody, "send-heredoc", "--config", f.config, "--to", request.ID)
	if err != nil || !replyResult.Success {
		t.Fatal("exact reply waited for unavailable approver", replyResult, err)
	}
	claimed, err = f.run(f.worker, "", "pop", "--config", f.config)
	if err != nil || !claimed.Success || claimed.MarkdownPath == nil {
		t.Fatal("requester POP", claimed, err)
	}
	reply := readProtocolArchive(t, *claimed.MarkdownPath)
	if reply.Body != replyBody || reply.From != "recipient" || reply.To != "worker" || len(reply.Replies) != 1 || reply.Replies[0].MessageID != request.ID {
		t.Fatal("exact reply content or correlation", reply)
	}
}
