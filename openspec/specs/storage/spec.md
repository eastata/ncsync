# Storage Specification

## Purpose

Directory storage identity, confinement, ownership and crash recovery. The
directory contract protects logical identity and content; it does not attest
physical storage.

## Requirements

### Requirement: Enrolled directory boundary
The service SHALL use an existing allocated persistent directory containing
published `mirror/`, private `control/` and a permanent private
`.ncsync.lock`. Enrollment SHALL bind source and storage identity in a durable
descriptor including a random mirror ID. Runtime mutation SHALL be confined to
verified directory handles without following symlinks out of the namespace.

#### Scenario: Root replacement
- **WHEN** the enrolled root is replaced during operation
- **THEN** the storage guard fails safely rather than continuing under an unverified identity.

### Requirement: Single writer and non-overlap
Storage SHALL use cooperative same-root writer exclusion; readers are permitted.
Operators SHALL allocate non-overlapping writable trees and prevent other
writers. The same-root lock does not guarantee detection of every hidden
ancestor/descendant overlap or alias.

#### Scenario: Competing service writer
- **WHEN** a second service attempts to acquire the same allocation
- **THEN** the private writer lock prevents simultaneous service mutation.

### Requirement: Physical backing limits
The directory identity SHALL NOT be represented as physical-device attestation:
indistinguishable clones and hidden backing or allocation changes can escape
detection. No matching filename or remote ETag alone proves ownership.

#### Scenario: Cloned allocation
- **WHEN** an indistinguishable clone appears at the same logical root
- **THEN** the directory contract does not claim to detect its different physical backing.

### Requirement: Durable publication and replay
The publisher SHALL serialize mirror mutations using durable intents and
ordered payload and namespace durability barriers. It SHALL replay unfinished
intents before new mutations and SHALL NOT expose a partial replacement as a
completed file.

#### Scenario: Interrupted replacement
- **WHEN** the process stops during publication
- **THEN** restart replays unfinished intents before reconciliation and does not present partial content as complete.

### Requirement: Safe deletion and recovery
Unproven data, unknown names, unexpected descendants and unfinished intents
SHALL NOT be deleted or adopted merely to recover or free space. Corrupt or
unsupported state and changed source or storage identity SHALL fail safely,
preserve evidence and explain when intervention is needed.

#### Scenario: Existing artifacts with lost state
- **WHEN** state is missing or corrupt while artifacts survive
- **THEN** initialization does not silently reinitialize or adopt the artifacts.

### Requirement: Bounded reclamation
Maintenance SHALL eventually reclaim aged, provably abandoned scans, staging,
checkpoints and completed publication artifacts, including those created during
a running session, while retaining live owners, unfinished intents and unknown
names. SQLite free space SHALL be reused, and returned to the filesystem in
bounded steps, without manual vacuuming.
Eligibility SHALL advance during operation using the existing seven-day age;
each maintenance batch SHALL remain bounded and revisit previously skipped work.

#### Scenario: Artifact becomes old during a session
- **WHEN** an abandoned artifact crosses the age threshold while the process remains running
- **THEN** it eventually becomes eligible without deleting active work.

#### Scenario: Active work exceeds the age threshold
- **WHEN** a provisional scan or staging artifact has a live owner while its age exceeds seven days
- **THEN** maintenance retains the scan, its observations, the artifact and its checkpoint while the owner is active.

#### Scenario: Eligibility advances behind a cursor
- **WHEN** an owned abandoned artifact is skipped as too young or active and becomes eligible after its page was visited
- **THEN** a later bounded sweep revisits and reclaims it without requiring a restart.

#### Scenario: Cleanup is interrupted
- **WHEN** a process stops after durable cleanup but before its cursor is published
- **THEN** subsequent maintenance safely repeats work and preserves unfinished intents and unproven data.

#### Scenario: Clock moves forward during a session
- **WHEN** wall time jumps forward beyond elapsed session time
- **THEN** that jump alone does not make an artifact eligible earlier than seven days of conservatively established age.

### Requirement: State index holds current state only
The state index SHALL retain only what current mirror state and unfinished
reconciliation need, and SHALL NOT keep a history of past passes. For each
directory it SHALL keep the latest complete listing. While a directory check is
pending it SHALL also keep that check's baseline and the listing against which
the baseline's directory identity is compared, and while a removal is pending it
SHALL keep the listing that evidences it. Other completed listings, listings of
directories that no longer have an entry, and never-published entries absent
from a complete listing SHALL be removed, except a directory entry that still
holds published content. Removal of history SHALL be automatic, run in bounded
transactions, outpace its creation in routine operation and drain history left
by earlier releases. Index size SHALL NOT grow with uptime or the number of
passes while the mirrored tree is unchanged.

#### Scenario: Unchanged mirror polled for a long time
- **WHEN** routine passes repeat against an unchanged remote tree while maintenance runs
- **THEN** retained listings stay bounded by the number of directories and the index does not keep growing.

#### Scenario: History accumulated by an earlier release
- **WHEN** an existing index holds superseded listings
- **THEN** maintenance removes them in bounded batches without a schema change, manual step or reset, and freed space returns to the filesystem incrementally.

#### Scenario: Reclamation during a pending check or removal
- **WHEN** history is reclaimed while a directory check or a removal is pending
- **THEN** the check still detects a recreated directory and the removal keeps its evidence.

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
- **THEN** one transaction checks all durable work, excluded work, unfinished intents, and audit repairs before updating; a concurrent repair enqueue is ordered before or after that transaction.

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

