# Prioritized tasks and recovery-boundary repairs

The full boundary/evidence matrix and assertion limits are in `recovery-audit.md`.
Retain inspected T02/T03/T15/T16 work. Explicitly reopen planning checkboxes for
T01/T04/T05/T06/T17; journal done states and old checks remain historical, not
proof of revised acceptance. After review and explicit apply reconcile those
same IDs to needs-work, retaining attempts respectively 2/2/4/2/3 of five.
Repair T01→T04→T05→T06→T31→T29 before Linux fixture work. T17 is independent after
retained T16. Reconcile revised T19–T27/T29/T30 and new T31 plus affected dependent
evidence. T01's missing fault/trace proof invalidates its claimed protocol proof
and dependent acceptance, not unrelated T02/T03 or push assertions.
No execution journal, attempts, logs or workflow controls are edited by planning.
Preserve all 27 recorded attempts and 60/change ceiling. T05 has only one turn
left; inability to fit means stop, not a new ID or hidden allowance.

Before new Linux fixture work, the supervisor runs the unfiltered affected-host
package checkpoint in Final validation and early vet/lint through the helper.
Focused filters alone did not establish compatibility with existing tests.
T23 owns the maintenance-loop predicate/order repair plus Linux proof;
host T06 does not claim that wiring is already correct.
T31 owns only the session status fence and intermediate/delayed refresh proof.
T29 owns completed scheduler/probe and bounded background outcome retention.
Neither enlarges T05's allowance or T06's failed-open repair. Their host checks
precede T23, which proves actual guarded wiring, not their combined fault model.

T07
reached its five-attempt limit; its useful partial fixture and all five attempts
remain recorded. Retire T07 and the unstarted T08–T14/T18 contracts; use new
T19–T27 contracts below, without resetting attempts or the change-wide budget.
Planning does not authorize implementation: review and explicit apply are required.
Retire unstarted documentation T28 in favor of final T30 so new T29 remains in
dependency order before documentation. T15's unchanged accepted contract is a
retained completion receipt below, not an active delegable checkbox; it keeps its
ID, attempt and final check. That leaves 20 active contracts with separate T31,
ordered by dependencies (not numeric ID), and T30 last. Historical contracts and
all attempts remain recorded; no new work is transferred to retired IDs.

Each TNN is a bounded implementation or focused integration task, estimated at
one 24-step worker turn: 4 startup/inspection, 12 implementation, 7 validation/
repair, 1 report. T19 fixture repair reserves 4/11/8/1. These are step
estimates, not measured timings; provision/warm the pinned Linux toolchain and
race build cache before implementation workers, without counting that as test
evidence. Each worker still runs its exact focused check within 90 seconds.
If startup/build/verification leaves insufficient useful budget, stop and
split before launch rather than planning follow-up exhaustion. Pass only compact objective/scope/interfaces/invariants and
assertions to a worker; split before launch if those estimates do not fit.
No workflow-control edits or new recovery framework, APIs, telemetry or
complete-checkpoint reuse. New named tests below are targets to create, not
claims that those regressions already exist.

## 1. Essential — Recover publication safely using existing lifecycle

- [x] T01: Identify the first publisher failure requiring replay
  Scope: `internal/publisher/publisher.go`, `internal/publisher/replay_test.go`, `internal/publisher/recovery_test.go`, `internal/publisher/reclaim_test.go`
  Acceptance: The first and subsequent latched publication errors, failed replay and latching reclamation error retain ErrBlocked and original causes; an asserted operation trace proves payload/intent/retirement/advance/install/namespace/completion ordering, returned post-commit pre-install and completion faults preserve legal recovery ownership and complete payload, blocked mutations perform no new mutations, and only successful replay clears the latch.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/publisher -run 'Test(PublisherRecoveryRequired|PublisherNamespaceBarriers|PublicationBlockedUntilReplaySucceeds|ReclaimLargeRetirementArtifacts)$' -count=1`

  Dependencies: none. Reopen the existing ID (two attempts spent, three remain).
  One 4/12/7/1 turn extending existing package-private recoveryStorage and
  recoveryRepository, not rebuilding fixtures. Preserve latching policy/signatures.
  Current selected tests have NO operation trace, NO post-commit/pre-install
  returned failure and NO CompleteIntent fault; the “completion barrier” row is
  only staging SyncDirectory failure. Do not retain the broader old proof claim.

  Extend TestPublisherNamespaceBarriers with a shared test-local trace for staged
  payload sync/close and namespace sync, successful CreateIntent, AdvanceIntent,
  retirement/install Rename, destination file/parent and consumed-source barriers,
  CompleteIntent attempt/effect and DeleteIntent. Assert exact prefixes/required
  order and forbidden later mutations after faults, not just event membership.
  Keep existing pre-intent/destination/staging sync/cancellation rows. Add returned
  faults for CreateIntent before effect, AdvanceIntent after successful intent
  commit before install, install Rename, and CompleteIntent before effect and
  after modeled atomic committed effect. Each fault has distinct error identity;
  assert ErrBlocked/original cause, legal state/ref/digest/complete bytes, and
  blocked PublishFile/EnsureDirectory/DeleteOwned/ReclaimPublished produce no
  new mutating trace events. Clear fault, Replay twice, assert convergence/reset.
  States 1/2 retain exact checkpoint; committed state 3 consumes checkpoint and
  retains complete destination/intent until cleanup (no second consumption).
  Add a small healthy file-to-directory retirement trace control using existing
  fakes: retirement rename and both barriers precede AdvanceIntent/install.
  No runtime changes, new public seam or seeded-state replacement for faults.
  These fakes model returned repository outcomes, not SQLite VFS/power loss.
  If the compact trace/fault addition cannot fit, block before launch; do not
  silently defer missing T01 proof to T26 or assign fresh fault-task budgets.

- [x] T02: Protect checkpoint release with unfinished-intent guards
  Scope: `internal/state/repository.go`, `internal/state/publication_ownership_test.go`
  Acceptance: Existing DeleteCheckpoint and DeleteAbandonedCheckpoint atomically protect unfinished-intent paths while retaining exact-reference/progress comparisons; unreadable state is not absence, stale owners cannot delete new checkpoints, and CompleteIntent still consumes its own checkpoint atomically.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state -run 'TestPublicationCheckpointRelease$' -count=1`

  Dependencies: none. Use existing indexed path and conservative state!=3 private
  SQL predicate/helper; no exported HasUnfinishedIntent, schema/JSON migration or
  Create/UpdateCheckpoint contract expansion. Host tests use in-memory/local
  repository fixtures. Include transaction ordering, states 1/2/unknown versus
  completed 3, and failed query/transaction. Maintenance skip returns false
  without unlink; ordinary protected release returns an observable refusal.

