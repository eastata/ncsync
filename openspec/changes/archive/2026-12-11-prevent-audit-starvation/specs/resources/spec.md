# Resources Spec Delta

## MODIFIED Requirements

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

## ADDED Requirements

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
