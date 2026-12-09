package githubsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeChannel struct {
	delivered map[string]string
	order     []string
	reports   []Report
	intakes   int
	deliverFn func(name string) error
}

func (f *fakeChannel) Deliver(_ context.Context, name string, text []byte) (bool, error) {
	if f.deliverFn != nil {
		if err := f.deliverFn(name); err != nil {
			return false, err
		}
	}
	if _, ok := f.delivered[name]; ok {
		return false, nil
	}
	if f.delivered == nil {
		f.delivered = map[string]string{}
	}
	f.delivered[name] = string(text)
	f.order = append(f.order, name)
	return true, nil
}
func (f *fakeChannel) Intake(context.Context) error              { f.intakes++; return nil }
func (f *fakeChannel) Reports(context.Context) ([]Report, error) { return f.reports, nil }

type getCall struct{ endpoint, etag string }

type fakeClient struct {
	comments []comment // served by GET, filtered like the API (id order, paged)
	etag     string
	gets     []getCall
	posts    []string
	getFn    func(endpoint, etag string) (Response, bool)
	postFn   func(body string) (Response, error)
	nextID   int64
}

func (f *fakeClient) Get(_ context.Context, endpoint, etag string) (Response, error) {
	f.gets = append(f.gets, getCall{endpoint, etag})
	if f.getFn != nil {
		if resp, ok := f.getFn(endpoint, etag); ok {
			return resp, nil
		}
	}
	if etag != "" && etag == f.etag {
		return Response{Status: 304, Header: map[string]string{}}, nil
	}
	body, _ := json.Marshal(f.page(endpoint))
	return Response{Status: 200, Header: map[string]string{"etag": f.etag}, Body: body}, nil
}

func (f *fakeClient) page(endpoint string) []comment {
	q := endpoint[strings.Index(endpoint, "?")+1:]
	since, page := "", 1
	for _, kv := range strings.Split(q, "&") {
		switch {
		case strings.HasPrefix(kv, "since="):
			since = strings.ReplaceAll(strings.TrimPrefix(kv, "since="), "%3A", ":")
		case strings.HasPrefix(kv, "page="):
			if _, err := fmt.Sscanf(strings.TrimPrefix(kv, "page="), "%d", &page); err != nil {
				panic(err)
			}
		}
	}
	var all []comment
	for _, c := range f.comments {
		if since == "" || c.CreatedAt >= since {
			all = append(all, c)
		}
	}
	lo, hi := (page-1)*pageSize, page*pageSize
	if lo > len(all) {
		lo = len(all)
	}
	if hi > len(all) {
		hi = len(all)
	}
	return all[lo:hi]
}

func (f *fakeClient) Post(_ context.Context, _ string, body []byte) (Response, error) {
	f.posts = append(f.posts, string(body))
	if f.postFn != nil {
		return f.postFn(string(body))
	}
	f.nextID++
	id := 9000 + f.nextID
	f.comments = append(f.comments, comment{ID: id, Body: string(body), CreatedAt: fmt.Sprintf("2026-12-09T01:00:%02dZ", f.nextID)})
	out, _ := json.Marshal(comment{ID: id})
	return Response{Status: 201, Body: out}, nil
}

// seedAndDeliver runs the first run (seed comment seen, nothing delivered) and
// then a second pass that delivers comment 11, so replies to 11.md may be posted.
func seedAndDeliver(t *testing.T, o Options, client *fakeClient) {
	t.Helper()
	client.comments = []comment{{ID: 1, Body: "seed", CreatedAt: ts(0)}}
	mustRun(t, o)
	client.comments = append(client.comments, comment{ID: 11, Body: "hello", CreatedAt: ts(1)})
	client.etag = `"seed2"`
	mustRun(t, o)
}

func ts(n int) string { return fmt.Sprintf("2026-12-09T00:00:%02dZ", n) }

func newPass(t *testing.T) (Options, *fakeClient, *fakeChannel, *strings.Builder) {
	t.Helper()
	issue, err := ParseIssueURL("https://github.com/o/r/issues/7")
	if err != nil {
		t.Fatal(err)
	}
	client, channel, stderr := &fakeClient{etag: `"e1"`}, &fakeChannel{}, &strings.Builder{}
	now := time.Date(2026, 12, 9, 2, 0, 0, 0, time.UTC)
	return Options{
		Issue: issue, StatePath: filepath.Join(t.TempDir(), "state", "7.json"), Client: client, Channel: channel,
		Now: func() time.Time { return now }, Stderr: stderr,
	}, client, channel, stderr
}

func mustRun(t *testing.T, o Options) Result {
	t.Helper()
	result, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return result
}

func TestParseIssueURL(t *testing.T) {
	for _, tc := range []struct {
		in string
		ok bool
	}{
		{"https://github.com/o/r/issues/7", true},
		{"https://github.com/o/r/issues/7/", true},
		{"https://github.com/o/r/issues/0", false},
		{"https://github.com/o/r/pull/7", false},
		{"http://github.com/o/r/issues/7", false},
		{"https://example.com/o/r/issues/7", false},
		{"https://github.com/o/r/issues/7#issuecomment-1", false},
		{"https://github.com/o/r/issues/7?x=1", false},
		{"https://user@github.com/o/r/issues/7", false},
		{"https://github.com/o/r/issues/x", false},
		{"", false},
	} {
		if _, err := ParseIssueURL(tc.in); (err == nil) != tc.ok {
			t.Errorf("%q: err=%v want ok=%t", tc.in, err, tc.ok)
		}
	}
}

