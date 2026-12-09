package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeBody(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadBodyFileAcceptsAFileInAnAllowedPlace(t *testing.T) {
	place := realDir(t)
	path := writeBody(t, filepath.Join(place, "body.md"), "# Title\n\nLiteral $HOME and `code`.\n")
	body, err := readBodyFile(path, []string{place})
	if err != nil || body != "# Title\n\nLiteral $HOME and `code`.\n" {
		t.Fatalf("body=%q err=%v", body, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("the command must not move or delete the file", err)
	}
}

func TestReadBodyFileRefusals(t *testing.T) {
	place, other := realDir(t), realDir(t)
	good := writeBody(t, filepath.Join(place, "good.md"), "ok\n")
	outside := writeBody(t, filepath.Join(other, "outside.md"), "outside\n")
	if err := os.Mkdir(filepath.Join(place, "dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	// A symlink to a file in the allowed place is refused: the file itself may not be a link.
	if err := os.Symlink(good, filepath.Join(place, "link.md")); err != nil {
		t.Fatal(err)
	}
	// A symlink inside the allowed place that points outside it, as file and as directory.
	if err := os.Symlink(outside, filepath.Join(place, "escape-file.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(place, "escape-dir")); err != nil {
		t.Fatal(err)
	}
	large := writeBody(t, filepath.Join(place, "large.md"), strings.Repeat("a", maxBodyFileBytes+1))
	empty := writeBody(t, filepath.Join(place, "empty.md"), "")
	binary := writeBody(t, filepath.Join(place, "binary.md"), "bad \xff\xfe bytes")
	for name, tc := range map[string]struct{ path, want string }{
		"relative path":              {"body.md", "absolute path"},
		"empty path":                 {"", "absolute path"},
		"missing file":               {filepath.Join(place, "missing.md"), "cannot be opened"},
		"directory":                  {filepath.Join(place, "dir"), "regular file"},
		"symlink to an allowed file": {filepath.Join(place, "link.md"), "symlink"},
		"symlink pointing outside":   {filepath.Join(place, "escape-file.md"), "symlink"},
		"directory symlink escape":   {filepath.Join(place, "escape-dir", "outside.md"), "not in an allowed place"},
		"dot-dot escape":             {place + "/../" + filepath.Base(other) + "/outside.md", "not in an allowed place"},
		"file outside any place":     {outside, "not in an allowed place"},
		"too large":                  {large, "1 to 61440 bytes"},
		"empty file":                 {empty, "1 to 61440 bytes"},
		"not UTF-8":                  {binary, "UTF-8"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := readBodyFile(tc.path, []string{place})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
			if !strings.Contains(err.Error(), "allowed places: "+place) {
				t.Fatalf("a refusal must name the allowed places: %v", err)
			}
		})
	}
}

func TestReadBodyFileRefusesTheHomeDirectory(t *testing.T) {
	place, home := realDir(t), realDir(t)
	t.Setenv("HOME", home)
	path := writeBody(t, filepath.Join(home, "notes.md"), "private\n")
	if _, err := readBodyFile(path, []string{place}); err == nil || !strings.Contains(err.Error(), "not in an allowed place") {
		t.Fatal("a file in the home directory must be refused", err)
	}
}

func TestBodyFileDefaultPlacesAreTmpAndTMPDIR(t *testing.T) {
	tmpdir := realDir(t)
	t.Setenv("TMPDIR", tmpdir)
	inTmpdir := writeBody(t, filepath.Join(tmpdir, "a.md"), "in TMPDIR\n")
	if body, err := readBodyFile(inTmpdir, nil); err != nil || body != "in TMPDIR\n" {
		t.Fatal("a file inside $TMPDIR must be allowed by default", body, err)
	}
	tmp, err := os.MkdirTemp("/tmp", "body-file-test-")
	if err != nil {
		t.Skip("no writable /tmp:", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	inTmp := writeBody(t, filepath.Join(tmp, "b.md"), "in tmp\n")
	if body, err := readBodyFile(inTmp, nil); err != nil || body != "in tmp\n" {
		t.Fatal("a file inside /tmp must be allowed by default", body, err)
	}
	// /tmp is /private/tmp on macOS; the real path is judged, so both spellings work.
	if real, err := filepath.EvalSymlinks(inTmp); err != nil {
		t.Fatal(err)
	} else if body, err := readBodyFile(real, nil); err != nil || body != "in tmp\n" {
		t.Fatal("the resolved spelling of a /tmp path must be allowed too", real, body, err)
	}
	if places := bodyFilePlaces(nil, io.Discard); len(places) == 0 {
		t.Fatal("default places must not be empty")
	}
}

func TestBodyFilePlaceGivenThroughASymlinkIsResolved(t *testing.T) {
	place := realDir(t)
	link := filepath.Join(realDir(t), "place-link")
	if err := os.Symlink(place, link); err != nil {
		t.Fatal(err)
	}
	path := writeBody(t, filepath.Join(place, "c.md"), "via link\n")
	if body, err := readBodyFile(path, []string{link}); err != nil || body != "via link\n" {
		t.Fatal("a configured place given as a symlink must resolve to its real path", body, err)
	}
	if body, err := readBodyFile(filepath.Join(link, "c.md"), []string{place}); err != nil || body != "via link\n" {
		t.Fatal("a path given through a directory symlink is judged by its real path", body, err)
	}
}

func TestBodyFileConfigurationReplacesTheDefaults(t *testing.T) {
	tmpdir, configured := realDir(t), realDir(t)
	t.Setenv("TMPDIR", tmpdir)
	inTmpdir := writeBody(t, filepath.Join(tmpdir, "d.md"), "default place\n")
	inConfigured := writeBody(t, filepath.Join(configured, "e.md"), "configured place\n")
	if _, err := readBodyFile(inTmpdir, []string{configured}); err == nil {
		t.Fatal("a configured list replaces the default places")
	}
	if body, err := readBodyFile(inConfigured, []string{configured}); err != nil || body != "configured place\n" {
		t.Fatal("a file in a configured place must be allowed", body, err)
	}
}

func TestOldCommandsNameTheirReplacementOnStandardError(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stderr
	os.Stderr = write
	oldCommandNotice("send-heredoc", "send --to <target> --body-file <absolute path>")
	os.Stderr = saved
	_ = write.Close()
	buf := make([]byte, 512)
	n, _ := read.Read(buf)
	line := string(buf[:n])
	if strings.Count(line, "\n") != 1 || !strings.Contains(line, "send-heredoc is replaced by `panepals send --to <target> --body-file <absolute path>`") {
		t.Fatalf("notice must be one line naming the new form: %q", line)
	}
}

func TestBodyFileCommandsDispatchAndOldNamesStay(t *testing.T) {
	called := map[string]bool{}
	mark := func(name string) func([]string) error {
		return func([]string) error { called[name] = true; return nil }
	}
	h := Handlers{
		Send: mark("send"), Execute: mark("execute"), ChannelReport: mark("channel-report"),
		SendHeredoc: mark("send-heredoc"), ExecuteHeredoc: mark("execute-heredoc"), ChannelReportHeredoc: mark("channel-report-heredoc"),
	}
	for _, command := range []string{"send", "execute", "channel-report", "send-heredoc", "execute-heredoc", "channel-report-heredoc"} {
		if got := Dispatch(command, nil, Config{}, h); got.Err != nil || !called[command] {
			t.Fatalf("%s not dispatched to its own handler: %+v", command, got)
		}
	}
}

func TestMissingConfiguredPlaceIsNamedOnceAndDropped(t *testing.T) {
	place := realDir(t)
	missing := filepath.Join(place, "does-not-exist")
	notADirectory := writeBody(t, filepath.Join(place, "plain-file"), "x\n")
	var notice bytes.Buffer
	places := bodyFilePlaces([]string{missing, place, notADirectory}, &notice)
	if len(places) != 1 || places[0] != place {
		t.Fatalf("only the existing directory must stay: %v", places)
	}
	lines := strings.Split(strings.TrimSuffix(notice.String(), "\n"), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], missing) || !strings.Contains(lines[1], notADirectory) ||
		!strings.Contains(lines[0], "body_file_places") || !strings.Contains(lines[0], "ignored") {
		t.Fatalf("each dropped place must be named on its own line: %q", notice.String())
	}
	notice.Reset()
	bodyFilePlaces(nil, &notice)
	if notice.Len() != 0 {
		t.Fatalf("a default place that is absent is not a configuration mistake: %q", notice.String())
	}
}

func TestNoExistingConfiguredPlaceRefusesAndNamesTheKey(t *testing.T) {
	path := writeBody(t, filepath.Join(realDir(t), "body.md"), "hello\n")
	_, err := readBodyFile(path, []string{filepath.Join(realDir(t), "gone")})
	if err == nil || !strings.Contains(err.Error(), "body_file_places") || !strings.Contains(err.Error(), "fix the body_file_places key") {
		t.Fatalf("a configured list with no existing directory must be refused naming the key: %v", err)
	}
}
