# Recovery-boundary audit

## Basis and evidence rules

This is a source/assertion audit of the retained working tree, not an application
test run or independent review. Requirements come from the storage, operations,
architecture, mirror, integrations, resources and engineering dependencies in
design.md and this change's deltas. “Existing” below means inspected assertions,
not acceptance of all behavior implied by a test's name. Planned tests are named
explicitly as targets. No incident cause, physical power-loss result, device
support, complete-checkpoint reuse or zero-redownload guarantee is inferred.

Read: all current planning artifacts/deltas; all eight review reports (including
the historical approval); execution.json's contracts, task states, 27 attempts,
reconciliations and 53 validation records; selected retained outputs below;
production publisher, transfer, reconciliation, runtime/status/success/scheduler,
maintenance, staging/state and push/logging/admission paths and selected tests.
The journal still says T01–T06/T15–T17 done, T07 blocked, T08–T14/T18 queued;
retired_tasks is empty. Proposed retirements/reopenings have **not** happened.

### Captured checks inspected

Paths below are under `reports/checks/`. These logs contain package summaries,
not subtest assertion transcripts; source inspection supplies assertion meaning.
The execution journal binds each to its historical source/environment, not to a
future repaired tree. All earlier failures and later successes remain evidence.

| Log | Captured result and actual coverage limit |
| --- | --- |
| `0002-1796904663234826000.log` | Host publisher focused PASS; three namespace-sync rows and replay/cancellation, not promised operation trace, post-commit/pre-install returned failure or completion transaction failure. |
| `0005-1796904871588420000.log` | Host state focused PASS; in-memory SQL ownership/rollback assertions, not guarded VFS or restart. |
| `0010-1796905529782791000.log` | Host staging focused PASS; release/remove/sync fake trace and active owners, not real intent SQL plus real guard together. Earlier staging failures remain recorded. |
| `0016-1796905782353085000.log` | Host transfer focused PASS; omits existing TestTransferStreamIntegrity and lacks publication-success/close-error row. Not full transfer acceptance. |
| `0024-1796906642701758000.log` | Host reconcile focused PASS; earlier error and retry-write error tested separately, not together; not production scheduler/status wiring. |
| `0028-1796907257036432000.log` | Host runtime focused PASS; session/one-shot callbacks and compact helper, not actual failed-open cleanup failure or guarded maintenance loop. |
| `0031-1796907574511259000.log` | Host diagnostics focused PASS; explicit attributes and suppression, not listener admission route. |
| `0039-1796909041265131000.log` | Host push/scheduler focused PASS; actual listener/logger cycles, helper deadline classes, hints; not connect admission timeout through logger. |
| `0048-1796909953646670000.log` | Host resource/push focused PASS; actual permit/bandwidth waits, but connect called directly; no logger assertion for its timeout. |
| `0053-1796911652015478000.log` | Linux fixture FAIL for workers-1 and workers-3: GetWork after owner close returns “sql: database is closed”. No accepted continuous-engine smoke proof. Earlier Linux failures remain recorded. |

Historical vet/lint successes are not final-tree checks; intervening lint failures
are retained in the journal. No captured full Linux release, Compose or site
success establishes completion of this change. No application checks were run
for this planning audit.

## Boundary/evidence matrix

Severity: **H** essential correctness or missing essential proof; **M** independent
regression/evidence deficiency. Owners are the task contracts, not new budgets.

