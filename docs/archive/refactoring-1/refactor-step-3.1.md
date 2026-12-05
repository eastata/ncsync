# Step 3.1 — Transactional bounded repository

Selected step: **3.1**; status: **passed local gate**. This records the local
repository deliverable only. The Stage 3 cumulative gate and production acceptance
remain open.

## Scope delivered

- Added `internal/state/repository.go` with a version-1 SQLite schema for verified
  mirror/source/account/root/volume identity, owned entries and SHA-256 digests,
  provisional scan generations and observations, indexed work/due times, absence
  candidates, checkpoint references, publication intents, and the persisted
  policy generation.
- Added bounded `PutEntries` batches and keyset pages capped at 256 rows. Opening
  the database reads only schema and the single identity row; it does not replay
  the entry tree into Go maps.
- Added `internal/state/sqlite_vfs.go`. The fixed database name and accepted
  SQLite sidecars map only into `control/`; all file opens, removes and namespace
  syncs use the volume guard. SQLite cannot choose an arbitrary path through this
  VFS. `internal/volume.Guard.EnrolledMirror` returns the canonical descriptor
  only after rereading it under the active guard.
- Configured pure-Go `modernc.org/sqlite` v1.64.0, one open connection,
  `journal_mode=DELETE`, `synchronous=FULL`, `mmap_size=0`, defensive mode and a
  bounded per-connection page-cache target (4 MiB default, configurable up to
  16 MiB).
- Propagated transaction, VFS read/write/sync, file-close and VFS-registration
  errors, including close errors that SQLite's VFS callback API does not return
  to its caller.
- Kept the JSON-lines `state.Store` and old engine call sites disconnected for
  their existing regression tests. The CLI and production traffic do not open
  the new repository. Reviewed the root README and examples; no user-facing
  behavior changed. Updated the as-is architecture.

## Format and recovery contract

- The database is `control/index.sqlite`, beside the independent
  `control/mirror.json` descriptor. SQLite `application_id` is `NCSY` and
  `user_version` is 1. The index binds mirror ID, source URL, account, remote
  root, stable mount root/filesystem/source facts and policy version. Policy
  generation is stored separately from the immutable source/volume binding so
  the later policy owner can invalidate it transactionally.
- An empty database is initialized in one SQLite transaction. Non-empty,
  unversioned state; a foreign application ID; missing identity/schema; identity
  mismatch; missing required tables/indexes; and unsupported versions are
  rejected without a guessed migration.
  A newer schema is not rewritten. JSON-lines PoC state is not imported; no
  compatibility or rollback onto the new format is claimed.
- `modernc.org/sqlite/vfs.Register` sends the main database, rollback journal,
  WAL/SHM probes and super-journals through the confined VFS. The application
  requires DELETE journal mode and FULL synchronous mode. Each VFS file sync is
  followed by a guarded `control/` directory sync; journal deletion syncs the
  directory when SQLite requests it. `control/` files must be service-owned,
  regular, private and single-link. The driver API documents that `File.Close`
  errors are ignored, so the VFS retains them and repository operations/Close
  report them.
- Library references: [`modernc.org/sqlite` v1.64.0 and its VFS package](https://pkg.go.dev/modernc.org/sqlite/vfs@v1.64.0), plus SQLite's
  [`synchronous`](https://sqlite.org/pragma.html#pragma_synchronous),
  [`journal_mode`](https://sqlite.org/pragma.html#pragma_journal_mode) and
  [`mmap_size`](https://sqlite.org/pragma.html#pragma_mmap_size) PRAGMA contracts.
- These barriers express SQLite and VFS requests; they do not prove that a target
  filesystem or device honors them through power loss. The Linux integration
  used disposable tmpfs only. Device/filesystem and physical power-loss evidence
  remains assigned to Stage 6.

## Validation and evidence

Environment: Go 1.27.4, host darwin/arm64; golangci-lint v2.15.0. Docker Desktop
LinuxKit: linux/arm64, kernel 6.12.5-linuxkit, Go 1.27.4, disposable 128 MiB
tmpfs and isolated container with `CAP_SYS_ADMIN`.

| Check | Result |
| --- | --- |
| `make check` | Passed: pinned lint (0 issues), vet, and race tests across all packages. |
| `go test ./internal/state -count=1` | Passed, including 200,000-entry insertion, bounded 256-row keyset iteration, full-population reopen/lookup, 64-bit records, identity/schema rejection, provisional-scan gating, and injected write/sync/close errors. |
| Linux `TestRepositoryUsesVerifiedVolumeAndRejectsSymlinkedDatabaseIntegration` on disposable tmpfs | Passed through `volume.Open` and the custom SQLite VFS; verified real descriptor-bound open, database write, rejection of permissive control-file mode and a symlinked database, and an unchanged outside sentinel. |
| Linux `TestMountedVolumeEnrollmentIntegration` on disposable tmpfs | Passed, including descriptor reread, private-file checks, mount/lock/confinement regressions. |
| `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c ./internal/state` | Passed. |
| `GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go test -c ./internal/state` | Passed. |
| `git diff --check` | Passed. |

The 200,000-entry test is a host correctness/bounded-page exercise, not the
256-MiB/one-core performance or storage-reserve acceptance owned by 6.3. The
disposable tmpfs run does not establish ext4, overlay, USB, eMMC or power-loss
semantics. Requirements DATA2–3/6, CFG4 and RES1–2, plus the mapped cases H01,
H03, H06, F02, F05–6, P01–6, P08, C08 and mutation aspects of R04–6 remain
pending production acceptance in [`refactor-evidence.md`](refactor-evidence.md).

## Handoff

- **Selected step/status:** 3.1, passed local gate.
- **Scope delivered:** SQLite repository/VFS, focused state and Linux integration
  tests, verified enrollment-descriptor accessor, SQLite dependency, and this
  handoff plus progress/architecture updates.
- **Contracts/decisions:** schema/application ID v1; fixed control-directory VFS;
  one connection, bounded cache and 256-row APIs; DELETE/FULL durability
  settings; identity mismatch is rejected; no legacy state migration. See the
  format section and `docs/refactor-stage-3.md` §3.1.
- **Validation:** all checks in the table passed on the stated host/LinuxKit
  environments. No target-device or physical power-loss result is claimed.
- **Remaining/blocker:** no remaining Step 3.1 local checkpoint. The SQLite VFS
  barriers still require supported-filesystem/device acceptance; production
  resource profiling remains with 6.3. The JSON PoC adapter remains disconnected
  until the replacement engine is integrated in its explicitly selected step.
- **Recovery/compatibility:** the new durable format is `control/index.sqlite`
  schema v1; identity and unsupported-schema failures preserve the existing
  database. There is no PoC JSON migration or old-writer compatibility. The
  repository does not own or close the volume guard.
- **Next invocation:** **3.2**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
