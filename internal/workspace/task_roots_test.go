package workspace

import (
	"path/filepath"
	"testing"
)

func TestDefaultTaskRootsPreservesRecordPrecedence(t *testing.T) {
	home := t.TempDir()
	xdg := filepath.Join(home, "xdg")
	cases := []struct {
		name, xdg, postman, legacy, want string
	}{
		{name: "default", want: filepath.Join(home, ".local", "state", "tmux-a2a-postman", "%logbook")},
		{name: "xdg", xdg: xdg, want: filepath.Join(xdg, "tmux-a2a-postman", "%logbook")},
		{name: "legacy", xdg: xdg, legacy: filepath.Join(home, "legacy"), want: filepath.Join(home, "legacy")},
		{name: "override", xdg: xdg, postman: filepath.Join(home, "selected"), legacy: filepath.Join(home, "legacy"), want: filepath.Join(home, "selected")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DefaultTaskRoots(home, tc.xdg, tc.postman, tc.legacy)
			if err != nil {
				t.Fatal(err)
			}
			state, err := DefaultStateRoot(home, tc.xdg)
			if err != nil || got.State != state || got.Logbook != tc.want {
				t.Fatalf("roots = %+v, state = %q, error = %v; want logbook %q", got, state, err, tc.want)
			}
		})
	}
}

func TestDefaultTaskRootsRejectsRelativeInputs(t *testing.T) {
	home := t.TempDir()
	for _, tc := range []struct{ home, xdg, postman, legacy string }{
		{home: "relative"},
		{home: home, xdg: "relative"},
		{home: home, postman: "relative"},
		{home: home, legacy: "relative"},
	} {
		if _, err := DefaultTaskRoots(tc.home, tc.xdg, tc.postman, tc.legacy); err == nil {
			t.Fatalf("accepted relative input: %+v", tc)
		}
	}
}
