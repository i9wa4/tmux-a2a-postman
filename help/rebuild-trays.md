# rebuild-trays — repair the reply trays

```sh
panepals rebuild-trays [--config <absolute-path>]
```

Person-run repair for the two reply trays of the caller's own mailbox. Nothing
runs it automatically: no daemon, status refresh, send or POP calls it.

Each mailbox has `to-reply/` (one empty slip for each claimed request you still
owe an answer) and `awaiting-reply/` (one slip for each request you sent that
has no claimed answer). Status counts these slips and never reads `read/` or
`sent/`. The trays start empty after an upgrade, and they can drift when mail is
moved by hand or an older binary sends or POPs.

This is the only command that lists `read/` and `sent/` for the trays. It reads
them once, adds the slips that are missing and removes the stale ones. It never
changes, moves or deletes mail. Running it twice in a row changes nothing the
second time. It takes no positional arguments. Cost grows with the size of
`read/` and `sent/`, so run it only when the counts look wrong.

JSON: the usual operation output (workspace, as_of, success, self, optional
reason) plus `rebuilt` with to_reply_added, to_reply_removed,
awaiting_reply_added and awaiting_reply_removed.
