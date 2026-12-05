# Step 1.2 — Decisions and representative experiments

Selected step: **1.2**; status: **passed**. Date: 2026-12-02. These are design
contracts and experiments, not implemented behavior. The [stage card](refactor-stage-1.md#12--decisions-and-representative-contract-experiments)
and [requirements](../../requirements.md) remain authoritative. The 1.1 predecessor
handoff was reviewed; direct lint, vet and race commands passed again before
this work on Go 1.27.4 / golangci-lint 2.15.0, darwin/arm64 (race cached).

Latest evidence: [metadata churn and incremental maintenance](refactor-step-1.2-churn.md)
and [full generation, rebuild and migration](refactor-step-1.2-generation.md).
Routine churn passed at 200k small files, 233.7 MiB peak and 22.3 MiB headroom.
The full-generation profile passed at 200k records with a 212.2 MiB peak, 43.8 MiB
headroom, and no cgroup limit/OOM events. Linux/device and production-service
acceptance remains pending under its mapped owners. Historical measurements below
are retained; use the two linked records for current trial profiles.

## Store and experiment

**Selected implementation choice:** pure-Go SQLite via `modernc.org/sqlite`
rather than bbolt. SQL transactions and indexed range queries cover independent
observations, ownership, work, due times, absence and intents without maintaining
application secondary indexes. SQLite offers per-connection cache targets,
`mmap_size=0`, integrity checks and incremental reclamation. Its cache setting
is a suggestion for SQLite's page cache, not a bound on allocator, query, OS cache
or container memory. Limit the pool and verify settings on every connection.
Driver v1.64.0 supports Linux arm64, arm and amd64 without CGO; use the exact libc
version specified by the driver. The experiment pins this dependency separately;
the application has **no new dependency**. Journal and `FULL` synchronous mode
depend on the filesystem honoring barriers. bbolt is maintained and transactional,
but its mmap is OS-cached, can strain 32-bit address space, and its secondary
indexes need application maintenance; long reads delay page reuse and shrinking
requires a copy. Neither store makes external renames transactional. Sources:
[driver/platforms](https://pkg.go.dev/modernc.org/sqlite@v1.64.0),
[bbolt caveats](https://github.com/etcd-io/bbolt#caveats--limitations),
[SQLite PRAGMAs](https://sqlite.org/pragma.html),
[VACUUM](https://sqlite.org/lang_vacuum.html).

### Original isolated run (historical)

The original standalone experiment was not runtime integration. It has since
been extended for the [resumed measurements](#resumed-cache-and-headroom-measurements);
the current source no longer runs `VACUUM INTO`.
It creates synthetic metadata for 20,000 directories in a four-way tree, 200,000
small files and 1,024 4-GiB-size **records**, not payloads. Names are 38–85
ASCII bytes; directory depth is about eight. It also writes 221,024 observations,
22,102 due-work records and 5,525 candidates, with three entry indexes, an
observation index and a work index. It does not model all production tables,
long names, realistic variable-size values or concurrent network work. Inserts
and observation deletions use 500-row transactions; primary-key iteration uses
256-row pages. Counts verify entries and the 4-GiB int64 values.

Environment: Docker Desktop 4.38.0, LinuxKit 6.12.5, linux/arm64, cgroup v2,
overlayfs writable layer, Go 1.27.4, driver v1.64.0/libc v1.80.1. Container
`--cpus=1 --memory=256m --memory-swap=256m` enforces one CPU-equivalent and no
additional swap. `GOMAXPROCS=1`, Go soft limit 160 MiB, one DB connection,
16 MiB SQLite suggested cache, `mmap_size=0`, `journal_mode=DELETE`,
`synchronous=FULL`, file temp store, incremental auto-vacuum. No real Nextcloud,
mirror, secret or device was used. Local image ID
`sha256:ed1cbef3bfdd2c426e6e4b0825d519b4a4e91ec307794a904f9e35388c2b3ad8`
provided an inert container root; the mounted experimental binary was the
entrypoint. The disposable writable layer is removed with the container.

The original binary path was
`/var/folders/4p/npwbwjxx5_xc7r6wn9nzx0sr0000gn/T/opencode/ncsync-store-experiment-arm64`.
The image tag is local and mutable; reproduce with a suitable local Linux arm64
image and report its ID. Final run:

| Check | Observed result |
| --- | --- |
| Populate | 221,024 entries and observations, 22,102 work, 5,525 candidates. 3.755 s; cgroup peak 142,581,760 bytes; VmHWM 45,348 KiB. |
| Iterate | All 221,024 entries, including 1,024 4-GiB values; 256-row pages. 3.840 s cumulative; cgroup peak unchanged; VmHWM 45,424 KiB. |
| Incremental reclaim | Delete 40,000 observations in batches; 590 freelist pages to zero using `incremental_vacuum(128)`; 4.220 s cumulative. Peak cgroup 142,594,048 bytes; VmHWM 45,424 KiB. |
| `quick_check`, `VACUUM INTO` | `ok`; source 87,273,472 bytes, copy 84,115,456 bytes after reclamation; 4.480 s cumulative. Peak cgroup **262,660,096 bytes**, VmHWM 80,988 KiB. Cgroup `max`, `oom`, `oom_kill` all zero. |

An earlier run without incremental auto-vacuum/reclamation peaked at 268,369,920
bytes on the 268,435,456-byte hard limit; source was 89,583,616 bytes, copy
87,019,520 bytes. Before that, one attempt failed because an index and table were
both called `work`; the experiment was corrected and rerun. The final copy had
only 5,775,360 bytes between peak charge and the hard limit; the earlier run had
only 65,536. Cgroup peaks include file cache; Go heap is not total SQLite memory
or RSS. No OOM in isolated runs does **not** establish safe headroom for TLS,
buffers, parser, publisher, migration or concurrent workload. That experiment
did not measure SQLite cache usage or a second population. Thus the 1.2 local
gate was **blocked**: bounded store/cache and feasible full maintenance/rebuild
with the minimum service allocation were unproven. Incremental
reclamation is promising, not proof for full copying, migration or recovery.

`VACUUM INTO` differs from ordinary `VACUUM`; SQLite says ordinary `VACUUM` can
require twice the original DB size in **additional free** space. A provisional
admission floor is `max(256 MiB, 2 × current DB size)` free bytes for full
in-place vacuum, plus separate journal, filesystem/inode, migration, active
replacement and recovery reserves. Measure actual peak and raise the floor if
necessary; external writers and quotas can invalidate a check. Defer maintenance
and report insufficient capacity, never delete the last complete file. This is
not a validated feasible reserve for the production schema.

### Resumed cache and headroom measurements

On 2026-12-02, the extended [standalone experiment](experiments/store/main.go)
ran in the same Docker Desktop/LinuxKit environment and image described above.
It uses the pinned driver's `sqlite.DBStatus`/`SQLITE_DBSTATUS_CACHE_USED` via
`sql.Conn.Raw`, sampled at phase boundaries and after each 128-page backup step.
This is **current** SQLite page-cache usage, not an SQLite cache high-water mark;
the internal destination backup connection is not separately sampled. The page
cache target is advisory and the measurement excludes other SQLite allocations,
Go, kernel and file caches. One source connection uses the original settings;
the separately opened copy has a 16 MiB cache target and mmap disabled too.

For both independent runs, `-service-mib 48` retains and touches 48 MiB of
anonymous Go memory while populating, iterating, deleting/reclaiming 40,000
observations, `quick_check`-ing, and backing up. This is a deliberately simple
**synthetic reserve**, not measured TLS, XML, network sockets, active transfers,
publisher, migration or production-service overhead. SQLite's online backup
copies 128 pages per step. The experiment syncs the copy and requests Linux
`FADV_DONTNEED` on both files between steps; this is advisory and not a memory
bound. It closes the source before verifying the copy. Verification runs
`quick_check` and compares entry counts, ID/size sums and observation counts;
these aggregates do not prove byte-for-byte or semantic equality. The backup is
a full **copy**, not `VACUUM`, a schema migration, source-based rebuild, or a
crash-safe generation publication. The sampling monitor itself also consumes
memory and CPU. No normal service workload runs concurrently.

Reproduce in an isolated disposable Linux arm64 container; `/tmp` below must be
shared with Docker. The image is a local mutable tag; verify and record its ID.
Never point the experiment at an existing mirror or state directory.

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /tmp/ncsync-store-headroom .
docker run --rm --network none --cpus=1 --memory=256m --memory-swap=256m --mount type=bind,src=/tmp/ncsync-store-headroom,dst=/experiment,readonly --entrypoint /experiment ncsync:latest -small 100000 -service-mib 48
docker run --rm --network none --cpus=1 --memory=256m --memory-swap=256m --mount type=bind,src=/tmp/ncsync-store-headroom,dst=/experiment,readonly --entrypoint /experiment ncsync:latest -small 200000 -service-mib 48
```

Run from `docs/experiments/store`. The actual binary path was
`/var/folders/4p/npwbwjxx5_xc7r6wn9nzx0sr0000gn/T/opencode/ncsync-store-headroom-arm64`.
The container's private temporary directory and writable layer are disposable.
Each run uses 20,000 directories and 1,024 large-file records in addition to
the specified small files; names, indexes and batches match the historical run.

| Measurement | 100,000 small files | 200,000 small files |
| --- | ---: | ---: |
| Entries / original observations | 121,024 | 221,024 |
| Source cache after population / iteration | 17,252,014 B / 17,252,014 B | 17,252,014 B / 17,252,014 B |
| Source cache after quick check / largest sampled during backup | 17,261,245 B / 17,261,245 B | 17,261,245 B / 17,261,245 B |
| Copy cache after validation, source closed | 17,261,227 B | 17,261,227 B |
| Backup steps / copy entries / remaining observations | 89 / 121,024 / 81,024 | 167 / 221,024 / 181,024 |
| Source and copy logical sizes, each | 46,407,680 B | 87,273,472 B |
| Whole-run cgroup `memory.peak` | 198,733,824 B | 242,012,160 B |
| Distance from 268,435,456 B limit | 69,701,632 B | **26,423,296 B** (25.2 MiB) |
| Whole-run `memory.events` max / oom / oom_kill | 0 / 0 / 0 | 0 / 0 / 0 |
| Sampled peak total logical file bytes / regular files | 92,815,360 B / 3 | 174,547,968 B / 3 |
| Sampled peak dirty / writeback bytes | 339,968 / 524,288 | 184,320 / 524,288 |

In the full run immediately before backup, `memory.current` was 239,034,368 B,
of which `anon` was 139,853,824 B and `file` 94,257,152 B; after backup they
were 156,672,000 B, 147,783,680 B and 6,303,744 B respectively. Immediately
after copy validation, current was 209,805,312 B and file cache 93,577,216 B.
The kernel-reported whole-run high-water includes charged file cache; the 5 ms
monitor may miss short-lived dirty/writeback and temporary-file peaks. The
logical file-size sum is not allocated filesystem blocks or a free-space/inode
reserve. Timings on overlayfs were about 4.1 seconds through backup at full
population and are not device performance evidence.

An intermediate full-size run **without closing the source before validating the
copy** hit the 268,435,456 B cgroup peak, with `memory.events max=18`, despite
zero OOMs. The copy-side status reported 34,503,848 B with both connections
open; it reported about 17.3 MB with the source closed. The precise contribution
of each internal/shared cache was not independently established. A subsequent
variant that reread the source after the eviction hints also recharged its file
cache. These observations show that treating the cache target or successful
completion as guaranteed headroom is unsafe.

**At this checkpoint the decision remained blocked.** The two populations give
useful sampled evidence for bounded page-cache iteration in this synthetic schema, and serialized paged
backup reduces the observed copy charge here. They do not establish a safe
256 MiB allocation for actual full maintenance, compaction, source rebuild,
migration or recovery: the 48 MiB stand-in is not validated against real service
overhead, filesystem cache hints are not guaranteed, disk/inode peaks are sampled,
and only overlayfs/arm64 was run. The 25.2 MiB remainder is an observation, not
an admission guarantee. The existing `max(256 MiB, 2 × database size)` provisional
full-vacuum floor remains unvalidated and excludes separate recovery, staging,
inodes and quotas. This copy experiment alone did not close 1.2; the later
[generation/rebuild/migration trial](refactor-step-1.2-generation.md) adds the
bounded maintenance and restart evidence used for the step decision.

### Ordinary VACUUM under the minimum allocation

On 2026-12-02, the standalone experiment was extended with a `-maintenance
vacuum` mode and sampled allocated-block accounting for visible regular files in
its private directory. It executes SQLite ordinary `VACUUM`, not `VACUUM INTO`,
after the same population, batched iteration, incremental reclamation and
`quick_check` described above. No `FADV_DONTNEED` calls are made in this mode.
It then reruns `quick_check` and compares entry counts, ID/size sums and
observation counts. These aggregate checks do not establish semantic equality or
crash durability. Both runs retain the same touched 48 MiB synthetic service
reserve, not actual service or TLS overhead.

Docker Desktop LinuxKit 6.12.5, linux/arm64, overlayfs, cgroup v2 and the same
image ID as above were used; Go 1.27.4, SQLite driver v1.64.0, one CPU,
256 MiB/no swap, one DB connection, 16 MiB advisory cache target, `mmap_size=0`,
DELETE journal and FULL synchronous are unchanged. Reproduce from
`docs/experiments/store` with a disposable Linux arm64 image and a directory
shared with Docker; verify its image ID. The binary below was built in the
pre-approved temporary directory, and each container uses disposable storage.

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /tmp/ncsync-store-vacuum .
docker run --rm --network none --cpus=1 --memory=256m --memory-swap=256m --mount type=bind,src=/tmp/ncsync-store-vacuum,dst=/experiment,readonly --entrypoint /experiment ncsync:latest -small 100000 -service-mib 48 -maintenance vacuum
docker run --rm --network none --cpus=1 --memory=256m --memory-swap=256m --mount type=bind,src=/tmp/ncsync-store-vacuum,dst=/experiment,readonly --entrypoint /experiment ncsync:latest -small 200000 -service-mib 48 -maintenance vacuum
```

The actual binary was
`/var/folders/4p/npwbwjxx5_xc7r6wn9nzx0sr0000gn/T/opencode/ncsync-store-vacuum-arm64`.
The following are two individual runs, not a statistical performance estimate:

| Measurement | 100,000 small files | 200,000 small files |
| --- | ---: | ---: |
| Entries / observations after reclaim | 121,024 / 81,024 | 221,024 / 181,024 |
| Before VACUUM `memory.current` / `memory.peak` | 195,596,288 / 199,114,752 B | 238,407,680 / 241,410,048 B |
| Whole-run cgroup `memory.peak` | 268,439,552 B | 268,439,552 B |
| Whole-run `memory.events` max / oom / oom_kill | 165 / 0 / 0 | 1,317 / 0 / 0 |
| VmHWM at end of VACUUM | 177,328 KiB | 177,512 KiB |
| Source SQLite cache after VACUUM | 19,363,261 B | 19,363,258 B |
| Sampled visible logical / allocated file bytes | 91,061,672 / 91,066,368 B | 171,557,000 / 171,565,056 B |
| Sampled visible regular files | 2 | 2 |
| Sampled dirty / writeback | 32,268,288 / 16,080,896 B | 25,341,952 / 12,849,152 B |
| Aggregate check and `quick_check` after VACUUM | Passed | Passed |

The kernel peak was one 4 KiB page above the nominal 268,435,456-byte limit;
`max` indicates attempts to exceed the cgroup boundary and reclaim pressure, not
an OOM. Completion without a kill is **not** adequate headroom. SQLite cache is
sampled outside the call, not its high-water mark. The 5 ms directory monitor can
miss transient files and peaks, does not see unlinked or elsewhere-created SQLite
temporary files, and counts `st_blocks` of visible files rather than filesystem
free-space, inode or quota deltas. The results do not validate the proposed
full-vacuum reserve, supported filesystem behavior or a non-advisory strategy.
The experiment demonstrates that ordinary VACUUM with this synthetic workload
encounters memory-limit pressure; it cannot establish that production maintenance
is feasible, nor that SQLite or alternatives are infeasible with another strategy.

## Filesystem and expected-volume contract

- Require a supervisor-verified **filesystem root** containing sibling `mirror/`
  and `control/`; staging, index, descriptor and retirement share its filesystem.
  All writers must reach the same filesystem-root lock inode. Until a shared
  overlap registry is proven, take an exclusive lock for the **whole filesystem**
  and reject a second mirror there. Reject nested mounts, aliases that cannot
  reach the same lock, and arrangements where competitors can replace/unlink the
  lock. This conservative restriction avoids claiming pathname comparisons detect
  bind/ancestor aliases. External writers that ignore the lock are not controlled.
- Pinned Go `os.Root` provides relative confinement but can follow symlinks that
  stay inside its root and does **not** prevent mount crossing. On Linux use
  `openat2` `RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS|RESOLVE_NO_XDEV` and fd-relative
  rename/unlink and directory sync. Reject unsupported kernel operations rather
  than weakening the boundary. Validate type and ownership before mutation;
  never blindly remove unowned descendants. See [os.Root](https://pkg.go.dev/os@go1.27.4#Root)
  and [openat2](https://man7.org/linux/man-pages/man2/openat2.2.html).
- Expected volume identity must be independently provisioned, not merely a
  service-created sentinel. Pi Linux: the host checks the expected filesystem UUID
  and mount source before starting, supplies protected expected identity, and the
  service checks mount ID, source, device and root handle in its namespace. Docker
  development: host verifies the actual bind source; a named volume or empty host
  path alone proves nothing. RouterOS and Home Assistant require equivalent
  protected supervisor attestation tied to the actual mounted filesystem; their
  ability to provide and revalidate it is **unproven**. Production mutation on
  those profiles remains blocked until 6.2/6.4 demonstrate it. UUIDs can be
  duplicated; compare descriptor and independently provisioned identity, and block
  ambiguity.
- A privileged supervisor must keep mount topology stable during mutation; the
  service lacks mount privileges. On startup, I/O errors or detected changes stop
  admission, close handles, and reacquire identity/lock before resuming. A
  descriptor or `st_dev` alone cannot prove a remount did not occur between
  checks. macOS pathname tests cannot prove Linux bind/remount semantics.
- Require tested same-filesystem atomic rename, locking, file/directory fsync,
  error propagation, permission, size/name, case and Unicode semantics. Linux
  ext4 on suitable kernel/device is a **candidate**, not a support claim; FAT32
  cannot meet the 4-GiB boundary. Network, FUSE, overlay and other filesystems
  remain unsupported until actual semantics and failure behavior are demonstrated.

## Interfaces and configuration

- Strict versioned JSON `schema_version: 1`; reject unknown fields, duplicate
  keys, unsupported versions, invalid units/ranges and empty explicit overrides.
  Precedence: defaults < file < documented explicit `NC_*` overrides; unknown
  `NC_*` is an error. Common fields: HTTPS source URL/account/root, secret file,
  service volume, independently provisioned volume identity and deletion policy.
  Bytes are decimal or explicitly binary-suffixed; durations have units. Validate
  cross-field constraints before mutation. Read a bounded secret file with
  restrictive access, re-read atomic replacements at authentication probes and
  reconnects, never log/store the secret. A bad refresh leaves the mirror waiting;
  credential rotation alone does not change account identity.
- `serve` is continuous; `sync-once` is explicit; `check` validates config and
  optional read-only readiness without creating or enrolling. `status` returns a
  bounded versioned JSON snapshot by default, with an optional human view;
  liveness, readiness, completeness, freshness, assurance and blocked reasons
  remain separate. `enroll`/`rebind` are explicit guarded mutations and never
  adopt existing files without validation. Exit 0 means command success
  (`sync-once` only for completed required work), 2 invalid/unsafe config or
  identity, 3 incomplete/retryable one-shot/dependency, 1 unexpected failure.
  `serve` waits and probes on ordinary outages; successful status retrieval does
  not mean the mirror is current. Cancellation never advances completion.
- Reject legacy `NC_ONCE` for `serve`, zero reconciliation, disabled verification,
  insecure TLS, HTTP sources, direct password settings and separate legacy state
  paths. Use private trust roots and secret file; return actionable migration
  messages. Reject unsupported legacy knobs rather than silently mapping them.
  Existing PoC settings remain as documented in root README until implementation.
- Missing length remains visible: stream with a configured hard per-file maximum
  of at least 4 GiB; reserve/grow aggregate space in bounded chunks; enforce the
  bound including a one-byte overflow check. Report oversize/space failure as
  incomplete. Without a strong validator do not resume: use a bounded fresh full
  response, supported checksums and local digest, reobserve identity/version when
  available and report reduced assurance. Size/mtime do not prove a stable version;
  absent validators cannot rule out same-metadata changes.

## Persistence, mutation and test seams

- Independent descriptor v1 records a random mirror ID, source/account/root and
  stable root ID if available, filesystem identity and policy/schema versions;
  it is not solely in the index. Under the guard, temp-write, file-sync, rename
  and parent-sync it. Descriptor identity cannot detect consistent rollback of an
  entire volume. SQLite schema v1 records mirror ID, policy generation,
  entries/observations and scan completion, ownership/digest, work, candidates,
  checkpoints and versioned intents. Domain records contain plain identities and
  validators, never a concrete DAV client.
- **Owners:** configuration/enrollment owns binding/descriptor; volume guard owns
  handles/capability checks/lock; repository owns transactions, cursors, schema
  and DB maintenance; workers own staged bytes/checkpoints; publisher alone owns
  mirror mutations, retirement, intents and replay; reconciler owns scan
  generations, absence and policy invalidation; controller owns retry, admission
  and cancellation; maintenance requests bounded repository/publisher work.
  These are responsibilities, not mandatory individual packages.
- Checkpoint v1: sync payload; write and sync version/source/offset/digest temp;
  rename, sync parent, then commit DB reference. Reserve bytes/inodes first.
  Publication: sync verified staging and its directory; commit durable intent with
  identities/digest; journal old owned object to retirement if needed and sync
  directories; install and sync destination/staging directories; only then commit
  completion and clear intent. Deletion uses a confirmed candidate, durable intent,
  owned move to retirement and directory sync before completion. Cleanup is
  separately journaled and bounded. Failed barriers leave retryable intent; replay
  validates identities and completes or restores old content. File/dir type changes
  are explicit; filenames alone prove nothing.
- Policy changes invalidate relevant observations/candidates and dirty work.
  Disabling deletion cancels removals; enabling starts fresh confirmation. An
  uncertain clock or restored/older state invalidates age-based absence and
  completion, forces re-enumeration/local validation and blocks deletion until
  fresh proof. A consistent whole-volume rollback is undetectable locally. Lost
  or contradictory descriptor/identity blocks writes; corrupt/incompatible index
  under proven identity is quarantined/rebuilt with ownership/deletion untrusted.
  Newer unsupported formats are never rewritten.
- Migration builds a new generation beside the old, checks/syncs it, and then
  atomically publishes a synced generation pointer. Replay resumes or discards
  incomplete work. Keep old generation until completion and rollback policy allow
  retirement. Never launch the old writer on new-format storage; rollback uses
  preserved old deployment/storage or explicit rebuild. PoC etags/manifests prove
  neither ownership nor completed durability.
- Inject errors at filesystem open/write/sync/rename/unlink/close, transaction
  commit and corruption, volume identity/lock, clock/jitter and process termination.
  Returned-error injection does **not** model lost/reordered unsynced writes: use
  a separate durable/volatile filesystem test double or crash harness for those,
  plus independent actual Linux/device power/remount tests.

The SQLite driver's pathname-based VFS also needs a verified private control
directory and a proven relationship to the held root/lock; `os.Root` by itself
does not confine SQLite's internal opens. Step 3.1 must prove that boundary on
the actual platform or block rather than assume path checks suffice.

## Resource and admission starting points

All formulas are **proposals** to implement and measure. Effective budget `B` is
the lesser of configured budget and reliably discovered hard container limit;
default 1 GiB, reject below 256 MiB before mutation. The minimum-profile trials
support an initial Go soft limit of **80 MiB at 256 MiB** and **4 MiB SQLite cache
per connection** (`mmap_size=0`, no more than two open DB connections during
generation maintenance). A conservative scaling candidate is Go limit
`B - max(176 MiB, B/4)` and a demand-filled per-connection cache target `B/64`;
count every connection's cache against the total. This yields 80 MiB / 4 MiB at
256 MiB and 768 MiB / 16 MiB at 1 GiB, but only the 256 MiB profile was measured.
Reserve headroom for SQLite non-Go allocation, runtime stacks/GC, TLS, XML, socket
buffers and charged clean/dirty cache. A soft Go limit is neither an RSS nor a
cgroup limit; a supervisor hard limit is required where strict restriction matters.

The [routine-churn trial](refactor-step-1.2-churn.md) measured a 233.7-MiB peak
with 22.3 MiB remaining; the [full-generation trial](refactor-step-1.2-generation.md)
measured 212.2 MiB with 43.8 MiB remaining, both at 200k small files plus directory
and 4-GiB metadata records. Full generation passed with synced bounded writes and
advisory cache-reclaim hints. The older 160/16 MiB profile and ordinary `VACUUM`
are not selected for minimum-profile maintenance. Do not extrapolate fixed trial
values to larger budgets or an untested filesystem/device.

Start with 256-KiB transfer buffers and 256-row DB batches; bound queues by
permits, not tree size. Let effective CPU `C` reflect quota/affinity. Initial
automatic ceilings: downloads `max(1,2×C)`, listings `max(1,C)`, active HTTP
requests `downloads+listings`, total TCP sockets `requests+1` including
connecting, active, idle and push. Clamp by explicit ceilings, descriptors,
memory and server constraints; handle fractional quota and arithmetic safely.
One socket disables optional push and serializes HTTP. Count HTTP/2 streams
separately; discovery/reconnect share permits. Coarse changes are bounded and
observed, without per-entry goroutines. One optional aggregate bandwidth bucket
meters inbound/outbound application bytes including retries/push, with at most
1 MiB burst; audit sublimit shares it. Unlimited is default. Limiter waits are
not peer stalls and must cancel promptly.

Admission subtracts outstanding aggregate reservations, filesystem/inode and
maintenance/recovery floor before admitting staging or DB work. Reserve known
size plus metadata; grow unknown-size work in bounded increments up to the object
cap. Handle quotas/ENOSPC regardless of estimates. Use checked int64 sizes,
offsets and counters on all architectures. Status reports effective budgets,
pressure, holds and reduced assurance.

## Validation

On 2026-12-02, Go 1.27.4 and golangci-lint 2.15.0, darwin/arm64:

| Command | Result |
| --- | --- |
| `golangci-lint run ./...` | Passed, 0 issues, main module. |
| `go vet ./...` | Passed, main module. |
| `go test -race ./...` | Passed, main module; cached results. |
| The same three commands in `docs/experiments/store` | Passed; the isolated module has no Go test files. The container run above is its behavioral check. |
| `gofmt -l main.go` in the experiment | Passed, no output. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build`, plus `GOARCH=arm GOARM=7` and `GOARCH=amd64` in the experiment | Passed for all three cross-builds. Only arm64 was executed; no ARMv7 runtime evidence. |
| `git diff --check` | Passed for tracked changes; the new evidence files are untracked. |

README and `.env.example` were reviewed against current config; the proposed
contracts change neither current user-facing behavior nor those files. No real
Nextcloud, physical device, power-loss or bind/remount validation was attempted.

## Handoff

Selected step: **1.2**; status: **passed**. Stage 1 remains open.

- Scope delivered: recorded store/filesystem/configuration/persistence/resource
  contracts; extended the disposable experiment with bounded generation migration,
  source-fixture rebuild, pointer publication and subprocess restart checks; added
  [generation evidence](refactor-step-1.2-generation.md). Routine churn evidence
  remains in [its separate record](refactor-step-1.2-churn.md). No production
  implementation or application dependency was added.
- Contracts/decisions: SQLite v1.64.0 selected for implementation with bounded
  transactions/cache, incremental routine reclamation, and old-generation
  retention until synced validation and pointer recovery. Filesystem identity,
  confinement, explicit commands, schema/policy versions, mutation ownership,
  barriers, budgets and conservative recovery are recorded above. These remain
  proposals until implemented.
- Validation: final 200k Linux/arm64 Docker-volume run passed under 256 MiB/one
  CPU/no swap using 80 MiB Go soft limit, 4 MiB SQLite cache, a 48 MiB touched
  allowance and live TLS/XML traffic. It recorded 212.2 MiB cgroup peak,
  43.8 MiB headroom, zero `max`/OOM events, successful semantic fingerprints and
  process-exit recovery. Exact commands/results and limitations are in the linked
  evidence. Main and standalone standard checks and cross-build results are below.
- Remaining/blocker: no unfinished local 1.2 checkpoint. The experiment depends
  on advisory Linux cache-reclaim hints and does not establish actual device,
  power-loss, mount/remount, supervisor-attestation or real replacement-service
  behavior. Those acceptance checks remain pending with their mapped owners; they
  do not authorize weakening the volume or durability boundary. Stage 1 stays open.
- Recovery/compatibility: all formats and pointer semantics are proposed. Only
  disposable experiment files were created; no existing mirror, state, credentials
  or application data changed. The prior writer and formats remain untouched.
- Next eligible invocation: **1.3**, only when explicitly started by the user.
- **STOP: no further step executed in this session.**

### Resumed-session validation

On 2026-12-02, Go 1.27.4 and golangci-lint 2.15.0 on darwin/arm64:

| Command | Result |
| --- | --- |
| `golangci-lint run ./...` | Passed, 0 issues, main module and separately in `docs/experiments/store`. |
| `go vet ./...` | Passed, main module and separately in the experiment. |
| `go test -race ./...` | Passed, main module (cached); experiment has no Go test files. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build`, plus `GOARCH=arm GOARM=7` and `GOARCH=amd64` in the experiment | Passed; only arm64 was executed. |
| Docker commands above | Both passed and checked aggregate copy contents; full-size run left 25.2 MiB between the cgroup peak and its hard limit with a 48 MiB synthetic reserve. This is not a maintenance-gate pass. |

The root README and `.env.example` were reviewed; this disposable experiment
changes neither current application behavior nor deployment settings. No real
Nextcloud, actual device, supported production filesystem, interruption, crash,
remount or power-loss check was performed.

### Latest session validation — ordinary VACUUM

On 2026-12-02, Go 1.27.4 and golangci-lint 2.15.0 on darwin/arm64:

| Command | Result |
| --- | --- |
| `golangci-lint run ./...` | Passed, 0 issues, both main module and separately in `docs/experiments/store`. |
| `go vet ./...` | Passed in both modules. |
| `go test -race ./...` | Passed in the main module with cached results; the experiment module has no Go test files. |
| `gofmt -l main.go` in the experiment | Passed, no output. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build`, and builds with `GOARCH=arm GOARM=7` and `GOARCH=amd64` in the experiment | Passed. Only the arm64 binary was executed. |
| Two Docker VACUUM commands above | Completed with passing aggregate/quick checks but reached the cgroup limit with `max` events; this is **not** a gate pass. |
| Same Docker command with `-small 100000 -service-mib 48 -maintenance backup` | Completed and passed existing aggregate/quick checks; the revised monitoring path did not prevent backup. Not crash or semantic-equality evidence. |
| `git diff --check` | Passed for tracked changes; experiment and evidence files are untracked. |

Root README and `.env.example` were reviewed; this isolated experiment does not
change current user-facing settings. No real Nextcloud, supported production
filesystem, device, crash, remount or power-loss test was run. The full experiment
has no actual replacement-service workload, so its synthetic reserve cannot
establish the required minimum-allocation resource budget.

### Latest resume validation — churn and incremental maintenance

On 2026-12-02, Go 1.27.4 and golangci-lint 2.15.0, darwin/arm64:

| Command / check | Result |
| --- | --- |
| `golangci-lint run ./...` | Passed, 0 issues, main module and separately in `docs/experiments/store`. |
| `go vet ./...` | Passed in both modules. |
| `go test -race ./...` | Passed in main module (cached); isolated experiment has no Go test files. The Linux fixture executions were not race-instrumented. |
| `gofmt -l main.go churn.go service.go space.go` in experiment | Passed, no output. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build`, plus `GOARCH=arm GOARM=7` and `GOARCH=amd64` | Passed in experiment; only arm64 executed. |
| Two final-source Docker commands in [churn evidence](refactor-step-1.2-churn.md#environment-and-reproduction) | Passed including five cycles, all-table clean-reopen fingerprints, at least 16 MiB observed headroom and zero cgroup limit/OOM events. |
| `git diff --check` | Passed for tracked changes; experiment/evidence files remain untracked. |

Root README and `.env.example` were reviewed against the unchanged PoC behavior;
neither needs a user-facing change for this disposable experiment. No real
Nextcloud, physical device, production-supported filesystem, source rebuild,
generation migration, crash, remount or power-loss experiment was run during that
earlier session. Its blocked handoff was superseded by the generation trial below.

### Final resumed-session validation — generation and recovery

On 2026-12-02, host Go 1.27.4 and golangci-lint 2.15.0, darwin/arm64; Docker
Desktop 4.38.0 / Engine 27.5.1, LinuxKit 6.12.5, Docker volume `0xef53`,
linux/arm64, cgroup v2:

| Command / check | Result |
| --- | --- |
| Root `golangci-lint run ./...` | Passed, 0 issues. |
| Root `go vet ./...` | Passed. |
| Root `go test -race ./...` | Passed; result recorded after the final docs/code below. |
| Experiment `gofmt`, `go test ./...`, `go vet ./...`, `golangci-lint run ./...` | Passed; the standalone module has no Go test files. |
| Experiment `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build` | Passed; fresh binary executed in the isolated 200k Docker trial. |
| Experiment `GOARCH=arm GOARM=7` and `GOARCH=amd64` builds | Passed; no runtime execution on those architectures. |
| 200k generation/migration/rebuild trial, `-service-mib 48 -cache-mib 4 -go-mib 80` | Passed: 222,482,432-byte cgroup peak, 45,953,024-byte headroom, zero `max`/OOM events, matching semantic fingerprints, and process-exit recovery before/after pointer publication. Full measurements and constraints: [generation evidence](refactor-step-1.2-generation.md). |
| `git diff --check` | Passed after final documentation edits. |

Root README and `.env.example` were reviewed; they still describe current PoC
behavior and needed no user-facing change. The new experiment and selected design
do not alter runtime settings. The experiment's Linux `FADV_DONTNEED` calls are
advisory; the successful run is evidence for this Docker/LinuxKit filesystem, not
a portable memory guarantee. No real Nextcloud, production device, supported
target-filesystem, bind/remount, power-loss or stopped-host test was run. The local
step 1.2 gate is **passed**; all production acceptance evidence remains scoped to
its owning steps. **STOP: no later execution step ran.**
