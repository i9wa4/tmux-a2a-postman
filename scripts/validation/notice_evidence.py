"""One source for the mail notice text and the evidence counts built on it.

internal/workspace/notification.go builds the notice that a recipient pane
receives. The validation scripts count that notice in the terminal input they
capture. They all take the text and the counting from this module, so a change
to the notice is made here once, and test-notice-evidence.py checks the text
against the Go source. A stale copy would otherwise only make a count read 0.
"""

import json
import pathlib

COMMAND = "panepals"
GREETING = "You've got mail."
INSTRUCTION = (
    "Run `" + COMMAND + " pop` to claim your next unread message "
    "and print its archived file path."
)
# The complete notice text after the addressed greeting.
NOTICE = GREETING + " " + INSTRUCTION
# The part that identifies one notice when counting occurrences.
NOTICE_HEAD = GREETING + " Run `" + COMMAND + " pop`"


def count_notices(text):
    """Number of notices in text."""
    return text.count(NOTICE_HEAD)


def is_whole_notice(text):
    """True when text holds exactly one complete notice."""
    return text.count(NOTICE) == 1


def addressed_greeting(role):
    """The opening of the notice addressed to role."""
    return "Hello, " + role + "! " + GREETING


def scope_counts(session_dir):
    """Submitted notices, completed actions and claims in one session folder."""
    session_dir = pathlib.Path(session_dir)
    submitted = completed = 0
    for path in sorted(session_dir.glob("*.input.jsonl")):
        actions = path.with_name(path.name.replace(".input.jsonl", ".actions.jsonl"))
        submitted += sum(
            count_notices(json.loads(line)["text"])
            for line in path.read_text().splitlines()
        )
        if actions.exists():
            completed += len(actions.read_text().splitlines())
    claims = len(list(session_dir.glob("*.claim.*.json")))
    return submitted, completed, claims


def scope_summary(session, session_dir):
    """The per-scope text that a timeout diagnostic reports."""
    submitted, completed, claims = scope_counts(session_dir)
    return (
        f"{session} pending {max(submitted - completed, 0)} "
        f"(submitted {submitted}, completed {completed}), claims {claims}"
    )
