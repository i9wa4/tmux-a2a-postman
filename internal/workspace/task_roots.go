package workspace

import (
	"errors"
	"path/filepath"
)

// TaskRoots identifies the existing state and logbook roots used by shared tasks.
// Resolving paths does not create or inspect either root.
type TaskRoots struct {
	State   string
	Logbook string
}

// DefaultTaskRoots preserves the records Skill's logbook precedence while
// reusing the CLI's state-root resolution. Callers must verify the roots before
// using them for task storage.
func DefaultTaskRoots(home, xdgState, postmanLogbook, legacyMkmdBase string) (TaskRoots, error) {
	state, err := DefaultStateRoot(home, xdgState)
	if err != nil {
		return TaskRoots{}, err
	}
	logbook := postmanLogbook
	if logbook == "" {
		logbook = legacyMkmdBase
	}
	if logbook == "" {
		logbook = filepath.Join(state, "%logbook")
	}
	if !filepath.IsAbs(logbook) {
		return TaskRoots{}, errors.New("logbook root must be absolute")
	}
	return TaskRoots{State: state, Logbook: filepath.Clean(logbook)}, nil
}
