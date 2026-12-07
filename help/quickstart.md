# First exchange and operations

This guide describes the current source checkout. Use a binary built from that
checkout, as shown in README (`README.md` in the source repository); check
`version` and `help commands` before following instructions with an older
release.

## 1. First prompt to your agent

For a team, open the configured consoles and give the human-facing agent a
first prompt such as:

> Use the postman-send-message Skill to send this task to worker and continue
> through Postman replies: [your task].

The recipient learns its role from the real POP'd mail archive. No startup
command is required for this path.

For one agent in a configured tmux pane, use:

> Use the postman-start Skill to retrieve and read your own Postman role and
> operating instructions, then work on this request: [your task].

The Skill calls `tmux-a2a-postman get-instructions`. Without the Skill, ask the
agent to run that command in its own pane. Read all of its Markdown output
before work. The command can also check the current role after context
compaction; it does not restore the earlier conversation or create a task.
See `tmux-a2a-postman help get-instructions` for the exact contract.

## 2. Set up two consoles

With no user configuration, Postman uses its builtin standard eight-role team.
Read `tmux-a2a-postman skill postman-send-message` before first contact.
Existing titled consoles can start with a send, or use an optional standard
launch preset. The two-console exchange below uses the connected `orchestrator`
and `worker` roles from that same default.

If you already selected a user configuration, it fully replaces the builtin
team; use its connected roles or read `tmux-a2a-postman help config` to inspect
and export the standard configuration before customizing a separate file.

```sh
mkdir -p "$HOME/postman-demo"
```

`XDG_CONFIG_HOME`, when set, must be absolute. The file is selected by explicit
absolute `--config`, inherited `TMUX_A2A_POSTMAN_CONFIG`, then the XDG/HOME
default. With an absent automatic default path, the builtin team is selected;
no configuration is written. An explicitly selected file never falls back.
No config is discovered by walking up from cwd.

Choose an unused demo socket name. These commands create a separate tmux server
and two ordinary shells; they do not acquire agent credentials or send mail:

```sh
orchestrator_pane=$(tmux -L postman-demo -f /dev/null new-session -d \
  -s postman-demo -c "$HOME/postman-demo" -P -F '#{pane_id}')
worker_pane=$(tmux -L postman-demo split-window -h -d -t "$orchestrator_pane" \
  -c "$HOME/postman-demo" -P -F '#{pane_id}')
tmux -L postman-demo select-pane -t "$orchestrator_pane" -T orchestrator
tmux -L postman-demo select-pane -t "$worker_pane" -T worker
tmux -L postman-demo attach -t postman-demo
```

Start your chosen agent console in each shell. Its tool subprocesses must find
`tmux-a2a-postman` on `PATH`, and preserve the native `TMUX`/`TMUX_PANE`
context. Keep the titles `orchestrator` and `worker`; for Codex,
`tui.terminal_title = []` disables automatic title replacement. Authentication,
sandbox and tool access are the client's responsibility. A plain shell prompt
cannot accept Postman's agent notification. No initial role message is injected;
instructions arrive with each real message.

Both agent panes must run in the same canonical directory below HOME. That
native pane cwd selects the workspace; a tool's temporary `cd` does not.
Separate worktrees are separate workspaces. An independent live session cannot
also own that same workspace; unknown ownership is not silently replaced.

## 3. Send, POP, read, reply

Have the orchestrator console run:

Choose a fresh quoted delimiter absent as a complete body line; see
`tmux-a2a-postman help send-heredoc`.

```sh
tmux-a2a-postman send-heredoc --to worker <<'POSTMAN_BODY_7f4c39b2'
Please confirm you can read this complete message and reply with the result.
POSTMAN_BODY_7f4c39b2
```

Worker receives a short input hint followed by Enter. Worker must run
`tmux-a2a-postman pop`, run the returned instruction's direct `cat` command to
read the **entire** claimed file through EOF, and follow its exact reply
command. An empty POP returns a null path. Do not pass a message ID to POP.

The notification announces mail without identifying a message. POP claims the
next unread message; its archive establishes identity. Use the complete archive
to decide its response type and exact reply target. For an ordinary
reply-required request, finish the work and send a substantive result with
evidence or a concrete blocker; an acknowledgement alone does not complete it.
Execution requests and external input follow their archive's decision or
channel procedure. A no-reply archive needs no automatic response. Claiming
mail clears unread attention but does not accept or complete the task.

For example, the returned guidance uses `send-heredoc --to` with the claimed
message ID and a quoted heredoc body. Use the actual ID and config-aware command
from that archive; do not reply to the role name when closing this request.
Orchestrator then POPs and fully reads the correlated reply. Sending to a role
creates a reply obligation; replying to a claimed ID does not create another
obligation. The CLI specification (`tmux-a2a-postman help cli-spec`) defines
output fields, multi-ID replies and partial-delivery recovery.

The archive contains recipient-specific common policy, catalog metadata and role
instructions, `You can talk to` contacts, exact reply guidance, then the literal
sender body. Sent copies describe the recipient; reading one never changes the
reader's role or grants its authority. Existing archives keep the policy saved
at delivery, even after the config changes.

