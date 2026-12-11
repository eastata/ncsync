# OpenSpec Workflow Specification

## Purpose

Distribute well-sized implementation across inexpensive, small-context workers
while retaining honest semantic review and verification. Optimize whole-workflow
effort: bootstrap, rereads, supervision, retries, checks and human intervention,
not merely worker price. This is cooperative development tooling, not a security
boundary or a second project inside each feature.

## Requirements

### Requirement: Explicit activation and primary phases
The user SHALL select the `openspec` primary agent to activate this workflow.
Only that primary SHALL load ops-context and the phase skills. Ordinary Build
editing of workflow tooling SHALL NOT activate it. The primary/model remain
user-selected; phase self-review SHALL NOT claim independence.

#### Scenario: Independent implementation
- **WHEN** an approved implementation task is ready
- **THEN** the supervisor delegates to the configured inexpensive ops-task child, not an expensive replacement or the primary.

### Requirement: Relevant approval dependencies
Planning SHALL produce complete, strictly validated proposal, design, delta specs
and task contracts. Review SHALL require READY_FOR_REVIEW; apply SHALL require
APPROVED. Approval identity SHALL cover normalized change artifacts, engineering
requirements and permanent product specs explicitly referenced with backticked
`openspec/specs/CAPABILITY/spec.md` paths in design.md. Reviewers SHALL verify that
dependency list. Checkboxes and reports SHALL NOT affect product approval.
Tooling, unrelated specs and equivalent mechanical report fixes SHALL NOT
automatically invalidate product approval. Material product/scope/safety changes
SHALL receive appropriate review and invalidate affected task/dependent evidence.

#### Scenario: Tooling refactor
- **WHEN** equivalent helper code changes but product requirements do not
- **THEN** the supervisor inspects the change and records affected-task/source reconciliation without repeating product planning; checks on changed source are rerun.

#### Scenario: Changed requirements
- **WHEN** a declared requirement or task contract changes
- **THEN** implementation stops for current plan/review and explicit affected-task reconciliation; prior attempts/checks remain evidence, not passes for the new requirements.

### Requirement: Decompose before implementation
Plans SHALL have at most 20 ordered, independently delegable TNN tasks. Each SHALL
have one coherent behavior, known interfaces/dependencies, a small relevant file
set and exact focused assertions/checks. Estimate useful implementation budget
AFTER startup and verification in the actual 24-step turn; target one turn.
Broad runtime/scheduler/listener/audit/shutdown integration SHALL be split before
launch. An indivisible concurrency invariant SHALL retain compatible production
and fake contracts rather than being fragmented unsafely.

#### Scenario: Oversized integration
- **WHEN** startup plus implementation and verification cannot fit a useful turn
- **THEN** review requires decomposition/interface clarification, not three planned exhaustion rounds.

### Requirement: Minimal sufficient worker input
Workers SHALL require only their compact agent, injected repository safety
instructions and the task packet, not ops-context, whole workflow/engineering
specs, phase reports or execution journal. The packet SHALL include objective,
non-goals, interfaces/dependencies, relevant requirement/invariant excerpts,
scope, progress, acceptance and exact checks. Workers SHALL inspect relevant code
and tests and request specific missing facts rather than ingesting full history.

#### Scenario: Fresh task
- **WHEN** a small independent task launches
- **THEN** its generated packet is at most 8000 characters and its budget explicitly allocates startup, implementation and verification, leaving a reporting step.

### Requirement: Simple bounded execution
The helper SHALL atomically record queued/running/needs-work/blocked/done tasks,
one pending reservation at most, actual child identity, source identity, changes,
checks and concise handoff evidence. It SHALL reserve before launch, attach the
native child ID and retain attempts on resume. There SHALL be at most six turns
per task and 61 per change, including follow-ups. Fresh workers SHALL remain
normal for independent tasks; a bounded same-child follow-up MAY be used for a
small correction when cheaper than rebuilding context. Models SHALL NOT change
silently or use an unverified unavailable ID.

#### Scenario: Useful partial work
- **WHEN** a stopped child leaves useful in-scope work
- **THEN** the supervisor inspects it, records the exact remaining gap and continues within the same ordinary bounded task path.