- [x] T03: Discard only after protected ownership release
  Scope: `internal/staging/staging.go`, `internal/staging/discard_test.go`, `internal/staging/reclaim_test.go`, `internal/staging/large_file_test.go`
  Acceptance: DiscardOwned and Artifact.Discard refuse other active owners, checked-close their own handle when applicable, durably compare-release an unprotected exact checkpoint before unlink/sync and preserve unfinished-intent evidence; release/unlink/sync failures and interrupted cleanup leave safe retained data or reclaimable orphans.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/staging -run 'Test(StagingProtectedDiscard|StagingDiscardOrdering|StagingCleanupNamespaceFailure|ReclaimAbandonedCheckpointsWaitsForActiveArtifactRelease|ReclaimOrphansPreservesCheckpointUnknownNameAndCancellation|StagingFilesystemFailures)$' -count=1`

  Dependencies: T02. Keep existing checkpointStore surface/fake signatures;
  update fake release behavior to match production. Cover both explicit discard
  entry points, abandoned-checkpoint skip, orphan sweep, stale refs and
  ForgetPublished refusal. Preserve lock ordering/self-discard reference counts
  and unknown names; assert ordering before filesystem removal.
  `TestStagingCleanupNamespaceFailure` uses package-local reclaimTestStorage
  events/syncErr and protected checkpoint fakes for DiscardOwned,
  Artifact.Discard, abandoned-checkpoint cleanup and orphan cleanup: inject
  SyncDirectory failure after permitted unlink, assert original error, no false
  successful cursor advance, no checkpoint resurrection and preserved unrelated/
  unknown/published bytes. A protected/refused release must record no unlink
  or namespace sync. This is the deterministic cleanup-barrier evidence, not
  the cmd-level Linux fixtures.

- [x] T04: Keep staging active through publication
  Scope: `internal/transfer/large_file_test.go`, `internal/transfer/publication_lifetime_test.go`
  Acceptance: A completed artifact remains active through PublishFile and is checked-closed exactly once afterward on success, failure or cancellation; successful publication followed by artifact-close failure returns the independently identifiable close error without rollback or discard, while write/checkpoint-sync/response-close failures still prevent publication; all close/publication errors survive and existing complete-checkpoint discard and partial-resume eligibility rules remain unchanged.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/transfer -run 'Test(TransferStreamIntegrity|TransferPublicationLifetime|TransferCheckpointEligibility|ResumeRequiresMatchingSourceVersionAndValidRange)$' -count=1`

  Dependencies: T01–T03 and retained T04 production implementation. This is the
  next remaining repair, before T19; one 24-step turn (4/12/7/1), using the normal
  remaining T04 allowance (two of five attempts already used). Preserve previous
  source and failure evidence; no production/interface edits, complete-artifact
  retry branch, workflow-control edits or weakened pre-publication checks.
  Read `transfer.go` finish/process ordering and both scoped test fakes.

  Reconcile `TestTransferStreamIntegrity/artifact_close_failure` in
  `large_file_test.go`: only the artifact-close failure occurs after publication.
  Assert one successful publisher call with the verified entry size/digest,
  independently retained close error via errors.Is, response closed, artifact
  close exactly once and no checkpoint discard/rollback. Keep write failure,
  checkpoint-sync failure and response-close failure at zero publisher calls;
  retain original-cause and failed-checkpoint-not-retried assertions, framing/
  checksum/version rejection, cancellation and range checks. Use streamPublisher's
  existing calls/entry and streamStager's artifact.closeCalls/discards; do not
  delete the existing failing regression or blanket-allow publication on error.

  Add a distinct `TestTransferPublicationLifetime` success-then-close-error row:
  PublishFile returns nil, Process returns a non-nil error matching closeErr,
  the artifact is active during the single publication and closes exactly once
  afterward. Assert sync → response-close → publish → artifact-close and no
  discard/rollback; minimally record discard calls in the local fake if needed.
  Check optional expected errors only when non-nil: errors.Is(nonNilError, nil)
  is false, so the existing combined nil-sensitive assertion cannot validate
  this new row. Keep success, joined publication+close and cancellation+close
  cases with each non-nil cause independently identifiable.

  The exact focused filter deliberately selects the complete existing stream
  integrity test as well as lifetime/eligibility/resume regressions. Inspect
  assertions and selected output, especially artifact_close_failure and the new
  success-then-close-error row; a passing old lifetime-only filter is insufficient.
  These fakes establish transfer handoff/error semantics, not real filesystem
  durability; T26 retains the Linux open-handle publication evidence.

