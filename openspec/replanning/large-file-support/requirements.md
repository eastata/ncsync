# Large files through the existing pipeline

Status: replacement requirements brief for a new planning session, not an
approved OpenSpec plan or a claim of implemented support.

## Goal and scope decision

1. ncsync must handle files larger than 4 GiB by default.
2. Deliver the smallest safe change using existing service architecture.
   Minimize implementation, testing and long-term maintenance cost.

The user's proposal is sound with one qualification: remove **arbitrary payload
size limits**, not integrity checks or resource safeguards. Free space, quota,
process limits and protocol correctness still matter. A filesystem failure is
an ordinary operation failure, not evidence for a new allocation-wide mode.

The reported incident involved 56 files above 4,294,967,296 bytes and nine
unfinished directory checks; an example object is 41,690,460,664 bytes.
These are historical incident facts from the abandoned proposal, not a newly
reproduced test result.

## Required behavior

### R1. No application-imposed payload ceiling

Known-size and unknown-length downloads must not be rejected solely for
crossing 4 GiB. The same applies to staging creation/growth, reopening, resume,
publication/replay, local scrub and remote byte audit. A valid
41,690,460,664-byte object must be eligible with one configured worker when
actual storage and other existing operating constraints permit it.

Do not replace 4 GiB with another arbitrary ceiling, require an opt-in, or
promise infinite sizes. Keep signed-int64 representability and valid
metadata/range/offset checks. Preserve Content-Length/Content-Range, EOF,
validator, checksum, source identity and checkpoint-ownership verification.

### R2. Keep bounded resources without a hidden file-size limit

Retain fixed-size streaming buffers, worker/request/descriptor limits,
bandwidth controls, cancellation, aggregate capacity accounting and recovery
byte/inode headroom. Memory and reservation bookkeeping must not grow in
proportion to file bytes or the number of writes.

Remove the `workers × 4 GiB` staging-byte admission ceiling as a payload
constraint. Prefer removing the redundant whole-object weighted byte semaphore
and its release-closure bookkeeping, while retaining the existing serialized
free-capacity/reservation checks and inode admission. This uses existing
capacity accounting rather than introducing rolling-window admission.

Known-size transfers may keep whole-remaining-size capacity reservations.
Unknown streams must grow capacity claims safely without unbounded bookkeeping
or self-deadlock. Review when materialized bytes release outstanding claims;
use existing sync/checkpoint barriers where needed rather than designing a new
reservation subsystem. Do not count a resumed durable prefix as new space.
Any conservative reservation behavior must be described honestly.

Capacity checks are a best-effort admission safeguard, not a guarantee against
later ENOSPC, quota, delayed-allocation or concurrent external writes.

### R3. Checked arithmetic, not new policy

Audit additions and conversions formerly protected by the cap: positions,
requested extents, unknown-length counters, remaining lengths, one-byte
overrun detection, next checkpoint positions, reservation totals and cleanup
counters. Fail safely on negative/invalid values or unrepresentable results.
Do not merely substitute MaxInt64 into expressions such as `remaining + 1`.
Convert only bounded chunk lengths to `int`.

### R4. Ordinary actionable filesystem errors

Handle write/partial-write, truncate/seek, sync and close errors through existing
failure/retry/recovery paths. Keep original causes discoverable with standard
Go error wrapping; distinguish file/process size limits (EFBIG), capacity
(ENOSPC), quota (EDQUOT), permission and I/O failures. HTTP failures remain
remote/protocol failures, not filesystem-capability evidence.

An actual local size-limit failure should tell the operator that this operation
failed because the filesystem or process rejected the requested file extent,
and to check filesystem support and service process limits. Do not claim to
know which limit applied without evidence. Include operation and attempted
size/offset where available, and safe source-relative path context through
existing bounded diagnostics. Preserve secret redaction and output bounds.

Verify the diagnostic reaches a real CLI/log/status path; wrapping an error
that is subsequently discarded or reduced to `other` is insufficient. Make
only narrow fixes needed for this visibility. No general logger redesign,
durable outbox or guarantee of lossless per-file reporting.

Failed downloads must not publish partial bytes, overwrite valid old content,
erase durable work, or advance complete-success history. Keep existing
checkpoint retention/discard rules and sole journaled publisher.

### R5. Cleanup must eventually handle large artifacts

Keep bounded maintenance pages, age/ownership/intent checks and inode limits.
A byte batch target is not a maximum deletable file size. Permit one eligible
object above the byte target in an otherwise empty batch, then stop that batch,
so orphan, abandoned-checkpoint and retired-publication cleanup can progress.
Keep counters safe and cursor/directory-sync ordering intact.

