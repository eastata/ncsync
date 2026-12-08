# OpenSpec Workflow Specification

## Purpose

Project workflow for planning, self-reviewing, supervising implementation and
archiving OpenSpec changes in the current primary session using project skills.
Only implementation tasks use subagents. This is a cooperative
control, not a security boundary against users, arbitrary code, shell access or
configuration changes. The primary session may change workflow controls when
explicitly requested by the user; workers SHALL NOT change them.
GitHub Actions and other `.github/` files are implementation, not OpenSpec
workflow controls, and workers MAY edit them within approved task scope. This
does not unprotect agent instructions or other independently protected controls
that happen to reside under `.github/`.

## Requirements

### Requirement: Skills in the primary session
Planning, review, implementation and archival SHALL use `ops-*` skills in the
current primary session. The primary agent and model are user-selected. Only
task workers require the configured agent and model. Skills add instructions,
not permissions or isolation.

#### Scenario: Same-session phases
- **WHEN** planning and review run in the same primary session
- **THEN** the workflow accepts their current reports without claiming independent review.

### Requirement: Complete planning and self-review
Review SHALL require complete planning, strict OpenSpec validation and a current
`READY_FOR_REVIEW` report. Implementation SHALL require an `APPROVED`
self-review and a passing apply gate. Rejection SHALL return to planning and
review. Changes to approved artifacts, permanent specs
or workflow controls SHALL invalidate approval; task completion checkbox changes
and execution evidence SHALL NOT change the planning fingerprint.

#### Scenario: Approved artifacts change
- **WHEN** requirements, design, task descriptions or workflow controls change
- **THEN** implementation stops until current artifacts are reviewed again.

#### Scenario: Workflow controls change during execution
- **WHEN** current planning and review approve unchanged started-task requirements after a workflow-only source transition, no workers are pending and accepted tasks have been independently reverified
- **THEN** the supervisor may reauthorize the existing journal with comparison and acceptance evidence, preserving all reports, source transitions, worker rounds and budgets.

#### Scenario: CI requirements change after completion
- **WHEN** an explicitly requested engineering change only changes CI test placement, without changing the completed change's acceptance or required local checks
- **THEN** the supervisor may reconcile the requirements and reauthorize the existing journal, rerun required checks on the new tree and record a new apply report before archive.

### Requirement: Canonical apply control
The supervisor SHALL read apply instructions/context on each start/resume, respect
CLI state/errors, and handle initial lifecycle actions exactly once within its
authority. It SHALL refresh task identity/location/progress after checkbox changes.
All-done SHALL NOT replace verified evidence. Unsupported tracking SHALL block.

#### Scenario: CLI reports blocked
- **WHEN** apply instructions report blocked or an initial lifecycle error
- **THEN** no task worker starts and no implementation mutation occurs.

### Requirement: Independently delegable task contracts
Changes SHALL contain at most 20 dependency-ordered, independently delegable and
testable tasks with stable unique `TNN` IDs, explicit file scopes, acceptance and
exact focused checks. Planning and review SHALL classify each check by test
category and required environment before implementation, and SHALL verify
feasibility and human-managed control edits. Final checks SHALL include all
applicable categories and engineering gates.

#### Scenario: A task is too broad
- **WHEN** a task cannot be independently implemented and tested within bounded rounds
- **THEN** review rejects it or implementation reports NEEDS_DECOMPOSITION rather than expanding scope.

#### Scenario: Linux-only tests on macOS
- **WHEN** a task includes Linux-only storage regression tests on a non-Linux host
- **THEN** the task declares `linux-storage` and `linux`, and the supervisor requires actual Linux execution rather than counting excluded tests or requiring a Compose stack.

### Requirement: Final documentation reconciliation
Every proposed change SHALL end its implementation task list with a bounded
documentation reconciliation task that compares the proposal and implemented
changes with `docs/`, updates affected guides or records why no edit is needed,
and builds and checks the site. Final-tree validation SHALL repeat the site check
on the completed tree. Planning and review SHALL block if the task is missing.

#### Scenario: A change has no user-visible documentation impact
- **WHEN** the final task finds no affected guide
- **THEN** it records the comparison and reason without unnecessary edits and still runs the site check.

