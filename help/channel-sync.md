# channel-sync [--config <absolute-postman.md>]

Bounded foreground intake and catch-up for the explicitly configured external
filesystem binding. Requires its exact native TMUX socket/TMUX_PANE and
workspace/session/interface match.
Reads inbox and read archives, recovers durable mail, atomically publishes
reports to outbox and returns pending exact decision filenames. Uses ordinary
POP and the shared generic tmux notification lock. No daemon, watcher or empty
POP polling.

JSON success/as_of/display_as_of/channel/reason. display_as_of shows the same
instant in the machine-local timezone with a numeric UTC offset; as_of remains
canonical UTC. accepted identifies durable mail;
notification is terminal input evidence only. published means local
availability, not human receipt. more=true requires another foreground scan
after draining accepted mail. Partial results remain durable on error; retry the
same identities unchanged. See
`tmux-a2a-postman help external-filesystem-channel` for provisioning and
recovery.
