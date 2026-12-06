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
  server interruptions whenever the underlying condition clears. Unrecoverable
  state corruption or identity ambiguity may require operator intervention (DATA6).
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
  ownership scope. Dedicated mode must prevent writes into an underlying path
  when the expected mount is absent. Directory mode must block observable root or
  enrollment mismatches; it cannot attest to hidden host backing changes (STO2).
- Make disk-full, inode exhaustion, read-only or disconnected storage, partial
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

The following requirements extend the goal above. They describe desired product
behavior, not proof of implementation or acceptance. Consult the
[current architecture](architecture.md) and relevant source and tests for actual
behavior and verification.

### STO — Explicit storage modes and assurance

These contracts were established in the completed
[refactoring 2](archive/refactoring-2/README.md). The recovery and deployment
scope was revised after the step 4.2 review; the
[step 1.1 handoff](archive/refactoring-2/refactor-2-step-1.1.md) records the earlier contracts.
Current implementation and limitations are described in [architecture](architecture.md).

- **STO1 — Selection and configuration (C1):** Require schema 2 with explicit
  `storage.mode`, exactly `dedicated` or `directory`, and `storage.root`, an
  existing absolute directory other than `/`. Never create missing outer roots.
  Dedicated additionally requires `storage.mount_identity`, the independently
  provisioned mount token; directory rejects that field. Do not autodetect, default
  or downgrade the mode when proof is missing. Keep defaults → strict JSON →
  explicit environment precedence and environment-only use, with
  `NC_STORAGE_MODE`, `NC_STORAGE_ROOT`, `NC_STORAGE_MOUNT_IDENTITY`. Reject old
  `volume` keys, `NC_VOLUME_*` variables and unsupported schemas with field-oriented,
  secret-free errors. Source, policy and resource settings retain their meaning;
  offer no separate state/staging location or relaxed durability switches. The
  public directory CLI reports the distinct assurance and partial-readiness
  contract described in step 4.3.
- **STO2 — Identity and enrollment (C2–C3):** Bind descriptor and repository by an
  exact mode-tagged identity: random mirror ID, source server/account/root and
  mode, plus dedicated-only mount binding. Never fabricate directory mount fields
  or treat credentials as identity. Dedicated retains independent token checking,
  an exact filesystem-root mount and live mount verification. Directory opens the
  supplied root without symlink traversal, pins its open handle and live object
  identity per session, and compares fresh root resolution during use. Across
  restart, directory validates descriptor/source/mode without treating device or
  container mount IDs as permanent physical identity. Missing root/descriptor or
  observed replacement blocks writes. A cloned tree/descriptor or hidden backing
  change can be indistinguishable; directory identity is logical, not physical
  attestation. Enrollment is explicit and lock-first; matching completed enrollment
  is idempotent. Preserve unrelated siblings. Reserved `mirror/` and `control/`
  must be absent or valid empty service namespaces on first enrollment; foreign,
  incompatible, contradictory or unexplained nonempty content blocks it. Sync
  directory creation and canonical descriptor publication; permit interrupted
  enrollment retry only for recognizable empty artifacts. Preserve unexplained
  artifacts with a blocked diagnosis, without recursive cleanup or silent rebinding.
- **STO3 — Confinement and exclusion (C2–C3):** Use one validated storage session
  for state, staging, publication, audits and maintenance. Preserve descriptor-
  relative no-follow, beneath-root and no-mount-crossing access inside service
  namespaces; no unchecked host-path I/O, `openat2` fallback or cross-filesystem
  copy/unlink publication. Dedicated retains filesystem-wide cooperative writer
  exclusion and its host-shared lock directory. Directory uses a permanent private
  regular `.ncsync.lock` in the allocated root, opened no-follow with nonblocking
  advisory exclusion. Validate owner, single link, private permissions and root/
  lock path-to-handle relationships before granting writes. Only explicit
  enrollment may create the lock; runtime and offline access open it existing-only.
  Never unlink/replace it on release or cleanup. Aliases of the same root must
  contend across processes/containers; distinct non-overlapping roots on one
  filesystem must coexist. Reject overlaps observable from enrolled namespaces
  where practical. Production Docker directory mode uses one service container
  with the allocated directory mounted and no other writer to that allocation.
  Single writer and non-overlapping allocations are deployment preconditions:
  there is no host-global ancestor registry or guarantee of detecting hidden
  overlaps. “No monopoly lock” means no filesystem-wide lock or host lock
  mount in directory mode, not lock-free concurrent service writers; the outer lock
  remains essential to the current SQLite VFS.
