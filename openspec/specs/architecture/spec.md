# Architecture Specification

## Purpose

System boundaries and a working-tree implementation map. This map is not
proof that target requirements or platform acceptance tests are satisfied.
Inspect source and tests before relying on a current mechanism.

## Requirements

### Requirement: Runtime composition
Synchronization SHALL open a guarded storage volume and repository, replay
publication intents before reconciliation, and coordinate DAV, staging,
transfer, publishing and audits. Status SHALL support the live service and a
guarded existing-state inspection when stopped.

#### Scenario: Process starts synchronization
- **WHEN** `sync-once` or `serve` opens an enrolled repository
- **THEN** unfinished publication intents are replayed before new reconciliation mutations.

### Requirement: Serialized ownership boundaries
The controller SHALL own scheduling and cancellation; reconciliation SHALL
schedule durable bounded work; the publisher SHALL be the sole mirror mutation
owner. Resource admission SHALL be shared across the relevant work.

#### Scenario: Reconciliation discovers changed content
- **WHEN** a validated transfer is ready to change the mirror
- **THEN** the publisher performs the mutation through its durable intent boundary.

### Requirement: Bounded diagnostics ownership
The runtime SHALL own the status snapshot, and diagnostics SHALL provide
bounded redacted logging and worker monitoring. Deliberate external waits SHALL
remain distinct from stale running work.

#### Scenario: Worker is waiting on an external dependency
- **WHEN** a worker is in a deliberate network, limiter, storage or backoff wait
- **THEN** status identifies it as an external wait rather than useful progress or a stalled worker.

## Current component map

| Location | Current responsibility and boundaries |
| --- | --- |
| `cmd/ncsync/cli.go`, `cmd/ncsync/runtime.go` | Dispatch `check`, `enroll`, `sync-once`, `serve`, `status`; open guarded storage/state, replay, compose DAV, staging, transfer, publisher, reconciliation, independent audits and, for `serve`, controller/push. Status prefers live endpoint, then locked existing-only inspection. |
| `cmd/ncsync/loop.go`, `internal/controller/` | Serialized scheduling, one-minute incremental polls, 24-hour durable full enumeration, coalesced push hints, classified outcomes and bounded storage/DAV retry. Probe execution may add time. |
| `internal/config/` | Strict immutable schema-2 JSON/environment generations, existing root, protected-secret reads and resource settings; no storage-mode field. |
| `internal/volume/` | Linux root verification, private writer lock, `openat2` confinement, enrollment descriptors and capability probe; private FD-anchored status socket. Other platforms fail closed for runtime mutation. |
| `internal/resource/` | Host/cgroup CPU, memory and descriptor detection and bounded worker, memory, staging, request, socket, byte-rate and inode admission. Automatic workers are capped at 32, with configuration and allocations able to lower it. |
| `internal/dav/` | Nextcloud WebDAV and range GET; `ListTo` streams bounded observations and rejects incomplete, aliased or out-of-scope listings. Requests use shared admission and reread the protected secret. |
| `internal/push/` | OCS discovery, authenticated WebSocket lifecycle, reconnects, heartbeats and capacity-one hints. Push does not replace polling. |
| `internal/state/` | Guard-confined SQLite with bounded batches/pages, indexed work, scans, owned entries, checkpoints, intents, deletion candidates, audit cursors and the durable reconciliation-success timestamp. Schema v10 uses `control/index.sqlite`; a valid v9 index is upgraded once on writable open, and there are no alternate generations or rebuild API. First initialization requires only the version-2 descriptor; read-only offline status refuses pending SQLite journal recovery. |
| `internal/staging/` | Private opaque checkpoint-owned artifacts, capacity reservations, verified resume and bounded cleanup of aged canonical orphans or checkpoint files without active handles. Unknown names and live owners are retained. |
| `internal/maintenance/` | Bounded cleanup with synced control-file cursor, abandoned provisional scans, superseded listing history, staging/checkpoints, completed publisher intents and at most 32 incremental SQLite vacuum pages per tick; unfinished intents and unknown artifacts survive. |
| `internal/transfer/` | Bounded normal/range validation, streaming hashes, source/version-bound resume and pre-publication revalidation. Only complete verified artifacts reach the publisher. |
| `cmd/ncsync/audit_gate.go`, `cmd/ncsync/runtime.go`, `internal/audit/` | Independent rotating local SHA-256 scrub and unconditional remote byte audit with durable per-item keyset cursors, shared admission and ordinary work for drift. Continuous reconciliation pauses admission between files without canceling an admitted audit; `serve` uses single-entry batches within the existing per-tick budget. Shutdown and storage-session recovery cancel and join audit workers. `sync-once` retains its worker-sized bounded batches. Normal network work has priority. |
| `internal/publisher/` | Sole mutation owner: serialized intents, payload/namespace barriers, type replacement, owned deletion and replay. Bounded reclamation handles aged state-3 completed intents only; unfinished intents and unexpected descendants block destructive changes. |
| `internal/reconcile/` | Fixed workers over streamed provisional scans and durable directory/content/full-scan/post-child work; cooldowns and fair rotation retain failures. Absence candidates require complete stable observations; encrypted/excluded scopes remain incomplete. |
| `internal/diagnostics/` | Bounded redacted structured logging and controller, scanner, transfer, publisher, auditor and maintenance activity tracking. No second status store or debug-capture API exists. |

The executable is CGO-free and packaged in a distroless image. Compose and its
Nextcloud container are development/integration tools, not production
services or credentials. The historical storage-boundary decision is recorded
in [storage](../storage/spec.md).
