# Publisher recovery and push diagnostics design

## Context and complete-boundary audit

Preserve the existing cancel/drain, checked-close, replacement-open/startup-replay
architecture. The audit found no concrete incompatibility requiring a coordinator,
new public API or complete-checkpoint reuse. Cancellation is an early signal,
not the complete result; recovery invalidation is a session boundary, not an
ordinary replaceable status update.

The evidence/repair inventory is [recovery-audit.md](recovery-audit.md):
B1–B10 record requirement sources, actual producers/consumers and operation order,
failure/cancellation/concurrency interleavings, exact existing subcase assertions,
evidence limits, severity, owning tasks and reasons for retaining sound work.
Its final section cross-checks ownership, proof claims and preserved budgets.
Use it with the bounded task contracts; do not give workers the full history.

Essential repairs: T01's unproved protocol trace/returned faults; T04's contradictory
transfer evidence; T05's complete recovery-result aggregation; T06's terminal
failed-open cleanup; T23's maintenance predicate/order; T31's session readiness
fence; T29's scheduler/probe and bounded background outcome retention. T19–T27
remain separated Linux fixture/integration/ownership evidence tasks. Independent
T17 supplies the missing real admission-timeout-to-production-logger route;
T15/T16's bounded logging work is retained, not expanded into recovery work.

### Permanent product dependencies

- `openspec/specs/engineering/spec.md`
- `openspec/specs/storage/spec.md`
- `openspec/specs/operations/spec.md`
- `openspec/specs/mirror/spec.md`
- `openspec/specs/architecture/spec.md`
- `openspec/specs/integrations/spec.md`
- `openspec/specs/resources/spec.md`
- `openspec/specs/documentation/spec.md`

Integration/resource requirements are regression dependencies, not changed
behavior. Workflow is execution guidance, never worker implementation scope.

### Acceptance reconciliation and execution checkpoint

Reopen deficient **T01/T04/T05/T06/T17 explicitly**, including planning checkboxes;
their journal “done” states are historical pending approved apply reconciliation.
No execution journal, attempts, captured checks or workflow controls change during
planning. T02/T03/T15/T16 retain inspected acceptance with the audit's limits;
none establishes full runtime correctness.

There are 27 recorded attempts: T01=2, T02=1, T03=3, T04=2, T05=4, T06=2,
T07=5, T15=1, T16=4, T17=3. Keep five/task and 60/change ceilings and all stop
history. T05 has exactly one remaining turn. T07 remains exhausted; preserve its
partial fixture and retire it only through later reconciliation, along with
unstarted T08–T14/T18 and historical unstarted T28. T15's unchanged accepted work
becomes an explicit retained completion receipt, not a delegable active task or
renewed allowance. This permits separate T31 status ownership without packing
status plus outcome repairs into T29: 20 active checkbox contracts, T30 docs last.

Order: T01→T04→T05→T06→T31→T29; then unfiltered affected host packages and early
vet/lint before T19 and dependent Linux work. T17 is independent after retained
T16. T29 does not depend on T23: it uses the existing background callback contract;
T23 depends on the host outcome/status repairs and proves actual wiring.
Seventeen estimated first turns remain, reaching 44/60 if each fits once; this
does not authorize extra turns or override task/no-progress/exhaustion ceilings.
If compact packets/checks cannot fit useful 24-step turns, block before launch.

Source HEAD remains `0505a66a4c929a21e258d2ba323c50e81d7f0019`.
Working changes remain partial, not release-verified. Historical approval and
package-success logs do not prove revised acceptance, final-tree checks, incident
causality, corruption, disk exhaustion or physical power loss.

## Goals / non-goals

Essential: preserve recovery evidence; prevent new work against a blocked
publisher; preserve complete causes; invalidate live readiness until trustworthy
replacement; reuse checked close/reopen/replay.

Independent inexpensive patch: correct push attribution, recovery and finite
deadline classes through the actual production logger. Preserve existing waits.

