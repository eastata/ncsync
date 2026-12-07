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
names. SQLite free space SHALL be reused without manual vacuuming.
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
cursors. This cannot detect an incorrect wall clock or timestamp domain at
startup or across restarts; device clock behavior is not attested. The current
runtime uses a 1 GiB/16-inode recovery reserve; this is logical admission, not
a filesystem quota or protection against other host writers, and
device-specific reserve sizing is unvalidated.
