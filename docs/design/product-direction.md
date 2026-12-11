# Product direction

Postman coordinates agents using readable durable mail and short foreground
commands. A sender owns publication and a bounded notification attempt; the
recipient owns POP, full reading and response. No permanent Postman process,
daemon startup, RPC, retry queue or implicit task scheduler is required.

The [architecture](file-first-architecture.md) owns storage/identity contracts.
[Notification](notification.md) owns recipient activation, and
[command approvals](../../help/execution.md) owns the bounded approval wrapper.
Keep one canonical contract rather than parallel operational workflows.

The typical usage is hierarchical: one PanePals session per directory level,
for example one each for `~/ghq/github.com`, `~/ghq/github.com/i9wa4` and
`~/ghq/github.com/i9wa4/dotfiles`. A higher session sends its requests to the
interface of a lower session; the nearest live interface receives them, and
replies return along the same route. A single session in one directory is the
smallest case of this model, not the usual one, so a design that reads well only
for one session is incomplete. [panepals.md format](../../help/panepals-md.md)
section 5 defines the routes.

[Agent Runtime Feature Differences](agent-runtime-feature-differences.md)
records which behavior belongs to panepals and which behavior belongs
to Claude Code or Codex CLI. Future observers are a separate decision.
