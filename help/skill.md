# skill — read a complete embedded Skill

```sh
panepals skill [<name> [reference]]
```

The seven canonical Skill packages and their Markdown references are embedded in
the same binary as the default team. This read does not inspect user
configuration, discover a tmux pane, access personal Skill roots or materialize
helpers. Run bare `skill` to display the embedded catalog, with each Skill's
tier (core or optional).
Use a canonical package name from that catalog. For a linked Markdown
reference at `references/<stem>.md`, pass `<stem>`, `<stem>.md`, or the exact
linked `references/<stem>.md`. Unknown names, other paths and references
fail without a filesystem fallback. Read `skill <name>` to see that package's
linked reference names; an invalid reference also lists the names available in
that embedded package and the three accepted forms.

The tracked `dist/skills/<name>/SKILL.md` entries provide installable discovery
metadata and a one-line instruction to read the binary's complete Skill. The
binary and distribution must come from the same revision. Use `resources` only
for an explicitly needed bundled helper file.
