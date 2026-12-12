# Recovery after a restart

Answer "what was I doing, what changed, and what would prove this is done?"
without the old conversation.

1. Resolve `"$LOGBOOK_ROOT"` as in the bootstrap. If it is missing, the work is
   in `tasks.md`; use the records Skill.
2. List your assigned tasks that are not Done, and the submissions that wait for
   you as acceptor: tasks In Review whose latest `review/<task-id>/<n>` tag has
   no decision tag. Use `backlog task list --plain` (checked with Backlog.md
   1.57.4 via the pinned nix run) and
   `git -C "$LOGBOOK_ROOT" tag --list 'review/*'`.
3. For each, read the task in full, its parent and dependency tasks, the latest
   human correction recorded in it, the acceptance criteria, the notes on
   decisions and failed attempts, and the next action.
4. Check `git -C "$LOGBOOK_ROOT" status --porcelain` for an interrupted write
   before continuing.
5. List outstanding PanePals replies separately; the Logbook does not replace
   mail. A missed notification is recovered from the tags, not from memory.
6. Review child deliverables before accepting an integrated parent outcome.

Recall of earlier mail stays read-only and belongs to the records Skill.
