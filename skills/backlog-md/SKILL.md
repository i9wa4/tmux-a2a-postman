---
name: backlog-md
license: MIT
description: |
  USE FOR: Recording, delegating, recovering and reviewing assigned work on
  the local Backlog.md Logbook, including human corrections, submissions,
  returns and acceptance.
  DO NOT USE FOR: Mail intake, mailbox status, or work that keeps its record
  in `tasks.md`.
---

# Backlog.md Logbook

One local Git repository holds the Logbook for one trust boundary: one `main`
branch, one working tree, one board of Backlog.md task files. No per-task
clones, branches or worktrees, and no network, credentials, GitHub Issues, PRs
or daemon on the internal loop. Link project Issues and PRs from tasks.

Existing `tasks.md` records stay authoritative until a verified migration. Do
not keep a second registry for the same work.

Read [bootstrap](references/bootstrap.md) before the first use or when the
Logbook is missing. Read [review](references/review-loop.md) to submit, return
or accept. Read [safeguards](references/safeguards.md) before any mutation, and
[recovery](references/recovery.md) after a restart or a missed notification.

Rules:

- Keep one task per independently assigned outcome. Use stable scope/role
  assignees, parent and dependency IDs, criteria, decisions and next action.
  The acceptor is named on the task and differs from the assignee.
- Record each human request and correction in the task, with its time and
  words, instead of rewriting the original agreement. A changed criterion
  invalidates an earlier submission.
- Mutate only through `scripts/logbook-lock` with explicit paths. Never commit
  unrelated edits. Resolve the root once and use `git -C "$LOGBOOK_ROOT"`;
  set `BACKLOG_CWD` only for Backlog.md calls.
- Board status is a view, not proof. A checked box, a status edit or a
  notification cannot accept work; only a recorded decision bound to a
  submission can.
- A task decision does not authorize execution or discharge unrelated mail.
  Notify through PanePals; the Logbook is not a mailbox.
- Report any guarantee this Skill cannot enforce instead of relaxing it.

Get the helper path from `panepals resources` when needed.
