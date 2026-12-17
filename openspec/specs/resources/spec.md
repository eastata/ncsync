# Resources Specification

## Purpose

Resource behavior and future acceptance targets for an always-on Linux ARM64
mirror. Roadmap targets are not validated operating envelopes.
CPU time, memory, network traffic and storage writes are first-class budgets.

## Requirements

### Requirement: Integration lifecycle profiles
The disposable integration runner SHALL exercise default, minimal and max
container lifecycle profiles. These checks do not establish measured operating
envelopes, resource headroom, audit completion or target-device support.

#### Scenario: Default profile
- **WHEN** the default profile is tested
- **THEN** the application budget and container hard limit are 1 GiB, with no application CPU ceiling or container CPU quota, and aggregate and audit bandwidth are unlimited.

#### Scenario: Minimal profile
- **WHEN** the minimal acceptance profile is tested
- **THEN** the application budget and hard limit are 256 MiB, CPU is limited to one core, aggregate bandwidth to 1 MiB/s and audit bandwidth to 64 KiB/s.
- **AND** its container receives no extra memory headroom outside the 256 MiB hard limit.

#### Scenario: Max profile
- **WHEN** the max profile is tested
- **THEN** it uses an explicitly configured memory budget above 1 GiB, for example 2 GiB or 3 GiB, without an application CPU ceiling or container CPU quota and with unlimited aggregate and audit bandwidth.
- **AND** omission of the memory budget selects the 1 GiB default, not an unlimited or automatically expanded budget.

### Requirement: Memory budget planning (R2)
`NC_MEMORY_BUDGET` SHALL be a planning ceiling, not an eager allocation. Its
default SHALL remain 1 GiB; explicit budgets above 1 GiB affect admission and
cache sizing subject to detected allocations. Useful scaling and whole-process
headroom are not demonstrated.

#### Scenario: A small workload does not need its budget
- **WHEN** a workload needs less memory than its configured budget
- **THEN** the service does not allocate the unused budget simply to fill it.

### Requirement: Bounded resource use
The service SHALL derive bounded worker, request, socket and buffer ceilings
from configured and detected allocations, stream bodies and listings, and page
persistent work rather than holding the entire tree in memory. Impossible
reservations SHALL be rejected and admission waits SHALL be cancelable.

#### Scenario: Cancellation during admission
- **WHEN** a pending admission wait is canceled
- **THEN** it terminates without admitting the canceled work.

### Requirement: Preserve recovery headroom
Before staged replacements are admitted, the service SHALL reserve aggregate
bytes and inodes while retaining metadata and recovery headroom. Capacity
exhaustion SHALL preserve published content and durable work and be reported
for retry; unknown files SHALL NOT be deleted to make space.

#### Scenario: Insufficient staging capacity
- **WHEN** a replacement cannot be admitted without violating recovery headroom
- **THEN** the published content and pending durable work remain intact until capacity returns.

### Requirement: Shared bandwidth limits
The service SHALL share a configurable application-byte limiter among normal DAV,
push and remote audits, with an optional audit sub-limit and bounded bursts and
read-ahead. A strict wire-rate cap requires host-level shaping for protocol
overhead, retransmissions and other host traffic.

#### Scenario: Audit under two limits
- **WHEN** both aggregate and audit bandwidth limits are configured
- **THEN** audit traffic is constrained by both limits.

### Requirement: ARM64 image and support claims (R1)
The project builds Linux ARM64 container images and CI runs on Linux ARM64.
Production SHALL NOT require Docker Compose or an in-container shell. A
device, OS/kernel, filesystem and image combination SHALL NOT be represented
as tested unless its enrollment, synchronization, restart and recovery have
actually been tested.

#### Scenario: Publishing platform support
- **WHEN** a device and filesystem combination is claimed as supported
- **THEN** its image, enrollment, synchronization, restart and recovery have been tested.

### Requirement: Idle polling (R4)
Ordinary reconciliation SHALL avoid fetching unchanged file bodies when
metadata is stable and local content is healthy. Runtime polling is fixed at
one minute and full enumeration at 24 hours; idle CPU has not been measured
against a reference-device target.

#### Scenario: Unchanged healthy content
- **WHEN** ordinary polling observes stable metadata and healthy owned content
- **THEN** reconciliation does not fetch the unchanged file body; audits and repair are separate.

### Requirement: Budget background integrity work (R7)
New audits SHALL yield to sync; coverage SHALL be durable. Overdue coverage
SHALL NOT override bandwidth limits. When there are no missed items, invalid
future timestamps or active cursor, the status reports a completed audit
older than 30 days as `stale`; a never-completed audit is `pending`.
This threshold is fixed, not configurable. The remote byte audit
reads approximately the mirrored data size again. The integration runner
sets finite aggregate and audit rates for its minimal profile.

