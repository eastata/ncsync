# Current architecture

This is an as-is map of the code in the current working tree, not a statement
that all [requirements](requirements.md) are met. The source and tests are the
authority for exact behavior.

The [operational review](operational-review.md) assesses every documented failure
case against this implementation. The [production proposal](production-architecture.md)
describes the target design. The isolated controller, status, bounded diagnostics
and dependency-recovery primitives below are implemented, but the CLI runtime
remains disconnected; status is not yet populated from synchronization work.

## Components

| Location | Responsibility |
| --- | --- |
| `cmd/ncsync/main.go`, `cli.go` | Dispatch explicit commands; `check` is read-only, `check --readiness` verifies volume enrollment, and `enroll` explicitly creates its descriptor. Sync/controller commands are not connected yet. |
| `cmd/ncsync/loop.go`, `internal/controller/recovery.go` | Isolated serialized event loop with starting/recovering/syncing/idle/waiting/blocked states, dependency probes at most 5 minutes apart (15-second probe timeout), classified outcomes, jittered exponential retry capped at 5 minutes and uncapped server-directed delays. Not connected to CLI commands. |
| `internal/diagnostics/` | Local fixed-cardinality status snapshots and worker watchdog signals; structured redacted `slog` output with finite aggregation buckets, encoded-byte rate/burst, bounded asynchronous queue and expiring bounded debug capture. The CLI installs this logger, but status has no runtime work source yet. |
| `internal/config/generation.go` | Load immutable schema-v1 generations from defaults, strict JSON and explicit environment overrides; derive the configured memory profile and expose optional CPU/worker/request/socket/rate ceilings. |
| `internal/resource/` | Detect Linux cgroup CPU/memory and descriptor limits, derive bounded effective profiles, and provide shared worker/queue/descriptor/memory/bytes/inodes/request/socket permits plus an optional aggregate byte-rate limiter. |
| `internal/volume/volume_linux.go` | Verify the exact Linux mount point/source/device/mount ID, acquire a filesystem-wide lock, confine relative opens with `openat2`, and durably enroll an empty `mirror/` plus private `control/`. It exposes the canonical enrolled mirror descriptor, guarded file identity/metadata operations and a narrowly scoped retired-object open for publisher replay. Other platforms fail closed. |
| `internal/config/config.go` | Retain the legacy PoC engine configuration used by existing engine tests; not loaded by the CLI. |
| `internal/dav/client.go` | Nextcloud WebDAV PROPFIND and GET; XML metadata, per-request secret refresh, idle timeouts, controller-owned retry responses and range-response validation. Optional shared admission accounts requests/connections and inbound/outbound bytes. Failed network requests close idle pooled connections. |
| `internal/push/discovery.go`, `listener.go` | Discover Client Push through OCS; refresh credentials on reconnect, maintain liveness, rediscover with jittered backoff and honor both Retry-After forms; send coalesced hints. Optional shared admission accounts OCS/WebSocket requests, sockets and message bytes, and disables push when only one socket is available. |
| `internal/config/secret.go` | Bounded read of a private regular secret file; callers reread before authentication and reconnect attempts. |
| `internal/syncer/syncer.go` | Compare directory etags, traverse changed branches, download and delete recorded entries, and record successful work. |
| `internal/syncer/download.go`, `partial.go` | Stream and validate downloads; manage scoped, checkpointed range partials and publish them. |
| `internal/publisher/` | Isolated sole mirror-mutation owner. It validates checkpoint-owned staged bytes, persists versioned intents, syncs publication barriers, retires owned objects for deletion/type changes, and replays before accepting further mutations. Its deterministic fault tests cover returned operation/state failures; it is not wired to the runtime. |
| `internal/state/repository.go`, `sqlite_vfs.go` | Isolated schema-v1 SQLite repository with a 4-MiB default page-cache target, one connection, bounded 256-row pages/batches, transactions, indexed due work, and identity/entry/scan/candidate/checkpoint/intent records. Intent creation/state advancement are conditional; publication completion updates ownership, resolves work, clears the matching checkpoint and advances the intent in one transaction. Its VFS routes database and sidecar opens/deletes/syncs through the verified volume guard. It is not connected to the CLI or production traffic. |
| `internal/state/store.go`, `lock_*.go` | Disconnected PoC compatibility store used by old syncer regression tests: in-memory path/child maps over a buffered JSON-lines log. It is not the new repository or a production durability boundary. |
| `Dockerfile`, `docker-compose.yml`, `.env.example` | Cross-compiled CGO-free image, isolated Nextcloud integration stack and sample configuration overrides. |

