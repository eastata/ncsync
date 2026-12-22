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

An unresolved observation SHALL hold back only removals that depend on it: items
in or beneath that scope, and items beneath directories above it whose listing
cannot be certified. It SHALL NOT hold back removals elsewhere, and excluded
scopes SHALL NOT prevent a directory's own listing from being certified.

#### Scenario: Remote scope is inaccessible
- **WHEN** a listing fails or contains inaccessible encrypted content
- **THEN** that observation does not authorize deletion and affected coverage is incomplete.

#### Scenario: Unrelated scope is excluded
- **WHEN** an encrypted folder exists elsewhere on the server and an owned file in another folder is removed
- **THEN** the removal is confirmed and applied under the normal safeguards while the encrypted scope stays retained and reported as incomplete coverage.

### Requirement: Polling remains authoritative for eventual discovery
Optional Client Push notifications SHALL accelerate discovery without replacing
polling or full enumeration. Neither polling nor full enumeration SHALL be
represented as a remote point-in-time snapshot.

#### Scenario: Push notifications are unavailable
- **WHEN** push is unavailable
- **THEN** periodic polling and full enumeration remain responsible for eventual discovery.

### Requirement: Confirmed deletion
When deletion is enabled, owned removal SHALL require two independent complete
observations at least ten minutes apart, a ten-minute grace period, and an
observation started after that period which still shows the absence. For an
ordinary removal that observation SHALL be a listing of the directory whose
listing showed the absence; confirming it SHALL NOT require enumerating
unaffected directories. A removal is suspected bulk loss when more than 100
removals are pending, when more than one is pending and they exceed a tenth of
owned entries, or when the remote root is listed empty. The hold then SHALL
extend to 72 hours and require a fresh full enumeration at expiry. Restart or
wall-clock uncertainty SHALL reset elapsed-time proof. A removal inside its hold
SHALL NOT delay synchronization of anything else.

Absence evidence for an owned item SHALL come from complete observation of the
directory that contains it and SHALL persist while that directory's identity is
unchanged, however often its ancestors are observed. A directory missing from a
complete listing, or listed as a non-directory, SHALL be absence evidence for
everything beneath it. Evidence derived from an ancestor's listing SHALL be
discarded when the directory reappears, and all evidence beneath a directory
SHALL be discarded when it is recreated with a new identity. A confirmed removal
SHALL be held back only by unresolved work for the item, beneath it, or for
directories above it, and SHALL NOT be held back by unrelated work.

#### Scenario: Deletion hold is still active
- **WHEN** an owned item is absent but its deletion hold has not expired
- **THEN** previously mirrored content is retained and the hold remains durable.

#### Scenario: Ordinary removal is confirmed
- **WHEN** the hold of an ordinary removal elapses
- **THEN** the directory that showed the absence is listed again and unaffected directories are not enumerated for that purpose.

#### Scenario: Single removal in a small mirror
- **WHEN** one file is removed from a mirror of only a few entries and other content remains at the remote root
- **THEN** it is held as an ordinary removal, not as bulk loss.

#### Scenario: Removed file in an unchanged subdirectory
- **WHEN** an owned file is removed from a subdirectory that is not otherwise changed and its ancestors are listed repeatedly
- **THEN** the evidence from the subdirectory's own listings accumulates and, once every safeguard is met, the local copy is removed.

#### Scenario: Directory reappears
- **WHEN** a directory that was missing from its parent's listing is listed again
- **THEN** evidence about its descendants that came only from the parent's listing is discarded and its own listing must establish fresh evidence.

### Requirement: Eventual convergence
When deletion is enabled and server-side changes stop, the mirror SHALL converge
to a copy of the observable remote tree: every remote file and directory exists
locally with current content, and every owned path that no longer exists remotely
is removed after the confirmed-deletion safeguards. This SHALL hold for any
sequence of legitimate remote changes in any order and at any depth, including
changes made while a reconciliation pass is running: creating, modifying,
deleting, recursively deleting, moving, renaming and recreating files and
directories, and replacing a file by a directory or a directory by a file. The
service SHALL retain content it does not own, a directory that existed locally
before it was used, and content inside inaccessible scopes. Reconciliation SHALL
NOT retry indefinitely work for a path that a complete listing shows no longer
exists, and a refusal to remove or replace a directory that still holds content
SHALL neither pause publication nor prevent other confirmed removals.

#### Scenario: Directory replaced by a file
- **WHEN** a directory holding owned files is replaced on the server by a file with the same name
- **THEN** the old owned files are removed after the safeguards and the replacing file is then published.

