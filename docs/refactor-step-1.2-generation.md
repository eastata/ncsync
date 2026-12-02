# Step 1.2 resume — generation, rebuild and migration

Date: 2026-12-02. The **representative local generation/rebuild/migration gate
passed**; production filesystem and device acceptance remains with its owning
steps. This is an isolated store experiment, not a production repository or
power-loss guarantee. See the [step 1.2 handoff](refactor-step-1.2.md#handoff).

## Decision and tested method

Select pure-Go SQLite through `modernc.org/sqlite` v1.64.0 as the repository
implementation choice. The full-population trials now cover routine churn and
incremental page reclamation (the [churn evidence](refactor-step-1.2-churn.md)),
schema migration, source-derived rebuild and generation pointer recovery. The
tests use SQL transactions/keyset scans in 128-ID batches, a 4 MiB suggested cache
per connection, `mmap_size=0`, DELETE journal, `synchronous=FULL`, and bounded
Linux `FADV_DONTNEED` hints after synced batches. This favors SQLite's transactions,
indexes, checks and incremental reclamation over maintaining a bbolt secondary
index set and whole-file copy/shrink path. Neither store makes external filesystem
renames transactional.

At the minimum profile, retain the **80 MiB Go soft limit / 4 MiB SQLite cache**
trial as the initial measured candidate, not a production promise. During migration
two database connections can each use that cache target. The container hard limit
is still required; Go's soft limit is not an RSS/cgroup bound. The earlier 160/16
MiB profile and ordinary `VACUUM` remain excluded from the minimum-profile routine
path. The successful maintenance profile depends on an advisory cache-reclaim hint
being useful on the tested kernel/filesystem; it is not a hard cache-eviction
guarantee.

## Workload and method

The final 200k run used 221,024 records: 20,000 directory records, 200,000 small
files, and 1,024 4-GiB-size records (metadata only). It populated observations,
work, candidates, intents and checkpoints; large values exercise signed 64-bit
storage, not large payload I/O. Records use the experiment's bounded synthetic
names and four-way directory layout. This is not a real DAV source, physical tree,
or full 4-TiB content workload.

The experiment built a schema-v2 generation by copying all schema-v1 state tables
in 128-ID transactions, adding `source_id` from the stable synthetic remote ID,
then syncing, checking integrity and comparing every common column in primary-key
order. It next built a separate schema-v2 index from a deterministic source
fixture, without reading or trusting the prior index, and compared full table
fingerprints. Generation files were never published before validation. The active
generation pointer was written to a synced temporary file, renamed, then the
parent directory synced. The prior valid generation was retained through the
pointer switch and recovery check.

Subprocesses exited abruptly at these boundaries:

- After a complete candidate was prepared but before pointer publication: restart
  selected and verified the old generation.
- After pointer rename but before parent-directory sync: restart selected the new
  generation, verified its schema and SQLite integrity, then synced the parent
  directory before continuing.

This tests process termination and restart visibility on the running Linux
filesystem. It does **not** model power loss, loss/reordering of unsynced directory
writes, or a filesystem that violates successful sync/rename semantics. Those
remain separate acceptance checks. No old application writer, existing state or
mirror was involved.

## Environment and reproduction

Go 1.27.4; Docker Desktop 4.38.0 / Engine 27.5.1; LinuxKit 6.12.5; linux/arm64;
cgroup v2; anonymous Docker volume reporting filesystem type `0xef53`; local image
ID `sha256:ed1cbef3bfdd2c426e6e4b0825d519b4a4e91ec307794a904f9e35388c2b3ad8`.
The experiment had one CPU-equivalent, a 256 MiB hard memory limit, no swap, an
80 MiB Go soft limit, 4 MiB suggested SQLite cache, one connection per DB, and a
touched 48 MiB service allowance. A live same-cgroup TLS/HTTP/XML fixture ran
through population, migration and rebuild, including two download workers, one
streaming listing worker and an idle TLS socket standing in for push.

From `docs/experiments/store` with Docker sharing `/tmp`:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /tmp/ncsync-store-generation .
docker image inspect ncsync:latest --format '{{.Id}} {{.Os}}/{{.Architecture}}'
docker run --rm --network none --user 0:0 --cpus=1 --memory=256m --memory-swap=256m --mount type=volume,dst=/work --env TMPDIR=/work --mount type=bind,src=/tmp/ncsync-store-generation,dst=/experiment,readonly --entrypoint /experiment ncsync:latest -small 200000 -service-mib 48 -cache-mib 4 -go-mib 80 -maintenance generation
```

The Docker volume and container are disposable. No production account, mirror,
state path or credential is mounted.

## Final-profile result

This is one measured run, not a statistical estimate:

| Measurement | Result |
| --- | ---: |
| Entries / schema tables | 221,024 entries; 20,000 directories; 1,024 4-GiB metadata records; 221,024 observations; 22,102 work items; 5,525 candidates |
| v1 source DB / v2 migration DB / v2 rebuilt DB | 89,706,496 / 92,565,504 / 92,565,504 bytes |
| Migration and rebuild equivalence | Common-column migration fingerprint matched; full schema-v2 rebuild fingerprint `402ed6d420081a35ae1d3a2b151a2aa0bbfbc7bb7a8fb623bf78e47627a0ba55` matched the migrated generation |
| SQLite integrity and recovery | `quick_check=ok`; process exits before/after publication recovered the expected old/new generation |
| Whole-run cgroup `memory.peak` | 222,482,432 bytes (212.2 MiB) |
| Headroom to 256 MiB hard limit | 45,953,024 bytes (43.8 MiB); required experiment floor 16 MiB |
| Cgroup `max` / `oom` / `oom_kill` events | 0 / 0 / 0 |
| Sampled peak logical / allocated files | 185,135,637 / 185,151,488 bytes (176.6 MiB logical) across 4 regular files |
| Sampled rollback journal peak | 390,392 bytes |
| Sampled dirty / writeback cache | 27,316,224 / 299,008 bytes |
| Process VmHWM / final goroutines / descriptors | 114,096 KiB / 41 / 20 |
| Live fixture | 2,076,180,480 downloaded bytes; 959 complete XML listings |
| Generation maintenance elapsed | 30.909 s |

The fixture and server allocations are charged to the same cgroup. The 48 MiB
allowance is an explicit engineering reserve, not measured production-service
overhead. The cache-reclaim calls are advisory; only this Docker/LinuxKit volume's
observed behavior is established.

Two exploratory runs of the earlier implementation, before per-batch sync and
cache-reclaim hints, reached the cgroup limit and recorded `memory.events max`
events (80/4 MiB: peak 268,447,744 bytes; 64/2 MiB: peak 268,476,416 bytes). They
did not OOM, but failed the no-pressure/headroom gate. They are negative evidence,
not comparable final-profile runs. The final bounded profile passed with no `max`
events; do not assume cache hints are honored on other target filesystems.

## Proposed storage reserve and limits

The measured second-generation file was 88.3 MiB, with a 176.6 MiB peak across
the retained old/new generations and a sub-MiB sampled journal. Those are observed
fixture values, not maximum-schema bounds. Keep the old database allocated until
the candidate is synced, validated and selected; do not reclaim it to make room for
its replacement.

For an experimental 256 MiB database page cap, propose **at least 1 GiB additional
free bytes and 16 free inodes** for a full generation transition, above the
existing index and separate payload/checkpoint/retirement reservations: up to
256 MiB for the new generation, 576 MiB conservatively for journal/preimage
space, and 192 MiB for filesystem/recovery slack and pointer artifacts. Verify
page/sector and journal behavior on each supported filesystem, reserve aggregate
space before starting, and block/defer if unavailable. This reserve is a starting
proposal, not proven sufficient for every device, quota, concurrent host writer or
future schema. The 1 GiB value is separate from routine incremental-reclamation
capacity accounting.

## Decision boundaries and remaining acceptance

- SQLite v1.64.0 is selected for the implementation plan, with indexed
  transactions, bounded batches/cache, incremental auto-vacuum for routine page
  reuse, and a bounded generation migration/rebuild path. Do not use ordinary
  `VACUUM` as minimum-profile routine maintenance. The application module still
  has no SQLite dependency; the experiment pins it independently.
- Keep the volume boundary conservative: require supervisor-provided expected
  identity tied to the actual mounted filesystem, held root/lock handles and
  verified mount continuity. Linux `openat2` no-follow/no-cross-device operations
  remain the intended boundary; unsupported semantics block mutation. Docker
  LinuxKit evidence does not establish Pi, RouterOS or Home Assistant supervisor
  attestation, actual device barriers, bind/remount behavior, or power-loss safety.
- The exact versioned JSON/secret-file precedence, explicit `serve`, `sync-once`,
  `check`, `status`, `enroll`/`rebind` commands and exit contracts, identity and
  policy versions, mutation owners/barriers, conservative stale-state behavior,
  and bounded resource/fallback policies remain proposals in
  [step 1.2](refactor-step-1.2.md). No production runtime behavior is claimed.
- CAP/RES acceptance on a real 4-TiB mirror, target-filesystem and power-loss
  semantics, actual replacement-service allocation, supervisor identity proof,
  cross-platform runtime and full outage/restart coverage remain pending for their
  mapped owners. This experiment completes the selected step's local representative
  maintenance checkpoint; it does not pass those production acceptance items or
  the cumulative stage-1 gate.

## Validation

On Go 1.27.4 / golangci-lint 2.15.0, darwin/arm64: standalone experiment
`gofmt`, `go test ./...` (no test files), `go vet ./...` and
`golangci-lint run ./...` passed. A fresh final-source Linux/arm64 build and the
200k Docker run above passed; only arm64 was executed. Main-module lint/vet/race,
cross-builds, and final documentation whitespace validation are recorded in the
parent step handoff. No actual device, real Nextcloud, power loss, remount or
unsupported filesystem test was run.
