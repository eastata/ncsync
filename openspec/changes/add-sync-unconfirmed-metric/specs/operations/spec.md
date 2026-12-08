## ADDED Requirements

### Requirement: Synchronization confirmation age
Status SHALL expose `sync_unconfirmed_seconds` as a nonnegative integer measuring
time without confirmed reconciliation, not transfer duration, replication lag or
byte-audit coverage. Zero SHALL require completed reconciliation, a live
authenticated push connection and no subsequent invalidation. Otherwise age SHALL
increase from the saved anchor, rounded up with a minimum of one second.

#### Scenario: Live push maintains confirmation
- **WHEN** reconciliation completes successfully with no saved work, deletion confirmations or excluded scopes, and no newer notification or connection interruption exists
- **THEN** a live authenticated push connection permits zero until confirmation is invalidated.

#### Scenario: Polling without push
- **WHEN** a complete reconciliation succeeds without an authenticated push connection
- **THEN** its completion becomes the age anchor and subsequent status reads report increasing age until the next successful complete reconciliation.
- **AND** ordinary one-minute polling produces approximately a 0–60 second cycle, with the minimum-one rounding rule and no maximum completion-time guarantee.

#### Scenario: A newer event prevents confirmation
- **WHEN** a notification or connection interruption occurs during a reconciliation pass
- **THEN** completion of that older pass does not reset the anchor or report zero; a subsequent successful complete pass is required.

#### Scenario: Event arrives during confirmation persistence
- **WHEN** a recognized push notification is registered while an older pass's confirmation write is in progress, and a live status read follows that registration
- **THEN** the read cannot report zero even if it overtakes the event callback, and the live anchor remains based on the earlier uncertainty interval.
- **AND** once the event invalidation is durably saved, reopening retains that earlier anchor; a crash before the corrective save cannot establish durability of the overlapping event.

### Requirement: Durable uncertainty interval
The first invalidation of live confirmation SHALL save its event timestamp.
Further invalidations, incomplete passes, probes and restarts SHALL preserve the
existing uncertainty anchor until a successful complete reconciliation, except
when a crash precedes the corrective save described below. When confirmation
was already aging, invalidation SHALL retain that older anchor.
First use SHALL start at repository initialization. Offline reads SHALL not
renew confirmation or report live-push zero.

#### Scenario: Multiple notifications and restart
- **WHEN** one push invalidates a confirmed mirror and more pushes or restarts occur before complete reconciliation
- **THEN** elapsed time remains based on the first invalidation, including downtime.
- **AND** this assumes any corrective save for an event overlapping a confirmation write has committed before the restart.

#### Scenario: Remote connection fails
- **WHEN** push disconnects or a remote operation detects loss of reachability
- **THEN** confirmation is invalidated and age keeps increasing through the outage.
- **AND** reconnection or a successful dependency probe alone does not reset it.

#### Scenario: Initial synchronization
- **WHEN** a new repository has not yet completed reconciliation
- **THEN** age increases from its initialization timestamp through failures and restarts.

#### Scenario: Stopped service or restart from a clean record
- **WHEN** a stopped or newly restarted process reads a previously confirmed repository
- **THEN** it ages from the last saved successful confirmation until a new complete reconciliation; it does not assume push covered process downtime.

### Requirement: Confirmation respects incomplete work
Confirmation SHALL require a successful reconciliation with no unresolved work,
pending deletion confirmations, excluded scopes or unfinished publication.
Independent routine byte-audit completion SHALL not be required. Known damage
that queues a repair SHALL invalidate confirmation. Status SHALL explain this
distinction and SHALL not present any observation as an atomic remote snapshot.

#### Scenario: Content audits are pending
- **WHEN** reconciliation is complete but an independent audit has not finished
- **THEN** audit coverage alone does not prevent confirmation and remains separately reported.

#### Scenario: Audit discovers damage
- **WHEN** an audit identifies content requiring repair
- **THEN** live confirmation is invalidated before repair work is queued and cannot be renewed until reconciliation completes that work.

#### Scenario: Incomplete or failed work
- **WHEN** a pass fails, is canceled, leaves a deletion hold or excluded scope, or cannot durably save confirmation
- **THEN** it does not renew confirmation or expose a false zero.

### Requirement: Low-overhead confirmation reporting
The metric SHALL reuse existing scheduling and durable state, without new
periodic work, network requests or per-file metric records. Repeated events in
one uncertainty interval SHALL not require repeated durable metric writes.
Elapsed time SHALL be computed on status reads without writes. User guides SHALL
document the field, rounding, push/polling distinction and recovery limitations.

#### Scenario: A noisy push stream or frequent monitoring
- **WHEN** many notifications arrive during one unresolved interval or status is read frequently
- **THEN** the original anchor is retained without per-notification durable metric writes or per-read writes.

#### Scenario: The system clock moves backward
- **WHEN** a saved anchor lies in the future relative to the current clock
- **THEN** unconfirmed status remains positive rather than negative or a false zero, and documentation explains that cross-restart age depends on the host wall clock.

## MODIFIED Requirements

### Requirement: Refuse unsupported state (M6)
The service SHALL refuse unsupported repository state before mutation rather
than silently reinitializing it. It SHALL support only the current schema and
the explicitly tested atomic schema-9-to-10 forward upgrade. This exception
SHALL NOT provide a general migration, downgrade or rebuild API.

#### Scenario: Unsupported version
- **WHEN** an unsupported state version is encountered
- **THEN** the service refuses it before mutation rather than presenting an unsupported downgrade as safe rollback.

#### Scenario: Supported existing installation
- **WHEN** a writable synchronization command opens a valid identity-matching schema-9 repository
- **THEN** it upgrades transactionally to schema 10, preserves existing durable work and content evidence, and initializes the new metric without inventing historical confirmation.
