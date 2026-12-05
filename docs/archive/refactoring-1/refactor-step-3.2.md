# Step 3.2 — Private staging and aggregate reservations

Selected step: **3.2**; status: **passed local gate**. This records the local
staging/admission deliverable only. The Stage 3 cumulative gate and production
acceptance remain open.

## Scope delivered

- Added `internal/staging` for fixed-length opaque files under
  `control/staging/`. `Manager.Create` reserves aggregate capacity, commits the
  repository checkpoint ownership reference, then creates the file with
  exclusive creation. Its name is 32 lowercase hexadecimal characters and has
  no remote basename or path component.
- Added guarded-volume capacity snapshots and private-directory creation/opening.
  Linux reads `statfs` from the retained verified volume handle and verifies
  staging directories are service-owned mode 0700 without following links.
  Available bytes/inodes are advisory; actual write/quota errors remain final.
- Added checkpoint lifecycle hooks to the existing schema-v1 `checkpoints`
  table: insert without replacing an owner, update only while the artifact ref
  matches, bounded keyset pages, and compare-and-delete. Checkpoint advancement
  follows payload sync. Reopen requires exact agreement between file size and
  the durable checkpoint offset; uncheckpointed tails are not exposed.
- Added aggregate replacement byte/inode reservations using the shared
  `resource.Admission`, serialized against guarded available capacity. A
  mandatory positive caller-supplied recovery byte/inode floor is held back for
  index growth, retirement/recovery metadata and migration. Existing complete
  and retired objects are already charged against filesystem available space;
  they are never deleted to admit a replacement. Written bytes remain reserved
  until payload sync and the corresponding checkpoint transaction both succeed.
- Discard checks the current durable owner, removes only its opaque file, syncs
  the private directory, then compare-deletes the checkpoint. Unreferenced files
  and remote lookalikes are left untouched. `Close` releases transient permits
  without deleting durable bytes or ownership. `ForgetPublished` clears only the
  checkpoint after the sole publisher has completed its own durable move/sync.
- Updated the as-is architecture and progress record. Reviewed the root README;
  no user-facing runtime behavior changed, so no README edit was needed. The
  runtime and staging manager remain disconnected from production traffic.

## Contracts and recovery

- Names are exactly `control/staging/<32 lowercase hex characters>`. Ownership
  comes from the repository checkpoint, not the name. Checkpoint v1 already
  carries the remote path, source identity, validator, durable offset, digest
  and artifact reference, so this step does not change the SQLite schema version
  or require migration.
- The owner checkpoint is committed before exclusive file creation. A synced
  payload precedes an offset/digest update. If namespace sync, data write,
  checkpoint update or close fails, the mirror remains unchanged and the
  reference/artifact is preserved for inspection/recovery. An unsynced or
  uncheckpointed tail cannot be reopened as publishable content.
- `ForgetPublished` is a lifecycle hook only: the future sole publisher must
  complete the rename and directory durability barriers before calling it; the
  staging manager never mutates the mirror.
- Reservation checks subtract in-process outstanding bytes/inodes and mandatory
  recovery floors from the verified volume's advisory available-capacity
  snapshot. Writes beyond the estimate grow the reservation before writing;
  successful writes release reserved bytes only after sync and checkpoint commit.
  Filesystem quotas and concurrent host writers can invalidate any snapshot;
  `ENOSPC`/quota errors are returned and never trigger removal of complete data.
- There is no sweep or automatic removal of unknown artifacts. Physical staged
  bytes consume filesystem capacity across restart; transient reservations do
  not survive restart. Checkpoint refs remain durable, and `OpenOwned` validates
  the referenced file before exposing it to a later isolated publisher.

## Validation and evidence

Environment: Go 1.27.4, darwin/arm64; golangci-lint v2.15.0.

| Check | Result |
| --- | --- |
| `go test ./internal/staging ./internal/state ./internal/volume -count=1` | Passed; aggregate concurrent reservations, reserve exhaustion, cancellation/release, restart accounting, 2/4-GiB reservation boundaries, opaque names, checkpoint ownership, quota-like write failure, and lookalike/orphan preservation. |
| `make check` | Passed: pinned linter (0 issues), vet and race tests for all packages. |
| Linux arm64 and ARMv7 `go test -c` for `internal/staging` and `internal/volume` | Passed with `CGO_ENABLED=0`. |
| `git diff --check` | Passed. |

The Linux volume guard tests now cover private staging-directory mode and
capacity access, but their mounted-volume integration fixture was not run on
this macOS host. No disposable Linux tmpfs, target filesystem, quota device or
power-loss result is claimed. These local checks do not pass production evidence
for DATA2–3/6, CFG4, RES1–2 or mapped operational cases.

## Handoff

- **Selected step/status:** 3.2, passed local gate.
- **Scope delivered:** guarded private staging/capacity APIs, repository
  checkpoint ownership hooks, aggregate storage/admission manager and focused
  tests, plus this handoff and progress/as-is architecture updates.
- **Contracts/decisions:** schema-v1 checkpoint references own opaque staging
  files; owner is committed before creation; payload sync precedes checkpoint
  advancement; unlink + staging-directory sync precede compare-delete. Byte and
  inode checks are aggregate and retain a mandatory explicit recovery floor.
- **Validation:** focused package tests, `make check`, Linux arm64/ARMv7 test
  cross-builds and diff check passed on the stated host. Linux mounted-volume
  integration, target-device semantics and physical power-loss behavior remain
  untested.
- **Remaining/blocker:** no remaining local Step 3.2 checkpoint. A production
  caller must provide a device-validated recovery floor before wiring this
  manager; transfer resume remains outside this step. Stage 3 cumulative and
  production acceptance gates remain open.
- **Recovery/compatibility:** no SQLite schema version change. The durable
  checkpoint may remain as a safe dangling reference if file creation/removal
  or a later state commit fails. No unknown artifact is deleted; uncheckpointed
  tails are rejected. The old PoC writer remains disconnected.
- **Next invocation:** **3.3**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
