# Safeguards

## 1. Short shared lock

Prose cannot prevent races between sessions. Run every ID allocation, revision
check, Backlog.md mutation, path validation and commit under one short lock:

```sh
<resources>/skills/backlog-md/scripts/logbook-lock "$LOGBOOK_ROOT" -- <command> [args...]
```

The helper takes an exclusive kernel lock (`flock`, through `perl`) on a file
inside the repository's Git directory, refuses a root that is not its own
repository top level, exports `BACKLOG_CWD` to the command and runs it. The
lock is released when the helper exits, including a crash or `kill -9`; there
is no lock file to clean up. Without `perl` it stops with an error and has no
fallback. Keep the command short; do not hold the lock while waiting for people
or mail. It waits up to `LOGBOOK_LOCK_TIMEOUT` seconds (default 30) and then
exits 75. It does not make direct CLI or Web UI edits, or shared
operating-system credentials, safe.

## 2. Scoped commits

- Name the paths you changed and commit only those:
  `git -C "$LOGBOOK_ROOT" add -- <paths>` then
  `git -C "$LOGBOOK_ROOT" commit -m "<message>" -- <paths>`.
- Never `add -A`, `commit -a` or a bare commit. Unrelated edits stay uncommitted
  for their owner.
- Before the commit, check `git -C "$LOGBOOK_ROOT" status --porcelain`. A path
  you did not touch, an unfinished merge or a stray lock means an interrupted or
  out-of-band edit: stop and report it instead of continuing.

## 3. Revision binding

A decision names the task, the submission number and the tag. Compare them with
the current state under the lock. A stale or duplicate decision after an edit,
return, reassignment or reopen is rejected. Unrelated commits do not invalidate
a submission.

## 4. Interrupted writes

After an interruption, rerun the same step only after `git status --porcelain`
shows what is half done. Finish or revert your own paths; do not repeat a
mutation that already committed. A tag that exists must not be recreated.

## 5. Limits

This Skill and its one helper do not prove who wrote a commit, stop a user with
file access from editing records, or make parallel writers on different
machines safe. If the helper itself is killed while its command runs, the lock
is released and the command continues unlocked. State these limits when
reporting.
