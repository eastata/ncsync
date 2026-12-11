# Proposal

## Why

Continuous reconciliation cancels active audits every minute, but interrupted
files restart from zero. An otherwise healthy file requiring longer than an
idle interval can therefore prevent audit progress indefinitely.

## What Changes

- Pause admission of new audit items during reconciliation without canceling an
  item already admitted; retain shutdown and storage-recovery cancellation.
- Make continuous audit batches single-entry so the admission boundary is a file
  boundary. Retain the current per-tick entry budget by checking admission
  between successive single-entry batches, rather than reducing small-file
  throughput to one entry per minute.
- Preserve shared resource/bandwidth limits, durable per-item cursors, ordinary
  validated repair and existing `sync-once` batch behavior.
- Document that an active remote audit can delay reconciliation when request or
  connection capacity is exhausted, and explain the existing reconciliation-age
  signal without adding metrics or automatic alerts.
- Add deterministic cancellation, repeated-poll, progress and recovery
  regressions, including guarded-storage audit overlap with replacement/removal.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `resources`: refine background-integrity priority to pause between files,
  allowing an active file to finish across routine reconciliation polls.

## Impact

Small runtime/gate changes in `cmd/ncsync/`, focused host tests using the real
auditor with in-process fixtures, Linux guarded-storage overlap tests, and updates to affected public guides. No
new dependency, configuration, state format, audit-resume protocol or scheduler.
The architecture component map's current cancellation description must be
reconciled during final spec synchronization.

Non-goals: explaining the production stall at 70 entries; changing
`local_scrub_coverage` or other coverage/age semantics; guaranteed audit
deadlines; immediate preemption of an active file; changing polling intervals.
