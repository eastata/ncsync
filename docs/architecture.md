# Current architecture

This page maps the implementation in the working tree. It is not a claim that
all [requirements](requirements.md) or production acceptance criteria have
passed. See the [operational review](operational-review.md) for failure cases
and the [production proposal](production-architecture.md) for remaining target
work.

## Components

| Location | Responsibility |
| --- | --- |
| `cmd/ncsync/cli.go`, `runtime.go` | Dispatch `check`, `enroll`, `sync-once`, `serve`, and `status`. Runtime commands open the guarded volume, create/open and migrate repository state, replay publication intents, then connect DAV, staging, transfer, publisher, reconciliation, independent audits and (for `serve`) the controller/push listener. |
| `cmd/ncsync/loop.go`, `internal/controller/` | Serialized controller with one-minute incremental polls, 24-hour durable full enumeration, optional coalesced Client Push hints, dependency probes no more than five minutes apart, classified outcomes and one retry authority. |
| `internal/config/` | Strict immutable JSON/environment generations, bounded protected-secret reads and allocation/resource settings. |
| `internal/volume/` | Linux mount/device/root verification, shared filesystem writer lock, `openat2` confinement and explicit empty-volume enrollment. Other platforms fail closed for runtime mutation. Also derives the private local status-socket name. |
| `internal/resource/` | Detect host/cgroup CPU, memory and descriptor budgets; derive bounded workers and shared memory, staging, request, socket, byte-rate and inode admission. |
| `internal/dav/` | Nextcloud WebDAV and range GET transport. `ListTo` streams bounded validated observations and rejects incomplete/aliased/out-of-scope listings. Requests share runtime admission and reread the protected secret. |
| `internal/push/` | OCS Client Push discovery, authenticated WebSocket lifecycle, reconnects, heartbeats and capacity-one change hints. Push accelerates, but never replaces, polling. |
| `internal/state/` | Guard-confined SQLite repository with bounded batches/pages, indexed persistent work, scan generations, owned entries, checkpoints, intents, deletion candidates and independent audit cursors. Schema v7 persists encrypted observation markers, deletion policy/hold evidence, local/remote audit progress and checkpoint progress age. v1–v6 upgrade through validated side-by-side generations and a synced active pointer. First-index creation is allowed only when the enrolled control namespace contains no state artifacts. |
| `internal/staging/` | Private opaque checkpoint-owned staging artifacts, shared capacity reservations, verified resume and owned cleanup. Bounded cleanup removes only aged canonical orphans or aged checkpoint-owned files with no active handle; unknown names and live owners are preserved. |
| `internal/maintenance/` | Independent bounded cleanup loop with a synced control-file cursor. It advances abandoned provisional-scan cleanup, aged staging-orphan and checkpoint reclamation, completed publisher-intent reclamation, and at most 32 incremental SQLite vacuum pages per maintenance tick; unfinished intents and unknown artifact names are preserved. |
| `internal/transfer/` | Bounded ordinary/range transfer validation, streaming hashes, source/version-bound resume and pre-publication revalidation. Only complete verified artifacts reach the publisher. |
| `internal/audit/` | Independent rotating local SHA-256 scrub and unconditional remote byte audit. Each advances a durable keyset cursor after every item, shares memory/network admission, and queues detected drift as ordinary content work. Active sync cancels background audit reads; committed audit items remain durable and audits resume during idle/retry waits. Normal network work takes priority over audit bytes in the shared limiter. |
| `internal/publisher/` | Sole mirror mutation owner. Durable intents, payload/namespace barriers, type replacement, owned deletion and replay are serialized; bounded reclamation considers only aged state-3 completed intents, while unfinished intents and unexpected descendants block destructive changes. |
| `internal/reconcile/` | Bounded fixed-worker reconciliation over streamed provisional scans and durable directory/content/full-scan/post-child work. Per-item cooldowns and fair work-class rotation retain failures. Absence candidates require complete stable observations; encrypted/excluded scopes remain durable incomplete coverage. |
| `internal/diagnostics/` | Redacted structured logging, bounded local snapshots, finite-cardinality counters and worker activity monitoring for controller, scanner, transfer, publisher, auditor and maintenance. Stale running work is signaled as stalled; explicit network, limiter, storage and backoff waits remain `waiting_external` and do not refresh useful-progress time. |

