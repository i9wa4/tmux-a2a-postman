package app

import (
	"strings"
	"testing"
)

// This release reads guidance version 4 but still writes version 3; the next
// release switches the writer. Mail from either command form carries version 3.
func TestNewMailIsStillWrittenWithGuidanceVersion3(t *testing.T) {
	f := newPublicApprovalFixture(t)
	f.writeConfig(false)
	for name, args := range map[string][]string{
		"send":         {"send", "--config", f.config, "--to", "peer", "--body-file"},
		"send-heredoc": nil,
	} {
		body := "written by " + name + "\n"
		if args == nil {
			out, _, err := f.childOutput(body, "send-heredoc", "--config", f.config, "--to", "peer")
			if err != nil || !strings.Contains(out, `"success":true`) {
				t.Fatalf("%s failed: %v %s", name, err, out)
			}
		} else {
			out, _, err := f.childOutput("", append(args, f.bodyFile(body))...)
			if err != nil || !strings.Contains(out, `"success":true`) {
				t.Fatalf("%s failed: %v %s", name, err, out)
			}
		}
		if sent := f.sent("worker", body); sent.GuidanceVersion != 3 {
			t.Fatalf("%s wrote guidance version %d, want 3 in this release", name, sent.GuidanceVersion)
		}
	}
}
