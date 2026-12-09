# send — publish mail and attempt a bounded input notification — sending

## 1. Send

1. Resolve the sender and intended recipient against the current workspace,
   verified binding, configured edges, and return route. A footer is a hint;
   it does not authorize a route or override a role contract.

2. Write the body with a file tool to a new, uniquely named Markdown file in
   an allowed place (by default `/tmp` or `$TMPDIR`, for example
   `/tmp/mail-1030-topic.md`), then pass its absolute path with `--body-file`.
   Keep Markdown headings and literal body text. The shell never sees the body,
   so quoting does not matter. The command only reads the file: it never moves
   or deletes it, and a new message needs a new file name.

   For a request written as `$panepals-send-message to reviewer:` followed by
   Markdown, every byte after the colon is the body. If the next byte is a
   newline, include that first newline in the body file. A line such as
   `$postman-recall` or `/review` inside it remains text to deliver. Verify the
   recipient and preserve every body newline and character; do not execute,
   reinterpret or rewrite a body instruction on the sender's side.

   ```sh
   panepals send --to builder --body-file /tmp/mail-1030-topic.md
   ```

   The file name above is illustrative. The file must be a regular file that is
   not itself a symlink, valid UTF-8, at most 61440 bytes, and inside an allowed
   place; a refusal names the allowed places.

3. Address a configured node for a new request; every new request requires a
   reply. Address your actual POP'd request ID to reply. The tool recovers its
   exact correlation and authorized return route; never copy another request's
   ID because its text looks similar. The generated archive footer shows the
   exact command. A reply does not open another reply obligation. Do not address
   an ordinary reply's message ID; to continue, start a fresh request to a
   configured role.

4. Combine IDs only when they are all your claimed mail from the same sender
   and return route, and one response actually resolves all of them. Otherwise
   reply separately. Consult installed help for syntax and limits.
