# Planned task record contract

This design is **planned**, not an installed task CLI. The existing `tasks.md`
record remains authoritative until #1135 implements and verifies a migration.
This document owns task lifecycle, authority and file consistency. CLI Help will
own exact syntax when commands exist; `panepals-records` owns agent recovery
procedure, and `panepals.md` owns team responsibilities. #1137 supplies only
task-root foundation, while #1142 supplies first-use Skill reading.

In the usual hierarchical usage (see [product direction](product-direction.md)),
a task moves across sessions like this:

1. A parent session asks a lower session's interface for an outcome. The
   request is a mail on the direct route.
2. The child interface registers a task in its own session. Registering a child
   task needs a delegation grant from the parent task's acceptor, which is why
   the grant exists.
3. The child session works and submits the result. Its submissions are numbered
   and immutable.
4. The parent acceptor accepts the submission or returns it, and may close the
   task. Each of these is a mutation with an expected task revision.

The rules below define each step.

## 1. Task facts and authority

A task has an `open` or `closed` outer lifecycle. Numbered submissions and
their acceptance or return decisions are immutable facts. Pending acceptance,
the current accepted disposition and any task glyph are derived from those
facts and the current lifecycle; they are not extra lifecycle states. A task
has at most one eligible submission, and only while open. Every mutation
requires the caller's expected task revision. The revision changes exactly
once for a committed mutation, including close and reopen; reads, rejected
requests and no-ops do not advance it or any timestamp. Submission numbers
never repeat, even after interrupted publication.

The current assignee may update or submit. The current acceptor may assign,
grant delegation, accept, return, close or reopen. Registration requires an
explicit acceptor.
For a child task, the authenticated registrar must be the current assignee of
an open parent task and hold a current delegation grant issued by that parent's
acceptor. The grant is authority metadata, not text in the assignee-editable
body. Issuing, replacing or revoking it is an acceptor-only parent-task mutation
that advances the parent revision. Each grant records its authenticated issuer
and role, workspace, parent task ID, parent revision and authored-body digest
after issuance, and the exact permitted child ID, full authored-body digest,
assignee and acceptor. The child digest covers its objective, constraints and
all other instruction-bearing text. A child ID can be registered only once.
Several grants may be issued in one acceptor mutation as a set with the same
post-issuance parent revision; a later parent mutation invalidates the whole
set, which the acceptor may reissue. Under the lock, verify
the issuer's authority at issuance, the grant's committed metadata reference,
the unchanged parent revision and body digest, the registrar's current
assignment and role, and every exact child field against the grant. A later
parent edit or closure invalidates the grant; a fresh grant requires the
parent acceptor. An assignee's body update, submission or caller-supplied
grant fields cannot create or expand authority. Missing or ambiguous grants
reject registration; coordinator role and a parent link alone are
insufficient. Top-level registration is unsupported in the initial CLI:
`panepals.md` role prose is not a durable, verifiable human grant. Enabling it
requires a trusted human-decision path to record a durable receipt, never
caller-supplied, bound to the exact workspace, new task ID, full authored-body
digest, registrar, assignee and acceptor. Under the lock, the CLI must verify
the receipt's human issuer and exact fields, then consume it in the same
metadata commit that creates the task; reuse or an unverifiable receipt
rejects. Until such a source exists, top-level tasks remain in `tasks.md`.
Whole-tree visibility does not grant registration authority.
The initial design rejects an equal assignee and acceptor at registration,
reassignment and acceptance, including top-level tasks. Any future exception
needs a task-specific human authorization contract before implementation; no
standing self-acceptance role is inferred. Verify durable workspace and role
assignment against the current runtime under the task lock, without
impersonating the workspace owner. Session ancestry confers no write or
routing permission.

`accept N` identifies the currently eligible submission and commits its
acceptance decision and task closure together. Ordinary close records a reason
and does not imply acceptance. `return N` records its reason, consumes the
eligibility and leaves the task open; a later submission gets a fresh number.
Accept and return cannot both become final decisions for one submission.
Close, reopen, reassignment, and any acceptance-relevant edit clear current
submission eligibility. Reopen does not revive old eligibility or current
accepted disposition; historical decisions remain readable. A closed task
cannot change its authored body or acceptance-relevant metadata, or submit
again, until reopened.

Initially, acceptance-relevant fields are the authored body, title, parent and
dependency reference IDs, assignee, acceptor and delegation grants. Generated
headers, rendering text and observation times are excluded. Every such change
uses the one task
revision, so a delayed close after reopen or an old update after A → B → A
cannot pass as current. Accept and return additionally name N. A changed
referenced task or artifact does not cascade into this task. Parent cycles are
rejected; missing or unavailable references are reported, never invented.