func TestFirstRunMarksNewestSeenAndDeliversNothing(t *testing.T) {
	o, client, channel, _ := newPass(t)
	client.comments = []comment{{ID: 11, Body: "old one", CreatedAt: ts(1)}, {ID: 12, Body: "old two", CreatedAt: ts(2)}}
	if r := mustRun(t, o); r.Delivered != 0 || len(channel.delivered) != 0 {
		t.Fatalf("first run delivered %+v %v", r, channel.delivered)
	}
	st, _ := loadState(o.StatePath)
	if !st.Initialized || st.LastSeenID != 12 || st.LastSeenCreatedAt != ts(2) {
		t.Fatalf("state %+v", st)
	}
	client.comments = append(client.comments, comment{ID: 13, Body: "new", CreatedAt: ts(3)})
	client.etag = `"e2"`
	if r := mustRun(t, o); r.Delivered != 1 || channel.delivered["13.md"] != "new" || channel.intakes != 1 {
		t.Fatalf("second run %+v %v intakes=%d", r, channel.delivered, channel.intakes)
	}
}

func TestSinceFilterIDFilterAndEditedOlderCommentsAreNotRedelivered(t *testing.T) {
	o, client, channel, _ := newPass(t)
	client.comments = []comment{{ID: 11, Body: "a", CreatedAt: ts(1)}}
	mustRun(t, o)
	// An older comment edited later comes back from the API but is below last_seen.
	client.comments = []comment{{ID: 11, Body: "a edited", CreatedAt: ts(1)}, {ID: 12, Body: "b", CreatedAt: ts(2)}}
	client.etag = `"e2"`
	mustRun(t, o)
	if _, ok := channel.delivered["11.md"]; ok || channel.delivered["12.md"] != "b" || len(channel.delivered) != 1 {
		t.Fatalf("delivered %v", channel.delivered)
	}
	last := client.gets[len(client.gets)-1].endpoint
	if !strings.Contains(last, "since=2026-12-09T00%3A00%3A01Z") || !strings.Contains(last, "per_page=100") {
		t.Fatalf("endpoint %q", last)
	}
}

func TestRepeatedPassDeliversNothingTwiceAndAlreadyDeliveredNamesAreNotErrors(t *testing.T) {
	o, client, channel, _ := newPass(t)
	client.comments = []comment{{ID: 11, Body: "a", CreatedAt: ts(1)}}
	mustRun(t, o)
	client.comments = append(client.comments, comment{ID: 12, Body: "b", CreatedAt: ts(2)})
	client.etag = `"e2"`
	mustRun(t, o)
	mustRun(t, o)
	mustRun(t, o)
	if len(channel.order) != 1 || channel.order[0] != "12.md" || channel.intakes != 1 {
		t.Fatalf("order=%v intakes=%d", channel.order, channel.intakes)
	}
}

func TestETagIsSentOnlyForTheExactURLAndAnswers304(t *testing.T) {
	o, client, _, _ := newPass(t)
	client.comments = []comment{{ID: 11, Body: "a", CreatedAt: ts(1)}}
	mustRun(t, o) // first run: no since, then stores the etag for that URL
	client.gets = nil
	mustRun(t, o) // URL now carries since: different from the stored one, so no If-None-Match
	if len(client.gets) != 1 || client.gets[0].etag != "" {
		t.Fatalf("gets %+v", client.gets)
	}
	client.gets = nil
	mustRun(t, o) // same URL again: conditional, 304
	if len(client.gets) != 1 || client.gets[0].etag != `"e1"` {
		t.Fatalf("gets %+v", client.gets)
	}
	st, _ := loadState(o.StatePath)
	if st.ETagURL != client.gets[0].endpoint || st.ETag != `"e1"` {
		t.Fatalf("state %+v", st)
	}
}

func TestFullPageIsNotTrustedOn304AndPagesAreFollowed(t *testing.T) {
	o, client, channel, _ := newPass(t)
	client.comments = []comment{{ID: 1, Body: "seed", CreatedAt: ts(1)}}
	mustRun(t, o)
	// 150 updated comments since the seed: page 1 is full, page 2 has the rest.
	client.comments = nil
	for i := 0; i < 150; i++ {
		client.comments = append(client.comments, comment{ID: int64(100 + i), Body: fmt.Sprintf("c%d", i), CreatedAt: fmt.Sprintf("2026-12-09T00:%02d:%02dZ", 1+i/60, i%60)})
	}
	client.comments = append([]comment{{ID: 1, Body: "seed", CreatedAt: ts(1)}}, client.comments...)
	client.etag = `"e2"`
	client.gets = nil
	if r := mustRun(t, o); r.Delivered != 150 || len(client.gets) != 2 {
		t.Fatalf("delivered=%d gets=%d", r.Delivered, len(client.gets))
	}
	st, _ := loadState(o.StatePath)
	if st.LastSeenID != 249 || len(channel.delivered) != 150 {
		t.Fatalf("state %+v", st)
	}
	// With a stored full-page ETag, a 304 on page 1 must not end the fetch.
	st.ETag, st.ETagURL, st.ETagFull = `"e9"`, commentsURL(o, st, 1), true
	if err := saveState(o.StatePath, st); err != nil {
		t.Fatal(err)
	}
	client.etag, client.gets = `"e9"`, nil
	mustRun(t, o)
	if len(client.gets) == 0 || client.gets[0].etag != "" {
		t.Fatalf("a full-page etag was sent: %+v", client.gets)
	}
}

