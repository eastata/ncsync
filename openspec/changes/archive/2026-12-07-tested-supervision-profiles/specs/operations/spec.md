# Operations delta

## MODIFIED Requirements

### Requirement: Supervised deployment (M7)
After provisioning and enrollment, deployment SHALL use a single non-root
service container with persistent state, read-only config and secrets, no
privileged mode and no production sidecars. A tested Linux ARM64 supervision
recipe SHALL cover the three profiles, startup, restart, shutdown, stop grace,
delayed retries and log retention. Validation SHALL be runnable with Docker on
macOS; it SHALL NOT require a separate device, VM or host reboot. Container
lifecycle tests and static recipe checks SHALL NOT be presented as proof of
host boot or supervisor behavior on a particular device.

#### Scenario: Recognized storage-session failure
- **WHEN** a storage session fails
- **THEN** workers are canceled and joined, state and lock are closed, and a failed close causes exit for delayed supervisor restart.

#### Scenario: Choosing a deployment profile
- **WHEN** an operator selects the default, minimal or max profile
- **THEN** the recipe supplies the corresponding explicit memory and resource settings while retaining the single-container security and persistence constraints.

#### Scenario: Docker lifecycle validation
- **WHEN** the disposable Docker functional suite exercises the documented profiles
- **THEN** it checks startup, graceful stop and restart using persisted enrollment and state and verifies the published fixture remains correct.
- **AND** it checks the effective container security and resource settings without presenting the test as real host-boot or systemd evidence.

#### Scenario: Supervision recipe validation
- **WHEN** the documented supervisor settings are checked
- **THEN** the recipe sets a stop grace of at least 30 seconds, a failed-process retry delay of at least 30 seconds and bounded host log retention.
- **AND** static recipe checks are distinguished from execution of the host supervisor.
