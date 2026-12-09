# Tasks

## 1. Capacity and streaming

All tasks are new work; no acceptance/journal is inherited from either canceled
change. D1–D6 refer to design.md. Every task includes its own focused tests and
relevant code comments; T21 is final reconciliation, not deferred unit testing.
Budget each worker for 4 startup, 14 implementation, 5 verification and 1 report
steps. No worker edits workflow controls or expands scope without review.
New test names below are required deliverables; filters must execute their
assertions, not merely exit zero. Routine tests use bounded bytes, not GiBs.

Replanning after the former T02 exhausted three turns: its useful unaccepted
source and all attempt/check evidence remain intact. T02 is retired, not
reset or accepted; new T03 isolates the reader defect and T04 verifies the
remaining original lifecycle/failure contract against the preserved work.
The original journal's queued T03–T06 map to current T05–T08, T07–T10
map to current T10–T13, T11 splits into T14–T16, and T12 maps to T17.
Current T09 is new provenance work. T01's accepted contract is unchanged.
The review rejected the subsequent plan because ineligible periodic checkpoints
could be resumed after a crash. T05 isolates source-identity derivation,
T06 binds transfer eligibility, T07 handles framing, former T06–T16 become
T08–T18, T19–T20 add real crash/reopen evidence and former T17 becomes T21.
After current plan review/approval, reconcile current T03–T21 with the helper,
retiring T02 and recording both mappings and inspected source; retain all five
prior launches and original evidence. Do not resume implementation before that
reconciliation. A prior passing staging race check did not satisfy reader
acceptance; previous vet/lint and focused checks are not final-tree evidence.
The latest rejection replaces validator markers with domain-separated opaque
source digests (D2a), leaves publisher validator equality unchanged, and requires
exact-EOF audit checks (D3). T05/T06/T07/T08/T11/T19/T20 contracts and their
dependent integration/documentation evidence need current review/reconciliation;
T01 and preserved staging contracts remain unchanged. No new implementation
turns, checks, checkbox changes or execution-journal reconciliation occur during
this planning phase.

### Current resume packet (supersedes historical launch instructions above)

The latest stop was the old 40-turn workflow ceiling, **not** failure of the
latest Linux crash suite. See design.md, "Resume diagnosis after the 40-turn
stop", and retained check 0092. Preserve all 40 attempts, 92 validation records,
retired T02 and the 17 accepted tasks; no checkbox or journal changes in planning.
The user-requested shared policy is now 5 turns/task and 60/change, counting
all existing turns (20 additional launches maximum), with unchanged no-progress,
exhaustion, worker-step and check-timeout safeguards.

Task contracts below remain unchanged. After review, reconcile affected
T19/T20/T21 and supervisor-owned tooling changes, explicitly setting execution
order T01,T03–T18,T20,T19,T21. Do not reimplement already inspected crash cases.
The one small T20 correction is checked artifact.Close on failed compatibility
Write and SyncCheckpoint (currently checkpoint_crash_linux_test.go:266/272),
retaining the original errors as well. Keep scope to that file and the existing
combined exact Linux validation. Re-review T20, then run T19's exact focused
check and re-review retained work without spending another worker turn.
T21 follows and remains final. Use the supervisor for long final checks.

Do not lift integrity/recovery requirements to address a workflow budget stop.
The >4-GiB stream is unrun, not failed; first verify Docker VM/Linux fixture
scratch (at least 8 GiB plus build/cache overhead) and run the approved opt-in
command once. Host free space alone is not VM capacity evidence. Real 41.69-GB
and MaxInt64 streams, target-device certification and a matrix of GiB-scale
crash cases are not required. Preserve a measured timeout/resource failure
for review if one occurs rather than silently reducing byte coverage.

