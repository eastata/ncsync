# Operations Specification

## Purpose

Maintenance-free routine operation after explicit provisioning. This does not
mean zero provisioning, arbitrary automatic upgrades, unlimited storage, or
repair of failed hardware, revoked credentials or unrecoverable state. Integrity
and safe recovery take precedence over resource savings.

## Requirements

### Requirement: Recover transient dependencies (M1)
`serve` SHALL retain pending work and retry transient network/server and
recognized storage-session failures using bounded exponential backoff and
jitter, honoring `Retry-After` and responsive cancellation.

#### Scenario: Temporary server outage
- **WHEN** a transient server outage clears
- **THEN** the service resumes durable work without an operator queue reset.

### Requirement: Safe restart (M2)
Following interruption, the service SHALL replay publication intents and
resume eligible verified transfers without routine repair or re-enrollment.
Published replacements SHALL NOT be partially visible as completed files.

#### Scenario: Ordinary restart
- **WHEN** an enrolled process restarts after interruption
- **THEN** it replays pending publication and resumes eligible work without re-enrollment.

### Requirement: Routine cleanup (M3)
The service SHALL perform bounded reclamation during operation without
scheduled restarts, preserving live owners, unfinished intents and unknown
artifacts. See [storage](../storage/spec.md) for the reclamation contract.

#### Scenario: Running maintenance
- **WHEN** abandoned owned artifacts age into eligibility
- **THEN** bounded maintenance eventually reclaims them without manual database administration.

### Requirement: Unsafe recovery (M4)
Corrupt or unsupported state, changed identity and incomplete observations
SHALL NOT trigger silent reinitialization, unsafe deletion or adoption of
unproven data. Status SHALL identify the need for intervention.

#### Scenario: Unsupported state
- **WHEN** repository state cannot be safely interpreted
- **THEN** the service preserves state and blocks unsafe recovery.

### Requirement: Bounded actionable diagnostics (M5)
Local machine-readable status SHALL distinguish reconciliation from audit
coverage, blocked or failing work, stalled workers and deliberate external
waits. Application logs SHALL be bounded and redacted; deployment SHALL require
bounded host retention rather than unlimited application log files.

#### Scenario: An audit is overdue
- **WHEN** reconciliation is clear but audit coverage is incomplete or overdue
- **THEN** status reports the audit condition separately.

### Requirement: Refuse unsupported state (M6)
The service SHALL refuse unsupported repository state before mutation rather
than silently reinitializing it. The current implementation supports the
current repository schema and configuration, not a migration or rebuild API.

#### Scenario: Unsupported version
- **WHEN** an unsupported state version is encountered
- **THEN** the service refuses it before mutation rather than presenting an unsupported downgrade as safe rollback.

### Requirement: Supervised deployment (M7)
After provisioning and enrollment, deployment SHALL use a single non-root
service container with persistent state, read-only config and secrets, no
privileged mode and no production sidecars. A canonical public Linux ARM64
supervision recipe SHALL cover
startup, restart, shutdown, stop grace, delayed retries and log retention,
with resource adjustments delegated to the configuration reference.
The three project acceptance profiles SHALL remain covered by the
integration runner rather than duplicated in the README/public setup.
Validation SHALL be runnable with Docker on
macOS; it SHALL NOT require a separate device, VM or host reboot. Container
lifecycle tests and static recipe checks SHALL NOT be presented as proof of
host boot or supervisor behavior on a particular device.

#### Scenario: Recognized storage-session failure
- **WHEN** a storage session fails
- **THEN** workers are canceled and joined, state and lock are closed, and a failed close causes exit for delayed supervisor restart.

#### Scenario: Choosing deployment resources
- **WHEN** an operator follows the recommended default setup or needs different limits
- **THEN** the installation owns the default launcher/unit, the configuration reference explains application versus container limits, and the single-container security/persistence constraints are retained.
- **AND** internal default/minimal/max acceptance settings remain specified and exercised independently of the short README.

#### Scenario: Docker lifecycle validation
- **WHEN** the disposable Docker functional suite exercises the documented profiles
- **THEN** it checks startup, graceful stop and restart using persisted enrollment and state and verifies the published fixture remains correct.
- **AND** it checks the effective container security and resource settings without presenting the test as real host-boot or systemd evidence.

