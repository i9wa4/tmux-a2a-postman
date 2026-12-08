package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/i9wa4/tmux-panepals/internal/workspace"
)

func TestWorkspacePopProcessReportsRemainingBatchAndContinuation(t *testing.T) {
	f := newPublicApprovalFixture(t)
	want := map[string]string{}
	for index := range 3 {
		body := fmt.Sprintf("batch message %d\nread through this final line\n", index)
		if sent, err := f.run(f.peer, body, "send-heredoc", "--config", f.config, "--to", "worker"); err != nil || !sent.Success {
			t.Fatal(sent, err)
		}
		want[f.sent("peer", body).ID] = body
	}
	for remaining := 2; remaining >= 0; remaining-- {
		got, err := f.run(f.worker, "", "pop", "--config", f.config)
		if err != nil || !got.Success || got.MarkdownPath == nil || got.Self.UnreadCount == nil || *got.Self.UnreadCount != remaining {
			t.Fatal("incorrect post-claim unread count", remaining, got, err)
		}
		archived := readProtocolArchive(t, *got.MarkdownPath)
		if body, ok := want[archived.ID]; !ok || body != archived.Body {
			t.Fatal("duplicate or unexpected archive", archived)
		}
		delete(want, archived.ID)
		if remaining > 0 {
			for _, fragment := range []string{
				fmt.Sprintf("Remaining unread messages after this POP: %d", remaining),
				"After fully reading and handling this archive",
				"run `panepals pop` again without waiting for another notification",
				"stop on zero, unknown, or an empty POP",
			} {
				if !strings.Contains(got.Instruction, fragment) {
					t.Fatal("missing batch guidance", fragment, got.Instruction)
				}
			}
		} else if strings.Contains(got.Instruction, "pop` again") {
			t.Fatal("empty inbox requested another POP", got.Instruction)
		}
		if reply, err := f.run(f.worker, "read complete; batch item handled", "send-heredoc", "--config", f.config, "--to", archived.ID); err != nil || !reply.Success {
			t.Fatal(reply, err)
		}
	}
	empty, err := f.run(f.worker, "", "pop", "--config", f.config)
	if err != nil || !empty.Success || empty.MarkdownPath != nil || empty.Instruction != "" || empty.Self.UnreadCount == nil || *empty.Self.UnreadCount != 0 {
		t.Fatal("empty POP must end the batch", empty, err)
	}
	if empty.DisplayAsOf == "" || empty.DisplayCreatedAt != "" {
		t.Fatal("empty POP needs an operation time but no invented message time", empty)
	}
}

func TestWorkspacePopProcessUsesClaimedArchiveWhenNewerHintNeedsNoReply(t *testing.T) {
	f := newPublicApprovalFixture(t)
	const olderBody = "older work request"
	if sent, err := f.run(f.peer, olderBody, "send-heredoc", "--config", f.config, "--to", "worker"); err != nil || !sent.Success {
		t.Fatal(sent, err)
	}
	older := f.sent("peer", olderBody)
	const requestBody = "request that receives a no-reply answer"
	if sent, err := f.run(f.worker, requestBody, "send-heredoc", "--config", f.config, "--to", "peer"); err != nil || !sent.Success {
		t.Fatal(sent, err)
	}
	request := f.sent("worker", requestBody)
	peerPop, err := f.run(f.peer, "", "pop", "--config", f.config)
	if err != nil || !peerPop.Success || peerPop.MarkdownPath == nil || readProtocolArchive(t, *peerPop.MarkdownPath).ID != request.ID {
		t.Fatal(peerPop, err)
	}
	const answerBody = "answer to worker request"
	if sent, err := f.run(f.peer, answerBody, "send-heredoc", "--config", f.config, "--to", request.ID); err != nil || !sent.Success {
		t.Fatal(sent, err)
	}
	answer := f.sent("peer", answerBody)
	if answer.NeedsReply || answer.ID <= older.ID {
		t.Fatal("expected newer no-reply mail", older, answer)
	}

	// The latest hint concerns answer, but POP must claim older first.
	first, err := f.run(f.worker, "", "pop", "--config", f.config)
	if err != nil || !first.Success || first.MarkdownPath == nil || first.Self.UnreadCount == nil || *first.Self.UnreadCount != 1 {
		t.Fatal(first, err)
	}
	claimed := readProtocolArchive(t, *first.MarkdownPath)
	if claimed.ID != older.ID || !claimed.NeedsReply || claimed.Body != olderBody {
		t.Fatal(claimed)
	}
	const workResult = "older request completed with evidence"
	if sent, err := f.run(f.worker, workResult, "send-heredoc", "--config", f.config, "--to", claimed.ID); err != nil || !sent.Success {
		t.Fatal(sent, err)
	}
	reply := f.sent("worker", workResult)
	if reply.NeedsReply || len(reply.Replies) != 1 || reply.Replies[0].MessageID != older.ID {
		t.Fatal(reply)
	}
	second, err := f.run(f.worker, "", "pop", "--config", f.config)
	if err != nil || !second.Success || second.MarkdownPath == nil || second.Self.UnreadCount == nil || *second.Self.UnreadCount != 0 {
		t.Fatal(second, err)
	}
	claimed = readProtocolArchive(t, *second.MarkdownPath)
	if claimed.ID != answer.ID || claimed.NeedsReply || claimed.Body != answerBody {
		t.Fatal(claimed)
	}
	empty, err := f.run(f.worker, "", "pop", "--config", f.config)
	if err != nil || !empty.Success || empty.MarkdownPath != nil || empty.Instruction != "" {
		t.Fatal(empty, err)
	}
	entries, err := os.ReadDir(f.box("worker", "sent"))
	if err != nil || len(entries) != 2 {
		t.Fatal("unexpected worker send after no-reply archive", len(entries), err)
	}
}

