# Goal and requirements

## Product goal

ncsync is a one-way Nextcloud **server → local** mirror service for replication
and backup use, optimized for many small files, constrained bandwidth and small
always-on devices. It never uploads local changes. Remote deletion may be
reflected locally according to configuration. A mirror is not a versioned or
immutable backup: remote deletion or corruption can propagate, so historical
recovery requires an independent backup mechanism.

The service targets always-on **Linux ARM64 containers only**, including
resource-constrained Raspberry Pi devices. CPU time, memory, network
traffic and storage writes are first-class budgets, not just throughput tuning.
The other primary goal is **maintenance-free routine operation** after explicit
initial provisioning.

## Scope and assessment

Maintenance-free means no scheduled restarts, manual queue resets, temporary-file
cleanup or routine database administration. It does not mean zero provisioning,
unattended installation of arbitrary upgrades, unlimited storage, or automatic
repair of failed hardware, revoked credentials or unrecoverable state. Those
conditions must preserve data and produce actionable status. Integrity and safe
recovery take precedence over resource savings.

Each requirement below includes an assessment of the current working tree:

- **implemented**: the stated mechanism exists in code; this is not a claim that
  every device, failure mode or performance target has been validated.
- **need small improvement to achieve**: existing mechanisms cover most of the
  requirement; a bounded configuration, documentation, test or local code change
  remains.
- **require research and development**: platform experiments, resource measurement,
  sustained fault testing or a new persistence capability are needed. Feasibility
  must be established before advertising support.

Assessments are based on source inspection and the available tests, not a new
hardware benchmark. The [architecture](architecture.md) describes current
mechanisms; the requirements and acceptance targets here describe the goal.

## Required resource test profiles

Test all three settings profiles on Linux ARM64. Sizes below use the project's
binary configuration units (GiB/MiB); they describe the requested memory budgets,
not a promise that a Go soft limit alone bounds container memory.

| Profile | Memory | CPU | Network |
| --- | --- | --- | --- |
| **Default** | **1 GiB** application budget and container hard limit. | **Unlimited**: no application CPU ceiling or container CPU quota. | **Unlimited** aggregate and audit bandwidth. |
| **Optional minimal** | **256 MiB** application budget and container hard limit; do not give this test extra memory headroom outside that limit. | **1 core**: application ceiling of 1 and container quota of one core. | **Restricted**: 1 MiB/s aggregate application-byte limit, with a 64 KiB/s remote-audit sub-limit. |
| **Optional max** | **Unlimited**: no configured application memory ceiling or container memory limit; use detected available memory safely, including capacity **above 1 GiB**. | **Unlimited**: no application CPU ceiling or container CPU quota. | **Unlimited** aggregate and audit bandwidth. |

Unlimited means no user-imposed ceiling for that resource, not infinite host
capacity. Honor detected allocation constraints, leave runtime/host headroom and
retain bounded admission in every profile. Let worker concurrency be derived
automatically so these tests exercise scaling rather than a fixed worker preset.
Nextcloud and load generation run on another host.

Common acceptance fixtures and storage:

- A reproducible Nextcloud fixture of **10,000 files totaling 1 GiB**, spread over
  100 directories, with no file larger than 128 MiB. Exercise a separate 4 GiB
  object case with additional storage; 4 GiB is the current per-object ceiling.
- Persistent Linux/POSIX storage that passes enrollment, initially with at least
  **6 GiB free** for the reference fixture, staging, metadata and the current
  1 GiB recovery reserve. This is a test provision, not a general capacity formula.
  Prefer persistent external storage over small built-in flash.
- For max-profile scaling, use a host with at least **4 GiB available to the
  service** and an additional memory-sensitive workload larger than 1 GiB.
  Compare with the same workload capped at 1 GiB on the same host. Across at
  least three runs per setting, demonstrate useful working memory/cache above
  1 GiB and a repeatable throughput improvement or reduction in storage I/O.
  Record the workload, working set and measurements; increased RSS or eager
  allocation alone is not effective utilization. No linear speedup is promised.

These are acceptance targets, **not validated operating envelopes**. Current
configuration supports explicit budgets of 256 MiB and above, including budgets
over 1 GiB, but does not accept an unlimited memory setting; omission selects
1 GiB. CPU omission is allocation-aware, and network omission means unlimited.
The default/minimal settings can be expressed today; uncapped memory discovery,
effective max-profile scaling and all three end-to-end resource envelopes still
need implementation or validation as assessed below.

## Resource and deployment requirements

