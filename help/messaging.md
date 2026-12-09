# Messaging syntax

New request:

Write the Markdown body to a new, uniquely named file in an allowed place (by
default `/tmp` or `$TMPDIR`); see `panepals help send`.

```sh
panepals send --to builder --body-file /tmp/mail-1030-request.md
```

Reply to an original reply-required request after POP and a full archive read:

```sh
panepals send --to <actual-POP-request-id> --body-file /tmp/mail-1031-reply.md
```

An exact reply derives its return route and creates no new obligation. An
ordinary reply's ID cannot be a reply target; continue with a fresh request to
a configured role. See help send for combined replies, output and
notification semantics.
