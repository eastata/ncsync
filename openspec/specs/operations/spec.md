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

When a pass is incomplete the reported reason SHALL be specific to the cause
and SHALL NOT send the operator to the wrong place. Status SHALL carry a finite
category and next-check hint and no paths. Content in the read-only mirror that
ncsync did not publish, which keeps a removed folder from being removed, SHALL
be reported as `unpublished_local_content`; encrypted or inaccessible scopes
that are not mirrored SHALL be reported as `excluded_scope`; waiting on failing
or retrying work keeps `dependency_or_internal`. A removal inside its hold,
including a bulk hold, SHALL report no blocker. The log record for an
incomplete pass SHALL name the paths that cause it, within fixed limits: the
folder or removal that cannot proceed and the files or work in the way, bounded
in number and length with the remainder counted. Because a failure that stays
active is logged once and then summarized, a change in the set of blocking
paths SHALL be logged again.

#### Scenario: An audit is overdue
- **WHEN** reconciliation is clear but audit coverage is incomplete or overdue
- **THEN** status reports the audit condition separately.

### Requirement: Refuse unsupported state (M6)
The service SHALL refuse unsupported repository state before mutation rather
than silently reinitializing it. It SHALL support only current schema 10 and
the bounded, validated writable upgrade from schema 9 specified by storage;
this exception SHALL NOT imply a general migration, downgrade, or rebuild API.

#### Scenario: Local content blocks a folder removal
- **WHEN** a removed folder cannot be deleted because it holds local files that ncsync did not publish
- **THEN** status reports readiness degraded with `retry_reason` `unpublished_local_content` and a hint to remove that content, and the log names the folder and the files and says the mirror is read-only.

#### Scenario: The blocking paths change
- **WHEN** another local file appears while the same failure is still active
- **THEN** the log records the new set of blocking paths.

#### Scenario: Unsupported version
- **WHEN** an unsupported state version is encountered
- **THEN** the service refuses it before mutation rather than presenting an unsupported downgrade as safe rollback.

#### Scenario: Supported previous version
- **WHEN** a writable service opens valid schema-9 state matching enrollment
- **THEN** it performs the supported transactional upgrade without re-enrollment or loss of pending work.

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
Only an error-free reconciliation with no unresolved durable work, overdue
removals that cannot be applied, excluded scopes, unfinished publication intents, or queued audit repairs
SHALL refresh the success timestamp. Completion eligibility and persistence
SHALL share a consistent local state boundary. Probes, scheduler idleness,
push connectivity, and audit completion alone SHALL NOT refresh it. A removal
still inside its hold is policy rather than unfinished work: it SHALL NOT block
the timestamp, readiness or progress, while status still counts it and reports
reconciliation coverage incomplete.

#### Scenario: Removal inside its hold
- **WHEN** a pass completes with a pending removal whose hold has not elapsed and no other blocker
- **THEN** the success timestamp is refreshed and `deletion_confirmations` stays above zero.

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

### Requirement: Ordinary actionable size and capacity failures
Local size, capacity, quota, permission and I/O failures SHALL retain their
causes. Bounded, redacted logs and CLI SHALL expose actionable diagnostics and
available operation, extent and safe source-relative context. Status SHALL
retain a failure reason without new fields. Remote network causes SHALL NOT
alone be treated as local filesystem evidence; independent joined local causes
SHALL remain actionable.

#### Scenario: Filesystem rejects an extent
- **WHEN** a local operation fails with EFBIG
- **THEN** diagnostics explain that the filesystem or process rejected the operation, recommend checking filesystem support and service process limits, and include the attempted size or offset when available without claiming which specific limit applied.

#### Scenario: Capacity or quota is exhausted
- **WHEN** staging capacity admission fails or local I/O reports ENOSPC or EDQUOT
- **THEN** bounded user-visible diagnostics distinguish insufficient capacity or quota from size, permission, I/O and remote failures rather than reducing the available cause to a generic message.

#### Scenario: Remote and local causes are wrapped or joined
- **WHEN** a DAV request or response-body error wraps a network EIO or permission errno, alone or joined with a distinct local failure
- **THEN** the remote cause alone does not trigger local storage diagnosis, status, or storage-session recovery; any independent local cause remains identifiable and follows its normal recovery policy.

#### Scenario: Production serve enters storage-session recovery
- **WHEN** a wrapped ENOSPC, EDQUOT, EACCES, EPERM or EIO leaves the production scheduler through its storage-failure predicate, or a recognized storage failure prevents opening a session
- **THEN** the session-recovery owner exposes bounded, redacted actionable diagnosis and available operation/source-relative path/extent context with supported failure fields and the actual retry delay, without depending on scheduler retry logging or changing existing joined-worker, checked-close and replacement ordering.

#### Scenario: Reopen failures and actual session recovery
- **WHEN** storage-session recovery encounters repeated failures before successfully opening and recovering a replacement
- **THEN** the first unsuppressed failure retains actionable detail, repeated failures obey existing output/suppression bounds, failed probes do not announce recovery, and the successful replacement emits the supported recovered event so a later failure can be logged again; status retains finite existing reasons without paths or raw errors.

#### Scenario: Failed replacement remains incomplete
- **WHEN** a replacement fails during write, partial write, truncate, seek, sync or close
- **THEN** no partial replacement is published, valid old published content and durable work survive, existing checkpoint retention/discard rules apply, and the failure does not refresh complete-success history.

