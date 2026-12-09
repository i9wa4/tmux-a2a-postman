# Mailbox scanning: today and proposed design

This is a **proposal**. Nothing described under "Proposed design" is
implemented. Section 2 describes the code at commit `93f83eec`; line numbers
refer to that commit and drift as the code changes, so the function names are
the stable reference.

## 1. Problem

Status and per-operation summaries read mailbox files, and the cost grows with
the age of the mail, not with its current activity. On one development machine
a single status refresh walks 21 workspaces and 82 role mailboxes holding
about 16,800 files (message files plus POP receipts; the counts were taken by
the maintainer and are not re-measured here) inside a 2 s total budget. One
send returned `context deadline exceeded` with every count `null`.

Goals of this design:

- no command reads every file of `read/` or `sent/`;
- keep what agents rely on (the remaining-unread count after a POP);
- state plainly what is lost.

## 2. What is scanned today

### 2.1. One function reads every box

`nodeSummary` (`internal/workspace/summary.go:190`) lists and opens every file
of `inbox/`, `read/`, `sent/`, `draft/` and `failed/` for one role (loop
`:205`, `readBoxEntries` call `:210`, at most 16,384 names per box,
`statusEntries` `:41-64`). Inbound and outbound counts come from matching every
received request against every sent reply and the reverse (`:230-292`). It is
the only status reader of `read/` and `sent/`, and it has two callers:

- `Mail.Summaries` (`summary.go:298-323`, reached through `Mail.Summary`,
  `:325-328`): the "self" count of one role;
- `aggregateStatus` (`internal/workspace/status_scope.go:248`): once per
  registered role pane of every workspace.

### 2.2. Entry points

| Command                                  | Chain to `nodeSummary`                                                                                                                                |
| ---------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| `refresh-status`                         | `RunWorkspaceRefreshStatus` (`cli/status_commands.go:104-108`), `RefreshServerStatus` (`workspace/status_refresh.go:108`), `aggregateStatus` (`:293`) |
| `pop`                                    | `RunWorkspacePop` (`cli/mail_commands.go:84-106`), `finishMail` (`:37-56`): refresh, then self count                                                  |
| `send-heredoc`                           | `RunWorkspaceSendHeredoc` (`mail_commands.go:167-276`), `finishMail`                                                                                  |
| `heartbeat`                              | `RunWorkspaceHeartbeat` (`cli/heartbeat_commands.go:20-24`, `:65`), `finishMail`                                                                      |
| `approve-execution`, `decline-execution` | `runExecutionDecision` (`cli/execution_commands.go:233`, `:291`), `finishMail`                                                                        |
| `execute-heredoc`                        | own copy of the same two steps (`execution_commands.go:54-75`)                                                                                        |
| `channel-sync`, `channel-report-heredoc` | `defer c.refreshStatusAfterOperation()` (`cli/external_commands.go:54`, `:106`)                                                                       |
| `get-status`, `get-status-oneline`       | read only the saved snapshot (`status_commands.go:46-50`, `:62-66`); no mailbox access                                                                |
| daemon                                   | no direct call; it runs `heartbeat` as a child process                                                                                                |

### 2.3. Main finding

Every state-changing command above does two full scans:

1. `finishMail` calls `refreshStatusAfterOperation`
   (`status_commands.go:129-150`), which runs `RefreshServerStatus`, which in
   turn runs `nodeSummary` for every role mailbox of every workspace;
2. then, under a fresh 2 s timeout created after the refresh
   (`mail_commands.go:48-51`), it runs `Summary` for the caller's own mailbox.

So one send or POP costs a whole-machine aggregation plus a full read of the
caller's own mailbox. The second step is the one that returned null counts.

### 2.4. Full reads outside status (external channel)

These read all of `sent/` or `read/` through `readSummaryBox`
(`summary.go:32-34`). The transport scan caps a directory at 2048 entries
(`state.go:162-168`), so each of them **fails** once the box holds more,
instead of reading part of it.

| Where                                            | What it reads                                                                                                         | Called by                                                               |
| ------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- |
| `workspace/external.go:143` (`externalReports`)  | the interface node's whole `sent/`                                                                                    | every `channel-sync` (`:250`) and `channel-report-heredoc` (`:548`)     |
| `external.go:254`                                | the external transport role's whole `sent/`; one message per accepted channel input, so it grows with channel traffic | every `channel-sync`                                                    |
| `external.go:408`                                | the same role's whole `sent/`                                                                                         | each decision answer (checks that the decision was not answered before) |
| `external.go:607` (`externalTerminalReferences`) | the interface node's whole `read/`; `inbox/` at `:598`                                                                | every terminal channel report                                           |