#### Scenario: Supervision recipe validation
- **WHEN** the documented supervisor settings are checked
- **THEN** the recipe sets a stop grace of at least 30 seconds, a failed-process retry delay of at least 30 seconds and bounded host log retention.
- **AND** static recipe checks are distinguished from execution of the host supervisor.

## Roadmap targets

These targets are not established by the current implementation or tests.
They remain goals, not claims about supported upgrades or sustained operation.

### Safe upgrades (M6)
Maintain versioned images and establish a state/config compatibility policy. Supported
upgrades should preserve enrollment, pending work and owned content without
manual SQL or re-enrollment. Schema changes need tested migration and recovery
or rollback procedures; automatic image self-updates are not required.

### Sustained stability (M8)
Each resource profile should pass a seven-day soak with churn, outage, process
restarts and storage exhaustion/recovery, without manual cleanup, lost
acknowledged publication or OOM. Record memory, descriptors, backlog,
reclamation and storage writes; investigate unexplained growth before release.
When storage capacity is exhausted and restored during the soak, verify that
acknowledged publication and pending work survive and resume without manual cleanup.

## Current assessment and evidence

Assessment terminology: **implemented** means a mechanism exists, not that
every device or fault has been validated; **small improvement** means bounded
configuration, documentation, testing or local code remains; **R&D** means
experiments, measurements, sustained fault testing or persistence capability
are needed before support claims.

| ID | Assessment | Evidence and remaining work |
| --- | --- | --- |
| M1 | Implemented | `internal/controller/recovery.go`, `cmd/ncsync/loop.go`, `cmd/ncsync/runtime.go`; representative scheduler/backoff tests. Secret replacement cannot repair revoked credentials. A failed close exits for supervised delayed restart. |
| M2 | Implemented | `internal/publisher/`, `internal/staging/`, runtime startup replay and `cmd/ncsync/storage_linux_test.go`; depends on functional storage durability, not a universal power-loss guarantee. |
| M3 | Implemented | `internal/maintenance/reclaimer.go` advances the eligibility cutoff during operation and reclaims bounded pages; `cmd/ncsync/runtime.go` runs maintenance and incremental compaction. Representative tests cover cutoff advancement, cursor wrapping and live owners; clock and device limitations remain in [storage](../storage/spec.md). |
| M4 | Implemented | `internal/volume/`, `internal/state/`, `internal/reconcile/`, `internal/publisher/`; no automatic rebuild, and total state loss can resemble first use. |
| M5 | Implemented | `cmd/ncsync/runtime.go`, `internal/diagnostics/`, diagnostics tests; external alerts are operator integration, not an embedded monitoring stack. |
| M6 | R&D | Only current repository schema/config supported; no migration/rebuild API or demonstrated interrupted-upgrade recovery. Design and fault testing remain. |
| M7 | Small improvement | `Dockerfile` and `docs/usage/getting-started.md` supply the non-root shell-free image boundary and canonical Docker + systemd recipe; `internal/deployment/documentation_test.go` checks the actual guide rather than README prose. `scripts/integration.sh` exercises default/minimal/max container lifecycles and effective settings. These do not execute the host launcher/systemd unit or establish device boot/storage behavior; deployment evidence remains limited accordingly, and effective larger-budget scaling remains R2. |
| M8 | R&D | Existing unit/Linux integration tests and ARM64 CI do not establish the seven-day profiles or flash-write costs. Build a soak/fault harness and measure write amplification; never weaken durability solely for write metrics. |

Representative tests: M1 `internal/controller/recovery_test.go`,
`cmd/ncsync/loop_test.go`, `internal/dav/requirements_test.go`; M2
`internal/publisher/replay_test.go`, `cmd/ncsync/storage_linux_test.go`; M4
`internal/dav/requirements_test.go`, `cmd/ncsync/storage_linux_test.go`; M5
`internal/diagnostics/diagnostics_test.go`. They cover representative boundaries,
not every fault, crash point or target platform.