### Requirement: Oversized artifact reclamation
A cleanup byte target SHALL NOT impose a maximum deletable object size.
An otherwise empty batch SHALL admit one eligible staging, checkpoint or
completed retirement object above its byte target within its inode limit,
then stop. Counters SHALL NOT overflow. Existing bounded reclamation age,
ownership, intent, namespace durability and cursor safeguards SHALL remain.

#### Scenario: Eligible object exceeds the byte target
- **WHEN** an aged unreferenced staging artifact, abandoned inactive checkpoint artifact or completed retirement object exceeds the cleanup byte target
- **THEN** a later otherwise empty batch reclaims that object within its inode limit, stops after it and preserves namespace durability before publishing cursor progress.

#### Scenario: Oversized object is not proven eligible
- **WHEN** a large artifact has a live owner, a retained checkpoint, an unfinished intent, an unknown name or insufficient age
- **THEN** its size does not authorize deletion or weaken the existing ownership proof.

### Requirement: Preserve staging evidence for publication recovery
Publication handoff SHALL retain live staging protection until the publisher returns. Explicit discard and abandoned-checkpoint cleanup SHALL NOT relinquish or unlink artifacts owned by unfinished publication intents. Safe cleanup SHALL compare and release exact unprotected checkpoint ownership before unlinking, retaining existing namespace durability and unknown-data safeguards.

#### Scenario: Maintenance races the publication handoff
- **WHEN** an aged completed staged transfer enters publication while maintenance examines its checkpoint
- **THEN** live protection prevents cleanup before an intent exists and unfinished intent ownership protects recovery evidence after a failed publication returns.

#### Scenario: Retry or cleanup encounters an unfinished intent
- **WHEN** a retry, explicit artifact discard or age-based checkpoint cleanup attempts to remove the artifact of an unfinished intent
- **THEN** its checkpoint and staged bytes remain available for replay regardless of changed remote observations, old mtime or closed transfer handles.

#### Scenario: Cleanup races a stale owner or is interrupted
- **WHEN** cleanup observes an obsolete checkpoint or stops after a permitted durable ownership release but before unlink or directory sync
- **THEN** it cannot remove a newer owner's artifact, failed operations remain observable, and any released artifact left behind is an orphan for existing bounded cleanup rather than missing publication recovery evidence.

#### Scenario: Recovery crosses a publication boundary
- **WHEN** publication fails or the process stops after intent creation, installation or completion commit
- **THEN** ordinary replay preserves ownership and complete old-or-new file visibility without deleting unknown data or claiming physical power-loss validation.

#### Scenario: Publication returns a failure after durable intent creation
- **WHEN** state advancement or installation returns an error after the file intent was committed
- **THEN** the first failure latches publication, retains the original cause and exact intent/checkpoint identity with its complete staged or installed recovery payload, and later mutations are refused until successful replay.

#### Scenario: Directory removal or replacement is refused before any intent
- **WHEN** a request to remove or replace a directory is refused because the directory still holds descendants, before any intent is created or filesystem change is made
- **THEN** publication does not latch and needs no replay, the refusal is reported as retryable, and later publications and removals proceed.

#### Scenario: Completion reports failure around its atomic effect
- **WHEN** completion returns a failure before its transaction takes effect or after an uncertain but visible atomic commit
- **THEN** publication remains recovery-required and preserves the original cause and legal recovery state: an unfinished outcome retains checkpoint ownership, while a committed outcome may have consumed it and retains complete installed bytes and a completed intent for idempotent cleanup; neither missing staged pathname nor consumed checkpoint alone authorizes destructive repair.

## Storage context and current limitations

The allocated tree may be a subdirectory of a persistent allocation. A storage
session owns validated root handles, writer exclusion and enrolled identity;
the guard is its confined-operation boundary. Revoked sessions are closed and
replaced, not re-enabled. A staging checkpoint records verified durable offset
and prefix evidence; an intent records a filesystem transition for replay.
Ordinary rename provides old-or-new file visibility, not an atomic tree
snapshot; data and directory syncs are separately needed for durability.
Retirement moves an owned old object into private recovery space and is not
historical backup.

The former dedicated-filesystem design verified the intended mount and used
filesystem-wide exclusion to avoid writing to an underlying path after disk
loss. That contract is no longer supported: there are no mount tokens, device
controls, storage-mode fields or compatibility/migration paths. Source
enrollment, same-root exclusion, root replacement detection, confinement,
publication replay, verified checkpoints, audits and bounded reclamation remain.
There is no automatic state rebuild; total disappearance of all state can be
indistinguishable from first use.

Bounded cleanup now advances its seven-day eligibility cutoff during operation
using a conservative combination of elapsed monotonic time and current wall
time. It protects live scan and staging owners, and retains bounded version-1
cursors. Superseded listing history is reclaimed by the same maintenance batch
(`internal/state/reclaim.go`, validated by
`internal/state/scan_retention_test.go`). This cannot detect an incorrect wall clock or timestamp domain at
startup or across restarts; device clock behavior is not attested. The current
runtime uses a 1 GiB/16-inode recovery reserve; this is logical admission, not
a filesystem quota or protection against other host writers, and
device-specific reserve sizing is unvalidated.
