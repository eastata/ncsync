# Step 4.2 — Persistent bounded reconciliation

Selected step: **4.2 (reopened recovery follow-up)**; status: **local follow-up
passed**. In addition to the original local gate and durable rebuild-to-reconciliation
queue repair, unchanged rebuilt observations were validated through nested
reconciliation work and publisher crash/restart recovery. The publisher ownership
prerequisite was repaired and locally validated under Step 3.3. The rebuild-inclusive
Step 5.3 soak remains pending. Stage 4 cumulative and production acceptance remain
open.

## Scope delivered

- Added isolated `internal/reconcile` using `dav.Client.ListTo`, provisional
  disk-backed scan generations, indexed child work, a fixed worker pool and
  round-robin selection across directory scans, content outcomes and
  post-child checks. It has no CLI or production caller.
- Buffered listing observations in batches of 128. Incomplete/failed `ListTo`
  calls leave a provisional scan and durable retry work; only a successful full
  listing can atomically commit observations, changed-child work and a pending
  directory coverage check.
- Added pre/post directory observation checks. A directory remains dirty until
  descendant work resolves and a fresh depth-zero observation matches the
  committed listing's self observation. A changed directory is rescanned.
- Added durable retry deadlines with per-item exponential cooldown capped at five
  minutes. Descendant completion transactionally wakes ancestor checks; the
  descendant query and parent deferral are also serialized to prevent a lost
  wakeup. Run-level error reporting retains a count and first error rather than
  accumulating one diagnostic per failed tree entry.
- Extended the repository with automatic scan ID/generation allocation, bounded
  observation/work batches, atomic scan finalization, indexed dirty-descendant
  checks and work completion/retry/defer operations. An interrupted scan reuses
  its open row with a new generation after clearing provisional observations,
  avoiding unbounded scan rows from repeated listing failures. No schema version
  change was needed.
- File outcomes are injected fixture callbacks only. No transfer, staging,
  publisher, absence/deletion, polling/push scheduler or production cutover was
  added. Updated the as-is architecture; reviewed README/examples and found no
  user-facing behavior change while this engine remains disconnected.
- Reopened the recovery contract after Step 5.3 found that a source rebuild drops
  ownership and work. A complete scan now queues every unowned observed file for
  ordinary content work and every unowned observed directory for recursive scan
  work, even when source metadata is unchanged. Added repository rebuild/reopen
  and nested-path regression coverage plus a focused reconciliation fixture.

## Contracts and recovery

- Work states are directory scan, directory post-child check and file content.
  The work table remains the source of unresolved work across restart; a failed
  or canceled item is never removed as successful. Stable unrelated items
  continue while another item's work is cooling down.
- `StartScan` creates an open provisional generation. Reusing an incomplete scan
  deletes its provisional observations and advances its generation; that scan
  never represented coverage. A completed scan's observations remain available
  for its directory's post-child comparison and later absence-policy owners.
- The DAV callback may persist earlier observations before a later parser error.
  The reconciler does not call `CommitDirectoryScan` or
  `CompleteDirectoryCheck` unless the entire `ListTo` call succeeds. Failed or
  incomplete scans cannot establish completion or absence.
- Directory finalization compares prior indexed entries and creates work for
  changed direct children in the same SQLite transaction that commits the
  completed observations. Directory completion waits for all indexed descendant
  work and a stable depth-zero self observation. Work resolution wakes ancestor
  checks in the same transaction as resolving a child.
- Work selection retains only a fixed-size batch plus at most the configured
  worker count in flight (default 4; accepted range 1–32). The SQLite repository
  still uses one connection and 256-row API limits. The database schema remains
  v2; no old state rewrite or PoC writer compatibility is introduced.
- The current repository schema accepts nonnegative `RemoteSize`; a missing DAV
  content length is represented as zero in the 4.2 observation. New/changed files
  are still queued regardless of size, so this does not hide missing-metadata
  items. Step 4.3 must preserve the distinction between unknown size and a true
  zero-byte object before using size for transfer validation.
- Source-derived rebuild rows remain unowned and digest-free. Reconciliation
  schedules their ordinary verified work without changing source metadata or
  inferring local completion. This restores the durable discovery obligation,
  not publisher authority to replace or adopt an existing local object.
- Completed scan history/observations are retained; no scan-history reclamation
  was introduced. This is useful evidence for later absence policy but requires
  a bounded retention owner before long-lived production operation.

## Local evidence and remaining acceptance

Focused reconciler fixtures cover a failed item with unrelated progress, restart
and cooldown recovery, access loss, source changes between child work and parent
post-check, stable convergence, and a 1,200-file wide / 48-level deep tree with
maximum active file outcomes bounded by the configured three workers. Repository
tests cover atomic child-work scheduling, stable/changed post-checks, incomplete
scan restart, and keyset iteration of 200,000 entries plus 10,000 due work items.

The bounded-resource profile ran precompiled Linux arm64 test binaries on Docker
Engine linux/arm64 with 1 CPU, a 256-MiB cgroup memory limit, `GOMEMLIMIT=80MiB`
and `GOMAXPROCS=1`. The 200,000-entry/10,000-work repository fixture and the
wide/deep fixed-worker fixture both passed. This is local deterministic evidence;
it does not measure descriptor high-water under real DAV traffic, actual 200,000
entry reconciliation end-to-end, a real Nextcloud/proxy, target filesystem or
device behavior, or physical power loss.

REC5, DEL1 and RES3 local mechanisms have focused regressions only; all production
requirement and operational-case evidence remains pending in
[`refactor-evidence.md`](refactor-evidence.md). No requirement is marked accepted
by this step.

## Validation

Host: macOS arm64; Go 1.27.4; golangci-lint 2.15.0.

