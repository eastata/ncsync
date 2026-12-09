# Design

> **ABANDONED — HISTORICAL DESIGN ONLY.** Do not resume its tasks or carry its
> architecture into a new plan. See `../../records/large-file-failed-approach/README.md`.

## Context and inspected evidence

See proposal.md for the incident and requested scope. Planning baseline: clean working tree at `f341273`; deployed revision `5c9360993cb8de1682fdd476c65543f6cc9b12a7` is available locally. The targeted transfer/staging/admission/audit/logger/scheduler files have no diff between that revision and this baseline. Deployed state is schema 9; current code is schema 10 with a narrow 9→10 migration. This plan is desired behavior, not a claim that it already exists.

Relevant permanent approval dependencies:

- `openspec/specs/engineering/spec.md`
- `openspec/specs/mirror/spec.md`
- `openspec/specs/resources/spec.md`
- `openspec/specs/storage/spec.md`
- `openspec/specs/operations/spec.md`
- `openspec/specs/architecture/spec.md`
- `openspec/specs/integrations/spec.md`
- `openspec/specs/documentation/spec.md`

Workflow was bootstrapped separately; it is not a product dependency or permission to implement.

### Staged ownership after semantic rejection

The full feature remains intact, but is no longer assigned to twenty oversized
workers. The prerequisite `large-file-state-foundation` owns D1, schema/SQL/
scan/summary/success-blocker parts of D2/D3/D6/D8, finite logger encoding/
suppression and existing call-site repairs from D7. Its tasks split the
old T03 into ledger, activation/classification, clear/requeue, pages/recompute and
outbox APIs, with separate scan/success and real-storage upgrade evidence.
Its sixteen tasks also prepare independently tested fixture proxy/seed tools,
so this change's Compose task wires known tools rather than inventing them.

This change owns the twenty runtime/payload tasks in tasks.md. The sections below
retain the complete product contract; ownership is not duplicate implementation.
Before apply, the foundation must be completed and archived. Refresh affected
permanent specs and concrete accepted interfaces, reconcile this plan against
them and obtain current review. There is no automatic cross-change approval or
worker-budget reset. No implementation journal or workers exist for either stage.

### Root cause and limit inventory

| Current mechanism | Purpose / defect | Decision |
| --- | --- | --- |
| `transfer.maxObjectBytes` (4 GiB) | Rejects listed sizes before worker/staging/network admission; also caps unknown streams and final validation | Remove product ceiling; keep checked int64 framing and optional active restriction |
| `staging.maxArtifactBytes` (4 GiB) | Creation, growth, reopen/resume and reclamation object gate | Remove ceiling in all lifecycle paths, not only Create |
| `resource.transferObjectCap`, `workers × 4 GiB` | Aggregate lifetime weighted permits, currently also a hidden single-object ceiling | Replace with rolling unmaterialized windows, not a larger object constant |
| `audit.maximumAuditBytes` (4 GiB) | Local/remote object rejection and hash-reader bound | Remove size cap; retain framing, cancellation and representability checks |
| `maintenance.stagingMaxBytes` (4 GiB) | Per-batch reclamation target, also passed to retired publication cleanup | Keep as a named batch target; allow one oversized eligible item per batch |
| 256 KiB buffers / 8 MiB checkpoints | Memory and durability cadence, not object-size caps | Retain, with checked arithmetic and bounded reservation bookkeeping |
| State sizes/offsets; publisher metadata | Already int64/SQLite INTEGER; publisher streams additional verification passes | Preserve format and integrity; test large values, checked counts and policy fence |
| `volume.Capacity` | Fstatfs available blocks/inodes, checked/saturated multiplication | Preserve; not a theoretical file-size detector |

`Reconciler.handle` retries every error; scan commit reschedules unowned entries; parent completion tests all descendant work. These combine to retain all 56 unowned oversized retries and nine parents. The old documented 4 GiB feature limit was real; retrying permanent policy failures and blocking independent work are separate defects.

Logger `safeFields` rejects runtime classes (`storage_identity`, `storage_io`, `dependency_or_internal`, scheduler `item`/`dependency`), drops `retry_in`, and defaults absent components to `other`. Suppression buckets are only component/severity and hourly summaries contain only counts. Recovery strings lack `event=recovered`. Scheduler `recordFailure` replaces the waiting cause with nil; degraded snapshots then invent `dependency_or_internal`. These defects obscure rather than explain the cap.

Inspected tests include transfer checksum/resume contracts, staging capacity and reclaim tests, admission single-request and cancellation tests, audit cursor/repair tests, publisher replay/reclaim tests, frozen schema-9 fixtures and success-storage tests, scheduler and Linux guarded-storage tests, logger safety tests and public status/upgrade/behavior documentation. Existing tests do not establish real >4 GiB end-to-end support.

## Goals / Non-Goals

**Goals:** default incident-sized transfer and both audit types; bounded working memory and cancellation; truthful partial operation; safe 0.0.1 upgrade; each ignored filename obtainable despite bounded logs.

