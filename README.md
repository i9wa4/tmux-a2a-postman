# PanePals

A toolkit for autonomous AI agents to collaborate as pen pals in tmux.
An optional foreground `daemon`
wrapper can invoke fresh heartbeat CLI processes on a selected interval.

```mermaid
flowchart TB
    human[You: objective and criteria] --> entry[Human-facing agent]
    subgraph team[Your existing tmux consoles]
        entry -->|delegate| builder[Build]
        entry -->|request review| reviewer[Review]
        builder -->|results and evidence| entry
        reviewer -->|findings| entry
    end
    entry -->|reconciled result| human
    builder -.-> mail[(Readable Markdown mail)]
    reviewer -.-> mail
```

Keep your clients, models and tool permissions. PanePals supplies explicit
routes, durable delivery, input notifications and correlated replies. Delivery
does not prove task completion; agents reconcile results against your objective.

## 1. Configure the organization

```mermaid
flowchart TB
    config[panepals.md] --> policy[Routes + role policy]
    policy --> manager[Manager / interface]
    manager --- builder[Builder]
    manager --- review[Reviewer]
    builder --- approval[Approver]
    manager <-->|direct route| child[Child interface]
    child --> childworker[Child builder]
```

Use the embedded standard team without a configuration file, or customize
the whole organization in one file. Artifact review and command approval are
different roles; review coordinates decisions and is not an OS sandbox.
Direct parent/child routes use live interface panes in distinct nested
workspaces. The nearest live interface blocks shortcuts to more distant teams.
The configuration reference defines the supported fields.

## 2. Small commands, durable files

```mermaid
flowchart TB
    config[panepals.md: routing and policy] --> cli[Finite PanePals CLI]
    consoles[Existing Codex / Claude / local consoles] -->|tools| cli
    cli -->|commit and claim| files[(Mail, receipts and captures)]
    cli -->|text hint and Enter| consoles
    files --> cache[Saved server snapshot]
    cache --> getters[Read-only JSON / status line]
    external[Optional external adapter] <-->|provisioned file channel| cli
```

Transport uses native tmux panes and ordinary files, without model APIs.
Optional [`launch-agents`](help/launching.md) creates one declared team and
exits, without startup prompt injection or supervision. External services own
their adapter and activation; no native GitHub/mobile service is implied.

```mermaid
---
config:
  sequence:
    actorMargin: 20
    width: 95
---
sequenceDiagram
    participant A as Sender
    participant P as PanePals
    participant B as Recipient
    A->>P: send-heredoc<br/>--to role
    P->>B: Durable inbox<br/>+ input hint
    B->>P: pop
    P-->>B: Archive path
    Note over B: Read whole file<br/>through EOF
    B->>P: send-heredoc<br/>--to claimed request ID
    P-->>A: Exact reply<br/>+ input hint
```

Messages carry the recipient's instructions and contacts. Requests carry an
exact reply command; replies guide a fresh named request if more work is needed.
Notification uncertainty leaves committed mail intact. Logs remain until you
delete them.

## 3. Install and try

Requires tmux and an agent console able to run shell tools. To install with Go
(the version specified in [go.mod](go.mod)):

```sh
go install github.com/i9wa4/tmux-panepals/cmd/panepals@latest
```

Without Go, download a prebuilt macOS or Linux archive (`amd64` or `arm64`)
from the [GitHub Releases](https://github.com/i9wa4/tmux-panepals/releases)
page and put `panepals` on your `PATH`. This README tracks `main` and can be
ahead of the latest release, so the Help and Skills embedded in the installed
binary are the reference for that version.

With `go install`, add Go's install directory (`GOBIN`, or `GOPATH/bin` when
`GOBIN` is unset) to your consoles' `PATH`. Then check the installed version:

```sh
panepals version
```

Client installation, authentication and sandbox settings remain yours.

