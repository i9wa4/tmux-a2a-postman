# Bootstrap and scope

Every Backlog.md command and setting below was checked with Backlog.md 1.57.4
via the pinned nix run, in a throwaway folder outside every repository. Confirm
with `backlog --version`, and with `backlog <command> --help` before relying on
a flag.

## 1. Resolve the root once

Use the existing Logbook root (`POSTMAN_LOGBOOK_ROOT`, then `MKMD_BASE_DIR`,
then `${XDG_STATE_HOME:-$HOME/.local/state}/panepals/%logbook`) and keep the
Backlog.md Logbook in its own directory below it, for example
`"$LOGBOOK_ROOT"` set to `<logbook root>/backlog`. The path must be absolute.
Directory ancestry helps locate sessions but grants no authority. Do not
depend on ghq.

The directory must be new or empty. Create it, then check that it is not inside
another repository, before `git init`:

```sh
mkdir -p "$LOGBOOK_ROOT"
git -C "$LOGBOOK_ROOT" rev-parse --show-toplevel
```

On first use the second command must FAIL ("not a git repository"). If it
succeeds, stop: either the directory is already this Logbook (its top level is
`"$LOGBOOK_ROOT"` itself; skip initialization, see the next section) or it is
inside another repository and must not be used. In the second case remove the
empty directories you just created, deepest first, with `rmdir` (it refuses a
non-empty one). Never initialize or commit in an enclosing project repository.

## 2. Initialize on first use only

Backlog.md steps (checked with Backlog.md 1.57.4 via the pinned nix run):

```sh
git -C "$LOGBOOK_ROOT" init -b main
BACKLOG_CWD="$LOGBOOK_ROOT" backlog init Logbook --defaults \
  --integration-mode none --check-branches false --include-remote false \
  --auto-open-browser false
```

Keep the generated `backlog/config.yml` and set the values below. The default of
Backlog.md 1.57.4 has no `In Review` status, so this step adds it; the other
values were already the defaults.

```yaml
statuses: ["To Do", "In Progress", "In Review", "Done"]
default_status: "To Do"
auto_commit: false
remote_operations: false
check_active_branches: false
filesystem_only: false
```

Commit the initial configuration locally, with explicit paths. On a rerun, if
`"$LOGBOOK_ROOT"` already is its own repository root with this configuration,
change nothing; preserve existing settings and report any difference instead of
overwriting it. Copy default policy or a sanitized config template only when
the corresponding file is absent.

## 3. Keep private data private

Generic team policy and a sanitized template may live in public dotfiles.
Actual records, evidence, identities and remote configuration stay private. A
remote backup, if any, is user-managed and never on the write path.

## 4. Scope

Agents stay in their source checkout. Set `BACKLOG_CWD` for Skill operations
only, and address Git with `git -C "$LOGBOOK_ROOT"`. One Logbook is shared
across tmux sessions, roles and project worktrees; one agent may own several
tasks.
