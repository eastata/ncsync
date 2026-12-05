# Refactor progress

**Archived:** The refactoring is closed; the following is a historical snapshot,
not an active handoff or a claim that unperformed checks passed.

Updated: 2026-12-03. Active ID: **none; Step 5.3 passed, next eligible ID 6.1**.
The rebuild-inclusive Step 5.3 soak passes against disposable real Nextcloud in
Linux/arm64 256-MiB, 1-GiB and 2-GiB profiles. It quiesces the engine, rebuilds
the index from recursively enumerated source observations, confirms rebuilt rows
remain unowned, and verifies discovery, publication, audits and reclamation recover
without queue growth. **Stages 1–5 cumulative local gates passed.** Steps 4.4, 4.6,
5.1, 5.2 and 5.3 have disposable real-Nextcloud checks. Step 4.3's multi-hour
slow-transfer soak was explicitly waived by the user; no soak result is claimed.
Stage 6 and production acceptance requirements and operational cases remain pending.

Follow the [session rules](refactoring-plan.md#session-scope--mandatory).
Only the user may invoke a successor; this record does not authorize execution.

## Execution summary

| ID | Status | Evidence / owning deliverable |
| --- | --- | --- |
| 1.1 | passed | [Baseline, pinned clean checks and handoff](refactor-step-1.1.md) |
| 1.2 | passed | [Contracts and decision](refactor-step-1.2.md); [routine churn](refactor-step-1.2-churn.md); [generation/rebuild/migration](refactor-step-1.2-generation.md) |
| 1.3 | passed | [Isolated Nextcloud stack, push/poll/restart smoke and cumulative gate 1](refactor-step-1.3.md) |
| 2.1 | passed | [Configuration generations and explicit commands](refactor-step-2.1.md) |
| 2.2 | passed | [Volume identity, enrollment, locking and confinement handoff](refactor-step-2.2.md) |
| 2.3 | passed | [Controller, retry policy and dependency recovery](refactor-step-2.3.md) |
| 2.4 | passed | [Shared resource admission](refactor-step-2.4.md) |
| 2.5 | passed | [Status, bounded diagnostics and cumulative local gate 2](refactor-step-2.5.md) |
| 3.1 | passed | [Transactional bounded repository and handoff](refactor-step-3.1.md) |
| 3.2 | passed | [Private staging, checkpoint ownership, aggregate reservations and handoff](refactor-step-3.2.md) |
| 3.3 | passed (reopened ownership recovery follow-up) | [Journaled publisher, replay and rebuild recovery handoff](refactor-step-3.3.md) |
| 3.4 | passed | [Migration, compaction, safe rebuild and cumulative local gate 3](refactor-step-3.4.md) |
| 4.1 | passed | [Bounded streaming DAV observations and handoff](refactor-step-4.1.md) |
| 4.2 | passed local recovery follow-up; exercised through 5.3 rebuild soak | [Persistent bounded reconciliation and recovery handoff](refactor-step-4.2.md) |
| 4.3 | passed | [Version-bound transfers, schema-v3 metadata; user waived multi-hour soak](refactor-step-4.3.md) |
| 4.4 | passed | [Independent polling, forced full enumeration, real-Nextcloud push/poll check and handoff](refactor-step-4.4.md) |
| 4.5 | passed | [Persisted absence confirmation, policy holds, restart/clock safety and handoff](refactor-step-4.5.md) |
| 4.6 | passed | [Guarded engine cutover, real-Nextcloud restart/resume and cumulative gate 4](refactor-step-4.6.md) |
| 5.1 | passed | [Independent local scrub, remote byte audit, real-Nextcloud repair and handoff](refactor-step-5.1.md) |
| 5.2 | passed | [Bounded owned-artifact and abandoned-checkpoint reclamation, schema-v7 migration, pressure/recovery tests and handoff](refactor-step-5.2.md) |
| 5.3 | passed | [Rebuild-inclusive mixed-work outage/recovery soak and cumulative gate 5](refactor-step-5.3.md) |
| 6.1 | pending | Linux arm64 image and OCI metadata |
| 6.2 | pending | Docker deployment and systemd unit recipe |
| 6.3 | pending | Bounded resource/performance evidence |
| 6.4 | pending | Simulated failure/recovery evidence |
| 6.5 | pending | Evidence review and release documentation; cumulative gate 6 |

## Acceptance evidence

The [ownership/evidence map](refactor-evidence.md) contains all **35 requirement
IDs and 64 operational-review case IDs**, assigned owning steps, required checks
and environments. All production evidence is **pending**. Existing PoC tests are
inventoried in the [1.1 record](refactor-step-1.1.md#test-inventory); they are
regressions, not production acceptance passes. Final release evidence is owned by
6.5, with simulated-failure validation in 6.4 and bounded measurements in 6.3.
Physical-device, full-envelope and long-run evidence are waived for this milestone
and must remain explicitly unverified.

## Current handoff

The [Step 3.3 handoff](refactor-step-3.3.md#rebuilt-observation-recovery) records
the repaired publisher contract and local crash/restart evidence. The [Step 4.2
handoff](refactor-step-4.2.md#source-rebuild-recovery-prerequisite) records durable
queue repair and the focused unchanged-observation path through nested reconciliation
and publisher recovery. Step 5.3 then passed the rebuild-inclusive three-profile
real-Nextcloud soak and Stage 5 cumulative local gate. The current workspace's
revalidation and detailed gate handoff are recorded in the [Cumulative Gate 5
section](refactor-step-5.3.md#cumulative-gate-5-revalidation-2026-12-03).
**6.1 is eligible but has not been invoked; stop here.** The [step 5.2 handoff](refactor-step-5.2.md)
records bounded reclamation contracts and disposable integration evidence; the
[step 5.1 handoff](refactor-step-5.1.md)
records independent audit contracts, schema-v6 migration, repair/replay and local
plus real-Nextcloud evidence. The previous
[4.6 handoff](refactor-step-4.6.md) records engine contracts, cutover,
real-Nextcloud resume/status and cumulative Stage 4 evidence. The previous
[4.4 handoff](refactor-step-4.4.md) records independent polling, forced
enumeration, and local plus real-Nextcloud evidence. The previous
[4.3 handoff](refactor-step-4.3.md) records transfer contracts, schema migration,
tests and the user's soak waiver. For persistent work, scan and post-child-check
contracts see the [step 4.2 handoff](refactor-step-4.2.md); for the streaming DAV parser see
[4.1](refactor-step-4.1.md). For Stage 3 migration/rebuild and publisher replay,
see [3.4](refactor-step-3.4.md) and [3.3](refactor-step-3.3.md); see [3.2](refactor-step-3.2.md)
for private staging and aggregate capacity accounting. The repository, staging
manager, publisher and replacement engine are connected to the primary CLI.
Scoped content-audit, Linux filesystem and simulated recovery acceptance remain
pending under their mapped owners. Device, full-volume and physical power-loss
behavior remain unverified and are not required to close this scoped milestone.