**Non-goals:** root privileges, filesystem-maximum guessing, routine sparse/large capability probes, new user object-size tuning, a new arbitrary cap, automatic repeated probes, remote mutation, encryption/exclusion merging, deletion-policy relaxation, general repair/migration framework, changes to workflow tooling, benchmarks presented as device certification.

## Decisions

### D1. One small capability contract and explicit precedence

Add `internal/largefile` as an internal policy/error package, not a new product capability. Threshold `RestrictedAboveBytes = int64(4294967296)`. A snapshot contains mode, generation, reason, activated timestamp and optional applicable limit. Typed evidence carries **only** operation enum, origin enum, errno enum, requested size/knownness, attempted end offset, observed limit and policy generation; never raw external strings or credentials.

`Classify(error) Outcome` walks **all** unwrap branches, including `Unwrap() []error`, with bounded traversal and cycle protection. Unknown/truncated traversal is not positive capability evidence. Precedence:

1. Identity, corrupt/unsupported state, invalid checkpoint ownership, permission, EIO/EROFS/ENODEV/ESTALE and other existing serious storage-session errors: preserve fail-closed handling.
2. ENOSPC, EDQUOT, storage-session recovery markers and admission pressure: capacity/recovery outcome, **not restriction**. If joined with candidate EFBIG, no item-only return consumes them.
3. Cancellation: retain cancellation and all serious evidence; never use shutdown as capability evidence.
4. Confirmed local payload capability failure: restriction outcome only after successful durable recording.
5. Network/auth/TLS/throttle/checksum/framing/version/configuration/internal: retain appropriate retry or safe item failure; no capability inference.

Qualifying evidence is (a) EFBIG from actual guarded staging payload create/grow/write/truncate where attempted file end is above 4 GiB, with its exact attempted range, or (b) a finite positive Linux soft `RLIMIT_FSIZE` which is less than the known intended >4 GiB size, before writing. Local sync/close-only EFBIG is ambiguous unless the operation retains applicable payload extent evidence. A bare EFBIG, unknown error origin, generic HTTP 413/500, string containing “too large”, or merely a large object is insufficient. No remote-server limitation is generalized across the enrolled source without an explicit future protocol evidence contract. Read the current process limit without raising it, signaling, shelling out or probing the disk; infinity is not converted unsafely to int64.

Finite limits below 4 GiB are separately exposed as an actual process constraint: restricted threshold does not promise every smaller object is feasible. Zero/invalid limits are configuration/storage failures, not proof that all objects above 4 GiB alone are unsupported. The old application cap is never capability evidence.

Alternative rejected: use errors.Is(EFBIG) alone or infer from statfs free space/type. Both misclassify scope, joined failures and filesystem capabilities.

### D2. Durable state, generation and lifecycle

Schema 11 adds:

- `large_file_policy`: required singleton, mode (`normal`/`restricted`), positive generation, finite reason (`none`, `local_efbig`, `process_file_size_limit`), nullable activation ns, nullable applicable int64 limit, and nullable bounded classification/requeue cursor/flags. Normal has no activation/reason; generation advances on activation/clear. Include nonnegative `ignored_count`, `ignored_known_bytes`, `ignored_unknown_count`, boolean `bytes_overflow`/`aggregate_recompute_pending`, bounded recompute cursor and checked accumulator, positive `ignored_revision` and diagnostic sequence. Identity comes from the already validated repository identity, not process-global config. Increment ignored_revision on every meaningful list change, independently of policy generation; fail explicitly on generation/sequence exhaustion rather than wrapping.
- `ignored_large_files`: one current row per source-relative path, policy generation, remote observation identity (remote ID, validator, metadata signature), nullable exact size, nonnegative lower-bound size, finite reason, first/last meaningful observation time, trigger/policy distinction. An unchanged poll does not create a transition. Known sizes are exact; streaming bounds never masquerade as exact.
- `large_file_diagnostics`: durable transition outbox with monotonic event ID, observation identity, bounded path/size/evidence fields and chunk delivery cursor. Include tombstones needed to finish pending delivery after rename/removal; do not keep an unbounded acknowledged event history. Use strict types/CHECKs/indexes and validated read-back, including singleton consistency.

Keep existing work-state numeric values and encryption/exclusion semantics. Ignored rows are **not runnable work**. Retire matching content work atomically when recording an ignore; active scans/retries must compare observation/version and generation so they cannot erase newer work. On activation, immediately fence oversized dispatch; classify already-known pending oversized work by indexed pages (128 rows), using generation/cursor state so restart resumes. Status totals count committed ignored rows while classification is pending, not a claimed complete census of not-yet-classified observations. Eligibility immediately excludes known oversized dispatch and pending classification blocks completion. Never load the full ignored set.

State transitions:

