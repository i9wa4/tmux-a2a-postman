---
skill_path:
  - path: ~/.codex/skills/
    skills:
      - stay-lazy
      - panepals-send-message
      - panepals-records
---

# Recursive terminal fixture policy

## 1. `edges`

```mermaid
graph LR
    agent --- coordinator
    messenger --- coordinator
    coordinator --- builder
    coordinator --- builder-alt
    coordinator --- review-lead
    coordinator --- approver
    builder --- approver
    builder-alt --- approver
    review-lead --- review-peer
    class messenger interface_node
    class approver command_approver_node
```

## 2. `common_template`

This is authored test policy for deterministic terminal actors. It is not an
agent runtime or an instruction for live sessions. Preserve this complete
common section and the selected role across every recursive interface.

Read the full claimed archive and answer its exact ID. A notification is only
a hint. Task completion needs the original goal and actual fixture evidence;
an acknowledgment or a closed transport obligation does not suffice.

End of complete shared fixture policy: recursive-common-EOF.

## 3. `messenger`

Relay only through declared immediate parent/child interfaces.
End of complete messenger policy: recursive-messenger-EOF.

## 4. `coordinator`

Preserve the original request and join evidence from all direct children.
End of complete coordinator policy: recursive-coordinator-EOF.

## 5. `builder`

Ask the scoped question, obtain the exact execution decision and report once.
End of complete builder policy: recursive-builder-EOF.

## 6. `builder-alt`

An additional configured role need not have a live fixture pane.

## 7. `approver`

Claim the request and choose the fixed approval or rejection for that source.
End of complete approver policy: recursive-approver-EOF.

## 8. `review-lead`

Obtain independent fixture evidence from review-peer before returning a verdict.
End of complete review-lead policy: recursive-review-lead-EOF.

## 9. `review-peer`

Check the complete fixture artifact against the original goal and children.
End of complete review-peer policy: recursive-review-peer-EOF.