No new coordinator, public API/configuration, dependency, schema/encoding,
production fault hook, telemetry, checkpoint query API, engine adapter or
complete-checkpoint reuse. No retry-policy, admission/transport, watchdog,
class-dimensional suppression or broad unrelated refactoring. Private changes
necessary to enforce the audited invariant are permitted inside task scopes;
“minimal” is not a prohibition on fixing the actual race.

## Decisions

### 1. Publisher protocol and returned-fault evidence — T01

Keep publisher serialization, first-cause latch and existing choices of latching
operations. First mutation failure and subsequent mutation refusal identify
ErrBlocked; failed Replay retains original/latest causes; ErrNeedsReplay remains
identifiable. Only fully successful Replay clears readiness.

Reopen T01, rather than treating seeded replay states as missing fault evidence.
Extend existing package-private repository/storage wrappers with one shared
operation trace. Trace payload verification/barriers, successful intent creation,
retirement when applicable, state advancement, install rename, destination and
consumed-source barriers, CompleteIntent outcome and retirement/intent removal.
Same-kind file replacement does not require a separate retirement rename.

Returned faults include failed CreateIntent without effect; committed intent
followed by failing AdvanceIntent (before install); failing install Rename; and
CompleteIntent failing before effect and after a modeled visible atomic commit.
Existing namespace-sync faults remain. Assert exact event prefixes/forbidden
later operations, original cause/latch, legal retained intent/ref/digest and
complete recovery payload, then remove fault and Replay twice. Pre-completion
failures retain checkpoint; modeled state-3 committed outcome consumes it and
must replay cleanup without attempting a second consumption. State which
wrapper models before-effect versus commit-visible failure; none is real SQLite
VFS/power-loss evidence. T02 covers real SQL transaction rollback; T26 real Linux
legal restart states. Add a small cross-kind positive trace for retirement
rename/barriers before AdvanceIntent, not a second recovery fixture framework.

### 2. Early pass cancellation, complete bounded results — T05

Keep pass-local CancelCauseFunc and dispatchMu protocol. handle signals recovery
before the failing item's bounded uncanceled RetryWork (maximum ten seconds).
Dispatch stops, workers reject canceled buffered jobs, jobs close, workers join,
and all admitted results drain. No post-pass completion/deletion starts.

The early signal cannot contain a later retry-write failure. recordFailure must
retain **all complete recovery-bearing results**, from both ordinary receive and
shutdown drain, joined with early cause, first ordinary summary and query error.
Only recovery-bearing collection is extended, bounded by admitted workers at
cancellation; do not accumulate an unbounded ordinary error history or delay the
signal. Keep cooldown, normal summary and operator cancellation behavior.

### 3. Session-scoped status invalidation — T31

The writer inventory in recovery-audit.md is exhaustive for production runtime
status: initial Replace, working/post-pass and controller refresh→Replace,
transient read-error MarkUnavailable, terminal recovery invalidation, recorder
begin/finish/fail and Snapshot's live projection. Endpoint/encoder are consumers.

Introduce a private recovery-invalidated state at **runtimeStatusStore**, under
the same mutex as Replace/Snapshot and existing uncertain-record fences.
invalidateStorageReadiness must latch it before internal cancellation; explicit
recovery from the completed production pass must invalidate before post-pass
status publication, without waiting for scheduler return. Controller recovery
classification must use isServeStorageFailure, not only session errno matches.
All stale/in-flight replacements and record-finish transitions must respect the
latch; later snapshot linearizations remain unavailable/waiting/incomplete with
no live reconciliation-success evidence until a new session/store is created.

Use the smallest compatible private pass/updater integration needed; tests and
production must share it. Do not freeze all MarkUnavailable calls: an ordinary
refresh read error, remote outage, ordinary item failure or false/nil completion
blocker must still permit reliable same-session recovery. Existing
reconciliationFailed (uncertain durable-record outcome) remains independently
sticky; finishing a successful record cannot clear either terminal state.
Committed SQLite success remains valid history under existing cancellation
semantics, never an instruction to restore invalidated live readiness.

