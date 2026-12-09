# send-heredoc — replaced by send

`send-heredoc` reads its body from quoted heredoc stdin. It is replaced by
`panepals send --to <target> --body-file <absolute-path>`, which reads the body
from a Markdown file. The old command still works for one release and prints a
one-line notice on standard error; it will be removed later. Run
`panepals help send` for the current command.
