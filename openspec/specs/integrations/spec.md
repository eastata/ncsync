# Nextcloud Integration Specification

## Purpose

Source discovery, authentication, observation and content transfer boundaries.
The source is the selected Nextcloud server/account and its source root is the
selected remote folder.

## Requirements

### Requirement: Validated WebDAV observations
The service SHALL use WebDAV `PROPFIND` for metadata and GET for content, stream
bounded listings and validate hrefs against the selected origin, root and
expected depth. Partial, aliased or out-of-scope observations SHALL NOT become
complete listing or absence evidence.

#### Scenario: Listing contains an out-of-scope href
- **WHEN** a response contains an out-of-scope or aliased href
- **THEN** the listing is rejected rather than committed as complete absence evidence.

### Requirement: Protected credentials
Requests SHALL use the protected secret file rather than an inline password,
and reread it so a replacement can be used without requiring a queue reset.
Credentials SHALL NOT leak through diagnostic output.

#### Scenario: Secret is replaced
- **WHEN** an operator replaces the protected secret file
- **THEN** later requests can use the replacement without reinitializing durable work.

### Requirement: Metadata is not content proof
An ETag SHALL be treated as a server change validator, not a content checksum
or replacement for full enumeration. Size and modification time alone SHALL
NOT be presented as proof of content identity. Source checksums and local
digests do not prove historical correctness of authoritative source bytes.

#### Scenario: Source lacks strong verification metadata
- **WHEN** reliable version or checksum metadata is unavailable
- **THEN** the transfer is reported with reduced content assurance rather than treating size and mtime as identity.

### Requirement: Verified transfers and resume
Transfers SHALL stream bounded content, validate framing and size, apply
supported source checksums, and compute a local digest. Resume SHALL require a
known size, strong ETag and verified source/path/version-bound checkpoint and
valid range response; otherwise it SHALL safely restart.

#### Scenario: Resume validator changes
- **WHEN** the source version changes or checkpoint evidence is insufficient
- **THEN** the old checkpoint is not reused as proof and the transfer safely restarts.

### Requirement: Optional push
The service MAY use OCS Client Push discovery and an authenticated WebSocket to
coalesce change hints, but SHALL continue polling and full enumeration.
Notifications are not an ordered durable change journal.

#### Scenario: WebSocket disconnect
- **WHEN** Client Push disconnects
- **THEN** eventual polling and full enumeration remain enabled.

## Observation terminology

Reconciliation compares source observations, owned local data and policy to
schedule persistent bounded work. A scan generation is a discovery attempt;
its partial observations differ from a committed, fully consumed listing.
Absence evidence derives from a complete listing, but even such a listing
cannot prove the server is semantically correct. Polls are incremental checks;
full enumeration is resumable and bypasses directory-ETag pruning. Neither is
a point-in-time remote snapshot. Coverage describes observed or verified scope
including failures and exclusions; freshness is the age of successful work.
An idle process or healthy socket alone does not prove a current mirror.