func TestReplyIsPostedWithHeaderAndRecordedAndNotEchoed(t *testing.T) {
	o, client, channel, stderr := newPass(t)
	seedAndDeliver(t, o, client)
	channel.reports = []Report{{ID: "m-1", Body: "Done.\n", SourceFile: "11.md"}, {ID: "m-2", Body: "No source", SourceFile: ""}, {ID: "m-3", Body: "decision", SourceFile: "answer--m-1--x--approve.md"}}
	r := mustRun(t, o)
	if r.Posted != 1 || len(client.posts) != 1 {
		t.Fatalf("posted %+v %v", r, client.posts)
	}
	if want := "to https://github.com/o/r/issues/7#issuecomment-11\n\nDone."; client.posts[0] != want {
		t.Errorf("post %q want %q", client.posts[0], want)
	}
	if got := stderr.String(); strings.Count(got, "\n") != 2 || !strings.Contains(got, "report m-2 not posted") || !strings.Contains(got, "report m-3 not posted") {
		t.Fatalf("listing %q", got)
	}
	st, _ := loadState(o.StatePath)
	if len(st.Pending) != 0 || st.Posted["m-1"] != 9001 || !st.Unposted["m-2"] || !st.Unposted["m-3"] {
		t.Fatalf("state %+v", st)
	}
	// Our own comments come back from GitHub; they are never delivered as
	// requests, and the skipped reports are not listed again.
	stderr.Reset()
	client.etag = `"e3"`
	mustRun(t, o)
	if len(channel.delivered) != 1 || len(client.posts) != 1 || stderr.Len() != 0 {
		t.Fatalf("echo: delivered=%v posts=%d stderr=%q", channel.delivered, len(client.posts), stderr.String())
	}
}

func TestOnlyReportsAnsweringThisIssuesDeliveredCommentsArePosted(t *testing.T) {
	o, client, channel, _ := newPass(t)
	client.comments = []comment{{ID: 1, Body: "seed", CreatedAt: ts(0)}, {ID: 2, Body: "old, before the first run", CreatedAt: ts(1)}}
	// Reports that exist before the first run, for any source.
	channel.reports = []Report{{ID: "m-old", Body: "old answer", SourceFile: "2.md"}, {ID: "m-foreign", Body: "private answer", SourceFile: "999.md"}, {ID: "m-none", Body: "sourceless", SourceFile: ""}}
	mustRun(t, o)
	if len(client.posts) != 0 {
		t.Fatalf("first run posted %v", client.posts)
	}
	client.comments = append(client.comments, comment{ID: 11, Body: "new", CreatedAt: ts(2)})
	client.etag = `"e2"`
	mustRun(t, o)
	mustRun(t, o)
	if len(client.posts) != 0 {
		t.Fatalf("foreign, sourceless or pre-first-run reports were posted: %v", client.posts)
	}
	channel.reports = append(channel.reports, Report{ID: "m-new", Body: "answer", SourceFile: "11.md"})
	mustRun(t, o)
	if len(client.posts) != 1 || !strings.HasPrefix(client.posts[0], "to https://github.com/o/r/issues/7#issuecomment-11\n\nanswer") {
		t.Fatalf("posts %v", client.posts)
	}
}

func TestTwoIssuesOnOneChannelNeverShareReplies(t *testing.T) {
	a, clientA, channel, _ := newPass(t)
	issueB, err := ParseIssueURL("https://github.com/o/public/issues/9")
	if err != nil {
		t.Fatal(err)
	}
	clientB := &fakeClient{etag: `"b1"`}
	b := Options{Issue: issueB, StatePath: filepath.Join(t.TempDir(), "9.json"), Client: clientB, Channel: channel, Now: a.Now, Stderr: &strings.Builder{}}
	seedAndDeliver(t, a, clientA)
	clientB.comments = []comment{{ID: 50, Body: "seed", CreatedAt: ts(0)}}
	mustRun(t, b)
	channel.reports = []Report{{ID: "m-1", Body: "answer to a private comment", SourceFile: "11.md"}}
	mustRun(t, b)
	mustRun(t, a)
	if len(clientB.posts) != 0 || len(clientA.posts) != 1 {
		t.Fatalf("A posted %v, B posted %v", clientA.posts, clientB.posts)
	}
}

