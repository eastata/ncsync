# Design

## Context

See proposal.md for motivation. This is a new change, based only on the
replacement brief in `openspec/replanning/large-file-support/requirements.md`.
The failed-approach record and old handoff were inspected as history, not
instructions or dependencies. No old journal, task acceptance or test pass is
reused. Existing unrelated work remains intact.

### Approval dependencies

- `openspec/specs/engineering/spec.md`
- `openspec/specs/mirror/spec.md`
- `openspec/specs/resources/spec.md`
- `openspec/specs/storage/spec.md`
- `openspec/specs/operations/spec.md`
- `openspec/specs/integrations/spec.md`
- `openspec/specs/architecture/spec.md`
- `openspec/specs/documentation/spec.md`

### Inspected implementation and tests

| Owner | Current finding and useful existing seam |
| --- | --- |
| Transfer | `transfer.go` caps listed/header/unknown sizes; `remaining+1` and `position+checkpointBytes` would overflow if the cap were simply replaced. `resume_test.go` has small real-prefix artifacts, client, repository and publisher fakes. |
| Staging/resource | `staging.go` caps Create/Write/OpenOwned/ResumeOwned and cleanup. `reserve`/`grow` acquire lifetime weighted byte permits and append closures per growth. Separately, mutex-protected capacity accounting releases bytes only after SyncCheckpoint commits. `capacity_test.go` and `reclaim_test.go` provide capacity/storage/checkpoint seams. |
| Audits | `audit.go` skips large metadata/local stat sizes and caps hashReader; its error count can overflow when reporting size+n. `audit_test.go` has cursor/repair and response seams. |
| Cleanup | Both staging cleanup functions and publisher ReclaimPublished skip objects over remaining byte budget forever; maintenance passes a 4-GiB batch target. Existing reclaim tests have real tiny files and substitutable stat/storage boundaries. |
| Diagnostics | Reconciler wraps the source-relative work path and preserves only the first failure. Scheduler emits no cause, uses unsupported classes/retry_in, and clears the waiting cause. Production `engine.serve` sets `StorageFailure=isServeStorageFailure`: ENOSPC/EDQUOT/EACCES/EPERM/EIO return before scheduler failure logging. `runContinuousSessions` owns their retry but emits generic open/session warnings with unsupported storage_io logger class and no recovery event. Runtime also repeats generic scheduler logs and renders generic one-shot failures. Logger only admits fixed fields, bounds/redacts messages and suppresses repeated component/level failures. |
| Existing int64 pipeline | DAV parses signed-int64 length/range/offset with valid range ordering. State Entry/Checkpoint and publisher identities persist int64 sizes; checkpoint validation has no 4-GiB cap. Guarded file I/O uses int64 offsets; Capacity saturates filesystem totals to int64. Publisher verifies stat/digest with fixed-buffer streaming; no payload cap was found there. |
| Recovery tests | `storage_linux_test.go` supplies storageFixture, real guard/repository reopen, staging/publisher replay, work retention and old-byte assertions. These are Linux storage regressions, not Compose tests. |

The incident counts and example size are reports, not reproduced results.
Current public docs still state a real 4-GiB product limit; edit them only with
the implementation. The resources CAP envelope is an unmeasured historical
fixture target, not authority for a replacement payload ceiling.

The public CLI boundary was also inspected: cli.go passes runtime errors to
renderRuntimeFailure and writes nonzero commandResult.Message to stderr through
report without another sanitizer or formatter. main.go's selected logger is the
bounded diagnostics logger, not the default unfiltered slog handler.

## Goals / Non-Goals

Use existing owners, persistence, retry and data flow. A valid size is eligible,
not guaranteed feasible on any particular host.

No schema/format change, capability reader/probe/framework, restricted mode,
ignored ledger, allocation generation, process-limit management, requeue
command, new CLI/config/status fields, durable diagnostic outbox, general
logging repair, new scheduler, permanent skipping, small-file latency promise,
privileged filesystem fixture or new DAV seed/proxy service. No new dependency.

## Decisions

### D1. Delete redundant staging-byte admission; keep capacity reservations

Remove resource transferObjectCap, Plan.StagingBytes, StagingByte and its pool
branches, plus staging byte-permit acquisition and releasePermits. All uses are
internal to admission, staging and their tests; no persisted/config/status
contract depends on them. Keep inode permits, memory/work/request/socket/
descriptor/rate controls and the serialized capacity snapshot/claim decision.

