# Resources Specification

## Purpose

Resource, performance and deployment targets for an always-on Linux ARM64
mirror. These are acceptance targets, not validated operating envelopes.
CPU time, memory, network traffic and storage writes are first-class budgets.

## Requirements

### Requirement: Resource acceptance profiles
The project SHALL test the default, optional minimal and optional max profiles
on Linux ARM64. All profiles SHALL honor detected allocation constraints,
retain bounded admission and leave headroom.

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

### Requirement: Resource acceptance evidence
Each profile SHALL complete initial sync, a 1% update pass, restart/resume and
one local and remote audit without OOM or resource-limit failure. Tests SHALL
record limits, peak container memory and RSS, CPU time, bytes, storage I/O and
completion time.

#### Scenario: Common acceptance fixture
- **WHEN** a profile is tested
- **THEN** the common fixture contains 10,000 files totaling 1 GiB across 100 directories, no file above 128 MiB, and at least 6 GiB initially free persistent enrolled storage.
- **AND** a separate 4 GiB object case uses additional storage and Nextcloud and load generation run on another host.
- **AND** workers are automatically derived rather than fixed so the profile exercises scaling.

#### Scenario: Max-profile scaling
- **WHEN** the max profile is benchmarked
- **THEN** a host with at least 4 GiB available to the service runs a memory-sensitive workload with an explicitly configured 2 GiB or 3 GiB budget against the same workload capped at 1 GiB, with at least three runs per setting.
- **AND** evidence demonstrates useful working memory or cache above 1 GiB and repeatable throughput improvement or reduced storage I/O, not merely increased RSS.
- **AND** the workload, working set and measurements are recorded without promising linear speedup.

### Requirement: Effective larger memory budgets (R2)
`NC_MEMORY_BUDGET` SHALL be a planning ceiling, not an eager allocation. Its
default SHALL remain 1 GiB; explicit supported budgets above 1 GiB SHALL enable
effective use of additional available memory when the workload benefits, while
respecting detected allocation constraints and recovery headroom. A larger budget
SHALL NOT require filling memory merely to demonstrate usage.

#### Scenario: A larger budget benefits a suitable workload
- **WHEN** a memory-sensitive workload runs with a supported budget above 1 GiB
- **THEN** repeatable measurements demonstrate useful additional working memory or cache and improved throughput or reduced storage I/O compared with the 1 GiB budget.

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

### Requirement: ARM64 deployment evidence (R1)
The project SHALL build and test Linux ARM64 container images only and publish
tested device, OS/kernel, filesystem and image combinations. Enrollment,
synchronization, restart and recovery SHALL pass on each claimed combination.
Production SHALL NOT require Docker Compose or an in-container shell.

#### Scenario: Publishing platform support
- **WHEN** a device and filesystem combination is claimed as supported
- **THEN** its image, enrollment, synchronization, restart and recovery have been tested.

### Requirement: Cheap idle operation (R4)
After convergence with no audit or full scan due, average CPU over 30 minutes
SHOULD be at most 1% of one core on a named reference device, including
polling and maintenance. No unchanged content GETs SHALL occur during that
interval. Longer incremental polling SHALL be configurable without disabling
eventual polling or full enumeration.

#### Scenario: Idle reference-device measurement
- **WHEN** a converged service is measured for 30 minutes without an audit or full scan due
- **THEN** ordinary polling and maintenance are included and unchanged file bodies are not fetched.

### Requirement: Budget background integrity work (R7)
Audit-cycle targets SHALL be configurable, coverage durable and active sync
prioritized. Overdue coverage SHALL be reported rather than overriding bandwidth
limits. The remote byte audit reads approximately the mirrored data size again.
Finite aggregate and audit rates apply only to the minimal reference profile.

#### Scenario: Audit deadline cannot be met within limits
- **WHEN** the configured audit rate cannot achieve the target cycle time
- **THEN** status reports overdue coverage and retains the configured limit.

### Requirement: Platform and sustained-operation evidence
Platform and maintenance-free release claims SHALL include R1, R2 and M8
evidence. Records SHALL identify image digest, device, OS/kernel, filesystem
and storage, limits, fixture, duration and measurements. Host-only tests and
cross-builds cannot substitute for target-platform evidence.

#### Scenario: Release claim is evaluated
- **WHEN** a release claims maintenance-free operation on a device
- **THEN** reproducible platform, resource-envelope and seven-day soak evidence is available for the claimed combination.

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
