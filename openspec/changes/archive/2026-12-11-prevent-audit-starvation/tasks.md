# Tasks

## 1. Admission boundary

- [x] T01: Pause audit admission without canceling admitted work
  Scope: `cmd/ncsync/audit_gate.go`, `cmd/ncsync/audit_gate_test.go`
  Acceptance: Pause refuses new Begin calls without canceling an admitted context; Resume permits new work only after the same-kind reservation finishes; finish is idempotent; local and remote reservations remain independently bounded; parent cancellation still cancels admitted contexts. Add TestAuditGate with explicit pause/resume, repeated pause, same-kind exclusion, cross-kind admission, finish and parent-cancellation assertions, including concurrent race coverage. Update the gate's comments to describe file-boundary admission, not preemption.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^TestAuditGate$' -count=1`

Dependency: none. Preserve the Begin/finish contract used by runtime.go. Do not
change scheduler, auditor or resource limits in this task.

## 2. Continuous runtime composition

- [x] T02: Check admission between single-entry continuous audit batches
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/audit_loop_test.go`
  Acceptance: Serve constructs its auditor with BatchSize 1 before any audit worker starts; sync-once keeps its existing batch sizing and ordering. Share the existing min(16,max(1,workers*2)) budget calculation and run at most that many single-entry batches per tick with Begin/finish around each; stop on pause, cancellation, error, zero examined or cycle completion. Keep the production minute ticker and parent cancellation/join ownership. Add the design's runAuditLoopWithTicks seam without introducing another scheduler/public API. TestAuditLoopBudget must exercise successive items on one tick, budget exhaustion, pause between entries, zero-result/cycle stop and closed tick-channel termination; TestAuditBatchBudget must assert the existing lower/upper bounds and representative worker counts. Retain existing storage-error callback behavior and document loop ownership in source comments.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^Test(AuditLoopBudget|AuditBatchBudget|ReconciliationSuccessOnce)$' -count=1`

Dependency: T01. Use the real auditor with small fake repository/readers as
needed; do not replace engine.auditor with a new generalized interface. The
test seam accepts the tick channel and uses the engine's existing gate/auditor.
If fixture code needs reuse, place it in audit_loop_test.go for later tests. The existing
TestReconciliationSuccessOnce name was verified in reconciliation_once_test.go;
inspect its selected output and assertions during acceptance.

## 3. Real-auditor scheduling regressions

- [x] T03: Exercise local audit across polls
  Scope: `cmd/ncsync/audit_scheduling_fixture_test.go`, `cmd/ncsync/audit_scheduling_local_test.go`
  Acceptance: Add TestAuditSchedulingLocal using the manual-tick production loop, real auditor and hash, a synchronized fake audit.Repository and channel-controlled local files. Hold a matching read across at least three pause/resume transitions, assert exactly one open and no cancellation; finish under a final pause and assert exactly one cursor advancement and no next open until resume and a later tick. Supply the reusable fixture contract described in design.md.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^TestAuditSchedulingLocal$' -count=1`

Dependency: T02. No production changes. Use explicit handshakes and bounded
failure deadlines, not sleeps as synchronization or actual poll intervals.

- [x] T04: Exercise remote audit across polls
  Scope: `cmd/ncsync/audit_scheduling_remote_test.go`
  Acceptance: Add TestAuditSchedulingRemote using T03's fixture contract, real auditor and a controlled remote response. Hold a matching remote body across at least three pause/resume transitions; assert one open, no cancellation, exactly one advancement after release and no next open under a final pause until resume and a later tick.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^TestAuditSchedulingRemote$' -count=1`

Dependency: T03. Keep remote framing valid and the test deterministic.

- [x] T05: Exercise audit cancellation and storage recovery
  Scope: `cmd/ncsync/audit_scheduling_failure_test.go`
  Acceptance: Add TestAuditSchedulingFailure using T03's fixture contract and real auditor/loop. Assert parent cancellation finishes and closes an active remote body without advancing its item; separately inject a classified storage error from the repository and assert the callback receives it exactly once and the loop terminates. Join all goroutines with bounded deadlines.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^TestAuditSchedulingFailure$' -count=1`

Dependency: T03. Preserve error identity and avoid a second scheduler.