| ID | Requirement and acceptance criterion | Current assessment | Implementation evidence and remaining work |
| --- | --- | --- | --- |
| R1 | **ARM64-only deployment.** Build and test Linux ARM64 container images only; publish tested device, OS/kernel, filesystem and image combinations. Enrollment, synchronization, restart and recovery must pass on each claimed combination. | **need small improvement to achieve** | [`Dockerfile`](../Dockerfile) and [`Dockerfile.notify-push`](../Dockerfile.notify-push) restrict image targets to Linux ARM64; [CI](../.github/workflows/tests.yml) uses an ARM64 runner. [`internal/volume/`](../internal/volume/) requires Linux confinement and filesystem capabilities. Complete ARM64 image/device validation and document the tested combinations; the current baseline alone does not establish that evidence. |
| R2 | **Demonstrate all three resource envelopes and effective scaling.** Under each required profile, complete initial sync, a 1% file-update pass, restart/resume and one local/remote audit cycle without OOM or resource-limit failure. In the max profile, also demonstrate useful use of memory above 1 GiB using the comparative workload above. Record peak container memory, process RSS, CPU time, bytes and completion time; do not infer a hard RSS bound from a Go soft limit. | **require research and development** | [`resource.Derive`](../internal/resource/admission.go) accepts explicit budgets at and above 256 MiB and scales cache/admission targets, but an omitted budget falls back to 1 GiB. [`internal/config/`](../internal/config/) has no unlimited-memory setting or automatic safe host-memory sizing. [`openEngine`](../cmd/ncsync/runtime.go) sets a Go soft limit and SQLite cache target; no three-profile benchmark proves the envelopes or useful scaling above 1 GiB. Implement uncapped planning with safe headroom and validate end to end. |
| R3 | **Bounded work and memory.** Derive worker, request, socket and buffer ceilings from configured/detected allocation; stream file bodies and listings, and page persistent work rather than retaining the whole tree in RAM. Reject impossible reservations and make admission waits cancelable. | **implemented** | [`internal/resource/`](../internal/resource/) provides shared admission and Linux cgroup/descriptor detection. [`internal/dav/`](../internal/dav/), [`internal/transfer/`](../internal/transfer/) and [`internal/reconcile/`](../internal/reconcile/) stream or batch work. CPU configuration sizes concurrency; it is not CPU throttling. The container runtime must enforce hard CPU/memory limits. Whole-process resource behavior still needs R2 validation. |
| R4 | **Cheap idle operation.** After convergence, with no audit/full scan due, average CPU over 30 minutes should be at most 1% of one core on a named reference device, including ordinary polling and maintenance. Perform no unchanged file-content GETs in that interval. Allow a longer incremental poll interval for bandwidth-sensitive installations, without disabling eventual polling or full enumeration. | **need small improvement to achieve** | [`cmd/ncsync/loop.go`](../cmd/ncsync/loop.go) uses timers and coalesced hints, but [`runtime.go`](../cmd/ncsync/runtime.go) fixes polling at one minute and full enumeration at 24 hours. Expose validated interval settings and add an idle regression measurement. The CPU target is unmeasured; failure of the initial measurement may require reclassification and profiling. |
| R5 | **Avoid redundant payload transfers.** With stable source metadata and healthy local content, unchanged reconciliation must not redownload file bodies. For known-size, strong-ETag objects, reuse only verified source/path/version-bound checkpoints after interruption; safely restart when resume evidence is insufficient. Audit reads and repairs are explicit exceptions. | **implemented** | [`internal/state/repository.go`](../internal/state/repository.go) compares observations before queuing content work. [`internal/transfer/transfer.go`](../internal/transfer/transfer.go) and [`internal/staging/staging.go`](../internal/staging/staging.go) validate resume ownership/prefixes and range responses. Weak validators and changed sources may require a full download; zero retransmission is not promised. |
| R6 | **Enforce configurable bandwidth budgets.** Share one application-byte limiter across normal DAV, push and remote audits, with a separate optional audit sub-limit and bounded bursts/read-ahead. Document that TCP/TLS headers, retransmission and host traffic require host-level shaping for a strict wire-rate cap. | **implemented** | [`internal/resource/admission.go`](../internal/resource/admission.go), [`priority_limiter.go`](../internal/resource/priority_limiter.go) and transport integration implement these controls. `NC_NETWORK_BANDWIDTH` and `NC_AUDIT_BANDWIDTH` expose them. Both currently default to unlimited; only the minimal test profile sets finite rates. |
| R7 | **Budget background integrity work.** Document the three resource profiles, applying finite aggregate/audit rates only to the minimal profile, and provide configurable audit-cycle targets. Retain durable coverage reporting and let active synchronization take priority. Warn that a remote byte-audit cycle reads approximately the mirrored data size again, and report overdue coverage rather than overriding configured limits to meet a deadline. | **need small improvement to achieve** | [`internal/audit/audit.go`](../internal/audit/audit.go), [`cmd/ncsync/audit_gate.go`](../cmd/ncsync/audit_gate.go) and shared admission already provide durable cursors, yielding and rate controls. The runtime uses a fixed 30-day audit target and unlimited rate defaults. Add validated target settings and runnable profile examples with sizing guidance; no fixed coverage deadline can hold for every link/data size. |
| R8 | **Preserve storage recovery headroom.** Before admitting staged replacements, reserve aggregate bytes/inodes while keeping metadata/recovery headroom. On insufficient capacity, retain published content and durable work, report the blocked condition and retry when capacity returns; never delete unknown files merely to make room. | **implemented** | [`internal/staging/staging.go`](../internal/staging/staging.go) reserves capacity; [`cmd/ncsync/runtime.go`](../cmd/ncsync/runtime.go) supplies a 1 GiB/16-inode recovery reserve and storage-retry handling. This is logical admission, not a filesystem quota or protection from unrelated host writers. Reserve sizing on real devices remains unvalidated; tiny built-in flash is not a supported assumption. |

