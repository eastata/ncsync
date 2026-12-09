# Mirror delta

## ADDED Requirements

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