| Boundary; invariant/source | Production order, producers/consumers/writers | Inspected evidence and limits | Interleaving/gap; bounded owner |
| --- | --- | --- | --- |
| **B1 First failure → latch → mutation refusal.** Storage durable replay/safe recovery; operations blocked-session delta; engineering error identity. | Publisher mutex encloses PublishFile, EnsureDirectory, DeleteOwned, Replay and ReclaimPublished. checkReady precedes mutation; pauseOnError/latchMutationError marks first mutation failure and returns ErrBlocked plus first cause. latchReplayError retains first and latest replay causes; only completed Replay sets replayed and clears blocked. Reclamation latches only applyIntent failure, not every page/cost/query error. | TestPublisherRecoveryRequired checks initial ErrNeedsReplay, first replay cause, both failed-replay causes and successful reset. TestPublicationBlockedUntilReplaySucceeds checks PublishFile admission. TestPublisherNamespaceBarriers checks first/subsequent PublishFile and cancellation latch. TestReclaimLargeRetirementArtifacts/replay after unlink failure and /replay after post-unlink sync failure check first reclamation fault and replay retention. Host private fakes, not runtime/storage errno wiring. | Concurrent publisher calls serialize; canceled Replay must not clear latch. No latching-policy repair indicated. **H evidence: reopen T01** to trace subsequent mutation refusal (including directory/delete/reclaim) with no further mutating events, preserving original cause; T23 proves maintenance consumption. |
| **B2 Publication protocol → replay.** Storage ordered durable publication and delta recovery-boundary scenario. | PublishFile validates checkpoint/ref/size/digest; verifyStaged syncs/closes/hash-checks payload and staging namespace before CreateIntent. applyIntent validates immutable identity; cross-kind retirement renames old object and syncs parent/retired namespace; AdvanceIntent 1→2 precedes install. Same-kind file replacement does not retire old bytes separately. Install verifies stage and old ownership then renames; metadata/file sync, destination parent and consumed-source namespace sync precede CompleteIntent. Repository transaction updates ownership, resolves work/absence/audit repair, consumes exact checkpoint and writes state 3. reclaimAndForget removes proven retirement, syncs its namespace, then DeleteIntent. Replay re-inspects matching installed destinations or state-3 cleanup idempotently. | NamespaceBarriers/before intent commit asserts no intent, old destination/stage/checkpoint retained; /after install destination barrier and /after install completion barrier assert unfinished state 2, complete new destination, consumed stage and retained ref/digest/checkpoint, zero CompleteIntent, fault removal/replay. The last row is **a directory-sync failure, not completion-transaction failure**. No Create/Advance/rename/Complete trace exists. T02's CompleteIntent rollback subcase is SQL-only, not a returned publisher operation failure. | Returned failure after committed intent, AdvanceIntent, install rename, completion before effect or after visible commit must retain correct old-or-new payload and replay ownership. **H T01** adds package-local ordered operation trace and returned faults, with state-specific assertions (state 3 legitimately has no checkpoint). **T26** adds Linux legal seeded boundaries/open-handle rename; it cannot substitute for T01 faults. Cross-kind retirement ordering also needs the T01 trace positive control; existing retirement tests do not prove that ordering. |
| **B3 Transfer validation → live publication → checked close.** Integrations verified transfer/resume; mirror R5; storage live-owner delta; engineering checked errors. | Process validates source-bound partial checkpoint and response framing/validator/range, streams/hash-checks; consume final SyncCheckpoint and response Close precede finish. finish revalidates observation, publishes while artifact is active, then closes exactly once and joins publish/close errors. Rejected/ineligible transfers use bounded discard cleanup; complete checkpoint without intent may redownload after replacement. | TestTransferPublicationLifetime rows success, publication and close errors, cancellation and close error assert sync→response-close→publish→artifact-close and one close, active flag. It lacks successful publication followed by close failure and has a nil-sensitive errors.Is assertion. TestTransferStreamIntegrity retains framing/checksum/cancellation/range/prepublication fault assertions but artifact_close_failure still wrongly requires no publisher call. Eligibility/resume filters protect source/version rules. Fake artifacts do not establish Linux open-inode rename. | Maintenance can race before CreateIntent: closing early loses live protection. Retained production ordering is appropriate; no new reuse branch. **H reopened T04**, test-only reconciliation plus explicit close-after-success row; **T26** real open handle. Preserve no-publication assertions for earlier faults and independent joined causes. |
| **B4 Worker signal → bookkeeping → dispatch/drain/result.** Architecture bounded serialized ownership; operations early-stop/complete-cause delta. | handle reports publisher recovery before bounded uncanceled RetryWork; signalRecovery serializes cancellation versus enqueue via dispatchMu. Worker checks pass cancellation before handle. Run stops dispatch, closes jobs, Waits workers, drains at most workers results, then returns recovery ahead of post-pass HasWork/deletions. recordFailure currently retains only firstFailure; early recoveryCause predates RetryWork result. | TestReconcilePublisherRecovery/cancels and drains active workers while retaining earlier errors asserts blocked sibling cancellation/join, ordinary and recovery errors, recovery retry live context, no sibling retry. Its “later” may start before signal and is not proof of never-dispatched durable queued work. /recovery cause survives a concurrent query exit checks query+recovery; /retry-write error does not replace recovery cause checks retryErr with no earlier error; parent/ordinary controls retain policy. | Ordinary result consumed first hides later retryErr; multiple recovery-bearing results must survive normal receive and shutdown drain. **H reopened T05**, bounded accumulator plus deterministic single-worker earlier+recovery+retryErr regression and tripwires for later handler/post-pass completion. Retain both collection sites; **T22** supplies real saturated-worker queued/in-flight distinction. Four attempts spent, one remaining; inability to fit stops execution, never transfers this repair to a new ID. |
| **B5 Completed pass → success/status callback → scheduler classification.** Operations qualifying completion, fenced evidence and blocked-session/readiness delta. | Production scheduler Run calls runServeReconciliationPass, which calls runReconciliationSuccessPass with serveReconciliationSuccessRecorder, then unconditionally invokes idle/ready update with WithoutCancel. Recorder uses status begin/finish/fail fences around real repository transaction. runPass currently tests ctx.Err before StorageFailure. Periodic probe branch repeats that order. StateChanged can also publish ready/degraded after refresh queries. | TestReconciliationSuccessPublicationFence/candidate visible during uncertain record then latched before scheduler handling checks pending null, failure unavailable **before scheduler**, delayed Replace suppression and rejected recorder retry, but only for reconciliationFailed. /ordinary pass failure keeps prior publication policy and /successful and blocked outcomes clear only transient fence are important controls. Existing PublisherSessionRecovery bypasses production pass/status callback; previous proposed T29 also did. | Maintenance invalidates while pass RetryWork or a status query is in flight; postpass ready or delayed Replace resurrects ready/current/timestamp until final serve invalidation. A ctx.Err check is TOCTOU, not a fence. **H T31**, dedicated session recovery invalidation at shared status publication boundary; actual runServe callback + existing refresh seam barriers and interim reads. **H T29** classifies completed pass **and periodic probe** recovery before cancellation, retaining full result. Durable pre-invalidation success commit remains historical, not rolled back. |
| **B6 Background maintenance/audit → invalidation/cancel/join.** Operations M3/M7, storage bounded reclamation, architecture ownership. | Maintenance.RunBatch orders orphan→abandoned checkpoint→published retirement→scan cleanup→cursor. Runtime compactAfterMaintenanceError skips Compact on isServeStorageFailure. runMaintenanceLoop instead checks narrower isStorageSessionFailure, and outer err && ctx.Err==nil discards an already-returned recovery fault when another producer canceled. Audit loop finishes auditGate batch then tests full recovery predicate before ordinary warning/cancellation. Both call requestStorageRecovery: invalidate status, send channel, stopRuntime; serve Waits audit/maintenance group. auditGate Pause cancels reads; Resume permits later batches. | PublisherSessionRecovery exercises compactAfterMaintenanceError with a sentinel, not reclaimer/batch/loop. No existing actual serve maintenance recovery assertion. Existing audit gate implementation gives bounded batch ownership; no new gate design is needed. Planned T23 uses real reclaimer/pre-latched publisher, compaction tripwire and blocked root DAV. Its final-state check cannot prove B5's intermediate-state invariant. | Generic ErrBlocked is not a session errno; maintenance can merely warn and continue. Independent late recovery must be reported even after internal cancel; cancellation-only/ordinary canceled errors need not become recovery. **H T23** predicate/order repair plus actual Linux maintenance cancellation/joins and final status observation. **T31/T29** separately prove deterministic intermediate/delayed status publication and retain concurrently reported outcomes. No fresh maintenance syscall-fault claim or forced Linux join timing for a pre-latched setup. |
| **B7 Scheduler/background → serve return → close → replacement.** Operations M7 and recovery delta, engineering joined errors. | serve invalidates after scheduler return, cancels runtime, waits background, stops endpoint, waits listener, then reads one failure and **replaces** scheduler err. Channel capacity one/default send can drop other returned audit/maintenance causes (at most three producers, each returns after recovery). statusErr is joined afterward. Outer owner calls serve then checked close before next open; parent cancellation intentionally returns exit 130 without replacement, even if errors were reported. | TestPublisherSessionRecovery/failed checked close refuses replacement after publisher recovery asserts one open, close called, ErrBlocked/cause/close identity; remaining test uses delegated sessions, checks old close before replacement and fixed redacted recovery events. No current test combines full pass retryErr with background causes. Linux fixture observes serve-joined/engine-closed but fails due closed-repo query. | Cancel is an early signal, not final outcome; first-wins channel/assignment discard independent causes. **H T29** bounded three-producer collection and post-join drain/join, production helper used by serve, scheduler-only/background-only/combined controls. **T19/T21/T22/T23** real join/close/open ordering. Do not change intentional operator-stop behavior or claim host fakes prove real storage close faults. |
| **B8 Failed open → cleanup outcome → retry/terminal.** Operations M7 checked-close recovery; architecture startup replay. | openEngine acquires guard, repo, clients/stager/publisher; Replay occurs before reconciler/auditor construction and before returning engine. fail returns nil engine and joins cause with instance.close. Outer failed-open branch currently checks cancellation then retries any full recovery classification; joined cleanup failure has no terminal identity. close joins listener, closes transport idle connections, repository and guard in order. | Host PublisherSessionRecovery simulates failed initial replay but does not call failed-open cleanup construction. Existing failed checked close row covers only post-serve close. Planned T25 exercises actual Replay failure and successful cleanup/lock reacquisition, not failing guard/SQLite Close. | Failed replay + failed cleanup can reopen an unsafe still-owned session; cancellation can mask that cleanup failure. **H reopened T06** private production failedEngineOpen helper/terminal local marker, classified before cancel/retry only in failed-open branch, one close/one open/no retry promise/recovered log; successful cleanup control. **T25** repeated real opens, nil engine, reacquisition and zero GETs. Preserve existing post-serve operator policy. |
| **B9 Intent/checkpoint/artifact ownership → discard/reclamation/restart.** Storage safe deletion/bounded cleanup and ownership delta. | Manager artifactMu protects active refs plus exact captured checkpoint release/unlink. Artifact.Discard also locks its handle, refuses other owners, checked-closes self, releases exact SQL ownership before Remove/SyncDirectory. State DELETE predicates protect any intent state!=3 transactionally, including abandoned path with exact progress/ref/age. CompleteIntent alone may consume protected checkpoint. Orphan sweep skips active/noncanonical/referenced files; checkpoint absence with error is not absence. ForgetPublished uses guarded release, no unlink. | TestPublicationCheckpointRelease/every non-completed state protects both release paths covers 1,2,0,4,99; completed permits exact cleanup, stale ref/progress refuse, dropped intents table fails closed, CompleteIntent invalid-state rollback retains checkpoint. StagingProtectedDiscard checks two live handles/no events; StagingDiscardOrdering checks exact release→remove→sync, close/refusal/stale/orphan outcomes; StagingCleanupNamespaceFailure checks both discard entrypoints, abandoned/orphan cursor/error semantics, unknown/published names and cancellation. These use SQL-only or protected fake interfaces, not one real guarded allocation. | Before-intent protection depends on B3 live handle; after-return protection depends on B2 durable intent/checkpoint. Legal state 3 after reported commit failure has checkpoint consumed but complete destination remains. **No new T02/T03 repair indicated**; retain acceptance with these limits. **T24/T26/T27** provide real closed-handle retention, legal restart matrix and modeled release-before-unlink subprocess boundary. T27 is not a crash inside DiscardOwned and cannot replace T03 trace. Unknown names are never recovery space. |
| **B10 Push → listener/admission/deadlines → production logger.** Operations push delta, integrations optional push, resources cancellation/shared bandwidth and engineering secrets/bounds. | Listener Discover→connect→authenticate→hint→read→reconnect. Discover admission precedes request timer; connect permit uses dialCtx, held through authentication; bandwidth waits use parent outside socket timers. Authentication startup/recovered resets only push warning episode; errors carry finite class and actual retry_after through diagnostics Handler allowlist, component/level suppression, rate/queue filtering and checked flush. Hints capacity one; polling authoritative. | PushProductionLoggingCycles counts one startup/two warnings/two recoveries/two reconnects through actual listener and diagnostics.NewLogger, secret checks; discovery_and_failed_authentication_do_not_recover forbids healthy events. PushLoggingFields asserts finite classes/unknown attr filtering/2h delay; PushComponentSuppression checks push/runtime isolation. PushConnectPermitDeadline calls connect directly, no actual dial held and permit reuse. PushBandwidthParentContext tests credentials/ack/notify_file depletion with parent cancellation, listener join and no warning via plain slog (not diagnostics). DiscoveryAdmissionBeforeTimeout tests delayed admission. | InitialResult precedes warning, nil Discovery.Admission inherits held gate, concurrent buffer reads race. **M reopened T17** actual Start + separate nonnil discovery admission + held connect permit + synchronized real-log notification; join/flush and timeout/retry assertions. Retain T15/T16 unchanged as independent small patch; no socket-timer redesign. Actual socket/read timeout mapping remains transient by existing policy; only the promised admission deadline route is timeout proof. No lossless logging guarantee. |