### R6. Compatibility and operational semantics

No new schema, persisted format, work state, mode, CLI command, configuration
option or status field is required. Existing pending oversized work becomes
eligible through the normal queue/retry path; do not clear queues, re-enroll
or introduce a special migration.

An unsatisfied filesystem constraint remains failed/incomplete work under
existing backoff. Fixing the environment allows a normal retry. Do not silently
skip files or report full reconciliation success. Existing parent checks may
remain pending while child transfers fail.

This deliberately does not guarantee that permanently failing files are never
retried, or that newly arriving small files are discovered promptly during one
long active pass with one worker/request. Those require separate product
decisions, not a hidden scheduling prerequisite for large-file support.

## Inspected change surface

| Location | Minimal concern |
| --- | --- |
| `internal/transfer/transfer.go` | `maxObjectBytes`, known/header/unknown stream gates, framing and checkpoint arithmetic |
| `internal/staging/staging.go` | `maxArtifactBytes` across the entire lifecycle; capacity reservations and growing `releasePermits` slice |
| `internal/resource/admission.go` | `transferObjectCap`, derived `StagingBytes`, whole-object `StagingByte` permits |
| `internal/audit/audit.go` | `maximumAuditBytes`, silent large-file misses, hash counters |
| `internal/maintenance/reclaimer.go` | `stagingMaxBytes` is a batch target, not an object limit |
| `internal/publisher/publisher.go` | retired-object budget starvation; verify streaming publication/replay remains correct |
| `internal/state`, `internal/dav`, `internal/volume` | verify existing int64 metadata/offset persistence and guarded I/O; change only a demonstrated defect |
| `cmd/ncsync/loop.go`, `cmd/ncsync/runtime.go`, `internal/diagnostics/logging.go` | waiting state drops cause, emitted classes/retry fields do not match logger allowlist, public failure rendering is generic |
| `docs/index.md`, `docs/usage/behavior.md`, `docs/usage/troubleshooting.md` | remove old support ceiling only alongside implementation; explain actual constraints and retry |

Use existing tests in these packages and existing Linux guarded-storage helpers.
The table is an inspection checklist, not permission to refactor every package.
Ordinary metadata/document/message limits and unrelated 4-GiB memory examples
are not payload caps and must not be removed by a global replacement.

## Cheapest credible verification

- Focused existing-package tests for 4 GiB minus one, exactly 4 GiB, plus one,
  41,690,460,664 and signed-int64 edges. Exercise actual arithmetic and lifecycle
  logic using bounded fixtures, not invalid Reader counts or fake huge hashing.
- Small real streams cover hashes, framing, resume/restart and publication.
  Test known sizes and unknown streams without making routine tests write
  tens of GiB. Metadata-only large sizes do not prove full transfer support.
- Inject EFBIG, ENOSPC, EDQUOT, partial writes, sync/close failures and
  cancellation using existing seams. Check error identity, informative
  user-facing output and preservation of old bytes/work/checkpoints.
- Test above-budget cleanup progress in all three cleanup paths, with existing
  live-owner/unknown-file safeguards retained.
- Use existing Linux disposable guarded-storage tests with sparse offsets above
  4 GiB for real stat/seek/write/reopen behavior. Sparse files do not prove full
  streaming or hashing. Do not add privileged filesystems or a fixture service.
- Before claiming actual >4-GiB end-to-end support, run one explicit opt-in real
  stream above 4 GiB with independent checksum on suitable Linux storage using
  the existing binary/test setup. Record restart/resume and audit evidence,
  one-worker configuration and memory observations as applicable. The incident
  size can be an optional larger verification; do not make a 41.69-GB run or
  target-device certification a prerequisite for ordinary unit tests.
- Run repository checks appropriate to the actual edits and report unavailable
  Linux/integration/large-stream checks as unverified, never passed.

## Non-goals and cost controls

No restricted mode, ignored ledger, generation/fencing protocol, schema 11,
capability probes, process-limit management, operator clear/requeue command,
diagnostic outbox, fair/preemptive scheduler, new DAV proxy/seed service or
general logging/DB repair framework.

Plan one cohesive change with a handful of implementation units organized by
existing code ownership, not a chain of foundation changes. Prefer deleting
redundant restrictions over inventing replacements. Tests and documentation
belong with the behavior they establish. If a major refactor seems necessary,
show the concrete failing case and the cheaper alternatives before expanding
scope. Do not weaken existing data-safety invariants to reduce cost.
