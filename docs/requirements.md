# Goal and requirements

## Product goal

ncsync is a one-way Nextcloud **server → local** mirror service for replication
and backup use, optimized for many small files, constrained bandwidth and small
always-on devices. It never uploads local changes. Remote deletion may be
reflected locally according to configuration. A mirror is not a versioned or
immutable backup: remote deletion or corruption can propagate, so historical
recovery requires an independent backup mechanism.

## Operational requirements

- The ultimate goal is maintenance-free operation: in normal production nobody
  should need to inspect logs or manually restart the service. Recover
  automatically after service, device, container, power, disk, network, DNS and
  server interruptions whenever the underlying condition clears.
- Treat transient DNS failures, connection loss, stalls, server overload and
  rate limiting as recoverable. Use bounded, cancellable retries with backoff and
  jitter; respect server retry guidance where practical. Avoid hot loops and
  excessive traffic during prolonged outages. Reconcile missed notifications.
- A restart is appropriate if the process cannot safely continue; exit nonzero
  with an actionable, secret-free reason and rely on a configured supervisor
  with delayed restarts. Restart alone cannot fix permanent conditions such as
  invalid credentials, missing permissions, exhausted disk space, broken hardware
  or a missing mount: preserve data, expose a clear persistent failure and retry
  safely when the condition can recover. Do not silently report a stale mirror
  as healthy.
- Never publish incomplete or unverified content as complete, and never advance
  durable progress past work that failed. Design for interrupted writes,
  filesystem errors, power loss, restart and replay. Verify identity, length and
  available checksums; preserve the last complete file until a valid replacement
  is safely published. Confine paths and deletion to the intended mirror and
  ownership scope. Do not write into an unintended underlying directory when an
  external disk is absent.
- Make disk-full, inode exhaustion, read-only or disconnected volumes, partial
  downloads, filesystem limitations and conflicting processes explicit failure
  cases. Recovery must avoid corruption and unnecessary loss of progress. Account
  for replacement files, checkpoints, state, compaction and image extraction in
  disk-space planning.
- Use memory, CPU, disk I/O, file descriptors and network bandwidth efficiently.
  Bound all work queues, concurrency, buffers, retries and network responses;
  avoid resource usage proportional to file size where streaming works. Scale
  sensibly with available resources while preserving resources for other host
  workloads. A Go soft memory limit is not a hard container or
  RSS limit; budget headroom for the runtime, kernel and other processes.
- Build `linux/arm64` images for Apple Silicon Docker Desktop and 64-bit Raspberry
  Pi OS Docker. Other architectures and platforms are outside the current delivery
  scope. Keep builds and runtime dependencies small. See
  [hardware](hardware.md) for platform-specific constraints.
- Use safe defaults, encrypted and authenticated connections, least privilege,
  persistent storage and bounded logs. Never expose credentials in logs, state,
  URLs or examples. Shutdown should cancel work and preserve safe restart state.
- Make health and progress understandable without debug logs; distinguish a
  running process from a current mirror. Diagnostics should support occasional
  investigation without becoming a requirement for routine recovery.

These are requirements, not claims that every failure mode is already covered.
For the actual behavior and its limitations, see [architecture](architecture.md).

## Production acceptance requirements

The following requirements extend the goal above. They are normative for the
production refactor, not descriptions of the PoC. The
[operational review](operational-review.md) traces every issue to an outcome and
failure-injection check; [production architecture](production-architecture.md)
describes the proposed design. Internal PoC interfaces, state formats and
configuration names need not survive the refactor.

### CAP — Supported workload and minimum allocation

For acceptance, interpret the requested 4 TB, 4 GB and 256 MB conservatively as
**4 TiB, 4 GiB and 256 MiB** respectively (binary units, bytes rather than bits).
These are design targets, not measured limits or a full-scale release-test
requirement. Scoped acceptance uses the bounded evidence in
[stage 6](refactor-stage-6.md); full-envelope operation remains unverified until
actually measured. Do not present a design target as demonstrated support.

