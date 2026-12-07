# get-instructions — read your own Postman role

```sh
tmux-a2a-postman get-instructions [--config /absolute/path/to/postman.md]
```

Run this in your own configured tmux pane when working alone, or when you need
to check your current role. Read the complete Markdown on stdout before acting
on a separate user request. The command selects the same explicit, inherited or
builtin-default `postman.md` as mail commands and verifies the native caller,
session, pane and configured role. Unresolved or ambiguous identity and invalid
configuration fail explicitly.

The output names the selected configuration, session, role and policy identity.
It includes the shared contract, selected Skill catalog, only the caller's role
instructions, and configured contacts. Contacts are possible routes, not proof
that peers are live or that a send is authorized. The output contains no sender,
message ID, reply target, approval or task. It does not restore a conversation.

The caller's identity is the native pane environment (`TMUX` and `TMUX_PANE`).
An unset, malformed, nonexistent or foreign-server pane is refused with no
output and no saved state. The view grants no authority and is not secret.

This is a read-only Markdown command: it does not create a mailbox, claim mail,
send a notification, launch agents or change saved state. To start a
conversation with another configured agent, use the existing
`postman-send-message` Skill and `send-heredoc`; the recipient gets its
instructions with the real mail archive.
