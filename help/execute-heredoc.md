# execute-heredoc — replaced by execute

`execute-heredoc` reads its body from quoted heredoc stdin. It is replaced by
`panepals execute --reason <why> --body-file <absolute-path>`, which reads the
body from a Markdown file. The old command still works for one release and
prints a one-line notice on standard error; it will be removed later. Run
`panepals help execute` for the current command.
