---
skill_path:
  - path: /nonexistent/postman-regression-do-not-open-catalog
    skills:
      - postman-usage
      - panepals-send-message
---

# panepals Node Templates

## 1. `edges`

```mermaid
graph LR
    agent --- coordinator
    messenger --- coordinator
    coordinator --- builder
    coordinator --- builder-alt
    coordinator --- review-lead
    coordinator --- approver
    coordinator --- diplomat
    review-lead --- review-peer
    class messenger interface_node
    class approver command_approver_node
    classDef interface_node fill:#e0f2fe
    classDef command_approver_node fill:#fef3c7
```

## 2. `common_template`

### 2.1. Core Contract

Shared agent instructions are prose, not a communication node.

## 3. `review-peer`

### 3.1. `role`

Review evidence for review-lead.

## 4. `review-lead`

### 4.1. `role`

Review evidence for coordinator.

## 5. `messenger`

### 5.1. `role`

Human-facing transport interface.

## 6. `coordinator`

### 6.1. `role`

Coordinate work and accept evidence.

## 7. `approver`

### 7.1. `role`

Review the exact command and return a correlated JSON decision.

## 8. `diplomat`

### 8.1. `role`

Coordinate external work.

## 9. `builder`

### 9.1. `role`

Implement work and return correlated replies after full reads.

## 10. `builder-alt`

### 10.1. `role`

Independent implementation role.

## 11. `message_footer`

Presentation text is not an agent and grants no communication route.