Tests live beside their packages, including scheduler/push integration tests in
`cmd/ncsync/`. `go.mod` uses Gorilla WebSocket and pinned pure-Go SQLite; the
runtime image is distroless.

## Lifecycle and data flow

### Current explicit command path

`cmd/ncsync` dispatches `serve`, `sync-once`, `status`, `check`, and `enroll`. It
loads one validated configuration generation using defaults → versioned JSON →
explicit `NC_*` overrides. `check` validates configuration and exits without
creating a volume, state, enrollment or status artifact. `check --readiness`
validates the current mount and descriptor read-only, then exits 3 because
controller/storage readiness is not yet available. `enroll` is a guarded Linux
mutation and writes only the independent descriptor after mount identity and
empty-directory checks. `serve`, `sync-once` and `status` remain unavailable and
exit 3. The former runtime entry point was removed; the PoC config and engine
packages remain in the source tree for their existing regression tests but are not
wired into the CLI.

The active schema requires an HTTPS source/account, secret-file path, absolute
service-volume root, protected expected mount-identity token and a memory budget.
Linux enrollment additionally requires the configured path to be an unambiguous
filesystem-root mount point with no nested mounts, `openat2` and `statx` mount-ID support, and a
pre-provisioned `/run/lock/ncsync` directory owned by the service with mode 0700
and shared by all instances that could write the filesystem. The token binds the
mount's major/minor, root, filesystem type and source. The
supervisor remains responsible for independently validating the intended
filesystem (such as its UUID) before providing the token. JSON objects reject
unknown/duplicate keys and unsupported versions;
unknown, duplicate or empty explicit `NC_*` overrides fail before command work.
Optional resource ceilings are in `resources`; omitted CPU and concurrency values
remain allocation-aware and network bandwidth is unlimited by default. `resource.Derive`
clamps the configured memory budget to a tighter detected hard limit, reserves
control-request capacity, and limits sockets by the descriptor allocation. Its
bounded byte/inode reservations cap in-flight work; checking actual filesystem
capacity and durable staging now live in `internal/staging`: the manager checks
advisory capacity from the verified volume, holds aggregate replacement-byte and
inode reservations plus explicit recovery floors, and records opaque artifacts
through repository checkpoint ownership before creation. Payload sync precedes
checkpoint advancement; discard unlinks and syncs only a referenced artifact.
Write-time quota/ENOSPC errors remain authoritative, and unowned files are left
untouched. No transfer engine or production caller uses this boundary yet; the
planner, staging manager and transport hooks are isolated components and are not
connected to the unavailable `serve` command.
The derived initial memory profile uses an 80 MiB Go soft limit and 4 MiB
per-connection SQLite cache target at 256 MiB, 768/16 MiB at 1 GiB, and the
proposal's budget-derived formula above that. The target is a planning profile,
not a process or RSS enforcement guarantee. An explicit Go soft limit may lower
the derived value but cannot exceed it.

### Isolated journaled publisher

`internal/publisher` is implemented as a guarded, serialized component but has no
runtime caller. `Replay` must succeed before a caller admits new mirror mutations.
File publication checks the repository checkpoint and hashes the staged bytes,
syncs payload/metadata and staging namespace, then commits an intent before rename.
It syncs the published file and affected directories before one repository
transaction records ownership, resolves work, clears the exact checkpoint owner
and advances the intent. Ordinary file replacement uses rename; file/directory
type changes and owned deletion first move the old object to an opaque
`control/retired/` slot. Deletion requires a durable repeated-absence candidate
and embeds its scan/time/policy evidence in the intent; the configured grace/window
decision remains the reconciler's responsibility. Directory replacement/deletion is bounded to empty
directories; unexpected children block mutation. Prepared directory identity uses
the guarded filesystem device/inode pair so replay does not accept an unrelated
directory at the target path. Retired objects are reclaimed and their intent
removed only after publication completion is durable. Nested directories are
created one at a time in parent-first order; publication rejects a missing or
non-directory parent before creating an intent.

Local publisher tests inject returned rename, sync, metadata, close, unlink and
repository-transaction failures and exercise repeated replay with a deterministic
durable-snapshot model that drops or reorders unsynced namespace changes. They do
not prove Linux target-filesystem/power-loss semantics. The older PoC syncer still
publishes directly with its legacy path-based methods, but it remains disconnected
from this component and from production CLI traffic.

