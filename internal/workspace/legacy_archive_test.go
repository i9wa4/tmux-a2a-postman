package workspace

import (
	"bytes"
	"strings"
	"testing"
)

func TestHistoricalGuidanceArchiveRemainsCanonical(t *testing.T) {
	for _, tc := range []struct {
		version int
		command string
	}{
		{2, "tmux-a2a-postman send-heredoc"},
		{3, "panepals send-heredoc"},
		{4, "panepals send --to"},
	} {
		msg := Message{ID: "m-20261120T140000.000000000Z-Ab12Cd", From: "peer", To: "builder", NeedsReply: true, InputRequestID: "ireq_0123456789abcdef0123456789abcdef", CreatedAt: "2026-11-20T14:00:00Z", Body: "literal sender body\n", GuidanceVersion: tc.version}
		raw, err := encodeMessage(msg)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(raw, []byte(tc.command)) {
			t.Fatalf("version %d lost command", tc.version)
		}
		decoded, err := DecodeArchive(raw)
		if err != nil || decoded.Body != msg.Body || decoded.ID != msg.ID {
			t.Fatalf("version %d not canonical: %v", tc.version, err)
		}
		other := "panepals send-heredoc"
		switch tc.version {
		case 3:
			other = "tmux-a2a-postman send-heredoc"
		case 4:
			other = "send-heredoc"
		}
		if strings.Contains(string(raw), other) {
			t.Fatalf("version %d mixed product guidance", tc.version)
		}
	}
}