- **STO4 — Permissions and readers (C3):** Support ordinary non-root directory
  access, including group/ACL-granted access without owning the supplied root or
  ancestors. Do not chown/chmod them or unrelated siblings. New private objects
  must be service-owned: `control/` mode `0700`, ordinary private files regular,
  singly linked and mode `0600`. Check published directory/file permissions with
  `0755`/`0644` intent. With host-provisioned traversable parents, readers may access
  published content, preferably through a read-only mapping of `mirror/` only;
  they must not gain secrets, state, partials or retired objects. Only the service
  writes its allocated subtree. External rewrites, root replacement, ACL changes
  or nested mounts violate that premise; detect observable conflicts and preserve
  data without claiming resistance to a hostile host administrator.
- **STO5 — Filesystem semantics and shared capacity (C4):** Initially support
  local POSIX Linux-backed storage, including ordinary directories, volume
  subdirectories and bind-mounted subdirectories with the required semantics.
  NFS/SMB, FUSE, arbitrary filesystems and macOS-native runtime are outside scope.
  Both modes require regular streaming/random I/O, same-filesystem atomic rename,
  checked file/directory sync, usable replay object identities, private permissions
  and functional advisory exclusion. A bounded private enrollment probe must verify
  required API behavior, including inter-process lock contention through root-lock
  aliases and private status-endpoint permissions; it cleans only proven
  owned scratch artifacts. Checks and readiness must not probe by writing or repair
  permissions. Unsupported semantics block readiness, with no unsafe fallback.
  Probe success does not prove power-loss flush honesty. Docker Desktop host-share
  behavior is not assumed POSIX: the tested macOS bind contended between separate
  processes although independent opens in one process both acquired `flock`;
  socket `chmod(0600)` returned `EINVAL`, but creation under umask `0077` produced
  owner-only mode `0700`. Require the cross-process exclusion and owner-only socket
  properties; retain existing cross-process lock evidence without requiring a
  duplicate production-container test for the single-container deployment. Linux-
  backed Docker volumes contended in both same- and cross-process lock tests;
  Linux-host binds remain conditional on their own probe. Record Docker Desktop
  host-share behavior separately.
  Keep mirror, staging, index and retirement on one filesystem. Read capacity via
  `fstatfs` on the opened root; aggregate byte/inode accounting and recovery floors
  are service admission headroom, not exclusive physical reservation or quota
  guarantees. Handle ENOSPC, EDQUOT, inode exhaustion, EROFS and I/O failure in
  every phase, including index maintenance/deletion bookkeeping. Preserve the
  last complete object and unknown data. Do not repair/remount storage, administer
  quotas, scan/clean the entire filesystem or preallocate it. Establish the stable
  object-identity boundary across container recreation in step 1.2 and enforce it
  in 3.3: do not rewrite pending evidence, substitute names for proof or assume
  hashes establish directory identity. Ambiguous replay preserves copies and blocks.
- **STO6 — Status, assurance and session recovery (C5):** Expose `storage_mode`
  and bounded storage assurance separately from liveness, readiness and freshness/
  audit coverage: `dedicated_mount_verified` or `directory_identity_only`.
  Directory may be ready/current under its contract; lower assurance is not an
  error or restart reason. Dedicated may retain its protected host status socket;
  directory needs a private narrowly handled endpoint in `control/`, without a
  host lock mount. Use `unix.Bind`/`unix.Connect` with
  `/proc/self/fd/<controlFD>/<basename>`, verify stale sockets with no-follow
  metadata and remove only the verified owned socket with `unlinkat` through the
  control FD. Create under umask `0077` and verify owner-only socket permissions;
  do not rely on socket `chmod(0600)`, which returned `EINVAL` on the tested Docker
  Desktop host bind although mode `0700` was created successfully. The tested
  Linux-backed volume supports this with long roots. Live status takes no writer
  lock and opens no SQLite repository. Offline inspection acquires exclusion and
  opens existing state
  without enrollment, index creation/rebuild, migration or publisher replay; report
  unavailable if SQLite recovery would require prohibited mutation. Lost/changed
  session identity revokes all mutation capability: stop admission, cancel/join
  workers and release state and handles before opening a fresh validated session
  and replaying. Never un-revoke old handles or auto-enroll. If safe in-process
  release cannot be established, report the error and exit nonzero for delayed
  supervised restart; never reopen concurrently with uncertain old ownership.
  Probe storage as well as DAV at bounded intervals no greater than five minutes
  for recoverable outages, including startup, excluding time spent in an individual
  probe, blocked kernel I/O or supervised restart. Unsafe mismatches remain blocked
  until the expected tree is restored. Invalidate stale readiness after a failed
  refresh. If the storage-hosted status endpoint is unreachable, status must report
  unavailable rather than stale health; process/supervisor diagnostics remain
  available outside that endpoint. Release endpoint/session resources in order.