| Check | Result |
| --- | --- |
| `go test ./internal/state ./internal/reconcile -count=1` | Passed. |
| `make check` | Passed: pinned lint (0 issues), `go vet ./...`, `go test -race ./...`. |
| 256-MiB/1-CPU Linux arm64 cgroup fixtures | Passed as described above with 80-MiB Go soft limit. |
| Linux arm64 and ARMv7 `go test -c` for `internal/state` and `internal/reconcile` | Passed with `CGO_ENABLED=0`. |
| `git diff --check` | Passed. |
| Reopened recovery follow-up: `go test ./internal/state ./internal/reconcile ./internal/publisher ./internal/transfer -count=1` | Passed. Includes rebuilding and reopening the repository, unchanged source metadata, durable nested-directory work across restart, and content work for the unchanged nested file. |
| Reopened recovery follow-up: `make check`; `git diff --check` | Passed: pinned golangci-lint 2.15.0 reported 0 issues; `go vet ./...`; `go test -race ./...`; diff check clean. |
| Reopened unchanged-observation recovery validation: `go test ./internal/state -run '^TestRebuildReopenQueuesUnchangedUnownedContentThroughNestedPaths$' -count=1`; `go test ./internal/reconcile -run '^TestUnownedUnchangedNestedObservationsResumeContentWork$' -count=1`; `go test ./internal/publisher -run '^(TestEnsureDirectoryTraversesUnownedRebuiltNestedDirectories|TestMatchingRebuiltFilePublicationReplaysAfterFailureAndRestart)$' -count=1` | Passed. Rebuild/reopen retained unowned root and nested observations, recursive scan work survived repository reopen and enqueued the unchanged nested file; reconciliation processed it with the original source metadata; publisher traversed unowned nested directories and replayed matching-file adoption after injected sync failures and simulated crash/restart while retaining the local inode/content. |
| Reopened unchanged-observation recovery validation: `go test ./internal/state ./internal/reconcile ./internal/publisher ./internal/transfer -count=1`; `make check` | Passed. Pinned golangci-lint 2.15.0 reported 0 issues; `go vet ./...` and `go test -race ./...` passed. |

No real Nextcloud, target filesystem, descriptor-pressure measurement or device
acceptance was run.

## Handoff

- **Selected step/status:** 4.2, reopened local recovery follow-up passed. The
  publisher prerequisite is repaired under Step 3.3; the rebuild-inclusive
  end-to-end recovery soak remains pending under Step 5.3. The original local gate
  passed; Stage 4 cumulative evidence remains open for production acceptance.
- **Scope delivered:** persistent bounded reconciler and focused fixtures;
  repository scan/work operations and tests; current architecture and this
  handoff/progress update.
- **Contracts/decisions:** incomplete scans restart in place without coverage;
  successful directory scans atomically commit observations and changed-child
  work; descendants keep parent coverage dirty until a matching post-child
  observation; work retries persist with bounded cooldowns. Unowned observed rows
  now enqueue normal file or recursive directory work even when metadata matches;
  ownership and digest remain unset until verified publication. See Contracts and
  recovery above.
- **Validation:** focused unchanged-rebuild recovery tests, package tests,
  `make check`, bounded Linux cgroup fixtures,
  arm64/ARMv7 cross-compilation and `git diff --check` passed as listed.
- **Remaining/blocker:** no remaining local Step 4.2 queue-selection checkpoint.
  The publisher prerequisite is repaired under Step 3.3; end-to-end recovery
  after rebuild still needs the explicit Step 5.3 soak. Step 4.3 must handle
  unknown-size metadata distinctly from zero size. Scan history is not yet
  reclaimed. Real-server, descriptor
  high-water, target-filesystem and device acceptance remain pending.
- **Recovery/compatibility:** no schema change; v2 state remains readable. Open
  provisional scan observations are discarded on retry and are not authoritative.
  Durable work is preserved; no mirror files are mutated by this component.
- **Next invocation:** resume **5.3** explicitly to run the rebuild-inclusive
  recovery soak; this handoff does not authorize it.
- **STOP: no further execution step ran in this session.**

## Source-rebuild recovery prerequisite

Repository and reconciliation evidence establishes that a completed source scan
after rebuild requeues unowned files and recursively schedules unowned directories
even when all remote metadata is unchanged. A committed rebuilt row remains
`Owned=false` with an empty digest, and queued work survives repository reopen.
The content callback in the focused reconciler test receives the same source
identity, validator and size; this is not evidence that local bytes are complete.

The publisher prerequisite was repaired in the reopened [Step 3.3 handoff](refactor-step-3.3.md#rebuilt-observation-recovery):

- Existing confined directories observed after rebuild are non-owned traversal
  containers. `EnsureDirectory` leaves them and their ownership state unchanged;
  new directories still use prepared-directory identity, intent/replay, sync
  barriers and transactional ownership completion.
- A local file whose ownership was lost can be adopted only when its independently
  computed SHA-256 equals the freshly source-validated staged file's digest. The
  local bytes are retained; the intent records and rechecks the matching digest
  before ownership completion/replay. Different digests, types or unreadable
  objects remain untouched; their staged artifact and durable work remain
  available for retry.
- Remote size, validator, remote checksum, mtime or IDs never establish local
  ownership or byte equality. The SQLite repository schema is unchanged; new
  publisher intents use v2 and replay continues to accept v1 intents.

Focused publisher tests cover equal/conflicting rebuilt files, nested unowned
directories, a missing nested directory created through the journal, and
directory-sync failure followed by simulated crash/restart replay. This closes the
local publisher prerequisite; a rebuild-inclusive real-Nextcloud/cgroup soak has
not been run and remains owned by Step 5.3.