| Dimension | Design envelope |
| --- | --- |
| Complete live mirrored content | Up to 4 TiB (4,398,046,511,104 bytes), excluding private state, staging, recovery space and logs. |
| Small-file population | Up to 200,000 small files distributed among different folders, including wide and deeply nested layouts within supported path limits. |
| Individual large file | Up to 4 GiB (4,294,967,296 bytes), including streaming verification, replacement and interrupted-transfer resume when the server supports it. |
| Minimum service memory allocation | 256 MiB (268,435,456 bytes), including the service/runtime and memory charged to its container, with no swap required. Host OS and other services need separate memory. |
| Minimum CPU allocation | One logical CPU core's capacity; the device's other cores are not assumed available to ncsync. |

- **CAP1:** Design for these dimensions together: a mixed mirror up to 4 TiB,
  containing the 200,000-small-file population plus large files, on the minimum
  allocation. Budget directories and large-file records in addition to small-file
  records; 200,000 is not a cap on all state entries. Publish the measured fixture
  distribution and identify the untested full envelope.
- **CAP2:** Evaluate every performance-sensitive design and resource default
  against that envelope. Steady sync, initial sync, full enumeration, audit,
  index rebuild/compaction and outage recovery must complete without OOM,
  file-size-proportional buffering, unbounded queues or manual intervention on
  the minimum allocation as a design goal. Verify bounded representative work at
  that allocation; do not claim the full workload has been verified.
- **CAP3:** Provision usable storage for the live mirror **plus** aggregate
  in-flight replacements, retained complete objects, partials, state/migration,
  filesystem overhead and recovery reserve. A nominal 4 TB disk cannot contain a
  4 TiB live mirror, and even a disk exactly matching live bytes has no working
  headroom. Use 64-bit file sizes, offsets, byte counters and reservations on all
  architectures. Use existing 2 GiB/4 GiB boundary evidence where available;
  no new long-running or full-volume test is required.
- **CAP4:** Performance reports must state hardware, filesystem, allocated CPU,
  hard memory limit, effective application budgets, link latency/rate, dataset
  distribution and concurrency. Record peak RSS and container-charged memory,
  CPU, threads/goroutines, TCP connections, descriptors, bytes transferred,
  file throughput, scan/recovery duration and lag where available. State missing
  measurements and enforce applicable ceilings; do not infer full-envelope support
  from a small fixture, an unconstrained machine or a sparse-file-only test.

### REC — Unattended recovery and progress

- **REC1:** Continuous service must keep probing recoverable dependencies without
  requiring a log reader, acknowledgement or restart. Distinguish waiting for a
  dependency, per-item failure, unsafe identity/configuration and internal failure.
  Invalid credentials or permissions must not cause fast restart loops. Corrected
  credentials supplied through the supported secret-file mechanism must be picked
  up automatically; other configuration changes may require a supervised restart.
- **REC2:** Use a shared dependency retry budget, exponential backoff and jitter,
  not multiplicative worker × request × pass retries. Honor both HTTP forms of
  `Retry-After`, including a delay longer than the normal backoff cap. Recheck
  network/DNS/TLS and storage at finite intervals; document the maximum probe
  interval. Recovery must resume work within that interval plus scheduling delay
  after the dependency clears, excluding a server-directed delay.
- **REC3:** Bound connection, TLS, headers, listing duration/size, body idle time,
  cancellation and shutdown. A healthy hours-long transfer must not expire merely
  because of its total duration. Use monotonic elapsed time in-process; after
  restart conservatively revalidate persisted wall-clock deadlines and handle
  clock corrections without immediate deletion or retry storms.
- **REC4:** Push is an optional latency optimization. Polling and periodic full
  enumeration must remain enabled in continuous production service, including
  when push appears healthy. Full enumeration must bypass directory etag pruning.
  Incremental checks, full enumeration and local content scrubbing have distinct
  schedules and freshness records. Coalesce events; do not interpret push as a
  reliable ordered journal.
- **REC5:** One inaccessible or constantly changing object must not starve other
  work. Use bounded fair scheduling and per-item cooldowns. Preserve unresolved
  work across restart and report incomplete coverage. A pass with skipped errors
  must never advance the last fully successful reconciliation time.