#### Scenario: Audit coverage is old
- **WHEN** an audit has no missed items, invalid future timestamps or active cursor and its last completion is more than 30 days old
- **THEN** status reports `stale` and retains the configured bandwidth limit.

#### Scenario: Reconciliation starts during an audit
- **WHEN** reconciliation starts while an audit item is already admitted
- **THEN** no further audit item is admitted while reconciliation remains active, but the admitted item can finish under the existing shared resource and bandwidth limits.

### Requirement: Honest platform and sustained-operation claims
Platform and maintenance-free release claims SHALL NOT be made without R1, R2
and M8 evidence. Records SHALL identify image digest, device, OS/kernel,
filesystem and storage, limits, fixture, duration and measurements.
Host-only tests and cross-builds cannot substitute for target-platform evidence.

#### Scenario: Release claim is evaluated
- **WHEN** a release claims maintenance-free operation on a device
- **THEN** reproducible platform, resource-envelope and seven-day soak evidence is available for the claimed combination.

### Requirement: Capacity-based staging without a payload ceiling
Staging SHALL retain serialized aggregate byte/inode capacity accounting and
recovery headroom without a worker-derived payload ceiling. Known sizes SHALL
reserve remaining capacity, excluding durable resumed prefixes. Unknown streams
SHALL grow claims with bounded bookkeeping and release materialized claims at
existing durability barriers. Capacity checks SHALL remain best-effort, not
exclusive allocation or a guarantee against later filesystem failures.

#### Scenario: One worker admits a large replacement
- **WHEN** sufficient actual capacity and recovery headroom exist for a 41,690,460,664-byte replacement
- **THEN** one configured worker can admit it without a workers-times-4-GiB staging ceiling and with fixed buffer memory.

#### Scenario: Unknown stream advances through checkpoints
- **WHEN** an unknown stream continues through repeated writes and durability barriers
- **THEN** reservation bookkeeping remains constant-size per active artifact and successfully materialized claims are released without waiting on a lifetime byte semaphore.

#### Scenario: Concurrent reservations approach available space
- **WHEN** concurrent staging requests cannot all fit alongside outstanding claims and recovery headroom
- **THEN** serialized admission rejects the excess without overflow or mutation of existing claims, and failed or closed reservations release exactly their outstanding accounting.

#### Scenario: Resume reserves the remainder
- **WHEN** a valid artifact resumes from a verified durable prefix
- **THEN** capacity accounting reserves only the remaining bytes rather than counting the existing prefix as new space.

### Requirement: Large-file content audits
Local scrub and remote byte audit SHALL NOT miss an otherwise eligible file
solely because its size exceeds 4 GiB. Hashing SHALL retain fixed buffers,
checked signed-int64 counters, cancellation, shared admission, framing and
local stability checks. Failed or incomplete reads SHALL NOT establish complete
byte coverage.

#### Scenario: Large owned file is selected
- **WHEN** either audit selects an eligible owned file above 4 GiB
- **THEN** it attempts the ordinary streamed byte check instead of recording a size-cap miss.

#### Scenario: Byte check fails or detects drift
- **WHEN** hashing fails, the file changes during local inspection, framing is inconsistent, or bytes differ from the recorded digest
- **THEN** existing incomplete-coverage and normal repair semantics apply without optimistic coverage or altered bandwidth limits.

#### Scenario: EOF is joined with an I/O failure
- **WHEN** a local or remote audit read returns EOF joined with an I/O error, including through wrappers and alongside all expected matching bytes
- **THEN** only exact EOF is successful termination; the I/O cause remains identifiable and the item and completed cycle retain missed coverage without refreshing the last complete audit timestamp.

### Requirement: Audits tolerate a changing mirror
A full audit pass SHALL be able to complete while files are being created,
edited, renamed and deleted in the ordinary way. A failed byte check SHALL NOT
count as a missed item, and SHALL NOT queue a repair, when the file has changed
or gone since the audit read its index entry. That is shown by a durable entry
that was replaced or removed, a pending removal, or, for the remote audit, a
fresh server query reporting the file missing (with the sync root still
reachable) or reporting a different validator, or a content download already
pending for it. New content is verified by the validated download that delivers
it. A failure that cannot be explained this way SHALL count, including when the
server query itself fails. Local scrub SHALL set aside only a replaced or
removed entry, or a missing file whose removal is in progress, because server
changes do not alter local bytes.