func TestWorkspacePopProcessUnknownUnreadDoesNotRequestContinuation(t *testing.T) {
	f := newPublicApprovalFixture(t)
	if sent, err := f.run(f.peer, "claim despite unavailable supplemental counts", "send-heredoc", "--config", f.config, "--to", "worker"); err != nil || !sent.Success {
		t.Fatal(sent, err)
	}
	// Corrupt a new inbox entry only after the receipt exists, during the
	// supplemental native refresh. The claim stays valid while unread becomes
	// unknown; damage in another box can leave unread independently known.
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(f.home, "shim")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	sent := f.sent("peer", "claim despite unavailable supplemental counts")
	receipt := filepath.Join(f.box("worker", "read"), sent.ID+".pop.json")
	invalid := filepath.Join(f.box("worker", "inbox"), "invalid.md")
	shim := fmt.Sprintf("#!/bin/sh\nif [ -f %q ]; then printf 'damaged concurrent entry' > %q; fi\nexec %q \"$@\"\n", receipt, invalid, realTmux)
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(shim), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	got, err := f.run(f.worker, "", "pop", "--config", f.config)
	if err != nil || !got.Success || got.MarkdownPath == nil || got.Self.UnreadCount != nil || got.Self.Reason == "" {
		t.Fatal("supplemental uncertainty must not undo the claim or become zero", got, err)
	}
	if got.Instruction == "" || strings.Contains(got.Instruction, "pop` again") || strings.Contains(got.Instruction, "Remaining unread messages") {
		t.Fatal("unknown count must retain full-read guidance without requesting continuation", got.Instruction)
	}
}

func TestWorkspacePopProcessFirstClaimIsDurable(t *testing.T) {
	f := newPublicApprovalFixture(t)
	body := "literal $HOME `code` 日本語\n\nthrough EOF\n"
	send, err := f.run(f.peer, body, "send-heredoc", "--config", f.config, "--to", "worker")
	if err != nil || !send.Success {
		t.Fatal(send, err)
	}
	sent := f.sent("peer", body)
	got, err := f.run(f.worker, "", "pop", "--config", f.config)
	if err != nil || !got.Success || got.MarkdownPath == nil {
		t.Fatal(got, err)
	}
	expected := filepath.Join(f.box("worker", "read"), sent.ID+".md")
	if *got.MarkdownPath != expected || !filepath.IsAbs(expected) {
		t.Fatal(got.MarkdownPath, expected)
	}
	if got.Instruction != "Read the complete file by running `cat '"+expected+"'` directly through EOF. Do not use `execute-heredoc` for this read." {
		t.Fatal("POP must require a complete archive read before any handling decision", got.Instruction)
	}
	archived := readProtocolArchive(t, expected)
	if archived.ID != sent.ID || archived.Body != body || archived.CreatedAt != sent.CreatedAt {
		t.Fatal(archived)
	}
	for _, pair := range [][2]string{{got.AsOf, got.DisplayAsOf}, {archived.CreatedAt, got.DisplayCreatedAt}} {
		canonical, err := time.Parse(time.RFC3339Nano, pair[0])
		if err != nil {
			t.Fatal("invalid canonical timestamp", pair[0], err)
		}
		displayed, err := time.Parse(time.RFC3339Nano, pair[1])
		if err != nil || !displayed.Equal(canonical) || !strings.ContainsAny(pair[1][len(pair[1])-6:], "+-") {
			t.Fatal("display time must preserve the instant with a numeric offset", pair, err)
		}
	}
	raw, err := os.ReadFile(strings.TrimSuffix(expected, ".md") + ".pop.json")
	var receipt workspace.ClaimReceipt
	if err != nil || json.Unmarshal(raw, &receipt) != nil || receipt.Version != 1 || receipt.ID != sent.ID || receipt.Role != "worker" || receipt.ClaimedAt == "" {
		t.Fatal("missing durable receipt", string(raw), err)
	}
	if _, err := os.Stat(filepath.Join(f.box("worker", "inbox"), sent.ID+".md")); !os.IsNotExist(err) {
		t.Fatal("claimed inbox remains", err)
	}
	second, err := f.run(f.worker, "", "pop", "--config", f.config)
	if err != nil || !second.Success || second.MarkdownPath != nil || second.Instruction != "" || second.Self.LastPopAt == nil || *second.Self.LastPopAt != receipt.ClaimedAt {
		t.Fatal("empty POP changed receipt/time", second, err)
	}
}

