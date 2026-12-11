# Minimal publisher recovery and push logging correction

## Why

A publication error can leave the current engine blocked while ordinary retries continue downloading, and retry/maintenance cleanup can remove staging evidence needed by unfinished publication intents. Users need safe automatic recovery from temporary failures, not a new recovery framework or more telemetry.

The inspected clean source HEAD remains `0505a66a4c929a21e258d2ba323c50e81d7f0019`. These code defects do not establish the cause of the production observations or evidence of data loss, corruption or disk exhaustion.

## What Changes

- **Essential correctness patch:** identify the first publisher error requiring replay; stop dispatch, cancel and drain that reconciliation pass, retaining the recovery cause even when another item failed first.
- Route that result and background publication failures through the **existing** joined-worker, checked-close, engine-reopen and startup-replay lifecycle, retaining complete joined causes even when maintenance cancels the session before recovery bookkeeping finishes.
- Fence recovery-invalidated live status at the storage-session boundary so post-pass, controller and delayed refreshes cannot republish readiness before replacement; keep ordinary transient unavailability recoverable.
- Keep staged artifacts live across publication and prevent explicit discard/aged checkpoint cleanup from relinquishing unfinished-intent ownership.
- Add focused unit and Linux production-wiring/restart tests, including concurrent transfers, retained intent artifacts and payload-request counts.
- **Independent small logging patch:** add push component and authentication recovery events, preserve finite classes including deadlines, and use the already-supported retry field. Keep existing component/level suppression.
- Test existing permit/deadline/bandwidth semantics without redesigning them, including a real listener admission timeout through the production logger; document staging mtime and reconnect-hint limits.

This replaces the original 18-task approach. It removes the new runtime recovery coordinator/adapters, completed-checkpoint publication-retry branch, per-publication remote metadata requests, new checkpoint-query API, progress counters, watchdog changes, retry-policy redesign and class-dimensional suppression.

The complete production-path audit is in `recovery-audit.md`, with assertions and
limits rather than checkbox-based proof. Reopen T01/T04/T05/T06/T17 without
resetting attempts; separate session-status fencing (T31) from outcome retention
(T29), and retain T15 as a completed prerequisite receipt. Structural validation
does not constitute semantic approval or verified implementation.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `storage`: preserve live and unfinished-intent staging ownership during publication and cleanup.
- `operations`: recover a publisher-blocked session automatically and correctly attribute/reset push warning episodes.

Integration and resource behavior remain unchanged; their timeout/admission checks are regression tests, not new capability requirements.

## Impact

Small edits to existing publisher, reconciliation, state/staging, transfer and runtime functions; a separately reviewable push/logging patch; tests and affected guides. No new public API, service, configuration, dependency, schema, intent/checkpoint encoding or production test hook.

Completed-checkpoint reuse is deliberately deferred. A failure before creating an intent may cause a safe redownload after reopening; a durable unfinished intent is replayed instead. The essential guarantee is **no repeated transfer attempts against an already-blocked engine**, not zero retransmission after every failure.
