## ADDED Requirements

### Requirement: Size-independent large-artifact admission
Streaming and hashing SHALL use bounded buffers and checked signed 64-bit sizes and offsets. Staging admission SHALL account for aggregate unmaterialized bytes, existing prefixes, concurrent replacements and unknown growth, preserve recovery reserves and not derive object eligibility from workers multiplied by a former object cap.

#### Scenario: Large object with one worker
- **WHEN** a valid 41,690,460,664-byte object has sufficient actual capacity with one configured worker
- **THEN** admission does not reject it because it exceeds an old 4 GiB or worker-derived staging ceiling and buffer memory does not scale with its size.

#### Scenario: Concurrent growth and resume
- **WHEN** resumed prefixes and multiple new or unknown-length artifacts grow together
- **THEN** capacity accounting neither double-counts materialized prefixes nor overcommits remaining shared reservations or recovery bytes/inodes.

#### Scenario: Arithmetic boundary
- **WHEN** input sizes, offsets, ranges or capacity products approach or exceed signed 64-bit bounds
- **THEN** invalid values fail explicitly without wraparound, oversized allocations or false capacity.

### Requirement: Fair cancellable large-file work
Large reservations SHALL NOT impose head-of-line blocking on admissible smaller work. Transfers SHALL yield to newly eligible smaller work at bounded streaming boundaries, preserving verified resume where available and safely restarting otherwise. Shared worker, request, descriptor, memory and bandwidth ceilings SHALL remain enforced.

#### Scenario: Smaller work arrives during large transfer
- **WHEN** a remote smaller change arrives after a large GET begins and its body is blocked, including with one worker and one shared metadata/data request
- **THEN** an independently consumed hint or mandatory poll cancels and joins the attempt, releasing its slot before metadata discovery; the newly discovered smaller cohort runs before large redispatch, with ceilings intact and no partial publication or failure-attempt increment.

#### Scenario: No push and one-shot execution
- **WHEN** push is unavailable or a one-shot pass remains occupied by a long body
- **THEN** mandatory periodic discovery still interrupts the attempt to inspect metadata; discovery does not require another simultaneous request, a queued smaller observation or a read returning first.

#### Scenario: Shutdown
- **WHEN** cancellation occurs during transfer, hashing or admission
- **THEN** work stops responsively under the existing bounded shutdown/checkpoint policy and releases transient permits.

### Requirement: Large-file audit coverage
Local scrub and remote byte audit SHALL support files above 4 GiB with bounded hashing and shared admission. Restricted remote payloads SHALL be skipped without repeated body reads or repair loops, with incomplete coverage retained; eligible audits and safe local scrubs SHALL continue.

#### Scenario: Published large object
- **WHEN** unrestricted synchronization publishes a file above 4 GiB
- **THEN** both independent audits can verify it without a size-cap miss.

#### Scenario: Restriction with existing large content
- **WHEN** restriction is active and previously published large files exist
- **THEN** safe local scrubs can continue, skipped remote verification remains incomplete and policy-ineligible repair does not repeatedly enqueue downloads.
