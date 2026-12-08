# Design

## Context

See proposal.md for the motivation and approved metric semantics.

Inspected implementation:

- `cmd/ncsync/loop.go` serializes reconciliation, one-minute polls and 24-hour
  full-scan scheduling. Its synchronous Run callback prevents the scheduler from
  consuming hints during a long pass. Failed passes suppress hint consumption
  until retry. Capacity-one hint/status channels are intentionally lossy.
- `internal/push/listener.go` receives `notify_file` independently, emits a hint
  after authentication and tracks readiness atomically. Recording the timestamp
  only when the scheduler consumes a hint would therefore be late and racy.
- `cmd/ncsync/runtime.go` serves a cached live snapshot; offline status opens an
  existing repository read-only under writer exclusion. Current queue-derived
  coverage is not sufficient to establish a successful remote observation.
- `internal/state/repository.go` owns schema 9, an identity-bound, single-
  connection SQLite repository and checked transactions. There is no generic
  metadata store or supported migration path. The fixed schema validation makes
  a new explicit version preferable to silently adding unversioned state.
- Audits are independent: runtime batches are 2–16 entries each minute, yield
  to reconciliation, and normally become due again 30 days after completion.
  `QueueAuditRepair` puts detected damage back into ordinary work.
- Existing host tests cover scheduler retry; `cmd/ncsync/storage_linux_test.go`
  supplies real guard/repository reopen and live/offline status coverage.

## Goals / Non-Goals

Goals: a single additive JSON metric, durable uncertainty across restarts,
race-safe push invalidation, inexpensive status reads, clear beginner guidance,
and small focused tests using existing fixtures.

Non-goals: changing reconciliation/audit algorithms or intervals; a remote
snapshot guarantee; a new health aggregate, metric endpoint, configuration knob,
event journal, monitoring service, general migration framework or dependency.

## Decisions

### 1. A tiny durable record plus a runtime confirmation tracker

Add a singleton `sync_confirmation` table in schema 10 with a positive Unix-
nanosecond anchor and a pending/unconfirmed flag. Fresh creation initializes
pending state at repository initialization time. Successful complete
reconciliation stores its completion timestamp and clears pending state;
invalidation sets pending state while preserving an already-uncertain anchor.

Use a dedicated state file such as `internal/state/sync_confirmation.go` and a
small runtime tracker in `cmd/ncsync/sync_confirmation.go`. Keep repository
methods outside the reconciler's large Repository interface so existing
reconciliation fakes do not need new methods. Inject clock and the small
persistence interface for deterministic host tests.

The tracker owns a mutex, the cached record, push-connected/confirmation
eligibility, a session-local atomic arrival sequence, a mutex-protected settled
sequence and any sticky persistence failure. It is created before listeners
and status serving. Restart always
starts ineligible for zero, even when the durable record says the previous
session completed: use the saved completion anchor through downtime. Never
persist or trust "WebSocket still connected" across processes.

The singleton is independent of per-file maintenance. No per-entry metric
timestamps or history scans are needed.

Alternative: deriving age from scan/audit timestamps fails to represent a push
received during an active pass and cannot preserve the first uncertainty event.

### 2. Precisely defined transitions

| Event | Anchor / eligibility |
| --- | --- |
| Fresh repository or schema-9 upgrade | Initialization time; pending; no zero |
| Process reopen | Retain saved anchor; no zero until this process confirms |
| Push invalidates live zero | Register arrival before waiting for the tracker lock; save receipt time once; pending |
| Push while already aging | Register arrival; keep the older anchor without repeated durable writes |
| Observed disconnect, failed dependency/reconciliation, cancellation or known repair | Withdraw live-zero eligibility; from live zero use detection time, otherwise keep the older anchor; preserve first uncertainty |
| Reconnection | Update connectivity and generation, but do not reset age; existing authentication hint requests reconciliation |
| Complete, successful pass with unchanged, fully settled arrival sequence | Commit completion anchor; zero eligible only with continuously connected authenticated push |
| Complete pass without push | Commit completion anchor; remain aging between polls |
| New event during pass, incomplete coverage, failed save or probe-only success | No renewal of confirmation |
| Offline status | Read saved anchor and calculate age; never live-zero eligibility |

