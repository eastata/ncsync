# Current architecture

This page maps the implementation in the working tree. The
[requirements](requirements.md) describe desired behavior; consult source and
tests before assuming a requirement is implemented or verified.

## Components

| Location | Responsibility |
| --- | --- |
| `cmd/ncsync/cli.go`, `runtime.go` | Dispatch `check`, `enroll`, `sync-once`, `serve`, and `status`. Synchronization commands open the guarded volume, create/open repository state, replay publication intents, then connect DAV, staging, transfer, publisher, reconciliation, independent audits and (for `serve`) the controller/push listener. Status uses a live endpoint first and a locked, existing-only inspection path when stopped. |
| `cmd/ncsync/loop.go`, `internal/controller/` | Serialized controller with one-minute incremental polls, 24-hour durable full enumeration, optional coalesced Client Push hints, bounded storage and DAV retry waits, classified outcomes and retry policy. Probe execution itself can take additional time. |
| `internal/config/` | Strict immutable schema-2 JSON/environment generations, an existing storage root, bounded protected-secret reads and allocation/resource settings. There is no storage-mode setting. |
| `internal/volume/` | Linux directory-root verification, private writer lock, `openat2` confinement, and canonical enrollment descriptors. Enrollment performs a private capability probe; status uses a private FD-anchored control socket. Other platforms fail closed for runtime mutation. |
| `internal/resource/` | Detect host/cgroup CPU, memory and descriptor budgets; derive bounded workers and shared memory, staging, request, socket, byte-rate and inode admission. |
| `internal/dav/` | Nextcloud WebDAV and range GET transport. `ListTo` streams bounded validated observations and rejects incomplete/aliased/out-of-scope listings. Requests share runtime admission and reread the protected secret. |
| `internal/push/` | OCS Client Push discovery, authenticated WebSocket lifecycle, reconnects, heartbeats and capacity-one change hints. Push accelerates, but never replaces, polling. |
| `internal/state/` | Guard-confined SQLite repository with bounded batches/pages, indexed persistent work, scan generations, owned entries, checkpoints, intents, deletion candidates and independent audit cursors. Schema v9 uses one `control/index.sqlite`, with no alternate generations or rebuild API. First initialization requires a control directory containing only the version-2 enrollment descriptor. Offline status uses the same opener with a read-only VFS and refuses pending SQLite journal recovery. |
| `internal/staging/` | Private opaque checkpoint-owned staging artifacts, shared capacity reservations, verified resume and owned cleanup. Bounded cleanup removes only aged canonical orphans or aged checkpoint-owned files with no active handle; unknown names and live owners are preserved. |
| `internal/maintenance/` | Independent bounded cleanup loop with a synced control-file cursor. It advances abandoned provisional-scan cleanup, aged staging-orphan and checkpoint reclamation, completed publisher-intent reclamation, and at most 32 incremental SQLite vacuum pages per maintenance tick; unfinished intents and unknown artifact names are preserved. |
| `internal/transfer/` | Bounded ordinary/range transfer validation, streaming hashes, source/version-bound resume and pre-publication revalidation. Only complete verified artifacts reach the publisher. |
| `internal/audit/` | Independent rotating local SHA-256 scrub and unconditional remote byte audit. Each advances a durable keyset cursor after every item, shares memory/network admission, and queues detected drift as ordinary content work. Active sync cancels background audit reads; committed audit items remain durable and audits resume during idle/retry waits. Normal network work takes priority over audit bytes in the shared limiter. |
| `internal/publisher/` | Sole mirror mutation owner. Durable intents, payload/namespace barriers, type replacement, owned deletion and replay are serialized; bounded reclamation considers only aged state-3 completed intents, while unfinished intents and unexpected descendants block destructive changes. |
| `internal/reconcile/` | Bounded fixed-worker reconciliation over streamed provisional scans and durable directory/content/full-scan/post-child work. Per-item cooldowns and fair work-class rotation retain failures. Absence candidates require complete stable observations; encrypted/excluded scopes remain durable incomplete coverage. |
| `internal/diagnostics/` | Bounded redacted structured logging and worker activity monitoring for controller, scanner, transfer, publisher, auditor and maintenance. The runtime owns the status snapshot; there is no second status store or debug-capture API. Stale running work is signaled as stalled; explicit network, limiter, storage and backoff waits remain `waiting_external` and do not refresh useful-progress time. |

Automatic resource planning can derive more than the reconciler's maximum of 32
workers on large hosts, preventing startup. Set `NC_WORKER_LIMIT` to at most 32
until those limits are aligned.

## Storage boundary

Storage is always an allocated directory. The former dedicated-filesystem design
independently verified the intended mount and used filesystem-wide exclusion to
avoid writing into an underlying path when a disk was missing. That deployment
contract is no longer supported: there are no mount tokens, device controls,
storage-mode fields or compatibility/migration paths.

The remaining safeguards are useful without a dedicated device: source enrollment,
same-root writer exclusion, root-replacement detection, confined file access,
durable publication intents and replay, verified checkpoints, audits and bounded
reclamation. They protect logical identity and content, not physical backing,
indistinguishable clones or hidden host-side allocation changes. Corrupt or lost
state with surviving artifacts blocks initialization; no automatic rebuild exists.

The executable is a CGO-free distroless image. The isolated Compose stack and
checks against the Nextcloud container are development/integration tools, never
production services or credentials.