#### Scenario: Site tooling is unavailable
- **WHEN** the site or its required toolchain is unavailable
- **THEN** implementation or final validation reports blocked rather than skipping the task or treating the build as passed.

#### Scenario: A started plan predates this requirement
- **WHEN** adding the final task changes an already-started execution's approved task list
- **THEN** the supervisor preserves its journal and stops for replanning and human reconciliation rather than silently resetting or bypassing the execution controls.

### Requirement: Isolated bounded workers
The supervisor SHALL implement no code and launch only fresh Luna `ops-task`
children sequentially, with one narrow approved task prompt each. Workers SHALL
NOT ask the user, delegate or change controls/requirements. Workers SHALL have
24 steps and shell timeouts of at most 120 seconds, reconciling background work.
Supervisors SHALL preserve state when stopping; the primary agent's own step
limit is not controlled by the skill.

#### Scenario: Worker reaches effort limit
- **WHEN** useful safe work cannot fit in the remaining worker steps
- **THEN** the worker returns IN_PROGRESS/BUDGET_EXHAUSTED with a concrete handoff rather than continuing indefinitely.

### Requirement: Durable budgets and sequential execution
The helper SHALL atomically persist serialized execution, reserve before launch
and attach actual child IDs. Limits SHALL be 1..3 initial rounds per task, one
possible extra recovery round, and 40 launches per change. Interruptions/repairs
SHALL consume budget; resumes SHALL NOT reset it. Only an explicitly
user-requested rollback and fresh execution under the restart procedure may
retire a budget. Pending workers/evidence SHALL
be reconciled first. Only the helper SHALL change exact checkbox bytes.

#### Scenario: Supervisor session changes
- **WHEN** a new supervisor resumes a partially implemented change
- **THEN** it retains all earlier rounds and budgets and reconciles any pending child before starting a new one.

### Requirement: Explicit rollback and fresh start
A primary session MAY restart a change only at the user's explicit request.
The helper SHALL preview a verified rollback, require explicit confirmation,
stop if workers or background work are active or source changes are
unaccounted, restore only provable pre-execution bytes, preserve unrelated
changes and retain retired evidence. Planning artifacts remain, but task
checkboxes and approval/apply evidence are reset for a fresh plan and review.
An interrupted restart SHALL block further phases for human reconciliation.

#### Scenario: Unrecoverable baseline
- **WHEN** a changed file's original content cannot be verified and reconstructed
- **THEN** restart stops without altering files or approvals.

#### Scenario: Successful restart
- **WHEN** the user explicitly confirms the current rollback preview and every changed file is safely recoverable
- **THEN** the helper rolls back the change's accounted implementation, retains the prior evidence separately and requires fresh plan and review before apply.

### Requirement: Explicit outcomes and one recovery
Workers SHALL report SUCCESS, IN_PROGRESS or BLOCKED with reasons and evidence.
SUCCESS SHALL require acceptance and required passing checks. IN_PROGRESS SHALL
name remaining work without blockers; BLOCKED SHALL name its blocker. Recovery
SHALL follow the transition policy below: one diagnosis of at most three targeted
inspections/checks, then at most one evidenced, final, in-scope recovery per task.

#### Scenario: Correctable blocked worker
- **WHEN** a worker reports MISSING_CONTEXT and an objective in-scope fact resolves it
- **THEN** the supervisor may record one correction and launch one fresh recovery, which must succeed.

#### Scenario: Claimed success fails acceptance
- **WHEN** independent acceptance inspection finds a specific correctable in-scope gap in an unaccepted SUCCESS, including a corrective recovery that made useful progress
- **THEN** the supervisor records the rejection and evidence without accepting or rewriting the original report, and may continue within the remaining initial budget; otherwise it may diagnose once and launch the single bounded corrective recovery if unused.

#### Scenario: A stopped worker's report is malformed
- **WHEN** an invalid-report worker is proven stopped and made useful in-scope source progress, with no indicated terminal blocker
- **THEN** the supervisor may use a remaining initial round to finish the unchanged task; the invalid report is retained and is not evidence of passing checks or acceptance.