On a failed pass, its begin time is available as a conservative invalidation
time if no earlier event already established uncertainty. A probe may invalidate
on failure but cannot confirm on success. While a pass is active, conservatively
withdraw live-zero eligibility and age from the existing saved anchor; this is
an in-memory transition, not an extra durable write. A quiet successful pass
restores live zero. This prevents a missed push discovered by polling from
leaving zero visible during a long transfer. Before publishing any
incomplete/error outcome, persist invalidation.

For a successful pass, require the existing completion conditions explicitly:
no reconciliation error or cancellation, no saved work, no absence candidates,
no excluded work and no unfinished publication intents. Reuse existing bounded
repository queries/indexes, not a traversal of entries. Save after these checks,
not merely on scheduler idle or readiness ready.

Routine unfinished audits do not block confirmation. Add an optional audit
repair hook that brackets queuing a detected repair, so live-zero state is
invalidated immediately and cannot hide behind a cached status. Its begin
operation returns an idempotent finish function and increments a bounded
in-flight repair counter; completion cannot confirm while the counter is
nonzero. Finishing the enqueue advances generation again and releases the
counter even on failure. This also fences a pass that starts between repair
invalidation and queue commit. The normal post-pass pending-work check also
includes audit repairs. Failed repair invalidation prevents enqueueing and is
surfaced rather than swallowed.

### 3. Observe push events before lossy coalescing

Add an optional, context-aware, error-returning listener event hook for file
hints and connection transitions. The hook runs before publishing the
corresponding coalesced hint/readiness notification and is absent by default,
preserving existing callers. Authentication/reconnection still enqueues the
existing follow-up hint. The runtime registers each arrival before the event
can be mistaken for already-reconciled work.

Each relevant callback first captures its event time and atomically registers
an arrival, before acquiring the tracker mutex, waiting for persistence or
publishing readiness/hints. Registration is the event's linearization point:
for `notify_file` it follows frame recognition immediately, before any admission
wait or other potentially blocking work; it does not claim observation of frames
not yet read or recognized. Disconnect and authentication transitions use the
same fence before publication. The atomic operation is independent of the
tracker lock, including during a blocked SQLite commit. Prevent sequence wrap
from silently restoring equality: fail closed and surface a terminal error.

Use a single atomic arrival state containing a monotonic sequence and outstanding
count, updated together on registration/settlement; bound the number of
concurrent producers and fail closed on counter overflow. Under the tracker lock
each callback applies its event and durably invalidates when needed before
settling its registration. Only when the outstanding count reaches zero may
the settled sequence advance to the sequence returned by that atomic settlement;
an arrival registered afterward remains outstanding and cannot be acknowledged
by the earlier callback. Out-of-order callbacks
must not settle another callback's registration. Preserve the earliest event
timestamp even when callbacks acquire the mutex out of order, correcting the
durable pending anchor if necessary. While a timestamp remains unsettled, use
the older pre-confirmation anchor conservatively for live status.

An outstanding registration
always suppresses zero and confirmation, even if a status reader wins the mutex
before the callback. The pass captures the arrival sequence before remote work;
it can confirm only if the captured, current and settled sequences match, the
outstanding count is zero and no repair is in flight. Check again after the confirmation write, because arrival
can register during that write. A mismatched result is not published as a
confirmation: retain the pre-commit uncertainty anchor in memory, keep zero
disabled, and have the event callback durably restore that anchor as pending
before it settles or publishes its hint. This restoration must use an explicit
state API capable of retaining the pre-commit anchor rather than accidentally
using the just-written completion timestamp. If restoration fails, retain the
older cached anchor, mark unavailable and propagate a sticky error.
If the pre-pass state was live-confirmed rather than already uncertain, the
first registered event time is the new pending anchor; until it is settled,
use the previous confirmation anchor conservatively for live reads.

Status obtains the tracker lock and loads the atomic arrival sequence while
checking eligibility; it returns zero only when the loaded sequence equals the
settled and confirmed sequences, the loaded outstanding count is zero and all
other eligibility conditions hold. That load
is the status read's linearization point: a registration completed before it
cannot be overtaken, while an overlapping registration after it may be ordered
after that read. Copy the cached status before consulting the tracker; never hold
the status-store lock while invoking tracker persistence. Apply the same
arrival-before-lock discipline to any other asynchronous invalidation able to
race a confirmation, including the audit repair begin hook.

