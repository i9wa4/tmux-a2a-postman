# Recipient Markdown compatibility

The maintainer requested restoring the daemon-era generated message context,
including its reader instructions, while retaining the current daemonless CLI.
Startup-only persona delivery does not replace per-message context.

## 1. Historical reference

The reference is the shipped v0.9.5 behavior, especially:

- [default draft and footer](https://github.com/i9wa4/tmux-a2a-postman/blob/v0.9.5/internal/config/postman.default.toml)
- [common/role and recipient contacts](https://github.com/i9wa4/tmux-panepals/blob/v0.9.5/internal/envelope/envelope.go)
- [ordinary-send rendering and literal body boundary](https://github.com/i9wa4/tmux-panepals/blob/v0.9.5/internal/cli/send_message.go)
- [configured skill catalog](https://github.com/i9wa4/tmux-panepals/blob/v0.9.5/internal/config/skill_catalog.go)
- [catalog insertion into common_template](https://github.com/i9wa4/tmux-panepals/blob/v0.9.5/internal/config/markdown.go)

| Historical content                                          | Current rendering contract                                                                                                                                                               |
| ----------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Sender, recipient, session, time and message ID             | Retain immutable UTC machine metadata and a readable message header with local time and numeric offset                                                                                   |
| common_template followed by the selected recipient template | Include the complete configured policy on every generated mail, including replies                                                                                                        |
| Available Skills from ordinary skill_path entries           | Include configured paths and ordered name/description bullets; read applicable skills before acting                                                                                      |
| You can talk to and role summaries                          | Use the recipient's routes and verified direct interfaces; label a containing interface `parent` and contained interfaces `child`; first nonempty role line, at most 120 runes as before |
| Quoted-heredoc reply example                                | Use the actual claimed message ID and current --to syntax                                                                                                                                |
| Required reply/completion guidance                          | Distinguish transport reply requirements from substantive task acceptance                                                                                                                |
| Configured message_footer                                   | Preserve applicable configured guidance with safe current substitutions                                                                                                                  |
| Sender Message and visible separator                        | Keep the sender-authored UTF-8 bytes exactly, including headings, fences, dollar signs, comments and trailing newlines                                                                   |
| POP read-body instruction                                   | Put an explicit full-file instruction in POP JSON whenever it returns an archive path                                                                                                    |

The visible `Timestamp` and a configured `{timestamp}` footer are local-time
presentations of the mail's validated `created_at`, with a numeric UTC offset.
They can accompany a UTC message ID such as
`m-20261101T053000.000000000Z-Ab12Cd` without changing that ID or its archive
path. During a repeated wall hour, `2026-11-01T01:30:00-04:00` and
`2026-11-01T01:30:00-05:00` are distinct instants. The immutable metadata,
reply target and path remain canonical; readers must not derive ordering or
identity from the displayed local date.

If the stored `created_at` is empty, the visible `Timestamp` reads
`unavailable`. If it is present but not a valid RFC 3339 timestamp, it reads
`invalid timestamp`. Malformed text is never shown as a local time.

Old context IDs and removed flags are represented by current native workspace,
session and exact reply references. A typed execution request presents the
fixed approve-execution/decline-execution actions; it does not invite a
hand-written ordinary approval reply. Exact replies create no new obligation.

## 2. Message layout

The following is a schematic example. Full configured policy replaces the
bracketed placeholders; those placeholders are not summaries used in production.

````markdown
<!-- postman {immutable versioned metadata} -->

# Message

From: coordinator
To: builder
Session: project
Message ID: m-20261101T120000.000000000Z-Ab12Cd
Timestamp: 2026-11-01T21:00:00+09:00
Reply policy: required

## Recipient Instructions

### Common contract

[Complete configured common_template, preserving fenced code.]

### Available Skills

Read every applicable skill before starting work. Skill files live under
the configured skill roots.

- `panepals-send-message`: [configured SKILL.md description]
- `panepals-records`: [configured SKILL.md description]

### builder instructions

[Complete configured recipient policy, preserving fenced code.]

## Delivery and Reply Guidance

You can talk to:

- coordinator: Task coordinator.
- approver: Command approval owner.

Read this complete archived Markdown through EOF before handling it. You may
run `cat` directly only for the exact archive path returned by your own
successful `pop`; use `execute` for other shell commands.
A reply is required. Reply to this actual message ID with quoted heredoc:

```sh
panepals send-heredoc --to m-20261101T120000.000000000Z-Ab12Cd <<'POSTMAN_BODY_7f4c39b2'
<your reply>
POSTMAN_BODY_7f4c39b2
```

The reply closes transport responsibility; task completion still needs the
original checklist and actual evidence.

The marker is illustrative. Before constructing the reply, choose a fresh
quoted delimiter absent as a complete body line; see `help send`. This release
still writes this reply form into new mail (guidance version 3) and reads
version 4, which shows `panepals send --to <id> --body-file <path>` instead;
a later release switches the written form. Both commands work in this release.

## Sender Message

---

### Requested change

This entire sender-authored region is preserved literally, through EOF.
````

Generated headings stay within their envelope sections. Headings inside code
fences and all sender-authored content retain their original bytes. Contacts
describe the recipient's permitted routes, not the sender's contact list.
Verified direct interface contacts retain their exact `session:interface_node`
address and show `parent` or `child` from the recipient's workspace view.
Archived context records the configuration used for that send and grants no
additional route or human authority. Ordinary sends, exact replies and command
review traffic all retain their appropriate recipient context.

An interface recipient's contacts include its verified immediate parent and
every verified direct child. Cross-session mail fails before publication with a
recovery reason if PanePals cannot verify the complete recipient contact set.
Locally addressed interface mail can still be delivered to its separately
verified local recipient when directory verification fails. Its context lists
only configured local routes and explicitly says parent and child contacts are
unavailable; it does not advertise unverified directory addresses. PanePals
rechecks the local sender and recipient bindings before this delivery. A pane
with no current configuration registration is not a contact; a stale
registration must be re-registered by a normal operation in that interface
before retrying a cross-session send. The contact list stops at each verified or
unavailable direct-child frontier: a grandchild is not promoted when its
intermediate child lacks current configuration provenance, and a stale
grandchild cannot veto its parent's own direct contacts. An ordinary
never-registered pane is outside the interface set. For a cross-session send
that fails on native enumeration timeout, retry once when the server is
responsive and inspect invocation diagnostics if it repeats. For locally
delivered mail with unavailable directory contacts, verify those contacts before
using parent or child routes. Registration advice applies to provenance failures
instead.

The generated context has one H1, `Message`. Recipient Instructions, Delivery
and Reply Guidance and Sender Message are H2 siblings. Common contract,
Available Skills and role instructions are H3 within Recipient Instructions;
Configured guidance is H3 within Delivery and Reply Guidance. Policy headings
start at H4, retaining nested subsections up to Markdown's H6 limit. Fenced code
is preserved literally.

The sender body is a separate, exact byte region. It may contain its own H1 or
other Markdown; PanePals does not rewrite it to impose a heading convention.
The single-H1 guarantee applies to generated context, not arbitrary sender
content. A formatter is not run over received archives or historical mail.
Captured Markdown is stored verbatim with its existing byte count and digest,
so this layout change applies to new mail without rewriting old archives or
changing envelope/context versions.

## 3. POP contract

A claimed path includes this additional JSON field:

```json
{
  "instruction": "Read the complete file by running `cat '/home/example/.local/state/panepals/work/agents/builder/read/m-0123456789abcdef0123456789abcdef.md'` directly through EOF. Do not use `execute` for this read."
}
```

The existing workspace/as_of/success/path/self fields remain. POP also returns
`display_as_of`; a claimed archive has `display_created_at` from its validated
creation instant. Both display fields use local time with a numeric offset. An
empty POP has a null path, no message display time and no instruction. The
notification does not choose which mail POP claims. The receiver reads the
returned file fully, including the actual sender body and generated guidance,
before acting.

## 4. Persistence and validation

New archives need a versioned generated-prefix representation with exact byte
boundaries and an integrity check, so arbitrary sender Markdown cannot be
mistaken for envelope delimiters. Keep literal sender text separate from the
generated context in durable intents and parsing. Old canonical archives remain
readable. Recovery reuses the saved context rather than changing old mail when
configuration changes. All generated text and the final wire record remain
bounded; oversized instructions fail explicitly instead of silently truncating
the role contract.

Validation compares generated Markdown to the historical inventory, tests the
actual POP output, checks receiver-specific local/cross-session contacts, full
common/role/catalog content, exact replies, execution decisions, literal sender
bytes, legacy archives and crash recovery. Real-tmux fixtures must read and
verify the enriched archives; their controller does not supply recipient POPs
or replies. Dotfiles rollout stays draft until its installed pin and fixtures
include the required upstream compatibility behavior.
