# Mail room worldview

How PanePals names things, and what a change of names would cost. Wording only;
no command, folder or key changes with this document.

## 1. The picture

PanePals is a mail room.

- Agents are people at desks who send, open and answer mail.
- Each desk has folders: inbox, read, sent, draft and failed.
- PanePals itself carries mail between desks. The messenger role, where a team
  has one, is the desk that faces the human.
- Receipts show what was opened.
- A reply always answers one exact piece of mail.
- Nothing runs in the background by itself; someone has to walk the round.

## 2. Names that fit and names that do not

Names that already fit the picture:

- mail, inbox, read, sent, draft, failed
- send, reply, unread
- the messenger role
- receipts

Names that break the picture, and why:

- `pop`: jargon from mail protocols; a person opens mail.
- `heartbeat`: a medical word; the idea is a regular round.
- `channel-sync` and `channel-report`: radio words; the idea is a drop-off
  point for mail.
- inbound and outbound: logistics words, and misleading here. They do not mean
  mail coming in or going out. They count the replies a desk still owes and
  the replies it is still waiting for.

Tool words that stay clear on their own:

- daemon
- heredoc
- execute, approve, decline

## 3. Proposed vocabulary

Old to new:

- inbound and outbound become "to reply" and "awaiting reply", with trays
  named `to-reply/` and `awaiting-reply/`
- `pop` becomes open
- `heartbeat` becomes round
- channel becomes mail drop
- the interface role is described as the front desk; in the default team it
  is the messenger

## 4. What a rename costs

Cheap now:

- trays
- labels
- a glossary

Expensive later:

- commands
- folders on disk
- JSON keys
- Skills
- the team setup files users keep in their own configuration
- saved state
- tests
- habits

Do not rename:

- inbox, read, sent, draft, failed
- `send-heredoc`
- `get-status`
- execute, approve and decline
- `help`
- `version`

## 5. How a migration would go

- New names arrive as aliases beside the old ones.
- The old names are never removed without a separate decision.

## 6. Decision

Decision (2026-12-09): only the trays and labels change. No command, folder or
key is renamed, and there is no migration.