#### Scenario: Unrealistic requirements
- **WHEN** observed behavior makes an approved requirement infeasible or contradictory
- **THEN** the worker reports REQUIREMENT_CONFLICT and the supervisor stops rather than weakening acceptance or spending repeated rounds.

#### Scenario: Human resolves a false handoff conflict
- **WHEN** a stopped `REQUIREMENT_CONFLICT` is objectively caused by a false factual claim in a handoff, the user explicitly reconciles the evidence, and approved task requirements remain unchanged
- **THEN** the supervisor records the resolution through `reconcile-blocker`; the helper preserves the original report and budget and permits at most one already-budgeted initial continuation, without recovery or requirement changes.

### Requirement: Final-tree validation and bounded repair
The helper SHALL run required focused/final checks on the final tree with a
900-second process-group timeout, logs and same-tree caching. It SHALL record
actual results and reject source mutation. An attributable final FAIL MAY reopen
one approved task using its same recovery budget; repair SHALL reverify acceptance
and final checks. Uncertain redesign or exhausted recovery SHALL block.

#### Scenario: Focused checks pass but integration fails
- **WHEN** a final check exposes an in-scope regression clearly attributable to a successful task
- **THEN** that task may use its unused single recovery, followed by final-tree validation; otherwise the supervisor reports BLOCKED.

#### Scenario: A defect is found before all tasks complete
- **WHEN** an approved check on the accounted current tree fails and the supervisor can clearly attribute it to one accepted task
- **THEN** that task may consume its same single recovery for a narrowly scoped repair, after one bounded diagnosis and before resuming ordered work; failed repair stops.

### Requirement: Recorded reports and archival
Phases SHALL record the shared report contract automatically. Archive SHALL
require current approval, COMPLETED, completed checkboxes,
no unresolved failures and matching journal/final-tree evidence. Worker evidence
SHALL verify fresh parentage, one prompt, models, steps, stopped background work and sequential
times. Reports SHALL use newest-first pagination; archive SHALL review semantics.

#### Scenario: Source changes after successful tests
- **WHEN** implementation bytes, file modes or retained check logs change before archival
- **THEN** the archive gate rejects the stale evidence.

### Requirement: Portable workflow paths
New OpenSpec instructions, artifacts, evidence and validation SHALL use
repository-relative paths or portable variables for repository locations.
Machine-specific checkout paths and personal home paths SHALL NOT be persisted.
Runtime-only absolute paths needed by operating systems or containers MAY be
resolved dynamically and SHALL NOT be exposed in persisted workflow evidence.

#### Scenario: Linux container validation
- **WHEN** a Linux validation runs from a checkout at any location
- **THEN** it uses that checkout dynamically and records a reproducible portable invocation.

#### Scenario: Workflow evidence contains a personal path
- **WHEN** a new report, journal, or check log would contain a personal home or absolute checkout path
- **THEN** the workflow prevents the path from being persisted and does not claim an unverified validation passed.

### Requirement: Workflow path validation
Workflow validation SHALL exercise portable path recording and detect
machine-specific paths in newly created workflow evidence. Historical archives
and ignored local IDE state SHALL NOT be changed by this change.

#### Scenario: Checkout is relocated
- **WHEN** validation runs from a checkout at a different location, including a path with spaces
- **THEN** recorded invocations and the path validation remain portable.

#### Scenario: Existing historical evidence
- **WHEN** existing archives contain machine-specific paths
- **THEN** they remain untouched and are not represented as already sanitized.

## Models and operation

Use `ops-plan`, `ops-review`, `ops-apply`, and `ops-archive`
in the primary session. The user chooses its agent and model; no particular
primary model or separate session is required. `ops-task` is a child-only
agent using `openai/gpt-6-luna-flex`. Planning accepts a request; later phases
use the change ID and saved evidence. Each phase stops after its own work unless
the user requests multiple phases.

### Transition policy

