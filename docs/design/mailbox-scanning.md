# Mailbox scanning: today and proposed design

This document describes what status and the per-operation summaries read
today, why that is costly, and a design that never reads the files in `read/`
and `sent/`. Section 2 describes the code at commit `93f83eec`; line numbers
refer to that commit and drift as the code changes, so the function names are
the stable reference.

Decided on 2026-12-09:

- all five counts (unread, inbound, outbound, draft, failed) stay in the send
  and POP output, and the status refresh after each send and POP stays;
- no command reads every file of `read/` or `sent/`;
- the last POP time comes from the directory time of `read/` (option C);
- there is no recent-time window: it was never adopted and is not part of this
  design.

Also decided on 2026-12-09: the two trays of slips, named `to-reply/` and
`awaiting-reply/` (section 6.2), and that they start empty (section 6.2.5).

Option D, the reuse of unchanged mailboxes, was approved earlier and dropped
(the maintainer, 2026-12-09) after the trays were decided, because counting an
unchanged mailbox is already a few tiny listings.

## 1. Problem

Status and the per-operation summaries read mailbox files, and the cost grows
with the age of the mail, not with its current activity. On one development
machine a single status refresh walks 21 workspaces and 82 role mailboxes
holding about 16,800 files (message files plus POP receipts) inside a 2 s total
budget. One send returned `context deadline exceeded` with every count `null`.
The file counts and the figure of about 0.8 s per 10,000 files were measured by
the maintainer on that machine; this document does not re-measure them.

Goals:

- no command reads every file of `read/` or `sent/`;
- keep what agents rely on, including all five counts;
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

- `refresh-status`: `RunWorkspaceRefreshStatus`
  (`cli/status_commands.go:104-108`), then `RefreshServerStatus`
  (`workspace/status_refresh.go:108`), then `aggregateStatus` (`:293`).
- `pop`: `RunWorkspacePop` (`cli/mail_commands.go:84-106`), then `finishMail`
  (`:37-56`): the refresh, then the self count.
- `send-heredoc`: `RunWorkspaceSendHeredoc` (`mail_commands.go:167-276`), then
  `finishMail`.
- `heartbeat`: `RunWorkspaceHeartbeat` (`cli/heartbeat_commands.go:20-24`,
  `:65`), then `finishMail`. The daemon has no direct call; it runs
  `heartbeat` as a child process.
- `approve-execution`, `decline-execution`: `runExecutionDecision`
  (`cli/execution_commands.go:233`, `:291`), then `finishMail`.
- `execute-heredoc`: its own copy of the same two steps
  (`execution_commands.go:54-75`).
- `channel-sync`, `channel-report-heredoc`:
  `defer c.refreshStatusAfterOperation()` (`cli/external_commands.go:54`,
  `:106`).
- `get-status`, `get-status-oneline`: read only the saved snapshot
  (`status_commands.go:46-50`, `:62-66`); no mailbox access.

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

- `workspace/external.go:143` (`externalReports`): the interface node's whole
  `sent/`; called by every `channel-sync` (`:250`) and every
  `channel-report-heredoc` (`:548`).
- `external.go:254`: the external transport role's whole `sent/`; one message
  per accepted channel input, so it grows with channel traffic; called by every
  `channel-sync`.
- `external.go:408`: the same role's whole `sent/`; called by each decision
  answer, to check the decision was not answered before.
- `external.go:607` (`externalTerminalReferences`): the interface node's whole
  `read/` (and `inbox/` at `:598`); called by every terminal channel report.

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
section 5.1.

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