- [x] T05: Stop and drain a reconciliation pass on publisher recovery
  Scope: `internal/reconcile/reconciler.go`, `internal/reconcile/publication_recovery_test.go`
  Acceptance: A publisher recovery error cancels the pass before retry bookkeeping/new job starts, dispatch and buffered-job consumption stop, all active workers are drained/joined, bounded failing-item cooldown is retained, and complete recovery results preserve their publication and retry-write causes even after an earlier ordinary failure or query exit, without post-pass publication or false success.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/reconcile -run 'TestReconcilePublisherRecovery$' -count=1`

  Dependencies: T01 and repaired/reaccepted T04. One remaining 24-step turn
  (4/12/7/1); retain all four prior attempts. Limit production changes to Run's
  failure aggregation/return. Keep the existing cancellation, locking, dispatch,
  worker/channel protocol, bounded RetryWork and ordinary first-failure summary.
  No new coordinator, option, API or scheduling behavior.

  The signal captures the error before handle joins RetryWork's result. Add a
  bounded accumulator of complete recovery-bearing worker results in the shared
  recordFailure path, used by both normal collection and shutdown drain; join it
  with the early signal, ordinary summary and query failure. Do not collect an
  unbounded history of ordinary errors, move cancellation after RetryWork, or
  rely only on the first recovery result when another recovering worker failed.

  Add a deterministic subcase to TestReconcilePublisherRecovery: Workers=1,
  ordered ordinary/recovery/later work, with distinct ordinaryErr, publication
  cause and a RetryWork failure only for the recovery path. Sequential dispatch
  guarantees the ordinary result is consumed first, rather than assuming an
  onRetry notification proves consumption. Minimally extend the local fake with
  per-path retry failure; Run must match all four errors (ordinaryErr, ErrBlocked,
  publication cause, retryErr), use an uncanceled recovery cleanup context, start
  no later job and do no post-pass completion. Preserve the concurrent blocked
  worker, query-exit, parent-cancellation and normal-retry subcases. Inspect both
  aggregation call sites; no sleeps, timeouts-as-success or synthetic final errors.

- [x] T06: Route publisher errors through existing session recovery
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/runtime_failure.go`, `cmd/ncsync/runtime_recovery_test.go`, `cmd/ncsync/publisher_recovery_test.go`
  Acceptance: Provenance-aware classification routes publisher/replay causes through existing recovery handling; failed-open cleanup close failure is terminal even when joined with retryable replay/storage causes or concurrent cancellation, both causes remain identifiable and no further open occurs; successful cleanup, post-serve checked-close ordering, intentional stop and one-shot incomplete behavior retain existing policy.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run 'Test(PublisherFailedOpenClose|PublisherSessionRecovery|PublisherOneShotStops|StorageSessionFailureVisibility|SchedulerReturnsStorageRecovery)$' -count=1`

  Dependencies: repaired/reaccepted T05. One bounded remaining repair turn
  (4/12/7/1); preserve two previous attempts and retained production changes.
  Inspect runtime.go's openEngine fail closure, failed-open branch of
  runContinuousSessions and runtime_failure.go's existing local-branch walker.
  Extract private failedEngineOpen(cause error, close func() error) error from
  the fail closure's error construction and call it there with instance.close.
  Call close once; attach private errFailedOpenClose only for a non-nil cleanup
  error, joining both causes. Extend the existing provenance walker with the
  marker; check it before ctx cancellation and retry classification in the
  failed-open branch. Keep the closure's nil-engine return and actual cleanup.
  No configurable constructor, public API, adapter, guard/repository fault seam,
  broad cleanup rewrite or changes to post-serve intentional-stop policy.

  New host TestPublisherFailedOpenClose invokes that production helper through
  the outer owner's open callback, not a preassembled sentinel-only return.
  Assert exactly one cleanup and one open, zero serve, and errors.Is for replay
  cause, ErrBlocked and close cause. Cover generic close failure and wrapped
  storage-retryable close failure, nested joins/wrapping and cancellation during
  cleanup; terminal cleanup wins and both causes remain observable. Positive
  control: successful cleanup after replay failure still permits the next open.
  Check remote-boundary nonclassification and an independently joined local
  marker through the existing walker. Flush the production diagnostics handler:
  terminal cleanup emits no recovered event or retry promise. Retain old
  publisher/session/one-shot/diagnostic cases and fixed safe recovery messages.

  This proves production cleanup-error construction and retry policy, not an
  injected actual guard/SQLite close failure. T25 supplies real failed-open
  replay/cleanup-success/reacquisition evidence. Retained batch early-return
  tests prove compaction gating only; T23 owns the still-missing maintenance-loop
  predicate correction and concrete Linux callback/session proof. Do not broaden
  isStorageSessionFailure globally or claim a fake session proves that wiring.

## 2. Essential — Session status and complete outcome boundaries

- [x] T31: Fence readiness at storage-session recovery invalidation
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/reconciliation_success.go`, `cmd/ncsync/publisher_status_test.go`, `cmd/ncsync/reconciliation_serve_test.go`, `cmd/ncsync/reconciliation_status_test.go`
  Acceptance: Recovery invalidation linearizes at the session status store before cancellation or post-pass publication; every later snapshot remains unavailable/waiting/incomplete without live success evidence despite in-flight or delayed refresh and recorder completion, while transient read unavailability, ordinary failures/blockers and a fresh replacement store can recover normally.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run 'Test(PublisherRecoveryStatusFence|ReconciliationSuccessPublicationFence|ReconciliationSuccessLiveUncertainty|ReconciliationSuccessStatus)$' -count=1`

  Dependencies: reopened/reaccepted T01/T05/T06. One status invariant, one
  24-step turn (4/12/7/1), not the scheduler/outcome repair. Read audit B5/status
  inventory plus runtimeStatusStore, refreshRuntimeStatus and production
  runServeReconciliationPass; preserve the existing uncertain-record latch.
  Introduce a private recovery-invalidated state under the store mutex; enforce
  it in Replace/Snapshot and recorder begin/finish/fail. Route
  invalidateStorageReadiness to it before stopRuntime. Ensure a completed recovery
  pass invalidates before post-pass status update, not only after scheduler return.
  Allow the minimal compatible private pass/updater changes necessary for this;
  don't constrain repair to a ctx.Err check or a post-return invalidation.
  Use isServeStorageFailure for controller terminal recovery too.
  Keep transient refresh-error MarkUnavailable distinct and nonsticky; no public
  status fields/API, extra coordinator or test-only runtime hook.

  New TestPublisherRecoveryStatusFence must invoke runServeReconciliationPass,
  real serveReconciliationSuccessRecorder, runtimeStatusStore and existing
  engine.refreshRuntimeStatus reader seam. A reader barrier captures ready/current/
  known timestamp before invalidation and holds before Replace. Another holds
  pass return/retry boundary; invalidate via production engine method, cancel
  internal context, then release the pass but hold its post-status callback
  before scheduler return. Assert unavailable/waiting/storage reason, both
  coverages incomplete, timestamp/known/age cleared immediately after invalidation,
  during post-pass refresh and after delayed Replace. Include concurrent Snapshot
  readers and a record finish racing invalidation; no ready/current resurrection.
  Also run a recovery pass with no maintenance invalidation: its own post-status
  boundary must invalidate before publishing. Preserve every returned error.
  Controls: ordinary read failure then reliable same-store refresh becomes ready;
  ordinary item error and false/nil blocker do not latch; successful commit remains
  historical; existing uncertain-record failure still latches; fresh store accepts
  reliable evidence while old store cannot reset. Channel barriers/bounded failure
  deadlines, no sleeps or final-only assertion. These are modeled query/pass
  outcomes, not actual guarded storage; T23 supplies production concrete wiring.
  Reconcile existing tests only where the private contract changes; retain their
  original positive/negative assertions.

- [x] T29: Retain pass errors across maintenance cancellation
  Scope: `cmd/ncsync/loop.go`, `cmd/ncsync/runtime.go`, `cmd/ncsync/publisher_handoff_test.go`
  Acceptance: Completed pass and periodic-probe storage-recovery results survive concurrent internal cancellation; after joins serve combines scheduler and every reported bounded background recovery outcome, preserving all independently joined causes through checked close without false success or changing operator-stop/retry policy.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run 'Test(PublisherMaintenanceCancellationHandoff|PublisherProbeCancellationHandoff|SchedulerReturnsStorageRecovery|SchedulerRetriesWithoutPush|PublisherSessionRecovery|PublisherRecoveryStatusFence)$' -count=1`

  Dependencies: repaired/reaccepted T05/T06 and T31, NOT T23 (which depends on this
  host contract). One 4/12/7/1 turn confined to completed outcome retention.
  Classify returned recovery before post-call ctx.Err in runPass and periodic
  probe branch. Preserve pre-call guards, nil/non-recovery cancellation, normal
  scheduling and outer intentional-stop policy. The production callback reports
  at most once from each of two audit loops and one maintenance loop, then returns:
  size existing sessionFailure channel for all three. Keep callback invalidation
  before cancel; no producer blocks or drops a reported independent outcome.
  Extract private joinServeSessionFailure(schedulerErr error,
  sessionFailure <-chan error) error from the existing post-join read site; drain
  all available outcomes, join storageRecoveryError for each with schedulerErr,
  return original schedulerErr if empty. Call only AFTER existing background/
  endpoint/listener joins; preserve statusErr joining. No new coordinator/hook.

  TestPublisherMaintenanceCancellationHandoff runs actual scheduler whose Run
  calls production runServeReconciliationPass with real recorder wrapper and
  T31's real status/refresh publication path, not a bypassing Run-only callback.
  At pass bookkeeping barrier, enqueue three distinct modeled background recovery
  outcomes through the production-shaped bounded channel, invalidate via engine
  method, cancel internal context and acknowledge before releasing complete pass
  result (ordinaryErr, ErrBlocked, publicationErr, retryErr). Assert unavailable
  status while callback is in flight and after delayed refresh, BEFORE scheduler
  return. Inspect scheduler result alone for all four causes, then production
  helper for each background cause (including later producers after cancellation).
  Feed that result through real outer owner with delegated session closeErr;
  one open/close, serve joins before close and every cause including closeErr
  identifiable. No test-created final join standing in for a broken production
  handoff. T05 proves real worker result construction; T23 concrete background
  wiring; modeled errors here do not prove SQL/syscall faults.
  Add TestPublisherProbeCancellationHandoff: first pass completes, periodic probe
  enters barrier, internal cancellation precedes returned joined storage error;
  classify before cancel-only nil and preserve independent cause without new Run.
  Include pass-only, three-background-only, empty-channel, nil/cancellation-only
  controls, no postcancel idle/success/retry transition and real parent operator
  cancellation exit 130/no replacement. All goroutines join; bounded deadline is
  failure, never recovery evidence.