- [x] T01: Remove redundant staging-byte permits
  Scope: `internal/resource/admission.go`, `internal/resource/admission_test.go`, `internal/staging/staging.go`, `internal/staging/capacity_test.go`
  Acceptance: D1; no dependencies. Delete the internal StagingByte pool, StagingBytes plan field, transferObjectCap and releasePermits closures together with their callers/tests; retain all other pools and serialized capacity reservations. TestCapacityReservationsLargeStreams proves one-worker 41,690,460,664-byte capacity eligibility, constant-size grow bookkeeping over many writes, aggregate exhaustion/release, checked int64 totals, failed growth and grow/Close race safety with exact-once release. Existing headroom/admission tests remain valid. No lifecycle cap removal, periodic checkpoint policy or new reservation subsystem in this task.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/resource ./internal/staging`

- [x] T03: Repair checkpointed artifact reader at int64 EOF
  Scope: `internal/staging/staging.go`, `internal/staging/large_file_test.go`
  Acceptance: Depends T01; D1/D6. Repair Artifact.Read only: bound nonempty reads to checkpointed remaining bytes before addition, return exact io.EOF at the end without a filesystem call, and preserve closed/uncheckpointed checks and underlying non-EOF errors including joined EOF/EIO. Reject negative or beyond-checkpoint read offsets; convert an exact early backing EOF or a short ReadAt with nil error to io.ErrUnexpectedEOF, so io.Copy cannot report truncated content as success. Replace the incorrect overflow-read assertion in TestStagingLargeFileLifecycle. Add TestStagingMaxInt64ReaderEOF using bounded virtual storage: OpenOwned at MaxInt64, set readOffset to MaxInt64-1, request a buffer larger than one byte, assert the last byte and offset, then exact EOF on repeated reads without ReadAt; zero-length reads return (0, nil) after normal handle/offset checks without I/O, no overflow occurs, early EOF/short-nil return unexpected EOF, joined EIO retains identity, and real small-file io.Copy and EOF remain correct. Do not claim full-large-byte or hash evidence; no Write, reservation, resume, cleanup or transfer changes.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/staging`

- [x] T04: Reconcile preserved staging lifecycle and failure work
  Scope: `internal/staging/staging.go`, `internal/staging/large_file_test.go`
  Acceptance: Depends T03; D1/D5. Inspect and retain the former T02 partial work, completing only gaps in the original contract: Create/Write/OpenOwned/ResumeOwned have no payload caps but retain nonnegative int64 extents, owner/digest/regular-file/tail checks and fixed buffers. TestStagingLargeFileLifecycle covers 2^32-1/2^32/2^32+1/41,690,460,664/MaxInt64 edges with bounded fake data, checked write/read arithmetic and real small prefix verification. Successful SyncCheckpoint releases exactly newly materialized claims only after file sync and DB commit; failed barriers retain claims. TestStagingFilesystemFailures covers EFBIG/ENOSPC/EDQUOT/permission/EIO, partial writes, truncate/seek/sync/close failures and cancellation; errors.Is retains causes and operation/path/extent context, failed barriers never advance durable checkpoints, nil/empty/final resume reservations are safe and only the remaining bytes are newly reserved. Retain TestStagingRealFileIOReaderContract and TestStagingRealPrefixResumeLargeExtent. Cleanup belongs to T09; do not redesign reservation or reader interfaces.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/staging`

- [x] T05: Derive response-bound opaque checkpoint source identities
  Scope: `internal/transfer/transfer.go`, `internal/transfer/checkpoint_eligibility_test.go`
  Acceptance: Depends T04; D2a derivation only. Keep the existing sourceIdentity function/base digest unchanged and add checkpointSourceIdentity(base string, eligible bool) string with the exact two domain-separated SHA-256 preimages in D2a. TestCheckpointSourceIdentity fixes independent expected hash vectors, asserts legacy/eligible/ineligible separation and unchanged 64-character lowercase hex representation, all five original source components still affect both derived identities, and validators (empty, weak, maximum-length and rejected-marker-shaped) cannot select/override either domain. Document that only a locally computed base is input. No behavior switch, new persisted encoding/field/parser, validator rewrite, staging or publisher change in this task; T06 owns response classification and restart.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/transfer -run '^TestCheckpointSourceIdentity$' -count=1 -v`

