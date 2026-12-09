# execute — run exact source in a fresh interactive shell

Write the exact command source with a file tool to a new, uniquely named file,
then pass its absolute path. The file is the command: the shell never parses it
outside PanePals' approval boundary.

Usage:

```sh
panepals execute --reason 'why' --body-file /tmp/cmd-1030-tests.sh
```

If a client shell hook denies a direct command, put that command's exact source
in the file and give a concrete reason. For example, after a direct
`rg --files help | head -n 2` is denied, the file contains that line and:

```sh
panepals execute --reason 'Inspect help file names' --body-file /tmp/cmd-1030-help-names.sh
```

Use the same form for a denied `gh gist view <id> --raw`: put the intended
command in the file and replace `<id>` with the actual Gist ID.

The file follows the same rules as the body file of `send`: an absolute path, a
regular file that is not itself a symlink, valid UTF-8, 1–61440 bytes, and in an
allowed place (by default `/tmp` and `$TMPDIR`, changeable with
`body_file_places` in the configuration; the real path is judged). The command
only reads it. The old `execute-heredoc` reads the source from quoted heredoc
stdin; it still works for one release and prints a notice on standard error.

The denied direct command did not run. The `--reason` text explains this new
request; the command source remains subject to the configured approver's exact
decision and to the caller's existing permissions. A denial is not approval, and
the wrapper does not make the raw command an allowed direct invocation. Use
`panepals send` directly for messages and replies. If a client
hook denies that direct send, preserve its diagnostic and report an environment
blocker; see [dotfiles #601](https://github.com/i9wa4/dotfiles/issues/601). Do
not reroute the denied send through `execute`: the hook's suggestion
does not authorize a different mail path.

Options: `--reason <text>` (required, 1–4096 bytes), `--body-file
<absolute-path>` (required), `--config <absolute-path>`. Source comes from the
file, 1–61440 bytes, subject to the escaped durable-record bound. Standard
input is not read. No --command or positional arguments are accepted.

The shell is tmux's default-shell, with normal interactive/login startup and
first-prompt hooks in the invocation's cwd. Bash and Zsh are supported. The
caller environment is inherited; private shell variables, functions and state
from a different running shell are not copied. Startup must acknowledge within
15 seconds. Command stdin is a private PTY with no input forwarding; stdout
and stderr are separate streams, not TTYs. This is not an interactive terminal
application runner or a security sandbox.

A verified present command_approver_node receives the exact source, reason,
cwd and shell. The CLI waits at most 300 seconds for its exact decision. The
approver POPs and reads the request, then chooses approve-execution or
decline-execution. The requesting CLI executes; the approver does not. Its
active waiter claims only its own decision without an extra TUI notification.
Only an unconfigured or positively absent approver permits advisory execution.
Rejection, interruption, timeout, unknown identity or reviewer loss never
downgrades an already waiting request. Approval wait is not a runtime limit.
Dispatch-audit lock admission waits at most 10 seconds, within the caller's
and original approval deadline, without holding a workspace lock while waiting.

Command stdout and stderr stream unchanged. The final stderr line is JSON:
workspace, as_of, display_as_of, success, executed (true/false/null), exit_code
(number/null), approval (approver, decision, reason; or null), self, and
optional instruction and reason. display_as_of shows the same instant in the
machine-local timezone with a numeric UTC offset; as_of remains canonical UTC.
Instruction concerns known own mail and response obligations; it does not
authorize repeating a possibly started command.
A separating newline is added if child stderr has no final newline. Waiting
progress also goes to stderr. A nonzero command exit is forwarded. An uncertain
possibly started command has executed=null and must not be blindly repeated.
That result includes recovery_operation_id, the exact ID in this workspace's
agents/<node>/executions/<id>.json audit record, for investigation. PanePals
saves minimal execution audit, not complete stdout/stderr logs.

All configured roles use this entry for shell commands within their assigned
scope, including authorized read-only checks and role-owned record/report
writes. The narrow filesystem-read exception is direct `cat` of the exact
archive path returned by the caller's own successful `pop`; see [pop](pop.md).
PanePals transport, decision and discovery operations described by their own
help remain direct control operations. Approval does not expand a role's
assignment or bypass human and runtime permission limits.

If a decision needs missing human authority, route the concrete question
through the configured coordinator, immediate parents and human interface.
Preserve the answer's source, target, effect and conditions. A rejected request
remains rejected; submit a new typed request with new grounds after the answer.
Do not blindly repeat an uncertain possibly-started operation.
