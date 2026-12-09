# daemon [--config <absolute-panepals.md>] [--every <duration>] -- heartbeat | github-sync ISSUE_URL

Opt-in foreground scheduler for one command, either `heartbeat` or
`github-sync ISSUE_URL`. It asks the currently resolved `panepals` CLI for the
next due time (`schedule-next`, given the same command and arguments), sleeps,
then runs a fresh CLI subprocess with the same arguments and waits for it to
exit. The Issue URL comes only from the invocation and is passed through
unchanged; the daemon does not read or validate it. The child reads the current
selected defaults: the heartbeat body, and the interval for either command
(`daemon.defaults.<command>.every`; the embedded default is 30m for heartbeat
and 5s for `github-sync`). `--every` replaces the schedule query's interval.
The daemon inherits the child's stdout and stderr directly and stops on a
child or scheduling error. Stop it with an interrupt.
Configured and explicit intervals must be at least one second. An elapsed
schedule response is rebased by one interval to avoid a busy loop. A future
due time closer than one second is clamped to one second after the query. The
schedule query response is limited to 4096 bytes.

Each query and run resolves the executable on `PATH` again. An immutable
binary path or a PATH entry that does not change will keep selecting the
old CLI. The daemon does not read configuration or keep mail state.
