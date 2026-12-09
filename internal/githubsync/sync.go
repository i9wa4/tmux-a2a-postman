package githubsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	pageSize         = 100
	maxPages         = 20
	maxFirstRunPages = 500
	transientBackoff = 60 * time.Second
	defaultRateWait  = 60 * time.Second
)

// Report is one retained channel report to publish. SourceFile is the channel
// file of the claimed request it answers (for GitHub input: "<comment-id>.md").
type Report struct {
	ID, Body, SourceFile string
	// Fresh marks a message the interface sent to the virtual recipient
	// without answering a comment. CreatedAt is when it was committed.
	Fresh     bool
	CreatedAt time.Time
}

// Channel is the external filesystem channel as this pass uses it.
type Channel interface {
	// Deliver publishes one request file; it reports false when the name was
	// already delivered, which is never an error.
	Deliver(ctx context.Context, name string, text []byte) (bool, error)
	// Intake runs the channel's own acceptance scan for newly delivered files.
	Intake(ctx context.Context) error
	Reports(ctx context.Context) ([]Report, error)
}

// Options configures one pass.
type Options struct {
	Issue     Issue
	StatePath string
	// BindingPath is the claim file of the external binding. When set, the
	// first Issue to run claims it and any other Issue is refused.
	BindingPath string
	Client      Client
	Channel     Channel
	Now         func() time.Time
	Stderr      io.Writer
}

// Result summarizes one pass. Skipped is the single visible line printed when a
// pass did nothing because GitHub asked it to wait.
type Result struct {
	Delivered, Posted int
	Skipped           string
}

