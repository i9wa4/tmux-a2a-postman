package githubsync

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseResponse(t *testing.T) {
	raw := "HTTP/2.0 200 OK\r\nEtag: W/\"abc\"\r\nX-Ratelimit-Remaining: 4990\r\nContent-Type: application/json\r\n\r\n[{\"id\":1}]"
	r, err := ParseResponse([]byte(raw))
	if err != nil || r.Status != 200 || r.Header["etag"] != `W/"abc"` || r.Header["x-ratelimit-remaining"] != "4990" || string(r.Body) != `[{"id":1}]` {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = ParseResponse([]byte("HTTP/2.0 304 Not Modified\nEtag: \"x\"\n\n"))
	if err != nil || r.Status != 304 || len(r.Body) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	for _, bad := range []string{"", "not http\n\nbody", "gh: HTTP 404"} {
		if _, err := ParseResponse([]byte(bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// fakeGh is a stand-in for the real command: it records its arguments and
// stdin and prints a canned `gh api --include` answer. No network is used.
func fakeGh(t *testing.T, answer string, exit int) (string, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + log + "'\nif [ \"$4\" = POST ] || [ \"$3\" = POST ]; then cat >> '" + log + ".stdin'; fi\ncat <<'ANSWER'\n" + answer + "\nANSWER\nexit " + string(rune('0'+exit)) + "\n"
	path := filepath.Join(dir, "gh")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path, log
}

func TestGhClientGetSendsIfNoneMatchAndReadsA304EvenWithNonzeroExit(t *testing.T) {
	for _, exit := range []int{0, 1} {
		path, log := fakeGh(t, "HTTP/2.0 304 Not Modified\nEtag: \"abc\"\n", exit)
		resp, err := GhClient{Command: path}.Get(context.Background(), "repos/o/r/issues/7/comments?per_page=100", `"abc"`)
		if err != nil || resp.Status != 304 {
			t.Fatalf("exit %d: %+v %v", exit, resp, err)
		}
		args, _ := os.ReadFile(log)
		if got := strings.TrimSpace(string(args)); got != `api --include --method GET -H If-None-Match: "abc" repos/o/r/issues/7/comments?per_page=100` {
			t.Fatalf("args %q", got)
		}
	}
}

func TestGhClientErrorStatusesAreResponsesAndMissingStatusIsAnError(t *testing.T) {
	path, _ := fakeGh(t, "HTTP/2.0 403 Forbidden\nRetry-After: 30\n\n{\"message\":\"slow down\"}", 1)
	resp, err := GhClient{Command: path}.Get(context.Background(), "x", "")
	if err != nil || resp.Status != 403 || resp.Header["retry-after"] != "30" {
		t.Fatalf("%+v %v", resp, err)
	}
	path, _ = fakeGh(t, "error connecting to api.github.com", 1)
	if _, err := (GhClient{Command: path}).Get(context.Background(), "x", ""); err == nil {
		t.Fatal("transport failure was not an error")
	}
	if _, err := (GhClient{Command: filepath.Join(t.TempDir(), "absent")}).Get(context.Background(), "x", ""); err == nil || !strings.Contains(err.Error(), "cannot run gh") {
		t.Fatalf("missing gh: %v", err)
	}
}

func TestGhClientPostSendsTheBodyOnStdinNotArgv(t *testing.T) {
	path, log := fakeGh(t, "HTTP/2.0 201 Created\n\n{\"id\":42}", 0)
	secret := "to https://github.com/o/r/issues/7#issuecomment-1\n\nreply \"quoted\" text"
	resp, err := GhClient{Command: path}.Post(context.Background(), "repos/o/r/issues/7/comments", []byte(secret))
	if err != nil || resp.Status != 201 {
		t.Fatalf("%+v %v", resp, err)
	}
	args, _ := os.ReadFile(log)
	stdin, _ := os.ReadFile(log + ".stdin")
	if strings.Contains(string(args), "reply") || !strings.Contains(string(args), "--method POST --input -") {
		t.Fatalf("args %q", args)
	}
	if !strings.Contains(string(stdin), `"body":"to https://github.com/o/r/issues/7#issuecomment-1\n\nreply \"quoted\" text"`) {
		t.Fatalf("stdin %q", stdin)
	}
}