func TestUncertainPostIsMatchedNotRepostedAndNotEchoed(t *testing.T) {
	o, client, channel, _ := newPass(t)
	seedAndDeliver(t, o, client)
	channel.reports = []Report{{ID: "m-1", Body: "Done.", SourceFile: "11.md"}}
	client.postFn = func(body string) (Response, error) {
		// GitHub created the comment, but the answer never arrived.
		client.comments = append(client.comments, comment{ID: 500, Body: body + "\r\n", CreatedAt: ts(5)})
		return Response{}, errors.New("connection reset")
	}
	if _, err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "outcome unknown") {
		t.Fatalf("err=%v", err)
	}
	st, _ := loadState(o.StatePath)
	if st.Pending["m-1"] == "" || len(st.Posted) != 0 {
		t.Fatalf("state %+v", st)
	}
	client.postFn = nil
	client.etag = `"e4"`
	r := mustRun(t, o)
	if r.Posted != 0 || len(client.posts) != 1 || len(channel.delivered) != 1 {
		t.Fatalf("result=%+v posts=%d delivered=%v", r, len(client.posts), channel.delivered)
	}
	st, _ = loadState(o.StatePath)
	if st.Posted["m-1"] != 500 || len(st.Pending) != 0 {
		t.Fatalf("state %+v", st)
	}
}

func TestLeftoverPendingWithoutMatchingCommentIsPostedAgain(t *testing.T) {
	o, client, channel, _ := newPass(t)
	seedAndDeliver(t, o, client)
	channel.reports = []Report{{ID: "m-1", Body: "Done.", SourceFile: "11.md"}}
	client.postFn = func(string) (Response, error) { return Response{}, errors.New("timeout") }
	_, _ = Run(context.Background(), o)
	client.postFn = nil
	if r := mustRun(t, o); r.Posted != 1 || len(client.posts) != 2 {
		t.Fatalf("result=%+v posts=%d", r, len(client.posts))
	}
}

func TestPostRateLimitMeansNotSentAndWaits(t *testing.T) {
	o, client, channel, stderr := newPass(t)
	seedAndDeliver(t, o, client)
	channel.reports = []Report{{ID: "m-1", Body: "Done.", SourceFile: "11.md"}}
	client.postFn = func(string) (Response, error) {
		return Response{Status: 429, Header: map[string]string{"retry-after": "120"}}, nil
	}
	r := mustRun(t, o)
	if r.Skipped == "" || !strings.Contains(stderr.String(), "reply m-1 not sent") {
		t.Fatalf("result=%+v stderr=%q", r, stderr.String())
	}
	st, _ := loadState(o.StatePath)
	if len(st.Pending) != 0 || len(st.Posted) != 0 || st.NotBefore != "2026-12-09T02:02:00Z" {
		t.Fatalf("state %+v", st)
	}
}

func TestPostRefusalIsAnErrorAndNotPending(t *testing.T) {
	o, client, channel, _ := newPass(t)
	seedAndDeliver(t, o, client)
	channel.reports = []Report{{ID: "m-1", Body: "Done.", SourceFile: "11.md"}}
	for _, status := range []int{401, 404, 422} {
		client.postFn = func(string) (Response, error) { return Response{Status: status}, nil }
		if _, err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "was not posted") {
			t.Fatalf("status %d err=%v", status, err)
		}
		if st, _ := loadState(o.StatePath); len(st.Pending) != 0 {
			t.Fatalf("status %d left pending %+v", status, st)
		}
	}
}

func TestPost5xxIsTransientKeepsPendingAndExitsZeroWithOneLine(t *testing.T) {
	for _, tc := range []struct {
		name        string
		created     bool
		wantPosts   int
		wantComment int64
	}{
		{"comment was created", true, 1, 500},
		{"comment was not created", false, 2, 9001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, client, channel, stderr := newPass(t)
			seedAndDeliver(t, o, client)
			channel.reports = []Report{{ID: "m-1", Body: "Done.", SourceFile: "11.md"}}
			client.postFn = func(body string) (Response, error) {
				if tc.created {
					client.comments = append(client.comments, comment{ID: 500, Body: body, CreatedAt: ts(5)})
				}
				return Response{Status: 503}, nil
			}
			r, err := Run(context.Background(), o)
			if err != nil || !strings.Contains(r.Skipped, "2026-12-09T02:01:00Z") || strings.Count(stderr.String(), "\n") != 1 || !strings.Contains(stderr.String(), "reply m-1 outcome unknown") {
				t.Fatalf("result=%+v err=%v stderr=%q", r, err, stderr.String())
			}
			st, _ := loadState(o.StatePath)
			if st.Pending["m-1"] == "" || st.NotBefore != "2026-12-09T02:01:00Z" || len(st.Posted) != 0 {
				t.Fatalf("state %+v", st)
			}
			// After the wait, the next pass reconciles or re-posts.
			client.postFn = nil
			client.etag = `"e9"`
			later := o
			later.Now = func() time.Time { return time.Date(2026, 12, 9, 2, 1, 1, 0, time.UTC) }
			mustRun(t, later)
			st, _ = loadState(o.StatePath)
			if len(client.posts) != tc.wantPosts || st.Posted["m-1"] != tc.wantComment || len(st.Pending) != 0 || len(channel.delivered) != 1 {
				t.Fatalf("posts=%d state=%+v delivered=%v", len(client.posts), st, channel.delivered)
			}
		})
	}
}

