## ADDED Requirements

### Requirement: Finite actionable runtime logging
Runtime logs SHALL share recognized finite class, component, reason, retry-delay and recovery contracts. Suppression SHALL distinguish finite failure identities rather than only component/severity, retain actionable context in summaries and preserve unrelated diagnostics, without unbounded per-path in-memory buckets or raw external error logging.

#### Scenario: Distinct persistent failures
- **WHEN** one runtime failure remains active and another occurs in the same component/severity
- **THEN** each retains its finite failure identity and context, retry_after survives filtering, and recovered closes only the matching failure.

#### Scenario: Waiting transition
- **WHEN** a scheduler schedules recovery after an error
- **THEN** the waiting state retains the actual classified cause instead of replacing it with a nil-derived generic dependency reason.

## MODIFIED Requirements

### Requirement: Refuse unsupported state (M6)
The service SHALL refuse unsupported repository state before mutation rather
than silently reinitializing it. It SHALL support current schema 11 and
the bounded, validated writable upgrades from schema 9 or 10 specified by storage;
these exceptions SHALL NOT imply a general migration, downgrade or rebuild API.

#### Scenario: Unsupported version
- **WHEN** an unsupported state version is encountered
- **THEN** the service refuses it before mutation rather than presenting an unsupported downgrade as safe rollback.

#### Scenario: Supported previous version
- **WHEN** a writable service opens valid schema-9 or schema-10 state matching enrollment
- **THEN** it performs the supported transactional upgrade without re-enrollment or loss of pending work.

### Requirement: Qualifying reconciliation completion
Only an error-free reconciliation with no unresolved durable work, deletion
holds, excluded scopes, ignored size-restricted observations, pending capability
classification or requeue, unfinished publication intents or queued audit repairs
SHALL refresh the success timestamp. Completion eligibility and persistence
SHALL share a consistent local state boundary. Probes, scheduler idleness,
push connectivity and audit completion alone SHALL NOT refresh it.

#### Scenario: Incomplete pass
- **WHEN** a pass fails, returns incomplete, or any completion blocker remains, including future-due work or ignored content
- **THEN** it leaves the prior timestamp unchanged.

#### Scenario: Independent audits
- **WHEN** routine byte audits are incomplete or fail without queuing repair
- **THEN** that audit condition alone does not prevent a successful reconciliation record and remains separately reported.

#### Scenario: Repair ordering
- **WHEN** a repair enqueue commits before the completion decision
- **THEN** it blocks refresh; a repair committed afterward is later work and does not retroactively erase historical success.

#### Scenario: Cancellation boundary
- **WHEN** cancellation is observed after reconciliation or prerequisite queries and before the completion transaction commits
- **THEN** the operation does not intentionally commit a new timestamp; cancellation racing a successful commit does not retroactively invalidate it.