After a finished pass with unverified items, the audit SHALL read again only
those items, after the existing retry delay, while it holds all of them in
memory. When none remain, the pass SHALL count as complete as of when it
finished, not when the last retry succeeded. Durable state SHALL keep only the
count of unverified items. After a restart, or when more than 256 items failed,
the whole pass SHALL repeat after the retry delay, so coverage is never claimed
without verification. A full pass SHALL still start when the last finished pass
is older than the 30-day target.

Every failed or set-aside file SHALL be logged with its path and reason at a
level the logger does not collapse with repeated warnings. Status SHALL report
when the last pass finished separately from the count of items still
unverified, and SHALL NOT include paths.

#### Scenario: File deleted or renamed during a pass
- **WHEN** an indexed file is deleted or renamed on the server before reconciliation removes its entry, with or without deletion propagation enabled
- **THEN** the pass completes without counting it, no repair is queued, and the log names the file as set aside.

#### Scenario: File edited before reconciliation notices
- **WHEN** server bytes differ from the recorded digest and the server reports a different validator, or content for the file is already pending download
- **THEN** the file is set aside rather than counted as byte drift, and the validated download verifies the new content.

#### Scenario: Bytes drift without a validator change
- **WHEN** server or local bytes differ from the recorded digest and nothing shows the file changed
- **THEN** the item counts as missed and normal repair is queued.

#### Scenario: The server cannot confirm a change
- **WHEN** a byte check fails and the follow-up server query fails, or reports the file missing while the sync root is unreachable
- **THEN** the failure counts and no change is assumed.

#### Scenario: Only unverified items are retried
- **WHEN** a finished pass left items unverified, the retry delay has elapsed and the audit still holds all of them
- **THEN** only those items are read again, each success reduces the unverified count, and the pass counts as complete as of when it finished once none remain.

#### Scenario: Restart with unverified items
- **WHEN** the service restarts or more than 256 items were unverified
- **THEN** the whole pass repeats after the retry delay and coverage is not claimed in the meantime.

### Requirement: Continuous audits survive routine polls
In continuous operation, routine reconciliation SHALL NOT restart an admitted
file audit. Successful items SHALL retain durable progress. Shutdown and
storage-session recovery SHALL still cancel audits and join their workers
before closing session resources. Audits SHALL remain bounded per scheduling
tick without reducing the existing entry budget to one entry per tick.

#### Scenario: File audit spans multiple reconciliation polls
- **WHEN** a stable eligible local or remote file audit remains active across multiple routine reconciliation starts
- **THEN** the same audit read continues without being reopened by those starts and, upon successful completion, its item cursor advances.

#### Scenario: Pause occurs before the next item
- **WHEN** an audit item finishes while reconciliation remains active
- **THEN** the next item waits for admission to resume, even if the current tick's entry budget has remaining capacity.

#### Scenario: Idle small-file progress
- **WHEN** multiple eligible entries fit the existing per-tick budget and reconciliation remains idle
- **THEN** the audit can process successive entries during that tick, checking admission between entries and stopping at the budget or cycle boundary.

#### Scenario: Shutdown or storage recovery interrupts a file
- **WHEN** shutdown or storage-session recovery cancels the parent context during an active audit
- **THEN** the audit stops through its existing cancellation path, the interrupted item is not committed as successfully covered, and workers finish before session resources close.

#### Scenario: Audit uses the only request slot
- **WHEN** an admitted remote audit holds the only request slot and reconciliation needs that slot
- **THEN** reconciliation can wait until the audit releases it rather than canceling the audit merely to start the pass.

#### Scenario: One-shot invocation
- **WHEN** `sync-once` runs its existing post-reconciliation audit batches
- **THEN** its batch sizing and one-shot completion semantics remain unchanged.

## Roadmap targets

These targets are not established by the current implementation or test suite.
They are retained for future work, not claimed as current requirements met.

### Resource acceptance evidence
Test all profiles on Linux ARM64 with detected allocation constraints, bounded
admission and headroom. Each profile should complete initial sync, a 1% update
pass, restart/resume and one local and remote audit without OOM or resource-limit
failure. Record limits, peak container memory and RSS, CPU time, bytes, storage
I/O and completion time.

The common fixture should contain 10,000 files totaling 1 GiB across 100
directories, no file above 128 MiB, and at least 6 GiB initially free persistent
enrolled storage. A separate 4 GiB object case needs additional storage; Nextcloud
and load generation run on another host. Derive workers automatically rather
than fixing them so the profile exercises scaling.