### DATA — Integrity, ownership and durable transitions

- **DATA1:** Bind the mirror, persistent state and partials to a durable mirror ID,
  selected server/account/root identity and destination volume identity. A matching
  path or etag alone is insufficient. Missing mounts and unexpected volumes must
  cause no writes below the mount point and no automatic adoption of unrelated
  files. Reappearance of the expected volume must resume safely.
- **DATA2:** Hold an exclusive destination-level lock even when state paths differ;
  reject overlapping writable mirrors. Keep private state/staging outside the
  remote namespace. Access filesystem objects through a confinement boundary that
  does not follow symlinks out of the owned tree. Do not delete unowned data.
- **DATA3:** Never durably mark an operation complete before its content and
  namespace changes are durable. Check write, flush, sync, rename, unlink and
  close results affecting correctness. All publication, type-change, deletion and
  state-maintenance steps must have idempotent crash recovery. Preserve the last
  complete object until a verified replacement is ready; multi-object transitions
  may be temporarily visible but must not be described as an atomic tree snapshot.
- **DATA4:** Resume only bytes tied to the same source object and strong version
  validator, with a verified local checkpoint. Reject mismatched ranges, versions,
  transformed bodies and lengths. Verify available supported server checksums and
  retain a local content digest. Explicitly report reduced assurance when the
  provider supplies no trustworthy version/checksum; do not invent one from size
  and mtime. Missing reliable metadata must not make an item permanently invisible.
- **DATA5:** Perform bounded rotating local digest scrubs and remote revalidation
  independent of etag changes. Repair missing or damaged local data automatically
  from a readable source. To detect server changes with unchanged metadata, include
  periodic unconditional content reads within an explicit bandwidth budget;
  checksum metadata alone cannot prove those bytes unchanged. Track incomplete
  audit coverage when the budget cannot keep up.
- **DATA6:** Treat corrupt, missing, incompatible or time-mismatched state as
  untrusted. Recover valid transactions or rebuild a fresh index automatically
  under the independently validated mirror identity. Revalidate local files;
  disable deletion of unproven ownership. If ownership/identity evidence itself
  is lost or contradictory, preserve files and expose a blocked reason until
  corrected or explicitly re-enrolled. Never silently discard corrupt middle
  records and trust later directory-complete markers.

### DEL — Absence, exclusions and destructive changes

- **DEL1:** Only a complete, validated listing may provide absence evidence.
  Malformed, truncated, oversized, duplicate/aliased or out-of-scope entries,
  failed child statuses and missing required properties invalidate the affected
  listing. Optional unsupported checksum properties do not by themselves invalidate
  an otherwise complete listing. A root 404, authentication/access failure or
  excluded/encrypted subtree is not proof of deletion.
- **DEL2:** Default to delayed deletion of previously owned entries after repeated
  complete observations separated by a grace period. Apply the policy even when
  directory etags are unchanged. Suspected bulk loss, including a previously
  populated root becoming empty, requires a longer automatic confirmation window;
  downloads and unaffected work continue during it. Persist candidates and scope
  the evidence to source identity and policy generation. Publish candidate counts,
  deadlines and affected coverage without needing logs.
- **DEL3:** Exclusion and deletion-policy changes must invalidate relevant
  reconciliation decisions. Retain previously mirrored data when it becomes
  inaccessible or excluded; report it as retained/unverified, not current.
  Disabling deletion cancels pending removals; enabling it starts fresh absence
  confirmation. Type replacement is an explicit replacement operation, not a
  bypass of ownership or durability rules.
- **DEL4:** Confirmation reduces accidental loss but cannot distinguish legitimate
  deletion from a provider's consistently wrong successful response, nor identify
  all ransomware or historical rollback. Never claim otherwise. This product is
  a mirror; retention of historical content is the responsibility of an independent
  versioned backup, not an unbounded local trash directory.

### RES — Storage and resource budgets

