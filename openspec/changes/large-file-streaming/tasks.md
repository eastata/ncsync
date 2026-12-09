# Tasks

## 1. Capacity and streaming

All tasks are new work; no acceptance/journal is inherited from either canceled
change. D1–D6 refer to design.md. Every task includes its own focused tests and
relevant code comments; T12 is final reconciliation, not deferred unit testing.
Budget each worker for 4 startup, 14 implementation, 5 verification and 1 report
steps. No worker edits workflow controls or expands scope without review.
New test names below are required deliverables; filters must execute their
assertions, not merely exit zero. Routine tests use bounded bytes, not GiBs.

- [ ] T01: Remove redundant staging-byte permits
  Scope: `internal/resource/admission.go`, `internal/resource/admission_test.go`, `internal/staging/staging.go`, `internal/staging/capacity_test.go`
  Acceptance: D1; no dependencies. Delete the internal StagingByte pool, StagingBytes plan field, transferObjectCap and releasePermits closures together with their callers/tests; retain all other pools and serialized capacity reservations. TestCapacityReservationsLargeStreams proves one-worker 41,690,460,664-byte capacity eligibility, constant-size grow bookkeeping over many writes, aggregate exhaustion/release, checked int64 totals, failed growth and grow/Close race safety with exact-once release. Existing headroom/admission tests remain valid. No lifecycle cap removal, periodic checkpoint policy or new reservation subsystem in this task.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/resource ./internal/staging`

- [ ] T02: Remove staging lifecycle ceilings and preserve contextual I/O failures
  Scope: `internal/staging/staging.go`, `internal/staging/large_file_test.go`
  Acceptance: Depends T01; D1/D5. Remove Create/Write/OpenOwned/ResumeOwned payload caps while retaining nonnegative int64 extents, owner/digest/regular-file/tail checks and fixed buffers. TestStagingLargeFileLifecycle covers 2^32-1/2^32/2^32+1/41,690,460,664/MaxInt64 edges via bounded fake stat/capacity data, checked write/read extent arithmetic and real small prefix verification. Successful SyncCheckpoint releases exactly the newly materialized claim after file sync and DB commit; failed barriers retain claims. TestStagingFilesystemFailures injects EFBIG/ENOSPC/EDQUOT/permission/EIO, partial writes, truncate/seek/sync/close failures and cancellation; errors.Is retains causes and operation/path/extent context, no durable checkpoint is advanced past a failed barrier, nil/empty/final resume reservations are safe, and only remaining bytes are newly reserved. Cleanup behavior belongs to T05.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/staging`

- [ ] T03: Remove transfer gates with overflow-safe framing and periodic checkpoints
  Scope: `internal/transfer/transfer.go`, `internal/transfer/resume_test.go`, `internal/transfer/large_file_test.go`
  Acceptance: Depends T02; D2. Delete listed/header/unknown/final caps; use bounded read requests, checked position increments and difference-based checkpoint intervals, never MaxInt64+1. TestTransferLargeFileBounds directly tests production arithmetic at all D6 boundaries and proves large known/header metadata reaches staging/body processing without pretending bytes were hashed. TestTransferStreamIntegrity uses small real known/header/unknown bodies for exact/short/overlong EOF, checksum/ETag/range rejection, ignored range restart, cancellation and write/sync/response-close failure with zero premature publication. TestTransferPeriodicCheckpoints exercises multiple 8-MiB intervals with a small generated stream for unknown/weak and strong streams, asserts invocation/order of the existing claim-releasing barrier contract tested in T02, and keeps unknown/weak interruption nonresumable. Existing real-prefix resume assertions remain.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/transfer`

- [ ] T04: Remove audit ceilings and check hash counters
  Scope: `internal/audit/audit.go`, `internal/audit/audit_test.go`
  Acceptance: Depends T03; D3. TestAuditLargeFileEligibility proves local/remote large metadata reaches actual stat/read seams rather than a cap miss, clearly labeling early-failure selection evidence. TestAuditStreamIntegrity covers real small hashes, mismatch repair, local before/after stat changes, remote short/overlong framing, read/close failure and cancellation without false complete coverage. TestAuditCountBounds directly exercises production count arithmetic at D6 boundaries and never returns an overflowing count; fixed buffers and shared admission/rates remain. No audit scheduling redesign or fake full-large hash.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/audit`

