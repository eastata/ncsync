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