- [x] T06: Exercise remote audit request contention
  Scope: `cmd/ncsync/audit_scheduling_admission_test.go`
  Acceptance: Add TestAuditSchedulingAdmission using a real DAV client against an in-process controlled HTTP fixture and one-request admission. Assert foreground request acquisition waits while the admitted remote body is held and succeeds after audit completion; repeat with parent cancellation and assert body closure and subsequent acquisition with no leaked permits.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^TestAuditSchedulingAdmission$' -count=1`

Dependency: T03. Use real admission and DAV request ownership rather than a
fake semaphore. No Nextcloud service or Docker is required.

## 4. Real guarded-storage overlap regressions

- [x] T07: Exercise audit overlap with replacement
  Scope: `cmd/ncsync/audit_overlap_linux_test.go`, `cmd/ncsync/audit_overlap_fixture_linux_test.go`
  Acceptance: Add TestAuditOverlapReplacement with real guarded storage, state repository, publisher, gate and auditor. Select an owned file and hold a mismatching remote read; pause admission, publish different replacement bytes through staging and publisher, then release the audit. Assert the replacement bytes and durable entry remain intact, a repair and fresh parent directory scan are queued for current ownership, and the selected item advances once as missed without completing a clean cycle. Supply the reusable Linux fixture contract in design.md.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestAuditOverlapReplacement$' -count=1`

Dependency: T02. Use production repository and publisher operations, not SQL
mutation or a fake repository; synchronize selection/read and publication with
channels. A redundant validated repair is allowed; stale audit bytes must never
be published.

- [x] T08: Exercise audit overlap with owned removal
  Scope: `cmd/ncsync/audit_overlap_removal_linux_test.go`
  Acceptance: Add TestAuditOverlapRemoval using T07's real guarded-storage fixture. Select an owned file and hold a mismatching remote read, pause admission, establish repeated absence through real scan APIs and delete through publisher.DeleteOwned, then release the audit. Assert enqueue returns the owned-accessible-file error, the prior cursor and coverage remain unchanged, no repair or new parent work is queued, and the removed entry and file stay absent. Capture the work baseline after deletion and before audit release.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestAuditOverlapRemoval$' -count=1`

Dependency: T07. Real removal requires the durable repeated-absence candidate;
do not simulate it with direct database writes. Join the active audit before
closing repository or guard.

## 5. Production composition and validated repair

- [x] T09: Verify one-shot production audit sizing
  Scope: `cmd/ncsync/audit_composition_fixture_linux_test.go`, `cmd/ncsync/audit_composition_once_linux_test.go`
  Acceptance: Add TestAuditCompositionOnce using a one-worker production openEngine and actual syncOnce against the disposable in-process DAV fixture. Assert the reconciled root and owned file exist, both actual audit cursors advance over exactly two entries in one batch, and the effective budget is two. Supply the reusable fixture described in design.md; do not substitute a fake audit callback or call a sizing helper as evidence of composition.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestAuditCompositionOnce$' -count=1`

Dependency: T02. Retain existing one-shot ordering test. A failing prerequisite
or unexpected incomplete reconciliation is not evidence that sizing passed.

- [x] T10: Verify serve production audit sizing
  Scope: `cmd/ncsync/audit_composition_serve_linux_test.go`
  Acceptance: Add TestAuditCompositionServe using T09's fixture and actual openEngine/serve. Hold the first production reconciliation PROPFIND until cancellation, wait for that request, cancel and join serve before engine close; then run one real batch on the auditor installed by serve and assert exactly one of at least two durable entries advances. Verify in source that installation precedes worker launch; the fixture must not replace the production auditor.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestAuditCompositionServe$' -count=1`

Dependency: T09. Seed entries with real repository scan APIs and start from
known audit progress; inspect it before and after the single batch. Use bounded
handshakes and checked cleanup, not the minute ticker or a fake auditor.

- [x] T11: Verify fresh listing gates overlapping repair
  Scope: `cmd/ncsync/audit_overlap_validation_linux_test.go`
  Acceptance: Add TestAuditOverlapFreshListing using T07's reusable real replacement-overlap setup. With no preexisting target content work, assert the completed audit queues a repair and parent directory scan but no target content work; a provisional parent listing still creates no target content work. Commit a fresh listing containing the unchanged current owned-file metadata and assert target WorkContent is then scheduled, the repair marker remains, and replacement entry and mirror bytes remain intact.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestAuditOverlapFreshListing$' -count=1`