Why they read everything: catch-up re-exports every retained report and lets
consumers deduplicate by message ID; a decision answer is checked against every
earlier answer; a terminal report closes all claimed messages of one exchange;
and exactly-once recovery uses the sent mail as the record of what was accepted
(`help/external-filesystem-channel.md`, sections 4 and 6). Nothing is pruned
automatically, so these boxes only grow.

**Known limit.** The planned GitHub bridge
(<https://github.com/i9wa4/tmux-panepals/issues/1076>) synchronises Issue
comments through this channel, so a long-running binding inherits both the
per-run cost and the 2048-entry failure. The bridge's behaviour does not change
with this document. The code fix is a separate follow-up; its options are in
section 5.2.

### 2.5. Not full reads

Reply-source checks and notification read named files only
(`replies.go:74-86`, `mail.go:306-311`, `notification.go:56-61`,
`cross_mail.go:68`, `execution_decision.go:212`, `staging.go:189-197`).
`mailIdentityExists` (`message_identity_availability.go:48-90`) lists role
directories and does one `Lstat` per box. The claim path reads `inbox/` only.

## 3. When the 2 s budget runs out

- Budget: `StatusRefreshBudget = 2 s` (`status_cache.go:23`), started at
  function entry (`status_refresh.go:110`). Work stops 900 ms earlier
  (`:101`, `:115`) to leave time for the closing native check and
  publication; captures stop 250 ms earlier still (`:102`, `:242`).
- Captures run first (oldest or never-captured first, at most 64:
  `:221-251`; reuse if younger than 30 s: `:208-214`). Mail aggregation gets
  the time that is left.
- Walk order: sessions by numeric tmux session ID, windows by index, panes by
  position (`:467-486`). `aggregateStatus` builds one group per session and
  workspace in first-seen order and processes the groups strictly one after
  another (`status_scope.go:154-168`). There is no deadline check between
  groups and no ordering by staleness or size.
- Unreached groups: the attribution step fails on the expired context
  (`status_scope.go:274`), so panes get a reason such as
  `configuration attribution unavailable: context deadline exceeded`, or a
  node row with `saved binding/configuration has not been revalidated`
  (`status_refresh.go:188-192`). Every count is `null`; earlier counts are not
  carried forward. They are counted in `unknown_nodes` (`:299-304`).
- A role cut off in the middle keeps the boxes it finished (box order is
  inbox, read, sent, draft, failed) and loses the rest; inbound and outbound
  need all of inbox, read and sent.
- Result: the groups at the end of the walk, that is the highest session IDs,
  become unknown first. The snapshot is still published as `partial` unless the
  whole 2 s has expired.

## 4. Who uses the "self" counts of send and pop

Searched code, Skills, configuration text, Help, scripts and tests.

- `unread_count` is used: the POP instruction text says to keep popping while it
  is positive (`cli/mail_commands.go:69-70`, `help/pop.md:27-31`,
  `help/cli-spec.md:248-253`), and three validation scripts read it from send
  and POP results (`scripts/validation/launch_recipient.py:57`,
  `notification_recipient.py:92`,
  `recursive_team/notification_recipient.py:591`).
- `inbound_count`, `outbound_count`, `draft_count` and `failed_count` in a send
  or POP result are not read by any agent Skill, configuration text, the
  daemon, heartbeat or script. `get-status-oneline` uses them, but from the
  saved snapshot, not from a send or POP result (`cli/status_oneline.go:17-25`).
- They appear in Help (`help/cli-spec.md:121-136` and the examples near
  `:674-857`, `help/get-status.md:16`) and in tests:
  `internal/app/workspace_no_daemon_e2e_process_test.go:22,34,41,46`,
  `internal/app/workspace_protocol_process_test.go:115` (key list),
  `internal/app/workspace_status_process_test.go:38,57,61` (these read the
  saved status, not a self count), `internal/workspace/state_test.go:37`,
  `internal/workspace/external_test.go:296` and
  `internal/workspace/summary_contract_test.go`.

## 5. Options

The last column says what this document does with each option.

| Option                                                | Effect                                                                                                                                                  | For                                                                                                                        | Against                                                                                                                        | In this design                        |
| ----------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------- |
| A. Remove the per-operation self counts except unread | A send or POP result keeps `unread_count`; inbound, outbound, draft and failed leave the result                                                         | Removes the scan that failed; nothing outside tests and Help reads them                                                    | Output shape change; an agent that wants those counts must call `get-status`                                                   | proposal for the maintainer to decide |
| B. Drop or defer the per-operation refresh            | Send, POP and the others stop calling `refreshStatusAfterOperation`; refresh runs from `heartbeat`/daemon, or in a cheap mode                           | Removes the whole-machine pass from every command                                                                          | Status gets staler; without a scheduler nothing refreshes it; capture times lag                                                | proposal for the maintainer to decide |
| C. Directory time for the last POP time               | One `stat` of `read/` instead of opening every receipt                                                                                                  | Exact on the measured machine; zero file opens                                                                             | Time becomes a property of the directory: copying or restoring files can move it, and a coarse clock tick can merge two writes | adopted                               |
| D. Reuse unchanged mailboxes by `mtime`               | Keep in the saved status, per mailbox, the `mtime` of `read/` and `sent/` plus the facts of the still-open requests; unchanged mailbox: zero file opens | Most mailboxes cost two `stat` calls and the always-read small boxes                                                       | A new optional field in the saved status; needs the racy-timestamp rule and an expiry (below)                                  | adopted                               |
| E. Recent window                                      | Open only files of `read/` and `sent/` whose message ID timestamp is inside a window (6 h, one named constant)                                          | Cost bounded by recent activity                                                                                            | An open request older than the window no longer counts                                                                         | adopted                               |
| F. Index file                                         | Maintain a small per-mailbox index of open requests                                                                                                     | Cheap exact answer                                                                                                         | A second source of truth that can disagree with the files; crash and repair rules; new durable state                           | not done                              |
| G. Counters                                           | Increment counts on send, claim and reply                                                                                                               | Constant cost                                                                                                              | Same drift risk as F; every writer path must update them atomically                                                            | not done                              |
| H. Background refresh                                 | Only one scheduled process scans; commands read the snapshot                                                                                            | Commands never wait                                                                                                        | A resident or scheduled process the default design avoids; stale between runs                                                  | not done                              |
| I. Carry forward the last counts for unreached panes  | Show the last known counts marked stale instead of `null`                                                                                               | A full table under a tight budget                                                                                          | Stale numbers look like facts; changes what `null` means                                                                       | not done                              |
| J. Stale-first walk order                             | Visit mailboxes with the oldest observation (or the most change) first                                                                                  | The panes that lost out last time are served first, so unknown rows rotate instead of always being the highest session IDs | Needs a per-mailbox "last computed" record; order changes between runs, which makes output harder to compare                   | not done                              |

### 5.1. Option D in detail

- Where: on each pane's status row in `status.json`, a new optional field
  (omitted when absent), not part of the public get-status fields.
- Content: `read/` and `sent/` `mtime` in nanoseconds, `computed_at`, the
  window length, `expires_at`, and the reply-matching fields of the open
  inbound and open outbound requests only (ID, input request ID, sender,
  recipient, sessions, reply references, reply flag). Tens of rows, not mailbox
  history.
- Why facts and not two numbers: the inbox is always read, and an unclaimed
  reply there can close a cached open outbound request, while an unclaimed
  request there adds to inbound. The final counts combine the cached facts with
  the fresh inbox through the existing matching code.
- Reuse rule: use the cache only if both `mtime` values are equal to the stored
  ones and the stored values are older than `computed_at` by at least 1 s (the
  racy-timestamp rule used by Git: a value that close to the computation could
  hide a second change in the same clock tick, so re-read once).
- `mtime` granularity: nanoseconds on macOS (APFS); nanosecond fields on Linux
  file systems, but the kernel clock advances in ticks of a few milliseconds.
  Messages are created by atomic rename and never edited in place, so each
  change alters the directory time.
- Invalidation: either `mtime` differs; `expires_at` has passed (an open
  request ages out of the window without any file change); the window length
  differs; the cache version is unknown or malformed; the pane identity differs
  from the prior snapshot (already required by `status_refresh.go:188-192`);
  any read error or expired deadline (an unknown result is never cached).
- Old binaries: a reader that rejects unknown fields must be checked before the
  field is added (`decodeStatus`, `status_cache.go:177`); if it does, the status
  version is bumped.

### 5.2. Options for the external-channel full reads

None of these is adopted here; they belong to the separate follow-up.

| Option                                                     | Effect                                                                                   | For                                                   | Against                                                                                                                     |
| ---------------------------------------------------------- | ---------------------------------------------------------------------------------------- | ----------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| X1. Per-binding record of report and answered-decision IDs | Keep a small file in the external root listing report IDs and decisions already answered | Catch-up and decision checks stop reading `sent/`     | New durable state beside the mail; must be repaired from sent mail after a crash                                            |
| X2. Catch-up from `outbox/` names                          | List the retained `outbox/<id>.md` files instead of reading sent mail                    | Names only; the outbox already is the retained export | The outbox is a consumer-visible directory; hand edits or removals change recovery                                          |
| X3. Recent window by ID timestamp                          | Read only reports inside a window                                                        | Same bound as option E                                | An old report would not be re-exported and an old decision could be answered again, which the channel promises not to allow |
| X4. Raise the 2048 cap                                     | Allow larger boxes                                                                       | One-line change                                       | Cost still grows with history; only moves the failure                                                                       |

## 6. Proposed design

### 6.1. Adopted: bound the scan (options C, D, E)

- **Per mailbox for status:** `inbox/`, `draft/` and `failed/` are read in
  full. The last POP time is the `mtime` of `read/` (reported only if `read/`
  has an entry). `read/` and `sent/` are opened only when the cache above
  cannot be reused, and then only the files inside the window.
- **Documented loss:** an open request older than the window no longer appears
  in inbound or outbound counts. `help/cli-spec.md` states the window and the
  `mtime`-based POP time.

### 6.2. Proposals for the maintainer to decide (options A and B)

These change command behaviour, so they are not part of the bounding change
unless the maintainer accepts them.

- **A. Remove the inbound, outbound, draft and failed self counts from send and
  POP results.** The result keeps `unread_count`, computed from the names in
  `inbox/`; the POP guidance (`continue while positive`) is unchanged. Usage
  check: section 4. What would break: the tests and Help named in section 4
  (`internal/app/workspace_no_daemon_e2e_process_test.go:22,34,41,46`,
  `internal/app/workspace_protocol_process_test.go:115`,
  `internal/workspace/state_test.go:37`,
  `internal/workspace/external_test.go:296`,
  `internal/workspace/summary_contract_test.go`, `help/cli-spec.md:121-136` and
  its examples); no Skill, configuration text, script, daemon or heartbeat
  reads them.
- **B. Remove or defer the per-operation refresh** (`finishMail`,
  `execute-heredoc`, the channel commands). With C, D and E the refresh costs
  two `stat` calls per mailbox plus the small always-read boxes, so removing it
  mainly saves the native capture work and the 2 s budget share. What would
  break or change: capture times and status freshness after an operation;
  readers of the saved status that assume a refresh ran
  (`scripts/validation/notification-smoke.py:512`,
  `internal/app/workspace_status_process_test.go`). Recommendation: measure
  after C, D and E are in, and decide with numbers.

### 6.3. Expected cost per command (file opens in `read/` and `sent/`)

| Command                                                                                                                         | Today                                    | With C, D, E                                                | With A and B also      |
| ------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------- | ----------------------------------------------------------- | ---------------------- |
| `refresh-status`                                                                                                                | every file of every role mailbox         | 0 for unchanged mailboxes; window files for changed ones    | same                   |
| `send-heredoc`, `pop`, `heartbeat`, `approve-execution`, `decline-execution`, `execute-heredoc`, channel commands: refresh step | same as `refresh-status`                 | same as `refresh-status`                                    | none (no refresh)      |
| the same commands: own count                                                                                                    | every file of the caller's mailbox       | window files of the caller's mailbox, or 0 on a valid cache | none; inbox names only |
| `get-status`, `get-status-oneline`                                                                                              | none                                     | none                                                        | none                   |
| external channel commands (section 2.4)                                                                                         | whole `sent/` or `read/`; fail past 2048 | unchanged                                                   | unchanged              |

## 7. What is not done

- Carrying stale counts forward for panes the budget did not reach (option I).
- Changing the walk order, for example stale-first (option J). Under a tight
  budget the highest session IDs still become unknown first; reuse of unchanged
  mailboxes moves that point far down the list but does not change the order.
- An index file, counters or a background refresher (options F, G, H).
- The external-channel full reads in section 2.4 and their 2048-entry failure,
  including the cost the GitHub bridge inherits. They need their own design
  (section 5.2); a window there could re-export or re-answer less than the
  channel promises.
- Reading `pop` receipts for status; the last POP time no longer needs them.

## 8. Verification plan

- Unit tests with a counted open hook: an unchanged mailbox opens 0 message
  files; a changed one opens only files inside the window; old files written
  as unreadable content prove they were not opened.
- Window boundary tests with an injected clock (exactly at the cutoff, one tick
  older), inbox always read, legacy IDs without a timestamp skipped, expiry
  invalidation, the racy-timestamp case, POP time equal to the `read/`
  `mtime` and `null` for an empty `read/`.
- A many-mailbox test that bounds the number of file opens, not wall-clock time.
- Measurement (not part of the tests): run `refresh-status` before and after
  against a copy of the state tree, several runs each, and report the median,
  the file and mailbox counts, and whether any pane is still `unknown` under
  the 2 s budget.