A ctx.Err check alone is rejected: invalidation may occur after that check or
after snapshot queries but before Replace. A dedicated fence linearizes this
boundary without a new runtime coordinator or public status field.

Host tests use actual runServeReconciliationPass, real recorder wrapper,
runtimeStatusStore and existing refreshRuntimeStatus snapshot-reader seam.
Hold a query-produced ready candidate before Replace, invalidate, cancel, hold
post-pass publication before scheduler return and inspect intermediate snapshots;
release delayed refresh and recorder finish, inspect again. Add positive controls
for transient unavailable recovery, ordinary errors/blockers and fresh store.
These tests model query/pass results, not real guarded repository wiring; T23
exercises real e.updateRuntimeStatus/statusSnapshot/maintenance with Linux storage.

### 4. Scheduler and joined session outcomes — T29

Classify completed runPass **and periodic probe** results with the full existing
storage recovery predicate before cancellation-only success handling. Preserve
all joined causes under storageRecoveryError; retain pre-call guards and nil/
non-recovery cancellation policy. No new pass, retry promise, successful/idle
transition or success timestamp after cancellation.

At most three background producers (two audit loops, one maintenance loop) each
report once then return. Replace first-wins loss with a channel bounded for those
three outcomes; keep the existing callback/cancel ownership, no coordinator.
After existing background/status/listener joins, the private production
joinServeSessionFailure helper drains all available outcomes and joins them with
scheduler error, not assignment. Preserve statusErr joining. Local/remote error
provenance and outer intentional-stop behavior remain unchanged.

The deterministic host handoff test must run scheduler with the **production
runServeReconciliationPass/status path**, depending on T31, not a bypassing Run.
Barriers force internal cancellation before the complete publication/retry-write/
earlier-item result returns. Inspect scheduler causes before adding background
causes so a background sentinel cannot mask loss. Drain three distinct modeled
background causes through the same production helper, then real outer session
owner with delegated close failure. Assert every cause and one open/close.
Separate pass-only, probe-only, background-only, empty, cancellation/nil controls.
T05 proves actual worker result construction; T23 actual maintenance wiring.

### 5. Background routing and checked lifecycle — T06/T23

Use isServeStorageFailure consistently at maintenance batch, loop and serve
callback boundaries; do not globally broaden isStorageSessionFailure. In the
maintenance loop classify a completed recovery error **before** suppressing
ordinary errors on canceled ctx, so another internal producer cannot hide it.
Audit already classifies completed recovery before cancellation suppression.
Skip compaction after recovery; cancel/join all work before session close.

T23 uses actual guarded reclaimer and a genuine generic publisher conflict.
For direct batch compaction gating, an idle shallow engine copy may have only
repository=nil as an unreachable-later-dependency tripwire; original remains
intact and checked-closed. A separate healthy batch is the positive control.
For serve keep all real components: block root PROPFIND, let immediate
maintenance observe the pre-latched publisher, assert unavailable after return,
listener Done, recovery result and close before next open. This is concrete
wiring/final-state evidence; T31/T29 supply deterministic intermediate-state and
delayed-refresh proof through the actual pass/status callback. Do not require a
request to beat immediate maintenance or add a production join hook; T22 owns active
body cancellation. This is pre-latched production routing, not a fresh
maintenance syscall fault.

Retain runContinuousSessions as sole recovery owner. Failed replay may retry
only after successful cleanup. T06 extracts existing failed-open cleanup into
private failedEngineOpen(cause, close), calls close once and marks any nonnil
cleanup error with private errFailedOpenClose, joining both causes. Extend the
local provenance walker; failed-open terminal marker takes precedence over
cancellation and recovery retry, with no new open or recovered/retry promise.
Successful cleanup and the existing post-serve intentional operator-stop policy
stay unchanged. Host helper tests are not injected guard/SQLite close faults.
T25 proves repeated actual replay failure/cleanup success/lock reacquisition.

