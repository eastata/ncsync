# Step 1.2 resume — metadata churn and incremental maintenance

Date: 2026-12-02. **Representative churn/routine-reclamation experiment passed.**
The separate [generation trial](refactor-step-1.2-generation.md) later completed
the local step 1.2 checkpoint; see the [current handoff](refactor-step-1.2.md#handoff).
These are disposable experiments and proposed budgets, not production support.

## Decision and limits

SQLite sustained the tested population and churn at 256 MiB/one CPU without swap,
with concurrent real TLS/HTTP/XML work and an additional, touched 48 MiB allowance.
Choose **incremental auto-vacuum and page reuse** for routine reclamation, with
bounded transactions and scheduling opportunities between calls. Ordinary
`VACUUM`/`VACUUM INTO` are excluded from the minimum-profile routine path. Incremental
vacuum frees whole pages; it does not repack partly occupied B-trees or migrate a
schema. Full generation replacement still needs a separately bounded experiment.
At the time of this routine trial, SQLite selection remained conditional on full
generation evidence. The companion generation trial now closes that local
checkpoint; actual device acceptance remains open.

The tested routine minimum-profile candidate is **80 MiB Go soft limit, 4 MiB suggested
SQLite cache, one connection, no mmap, DELETE journal, FULL synchronous, 4-KiB
pages, incremental auto-vacuum**. This replaces 160/16 MiB only for this experiment;
neither is an accepted production budget yet. All allocations, including the
allowance, share the soft-limit/total-memory envelope. The driver may allocate
outside the Go heap. No fadvise, cache dropping, `memory.reclaim`, privileged
sysctl, swap, or helper process outside the cgroup was used.

The separate [generation/rebuild/migration trial](refactor-step-1.2-generation.md)
subsequently passed at the same 80/4 MiB profile using per-batch synced writes and
advisory cache-reclaim hints. This churn result remains the routine-reclamation
evidence; neither experiment establishes target-device acceptance.

## Representative workload and bounds

The [isolated module](experiments/store/main.go) retains its historical backup and
vacuum modes; new `-maintenance churn` runs:

- 100,000 or **200,000 small-file records**, plus **20,000 directories and 1,024
  4-GiB-size records** (no large-file payloads). A four-way directory tree includes
  a 24-directory chain anchored in that tree (about 32 levels), and one directory
  with at least 10,000 small files. Directory parent/name relationships are records,
  not created paths; they do not test confinement or filesystem name handling.
  Names are 38–237 ASCII bytes, with 38-byte names in the extra chain so those
  represented paths remain within 4-KiB path limits.
- Every entry has size, etag, digest, generation, due time, flags, mtime and remote
  ID. Three entry indexes, an observation index and a work index are maintained.
  Initially there is one observation per entry, work for every tenth entry and a
  candidate for every fortieth. Intents carry a 1-KiB payload; checkpoints exercise
  the int64 offset **4,294,967,296**. Values are deterministic fixtures, not a full
  production schema or a representative sample of every possible provider value.
- Five complete churn cycles: replace observations; update 10% of entry validators,
  digests/due times; rename about 5% of files; delete/recreate about 5%; insert and
  complete durable intent/checkpoint records; refresh/retire due-work and candidates.
  Intent/completion transactions are separate; **no filesystem publication is modeled**.
  Then delete the entire observation population in batches and reclaim free pages.
- Each insert/update/delete transaction addresses **at most 128 entry IDs**. It can
  touch several table/index rows per ID; 128 is not a total changed-row count.
  Iteration uses 256-row keyset queries; incremental vacuum requests **32 pages
  (128 KiB)** per call. That is a requested reclamation bound, not a bound on all
  I/O, lock duration, journal bytes or B-tree changes. Each call completes before
  the next; production scheduler fairness/cancellation remains for its owning steps.
- Each cycle checks exact live/large-record counts, expected validator/digest/name
  updates, queue/candidate counts, zero remaining observations/intents/checkpoints,
  and `integrity_check=ok`. Streaming SHA-256 over **every column of all six tables**
  in primary-key order matches across a clean close/reopen. This is stronger than
  aggregate copy checks, but is not a crash/power-loss test or proof of source truth.

## Why a 48 MiB service allowance

Unlike the historical reserve-only experiments, two real HTTPS download workers
and one streaming XML listing worker run throughout population, iteration, churn,
maintenance and reopen validation. Each download has a 256-KiB copy buffer. Listing
bodies are about 74 KiB and read through a 128-KiB limiter. The transport has at
most three HTTP connections, plus one separately held idle TLS connection standing
in for push. It does not implement WebSocket framing/reconnects. HTTP/1.1 avoids
hiding extra concurrent streams in the fixture. Bodies are streamed to discard;
destination writes, hashing, checkpoints and publisher buffers are not implemented.
The local fixture server is **also inside the measured process/cgroup**, including
its TLS and response-generation allocations. The container has no external network.

In addition, the experiment retains/touches **48 MiB** throughout, as an engineering
allowance for the bounded components still absent from the replacement service:

| Component allowance | MiB | Basis for proposed cap, not measured production usage |
| --- | ---: | --- |
| Queued work and domain records | 4 | 256 queued records × 8 KiB plus 128 repository records × 8 KiB, rounded up |
| Parser/path/validator scratch | 2 | Streaming bounded tokens/fields; no directory-sized slices |
| Hash, checkpoint and publication scratch | 2 | Reused worker buffers and bounded metadata; never payload-sized |
| Controller, status and logging | 4 | Fixed-cardinality state and bounded snapshots/queues |
| Additional TLS/certificate/transport scratch | 4 | 1 MiB per admitted connection beyond the live fixture's actual allocations |
| Socket/kernel uncertainty | 4 | 1 MiB per connection; actual charged kernel usage is also measured |
| Additional runtime/stacks | 12 | Bounded workers, no per-entry goroutines |
| Transient allocation/error/retry margin | 16 | Shared slack, not an independent cache allocation |
| **Total** | **48** | Additional to the live fixture, DB, existing runtime and charged file cache |

These are enforceable **design targets for later implementation**, not established
upper bounds on Go, TLS, kernel behavior or the future service. An implementation
that exceeds them must reduce admission or revalidate the profile. The allowance
is justified by named bounded consumers and concurrent library use; it is not
claimed to measure the not-yet-built service. The additional **16 MiB minimum
observed headroom** is an experimental acceptance floor, not an OS guarantee.
Churn mode exits unsuccessfully on less headroom, or any cgroup `max`, `oom` or
`oom_kill` event. The supervisor still supplies the hard memory boundary.

Exploratory results explain the selected profile rather than assuming the old
soft limit was safe: 100k/64-MiB allowance/160-MiB soft limit peaked at 244,195,328 B;
200k/64/96 peaked at 261,509,120 B (only 6.6 MiB left); 200k/48/96 over ten cycles
peaked at 258,150,400 B (9.8 MiB left). None meets the final 16-MiB headroom floor.
Reducing only the retained allowance did not make 96 MiB adequate. These runs
preceded the final reopen/headroom checks; the first two used a longer directory
chain. They are diagnostic, not additional final-profile passes.

## Environment and reproduction

Docker Desktop 4.38.0 / Engine 27.5.1, LinuxKit 6.12.5, Linux arm64, cgroup v2;
Go 1.27.4, modernc SQLite v1.64.0/libc v1.80.1. Same local inert image ID as the
historical runs:
`sha256:ed1cbef3bfdd2c426e6e4b0825d519b4a4e91ec307794a904f9e35388c2b3ad8`.
Data is on an anonymous Docker volume reporting filesystem type **0xef53**
(ext-family, Docker Desktop VM volume), rather than the overlay writable layer.
This does not establish a supported production filesystem or device's barriers.
The fixture runs as root only to write the disposable volume, not to change host
settings. `--rm` removes that container and its anonymous volume.

From `docs/experiments/store`, build into a Docker-shared temporary directory:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /tmp/ncsync-store-churn .
docker image inspect ncsync:latest --format '{{.Id}} {{.Os}}/{{.Architecture}}'
docker run --rm --network none --user 0:0 --cpus=1 --memory=256m --memory-swap=256m --mount type=volume,dst=/work --env TMPDIR=/work --mount type=bind,src=/tmp/ncsync-store-churn,dst=/experiment,readonly --entrypoint /experiment ncsync:latest -small 100000 -service-mib 48 -cache-mib 4 -go-mib 80 -maintenance churn -cycles 5
docker run --rm --network none --user 0:0 --cpus=1 --memory=256m --memory-swap=256m --mount type=volume,dst=/work --env TMPDIR=/work --mount type=bind,src=/tmp/ncsync-store-churn,dst=/experiment,readonly --entrypoint /experiment ncsync:latest -small 200000 -service-mib 48 -cache-mib 4 -go-mib 80 -maintenance churn -cycles 5
```

Actual binary: `/var/folders/4p/npwbwjxx5_xc7r6wn9nzx0sr0000gn/T/opencode/ncsync-store-churn-arm64`.
The tag is local/mutable; record the image ID when reproducing. Never mount an
existing mirror, state directory or production account into this experiment.

## Final-profile results

Two individual executions of the final source, not statistical estimates:

| Measurement | 100,000 small files | 200,000 small files |
| --- | ---: | ---: |
| Total entries / large-size records | 121,024 / 1,024 | 221,024 / 1,024 |
| Cycles / integrity and semantic checks | 5 / all passed | 5 / all passed |
| Kernel cgroup `memory.peak` | 183,431,168 B | **245,018,624 B (233.7 MiB)** |
| Distance from 256-MiB limit | 85,004,288 B | **23,416,832 B (22.3 MiB)** |
| Cgroup `max` / `oom` / `oom_kill` | 0 / 0 / 0 | 0 / 0 / 0 |
| VmHWM through last churn cycle | 97,184 KiB | 97,028 KiB |
| SQLite cache after population / churn | 4,313,521 / 4,322,752 B | 4,313,521 / 4,322,752 B |
| DB bytes after cycles 1 / 3 / 5 | 59,662,336 / 60,071,936 / 60,071,936 | 109,379,584 / 110,161,920 / 110,161,920 |
| Free pages reclaimed, cycle 1 / later cycles | 2,547 / 2,355 | 4,714 / 4,328 |
| Vacuum calls, cycle 1 / later cycles | 80 / 74 | 148 / 136 |
| Populate / cumulative time through cycle 5 | 4.171 / 29.481 s | 8.119 / 56.715 s |
| Individual churn-cycle duration range | 4.663–5.393 s | 9.142–10.406 s |
| Sampled peak visible logical / allocated bytes | 70,378,512 / 70,385,664 B | 129,037,432 / 129,044,480 B |
| Sampled peak rollback journal / regular files | 365,768 B / 2 | 587,384 B / 2 |
| Sampled peak dirty / writeback | 241,664 / 290,816 B | 294,912 / 278,528 B |
| Sampled peak goroutines / process descriptors | 37 / 19 | 38 / 19 |
| Fixture download bytes / completed XML listings | 2,399,141,888 / 1,121 | 4,755,292,160 / 2,233 |
| Clean-reopen all-table fingerprint equality | passed | passed |

Fingerprints: 100k
`4db231453492ca5233bba3e837495287edd055c4aa2faeefb3a2755519dc2156`;
200k `fbc7f17878fc3a2af29f7ebd54b5b93a7c2757fd5cae232f76116660e276cda5`.
Cache usage is sampled current use, not its high-water mark. RSS is reported at
cycle boundaries; kernel cgroup high-water covers the entire run including reopen.
Five-ms polling can miss short-lived file/dirty/descriptor/goroutine peaks.
The DB size plateaus here; this is not a multi-day fragmentation soak. CPU quota
is enforced, but CPU time/threads and real-device throughput were not measured.

## Temporary-space admission proposal

The full run's sampled **123.1 MiB** allocated peak includes the source DB and
visible rollback journal while observations are present. After turnover the DB
is **105.1 MiB**. Do not subtract separately sampled maxima to infer an exact
temporary-space peak. There is **no full copy** in this strategy. Directory
sampling does not account for unlinked temporary files, filesystem journal,
quotas or concurrent host writes. Free-space/inode snapshots are diagnostics,
not isolated peak consumption: the underlying Docker VM filesystem is shared.

For the next experiment/implementation, reserve a conservative **additional
1 GiB and 16 free inodes exclusively for routine index growth/recovery**, beyond
the existing index, mirror, payload/checkpoint reservations and host needs:

- The experiment enforces `max_page_count=65536`, **256 MiB** at 4-KiB pages.
  Allow up to that much additional DB growth before the next admission decision.
- Allow **576 MiB** for a rollback journal, conservatively covering a full capped
  DB's preimages plus per-page/sector-header overhead under a <=4-KiB sector
  assumption. This is deliberately much larger than the sampled sub-MiB journal;
  a 128-ID transaction does not prove a sub-MiB worst case. Revalidate sector/page
  assumptions and journal behavior on the actual filesystem/driver.
- The remaining **192 MiB** covers filesystem/metadata and estimation slack.
  Sixteen free inodes covers the bounded routine index/control artifacts with
  slack, not staged files or an arbitrarily large orphan collection.

The cap and reserve are **experimental/proposed**, not a published capacity limit
for the final schema. Production must set/verify the cap on every writer connection,
reserve aggregate capacity before writing, stop/retry at the cap or ENOSPC/quota
failure, preserve completed content, and grow/revalidate the envelope when schema
or workload needs more. Reservations cannot exclude unrelated host writers.
No measurement proves the 192-MiB filesystem slack on all target devices.

Full generation rebuild/migration needs **old generation + bounded new generation
+ its journal + descriptor/pointer temporaries and recovery slack**, independently
of staging/retirement. Budgeting a routine 1-GiB reserve does not authorize that
transition or prove its peak; admission must reserve its separately measured
requirements and retain the old generation until publication/recovery is durable.
The historical ordinary-VACUUM `2 × DB` free-space discussion does not describe
this incremental path and remains unvalidated for full vacuum.

## Step 1.2 checkpoint status

The routine workload has representative bounded-memory/cache and sampled space
evidence with a reasoned allowance and proposed SSD reserve. The separately recorded
full-generation replacement, source rebuild, migration/recovery and temporary-space
trial completed the selected step's local checkpoint; see the linked evidence and
final handoff in `refactor-step-1.2.md`. Production replay/fault injection,
target-filesystem/device barriers and actual replacement-service allocation remain
acceptance work for their owning later steps, not passes implied by either fixture.
No production dependencies or runtime behavior changed; no later step ran.