## 2. Bounded cleanup

- [ ] T05: Reclaim oversized orphan and abandoned-checkpoint artifacts
  Scope: `internal/staging/staging.go`, `internal/staging/reclaim_test.go`, `internal/maintenance/reclaimer.go`, `internal/maintenance/reclaimer_test.go`
  Acceptance: Depends T02; D4. TestReclaimLargeStagingArtifacts covers both cleanup paths at above-target and MaxInt64 fake stat sizes: one eligible object in an empty batch then stop, no overflow, no oversized second object, inode cap, zero/missing objects, cancellation and later sweep/wrap progress. Preserve live owner, referenced/unknown/nonregular/young artifact guards, exact abandoned-owner deletion and directory-sync ordering; failed sync does not publish maintenance progress. Remove cleanup lifecycle cap checks and rename the existing maintenance byte constant as a target, with no format/age/page change. Existing maintenance cursor reconstruction tests remain.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/staging ./internal/maintenance`

- [ ] T06: Reclaim oversized completed retirement objects
  Scope: `internal/publisher/publisher.go`, `internal/publisher/reclaim_test.go`
  Acceptance: Depends T05; D4. TestReclaimLargeRetirementArtifacts uses existing intent/storage seams and bounded actual bytes to prove above-target/MaxInt64 cost admission in an empty batch, stop after one, checked counters, inode limit, missing/zero-cost objects and later cursor-wrap progress. Retain actual identity/digest verification with small payloads; never pretend synthetic metadata is full large hashing. Unknown/unproven objects, young and unfinished intents survive; cancellation and sync/unlink errors preserve retry/replay ordering and do not prematurely forget intent ownership. No publication/replay architecture changes.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/publisher`

## 3. Actionable existing diagnostics

- [ ] T07: Reuse bounded redaction for ordinary operation failure details
  Scope: `internal/diagnostics/logging.go`, `internal/diagnostics/diagnostics_test.go`, `cmd/ncsync/runtime_failure.go`, `cmd/ncsync/runtime_failure_test.go`
  Acceptance: Depends T02; D5. Provide diagnostics.SafeDetail(string) string and cmd-local runtimeFailureDetail(error) string, not a capability/policy package. TestRuntimeFailureDetail verifies wrapped/joined EFBIG, capacity, ENOSPC, EDQUOT, permission and EIO retain distinct finite advice before bounded source-relative operation/extent context; EFBIG never asserts which host limit applied and HTTP-only errors never imply a local size limit. TestSafeDetail verifies the 512-byte UTF-8/single-line bound, existing input refusal, credential/URL-query redaction and hostile controls. Bound combined advice/detail to 768 bytes; no arbitrary logger attributes, new log queue or service interface.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/diagnostics ./cmd/ncsync`

- [ ] T08: Wire failure details through scheduler logs, CLI and existing status
  Scope: `cmd/ncsync/loop.go`, `cmd/ncsync/runtime.go`, `cmd/ncsync/runtime_failure_test.go`, `cmd/ncsync/loop_test.go`, `cmd/ncsync/reconciliation_once_test.go`
  Acceptance: Depends T03/T07; D5 ordinary-work/CLI owner only. TestRuntimeFailureVisibility injects contextual EFBIG/capacity-admission failures through runScheduler with diagnostics.NewLogger and the production isServeStorageFailure predicate (these must remain ordinary retries), and filesystem failures through runOneShot/renderRuntimeFailure plus the actual CLI report writer; decoded log and written CLI output retain advice, safe path/extent, allowed storage class and retry_after where applicable. Keep StateWaiting cause and map work failures to existing storage_io/blocked advice without new status values or fields; remove duplicate generic runtime state warnings and use actual failure/recovered events. Assert first unsuppressed failure output, bounded repeated failures, redaction and no raw paths in encoded status. Preserve the production storage-failure early return; ENOSPC/quota/permission/EIO serve visibility is separately required by T09, not satisfied here. Existing retry/session recovery, work retention, exit-3 incomplete semantics, cancellation and no-success-refresh assertions remain; do not redesign scheduler or promise lossless per-file logs.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync ./internal/diagnostics`

