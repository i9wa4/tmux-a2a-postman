// Package githubsync runs one bounded pass between a GitHub Issue's comments
// and the external filesystem channel. It never keeps a process running, holds
// no token and calls GitHub only through the Client seam.
package githubsync

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
)

var issuePath = regexp.MustCompile(`^/([A-Za-z0-9][A-Za-z0-9_.-]*)/([A-Za-z0-9][A-Za-z0-9_.-]*)/issues/([1-9][0-9]*)/?$`)

// Issue is a validated github.com Issue identity.
type Issue struct {
	Owner, Repo string
	Number      int
}

// ParseIssueURL accepts only https://github.com/OWNER/REPO/issues/NUMBER.
func ParseIssueURL(value string) (Issue, error) {
	bad := errors.New("ISSUE_URL must be https://github.com/OWNER/REPO/issues/NUMBER")
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return Issue{}, bad
	}
	m := issuePath.FindStringSubmatch(u.Path)
	if m == nil {
		return Issue{}, bad
	}
	number, err := strconv.Atoi(m[3])
	if err != nil {
		return Issue{}, bad
	}
	return Issue{Owner: m[1], Repo: m[2], Number: number}, nil
}

// URL is the Issue's own address, used when a reply answers no comment.
func (i Issue) URL() string {
	return fmt.Sprintf("https://github.com/%s/%s/issues/%d", i.Owner, i.Repo, i.Number)
}

// CommentURL addresses one comment of this Issue.
func (i Issue) CommentURL(id int64) string {
	return fmt.Sprintf("%s#issuecomment-%d", i.URL(), id)
}

func (i Issue) commentsEndpoint() string {
	return fmt.Sprintf("repos/%s/%s/issues/%d/comments", i.Owner, i.Repo, i.Number)
}
