# Refactor progress

Updated: 2026-12-02. Active ID: **3.3 — passed local gate**; Stage 2 cumulative
local gate remains passed.
Next eligible user-invoked step: **3.4**. **Stage 1 and Stage 2's local cumulative
gates passed; steps 2.1–2.5 and 3.1–3.3 passed their local gates. Stage 3
cumulative and production acceptance remain open.**
No production acceptance requirement or operational case has passed from the
tooling/integration foundation.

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
| 3.3 | passed | [Journaled publisher and replay handoff](refactor-step-3.3.md) |
| 3.4 | pending | Migration and safe index rebuild; cumulative gate 3 |
| 4.1 | pending | Complete validated streaming DAV observations |
| 4.2 | pending | Persistent reconciliation/work generations |
| 4.3 | pending | Version-bound transfers and resume |
| 4.4 | pending | Independent polling, full enumeration and push |
| 4.5 | pending | Confirmed absence and policy invalidation |
| 4.6 | pending | Replacement-engine cutover; cumulative gate 4 |
| 5.1 | pending | Independent local scrub and remote audit |
| 5.2 | pending | Owned artifact reclamation |
| 5.3 | pending | Fairness/resource soak and progress watchdog; cumulative gate 5 |
| 6.1 | pending | Target images |
| 6.2 | pending | Supervisor packages, storage and boot/restart recipes |
| 6.3 | pending | Full-volume performance evidence |
| 6.4 | pending | Actual-device failure/recovery evidence |
| 6.5 | pending | Evidence review and release documentation; cumulative gate 6 |

## Acceptance evidence

The [ownership/evidence map](refactor-evidence.md) contains all **35 requirement
IDs and 64 operational-review case IDs**, assigned owning steps, required checks
and environments. All production evidence is **pending**. Existing PoC tests are
inventoried in the [1.1 record](refactor-step-1.1.md#test-inventory); they are
regressions, not production acceptance passes. Final release evidence is owned by
6.5, with actual-device validation in 6.4 and scale measurements in 6.3.

## Current handoff

See the [step 3.3 handoff](refactor-step-3.3.md) for publisher/replay contracts
and local validation; see [3.2](refactor-step-3.2.md) for private staging and
aggregate capacity accounting. Steps 3.1–3.3 passed their local gates. The Stage
3 cumulative gate has not run; 3.4 is next eligible only when explicitly invoked
by the user. The repository, staging manager and publisher remain disconnected
from production traffic, and target-filesystem, device, full-volume and power-loss
acceptance remains pending under its mapped owners.
The CLI runtime and real-Nextcloud mirroring smoke remain paused during the staged
replacement.
