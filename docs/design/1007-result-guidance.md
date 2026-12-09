# Result guidance

This document describes the `instruction` text that a command result carries
after an operation. It records what the code does at the head of
<https://github.com/i9wa4/tmux-panepals/pull/1132> (commit 9637a47b). It adds no
behaviour. Refs <https://github.com/i9wa4/tmux-panepals/issues/1007>

## 1. Problem

- An agent that has just sent, popped or executed something needs to know the
  next permitted step: more unread mail to pop, a reply it still owes, or
  nothing but waiting.
- The counts are already in `self`, but a bare count does not say what to do.
- The alternative is more standing rules in the team configuration. Those rules
  are read once, long before the result, and they grow without bound.
- A short `instruction` field in the result puts the advice where it is used.
  It is generated from the same snapshot as the counts, so the two cannot
  disagree.
- The text is advice only: it starts no work, sends no mail, sets no timer.

## 2. Rules

The rules live in one pure function, `resultGuidance`
(`internal/cli/result_guidance.go:12`). Its inputs are the caller's `self`
summary, the operation name, whether it succeeded, whether a POP claimed mail,
any text already in the field, and two flags from the external channel.

- **Existing text first.** Text already in the field is kept as the first part
  (`result_guidance.go:14`). Parts are joined with one space (`:41`).
- **Unread.** A known count above zero adds a pop instruction (`:20`).
  - After a POP that claimed mail: it names the remaining count, says to read
    and handle this archive first, and to pop again only while the latest
    result reports a positive count (`:22`).
  - After any other operation: it says to run `panepals pop`, read the complete
    archive through EOF and follow that archive's response contract (`:24`).
  - Both end with: stop on zero, unknown or an empty POP, and do not poll an
    empty inbox.
- **Inbound (to reply).** A known count above zero adds the required-response
  text (`:27`). It lists the contracts by kind of request: a substantive exact
  reply or a concrete blocker for ordinary requests, `approve-execution` or
  `decline-execution` for typed requests, and the report or decision procedure
  for external requests. It says to keep long work pending until there is
  evidence, and not to send an ACK or invent completion to clear the count.
- **Outbound (awaiting reply).** A known count above zero adds the waiting text
  (`:36`) only when all of these hold: the POP is not suppressed, unread is
  known and zero, inbound is known and zero, and there is no external pending or
  more work. It says to wait for a genuine reply, and not to resend, ask for
  status or poll to clear the count.
- **Zero.** Zero counts add nothing. Zero mail obligations is not evidence that
  the original task is done, so no "all clear" text exists.
- **Unknown.** A nil count adds nothing and blocks any advice that depends on
  it. For example, the outbound text needs unread and inbound to be known.
- **Mixed states.** Unread with inbound gives both texts. The waiting text
  appears only when nothing else is owed, so a caller with unread mail is never
  told to wait.
- **External pending.** When the channel result lists pending decisions, the
  text points to the exact channel decision procedure and says that a pending
  report is not an ordinary reply or an approval (`:30`).
- **Channel more.** After a successful `channel-sync` that reports more work,
  the text says to handle accepted mail, then run `panepals channel-sync` once
  for the next bounded scan and reassess (`:33`).

## 3. Wording

- Name the field that holds the count, for example `self.unread_count`, so the
  reader can check the number.
- Name the exact command in backticks when one is allowed.
- Use short imperative sentences; do not repeat whole workflows or syntax.
- Say what not to do where a loop is the risk: no polling, no ACK, no resend,
  no invented completion.

## 4. Invariants

- **No advice from unknown counts.** Every rule tests for a non-nil count
  first. The test "unknown counts" expects no text at all
  (`result_guidance_test.go:83`), and "unknown inbound prevents wait" expects
  no waiting text (`:90`).
- **A failed or empty POP never says "pop again".** `suppressNextPop`
  (`result_guidance.go:19`) is true for a POP that failed or claimed nothing. It
  hides the unread and outbound texts, and still allows the inbound text
  because a reply obligation is real whatever the inbox looks like now
  (`result_guidance_test.go:27`, `:34`, `:41`).
- **The field is optional.** `Instruction` is tagged `omitempty` in the mail and
  execution results (`mail_commands.go:31`, `execution_commands.go:33`). The
  channel results set `instruction` only when the text is not empty
  (`external_commands.go:39`, `:103`).
- **No JSON break.** The text is a string inside the one result object. No
  second document, footer or banner is added, and no existing field changes.
- **It never overrides a warning.** For mail, the existing field text is kept
  first (`mail_commands.go:64`), and the POP read instruction is set before
  guidance runs (`:120`). Uncertain-send and failure information lives in
  other fields (`reason`, `recovery_message_id`), which guidance does not touch.
  The test "uncertain send still permits own mail" expects no "resend" and no
  "retry delivery" (`result_guidance_test.go:97`). For `execute-heredoc` the
  field has no earlier writer, so guidance sets it alone
  (`execution_commands.go:70`); the execution outcome stays in `executed`,
  `exit_code`, `approval` and `reason`, and the child's streams are unchanged.

## 5. What stays open in the issue

Tracked in <https://github.com/i9wa4/tmux-panepals/issues/1007>:

- Whether real agents follow the text is not measured. Presence of the text
  does not prove behaviour. Effectiveness is tracked separately.
- Guidance at notification time belongs to a separate issue. The two must agree
  on reply semantics and stay testable apart.
- A count cannot say which request is owed. The text sends the reader to the
  claimed archives and their own response contracts.
- Draft and failed counts stay facts for diagnosis. No retry or delete advice
  is generated from them.
- Command coverage and the intended exclusions (help, version, Skill reads,
  cached status readers) belong to the CLI contract, not here.

## 6. Relation to the trays

<https://github.com/i9wa4/tmux-panepals/pull/1207> changes where the counts come
from, not what they mean.

- `inbound_count` ("to reply") and `outbound_count` ("awaiting reply") keep
  their keys. After the tray change they come from two small folders of slips
  plus the inbox, instead of a scan of all archived mail.
- To reply still includes reply-required mail that is unread, so the inbound
  text keeps saying "including unread requests". Awaiting reply still excludes
  a request whose answer already sits in the inbox.
- The guidance reads the existing keys, not the new keys that the trays design
  proposes for send and POP output (their names are fixed when the trays are
  built).
- The prose uses the key names. Moving it to the "to reply" and "awaiting
  reply" labels is a possible later change, not part of this document.
- Until the trays are filled, a request that was open before the upgrade is not
  counted, so the inbound text can be missing for it. The person-run
  `rebuild-trays` repair (proposed name) fills them.