### Effective larger memory budgets (R2)
On a host with at least 4 GiB available to the service, compare a suitable
memory-sensitive workload with explicitly configured 2 GiB or 3 GiB and 1 GiB
budgets, using at least three runs per setting. Demonstrate useful working memory
or cache above 1 GiB and repeatable throughput improvement or reduced storage
I/O, not merely increased RSS. Record workload, working set and measurements
without promising linear speedup or filling unused memory.

### ARM64 deployment evidence (R1)
Publish tested device, OS/kernel, filesystem and image combinations after
enrollment, synchronization, restart and recovery pass on each combination.

### Cheap idle operation (R4)
After convergence with no audit or full scan due, target average CPU of at most
1% of one core over 30 minutes on a named reference device, including polling
and maintenance, with no unchanged content GETs during that interval. Make
longer incremental polling configurable without disabling eventual polling or
full enumeration.

### Background integrity pacing (R7)
Make audit-cycle targets configurable and validate deadline behavior under
bounded rates; no deadline fits every link and data size.

## Current assessment and evidence

The categories are **implemented** (a mechanism exists, not a comprehensive
validation claim), **small improvement** (bounded local work remains) and
**R&D** (experiments, resource measurement, sustained fault testing or new
persistence capability needed). Assessments were based on code and available
tests, not new hardware benchmarks.

| ID | Assessment | Evidence and remaining work |
| --- | --- | --- |
| R1 | Small improvement | `Dockerfile` and `Dockerfile.notify-push` restrict targets to Linux ARM64; CI uses ARM64, `internal/volume/` requires Linux capabilities. Validate actual device/image combinations and document them. |
| R2 | R&D | `internal/resource/admission.go` accepts explicit budgets above 1 GiB and scales admission/cache without eager allocation; omitted memory remains 1 GiB. Runtime sets a Go soft limit and SQLite cache, but useful larger-budget scaling and whole-process headroom are not demonstrated. Measure the specified workloads and improve the implementation if needed. |
| R3 | Implemented | `internal/resource/`, `internal/dav/`, `internal/transfer/`, `internal/reconcile/` provide shared admission and streaming/batching. CPU configuration sizes concurrency, not CPU throttling; container runtime enforces hard limits. Whole-process behavior needs R2 validation. |
| R4 | Small improvement | `cmd/ncsync/loop.go` coalesces hints; `cmd/ncsync/runtime.go` fixes poll at one minute and full enumeration at 24 hours. Expose validated intervals and measure idle; a failed first measurement may require profiling and reclassification. |
| R5 | Implemented | See [mirror](../mirror/spec.md); checkpoint reuse is verified, not a promise of zero retransmission. |
| R6 | Implemented | `internal/resource/admission.go`, `internal/resource/priority_limiter.go` and transports enforce shared rates. `NC_NETWORK_BANDWIDTH` and `NC_AUDIT_BANDWIDTH` default to unlimited. |
| R7 | Small improvement | `internal/audit/audit.go`, `cmd/ncsync/audit_gate.go` and admission have durable cursors, yielding and rates; audit target is fixed at 30 days and rates default unlimited. The integration runner has default/minimal/max lifecycle profiles, not measured audit-deadline evidence. Add a configurable target and measured sizing guidance; no deadline fits every link/data size. Public resource settings belong in the configuration reference, not duplicate README recipes. |
| R8 | Implemented | `internal/staging/staging.go` reserves capacity; runtime supplies the 1 GiB/16-inode recovery reserve. This is logical admission, not a quota; real-device sizing is unvalidated. |

R3 representative tests: `internal/resource/admission_test.go`; R5:
`internal/transfer/resume_test.go` and `cmd/ncsync/storage_linux_test.go`;
R6: `internal/resource/admission_test.go`; R8:
`internal/staging/capacity_test.go` and `cmd/ncsync/storage_linux_test.go`.
These cover representative boundaries, not every crash point, transport
integration or target-platform failure.

The 6 GiB free storage figure is a fixture provision, not a general capacity
formula. Prefer persistent external storage over small built-in flash. KiB,
MiB, GiB and TiB denote powers of 1024. A Go soft memory limit is a GC
pressure target, not a hard RSS or container limit; configured budget is a
planning envelope and the supervisor enforces a hard limit. Admission reserves
service accounting, not exclusive physical space on shared storage.

The CAP envelope is a design target of a 4 TiB live mirror, 200,000 small
files plus directories and files up to 4 GiB, with 256 MiB and one logical CPU
without swap. It is not a full-scale measured result. Do not promise operation
below 256 MiB, zero network traffic, zero storage wear or recovery from every
corruption. Prioritize configurable pacing, profile examples and tested
supervision before larger-budget scaling, ARM64 profile and
soak measurement, and upgrade design.