## Complete status-writer inventory and required ordering

Production path locations: publisher B1/B2 is
`internal/publisher/publisher.go` with `internal/state/repository.go`;
B3 is `internal/transfer/transfer.go`; B4 is
`internal/reconcile/reconciler.go`; B5 is
`cmd/ncsync/reconciliation_success.go`, `cmd/ncsync/loop.go` and
`cmd/ncsync/runtime.go`; B6/B7/B8 use runtime plus
`cmd/ncsync/runtime_failure.go`, `cmd/ncsync/audit_gate.go`,
`internal/audit/audit.go` and `internal/maintenance/reclaimer.go`;
B9 uses state plus `internal/staging/staging.go`; B10 uses
`internal/push/{discovery,listener}.go`, `internal/resource/admission.go`
and `internal/diagnostics/logging.go`.

**Audit producer limit (B6):** Auditor.RunBatch propagates repository progress,
repair-enqueue and admission failures to runAuditLoop. Its per-file local
open/stat/hash/close and remote read failures usually record missed coverage,
not a returned storage-session fault; cancellation remains cancellation. This
is the independent-audit coverage policy, not proof that every content I/O
fault reaches requestStorageRecovery. No change to that policy is required for
publisher recovery: audits do not mutate through Publisher; returned repository
storage/recovery failures use the full runtime predicate. T29's multiple
background causes are modeled returned failures, not injected audit file faults.
Keep coverage semantics and distinguish this source-inspected route from T23's
tested actual maintenance route; do not promise a new audit-fault injection suite.

