# get-graph — read-only team graph of one tmux server

```sh
tmux-a2a-postman get-graph [--json] [--config <absolute-path>]
```

Any node can run it, but it sees only the saved snapshot of this tmux server.
TMUX selects the native server, as for get-status. It reads only that snapshot:
it never refreshes, probes tmux or opens a mailbox. Run refresh-status first
when the data is old. It is a non-authoritative derived view (#1157).

Output lists every session with its workspace root, interface node, nodes,
parent and children (observed edges only), then every link. A session is never
dropped: when its configuration cannot be attributed, its interface is `unknown`
and the row reason is copied unchanged (for example a liveness or deadline
reason).

## 1. Links

- `in-session`: a configured edge between two nodes of one session. `from` and
  `to` are node names; `session` is that session's name.
- `parent-child`: strict canonical workspace containment. `from` is the parent
  session name (or "?" when no single parent can be named), `to` is the child
  session name, and `session` is always the child, the same as `to`.

The parent is the nearest enclosing session root among all sessions, never a
more distant one. It uses the same containment test as send, with differences:
send enumerates live interfaces natively and fails on any shared root; this view
reads saved rows, reports a shared nearest root as `ambiguous`, and only an
attributed live interface can be a parent. A nearer session without one makes
the link `unknown` (no parent is assumed). A session with no single nameable
root whose pane workspaces lie between a parent and a child also makes the link
`unknown`, because send would be blocked there. A session with exactly one
interface row is placed at that row's workspace even when the row is not live. A
pane exactly at the parent's or the child's root counts as between them. Limit:
a pane with no workspace in the saved row is skipped, so an interface pane
without one cannot be detected here.

## 2. States

- `observed`: both endpoints are attributed and have a live status row in this
  snapshot. Observed is not verified and never authorizes a send; routes are
  verified only at send time. When coverage is partial (`complete=false`), a
  session that was not captured can sit between two sessions that look
  directly linked, so an `observed` link and the `parent`/`children` lists
  can be incomplete or wrong; read the coverage line first.
- `unknown`: attribution or a live row is missing; the reason says why.
- `ambiguous`: the snapshot cannot select one answer; the reason says why.

Each session row carries a `state` from the same words (`observed`,
`unknown` or `ambiguous`) for how that session's own interface was attributed;
its `reason` says why when it is not `observed`.

## 3. Output

The header shows `as_of` (with age in text; `(age unknown)` when `as_of` cannot
be parsed or is in the future) and coverage. Read the coverage line first.
Partial coverage
prints `PARTIAL (complete=false)` with its reason, so stale or partial data
never looks complete. Text output escapes control characters. `--json=false` is
accepted.

JSON carries `version`, `server`, `as_of`, `coverage`, `authorizes_send` (always
false), `note` (the observed-is-not-verified statement), `sessions[]` and
`links[]`. In `sessions[]`, `parent` and `children` are native session IDs, such
as `$0`, and list only `observed` edges. `unknown` and `ambiguous` parent edges
appear only in `links[]`, with their state and reason. In `links[]`, `from`,
`to` and `session` are names, not IDs; match a link to a session through its
`name`.

## 4. Follow-up

Not implemented: per-link send-time verification, the `LinkVerifier` seam in
internal/workspace/team_graph.go, planned with #1080 (Postman: contacts list
drops a child). Errors print `unavailable: <reason>` (or JSON status
unavailable) and exit nonzero.
