# Role review route: manual check

The offline trigger evals only compare a prompt's wording with a Skill's
description. They cannot test that a bound `coordinator` or `builder` sends a
review to `review-lead` instead of launching native reviewers. Check that by
hand when `skills/subagent-review` or the coordinator review rule changes.

## 1. Steps

1. Start the built-in team with `coordinator` and `review-lead` bound.
2. In the `coordinator` pane, type a command whose Skill delegates to
   `subagent-review`, for example a personal review Skill that says "use
   `subagent-review`", and ask it to review a small pull request.
3. Watch the pane and the mailboxes.

## 2. Expected outcome

- The `coordinator` runs `panepals send-heredoc --to review-lead` with the
  review brief.
- No native reviewer subagents are launched in the `coordinator` pane.
- `review-lead` receives the brief and coordinates the native subagents.
- With no `review-lead` in the team, the `coordinator` requests review through
  the verified parent interface, or reports the concrete blocker if there is
  none.
