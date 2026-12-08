package cli

import "strings"

// claudeCodeEnv is set to "1" in the environment of Claude Code's tools. Claude
// Code reads files with its Read tool; shell output can be cut by a pipe or a
// length limit, so the Read tool is the reliable way to read the whole archive.
const claudeCodeEnv = "CLAUDECODE"

// popReadInstruction tells the agent how to read the whole claimed archive with
// the file reader its runtime has. Other runtimes read files with `cat`.
func popReadInstruction(path string, getenv func(string) string) string {
	if getenv(claudeCodeEnv) == "1" {
		return "Read the complete file by calling the Read tool on `" + path + "` with no offset or limit, through EOF. Do not use `execute-heredoc` for this read."
	}
	quoted := "'" + strings.ReplaceAll(path, "'", "'\\''") + "'"
	return "Read the complete file by running `cat " + quoted + "` directly through EOF. Do not use `execute-heredoc` for this read."
}