## 3. Independent small patch — Correct push logging and timeout regressions

### Retained completion receipt — T15: Preserve finite push classes in the production logger
Scope: `internal/diagnostics/logging.go`, `internal/diagnostics/push_logging_test.go`
Acceptance: Existing logger allowlisting preserves finite push unavailable/malformed/transient/timeout/canceled classes in addition to authentication/other, while existing component-level suppression, rate/queue bounds, supported retry_after representation and secret/unknown-attribute filtering remain unchanged.
Category: host-unit
Environment: host
Validation: `go test -race ./internal/diagnostics -run 'Test(PushLoggingFields|PushComponentSuppression|LoggerBoundsOutputAndRedactsURLs)$' -count=1`

  Dependencies: none; independently implementable from T01–T06 and Linux tasks. No new phase,
  class-dimensional buckets, counters or generic duration/parser redesign.
  Test push versus runtime/other isolation, repeated same-component warnings,
  existing recovered behavior, bounded retry field including valid server delay
  above ordinary cap, secret/path/validator attr rejection and output limits.

- [x] T16: Emit push authentication recovery and supported retry fields
  Scope: `internal/push/listener.go`, `internal/push/discovery.go`, `internal/push/listener_logging_test.go`, `cmd/ncsync/loop.go`, `cmd/ncsync/loop_test.go`
  Acceptance: Push lifecycle/setup records use component push, existing events and retry_after, successful authentication explicitly resolves the push warning episode while first healthy startup remains observable, finite classification includes wrapped/joined DeadlineExceeded, and two disconnect/authentication cycles emit both warnings through diagnostics.NewLogger without altering hints.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/push ./cmd/ncsync -run 'Test(PushProductionLoggingCycles|PushDeadlineClassification|SchedulerPushHints)$' -count=1`

  Dependencies: T15 only. In-process OCS/WebSocket server with synchronized cycles;
  close/flush actual diagnostics handler before decoding records. Assert
  unrelated warnings remain suppressed, no false recovery on discovery alone
  or failed authentication, no secret/server/close text, and cancellation is not
  a new failure warning. Reconnect still queues one ordinary follow-up hint,
  never restarts an active transfer. Leave bucket structure unchanged.

- [x] T17: Cover existing admission and parent-context bandwidth waits
  Scope: `internal/resource/admission_test.go`, `internal/push/listener_waits_test.go`, `internal/push/discovery_test.go`
  Acceptance: Tests prove Requests=1 shared control/data serialization versus reserved control capacity at Requests>1, connect permit deadline before dialing and its actual Listener-to-production-logger timeout failure, discovery admission before request timeout, actual authentication/message bandwidth waits outside socket inactivity timers, prompt cancellation, permit reuse and no false network-failure warning under intentional rate limiting.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/resource ./internal/push -run 'Test(AdmissionControlDataContention|PushConnectPermitDeadline|PushAdmissionTimeoutProductionLogging|DiscoveryAdmissionBeforeTimeout|PushBandwidthParentContext)$' -count=1`

  Dependencies: T16. Regression-only: no production admission/limiter/monitor
  edits. Retain all three previous T17 attempts; reopen only the missing logger
  route, one 24-step turn (4/12/7/1), with no other production/test redesign.
  Hold actual permits and exhaust aggregate burst before waiting; use
  local server/barrier signals and short test deadlines. Assert wait reached,
  no dial while permit held, valid request after delayed discovery admission,
  parent cancellation/socket joins, no leaked permit and timeout survives the
  production logger. Include credentials, acknowledgement and established
  notify_file accounting. If a material unexpected defect requires production
  changes beyond this plan, stop and replan rather than broaden silently.

  Add `TestPushAdmissionTimeoutProductionLogging` in the scoped
  `listener_waits_test.go`, reusing package-local log decoding helpers.
  Start the actual Listener with diagnostics.NewLogger and an actual Admission
  whose only request permit is held. Assert its real derived plan has Requests=1
  and PushEnabled=true (sufficient socket/descriptor headroom). Successful
  in-process OCS discovery uses a separate non-nil uncontended Admission;
  Discovery.Admission=nil would inherit the held gate in withDefaults.
  ListenerOptions.Admission still holds the real exhausted gate, so its dial
  deadline expires before any WebSocket request. Assert InitialResult matches
  DeadlineExceeded, but do not
  cancel on that alone: it precedes reconnect's warning. A synchronized writer
  signals the real timeout failure record with sufficient output budget, then
  cancel/join Listener, release/reacquire the held permit and checked-close the
  diagnostics handler before final decoding. No concurrent bytes.Buffer reads,
  fixed-sleep coordination or helper-only/injected-class substitute.
  Require component=push, event=failure, message="push connection ended",
  fields.class=timeout and retry_after equal to the deterministic configured
  backoff. Assert zero WebSocket requests, no authentication/recovered event,
  leaked fixture credentials/endpoints or new cancellation warning. Bound waits
  as failures and ensure all failure paths cancel/join and release permits.