- `unread_count` is used: the POP instruction text says to keep popping while
  it is positive (`cli/mail_commands.go:69-70`, `help/pop.md:27-31`,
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

The maintainer decided on 2026-12-09 to keep all five counts, so the design
below has to produce them without scanning `read/` or `sent/`.

## 5. Options

Each option says what it does, its advantage and drawback, and what this
document does with it.

- **A. Remove the per-operation self counts except unread.** A send or POP
  result keeps `unread_count` only. For: removes the scan that failed; nothing
  outside tests and Help reads the others. Against: output shape change; an
  agent that wants those counts must call `get-status`. Status: not done
  (2026-12-09). The maintainer wants the counts kept.
- **B. Drop or defer the per-operation refresh.** Send, POP and the others stop
  calling `refreshStatusAfterOperation`. For: removes the whole-machine pass
  from every command. Against: status gets staler, and nothing refreshes it
  without a scheduler. Status: not done (2026-12-09). The refresh stays.
- **C. Directory time for the last POP time.** One `stat` of `read/` instead of
  opening every receipt. For: exact on the measured machine; zero file opens.
  Against: copying files into or out of `read/` also changes it, and a coarse
  clock tick can merge two writes. Status: decided.
- **D. Reuse unchanged mailboxes by directory time.** Keep per mailbox the
  directory times of `read/` and `sent/` and the open requests found then. For:
  an unchanged mailbox costs two `stat` calls. Against: when a mailbox changes,
  the open requests can be found again only by reading `read/` and `sent/`,
  which this design forbids, unless the trays (K) supply them.
  Status: approved earlier, dropped (the maintainer, 2026-12-09) after the
  trays were decided, because counting an unchanged mailbox is already a few
  tiny listings.
- **E. A recent window.** Read only `read/` and `sent/` files newer than some
  length of time. Against: an open request older than the window would silently
  stop counting. Status: dropped. It was never adopted.
- **F. Index file.** A single per-mailbox file of open requests. For: cheap
  exact answer. Against: one file rewritten on every change, a second source of
  truth, crash and repair rules. Status: not done; the trays below
  keep the same facts as many tiny files, which needs no read-modify-write.
- **G. Counters.** Increment counts on send, claim and reply. Against: same
  drift risk as F, and every writer must update them atomically. Status: not
  done.
- **H. Background refresh.** One scheduled process scans; commands read the
  snapshot. Against: a resident or scheduled process the default design avoids;
  stale between runs. Status: not done.
- **I. Carry forward the last counts for unreached panes.** Show the last known
  counts marked stale instead of `null`. For: a full table under a tight
  budget. Against: stale numbers look like facts; it changes what `null` means.
  Status: not done.
- **J. Stale-first walk order.** Visit the mailboxes with the oldest result
  first. For: the panes that lost out last time are served first. Against: needs
  a per-mailbox record of when it was last computed, and the order changes
  between runs. Status: not done.
- **K. Trays of slips.** Two small folders per mailbox hold one empty marker per
  open obligation (section 6.2). For: exact counts with one listing of two small
  folders and no scan of `read/` or `sent/`. Against: every send and claim must
  update them, and mail moved by hand or written by an older binary drifts until
  a person repairs it. Status: decided (2026-12-09), with the trays starting
  empty.

### 5.1. Options for the external-channel full reads

None of these is adopted here; they belong to the separate follow-up.

- **X1. A per-binding record of report and answered-decision IDs.** Catch-up
  and decision checks stop reading `sent/`. Against: new durable state beside
  the mail, which must be repaired from sent mail after a crash.
- **X2. Catch-up from the `outbox/` names.** List the retained
  `outbox/<id>.md` files instead of reading sent mail. For: names only; the
  outbox already is the retained export. Against: the outbox is a
  consumer-visible directory, so hand edits or removals change recovery.
- **X3. A recent window by ID time.** Against: an old report would not be
  re-exported and an old decision could be answered again, which the channel
  promises not to allow.
- **X4. Raise the 2048 cap.** A one-line change, but the cost still grows with
  history; it only moves the failure.

## 6. Design

### 6.1. Decided

- **Last POP time:** the modification time of `read/` (one `stat`), reported
  only if `read/` has an entry. POP receipts are no longer opened for status.
- **What status reads:** `inbox/`, `draft/` and `failed/` in full, the `read/`
  directory time, and nothing else from `read/` and `sent/`: no file is opened
  and no directory is listed.
- **Kept:** all five counts in send and POP output, and the refresh after each
  send and POP.

Until the markers of 6.2 exist, the inbound and outbound counts have no source
that avoids `read/` and `sent/`. The code change that follows this document
takes them from the trays and the inbox, and until the trays exist a count that
cannot be known is reported as `null` with a reason, never as `0`.

### 6.2. Trays of slips (decided)

Each role mailbox gets two trays beside `inbox/`, `read/` and `sent/`. Mail
never moves into them; they hold only empty slips.

- `to-reply/`: one slip for each mail the role must answer.
- `awaiting-reply/`: one slip for each request the role sent and has not had
  answered.

These names are decided (2026-12-09). The people-facing labels are "to reply"
and "awaiting reply" instead of inbound and outbound; section 6.4 has the
glossary.

A slip is an empty file named by the message ID, so it cannot disagree with the
mail it points to by content. The mail picture: the first folder is the pile of
letters on my desk that I still have to answer; the second is the list of
letters I sent and am waiting to hear back on.

Naming notes:

- "Pending" is avoided because the bridge uses it for a decision state;
  "outbox" is avoided because mail applications use it for mail not yet sent;
  "inbound" and "outbound" stay only as the existing JSON keys.
- Counts are shown in prose as "to reply" and "awaiting reply". The existing
  keys `inbound_count` and `outbound_count` keep their values for compatibility;
  new keys sit beside them (names fixed when the trays are built), and removing
  the old keys is a later, separate decision.
- Searched `origin/main` for `to-reply`, `awaiting-reply` and `awaiting` as
  names: none is used. Ordinary prose "to
  reply" appears in `help/send-heredoc.md:19` and
  `skills/panepals-send-message/references/sending.md:33`.

#### 6.2.1. When slips change

- A POP (claim) of a reply-required mail creates its slip in `to-reply/`.
- Sending a reply removes the slips of the mails it answers (one for a plain
  reply; up to 16 for a combined reply) from the sender's `to-reply/`.
- Sending a request creates its slip in the sender's `awaiting-reply/`.
- A POP of a mail that answers requests removes those slips from
  `awaiting-reply/`.

Both points already exist and are journaled. Every local send ends in
`Mail.publish` (`workspace/mail.go:529-559`) after `begin`/`beginStaged`
(`mail.go:359-387`), covering ordinary send and reply (`sendWithKind`
`mail.go:293-352`, `SendReply` `replies.go:135-173`), heartbeat
(`heartbeat_commands.go:58-65`), execution requests and decisions
(`execution_decision.go:130`), external intake (`external.go:428`),
`channel-report-heredoc` (`external.go:578`) and the planned remote messages.
Cross-session sends use `cross_send` and `finishCross` (`cross_mail.go:122`,
`:227`) on the sender's side. Every claim goes through `Mail.archive`
(`mail.go:617-690`), from `Mail.Claim` (`mail.go:600`) and the execution answer
claim (`execution.go:344`).

`github-sync` does not bypass the slips: it writes only channel inbox files and
reads reports, and its comments enter the mailboxes through the `channel-sync`
intake (`external.go:428`), which is one of the paths above.

#### 6.2.2. Count time

- To reply = the slips in `to-reply/` plus reply-required mail
  still in
  `inbox/` (read in full anyway).
- Awaiting reply = the slips in `awaiting-reply/`, minus those already
  answered by a reply still unclaimed in `inbox/` (matched by the IDs in its
  reply fields).
- Cost: one listing of two small folders, plus the existing reads of `inbox/`,
  `draft/` and `failed/`.

The matching rule is the existing one: an answer carries `ReplyTo` or `Replies`
from a claimed source, so deleting by ID is the same as `exactAnswer`
(`state.go:179-192`). External terminal reports carry `Replies`, so only done
and blocked reports close an obligation, as today; pending reports and remote
conversation messages carry none and stay open.

#### 6.2.3. Crash safety

Slip creation and removal are the last steps of `publish` and `archive`. They
are idempotent (create if absent, remove if present). The send and claim
journals stay until `finish` completes (`mail.go:479-484`) and `recover`
replays unfinished entries (`mail.go:389+`), so a crash at any point leaves the
old state, replayed, or the new one. A failed delivery goes to `failed/`
(`mail.go:454-456`) and creates no slip, because the slip is created only after
the sent archive. Slips are written with `O_EXCL` or temp-and-rename, and the
directory is synced as elsewhere.

#### 6.2.4. Drift and repair

Slips can disagree with the mail when mail is moved by hand, or when an older
binary sends or POPs without touching them: an old reply leaves a stale
`to-reply/` slip (a count too high), and an old POP creates none (a count too
low). Repair is an explicit command that a person runs. Proposed name:
`panepals rebuild-trays` (proposed; the maintainer may rename it). It is the
only code that reads `read/` and `sent/`: it lists them once for the caller's
mailbox and rewrites the two trays so that they match the mail, adding missing
slips and removing stale ones. Nothing runs it automatically and the daemon
never does; the status refresh never calls it. Help describes it. It rebuilds
from the mail, not from the day of the upgrade, so when a person runs it, the
old unanswered requests that the empty start left out (6.2.5) are added too.

#### 6.2.5. First run: the trays start empty (decided)

Decided (the maintainer, 2026-12-09): the trays start empty. No scan runs.
Requests that were open before the upgrade are not counted until they are
answered; a late answer removes nothing, because removal is idempotent. Counts
are too low for a while and then become right by themselves. A person who wants
the old requests counted runs the repair command of 6.2.4 once.

Not chosen: filling the trays once automatically (a full read of `read/` and
`sent/` per mailbox), and dropping the inbound and outbound counts.

#### 6.2.6. Reuse of unchanged mailboxes

Approved earlier, dropped (the maintainer, 2026-12-09) after the trays were
decided, because counting an unchanged mailbox is already a few tiny listings.
With the trays, listing two small folders is already cheap, and without them a
changed mailbox could not be recounted without reading `read/` and `sent/`.

### 6.3. Per-command reads, before and after

One line per command. "Before" is today's code; "after" assumes the proposal in
6.2 and the decisions in 6.1. Numbers: 82 role mailboxes, about 16,800 files and
about 0.8 s per 10,000 files are the maintainer's measurements on one machine;
seconds written "computed" are only those two numbers multiplied; "measured in
the code change" means not yet measured. The refresh step reads every mailbox of
every workspace on the server.

- `send-heredoc`: before, the refresh step reads all five folders of all 82
  mailboxes (about 16,800 files, about 1.3 s computed) and then every file of
  the caller's own mailbox; after, the refresh reads `inbox/`, `draft/` and
  `failed/` of each mailbox, lists the two slip folders, and does one `stat` of
  `read/`, and the own count does the same for the caller only; seconds
  measured in the code change. A send also checks the new ID with one `Lstat`
  per box of every role (no file read), unchanged.
- `pop`: same as `send-heredoc`, and the claim reads the inbox names (at most
  1024) and the one claimed file, unchanged; the claim also creates or removes
  slips.
- `heartbeat` (the daemon runs it): same as `send-heredoc`.
- `approve-execution`, `decline-execution`: same as `send-heredoc`; the
  execution decision also reads the caller's inbox names once
  (`execution.go:305`), unchanged.
- `execute-heredoc`: same as `send-heredoc`.
- `refresh-status`: before, all five folders of all 82 mailboxes (about 16,800
  files, about 1.3 s computed); after, the same reads as the refresh step above,
  with no file opened in `read/` or `sent/`; seconds measured in the code
  change.
- `get-status`: reads no mailbox file, before and after.
- `get-status-oneline`: reads no mailbox file, before and after.
- `channel-sync`: the refresh step as above, and in addition the whole `sent/`
  of the interface node and of the external transport role and the channel
  directories (section 2.4); unchanged, and it fails past 2048 entries.
- `channel-report-heredoc`: the refresh step as above, the interface node's
  whole `sent/` and, for a terminal report, its whole `read/` (section 2.4);
  unchanged, and it fails past 2048 entries.
- `github-sync` (planned bridge slice,
  <https://github.com/i9wa4/tmux-panepals/pull/1208>): writes only channel
  inbox files and reads reports, so it opens no agent mailbox itself; the
  comments it brings enter the mailboxes through the `channel-sync` intake, so
  they follow that command's reads; unchanged.
- Remote messages of the planned bridge slice C: the same as `send-heredoc`, and
  each message adds one file to the interface node's `sent/`, which the channel
  reads of section 2.4 then read.

### 6.4. Naming

Decision (2026-12-09): the two trays are `to-reply/` and `awaiting-reply/`.
People-facing labels are "to reply" and "awaiting reply".

Mail-room glossary:

- mail: one message file, with a sender, a recipient and a body, named by its
  message ID.
- inbox: mail that has arrived and has not been opened yet (unread).
- read: mail that has been opened, which is claimed with a POP; the opened copy
  and its receipt stay here.
- sent: a copy of each mail I sent.
- draft: mail staged for sending whose delivery or saving is not complete.
- failed: mail whose delivery is confirmed not to have happened, kept with its
  reason.
- to-reply: a tray of slips, for mail I still have to answer.
- awaiting-reply: a tray of slips, for my requests still waiting for an answer.

A note for later, not to be built here (no command or folder renames and no
migration):

- Already one mail-room picture: mail, inbox, read, sent, draft, failed, send,
  reply, unread, the messenger role and receipts.
- Where the picture breaks: pop (mail-protocol jargon), heartbeat (medical),
  channel-sync and channel-report (radio), and inbound and outbound (logistics,
  and misleading).
- Possible later aliases: pop to open, heartbeat to round, channel to mail
  drop, and the interface role described as the front desk.
- Cost: renaming commands, folders or JSON keys touches Skills, the dotfiles
  config, saved state, tests and habits, and would need a migration with the old
  names kept as aliases. Not planned.

## 7. What is not done

- Reading or listing `read/` and `sent/` for status, in any form, including a
  recent window (option E), and any recount of a changed mailbox that reads
  them (option D without markers).
- Carrying stale counts forward for panes the budget did not reach (option I).
- Changing the walk order, for example stale-first (option J). Under a tight
  budget the highest session IDs still become unknown first; cheaper mailboxes
  move that point far down the list but do not change the order.
- Removing the self counts or the per-operation refresh (options A and B).
- An index file, counters or a background refresher (options F, G, H).
- The external-channel full reads in section 2.4 and their 2048-entry failure,
  including the cost the GitHub bridge inherits. They need their own design
  (section 5.1).
- Reading POP receipts for status; the last POP time no longer needs them.

## 8. Verification plan

- Unit tests with a counted open hook and a directory-listing hook: status
  opens no message file and lists no directory in `read/` and `sent/`; old
  files written as unreadable content prove it.
- POP time equals the `read/` directory time, and is `null` for an empty
  `read/`; a damaged receipt changes nothing.
- Until the markers land, inbound and outbound are `null` with a reason, and a
  test pins that they are never `0`.
- For the markers, if adopted: create and removal at send, POP and combined
  reply; replay after a crash at each journal step; failed delivery creates no
  slip; an unclaimed answer in `inbox/` closes a `awaiting-reply/` slip at count
  time; the repair command rebuilds the folders from `read/` and `sent/`.
- Measurement, in the code change, not here: `send-heredoc`, `pop` and
  `refresh-status` timed five or more times each, main's binary against the
  branch binary, on a copy of the state tree, reporting the median and range.