```text
normal + qualifying evidence -> restricted(generation+1)
restricted + known size > 4 GiB -> durable ignored observation, no body/reservation
restricted + unknown size -> bounded stream; threshold crossing -> ignored(lower bound)
ignored + changed version still oversized -> update evidence/log transition, stay ignored
ignored + same version/metadata unknown again -> stay ignored using streaming evidence
ignored + changed unknown version -> eligible bounded attempt (can cross once for this version)
ignored + size <= threshold / directory type -> clear ignore, ordinary eligible work
ignored + validated rename -> independently classify new name, ordinary absence policy for old
restricted + explicit clear -> normal(generation+1), bounded requeue pending
normal + requeue page -> fresh eligible observations/work; complete cursor when drained
```

For unknown versions without strong validators, use the full validated metadata signature as best available observation identity; do not claim same-signature equality is content proof. Periodic metadata enumeration continues, but no periodic unchanged body probe is scheduled solely to challenge restriction. Operator clear is the escape hatch if metadata cannot reveal a shrink.

Do not delete ignored evidence on an incomplete listing. A complete listing may mark a path absent, remove its current ignored count and feed the **existing** independent absence confirmation policy. Preserve owned local content until that policy and sole publisher permit removal. Present-but-ignored is always presence, not absence.

Publication/activation serialization uses one shared policy gate: verification/hashing outside the gate; immediately before creating a new durable publication intent, take the read side and recheck generation/eligibility while creating the intent. Activation/clear takes the write side around the policy transaction. Publisher retains its own sole-mutator lock; define one lock order (publisher lock, policy gate, repository transaction), and never acquire the publisher lock from activation. Existing committed intents finish/replay even if policy later changes; skipping is not authority to abandon an intent or roll back acknowledged publication. New oversized intents after activation are rejected as typed policy outcomes, never generic publisher corruption.

Before activation/ignore finishes, cancel and join affected live oversized transfer attempts at the buffer boundary; retain resumable owned checkpoints or safely discard exact owned artifacts only after handles close. Existing intents and old local files survive. A failure persisting activation/ignore remains a real error; do not log or return a successful ignore.

### D3. Discovery, parent checks and deletion evidence

Scan commit classifies current validated observations atomically with entry/work changes. An unchanged unowned ignored entry must not recreate content work on every listing. Encryption wins its existing exclusion path; do not relabel encrypted content as size-ignored. Existing owned digest remains evidence of the **published** bytes even if remote replacement metadata changes.

Split “runnable/eligible descendant work” from “complete content coverage”. Parent checks can finish stable enumeration after eligible descendants drain, even with ignored descendants. However, they cannot mark mirror/content coverage complete. Maintain complete listing evidence for ordinary unrelated absence candidates; explicitly ensure ignored present paths are never absence candidates. Inaccessible/partial scopes retain existing fail-closed invalidation. Do not broaden deletion authorization to account for skipped bodies.

Restriction is an orthogonal operational mode, not a controller dependency failure. Reconciler returns a typed restricted-partial result only after eligible work is drained; mixed genuine errors retain their priority. The scheduler handles restricted-only results as successful **eligible** passes, without disabling hints/polls/full scans, starting a storage recovery session, or updating full-success history.

### D4. Size-independent resources and fair service

Use rolling reservations rather than a single lifetime weighted reservation for the entire object:

1. Keep existing worker/request/socket/descriptor/memory/rate pools and inode reserves. Resource `StagingByte` becomes a bounded **unmaterialized window** pool: at most 8 MiB per active artifact, aggregate derived from workers × window with checked multiplication. This is not a total file size. A one-worker file can repeatedly advance through windows.
2. A known remaining size can be preflighted against current free capacity plus recovery headroom, but is not an exclusive whole-file claim or promise of later space. Acquire only the next window; unknown streams use the same path. Actual ENOSPC/quota can still occur.
3. Under the staging accounting mutex, subtract recovery bytes/inodes and all outstanding **unmaterialized** capacity claims before admitting a window. Existing prefixes, published old versions and retired files are already reflected in Fstatfs; never add them again as new reservations. Keep the old replacement until new publication is durable.
4. Written bytes stay conservatively reserved until a checked sync/checkpoint barrier and a new capacity sample; retire that claim before acquiring another window. Transfer must perform this barrier every window for **all** streams, including unknown-length/weak-validator streams; storing a durable prefix does not make it eligible for resume without the existing strong version/known-size proof. This avoids unbounded self-acquisition/deadlock and double release. Bound internal pending accounting to one window per artifact plus a fixed inode token; replace `releasePermits []func()` so unknown streams do not accumulate one closure per write.
5. Resume validates ownership/digest/tail exactly as today, accounts the materialized prefix through actual capacity and reserves only the next suffix window. Growth and offset additions use subtraction-based bounds. Final fully checkpointed resume needs no nonnil byte reservation.

Transient admission pressure returns a typed deferred item outcome rather than parking all reconciler workers holding other scarce permits. No lifetime large waiter sits ahead of small windows in a weighted semaphore.

#### D4a. Discovery notification is independent of payload progress

The current `runPass` calls `opts.Run` synchronously, `Reconciler.Run` blocks on
results when full and resource admission shares metadata/data at Requests=1.
An indexed queue query or callback alone cannot discover a **new remote** small
change. Do not add a second network slot or concurrently call `Run`.

