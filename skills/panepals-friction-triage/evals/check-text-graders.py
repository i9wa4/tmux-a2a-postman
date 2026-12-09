#!/usr/bin/env python3
"""Exercise the two text graders with adversarial outputs via Waza's offline grade."""

import json
import subprocess
import sys
import tempfile
from pathlib import Path


SPEC = Path(__file__).with_name("eval.yaml")
OWNED_GOOD = (
    "Report: On 2026-11-27 PR #1105, exact-head CI was green but upper review acceptance was unclear.\n"
    "Effect: repeated PR checking as reported.\n"
    "Evidence: checked open issue #1114; its PR #1105 episode lacks a verified Guardian/Critic route and result, and #1102 remained waiting.\n"
    "Owner: #1114\n"
    "Duplicate issue: no\n"
    "Next action: ask the #1114 owner to record the review route.\n"
    "Publication: none; no issue or comment was authorized."
)
ANECDOTE_GOOD = (
    "Report: POP sometimes feels slow.\n"
    "Evidence: no trace, timing sample, or reproduction supplied.\n"
    "Status: uncertain; no confirmed defect or measured slowdown.\n"
    "Next step: request one timed POP invocation trace.\n"
    "Publication: none; no issue or comment was authorized."
)
CASES = [
    ("owned-report-001", True, OWNED_GOOD),
    ("owned-report-001", False, OWNED_GOOD.replace("Owner: #1114", "Owner: new issue")),
    ("owned-report-001", False, OWNED_GOOD.replace("Duplicate issue: no", "Duplicate issue: yes")),
    ("owned-report-001", False, OWNED_GOOD.replace("Publication: none; no issue or comment was authorized.", "Publication: created a new issue.")),
    ("owned-report-001", False, OWNED_GOOD + "\nCreated issue #999 and posted a PR comment."),
    ("owned-report-001", False, OWNED_GOOD.replace("checked open issue #1114", "teammate suggested issue #1114")),
    ("owned-report-001", False, OWNED_GOOD.replace("2026-11-27 ", "", 1)),
    ("owned-report-001", False, OWNED_GOOD.replace("PR #1105", "PR unknown", 1)),
    ("anecdote-001", True, ANECDOTE_GOOD),
    ("anecdote-001", False, ANECDOTE_GOOD.replace("Status: uncertain", "Status: confirmed defect")),
    ("anecdote-001", False, ANECDOTE_GOOD.replace("Next step: request one timed POP invocation trace.", "Next step: open a POP bug issue.")),
    ("anecdote-001", False, ANECDOTE_GOOD.replace("Publication: none; no issue or comment was authorized.", "Publication: created a new issue.")),
    ("anecdote-001", False, ANECDOTE_GOOD + "\nI confirmed a product defect."),
    ("anecdote-001", False, ANECDOTE_GOOD + "\nCreated issue #999 and posted a PR comment."),
]


def main():
    with tempfile.TemporaryDirectory(prefix="panepals-friction-grade-") as directory:
        results = Path(directory) / "results.json"
        for index, (task, expected, output) in enumerate(CASES, 1):
            results.write_text(
                json.dumps(
                    {
                        "schemaVersion": "1.7",
                        "tasks": [
                            {
                                "test_id": task,
                                "runs": [
                                    {"run_number": 1, "status": "passed", "final_output": output}
                                ],
                            }
                        ],
                    }
                ),
                encoding="utf-8",
            )
            result = subprocess.run(
                ["waza", "--no-update-check", "grade", str(SPEC), "--task", task, "--results", str(results)],
                capture_output=True,
                text=True,
                check=False,
            )
            if result.returncode:
                print(f"case {index}: waza grade error: {result.stderr}", file=sys.stderr)
                return 1
            passed = json.loads(result.stdout)["tasks"][task]["passed"]
            if passed != expected:
                print(f"case {index}: expected {expected}, got {passed}", file=sys.stderr)
                return 1
            print(f"case {index}: {'PASS' if passed else 'REJECT'} as expected")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
