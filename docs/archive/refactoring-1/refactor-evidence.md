# Refactor acceptance ownership and evidence map

Created by [step 1.1](refactor-step-1.1.md); current status in
[progress](refactor-progress.md). Authoritative acceptance text:
[35 requirements](../../requirements.md#production-acceptance-requirements) and
[64 operational-review cases](operational-review.md). Every listed result is
**pending** scoped production acceptance;
passing existing PoC regressions does not pass any row.

The first step in an owner cell coordinates the check; subsequent IDs supply
dependent implementation/evidence. All rows also require final evidence review
in **6.5**. Ownership is based on the plan's execution-step responsibilities, not
permission to execute any later step during 1.1. Later owners must validate and
refine the planned checks against their selected stage card before implementation.

## Environments and result rules

- **D**: deterministic isolated Go fixtures, including injected returned errors,
  controlled clocks, protocol faults and process termination. Returned errors and
  SIGKILL alone do not model loss/reordering of unsynced writes; durability checks
  must explicitly distinguish those models.
- **N**: isolated **real Nextcloud**, push and controllable fault proxy (1.3).
- **L**: Linux filesystem/mount/container tests; macOS pathname tests are insufficient
  for bind aliases, remounts, no-follow handles and charged-memory enforcement.
- **T**: actual target device/storage evidence. Waived for this milestone; never
  mark it passed without an actual test. Actual systemd, boot and physical fault
  behavior are likewise unverified.
- **B**: measured resource/scale run with declared dataset, budgets, hardware,
  filesystem and network. 1.2 owns representative metadata feasibility; **6.3**
  reviews bounded representative workloads and available scaling evidence.

Environment cells identify relevant evidence classes, not a requirement to rerun
every case in every environment. **D**, **N**, **L** and **B** evidence must be
linked where applicable and justified; existing passing evidence may be reused.
**T** is waived, as are 4 TiB live I/O, long-run, physical-fault and actual
systemd/boot tests. Record them as unverified limitations, never passes. For
recoverable faults exercised without restarting the application, verify automatic
progress, preserved complete content, truthful status and bounded resources.
When reviewing a row, replace `pending` with **passed within scope**, **limited**
or **unresolved**, link commands/results and describe coverage and missing evidence.
Limited rows with only waived evidence missing may close the scoped gate; genuine
failures or unexplained missing required scoped evidence remain unresolved and block
it. Never record secrets/authenticated bodies.

## Requirements

| ID | Owning steps | Required check / evidence | Environments | Result |
| --- | --- | --- | --- | --- |
| CAP1 | 6.3; 1.2, 3.1, 4.2 | Bounded mixed workload at 256 MiB/one core; publish dataset distribution. Full 4 TiB/200,000-file envelope unverified. | B, L, T | pending |
| CAP2 | 6.3; 2.4, 3.1–3.4, 5.3 | Initial/steady sync, enumeration, audit, rebuild/compaction and outage recovery within minimum allocation; no unbounded work or file-sized buffering. | D, B, L, T | pending |
| CAP3 | 3.2; 4.3, 6.3, 6.4 | Aggregate staging/state/recovery space and inode planning; review existing 2/4 GiB boundary and 64-bit accounting evidence. | D, B, L, T | pending |
| CAP4 | 6.3; 5.3 | Report effective limits, environment and available RSS/charged memory, threads/workers/sockets/FDs, throughput, recovery and lag; identify missing metrics. | B, L, T | pending |
| REC1 | 2.3; 2.1, 2.2, 2.5, 6.2 | Dependency waits versus unsafe/internal faults; live secret rotation, finite probes and automatic recovery without restart/log-reader intervention. | D, N, L, T | pending |
| REC2 | 2.3; 2.4, 4.1, 4.4 | Shared cooldown, jitter and both Retry-After forms including long delays; bounded outage traffic and maximum recovery probe interval. | D, N, T | pending |
| REC3 | 2.3; 2.4, 4.1, 4.3, 4.4, 4.5 | Dial/TLS/header/listing/body-idle/cancellation bounds; slow healthy transfers, shutdown, monotonic time and conservative persisted-deadline recovery. | D, N, L, T | pending |
| REC4 | 4.4; 4.2, 5.1 | Drop push events with healthy heartbeats; independent polling, etag-bypassing full enumeration and distinct scrub/freshness schedules converge. | D, N, T | pending |
| REC5 | 4.2; 4.3, 4.5, 5.3 | Persistent fair work/cooldowns under inaccessible or changing items; unrelated progress, restart retention and truthful incomplete reconciliation. | D, N, B, T | pending |
| DATA1 | 2.2; 2.1, 2.3, 3.1, 3.4, 4.1, 4.3 | Independently bound mirror/source/account/root/volume; absent/wrong mounts, copied state and restored expected volume never adopt unrelated content. | D, N, L, T | pending |
| DATA2 | 2.2; 3.2, 3.3, 4.1, 4.5 | Alias/overlap writer exclusion, private namespace, symlink-race confinement and owned-only mutation; rejected process makes no writes. | D, L, T | pending |
| DATA3 | 3.3; 3.1, 3.2, 3.4, 4.2, 4.3 | Returned write/flush/sync/close/rename/unlink failures and crash/lost-write boundary matrix; idempotent replay preserves last complete object. | D, L, T | pending |
| DATA4 | 4.3; 4.1, 3.2, 3.3 | Version/identity-bound verified checkpoint; range/length/encoding/checksum faults, local digest and bounded reduced-assurance missing-metadata fallback. | D, N, L, T | pending |
| DATA5 | 5.1; 2.4, 4.2, 4.3 | Same-size/mtime local corruption and unchanged server metadata; independent local scrub/unconditional remote byte audit repairs within budgets and reports coverage. | D, N, B, T | pending |
| DATA6 | 3.4; 2.2, 3.1, 3.3 | Missing/corrupt/restored/incompatible state: trusted descriptor, safe replay/rebuild/reverification, deletion disabled for unproven ownership; identity conflict blocks. | D, L, T | pending |
| DEL1 | 4.1; 4.2, 4.5 | Malformed/partial/oversized/aliased/failed-property/out-of-scope listings, root failures and exclusions never become absence; optional checksum omission alone is valid. | D, N, T | pending |
| DEL2 | 4.5; 4.2, 2.5 | Repeated complete observations, grace/bulk-loss holds, restart/clock handling and source/policy-bound candidates; automatic expiry and unaffected work progress. | D, N, T | pending |
| DEL3 | 4.5; 2.1, 3.3, 4.2 | Toggle exclusions/deletion/verification policies with unchanged etags; invalidate decisions, retain inaccessible data, cancel disabled removals and freshly confirm enabled ones. | D, N, T | pending |
| DEL4 | 4.5; 6.5 | Persistent wrong successful source follows explicit policy eventually; document mirror limits and the need for independent historical backups. | D, N, T | pending |
| RES1 | 2.2; 3.3, 4.1, 4.2, 6.4 | Review isolated Linux filesystem and injected case/Unicode/name/path/depth/size/time/lock/rename/sync evidence; identify untested Pi filesystem semantics. | D, L, T | pending |
| RES2 | 3.2; 2.3, 3.1, 3.3, 3.4 | Aggregate bytes/inodes/recovery reserve, quota/ENOSPC/EROFS/I/O faults during concurrent replacement and maintenance; preserve old content and resume. | D, L, T, B | pending |
| RES3 | 2.4; 3.1, 4.1, 4.2, 5.3, 6.3 | Wide/deep inputs, bounded queues/cache/parser/FD/socket/cardinality, maintenance yielding and measured per-profile envelopes. | D, B, L, T | pending |
| RES4 | 5.2; 3.2, 3.3, 5.3 | Independent age/byte/inode-bounded owned artifact sweep and deterministic pressure eviction; preserve active/recoverable transfers and unowned lookalikes. | D, B, L, T | pending |
| RES5 | 2.4; 2.1, 3.1, 5.3, 6.3 | 1 GiB default, bounded 256 MiB workload and tighter-container discovery; review headroom and demand-driven scaling above 1 GiB. Full CAP remains unverified. | D, B, L, T | pending |
| RES6 | 2.4; 4.1, 4.3, 4.4, 5.1, 6.3 | Unlimited default/explicit unlimited; shared inbound/outbound cap and ≤1 MiB burst across all traffic/audits; expose throttling, no induced idle timeout or shutdown delay. | D, N, B, L, T | pending |
| RES7 | 2.4; 4.2, 4.4, 5.3, 6.3 | Allocation-aware auto CPU/workers/requests/all sockets; independent explicit ceilings, fair shared admission and bounded goroutine/thread growth; report effective values. | D, N, B, L, T | pending |
| CFG1 | 2.1; 1.2, 2.2, 2.4 | Versioned primary/advanced config, precedence/units/defaults/unknown keys, cross-field validation and secret-free check before mutation. | D, L, T | pending |
| CFG2 | 2.1; 2.3, 4.1, 4.4, 5.1 | Continuous verified-TLS/checksum/push-fallback/scheduled-discovery defaults; explicit one-shot, private roots and safe rejection of insecure legacy settings. | D, N, T | pending |
| CFG3 | 2.2; 2.1, 2.3, 3.4, 4.1 | Secret-only rotation preserves identity; changed source/root/volume requires explicit enrollment/rebinding; moved/reused root path never silently adopted. | D, N, L, T | pending |
| CFG4 | 3.4; 2.1, 3.1, 3.3, 4.2, 4.5 | Versioned state/config, interrupted migrations, old-generation retention, unsupported downgrade rejection and documented rollback/fresh rebuild; no trusted PoC markers. | D, L, T | pending |
| CFG5 | 6.2; 2.2, 2.3, 2.5, 5.3, 6.1, 6.4 | Docker/systemd recipe and isolated Linux mounts, permissions, logs/stop grace and health; actual systemd/boot remains unverified. | D, L, T | pending |
| OBS1 | 2.5; 2.3, 4.2, 4.4, 4.5, 5.1, 5.3 | Bounded status/command separates liveness/readiness/progress/coverage, retries/holds/exclusions and durable ages under stuck work and hidden corruption. | D, N, T | pending |
| OBS2 | 2.5; 2.3, 4.6, 5.3 | Transition/recovery diagnostics, bounded key/cardinality/message sizes, worker-wide aggregation; per-file/retry noise only opt-in. | D, N, B, T | pending |
| OBS3 | 2.5; 5.3, 6.2 | Emitted/retained byte bounds across startup/debug/outage; slow/full sinks cannot stall sync; status counters and pre-format credential/body/URL redaction. | D, L, T | pending |
| OBS4 | 6.2; 2.5, 5.2, 5.3, 6.4 | Document sink/retention/debug bounds; use short or simulated-time high-cardinality outage/restart checks. Actual host retention and long-run budgets remain unverified. | D, B, L, T | pending |

## Operational-review cases

Case IDs link conceptually to their full acceptance rows in the
[review](operational-review.md); these checks inherit its requirement references.

| ID | Owning steps | Required fault/recovery check | Environments | Result |
| --- | --- | --- | --- | --- |
| H01 | 3.3; 3.1, 3.4, 6.4 | Inject process/fault boundaries and review durability ordering; physical power-loss behavior unverified. | D, L, T | pending |
| H02 | 2.3; 2.2, 3.2, 3.3, 6.4 | Inject I/O/disconnect/read-only faults in isolation; physical NVMe and kernel stalls unverified. | D, L, T | pending |
| H03 | 5.1; 3.4, 4.3 | Corrupt same-size/mtime content, checkpoints and index independently; scrub/repair or safe rebuild. | D, L, T | pending |
| H04 | 2.2; 6.2, 6.4 | Absent startup mount and runtime mount loss: zero fallback writes; expected-volume recovery only. | D, L, T | pending |
| H05 | 2.2; 2.1, 6.4 | Wrong/replacement disk at same path blocks mutation; expected disk resumes; new disk requires enrollment. | D, L, T | pending |
| H06 | 3.2; 3.1, 3.3, 3.4, 5.2, 6.4 | Exhaust bytes/inodes/quota during staging/commit/compaction; reserve permits recovery and only owned reclamation. | D, B, L, T | pending |
| H07 | 5.3; 2.4, 4.3, 6.3 | CPU/I/O contention at minimum profile; slow transfers survive, maintenance yields, lag is exposed. | D, B, L, T | pending |
| H08 | 2.3; 2.2, 6.2, 6.4 | Isolated mount-loss injection: no fallback writes, finite probes and fresh verified handles. Physical disconnect/reset unverified. | D, L, T | pending |
| S01 | 2.3; 2.4, 4.1 | Inject 423/429/500/503 and both Retry-After forms; shared cooldown/bounded traffic then convergence. | D, N, T | pending |
| S02 | 2.3; 2.1, 2.2 | Revoke access then rotate secret file/restore permission; same identity and automatic live recovery. | D, N, T | pending |
| S03 | 4.1; 2.1, 4.3 | Cross-origin/downgrade/login/wrong DAV endpoint; no credentials to second origin or published login content. | D, N, T | pending |
| S04 | 4.1; 4.2, 4.5 | Truncated/partial/error/duplicate/missing-property listings cannot commit absence or complete generation. | D, N, T | pending |
| S05 | 5.1; 4.1, 4.3 | Change bytes with same metadata or missing/conflicting validators/checksums; audit finds drift, unrelated work continues. | D, N, T | pending |
| S06 | 4.3; 4.1, 4.2 | Wrong range/total/tag, stale/transformed/ignored-range responses; no mixed bytes, safe fallback/cooldown. | D, N, T | pending |
| S07 | 4.5; 4.1, 4.2 | Transient empty root/subtree persists hold then cancels; sustained empty source eventually follows delayed policy. | D, N, T | pending |
| S08 | 5.1; 4.2, 4.4, 4.5 | Restore old tree/reused metadata; forced enumeration/audits converge and invalidate suspect absence evidence. | D, N, T | pending |
| S09 | 4.4; 4.2 | Drop all events with healthy push heartbeats; polling/full enumeration recover changes and show stale coverage. | D, N, T | pending |
| N01 | 2.3; 4.3, 4.4 | Route/network interruption mid-transfer; bounded retries, fresh transport, push catch-up and automatic reconciliation. | D, N, L, T | pending |
| N02 | 2.3; 2.4, 4.1, 4.4 | DNS failure/address change/blackholed IPv6 with IPv4; bounded dials and fresh resolution. | D, N, L, T | pending |
| N03 | 2.3; 4.1, 4.3, 4.4, 5.3, 6.2 | Half-open/header/body blackholes; reusable workers, preserved checkpoints, responsive controller and correct watchdog diagnosis. | D, N, B, L, T | pending |
| N04 | 4.3; 2.4, 4.2, 6.3 | Short or simulated slow/disconnected transfer checks and existing evidence; multi-hour behavior unverified. | D, N, B, T | pending |
| N05 | 2.3; 2.1, 6.2 | Expired TLS/wrong time then correction/trust-store update; verified finite probes, no insecure fallback/log flood. | D, N, T | pending |
| N06 | 4.5; 2.3, 4.2 | Clock jumps and restart around cooldown/holds; no destructive expiry, negative ages or retry storms. | D, L, T | pending |
| N07 | 4.4; 4.2, 2.4 | Duplicate/burst/reorder/drop hints during long pass; bounded queue, fair follow-up and independent convergence. | D, N, T | pending |
| R01 | 4.2; 2.2, 4.1 | Empty files/directories, wide/deep trees at/over limits; preserve supported content and report incomplete coverage. | D, N, B, L, T | pending |
| R02 | 4.3; 3.3, 4.1 | Mutate same-size/mtime object between list/GET/range; consistent version or explicit reduced assurance, never mixed bytes. | D, N, T | pending |
| R03 | 4.2; 4.3, 5.3 | Constantly mutate large item beside stable updates; preserve old complete data and finish stable work under cooldown. | D, N, B, T | pending |
| R04 | 3.3; 2.2, 4.2, 4.5 | Subtree/case/overwriting renames with crashes and collisions; retain old copy until ready and replay safely. | D, N, L, T | pending |
| R05 | 4.5; 4.1, 4.2 | Delete/move out of root, policy enabled/disabled and restart; confirmed owned-only deletion or truthful retention. | D, N, T | pending |
| R06 | 3.3; 3.2, 4.2, 4.3 | Interrupted file↔directory/delete-recreate replacement; journal old complete object and invalidate descendants/checkpoints. | D, N, L, T | pending |
| R07 | 2.2; 4.1, 4.5 | Root rename/removal and old-path reuse; block adoption/empty inference and resume only expected identity. | D, N, T | pending |
| R08 | 4.1; 4.2, 4.5 | Child/list/GET permission loss then restoration; retain files, report inaccessible scope, revisit without deletion. | D, N, T | pending |
| R09 | 4.2; 4.1, 4.5 | Mutate tree throughout traversal; durable dirty/unresolved scope, fresh absence evidence and settled convergence. | D, N, T | pending |
| R10 | 4.5; 2.1, 4.2 | Accessible↔encrypted/skipped and policy changes; retained/excluded status and reconsideration without claiming E2EE decryption. | D, N, T | pending |
| R11 | 4.5; 2.5, 6.5 | Mass change/deletion holds and impact status; no permanent approval dependency; document independent-backup responsibility. | D, N, T | pending |
| F01 | 4.1; 2.2 | Exact Unicode/XML/punctuation/space/literal-percent round trips, no double decoding or aliasing. | D, N, L, T | pending |
| F02 | 2.2; 4.1, 4.2 | Review case/normalization and collision checks on available fixtures; identify untested filesystem behaviors. | D, L, T | pending |
| F03 | 3.2; 2.2, 4.1, 4.2 | Max-byte multibyte components/paths; opaque private staging, explicit unsupported paths without repeated downloads. | D, B, L, T | pending |
| F04 | 2.2; 4.1 | Traversal/encoded separators/invalid encoding/foreign origin/symlink races; no escape, alias or unsafe absence evidence. | D, N, L, T | pending |
| F05 | 3.2; 2.1, 2.2, 5.2 | Remote artifact-lookalike names and state/mirror overlap; private namespace and cleanup never own lookalikes. | D, N, L, T | pending |
| F06 | 2.2; 3.3, 4.3, 6.4 | Review size/time precision/locking/rename/sync limits on tested isolated filesystems; identify untested Pi semantics. | D, B, L, T | pending |
| F07 | 2.3; 2.2, 3.2, 6.2 | Revoke write/rename/state permissions while reads work; restore UID/mappings, resume without false completion. | D, L, T | pending |
| P01 | 4.3; 3.2, 3.3, 5.2 | SIGKILL/OOM at payload/checkpoint boundaries; resume only verified durable bytes, sweep proven owned orphans. | D, B, L, T | pending |
| P02 | 3.3; 3.1, 4.3 | Crash before/after publish/commit with lost/reordered writes; inspect intents/digests and never trust state ahead of content. | D, L, T | pending |
| P03 | 3.3; 3.1, 3.4 | Every deletion/type-change/compaction boundary; intact state generation and idempotent recovery. | D, B, L, T | pending |
| P04 | 3.1; 3.3, 2.5 | Returned write/flush/sync/close faults after content success; persistent degraded status and no false completion commits. | D, L, T | pending |
| P05 | 3.4; 2.2, 3.1 | Missing/truncated/middle-corrupt/restored index; validate descriptor, reverify/rebuild without ownership guesses. | D, B, L, T | pending |
| P06 | 3.3; 2.3, 4.3, 6.2 | SIGTERM then grace-expiry SIGKILL in transfer/publication/maintenance; supervised restart independent of clean Close. | D, L, T | pending |
| P07 | 2.2 | Concurrent same/overlapping destinations, distinct state files and bind aliases; exactly one writer, rejected instance makes no changes. | D, L, T | pending |
| P08 | 3.4; 2.2, 6.2 | Recreate with lost state/empty or wrong destination/remapped control volume; rebuild only under validated identity. | D, L, T | pending |
| C01 | 2.2; 2.1, 2.3 | Change URL/account/root with old index/destination blocks reuse; secret-only rotation preserves identity. | D, N, L, T | pending |
| C02 | 2.2; 3.4 | Copied state/changed paths/mounts: mismatch rejection or explicit rebinding/revalidation, never skip missing data. | D, L, T | pending |
| C03 | 4.5; 4.2 | Toggle deletion with unchanged etags/pending candidates and restart; cancel or start fresh confirmation. | D, N, T | pending |
| C04 | 4.5; 2.1, 4.2, 4.3 | E2EE/verification/resume/threshold changes invalidate prior decisions and discard only incompatible owned partials. | D, N, T | pending |
| C05 | 4.4; 2.1 | Reject continuous configurations disabling discovery safety; schedule/push changes still permit full enumeration. | D, N, T | pending |
| C06 | 2.4; 2.1, 4.3, 6.3 | Unsustainable cross-field profiles rejected before mutation; minimum-profile RSS/FD/work bounds and slow-transfer progress. | D, B, L, T | pending |
| C07 | 2.1; 2.3, 6.2 | Invalid config secret-free check and supervisor backoff; inherited one-shot cannot end service; live secret correction. | D, L, T | pending |
| C08 | 3.4; 3.1, 3.3 | Kill every migration step and attempt downgrade; recover generations, reject rewriting by old binary, verify rollback/rebuild instructions. | D, L, T | pending |
| C09 | 6.2; 6.1, 2.2, 6.4 | Check image/permissions/mount and Docker/systemd recipe in isolation; actual reboot/startup unverified. | L, T | pending |
| O01 | 4.1; 2.4, 3.1, 4.2, 6.3 | Millions/wide entries and oversized XML/fields: bounded disk-backed work, rejected listing never commits absence. Beyond-CAP stress is not a capacity claim. | D, B, L, T | pending |
| O02 | 2.4; 3.1, 4.2, 4.4, 6.3 | Low memory/FD concurrent traversal/transfers/reconnect: bounded aggregate admission without cascading failure. | D, B, L, T | pending |
| O03 | 5.3; 4.2, 2.5 | Sustained incoming work plus permanent failure: fair stable progress, item cooldown and truthful backlog/freshness. | D, N, B, T | pending |
| O04 | 5.3; 2.3, 2.5, 5.2, 6.2, 6.4 | Short or simulated-time outage/flap/high-cardinality/restart checks and existing evidence; multi-day behavior unverified. | D, N, B, L, T | pending |
| O05 | 5.3; 2.5, 4.4, 5.1, 6.2 | Stuck item/local corruption/lost push/dependency outage: liveness differs from freshness; restart only internal hang, not external waits. | D, N, B, L, T | pending |
