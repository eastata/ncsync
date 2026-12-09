# Storage delta

## ADDED Requirements

### Requirement: Durable reconciliation success evidence
The repository SHALL persist one mirror-wide last-success timestamp, initially
unknown, without per-file metric state. Recording success SHALL atomically check
completion blockers and update the timestamp under existing durability rules.
Malformed or missing required state SHALL be an error, not implicit success.

#### Scenario: Fresh repository
- **WHEN** schema-10 state is created
- **THEN** its success record is present but unknown, without changing enrollment or existing content ownership.

#### Scenario: Transactional local completion
- **WHEN** reconciliation requests success recording
- **THEN** one transaction checks all durable work, absence candidates, excluded work, unfinished intents, and audit repairs before updating; a concurrent repair enqueue is ordered before or after that transaction.

#### Scenario: Reopen and failure
- **WHEN** recording succeeds and the repository closes and reopens
- **THEN** the same timestamp is returned; write, sync, commit, and close failures remain observable rather than being reported as durable success.

#### Scenario: Error with visible candidate
- **WHEN** a correctness-relevant VFS error is surfaced after SQLite has made the candidate timestamp queryable
- **THEN** recording returns false/error with the error identity retained; a successful subsequent query in that repository is not proof of a successful record, and normal checked close/reopen and recovery establish the usable saved value without corrective writes.

### Requirement: Bounded supported schema upgrade
Writable opening SHALL support only valid schema 9 to schema 10 upgrade after
application, enrollment/source identity, and prior-schema validation. The
singleton addition and version advance SHALL commit atomically with unknown
success history. The upgrade SHALL preserve existing records and durability,
and SHALL NOT reinitialize corrupt or unsupported state.

#### Scenario: Matching schema 9
- **WHEN** the verified writer opens supported prior state
- **THEN** a single bounded transaction adds the success singleton and advances to schema 10 while preserving enrollment, work, scans, intents, audit evidence, checkpoints, and mirror ownership.

#### Scenario: Wrong identity or malformed prior schema
- **WHEN** application ID, source/enrollment identity, or required prior schema validation fails
- **THEN** no upgrade mutation occurs and the state is preserved for intervention.

#### Scenario: Upgrade interruption
- **WHEN** the upgrade is interrupted or encounters an injected storage failure
- **THEN** normal SQLite rollback/recovery yields valid schema 9 or complete schema 10, never a mixed accepted schema; unsafe recovery remains blocked.

#### Scenario: Unsupported version
- **WHEN** state has another version or is unversioned nonempty state
- **THEN** the service refuses it without attempting this upgrade or clearing state.

### Requirement: Read-only previous-schema inspection
Offline status SHALL inspect valid schema 9 without upgrade, reporting unknown
success age, and SHALL inspect schema 10 using its validated singleton.
Existing refusal of recovery artifacts SHALL remain. Inspection SHALL NOT
initialize, recover journals, or acquire writable SQLite handles.

#### Scenario: Inspect before upgrade
- **WHEN** offline status reads clean valid schema-9 state
- **THEN** it returns null age and existing diagnostic fields with unchanged repository bytes and schema version.

#### Scenario: Missing current singleton
- **WHEN** a schema-10 repository lacks its required success singleton or contains invalid timestamp data
- **THEN** opening or reading reports malformed state rather than treating it as unknown legitimate history.

### Requirement: Upgrade recovery and downgrade boundary
Upgrade guidance SHALL require clean shutdown and a coherent backup of the
whole allocation before first writable opening with the new binary. Downgrade
SHALL require restoring that backup while stopped; an old binary SHALL NOT be
presented as safe against upgraded state. No automatic backup or downgrade API
SHALL be implied.

#### Scenario: Operator needs rollback
- **WHEN** an upgraded installation needs the old binary
- **THEN** guidance preserves current evidence and explains whole-allocation backup restoration and possible loss of post-backup progress, not manual SQL or re-enrollment.