- [ ] T09: Expose actionable production storage-session recovery logs
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/runtime_recovery_test.go`
  Acceptance: Depends T07/T08; D5 session-recovery owner only. Replace runContinuousSessions generic open/failed-session warnings with runtimeFailureDetail, component=runtime, event=failure, class=storage and retry_after using the same single policy.Next result as the actual wait. Emit event=recovered only after successful replacement open/validation/replay, not failed probes; do not duplicate scheduler failure warnings or change signatures/retry classification. TestStorageSessionFailureVisibility uses diagnostics.NewLogger installed/restored as slog.Default serially and the existing continuousSession seam; its serve callback calls runScheduler with StorageFailure=isServeStorageFailure, not a substituted predicate or disabled hook. For each wrapped ENOSPC/EDQUOT/EACCES/EPERM/EIO assert scheduler return preserves the recovery marker and errno, runContinuousSessions emits an actionable first JSON failure with safe operation/path/extent and supported fields, repeated failed opens remain bounded/redacted without false recovered events, successful reopen emits recovered, and a later failed session produces fresh detailed output after suppression clears. Include a fresh-logger initial-open-failure case so open diagnostics cannot hide behind suppression. Flush/close the handler before decoding; assert message bounds and secret/URL-query/control redaction. Assert old serve workers joined and checked close succeeded before reopen, failed close exits retaining both causes with no reopen, cancellation stops retries, and status remains finite/path-free with existing unavailable/storage and uncertainty-latch behavior. No real Linux storage or new injection API; reuse existing recovery-test patterns. Existing success reload/reconciliation assertions remain green.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^(TestStorageSessionFailureVisibility|TestSchedulerReturnsStorageRecovery|TestReconciliationSuccessSessionReload)$' -count=1 -v`

## 4. Real storage and explicit large-stream evidence

- [ ] T10: Verify sparse large extents and existing guarded recovery
  Scope: `cmd/ncsync/large_file_linux_test.go`
  Acceptance: Depends T04/T06/T09; D6. TestLargeFileGuardedStorage reuses storageFixture and real guard/repository/staging/publisher: sparse seek/write/stat above 4 GiB, persisted int64 checkpoint offsets across checked close/reopen and OpenOwned metadata validation; small verified prefix ResumeOwned with >4-GiB expected total reserves only remainder. Use small real bytes for failed-replacement old-content/work/success-history preservation and publication/replay; reject owner/digest mismatch. Label sparse/metadata versus actual-byte evidence explicitly. Needs Linux guarded-I/O support and at least 6 GiB reported free capacity; absent prerequisites are not a pass. No production changes or new fixture service.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestLargeFileGuardedStorage$' -count=1 -v`

- [ ] T11: Add one opt-in real large-stream regression using existing seams
  Scope: `cmd/ncsync/large_stream_linux_test.go`
  Acceptance: Depends T10; D6. Add one small in-process GET/range server and generated chunk reader beside the test, using production DAV/transfer/staging/publisher/auditor and storageFixture, not a reusable fixture subsystem. TestLargeFileStreamHarness exercises that exact procedure at small size for the worker check. TestLargeFileRealStream requires test-only -large-file-stream and actually streams 2^32+1 bytes with one worker/request, interrupts after a real durable prefix, checked closes/reopens, asserts resumed Range, publishes/replays, independently verifies source/published SHA-256 and completes local/remote audits. Record actual byte counts, checksums, restart/range and bounded memory observations with test/race overhead caveats. Default skip is not large-file evidence. Test comments document exact opt-in command, Linux/8-GiB-free scratch/time prerequisites and no target-device/Nextcloud certification claim; supervisor runs the actual large final check within 900 seconds.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestLargeFileStreamHarness$' -count=1 -v`