- [x] T06: Bind checkpoint eligibility to the original response
  Scope: `internal/transfer/transfer.go`, `internal/transfer/resume_test.go`, `internal/transfer/checkpoint_eligibility_test.go`
  Acceptance: Depends T05; D2a. Implement fresh response validation before Create, checked response close on admission errors, ignored-range fresh revalidation, no writes before eligibility classification, and original known-size strong observation plus proven response ETag as the only eligibility. Create with the appropriate derived source identity and unchanged original Validator; never make response-length-only, weak or missing-ETag responses resumable. Require exact eligible derived identity, original validator and strictly interior offset on restart; discard legacy/base, ineligible, zero and complete checkpoints through existing ownership-safe path before fresh GET. TestTransferCheckpointEligibility covers fake durable create/reopen, unknown and known/missing-ETag followed by known/strong observations, verified prefix Range, ignored ranges, failed create/response close and legacy/zero/complete cases. Include the adversarial legacy marker-shaped validator/later larger known-size strong version from D2a with distinct old/new prefixes and no checksum: assert discard before GET, zero Range offset and no mixed bytes. Keep production/fake contracts compatible; original validators must reach the publisher unchanged, with no publisher exception. Do not add periodic barriers or change ceilings here.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/transfer`

- [x] T07: Remove transfer gates with overflow-safe framing and periodic checkpoints
  Scope: `internal/transfer/transfer.go`, `internal/transfer/resume_test.go`, `internal/transfer/large_file_test.go`
  Acceptance: Depends T06; D2/D2a. Delete listed/header/unknown/final caps; use bounded read requests, checked position increments and difference-based checkpoint intervals, never MaxInt64+1. TestTransferLargeFileBounds directly tests production arithmetic at all D6 boundaries and proves large known/header metadata reaches staging/body processing without pretending bytes were hashed. TestTransferStreamIntegrity uses small real known/header/unknown bodies for exact/short/overlong EOF, checksum/ETag/range rejection, ignored range restart, cancellation and write/sync/response-close failure with zero premature publication. TestTransferPeriodicCheckpoints exercises multiple 8-MiB intervals with a small generated stream for unknown/weak and strong streams, asserts invocation/order of the existing claim-releasing barrier contract tested in T04 and immutable T06 source identity plus original validator at periodic and final barriers; interrupted ineligible streams remain nonresumable. Existing real-prefix resume assertions remain.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/transfer`

- [x] T08: Remove audit ceilings and check hash counters
  Scope: `internal/audit/audit.go`, `internal/audit/audit_test.go`
  Acceptance: Depends T07; D3. TestAuditLargeFileEligibility proves local/remote large metadata reaches actual stat/read seams rather than a cap miss, clearly labeling early-failure selection evidence. TestAuditStreamIntegrity covers real small hashes, mismatch repair, local before/after stat changes, remote short/overlong framing, read/close failure and cancellation without false complete coverage. Replace hashReader errors.Is(EOF) with exact-EOF handling. TestAuditJoinedEOFError covers raw and fmt-wrapped errors.Join(io.EOF, syscall.EIO), both (0, err) and all expected matching bytes with err; direct hashing returns no successful digest and preserves errors.Is(EIO). Run through local and remote RunBatch, with exact EOF as positive control: failed reads increment missed coverage, do not spuriously queue repair, and cycle end cannot refresh LastComplete. Extend the repository fake to track actual missed counts/cycle semantics rather than unconditional completion. TestAuditCountBounds directly exercises production count arithmetic at D6 boundaries and never returns an overflowing count; fixed buffers and shared admission/rates remain. No audit scheduling redesign, DAV wrapper dependency or fake full-large hash.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/audit`

## 2. Bounded cleanup

- [x] T09: Reclaim oversized orphan and abandoned-checkpoint artifacts
  Scope: `internal/staging/staging.go`, `internal/staging/reclaim_test.go`, `internal/maintenance/reclaimer.go`, `internal/maintenance/reclaimer_test.go`
  Acceptance: Depends T04; D4. TestReclaimLargeStagingArtifacts covers both cleanup paths at above-target and MaxInt64 fake stat sizes: one eligible object in an empty batch then stop, no overflow, no oversized second object, inode cap, zero/missing objects, cancellation and later sweep/wrap progress. Preserve live owner, referenced/unknown/nonregular/young artifact guards, exact abandoned-owner deletion and directory-sync ordering; failed sync does not publish maintenance progress. Remove cleanup lifecycle cap checks and rename the existing maintenance byte constant as a target, with no format/age/page change. Existing maintenance cursor reconstruction tests remain.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/staging ./internal/maintenance`