Add a session-scoped coalescing discovery mailbox owned by the reconciler:
`RequestDiscovery(full bool)` is nonblocking, records monotonic requested epoch
and an ORed full-scan bit, and signals a capacity-one wake channel. Its only
cross-goroutine mutation is those mutex/atomic-protected fields. Reconciler.Run
owns work selection, active attempts and metadata barriers under its existing
single-run ownership; a wake cannot call repository/network work itself.

In serve, the controller starts **one** `Run` goroutine per pass and awaits its
buffered result while still selecting hints, mandatory poll and full-enumeration
ticks, status and cancellation. During an active healthy pass, hint/poll/full
events call RequestDiscovery (full bit for full ticks), not another pass, probe,
full-scan SQL call or new request. During recovery keep existing backoff/coalescing
semantics; hints cannot bypass retry delay. The controller cancels and joins the
single active Run before closing/replacing storage or returning. Probe/credential
transport replacement remains serialized outside an active Run.

For sync-once, use the same mailbox with a run-scoped one-minute discovery ticker
(injected clock in tests), stopped/joined on return. This permits rediscovery
during a long one-shot body without making an idle one-shot wait for future work.
Serve uses the controller's ticker, not a duplicate internal timer. Push may
accelerate discovery, but the ticker works with no push.

#### D4b. Preempt, release, then discover through the same slot

Reconciler's dispatch loop must select results, ctx cancellation and mailbox wake
even at full worker occupancy. Track at most workers active content attempts
(entry observation, monotonic start order, attempted progress, cancel cause).
Transfer exposes a thread-safe attempt handle/cancelable context and typed
`ErrYielded`; `YieldRequested` may be a convenience flag, **not** the wake path.
Use a distinct discovery-yield cancellation cause, not session/shutdown cancel.
Queued smaller eligible work can trigger the same path without a remote event.

On a pending discovery epoch, stop new content dispatch and enter a metadata
barrier. If all workers or the shared request slot are occupied, cancel enough
active content attempts to admit metadata: at Requests=1 cancel all potentially
holding/awaiting that shared slot; otherwise one oldest/largest content attempt
suffices when workers are full. Their cancellation covers admission/limiter waits
and uses `context.AfterFunc` (or equivalent registered cancellation hook) to close
the current response body even when `Read` never returns. Body registration vs
cancel is synchronized, including canceled-before-headers; close is idempotent
and cleanup stops/joins hooks before returning. Real and fake clients implement
the same cancellation/close contract.

Wait for the yielded attempt results, checked body/artifact cleanup and permit
release **before** starting metadata with the freed worker/request; never perform
network work in the notification goroutine. An uncancelable unrelated metadata
operation must finish normally; no ceiling is exceeded to get around it. Stage
cleanup uses existing bounded checkpoint policy and retains serious joined
errors. Policy activation similarly cancels/joins affected attempts before it
acknowledges successful ignore.

Seed root incremental discovery (or durable full-scan request for full bit) once
per captured epoch. Complete the resulting bounded-page directory traversal
needed to expose changed descendants before redispatching preempted large
content, retaining existing complete-listing/absence proof and durable scan
cursors. Do not hold a full-tree in-memory cohort. Serve newly observed smaller
eligible content via indexed size/aging selection before resuming the yielded
larger observation. Equal work rotates; multiple hints coalesce and do not
repeatedly cancel within the same discovery epoch. Events during traversal
remain pending for a subsequent epoch, not lost. A metadata failure keeps
appropriate retry/deletion invalidation; it is not a successful yield cycle.

A strong/version-bound known-size checkpoint is retained/resumed; weak/unknown
content safely restarts. Yield leaves attempts and service recovery unchanged,
does not publish partial bytes, and cannot immediately select the same large
item before metadata and the smaller cohort. A poll with no changed metadata
may resume the large item once traversal finishes.

#### D4c. Acceptance and trade-off

Tests must begin the large GET with no smaller work queued, change a fake remote
directory **after** the body blocks, deliver a hint or injected poll (separate
cases, including sync-once), and observe body close/join→metadata→small
GET/publication→large resume/restart, with simultaneous workers/requests ≤1.
No manual YieldRequested toggle substitutes for this whole route. Also assert
deep changed descendants, unchanged polls, coalescing/full-scan delivery, metadata
failure, weak-validator restart, shutdown and serious cleanup error precedence.

Latency starts at the next discovery event (at most the existing one-minute poll
interval absent push), then cancelable body/admission/limiter wake and bounded
checkpoint/traversal time; after smaller work is observed, next chunk is ≤256 KiB.
It is not a sub-minute arrival promise or a promise against hung kernel calls.
Unlike the rejected plan, metadata discovery itself may preempt once per epoch
because no extra request is allowed. Repeated polls/churn may retransmit or delay
nonresumable large content; document this cost, never suppress mandatory discovery
or invent resumability/capability evidence to hide it.

Arithmetic audit covers remaining+1 reads (only add after min with buffer bound), offset+checkpoint cadence (use distance since checkpoint), range end/total, count accumulation, SQLite size typing, reservation sums and Fstatfs uint64→int64 conversion. MaxInt64 is a representational boundary, not a practical support promise; detect additional bytes without computing MaxInt64+1. Invalid/overflowing metadata never triggers restriction.

