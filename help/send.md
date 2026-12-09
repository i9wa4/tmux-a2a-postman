# send — publish mail and attempt a bounded input notification

Invoke this PanePals control command directly for ordinary native mail and
exact-ID replies to ordinary messages. Do not wrap it in `execute`;
shell commands still use that approval entry point. Execution requests use
`approve-execution` or `decline-execution`; external inbound requests use
`channel-report`, following their archive guidance.

Write the body with a file tool to a new, uniquely named Markdown file, then
pass its absolute path:

```sh
panepals send --to builder --body-file /tmp/mail-1030-topic.md
```

The shell never sees the body, so quoting and delimiters do not matter. The
command only reads the file; it never moves or deletes it.

Required: --to <node|session:interface|POP'd-message-id[,POP'd-message-id...]>
and `--body-file <absolute-path>`. Optional: `--config <absolute-path>`. No
positional arguments or reply flags. Standard input is not read.

The body file must be a regular file (the file itself is not a symlink;
directories on its path may be), valid UTF-8, 1–61440 bytes, and lie in an
allowed place. By default the allowed places are `/tmp` and the user's
`$TMPDIR`; the `body_file_places` list in the configuration replaces them.
The check uses the resolved real path, so `/tmp` seen as `/private/tmp` and
`../` segments are judged by where the file really is. A refusal names the
allowed places. A configured place that does not exist (or is not a directory)
is dropped, and one line on standard error names it; if no place is left, the
command refuses and names the `body_file_places` key. JSON escaping and
recovery metadata must also fit the durable-record limit, so some bodies have a
smaller limit.

The old `send-heredoc` reads the body from quoted heredoc stdin. It still works
for one release and prints a one-line notice on standard error.

Node addresses create requests requiring a reply. A POP'd request ID
automatically selects its sender and exact return route; a reply creates no new
obligation. An ordinary reply's message ID cannot be used as a reply target. To
continue after receiving a reply, start a fresh request addressed to a
configured role. At most 16 different POP'd IDs with one sender/return route can
receive one combined reply. Validate the whole set before delivery. Archives
append a versioned reply-instruction section without altering the literal user
body.

JSON: workspace, as_of, display_as_of, success, self; optional instruction,
reason, recovery_message_id, notification. display_as_of shows the same instant
in the machine-local timezone with a numeric UTC offset; as_of remains
canonical UTC. Instruction uses known own unread/inbound and outbound facts
without authorizing a retry of uncertain delivery.
A normal accepted notification is omitted. success means durable
receiver-inbox and sender-sent copies; it does not mean POP or task completion.
Confirmed non-delivery retains full failed mail; uncertainty retains a draft
and recovery identity. Do not blindly resend an uncertain operation.

The sender pastes one short hint, waits at least 600ms, then sends C-m. It
compares the whole capture-pane immediately before Enter and at least 600ms
after it. Up to four inserted/deleted lines is a small change. A larger diff
still needs new text: whitespace-only wrapping, scrolling away an old prefix,
blank redraws and small background-text changes do not establish submission.
Before retrying, observations at least 600ms apart must settle after visible
newline/reflow input or large redraws; small changing status text can continue.
This observes competing Enter activity instead of relying on each sender's
independent cooldown. There are at most three presses, within the same input
deadline; settlement may exhaust that deadline earlier. A substantial change
stops extra Enter. A newline or viewport scroll is counted as a line edit,
not a change at every later row. There are no
prompt, cursor/input-area, Codex/Claude or other provider rules. Screen change
is a retry heuristic and cannot prove submission, POP, understanding or a
response. An exhausted or unobservable attempt reports unknown, leaving durable
mail intact.

There is no destination notification lock or persistent input guard. Independent
senders may paste into one terminal; each uses the same bounded observation
procedure, and the last sender can submit the collected hints. Message-ID
attempt records still prevent re-pasting the same uncertain message. Old guard
and lock files remain untouched and cannot block fresh messages. Short mailbox
transaction/claim locks remain. Human drafts and unrelated writers are not
exclusively controlled. Shell prompts, tmux input modes and changed native
ownership/geometry stop input. Notification input has a five-second budget;
total post-commit work remains bounded to eight seconds. A separate bounded
session snapshot never changes delivery success. Send does not wait for a reply.

For the operating procedure, run `panepals skill panepals-send-message`
and read the matching references.