| Outcome | Next action |
| --- | --- |
| SUCCESS | Independently verify acceptance; if satisfied complete checkbox and advance; if a correctable gap is found record rejection and continue with useful source progress and initial allowance, including after corrective recovery; otherwise diagnose once and use the single corrective recovery if unused |
| IN_PROGRESS with useful progress and initial allowance left | Fresh continuation |
| Invalid report, stopped worker with useful scoped progress and initial allowance left | Retain invalid evidence and use a fresh continuation; independently verify the work |
| User-confirmed false handoff behind `REQUIREMENT_CONFLICT`, with approved requirements unchanged and initial allowance left | Record `reconcile-blocker`; retain the report and budget, then use only the remaining initial round |
| Correctable blocker, no progress, interrupted worker or exhausted initial allowance | One diagnosis pass, then one evidenced recovery or stop |
| Changed/contradictory requirements, unsafe scope, decomposition or user decision needed | Stop for replanning/user direction |
| Unsuccessful recovery other than a rejected corrective SUCCESS with useful progress and initial allowance left | Stop; no further worker round |

Recovery used early consumes existing allowance; only exhaustion permits a
one-round extension. A rejected corrective SUCCESS may use remaining initial
rounds only for an objectively correctable in-scope gap and useful progress;
it does not regain a recovery or extend any budget. An invalid report's actual
scoped source changes are not alone proof of useful progress; the supervisor
must inspect them and any indicated blockers. No task gets a second recovery
under another name. Exhausted budgets remain a deliberate stop: explain the
specific next safe step and offer explicit user-directed workflow reconciliation
or the separately authorized rollback procedure; never silently reset the journal.
Human reconciliation applies only when evidence disproves a handoff fact, not
when approved requirements conflict or application behavior must change. The
helper requires explicit user authority and evidence, binds the record to the
blocked worker tree, permits only intervening approved control-only transitions,
and allows no recovery or budget extension.
Early reopening requires a recorded failure from an approved check and clear
attribution to one accepted task; it consumes the same one-recovery budget as
final validation and cannot expand the task scope. The supervisor must stop on
failed repair, uncertain attribution, redesign or missing authority rather than
creating an unapproved repair task. Unknown child identity/termination, corrupt or missing
evidence or unaccounted source changes block automatic continuation. A stale
approval permits only the narrow reauthorization described above, not a budget
reset or unreviewed implementation. A separately requested restart is not
reauthorization and requires the rollback procedure. Retain
partial changes; a journal write interrupted before its checkbox update is
repaired from journal state, never by discarding history.

Canonical lifecycle handling takes actions only from the initial apply response:
before once before edits, completed once after verified completion, both following
lifecycle.handling. Refreshes only check task progress. Permissions still apply;
an unsupported lifecycle action needs human authority, not a bypass.

### Task artifact format

Each checkbox has exactly one indented Scope, Acceptance, Category, Environment
and Validation line. Category is `host-unit`, `linux-storage`,
`workflow-control`, `compose-functional`, or `documentation-build`;
Environment is `host`, `linux`, `compose`, or `host-toolchain`.
`documentation-build` uses `host-toolchain` and the exact check
`scripts/check-docs.sh`, with local Docker and the pinned prebuilt documentation
image provisioned before execution. Site tools run inside the container, not
installed on the host; image acquisition may require network, but checks run
offline with read-only source inputs and disposable output. A package check may contain more than one
category; choose the strictest applicable environment and describe mixed coverage
in the contract.
Scopes and commands use backticks. Scope paths are repository-relative and
cannot authorize workflow-control edits. Exact commands must be supported by the
setup-managed validation allowlist; unsupported commands need setup/human action.
GitHub implementation files are included in source-tree attribution and final
validation, not the planning fingerprint; unaccounted edits still block execution
and archive. Changes to independently protected controls still invalidate approval.
Reserve the last task slot for `TNN: Reconcile documentation`, scoped at least
to `docs/**`. Its Acceptance line SHALL contain the exact sentence: "Compare the
proposal and implemented changes with `docs/`; update affected guides or record
why no update is needed; build the site." Add change-specific acceptance and
related README/example/test scopes where necessary. It uses
`documentation-build`, `host-toolchain`, and `scripts/check-docs.sh`. Include
that command in final validation as well. The gate checks this structure;
reviewers and supervisors still verify the comparison and documentation
semantics. Earlier tasks must still deliver their own documentation and tests.