func TestGetRateLimitSetsNotBeforeAndLaterRunsSkipWithOneLine(t *testing.T) {
	o, client, _, stderr := newPass(t)
	client.getFn = func(string, string) (Response, bool) {
		return Response{Status: 403, Header: map[string]string{"x-ratelimit-remaining": "0", "x-ratelimit-reset": fmt.Sprint(time.Date(2026, 12, 9, 2, 10, 0, 0, time.UTC).Unix())}}, true
	}
	r := mustRun(t, o)
	if !strings.Contains(r.Skipped, "2026-12-09T02:10:00Z") || strings.Count(stderr.String(), "\n") != 1 {
		t.Fatalf("result=%+v stderr=%q", r, stderr.String())
	}
	client.gets = nil
	stderr.Reset()
	if r := mustRun(t, o); r.Skipped == "" || len(client.gets) != 0 || strings.Count(stderr.String(), "\n") != 1 {
		t.Fatalf("second run %+v gets=%d stderr=%q", r, len(client.gets), stderr.String())
	}
	later := o
	later.Now = func() time.Time { return time.Date(2026, 12, 9, 2, 10, 1, 0, time.UTC) }
	client.getFn = nil
	client.comments = []comment{{ID: 11, Body: "x", CreatedAt: ts(1)}}
	if r := mustRun(t, later); r.Skipped != "" || len(client.gets) == 0 {
		t.Fatalf("after the wait: %+v", r)
	}
}

func TestGet5xxWaitsAMinuteAndAuthErrorsAreErrors(t *testing.T) {
	o, client, _, _ := newPass(t)
	client.getFn = func(string, string) (Response, bool) { return Response{Status: 503}, true }
	if r := mustRun(t, o); !strings.Contains(r.Skipped, "2026-12-09T02:01:00Z") {
		t.Fatalf("%+v", r)
	}
	o.StatePath = filepath.Join(t.TempDir(), "s.json")
	for _, status := range []int{401, 403, 404} {
		client.getFn = func(string, string) (Response, bool) { return Response{Status: status}, true }
		if _, err := Run(context.Background(), o); err == nil {
			t.Fatalf("status %d was not an error", status)
		}
	}
}

func TestRateDelayForms(t *testing.T) {
	now := time.Date(2026, 12, 9, 2, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		header map[string]string
		want   time.Duration
	}{
		{"seconds", map[string]string{"retry-after": "30"}, 30 * time.Second},
		{"http date", map[string]string{"retry-after": now.Add(90 * time.Second).Format(http.TimeFormat)}, 90 * time.Second},
		{"past http date", map[string]string{"retry-after": now.Add(-time.Hour).Format(http.TimeFormat)}, time.Second},
		{"reset", map[string]string{"x-ratelimit-reset": fmt.Sprint(now.Add(5 * time.Minute).Unix())}, 5 * time.Minute},
		{"nothing", map[string]string{}, defaultRateWait},
	} {
		if got := rateDelay(Response{Header: tc.header}, now); got != tc.want {
			t.Errorf("%s: %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestOversizedOrNULCommentFailsVisiblyAndIsNotSkipped(t *testing.T) {
	o, client, channel, _ := newPass(t)
	client.comments = []comment{{ID: 11, Body: "seed", CreatedAt: ts(1)}}
	mustRun(t, o)
	client.comments = append(client.comments, comment{ID: 12, Body: strings.Repeat("x", 32*1024+1), CreatedAt: ts(2)})
	client.etag = `"e2"`
	if _, err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "comment 12") {
		t.Fatalf("err=%v", err)
	}
	st, _ := loadState(o.StatePath)
	if st.LastSeenID != 11 || len(channel.delivered) != 0 {
		t.Fatalf("state %+v delivered=%v", st, channel.delivered)
	}
	client.comments[1].Body = "fixed"
	client.etag = `"e3"`
	mustRun(t, o)
	if channel.delivered["12.md"] != "fixed" {
		t.Fatalf("delivered %v", channel.delivered)
	}
	client.comments = append(client.comments, comment{ID: 13, Body: "a\x00b", CreatedAt: ts(3)})
	client.etag = `"e4"`
	if _, err := Run(context.Background(), o); err == nil {
		t.Fatal("NUL comment accepted")
	}
}

func TestEmptyCommentsAreSkippedButAdvance(t *testing.T) {
	o, client, channel, _ := newPass(t)
	client.comments = []comment{{ID: 11, Body: "seed", CreatedAt: ts(1)}}
	mustRun(t, o)
	client.comments = append(client.comments, comment{ID: 12, Body: " \n", CreatedAt: ts(2)}, comment{ID: 13, Body: "real", CreatedAt: ts(3)})
	client.etag = `"e2"`
	mustRun(t, o)
	if len(channel.delivered) != 1 || channel.delivered["13.md"] != "real" {
		t.Fatalf("delivered %v", channel.delivered)
	}
}

func TestCrashAfterDeliveryBeforeStateKeepsDeliveryIdempotent(t *testing.T) {
	o, client, channel, _ := newPass(t)
	client.comments = []comment{{ID: 11, Body: "seed", CreatedAt: ts(1)}}
	mustRun(t, o)
	client.comments = append(client.comments, comment{ID: 12, Body: "new", CreatedAt: ts(2)})
	client.etag = `"e2"`
	channel.delivered = map[string]string{"12.md": "new"} // delivered by a pass that died before saving
	if r := mustRun(t, o); r.Delivered != 0 {
		t.Fatalf("redelivered: %+v", r)
	}
	if st, _ := loadState(o.StatePath); st.LastSeenID != 12 {
		t.Fatalf("state %+v", st)
	}
}

func TestStateFileIsPrivateAtomicAndUnreadableStateIsAnError(t *testing.T) {
	o, client, _, _ := newPass(t)
	client.comments = []comment{{ID: 11, Body: "seed", CreatedAt: ts(1)}}
	mustRun(t, o)
	dir := filepath.Dir(o.StatePath)
	for path, want := range map[string]os.FileMode{dir: 0o700, o.StatePath: 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Fatalf("%s: %v %v", path, info, err)
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".state-") {
			t.Fatalf("leftover temp file %s", e.Name())
		}
	}
	if err := os.WriteFile(o.StatePath, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Fatalf("err=%v", err)
	}
}

func TestSecondProcessCannotUseTheSameIssueState(t *testing.T) {
	o, _, _, _ := newPass(t)
	unlock, err := lockState(o.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "another github-sync") {
		t.Fatalf("err=%v", err)
	}
}

func TestFirstRunWithNoCommentsStartsEmptyAndDeliversLaterOnes(t *testing.T) {
	o, client, channel, _ := newPass(t)
	mustRun(t, o)
	client.comments = []comment{{ID: 5, Body: "first ever", CreatedAt: ts(1)}}
	client.etag = `"e2"`
	mustRun(t, o)
	if channel.delivered["5.md"] != "first ever" {
		t.Fatalf("delivered %v", channel.delivered)
	}
}

func TestFirstRunClaimsTheBindingAndTheSameIssueContinues(t *testing.T) {
	o, client, _, _ := newPass(t)
	o.BindingPath = filepath.Join(t.TempDir(), "github-sync", "bindings", "abc.json")
	mustRun(t, o)
	raw, err := os.ReadFile(o.BindingPath)
	if err != nil || !strings.Contains(string(raw), `"issue_url": "https://github.com/o/r/issues/7"`) {
		t.Fatalf("claim %q %v", raw, err)
	}
	for path, want := range map[string]os.FileMode{filepath.Dir(o.BindingPath): 0o700, o.BindingPath: 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Fatalf("%s: %v %v", path, info, err)
		}
	}
	// The same Issue, also written with a trailing slash, keeps running.
	client.gets = nil
	mustRun(t, o)
	same := o
	same.Issue, _ = ParseIssueURL("https://github.com/o/r/issues/7/")
	mustRun(t, same)
	if len(client.gets) == 0 {
		t.Fatal("the claimed Issue did not run")
	}
}