Dependency: T07. Use real StartScan, PutScanObservations and
CommitDirectoryScan, not a fake repository or direct SQL. Matching metadata
ensures the forced-repair path, not ordinary changed-file scheduling, is tested.
This verifies the durable scheduling boundary, not a completed transfer.

For T03-T11, no production changes are assigned; expose defects through the
ordinary repair path. Existing live-age tests remain in final checks; do not
change metric code or add an audit-duration metric.

## 6. Documentation reconciliation

- [x] T12: Reconcile documentation
  Scope: `docs/**`
  Acceptance: Compare the proposal and implemented changes with `docs/`; update affected guides or record why no update is needed; build the site.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

Dependency: T01-T11. In particular, reconcile the content-check explanation in
docs/usage/behavior.md and link to that canonical explanation from affected
status guidance. Explain finish-current-file versus pausing new work, shutdown
cancellation, and possible long sync delay under scarce request capacity. Keep
the existing meaning of sync_unconfirmed_seconds: age can grow while a pass is
blocked, unknown remains null, and thresholds/alerts are the monitor's job.
Do not expand scope into the 70-entry stall or coverage-reporting redesign.
Prerequisites: local Docker, the prebuilt digest-pinned Jekyll image from
scripts/check-docs.sh, Python 3, and writable disposable TMPDIR space sufficient
for both site builds/fixtures. Acquire a missing image separately before
validation; the check itself is offline and needs no host Ruby/Bundler/Node/npm.
No presentation/interaction changes or browser acceptance are proposed.

## Final validation

- `go test -race ./cmd/ncsync ./internal/audit ./internal/resource`
- `go vet ./...`
- `make lint`
- `make workflow-test`
- `go test -race ./...`
- `scripts/integration.sh`
- `scripts/check-docs.sh`

Run all task-focused checks on the final tree as required by the gate; the
commands above supplement rather than replace those checks. Run affected host
tests first, then cheap static checks before more expensive release checks.
Use the pinned Go 1.27.4 toolchain and pinned linter selected by make lint.

Classification/environment of final checks:

| Check | Category / environment | Evidence |
| --- | --- | --- |
| Affected cmd/audit/resource race tests | host-unit / host | Runtime ordering, existing stream integrity, bandwidth and live-age regressions; excludes Linux-only storage on macOS. |
| go vet ./...; make lint | static analysis / host | Pinned Go and linter; findings remain blockers. |
| make workflow-test | workflow-control / host | Python/mock local workflow checks; no workflow source edits. |
| go test -race ./... | full unit plus linux-storage / linux | All applicable packages and real guarded-storage regressions, including the small Linux stream harness. |
| scripts/integration.sh | compose-functional / compose | Disposable Nextcloud/TLS lifecycle and profile suite; not a production timing reproduction. |
| scripts/check-docs.sh | documentation-build / host-toolchain | Offline root/subpath site and link/fixture checks using local Docker and pre-acquired pinned image. |

## Linux validation

- `go test -race ./cmd/ncsync -run '^TestAuditOverlapReplacement$' -count=1`
- `go test -race ./cmd/ncsync -run '^TestAuditOverlapRemoval$' -count=1`
- `go test -race ./cmd/ncsync -run '^TestAuditCompositionOnce$' -count=1`
- `go test -race ./cmd/ncsync -run '^TestAuditCompositionServe$' -count=1`
- `go test -race ./cmd/ncsync -run '^TestAuditOverlapFreshListing$' -count=1`
- `go test -race ./...`

Native Linux with the pinned Go toolchain and disposable filesystem fixtures is
sufficient; no Compose service or device mount is needed for these storage
regressions. On macOS use the gate's pinned local Linux ARM64 container if
available; Docker is infrastructure there, not an intrinsic storage-test
dependency. The opt-in TestLargeFileRealStream is normally skipped; do not
claim that this run validates a real >4-GiB stream. No changed byte-counting or
large-file format requires rerunning that expensive opt-in case for this fix.

Compose functional prerequisites: local Docker/Compose v2, ARM64, openssl and
access to required images/Go modules. All fixtures/credentials/volumes must be
disposable and isolated; never run tests against the production deployment.
Report missing prerequisites, skipped cases and unrun checks explicitly.

## Workflow follow-up

- Planning stops at READY_FOR_REVIEW; review and implementation require their
  own requested phases and approvals.
- After verified implementation, reconcile the architecture component map's
  old audit-cancellation assessment during supervisor-owned spec synchronization
  and archival, preserving unrelated text. No worker edits workflow controls.
