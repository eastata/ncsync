# Step 3.3 — Journaled publisher and replay

Selected step: **3.3**; status: **passed local gate, including reopened
source-rebuild ownership recovery follow-up**. This is the local publisher
deliverable only. Stage 3's cumulative gate and all production acceptance remain
open.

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
- At the original Step 3.3 delivery, updated `docs/architecture.md` and reviewed
  the root README/examples; the runtime was not yet connected to this publisher.
  The reopened recovery contract is now documented in the README and architecture
  pages because it affects deployed rebuild behavior.
- Reopened the publisher ownership prerequisite from Step 4.2. Existing confined
  unowned directories can be traversal containers without acquiring ownership;
  matching unowned files are accepted only after local SHA-256 equality with the
  independently validated staged payload. Conflicts stay intact. Added nested,
  matching/conflicting-file and crash/restart regressions and updated the current
  and proposed architecture, integration guidance, README, progress and affected
  recovery handoffs.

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
- For rebuilt directory observations, an already existing confined directory is
  a non-owned traversal container: `EnsureDirectory` does not mutate it, mark it
  owned, or permit deletion from its presence. A missing observed directory is
  still prepared under an opaque name, synced, journaled with device/inode
  identity and only then committed as owned. A conflicting local file blocks the
  directory operation.
- For an unowned existing regular file, `PublishFile` independently hashes the
  destination after validating the checkpoint-owned stage. It permits journaled
  ownership adoption only when the local SHA-256 equals the staged
  source-validated SHA-256. The equal local bytes are retained; the intent's
  expected destination digest and desired digest are the same value and are
  rechecked during replay. The stage remains the recovery source until the local
  file and both namespaces cross their sync barriers, then is removed before
  transactional ownership completion. This does not infer ownership or equality
  from remote IDs, validators, size, mtime, checksum metadata or filename. A
  mismatch/type conflict is not journaled; local bytes and staged recovery data
  remain, and work stays unresolved.
- Directory identity in a journal is the guarded filesystem device/inode pair.
  It prevents replay from accepting a different directory at that path; it is
  scoped to the independently verified volume and is not a substitute for actual
  device/power-loss evidence.

## Rebuilt observation recovery

This is the bounded publisher contract repairing the prerequisite in the
[Step 4.2 handoff](refactor-step-4.2.md#source-rebuild-recovery-prerequisite):

- An existing confined directory matching the current directory observation is
  usable for parent-first traversal without changing its repository ownership.
  Presence/type are not ownership proof; no deletion or destructive type change
  follows from this no-op. Missing directories use the regular prepared-directory
  journal and become owned only after the prepared device/inode identity is
  installed, synced and transactionally completed.
- A rebuilt unowned file is compared by hashing the local regular file and the
  already checkpoint-validated, source-validated stage. Only equal SHA-256 values
  permit ownership adoption. The local bytes are retained; the intent records the
  same digest as expected destination and desired content. Replay rechecks the
  local digest, applies/syncs required metadata and destination namespace, then
  removes/syncs the redundant stage before transactional ownership completion. If
  the destination is absent while the stage remains, ordinary missing-file
  publication can recover it. A different digest, type, unreadable object or
  changed destination blocks without discarding local bytes, staged bytes or work.
- No ownership/equality is derived from remote metadata. The SQLite repository
  schema and state-1/2/3 protocol remain unchanged. New publisher intents use v2;
  replay continues to accept v1 intents, while v1 publishers reject v2 intents
  rather than guessing their semantics.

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
| Reopened Step 3.3 recovery follow-up: `go test ./internal/publisher ./internal/state ./internal/staging -count=1` | Passed. Covers same-digest rebuilt-file adoption without replacing local inode/content, conflict preservation, unowned nested-directory traversal, publisher-created missing nested directories, v1 intent replay, and crashes/restarts after destination sync failure and after stage unlink before its namespace barrier. |
| Reopened Step 3.3 recovery follow-up: `make check` | Passed: pinned golangci-lint v2.15.0 (0 issues), `go vet ./...`, and `go test -race ./...`. |
| Reopened Step 3.3 recovery follow-up: `git diff --check` | Passed after implementation and documentation updates. |

The publisher crash model persists repository commits and namespace snapshots at
sync barriers; it is deterministic fault evidence, not an implementation of every
filesystem's writeback/reordering rules. Linux integration exercises the guard,
not a complete publisher run over a physical target filesystem. No production
traffic, target-device, quota/read-only, power-cut or remount-loss acceptance is
claimed. Those remain open under the mapped requirements/cases and Stage 6.

## Handoff

- **Selected step/status:** 3.3, passed local gate including the reopened
  source-rebuild ownership recovery follow-up.
- **Scope delivered:** journaled publisher/replay, transactional repository
  completion and intent operations, guarded file identity/metadata/retirement
  access, focused tests, same-digest rebuilt-file recovery, non-owning traversal
  of existing rebuilt directories, current/proposed architecture and affected
  recovery documentation updates.
- **Contracts/decisions:** SQLite schema unchanged in this follow-up; publisher
  intents use v2 with replay support for v1; protocol states remain 1/2/3; ordinary
  file rename vs. explicit retirement for type changes/deletion; no recursive
  deletion; repeated absence candidate required and captured; checkpoint cleanup
  is atomic with durable publication completion. The SQLite schema is unchanged;
  new publisher intents use v2 and replay accepts v1 and v2. Rebuilt directories
  remain unowned when simply traversed. An existing unowned file is adopted only when its
  local digest equals the verified staged digest; the journal records that same
  digest as expected old and desired content, and replay rechecks it. Equal local
  bytes are retained; conflicts are preserved.
  Details are above and in `docs/refactor-stage-3.md` §3.3.
- **Validation:** `make check`, focused publisher/state/staging tests, earlier
  Linux arm64/ARMv7 cross-builds,
  disposable LinuxKit tmpfs integration and `git diff --check` passed as listed.
  Physical power-loss/reordering, target filesystems and actual device tests are
  unrun.
- **Remaining/blocker:** no remaining local Step 3.3 publisher checkpoint. The
  rebuild-inclusive Stage 5.3 soak has not been rerun and remains the next
  downstream evidence gate; no end-to-end rebuild/Nextcloud result is claimed.
  Policy grace and generation authority remain with the reconciler. Stage 3
  cumulative gate and production acceptance are open.
- **Recovery/compatibility:** no SQLite schema version or old PoC compatibility
  change. The updated publisher replays v1 and v2 intents; a v1 publisher rejects
  v2 intents rather than interpreting them as older file operations. Unfinished
  intents and referenced staging/retirement objects are preserved for replay;
  unsupported/mismatched identities block rather than guess. Never connect the
  old PoC writer to this format.
- **Next invocation:** **5.3** to rerun the rebuild-inclusive recovery soak,
  only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
