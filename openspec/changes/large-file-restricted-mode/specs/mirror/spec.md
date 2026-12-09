## ADDED Requirements

### Requirement: Default large-file eligibility
Files larger than 4 GiB SHALL be eligible without opt-in, subject to representational, protocol, actual storage and configured resource constraints, not an arbitrary object-size cap. Existing size-cap retries SHALL become ordinary eligible work after upgrade without implying host incapability.

#### Scenario: Incident-sized observation
- **WHEN** a supported source reports a 41,690,460,664-byte file and adequate storage is available
- **THEN** ordinary synchronization can transfer, verify and publish it without large-file configuration.

#### Scenario: Old unfinished work
- **WHEN** a valid 0.0.1 allocation is upgraded with oversized content retries
- **THEN** enrollment, local content and pending work survive and those retries are eligible by default.

### Requirement: Non-destructive size restriction
An active allocation/source restriction SHALL ignore only content strictly above 4,294,967,296 bytes. Ignoring SHALL retain remote presence, durable identity and existing valid local content without publishing an ignored replacement. Encryption and other exclusions SHALL remain distinct.

#### Scenario: Threshold boundary
- **WHEN** restricted synchronization observes files of 4 GiB minus one byte, exactly 4 GiB and 4 GiB plus one byte
- **THEN** only the last is ignored by size policy.

#### Scenario: Changed oversized replacement
- **WHEN** a published file has a new oversized remote version while restriction is active
- **THEN** the existing local version is retained and the replacement remains explicitly unmirrored, not silently adopted or deleted.

#### Scenario: Unknown length
- **WHEN** an unknown-length restricted transfer receives its first byte beyond the threshold
- **THEN** it stops without publishing, records a known lower bound rather than an invented exact size and does not immediately redownload that unchanged observation.

### Requirement: Restricted discovery and lifecycle
Restriction SHALL NOT stop polling, push processing, full enumeration or eligible file work. Ignored observations SHALL track source-relative path, version and size evidence. Shrink to the threshold or below SHALL restore eligibility; rename, type change and removal SHALL use validated observations and normal deletion safeguards.

#### Scenario: Mixed descendants
- **WHEN** ignored oversized descendants coexist with eligible files and parent checks
- **THEN** supported work and applicable parent checks finish without endless ignored-item retries, while complete mirror coverage remains false.

#### Scenario: Shrink and rename
- **WHEN** a complete observation reports an ignored file shrunk to an eligible size or renamed
- **THEN** the smaller version is queued or the new path is classified independently, preserving the old path until normal absence policy authorizes removal.

#### Scenario: Missing remote observation
- **WHEN** a listing fails or an ignored file is merely skipped for content
- **THEN** neither condition proves remote absence or authorizes deletion.
