# Review loop

The reviewer must see the original agreement and one task's changes without
unrelated work on the same board. Local Git history provides the snapshots.
Names below are a proposal from the design issue's open question; they are not
yet exercised.

- Assign: save request A, constraints, criteria, owner and acceptor. The
  reviewer sees the original agreement.
- Work: commit as often as useful. The board is shared, so it also shows
  unrelated tasks.
- Submit n: create the annotated tag `review/<task-id>/<n>` on the commit that
  holds the evidence and sets status In Review. The reviewer sees A to this tag
  for this task only.
- Return n: record the reason, unmet criteria and next action in the task,
  create the tag `decision/<task-id>/<n>-return` and set status In Progress.
- Accept n: on the commit that sets Done and writes the final summary, create
  the tag `decision/<task-id>/<n>-accept`. The reviewer sees the accepted
  revision and rationale.

Submit n pins the submission. The tag message names the task ID, the
assignee, the acceptor and the commit of request A. The notice to the acceptor
goes through PanePals and carries the tag name; the notice is not the record.

Show the reviewer, for one task path only:

```sh
git -C "$LOGBOOK_ROOT" diff <A> review/<task-id>/<n> -- "<task file>"
git -C "$LOGBOOK_ROOT" diff review/<task-id>/<n-1> review/<task-id>/<n> -- "<task file>"
```

with the original criteria beside it, the exact artifact revision, reproduction
steps and observed results. A checked box alone is insufficient. After a
rename, follow the file with `git log --follow` and compare with `-M`; do not
assume the path is unchanged.

## 1. Acceptance

Accept only when all hold; otherwise reject the decision and say which failed:

- The acceptor differs from the assignee and is the one named on the task.
- `review/<task-id>/<n>` is the latest submission and has no return decision.
- The task's assignee and criteria are the same as at that tag. Commits that
  touch other tasks do not matter.
- The task file has no edits since the tag
  (`git diff --quiet <tag> HEAD -- "<task file>"`).
- The evidence in the final summary was reproduced, not just read.

Record the decision and set Done in one commit, then tag it. An existing tag
name is never moved: a repeated or delayed decision for submission 1 after a
return or a resubmission fails because its binding no longer matches. Keep
cancellation distinct from acceptance, and keep earlier decisions readable
after a reopen: reopening adds a new submission number, it does not delete
tags.
