# send-heredoc — publish mail and attempt a bounded input notification

Invoke this PanePals control command directly for ordinary native mail and
exact-ID replies to ordinary messages. Do not wrap it in `execute-heredoc`;
shell commands still use that approval entry point. Execution requests use
`approve-execution` or `decline-execution`; external inbound requests use
`channel-report-heredoc`, following their archive guidance.

```sh
panepals send-heredoc --to builder <<'POSTMAN_BODY_7f4c39b2'
Literal Markdown, including $HOME and `code`.
POSTMAN_BODY_7f4c39b2
```

The marker is illustrative. Before constructing any send command, choose a
fresh delimiter and verify that no complete line of the actual body equals it.
Use the same quoted opening and unquoted closing delimiter. A collision ends
stdin early and can execute following body lines in the sender shell. This
also applies to reply and external report heredocs.

Required: --to <node|session:interface|POP'd-message-id[,POP'd-message-id...]>.
Optional: `--config <absolute-path>`. No positional arguments or reply flags.
The nonterminal stdin body is 1–61440 bytes; JSON escaping and recovery metadata
must also fit the durable-record limit, so some bodies have a smaller limit.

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
and read the matching references. This page is for exact syntax and limits;
an ordinary send or reply needs it only when the Skill's sending reference
leaves a detail open.
