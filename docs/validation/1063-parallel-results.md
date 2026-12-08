# Parallel-result acceptance comparison (#1063)

This is an authored-case check of the written procedure at base
`2d30decba509f1eaaddfeec8f4bd84266dedd5f3`. The expected decisions come
from [issue #1063](https://github.com/i9wa4/tmux-a2a-postman/issues/1063).
"Observed" below means what the current or proposed text directs a reader to
decide. No real agent was run through these cases. Each row assumes the same
original request, criteria and candidate revisions in both procedure columns.

| Authored case                                                                                                                                                  | Expected decision                                                                  | Observed in current procedure                                                                                        | Observed in proposed procedure                                                                                                                       |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| Three required package audits; two pass, one has no evidence                                                                                                   | Incomplete until the third package has evidence or the agreed scope changes.       | Completion criteria and missing reports are explicit; incompleteness is implied, but required coverage is not named. | Missing required coverage blocks whole-task acceptance, so the task remains incomplete.                                                              |
| Two alternative implementations; both results are available, one qualifies and the other is fully compared and fails; all-candidate comparison is not required | Reject the failed candidate and select the qualifying one.                         | Selection criteria must be set before delegation, but the effect of a failed alternative is unstated.                | The failed candidate may be rejected while the qualifying one is selected.                                                                           |
| Same alternatives, but all-candidate comparison is required and both results are available, including the failed one                                           | Compare both, reject the failed candidate and select the qualifying one.           | Selection criteria require comparison before selection, but the failed candidate's effect is unstated.               | Required comparison is complete; the failed candidate may be rejected and the qualifying one selected.                                               |
| Same alternatives, but all-candidate comparison is required and one result is missing                                                                          | Do not select yet; obtain the missing comparison result or revise the agreed rule. | Selection criteria and missing reports remain explicit; the wait for all candidates is implied by the rule.          | Because this agreed rule requires all candidates, the missing result blocks candidate selection; it does not by itself decide whole-task acceptance. |
| Two verified components are combined into one artifact                                                                                                         | Verify the integrated revision against the original criteria before acceptance.    | Integration verification is required, but its relation to the original criteria is not explicit.                     | The combined artifact must be verified against the original criteria; component checks alone are insufficient.                                       |

Before delegation, the accountable owner records the parallel purpose,
required coverage or selection rule, owner and expected final evidence in the
existing plan or task record. After selection, the owner records the selected
or integrated revision, final whole-artifact evidence, pending replies, missing
reports, unknown external effects and unsupported claims there. Selection does
not cancel child obligations. A reply, vote or closed transport obligation is
not evidence that the final artifact works. These observations establish only
a written-guidance comparison; they do not establish real-agent adherence or
alter Guardian review authority.