### D5. Audit, publishing and reclamation

Local/remote audit hashReader supports checked int64 counts with 256 KiB buffers. Known lengths validate EOF/framing without unsafe size+1. Unknown remote audits stop on representational bounds; existing cancellation and audit bandwidth prioritization remain. On restriction, skip remote payloads known oversized and stop unknown payloads crossing the threshold; advance the audit cursor with a miss, not a successful coverage claim. Unowned ignored entries also force aggregate content coverage incomplete even though they are not auditable owned bytes.

Local scrubs of previously published large files remain allowed: a write-size capability failure does not imply reads are impossible. Compare their retained published digest and actual stable local stat, not ignored replacement size as though it describes local bytes. Suppress only policy-ineligible repair **dispatch**, not durable integrity evidence. Retain audit repair marker/ignored relation until shrink, clear, removal or a valid new publication resolves it. Serious local errors propagate rather than being swallowed as size-policy misses.

Publisher keeps its streaming digest checks, durable intents/barriers, replay-first startup and old-or-new visibility. No policy adds an adoption shortcut or bypasses verification. Additional publisher verification passes cost I/O/time proportional to size; memory remains constant.

Rename maintenance `stagingMaxBytes` to express a 4 GiB batch target. All three reclaimers (orphan, abandoned checkpoint, completed retirement) may process **one** independently owned eligible object larger than the remaining byte target only when nothing has been reclaimed in that batch; then end the batch and persist cursor after namespace sync. Preserve entry/inode caps, age, live-owner protection and intent proof. Counters are checked/saturated with explicit over-target meaning, not arithmetic wrap. Do not chunk-delete a live file or remove unknown names. Hashing a retired object may take long; it remains cancelable, and resumable cursor replay must be safe.

### D6. Status and completion contract

Add these finite fields to the shared live/offline/one-shot snapshot (normal status remains under the existing 16 KiB response limit):

| Field | Values / meaning |
| --- | --- |
| `file_mode` | `normal`, `restricted`; null only when current policy cannot safely be read |
| `large_file_restriction_reason` | `none`, `local_efbig`, `process_file_size_limit`; null if unavailable |
| `large_file_restriction_since` | RFC3339 UTC or null; not reset on restart |
| `large_file_threshold_bytes` | 4294967296 in restricted mode; null in normal/unavailable mode |
| `large_file_applicable_limit_bytes` | finite process/evidenced actual limit or null; separate from policy threshold |
| `ignored_large_file_count` | current ignored observations, not historical events |
| `ignored_large_file_known_bytes` | exact known sizes summed, saturating at MaxInt64 |
| `ignored_large_file_unknown_size_count` | observations with only lower-bound evidence |
| `ignored_large_file_bytes_overflow` | explicit saturation flag; no wrap or SQL SUM overflow |
| `eligible_work_state` | `pending`, `complete`, `unknown`; includes future due eligible work, active classification/requeue, intents, holds and eligible audit repairs |
| `large_file_requeue_pending` | bounded recovery cursor has unfinished work |
| `ignored_diagnostics_pending` | outbox has undelivered records/chunks |

Use the foundation's maintained, transactionally validated singleton aggregate columns; no SQLite SUM or full table scan for every live request. Foundation T02 fixes exact DDL, T03 checked deltas and T07 bounded recomputation/pages. Unknown-size lower bounds are excluded from exact known-byte sum. Saturated removals retain MaxInt64/overflow=true until recomputation publishes against unchanged ignored_revision; concurrent changes restart it.

`unresolved_durable_work` remains true for ignored rows, pending classification/requeue, ordinary saved work and integrity repairs. `eligible_work_state=complete` does **not** mean full synchronization. Restricted-only idle: readiness `ready`, progress `idle`, retry_reason `none`, blocked_reason `none`, reconciliation_coverage `incomplete` if ignores remain, combined content audit coverage `incomplete`. Per-kind local audit can still be current. Restriction active with no ignored objects does not alone block a genuine full success. Other outages independently produce degraded/unavailable with their true reason. Offline retains `not_running` and existing readiness interpretation; durable policy/count/eligibility/coverage agree, without probing remote capability.

Add ignored rows and classification/requeue blockers to `RecordReconciliationSuccess`'s **same transaction**. Restricted-partial result bypasses success recording rather than converting false/nil to scheduler failure. Existing uncertain-write publication fence/latch, checked close and replacement-session recovery remain unchanged. Age continues from previous success or null, never resets on partial progress.

`sync-once` drains currently due eligible work, performs its existing bounded audits, returns exit 3 with a bounded partial-mode summary when ignored/pending work exists, and returns 0 only under the existing complete reconciliation contract. `status` exit 0 still means query success, not completeness. No filename array in normal status.

### D7. Diagnostics, complete access and recovery CLI

Use shared diagnostics enums/constants and typed attributes across runtime/controller/push/audit/maintenance:

