# channel-report-heredoc — replaced by channel-report

`channel-report-heredoc` reads its body from quoted heredoc stdin. It is
replaced by
`panepals channel-report --to <id> --state <state> --body-file <absolute-path>`,
which reads the body from a Markdown file. The old command still works for one
release and prints a one-line notice on standard error; it will be removed
later. Run `panepals help channel-report` for the current command.