sync-once remains incomplete and skips further reconciliation/audits after a
recovery result; it does not become a recovery daemon. Preserve joined errors,
existing safe fixed publisher messages and actual retry_after. Recovery logging
means open/replay succeeded, not that synchronization is current.

### 6. Staging ownership across publication and cleanup — T02/T03/T04

Keep artifact active through PublishFile, checked-close exactly once afterward
and join publication/close causes independently. Checkpoint sync and response
close stay before publication. Close failure after durable publication is an
error, not rollback. Linux permits rename with the staging handle open.

Ordinary exact checkpoint release and abandoned deletion must transactionally
refuse unfinished paths (conservatively state!=3), preserving exact ref/progress/
age comparisons. CompleteIntent alone consumes its protected checkpoint.
Staging artifact lock protects active owners and captured opaque reference:
compare-release before unlink, then namespace sync; Artifact.Discard accounts for
self without lock recursion and checks close. ForgetPublished cannot release an
unfinished intent. If release fails/uncertain, never unlink; later unlink/sync
failure leaves released orphan/error, not checkpoint resurrection. Orphan sweep
retains live owners, referenced and unknown names.

Live protection closes the pre-intent window; durable intent/checkpoint protection
closes the post-return window. Reconciler serializes same-path handlers. No new
Create/UpdateCheckpoint contract or exported ownership query is required.

### 7. Layered Linux evidence, not simulated syscall proof — T19–T27

Keep each existing bounded task/fixture interface in tasks.md:

| Owner | Interface / proof | Limit |
| --- | --- | --- |
| T19 | Repair newPublisherRecoveryFixture(t, workers) live ownership, publish immutable completion before cancel; wrapper serializes repository inspection vs checked close and captures actual close result. | Preserve partial T07; no query after close, no recovery branch. |
| T20 | Immutable four-file DAV metadata/payload map, per-path synchronized counters and cancellable post-header barriers; retain smoke. | No scheduler/recovery behavior. |
| T21 | One-worker real conflict, serve recovery and replacement; at factory boundary fix only test-owned conflict, assert close before open and at most one pre-intent redownload. | PutWork may make fixture work due; no retry-policy edit. |
| T22 | Three real engine workers, asserted Requests=3/DataRequests=2/Sockets=4/Descriptors>=32; two actual GETs rendezvous, one fails publication, sibling's held body cancels. | Third dispatched job is in-flight/admission-waiting, not queued; fourth+ durable jobs retain zero GET/checkpoint/attempt change. |
| T23 | Real maintenance/reclaimer/callback/status/joins. | Concrete final-state wiring; T31/T29 separately supply intermediate/delayed-refresh proof. |
| T24 | Local seedPreparedPublication(t, guard, repo, stager, entry, payload) state.Intent: valid v2 file checkpoint/stage/prepared intent; old mtime and explicit cleanup cutoff. | Existing public guarded/state calls, no cross-package private format helpers or fabricated old checkpoint progress. |
| T25 | Repeated actual openEngine Replay failures, nil engines, successful cleanup/reacquisition, correction and zero GETs through unchanged real reconciliation. | Seeded interrupted state, not live syscall fault. |
| T26 | Prepared, installed-before-completion and real CompleteIntent-produced state 3; close/reopen/Replay twice and live-handle publication. | Legal seeded states, not returned-fault substitute for T01. |
| T27 | Named parent/child test exits after exact durable checkpoint release, verifies boundary marker/code/bytes, parent reopens and reclaims orphan. | Modeled protocol interruption via existing calls, not crash injected inside DiscardOwned. |