For a clean write, the post-write atomic check is the pass-confirmation
linearization point. A registration after that check is a later invalidation,
even if the callback still waits for the mutex; the status-side check still
suppresses zero. A registration before that check prevents publication of the
older confirmation and retains the pre-commit anchor.

An overlapping confirmation write can reach durable storage before the
registered callback restores the older pending anchor. Until restoration
commits, a crash can leave that completion record on disk; an unpersisted event
and the prior unresolved anchor cannot then be reconstructed. Do not claim
crash durability for this window. Once restoration succeeds, reopen retains
the original anchor. Ordinary clean confirmations still persist their completion
anchor. Only the first event of an interval writes SQLite in the ordinary case;
an overlap or out-of-order earlier event may require a corrective pending write. No per-read writes,
unbounded buffers or goroutines per event are introduced.
This deliberately accepts limited metric inaccuracy rather than adding a
more intrusive persistence protocol: it must not discard durable work, alter
reconciliation or weaken mirror recovery.

The scheduler's existing queued hint triggers a subsequent pass after the event
settles; retry suppression remains unchanged. An event during the pass or
confirmation write cannot renew the visible anchor or expose zero.

Listener persistence failures are sticky runtime failures, not ordinary
reconnect errors. Preserve error identity, signal the supervised runtime, cancel
and join session workers, and expose unavailable/unconfirmed status while the
endpoint remains open. Non-storage persistence errors must not disappear merely
because the storage-recovery classifier returns false. A canceled shutdown
cannot clear an existing unresolved anchor or imply success. If a timestamp
could not be persisted, do not claim crash durability for that event.

Alternative: scheduler-only hooks miss event receipt times and can briefly
report false zero after a pass with a queued hint; inspecting channel length is
not a synchronization protocol.

### 4. Compute age at read time; reserve zero for live confirmation

Expose one field, `sync_unconfirmed_seconds`, in `statusSnapshot`. The live
runtime status store obtains the tracker value at Snapshot time rather than
freezing the numeric counter when Replace runs. No DB access, network request or
write is needed for each live status request. The CLI's live JSON decode/encode
round trip retains the value returned by the endpoint; it must not recompute
from its own zero-valued private tracker state.

When not live-zero eligible, calculate ceiling elapsed seconds with a minimum
of one. This reserves zero for live push-backed confirmation, including within
the first partial second of initial setup or a new push. Healthy polling is
therefore roughly 1–60 seconds plus pass duration, the integer-resolution form
of the approved approximate 0–60 cycle. Document this explicitly.

Use overflow-safe integer arithmetic. A backward clock or future persisted
anchor returns at least one, never false zero; wall-clock jumps across restart
cannot be distinguished from elapsed time. Avoid changing saved anchors solely
to "correct" a clock. If initialization/inspection cannot read a valid record,
fail rather than invent zero. If an established runtime loses persistence,
retain the older cached anchor, disable zero and mark status unavailable.

Keep existing generated_at snapshot semantics: only the new age and existing
worker signals are dynamic at read time. Do not imply other cached coverage
fields were freshly revalidated by that read.

### 5. Small explicit schema upgrade, not an unversioned extension

Advance `repositorySchemaVersion` from 9 to 10. For valid schema 9, validate
application ID, identity and the existing full source schema before mutation.
Configure/verify rollback journal and FULL durability before the upgrade.
Atomically create/seed the singleton and set user_version in one transaction.
For fresh state, create the table and record within the initial schema
transaction. Verify the new table, singleton, flag and timestamp on normal and
inspection opens; missing or malformed schema-10 state is corruption, not a
request to reseed.

Upgrade time is the earliest available reliable anchor for pre-feature installs;
do not invent an installation or historical last-sync time. Only writable
`serve`/`sync-once` opens upgrade. Offline schema-9 status fails with an
actionable "open with serve or sync-once first" explanation without mutation.
All other unsupported versions retain pre-mutation refusal.

Alternative: reusing audit rows conflates ownership and corrupts semantics.
Adding an optional unversioned table hides format changes from older writers.
Rejecting every existing schema-9 installation would unnecessarily make a
monitoring feature require unsupported re-enrollment or rebuilding.

### 6. Documentation remains part of feature delivery