#### Scenario: No progress or repeated exhaustion
- **WHEN** two consecutive turns make no useful progress, two exhaust their budget, or a task/change ceiling is reached
- **THEN** implementation stops for changed decomposition/context or design review; no exception-specific extension/grant protocol is used.

#### Scenario: Explicitly revised execution policy
- **WHEN** the user requests a bounded policy increase and the supervisor updates and tests the shared limits after inspecting the blocker and narrowing remaining work
- **THEN** the revised limits count every existing attempt, including retired tasks and follow-ups; no journal, pause, acceptance, no-progress or exhaustion history is reset, and normal review/reconciliation is still required.

### Requirement: Tool-owned reporting and ordinary repair
Tooling SHALL fetch the stopped child's response and actual changed paths/tree
without requiring model-generated hashes/manifests/identity/validation arrays.
A ready/SUCCESS claim SHALL NOT constitute acceptance. Missing/malformed JSON,
useful partial progress, actual check failure and semantic rejection SHALL be
recorded distinctly. Missing metadata SHALL NOT spend a new implementation turn
when the child/tree can be identified. Scoped lint, assertion and ordinary
acceptance repairs SHALL use the same iteration path, including reopening an
accepted task after a later failure.

#### Scenario: Malformed report with correct work
- **WHEN** the stopped child's final response is malformed but its scoped work satisfies acceptance and actual checks pass
- **THEN** the supervisor may accept inspected work without launching a metadata-repair worker or inventing a check pass.

### Requirement: Stops, pauses and safe resume
Unknown child identity/termination or live background work SHALL prevent another
launch. Explicit user pauses/withheld continuation SHALL be honored exactly.
Capturing and reviewing stopped work MAY continue during a pause, but new
implementation/checks SHALL NOT. Start/resume SHALL preserve budgets and SHALL
NOT clear a pause; only a later explicit user continuation request may do so.
Real conflicts, unsafe scope and design uncertainty SHALL stop for resolution,
not weaker acceptance. Source changes outside scope SHALL be retained and
explicitly reconciled, never discarded automatically.

#### Scenario: Supervisor interrupted between launch and attach
- **WHEN** a reservation has no known child
- **THEN** recover identity from native launch evidence and attach it; do not infer that no child ran and relaunch.

#### Scenario: Worker launched before reservation
- **WHEN** a fresh worker was mistakenly launched before its reservation
- **THEN** recovery requires its unique native parent launch and matching child assignment, verified stopped child and background work, and an inspected reservation baseline; record the actual packet and sequencing error without erasing the attempt, and capture and review changes through the ordinary scope and check gates.
- **AND** missing or ambiguous evidence blocks recovery and another launch; unrelated recovery tooling edits require explicit attribution and current checks.

#### Scenario: New supervisor
- **WHEN** a session resumes
- **THEN** it retains all attempts, reconciles pending work and checks source/environment before continuing.

### Requirement: Accurate checks and proportional acceptance
Exact approved checks SHALL run through the helper, capturing invocation,
environment identity, source hash, actual exit/result, time and retained output.
Worker checks SHALL have a 90-second process-group limit; supervisor checks a
900-second limit. Shell/background work SHALL be known stopped before advancing.
Check source mutation SHALL be a failure, not acceptance. Cache reuse SHALL
require identical source, environment identity and intact logs. Source hashing
SHALL cover tracked/nonignored files, modes, symlink targets and deletions,
excluding change artifacts separately bound by approval.

The supervisor SHALL inspect actual assertions and output, validate focused
filters select promised regressions and reject skipped/excluded tests as passing
evidence. The helper SHALL reject an explicit no-tests-to-run result from a
focused filter even when the command exits zero; selection of every promised
regression and its assertions still requires inspection. Persistence/concurrency review SHALL inspect real storage contracts,
ownership, race boundaries, cancellation and crash/restart cases as applicable.
Run cheap relevant lint/static checks early enough for ordinary correction.
Focused acceptance SHALL NOT substitute for full release checks.

#### Scenario: Actual failure and scoped repair
- **WHEN** a recorded check fails on an attributable in-scope defect
- **THEN** reopen only affected acceptance, perform a bounded ordinary repair and rerun checks on the new source, preserving the original failure.

