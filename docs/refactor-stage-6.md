# Stage 6 — Platform delivery and production acceptance

**Session rule:** run only the selected ID, follow the
[overview](refactoring-plan.md) checks/handoff and **stop** afterward. Gate 5 must
pass before 6.1; each later ID requires its predecessor's local gate. Hardware or
multi-day checks may need repeated sessions of the **same ID**. Do not substitute
developer-machine evidence or start a later step while waiting.

## Context and boundaries

Load measured profiles, unresolved evidence entries, Dockerfile, hardware page and
proposal release-performance/deployment/log-retention sections. Primary ownership:
CAP1–4, CFG5, OBS4 and actual-device closure of all operational cases. Review only
the operational rows applicable to the selected test batch. This stage packages
and verifies delivered behavior; failed engine guarantees become explicit owning-
step repair blockers, not scope for a multi-stage refactor.

## 6.1 — Reproducible Linux images

Produce CGO-free amd64/arm64 images and arm/v7 where supported. Verify clean pinned
dependency builds, target compatibility, non-root/read-only runtime root, no shell
dependency, private trust roots, status/check health commands and persistent volume
layout. Expose only read-only mirror to consumers; keep control private.

**Local validation:** clean multi-architecture builds and applicable target runtime
checks, image permissions/trust/status/stop behavior, standard checks. Cross-build
alone is not ARMv7 runtime acceptance. Record versions/image identities. Handoff
and **stop before 6.2**.

## 6.2 — Actual-supervisor packages and recipes

Supply separate Pi Linux, RouterOS and Home Assistant packages/recipes: independent
mount readiness/identity, permissions, boot startup, delayed restart, graceful stop,
effective memory/CPU allocation, status/health, bounded emitted/retained logs and
expiring debug. Dependency outage must not trigger restart; internal deadlock may.
Compose stays development/integration-only. If a platform needs multiple sessions,
record which platform remains under **6.2**, not a new concurrent stage.

**Local validation:** install/check/start/stop/secret rotation/recreate via each
actual supervisor, including missing mount at startup, boot/restart settings and
log retention/backoff under outage/crash-loop. Validate against supervisor versions;
do not claim unsupported mount/identity guarantees. Standard checks. Handoff and
**stop before 6.3**; unavailable platforms leave this ID blocked.

## 6.3 — Full-envelope performance evidence

Run real-I/O mixed **4 TiB live content including 200,000 small files plus
directories/large files up to exactly 4 GiB**, at **256 MiB/one logical core without
swap**. Include initial/warm/full scan, audit, rebuild/compaction, bulk holds,
capacity pressure and multi-day outage/recovery. Separately validate default 1 GiB,
above-1-GiB demand-filled scaling, automatic multi-core use, explicit ceilings,
unlimited networking and optional aggregate/audit caps. Use the proposal's complete
measurement matrix; fixture generation/sparse data do not replace real I/O.

**Local validation:** report hardware/OS/filesystem, dataset directory count/depth/
name distribution, CPU/hard memory allocation, effective budgets, link rate/latency,
peak charged memory/RSS, threads/goroutines, sockets/requests/descriptors, CPU/I/O,
transfer/scan/recovery durations, coverage ages and emitted/retained logs. No OOM,
ceiling violations or manual recovery. Standard checks for changes. Persist test
batch IDs/results for same-ID resumption; **stop before 6.4**.

## 6.4 — Actual-device interruption and recovery evidence

Test actual target hardware/filesystems through real container/app mappings:
power-cut/reboot, detach/remount/wrong volume, permissions, forced shutdown and
container recreation. Verify no fallback writes, durable complete-object recovery,
fresh verified handles, truthful status and automatic convergence. Uninterruptible
kernel I/O and stopped-host recovery are deployment tests, not promises of Go
cancellation. Track device/filesystem batches under this same ID if work spans
sessions; do not change supported requirements merely to mark the step complete.

**Local validation:** applicable operational-row evidence per claimed platform/
filesystem, with correction followed by bounded recovery without manual application
restart. Corroborate injected durability ordering with physical power tests, memory/
resource/log budgets and boot ordering. Standard checks for delivered changes;
missing hardware evidence remains blocked. Handoff and **stop before 6.5**.

## 6.5 — Final evidence and release documentation

Close every requirement/case with exact evidence references. Publish supported
platform/filesystem/version matrix, measured limits/unsupported combinations,
storage sizing, setup/enrollment/secret rotation, upgrade/rollback and short user
examples. Reconcile current architecture, proposal, vocabulary and README with
delivered behavior. No implicit scope reduction: unmet guarantees block acceptance;
any change to supported requirements needs an explicit user decision.

**Local validation:** documentation-driven setup/enrollment/rotation/upgrade/rollback
works; standard checks, isolated real-Nextcloud suite, clean image checks and all
applicable device/performance evidence are recorded and passing. No unresolved
integrity/identity/durability finding is marked passed.

## Cumulative gate 6 and final stop

Cross-check all stage/step evidence, not just code completion. Every operational
case has automated and applicable device evidence; no untested cross-build/sparse
fixture substitutes for required runtime/full I/O. Retention/backoff covers outage
and crash-loop writes on actual supervisors. Record production acceptance only
after the complete gate passes; otherwise leave it open with precise limitations.
Write final handoff and **stop**. This step does not authorize a commit, push,
release publication or additional implementation.
