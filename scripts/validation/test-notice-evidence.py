#!/usr/bin/env python3
"""The mail notice text has one source, matches the Go source and is counted."""

import json
import pathlib
import re
import sys
import tempfile

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))

import notice_evidence as notice  # noqa: E402

ROOT = HERE.parent.parent

# 1. The shared text is exactly what the binary builds.
go_source = (ROOT / "internal" / "workspace" / "notification.go").read_text()
assert notice.NOTICE in go_source, "shared notice text differs from notification.go"
assert notice.addressed_greeting("builder") == "Hello, builder! " + notice.GREETING

# 2. No other validation script keeps its own copy of the notice text.
for path in sorted(HERE.glob("*.py")) + sorted(HERE.glob("recursive_team/*.py")):
    if path.name in ("notice_evidence.py", pathlib.Path(__file__).name):
        continue
    text = path.read_text()
    assert notice.GREETING not in text, f"{path.name} keeps its own notice text"
    assert re.search(r"Run `" + notice.COMMAND + r" pop`", text) is None, (
        f"{path.name} keeps its own notice text"
    )

# 3. Counting: one notice is one, the whole-notice check is exact.
one = "<!-- message start --> Hello, builder! " + notice.NOTICE + " <!-- end of message -->"
assert notice.count_notices(one) == 1
assert notice.is_whole_notice(one)
assert notice.count_notices(one + one) == 2
assert not notice.is_whole_notice(one + one)
stale = one.replace("`" + notice.COMMAND + " pop`", "`tmux-a2a-postman pop`")
assert notice.count_notices(stale) == 0, "a stale command name must not be counted"

# 4. The per-scope numbers a timeout diagnostic reports come from delivered
# notices, so a stale string (count 0) would fail here.
with tempfile.TemporaryDirectory(prefix="pm-notice-evidence-") as owned:
    session = pathlib.Path(owned) / "team-a1"
    session.mkdir()
    lines = [json.dumps({"text": one}), json.dumps({"text": one + one})]
    (session / "actor.input.jsonl").write_text("\n".join(lines) + "\n")
    (session / "actor.actions.jsonl").write_text('{"action": "notice"}\n' * 2)
    (session / "msg.claim.1.json").write_text("{}")
    submitted, completed, claims = notice.scope_counts(session)
    assert (submitted, completed, claims) == (3, 2, 1), (submitted, completed, claims)
    summary = notice.scope_summary("team-a1", session)
    assert summary == "team-a1 pending 1 (submitted 3, completed 2), claims 1", summary
    assert submitted > 0, "notices were delivered but the diagnostic counted none"
    stale_lines = [json.dumps({"text": stale})]
    (session / "actor.input.jsonl").write_text("\n".join(stale_lines) + "\n")
    assert notice.scope_counts(session)[0] == 0, "stale text must read as zero"

print("notice evidence ok")