Only runtime.go owns production runtimeStatusStore writes:

1. serve creates a fresh store and initial ready snapshot before background work;
2. updateRuntimeStatus→refreshRuntimeStatus→statusSnapshot queries then Replace,
   reached from working/post-pass callback and StateChanged (WithoutCancel);
3. refresh read failure→markStatusUnavailable→MarkUnavailable is a **transient**
   read unavailability, currently replaceable on a later reliable refresh;
4. requestStorageRecovery→invalidateStorageReadiness→MarkUnavailable, StateChanged
   local-session failure and post-scheduler recovery invalidation are **terminal
   for the old session**, but currently use the same nonlatched operation;
5. recorder begin/finish/fail write the transient recording fence and permanent
   uncertain-record latch under the store mutex; Replace/Snapshot enforce that
   existing latch; neither finish nor a later read may clear it;
6. Snapshot computes time/monitor fields on its copy after reading locked paired
   state. Status endpoint/encode are consumers, not independent readiness writers.
   Reopen creates a different store; no old-session latch reset is needed.

T31 separates (3) from (4) with a private recovery-invalidation latch, enforced
under the same lock as Replace/Snapshot/record begin/finish/fail. Invalidation
linearizes before cancellation and before a recovery pass's post-status publish.
After it, every later snapshot linearization must remain unavailable, waiting,
incomplete and without live success evidence, including a refresh that queried
ready/current/known history *before* invalidation and publishes afterward.
The valid cached historical timestamp in SQLite is not erased. Concurrent durable
record commit may remain historical success under the permanent cancellation
contract; it cannot re-enable this session's live readiness. Ordinary unavailable
reads, remote outages, ordinary item errors and false/nil completion blockers
must remain recoverable in the same healthy storage session.

