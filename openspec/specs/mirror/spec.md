# Mirror Specification

## Purpose

One-way Nextcloud-to-local replication for many small files, constrained
bandwidth and small always-on devices. It targets Linux ARM64 containers and
maintenance-free routine operation after explicit provisioning.

## Requirements

### Requirement: One-way replication
The service SHALL mirror the selected Nextcloud source to local storage and
SHALL NOT upload local changes. Remote deletion SHALL be disabled by default
and, when enabled, SHALL be subject to the configured confirmation policy.

#### Scenario: Local content changes
- **WHEN** local mirrored content is changed
- **THEN** the service does not upload the change to Nextcloud.

#### Scenario: Remote deletion without opt-in
- **WHEN** a remote item is absent and deletion is disabled
- **THEN** its previously mirrored local content is not removed due to that absence.

### Requirement: Mirror is not historical backup
The service SHALL NOT present its mirror as a versioned or immutable backup:
remote deletion or corruption can propagate. Historical recovery requires an
independent backup mechanism.

#### Scenario: Historical recovery is needed
- **WHEN** a user needs an earlier version after a source change or deletion
- **THEN** recovery requires an independent historical backup.

### Requirement: Incomplete observations do not prove deletion
The service SHALL NOT use incomplete, failed, excluded or inaccessible remote
observations as proof of absence. Encrypted content SHALL NOT be decrypted by
ncsync; already mirrored content in inaccessible scopes SHALL be retained and
coverage SHALL remain incomplete.

#### Scenario: Remote scope is inaccessible
- **WHEN** a listing fails or contains inaccessible encrypted content
- **THEN** that observation does not authorize deletion and affected coverage is incomplete.

### Requirement: Polling remains authoritative for eventual discovery
Optional Client Push notifications SHALL accelerate discovery without replacing
polling or full enumeration. Neither polling nor full enumeration SHALL be
represented as a remote point-in-time snapshot.

#### Scenario: Push notifications are unavailable
- **WHEN** push is unavailable
- **THEN** periodic polling and full enumeration remain responsible for eventual discovery.

### Requirement: Confirmed deletion
When deletion is enabled, owned removal SHALL require two independent complete
observations at least ten minutes apart and a 24-hour grace period. Suspected
bulk loss SHALL extend the hold to 72 hours and require a fresh full enumeration
at expiry. Restart or wall-clock uncertainty SHALL reset elapsed-time proof.

#### Scenario: Deletion hold is still active
- **WHEN** an owned item is absent but its deletion hold has not expired
- **THEN** previously mirrored content is retained and the hold remains durable.

### Requirement: Avoid redundant payload transfers (R5)
With stable source metadata and healthy local content, unchanged reconciliation
SHALL NOT redownload file bodies. Audits and repair are explicit exceptions.
Interrupted transfers SHALL use only verified eligible checkpoints; insufficient
resume evidence SHALL cause safe restart.

#### Scenario: Unchanged healthy content
- **WHEN** source metadata is stable and owned local content is healthy
- **THEN** ordinary reconciliation does not redownload its file body.

## Current assessment

R5 is implemented by `internal/state/repository.go`,
`internal/transfer/transfer.go` and `internal/staging/staging.go`; weak
validators or changed sources may require full downloads, so zero
retransmission is not promised. Representative tests are
`internal/transfer/resume_test.go` and `cmd/ncsync/storage_linux_test.go`.
An absence candidate is persisted evidence, not authorization to delete until
the policy hold is satisfied. Local-only and unknown descendants are not
recursively removed. See [integrations](../integrations/spec.md) for source
observations and reduced content assurance.
