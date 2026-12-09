package config

import (
	"context"
	"path/filepath"
	"testing"
)

func TestParseHeartbeatDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, source, every, body string
		fail                      bool
	}{
		{"absent", "---\nname: team\n---\n", "", "", false},
		{"other daemon default", "---\ndaemon:\n  defaults:\n    github-sync:\n      every: 5s\n---\n", "", "", false},
		{"valid", "---\ndaemon:\n  defaults:\n    heartbeat:\n      every: 30m\n      body: |\n        first\n        second\n---\n", "30m", "first\nsecond\n", false},
		{"minimum", "---\ndaemon:\n  defaults:\n    heartbeat:\n      every: 1s\n      body: hello\n---\n", "1s", "hello", false},
		{"bad interval", "---\ndaemon:\n  defaults:\n    heartbeat:\n      every: 0s\n      body: hello\n---\n", "", "", true},
		{"subsecond interval", "---\ndaemon:\n  defaults:\n    heartbeat:\n      every: 1ms\n      body: hello\n---\n", "", "", true},
		{"missing body", "---\ndaemon:\n  defaults:\n    heartbeat:\n      every: 1m\n---\n", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			every, body, err := parseHeartbeatDefaults(tc.source)
			if (err != nil) != tc.fail || (!tc.fail && (every != tc.every || body != tc.body)) {
				t.Fatalf("every=%q body=%q err=%v", every, body, err)
			}
		})
	}
}

func TestParseGithubSyncDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, source, every string
		fail                bool
	}{
		{"absent", "---\nname: team\n---\n", "", false},
		{"no frontmatter", "plain\n", "", false},
		{"heartbeat only", "---\ndaemon:\n  defaults:\n    heartbeat:\n      every: 30m\n      body: hi\n---\n", "", false},
		{"valid", "---\ndaemon:\n  defaults:\n    github-sync:\n      every: 5s\n---\n", "5s", false},
		{"minimum", "---\ndaemon:\n  defaults:\n    github-sync:\n      every: 1s\n---\n", "1s", false},
		{"below minimum", "---\ndaemon:\n  defaults:\n    github-sync:\n      every: 999ms\n---\n", "", true},
		{"zero", "---\ndaemon:\n  defaults:\n    github-sync:\n      every: 0s\n---\n", "", true},
		{"unparsable", "---\ndaemon:\n  defaults:\n    github-sync:\n      every: soon\n---\n", "", true},
		{"missing every", "---\ndaemon:\n  defaults:\n    github-sync: {}\n---\n", "", true},
		{"not a mapping", "---\ndaemon:\n  defaults:\n    github-sync: 5s\n---\n", "", true},
		{"every not a scalar", "---\ndaemon:\n  defaults:\n    github-sync:\n      every: [5s]\n---\n", "", true},
		{"both defaults", "---\ndaemon:\n  defaults:\n    github-sync:\n      every: 5s\n    heartbeat:\n      every: 30m\n      body: hi\n---\n", "5s", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			every, err := parseGithubSyncDefaults(tc.source)
			if (err != nil) != tc.fail || (!tc.fail && every != tc.every) {
				t.Fatalf("every=%q err=%v", every, err)
			}
		})
	}
}

func TestEmbeddedConfigDefaultsGithubSyncToFiveSeconds(t *testing.T) {
	topology, err := (Source{Path: filepath.Join(t.TempDir(), "absent.md"), Builtin: true}).Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if topology.GithubSyncEvery != "5s" || topology.HeartbeatEvery != "30m" {
		t.Fatalf("github-sync=%q heartbeat=%q", topology.GithubSyncEvery, topology.HeartbeatEvery)
	}
}
