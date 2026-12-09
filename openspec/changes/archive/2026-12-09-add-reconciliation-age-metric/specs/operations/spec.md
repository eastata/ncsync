# Operations delta

## MODIFIED Requirements

### Requirement: Refuse unsupported state (M6)
The service SHALL refuse unsupported repository state before mutation rather
than silently reinitializing it. It SHALL support only current schema 10 and
the bounded, validated writable upgrade from schema 9 specified by storage;
this exception SHALL NOT imply a general migration, downgrade, or rebuild API.

#### Scenario: Unsupported version
- **WHEN** an unsupported state version is encountered
- **THEN** the service refuses it before mutation rather than presenting an unsupported downgrade as safe rollback.

#### Scenario: Supported previous version
- **WHEN** a writable service opens valid schema-9 state matching enrollment
- **THEN** it performs the supported transactional upgrade without re-enrollment or loss of pending work.

## ADDED Requirements

### Requirement: Successful reconciliation age
Status SHALL expose `sync_unconfirmed_seconds` as nullable integer seconds since
the last recorded complete successful reconciliation, labeled **Time without
confirmed sync (age since last complete reconciliation)**. It SHALL NOT mean
remote replication lag, transfer duration, atomic snapshot proof, or independent
byte-audit completion.

#### Scenario: Normal polling and connected push
- **WHEN** the last qualifying pass completed five minutes ago
- **THEN** status reports 300 seconds at that exact elapsed time, even if authenticated push remained connected.

#### Scenario: Queued or missed push
- **WHEN** a notification is queued, coalesced, missed, or received during a pass
- **THEN** the timestamp records only that pass's reconciliation observation, not proof that no newer remote state exists; polling remains authoritative.

### Requirement: Qualifying reconciliation completion
Only an error-free reconciliation with no unresolved durable work, deletion
holds, excluded scopes, unfinished publication intents, or queued audit repairs
SHALL refresh the success timestamp. Completion eligibility and persistence
SHALL share a consistent local state boundary. Probes, scheduler idleness,
push connectivity, and audit completion alone SHALL NOT refresh it.

#### Scenario: Incomplete pass
- **WHEN** a pass fails, returns incomplete, or any completion blocker remains, including future-due work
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

### Requirement: Unknown history and clock interpretation
First use and pre-feature installations SHALL report null until a qualifying
success. Known ages SHALL round positive fractional seconds upward; exact zero
elapsed SHALL report zero without implying sustained health. A saved timestamp
in the future SHALL yield null, not healthy zero. Documentation SHALL state
that wall-clock changes can distort age, especially across restarts.

#### Scenario: No historical evidence
- **WHEN** a new or upgraded installation has no recorded success
- **THEN** status returns `sync_unconfirmed_seconds: null`, without inventing enrollment or initialization time.

#### Scenario: Rounding
- **WHEN** elapsed time is zero, one nanosecond, or exactly sixty seconds
- **THEN** the reported ages are respectively 0, 1, and 60; no hard polling-based upper bound is promised.

#### Scenario: Backward clock
- **WHEN** current wall time precedes the saved success timestamp
- **THEN** the age is null until time is interpretable or a later qualifying success replaces the timestamp.

### Requirement: Live and offline age continuity
Age SHALL continue across outages, process stops, and restarts from saved success
evidence. Local live and offline status SHALL compute age at response time without
remote requests or metric writes. Unknown or unreadable metric state SHALL NOT
be exposed as zero. Historical age SHALL NOT replace current work, readiness,
availability, or audit signals.

#### Scenario: Outage and restart
- **WHEN** no complete pass succeeds for an hour including a process restart
- **THEN** the prior success remains the anchor and age includes downtime rather than restarting at process startup.

#### Scenario: Cached live status
- **WHEN** two live status requests arrive without an intervening controller update
- **THEN** each computes age using its response time rather than freezing the cached numeric age.

#### Scenario: Offline inspection
- **WHEN** a stopped service's supported state is inspected
- **THEN** age reflects the saved timestamp and present time without synchronization or upgrade writes.

### Requirement: Success-record persistence failure
Failure to persist success SHALL fail that pass through existing error/recovery
handling, without undoing completed mirror publication or claiming a new success.
Status SHALL show null if the saved outcome cannot be trusted. Storage-session
failures SHALL retain their existing recovery classification and durability.

#### Scenario: Failed metric commit
- **WHEN** persistence fails after otherwise complete reconciliation
- **THEN** the service surfaces the error and retries using existing policy, retains completed mirror work, and does not publish an optimistic cached timestamp.

### Requirement: Fenced live success publication
Live publication SHALL be fenced before recording can expose a candidate.
Any record error SHALL latch the session null/unavailable before scheduler
handling. Concurrent or delayed refreshes and successful same-session reads
SHALL NOT clear the latch. The error identity SHALL be retained and serve SHALL
use bounded session recovery. Ordinary pass failures and false/nil blockers
SHALL NOT become uncertain-record failures.

#### Scenario: Commit-visible timestamp with a reported VFS error
- **WHEN** the record method returns an error although a subsequent same-session SQL read returns the candidate timestamp
- **THEN** live status reports explicit null and unavailable readiness; neither that read nor a post-pass ready refresh establishes durability or clears the failed-session latch.

#### Scenario: Concurrent live publication
- **WHEN** live requests and a delayed ready-status replacement overlap the record attempt and its error
- **THEN** reads linearized during the attempt report null, and reads linearized after the error remain null/unavailable, including before the scheduler sees the error; no delayed replacement republishes candidate evidence.

#### Scenario: Ordinary failure or blocked completion
- **WHEN** reconciliation fails before recording or recording returns false without error because durable blockers remain
- **THEN** the existing pass policy applies without an uncertain-record session latch.

### Requirement: Trustworthy success-evidence reload
Only a replacement session SHALL clear record-outcome uncertainty, after old
work is stopped/joined, checked close succeeds, and identity/schema validation,
normal recovery/replay and timestamp reading succeed. Failed close SHALL
prevent replacement and follow existing exit policy.

#### Scenario: Trustworthy recovery reload
- **WHEN** failed session workers are joined and checked close succeeds, then a replacement session validates identity/schema, performs normal recovery/replay and reads the timestamp without error
- **THEN** the replacement may publish the recovered timestamp (prior, candidate, or legitimate unknown), not an assumed rollback or a fabricated new success; any failed close, open, replay or read keeps status unavailable or returns the existing command error.