## 2. Authoritative files and publication

Keep ordinary Markdown, the existing LogbookRoot and StateRoot, one shared
task metadata file and numbered immutable submission and decision records.
The shared StateRoot metadata identifies each task, its revision and lifecycle,
current roles, references, acceptor-issued delegation grants with issuer and
exact scope, next submission number, current eligible N, decision references,
last operation ID, and the exact path and SHA-256 digest of its authored
Markdown body. The authoritative body is an immutable Markdown revision under
LogbookRoot, named by operation ID and content digest. Numbered submission
and decision filenames include the operation ID as well as N; only metadata
references make them current facts. An aborted decision can therefore leave an
identifiable file without blocking a later valid decision for the same N. An
aborted body revision likewise retains its operation ID and digest in its
filename after intent cleanup. It has no authority without a metadata
reference; an explicit maintenance operation may remove unreferenced files
only after verifying no live intent or committed record refers to them. A
stable task Markdown page with generated YAML is a projection, not another
authority. The CLI checks the referenced body bytes against metadata;
generated YAML and filesystem mtime never authorize a transition. Out-of-band
changes to body, header or metadata produce an explicit mismatch, not an
adopted version or an empty replacement.

One short TaskStore critical section uses the existing verified per-workspace
lock. Under it, revalidate the caller, role assignment, lifecycle, expected
revision, eligible N and referenced body. Any pending intent affecting the
shared snapshot blocks a new metadata replacement, including a write to
another task. Its task's authorized reconciliation must finish as a separate
operation under the lock before the new write can begin. A writer for task B
neither syncs nor classifies task A's intent. Do not hold this lock across agent
work, message exchange, external execution or waiting. Independent tasks
proceed after pending outcomes are resolved, without acquiring each other's
task revisions or acceptance state.

The CLI chooses a unique internal operation ID for each new mutation; callers
cannot supply or reuse one as a mutation request. Outcome classification by an
existing ID is read-only. Before writing, compute the complete
candidate metadata and immutable files, validate their exact serialized sizes
and reject an oversized request without publication. Planned initial bounds
are 16 MiB for the shared metadata, 1 MiB for each authored body or submission,
and 64 KiB for each decision or pending intent. Tests must cover both sides of
each bound; exceeding the shared bound requires an explicit format or archival
decision, never a silent reset. Existing `readJSON`/`writeJSON` helpers have a
64 KiB limit and cannot be reused unchanged for the growing shared metadata.

The write order under the lock is:

1. Durably create one bounded pending intent for this task in StateRoot. It
   contains the operation ID, expected and target revisions, reserved N when
   applicable, the exact digests of the expected and intended per-task metadata
   records, and the intended immutable paths and digests. No new
   shared-metadata writer may pass an unresolved intent merely because another
   task's record is readable.
2. Create the authored body revision and any numbered submission or decision
   in LogbookRoot without overwriting different bytes. Sync each file and its
   directory. A repeated create may only confirm identical bytes.
3. Write and sync a temporary shared StateRoot metadata file referring only
   to those durable immutable files, then atomically rename it and sync its
   directory. Rename is the visibility point; directory sync establishes
   durability. Together they are the **logical
   commit point**. `accept N` publishes its decision and `closed` state in
   this single replacement. The replacement is serialized with other task
   writes by the workspace lock and cannot follow another unresolved intent.
   If sync cannot be confirmed, retain the intent and report unknown even if
   the new file is momentarily readable.
4. Classify the outcome from metadata and intent, then clear a resolved intent.
   Generate YAML, board views and stdout only afterward. A projection or
   response failure does not undo the committed operation.

Each file replacement is atomic only on its own filesystem. The intent makes
an interrupted cross-root operation identifiable; the metadata commit point
makes it possible to decide whether its staged Logbook files are authoritative.
This is a bounded record for one task operation, not a general event journal,
second ID registry, database, watcher or background repair worker.

## 3. Reader and recovery behavior

Read, list and board use one read model. Under the shared workspace lock, they
read committed metadata and verify every referenced immutable file and digest
needed for their output. An unresolved intent whose target metadata is visible
but not confirmed durable reports unknown; an old committed revision remains
readable with its pending-intent warning. Readers otherwise return the
consistent committed record or an explicit inconsistency. A task inspect
reads metadata and the immutable body directly, so a failed or altered
generated page cannot hide a committed fact; it reports that projection
mismatch separately. Reading, rendering and HEARTBEAT do not repair an intent,
create progress, initialize unreadable state, or advance timestamps.