- [x] T10: Reclaim oversized completed retirement objects
  Scope: `internal/publisher/publisher.go`, `internal/publisher/reclaim_test.go`
  Acceptance: Depends T09; D4. TestReclaimLargeRetirementArtifacts uses existing intent/storage seams and bounded actual bytes to prove above-target/MaxInt64 cost admission in an empty batch, stop after one, checked counters, inode limit, missing/zero-cost objects and later cursor-wrap progress. Retain actual identity/digest verification with small payloads; never pretend synthetic metadata is full large hashing. Unknown/unproven objects, young and unfinished intents survive; cancellation and sync/unlink errors preserve retry/replay ordering and do not prematurely forget intent ownership. No publication/replay architecture changes.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/publisher`

## 3. Actionable existing diagnostics

- [x] T11: Preserve remote error provenance at DAV boundaries
  Scope: `internal/dav/client.go`, `internal/dav/requirements_test.go`, `internal/transfer/transfer.go`, `internal/transfer/large_file_test.go`, `internal/audit/audit_test.go`
  Acceptance: Depends T07/T08; D5. Add dav.RemoteError and idempotent dav.WrapRemoteError with safe method/path/operation rendering and Unwrap; preserve nil, exact EOF and errors.Is/As causes including joined EOF/EIO. Wrap production DAV response-body Read/Close errors, and OpenDownload/body Read/Close errors at the transfer interface including fake clients; do not mark separate local checkpoint, artifact close, discard or callback errors as remote. TestDAVRemoteErrorProvenance uses a local HTTP/transport seam to exercise request, read and close failures, EIO/EACCES, nil/EOF and secret-safe rendering. TestTransferRemoteErrorProvenance asserts wrapped remote errors and independently joined local close/checkpoint errors retain separate branches and original identities. Extend TestAuditJoinedEOFError with a dav.WrapRemoteError-wrapped EOF/EIO join (with and without outer fmt wrapping), zero-byte and matching-final-byte cases, through hashReader and remote RunBatch/cycle completion; retain EIO identity, missed coverage and unchanged LastComplete. Reuse T08 seams; no audit production changes, scheduler, diagnostic advice or storage retry changes in this task.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/dav ./internal/transfer ./internal/audit -run '^(TestDAVRemoteErrorProvenance|TestTransferRemoteErrorProvenance|TestAuditJoinedEOFError)$' -count=1 -v`