Host proof must call runServeReconciliationPass, real recorder wrapper and real
status store/refresh publication, not supply a Run callback with an already-joined
error directly to scheduler. Deterministic barriers hold (a) pass completion,
(b) pre-invalidation refresh after query/before Replace and (c) post-pass callback
before scheduler return. Assert status at all three boundaries, then release
delayed replacement, concurrent snapshots and recorder finish; no wait for serve
return to discover a transient false-ready window. Linux T23 checks the actual
e.updateRuntimeStatus/statusSnapshot and maintenance producer wiring. These are
complementary evidence layers, not claims of host guarded storage.

## Reconciliation, budget and final cross-check

Essential reopened contracts: T01 (2 attempts used, 3 remain), T04 (2/3), T05
(4/1), T06 (2/3). Independent T17 is 3/2. Retained T02=1, T03=3, T15=1,
T16=4; exhausted T07=5 remains blocked historical work. Total **27/60** used.
All attempts, failures, pauses and source snapshots remain unchanged.

T31 is new **status invalidation** ownership, not another allowance for T05/T06
or T29. T29 retains its assigned completed-outcome handoff repair and extends it
to the adjacent periodic probe and bounded background outcomes found by this
audit. T15 has no remaining implementation: move its unchanged accepted contract
to the retained-completion receipt in tasks.md (still a prerequisite and final
focused check), rather than merge new runtime work into it. This leaves 20 active
checkbox contracts, including retained T02/T03/T16 and final T30. Do not relaunch,
rename or reset T15 to obtain a budget. The execution journal must preserve its
accepted record when later explicitly reconciled; no workflow-control changes.