```markdown
## Implementation
- [ ] T01: Handle empty input
  Scope: `internal/example/*`
  Acceptance: Empty input returns an empty result without changing nonempty behavior.
  Category: host-unit
  Environment: host
  Validation: `go test ./internal/example`

- [ ] T02: Reconcile documentation
  Scope: `docs/**`
  Acceptance: Compare the proposal and implemented changes with `docs/`; update affected guides or record why no update is needed; build the site.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

## Final validation
- `scripts/check-docs.sh`
- `go vet ./...`
- `make lint`
- `make workflow-test`
- `go test -race ./...`
- `scripts/integration.sh`

## Linux validation
- `go test -race ./...`
```

Use `make lint` for the repository-pinned linter. Review README/examples and
include all applicable engineering checks; do not omit milestone checks merely
because the helper only structurally requires the common subset.
List final Go checks that must run on Linux under `## Linux validation`; Linux
task checks also require Linux. The canonical check remains the approved Go
command: worker reports include that exact `command`, `environment:"linux"` and
the actual successful shell `invocation`. The helper verifies that invocation
against stopped worker session evidence. Native Linux does not require Docker;
on macOS an isolated local pinned Linux container may supply the environment.
The helper executes final Linux checks natively or in that container, records
environment and invocation, and must not credit macOS-skipped tests.
Documentation worker reports SHALL include `environment:"host-toolchain"` and
the exact `scripts/check-docs.sh` invocation, verified against successful shell
evidence. Final-tree documentation validation runs on the host, records that
environment, and missing tools or failed builds cannot count as a pass.

### Execution helper

All operations use:

```text
python3 scripts/openspec-gate.py execution CHANGE --op OP --data 'JSON'
```

The helper uses OPENCODE_SESSION_ID (or a verified supervisor_session_id in
non-harness use). Operations:

| OP | Payload / behavior |
| --- | --- |
| start | Initialize or resume without replacing an existing journal; narrow reauthorization additionally needs unchanged_started_requirements:true and reauthorization_evidence |
| restart-preview | Verify a user-requested rollback and show its affected files and confirmation token; does not mutate source or progress |
| restart | Require confirmation `restart CHANGE`, preview token, reason and explicit confirmation that external side effects are resolved; restore only verifiable source and retain the retired journal/reports |
| status | Compact progress and advisory per-task next_action; does not return the source manifest |
| usage | Read-only per-session cost/token snapshot for all known phase/worker sessions |
| reconcile-blocker | Preserve a stopped `REQUIREMENT_CONFLICT` report while recording explicit user resolution of a false handoff; permits only a remaining initial continuation when approved requirements are unchanged |
| prepare | task_id, first-round max_rounds/estimate_rationale, handoff_summary, optional recovery |
| diagnose | task_id, observed cause and evidence; persist/resume the single three-inspection diagnosis pass |
| attach | session_id returned by the fresh child launch |
| finish | Exact child report under report |
| worker-failed | worker_failure INTERRUPTED or INVALID_REPORT, failure_evidence; stopped child only; malformed JSON retained |
| reconcile-stale | reconcile one identified, stopped child after the gate-only fix for a contradictory report-validation failure, retaining the original report and reconstructing its pre-control source tree; never resets budgets |
| reject-task | task_id, reason and concrete evidence for an unaccepted SUCCESS; preserves its report and prevents acceptance without recovery |
| complete-task | task_id, acceptance_verified:true, evidence; helper changes checkbox |
| validate | command from the approved checks; execute/cache it with retained output after all tasks complete |
| validate-early | approved check on the accounted tree while accepted and unfinished tasks exist; retain failure evidence for a bounded early repair |
| report | Authoritative apply-report fields after all required final checks pass |

For an explicit user request to roll back and restart, run `restart-preview`
first and inspect every listed path and the stopped-worker evidence. Then use
`restart` with `confirmation:"restart CHANGE"`, the exact preview `token`, a
reason and `external_effects_resolved:true` only after resolving external
effects. The helper retains the old journal, reports and logs under
`reports/retired/`, restores only verifiable files, clears task checkboxes and
requires fresh planning and review. Legacy journals without an initial source
manifest can restart only if their baseline can be reconstructed and verified.
The helper cannot attest ignored files, external services or arbitrary side
effects. Never silently remove an interrupted-restart marker; diagnose and
reconcile the partial operation with the user.

Recovery contains kind CORRECTION, EARLY_VALIDATION or FINAL_VALIDATION, diagnosis,
adjustment and evidence. Validation recoveries also contain failed_check copied
exactly from validate-early or validate respectively.
CORRECTION also covers an explicitly rejected, not-yet-accepted SUCCESS; it
cannot reopen a completed task. A rejected success remains in the journal and
can use a normal continuation only when that round changed source and an initial
round remains. Otherwise it requires the single corrective recovery. Each
rejection must precede a later accepted success. Except for the bounded initial
continuation after rejected corrective success described above, unsuccessful recovery stops.
Reserve diagnose before investigating; its three-inspection allowance is
instruction-enforced and does not restart when the supervisor resumes.
The helper records round_extension only when increasing the original ceiling.
Reauthorization retains old plan/review reports and the journal's prior source
manifest, records a control-only transition or an explicitly requested
engineering test-classification or CI test-placement transition, and requires fresh current plan and
review. The supervisor compares started task requirements with their
original worker prompts and independently reverifies accepted tasks, recording
both comparisons; these are cooperative, not cryptographic proof of past planning
artifacts. Changed engineering requirements require explicit reconciliation
evidence; the transition cannot change application source. Pending workers,
unaccounted implementation changes or unverifiable equivalence block this path.
This also applies after a COMPLETED report: preserve it, repeat required final
checks on the new tree and record a new apply report; old passing checks are not
evidence for the new tree. Run `python3 scripts/openspec-gate.py drift CHANGE`
for read-only fingerprint and source-change diagnostics. New plan reports include
normalized artifact hashes for diagnostics; older reports may not. Hashes cannot
prove that requirements are equivalent, and the diagnostic cannot authorize a
transition.
The current source hash is available through `python3 scripts/openspec-gate.py
tree CHANGE`. It covers Git-tracked and nonignored untracked files, file modes
and symlink targets, excluding change artifacts/execution evidence, which are
checked separately. Ignored files, external tools/services and environment state
are not attested; changes there require invalidating evidence/human reconciliation,
not pretending that an unchanged source hash proves the same environment.

### Reports

The primary session records successful plan, review and apply reports using
`python3 scripts/openspec-gate.py record CHANGE --phase PHASE --data 'JSON'`.
The helper obtains session identity and agent/model from the harness and saves
reports under `openspec/changes/CHANGE/reports/{plan,review,apply}.json`,
preserving older versions. It validates structure and fingerprints, not the
semantic honesty of a same-session self-review. Example shared report:
Rejected reviews and blocked plans replace prior success records so the gate
cannot use an older approval. Archive writes its report in the archived change.

```json
{
  "change": "example-change",
  "phase": "review",
  "agent": "build",
  "model": "provider/model",
  "session_id": "ses_example",
  "inputs": ["proposal.md"],
  "actions": ["reviewed artifacts and implementation"],
  "outputs": ["review report"],
  "validations": [{"command": "openspec validate example-change --strict --no-interactive", "result": "PASS"}],
  "unresolved_issues": [],
  "decision": "APPROVED",
  "next_phase": "apply",
  "plan_fingerprint": "<gate fingerprint>"
}
```

Decisions: plan READY_FOR_REVIEW/BLOCKED; review APPROVED/REJECTED; apply
COMPLETED/BLOCKED; archive ARCHIVED/BLOCKED. Rejections include severity, artifact,
finding, explanation and correction. BLOCKED apply reports include partial
progress, journal path and the next safe step, never fabricated passing evidence.

Successful apply reports additionally copy review_session_id, tree_hash,
supervisor_sessions, task_runs, validations and execution_journal from the helper's
report operation. Each task run records its pre-launch estimate/limit, required
checks, ordered rounds and at most one extension. Each round records reservation
time, launch_index, actual supervisor/child IDs, handoff, source identity, exact
worker report, actual completion time and supervisor acceptance evidence.
Failed/interrupted sessions have an explicit worker_failure record rather than
invented worker JSON. Worker JSON is:

```json
{
  "task_id": "T01",
  "round": 1,
  "max_rounds": 2,
  "status": "SUCCESS",
  "reason": "COMPLETED",
  "summary": "Implemented and checked the task.",
  "tree_hash": "<current implementation hash>",
  "files_changed": ["internal/example/example.go"],
  "validations": [{"command": "go test ./internal/example", "result": "PASS"}],
  "remaining_work": [],
  "blockers": []
}
```

IN_PROGRESS reasons: BUDGET_EXHAUSTED/CONTINUABLE. Recoverable BLOCKED reasons:
MISSING_CONTEXT/ENVIRONMENT_BLOCKED. Terminal BLOCKED reasons:
NEEDS_DECOMPOSITION/REQUIREMENT_CONFLICT/UNSAFE_SCOPE/NEEDS_USER_DIRECTION.
Validation results are PASS/FAIL/NOT_RUN.

## Verification, context economy and limitations

### Development permissions

The primary session's permissions depend on its selected agent. The worker
permits all `git`, `docker`, `docker-compose`
(including `docker compose`), `go`, `gofmt`, `make` and `golangci-lint` commands.
This includes Git writes and Go dependency/tool installation or updates. It
does not authorize unrequested destructive operations or relax task scope,
protected-file rules, effort limits or the supervisor's non-implementation role.
Dependency-file changes belong to workers with explicit `go.mod`/`go.sum` scope.
Docker operations must use the local development daemon/context and isolated
disposable project resources, never production/remote Docker.

Worker GitHub CLI access permits only read-only Actions commands: `gh run list`,
`view`, `watch`, `download`; `gh workflow list`, `view`; and `gh --version`.
Run/workflow mutations, arbitrary API requests, aliases and extensions remain
denied. Downloaded artifacts belong in isolated scratch space. These are native
command permissions, not a security boundary: broad Git/Docker/Go commands can
execute arbitrary programs and must not be used to bypass the GitHub policy or
workflow controls. Required validation still uses approved check commands through
the helper; granting development access does not make dependency mutations
valid final checks.

For documentation tasks the worker permits the exact documentation check,
the exact `chmod +x scripts/check-docs.sh` command when that file is in task
scope, local Docker and focused upstream documentation fetches. Docker commands and
subprocesses retain host authority; task scope, evidence, local-daemon and
stopped-background-work rules still apply. Do not install a Ruby, Bundler,
Node or npm toolchain on the host for documentation work.

`fingerprint` binds planning, all permanent specs and workflow controls, normalizing
checkboxes. `check-review` verifies complete strictly valid planning and its
recorded report; `check-apply` additionally verifies current self-review.
`check-archive` verifies completed apply, journal consistency, worker sessions,
models, reports, scopes, budgets, parentage/order and final-tree check logs.
The helper executes recorded final checks, but their assertions and the supervisor's
semantic acceptance review are not independent scrutiny.

`make workflow-test` runs deterministic helper/agent-contract tests and is included
in local `make check`, not GitHub Actions. Tests mock OpenCode APIs; they do not
establish live provider behavior. A live smoke run must confirm agent loading,
model selection, step-limit JSON, background completion and resume behavior before
unattended use.

Fresh children isolate conversation history, not global/project instructions,
tools or filesystem authority. Worker prompts are limited to 16000 characters
without file/skill attachments; handoffs are limited to 1600 characters.
Keep source manifests/full logs on disk, send small task excerpts/handoffs, and
keep supervisor commentary concise. The helper's usage operation exposes known
session costs/tokens as a snapshot, not final accounting for future work. Compare
whole-workflow usage (all phase and worker sessions, retries, cached/uncached
input, output/reasoning and cost), completion rate and human interventions against
a monolithic baseline. Lower worker pricing and fewer tokens are separate claims;
neither is assumed without measurements. Session data exposes cost/tokens and the
OpenCode experimental session stats endpoint can support this comparison.

OpenCode's step count is not a token, cost, wall-clock or sandbox guarantee.
Shell commands execute with host authority; tests, formatters and make targets can
write files. File permission patterns do not constrain those subprocesses.
Default-deny agent permissions reduce accidental tool/configuration bypass, but
cannot make arbitrary executable checks safe. Session records/journals can be
altered by an operator. The primary agent and operator must inspect real evidence;
this workflow must never claim tamper-proof enforcement or guaranteed correctness.