An authorized next write encountering any pending intent returns a
needs-reconciliation result without publishing. A separate reconciliation
authorized for the affected task holds the exclusive lock. It syncs the
currently visible shared-metadata directory before classifying the intent,
then verifies the exact expected or intended per-task record digest and
immutable files.

If the intended operation ID, target revision and record digest are present,
the immutable digests match, and metadata durability is confirmed, report
**committed** and clean the intent. Syncing the visible target may establish
its durability; reconciliation classifies that commit before another task
publishes anything and reports it to its authorized caller. While the current
record retains that operation ID, read-only classification can return
committed. After a later task mutation, an old expected revision rejects
replay; the caller must inspect historical evidence instead.

If the verified expected record remains visible after directory sync and the
target is absent, report **rejected/aborted**; staged files remain
identifiable. Durably burn any reserved submission number in shared metadata
while retaining the intent, then clear it. A crash during the burn is
classified from the same intent and the expected record with only its
allocator advanced; the burn is idempotent. Burning a number is allocator
bookkeeping, not a task mutation: it does not advance the task revision or
timestamps. After a crash between the burn and intent clear, a retry recognizes
the same intent, expected task record with only its next N advanced, and the
already-burned N; it clears the intent without burning a second number. The
aborted ID cannot be submitted again because operation IDs are internal and
classification is read-only.

If metadata, a sync result, the target record digest or a referenced file
cannot be established, report **unknown** with task ID, expected revision,
operation ID and N. Preserve the intent and block every new shared-metadata
replacement. Reconciliation may restore only a verified immutable version or
require an explicit authorized source; it never fabricates a body or decision.
Supported writes go through the CLI. This detects accidental out-of-band edits
by cooperating tools, not a process that can rewrite the underlying store.

| Situation                                                       | Observable result                                                                                                                                    |
| --------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| Wrong authority, stale revision, ineligible N or oversize input | Reject before intent; no task mutation or timestamp advance.                                                                                         |
| Crash before durable intent                                     | No reserved N and no published operation.                                                                                                            |
| Durable intent but no metadata commit                           | Old task record remains visible; staged files are identifiable, and reconciliation aborts the operation and burns N.                                 |
| Metadata commit, then projection, stdout or cleanup failure     | Committed fact remains inspectable; read-only classification returns its current outcome, and a new request with the old revision cannot reapply it. |
| Metadata replacement or read outcome uncertain                  | Return unknown with operation identity; preserve intent and block all new shared-metadata writes.                                                    |
| Body, submission, decision or metadata mismatch                 | Report inconsistency; no silent adoption, empty reset or reader-side repair.                                                                         |

## 4. Context recovery and boundaries

After verifying workspace and role, a fresh agent reads its assigned tasks and
acceptance obligations, then necessary ancestors in reading order, including
closed or differently owned ancestors. Existing read-only recall fills gaps.
The agent decides what to do; the toolkit verifies current facts and explicit
operations. A successor is an ordinary task with the current objective,
retained constraints and decisions, completed and remaining work, owner, next
action and predecessor reference. Create and verify it before closing the
predecessor; there is no cross-task transaction or migration engine. Record
the exact artifact revision and evidence needed to evaluate a submission when
relevant, without a mandatory artifact graph or watcher.

Closing a task does not cancel processes, discharge mail obligations, resolve
unknown external effects or replace human and execution approval. Parent,
dependency and successor references do not synchronize state or transfer
authority, acceptance or human permission. Keep one list/board read model; add
no next/check/resume command, task Skill, scheduler or daemon. HEARTBEAT remains
a notification.

## 5. Verification required for #1135

Exercise forged self-grants in assignee body updates, stale parent grants,
closed parents, and wrong workspace, role or exact child body at registration;
reject top-level CLI registration until a trusted receipt source exists, then
test forged, mismatched and replayed receipts;
concurrent expected-revision updates; delayed accept and close after
reopen; reassignment A → B → A; return followed by a new N; interruption at
each write and sync boundary on both filesystems; unknown rename or sync
outcomes; immutable-content conflicts; output failure after commit; unchanged
timestamps on reads, rejects and no-ops; and another task's write blocked by
an unknown intent, then proceeding after its verified resolution without
changing that task's revision. Test supported CLI writes against out-of-band
body and generated-header edits. Crash and retry between allocator burn and
intent clear must not burn a second N or advance the task revision. Verify old
records before migration and keep them authoritative until the migration
commits. A bounded fresh-agent
continuation with real context remains necessary for #1062/#1135: synthetic
transitions and fixtures alone cannot establish that an agent recovered the
work correctly.