## 4. Customize the team

Add a role by adding its H2 section, native pane title and intended `---` edges.
Change shared instructions in `common_template`; change a role's contract only
in that role section. Its `### role` summary is used for contacts. Change Skill
discovery in YAML `skill_path`; it supplies names/descriptions, not automatic
Skill execution. See the configuration reference
(`tmux-a2a-postman help postman-md`).

For nested canonical workspaces with live `gateway` panes on the same tmux
server, gateway in `postman-parent` can send to `postman-child:gateway`, and the
child gateway can send to `postman-parent:gateway` when no live interface lies
between them. Local builder uses its local gateway; no sibling or grandchild
shortcuts are implied. Directory placement does not create sessions. For
a worked deterministic development trial, see the recursive-session guide
(`docs/validation/recursive-sessions-trial-runbook.md` in the source
repository).

To add an external entry, first provision a distinct private inbox/outbox/read
root using the external channel contract
(`tmux-a2a-postman help external-filesystem-channel`). For a top-level gateway,
add these scalar YAML fields to the existing frontmatter (replace the absolute
mailbox path for your machine):

```yaml
external_mailbox_root: /absolute/private/postman-mailbox
external_workspace: ~/postman-parent
external_session: postman-parent
```

The interface's actual workspace must match `~/postman-parent`. The external
producer publishes literal files and explicitly invokes bounded `channel-sync`
after publication and on reconnect. The interface POPs normally and reports
actual results or exact pending decisions using `channel-report-heredoc`.
There is no Postman polling service or native GitHub adapter.

## 5. Observe without inventing progress

`refresh-status` attempts one finite server-wide collection. Busy refresh skips
immediately. `get-status` reads its saved JSON unchanged; `get-status-oneline`
renders the same snapshot using actual native numbers. Getters do not query
tmux, scan mail or create state. The selected server comes from explicit native
`TMUX`; an operator-wide snapshot does not grant access to all visible roles.

Eligible send and POP operations attempt the same shared refresh after their
mail locks are released. Per-pane capture cadence, coverage and timestamps
distinguish stale/incomplete evidence. Notification safety separately uses live
recipient-only captures. Screen changes prove neither a POP nor task completion.
Logs and captures remain until you delete them; there is no expiry service. See
server status (`tmux-a2a-postman help server-status`) for scope, diagnostics and
external status-line composition.

Notification writers independently paste a hint and use bounded, spaced Enter
attempts guided by whole-screen capture differences. Small line edits may be
newlines; substantial changes stop extra Enter, but do not prove acceptance.
There is no destination notification lock or persistent input guard. Unknown
submission leaves durable mail intact. Shell prompts, input modes and changed
native ownership/geometry stop input. Human drafts and unrelated writers are
not exclusively controlled. Read `tmux-a2a-postman help send-heredoc` for the
current intervals and bounds.

## 6. Review commands and recover context

If a client shell hook denies a direct command, the complete quoted-heredoc
example in `tmux-a2a-postman help execute-heredoc` shows how to submit that
same source with a concrete `--reason`. Choose a fresh delimiter absent as a
complete line from the actual source; the example's marker is illustrative.
Use `send-heredoc` directly for mail.
If a client hook denies that direct send, report the denial as an environment
blocker (see [dotfiles #601](https://github.com/i9wa4/dotfiles/issues/601));
the execution example does not authorize rerouting mail.

`execute-heredoc --reason 'why'` receives exact source on stdin. A verified
present approver receives the command, reason, cwd and shell for full reading;
it chooses `approve-execution` or `decline-execution` with the exact request ID.
The requester waits for that decision and executes in its initialized shell. An
absent/unconfigured approver permits advisory execution; unknown identity,
rejection or timeout never turns into advisory permission. This is coordination,
not sandbox enforcement. See command review (`tmux-a2a-postman help execution`)
for environment, stream, timeout and uncertain-execution contracts.

The seven complete Skills are available through `tmux-a2a-postman skill`.
Client-installed thin entries under `dist/skills/` provide discovery and read
the same-revision binary. `postman-records` supports work continuity and
read-only recall when needed; `subagent-review` owns coordinated artifact
review. The default team needs no installed Skill tree.

## 7. Documentation and evidence

CLI specification (`tmux-a2a-postman help cli-spec`), configuration reference
(`tmux-a2a-postman help postman-md`), command approval, notification,
server-status and external-channel contracts describe current supported
behavior. `docs/validation/` retains dated test evidence; historical designs and
the agent-environment comparison
(`docs/research/891-agent-environment-comparison.md` in the source repository)
describe investigations, retired proposals or future experiments, not setup
requirements. CONTRIBUTING (`docs/development/contributing.md` in the source
repository) owns test procedures and limits; RELEASING
(`docs/development/releasing.md` in the source repository) owns publication.
This repository's `AGENTS.md` guides development and is distinct from your
runtime `postman.md`.
