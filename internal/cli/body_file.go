package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
)

const maxBodyFileBytes = 60 * 1024

// bodyFilePlaces returns the resolved directories a body file may lie in: the
// configured list, or /tmp and $TMPDIR by default. Places that do not exist
// cannot contain a file and are left out.
func bodyFilePlaces(configured []string) []string {
	candidates := configured
	if len(candidates) == 0 {
		candidates = []string{"/tmp"}
		if dir := os.Getenv("TMPDIR"); dir != "" && filepath.IsAbs(dir) {
			candidates = append(candidates, dir)
		}
	}
	var places []string
	for _, candidate := range candidates {
		real, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			continue
		}
		places = append(places, real)
	}
	return places
}

func insidePlace(real, place string) bool {
	rel, err := filepath.Rel(place, real)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// readBodyFile reads one body file. The file is opened without following a
// final symlink, and every later check uses that open file, so the file cannot
// be swapped between the check and the read. The command only reads the file.
func readBodyFile(path string, configured []string) (string, error) {
	places := bodyFilePlaces(configured)
	refuse := func(reason string) error {
		return fmt.Errorf("body file %s; allowed places: %s", reason, strings.Join(places, ", "))
	}
	if path == "" || !filepath.IsAbs(path) {
		return "", refuse("must be an absolute path")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return "", refuse("must not be a symlink")
		}
		return "", refuse("cannot be opened: " + err.Error())
	}
	f := os.NewFile(uintptr(fd), path)
	defer func(closeFn func() error) { _ = closeFn() }(f.Close)
	info, err := f.Stat()
	if err != nil {
		return "", refuse("cannot be inspected")
	}
	if !info.Mode().IsRegular() {
		return "", refuse("must be a regular file")
	}
	if info.Size() == 0 || info.Size() > maxBodyFileBytes {
		return "", refuse("must contain 1 to 61440 bytes")
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", refuse("cannot be resolved")
	}
	if at, err := os.Stat(real); err != nil || !os.SameFile(info, at) {
		return "", refuse("changed while it was checked")
	}
	allowed := false
	for _, place := range places {
		if insidePlace(real, place) {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", refuse("is not in an allowed place")
	}
	body, err := io.ReadAll(io.LimitReader(f, maxBodyFileBytes+1))
	if err != nil {
		return "", err
	}
	if len(body) == 0 || len(body) > maxBodyFileBytes {
		return "", refuse("must contain 1 to 61440 bytes")
	}
	if !utf8.Valid(body) {
		return "", refuse("must be valid UTF-8")
	}
	return string(body), nil
}

// bodyFileFlag registers --body-file for the new commands only; the old
// commands read their body from standard input and do not accept it.
func bodyFileFlag(f workspaceFlagSet, fromFile bool) *string {
	if !fromFile {
		return new(string)
	}
	return f.fs.String("body-file", "", "absolute path of the Markdown body file")
}

func bodyFileRequirement(fromFile bool) string {
	if fromFile {
		return " and --body-file"
	}
	return ""
}

// oldCommandNotice prints the one-line notice of a command kept for one release.
func oldCommandNotice(old, replacement string) {
	fmt.Fprintf(os.Stderr, "panepals: %s is replaced by `panepals %s`; the old command is kept for one release\n", old, replacement)
}