The executable is a CGO-free distroless image. The isolated Compose stack and
real-Nextcloud checks are development/integration tools, never production
services or credentials.

## Runtime and recovery

The CLI loads defaults → strict versioned JSON → explicit `NC_*` overrides.
`check` is read-only. `check --readiness` verifies the current mount and
enrollment descriptor. `enroll` explicitly creates empty `mirror/` and private
`control/` directories and binds them to source/account/root and volume identity.
`sync-once` and `serve` require Linux mount identity, `openat2`, and a
service-owned mode-0700 `/run/lock/ncsync` directory shared by all writers of the
filesystem. First use can create an index only after enrollment and only if no
state artifacts exist. Existing indexes migrate before use; missing/corrupt
indexes are not silently replaced. Publisher replay precedes maintenance and all
mirror writes. The maintenance cursor uses a synced private control file. Aged
checkpoint cleanup uses the durable checkpoint-progress timestamp and confirms
that the owner has no active staging handle while checkpoint creation/progress and
reclamation are serialized by the manager lock. It clears the exact stale owner
record before unlinking, so a crash can leave only an ordinary staging orphan for
the bounded sweeper. Historical checkpoints receive a migration grace period.

`sync-once` runs due work without waiting for future cooldowns and advances one
bounded page of each due audit cursor and maintenance class, including a 32-page
incremental compaction batch. `serve` advances cleanup/compaction independently
once per minute. Its local and remote audit loops are canceled when reconciliation
starts and resume when it becomes idle or enters retry backoff; each completed audit
item commits its own cursor before cancellation can lose its progress. The stale-scan cutoff is fixed at process
start minus seven days, so scans created in that process are protected. It exits 0 when reconciliation work drains
and there are no current deletion holds; it exits 3 for durable pending work,
failures, encrypted/excluded scopes or policy-held deletion confirmations. A zero
exit does not imply full audit coverage. `serve` polls every minute in all push
states and queues a full enumeration every 24 hours. Polling/full scans and push
hints enter the same serialized controller. DAV, OCS, push, workers, memory,
staging and audit traffic share allocation-aware admission. SIGINT
and SIGTERM cancel active work, preserve resumable checkpoints, stop listeners,
close the repository and release the volume lock.

`status` reads a bounded JSON snapshot from a private Unix socket in the
supervisor-provisioned lock directory while `serve` is active. When the service
is stopped it opens the existing guarded repository read-only and reports
durable work, deletion confirmations, exclusions, reconciliation coverage, local
scrub coverage and remote byte-audit coverage. Audit status includes last
complete times, current cursor counts and missed items; live status also includes
the six fixed worker watchdog states and last useful-progress times. Status output contains no
paths, URLs, account names or arbitrary error strings.

## Durable observation and mutation flow

`dav.Client.ListTo` streams a complete validated listing into provisional
repository observations in batches of at most 128. Only a fully successful
listing commits coverage and child work. Full enumeration bypasses unchanged
directory validators and persists its queue across restarts. Directory checks
refresh the parent observation even while descendants remain unresolved; this
lets later access/encryption changes become visible without falsely completing
the parent. Work is queried in bounded pages and processed by a fixed worker
pool; failures retain indexed work with capped per-item cooldowns.

