package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQuotedHeredocOpaqueBodyPreservesReviewerRouteAndArchiveBytes(t *testing.T) {
	f := newPublicApprovalFixture(t)
	configuration := "## `edges`\n```mermaid\ngraph LR\nworker --- reviewer\n```\n## `worker`\nWorker\n## `reviewer`\nReviewer\n"
	if err := os.WriteFile(f.config, []byte(configuration), 0o600); err != nil {
		t.Fatal(err)
	}
	f.tmux("select-pane", "-t", f.peer, "-T", "reviewer")
	const directive = "$panepals-send-message to reviewer:"
	const prompt = directive + "\n$postman-recall\n/review\n"
	body := prompt[len(directive):]
	const wantSHA = "350d12599a23a02c113cc248fd793e9e36816116b37e8bf9a48b677e1a88e7a2"
	if len(body) != 25 || body[0] != '\n' || fmt.Sprintf("%x", sha256.Sum256([]byte(body))) != wantSHA {
		t.Fatal("literal post-colon body including first LF changed")
	}
	sentOutput, err := f.run(f.worker, body, "send-heredoc", "--config", f.config, "--to", "reviewer")
	if err != nil || !sentOutput.Success {
		t.Fatal("production send failed", sentOutput, err)
	}
	sent := f.sent("worker", body)
	if sent.To != "reviewer" || sent.Body != body {
		t.Fatal("reviewer route or exact stdin body changed", sent)
	}
	sentArchive, err := os.ReadFile(filepath.Join(f.box("worker", "sent"), sent.ID+".md"))
	if err != nil || !bytes.HasSuffix(sentArchive, []byte(body)) {
		t.Fatal("sent archive did not end in exact body", err)
	}
	claimed, err := f.run(f.peer, "", "pop", "--config", f.config)
	if err != nil || !claimed.Success || claimed.MarkdownPath == nil {
		t.Fatal("reviewer could not POP body", claimed, err)
	}
	archived := readProtocolArchive(t, *claimed.MarkdownPath)
	if archived.ID != sent.ID || archived.To != "reviewer" || archived.Body != body ||
		fmt.Sprintf("%x", sha256.Sum256([]byte(archived.Body))) != wantSHA {
		t.Fatal("reviewer archive route, body bytes or SHA changed", archived)
	}
	readArchive, err := os.ReadFile(*claimed.MarkdownPath)
	if err != nil || !bytes.HasSuffix(readArchive, []byte(body)) {
		t.Fatal("read archive did not end in exact inert marker lines", err)
	}
}