#### Scenario: Environment changed
- **WHEN** a toolchain, image, service or relevant fixture changes without source changes
- **THEN** change environment_key and rerun; an unchanged source hash alone does not attest the environment.

### Requirement: Final validation and archive
Final report SHALL require all tasks accepted and every focused/final check on
the exact final tree/environment with intact logs. Archive SHALL require current
approval, COMPLETED, checked tasks and matching current journal/evidence.
Native OpenSpec state/errors and initial lifecycle actions SHALL be respected;
all_done alone SHALL NOT prove completion. Only initial lifecycle actions apply,
once before edits/after verified completion, not repeated on progress refresh.

#### Scenario: Source or log changes after checks
- **WHEN** source, modes, environment identity or retained output differs
- **THEN** stale evidence cannot authorize completion/archive.

### Requirement: Useful portable records
Records SHALL preserve progress, source identity, actual checks, real blockers and
handoff essentials without duplicating full manifests in each transition.
Evidence SHALL use repository-relative paths or portable variables; home/checkout
paths SHALL NOT be persisted. Existing archives SHALL remain untouched. The
abandoned v1 journal SHALL NOT be automatically reset, migrated or resumed.
Whole-workflow timing/step/token/cost facts SHALL be separated from estimates;
missing telemetry SHALL NOT be described as measured savings.

#### Scenario: Historical work
- **WHEN** archived evidence is inspected to improve this workflow
- **THEN** inspect it read-only; no compatibility migration/rollback subsystem is required.

## Task and helper reference

Each checkbox has one indented Scope, Acceptance, Category, Environment and
Validation line; paths/commands use backticks. Categories/environments:
host-unit/host, linux-storage/linux, workflow-control/host,
compose-functional/compose, documentation-build/host-toolchain.
Final validation includes `go vet ./...`, `make lint`, `make workflow-test` and all
applicable engineering/release checks. `## Linux validation` lists approved Go
test commands requiring Linux. Native Linux is sufficient; macOS can use the
pinned local Linux container, not a production/remote daemon.

Every change ends with `TNN: Reconcile documentation`, Scope `docs/**`,
documentation-build/host-toolchain, Validation `scripts/check-docs.sh`, and
Acceptance: "Compare the proposal and implemented changes with `docs/`; update
affected guides or record why no update is needed; build the site." Include the
site check in final validation. Docs use pinned container tooling, read-only
inputs and disposable output; missing Docker/image prerequisites are not passes.

`python3 scripts/openspec-gate.py execution CHANGE --op OP --data 'JSON'`:

| OP | Input / result |
| --- | --- |
| start | environment_key; initialize/resume without resetting budgets/pause |
| status | compact tasks/pending/launch count and requirement freshness |
| usage | deduplicated known phase/worker session cost/token snapshot; missing data remains unknown |
| prepare | task_id, context {objective, non_goals, interfaces, invariants, progress}, budget {startup, implementation, verification}, optional same-task session_id |
| attach | actual fresh child's session_id |
| finish | automatically fetch stopped child's report, identity, changes, source and session step/tool totals |
| review | task_id, accepted boolean, progress useful/none, concrete evidence, reason if not accepted; may review again without a worker |
| validate | exact approved command; helper selects required environment and captures result |
| pause | reason; do not infer later continuation |
| resume | user_requested:true, evidence of explicit continuation |
| reconcile | affected_tasks, evidence after any necessary product review; retain history and bounds |
| report | authoritative final-tree checks and journal identity |

Phase reports use `record CHANGE --phase plan|review|apply --data 'JSON'`.
Successful decisions are READY_FOR_REVIEW, APPROVED, COMPLETED. BLOCKED/REJECTED
with a reason replaces earlier success while preserving it under a distinct name.
The helper supplies native session/model identity, approval fingerprint and final
check evidence. Archive writes its outcome in the archived change.

There are no special lint grants, corrective-recovery types, same-tree review
rounds, reauthorization cascades, rollback/restart engine or historical migration.
Use native child sessions/notifications and explicit user decisions for real
scope/safety changes. Step counts are not token/cost/wall-clock guarantees.
Permissions and hashes cannot prove semantic correctness or constrain arbitrary
programs run by allowed development tools; inspect real evidence.
