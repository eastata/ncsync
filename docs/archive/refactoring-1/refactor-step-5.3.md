# Step 5.3 — Fairness, resource scaling and outage soak

Selected step: **5.3**; status: **passed; Stage 5 cumulative local gate passed**.
The rebuild-inclusive recovery soak now passes in all three disposable Linux/arm64
profiles. Steps 5.1 and 5.2 local gates and their disposable real-Nextcloud checks
remain passed.

## Scope delivered

- Added activity-based watchdog tracking for controller, scanner, transfer,
  publisher, auditor and maintenance workers. Status reports fixed worker enums
  and last useful-progress timestamps. Explicit HTTP/body, limiter, admission,
  local staging/publisher and maintenance waits report `waiting_external`; those
  waits do not refresh useful progress or become false stalls. The controller's
  wait for its pass callback is also external while scanner/transfer activities
  report their own progress.
- `serve` now cancels active local/remote audit batches when reconciliation starts
  and resumes audits in idle/retry-backoff phases. Each successfully examined
  audit item commits its cursor and miss count, so cancellation preserves completed
  items and restarts at the first unfinished item.
- Replaced the aggregate `x/time/rate` queue with a small shared token bucket that
  gives queued normal network work priority over audit traffic. Aggregate and
  audit caps remain enforced; an individual audit read is capped at 64 KiB only
  when aggregate throttling is active. Unlimited profiles retain their larger
  transport chunks.
- Runtime maintenance now runs at most 32 pages of incremental SQLite compaction
  with each maintenance batch and reports its worker phase. The state repository
  accepts demand-derived cache targets above 16 MiB; 32 MiB (the 2-GiB profile's
  `B/64` target) is applied by SQLite. The planner rejects cache targets that
  exceed SQLite's supported integer range instead of silently overflowing.
- Added cancellation/cursor, resource-priority, watchdog, scaled-cache and
  concurrent discovery/compaction regression coverage. Extended the disposable
  Stage 5.2 integration test to exercise the runtime compaction batch and worker
  signal. Updated current architecture, production architecture and root README.
- Added `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` and the
  `stage-5.3` disposable integration command. It creates work directly on
  Nextcloud while the client DAV proxy is unavailable, exercises discovery,
  retries, transfers, audits, reclamation and compaction, preserves a durable
  publication conflict across restart, and verifies recovery without queue or
  artifact growth. The harness runs at minimum/default/above-1-GiB cgroup profiles
  and advances independent audit cycles through 72 simulated hours.
- The bounded sampler records queues, goroutines, threads, descriptors, sockets,
  RSS/cgroup peak, heap, SQLite index and artifact sizes, CPU, I/O, worker phases
  and retained/total runtime log bytes. It checks bounded resource envelopes,
  drained work, completed miss-free audit coverage, reclaimed abandoned artifacts
  and shutdown goroutine/descriptor counts.
- A quiesced source-rebuild recovery probe was also run. `state.RebuildRepository`
  completed from the full remote observation set, but unchanged metadata did not
  schedule content transfers for rebuilt rows whose ownership/digests had been
  intentionally discarded. Recovery could not republish the remote backlog; this
  is a prerequisite repository/reconciliation contract failure, not work to
  redesign inside Step 5.3.
- The 2026-12-03 Step 4.2 recovery follow-up now requeues unchanged unowned files
  and recursively schedules unowned directories after source rebuild/reopen.
  The reopened Step 3.3 publisher follow-up now permits existing rebuilt
  directories as non-owned traversal containers and same-digest file recovery,
  while preserving conflicting local bytes. Focused tests pass; no
  rebuild-inclusive soak has been resumed.

## Contracts and decisions

- Normal aggregate-rate waiters are prioritized over audit waiters. Audit requests
  use a separate optional sub-limit and still consume aggregate tokens. With an
  aggregate cap, each audit body read is limited to 64 KiB to bound work already
  admitted when normal traffic arrives. No extra network budget bypasses explicit
  limits.
- An audit cursor follows each completed item, including non-file/unowned rows;
  failed or canceled items do not advance it. Repair markers are queued before
  the corresponding cursor update. Incomplete cycles never update their last
  complete time.
- Audits yield at controller pass boundaries, not by interrupting ordinary
  transfers. Maintenance and incremental compaction remain bounded, independent
  batches. Source-based rebuild remains an explicit quiesced repository operation;
  this step did not make rebuild destructive or concurrent with live writers.