- **RES1:** Evaluate the destination filesystem's name/size/case/Unicode,
  atomic rename, locking, durability and permission semantics. Isolate unsupported
  items and name collisions without lossy name rewriting or overwrite. Preserve
  empty directories and zero-byte files. Bound path/depth inputs explicitly.
- **RES2:** Reserve bytes and inodes for state/recovery, and admit replacement work
  using aggregate in-flight reservations, not one free-space check per worker.
  Handle quota failures even when free-space reports look sufficient. On capacity,
  read-only or I/O failure, stop unsafe mutations and retry probes; never remove
  the last complete file merely to make room for its replacement. Do not remount,
  repair a filesystem or delete unrelated host data automatically.
- **RES3:** Bound active workers, queues, descriptors, connections, buffers, parser
  inputs and diagnostic cardinality. Store large indexes/scan work on disk with a
  bounded cache. Do not launch one waiting goroutine per tree entry. Reconciliation,
  audits, checkpointing and compaction must yield to useful transfer work and host
  workloads. Document measured tree-size, memory, bandwidth and temporary-space
  values for each tested profile and identify unmeasured envelopes.
- **RES4:** Sweep owned orphan staging/checkpoints independently of directory
  changes using finite age, byte and inode budgets. Preserve active/recoverable
  transfers where possible; under pressure evict only verified owned disposable
  work, with a deterministic policy. Cleanup and maintenance must themselves work
  with bounded memory and reserved recovery space.
- **RES5:** Offer optional memory-budget and aggregate network-bandwidth settings
  with a default service memory budget of **1 GiB** and **unlimited network
  bandwidth**. Design for a 256 MiB service memory budget at the full CAP
  envelope without swap, and test a bounded representative workload;
  derive a smaller Go soft limit and bounded caches/queues/buffers with headroom.
  A deployment-enforced hard limit is required where strict memory restriction is
  needed; a Go soft limit alone is not that guarantee. Discover a tighter container
  limit and reduce budgets or reject an unsupported allocation before mutations.
  Budgets above 1 GiB must be used effectively when workload pressure warrants:
  scale bounded index/metadata caches and work batches to reduce rereads and
  repeated allocation; do not impose a fixed 1 GiB internal ceiling or eagerly
  allocate unused memory. Raising memory must not bypass explicit CPU or
  concurrency restrictions; automatic concurrency may adapt within the effective
  allocation. Validate beneficial scaling above 1 GiB with measurements.
- **RES6:** Network bandwidth is unlimited by default, including remote audits;
  work admission, concurrency and audit priority remain bounded. Provide an
  optional aggregate application-network rate cap with at most a 1 MiB burst when
  enabled, shared across downloads, metadata, push, retries and remote audits.
  An optional audit-specific rate cap must also obey any aggregate cap.
  Account for inbound and outbound application bytes, not just successful file
  bytes. Expose effective limits and throttled time. Document that TLS/TCP/IP,
  DNS and retransmission overhead need host-level shaping for a strict on-wire
  cap. Omitted rate settings and an explicit `unlimited` both disable throttling.
  Self-imposed throttling must not trigger network-idle failure or block shutdown.
- **RES7:** Do not impose a fixed CPU/parallelism restriction by default. Omitted
  CPU, worker, HTTP-request and TCP-connection settings use allocation-aware
  automatic operation; available cores may be utilized without an application
  CPU-time throttle. Offer independent optional restrictions for each. Automatic
  concurrency must remain resource-bounded: derive admission from effective
  CPU quota/affinity, memory budget, descriptors and server constraints, and adapt
  to workload without per-entry goroutine growth. The one-core minimum is a
  support/acceptance condition, not the default CPU cap. Explicit restrictions
  are ceilings, never reasons to exceed allocation-safe operation. Audits share
  download slots; discovery/reconnect share HTTP/connection admission. Count idle
  and connecting sockets across hosts/transports, including optional push, not
  only established DAV sockets; HTTP/2 streams still consume request slots.
  Report effective automatic and configured values in status. Go runtime OS
  threads and goroutines are not equivalent to CPU cores or workers; measure and
  bound their growth without promising a one-OS-thread process.