## 5. Documentation

- [ ] T12: Reconcile documentation
  Scope: `docs/**`
  Acceptance: Compare the proposal and implemented changes with `docs/`; update affected guides or record why no update is needed; build the site.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

T12 depends on T01–T11. Expected prose edits are docs/index.md,
docs/usage/behavior.md and docs/usage/troubleshooting.md: remove the implemented
ceiling, explain actual filesystem/process/capacity constraints, incomplete
retry and safe operator action without new commands. Inspect status/reference
advice for consistency, leave README minimal, and link to the test procedure
rather than adding contributor workflow to public guides. Record what actually
ran; no broad hardware or unlimited-size support claim.

## Final validation

Run every task's focused command on the final tree through the existing helper,
then the common/release commands below; intact identical-tree/environment
evidence can be reused. Worker checks have 90-second process-group limits;
supervisor checks have 900 seconds. Run cheap vet/lint early for scoped repair
as well as satisfying final-tree evidence. No implementation checks were run
as part of writing this plan.

- `go vet ./...`
- `make lint`
- `make workflow-test`
- `go test -race ./cmd/ncsync -run '^(TestStorageSessionFailureVisibility|TestSchedulerReturnsStorageRecovery|TestReconciliationSuccessSessionReload)$' -count=1 -v`
- `go test -race ./...`
- `go test -race ./cmd/ncsync -run '^TestLargeFileGuardedStorage$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestLargeFileStreamHarness$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestLargeFileRealStream$' -count=1 -v -timeout=14m -args -large-file-stream`
- `scripts/integration.sh`
- `scripts/check-docs.sh`

Classification: vet/pinned lint are host static checks; make workflow-test is
workflow-control/host (not CI application coverage). The full race suite and
the three explicitly listed Go checks run on Linux as below. Compose is
compose-functional/compose, not the storage tests. The site gate is
documentation-build/host-toolchain. Focused package unit commands remain
host-unit/host, even when the final Linux suite also executes them.

## Linux validation

- `go test -race ./...`
- `go test -race ./cmd/ncsync -run '^TestLargeFileGuardedStorage$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestLargeFileStreamHarness$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestLargeFileRealStream$' -count=1 -v -timeout=14m -args -large-file-stream`

Native Linux is sufficient. On macOS use the existing helper's local
golang:1.27.4 Linux ARM64 container, recording resolved image identity and
adequate scratch space. Linux support, sparse offset evidence and actual large
bytes are separate claims. The opt-in large command is required evidence before
claiming/completing actual >4-GiB support; unavailable storage/time or skipped
tests must be reported as unverified, never inferred from the full suite.

## Environment prerequisites

Pinned Go 1.27.4; make lint acquires/runs pinned golangci-lint v2.15.0.
Host unit fixtures use only temporary files and in-process fakes/servers.
Linux prerequisites and memory/evidence limits are D6; no privileged mounts or
external services are needed. Compose requires local Docker, Compose v2,
openssl, isolated volumes and dependency/image acquisition, not production data.

Documentation requires local Docker, host Python 3, the pre-acquired digest
jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4,
writable TMPDIR scratch for two sites/fixtures and 256-MiB container tmpfs.
Acquisition may need network; the exact validation is offline, read-only-input
and disposable-output, with no host Ruby/Bundler/Node/npm. Missing image/Docker
or scratch is a blocker, not a pass. No visual change is planned.

## Workflow follow-up

- Stop after planning for review and explicit user approval before apply.
- The supervisor records environment identity and exact helper-owned check
  evidence; workers never edit workflow controls.
- At eventual archive merge only replacement deltas and reconcile resources
  CAP assessment wording; retain both abandoned changes/records unchanged.
