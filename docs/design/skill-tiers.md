# Skill tiers

Every Skill is embedded in the `panepals` binary and readable with
`panepals skill <name>`. A tier says how central a Skill is; it never changes
what the binary embeds. The tier of each Skill is set in
[skills/tiers.json](../../skills/tiers.json), and a Go test fails if a Skill has
no tier. `panepals skill` with no name lists every Skill with its tier.

optional = not installed by default; always embedded and readable with
`panepals skill <name>`.

The default [panepals.md](../../config/panepals.md) uses `subagent-review`,
`development-workflow` and `stay-lazy`, and each mention there says how to read
the Skill.

`dist/skills/` stays flat, one thin entry per Skill. The generator also writes
`dist/skill-lists/core.txt` and `dist/skill-lists/optional.txt`, one Skill name
per line, so an installer can take a tier at a time. `--check` rejects stale
lists.

## 1. Core

- `panepals-send-message`: send, reply to and wait for PanePals messages.
- `panepals-records`: keep task records and shared decisions, and recall earlier
  work.

## 2. Optional

- `subagent-review`: coordinate delegated reviews through subagents.
- `development-workflow`: plan, implement and verify software changes.
- `stay-lazy`: the plain-language working style, citing PRs and issues by URL.
- `git-github-operations`: branches, worktrees, commits, issues and pull
  requests.
- `create-pr-review-comment`: draft Japanese GitHub review comments for a pull
  request.
