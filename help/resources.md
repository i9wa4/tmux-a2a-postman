# Offline helper resources

`panepals resources` explicitly materializes and validates the current
binary's complete immutable helper set, then prints its absolute directory.
It needs no tmux, configuration, installed Skill tree or network access.

The cache is under the absolute user cache directory, in a PanePals-owned
content-identified generation. Different builds coexist; no version label can
replace another generation. Existing corrupt, incomplete or symlinked sets are
errors and are preserved for diagnosis. No user file is overwritten or
downloaded. Help, status and ordinary startup do not perform extraction.

Use the returned directory independently of the task cwd. Python 3 is needed
only to use the optional Python reference helpers; PanePals does not install it.

```sh
panepals_resources=$(panepals resources)
# Optional helpers. Delivery scripts act only when explicitly invoked:
# "$panepals_resources/skills/panepals-records/scripts/select_day.py"
# "$panepals_resources/skills/panepals-records/scripts/mkmd"
# "$panepals_resources/skills/git-github-operations/scripts/issue-mailbox"
# "$panepals_resources/skills/git-github-operations/scripts/verify-gist-delivery"
# Read-only diagnostic analyzer (requires Python 3):
python3 "$panepals_resources/help/invocation-diagnostics/scripts/analyze-invocations.py" --help
```

The bundled license notices are under `docs/licenses/` in that directory.
Mutable work records and runtime mail remain separate from resources.