Retain known-size whole-remaining claims and unknown-size growth by checked
delta. Remove lifecycle payload gates but keep nonnegative sizes, bounded
metadata, regular-file/owner/source/validator/digest/tail proof. Validate
offset+len before Write, read offsets and reservation additions before mutation.
Remaining sums cannot exceed the manager's checked aggregate; make that
invariant explicit under the existing locks. Close/rejected growth release
exactly once, including grow/Close races. Do not count the durable resumed
prefix as new capacity; allow complete and zero-byte resumes with nil claims.

Whole-object byte permits currently impose workers×4-GiB admission and can
self-block an unknown stream even after its capacity claims were consumed.
Deleting them and their growing closures is cheaper than a rolling-window
pool, new config or replacing the cap with MaxInt64.

### D2. Stream with checked arithmetic and existing checkpoint barriers

Remove transfer maxObjectBytes and all corresponding early/header/final gates.
Use small package-local arithmetic functions only where they enable direct
boundary testing; no shared numeric framework.

- Validate 0 <= offset <= known size; reject negative metadata.
- Read at most buffer size. If remaining < buffer size, request remaining+1;
  otherwise request buffer size. This tests a one-byte overrun without ever
  forming MaxInt64+1 or converting an unbounded size to int.
- Unknown streams use checked remaining representability and a one-byte probe
  at MaxInt64; reject any extra byte before write/hash/count mutation.
- Track last checkpoint position and compare position-lastCheckpoint against
  the interval, not an unchecked future checkpoint sum.
- Periodically SyncCheckpoint after each 8-MiB interval for **all** streams,
  including unknown/weak-validator streams, as well as the existing final sync.
  With bounded 256-KiB writes this bounds outstanding materialized claims to
  an interval plus one chunk before the barrier. Update the last position
  only after successful file sync and repository checkpoint commit.

The concrete defect requiring more than deletion is that unknown/weak streams
currently retain consumed claims until EOF: free space shrinks while claims
grow, unnecessarily demanding roughly twice the streamed space. Reusing
SyncCheckpoint bounds this double counting without a new reservation protocol.
Cost: additional existing sync/DB barriers every 8 MiB for nonresumable streams;
no extra buffers, durable fields or release list. Sync failure stops normally.
These checkpoints do not make an unknown or weak-validator transfer resumable:
existing interruption/discard and subsequent eligibility checks remain.

Preserve ETag/range/Content-Length/EOF/checksum checks, cancellation, rehashing
of real prefixes, final response-close checks and sole journaled publication.
Known-size remaining claims plus not-yet-checkpointed bytes remain conservative;
capacity snapshots do not guarantee allocation against quota, delayed allocation
or external writes.

### D3. Audit all eligible sizes

Remove audit maximumAuditBytes and size-cap misses. Hash fixed chunks, checking
the int64 count before adding; never return an overflowing error count. Keep
local before/after stat stability, regular type, remote framing, close,
cancellation, repair and missed-coverage semantics and shared rates.
Small real streams prove digest/EOF behavior; large metadata with injected
first-read errors proves selection only, never full large-file hashing.

### D4. Byte targets are batch targets, not maximum deletable objects

For orphan/checkpoint/retirement cleanup, retain the existing page and inode
limits, age, active owner/intent/name checks and locking. An eligible object
whose size exceeds the byte target is admissible only when no cleanup object
has yet been processed and its inode cost fits; after successful removal stop
that cleanup batch. An object that only exceeds the *remaining* target in a
nonempty batch waits for a later sweep. Empty/missing-object cleanup must not
accidentally reset the "empty batch" condition.

Check budget comparisons before addition, so a first object up to MaxInt64
fits an empty counter, then break before any subsequent arithmetic. Preserve
file/directory sync and exact checkpoint/intent deletion ordering. A directory
page may already have advanced its cursor: safe bounded sweep wrap revisits
unprocessed entries; no new cursor format. On errors do not publish new
maintenance progress. Rename stagingMaxBytes to express a byte **target**,
without changing its value or adding config.

No shared cleanup framework is needed: local conditions and tests in the
existing owners are cheaper. Real retired-object deletion retains identity and
digest verification even if hashing a large object takes time.

### D5. Ordinary contextual errors and narrow diagnostic wiring

At staging operation boundaries retain %w/errors.Join causes and add operation,
safe quoted source-relative path, offset/attempted extent where available to
Write, truncate/seek, sync and close errors. Partial writes count only the
actual written bytes. Do not infer filesystem type or process limits.