## 4. Essential — Bounded Linux integration and interrupted ownership

- [x] T19: Repair the production lifecycle fixture ownership boundary
  Scope: `cmd/ncsync/publisher_recovery_fixture_linux_test.go`
  Acceptance: A small Linux fixture runs a healthy actual openEngine/serve/runContinuousSessions lifecycle with one payload publication, correct durable bytes/work, intentional cancellation and checked close; its counters and barriers are safe for later focused scenarios.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run 'TestPublisherRecoveryFixture$' -count=1`

  Dependencies: repaired/reaccepted T01/T04/T06 and T31/T29 host checkpoint. Continue the existing partial T07 fixture, not a rewrite.
  Its captured Linux check `reports/checks/0053-1796911652015478000.log`
  fails both worker subcases because lines 407–410 query the repository after
  `runContinuousSessions` has returned and checked-closed the engine. The existing
  completion helper already checks no work and correct bytes while serving;
  preserve and assert that evidence before cancellation, not through a closed
  repository. Publish the opened session via a channel; serialize inspection
  against the wrapper's actual close with a test-only mutex and closed flag.
  Under that lock, reject a closed session and query work/read bytes; close takes
  the same lock, marks closed and delegates to the real engine. Check run.done
  and errors while waiting so an early serve failure cannot race inspection or
  become a timeout-success. Publish the immutable completion result before
  cancellation. The delegated `close` wrapper must capture its actual error
  and the test assert nil separately: intentional cancellation in
  `runContinuousSessions` masks close errors. Assert serve joined before close,
  run joined after close, one payload GET, bytes and work while ownership is live.
  Deadline failures are failures, never success; cancellation and cleanup must
  unblock/join every handler and session. Preserve the existing held-body gate
  and both effective-plan assertions. Do not change production behavior.

  Test-only fixture `newPublisherRecoveryFixture(t, workers)`
  returns generation/root, stable file metadata/payloads, synchronized per-path
  payload GET counters and a server barrier callback `(context.Context, path)`.
  Implement only PROPFIND/GET and bounded OCS-unavailable responses with
  httptest; use actual secret-file config/enrollment and >1-GiB free capacity
  plus recovery inodes, not the smaller direct-stager reserve. Cleanup joins
  handlers, sessions and transports. Keep DAV/audit request counts separate:
  cancel at observed publication/work completion before idle remote audits can
  add payload requests; later scenarios bracket counters at explicit barriers.
  Export nothing. Later tests call the existing open-factory boundary directly;
  a test-only continuousSession wrapper may delegate serve/close to *engine and
  record their completion, never replace their implementation. Shared event
  recorder is mutex-protected; no fixed-sleep coordination or recovery branches
  in this task. Bounded condition polling for durable completion may remain,
  with session-done/error observation and synchronization against close.
  Use normal config worker_limit=workers, http_request_limit=workers and
  tcp_connection_limit=workers+1, with actual openEngine resource derivation.
  Expose the actual engine.admission.Plan() for assertions before any blocking
  callback is enabled; never replace its Plan/Admission. The fixture smoke test
  includes a workers=3 subcase asserting Workers=3, Requests=3, DataRequests=2,
  Sockets=4 and Descriptors>=32, as well as its healthy publication/close.
  Provision detected CPU/memory sufficient for three workers and at least 64
  descriptors before the 32-descriptor reserve, leaving room for sockets and
  staged-file handles. Insufficient effective capacity
  fails the prerequisite with plan details; no silent skip or weakened barrier.
  Retain single-worker support for T21; workers does not mean data permits.

- [x] T20: Extend the DAV fixture to multiple stable files
  Scope: `cmd/ncsync/publisher_recovery_fixture_linux_test.go`
  Acceptance: The reusable DAV fixture serves at least four distinct stable file paths with matching per-path metadata and bytes, isolated synchronized GET counters and cancellable post-header body barriers, without changing the existing one-file lifecycle behavior.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run 'TestPublisherRecoveryFixture(MultiFile)?$' -count=1`

  Dependencies: T19. Add a small immutable test-only path-to-payload/metadata
  configuration made before server requests; retain the default one-file call
  and callback event names. Root PROPFIND lists each configured file with stable
  validator, exact length and matching GET response; GET counters and callbacks
  identify the actual path. A bounded in-process HTTP fixture test exercises four
  paths, checks the listing and bytes, isolated counts, headers-before-held-body,
  release and cancellation/handler join. Avoid production hooks, real recovery,
  concurrency scheduling and mutable per-request fixture configuration. This
  supplies T22, whose queued-job proof cannot use the current single-file server.