After a source-derived index rebuild, complete scans requeue every unowned file
for ordinary content validation and every unowned directory for recursive
enumeration even when source metadata is unchanged. Rebuilt rows remain unowned
and digest-free until verified publication. The publisher may traverse an
already-confined existing directory for an unowned directory observation without
claiming it; missing directories are still created through a prepared-identity
journal and become owned only on completion. An existing unowned file is adopted
only after the publisher hashes it and confirms its SHA-256 matches the
independently source-validated staged payload. The equal local bytes are retained;
the digest is bound into the journal as the expected destination and desired
content, and rechecked during replay. A mismatch or type conflict leaves both the
destination and staged artifact intact and work unresolved. Remote metadata alone
never establishes local ownership or byte equality. See the
[Step 3.3 recovery contract](refactor-step-3.3.md#rebuilt-observation-recovery) and
[Step 4.2 handoff](refactor-step-4.2.md#source-rebuild-recovery-prerequisite).
New publisher intents use v2; replay continues to accept v1 intents. This does
not change the SQLite repository schema.

Complete stable directory observations produce owned-path absence candidates
only. The normal policy requires two independent observations at least ten
minutes apart and a 24-hour grace. Bulk-loss holds use 72 hours and a fresh full
enumeration at expiry. Startup and detected clock discontinuities conservatively
reset elapsed-time proof. Removals require publisher ownership, candidate evidence
and empty directories; unknown descendants are retained. Policy-held candidates
are reported as incomplete one-shot results.

DAV observations marked encrypted are persisted in schema v6. An encrypted file
or directory becomes `WorkExcluded`; existing owned bytes are retained, absence
evidence below encrypted directories is invalidated, and coverage stays
incomplete. A later complete listing that shows access has returned turns the
scope back into ordinary file/directory work.

Transfers use shared worker/memory/network admission and opaque private staging.
Bodies are bounded to 4 GiB and checked against response framing, known size,
supported server checksums and a local SHA-256. Resume requires a known size,
strong ETag, matching source/path/version identity and a verified durable prefix;
checkpoints are synced every 8 MiB. Missing strong metadata uses a bounded
one-shot transfer with reduced assurance. Before publishing, the runtime
revalidates the current repository observation. The publisher verifies staged
ownership/digest, commits an intent, performs and syncs namespace transitions,
then atomically records ownership and resolves work. During remote type changes,
the prior local type is recovered from its ownership digest until publisher
retirement completes. During rebuild recovery, a local file with no ownership
record is eligible for ownership adoption only when its digest equals a freshly
validated stage; its existing bytes remain in place and conflicting bytes remain
untouched.

The independent audits use separate durable keyset cursors. A mismatch persists
an audit-repair marker and schedules a fresh parent listing; a complete listing
then schedules ordinary content work even when metadata is unchanged. The
publisher may replace a digest-mismatched owned file only with this marker, and
captures the actual old bytes' digest in its journal intent. Failed validation
leaves the existing path and marker intact; successful publication clears the
marker atomically with ownership/work completion.

## Migration and compatibility

The former JSON-lines PoC state store and direct path-mutating syncer have been
removed from the executable tree. No PoC state, filenames, sibling partials or
etags are adopted as ownership evidence. A new deployment must use an
independently verified, empty service volume and explicit enrollment; an
existing PoC deployment must preserve its old storage and state separately.
Rollback is to that preserved old deployment/storage only. Never run an old
writer against the new `mirror/` and `control/` layout or point a new writer at
old state. Repository schema v1–v6 is migrated side-by-side to v7; the active
generation pointer changes only after candidate validation and durability
barriers. The v6→v7 migration gives existing staging checkpoints a fresh
seven-day age grace before independent reclamation can consider them abandoned.

## Current limitations

- Audit cursors are bounded and durable; 30-day coverage can still be missed
  under large trees, inaccessible files or restrictive bandwidth. Status retains
  incomplete/stale coverage rather than advancing the last successful cycle.
  This local gate does not establish production or device acceptance.
- Stage 6 scoped image, resource and deployment acceptance remains open.
  Pi/device, physical power-loss, 4-TiB workload, long-run and actual systemd
  behavior are unverified and waived for this milestone. Disposable Nextcloud
  and deterministic fault tests are not device evidence.
- The Go memory limit is soft and staging capacity snapshots are advisory;
  actual write-time quota/ENOSPC failures remain authoritative.