- [x] T12: Classify local failures and reuse bounded redaction
  Scope: `internal/diagnostics/logging.go`, `internal/diagnostics/diagnostics_test.go`, `cmd/ncsync/runtime.go`, `cmd/ncsync/runtime_failure.go`, `cmd/ncsync/runtime_failure_test.go`
  Acceptance: Depends T04/T11; D5. Provide diagnostics.SafeDetail(string) string, cmd-local branch-aware local-cause matching and runtimeFailureDetail(error), not a capability/policy package. Replace the body of isStorageSessionFailure in `cmd/ncsync/runtime.go` with this matcher, preserving the existing local errno/volume and explicit recovery marker behavior; use the matcher for local diagnostic advice, not errors.Is over parent joins. TestRuntimeFailureDetail covers wrapped local EFBIG, capacity, ENOSPC, EDQUOT, permission and EIO; remote RequestError and RemoteError wrapping EIO/EACCES/EFBIG and plain StatusError, including outer wrappers and nested joins, never imply local advice or storage-session failure; remote plus distinct local errors select local advice and recovery correctly independent of branch order. Original errors.Is/As still sees all causes; unknowns remain generic. EFBIG does not claim a specific limit. TestSafeDetail verifies 512-byte UTF-8/single-line bound, input refusal, credential/URL-query redaction and hostile controls. Bound combined advice/detail to 768 bytes. No new logger attributes, queue or service interface.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/diagnostics ./cmd/ncsync`

- [x] T13: Wire failure details through scheduler logs, CLI and existing status
  Scope: `cmd/ncsync/loop.go`, `cmd/ncsync/runtime.go`, `cmd/ncsync/runtime_failure_test.go`, `cmd/ncsync/loop_test.go`, `cmd/ncsync/reconciliation_once_test.go`
  Acceptance: Depends T07/T12; D5 ordinary-work/CLI owner only. TestRuntimeFailureVisibility injects contextual EFBIG/capacity-admission failures through runScheduler with diagnostics.NewLogger and the production isServeStorageFailure predicate (these must remain ordinary retries), and filesystem failures through runOneShot/renderRuntimeFailure plus the actual CLI report writer; decoded log and written CLI output retain advice, safe path/extent, allowed storage class and retry_after where applicable. Exercise a wrapped DAV request/body EIO/EACCES through the production predicate: ordinary retry, no storage recovery marker, local advice or storage status; joined independent local EIO still enters recovery. Keep StateWaiting cause and map local work failures to existing storage_io/blocked advice without new status values or fields; remove duplicate generic runtime state warnings and use actual failure/recovered events. Assert first unsuppressed failure output, bounded repeated failures, redaction and no raw paths in encoded status. ENOSPC/quota/permission/EIO serve visibility is separately required by T14. Existing retry/session recovery, work retention, exit-3 incomplete semantics, cancellation and no-success-refresh assertions remain; do not redesign scheduler or promise lossless per-file logs.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync ./internal/diagnostics`

- [x] T14: Expose actionable production storage-session recovery logs
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/runtime_recovery_test.go`
  Acceptance: Depends T12/T13; D5 session-recovery owner only. Replace runContinuousSessions generic open/failed-session warnings with runtimeFailureDetail, component=runtime, event=failure, class=storage and retry_after using the same single policy.Next result as the actual wait. Emit event=recovered only after successful replacement open/validation/replay, not failed probes; do not duplicate scheduler failure warnings or change signatures/retry classification beyond T12 provenance correction. TestStorageSessionFailureVisibility uses diagnostics.NewLogger installed/restored as slog.Default serially and the existing continuousSession seam; its serve callback calls runScheduler with StorageFailure=isServeStorageFailure, not a substituted predicate or disabled hook. For each wrapped ENOSPC/EDQUOT/EACCES/EPERM/EIO assert scheduler return preserves the recovery marker and errno, runContinuousSessions emits an actionable first JSON failure with safe operation/path/extent and supported fields, repeated failed opens remain bounded/redacted without false recovered events, successful reopen emits recovered, and a later failed session produces fresh detailed output after suppression clears. Include a fresh-logger initial-open-failure case so open diagnostics cannot hide behind suppression. Flush/close the handler before decoding; assert message bounds and secret/URL-query/control redaction. Assert old serve workers joined and checked close succeeded before reopen, failed close exits retaining both causes with no reopen, cancellation stops retries, and status remains finite/path-free with existing unavailable/storage and uncertainty-latch behavior. No real Linux storage or new injection API; reuse existing recovery-test patterns. Existing success reload/reconciliation assertions remain green.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^(TestStorageSessionFailureVisibility|TestSchedulerReturnsStorageRecovery|TestReconciliationSuccessSessionReload)$' -count=1 -v`

## 4. Real storage and explicit large-stream evidence