T22 seeds stable observations with StartScan/PutScanObservations/CommitDirectoryScan,
orders at least four due content jobs with PutWork and keeps root scan/check work
future-due. First three fill worker slots. Assign conflict/sibling by synchronized
GET arrival, with conflicts prepared for every candidate. Release failure only
after sibling headers with incomplete body; third job, if admitted, also holds
until cancellation. Fourth+ cannot dispatch while slots remain occupied through
early recovery signaling. Combine server evidence with T05 dispatch assertions;
zero GET alone does not prove no handler start. No impossible zero-in-flight-byte
instant guarantee or two-worker/two-data-permit barrier.

Provision real detected CPU/memory and at least 64 descriptors before reserve;
lower effective plan is a failed prerequisite, not skipped passing test. Same-root
lock/repository must close between seeding/inspection/actual opens. Count metadata,
payload and audits separately; inspect replay at successful open before serve/
audit starts, then run actual reconciler there. Tests stop at explicit completion
boundaries; no fixed sleeps or timeout-as-success.

### 8. Independent bounded push patch — T15/T16/T17

Attribute listener/scheduler setup to push; supported startup/recovered events
resolve warning episode only after authentication. Keep finite classes
authentication/unavailable/malformed/transient/timeout/canceled/other and actual
bounded retry_after (including server delay above normal backoff cap).
Keep component/level suppression, loss under token/queue limits, secrets filtering
and ordinary coalesced hints; no generic logger redesign.

T17 retains existing real waits and adds actual Start/reconnect with held sole
request permit, production diagnostics.NewLogger and separate nonnil uncontended
Discovery.Admission (nil inherits held listener gate). Assert derived plan allows
push, Requests=1, no WebSocket request, timeout InitialResult; wait for synchronized
real failure record before cancel, because InitialResult precedes warning.
Cancel/join listener, release/reacquire permit and checked-flush handler before
JSON assertions. Assert push/failure/timeout/actual retry_after and no false
authentication/recovered/cancellation warning or secrets. No concurrent buffer
reads. Existing bandwidth tests use depleted burst and parent context outside
socket timers; intentional waits are not network-failure evidence.

## Validation, risks and deployment

Task contracts carry exact focused commands/categories/environments. Run repaired
focused checks first, then unfiltered affected host packages, early vet/lint,
all final gates, separate Linux full `go test -race ./...`, workflow and Compose
functional checks and site build. Host success excludes Linux-only guard tests;
native Linux suffices, Docker is optional local infrastructure, Compose is a
different test category. No application checks were executed during this replan.

- Early cancellation can hide late errors → bounded complete worker/background
  results and classify returned recovery before cancellation-only handling.
- Delayed refresh resurrects ready → session fence at status publication lock,
  with deterministic intermediate-state assertions and transient positive controls.
- Uncertain commit leaves state 3 without checkpoint → replay cleanup, never
  demand missing stage/checkpoint or repeat consumption.
- Failed cleanup close permits unsafe reopen → terminal marker and one-open test.
- Persistent pre-intent conflict → safe redownload after replacement is permitted,
  never repeated work against the same blocked engine; no new reuse optimization.
- Bounded worker infeasibility → stop before launch; do not reset attempts or
  broaden packets to fit task counts.

No migration or automatic state repair. Never delete control state/reset queues/
re-enroll for recovery. Use existing coherent-allocation backup/upgrade guidance.
T30 reconciles canonical guides with proposal **and retained/implemented behavior**:
staging mtime is not creation/completion time; writes/resume truncation/remote
mtime can change it, closed checkpoints may persist; authentication only queues
ordinary hint; quiet logs reflect suppression, not proof of binary mismatch.

Site build requires Python 3, local Docker and pre-provisioned
`jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4`.
Acquire image separately; scripts/check-docs.sh is offline with read-only inputs,
approved writable TMPDIR scratch/disposable output and 256-MiB container tmpfs.
No host Ruby/Bundler/Node/npm. Missing prerequisites are not passes.
No presentation/interaction changes or browser verification claims are planned.
