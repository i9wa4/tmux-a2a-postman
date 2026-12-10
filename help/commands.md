# Commands

launch-agents <preset>: optional one-shot dedicated team creation.

```sh
--list and --dry-run are inert; see help launch-agents.
```

channel-sync: bounded external inbox intake and report/decision catch-up.
github-sync <ISSUE_URL>: one bounded pass between a GitHub Issue's comments and
the external channel; see help github-sync.
channel-report-heredoc --to <external-POP'd-id> --state <done|blocked|pending>:

```sh
heredoc stdin; pending additionally requires --scope <action-context-SHA256>.
```

refresh-status: finite whole-server collection; busy skips immediately.
get-status: cached server JSON; no command-specific options or positional
arguments. get-status-oneline: read-only operator overview; no command-specific
arguments. pop: no command-specific options or positional arguments.
send-heredoc --to <node|session:interface|POP'd-id[,POP'd-id...]>: heredoc stdin.
heartbeat: send one verified interface request from literal heredoc or selected
default. schedule-next heartbeat: query the current CLI's selected heartbeat
interval as JSON. daemon [--every <duration>] -- heartbeat: optional foreground
fresh-CLI loop. rebuild-trays: person-run repair of the reply trays; no
arguments. execute-heredoc --reason <why>: heredoc stdin, child streams and
final JSON on stderr. approve-execution --to <one-POP'd-execution-request-id>
--reason <why>. decline-execution --to <one-POP'd-execution-request-id> --reason
<why>. skill [<name> [reference]]: browse embedded Skills or read an entry or
reference; see help skill. resources: materialize bundled offline helpers; see
help resources.

Common: --config <absolute-panepals.md>, --help. Duplicate options fail.
Status commands accept --config for compatibility only; they never read it.
help [topic] and version are information-only. See help <command> for results.
