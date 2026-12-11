---
name: ops-apply
description: Supervise small inexpensive workers with compact task packets and captured checks.
metadata:
  opencode/autoinvoke: false
---

Use only in the selected `openspec` primary agent. Otherwise ask the user to
select it. Reuse ops-context bootstrap; refresh only changed/missing inputs.
The primary plans/reviews/supervises; ops-task workers implement application work.
Keep the user's primary model and configured inexpensive worker model. Verify
availability before any proposed model change; never silently override it.

## Start or resume

Run `python3 scripts/openspec-gate.py check-apply CHANGE`. Missing/stale product
approval needs ops-plan/ops-review; an equivalent tooling edit does not.
Obtain `openspec instructions apply --change CHANGE --json` once per start/resume,
read its contextFiles in the supervisor, and respect blocked/errors. Handle initial
lifecycle.before once before edits and initial lifecycle.completed once after
verified completion, following returned handling and permissions. Record handled
actions in phase evidence; do not repeat on refresh/resume. Unsupported actions
block. Refresh progress after checkboxes change, ignoring refresh lifecycle fields.

Use `python3 scripts/openspec-gate.py execution CHANGE --op OP --data 'JSON'`.
`start` takes environment_key, a concise identity of platform, pinned toolchain,
container images and relevant service/fixture state. Change it when those change.
It resumes, never resets budgets or clears a user pause. `status` shows progress.
Recover/attach any pending child from actual launch evidence and capture it only
after known stopped; unknown identity/termination blocks another launch.

If a fresh worker was mistakenly launched before its reservation, do not use
normal attach or edit the journal. After it stops, inspect the native launch,
assignment and source baseline, then use `recover-early` with `session_id` and
`evidence` explaining the sequencing error and baseline. The helper verifies the
parent launch and child assignment, records the actual packet alongside the
reservation, and retains the attempt and all ordinary capture/review checks.
Unknown or ambiguous evidence still blocks. Capture via `finish`; inspect any
out-of-scope changes and reconcile separately before review. Tooling edits made
during recovery also change the source tree and need explicit attribution and
current checks; they are not worker changes merely because capture includes them.

## Size before launch

One task means one coherent behavior, known interfaces, small relevant file set,
and focused assertions. Inspect actual implementation first. Keep an indivisible
concurrency invariant and its production/fake contracts together. Split oversized
runtime/scheduler/shutdown/audit integration before launch. Do not budget three
near-certain exhaustion rounds.

`prepare` takes task_id, a context object with objective, non_goals, interfaces,
invariants (include relevant engineering/product excerpts), and progress; plus
budget with positive startup, implementation and verification step estimates
totaling at most 23. Explain file locations/interfaces in the packet rather than
making the child rediscover them. This is an estimate, not a token guarantee.
Target one turn; the six-turn task ceiling is for ordinary corrections, not
planned exhaustion. The generated packet is at most 8000 characters.

Launch ops-task with that packet, identifying yourself as the openspec supervisor
using ops-apply. Immediately `attach` the returned session_id. No worker skill or
full specification bootstrap is required. Only one worker may run at a time.
For a small correction compare reusing its context (`prepare` with session_id,
then subagent with the same sessionID) against a fresh worker with compact handoff.
Same-child follow-ups still consume a turn and retain the configured model/steps.

## Capture, verify, iterate

Workers run focused checks through `execution --op validate --data
'{"command":"EXACT CHECK"}'`. The helper captures command, source, environment,
exit and logs, with a 90-second worker timeout; longer checks belong to the
supervisor (900 seconds). Alternatively run checks after the child stops. Cached
evidence requires identical source/environment and intact logs. Never credit
excluded Linux tests, empty test filters, skipped tests or a SUCCESS/ready label.
Inspect selected tests/output and actual assertions against each acceptance item;
persistence/concurrency work needs concrete semantic inspection of races,
cancellation, crash/restart and real storage contracts.

After the native completion notification, `finish` fetches the stopped child's
final response, identity, actual changes and resulting tree automatically. Missing
JSON/metadata is a reporting issue, not a failed implementation or a passing check.
Inspect useful partial work, malformed reporting, actual verification failures
and semantic rejection separately. Run missing checks and `review` the same
captured work; do not spend a worker just to reconstruct metadata.

