# github-sync [--config <absolute-panepals.md>] ISSUE_URL

One bounded pass between the comments of one GitHub Issue and the configured
external filesystem channel, then exit. `ISSUE_URL` must be
`https://github.com/OWNER/REPO/issues/NUMBER`. Run it from the interface pane,
as `channel-sync` requires, and see `panepals help external-filesystem-channel`
for the binding. `daemon -- github-sync ISSUE_URL` repeats it; without that or
another scheduler there is no automatic polling.

Anyone who can comment on the Issue can send a request, and the command checks
no author. Use it only on a private repository whose commenters you trust. A
comment is a request, never approval of a command or decision.

## 1. One pass

1. Fetch the comments updated since the newest one already seen
   (`since`, one conditional request; an unchanged answer, HTTP 304, ends the
   fetch) and page only when a page is full.
2. Each new comment, by id, becomes the channel file `<comment-id>.md` with the
   comment text unchanged. The file name makes a repeat harmless. Empty
   comments are skipped. An over-long comment (more than 32768 bytes), one that
   is not UTF-8 or contains NUL stops the pass with an error naming it.
3. Run the same intake as `channel-sync`.
4. Post each retained interface report not yet posted as a comment: the line
   `to <URL>`, a blank line, then the report text. `<URL>` is the comment the
   report answers, or the Issue's own URL when it answers none
   ([Issue Reply Protocol](https://github.com/i9wa4/formforth/issues/79)).

On the first run for an Issue the newest existing comment is only marked
seen; nothing already there is delivered.

## 2. Local state and recovery

One file per Issue under `$XDG_STATE_HOME/panepals/github-sync/OWNER/REPO/`
(default `~/.local/state`): the last seen comment, the ETag with the exact URL
it belongs to, a not-before time, the posted replies (report id to comment id)
and the replies being posted. The directory is private (0700), files are 0600
and updates are atomic. Posted replies are recognised by comment id from this
file; nothing visible in a comment marks it.

A reply is recorded as pending before it is posted. If a pass ends with an
uncertain result, the next pass looks for a comment with the same text among
the comments it fetches (line endings and surrounding whitespace ignored). A
match marks the reply posted; otherwise it is posted again. A refusal by GitHub
(a 4xx answer) means it was not posted, and is reported as an error.

## 3. Exit status and output

- Success with nothing to report prints nothing and exits 0. A pass that
  delivered or posted prints one JSON line with the counts.
- A rate limit (HTTP 429, or 403 with Retry-After or an exhausted limit) or an
  HTTP 5xx answer stores a not-before time (Retry-After, else the reset time,
  else one minute; one minute for 5xx), prints one line to stderr and exits 0.
  Runs before that time print the same kind of line and exit 0.
- Any other failure exits non-zero with the reason: a missing or logged-out
  `gh`, an unknown Issue, a refused request, an unreadable state file.

GitHub is reached only through the `gh` command with your existing login. The
request body goes through stdin; PanePals stores no token.

## 4. Limits

- It works only while the machine is on and the command is being run.
- A comment edited after it was delivered is not delivered again.
- The Issue's own body is not read, and approving or declining a pending
  decision is not available over GitHub.
- Replies are matched by text after an uncertain post. A GitHub-side rewrite of
  the text, or two replies with identical text, can lead to a repeat or a
  mismatch.
- Comments created between the first run's fetch and its state write count as
  seen.
- Reports are posted in the order the mail archive lists them.