- [x] T15: Verify sparse large extents and existing guarded recovery
  Scope: `cmd/ncsync/large_file_linux_test.go`
  Acceptance: Depends T08/T10/T14; D6. TestLargeFileGuardedStorage reuses storageFixture and real guard/repository/staging/publisher: sparse seek/write/stat above 4 GiB, persisted int64 checkpoint offsets across checked close/reopen and OpenOwned metadata validation; small verified prefix ResumeOwned with >4-GiB expected total reserves only remainder. Use small real bytes for failed-replacement old-content/work/success-history preservation and publication/replay; reject owner/digest mismatch. Label sparse/metadata versus actual-byte evidence explicitly. Needs Linux guarded-I/O support and at least 6 GiB reported free capacity; absent prerequisites are not a pass. No production changes or new fixture service.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestLargeFileGuardedStorage$' -count=1 -v`

- [x] T16: Build deterministic generated DAV range fixture
  Scope: `cmd/ncsync/large_stream_fixture_linux_test.go`
  Acceptance: Depends T15; D6. Implement `newLargeStreamSource(t *testing.T, size int64) *largeStreamSource` with URL field, `Reader(offset int64) io.Reader`, `InterruptOnce(after int64)` and `Requests() []int64` as specified in D6. No materialized large buffer, PROPFIND or reusable service framework. Serve deterministic bytes with strong ETag, exact Content-Length and valid 200/206 Content-Range for nonzero Range; permit a deterministic one-time interrupted response after a configurable small prefix. TestLargeStreamSource exercises full/range responses through the production DAV client, exact small bytes, headers, request offsets and interruption; reject unsupported ranges safely. Provide independent fresh source readers for later hashing; cleanup closes the server. No guarded storage or transfer integration yet.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestLargeStreamSource$' -count=1 -v`

- [x] T17: Integrate guarded interrupted transfer and publication
  Scope: `cmd/ncsync/large_stream_transfer_linux_test.go`
  Acceptance: Depends T16; D6. Implement `runLargeStreamTransfer(t *testing.T, size int64) *largeStreamResult` using newLargeStreamSource and storageFixture, production DAV/transfer/staging/publisher, one worker/request and a directly seeded real observation. Interrupt after a real durable prefix, assert retained checkpoint, checked close and reopen guard/repository, verified resume with recorded Range and successful publication. Return source, state.Entry, *volume.Guard, *state.Repository, DAV client, shared admission and published path as in D6; register checked cleanup exactly once and expose no production API. TestLargeStreamTransfer exercises this at small size and asserts actual bytes, checkpoint/restart, range, published content and no partial publication before resume. No audit, independent full-size hash or large flag in this task.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestLargeStreamTransfer$' -count=1 -v`

- [x] T18: Verify real large-stream hashes, replay and audits
  Scope: `cmd/ncsync/large_stream_linux_test.go`
  Acceptance: Depends T17; D6. Implement `verifyLargeStream(t, size)` using runLargeStreamTransfer, with checked replay, independent fresh source and published-file SHA-256 reads over all bytes, exact byte counts, and production local/remote audits to completion. TestLargeFileStreamHarness runs this exact procedure at small size; TestLargeFileRealStream requires the test-only -large-file-stream flag and uses 2^32+1 actual generated bytes. Record byte counts, checksums, restart/range, one-worker/request configuration and bounded memory observations with in-process/test/race overhead caveats. Default skip is not large evidence. Document exact opt-in command and Linux/8-GiB-free scratch/900-second prerequisites in test comments; do not claim target-device or Nextcloud certification. No test-server or production changes.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestLargeFileStreamHarness$' -count=1 -v`

Crash verification uses subprocess termination after a confirmed durable barrier,
not cancellation, returned I/O errors, graceful transfer shutdown or fake reopen.