func TestWorkspacePopProcessDisplaysLocalOffsetFromNonUTCHost(t *testing.T) {
	f := newPublicApprovalFixture(t)
	f.timeZone = "Asia/Tokyo"
	const body = "non-UTC display check"
	if sent, err := f.run(f.peer, body, "send-heredoc", "--config", f.config, "--to", "worker"); err != nil || !sent.Success {
		t.Fatal(sent, err)
	}
	sent := f.sent("peer", body)
	got, err := f.run(f.worker, "", "pop", "--config", f.config)
	if err != nil || !got.Success || got.MarkdownPath == nil {
		t.Fatal(got, err)
	}
	archived := readProtocolArchive(t, *got.MarkdownPath)
	if archived.ID != sent.ID || archived.CreatedAt != sent.CreatedAt || archived.Body != body {
		t.Fatal("archive changed", archived)
	}
	for _, pair := range [][2]string{{got.AsOf, got.DisplayAsOf}, {archived.CreatedAt, got.DisplayCreatedAt}} {
		canonical, canonicalErr := time.Parse(time.RFC3339Nano, pair[0])
		displayed, displayErr := time.Parse(time.RFC3339Nano, pair[1])
		if canonicalErr != nil || displayErr != nil || !strings.HasSuffix(pair[0], "Z") || !strings.HasSuffix(pair[1], "+09:00") || !displayed.Equal(canonical) {
			t.Fatalf("POP local display differs from canonical instant: %q %q %v %v", pair[0], pair[1], canonicalErr, displayErr)
		}
	}
}

func TestWorkspacePopProcessReadCommandPreservesShellSpecialPath(t *testing.T) {
	f := newPublicApprovalFixture(t)
	f.stateHome = filepath.Join(f.stateHome, "space ! ' $ ` ; \\ end")
	const body = "special path archive through EOF\n"
	if sent, err := f.run(f.peer, body, "send-heredoc", "--config", f.config, "--to", "worker"); err != nil || !sent.Success {
		t.Fatal(sent, err)
	}
	got, err := f.run(f.worker, "", "pop", "--config", f.config)
	if err != nil || !got.Success || got.MarkdownPath == nil {
		t.Fatal(got, err)
	}
	const prefix = "Read the complete file by running `"
	const suffix = "` directly through EOF. Do not use `execute-heredoc` for this read."
	if !strings.HasPrefix(got.Instruction, prefix) || !strings.HasSuffix(got.Instruction, suffix) {
		t.Fatal("missing direct command", got.Instruction)
	}
	command := strings.TrimSuffix(strings.TrimPrefix(got.Instruction, prefix), suffix)
	shell, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh unavailable")
	}
	output, err := exec.Command(shell, "-ic", command).Output()
	if err != nil {
		t.Fatal("emitted command failed in an interactive shell", command, err)
	}
	want, err := os.ReadFile(*got.MarkdownPath)
	if err != nil || string(output) != string(want) {
		t.Fatal("emitted command did not read the claimed archive through EOF", err)
	}
}

// Claude Code reads files with its Read tool, so POP names that tool with the
// exact claimed path and no offset or limit; other runtimes keep `cat`.
func TestWorkspacePopInstructionNamesTheReadToolForClaudeCode(t *testing.T) {
	f := newPublicApprovalFixture(t)
	body := "runtime specific read instruction\n"
	if send, err := f.run(f.peer, body, "send-heredoc", "--config", f.config, "--to", "worker"); err != nil || !send.Success {
		t.Fatal(send, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := f.child(ctx, f.worker, "pop", "--config", f.config)
	cmd.Env = append(cmd.Env, "CLAUDECODE=1")
	raw, err := cmd.Output()
	var got protocolOutput
	if err != nil || json.Unmarshal(raw, &got) != nil || !got.Success || got.MarkdownPath == nil {
		t.Fatal(string(raw), err)
	}
	want := "Read the complete file by calling the Read tool on `" + *got.MarkdownPath + "` with no offset or limit, through EOF. Do not use `execute-heredoc` for this read."
	if got.Instruction != want {
		t.Fatal(got.Instruction)
	}
}
