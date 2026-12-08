# A2A Vocabulary Mapping

PanePals borrows Agent2Agent (A2A) names where they clarify its task records.
It is not an A2A-compliant server: it publishes no AgentCard, implements no A2A
operations and offers no wire interoperability. Bidirectional streaming
(`SendLiveMessage`) does not apply.

This mapping is based on the A2A `v1.1.0-rc` protobuf, a release candidate:
<https://raw.githubusercontent.com/a2aproject/A2A/v1.1.0-rc/specification/a2a.proto>.
Recheck it against the final 1.1 release.

| A2A 1.1                                             | PanePals                                                         |
| --------------------------------------------------- | ---------------------------------------------------------------- |
| `timeline` (replaces deprecated `history`)          | ordered record of messages and status changes                    |
| `generation`, incremented by exactly 1 per mutation | task revision                                                    |
| `ifGenerationMatch`                                 | expected revision on a mutation                                  |
| `reference_task_ids` (on a message)                 | context references to other tasks (not successor or predecessor) |
| terminal and non-terminal `TaskState`               | `closed` and `open`                                              |

A2A task management cannot carry the planned
[task records](task-records.md) alone: it has no acceptor separate from the
assignee, no reopen of a terminal task, no reassignment and no parent or
dependency model.