Reuse the existing diagnostic sanitizer via one internal exported
`diagnostics.SafeDetail(string) string`: at most 512 UTF-8 bytes, existing
64-KiB input refusal/redaction, and single-line control-character normalization.
No arbitrary attributes are newly admitted to the logger. A small cmd-local
`runtimeFailureDetail(error) string` selects finite advice using errors.Is:
EFBIG (filesystem or process extent rejection), ErrCapacity/ENOSPC (capacity),
EDQUOT (quota), EACCES/EPERM (permission), EIO (I/O), otherwise generic advice.
Prepend the finite diagnosis/advice so long context cannot truncate it away;
append bounded sanitized wrapped context when useful. HTTP-only errors never
match local errno. No persistent classifier or origin/capability policy.

There are two production failure owners; scheduler-only wiring is insufficient:

- **Ordinary work retry:** EFBIG and capacity admission remain normal scheduler
  retries, not storage-session failures. Keep the cause when entering
  StateWaiting. The scheduler emits one failure record with allowed
  component=runtime, event=failure, class=storage for these local failures,
  retry_after and runtimeFailureDetail in the message; emit event=recovered
  only after an actual successful pass. Remove the duplicate runtime state
  warning for that same transition so a generic record cannot consume the
  first unsuppressed warning.
- **Storage-session recovery:** preserve `StorageFailure=isServeStorageFailure`
  in production. ENOSPC/EDQUOT/EACCES/EPERM/EIO exit runScheduler through
  storageRecoveryError before recordFailure/StateWaiting. `runContinuousSessions`
  owns the contextual failure record for both a recognized session-open failure
  and a failed serving session after successful checked close. Replace its
  generic warnings with the same bounded runtimeFailureDetail message,
  component=runtime, event=failure, class=storage (not the status-only
  storage_io value), and retry_after equal to the actual selected delay.
  Select policy.Next once per retry and reuse that delay for logging and wait;
  do not advance/change backoff merely to format a log. Do not add a competing
  generic or scheduler warning for this transition.

Only a successfully opened replacement (after existing validation/replay)
emits the session event=recovered with component=runtime, clearing the matching
logger suppression bucket. Failed reopen probes must not announce recovery.
Repeated failures retain existing bounded suppression; after recovery a later
failure must again be eligible as the first detailed warning. Preserve joined
workers and successful checked close before replacement; failed close still
exits with original and close causes retained for top-level rendering.

Use the same detail in runOneShot incomplete output and top-level
renderRuntimeFailure. Map local extent/capacity work errors to the existing
storage_io status reason and generic storage blocked advice. Session recovery
keeps its existing unavailable/storage status and uncertainty latch; do not
route it through scheduler waiting just for diagnostics. Status contains only
finite reasons, never paths or raw errors; no enum/field changes.

The required host regression traverses `runContinuousSessions` with a session
whose serve callback runs `runScheduler` using the production
`isServeStorageFailure` predicate and the same diagnostics.NewLogger as the
session runner (install/restore slog.Default serially). Table-drive wrapped
ENOSPC, EDQUOT, EACCES, EPERM and EIO with safe operation/path/extent and
secret-bearing context. Exercise repeated failed opens, successful replacement,
then a later session failure. Decode flushed JSON to assert actionable first
failure, supported fields, redaction/bounds, suppression and real recovered
events; prove the scheduler returned the marker and original errno rather than
performing ordinary retries. Reuse the existing continuousSession test seam,
without guarded storage, external services or a new runtime injection API.
Join/close ordering, failed-close exit/no reopen and cancellation stay asserted.
Scheduler-only tests with StorageFailure unset cannot satisfy this acceptance.

Reconciler still reports its first failure only. Bounded logger suppression/drop
behavior is explicitly accepted, not lossless delivery.

### D6. Focused evidence, not fake large byte streams

Routine boundaries: 2^32-1, 2^32, 2^32+1, 41,690,460,664,
MaxInt64-1, MaxInt64 and invalid negatives. Use production arithmetic and
bounded lifecycle fakes, never Reader counts exceeding len(p) or a forged
hash result to claim full transfer. Small streams prove actual digest/framing,
unknown/header sizes, interruption, resume/range restart, failures and no publish.

Linux sparse tests reuse storageFixture: guarded seek/write/stat above 4 GiB,
checkpoint offset persistence and OpenOwned metadata reopen; a small verified
prefix with a >4-GiB expected total exercises real ResumeOwned remainder
reservation. Never bypass real prefix hashing to claim large resume integrity.
Use small real payloads for publication/replay and success/work retention.
Sparse/metadata evidence is not full streaming or hashing.

