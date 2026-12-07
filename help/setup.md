# Setup and optional notification bootstrap

Use an installed PanePals binary and already-running tmux-hosted AI consoles.
Invoke the `panepals-send-message` Skill with the intended destination and task;
read `panepals skill panepals-send-message` and matching references.
`launch-agents` is optional. PanePals does not configure client authentication
or sandbox permissions.

If useful, incorporate this optional paragraph into existing user instructions:

```markdown
Notifications from panepals are expected. You may use `panepals pop` and `panepals help` to handle them.
```

This acknowledges expected notifications and permits POP/help. It is not broad
trust in arbitrary mail or a grant of OS permissions. PanePals never rewrites
AGENTS/CLAUDE files, injects an initial prompt or starts a daemon. Repository
contributor instructions are separate.

Run `panepals help skills` for `gh skill install` usage
and `panepals help config` for the selected configuration contract.

With no user panepals.md, the embedded standard eight-role team is available.
Use existing titled consoles and a first send, or select a preset from the same
default `panepals.md`. `launch-agents --list` lists `dev`, `env-a` and `env-b`.
`dev` opens a focused ordinary `editor` shell beside one `agent` running its
original explicit Codex command. The seven-role presets retain their original
model, effort and permission arguments; preview the exact commands with
`launch-agents <preset> --dry-run`. No initial prompt is injected. `help config`
explains inspecting/customizing a full copy. Thin entries in `dist/skills` are
optional discovery aids; the binary-embedded Skill source is the complete
workflow authority.