func TestADifferentIssueOnTheSameBindingIsRefusedBeforeAnyWork(t *testing.T) {
	o, client, channel, _ := newPass(t)
	o.BindingPath = filepath.Join(t.TempDir(), "bindings", "abc.json")
	mustRun(t, o)
	other := o
	other.Issue, _ = ParseIssueURL("https://github.com/o/public/issues/9")
	other.StatePath = filepath.Join(t.TempDir(), "state", "9.json")
	client.gets, client.posts = nil, nil
	channel.reports = []Report{{ID: "m-1", Body: "x", SourceFile: "11.md"}}
	_, err := Run(context.Background(), other)
	if err == nil || !strings.Contains(err.Error(), "https://github.com/o/r/issues/7") || !strings.Contains(err.Error(), "https://github.com/o/public/issues/9") || !strings.Contains(err.Error(), o.BindingPath) {
		t.Fatalf("err=%v", err)
	}
	if len(client.gets) != 0 || len(client.posts) != 0 || channel.intakes != 0 {
		t.Fatalf("work was done: gets=%d posts=%d", len(client.gets), len(client.posts))
	}
	if _, err := os.Stat(other.StatePath); !os.IsNotExist(err) {
		t.Fatalf("the refused Issue created state: %v", err)
	}
	// The claim is unchanged, and removing the file lets the other Issue claim it.
	raw, _ := os.ReadFile(o.BindingPath)
	if !strings.Contains(string(raw), "issues/7") {
		t.Fatalf("claim changed: %q", raw)
	}
	if err := os.Remove(o.BindingPath); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), other); err != nil {
		t.Fatalf("after removing the claim: %v", err)
	}
	if raw, _ := os.ReadFile(other.BindingPath); !strings.Contains(string(raw), "public/issues/9") {
		t.Fatalf("new claim %q", raw)
	}
}

