# Bounded triage evidence

The `trigger/` suite checks selection only. `eval.yaml` is a separate offline
mock harness for two text grader tasks: an existing owner and an unverified
anecdote. Waza's `mock` executor checks the harness, not model behavior. It
uses no model SDK or model API.

On 2026-11-28 UTC, a bounded read-only triage of those cases produced these
results:

| Input                                                                                                                                                                                                                                                                                                                                 | Evidence checked                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Observed triage result                                                                                                                                                                                                                                                                                                                               |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| “CI is green, but I still can't tell whether the upper reviewer accepted it; I keep reopening the PR to check.” Supplied test context: in the 2026-11-27 repository episode, PR #1105 had exact-head CI but no available upper Guardian/Critic route or review result; the tasks.md row kept PR #1102 waiting despite passing checks. | `gh issue view 1114 --json number,title,state,body,url,assignees` showed open [#1114](https://github.com/i9wa4/tmux-a2a-postman/issues/1114), whose concrete episode identifies PR #1105 exact-head CI without an available upper Guardian/Critic route or result and PR #1102 waiting despite passing checks and whose decision parent routes review visibility to existing owners. [#1062](https://github.com/i9wa4/tmux-a2a-postman/issues/1062) owns general intent/handoff continuity. | Preserve the report and repeated-checking effect under #1114's review handoff episode. Its owner should record the exact review route or unavailable reason and return obligation in that existing work. Opening a duplicate issue is unwarranted. Passing CI alone does not prove substantive review or acceptance; reduced checking is unmeasured. |
| “POP sometimes feels slow.” No trace, sample, version, workload, or reproduction supplied.                                                                                                                                                                                                                                            | Read-only `gh issue list --state all --search 'POP slow'` and `--search 'pop latency'` found closed historical latency work such as [#871](https://github.com/i9wa4/tmux-a2a-postman/issues/871), [#874](https://github.com/i9wa4/tmux-a2a-postman/issues/874), and observability [#964](https://github.com/i9wa4/tmux-a2a-postman/issues/964); no current episode or matching open defect was established.                                                                                 | Treat the current POP slowdown as uncertain. Ask for one bounded invocation trace or timing sample with version, workload, and start/end times, then compare it using the existing invocation diagnostics. Do not assert a current defect, reopen an old issue, or claim measured impact from this anecdote.                                         |

The #1114 route applies to this identified 2026-11-27 episode. A generic
CI-green report without its PR, date, or review trace needs an owner check and
may require one missing fact before routing.

This is one bounded application of the Skill's routing procedure. It identified
an existing owner for the repeated PR checking report and a single diagnostic
request for the slow POP anecdote, using the same checklist for both cases.
It is not a measured model-adherence rate or product-performance result. No
issue or PR was changed.
An earlier Copilot SDK configuration was attempted twice before this mock
configuration. Both attempts failed authorization before any model output; the
2026-12-05 UTC attempt recorded zero tokens, zero tool calls, and no final
output. Neither attempt validated model behavior. A live behavior evaluation
would require an enforceable read-only tool boundary and a reviewed tool trace
to establish the source of ownership and absence of writes. Neither this mock
suite nor response text establishes those facts.

`python3 skills/panepals-friction-triage/evals/check-text-graders.py` uses
`waza grade` offline to check fourteen fixed good and adversarial outputs
against the task graders. It verifies grader discrimination only; the examples
are not generated by an agent and do not prove that a search or write occurred.