- The resource planner retains the derived `B/64` SQLite cache target at 256 MiB,
  1 GiB and above 1 GiB. The target is demand-filled by SQLite, not preallocated;
  the 32-MiB target now has a targeted cache-sensitive lookup measurement below.

## Validation and evidence

Environment: Go 1.27.4 on darwin/arm64; golangci-lint v2.15.0; Docker Engine
27.5.1, linux/aarch64 for container evidence.

| Check | Result |
| --- | --- |
| Focused tests: diagnostics, resource, DAV, audit, reconcile, transfer, state and CLI | Passed, uncached. Includes 256-MiB/1-GiB/2-GiB plan derivation, 32-MiB SQLite cache application, normal-before-audit token contention, per-item cursor recovery, worker phases, stable reconciliation under item failure, and compaction concurrent with discovery writes. |
| 200,000-entry cache-sensitive profile | Passed in a precompiled Linux/arm64 test binary under Docker Engine 27.5.1, 1 CPU, `--memory=2g --memory-swap=2g`, `GOMAXPROCS=1`, `GOMEMLIMIT=1536MiB`. Three fixed-permutation passes performed 600,000 primary-key lookups. A 16-MiB SQLite target used 17,251,827 bytes and incurred 597,328 cache misses in 6.876 s; a demand-filled 32-MiB target used 34,503,155 bytes and incurred 270,515 misses in 6.521 s (54.7% fewer misses, 5.2% lower elapsed time). Runtime cgroup peak was 174,125,056 bytes with `high=0,max=0,oom=0,oom_kill=0`; three goroutines were observed. This isolates repository lookup locality, not network/mixed-work service throughput. |
| `make check` | Passed: pinned lint reported 0 issues; `go vet ./...`; `go test -race ./...`. |
| `./scripts/integration.sh stage-5.1` | Passed against disposable real Nextcloud. Revalidated local scrub, remote byte drift and repair with per-item cursor commits. Generated stack, credentials, CA and volume were removed. |
| `./scripts/integration.sh stage-5.2` | Passed against disposable real Nextcloud. Also exercised the runtime reclamation plus incremental-compaction batch and confirmed the maintenance worker returned to `stopped`. Generated resources were removed. |
| `./scripts/integration.sh stage-5.3` (original mixed-work run) | Passed in disposable Docker Engine 27.5.1 Linux/arm64 cgroups at 256 MiB, 1 GiB and 2 GiB; this earlier run did not include source rebuild. |
| Quiesced source-rebuild recovery probe (2026-12-03; original failure) | The source-derived rebuild completed, but the following 3-minute recovery loop did not publish the 24 newly arriving files. `CommitDirectoryScan` scheduled content only when source metadata differed or a row was absent; rebuilt rows preserved unchanged source metadata while dropping ownership, digests and work. Step 4.2 later repaired queue selection. This earlier probe is not a passing rebuild-inclusive soak; the 256-MiB disposable stack was cleaned. |
| `./scripts/integration.sh stage-5.3` (rebuild-inclusive resume, 2026-12-03) | Passed against disposable Nextcloud in Docker Engine 27.5.1 Linux/arm64 cgroups at 256 MiB (aggregate 2 MiB/s, audit 512 KiB/s), 1 GiB (unlimited), and 2 GiB (same caps), each with one CPU and swap disabled. Each profile injected 24 files during a 10-second DAV proxy outage, quiesced the engine, rebuilt the index from recursively enumerated source observations, verified rebuilt files were unowned/digest-free, and recovered through normal reconciliation and publisher validation. All profiles drained queues, completed local/remote audit coverage with no misses across four cycles spanning 72 simulated hours, reclaimed aged artifacts, and preserved the conflicting unowned child until recovery. Cgroup peaks were 35,147,776 bytes (256 MiB), 33,468,416 bytes (1 GiB), and 33,480,704 bytes (2 GiB). Maximum observed runtime counts were 16 goroutines, 4 threads, 12 descriptors and 2 sockets; logs retained/emitted 0 bytes. CPU/I/O counters were sampled. Every disposable stack, volume and generated credential set was removed. This is bounded integration evidence, not a wall-clock multi-day or target-device soak. |
| 200,000-entry state maintenance profile | Passed in Linux/aarch64 with 1 CPU, `--memory=256m --memory-swap=256m`, `GOMEMLIMIT=80MiB`, `GOGC=100`: 22,102 intent pages, migration, bounded iteration, 2,066 pages compacted, and safe rebuild completed. Cgroup peak: 190,992,384 bytes; `memory.events`: `max=0`, `oom=0`, `oom_kill=0`. Test elapsed 52.62 s. |
| Resumed Step 5.3 profile rerun (2026-12-03) | Passed using the current Linux/arm64 test binary with 1 CPU. The 200,000-entry maintenance/rebuild workload completed at a 256-MiB cgroup limit in 53.88 s, with 188,416,000-byte cgroup peak and `high=0,max=0,oom=0,oom_kill=0`. The cache-sensitive 200,000-entry/600,000-lookup workload completed at a 2-GiB limit: 32-MiB demand-filled cache used 34,503,155 bytes and had 270,515 misses in 6.64 s, versus 17,251,827 bytes, 597,328 misses and 6.77 s at 16 MiB; cgroup peak was 176,218,112 bytes with no pressure/OOM events. These remain isolated repository profiles, not a mixed-work soak. |
| Resumed Step 5.3 profile verification (this invocation, 2026-12-03) | Passed in Docker Engine 27.5.1, Linux/arm64, 1 CPU. At a 256-MiB cgroup limit, 200,000-entry maintenance/rebuild plus 22,102 replay intents completed in 43.00 s; cgroup peak was 187,502,592 bytes with `high=0,max=0,oom=0,oom_kill=0`. At a 2-GiB limit, 600,000 cache-sensitive lookups used 34,503,155 bytes at the 32-MiB target with 270,515 misses in 6.625 s, versus 17,251,827 bytes and 597,328 misses in 6.769 s at 16 MiB; cgroup peak was 176,037,888 bytes with no pressure/OOM events and three goroutines. This is isolated state/cache evidence only. |
| `make check` (prior resume, 2026-12-03) | Passed: pinned golangci-lint reported 0 issues; `go vet ./...`; `go test -race ./...` (test results cached). |
| `sh -n scripts/integration.sh`; `git diff --check` | Passed. |
| `make check` (final profile resume) | Passed: pinned golangci-lint 2.15.0 reported 0 issues; `go vet ./...`; `go test -race ./...`. |
| Prior resume verification (2026-12-03) | `make check` passed with golangci-lint 2.15.0 reporting 0 issues, `go vet ./...`, and `go test -race ./...` (cached). Fresh Linux/arm64 runs under Docker Engine 27.5.1, 1 CPU: at 256 MiB, full 200,000-entry state maintenance/rebuild and 22,102 replay intents completed in 39.69 s; cgroup peak 188,329,984 bytes and `high=0,max=0,oom=0,oom_kill=0`. At 2 GiB, 600,000 cache-sensitive lookups measured 32-MiB target 34,503,155 bytes/270,515 misses/6.561 s versus 16-MiB target 17,251,827 bytes/597,328 misses/6.729 s; cgroup peak 178,511,872 bytes, no pressure/OOM events, three goroutines. These are isolated repository profiles only; the mixed-work soak was not yet run. |
| Prior resume verification (2026-12-03) | `make check` passed: pinned golangci-lint 2.15.0 reported 0 issues, `go vet ./...`, and `go test -race ./...` (cached). Fresh Docker Engine 27.5.1 Linux/arm64 runs at 1 CPU: the 256-MiB full 200,000-entry maintenance/rebuild plus 22,102 replay intents completed in 40.63 s; cgroup peak was 188,063,744 bytes, with all reported memory events zero. The 2-GiB cache-sensitive workload completed 600,000 lookups; the 32-MiB target used 34,503,155 bytes and had 270,515 misses in 6.577 s, versus 17,251,827 bytes and 597,328 misses in 6.718 s at 16 MiB. Cgroup peak was 173,428,736 bytes, all memory events were zero, and three goroutines were observed. These are isolated repository profiles only; the mixed-work soak was not yet run. |
| `make check` (current blocked resume) | Passed: pinned golangci-lint 2.15.0 reported 0 issues; `go vet ./...`; `go test -race ./...` (cached). |
| Step 4.2 recovery follow-up (2026-12-03) | Focused `go test ./internal/state ./internal/reconcile ./internal/publisher ./internal/transfer -count=1` passed. Rebuild/reopen now queues unchanged unowned content and nested directory work without restoring ownership. At the time of this check, publisher ownership still blocked safe end-to-end recovery; the prerequisite was repaired in the subsequent Step 3.3 follow-up below. No rebuild-inclusive soak was run. See [Step 4.2 handoff](refactor-step-4.2.md#source-rebuild-recovery-prerequisite). |
| Reopened Step 3.3 publisher prerequisite (2026-12-03) | `go test ./internal/publisher ./internal/state ./internal/staging -count=1` and `make check` passed. Publisher tests prove matching/conflicting unowned-file handling, existing unowned nested-directory traversal, journaled creation of a missing nested directory, replay of v1 intents and simulated crash/restart after destination/staging-directory sync failures. Conflicts remain untouched. New publisher intents use v2; no rebuild-inclusive soak or real-Nextcloud rebuild recovery was run. See [Step 3.3 handoff](refactor-step-3.3.md#rebuilt-observation-recovery). |

The cache-sensitive profile is reproducible by cross-compiling the state test and
running its isolated test binary under the same container limits:

```sh
GOOS=linux GOARCH=arm64 go test -c -o /tmp/ncsync-step53-cache.test ./internal/state
docker run --rm --network none --cpus=1 --memory=2g --memory-swap=2g \
  -v /tmp/ncsync-step53-cache.test:/test:ro \
  -e NCSYNC_TEST_CACHE_SCALING=1 -e GOMAXPROCS=1 -e GOMEMLIMIT=1536MiB \
  --entrypoint /test golang:1.27 \
  -test.run '^TestRepositoryCacheSensitiveScalingAboveOneGiB$' -test.count=1 -test.v
```

The 200,000-entry maintenance profile covers full-index state maintenance at the
minimum memory budget; the 2-GiB cache profile isolates repeated repository
lookups. The rebuild-inclusive mixed-work soak covers a small sustained network
backlog, not a 4-TiB mirror or full-index concurrent outage. No actual target-device
evidence is claimed. Existing controller/reconciler tests cover retry backoff, persistent
item failures and stable-work progress; worker monitoring uses fake time through
a 72-hour external wait.

## Cumulative Gate 5 revalidation (2026-12-03)

**Result: passed local cumulative gate.** The 5.1, 5.2 and 5.3 handoffs were
cross-checked against the Stage 5 gate requirements and the replacement-engine
regressions. This invocation reran the standard checks and all three disposable
integrations against the current workspace:

| Gate evidence | Result |
| --- | --- |
| Independent local/remote byte verification, durable fair cursors, truthful coverage and repair through the normal engine | Step 5.1 focused tests and `./scripts/integration.sh stage-5.1` passed. Real Nextcloud verified unchanged-metadata byte drift, authentication-failure preservation/recovery, same-size/same-mtime local corruption repair and separate audit status. |
| Owned, bounded reclamation with active/recoverable and unknown artifacts preserved | Step 5.2 focused tests and `./scripts/integration.sh stage-5.2` passed. The disposable real-Nextcloud/mounted-volume check covered abandoned staging/checkpoints/scans, deletion-disabled mirror preservation and the recovery reserve. |
| Shared-resource fairness, watchdog progress/waits, maintenance and restart recovery | `./scripts/integration.sh stage-5.3` passed with the source-rebuild probe enabled. The test rebuilt from recursively enumerated source observations, confirmed rebuilt rows remained unowned, recovered them through reconciliation and publisher validation, and completed four local and remote audit cycles across 72 simulated hours with truthful current coverage, no false watchdog stalls, drained queues and reclaimed aged artifacts. The permanent publication conflict preserved foreign data until recovery. |
| Replacement-engine regressions and standard checks | `make check` passed: pinned golangci-lint 2.15.0 reported 0 issues, `go vet ./...` passed, and `go test -race ./...` passed (test results cached). The current Stage 5.3 integration exercised the Step 4.2 rebuild/queue and Step 3.3 publisher-recovery contracts end to end. `sh -n scripts/integration.sh` and `git diff --check` passed. |

The fresh Stage 5.3 profile results were:

| Effective memory profile | Network / audit cap | Peak cgroup memory | Final queue | Complete-phase goroutines / threads / descriptors / sockets |
| --- | --- | ---: | ---: | --- |
| 256 MiB | 2 MiB/s / 512 KiB/s | 33,394,688 B | 0 | 16 / 4 / 12 / 2 |
| 1 GiB | unlimited / unlimited | 35,225,600 B | 0 | 16 / 4 / 12 / 2 |
| 2 GiB | 2 MiB/s / 512 KiB/s | 33,308,672 B | 0 | 16 / 4 / 12 / 2 |

All three ran on one Linux/arm64 CPU with swap disabled. The test bounds logs,
queues, artifacts, threads, descriptors and sockets, and checks the recovered
content. These are bounded disposable integration results, not a wall-clock
multi-day outage soak or full-volume service measurement. The 30-day audit target
under low-bandwidth/full-population conditions, target-filesystem quota and
power-loss behavior, actual-device evidence, full-volume performance and all
production acceptance remain pending in their mapped owners. The explicitly
waived Step 4.3 slow-transfer soak remains unclaimed.

Environment: Go 1.27.4 darwin/arm64; golangci-lint 2.15.0; Docker Engine 27.5.1
linux/arm64; Docker Compose v2.32.4-desktop.1.

**Handoff:** Cumulative Stage 5 local gate passed; no local Stage 5 checkpoint
remains. **Next eligible user-invoked ID: 6.1. STOP: Stage 6 was not started.**

## Remaining evidence outside the local gate

The rebuild-inclusive recovery soak and Stage 5 cumulative local gate passed.
The following broader acceptance evidence remains open:

- The passing soak simulates audit time across
  72 hours but is not a 72-hour wall-clock outage soak. Its small-workload profile
  does not establish full-volume service throughput, 4-TiB mirror behavior or
  target-device resource envelopes. The isolated 200,000-entry minimum-memory
  maintenance/rebuild profile and 2-GiB cache-sensitive lookup profile are
  separate evidence and not production scale claims.
- Actual-device, filesystem/quota, power-loss, full-volume and production
  acceptance evidence remain pending under their mapped owners. Stage 5's
  cumulative local gate is passed; Stage 6 remains unstarted.

## Recovery / compatibility

- No persistent state format changed. Audit cursors use the existing schema-v7
  columns, with more frequent transactional advancement. A crash repeats only an
  item whose cursor transaction did not commit. Runtime compaction uses SQLite's
  existing incremental-vacuum mode and is limited to 32 pages per maintenance
  batch; it does not create a second index generation.
- The in-memory status JSON gains a fixed `workers` array; no paths, arbitrary
  errors or credentials are added. The rate limiter keeps the existing 1-MiB
  aggregate burst and explicit aggregate/audit limits.

## Handoff

- **Selected step/status:** 5.3, passed. The rebuild-inclusive recovery soak and
  Stage 5 cumulative local gate passed.
- **Scope delivered:** runtime audit preemption/per-item cursor, priority-aware
  aggregate limiter, worker watchdog phases, bounded runtime compaction, scalable
  SQLite cache target, bounded mixed-work outage/recovery soak across three
  resource profiles, and source-rebuild recovery through normal discovery and
  verified publication. The soak uses Step 4.2's queue repair and Step 3.3's
  publisher recovery contract.
- **Validation:** `./scripts/integration.sh stage-5.3` passed with source rebuild
  in all three profiles; this resume's `make check`, `sh -n scripts/integration.sh`
  and `git diff --check` passed. Earlier
  `make check`, shell syntax/diff checks, `stage-5.1`, `stage-5.2`,
  the mixed-work `stage-5.3` run across all three profiles, the 200,000-entry
  minimum-memory maintenance/rebuild run and 2-GiB cache-sensitive profile passed.
  The earlier source-rebuild probe failure is resolved by the Step 4.2 and Step 3.3
  follow-ups and the passing end-to-end rebuild-inclusive run recorded above.
- **Remaining/blocker:** no local Step 5.3 or Stage 5 cumulative checkpoint remains.
  Long wall-clock soak, actual-device and production acceptance evidence remain
  pending under their mapped owners.
- **Recovery/compatibility:** existing schema v7 and artifact ownership remain
  unchanged; cursor advances are more frequent; compaction is bounded and
  restart-safe.
- **Next invocation:** **6.1** is eligible but was not run in this session; the
  user invokes it separately.
- **STOP: no further execution step ran in this session.**
