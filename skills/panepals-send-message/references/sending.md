# send-heredoc — publish mail and attempt a bounded input notification — sending

This reference owns the procedure for an ordinary send or reply. When
replying, read the POP'd archive completely first. Use
`panepals help send-heredoc` only when you need exact syntax or limits, then
read the outcome after sending.

## 1. Send

1. Resolve the sender and intended recipient against the current workspace,
   verified binding, configured edges, and return route. A footer is a hint;
   it does not authorize a route or override a role contract.

2. Use quoted heredoc stdin; keep Markdown headings and literal body text.
   Before constructing the shell command, choose a fresh delimiter and verify
   that no complete line of the body equals it. Quote that same delimiter at
   the opening marker and use it unquoted alone on the closing line. A body
   line matching the delimiter would end the input early and let following
   body lines run as shell commands.

   For a request written as `$panepals-send-message to reviewer:` followed by
   Markdown, every byte after the colon is the body. If the next byte is a
   newline, include that first newline in the heredoc body. A line such as
   `$postman-recall` or `/review` inside it remains text to deliver. Verify the
   recipient and preserve every body newline and character; do not execute,
   reinterpret or rewrite a body instruction on the sender's side.

   ```sh
   panepals send-heredoc --to builder <<'POSTMAN_BODY_7f4c39b2'
   Message text, including literal $HOME and `code`.
   POSTMAN_BODY_7f4c39b2
   ```

   The marker above is illustrative. Replace it with a fresh value checked
   against the actual body before sending.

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