Directory mode reduces environmental assurance, not content verification,
ordered durability, ownership, independent audits or error checking. DATA3–6 and
DEL1–4 apply equally in both modes, including the revised DATA6 operator-intervention
contract. Step 1.2 may refine the uncertain primitive
contracts only with recorded evidence and corresponding requirements/plan updates.

### CAP — Supported workload and minimum allocation

For acceptance, interpret the requested 4 TB, 4 GB and 256 MB conservatively as
**4 TiB, 4 GiB and 256 MiB** respectively (binary units, bytes rather than bits).
These are design targets, not measured limits or a full-scale release-test
requirement. Full-envelope operation remains unverified until actually measured.
Do not present a design target as demonstrated support.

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
  architectures. Shared capacity is advisory admission headroom under STO5, not
  reserved physical space. Use existing 2 GiB/4 GiB boundary evidence where applicable.
- **CAP4:** Performance reports must state hardware, filesystem, allocated CPU,
  hard memory limit, effective application budgets, link latency/rate, dataset
  distribution and concurrency. Record peak RSS and container-charged memory,
  CPU, threads/goroutines, TCP connections, descriptors, bytes transferred,
  file throughput, scan/recovery duration and lag where available. State missing
  measurements and enforce applicable ceilings; do not infer full-envelope support
  from a small fixture, an unconstrained machine or a sparse-file-only test.

### REC — Unattended recovery and progress

- **REC1:** Continuous service must recover from dependencies without requiring a
  log reader, acknowledgement or manual restart. Normally keep probing in process;
  if session teardown cannot safely be established, exit nonzero and rely on a
  configured supervisor with delayed restart. Distinguish waiting for a
  dependency, per-item failure, unsafe identity/configuration and internal failure.
  Invalid credentials or permissions must not cause fast restart loops. Corrected
  credentials supplied through the supported secret-file mechanism must be picked
  up automatically; other configuration changes may require a supervised restart.
- **REC2:** Use a shared dependency retry budget, exponential backoff and jitter,
  not multiplicative worker × request × pass retries. Honor both HTTP forms of
  `Retry-After`, including a delay longer than the normal backoff cap. Recheck
  network/DNS/TLS and storage at finite intervals; document the maximum probe
  interval, no greater than five minutes between completed probes and the next
  attempt (STO6), excluding server-directed delay. Once dependencies clear, begin
  the next attempt within that interval plus scheduling delay; validated open,
  SQLite recovery and publication replay can take additional time.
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
  selected server/account/root and mode-specific storage identity (STO2). A matching
  path or etag alone is insufficient. Dedicated must prevent underlying-path writes
  on missing/unexpected mounts; directory must block observable root/descriptor
  mismatches, within its stated missing-mount detection limit. Never automatically
  adopt unrelated files. Restoration of expected storage must resume safely (STO6).
- **DATA2:** Hold mode-appropriate cooperative exclusion (STO3), even when state
  paths differ: dedicated filesystem-wide, directory same-root. Reject observable
  overlaps; directory allocations must be non-overlapping, without promising
  hidden ancestor/descendant or alias detection. Keep private state/staging outside
  the remote namespace. Access filesystem objects through a confinement boundary
  that does not follow symlinks out of the owned tree. Do not delete unowned data.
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
  untrusted. Recover valid transactions when safely possible under the validated
  mirror identity. If detected state corruption or loss cannot be safely recovered,
  preserve existing state and mirror files, block synchronization and report
  unavailable for operator intervention; automatic index rebuild is not required.
  No supported production repair command is implied. If state artifacts disappear
  completely, the current first-index check cannot necessarily distinguish that
  loss from first use; previously existing files remain unproven and must not be
  deleted or claimed without verification. If a rebuild is performed through a
  separately supported path, revalidate local files and disable deletion of
  unproven ownership. Preserve contradictory identity evidence. Never silently
  discard corrupt middle records and trust later directory-complete markers.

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
  atomic rename, locking, durability and permission semantics in both modes under
  STO5. Unsupported required semantics block readiness; checks remain read-only.
  Isolate unsupported items and name collisions without lossy name rewriting or
  overwrite. Preserve empty directories and zero-byte files. Bound path/depth
  inputs explicitly.
- **RES2:** Maintain byte/inode admission headroom for state/recovery, and admit
  replacement work using aggregate in-flight reservations, not one free-space
  check per worker. These are service accounting, not exclusive physical space
  or quota guarantees on shared storage (STO5). Handle quota and inode failures
  even when free-space reports look sufficient. On capacity, read-only or I/O
  failure, stop unsafe mutations and retry probes; never remove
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
  file, explicit storage mode/root and mode-specific mount identity (STO1),
  selected folder and deletion policy. Separate advanced resource tuning.
  Define precedence, units, ranges, defaults, unknown-key errors
  and schema version. Validate cross-field and memory/space relationships before
  mutations; provide a secret-free configuration/deployment check command.