`review` takes task_id, accepted boolean, progress useful/none, evidence citing
implementation/assertions/output, and reason for any remaining gap. Passing
task checks on the current tree/environment are required for acceptance. The
helper marks checkboxes. A rejection or partial result becomes needs-work;
give the next worker the exact gap and current progress. Routine scoped lint,
assertion and acceptance fixes use this same path, including reopening done
work via review after a later failing check. No diagnosis/grant/lint-only protocol.

Stop on real requirement conflicts, unsafe scope or uncertain design. Two
consecutive no-progress turns, two budget-exhausted turns, six task turns or
61 total turns stop implementation; revise decomposition/context, don't add
rounds. Keep earlier attempts and all source. `reconcile` records affected task
IDs and concrete evidence after any necessary product review; it is not a budget
reset or authorization to weaken requirements. Explicit pauses use `pause`;
only a later explicit user request permits `resume` with user_requested:true
and evidence. A pause permits capturing/reviewing stopped work, not new checks
or implementation.

Only an explicit user-requested, tested shared policy revision may change the
numeric ceilings; it still counts all prior attempts and does not clear pauses,
no-progress/exhaustion history or required review. Never edit a journal to grant
extra turns or treat a higher ceiling as permission for planned exhaustion.

## Completion and change handling

Checklist order is the default execution order, not an immutable dependency graph.
`status` returns `execution_order` and `next_task`. If reopened acceptance depends
on later corrective tasks, do not prematurely accept it or launch around the helper.
Use `reconcile` with `affected_tasks`, concrete `evidence`, and `execution_order`:
a full list of every current task ID exactly once, with repairs before reacceptance
and real product prerequisites respected. For example, if T01 needs T02's repair:
`{"affected_tasks":["T01"],"evidence":"Reviewed repair uses retained T01 interface; T01 acceptance stays open until T02 passes.","execution_order":["T02","T01","T03"]}`.
This records the old/new order without changing task contracts, product approvals,
attempts, budgets, pauses or acceptance requirements. Review captured stopped work
before any further launch; the reordered predecessor still needs acceptance before
the next worker. Supervisor-only re-review does not need a worker turn.
The override persists across equivalent source/tooling reconciliation; a changed
plan invalidates it and defaults to the new checklist order unless reconciliation
explicitly supplies a replacement. Inspect the returned order before continuing.
An actual cycle in required behavior/interfaces cannot be solved by an order
override: stop for replan/review to separate retained interfaces, corrective work
and final acceptance. Never reinterpret or weaken requirements to obtain an order.

Run applicable cheap lint/static checks early, not only at release. `validate`
can run any approved check while no worker is pending, including before all tasks
are done. Attribute failures and reopen only affected acceptance, preserving the
failure evidence. Final focused/release checks remain distinct; final `report`
requires all tasks done and every required check on the exact final source and
environment with intact logs. Reconcile docs semantically; a site build alone
does not establish accuracy.

Product/scope/safety requirement changes need review of affected requirements
and tasks/dependents. Declare relevant permanent spec paths in design.md using
backticks. Engineering is always a dependency; tooling is not automatically one.
For an equivalent workflow refactor or inspected external source change, use
`reconcile` with affected_tasks and evidence; rerun checks on changed source but
do not replan unchanged product requirements. A verified new primary may reconcile
before `start` when unaccounted source prevents registration. If a captured
attempt has scope_ok:false because of inspected unrelated work, explicitly list
all of that attempt's out-of-scope paths in `external_files` when reconciling its
task. This appends attribution evidence without changing the original capture;
review is still required before another worker, and acceptance still needs
current passing checks. Do not classify unexplained worker edits as external.
Never claim hashes prove semantic
equivalence. Journals from the abandoned branch are read-only archive evidence,
not resumable v2 executions; do not reset, migrate or roll them back automatically.

After final report and lifecycle completion, record apply COMPLETED with `record
CHANGE --phase apply --data ...`, including inputs/actions/outputs, lifecycle
evidence and unresolved_issues:[]; tooling supplies authoritative final checks.
Otherwise report partial progress, real blocker and next safe step honestly.
Record measured whole-workflow cost/steps/timing when available, including primary,
bootstrap, retries and tests; label estimates and unavailable telemetry explicitly.
`usage` deduplicates known primary/phase/child sessions, including same-child
follow-ups; its snapshot may include unrelated primary work and is not a measured
savings claim. Missing cost/tokens stay unknown; record human effort separately.
