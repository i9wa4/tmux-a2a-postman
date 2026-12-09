package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/i9wa4/tmux-panepals/internal/helpdocs"
)

func TestInstalledHelpAndSelectiveOfflineResourcesNeedNoRuntime(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(home, "project")
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(project, "custom-panepals.md")
	if err := os.WriteFile(custom, []byte("A different user configuration."), 0o600); err != nil {
		t.Fatal(err)
	}
	shadowDir := filepath.Join(project, "references")
	if err := os.Mkdir(shadowDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sending.md", "records.md"} {
		if err := os.WriteFile(filepath.Join(shadowDir, name), []byte("Local shadow reference."), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) ([]byte, []byte, error) {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, self, "-test.run=^TestIssue937PublicCLIChild$")
		cmd.Dir = project
		cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME=relative-and-unused", "XDG_STATE_HOME=relative-and-unused", "XDG_CACHE_HOME="+filepath.Join(home, "cache"), "TMUX=", "TMUX_PANE=", "PANEPALS_CONFIG="+custom, "PATH="+filepath.Join(home, "no-tools"), "POSTMAN_TEST_PUBLIC_ARGS="+string(raw))
		var out, diagnostic bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diagnostic
		err = cmd.Run()
		return out.Bytes(), diagnostic.Bytes(), err
	}
	before := statusTree(t, home)
	for _, topic := range helpdocs.Topics() {
		out, diagnostic, err := run("help", topic)
		want, readErr := helpdocs.Read(topic)
		if err != nil || readErr != nil || !bytes.HasPrefix(out, want) {
			t.Fatalf("offline help %s: %s %s (%v)", topic, out, diagnostic, err)
		}
	}
	for _, command := range []string{"send", "send-heredoc", "pop", "get-status", "execute", "execute-heredoc", "resources"} {
		want, _, err := run("help", command)
		if err != nil {
			t.Fatal(err)
		}
		for _, flag := range []string{"--help", "-h"} {
			got, diagnostic, err := run(command, flag)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("%s %s differs: %s %s (%v)", command, flag, got, diagnostic, err)
			}
		}
	}
	if _, diagnostic, err := run("help", "missing-installed-topic"); err == nil || !bytes.Contains(diagnostic, []byte("unknown help topic")) {
		t.Fatal("missing topic lacked an actionable error", string(diagnostic), err)
	}
	intro, err := helpdocs.Read("skills")
	if err != nil {
		t.Fatal(err)
	}
	tierList, err := helpdocs.SkillList()
	if err != nil {
		t.Fatal(err)
	}
	wantCatalog := append(append(append([]byte{}, intro...), '\n'), tierList...)
	catalog, diagnostic, err := run("skill")
	if err != nil || !bytes.Equal(catalog, wantCatalog) || len(diagnostic) != 0 || !bytes.Contains(catalog, []byte("panepals skill panepals-send-message")) || !bytes.Contains(catalog, []byte("- `panepals-send-message` (core)")) {
		t.Fatalf("bare skill did not show embedded catalog: %s %s (%v)", catalog, diagnostic, err)
	}
	for _, name := range helpdocs.SkillNames() {
		want, err := helpdocs.ReadSkill(name)
		if err != nil {
			t.Fatal(err)
		}
		out, diagnostic, err := run("skill", name)
		if err != nil || !bytes.Equal(out, want) {
			t.Fatalf("embedded Skill %s: %s (%v)", name, diagnostic, err)
		}
	}
	for _, item := range []struct{ name, link string }{{"panepals-send-message", "references/sending.md"}, {"panepals-records", "references/records.md"}} {
		selected, diagnostic, err := run("skill", item.name)
		if err != nil || len(diagnostic) != 0 || !bytes.Contains(selected, []byte(item.link)) {
			t.Fatalf("selected Skill %s did not expose linked reference %s: %s %s (%v)", item.name, item.link, selected, diagnostic, err)
		}
	}
	for _, item := range []struct{ name, ref string }{{"panepals-records", "records"}, {"subagent-review", "reviewer-code"}, {"panepals-send-message", "sending"}, {"git-github-operations", "sharing"}} {
		want, err := fs.ReadFile(helpdocs.Assets(), "skills/"+item.name+"/references/"+item.ref+".md")
		if err != nil {
			t.Fatal(err)
		}
		for _, ref := range []string{item.ref, item.ref + ".md", "references/" + item.ref + ".md"} {
			out, diagnostic, err := run("skill", item.name, ref)
			if err != nil || !bytes.Equal(out, want) || len(diagnostic) != 0 {
				t.Fatalf("embedded reference %s/%s: %s (%v)", item.name, ref, diagnostic, err)
			}
		}
	}
	wantConfig, err := fs.ReadFile(helpdocs.Assets(), "config/panepals.md")
	if err != nil {
		t.Fatal(err)
	}
	outConfig, diagnostic, err := run("help", "config", "default")
	if err != nil || len(diagnostic) != 0 || !bytes.Equal(outConfig, wantConfig) {
		t.Fatal("default reference did not return the complete builtin Markdown", string(diagnostic), err)
	}
	for _, args := range [][]string{
		{"skill", "postman-usage"},
		{"skill", "postman-config-auditor"},
		{"skills", "install", "--client", "codex", "--scope", "project", "--project", project, "postman-usage"},
		{"skills", "export", "--to", filepath.Join(home, "export"), "postman-usage"},
		{"skills"},
		{"skills", "--help"},
		{"help", "../topics/overview"},
		{"skill", "panepals-records", "../records"},
		{"skill", "panepals-records", "missing-reference"},
		{"skill", "panepals-records", "records", "extra"},
	} {
		if _, _, err := run(args...); err == nil {
			t.Fatal("unsupported installation or invalid Skill was accepted", args)
		}
	}
	for _, ref := range []string{"..", "/tmp/records.md", "references/records", "./references/records.md", "references/../records.md", "references/./records.md", "references\\records.md", "references/%2e%2e/records.md", "other/records.md", "references/other/records.md", "records.md.md", "missing.md", custom} {
		_, diagnostic, err := run("skill", "panepals-records", ref)
		if err == nil || !bytes.Contains(diagnostic, []byte("<stem>.md")) || !bytes.Contains(diagnostic, []byte("records")) {
			t.Fatalf("invalid embedded reference %q lacked guidance: %s (%v)", ref, diagnostic, err)
		}
	}
	_, diagnostic, err = run("skill", "panepals-send-message", "missing.md")
	if err == nil || !bytes.Contains(diagnostic, []byte("outcomes")) || !bytes.Contains(diagnostic, []byte("sending")) || !bytes.Contains(diagnostic, []byte("waiting")) || !bytes.Contains(diagnostic, []byte("references/<stem>.md")) {
		t.Fatalf("selected package error did not list embedded references and forms: %s (%v)", diagnostic, err)
	}
	if !reflect.DeepEqual(before, statusTree(t, home)) {
		t.Fatal("help/Skill reads or rejected operations created files")
	}
	out, diagnostic, err := run("resources")
	if err != nil {
		t.Fatal(string(out), string(diagnostic), err)
	}
	resource := strings.TrimSpace(string(out))
	if !filepath.IsAbs(resource) || filepath.Base(resource) != helpdocs.BundleID() {
		t.Fatal("resource path is not a content-identified absolute generation", resource)
	}
	for _, name := range []string{"skills/panepals-records/scripts/select_day.py", "skills/panepals-records/scripts/mkmd", "help/invocation-diagnostics/scripts/analyze-invocations.py", "docs/licenses/postman.txt"} {
		if info, err := os.Stat(filepath.Join(resource, filepath.FromSlash(name))); err != nil || !info.Mode().IsRegular() {
			t.Fatal("bundled resource missing", name, err)
		}
	}
	for _, name := range []string{"AGENTS.md", "CLAUDE.md", "panepals.md"} {
		if _, err := os.Stat(filepath.Join(home, name)); !os.IsNotExist(err) {
			t.Fatal("installation wrote unrelated global instructions/config", name, err)
		}
	}
}