#### Scenario: File removed before it is downloaded
- **WHEN** a file is listed and then deleted before its transfer completes
- **THEN** its pending work and unpublished index entry are discarded once a complete listing no longer contains it and no coverage check waits on it.

#### Scenario: Directory holds foreign content
- **WHEN** a directory is removed on the server but still holds local content that ncsync did not publish
- **THEN** the directory and that content remain, the confirmed removal stays pending and is reported as a fault that names the folder and the local content, and other removals proceed.

#### Scenario: Directory existed before ncsync used it
- **WHEN** the server removes a directory that already existed locally before ncsync adopted it
- **THEN** the files ncsync published inside it are removed and the directory itself is retained.

### Requirement: Avoid redundant payload transfers (R5)
With stable source metadata and healthy local content, unchanged reconciliation
SHALL NOT redownload file bodies. Audits and repair are explicit exceptions.
Interrupted transfers SHALL use only verified eligible checkpoints; insufficient
resume evidence SHALL cause safe restart.

#### Scenario: Unchanged healthy content
- **WHEN** source metadata is stable and owned local content is healthy
- **THEN** ordinary reconciliation does not redownload its file body.

### Requirement: No arbitrary payload ceiling
Files SHALL be eligible by default without an application-imposed payload
ceiling, subject to signed-int64 representation, valid protocol metadata and
actual operating resources. This SHALL cover known-size and unknown-length
transfers, staging, verified resume, publication and replay without weakening
framing, checksums or checkpoint ownership.

#### Scenario: Previously oversized pending work
- **WHEN** pending work names a valid file of 4 GiB minus one byte, exactly 4 GiB, 4 GiB plus one byte or 41,690,460,664 bytes
- **THEN** normal queue/retry processing treats it as eligible with one configured worker when actual resources permit, without opt-in, queue reset or re-enrollment.

#### Scenario: Unknown or header-sized stream
- **WHEN** an unknown-length download, including one whose size becomes known from a response header, crosses 4 GiB
- **THEN** it continues with bounded buffers and normal validation rather than a payload policy rejection.

#### Scenario: Invalid framing or unrepresentable extent
- **WHEN** content contradicts its validated length, range, source version or checksum, or an offset/count would exceed signed-int64 representation
- **THEN** the operation fails safely without overflow or publication of unverified bytes.

#### Scenario: Interrupted large replacement
- **WHEN** a large transfer is interrupted or restarted
- **THEN** the existing verified source/path/version-bound checkpoint rules determine resume or safe restart, and only the journaled publisher can expose a completed replacement.

#### Scenario: Crash after an ineligible stream checkpoint
- **WHEN** a process crashes after a periodic or final checkpoint of a stream whose original observation had unknown size or whose response did not prove the observed strong ETag
- **THEN** a later known-size strong observation cannot reuse that checkpoint, even if its validator matches the original observation; the owned artifact is safely discarded and downloaded from offset zero.

#### Scenario: Crash after an eligible stream checkpoint
- **WHEN** the original observation had a known size and a strong ETag and the validated response proved that same ETag
- **THEN** restart may resume only after the existing ownership, prefix digest, size and range checks succeed.

#### Scenario: Legacy validator aliases a proposed eligibility marker
- **WHEN** a legacy checkpoint has valid old bytes and a server-supplied validator equal to a resume-marker encoding for a later strong ETag
- **THEN** the transfer rejects its legacy source identity, safely discards the owned checkpoint and downloads from zero without mixed-version publication; validators remain unchanged and eligibility uses domain-separated digests in the existing opaque source-identity representation.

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

Eventual convergence and scoped confirmed deletion are implemented by
`internal/state/repository.go` (evidence scope and persistence, discarding work
for absent paths, directory-observation coverage checks and `HasBlockingWork`),
`internal/reconcile/reconciler.go` (per-candidate deletion decisions) and
`internal/publisher/publisher.go` (`ErrNotEmpty`). They are validated against an
in-memory server model, not a live Nextcloud, by
`cmd/ncsync/convergence_scenarios_linux_test.go` and
`cmd/ncsync/convergence_random_linux_test.go`, with unit coverage in
`internal/state/nested_absence_test.go`, `internal/state/vanished_work_test.go`,
`internal/reconcile/deletion_scope_test.go` and
`internal/publisher/not_empty_test.go`. Known limits: a directory the server
persistently refuses to list keeps removals above it unconfirmed and can delay
fresh full scans; a folder that existed locally before use is retained after the
server removes it; and evidence restarts when a directory changes during its own
check, so convergence needs a quiet period at least as long as the hold.
