# channel-report --to <one-POP'd-external-id> --state <done|blocked|pending> --body-file FILE

```sh
[--scope <exact-action-and-context-SHA256>] [--config <absolute-panepals.md>]
```

Read the UTF-8 Markdown body from `--body-file`, under the same rules as the
body file of `send` (see [send](send.md)); standard input is not read. The old
`channel-report-heredoc` reads a quoted heredoc; it still works for one release
and prints a notice on standard error. Only the active top-level
external interface may report on its binding's claimed mail. done/blocked are
terminal; pending requires --scope and a complete description of the exact
decision. Scope is forbidden for terminal reports. An exact rerun is idempotent.
Changed terminal results and stale/conflicting decisions fail without a second
action.

JSON includes success/as_of/display_as_of/message_id/exchange_id/reason;
display_as_of shows the same instant in the machine-local timezone with a
numeric UTC offset; as_of remains canonical UTC. After verified caller binding
it also includes workspace/self and optional instruction. Durable mail
precedes atomic outbox publication; channel-sync recovers the publication gap.
A failed report can carry a candidate message_id before validation; that ID
alone does not prove durable mail or justify an exact-decision prompt. If mail
commits but outbox publication fails, the command still fails and retains the
pending decision guidance. Publication never proves external/human receipt.
This command grants no execution approval.