- **CFG2:** Default to continuous service, verified HTTPS, checksum verification,
  automatic push fallback, nonzero reconciliation/audit schedules and bounded
  resources/logs. One-shot is an explicit command, not an inherited service flag.
  No production deployment may depend on disabling certificate verification.
  Support private trust roots explicitly where needed.
- **CFG3:** Credential rotation must preserve mirror identity. Server/account/root
  or storage-mode/binding changes must not silently reuse ownership or completion
  records (STO2). Require explicit fresh enrollment for intentional identity changes,
  preserving the original allocation and state; no automatic rebinding or mode
  conversion. A source root is path-bound with pinned identity when available;
  do not silently follow a moved folder or treat its old path as empty.
- **CFG4:** Version state and configuration. Migrations must be restartable and
  preserve a usable old generation until the new one is durable. Reject unsupported
  downgrades without rewriting state. Document rollback or safe index-rebuild
  behavior; reuse of existing bytes requires verification, and old completion
  markers are not ownership or durability proof.
  For refactoring 2, no production deployment exists: old-to-new configuration or
  enrollment migration, aliases, dual-format writers and mode conversion are not
  required. Preserve existing developer data and validate with fresh disposable
  enrollments. Reject incompatible enrollments before rewriting them. Useful
  internal index migration/rebuild machinery may remain.
- **CFG5:** Provide a Docker deployment and systemd unit recipe for Raspberry Pi
  OS covering both storage contracts, non-root permissions, boot
  ordering, delayed restart, bounded logs, graceful stop and health. Review the
  unit statically and exercise Docker in isolated Linux; actual systemd installation,
  boot/restart and host log retention are not required evidence. Other supervisors
  are out of scope. Health must not cause restarts solely for an external outage.
  Uninterruptible kernel I/O or a stopped host requires host recovery; a stopped
  application cannot correct wrong images or disabled startup.
  Dedicated provisioning retains independent mount verification and a shared
  protected filesystem lock directory. Directory runtime needs only its persistent
  writable allocation and read-only configuration/secrets, without device control,
  privileged mount operations or `/run/lock/ncsync`; the host is responsible for
  storage/mount availability, persistent non-overlapping roots and reader access.
  Directory-mode Docker production uses one container mounting the allocated
  directory and no other writer to it; container recreation uses the same
  persistent allocation. Configure automatic delayed restart for process failures.

### OBS — Status and flash-conscious diagnostics

- **OBS1:** Expose bounded machine-readable status and a concise status command,
  independent of an external monitoring service. Distinguish liveness, dependency
  readiness, work progress and freshness/coverage. Include last successful full
  enumeration and content audit, oldest pending work, durable progress age, retry
  deadline, blocked reason, deletion holds and verification exclusions. A current
  mirror means all due required work succeeded, not just that a socket is open.
  Include mode and storage assurance separately (STO6), without implying dedicated
  environmental proof from directory readiness or conflating it with source
  checksum/version assurance. A failed disk refresh must invalidate stale readiness;
  status access must obey live/offline exclusion and inspection rules. When a
  storage-hosted endpoint is inaccessible, report unavailable rather than stale
  readiness; external supervisor status/logs can distinguish a process outage.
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

### Test scope for dedicated storage

Dedicated mode currently remains implemented and its product contracts above
remain unchanged; its future decommissioning is planned, not implemented.
For the interrupted [test-suite refactoring](archive/test-suite-refactoring/README.md),
the user excluded scenarios requiring a real filesystem root mount specifically
for dedicated (full-access disk) mode from that plan's required test or CI
gates. Those exclusions are historical, not passes or evidence that real-mount
behavior was verified.

Keep applicable deterministic dedicated-mode checks that do not require a real
root mount. Preserve required directory-mode, non-root permission, storage
confinement, recovery, data-integrity, real-service and resource evidence.
When an excluded dedicated fixture also exercises mode-independent behavior,
retain that behavior in an appropriate directory-mode or other in-scope test;
record its evidence boundary rather than assuming equivalence.

For a release, record the tested requirements, commands, environments and results,
along with any unverified behavior. Distinguish deterministic fault injection,
isolated real-Nextcloud integration and Linux tests from physical-device evidence.
Do not infer full-envelope, long-run, physical power-loss or actual systemd/boot
behavior from bounded fixtures. The completed refactor's historical evidence is
in the [archive](archive/refactoring-1/README.md).