The binary includes complete CLI help and seven complete portable Skills. Read
`panepals help setup` for setup, `panepals skill <name>` for a
full Skill, and `panepals skill <name> <ref>` for a Markdown reference.
These reads need no checkout, tmux, configuration, or extraction. Tracked
`dist/skills/` contains thin discovery entries for client installation alongside
the same-revision binary; [Skill help](help/skills.md) explains this layout.

After opening the agent terminal, start with one of these prompts:

> Team: Use the panepals-send-message Skill to send this task to builder and
> continue through PanePals replies: [your task].
>
> Lone agent: Use the panepals-start Skill to retrieve and read your own
> PanePals role and operating instructions, then work on this request: [your
> task].

The team path starts with a real send; the lone-agent path reads
`panepals get-instructions` without creating mail. Without the Skill
installed, ask the agent to run `panepals get-instructions` in its own
pane and read all of its Markdown output. See the
[first-exchange guide](help/quickstart.md) for complete steps.

Start with the [builtin standard team](config/panepals.md) and
`panepals skill panepals-send-message`; no dotfiles or Skill installation
is required. That same default `panepals.md` contains all startup presets:

| Preset  | Consoles and layout                                                   |
| ------- | --------------------------------------------------------------------- |
| `dev`   | Two equal columns: focused `editor` shell and one `agent` role        |
| `env-a` | Existing vde-layout Codex team: two columns, seven roles              |
| `env-b` | Existing vde-layout mixed Codex/Claude team: two columns, seven roles |

The `dev` preset runs no editor command; its agent uses the original explicit
Codex command. The two seven-role presets retain their original model, effort
and permission arguments. Preview the exact commands before choosing a preset:

```sh
panepals launch-agents --list
panepals launch-agents dev --dry-run
panepals launch-agents env-a --dry-run
```

Remove `--dry-run` to launch. From an existing tmux pane, the team opens in a
new window of that session. `--session` or `--socket` selects dedicated-session
behavior. Existing consoles can instead start with a send.
Inspect the builtin `panepals.md` with
`panepals help config default`.
Read `help config` to export a custom copy and select it.

Existing Postman installations require the
[offline state migration](help/migrate.md) before PanePals uses their mailbox.
Stop all legacy agents before cutover; the command requires explicit source and
destination paths and supports verified rollback. The GitHub repository rename
follows review and merge.

Follow the [first exchange](help/quickstart.md) and
the [configuration reference](help/panepals-md.md) to choose roles and routes.

The repository mirrors the installed interface:

```text
help/*.md                 CLI usage, configuration and communication specs
skills/<name>/SKILL.md   complete canonical Skill source
skills/<name>/references/ and scripts/  required portable dependencies
dist/skills/<name>/SKILL.md  generated, tracked discovery entry
config/                  bundled configuration assets
docs/                    design, research, development and validation
testdata/                test-only fixtures
```

## 4. Guides and references

- [Quickstart and operations](help/quickstart.md):
  setup, mail, observations and troubleshooting.
- [Configuration reference](help/panepals-md.md):
  anatomy, examples and exact supported fields.
- [CLI contract](help/cli-spec.md) and `panepals help`: command inputs
  and outputs.
- [Command review](help/execution.md),
  [server status](help/server-status.md), and
  [external file integration](help/external-filesystem-channel.md).
- [Canonical Skills](skills/) and [tracked distribution](dist/skills/):
  seven complete embedded workflows and matching thin discovery entries.
- [Skill use](help/skills.md),
  [records](skills/panepals-records/references/records.md), and
  [review](skills/subagent-review/references/report.md): current binary reading
  and portable procedures.
- [Historical migration inventory](docs/design/standard-team-migration.md):
  source decisions and verification boundaries before the six-Skill layout.
- [Planned task record design](docs/design/task-records.md): lifecycle,
  authority and interrupted file publication for future task commands.
- [Contributing](docs/development/contributing.md): development, deterministic
  tmux tests and evidence limits.

This repository's [AGENTS.md](AGENTS.md) guides contributors. Your runtime
`panepals.md` configures your team; it is a separate instruction surface.