- [x] T19: Build checkpoint crash and reopen fixture
  Scope: `cmd/ncsync/checkpoint_crash_linux_test.go`
  Acceptance: Depends T06/T07/T15; D2a. Implement `runCheckpointCrashCase(t *testing.T, c checkpointCrashCase)` and test-only wrappers as specified in D2a, using a bounded generated HTTP source and real guard, repository, staging, transfer and publisher. TestCheckpointCrashFixture kills and waits for the child without deferred cleanup immediately after an actual periodic commit; reopen and retry with a known/strong same-ETag observation. Unknown-size original with response length must discard the owned checkpoint and GET from zero; matching-known/strong original must verify its real prefix and issue the exact Range. Assert checkpoint derived identity/original validator/offset, old bytes and durable work before success, new published bytes, and checked parent cleanup. No fake crash, physical-power-loss claim or external service.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestCheckpointCrashFixture$' -count=1 -v`

- [x] T20: Verify ineligible crash and reopen boundaries
  Scope: `cmd/ncsync/checkpoint_crash_linux_test.go`
  Acceptance: Depends T19; D2a. Extend the same helper and TestCheckpointCrashReopen to cover periodic commits for unknown-size without response length and known/strong with missing response ETag; later known/strong same-ETag observations must discard the owned checkpoint and GET from zero. Kill after final sync before publisher invocation for ineligible streams and assert safe restart, unchanged old content and durable work until successful publication. Include uncheckpointed tail and initial/complete offset restart. Add the D2a adversarial legacy-final-checkpoint case using the exact legacy source digest and marker-shaped old validator for a different later strong ETag, old offset interior to the new size, distinct actual prefixes and no checksum. Seed this legacy state through real staging/repository commits and checked close/reopen (label it compatibility, not a new-writer crash); assert discard before zero-offset GET, no Range/mixed publication, actual new bytes and old published content/work preserved until success. Retain checked cleanup; failed commit injection is covered in T04. Do not use cancellation or graceful interruption as subprocess-crash evidence.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^(TestCheckpointCrashFixture|TestCheckpointCrashReopen)$' -count=1 -v`

## 5. Documentation

- [x] T21: Reconcile documentation
  Scope: `docs/**`
  Acceptance: Compare the proposal and implemented changes with `docs/`; update affected guides or record why no update is needed; build the site.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

T21 depends on T01 and T03–T20. Expected prose edits are docs/index.md,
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
as well as satisfying final-tree evidence. No implementation checks are run
as part of this replanning.

- `go vet ./...`
- `make lint`
- `make workflow-test`
- `go test -race ./internal/dav ./internal/transfer ./internal/audit -run '^(TestDAVRemoteErrorProvenance|TestTransferRemoteErrorProvenance|TestAuditJoinedEOFError)$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^(TestStorageSessionFailureVisibility|TestSchedulerReturnsStorageRecovery|TestReconciliationSuccessSessionReload)$' -count=1 -v`
- `go test -race ./...`
- `go test -race ./cmd/ncsync -run '^TestLargeFileGuardedStorage$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestLargeStreamSource$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestLargeStreamTransfer$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestLargeFileStreamHarness$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestCheckpointCrashFixture$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^(TestCheckpointCrashFixture|TestCheckpointCrashReopen)$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestLargeFileRealStream$' -count=1 -v -timeout=14m -args -large-file-stream`
- `scripts/integration.sh`
- `scripts/check-docs.sh`

Classification: vet/pinned lint are host static checks; make workflow-test is
workflow-control/host (not CI application coverage). The full race suite and
the explicitly listed Linux Go checks run on Linux as below. Compose is
compose-functional/compose, not the storage tests. The site gate is
documentation-build/host-toolchain. Focused package unit commands remain
host-unit/host, even when the final Linux suite also executes them.

## Linux validation

- `go test -race ./...`
- `go test -race ./cmd/ncsync -run '^TestLargeFileGuardedStorage$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestLargeStreamSource$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestLargeStreamTransfer$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestLargeFileStreamHarness$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^TestCheckpointCrashFixture$' -count=1 -v`
- `go test -race ./cmd/ncsync -run '^(TestCheckpointCrashFixture|TestCheckpointCrashReopen)$' -count=1 -v`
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