Do not require Docker Compose or an in-container shell on production devices.
Provide deployment instructions for validated Linux ARM64 combinations.
R3's automatic worker plan can currently exceed the reconciler's 32-worker
limit on large hosts and prevent startup; an explicit worker ceiling avoids
this until the limits are aligned.

## Maintenance-free operation requirements

| ID | Requirement and acceptance criterion | Current assessment | Implementation evidence and remaining work |
| --- | --- | --- | --- |
| M1 | **Recover from routine dependency outages.** `serve` must retain pending work and retry transient network/server and recognized storage-session failures without operator queue resets. Use bounded exponential backoff/jitter, honor `Retry-After`, support secret-file replacement and keep cancellation responsive. | **implemented** | [`internal/controller/recovery.go`](../internal/controller/recovery.go), [`cmd/ncsync/loop.go`](../cmd/ncsync/loop.go) and [`runtime.go`](../cmd/ncsync/runtime.go) implement these mechanisms. A failed storage-session close exits for delayed supervisor restart. Revoked credentials still need external replacement; retries cannot repair them. Scheduler/backoff tests cover representative paths, not all outages. |
| M2 | **Restart without routine repair.** Following process interruption, replay durable publication intents before reconciliation and resume eligible verified transfers. Never expose a partial replacement as a completed file or require re-enrollment for an ordinary restart. | **implemented** | [`internal/publisher/`](../internal/publisher/), [`internal/staging/`](../internal/staging/) and startup replay in [`runtime.go`](../cmd/ncsync/runtime.go) provide the mechanism; [`storage_linux_test.go`](../cmd/ncsync/storage_linux_test.go) covers representative publication/restart behavior. This assumes working storage durability primitives; arbitrary power-loss/device behavior needs platform testing, not a universal guarantee. |
| M3 | **Reclaim garbage without scheduled restarts.** Bounded maintenance must eventually reclaim aged, provably abandoned staging/checkpoints/scans and completed publication artifacts created both before and during the running process, while preserving live owners, unfinished intents and unknown names. Reuse SQLite free space without manual vacuuming. | **need small improvement to achieve** | [`internal/maintenance/reclaimer.go`](../internal/maintenance/reclaimer.go) persists bounded cleanup cursors; runtime also performs incremental vacuum. However, `openEngine` fixes the seven-day age cutoff at startup, so artifacts created later never age into eligibility in that session. Add safe advancing eligibility that still protects active scans/owners, with time-advance and live-owner regression tests. |
| M4 | **Fail safely when automatic recovery is unsafe.** Corrupt/unsupported state, changed source/storage identity or incomplete remote observations must not trigger silent reinitialization, unsafe deletion or adoption of unproven data. Preserve evidence and explain when intervention is required. | **implemented** | [`internal/volume/`](../internal/volume/), [`internal/state/`](../internal/state/), [`internal/reconcile/`](../internal/reconcile/) and [`internal/publisher/`](../internal/publisher/) enforce identity, ownership, observation completeness and publication boundaries. No automatic state rebuild exists. Complete disappearance of all state can be indistinguishable from first use; physical backing and indistinguishable clones are outside the directory-storage guarantee. |
| M5 | **Bounded, actionable diagnostics.** Expose local machine-readable status that distinguishes reconciliation from audit coverage, blocked/failing work, stalled workers and deliberate external waits. Bound and redact application logging; require bounded host log retention instead of writing unlimited application log files. | **implemented** | [`cmd/ncsync/runtime.go`](../cmd/ncsync/runtime.go) and [`internal/diagnostics/`](../internal/diagnostics/) implement bounded status/worker tracking and rate/queue/message-limited logging; diagnostics tests cover waits and redaction. The root README requires host log retention. External alert delivery is an operator integration, not an embedded monitoring stack. |
| M6 | **Predictable, data-preserving upgrades.** Publish versioned images and a state/config compatibility policy. Supported upgrade paths must preserve enrollment, pending work and owned content without manual SQL or re-enrollment; refuse unsupported versions before mutation. For schema changes, provide a tested migration and recovery/rollback procedure, not automatic image self-updates. | **require research and development** | [`internal/state/repository.go`](../internal/state/repository.go) supports only the current schema; [`internal/config/`](../internal/config/) validates a strict current configuration. There is no state migration/rebuild API or demonstrated interrupted-upgrade recovery path. Persistence compatibility and migration require design and fault testing; an unsupported downgrade must not be presented as safe rollback. |
| M7 | **Simple supervised deployment.** After provisioning/enrollment, run a single non-root service container with persistent state, read-only configuration/secrets, no privileged mode and no production sidecars. Provide a tested Linux ARM64 boot/restart/shutdown recipe, including the three resource profiles, stop grace, delayed retries and log retention. | **need small improvement to achieve** | [`Dockerfile`](../Dockerfile) and the [README](../README.md) already supply a shell-free non-root image and hardened Docker/systemd examples. The examples explicitly lack boot-test evidence and complete profile recipes. Test the Linux supervision recipe and document the validated settings; uncapped memory remains dependent on R2. |
| M8 | **Demonstrate unattended stability and flash-conscious operation.** Pass a seven-day soak in each of the three required profiles with file churn, an outage, process restarts and storage exhaustion/recovery; no manual cleanup, lost acknowledged publication or OOM. Record memory/descriptors, backlog, reclaimed artifacts and storage writes over time; unexplained growth must be investigated before release. | **require research and development** | Bounded queues, durable work, audits and maintenance are foundations, not soak evidence. Existing unit/Linux integration tests and ARM64 CI do not establish week-long stability in the three profiles or flash-write cost. Add a reproducible soak/fault harness and measure metadata/checkpoint write amplification before setting device-specific endurance claims. Never reduce required durability barriers solely to improve the write metric. |

