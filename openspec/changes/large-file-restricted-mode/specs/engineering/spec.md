## ADDED Requirements

### Requirement: Large-file verification layers
Large-file regressions SHALL use deterministic synthetic readers, fake transports/storage and sparse metadata where appropriate without multi-GiB ordinary test traffic. Linux guarded-storage regressions SHALL remain distinct from Compose tests. Real incident-sized hashing/transfer and ARM64 resource claims SHALL require separately recorded realistic target verification.

#### Scenario: Ordinary tests
- **WHEN** host or Linux storage regressions validate large offsets, restricted lifecycle and upgrade safety
- **THEN** they assert real production decisions without requiring tens of GiB of disk/network or treating fake hashes as actual byte-integrity evidence.

#### Scenario: Functional ordering
- **WHEN** the functional plan and disposable runner are extended
- **THEN** they execute canonical step 4 after update/offline status and before lifecycle profiles: mixed eligible/ignored work with bounded test-only metadata/failure fixtures and real Nextcloud small updates, no repeated oversized GET, restart-persisted mode, new small publication, stopped explicit clear/recovery and old-byte retention; simulation is not incident-sized evidence.

#### Scenario: Realistic target verification
- **WHEN** release evidence claims incident-sized Linux ARM64 support
- **THEN** a disposable non-root container procedure records exact image/revision, kernel, filesystem, limits, checksum/audit, interruption/resume, publication/replay and measured peak memory without claiming an unperformed device test passed.

## MODIFIED Requirements

### Requirement: Functional and milestone checks
Functional tests SHALL verify cross-component behavior, with one ordered list
of commands and scenarios in this specification. Run the functional suite when
cross-component changes need integration coverage. After a completed milestone,
refactoring cycle or feature implementation, run all unit tests and the full
functional suite. The large-file feature SHALL implement canonical step 4
without presenting simulation as incident-sized target evidence.

#### Scenario: Completed milestone
- **WHEN** work is declared complete as a milestone
- **THEN** the full unit and functional suites are run and their outcomes reported.

#### Scenario: Canonical large-file order
- **WHEN** the large-file feature runner is delivered
- **THEN** its order is start/enroll, fixture publication, update/restart/offline status, mixed restriction/restart/new-small/clear recovery, default/minimal/max lifecycles, teardown; the canonical plan's planned marker is removed only with actual runner coverage.

