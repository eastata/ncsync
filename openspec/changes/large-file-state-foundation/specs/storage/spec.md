## ADDED Requirements

### Requirement: Transactional large-file policy repository
Allocation-scoped restriction, ignored observations, checked summaries and pending diagnostic transitions SHALL commit consistently with matching work retirement. Bounded classification, explicit reset/requeue and inspection pages SHALL retain generation, observation and dataset-revision identity across restart. Production activation SHALL remain unwired until publication is fenced.

#### Scenario: Stale observation or page
- **WHEN** an ignore, classification, reset page or inspection cursor races newer observation, generation or dataset revision
- **THEN** it cannot retire newer work or falsely complete a mixed listing; pending progress remains restart-safe and stale inspection explicitly requires restart.

#### Scenario: Saturated summary and removal
- **WHEN** ignored known bytes saturate and a row is removed
- **THEN** the summary retains explicit conservative overflow until bounded revision-consistent recomputation completes, without overflow or treating unknown sizes as exact zero.

#### Scenario: Diagnostic survives removal
- **WHEN** a current ignored row changes or disappears before its diagnostic is acknowledged
- **THEN** its pending transition retains sufficient identity for later delivery, and only confirmed delivery progress permits pruning.

## MODIFIED Requirements

### Requirement: Bounded supported schema upgrade
Writable opening SHALL support valid schema 9 or 10 to schema 11 upgrade only after application, enrollment/source identity and exact prior-schema validation. Additions and version advance SHALL commit atomically, preserving all existing records and durability. Initial restriction SHALL be normal, not inferred from old oversized retries; schema-9 success history SHALL initialize unknown.

#### Scenario: Matching schema 9
- **WHEN** the verified writer opens supported prior schema-9 state
- **THEN** one transaction adds success and restriction state and advances to schema 11 while preserving enrollment, work, scans, intents, audit evidence, checkpoints and mirror ownership.

#### Scenario: Matching schema 10
- **WHEN** the verified writer opens valid schema-10 state
- **THEN** one transaction adds restriction state, preserves the saved success timestamp and all existing records, and advances to schema 11.

#### Scenario: Wrong identity or malformed prior schema
- **WHEN** application ID, source/enrollment identity or required prior-schema validation fails
- **THEN** no upgrade mutation occurs and the state is preserved for intervention.

#### Scenario: Upgrade interruption
- **WHEN** the upgrade is interrupted or encounters an injected storage failure
- **THEN** normal SQLite rollback/recovery yields the valid prior schema or complete schema 11, never a mixed accepted schema; unsafe recovery remains blocked.

#### Scenario: Unsupported version
- **WHEN** state has another version or is unversioned nonempty state
- **THEN** the service refuses it without attempting this upgrade or clearing state.

### Requirement: Read-only previous-schema inspection
Offline status SHALL inspect valid schema 9, 10 and 11 without upgrade. Schema 9 SHALL report unknown success age; schemas 9/10 SHALL report no restriction recorded by that format, not proven host capability. Existing refusal of recovery artifacts SHALL remain. Inspection SHALL NOT initialize, recover journals or acquire writable SQLite handles.

#### Scenario: Inspect before upgrade
- **WHEN** offline status reads clean valid schema-9 or schema-10 state
- **THEN** it returns existing fields and compatible normal-mode defaults with unchanged bytes/schema, using null age for schema 9 and saved history for schema 10.

#### Scenario: Missing current singleton
- **WHEN** a schema-11 repository lacks required success or restriction state or contains malformed values
- **THEN** opening or reading reports malformed state rather than treating it as legitimate unknown history or normal mode.
