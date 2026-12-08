## ADDED Requirements

### Requirement: Durable synchronization confirmation state
The repository SHALL retain bounded mirror-wide confirmation state independently
of scan, staging and maintenance cleanup. Initialization, invalidation and
successful confirmation SHALL use checked durable transactions. A failed write
SHALL never authorize a confirmed status. Reopening state SHALL retain an
unresolved interval's original timestamp.

#### Scenario: Unresolved interval survives reopen
- **WHEN** an invalidation has committed and the repository is closed and reopened
- **THEN** the same uncertainty anchor is available without scanning file entries or reconstructing history.

#### Scenario: Confirmation cannot commit
- **WHEN** a confirmation transaction fails or its durability cannot be established
- **THEN** the runtime retains unconfirmed state, surfaces the failure and does not report a successful reset.

#### Scenario: Event overlaps a confirmation transaction
- **WHEN** a registered event overlaps a committed confirmation transaction
- **THEN** its corrective pending save restores the earlier unresolved anchor, including if the transaction replaced it.
- **AND** if the process crashes before that corrective save, neither the event nor the replaced earlier anchor is guaranteed to survive.

#### Scenario: Maintenance runs
- **WHEN** scan, checkpoint or publication cleanup reclaims obsolete artifacts
- **THEN** mirror-wide confirmation state is retained.

### Requirement: Atomic confirmation-state upgrade
The schema-9-to-10 upgrade SHALL validate repository identity and the complete
supported source schema before mutation. It SHALL atomically add initialized
confirmation state and advance the schema version without rewriting existing
content evidence or work. Read-only inspection SHALL never upgrade state.
Malformed, unsupported or partially initialized state SHALL fail safely.

#### Scenario: Upgrade succeeds
- **WHEN** an existing supported repository is first opened for synchronization
- **THEN** its metric starts from upgrade initialization time as unconfirmed, existing state is preserved, and subsequent opens retain that timestamp until successful reconciliation.

#### Scenario: Upgrade is interrupted
- **WHEN** an upgrade fails before its transaction commits
- **THEN** reopening yields either the valid original schema or the fully upgraded schema after normal journal recovery, not a partially accepted upgrade or replacement index.

#### Scenario: Inspecting an old repository
- **WHEN** offline status encounters schema 9 before a writable upgrade
- **THEN** it reports that synchronization must first open the supported old repository and leaves its bytes unchanged.

#### Scenario: Downgrade is attempted
- **WHEN** an older binary encounters the upgraded repository
- **THEN** its schema-version refusal remains effective; documentation does not recommend deleting state or re-enrolling to bypass it.
