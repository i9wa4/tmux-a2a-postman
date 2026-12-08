# `panepals migrate`

Use this command only after every legacy agent, daemon, tmux session, and
in-flight CLI process has stopped. It reads the named legacy state and config,
copies and validates the mailbox and decision records in a private staging tree,
writes a provenance manifest, makes the old state read-only, then publishes the
new state. It never operates on the current runtime implicitly.

```sh
panepals migrate --apply \
  --legacy-state "$HOME/.local/state/tmux-a2a-postman" \
  --state "$HOME/.local/state/panepals" \
  --legacy-config "$HOME/.config/tmux-a2a-postman/postman.md" \
  --config "$HOME/.config/panepals/panepals.md"
```

The migration preserves message IDs, sender body and recipient context bytes,
POP receipts, pending approvals, and reply correlation. It maps role metadata,
topology declarations, and paths to PanePals names. Freeform configuration
prose, commands, URLs, and Skill paths retain their original text. Before
starting new agents, review and update any old executable names and Skill paths
in the migrated config. The built-in `preset-p` and `preset-w` launch names
become `env-a` and `env-b`; custom preset keys are user data and need manual
review rather than an automatic rewrite. Legacy
status registrations retain fingerprints for the old role graph. The
migrated tree omits these records; passive status attribution becomes available
after a normal verified PanePals operation registers the new topology. The
original registrations remain in the frozen legacy source.

The old state remains on disk as a read-only recovery source. Review
`migration.json` and validate the new installation before starting agents.

If no new activity occurred after cutover, run the same command with
`--rollback` in place of `--apply`. Rollback verifies the state and config
hashes, freezes the new state, invalidates its activation marker, removes the
migration-created config, and restores the old tree's original modes. A
preexisting matching config is retained. If data changed,
reconcile it manually before rollback; the command refuses to discard activity.