T01 documents the upgrade boundary. T04 adds the canonical field contract,
examples and plain-language label to `docs/reference/status.md`. The final task
reconciles `docs/usage/operations.md`, `docs/developer/index.md` and affected
behavior/troubleshooting guidance with actual implementation, linking to the
canonical reference rather than duplicating its full explanation.

Examples cover healthy push zero, ordinary polling age, a multi-push interval,
restart/outage, first synchronization, rounding and backward-clock limits.
State that pending deletion holds/exclusions can keep the value growing, audits
are separate, push detection has latency and zero is not remote snapshot proof.
No unconditional "healthy" label or universal alarm threshold is prescribed.
No README expansion or presentation/JavaScript change is needed.

## Risks / Trade-offs

- [Mandatory persistence is not free] → One small successful-confirmation write
  per completed qualifying pass, plus the first invalidation write per interval.
  This is necessary to retain a usable crash/restart anchor; no writes per
  second, per scrape or per additional push. Test write counts instead of
  claiming unmeasured flash/performance results.
- [Push hints/readiness are lossy and delayed] → Capture before coalescing and
  use arrival fencing. Explicitly document the crash window before an
  overlapping event's corrective save. Do not claim to observe unseen remote changes or
  detect connection loss instantaneously. Existing liveness detection can take
  about 90 seconds without useful frames; normal polling remains authoritative.
- [Audit repairs race with confirmation] → Invalidate through the same tracker
  before enqueueing repairs; serialize generation validation with completion.
- [Upgrade prevents binary downgrade] → Document the narrow version boundary
  and backup policy; do not claim a general safe downgrade.
- [Clock correction] → Positive conservative output for future anchors, no age
  reset from clock handling, and explicit cross-restart wall-clock limitations.
- [Broad regressions from a small field] → Keep new APIs outside reconciliation
  interfaces, use optional nil-safe hooks, reuse fixtures, and keep application
  checks and workflow checks separate.

## Migration Plan

1. Stop the old service cleanly and preserve a consistent backup of the whole
   allocation using the existing update/backup guidance.
2. Start the new image against the same enrollment and allocation. Only a valid
   schema-9 repository receives the transaction described above.
3. Observe an initially aging metric until reconciliation succeeds; schema-9
   history is intentionally unknown.
4. An interrupted transaction is rolled back/recovered by normal SQLite journal
   handling; tests must exercise failure before commit and reopening.
5. After schema 10 is committed, old binaries refuse it. Rollback requires a
   consistent pre-upgrade allocation backup and explicit operator recovery,
   not copying an old DB over a newer mirror, deleting state or re-enrolling.

## Verification Strategy

Each implementation task includes its own focused tests and necessary feature
documentation. Host tests use injected clocks, in-memory SQLite/local fixtures
and in-process WebSocket/HTTP servers without Compose. Use channel barriers
rather than sleeps for event-during-pass and concurrent status tests. Block a
confirmation persistence call while it owns the tracker mutex, register a push,
hold its callback before it takes the mutex, then release the commit and let a
status read acquire the mutex first. Assert positive status and the old anchor,
then release the callback, verify durable restoration/reopen, and require a
later clean pass to restore zero. Also cover failed restoration and a new pass
attempted while an arrival remains unsettled.

Linux storage tests exercise the real guarded repository, identity checks,
upgrade and reopen, durable interval retention, actual live JSON and immutable
offline inspection. They require Linux, not Nextcloud or Docker; on macOS a
local pinned Linux container can provide the platform.

Keep new Compose assertions narrow: verify the additive integer field through
existing sync-once/status and profile restart paths. The existing runner lacks
a push server/outage scenario; do not claim its success proves WebSocket races
or outages. Those are covered by deterministic host and Linux fixtures.

Final validation includes focused checks, all Go tests on Linux, vet, pinned
lint, local workflow tests, the full existing Compose suite and the offline
documentation build/link gate. No implementation checks have been run as
planning evidence. Documentation needs local Docker and the exact pinned
prebuilt image from `scripts/check-docs.sh`, writable disposable scratch space
under TMPDIR, and 256 MiB container tmpfs. Acquire the image separately if
missing (network may be required); validation itself is offline with read-only
sources. Do not install host Ruby, Bundler, Node or npm.