### Former proof-of-concept engine flow

1. Configuration is read from the environment. `run` creates a DAV client and
   opens the state file with a lock. It starts a push listener unless in one-shot
   mode or push is disabled. SIGINT/SIGTERM cancel the shared context.
2. The isolated scheduler (not connected to the CLI) runs one pass at a time.
   `NC_PUSH=off` polls; `auto` polls while push is unavailable; `required` waits
   for authenticated push recovery without polling. A successful connection sends
   a catch-up hint. Dependency probes run at most every five minutes independently
   of sync passes, with 15-second probe timeouts. Retryable failures use one
   jittered exponential controller policy capped at five minutes;
   DAV performs one request per attempt and passes server Retry-After to the
   controller. Auth failures wait for refreshed credentials rather than terminating
   continuous service. Push reconnects independently with the same policy rules.
3. Each pass starts with root `PROPFIND Depth:0`. An unchanged nonempty root etag
   ends the pass. Otherwise `Depth:1` listings traverse changed branches. The
   listing and download semaphores limit concurrent requests; child tasks are
   started as goroutines. Unchanged directories are skipped and unchanged files
   are checked by local type, size and mtime when their parent is listed.
4. Downloads stream into sibling temporary files, validate known size and the
   strongest supported server checksum when enabled, set mtime and rename into
   place, then record the file. Eligible large files require known positive size
   and a strong HTTP etag: scoped payload/manifest pairs retain checkpoints,
   verify the local prefix on resume and validate range responses. A server that
   ignores Range causes a full restart. Checkpoints fsync data and atomically
   replace metadata; cleanup is lazy when directories are listed.
5. After child work, remote deletions are applied to previously recorded paths
   when enabled, and the directory record is written. The state log is buffered
   and periodically flushed/synced; it is replayed and may be compacted at open.
   On shutdown the store closes and attempts a flush and sync.

This flow describes the disconnected PoC engine and isolated lifecycle tests; the
executable has no entry point that dispatches to it. Recovery callbacks and secret
refresh are available to an isolated runtime, not yet bound to the guarded CLI.

## Important current limitations

- Push notifications are hints, not a journal. By default reconciliation is
  disabled while push is healthy; local drift in an unchanged directory is not
  detected until that directory is listed. E2EE folders are skipped by default.
- The retained PoC syncer still creates goroutines per changed child and decodes
  DAV XML into memory. Its disconnected legacy state adapter loads its full index
  into RAM. The new SQLite repository is bounded, but the replacement engine is
  not yet wired to it. The Go memory limit is soft.
- The disconnected PoC syncer records deletion errors via `s.fail` without
  returning a failure to `syncDir`, which can still write that directory's etag.
  Its legacy JSON store ignores background flush/sync errors and compaction
  iterates maps. The new repository exposes transaction and close errors, but
  these old-engine paths are not connected to it. Do not treat the PoC behavior
  as a crash-consistency guarantee.
  Disposable downloads do not fsync each payload before rename.
- Deletion is based on recorded paths, but removing a recorded directory uses
  `os.RemoveAll`, which also removes any local-only contents inside it. Local path
  checking rejects unsafe segments but does not establish a general symlink-safe
  filesystem boundary. Inspect and test deletion/path behavior before changing it.
- The development Compose stack is isolated and its real-Nextcloud smoke is
  paused until the replacement engine is connected. Platform deployment and
  unattended recovery still need end-to-end validation on target devices.
- The disconnected legacy state adapter has no source/account/root or
  destination-volume binding; only resumable partials carry a path-based scope.
  The new repository binds state to the verified enrollment descriptor and uses
  its filesystem-wide guard lock, but no runtime currently opens it.
- DAV listing decode is unbounded and skips failed properties/entries; it does
  not establish complete absence evidence. Deletions have no confirmation window.
  File/directory replacement can remove the old object before downloading its
  replacement. Standard DAV redirect behavior is less restrictive than push
  discovery's explicit redirect policy; ordinary disposable GETs do not bind the
  listed version with a strong validator.
- Logs use an unbounded-rate text handler on stderr. Individual errors, deletions,
  pass activity and push retries can repeat throughout an outage. Compose bounds
  retained Docker logs to three 10 MB files but not their write rate; other
  supervisors have no checked-in equivalent. There is no machine-readable mirror
  health/progress interface or independent local digest scrub/remote byte audit.