- component: existing names plus `reconcile`, `transfer`, `audit`, `maintenance`, `publisher`; all call sites supply one.
- class: `none`, `network`, `authentication`, `tls`, `storage`, `configuration`, `policy`, `internal`, `canceled`; outcome is separate `item`/`dependency`/`restricted`/`yielded`, not misused as class.
- finite reason: `storage_identity`, `storage_io`, `capacity`, `large_file_capability`, `large_file_ignored`, `network_unavailable`, `throttled`, `authentication`, `tls`, `checksum`, `remote_version`, `protocol`, `admission`, `canceled`, `internal`, `none`.
- retry is canonical `retry_after`; recovery is `event=recovered` with matching reason/operation identity.
- operation: bounded allowlist (`poll`, `full_scan`, `transfer`, `publish`, `local_audit`, `remote_audit`, `maintenance`, `status`, `push`, `policy`).

Suppression key is fixed component × level × reason × operation (array or bounded enum map). Summaries include class/reason/operation, first/last time, suppressed count, retry_after and stable safe message. They contain no arbitrary error strings. Distinct reasons/operations do not suppress one another; matching recovery clears only matching bucket. Outbox per-file transitions bypass “persistent failure” bucket suppression, but still obey byte/rate/queue budgets. Reserve delivery capacity for unrelated failures and recovery so ignored diagnostics cannot monopolize logs.

Outbox delivery reads at most one bounded page per tick. New records use error level and `ignored_file` event, include `event_id`, policy generation, `trigger` boolean, finite reason/operation/errno, `path_encoding`, path chunk, chunk index/count, exact `size_bytes` or null and explicit lower bound when unknown. Trigger evidence differs from subsequent `restricted_policy` skips. Exact bytes are decimal integer, not rounded GiB.

Path is a typed **validated source-relative name**, never URL/error text; JSON escapes controls, quotes and line breaks, preserving spaces and Unicode. Do not run generic secret-assignment/URL regex redaction over this trusted structural field: `password=notes.txt` and `token folder` are valid names. Do not log source URLs, account secrets, headers or payload. Losslessly encode non-UTF-8 path bytes as base64 with an explicit encoding if they reach the existing path boundary. Full paths up to the existing 4096-byte bound can exceed record size after escaping: chunk on byte-safe encoding boundaries to keep each **encoded record ≤2048 bytes**, including envelope, with stable event ID and ordered indexes. No silent truncation. CLI returns full bounded path, not chunks.

The logging handler must expose a narrow delivery-ack surface for these typed records. Mark chunk delivered only after complete sink write succeeds, not after enqueue/token consumption; rejection leaves durable cursor unchanged. Retry with bounded pacing, not busy waiting. Crash between sink write and cursor commit can duplicate a chunk; event ID/index makes this explicit. Sink failures remain observable. Shutdown never waits indefinitely for logging.

There is no guarantee an external log collector retains every accepted record. Authoritative current ignored rows plus pending outbox form the recovery surface. Acknowledged historical transitions are pruned; this is not a historical event archive. Pending removed/renamed transitions retain enough identity until delivery. Durable backlog uses disk proportional to undelivered transitions, not RAM; repeated same-observation polls add nothing. Finite storage cannot promise infinite history during infinite sink failure: expose pending diagnostics and real persistence/capacity errors; never silently acknowledge/drop an ignored observation or sacrifice storage recovery reserves.

Commands:

- `ncsync ignored-files [--config PATH] [--limit N] [--cursor OPAQUE]`: bounded JSON page (default 32, max 128; ≤1 MiB, ending the page earlier when encoded byte capacity is reached), complete source-relative names, size-known/lower-bound, version evidence fingerprint (not unrestricted metadata), reason, timestamps, policy generation, `next_cursor`, `complete` and snapshot revision. Live private endpoint preferred; stopped inspection uses existing guarded read-only path. No remote requests or upgrade. Cursor is bounded, validated and allocation/generation/revision-bound; changing dataset returns an explicit restart-required page/error, not a falsely complete mixed snapshot. Each page includes total/overflow semantics matching status. Iteration on a stable revision obtains the whole list. Do not embed credentials or absolute host paths in cursors.
- `ncsync retry-large-files [--config PATH]`: **stopped service only**, exclusive guarded writer; validate identity/schema, normal journal recovery and replay before mutation. Commit normal generation plus requeue cursor, then process bounded pages of ignored rows comparing current observation. It may return pending progress for next serve/sync-once; exit 0 means reset committed, not capability proven or sync complete. Refuse a live writer, do not edit via live socket. A second invocation while normal/requeue pending is idempotent; never reset progress. A new genuine failure reactivates restriction and supersedes old requeue generation safely.

No automatic capability probing. Explicit clear is preferred to exponential background challenges because the largest incident file is expensive and operators may have fixed a mount/process limit. A successful sparse truncate would not prove actual allocation or audit behavior.

### D8. Migration and deployment