- [x] T21: Prove one-time production publication recovery
  Scope: `cmd/ncsync/publisher_recovery_linux_test.go`
  Acceptance: A single-worker actual continuous engine recovers a generic pre-intent publication conflict without container restart, does not redownload in its blocked session, checked-closes before replacement, then publishes correct bytes and resolves durable work with at most one allowed pre-intent redownload.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run 'TestPublisherRecoveryProduction$' -count=1`

  Dependencies: T19/T20. Reuse its fixture/wrapper/events unchanged. Create an
  unequal unowned destination for the one file; at replacement open assert the
  first serve returned ErrBlocked and old close succeeded, then remove only the
  test-owned conflict. Count GETs per session (one initial, at most one after
  successful reopen), not global time windows. Keep production cooldown policy;
  use existing repository PutWork at the replacement boundary to make retained
  fixture work due, explicitly recording this test scheduling acceleration.
  No concurrent body, replay fixture, new production hook or fake-engine evidence.

- [x] T22: Prove concurrent production cancellation before replacement
  Scope: `cmd/ncsync/publisher_recovery_concurrent_linux_test.go`
  Acceptance: With three production engine workers and an asserted effective plan providing two data permits, two actual concurrent content GETs rendezvous; one publication conflict cancels the other's blocked body, joins the old engine before checked close/replacement and leaves additional queued durable work unstarted after the recovery signal.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run 'TestPublisherRecoveryConcurrent$' -count=1`

  Dependencies: T20/T21. Reuse T20's multi-file fixture with workers=3 and T21 conflict pattern.
  Before enabling barriers assert actual Workers=3, Requests=3, DataRequests=2,
  Sockets=4 and Descriptors>=32; no production admission edits or fake permits.
  At the first-open boundary seed stable file observations via existing
  StartScan/PutScanObservations/CommitDirectoryScan, then PutWork at least four
  content jobs in known due-time/path order; keep root scan/check work
  future-due via PutWork so no metadata request occupies a data slot. Record
  this fixture-only scheduling and keep production retry/admission untouched.
  First three content jobs fill worker slots. Assign the failing candidate and
  sibling by first/second GET arrival under the shared recorder lock; all three
  candidate paths have test-owned unequal destination conflicts, so scheduling
  order cannot select an unprepared failing path. Release the first payload only
  after the second GET has flushed headers with an incomplete body. Hold that
  sibling until real request-context cancellation, not merely a permit wait.
  The third dispatched job may wait for admission or start GET when the failing
  response closes before publication/cancellation; if admitted, hold its body
  until cancellation too. It is in-flight, not queued; do not demand zero GETs
  for it. Fourth/later jobs remain durable/not dispatched while all workers are
  occupied. Before next open assert their zero GETs, absent checkpoints and
  unchanged work/attempts; inspect retained work/checkpoints for active jobs.
  Combine saturated-worker ordering/production join inspection and T05's
  dispatch tests; server zero-GET counts alone are not proof of no job start.
  Record cancellation and handler completion for admitted blocked bodies, serve
  return after client worker joins, checked close and next open. Join server
  handlers before replacement; do not infer client join from server completion
  or require a total order between remote completion and serve return.
  Barriers have bounded failure deadlines and cancellation cleanup; no sleeps
  or deadline expiry counted as recovery. Insufficient capacity is not a pass.
  At next open stop intentionally after the ordering assertions; T21 already
  proves eventual publication. No replay or new fixture framework.

- [x] T23: Verify real maintenance recovery wiring on Linux
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/publisher_maintenance_linux_test.go`
  Acceptance: The maintenance loop classifies completed generic publisher recovery before cancellation suppression using isServeStorageFailure; a real guarded reclaimer propagates it, runMaintenanceBatch skips compaction, and the actual serve callback invalidates readiness, cancels/joins session work and returns recovery before checked close.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run 'TestPublisherMaintenanceRecovery$' -count=1`

  Dependencies: repaired/reaccepted T06, T31/T29 and T19/T22. Production scope is
  runMaintenanceLoop's completed-error handling: use isServeStorageFailure BEFORE
  ctx.Err suppression of ordinary warnings, forwarding a returned recovery even
  if another internal producer canceled meanwhile. Cancellation-only does not
  trigger recovery. Preserve immediate first batch, warning policy and ticker.
  No broad runtime rewrite or fake substitute; actual serve regression must fail
  without the full predicate. Classify audit's already-correct predicate/order by
  source inspection; T29 covers bounded concurrent producer outcome retention.
  Latch the real publisher using EnsureDirectory against
  a test-owned conflicting unowned file before serve; no sentinel-only fake.
  The real maintenance.New reclaimer retains its real repository. For the
  direct batch subtest only, shallow-copy the idle engine and set the copy's
  repository to nil as a fail-if-Compact-called tripwire: successful early return
  must preserve ErrBlocked/cause without dereference/panic. Original engine
  stays intact, is checked-closed normally, and a separate healthy batch is the
  positive control. No production pointer/interface/seam changes.
  For the serve subtest keep all components real; block root PROPFIND in T19's
  server callback so reconciliation cannot itself reach the blocked publisher.
  Maintenance runs immediately (no ticker wait), fails through ReclaimPublished
  and serve returns recovery with parent still live. The scheduler may be
  canceled before request admission; do not require a request to win that race.
  If admitted, its blocked request must be canceled/joined. Assert the actual
  listener Done channel is closed, inspect serve's background joins, check
  unavailable readiness after return, then checked close before the next
  open-factory call. This Linux scenario proves concrete routing/final state,
  not a deterministic intermediate-state race: T31/T29's production pass/status
  callback barriers prove that boundary without requiring a request to win
  immediate maintenance. Do not introduce a join hook to force Linux timing.
  T22 owns
  general concurrent-transfer ordering; this task only isolates maintenance
  provenance. Do not claim a fresh live maintenance syscall failure: publisher
  package fault tests prove latching failures; this test proves their wiring.

