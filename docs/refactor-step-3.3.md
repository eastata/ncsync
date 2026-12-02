# Step 3.3 — Journaled publisher and replay

Selected step: **3.3**; status: **passed local gate**. This is the local
publisher deliverable only. Stage 3's cumulative gate and all production
acceptance remain open.

## Scope delivered

- Added `internal/publisher` as the isolated, serialized sole owner of `mirror/`
  mutation. Its entry points publish a checkpoint-owned file, create/repair a
  directory, delete an owned path only with durable repeated-absence evidence,
  and replay the repository's bounded intent pages before admitting new work.
- File preparation checks the checkpoint's path/ref, size, validator and digest;
  hashes staged bytes with a fixed 256-KiB buffer; sets staged mtime; syncs the
  payload and staging namespace; then commits the operation intent. Ordinary
  same-type file publication uses rename. The destination file receives its
  final mode/mtime and file sync before the destination/staging directory
  barriers and repository completion.
- File/directory transitions and owned deletion durably move the old owned
  object into an opaque `control/retired/<id>.old` slot before installation or
  completion. New directories are prepared and synced under an opaque `.new`
  name before intent commit; guarded device/inode identity distinguishes the
  prepared directory during replay. Directory replacement/deletion uses a
  bounded one-entry emptiness check and never recurses. If unexpected children
  appear during retirement, the publisher attempts to restore the old directory
  and leaves the operation blocked with evidence intact.
- Added compare-and-set intent creation/advancement, atomic completion of owned
  entry/work/candidate/checkpoint state, and terminal intent removal in
  `internal/state/repository.go`. The schema remains version 1; object and
  deletion-candidate recovery facts use the existing bounded identity columns.
- Added volume-guard file identity and metadata operations plus a scoped open for
  service-owned objects in the private retirement directory. Added publisher
  returned-error/replay tests (including read-only `EROFS`), a durable-snapshot
  crash/replay model for lost and reordered namespace writes, and repository
  transaction regressions. Added a focused staging-boundary regression proving a
  short write cannot advance its checkpoint or expose its partial tail.
- Updated `docs/architecture.md`. Reviewed the root README/examples; the runtime
  is not connected to this publisher, so no user-facing behavior changed.

## Contracts and recovery

- Intent protocol states are **prepared (1)**, **old safely retired (2)** and
  **published (3)**. Intent identity and expected digests are immutable after
  insertion. Stage/replay validate checkpoint ownership, staged/destination/
  retired digests, object types and prepared-directory device/inode identity.
- A new publisher refuses all mutation calls until `Replay` has succeeded; any
  later uncertain operation pauses mutation until replay succeeds again.
- New prepared bytes and metadata precede intent commit. Any old type-change or
  deletion object is retained in retirement and both affected directories are
  synced before the intent advances. Installed file bytes/metadata and affected
  directories are synced before one repository transaction updates ownership,
  removes work and stale absence evidence, clears only the matching checkpoint,
  and marks the intent published. Reclamation is separately retryable; a failed
  state or filesystem operation pauses later publisher mutations until replay.
- `DeleteOwned` requires a repository absence candidate with at least two
  observations and stores its scan, timestamps, count and policy generation in
  the intent. The caller/reconciler still owns the applicable grace period,
  policy-generation checks and authority to request deletion.
- Unknown destinations, digest/type contradictions, missing retirement evidence
  and unknown directory children block without recursive cleanup. Atomic file
  rename does not promise an atomic tree snapshot.
- Nested paths are published one directory at a time, parent first; the publisher
  verifies an existing confined directory parent before creating an intent.
- Directory identity in a journal is the guarded filesystem device/inode pair.
  It prevents replay from accepting a different directory at that path; it is
  scoped to the independently verified volume and is not a substitute for actual
  device/power-loss evidence.

## Validation and evidence

Environment: Go 1.27.4, macOS arm64; golangci-lint v2.15.0. Disposable Linux
integration ran in Docker Desktop LinuxKit, kernel 6.12.5, linux/arm64, Alpine
3.21, with a 128-MiB tmpfs.

| Check | Result |
| --- | --- |
| `go test ./internal/publisher ./internal/state ./internal/volume` | Passed. Covers ordinary replacement, file↔directory transitions, missing-file repair, nested parent-first creation, repeated absence requirement, unowned/unknown data preservation, read-only `EROFS`, failure at rename/sync/metadata/close/unlink/intent transactions, repeated replay, missing retirement evidence, and simulated crash/restart with lost or reordered unsynced namespace changes across new files/directories, replacements, type changes, deletion and partial reclamation. |
| `go test ./internal/staging -run TestShortStageWriteCannotAdvanceCheckpoint -count=1` | Passed. A short payload write leaves the prior durable checkpoint unchanged and the incomplete tail unavailable for reopen. |
| `make check` | Passed after implementation and docs: pinned linter (0 issues), `go vet ./...`, and `go test -race ./...`. |
| Linux arm64 and ARMv7 `go test -c` for `internal/publisher`, `internal/staging`, `internal/state`, and `internal/volume` | Passed with `CGO_ENABLED=0`. |
| `TestMountedVolumeEnrollmentIntegration` on disposable Linux tmpfs | Passed. Exercised guarded retired-file open with public mode, file metadata/sync, object identity across directory rename, rename/unlink/rmdir and directory sync barriers, plus existing mount/lock/confinement regressions. Bind-alias locking and detached-mount revocation also passed. |
| `git diff --check` | Passed. |

The publisher crash model persists repository commits and namespace snapshots at
sync barriers; it is deterministic fault evidence, not an implementation of every
filesystem's writeback/reordering rules. Linux integration exercises the guard,
not a complete publisher run over a physical target filesystem. No production
traffic, target-device, quota/read-only, power-cut or remount-loss acceptance is
claimed. Those remain open under the mapped requirements/cases and Stage 6.

## Handoff

- **Selected step/status:** 3.3, passed local gate.
- **Scope delivered:** journaled publisher/replay, transactional repository
  completion and intent operations, guarded file identity/metadata/retirement
  access, focused tests, current-architecture update and this handoff.
- **Contracts/decisions:** schema v1 unchanged; intent states 1/2/3; ordinary
  file rename vs. explicit retirement for type changes/deletion; no recursive
  deletion; repeated absence candidate required and captured; checkpoint cleanup
  is atomic with durable publication completion. Details are above and in
  `docs/refactor-stage-3.md` §3.3.
- **Validation:** `make check`, focused tests, Linux arm64/ARMv7 cross-builds,
  disposable LinuxKit tmpfs integration and `git diff --check` passed as listed.
  Physical power-loss/reordering, target filesystems and actual device tests are
  unrun.
- **Remaining/blocker:** no remaining local Step 3.3 checkpoint. Runtime/engine
  integration remains disconnected for later selected steps; policy grace and
  generation authority remain with the reconciler. Stage 3 cumulative gate and
  production acceptance are open.
- **Recovery/compatibility:** no SQLite schema version or old PoC compatibility
  change. Unfinished intents and referenced staging/retirement objects are
  preserved for replay; unsupported/mismatched identities block rather than
  guess. Never connect the old PoC writer to this format.
- **Next invocation:** **3.4**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
