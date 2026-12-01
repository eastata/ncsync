# Current architecture

This is an as-is map of the code in the current working tree, not a statement
that all [requirements](requirements.md) are met. The source and tests are the
authority for exact behavior.

## Components

| Location | Responsibility |
| --- | --- |
| `cmd/ncsync/main.go` | Load configuration, set the Go soft memory limit and logger, handle signals, open DAV and state, start push and run the scheduler. |
| `cmd/ncsync/loop.go` | Serialize sync passes; coalesce push hints; select polling, reconciliation and delayed pass retries. |
| `internal/config/config.go` | Parse and validate `NC_*` environment settings; redact credentials in the config description. |
| `internal/dav/client.go` | Nextcloud WebDAV PROPFIND and GET; XML metadata, authentication, transport, idle timeouts, bounded request retries and range-response validation. |
| `internal/push/discovery.go`, `listener.go` | Discover Client Push through OCS; authenticate a WebSocket, maintain liveness and reconnect with jitter; send coalesced hints. |
| `internal/syncer/syncer.go` | Compare directory etags, traverse changed branches, download and delete recorded entries, and record successful work. |
| `internal/syncer/download.go`, `partial.go` | Stream and validate downloads; manage scoped, checkpointed range partials and publish them. |
| `internal/state/store.go`, `lock_*.go` | In-memory path/child indexes backed by a buffered JSON-lines append log, replay, compaction and a platform-specific lock. |
| `Dockerfile`, `docker-compose.yml`, `.env.example` | Cross-compiled CGO-free image, a single-service Docker example, and sample environment. There is no Home Assistant app package, RouterOS app package or integration-test Compose stack here. |

Tests live beside their packages, including scheduler/push integration tests in
`cmd/ncsync/`. `go.mod` uses Gorilla WebSocket; the runtime image is distroless.

## Lifecycle and data flow

1. Configuration is read from the environment. `run` creates a DAV client and
   opens the state file with a lock. It starts a push listener unless in one-shot
   mode or push is disabled. SIGINT/SIGTERM cancel the shared context.
2. The scheduler runs one pass at a time. `NC_PUSH=off` polls; `auto` polls
   while push is unavailable; `required` fails if initial push setup fails and
   does not poll on later disconnects. A successful connection sends a catch-up
   hint. Optional reconciliation runs while push is ready. A failed pass is
   retried after `NC_POLL`; first-pass DAV authentication failure is fatal.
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

## Important current limitations

- Push notifications are hints, not a journal. By default reconciliation is
  disabled while push is healthy; local drift in an unchanged directory is not
  detected until that directory is listed. E2EE folders are skipped by default.
- Request concurrency is bounded, but goroutines are created per changed child,
  DAV XML responses are decoded into memory, and the whole state index resides in
  RAM. The Go memory limit is soft. These are relevant for very wide directories
  and large trees.
- Directory commits follow child work, but `removeStale` records deletion errors
  via `s.fail` without returning a failure to `syncDir`, which can still write
  that directory's etag. State background flush/sync errors are ignored, as is
  `Close`'s returned error in `run`; compaction iterates a map. Do not treat these
  paths as proven crash-consistency guarantees without further analysis and tests.
  Disposable downloads do not fsync each payload before rename.
- Deletion is based on recorded paths, but removing a recorded directory uses
  `os.RemoveAll`, which also removes any local-only contents inside it. Local path
  checking rejects unsafe segments but does not establish a general symlink-safe
  filesystem boundary. Inspect and test deletion/path behavior before changing it.
- `docker-compose.yml` currently documents a runtime against an externally
  configured server; it is not the development-only macOS integration stack
  required by the project standards. Platform deployment and unattended recovery
  still need end-to-end validation on the target devices.
