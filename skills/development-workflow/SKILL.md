---
name: development-workflow
license: MIT
description: |
  USE FOR: Planning, implementing or verifying software changes, or
  assessing and reporting their completion against agreed criteria.
  DO NOT USE FOR: Syntax questions or mechanical edits with an obvious check.
---

# Development workflow

## 1. Principles

Start with goal, accepted changes, constraints and criteria. Inspect code and
checks. Make the smallest coherent change that resolves uncertainty; prove it
with a runnable check.

Parallelize for coverage, alternatives, independent synthesis or refutation;
before delegation, define completion and selection criteria and record parallel
purpose, required coverage or selection rule, accountable owner and expected
final evidence in existing plan/task record. Brief children: original
requirements, exact target, bounded scope, evidence. Separate writes; hand off
overlaps. Missing required coverage blocks acceptance, missing required
comparison blocks selection; once fully compared, failed alternatives do not
block qualifying candidates. Verify selected/integrated results against original
criteria. Track pending replies, missing reports and unknown external effects
via recovery/correlation rules; selection keeps child obligations. Children
report risks, not new gates, requirements or review rounds.

For running behavior, launch the correct build to readiness. Verify
prerequisites and instance identity; reproduce user actions, observe state and
effects, clean only owned temporary resources. Execute new instructions before
calling them reusable.

Record revision, inputs, environment, command and outcome. Measure real
workloads consistently within sensitive intervals; account for noise. Mocks
prove mechanics; real-agent claims require real-agent observations.

Separate stale instructions, verification gaps and product defects. Fix the
failing layer without weakening behavior. Prevent recurrence with structure,
types, lint, runtime checks or behavioral tests; verify the prevention works.

## 2. Match the proof to the work

For feature, bug, refactor, migration, performance or prototype work, read
[the proof checklist](references/proof.md).

## 3. Before Finishing

Run the smallest meaningful check and required gates. Report
against agreed criteria, evidence and remaining work. Extend checks only
for concrete risk. Stop when supported; state gaps. Preserve decisions and
pending work when useful; small tasks need no large log.
