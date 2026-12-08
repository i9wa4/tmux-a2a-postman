package cli

import (
	"strings"
	"testing"
)

func TestPopReadInstructionMatchesTheRuntimeReader(t *testing.T) {
	path := "/home/example/it's/m-1.md"
	env := func(value string) func(string) string {
		return func(name string) string {
			if name == claudeCodeEnv {
				return value
			}
			return ""
		}
	}
	cat := popReadInstruction(path, env(""))
	if want := "Read the complete file by running `cat '/home/example/it'\\''s/m-1.md'` directly through EOF. Do not use `execute-heredoc` for this read."; cat != want {
		t.Fatal(cat)
	}
	for _, value := range []string{"0", "true", "yes"} {
		if got := popReadInstruction(path, env(value)); got != cat {
			t.Fatalf("CLAUDECODE=%q changed the instruction: %s", value, got)
		}
	}
	read := popReadInstruction(path, env("1"))
	if want := "Read the complete file by calling the Read tool on `/home/example/it's/m-1.md` with no offset or limit, through EOF. Do not use `execute-heredoc` for this read."; read != want {
		t.Fatal(read)
	}
	if strings.Contains(read, "cat") {
		t.Fatal("Read-tool wording must not suggest a shell command", read)
	}
}