func TestHookDenialRecoveryExampleKeepsExecutionAndMailSeparate(t *testing.T) {
	help, err := helpdocs.Read("execute")
	if err != nil {
		t.Fatal(err)
	}
	example := shellBlockContaining(string(help), "Inspect help file names")
	normalizedHelp := strings.Join(strings.Fields(string(help)), " ")
	if example == "" ||
		!strings.Contains(normalizedHelp, "Write the exact command source with a file tool to a new, uniquely named file") ||
		!strings.Contains(normalizedHelp, "the shell never parses it outside PanePals' approval boundary") ||
		!strings.Contains(normalizedHelp, "put that command's exact source in the file and give a concrete reason") ||
		!strings.Contains(normalizedHelp, "Use the same form for a denied `gh gist view <id> --raw`") ||
		!strings.Contains(normalizedHelp, "configured approver's exact decision") ||
		!strings.Contains(normalizedHelp, "A denial is not approval") ||
		!strings.Contains(normalizedHelp, "Use `panepals send` directly for messages and replies") ||
		!strings.Contains(normalizedHelp, "report an environment blocker") ||
		!strings.Contains(normalizedHelp, "does not authorize a different mail path") ||
		!strings.Contains(normalizedHelp, "body_file_places") {
		t.Fatal("execution help lacks the denied-command example, Gist guidance, or execution/mail boundary")
	}

	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(bin, "panepals")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$POSTMAN_ARGS\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	argsPath := filepath.Join(dir, "args")
	cmd := exec.Command("sh", "-c", example)
	cmd.Env = append(os.Environ(), "PATH="+bin, "POSTMAN_ARGS="+argsPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("documented shell invocation failed: %s (%v)", out, err)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(args) != "execute\n--reason\nInspect help file names\n--body-file\n/tmp/cmd-1030-help-names.sh\n" {
		t.Fatal("documented invocation used unexpected arguments", string(args))
	}
	if strings.Contains(string(help), "<<'") {
		t.Fatal("execution help still teaches a heredoc")
	}

	cliSpec, err := helpdocs.Read("cli-spec")
	if err != nil {
		t.Fatal(err)
	}
	cliExample := shellBlockContaining(string(cliSpec), "Check the change for regressions")
	normalizedSpec := strings.Join(strings.Fields(string(cliSpec)), " ")
	if cliExample == "" ||
		!strings.Contains(normalizedSpec, "The command source is a file in an allowed place") ||
		!strings.Contains(cliExample, "--body-file /tmp/cmd-1030-go-test.sh") {
		t.Fatal("CLI specification lacks a body-file execute example")
	}
	cmd = exec.Command("sh", "-c", cliExample)
	cmd.Env = append(os.Environ(), "PATH="+bin, "POSTMAN_ARGS="+argsPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("CLI specification shell invocation failed: %s (%v)", out, err)
	}
	args, err = os.ReadFile(argsPath)
	if err != nil || string(args) != "execute\n--reason\nCheck the change for regressions\n--body-file\n/tmp/cmd-1030-go-test.sh\n" {
		t.Fatal("CLI specification invocation used unexpected arguments", string(args), err)
	}

	skill, err := helpdocs.ReadSkill("panepals-send-message")
	if err != nil {
		t.Fatal(err)
	}
	normalizedSkill := strings.Join(strings.Fields(string(skill)), " ")
	if !strings.Contains(normalizedSkill, "Send and reply with `panepals send --to <target> --body-file <absolute path>` directly") ||
		!strings.Contains(normalizedSkill, "not an alternative for sending mail") ||
		!strings.Contains(normalizedSkill, "report an environment blocker") {
		t.Fatal("sending Skill no longer keeps direct mail separate from command execution")
	}
}

// shellBlockContaining returns the first ```sh block of text that contains want.
func shellBlockContaining(text, want string) string {
	for _, block := range strings.Split(text, "```sh\n")[1:] {
		body, _, ok := strings.Cut(block, "\n```")
		if ok && strings.Contains(body, want) {
			return body
		}
	}
	return ""
}

func TestOldHeredocHelpTopicsPointToTheNewCommands(t *testing.T) {
	for old, replacement := range map[string]string{"send-heredoc": "send", "execute-heredoc": "execute", "channel-report-heredoc": "channel-report"} {
		stub, err := helpdocs.Read(old)
		text := strings.Join(strings.Fields(string(stub)), " ")
		if err != nil || !strings.Contains(text, "panepals help "+replacement) || !strings.Contains(text, "one release") {
			t.Fatalf("old topic %s must point to %s: %q (%v)", old, replacement, stub, err)
		}
		if _, err := helpdocs.Read(replacement); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBuiltinPublicSelectionAndEmptyExplicitConfig(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	run := func(args ...string) ([]byte, error) {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, self, "-test.run=^TestIssue937PublicCLIChild$")
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, "config"), "PANEPALS_CONFIG=", "TMUX=", "TMUX_PANE=", "POSTMAN_TEST_PUBLIC_ARGS="+string(raw))
		return cmd.CombinedOutput()
	}
	out, err := run("launch-agents", "--list")
	if err != nil {
		t.Fatal(string(out), err)
	}
	var listed struct {
		Success bool     `json:"success"`
		Presets []string `json:"presets"`
	}
	if err := json.Unmarshal(out, &listed); err != nil || !listed.Success || !reflect.DeepEqual(listed.Presets, []string{"dev", "env-a", "env-b"}) {
		t.Fatal(string(out), err)
	}
	preview, err := run("launch-agents", "dev", "--dry-run", "--socket", filepath.Join(home, "socket"), "--cwd", home)
	if err != nil {
		t.Fatal(string(preview), err)
	}
	var dryRun struct {
		Success bool `json:"success"`
		DryRun  bool `json:"dry_run"`
		Plan    struct {
			Columns []struct {
				Panes []struct {
					Title   string `json:"title"`
					Role    string `json:"role"`
					Command string `json:"command"`
				} `json:"panes"`
			} `json:"columns"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(preview, &dryRun); err != nil || !dryRun.Success || !dryRun.DryRun || len(dryRun.Plan.Columns) != 2 ||
		len(dryRun.Plan.Columns[0].Panes) != 1 || len(dryRun.Plan.Columns[1].Panes) != 1 ||
		dryRun.Plan.Columns[0].Panes[0].Title != "editor" || dryRun.Plan.Columns[0].Panes[0].Role != "" || dryRun.Plan.Columns[0].Panes[0].Command != "" ||
		dryRun.Plan.Columns[1].Panes[0].Title != "agent" || dryRun.Plan.Columns[1].Panes[0].Role != "agent" ||
		dryRun.Plan.Columns[1].Panes[0].Command != "codex --yolo --no-alt-screen --no-daemon --model gpt-6-sol --config model_reasoning_effort=medium" {
		t.Fatal("builtin dev preview changed", string(preview), err)
	}
	for _, args := range [][]string{{"--config=", "launch-agents", "--list"}, {"launch-agents", "--list", "--config="}, {"--config", filepath.Join(home, "missing.md"), "launch-agents", "--list"}} {
		out, err := run(args...)
		if err == nil || !bytes.Contains(out, []byte(`"success":false`)) {
			t.Fatal("explicit configuration fell back", args, string(out), err)
		}
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatal("preview initialized user configuration/state", entries, err)
	}
}