type comment struct {
	ID        int64  `json:"id"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

var sourceFile = regexp.MustCompile(`^([1-9][0-9]*)\.md$`)

// Run performs one bounded pass: fetch new comments, deliver them, run channel
// intake, then publish outstanding reports. A rate limit or GitHub 5xx ends the
// pass with Skipped set and no error; anything else unexpected is an error.
func Run(ctx context.Context, o Options) (Result, error) {
	var result Result
	if o.Now == nil {
		o.Now = time.Now
	}
	started := o.Now().UTC()
	var claimedAt time.Time
	if o.BindingPath != "" {
		if err := claimBinding(o.BindingPath, o.Issue, started); err != nil {
			return result, err
		}
		var err error
		if _, claimedAt, err = ReadClaim(o.BindingPath); err != nil {
			return result, err
		}
	}
	unlock, err := lockState(o.StatePath)
	if err != nil {
		return result, err
	}
	defer unlock()
	st, err := loadState(o.StatePath)
	if err != nil {
		return result, err
	}
	if st.FirstRunAt == "" {
		st.FirstRunAt = started.Format(time.RFC3339Nano)
		if err := saveState(o.StatePath, st); err != nil {
			return result, err
		}
	}
	if until, err := time.Parse(time.RFC3339, st.NotBefore); err == nil && o.Now().Before(until) {
		result.Skipped = fmt.Sprintf("github-sync: skipped until %s (waiting as GitHub asked)", until.Format(time.RFC3339))
		say(o, result.Skipped)
		return result, nil
	}
	save := func() error { return saveState(o.StatePath, st) }
	wait := func(reason string, d time.Duration) (Result, error) {
		until := o.Now().Add(d).UTC()
		st.NotBefore = until.Format(time.RFC3339)
		result.Skipped = fmt.Sprintf("github-sync: skipped until %s (%s)", until.Format(time.RFC3339), reason)
		say(o, result.Skipped)
		return result, save()
	}

	fetched, resp, err := fetchComments(ctx, o, &st)
	if err != nil {
		return result, err
	}
	if resp != nil {
		switch {
		case isRateLimit(*resp):
			return wait(fmt.Sprintf("HTTP %d rate limit", resp.Status), rateDelay(*resp, o.Now()))
		case resp.Status >= 500:
			return wait(fmt.Sprintf("HTTP %d from GitHub", resp.Status), transientBackoff)
		default:
			return result, fmt.Errorf("GitHub returned HTTP %d for the Issue's comments (check the login and the Issue URL)", resp.Status)
		}
	}
	if err := reconcilePending(&st, fetched.comments); err != nil {
		return result, err
	}
	if !st.Initialized {
		// First run: the newest comment is "seen"; nothing is delivered.
		if n := len(fetched.comments); n > 0 {
			last := fetched.comments[n-1]
			st.LastSeenID, st.LastSeenCreatedAt = last.ID, last.CreatedAt
		}
		st.Initialized = true
		if err := save(); err != nil {
			return result, err
		}
	} else if err := ingest(ctx, o, &st, fetched.comments, &result, save); err != nil {
		return result, err
	}
	if fetched.complete && !fetched.notModified {
		st.ETag, st.ETagURL, st.ETagFull = fetched.etag, fetched.etagURL, fetched.full
	}
	if err := save(); err != nil {
		return result, err
	}
	if result.Delivered > 0 {
		if err := o.Channel.Intake(ctx); err != nil {
			return result, err
		}
	}
	return post(ctx, o, &st, claimedAt, result, save, wait)
}

func say(o Options, line string) {
	if o.Stderr != nil {
		_, _ = fmt.Fprintln(o.Stderr, line)
	}
}

type fetchResult struct {
	comments    []comment
	notModified bool
	complete    bool
	etag        string
	etagURL     string
	full        bool
}

func commentsURL(o Options, st State, page int) string {
	query := url.Values{"per_page": {strconv.Itoa(pageSize)}, "page": {strconv.Itoa(page)}}
	if st.Initialized && st.LastSeenCreatedAt != "" {
		query.Set("since", st.LastSeenCreatedAt)
	}
	return o.Issue.commentsEndpoint() + "?" + query.Encode()
}

// fetchComments reads the comments updated since the last seen comment was
// created. The stored ETag is sent only with the exact URL it came from, and
// never when the answer could hide a next page or a pending reply needs
// matching. A non-nil Response means GitHub refused or failed the request.
func fetchComments(ctx context.Context, o Options, st *State) (fetchResult, *Response, error) {
	var out fetchResult
	first := commentsURL(o, *st, 1)
	etag := ""
	if st.Initialized && st.ETagURL == first && !st.ETagFull && len(st.Pending) == 0 {
		etag = st.ETag
	}
	limit := maxPages
	if !st.Initialized {
		limit = maxFirstRunPages
	}
	for page := 1; page <= limit; page++ {
		endpoint, tag := commentsURL(o, *st, page), ""
		if page == 1 {
			tag = etag
		}
		resp, err := o.Client.Get(ctx, endpoint, tag)
		if err != nil {
			return out, nil, err
		}
		if resp.Status == http.StatusNotModified && page == 1 && tag != "" {
			out.notModified, out.complete = true, true
			return out, nil, nil
		}
		if resp.Status != http.StatusOK {
			return out, &resp, nil
		}
		var items []comment
		if err := json.Unmarshal(resp.Body, &items); err != nil {
			return out, nil, errors.New("GitHub returned comments that are not valid JSON")
		}
		if page == 1 {
			out.etag, out.etagURL, out.full = resp.Header["etag"], first, len(items) == pageSize
		}
		out.comments = append(out.comments, items...)
		if len(items) < pageSize {
			out.complete = true
			break
		}
	}
	if !out.complete && !st.Initialized {
		return out, nil, fmt.Errorf("the Issue has more than %d comments; the first run cannot find the newest one", maxFirstRunPages*pageSize)
	}
	sort.Slice(out.comments, func(i, j int) bool { return out.comments[i].ID < out.comments[j].ID })
	return out, nil, nil
}

func normalized(text string) string {
	return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(normalized(text)))
	return hex.EncodeToString(sum[:])
}

// reconcilePending matches a leftover pending reply against the comments just
// fetched: a comment with the same text means the earlier POST succeeded.
func reconcilePending(st *State, comments []comment) error {
	for id, want := range st.Pending {
		for _, c := range comments {
			if digest(c.Body) == want && !postedID(st, c.ID) {
				st.Posted[id] = c.ID
				delete(st.Pending, id)
				break
			}
		}
	}
	return nil
}

func postedID(st *State, comment int64) bool {
	for _, id := range st.Posted {
		if id == comment {
			return true
		}
	}
	return false
}

func ingest(ctx context.Context, o Options, st *State, comments []comment, result *Result, save func() error) error {
	for _, c := range comments {
		if c.ID <= st.LastSeenID {
			continue
		}
		if !postedID(st, c.ID) && strings.TrimSpace(c.Body) != "" {
			text := []byte(c.Body)
			if len(text) > 32*1024 || !utf8.Valid(text) || strings.ContainsRune(c.Body, 0) {
				return fmt.Errorf("comment %d cannot be delivered (over 32768 bytes, not UTF-8 or contains NUL); edit or delete it on the Issue", c.ID)
			}
			wrote, err := o.Channel.Deliver(ctx, fmt.Sprintf("%d.md", c.ID), text)
			if err != nil {
				return err
			}
			// Replies are posted only for comments this Issue delivered.
			st.Delivered[strconv.FormatInt(c.ID, 10)] = true
			if wrote {
				result.Delivered++
			}
		}
		st.LastSeenID, st.LastSeenCreatedAt = c.ID, c.CreatedAt
		if err := save(); err != nil {
			return err
		}
	}
	return nil
}

func isRateLimit(r Response) bool {
	if r.Status == http.StatusTooManyRequests {
		return true
	}
	return r.Status == http.StatusForbidden && (r.Header["retry-after"] != "" || r.Header["x-ratelimit-remaining"] == "0")
}

// rateDelay honors Retry-After (seconds or an HTTP date), then the primary
// limit's reset time; otherwise it waits a default minute.
func rateDelay(r Response, now time.Time) time.Duration {
	if value := r.Header["retry-after"]; value != "" {
		if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
			return time.Duration(seconds) * time.Second
		}
		if at, err := http.ParseTime(value); err == nil {
			if d := at.Sub(now); d > 0 {
				return d
			}
			return time.Second
		}
	}
	if reset, err := strconv.ParseInt(r.Header["x-ratelimit-reset"], 10, 64); err == nil {
		if d := time.Unix(reset, 0).Sub(now); d > 0 {
			return d
		}
		return time.Second
	}
	return defaultRateWait
}

// replyTarget returns the comment a report answers, but only when this Issue
// delivered that comment. Reports without a source, or answering a comment of
// another Issue or one seen before the first run, are never posted here.
func replyTarget(o Options, st *State, claimedAt time.Time, report Report) (string, bool) {
	if report.Fresh {
		// A sourceless message goes to the claimed Issue only, and only when
		// it was sent after both this Issue's first run and the current claim
		// was made, so switching the claim, even back to an earlier Issue,
		// never repeats an older message into an Issue.
		first, err := time.Parse(time.RFC3339Nano, st.FirstRunAt)
		if o.BindingPath == "" || err != nil || report.CreatedAt.Before(first) || report.CreatedAt.Before(claimedAt) {
			return "", false
		}
		return o.Issue.URL(), true
	}
	m := sourceFile.FindStringSubmatch(report.SourceFile)
	if m == nil || !st.Delivered[m[1]] {
		return "", false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return "", false
	}
	return o.Issue.CommentURL(id), true
}

func replyText(target string, report Report) string {
	return "to " + target + "\n\n" + strings.TrimSpace(report.Body)
}

// post publishes each report once. The pending record is written before the
// POST; a refusal clears it ("not sent"); an uncertain outcome keeps it so the
// next pass can match it against the fetched comments instead of resending.
func post(ctx context.Context, o Options, st *State, claimedAt time.Time, result Result, save func() error, wait func(string, time.Duration) (Result, error)) (Result, error) {
	reports, err := o.Channel.Reports(ctx)
	if err != nil {
		return result, err
	}
	for _, report := range reports {
		if _, done := st.Posted[report.ID]; done || strings.TrimSpace(report.Body) == "" {
			continue
		}
		target, ours := replyTarget(o, st, claimedAt, report)
		if !ours {
			if !st.Unposted[report.ID] {
				st.Unposted[report.ID] = true
				say(o, fmt.Sprintf("github-sync: report %s not posted: it does not answer a comment this Issue delivered", report.ID))
				if err := save(); err != nil {
					return result, err
				}
			}
			continue
		}
		text := replyText(target, report)
		st.Pending[report.ID] = digest(text)
		if err := save(); err != nil {
			return result, err
		}
		resp, err := o.Client.Post(ctx, o.Issue.commentsEndpoint(), []byte(text))
		if err != nil {
			return result, fmt.Errorf("posting reply %s: outcome unknown, it will be matched against the Issue's comments next pass: %w", report.ID, err)
		}
		switch {
		case resp.Status == http.StatusCreated:
			var created comment
			if err := json.Unmarshal(resp.Body, &created); err != nil || created.ID == 0 {
				return result, fmt.Errorf("posting reply %s: GitHub accepted it but the answer was unreadable; it will be matched next pass", report.ID)
			}
			st.Posted[report.ID] = created.ID
			delete(st.Pending, report.ID)
			result.Posted++
			if err := save(); err != nil {
				return result, err
			}
		case isRateLimit(resp):
			delete(st.Pending, report.ID)
			skipped, err := wait(fmt.Sprintf("HTTP %d rate limit; reply %s not sent", resp.Status, report.ID), rateDelay(resp, o.Now()))
			result.Skipped = skipped.Skipped
			return result, err
		case resp.Status >= 500:
			// Outcome unknown: keep the pending record, wait, and let the next
			// pass match it against the Issue's comments.
			skipped, err := wait(fmt.Sprintf("HTTP %d from GitHub; reply %s outcome unknown, matched next pass", resp.Status, report.ID), transientBackoff)
			result.Skipped = skipped.Skipped
			return result, err
		case resp.Status >= 400 && resp.Status < 500:
			delete(st.Pending, report.ID)
			if err := save(); err != nil {
				return result, err
			}
			return result, fmt.Errorf("GitHub refused reply %s with HTTP %d; it was not posted", report.ID, resp.Status)
		default:
			return result, fmt.Errorf("posting reply %s: HTTP %d, outcome unknown; it will be matched next pass", report.ID, resp.Status)
		}
	}
	return result, save()
}