func TestUnreadableBindingClaimIsAnErrorAndNotOverwritten(t *testing.T) {
	o, _, _, _ := newPass(t)
	o.BindingPath = filepath.Join(t.TempDir(), "bindings", "abc.json")
	if err := os.MkdirAll(filepath.Dir(o.BindingPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.BindingPath, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Fatalf("err=%v", err)
	}
	if raw, _ := os.ReadFile(o.BindingPath); string(raw) != "{not json" {
		t.Fatalf("claim overwritten: %q", raw)
	}
}

func TestPendingRepliesStayWithTheOldIssueWhenTheClaimMoves(t *testing.T) {
	o, client, channel, _ := newPass(t)
	o.BindingPath = filepath.Join(t.TempDir(), "bindings", "abc.json")
	seedAndDeliver(t, o, client)
	channel.reports = []Report{{ID: "m-1", Body: "Done.", SourceFile: "11.md"}}
	client.postFn = func(string) (Response, error) { return Response{Status: 502}, nil }
	mustRun(t, o)
	if err := os.Remove(o.BindingPath); err != nil {
		t.Fatal(err)
	}
	other := o
	other.Issue, _ = ParseIssueURL("https://github.com/o/public/issues/9")
	other.StatePath = filepath.Join(t.TempDir(), "state", "9.json")
	other.Client = &fakeClient{etag: `"x"`}
	mustRun(t, other)
	if st, _ := loadState(o.StatePath); st.Pending["m-1"] == "" {
		t.Fatalf("old Issue lost its pending reply: %+v", st)
	}
	if st, _ := loadState(other.StatePath); len(st.Pending) != 0 || len(st.Posted) != 0 {
		t.Fatalf("pending reply moved: %+v", st)
	}
}

func TestSourcelessMessageIsPostedToTheClaimedIssueOnly(t *testing.T) {
	o, client, channel, _ := newPass(t)
	o.BindingPath = filepath.Join(t.TempDir(), "bindings", "abc.json")
	seedAndDeliver(t, o, client)
	sent := o.Now().Add(30 * time.Second)
	channel.reports = []Report{{ID: "m-fresh", Body: "Hello from the interface\n", SourceFile: "remote.md", Fresh: true, CreatedAt: sent}}
	r := mustRun(t, o)
	if r.Posted != 1 || len(client.posts) != 1 || client.posts[0] != "to https://github.com/o/r/issues/7\n\nHello from the interface" {
		t.Fatalf("result=%+v posts=%q", r, client.posts)
	}
	mustRun(t, o)
	if len(client.posts) != 1 {
		t.Fatalf("posted twice: %q", client.posts)
	}
	// Another Issue on the same binding is refused before it can post anything.
	other := o
	other.Issue, _ = ParseIssueURL("https://github.com/o/public/issues/9")
	other.StatePath = filepath.Join(t.TempDir(), "state", "9.json")
	otherClient := &fakeClient{etag: `"x"`}
	other.Client = otherClient
	channel.reports = append(channel.reports, Report{ID: "m-fresh-2", Body: "second", Fresh: true, CreatedAt: sent})
	if _, err := Run(context.Background(), other); err == nil {
		t.Fatal("another Issue ran on the claimed binding")
	}
	if len(otherClient.posts) != 0 || len(otherClient.gets) != 0 {
		t.Fatalf("the other Issue did work: gets=%d posts=%d", len(otherClient.gets), len(otherClient.posts))
	}
}

func TestSourcelessMessageNeedsTheClaimAndDoesNotCrossAClaimSwitch(t *testing.T) {
	// Without a claim path nothing sourceless is posted.
	o, client, channel, stderr := newPass(t)
	seedAndDeliver(t, o, client)
	channel.reports = []Report{{ID: "m-fresh", Body: "unclaimed", Fresh: true, CreatedAt: o.Now().Add(time.Minute)}}
	mustRun(t, o)
	if len(client.posts) != 0 || !strings.Contains(stderr.String(), "report m-fresh not posted") {
		t.Fatalf("posts=%q stderr=%q", client.posts, stderr.String())
	}
	// A message sent before this Issue's first run is never posted to it, so
	// switching the claim does not repeat older messages into a new Issue.
	o2, client2, channel2, _ := newPass(t)
	o2.BindingPath = filepath.Join(t.TempDir(), "bindings", "abc.json")
	seedAndDeliver(t, o2, client2)
	channel2.reports = []Report{{ID: "m-old", Body: "to the first Issue", Fresh: true, CreatedAt: o2.Now().Add(30 * time.Second)}}
	mustRun(t, o2)
	if len(client2.posts) != 1 {
		t.Fatalf("first Issue posts %q", client2.posts)
	}
	if err := os.Remove(o2.BindingPath); err != nil {
		t.Fatal(err)
	}
	next := o2
	next.Issue, _ = ParseIssueURL("https://github.com/o/public/issues/9")
	next.StatePath = filepath.Join(t.TempDir(), "state", "9.json")
	nextClient := &fakeClient{etag: `"n"`}
	next.Client = nextClient
	later := o2.Now().Add(10 * time.Minute)
	next.Now = func() time.Time { return later }
	channel2.reports = append(channel2.reports, Report{ID: "m-new", Body: "to the second Issue", Fresh: true, CreatedAt: later.Add(time.Minute)})
	mustRun(t, next)
	mustRun(t, next)
	if len(nextClient.posts) != 1 || !strings.HasPrefix(nextClient.posts[0], "to https://github.com/o/public/issues/9\n\nto the second Issue") {
		t.Fatalf("second Issue posts %q", nextClient.posts)
	}
}

func TestSwitchingBackToAnIssueDoesNotPostTheOtherIssuesMessages(t *testing.T) {
	oA, clientA, channel, _ := newPass(t)
	oA.BindingPath = filepath.Join(t.TempDir(), "bindings", "abc.json")
	at := func(minutes int, seconds int) time.Time {
		return time.Date(2026, 12, 9, 2, minutes, seconds, 0, time.UTC)
	}
	oA.Now = func() time.Time { return at(0, 0) }
	seedAndDeliver(t, oA, clientA)
	// A is claimed first and gets its own message.
	channel.reports = []Report{{ID: "m-a1", Body: "for A, first period", Fresh: true, CreatedAt: at(0, 30)}}
	mustRun(t, oA)
	// The claim moves to B, which gets its message.
	if err := os.Remove(oA.BindingPath); err != nil {
		t.Fatal(err)
	}
	oB := oA
	oB.Issue, _ = ParseIssueURL("https://github.com/o/public/issues/9")
	oB.StatePath = filepath.Join(t.TempDir(), "state", "9.json")
	clientB := &fakeClient{etag: `"b"`}
	oB.Client = clientB
	oB.Now = func() time.Time { return at(10, 0) }
	channel.reports = append(channel.reports, Report{ID: "m-b1", Body: "for B, private", Fresh: true, CreatedAt: at(10, 30)})
	mustRun(t, oB)
	if len(clientB.posts) != 1 || !strings.Contains(clientB.posts[0], "for B, private") {
		t.Fatalf("B posts %q", clientB.posts)
	}
	// The claim moves back to A. A's old first run lies before B's message, but
	// the new claim does not: B's message is never posted to A, A's later one is.
	if err := os.Remove(oA.BindingPath); err != nil {
		t.Fatal(err)
	}
	back := oA
	back.Now = func() time.Time { return at(20, 0) }
	channel.reports = append(channel.reports, Report{ID: "m-a2", Body: "for A, after returning", Fresh: true, CreatedAt: at(20, 30)})
	clientA.etag = `"a2"`
	mustRun(t, back)
	if len(clientA.posts) != 2 || !strings.Contains(clientA.posts[0], "for A, first period") || !strings.Contains(clientA.posts[1], "for A, after returning") {
		t.Fatalf("A posts %q", clientA.posts)
	}
	for _, p := range clientA.posts {
		if strings.Contains(p, "private") {
			t.Fatalf("B's message reached A: %q", p)
		}
	}
	if len(clientB.posts) != 1 {
		t.Fatalf("B posts changed: %q", clientB.posts)
	}
}

func TestClaimWithoutClaimedAtUsesTheFileTimeAndTheNextRunRecordsIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bindings", "abc.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	old := `{"version": 1, "issue_url": "https://github.com/o/r/issues/7"}` + "\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 12, 9, 2, 5, 0, 0, time.UTC)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	url, at, err := ReadClaim(path)
	if err != nil || url != "https://github.com/o/r/issues/7" || !at.Equal(stamp) {
		t.Fatalf("url=%q at=%v err=%v", url, at, err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != old {
		t.Fatalf("ReadClaim wrote the file: %q", raw)
	}
	// A pass for that Issue uses the file time as the cutoff, then records it.
	o, client, channel, _ := newPass(t)
	o.BindingPath = path
	seedAndDeliver(t, o, client)
	channel.reports = []Report{
		{ID: "m-before", Body: "before the claim file time", Fresh: true, CreatedAt: stamp.Add(-time.Minute)},
		{ID: "m-after", Body: "after the claim file time", Fresh: true, CreatedAt: stamp.Add(time.Minute)},
	}
	mustRun(t, o)
	if len(client.posts) != 1 || !strings.Contains(client.posts[0], "after the claim file time") {
		t.Fatalf("posts %q", client.posts)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"claimed_at": "2026-12-09T02:05:00Z"`) || !strings.Contains(string(raw), `"version": 1`) || !strings.Contains(string(raw), "issues/7") {
		t.Fatalf("the same-Issue run did not record the file time: %q", raw)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
	// The cutoff stays at the file time although the file was just rewritten:
	// a later run still posts nothing older.
	channel.reports = append(channel.reports, Report{ID: "m-later", Body: "sent after the claim", Fresh: true, CreatedAt: stamp.Add(2 * time.Minute)})
	mustRun(t, o)
	if len(client.posts) != 2 || !strings.Contains(client.posts[1], "sent after the claim") {
		t.Fatalf("posts %q", client.posts)
	}
	if _, at, err := ReadClaim(path); err != nil || !at.Equal(stamp) {
		t.Fatalf("at=%v err=%v", at, err)
	}
}

func TestNewClaimFilesRecordWhenTheClaimWasMade(t *testing.T) {
	o, _, _, _ := newPass(t)
	o.BindingPath = filepath.Join(t.TempDir(), "bindings", "abc.json")
	mustRun(t, o)
	raw, _ := os.ReadFile(o.BindingPath)
	if !strings.Contains(string(raw), `"claimed_at": "2026-12-09T02:00:00Z"`) || !strings.Contains(string(raw), `"version": 1`) {
		t.Fatalf("claim %q", raw)
	}
	if _, at, err := ReadClaim(o.BindingPath); err != nil || !at.Equal(o.Now()) {
		t.Fatalf("at=%v err=%v", at, err)
	}
}