One additional opt-in Linux test uses the same guard/repository/staging/
publisher and production DAV client against an in-process GET/range server.
No PROPFIND/Nextcloud simulator or service framework: feed the existing
transfer observation seam directly. Default real size is 2^32+1 bytes generated
chunkwise; independent source and published-file SHA-256 reads verify all bytes.
Interrupt after a small real durable prefix, close/reopen the repository/guard,
assert a verified Range restart, finish/publish/replay, then run local and remote
audit to completion. One worker/request, bounded generated buffers, and sampled
Go heap/RSS or process peak memory observations are recorded with their scope
(in-process server/test/race overhead is not production-only RSS).

Expose opt-in only as a Go test flag `-large-file-stream`, not service config.
The same test helper runs at small size in routine focused verification.
The explicit large command is a supervisor final check, not a 90-second worker
check. It must execute with the flag; default skips never count as large evidence.
41.69 GB is an optional manual larger exercise, not a routine fixture or
prerequisite. No target-device or full Nextcloud large-upload certification is
implied by an in-process HTTP test.

## Verification and worker boundaries

Tasks define exact commands and assertions. Each packet carries only its D
section, dependencies, paths, signatures, non-goals and current progress.
Budget each 24-step turn as about 4 startup/inspection, 14 implementation,
5 verification and 1 report; split before launch if inspection reveals a
broader change. Production and fake signatures change together.

Host unit tests need pinned Go 1.27.4 and no external services. Linux storage
checks need Linux/openat2/same-root lock support and disposable local storage;
native Linux is sufficient, Docker is not a test dependency. Sparse reservation
tests require at least 6 GiB reported available capacity. Actual large-stream
checks need more than the 4-GiB+1 payload plus the configured recovery reserve
and metadata/slack (provision at least 8 GiB free), local fast writable storage
and enough time to finish within the supervisor's 900-second limit.

On macOS the existing helper can use local `golang:1.27.4` Linux ARM64 Docker;
record its resolved image/environment identity. No remote/production daemon.
The opt-in uses a test flag, so it requires no environment forwarding/tool edit.
Capture toolchain, OS/arch/kernel/filesystem, free space, one-worker plan,
elapsed time, actual byte count, independent hashes, restart/range, audits and
memory observations. Missing prerequisites or timeouts block that evidence.

Final application gates: full Linux race suite, vet, pinned lint, full existing
Compose functional suite. Compose requires local Docker/Compose v2, openssl,
disposable volumes and image/module acquisition; it is distinct from storage
tests and does not itself establish >4-GiB coverage. Workflow-control tests
run locally via make workflow-test; no workflow tooling edits are planned.

Documentation: `scripts/check-docs.sh` needs local Docker and pre-acquired
`jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4`,
host Python 3, writable TMPDIR scratch for two generated sites/fixtures, and
the gate's 256-MiB container tmpfs. Image acquisition may need network and is
not validation. The exact gate uses network-none, read-only inputs/disposable
output; no host Ruby/Bundler/Node/npm. Browser review is unnecessary for prose
only; any later presentation/interaction change needs separate browser evidence.

## Risks / Trade-offs

- Slow full-prefix verification, publication and audits → retain fixed buffers
  and cancellation; do not trade integrity for an unrequested speed guarantee.
- More checkpoints for unknown/weak streams → existing interval amortizes cost;
  no new sync mechanism. Measure actual large-run observations, not invented
  performance claims.
- Conservative free-space snapshots/delayed allocation → retain headroom and
  original errno; admission is best-effort, not a filesystem quota.
- First-error/suppressed logs can omit some paths → accepted bounded diagnostics;
  no outbox or per-file retention expansion.
- Long eligible-object cleanup → one object can exceed the byte target in work
  and time; inode/page bounds and cancelable existing hash verification remain.
- Some platforms cannot represent or store very large files → ordinary errors,
  not silent skipping or a claim of unlimited sizes.

## Migration Plan

No state/config migration. Stop cleanly, preserve the allocation and deploy the
validated binary under existing supervision. Pending work becomes eligible on
normal retry, not necessarily immediately before its existing due time.
Existing schema-9-to-10 compatibility is unchanged. An older binary retains
its old payload restrictions; do not promise that it can operate on newly
created large checkpoints. Preserve a coherent stopped allocation backup for
rollback; never delete control data or re-enroll as repair.

At archive, merge only these deltas. Reconcile the resources assessment text
to distinguish old CAP workload targets from payload policy; do not globally
replace unrelated 4-GiB memory examples or rewrite old failed-approach records.
Public guides are reconciled in the final task against actual implementation
and verification, never against an unrun large-file test.
