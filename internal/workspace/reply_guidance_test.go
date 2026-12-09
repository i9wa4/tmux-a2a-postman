package workspace

import (
	"strings"
	"testing"
)

func TestReplyGuidanceV2ChecksDelimiterWithoutChangingV1(t *testing.T) {
	id := "m-20261120T140000.000000000Z-Ab12Cd"
	msg := Message{ID: id, NeedsReply: true, GuidanceVersion: 1}
	old := ReplyGuidance(msg)
	if !strings.Contains(old, "<<'POSTMAN_BODY'\n<your reply>\nPOSTMAN_BODY\n") || strings.Contains(old, "check that no complete line") {
		t.Fatal("legacy reply guidance changed", old)
	}
	msg.GuidanceVersion = 2
	marker := ReplyHeredocDelimiter(id)
	current := ReplyGuidance(msg)
	if !strings.Contains(current, "postman reply guidance v2") ||
		!strings.Contains(current, "<<'"+marker+"'\n<your reply>\n"+marker+"\n") ||
		!strings.Contains(current, "check that no complete line of your actual body equals") ||
		strings.Contains(current, "<<'POSTMAN_BODY'\n") {
		t.Fatal("current reply guidance lacks collision check", current)
	}
	msg.External = &ExternalMessage{Direction: "in"}
	external := ReplyGuidance(msg)
	if !strings.Contains(external, "channel-report-heredoc") || !strings.Contains(external, "<<'"+marker+"'") ||
		!strings.Contains(external, "check that no complete line") {
		t.Fatal("external report guidance lacks collision check", external)
	}
	msg.External = nil
	msg.GuidanceVersion = 3
	newGuidance := ReplyGuidance(msg)
	if !strings.Contains(newGuidance, "postman reply guidance v3") || !strings.Contains(newGuidance, "panepals send-heredoc") || strings.Contains(newGuidance, "tmux-a2a-postman send-heredoc") {
		t.Fatal("PanePals guidance not versioned separately", newGuidance)
	}
	msg.External = nil
	msg.NeedsReply = false
	optional := OptionalReplyGuidance(msg)
	if !strings.Contains(optional, "<<'"+marker+"'") || !strings.Contains(optional, "check that no complete line") {
		t.Fatal("optional reply guidance lacks collision check", optional)
	}
	if again := ContinueConversationGuidance(msg); !strings.Contains(again, "`panepals send-heredoc --to <configured-role>`") {
		t.Fatal("version 3 continue-conversation text changed", again)
	}
}

func TestReplyGuidanceV4TeachesBodyFileCommands(t *testing.T) {
	id := "m-20261120T140000.000000000Z-Ab12Cd"
	msg := Message{ID: id, NeedsReply: true, GuidanceVersion: 4}
	required := ReplyGuidance(msg)
	if !strings.Contains(required, "postman reply guidance v4") ||
		!strings.Contains(required, "panepals send --to "+id+" --body-file /tmp/<new-unique-name>.md") ||
		strings.Contains(required, "<<'") || strings.Contains(required, "heredoc") {
		t.Fatal("v4 reply guidance does not teach --body-file", required)
	}
	msg.External = &ExternalMessage{Direction: "in"}
	external := ReplyGuidance(msg)
	if !strings.Contains(external, "panepals channel-report --to "+id+" --state done --body-file ") ||
		strings.Contains(external, "<<'") || strings.Contains(external, "heredoc") {
		t.Fatal("v4 external guidance does not teach --body-file", external)
	}
	msg.NeedsReply = false
	if optional := OptionalReplyGuidance(msg); !strings.Contains(optional, "panepals send --to "+id+" --body-file ") || strings.Contains(optional, "<<'") {
		t.Fatal("v4 optional guidance does not teach --body-file", optional)
	}
	if again := ContinueConversationGuidance(msg); !strings.Contains(again, "panepals send --to <configured-role> --body-file <absolute path>") {
		t.Fatal("v4 continue-conversation text does not teach --body-file", again)
	}
	msg.NeedsReply = true
	msg.External = nil
	msg.Kind = "execution-request"
	if typed := ReplyGuidance(msg); !strings.Contains(typed, "panepals approve-execution --to "+id) {
		t.Fatal("v4 typed guidance lost the decision actions", typed)
	}
	// Archives written before version 4 keep the heredoc form they were saved with.
	msg.Kind, msg.GuidanceVersion = "", 3
	if old := ReplyGuidance(msg); !strings.Contains(old, "panepals send-heredoc --to "+id) {
		t.Fatal("version 3 guidance changed", old)
	}
}
