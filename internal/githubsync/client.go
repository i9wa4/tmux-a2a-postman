package githubsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Response is one HTTP answer. Header names are lower case.
type Response struct {
	Status int
	Header map[string]string
	Body   []byte
}

// Client is the only place GitHub is reached. A transport failure that yields
// no HTTP status returns an error; any HTTP status, including 304 and errors,
// returns a Response.
type Client interface {
	Get(ctx context.Context, endpoint, etag string) (Response, error)
	Post(ctx context.Context, endpoint string, body []byte) (Response, error)
}

var statusLine = regexp.MustCompile(`^HTTP/\S+\s+(\d{3})\b`)

// ParseResponse splits `gh api --include` output into status, headers and body.
func ParseResponse(output []byte) (Response, error) {
	text := strings.ReplaceAll(string(output), "\r\n", "\n")
	head, body, found := strings.Cut(text, "\n\n")
	if !found {
		head, body = text, ""
	}
	lines := strings.Split(head, "\n")
	m := statusLine.FindStringSubmatch(lines[0])
	if m == nil {
		return Response{}, errors.New("gh api did not return an HTTP status line")
	}
	status, _ := strconv.Atoi(m[1])
	header := map[string]string{}
	for _, line := range lines[1:] {
		if key, value, ok := strings.Cut(line, ":"); ok {
			header[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
		}
	}
	return Response{Status: status, Header: header, Body: []byte(body)}, nil
}

// GhClient runs the user's own `gh` with its existing login. PanePals never
// sees or stores a token, and the request body goes through stdin, not argv.
type GhClient struct{ Command string }

func (g GhClient) run(ctx context.Context, stdin []byte, args ...string) (Response, error) {
	command := g.Command
	if command == "" {
		command = "gh"
	}
	cmd := exec.CommandContext(ctx, command, append([]string{"api", "--include"}, args...)...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	if response, err := ParseResponse(stdout.Bytes()); err == nil {
		return response, nil
	}
	if runErr != nil && cmd.ProcessState == nil { // the command never started
		return Response{}, fmt.Errorf("cannot run gh: %w", runErr)
	}
	detail := strings.TrimSpace(stderr.String())
	if len(detail) > 300 {
		detail = detail[:300]
	}
	return Response{}, fmt.Errorf("gh api gave no HTTP response (%v): %s", runErr, detail)
}

func (g GhClient) Get(ctx context.Context, endpoint, etag string) (Response, error) {
	args := []string{"--method", "GET"}
	if etag != "" {
		args = append(args, "-H", "If-None-Match: "+etag)
	}
	return g.run(ctx, nil, append(args, endpoint)...)
}

func (g GhClient) Post(ctx context.Context, endpoint string, body []byte) (Response, error) {
	payload, err := json.Marshal(map[string]string{"body": string(body)})
	if err != nil {
		return Response{}, err
	}
	return g.run(ctx, payload, "--method", "POST", "--input", "-", "-H", "Content-Type: application/json", endpoint)
}