Freeze exact schema-9 DDL from the deployed revision and exact current schema-10 DDL independently of new schema builders. Preserve application ID, strict object definitions/index validation and identity checks before any write. Direct 9→11 creates success-unknown and policy-normal; 10→11 preserves success. Additive schema changes only; old work numeric values, checkpoint and intent formats stay valid. No mass work/entry rewrite in the migration transaction. Index construction over new empty tables is bounded.

After migration, old cap retries run normally even if attempts/due times are nonzero (honor existing bounded cooldown, at most five minutes); polling can make them due via ordinary fresh observation. Do not reset enrollment, all work or all owned bits, and do not redownload unchanged healthy content. Open validates policy singleton, enum/type/bound constraints, outbox/cursor relationships and absence of impossible normal/restricted field combinations. SQL/VFS/commit/close failures preserve identity and fail safely; read-only inspection never mutates/replays journals.

Operator upgrade: cleanly stop 0.0.1, take a coherent backup of the **whole allocation** plus protected config/secret by the operator's existing safe procedure, retain old image digest, launch new version against the same allocation as UID/GID 1000:1000. Observe normal eligibility and progress, then verify status/ignored pages and audits. No re-enrollment, state deletion, SQL repair or forced full redownload. Interrupted upgrades reopen as valid 9/10 or complete 11 after normal recovery. Unknown future schemas and malformed exact prior schemas refuse before mutation. Old binaries refuse schema 11; downgrade requires stopping, preserving current evidence and restoring the whole pre-upgrade backup, with explicit loss of post-backup progress. Never downgrade just the database beside newer mirror content.

## Acceptance matrix and evidence strategy

All rows below are required assertions, not tests claimed run during planning. Task commands run whole focused packages (no nonexistent test-name filters). New tests use the indicated production seams; fake digests are not evidence of real incident-sized SHA-256.

| ID | Cases | Measurable acceptance / category |
| --- | --- | --- |
| A1 | 4294967295, 4294967296, 4294967297, 41690460664 | Normal policy admits all valid sizes; restricted policy skips only last two; staging/resume/publisher retain exact int64 sizes. Host-unit metadata/fakes; Linux sparse stat/offset checks |
| A2 | MaxInt64, malformed/negative/overflow metadata, range totals and size+1 EOF | No overflow, accidental allocation proportional to size, restriction inference or publication of invalid bytes. Host-unit DAV/transfer/resource/state |
| A3 | Large Content-Length/ranges/offsets, ignored range, changed ETag, bad checkpoint prefix, checksum mismatch | Correct request bounds and safe discard/restart; no invalid publication; short-byte checksum fixtures exercise actual hash. Host-unit transfer/DAV/staging |
| A4 | Unknown streams crossing threshold, unknown→known header | Normal mode continues beyond 4 GiB arithmetic boundary; restricted mode stops at first over-threshold byte, records lower bound or exact framed size, no immediate retry of same observation. Synthetic positioned counters with production count helper plus small real stream for hash |
| A5 | Concurrent windows, resume prefix, old replacement, inode/recovery floor, single worker, quota/full disk | At most one 8 MiB window per artifact, bounded permit state, no double count/leak/deadlock, no host-incapability inference; restore capacity resumes work. Host-unit + Linux-storage |
| A6 | Remote small change **after** blocked large GET starts, one worker **and** shared request, no prequeued small work; push/poll/one-shot/full scan, deep descendant, weak validator | Independent mailbox wake closes/joins body then frees the sole slot for metadata; discovers/publishes small cohort before large resume/restart; max concurrent requests/workers=1, attempts unchanged, old content retained. Shutdown joins run/hook; metadata and serious cleanup failures retain identity. Host-unit integrated fake remote + real production scheduler/reconciler/transfer adapters |
| A7 | EFBIG applicable/nonapplicable, finite/infinite rlimit, joined EIO/ENOSPC/cancel, HTTP/auth/throttle | Only positive contextual evidence activates; all unwrap branches considered, severe identity preserved; exactly one activation per generation. Host-unit + Linux subprocess rlimit regression |
| A8 | Incident-shaped 56+9 queue, new small changes, restart, push/full enumeration | Ignored rows cease runnable retry; eligible work drains, no restricted-only service recovery/probe loop; new small changes publish without clearing mode. Host-unit + Linux-storage + Compose |
| A9 | Shrink, exact threshold, rename, removal, version/type changes, encrypted scopes | Correct atomic reclassification, parent progress, presence/deletion proof, old local retention, no encrypted/size policy conflation. Host-unit state/reconcile + Linux-storage |
| A10 | Generation activation vs publication, replay, restart, clear interrupted across pages | No new oversized intent after activation fence; committed intent finishes safely; repeated clear/requeue idempotent, source-scoped, no full-list download. Host-unit state/publisher + Linux-storage |
| A11 | Local and remote audit >4 GiB, prior local bytes with ignored replacement, drift | No normal size-cap miss; restricted remote skips are misses, eligible/local audits continue; repair markers survive without retry storm; coverage never falsely current. Host-unit arithmetic plus realistic full hash |
| A12 | Orphan/checkpoint/retired > batch budget, cancel/wrap/restart/live owner | One oversized eligible object eventually reclaimed; active/unknown/unfinished retained; namespace barrier before cursor. Host-unit + Linux-storage |
| A13 | Correct class/component/retry/recovered, concurrent distinct failures | No known class maps to other, retry_after survives, matching recovery only, summaries contain finite actionable identity. Host-unit logger/runtime |
| A14 | Thousands of ignored paths, queue/rate exhaustion, restart, sink partial write, 4096-byte Unicode/control/secret-looking names | All current names/sizes recoverable by pages; error record chunks ≤2048 encoded bytes, no injection/secrets/path-redaction loss; cursor ack only after sink success, at-least-once duplicates identifiable. Host-unit + Linux-storage |
| A15 | Normal/restricted-only idle/mixed outage, all views, success transaction race, unavailable read | Status ≤16 KiB; eligible complete distinct from global coverage, ignored aggregates correct incl unknown/overflow; partial exit 3, historical age unchanged, existing uncertainty latch retained. Host-unit + Linux-storage |
| A16 | Frozen 9/10 fixtures, pending retries/checkpoints/intents, interrupted migration/VFS failures, malformed identity/schema, old reader | Exact content/state preservation, valid prior-or-11 atomic outcome, refusal without mutation and byte-identical prior-schema inspection; rollback procedure whole-allocation only. Host-unit + Linux-storage |
| A17 | Real 41690460664 bytes on disposable Linux ARM64/container ext4, UID/GID 1000 | Full stream, independent checksum/local+remote audit, interrupt/resume/replay, smaller-file latency and peak RSS/container memory recorded; 256 MiB profile does not OOM. Separate realistic verification, not host unit/ordinary Compose |