There are 17 planned first turns remaining (five reopened, nine T19–T27,
T29/T31 and docs), yielding 44/60 if each fits once; this is an estimate, not an
entitlement to 16 followups. T05's single remaining attempt and ordinary
no-progress/exhaustion stops still apply. T01's additions are confined to existing
publisher fake wrappers; T31 is only one status invariant; T29 only bounded
outcome classification/collection. If inspection cannot fit a packet within
8000 characters and one useful 24-step turn after startup/checks, block before
launch, not silently broaden scope or move deficient work to fresh IDs.

Cross-check performed against B1–B10:
- Every H finding has T01/T04/T05/T06/T19/T23/T29/T31 ownership; missing Linux
  integration/ownership proof has T20–T27 ownership. Dependencies in tasks.md
  order status and outcome fixes before dependent integration acceptance.
- Every retained proof is tied above to named subcase assertions and limitations.
  T01's absent trace/returned faults, T04's excluded regression, T05's uncombined
  causes, T06's fake cleanup, T17's missing logger route and T07's failed smoke
  are not retained as established proofs.
- T02/T03/T15/T16 need no additional repair based on this audit, but changed
  dependent contracts and source invalidate incompatible downstream acceptance;
  all exact final-tree checks remain mandatory.
- Structural OpenSpec validation is separate from semantic review. The primary
  may record READY_FOR_REVIEW only for these planning contracts, not application
  correctness, approved implementation, accepted task repairs or release.
