# Proposal

> **ABANDONED — DO NOT IMPLEMENT OR RESUME.** The user canceled this approach.
> This directory is a historical record, not an active requirement or dependency.
> See `../../records/large-file-failed-approach/README.md` for the decision and
> `../../replanning/large-file-support/requirements.md` for the replacement brief.

## Why

The confirmed 0.0.1 incident left 56 files above 4,294,967,296 bytes and nine directory checks unfinished because ncsync rejects those files before transfer, not because the ext4 allocation lacks space or large-file support. Permanent retries and lossy diagnostics turn a documented old product limit into an opaque, permanently degraded service.

## What Changes

- Enable large objects by default, including 41,690,460,664 bytes (about 38.83 GiB, or 41.69 decimal GB), without substituting another arbitrary object ceiling.
- Separate object representability, bounded streaming/admission, actual storage capacity and maintenance batch budgets.
- Introduce durable, allocation/source-scoped restricted mode only on confirmed applicable large-file capability evidence. While restricted, ignore files strictly above 4 GiB, retain truthful incomplete coverage and continue eligible discovery, publication, audits and maintenance.
- Add explicit operator recovery, durable ignored observations and paginated diagnostics; preserve valid local replacements and deletion safeguards.
- Integrate the prerequisite's repaired finite diagnostics, including durable ignored-file sink delivery and runtime lifecycle.
- Depend on the separately planned `large-file-state-foundation`: **BREAKING persisted-format boundary** schema 11 with validated schema 9/10 upgrades, bounded repository contracts and finite logging fixes. That prerequisite owns format/SQL/logging implementation and upgrade/rollback instructions; this change owns runtime integration. No re-enrollment or queue deletion.
- Extend bounded status with explicit restriction and eligible-work fields; `sync-once` remains exit 3 for incomplete reconciliation, including ignored content.

## Capabilities

### New Capabilities

None; extend the existing ownership boundaries.

### Modified Capabilities

- `mirror`: default large-file eligibility and non-destructive ignored-content semantics.
- `resources`: size-independent staging admission, fair service and large-file auditing.
- `storage`: runtime activation/publication fence and reclamation progress on the prerequisite's schema-11 repository.
- `operations`: explicit restriction lifecycle, truthful status/completion and actionable bounded diagnostics.
- `engineering`: extend the single ordered functional test plan with mixed-size restriction/recovery scenarios.

## Impact

Transfer, staging, resource admission, audits, maintenance, reconciliation, state, publisher and runtime/CLI diagnostics; focused host and Linux storage tests, disposable Compose tests and a separate realistic Linux ARM64 verification procedure. Public behavior/status/CLI/troubleshooting/upgrade guides and release notes change. No new remote writes, root requirement, large allocation probe, encryption behavior, deletion-policy redesign, self-update, general database repair or workflow-control changes.

Implementation is not authorized by this proposal. Detailed architecture, acceptance matrix, task interfaces and final checks are in `design.md` and `tasks.md`.

## Staging after rejected review

No requested behavior is dropped. `large-file-state-foundation` has its own
proposal/specs/design/16 bounded tasks, review, implementation and validation.
This dependent change has 20 bounded tasks and may not apply until the prerequisite
is implemented, verified and archived. Refresh permanent-dependency fingerprints
and concrete interfaces and obtain current review then; neither plan report
authorizes either implementation.