Ordinary suite must not read/hash 40 GiB just to test an int64 branch. Extract production arithmetic/read-bound helpers and exercise counters initialized around boundaries; fake storage supplies large stat/offset/capacity but stores bounded payload. Synthetic “jumping” readers must not pretend that `Read` returned bytes it did not supply. Sparse files test stat/seek/truncate at real offsets, not full-byte integrity. Real full hashing is A17. A17 procedure requires enough space for the large object plus old replacement, staging, source fixture, backup if used and recovery reserve; do not assume a sparse fixture's logical size represents actual required free space.

Compose adds bounded fixture-only DAV metadata/failure simulation for an oversized observation, while actual small files still use disposable Nextcloud. Count oversized GET attempts and fail on repeat. Seed/activate restriction through the foundation's test-only harness calling the real repository/policy boundary while stopped, not manual SQL or a production fault-injection flag. Report that metadata simulation is **not** A17. The canonical engineering section now includes the six-step order with step 4 explicitly planned/not implemented. T19 owns runner delivery. After inspecting that coverage, the **primary only** updates step 4's factual evidence marker before T20/final checks, refreshes dependency plan/review and reconciles T19/T20 as tasks.md directs. All OpenSpec paths are helper-reserved from workers; no task authorizes that edit. Archive merges the engineering delta without inventing another ordered list. The realistic ARM64 procedure (written in T20) is not a prerequisite for routine unit tests but is required before claiming actual incident-sized target validation.

## Risks / Trade-offs

- [Rolling capacity is not a quota] → recheck windows, preserve reserves, report real ENOSPC/EDQUOT; other writers can still exhaust space.
- [Weak-validator large transfers may retransmit after fairness yield] → preempt only for real smaller work, checkpoint strong versions, document reduced assurance; never fabricate resumability.
- [Long kernel operations cannot be interrupted by Go context] → bounded buffers, cancelable transport, existing shutdown policy; no universal power-loss/hung-kernel guarantee.
- [Outbox backlog under persistent sink failure uses disk] → bounded RAM/pages, prune acknowledged records, expose backlog, preserve recovery reserve; infinite failure cannot promise infinite retained history.
- [Exact schema compatibility is strict] → frozen deployed/current fixtures and injected rollback failures; reject uncertainty instead of rebuilding.
- [Status additions break strict external decoders] → release-note additive fields and new enums; no separately versioned public API promised.
- [Large audits and publisher verification cost hours/I/O] → unchanged background priority and configured bandwidth; do not equate completion with a throughput guarantee.

## Documentation and release notes

Canonical updates: behavior (remove old default 4 GiB cap, describe restriction), status reference (fields/coverage/age), CLI reference (pagination/clear/exit codes), troubleshooting (symptom→reason→safe next step), operations (9/10→11 backup/rollback and stopped recovery), configuration (resources vs actual process/storage limits; no opt-in), index (large-file eligibility and encryption separate), developer guide (monitoring and operator lifecycle). Add a focused release-note page under `docs/` and link it from upgrade guidance; keep README minimal. Record A17 procedure/evidence limits without claiming the reported Pi was newly tested.

## Decisions requiring approval

No unresolved design choices are deferred to implementation. Review is requested for the explicit stopped-service recovery command, durable schema-11 boundary, partial exit-3 semantics, local-only qualifying capability evidence, rolling-capacity trade-off and fair-yield retransmission policy. Selecting this plan does not approve implementation; the next phase is review.
