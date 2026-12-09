# Resources delta

## ADDED Requirements

### Requirement: Capacity-based staging without a payload ceiling
Staging SHALL retain serialized aggregate byte/inode capacity accounting and
recovery headroom without a worker-derived payload ceiling. Known sizes SHALL
reserve remaining capacity, excluding durable resumed prefixes. Unknown streams
SHALL grow claims with bounded bookkeeping and release materialized claims at
existing durability barriers. Capacity checks SHALL remain best-effort, not
exclusive allocation or a guarantee against later filesystem failures.

#### Scenario: One worker admits a large replacement
- **WHEN** sufficient actual capacity and recovery headroom exist for a 41,690,460,664-byte replacement
- **THEN** one configured worker can admit it without a workers-times-4-GiB staging ceiling and with fixed buffer memory.

#### Scenario: Unknown stream advances through checkpoints
- **WHEN** an unknown stream continues through repeated writes and durability barriers
- **THEN** reservation bookkeeping remains constant-size per active artifact and successfully materialized claims are released without waiting on a lifetime byte semaphore.

#### Scenario: Concurrent reservations approach available space
- **WHEN** concurrent staging requests cannot all fit alongside outstanding claims and recovery headroom
- **THEN** serialized admission rejects the excess without overflow or mutation of existing claims, and failed or closed reservations release exactly their outstanding accounting.

#### Scenario: Resume reserves the remainder
- **WHEN** a valid artifact resumes from a verified durable prefix
- **THEN** capacity accounting reserves only the remaining bytes rather than counting the existing prefix as new space.

### Requirement: Large-file content audits
Local scrub and remote byte audit SHALL NOT miss an otherwise eligible file
solely because its size exceeds 4 GiB. Hashing SHALL retain fixed buffers,
checked signed-int64 counters, cancellation, shared admission, framing and
local stability checks. Failed or incomplete reads SHALL NOT establish complete
byte coverage.

#### Scenario: Large owned file is selected
- **WHEN** either audit selects an eligible owned file above 4 GiB
- **THEN** it attempts the ordinary streamed byte check instead of recording a size-cap miss.

#### Scenario: Byte check fails or detects drift
- **WHEN** hashing fails, the file changes during local inspection, framing is inconsistent, or bytes differ from the recorded digest
- **THEN** existing incomplete-coverage and normal repair semantics apply without optimistic coverage or altered bandwidth limits.

#### Scenario: EOF is joined with an I/O failure
- **WHEN** a local or remote audit read returns EOF joined with an I/O error, including through wrappers and alongside all expected matching bytes
- **THEN** only exact EOF is successful termination; the I/O cause remains identifiable and the item and completed cycle retain missed coverage without refreshing the last complete audit timestamp.
