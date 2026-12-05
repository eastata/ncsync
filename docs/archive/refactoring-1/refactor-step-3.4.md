# Step 3.4 — Migration, compaction and safe rebuild

Selected step: **3.4**; status: **passed local gate**. The Stage 3 cumulative
local gate also passed. Production acceptance remains open.

## Scope delivered

- Advanced the repository schema to v2, enabling SQLite incremental auto-vacuum
  for fresh indexes. Schema v1 migrates by `VACUUM INTO` a confined side-by-side
  candidate, enabling incremental auto-vacuum and compacting before changing its
  schema version.
- Added a bounded active-generation pointer and durable maintenance record under
  `control/`. The candidate is synced, reopened, identity/schema checked and
  `quick_check`-validated before the pointer is renamed and its parent directory
  synced. The old generation remains available until the new generation reopens
  and validates. An observed pointer is directory-synced on restart before use.
- Enforced an advisory transition reserve of 1 GiB and 16 inodes and a 256-MiB
  candidate-generation envelope. Incremental compaction is resumable in bounded
  1–4096 page batches and does not create a second whole-index file.
- Added source rebuild through a bounded ordered-page callback. It requires an
  independently verified volume descriptor, rejects incomplete/unordered or
  oversized pages and ownership/digest assertions, and writes fresh v2 records
  with no ownership, digest, completion, absence, checkpoint or publication
  intent evidence. It preserves the prior index and unknown artifacts; rebuild
  slots alternate and retain a prior generation.
- Split explicit first creation (`CreateRepository`) from normal opening
  (`OpenRepository`). Missing, empty, truncated, future or incompatible state is
  not silently initialized as an empty mirror. Recovery requires the explicit
  rebuild path and complete source observations.
- Anchored the `/state/` ignore rule to the repository root so the
  `internal/state` implementation is visible to version control.
- Updated the as-is architecture. Reviewed the root README and `.env.example`;
  the state APIs remain disconnected from the CLI, so user-facing behavior did
  not change.

## Formats and recovery

- `repositorySchemaVersion` is now 2; schema 1 remains readable until migration.
  Version 2 represents the incremental-auto-vacuum layout. Newer versions,
  foreign application IDs, identity mismatches and unsupported schemas are
  rejected without rewriting. No PoC JSON state or old-writer compatibility is
  introduced.
- The active pointer accepts only the fixed names `index-v2.sqlite`,
  `index-rebuild.sqlite` and `index-rebuild-next.sqlite`; absent pointer means
  the initial `index.sqlite`. A fixed, strict JSON maintenance record identifies
  operation, source/target generation and enrolled mirror ID.
- Migration requires repository work to be quiesced; rebuild additionally
  requires all other repository handles closed. Incremental compaction is a
  bounded SQLite operation and can resume between batches.
- If a migration/rebuild did not switch the pointer, recovery validates that the
  source is still usable before removing the journal-owned partial target. If
  the source is missing/corrupt/incompatible, both generations and the marker
  are preserved and normal open blocks. If the pointer switched, recovery syncs
  the directory, validates the selected generation, then completes cleanup.
- A rebuild never infers ownership from filenames or old completion markers.
  It retains source evidence and leaves staged, retired and mirror artifacts
  untouched. The later reconciliation owner must validate local content before
  accepting ownership; the replacement engine is not connected yet.
- Capacity snapshots are advisory; write-time `ENOSPC`, quota, read-only and
  sync failures remain authoritative. The tested reserve/envelope are local
  limits based on the 1.2 experiment, not a device guarantee or a substitute for
  3.2 aggregate admission.

## Validation and evidence

Host: Go 1.27.4, macOS arm64; golangci-lint 2.15.0. Disposable runtime:
Docker Desktop 4.38.0 / Engine 27.5.1, LinuxKit linux/arm64, Go 1.27.4.