func TestQuotedHeredocBodyDelimiterDoesNotExecuteSenderText(t *testing.T) {
	f := newPublicApprovalFixture(t)
	configuration := "## `edges`\n```mermaid\ngraph LR\nworker --- reviewer\n```\n## `worker`\nWorker\n## `reviewer`\nReviewer\n"
	if err := os.WriteFile(f.config, []byte(configuration), 0o600); err != nil {
		t.Fatal(err)
	}
	f.tmux("select-pane", "-t", f.peer, "-T", "reviewer")
	const delimiter = "POSTMAN_BODY_7f4c39b2"
	body := "$postman-recall\nPOSTMAN_BODY\nprintf hijack > \"$POSTMAN_SIDE_EFFECT\"\n/review\n"
	for _, line := range strings.Split(body, "\n") {
		if line == delimiter {
			t.Fatal("chosen delimiter collides with body line")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	base := f.child(ctx, f.worker, "send-heredoc", "--config", f.config, "--to", "reviewer")
	sideEffect := filepath.Join(f.home, "sender-side-effect")
	script := "\"$POSTMAN_TEST_SELF\" -test.run=^TestIssue937PublicCLIChild$ <<'" + delimiter + "'\n" + body + delimiter + "\n"
	cmd := exec.CommandContext(ctx, "bash", "-c", script)
	cmd.Env = base.Env
	cmd.Env = append(cmd.Env, "POSTMAN_TEST_SELF="+f.self, "POSTMAN_SIDE_EFFECT="+sideEffect)
	cmd.Dir = base.Dir
	out, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte(`"success":true`)) {
		t.Fatalf("shell-constructed send failed: %v: %s", err, out)
	}
	if _, err := os.Stat(sideEffect); !os.IsNotExist(err) {
		t.Fatalf("body executed in sender shell: %v", err)
	}
	sent := f.sent("worker", body)
	if sent.To != "reviewer" || sent.Body != body {
		t.Fatal("shell changed recipient or body", sent)
	}
	claimed, err := f.run(f.peer, "", "pop", "--config", f.config)
	if err != nil || !claimed.Success || claimed.MarkdownPath == nil {
		t.Fatal("reviewer could not POP shell-constructed body", claimed, err)
	}
	archived := readProtocolArchive(t, *claimed.MarkdownPath)
	if archived.ID != sent.ID || archived.To != "reviewer" || archived.Body != body {
		t.Fatal("reviewer archive differs from literal body", archived)
	}
}

func TestGeneratedReplyDelimiterCollisionPreservesBodyAndSenderShell(t *testing.T) {
	f := newPublicApprovalFixture(t)
	configuration := "## `edges`\n```mermaid\ngraph LR\nworker --- reviewer\n```\n## `worker`\nWorker\n## `reviewer`\nReviewer\n"
	if err := os.WriteFile(f.config, []byte(configuration), 0o600); err != nil {
		t.Fatal(err)
	}
	f.tmux("select-pane", "-t", f.peer, "-T", "reviewer")
	requestBody := "review request\n"
	requestOutput, err := f.run(f.peer, requestBody, "send-heredoc", "--config", f.config, "--to", "worker")
	if err != nil || !requestOutput.Success {
		t.Fatal("request send failed", requestOutput, err)
	}
	request := f.sent("reviewer", requestBody)
	claimed, err := f.run(f.worker, "", "pop", "--config", f.config)
	if err != nil || !claimed.Success || claimed.MarkdownPath == nil {
		t.Fatal("worker could not POP request", claimed, err)
	}
	requestArchive, err := os.ReadFile(*claimed.MarkdownPath)
	if err != nil {
		t.Fatal(err)
	}
	generated := "POSTMAN_BODY_" + request.ID
	if !bytes.Contains(requestArchive, []byte("<<'"+generated+"'")) ||
		!bytes.Contains(requestArchive, []byte("check that no complete line of your actual body equals")) {
		t.Fatal("generated reply guidance lacks a body-checked marker")
	}
	marker := generated + "_SAFE"
	body := "$postman-recall\n" + generated + "\nprintf hijack > \"$POSTMAN_SIDE_EFFECT\"\n/review\n"
	for _, line := range strings.Split(body, "\n") {
		if line == marker {
			t.Fatal("replacement delimiter collides with body line")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	base := f.child(ctx, f.worker, "send-heredoc", "--config", f.config, "--to", request.ID)
	sideEffect := filepath.Join(f.home, "generated-reply-side-effect")
	script := "\"$POSTMAN_TEST_SELF\" -test.run=^TestIssue937PublicCLIChild$ <<'" + marker + "'\n" + body + marker + "\n"
	cmd := exec.CommandContext(ctx, "bash", "-c", script)
	cmd.Env = base.Env
	cmd.Env = append(cmd.Env, "POSTMAN_TEST_SELF="+f.self, "POSTMAN_SIDE_EFFECT="+sideEffect)
	cmd.Dir = base.Dir
	out, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte(`"success":true`)) {
		t.Fatalf("generated-guidance reply failed: %v: %s", err, out)
	}
	if _, err := os.Stat(sideEffect); !os.IsNotExist(err) {
		t.Fatalf("generated marker collision executed sender text: %v", err)
	}
	reply := f.sent("worker", body)
	if reply.To != "reviewer" || reply.Body != body || len(reply.Replies) != 1 || reply.Replies[0].MessageID != request.ID {
		t.Fatal("reply route, correlation or body changed", reply)
	}
	read, err := f.run(f.peer, "", "pop", "--config", f.config)
	if err != nil || !read.Success || read.MarkdownPath == nil {
		t.Fatal("reviewer could not POP reply", read, err)
	}
	archived := readProtocolArchive(t, *read.MarkdownPath)
	if archived.ID != reply.ID || archived.To != "reviewer" || archived.Body != body {
		t.Fatal("reviewer archive differs from literal reply", archived)
	}
}