### CFG — Configuration and deployment contract

- **CFG1:** Provide a small documented primary configuration for source, secret
  file, persistent volume, selected folder and deletion policy. Separate advanced
  resource tuning. Define precedence, units, ranges, defaults, unknown-key errors
  and schema version. Validate cross-field and memory/space relationships before
  mutations; provide a secret-free configuration/deployment check command.
- **CFG2:** Default to continuous service, verified HTTPS, checksum verification,
  automatic push fallback, nonzero reconciliation/audit schedules and bounded
  resources/logs. One-shot is an explicit command, not an inherited service flag.
  No production deployment may depend on disabling certificate verification.
  Support private trust roots explicitly where needed.
- **CFG3:** Credential rotation must preserve mirror identity. Server/account/root
  or destination-volume changes must not silently reuse ownership or completion
  records. Require explicit new enrollment/rebinding for intentional identity
  changes, with an explained data-preservation policy. A source root is path-bound
  with pinned identity when available; do not silently follow a moved folder or
  treat its old path as empty.
- **CFG4:** Version state and configuration. Migrations must be restartable and
  preserve a usable old generation until the new one is durable. Reject unsupported
  downgrades without rewriting state. Document rollback or safe index-rebuild
  behavior; a PoC import may reuse verified bytes but never trust old completion
  markers as production ownership or durability proof.
- **CFG5:** Provide a Docker deployment and systemd unit recipe for Raspberry Pi
  OS covering persistent storage/mount identity, non-root permissions, boot
  ordering, delayed restart, bounded logs, graceful stop and health. Review the
  unit statically and exercise Docker in isolated Linux; actual systemd installation,
  boot/restart and host log retention are not required evidence. Other supervisors
  are out of scope. Health must not cause restarts solely for an external outage.
  Uninterruptible kernel I/O or a stopped host requires host recovery; a stopped
  application cannot correct wrong images or disabled startup.

### OBS — Status and flash-conscious diagnostics

- **OBS1:** Expose bounded machine-readable status and a concise status command,
  independent of an external monitoring service. Distinguish liveness, dependency
  readiness, work progress and freshness/coverage. Include last successful full
  enumeration and content audit, oldest pending work, durable progress age, retry
  deadline, blocked reason, deletion holds and verification exclusions. A current
  mirror means all due required work succeeded, not just that a socket is open.
- **OBS2:** Log state transitions, one bounded initial diagnosis and recovery with
  elapsed time/suppressed counts. Aggregate repeated failures across workers and
  subsystems. Per-file success/deletion and every retry belong in opt-in diagnostics,
  not normal info logs. Cap message size and aggregation-key count; filenames,
  URLs and arbitrary error strings must not create unlimited logging buckets.
- **OBS3:** Bound both emitted log bytes per unit time and retained log bytes,
  including stdout/stderr capture, startup/crash loops and optional debug output.
  Logging must neither block reconciliation indefinitely nor fail synchronization
  when a sink is slow/full. Suppression/drop counters and the current failure must
  remain visible in status. Redact before formatting/truncation; never log response
  bodies, authorization, passwords, URL userinfo/query secrets or secret-file data.
- **OBS4:** Production profiles must document intended idle/outage write budgets,
  rotation limits and sink behavior, distinguishing measured from untested host
  retention. Do not
  double-log to files and container capture. Debug collection must have a finite
  duration and byte cap and automatically return to normal. Exercise bounded
  outages and high-cardinality failures using short or simulated-time tests;
  long-run behavior remains unverified without a long-run test.

## Release evidence

Review every operational case and link relevant earlier and stage 6 evidence;
classify outcomes and limitations as described in the
[evidence map](refactor-evidence.md). Deterministic injected tests cover relevant
commit boundaries and filesystem failures; existing isolated real Nextcloud and
Linux tests provide integration evidence. No production Nextcloud, 4 TiB I/O,
long-run, physical-device or actual systemd/boot test is required. Record these
as unverified, not passed. Scoped production acceptance is distinct from a
measured full-envelope or physically proven resilience claim; genuine failures
in the supported tested scope block it.