#### Scenario: Environment is corrected
- **WHEN** a filesystem or process constraint is corrected after an operation failure
- **THEN** existing queue/backoff processing can retry without a persistent restriction, schema migration, ignored-file ledger, new command or queue reset.

#### Scenario: Bounded diagnostics are under load
- **WHEN** repeated failures or oversized/secret-bearing input reach the diagnostic path
- **THEN** existing output, queue, suppression and redaction bounds remain in force; no lossless per-file delivery guarantee is implied.

### Requirement: Recover a blocked publisher session
Continuous operation SHALL recognize the first publication error requiring replay, stop new reconciliation work, cancel and join in-flight work, and use checked session close/reopening and startup replay before retrying. Recovery-required causes SHALL survive other item failures and internal cancellation. Transient failures SHALL recover without container restart; failed replay SHALL admit no transfer work.

#### Scenario: One-time publication failure
- **WHEN** a temporary publication failure blocks an engine
- **THEN** continuous operation automatically reopens the quiesced session and resumes durable work instead of repeatedly downloading against that blocked engine.

#### Scenario: Another error precedes publication failure
- **WHEN** a worker reports a recovery-required publication error after an unrelated item failed
- **THEN** no new queued work starts after recovery cancellation is signaled, in-flight work is joined, and the recovery error remains identifiable rather than only the first item error or cancellation being returned.

#### Scenario: Background publication failure
- **WHEN** maintenance encounters a publisher operation requiring recovery
- **THEN** the existing runtime recovery owner cancels and joins session work before checked close and reopening.

#### Scenario: Maintenance cancels while recovery bookkeeping completes
- **WHEN** maintenance requests recovery while a reconciliation worker is finishing recovery retry bookkeeping
- **THEN** internal session cancellation does not hide the completed pass result, and scheduler and background recovery causes, including any joined retry-write or earlier item error, remain identifiable together through the serve handoff before checked close and reopening.

#### Scenario: Recovery invalidation races status publication
- **WHEN** maintenance, an audit or a completed pass invalidates the current storage session for recovery while working, post-pass, controller or delayed status refreshes are in flight
- **THEN** invalidation is ordered at the session's live status publication boundary before recovery cancellation or post-pass publication, and later live snapshot linearizations remain unavailable with incomplete coverage and without live success evidence until trustworthy replacement; a delayed ready snapshot or record completion cannot undo it.

#### Scenario: Transient unavailable status is not session invalidation
- **WHEN** an ordinary status read fails, an ordinary item or remote request fails, or completion is blocked without an uncertain-record or recovery-required outcome
- **THEN** existing same-session retry and reliable status-refresh behavior remains possible rather than permanently latching all unavailable states; a committed historical reconciliation timestamp is not erased by subsequent session invalidation.

#### Scenario: Concurrent completed recovery outcomes
- **WHEN** a pass or periodic dependency probe returns a storage-recovery result after internal cancellation, or multiple bounded background producers return independent recovery failures
- **THEN** completed recovery results are classified before cancellation-only success handling, every reported background recovery outcome is retained through worker joins and combined with scheduler and checked-close causes without replacing independently identifiable causes.

#### Scenario: Failed open cannot finish cleanup
- **WHEN** a failed session open or startup replay also returns a cleanup-close failure
- **THEN** cleanup is attempted once and both causes remain identifiable, that failed-open outcome is terminal even with concurrent cancellation or retryable causes, and no replacement open, recovery announcement or retry promise follows it.

#### Scenario: Persistent failure, failed close or intentional stop
- **WHEN** publication or replay remains unsafe, session close fails, or the operator cancels
- **THEN** normal bounded retry/cooldown or checked-close exit behavior applies, evidence is preserved, failed replay admits no work, and cancellation does not start another session or announce false recovery.

#### Scenario: Failure before an intent was created
- **WHEN** recovery succeeds but a completed checkpoint has no publication intent
- **THEN** existing conservative discard/download rules may restart its transfer; this is not permission to reuse completed bytes without current source/version and ownership proof.

### Requirement: Push component and recovery logging
Push lifecycle logs SHALL identify the push component, retain finite failure classes including timeout and cancellation, and use the supported bounded actual retry-delay field. Successful authentication SHALL explicitly resolve the push warning episode under existing component/level suppression. Other components' warnings SHALL remain unaffected. Existing rate, queue, summary and secret-handling bounds SHALL remain.

#### Scenario: Two disconnect and authentication cycles
- **WHEN** push disconnects, authenticates, disconnects again and authenticates again through the production logger with available output budget
- **THEN** each failure can be emitted after the preceding authentication recovery resets push warning suppression, without resetting unrelated runtime or other-component warnings.

#### Scenario: No authentication recovery yet
- **WHEN** the listener repeatedly fails without authenticating
- **THEN** existing push component/level suppression and hourly summaries apply; distinct messages or classes do not create new unbounded buckets.

#### Scenario: Admission deadline reaches logging
- **WHEN** the connect request permit expires its deadline
- **THEN** the listener and production logging layers retain a finite timeout classification rather than rewriting it to other.

#### Scenario: Authentication and staging are interpreted
- **WHEN** an operator investigates reconnect logs, missing warnings, or old or changing staging mtimes
- **THEN** guidance explains lossy suppression, coalesced ordinary-sync hints and staging timestamp limits without inferring transfer restarts, completion, binary mismatch, nil connection reads or storage damage.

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
