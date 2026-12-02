# Production architecture proposal

Status: design for the refactor; **not implemented**. The
[requirements](requirements.md) define acceptance, the
[operational review](operational-review.md) supplies case-by-case evidence and
checks, and [current architecture](architecture.md) describes the PoC.

Step 1.2's [decisions and experiments](refactor-step-1.2.md) refine the proposed
interfaces and barriers. It selected pure-Go SQLite for implementation after
routine-churn and bounded generation/rebuild/migration trials at the minimum
allocation. This remains a design choice, not production behavior or device
acceptance.

## Direction

Replace the recursive pass plus buffered JSON log with a supervised reconciliation
engine, durable bounded work index and explicit filesystem operation journal.
Retain useful DAV/push/resume behavior only after verifying it against the new
contracts. No compatibility constraint requires preserving the PoC architecture.
Keep a single portable Go service; a separate database server, message broker or
external monitoring system must not be necessary to recover normally.

Favor standard Go facilities and mature maintained libraries over new machinery.
Use simple indexed batches, bounded worker loops and explicit recovery steps;
introduce more elaborate algorithms only for a measured requirement. Keep code
and package boundaries readable and ownership clear. The refactoring plan's
[implementation approach](refactoring-plan.md#implementation-approach-simple-proven-and-readable)
provides reuse candidates and a maintainability check for every stage. Component
boundaries below describe responsibilities, not mandatory separate packages.

### Components and ownership

| Component | Owns | Boundary |
| --- | --- | --- |
| Configuration/enrollment | Typed immutable config generation, secret-file refresh, source and volume binding | Validates before mutations; credentials are not identity. |
| Runtime controller | Dependency states, scheduling, retry budgets, cancellation, watchdog heartbeat | One authority for backoff; network failures do not trigger process restart. |
| Volume guard | Expected mount/volume, mirror descriptor, destination lock, directory handles, capability probes | Required before state open or mirror creation; revalidates on storage errors/remount. |
| DAV adapter | Validated streaming listings, confined paths, conditional GET/range, transport lifecycle | Bounded input and deadlines; returns classified outcomes, never silent omission. |
| Reconciler | Scan generations, observations, policy evaluation, dirty descendants, fair work queues | Etag/push are hints; complete enumeration is authoritative only within its limits. |
| Transfer workers | Staging, version-bound checkpoints, digest validation | Fixed workers; admission reserves space and descriptors. |
| Publisher/recovery | Durable intent, replacement/deletion steps, replay and namespace sync | Sole owner of mirror mutations; journal and files are reconciled after every crash. |
| State repository | Transactions, indexed observations/ownership/operations, bounded cache, migration | Durable errors fail completion and reach controller/status. |
| Maintenance | Fair rotating scrubs, remote byte audits, orphan sweep, state reclamation | Independent of source etags; bounded budgets and persistent cursors. |
| Status/diagnostics | Snapshot, counters, bounded reason samples, rate-limited logs | No per-path metrics labels; status is authoritative during suppression. |

## Runtime state and dependency recovery

The controller exposes `starting`, `recovering`, `syncing`, `idle`, `waiting` and
`blocked`, with separate dependency and coverage fields. These are not a single
healthy/unhealthy bit. `idle` with unresolved item failures is incomplete, not
current. `waiting` has a reason and next probe; `blocked` denotes unsafe identity,
unsupported configuration or required external correction. Safe probes continue
where useful. No operator acknowledgement is required after an ordinary outage.

Proposed initial retry policy: jittered 1 second to 5 minutes for transient
dependencies; at most 5 minutes between storage/auth/TLS recovery probes. Respect
longer server `Retry-After` without allowing push hints to bypass it. Refresh a
configured secret file before authentication probes and reconnects; a bad refresh
does not expose the secret or change the enrolled account. Recreate failed
transports, close stale idle connections and perform fresh DNS resolution on new
dials, with normal dual-stack fallback. Do not cache an IP indefinitely.

Have one dependency circuit per server/storage domain and bounded per-item
cooldowns; a million failures must not become a million timers. Persistent due
work is queried in batches. A broken object yields to other objects. Fairness
must allow discovery, retries and large transfers to progress simultaneously.

Use monotonic deadlines while running. On reboot/clock correction, revalidate
persisted deadlines and absence evidence; a clock jump must not expire a deletion
hold prematurely. Shutdown stops admission, cancels network work and attempts
bounded checkpoint/commit completion. Forced termination must remain safe at any
step. A watchdog tests controller/worker progress appropriate to the current phase,
not merely the last completed file: slow transfers and intentional backoff are
valid progress states. Go cancellation cannot guarantee interruption of kernel
filesystem I/O; host recovery is part of the deployment contract.

## Storage identity and namespace

Prefer one persistently mounted service volume containing sibling `mirror/` and
private `control/` directories. Staging lives under `control/` on the same
filesystem, with fixed-size opaque names, not remote basenames. Consumers receive
only a read-only mapping of `mirror/`. State and private artifacts cannot collide
with a remotely supplied filename.

Initial enrollment is explicit and writes a durable mirror descriptor after the
deployment has verified its expected volume. Bind the descriptor to source URL,
account, selected root and available stable IDs; record a random mirror ID and
host-provided expected filesystem/volume identity. A service-created sentinel
alone cannot distinguish an absent mount before first enrollment. The deployment
must supply mount identity/readiness independently; do not bootstrap automatically
on any empty directory that happens to have the configured name.

Open and retain a verified root handle, use relative no-follow operations and
validate mount/volume continuity. Never fall back to pathname creation after a
disconnect. A new mount requires fresh handles and identity checks; do not keep
using the detached old filesystem. Take a destination-level lock in the verified
volume, independent of the configured state path, and reject ancestor/descendant
mirror overlap. Lock loss or identity uncertainty stops mutation. Unsupported
filesystem semantics are a persistent status reason, not permission to weaken
durability silently. Exact Linux APIs and bind-mount detection need target tests.

## Durable index and mutation protocol

Use an embedded transactional on-disk index with bounded cache and indexed batch
iteration. Step 1.2 selected pure-Go SQLite via `modernc.org/sqlite` v1.64.0 for
the implementation plan: it supplies transactions, indexed range queries,
integrity checks and incremental page reclamation without a separately maintained
bbolt-style index set. Linux arm64, arm and amd64 cross-builds pass; the experiment
ran only on arm64. Revalidate the pinned driver's platforms and Go support when
updating it. Do not add CGO or an interchangeable-backend framework. The
filesystem operation protocol is required regardless of the selected database;
database transactions do not atomically commit external file renames.

The [1.2 routine-churn evidence](refactor-step-1.2-churn.md) supports page
reuse/incremental auto-vacuum, not ordinary full `VACUUM`, on the minimum profile.
The [generation/rebuild/migration trial](refactor-step-1.2-generation.md) then
passed at 200k small files plus directories/large-size records, 256 MiB/one CPU,
with concurrent TLS/XML work and a reasoned additional service allowance. Its
tested 80 MiB Go soft limit / 4 MiB cache profile uses synced bounded writes and
advisory Linux cache-reclaim hints; another kernel/filesystem must be measured.
The observed two-generation file peak was 176.6 MiB with a sub-MiB journal. A
separate 1 GiB additional free-space / 16-inode floor is proposed for a full
generation transition at the experimental 256 MiB DB cap; it remains subject to
filesystem, quota and device verification. Ordinary `VACUUM`, actual production
service allocation and device acceptance are not established by these trials.

Persist mirror/schema identity, config/policy generation, observations and scan
completion, owned entries/local digests, unresolved work, deletion candidates,
checkpoint references and operation intents. Store partial scan observations
separately from committed absence evidence. Durable dirty/work records must
prevent an old parent etag from hiding an unfinished descendant.

Publication protocol:

1. Reserve replacement and recovery capacity. Download into owned staging while
   keeping the complete destination. Bind to a strong validator when available;
   otherwise use explicitly reduced-assurance revalidation. Validate body bounds,
   checksum and source version; keep a local digest.
2. Sync staged bytes and required metadata, then its containing namespace. Commit
   a durable operation intent with expected old/new identity and digest before
   changing the destination.
3. Publish by same-filesystem atomic rename for ordinary files; sync affected
   directories. For file/directory type changes or conflicting renames, journal
   moving the old owned object into a private retirement slot before installing
   the prepared new object. Never recursively destroy it to start a download.
4. Only after durable publication, transactionally mark content complete and
   resolve its work. Remove retired artifacts in replayable bounded batches.
   Directory completion requires all required children and removal outcomes;
   verification exclusions/errors remain explicit coverage records.

Recovery inspects each unfinished intent and validates destination/staged/retired
objects. Finish an already durable publication or restore the retained complete
object and reschedule. Repetition is safe. A state write failure after publication
leaves replayable work, never a successful pass. Group commit may amortize syncs
for small files only if every completion still follows the required barriers.

Deletion uses durable absence candidates followed by a journaled move into owned
private retirement, durable namespace updates, and idempotent reclamation. Do not
remove unknown descendants: unexpected local data blocks removal of that scope
and is surfaced in status. Retirement exists for transaction recovery, not as
an unlimited recycle bin. A storage failure pauses reclamation and publication;
it does not authorize dropping the recovery evidence.

For damaged state, preserve a bounded diagnostic artifact, stop trusting its
ownership/completion, and rebuild from source plus local validation under a valid
independent descriptor. Cleanup may remove only artifacts whose ownership is
proved. If descriptor/volume/source identity cannot be established, wait for
correction or explicit enrollment rather than guessing. Reserve migration and
recovery space; unsupported newer schemas open read-only for diagnosis or fail
without rewriting them.

## Discovery, absence and audits

Initial proposed schedules are a 60-second incremental check, a rolling full
enumeration due every 24 hours, and local/remote content audits targeting a
30-day cycle under a configured I/O/bandwidth budget. These are proposed defaults,
to be measured on representative trees and links. The 24-hour scan is resumable
and bounded, not an all-at-once in-memory tree. Report actual coverage ages and
missed targets if a large backlog exceeds a budget. Push only accelerates checks.

Stream DAV XML into bounded disk-backed scan observations. Enforce response-byte,
entry, nesting and per-field limits; reaching a limit is incomplete work, not an
empty result. Validate each href exactly once against origin, root and expected
depth; preserve legal name bytes/encoding and reject ambiguous aliases. Parse
response and property statuses, distinguishing required from optional properties.
A syntactically complete successful response can still be semantically wrong;
the service cannot prove a SaaS server's listing completeness.

Use scan generations and pre/post directory observations to detect ordinary
parent/child races; revisit dirty generations without starving the rest of the
tree. A changing tree is not a remote snapshot. Do not commit an old etag over a
later failed observation. Stable IDs help detect replacement/rollback but cannot
be assumed globally permanent or sufficient on their own.

Proposed deletion default: two independent complete absence observations at
least 10 minutes apart and a 24-hour grace from the first absence. For a formerly
populated root becoming empty, or a batch exceeding either 100 entries or 10% of
owned entries, extend the hold to 72 hours and require a fresh complete scan at
expiry. Count affected descendants, not just missing direct directories. Persist
one candidate generation so repeated identical scans do not restart its grace;
reappearance, identity change, access uncertainty or policy change invalidates
evidence. These values are configurable, validated and shown in status. They do
not require human approval, and persistent server-side loss will eventually
propagate under the selected policy. Deletion-disabled mirrors still report
retained data and consume storage; they are not automatically pruned for space.

Local scrub reads bounded batches and checks stored digests; repair from the
source on mismatch. A distinct remote byte audit performs unconditional reads
to detect content changes hidden by unchanged etags/checksum metadata. Budget
these reads explicitly on low-bandwidth installations and expose when full
coverage cannot meet the configured target. No checksum detects authoritative
server corruption as historical damage without independent history.

## Minimum-resource profile and performance evaluation

The [CAP requirements](requirements.md#cap--supported-workload-and-minimum-allocation)
are mandatory design inputs: a mixed 4 TiB live mirror, including 200,000 small
files across folders and large files up to 4 GiB, must work with 256 MiB and one
logical CPU core. Extra memory, swap or the other physical cores are not implicit
capacity dependencies. Directory entries are additional to the small-file count.

The following are proposed production configuration fields/defaults, **not current
PoC settings**. All are optional. Default to **1 GiB memory and unlimited network
bandwidth**; an explicit **256 MiB** memory setting must satisfy the full required
envelope. Validate and report the effective profile at startup and through status.

| Proposed setting | Default | Meaning |
| --- | --- | --- |
| `resources.memory_budget` | `1GiB` | Total service planning envelope; include runtime, buffers/caches and container-charged memory. Support an explicit `256MiB`; pair with the supervisor's hard memory limit. |
| `resources.go_memory_limit` | derived; initial candidate `768MiB` at `1GiB`, `80MiB` at `256MiB` | Soft Go-managed memory limit with non-Go/charged-memory headroom; derive from the effective budget, including budgets above 1 GiB. Not an RSS cap. |
| `resources.cpu_parallelism` | `auto` | No fixed application CPU cap; use allocation-aware Go runtime scheduling. An explicit value restricts executing Go threads; a CPU-time quota is a separate deployment option. |
| `resources.download_workers` | `auto` | Resource-derived bounded concurrency shared by downloads/audits; an explicit value sets a maximum. |
| `resources.listing_workers` | `auto` | Resource-derived concurrent streaming listings, not recursive goroutines; an explicit value sets a maximum. |
| `resources.http_requests` | `auto` | Shared resource-derived admission for active HTTP requests/HTTP2 streams, including OCS and retries; optionally restricted. |
| `resources.tcp_connections` | `auto` | Shared resource-derived admission for connecting, active and idle TCP sockets including push; optionally restricted. |
| `network.bandwidth_limit` | `unlimited` | Optional aggregate inbound plus outbound application-byte cap across all network work, e.g. `10MiB/s`; omission does not throttle. |
| `network.bandwidth_burst` | `1MiB` when rate-limited | Maximum aggregate token-bucket burst, not an extra allowance per worker/connection; unused when unlimited. |
| `network.audit_bandwidth_limit` | `unlimited` | Optional remote audit sub-limit, e.g. `2MiB/s`; also obeys any aggregate cap. Normal work keeps scheduling priority. |

### Step 2.4 implementation boundary

The isolated runtime planner currently accepts `resources.{memory_budget,
go_memory_limit,cpu_limit,worker_limit,http_request_limit,
tcp_connection_limit,network_bandwidth,audit_bandwidth}` (environment overrides
use the corresponding `NC_*` names; byte rates use `/s`, and `unlimited` disables rate
limiting). `cpu_limit` lowers the CPU value used to derive automatic concurrency;
it does not throttle CPU time. Linux detection reads cgroup-v2 or cgroup-v1 CPU/memory limits and
`RLIMIT_NOFILE`; other supported build targets use available CPU and descriptor
information. Effective memory is the lower of the configured and detected hard
limit, and budgets below 256 MiB are rejected. The Go soft limit follows
`B - max(176 MiB, B/4)` unless an explicitly lower value is configured; cache
target is `B/64`.

Initial class ceilings are `ceil(2*C)` download slots plus `ceil(C)` listing
slots. Their combined active-worker gate is clamped by an 8-MiB-per-worker
coarse memory allowance and the optional worker ceiling. Active HTTP requests
are bounded by workers and the optional request ceiling. TCP sockets are bounded by request demand, the optional socket ceiling,
and descriptor soft limit minus 32 reserved descriptors. One request slot is
reserved for OCS/push control when the effective request limit is above one; a
one-socket plan shares one request slot and disables optional push. Connecting,
active and idle sockets retain permits until close. The default dial path disables
speculative dual-stack racing so every candidate socket is admitted, while address
fallback remains sequential. A shared token bucket caps inbound/outbound body and
push-message bytes with at most a 1-MiB burst. HTTP read chunks divide the burst
across request slots and reserve 64 KiB for a bounded push message.
`audit_bandwidth` provides an
optional second token bucket whose waits are followed by aggregate admission; no
audit worker is connected yet. DAV/push throttling waits are
cancellable and excluded from their peer-idle timers. Worker, queue, descriptor,
memory, aggregate staging-byte and inode reservations are bounded permits.

These formulas and caps are implemented heuristics, not measured production
profiles. The byte/inode limits bound concurrent reservations only; inspection of
free space/quota, recovery reserves and durable staging reservations belong to
Step 3.2. The plan and transport hooks remain disconnected from the CLI runtime.
Status exposure, audit rate/fairness integration, full engine work submission,
workload adaptation and scale measurements remain with their owning later steps.

Do not copy the PoC's six downloads/four listings, 256 MiB Go soft limit or
400 MiB Compose hard limit into the minimum-resource production profile. Start
with a bounded SQLite page-cache target of **4 MiB per connection** at 256 MiB
(no more than two open DBs during generation maintenance), worker-owned streaming
buffers (proposed 256 KiB per transfer) and batched work instead of tree-sized maps; these
allocations belong inside the Go budget, not on top of it. Measure TLS/parser/DB
allocations, thread stacks, mmap residency and charged dirty file cache. A soft
limit does not prevent a kernel OOM; bounded dirty-write windows, cache management
and supervisor-specific validation must keep charged memory within 256 MiB.

The older 160-MiB soft-limit/16-MiB cache starting point above is not validated:
the routine trial used **80 MiB / 4 MiB** with 128-ID mutation batches and
32-page incremental reclamation. It measured a 233.7-MiB cgroup peak, including
live TLS/XML work and a retained 48-MiB allowance. The generation trial used the
same profile and measured 212.2 MiB peak with 43.8 MiB remaining. See the linked
experiments for the allowance, observed file peak and proposed **1-GiB/16-inode
additional routine reserve** plus a separate same-sized starting reserve for a full
generation transition. These reserves, schema-space limits and future production
allocations remain proposals to verify on actual filesystems/devices.

Scale the Go soft limit and bounded index/metadata caches and work batches from
the effective memory budget. An initial formula candidate is to reserve the larger
of 176 MiB or 25% of the budget for non-Go/charged-memory use; this yields the
measured 80 MiB soft limit at 256 MiB and proposed 768 MiB at 1 GiB. A demand-filled
SQLite cache target of `B/64` per connection yields 4 MiB at 256 MiB, 16 MiB at
1 GiB and 32 MiB at 2 GiB. Only the 256 MiB profile has been measured; verify
rather than assume these formulas cover actual charged memory. Other caches/batches
must share the remaining budget, not independently claim it. Do not retain the
minimum profile's fixed cache ceiling when more memory was explicitly assigned,
impose a 1 GiB internal cap, or preallocate spare RAM just to fill the budget.
Evict/shrink under pressure.
Above-1-GiB benchmarks must show reduced I/O, allocation or improved throughput
on cache-sensitive work where useful; a network-bound workload need not consume
more memory. Memory-driven scaling never bypasses explicit CPU/request/socket
ceilings; automatic concurrency can adapt within the effective resource envelope.

With CPU options omitted, leave allocation-aware runtime scheduling in control
instead of forcing `GOMAXPROCS=1` or applying an application CPU-time throttle.
Use available cores when beneficial. Base automatic worker/request/socket
admission on effective CPU allocation, the memory budget, descriptors and server
constraints; evaluate these together rather than equating host core count to
network concurrency. Recompute bounded admission as workload/resources change,
without overriding explicit restrictions. The one-core benchmark allocation must
not become a fixed default for larger allocations. Go may maintain additional
OS threads for runtime and blocking I/O. Bounded resizable worker pools, bounded
queues and measured thread/goroutine growth prevent file-count amplification
without an arbitrary OS-thread cap that crashes the runtime.

For a one-core/256-MiB test, two download slots, one listing slot, three active
HTTP requests and four TCP sockets including push are an initial **measurement
candidate**, not universal defaults or required manual settings. Validate and
tune automatic admission on that allocation and on larger ones. Record selected
values and why admission changed in bounded status diagnostics. Lower explicit
settings must still make progress; for example, with only one connection slot,
disable optional push and serialize HTTP work.

Use a process-wide connection admission/pool boundary across DAV, OCS, push,
reconnects, redirects and any service-owned TCP DNS fallback. Count dial races and
idle sockets; per-host idle-pool settings are not total connection caps. HTTP/2
multiplexing must not bypass active-request limits. Reconnection releases obsolete
sockets before taking new slots. Keep control/discovery work fair when all download
slots are occupied; maintenance cannot allocate extra transfers outside the pool.

When configured, bandwidth admission must be shared across transports and requests, with cancellable
bounded read/write chunks. Count metadata, push and failed/retried bytes as well
as useful payload. A limiter wait is not a stalled peer: arrange body-idle timing
around actual network reads, and bound listing deadlines with configured throttle
time in mind. Outage recovery must not release an accumulated unlimited burst.
The application cap excludes protocol headers/handshakes below the metered layer,
DNS and retransmission overhead; a strict link-rate limit requires deployment
shaping, not a misleading payload-only claim. Preserve control-work fairness
within the same total cap even when a user sets a very low rate.

Capacity does not imply an arbitrary completion-time promise. Unlimited is the
default, so actual throughput is bounded by the device, network and server. As
an example of optional restrictions, at 10 MiB/s one
4 TiB payload pass alone needs about **4.85 days**; at the 2 MiB/s audit sub-limit
it needs about **24.3 days**, before request, disk, hashing and retry overhead.
The proposed 30-day audit target is therefore feasible only with sufficient
remaining bandwidth/uptime under those example caps; fresh synchronization takes priority and status must
show overdue coverage. At lower configured rates, report a revised lower bound
and achievable coverage rather than silently disabling audits or exceeding caps.

Release performance evidence must include:

1. Real-I/O mixed-tree initial sync at the full 4 TiB envelope with the 200,000
   small-file population, large-file additions and documented directory count;
   separate small-file-heavy and single-wide-directory metadata benchmarks.
2. Exactly 4 GiB files and offsets around 2 GiB/4 GiB through download, checksum,
   checkpoint/resume, replacement and restart; repeat on ARMv7 if supported.
3. Warm/no-change checks, full enumeration, local scrub/remote audit, index
   rebuild/compaction and bulk changes/deletion holds at full index population.
4. Network loss/reconnect, disk pressure and multi-day recovery with concurrent
   normal work and maintenance, using the minimum CPU/memory allocation without
   swap. Peak charged memory must stay within the hard limit with no OOM kills;
   verify socket/request caps, bandwidth rate plus bounded burst and bounded
   threads/goroutines, descriptors, disk work and logs throughout.
5. Throughput, CPU cost, peak RSS/charged memory and convergence/coverage ages
   with limiter waiting distinguished from device/server time. Validate selected
   larger profiles separately, including the 1 GiB default and a budget above
   1 GiB on suitable hardware, demonstrating effective demand-driven cache/batch
   scaling. Verify automatic CPU/concurrency uses larger allocations when useful
   and obeys explicit restrictions; a default run must not inherit a one-core
   or fixed worker/socket cap. Exercise unlimited networking and optional
   aggregate/audit caps;
   do not advertise minimum-profile support from
   an unconstrained run. Generated/sparse fixtures are useful for boundary tests
   but do not replace full-volume real-I/O measurements on target storage.

These are required release measurements, not benchmark results already obtained.

## Configuration contract

The production interface should offer one versioned file, validated environment
overrides and secret-file references. Proposed precedence is built-in defaults,
configuration file, then explicit environment overrides; reject unknown `NC_*`
keys and conflicting password/password-file sources. A legacy environment adapter
may ease migration but must not silently reinterpret unsafe combinations. Keep
the common setup small: source URL/account/folder, app-password file, persistent
volume/enrollment identity and deletion policy. Ship measured small-device profiles
with advanced worker, cache, response, bandwidth and storage limits. Use the
1 GiB/unlimited-bandwidth defaults above, with a supported 256 MiB profile;
memory and bandwidth restrictions
must not require users to calculate internal buffer sizes or edit code.

Use explicit `serve`, `sync-once`, `status`, `check` and `enroll` operations (names
proposed). `check` validates syntax and, when requested, read-only deployment
readiness without enrolling or changing user data. `serve` cannot inherit a
one-shot environment switch. Only secrets refresh live initially; other config
changes are validated as a generation at restart. State records which policies
require re-enumeration, re-verification or invalidation of partials. A changed
source/disk requires explicit re-enrollment; a rotated app password does not.

Deployment documentation must explain disk sizing for complete data plus active
replacements, checkpoints, retirement, index maintenance and image extraction;
reservations cannot guarantee other host writers leave the space untouched.
State/startup/log controls belong to the actual supervisor, with tested recipes
for Pi Linux, RouterOS and Home Assistant. Compose remains development/integration
tooling as required by project standards; it is not a substitute for those recipes.

## Status and bounded logging

Provide a local bounded status interface usable by the deployment health probe
and a human-readable command. Keep network exposure disabled by default. Snapshot
work counters, oldest due work, progress/checkpoint time, retry reason/deadline,
capacity headroom, scan/audit ages, policy generation, deletion holds, exclusions
and a capped list of item failures. An optional metrics endpoint uses fixed labels;
no filenames, URLs or account IDs as labels. Status must remain available during
an outage and log suppression, without requiring durable writes on every retry.

Proposed default log profile, to enforce in the implementation and release tests:

- Emit structured single-line events to one stderr sink; text/JSON formatting
  must obey the same limits. No application log files in the mirror/control tree.
- Log a bounded initial failure and recovery; aggregate by finite component/error
  class, with at most 64 aggregation buckets and messages capped at 2 KiB after
  redaction. Include counts and a capped safe example, not every failing path.
- Apply a process-wide byte token bucket of 1 KiB/minute with a 16 KiB burst to
  **all** normal events, including warnings/errors and transition flapping. Reserve
  part of that same budget for recovery summaries. Target at most 2 MiB/day of
  emitted outage logs and 24 KiB/day idle logs; no periodic per-pass info entries.
  Size encoded bytes, not just message strings. Hourly summaries are sufficient
  for a persistent unchanged condition.
- Bound the asynchronous sink queue (proposed 64 KiB), drop/coalesce on pressure
  and expose lost/suppressed counters in status. A blocked logger must not hold a
  state/volume/worker lock. A sink failure must not recursively log itself.
- Default host retention target: 16 MiB per service, including active and rotated
  logs, with explicit driver/journal limits and measured overhead. Runtime/host
  logging may need a shared quota if per-container limits cannot cover recreations.
  stdout/stderr, panic dumps and supervisor restart messages also need host caps.
  In-process limits reset on restart, so supervisor backoff/rate limiting is
  required to keep crash loops within the deployment write budget.
- Opt-in debug capture automatically expires (proposed 15 minutes) and stops at a
  4 MiB byte cap, still using bounded retention/queues. Never dump credentials or
  raw HTTP bodies. Do not enable persistent debug in production examples.

The current Compose rotation is 3 × 10 MB and already limits retained Docker
logs for that container. It does not rate-limit emission or protect other
supervisors; production claims require the complete pipeline above. Detailed
budgets are design starting points, not measured hardware guarantees.

## Refactor sequence and release gates

The [refactoring plan](refactoring-plan.md) compares this proposal with inspected
PoC code and defines ordered substeps, validation gates and cross-session handoffs.
Its six major stages group separately invoked execution steps. Each session runs
only the user-selected step ID, writes validation/handoff evidence and stops;
passing a gate never authorizes automatic continuation. None is implemented by
this document:

1. Resolve contracts/store/filesystem decisions and establish baseline evidence,
   pinned lint tooling and the isolated Nextcloud/proxy integration stack.
2. Establish configuration/enrollment, volume confinement/locking, the classified
   controller, shared resource admission and bounded status/logging.
3. Introduce the transactional index and sole journaled publisher/recovery owner,
   including failure injection, migration and safe index rebuild.
4. Replace recursion with disk-backed generations, validated DAV, fair bounded
   workers, version-bound transfers/resume and confirmed absence; switch the engine
   only after its complete end-to-end gate passes.
5. Add independent scrubs, remote byte audits, artifact/state maintenance and
   long-running recovery/resource validation.
6. Deliver platform packages/recipes and close full-volume, actual-device,
   power/remount and multi-day release evidence for every operational case.

Integration tooling moves to the first stage so later components receive real
Nextcloud validation as they land. Every stage ends with the standard lint/vet/race
checks plus its specific fault, integration and platform checks; a failed or
unavailable required check leaves the gate open.

No gate is satisfied by the current unit tests alone. Record chosen storage
engine, supported filesystem matrix, measured resource envelopes and exact
deployment guarantees before calling the replacement production-ready.