- [x] T24: Protect unfinished intents through real cleanup
  Scope: `cmd/ncsync/publication_ownership_fixture_linux_test.go`, `cmd/ncsync/publication_ownership_linux_test.go`
  Acceptance: Closed old-mtime artifacts with cleanup-eligible checkpoints and prepared unfinished file intents survive explicit discard, abandoned-checkpoint cleanup and orphan sweeps despite stale source observations; retained ref/digest and staged bytes remain exact and unknown/published bytes are unchanged.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run 'TestPublicationIntentRetention$' -count=1`

  Dependencies: T02–T04/T19. Create local test-only helper
  `seedPreparedPublication(t, guard, repo, stager, entry, payload) state.Intent`:
  Create/Write/SyncCheckpoint/Close then repository.CreateIntent, v2 file kind 1,
  state 1, canonical ID, NewDigest SHA-256, NewIdentity JSON fields kind/ref/
  size/validator/remote_id/modified_unix_ns/observed_unix_ns from current publisher
  format. Return intent with checkpoint ref encoded; do not export/share
  publisher-private types or package fakes. The fixture owns only the allocation,
  not an openEngine replay that would consume the seeded state.
  Set artifact mtime old through its guarded file handle. Checkpoint Create/
  Update stamps real time; do not pretend ProgressUnixNS can backdate it.
  Call the existing reclamation APIs with an explicit cutoff later than the
  persisted checkpoint progress, modeling age eligibility without waiting or
  changing production clocks/SQL. This tests eligibility at the supplied cutoff,
  not the maintenance wall-clock progression. Compare exact checkpoint/ref/digest, file bytes,
  unfinished intent and conservative refusals after each cleanup path; include
  changed observation and stale exact-ref release attempts. No replay-state
  matrix, namespace fault injection or subprocess in this task.

- [x] T25: Prove startup replay retries without payload downloads
  Scope: `cmd/ncsync/publisher_replay_retry_linux_test.go`
  Acceptance: Repeated actual openEngine replay failures admit zero payload GETs, retain the valid unfinished intent and its payload, checked-close each failed open, and converge after correction with no redownload of the replayed file.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run 'TestPublisherReplayRetryProduction$' -count=1`

  Dependencies: T21/T24. Reuse T19 DAV counters and T24 prepared-intent helper;
  close seeding guard/repository before continuous opens. Put a test-owned
  unequal destination at the intent path to fail actual replay, count at least
  two failed factory calls, assert ErrBlocked plus cause and retained intent/
  ref/digest/bytes between closed attempts (state may advance from 1 to 2 before
  installation is refused), then remove only that conflict.
  Successful replacement and reacquired same-root writer lock prove previous
  failure cleanup. Assert correct owned destination/checkpoint consumption at
  successful open, before serve/audits; verify zero file GETs through one
  unchanged reconciliation pass: call actual replacement reconciler.Run at
  the open boundary before serve/audit goroutines start, then cancel and
  checked-close through the continuous owner. T21 separately proves serving.
  No live syscall fault
  claim, new seam, concurrency case or complete-checkpoint reuse.

- [x] T26: Verify replay boundaries and live-handle publication
  Scope: `cmd/ncsync/publication_restart_linux_test.go`
  Acceptance: Real reopen/replay converges idempotently from prepared, installed-before-completion and completed file states with old-or-new complete bytes, correct checkpoint consumption and no unknown-data deletion; publication with its staging handle still open succeeds on Linux.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run 'TestPublicationOwnershipRestart$' -count=1`

  Dependencies: T24/T25. Use T24 helper without new format abstractions:
  prepared is its output; installed is AdvanceIntent 1→2 plus guarded
  Rename(stage, mirror) and namespace sync, leaving checkpoint; completed
  additionally calls real repository.CompleteIntent with the matching owned
  entry/ref, retaining state 3 before publisher retirement/intent deletion.
  Do not use successful PublishFile to seed state 3: it also forgets the intent.
  Close/reopen real storage between seed and Replay; run Replay twice and compare
  digest/owned entry/work/checkpoint and exact bytes. Include one direct
  Create/Write/SyncCheckpoint→PublishFile→checked Close path retaining the live
  artifact handle; transfer's exactly-once close/error matrix remains T04.
  These are seeded legal protocol boundaries, not failed syscall/power-loss
  evidence. T01/T03 own deterministic namespace-barrier failures.

- [x] T27: Verify interrupted cleanup leaves a reclaimable orphan
  Scope: `cmd/ncsync/publication_cleanup_linux_test.go`
  Acceptance: A subprocess stops after durable exact unprotected checkpoint release and before unlink; parent proves the boundary/exit, reopens storage and reclaims the remaining orphan without changing unknown or published bytes.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run 'TestPublicationCleanupInterruption$' -count=1`

  Dependencies: T24/T26. Reuse local allocation/artifact setup, not the DAV
  server. Child dispatch is a branch of this same named test under a private
  environment flag, so no standalone skipped helper appears as evidence.
  Child closes its artifact, invokes public DeleteCheckpoint(path, exactRef)
  with no unfinished intent, verifies absent checkpoint and intact stage,
  syncs a boundary marker, then os.Exit with a dedicated expected code before
  unlink. Parent asserts marker/code and both boundary facts after real reopen,
  ages the canonical orphan and runs bounded ReclaimOrphans to convergence.
  This models the safe cleanup protocol boundary using existing calls; it does
  not inject a crash inside DiscardOwned. T03's event-trace tests bind the actual
  discard ordering to that boundary. No production hooks or crash framework.