| Check | Result |
| --- | --- |
| Focused state tests | Passed: v1→v2 data preservation and compaction; interrupted migration rollback; missing-source preservation; reserve bytes/inodes, `ENOSPC`, `EROFS` and pointer-rename failures; unsupported downgrade/newer schema; corrupt-source rebuild; ownership stripping; alternating slots; bounded restartable compaction; missing active generation is not recreated. |
| `NCSYNC_TEST_FULL_MAINTENANCE=1` full-profile test | Passed in a LinuxKit container with 1 CPU, 256-MiB cgroup memory/swap cap, `GOMEMLIMIT=80MiB` and 4-MiB SQLite cache. 200,000 entries and 22,102 intents: open 2.8 ms; bounded entry iteration 131 ms; v1 migration 285 ms; intent-page scan 275 ms; 2,028-page incremental compaction 4.0 ms; source rebuild 2.75 s. Rebuilt index 29,556,736 bytes. Cgroup peak 182,935,552 bytes; `memory.events` reported `max=0`, `oom=0`, `oom_kill=0`. Single run, not a performance distribution. |
| `TestPublisherReplayAtFullIntentPopulationIntegration` | Passed on a disposable 2-GiB tmpfs mount, LinuxKit arm64, 1 CPU and 256-MiB cgroup cap. Publisher replayed and cleared 22,102 completed intents in 6.73 s; cgroup peak 34,058,240 bytes; `max=0`, `oom=0`, `oom_kill=0`. |
| Verified-volume repository integration | Passed on disposable Linux tmpfs: explicit first create, v1 migration, source rebuild, reopen, private-mode rejection, symlink rejection and unchanged outside sentinel. |
| `TestMountedVolumeEnrollmentIntegration` | Passed on disposable Linux tmpfs, including mount identity, lock and confinement regressions. |
| Linux cross-builds | `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c ./internal/state` and ARMv7 equivalent passed. Publisher replay integration test cross-compiled for arm64. |
| `make check` | Passed after implementation and documentation: pinned golangci-lint (0 issues), `go vet ./...`, `go test -race ./...`. |
| `git diff --check` | Passed. |

The full-profile run measured the repository intent-page scan separately from
publisher replay; the disposable publisher replay exercised the full 22,102
intent population. These deterministic checks do not establish physical power
loss, actual target-filesystem durability, quota behavior on a production device,
real-volume scale or supervisor integration. Those remain open under Stage 6 and
the mapped production evidence.

## Handoff

- **Selected step/status:** 3.4, passed local gate; Stage 3 cumulative local gate
  passed.
- **Scope delivered:** schema-v2 migration, incremental compaction, bounded
  descriptor-bound rebuild, failure/recovery tests, current-architecture update,
  and this handoff/progress record.
- **Contracts/decisions:** v1→v2 side-by-side copy and synced pointer; SQLite
  `quick_check` plus descriptor/schema validation before selection; fixed strict
  maintenance journal; 1-GiB/16-inode advisory reserve; 256-MiB candidate cap;
  source rebuild pages capped at 256 and strictly ordered; rebuilt ownership and
  old completion facts are untrusted. See the format and recovery section above.
- **Validation:** focused state checks, full 200k/22,102 constrained Linux
  profile, disposable-volume migration/rebuild, full-population publisher replay,
  mounted-volume integration, Linux arm64/ARMv7 cross-builds, `make check` and
  `git diff --check` passed as listed.
- **Remaining/blocker:** no remaining local Stage 3 checkpoint. The CLI,
  reconciler and publisher remain disconnected from production traffic. Target
  filesystem/device/power-loss, actual 4-TiB scale and production acceptance
  evidence remain open.
- **Recovery/compatibility:** normal open no longer recreates a missing/empty
  index. Use explicit first creation only after successful enrollment; otherwise
  preserve the old generation and invoke source rebuild under the verified
  descriptor. Rebuild makes no mirror mutation and does not reclaim unknown
  artifacts. Never run the old PoC writer against the new format.
- **Next invocation:** **4.1**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