## Acceptance and priorities

The tables assess individual mechanisms; platform and maintenance-free release
claims additionally require R1, R2 and M8 evidence. Keep a reproducible record of
image digest, device/OS/kernel, filesystem/storage, limits, fixture, duration and
measurements. A host-only unit test or cross-build cannot substitute for this.
Register new functional/performance/soak scenarios in the ordered
[integration test plan](integration.md) when implementing them; this requirements
change does not add or claim to have run those scenarios.

Representative regression coverage for the implemented mechanisms is:

| Requirement | Tests |
| --- | --- |
| R3 | `internal/resource/admission_test.go`: bounded limits, invalid reservations and cancellation. |
| R5 | `internal/transfer/resume_test.go`: checkpoint eligibility and range validation; `cmd/ncsync/storage_linux_test.go`: verified restart and unchanged/changed observations. |
| R6 | `internal/resource/admission_test.go`: shared aggregate/audit budget and read-ahead limits. |
| R8 | `internal/staging/capacity_test.go` and `cmd/ncsync/storage_linux_test.go`: headroom, preserved mirror/work and subsequent admission. |
| M1 | `internal/controller/recovery_test.go`, `cmd/ncsync/loop_test.go`, `internal/dav/requirements_test.go`: retries, server delays and secret replacement. |
| M2 | `internal/publisher/replay_test.go`, `cmd/ncsync/storage_linux_test.go`: replay gating and checkpoint restart. |
| M4 | `internal/dav/requirements_test.go`, `cmd/ncsync/storage_linux_test.go`: incomplete listings, lost state and storage identity changes. |
| M5 | `internal/diagnostics/diagnostics_test.go`: wait/stall classification and bounded, redacted logs. |

These tests exercise representative boundaries, not every guarantee, crash
point, transport integration or target-platform failure. The Compose functional
suite is limited to the scenarios documented in [integration testing](integration.md);
hardware acceptance evidence remains outstanding.

First close the bounded gaps (configurable pacing, runnable profile examples,
moving cleanup eligibility and tested supervision). Then implement uncapped
memory planning, establish the three resource envelopes on ARM64, measure
effective scaling and sustained operation, and design state upgrades. Do not
promise operation below 256 MiB, zero network traffic, zero storage wear or
recovery from every corruption: none is currently demonstrated or necessary
for the scoped goals.