## 5. Documentation

- [x] T30: Reconcile documentation
  Scope: `docs/**`
  Acceptance: Compare the proposal and implemented changes with `docs/`; update affected guides or record why no update is needed; build the site.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

  Dependencies: all preceding active tasks, retained T15 receipt, T31/T29 and repaired T17.
  Compare canonical troubleshooting/behavior/status guides.
  Explain recovery and allowed pre-intent redownload; staging mtime is not
  creation/completion time (writes, resume-tail truncation, remote mtime setting
  before publication); closed artifacts/checkpoints may persist. Authentication
  only enqueues a coalesced ordinary-sync hint. Quiet logs can reflect suppression,
  not binary mismatch or nil reads. No incident-causality/data-loss/corruption/
  disk-full claims, new telemetry promises or duplicate/process manuals.

## Final validation

- `go test -race ./internal/transfer ./internal/reconcile ./cmd/ncsync`
- `go test -race ./internal/publisher ./internal/state ./internal/staging ./internal/diagnostics ./internal/push ./internal/resource`
- `go test -race ./internal/diagnostics -run 'Test(PushLoggingFields|PushComponentSuppression|LoggerBoundsOutputAndRedactsURLs)$' -count=1`
- `go vet ./...`
- `make lint`
- `make workflow-test`
- `go test -race ./...`
- `scripts/integration.sh`
- `scripts/check-docs.sh`

Classification and prerequisites:

- Vet/pinned lint: host static checks, Go 1.27.4; make lint pins golangci-lint
  v2.15.0. Run cheap static checks after the first coherent code batch and on the
  final tree. Provision missing toolchain/dependencies separately.
- Host-unit: affected package tests with race detector, temporary files/local
  in-process servers only. No Compose or independently provisioned services.
  The unfiltered affected-package command is an early supervisor checkpoint
  after T01/T04–T06/T31/T29 repair and before T19 on macOS/host; it must also have final-tree
  evidence. On Linux that same command includes linux-storage tests and requires
  Linux storage prerequisites; do not reuse its host pass as Linux evidence.
- Workflow-control/host: make workflow-test needs Python 3 and mocked/local
  fixtures, not application services. No workflow-control edits are assigned.
- Full go test -race ./... is the release Go check **on Linux**, including both
  host-unit and linux-storage tests. A macOS run excludes Linux storage coverage.
- Compose-functional/compose: scripts/integration.sh, local Docker/Compose v2,
  Linux ARM64 or macOS ARM64 Docker Desktop, openssl and image/Go-dependency
  provisioning. Follow existing engineering scenario order, isolated fixtures/
  credentials/volumes and teardown. It does not currently cover push/crash/outage.
- Documentation-build/host-toolchain: Python 3, local Docker and pre-provisioned
  `jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4`,
  writable approved TMPDIR scratch and container 256-MiB tmpfs. Image acquisition
  may need network; scripts/check-docs.sh itself is offline with read-only inputs
  and disposable output. Do not install host Ruby/Bundler/Node/npm.

Use execution-helper captured evidence for exact commands on the final tree/
environment. Worker checks have 90-second process-group bounds; supervisor
checks 900 seconds. Inspect assertions and execution selection, not names alone;
missing tools, skipped/excluded regressions and no-tests-to-run are not passes.
Full suite and site checks remain required even though this is a smaller patch.
No visual/interaction change is planned; static site success is not browser proof.

## Linux validation

- `go test -race ./cmd/ncsync -run 'TestPublisherRecoveryFixture$' -count=1`
- `go test -race ./cmd/ncsync -run 'TestPublisherRecoveryFixture(MultiFile)?$' -count=1`
- `go test -race ./cmd/ncsync -run 'TestPublisherRecoveryProduction$' -count=1`
- `go test -race ./cmd/ncsync -run 'TestPublisherRecoveryConcurrent$' -count=1`
- `go test -race ./cmd/ncsync -run 'TestPublisherMaintenanceRecovery$' -count=1`
- `go test -race ./cmd/ncsync -run 'TestPublicationIntentRetention$' -count=1`
- `go test -race ./cmd/ncsync -run 'TestPublisherReplayRetryProduction$' -count=1`
- `go test -race ./cmd/ncsync -run 'TestPublicationOwnershipRestart$' -count=1`
- `go test -race ./cmd/ncsync -run 'TestPublicationCleanupInterruption$' -count=1`
- `go test -race ./...`

Native Linux with real guard/openat2 and a disposable local filesystem suffices;
no Compose, external Nextcloud, device mounts or elevated capabilities required.
On macOS a suitable local Linux container/VM can supply the platform; Docker is
optional infrastructure, not a dependency of these storage tests. Record kernel/
filesystem/toolchain identity. Subprocess helper is evidence only when parent
assertions establish the intended protocol boundary and successful recovery;
the child is dispatched inside the parent test, not a standalone skipped helper.
Returned namespace-sync failures run on the host in T01/T03's package-local
tests; these Linux commands do not claim syscall fault-injection coverage.

## Deferred — not implementation tasks

- Complete-checkpoint publication reuse and its current-source/version proof.
- In-engine replay, new engine-wide coordinator, constructor seams/adapters.
- Extra remote validation requests, new counters/watchdog/wait-reason status,
  class-dimensional suppression and throughput/performance optimization.
- New Compose push/fault scenario framework, broad crash hooks or soak targets.

These are not needed to accept the corrective patch. A future request needs a
separate proportional design and evidence; do not reintroduce them as cleanup.
