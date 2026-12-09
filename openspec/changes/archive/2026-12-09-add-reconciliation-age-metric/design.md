# Design

## Context and approval dependencies

See proposal.md for motivation and the recorded user choice. This change began
as fresh work on `dev`, not a continuation of the abandoned feature. This revision
retains this change's source and all execution history. T07/T08 acceptance is
affected by the rejected persistence/status boundary; their existing checkmarks
are historical progress, not acceptance of this revision (see section 7).

Relevant permanent specifications:
- `openspec/specs/engineering/spec.md` (always applicable).
- `openspec/specs/operations/spec.md` (status, recovery, compatibility).
- `openspec/specs/storage/spec.md` (identity, transactions, confinement).
- `openspec/specs/mirror/spec.md` (polling, incomplete coverage, deletion holds).
- `openspec/specs/documentation/spec.md` (canonical guides and offline site gate).

Pre-change implementation facts, not requirements: `repositorySchemaVersion` was 9.
`initialize` accepts only 0/new or current; `checkSchema` checks 11 tables and
five named indexes. Read-only opening rejects recovery artifacts and checks
identity/schema. `Reconciler.Run` joins its workers but nil does not establish
the absence of deletion holds or every publication intent. `serve` invokes it
inside the scheduler callback; `sync-once` additionally runs audit batches.
`QueueAuditRepair` atomically retains a repair and schedules parent work.
The audit pause cancels batches but does not join them; it is not a transaction
fence. Live status caches a snapshot; it currently recomputes worker information
but not generated time on each read.

## Goals / Non-Goals

Goals: persistent, understandable historical success age; bounded writes; one
consistent local completion boundary; safe upgrade and honest unknown states.

Non-goals: sustained zero, first-uncertainty anchoring, receipt-time push fencing,
new listener/audit protocols, instantaneous remote knowledge, atomic remote
snapshots, audit-cycle redesign, general migrations, automated backups,
clock attestation, workflow-tool edits, or adopting abandoned feature code.
No change to deletion safety, transfer/publication durability, or polling.

## Decisions

### 1. Selected meaning and alternatives

The user selected age since last complete successful reconciliation, retaining
`sync_unconfirmed_seconds` with JSON null before the first success. Canonical
human label: **Time without confirmed sync (age since last complete
reconciliation)**. There is no existing human status renderer to extend;
the label belongs in operator guidance, not a new CLI format.

| Alternative | Benefit | Rejected cost or loss |
| --- | --- | --- |
| Successful-reconciliation age (selected) | One timestamp, naturally survives outage/restart; no event invalidation | Grows normally between polls; cannot measure first unresolved-event duration |
| Durable uncertainty with push-backed zero | First invalidation and live-zero presentation | Event admission, callback/write/status fences, repair registration, corrective persistence, bounded counters and crash windows |
| Observed/settled-work interval | Could report zero without a full push protocol | Missed/coalesced events and unseen remote work undermine that zero; more states than historical age |

Examples with accurate clocks: success at 12:00 means 300 at 12:05, connected
push or not; outage until 13:00 means 3600; restart at 12:30 does not reset it.
A success at 13:01 starts a new age. On first use or upgrade, outage before any
success means null, not time since upgrade. A deletion hold prevents new success
even if transfers are idle. Audit coverage can remain pending after success.
A queued push during a successful pass can request another pass but does not
retroactively erase that historical observation; neither pass proves an atomic
remote state. Alert thresholds must exceed expected poll/pass time and combine
age with unknown handling, readiness, work, and separate audit signals.

### 2. Small state model

Durable singleton `reconciliation_success(singleton=1, last_success_ns)`:
SQL NULL means unknown; an INTEGER > 0 means a recorded wall-clock success.
Missing row, noninteger, zero, negative, or extra/invalid singleton data is
malformed. Validate on open and read. SQLite schema uses appropriate CHECKs;
application validation must not rely solely on constraints.

| State/event | Durable result | Presentation |
| --- | --- | --- |
| Create or upgrade | NULL | null |
| Failure, incomplete pass, probe, push, audit completion | unchanged | prior age or null |
| Qualifying pass and successful commit | completion timestamp | age from timestamp |
| Restart/stop/outage | unchanged | age includes downtime |
| Timestamp lies in future | unchanged | null until interpretable or replaced |
| Record attempt in progress | no new durable claim | null behind publication fence |
| Record error, including commit-visible candidate | preserve uncertain disk outcome | session-latched null/unavailable until checked replacement-session reload |
| Read error | preserve disk state | null/unavailable or existing command error |

Do not add durable pending flags, event counters, arrival hooks, restore
operations, or metric-specific background work. The transient status-publication
fence in section 7 is not new durable state or an event-invalidation protocol.

### 3. Storage API and local completion boundary

Define in `internal/state/reconciliation_success.go`:

- `LastReconciliationSuccess(ctx) (int64, bool, error)`: timestamp, known flag,
  error; schema-9 inspection returns `(0,false,nil)` only after legacy validation.
- `RecordReconciliationSuccess(ctx, completedNS) (bool, error)`: positive
  timestamp required; true only when committed, false/nil for blockers.

The record method uses the repository's existing single-connection transaction
mechanism and error draining. Within that SAME transaction, use indexed EXISTS
queries over ALL `work` rows (including future-due/excluded), all
`absence_candidates`, all unfinished `intents` (state != 3; publisher uses
1/prepared, 2/retired, 3/published), and all `audit_repairs`; only if clear update
exactly one singleton. Published intents retained for reclamation do not block.
Context checks after prerequisite queries and immediately before
update/commit are required. Context-bound commit can race cancellation; committed
success is historical evidence, not retroactively revoked by later cancellation.
No guarantee can be made about cancellation not yet observed at commit.

Keep production and any fake store contracts identical, including false/nil for
blockers and error behavior. Prefer real SQLite table-driven tests of this API
over elaborate fake state machines. Atomic SQLite serialization with the existing
repair-enqueue transaction gives exactly the necessary before/after order even
when a canceled audit batch is still finishing. No auditGate modification is
needed: repair committed after success is new work, not historical invalidation.

### 3a. Deterministic evidence of competing transaction admission

The stopped T03 test holds the first operation at the real VFS journal-delete
boundary but signals the second goroutine before its public method call. That
signal does not establish overlap: scheduling may delay the second method until
after release. Existing passing commands therefore do not satisfy this assertion.

Use the actual production serialization boundary, not two repository writers or
a new hook. `openSQLite` sets `SetMaxOpenConns(1)`; both public write methods enter
`withTx`, whose first database operation is `db.BeginTx`. A transaction retains
that connection while the VFS journal-delete barrier is held. Test-only reads of
`db.Stats()` do not acquire a connection. Its cumulative `WaitCount` increments
when another acquisition actually waits for the occupied connection.

In each existing RepairOrdering subcase:

1. Seed the owned file; retain unknown initial history; assert the real pool has
   MaxOpenConnections=1. Start the first public operation and wait for the
   existing journal-delete barrier, before deletion/transaction return.
2. Capture baseline WaitCount while the first is held, with InUse=1 and the first
   result channel empty. Start only the competing public method using a live,
   cleanup-cancelable context; issue no other database calls in this interval.
3. Wait until Stats reports WaitCount exactly baseline+1 and InUse=1, with both
   operation results still unavailable. Use a bounded observation loop with
   `runtime.Gosched()` and a failure deadline; no time.Sleep or elapsed-duration
   success criterion. A pre-call started signal or WaitDuration alone is not
   evidence. Without a real waiting acquisition this condition must time out and
   fail, never open the barrier as a successful handshake.
4. Only after that observation release the first commit. Join both operations
   with bounded receives. Repair-first must commit its repair and parent scan,
   then the recorder returns false/nil and history stays unknown. Completion-first
   must return true/nil with timestamp 555, followed by the committed repair and
   parent scan; later work does not invalidate that timestamp.
5. Query only after joining, assert the timestamp and both blockers together,
   then actually close/reopen and assert the same tuple. Cleanup must release an
   armed barrier, cancel contexts and join every started goroutine before close,
   including assertion-failure paths; timeouts are failure safeguards, not order.

This proves overlapping method/transaction-admission attempts serialized on the
one production connection, not simultaneous SQLite transactions or multiwriter
safety. Preserve the production/fake API, VFS and audit contracts. The test-only
T04 changes just `internal/state/reconciliation_success_test.go`, reusing existing
barrier/fixture helpers unchanged; it does not reopen schema/runtime work.

### 4. Runtime integration without scheduler protocol changes

Add a small `cmd/ncsync/reconciliation_success.go` helper with a narrow interface
to the store and a pass function, injectable clock for tests. It runs a pass,
checks error/cancellation, captures completion time, then calls the transactional
record method. Store false/nil leaves evidence unchanged and returns
`reconcile.ErrIncomplete` to existing scheduling; a store error propagates
unchanged/wrapped with identity retained. Do not infer success from idle/status
coverage. Do not add this wrapper to probes or full-scan scheduling.

Use it around `e.reconciler.Run` in both serve and the one-shot work path.
In one-shot, record before independent audit batches; subsequent repair enqueue
is later work and existing final work checks can still make the command incomplete.
Independent audit read/network errors alone must not suppress reconciliation
evidence. Existing sync-once audit/exit behavior otherwise remains.
In serve, fence publication before recording and persist before publishing the
post-pass status, following section 7. Scheduler backoff,
credential probing, push coalescing, and audit cancellation interfaces stay intact.

Telemetry failure policy is deliberately conservative: the timestamp shares the
integrity-relevant SQLite repository, so swallowing a commit/VFS error risks
hiding a storage-session failure. A record failure fails the pass through existing
classification/backoff/session recovery. It does NOT roll back already published
mirror files. New cache values are published only after success; ambiguous errors
make live metric data unknown until validated replacement-session reload, NOT
merely a successful SQL reread on the failed session. Repeated status-refresh
errors use existing unavailable-status handling and must clear metric evidence.
This favors integrity and operational visibility over best-effort telemetry.

### 5. Status arithmetic and cheap reads

Add nullable `*int64` JSON `sync_unconfirmed_seconds` (no omitempty).
Retain internal timestamp/known evidence separately from the numeric output;
do not serialize internal cache fields. `runtimeStatusStore.Snapshot` copies
the timestamp and computes response `GeneratedAt` and age using one `now`.
A cached numeric age must never be the source of truth. In offline status read
the validated singleton once and use the same pure arithmetic helper.
Existing JSON decode/re-encode must preserve the value from live status.

Compute ceiling seconds with quotient/remainder, not `delta+second-1` overflow:
timestamp/now within positive int64 Unix nanoseconds; future, absent, or invalid
clock domain -> null; exact zero delta -> 0; positive fractional delta -> ceil.
Zero is NOT a reserved healthy state or a live promise. Out-of-domain clocks
must not overflow. Wall time can jump forward or backward and reduce/inflate
age even within a process; only detectability of future timestamp is promised.
No monotonicity/physical-clock accuracy is claimed across restarts.

Endpoint reads require no SQL/network, writes, per-second timers, or per-file
walks. Cached timestamp refresh happens with existing status refreshes;
offline inspection remains write-free. Other coverage fields retain their
existing snapshot semantics, not an invented atomic whole-status guarantee.

### 6. T10 timeout investigation and bounded test ownership

This earlier replan was a test decomposition change, not changed product
semantics. Section 7 supersedes its claim that T07/T08 acceptance is unchanged.
The exhausted T10 has three attempts within 23 total launches; retire its active
contract, preserve its blocked state/history through ordinary post-approval
reconciliation, and never reset/relaunch it. Previously unattempted Compose/docs
tasks moved from T11/T12 to T13/T14 in that revision; section 7 now moves them
to T17/T18. New T11/T12 split the remaining proof.

Evidence: checks/0069-0072 failed on earlier fixtures (intent version and DAV
Depth handling). checks/0073 timed out at the worker's 90-second process limit,
with no completed test output. A planning-only diagnostic on the unchanged
test source, using Linux ARM64 image
`sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5`,
ran `go test -race -v -count=1 -timeout=20s ./cmd/ncsync -run '^TestReconciliationSuccessStorage$'`.
It reproduced a test timeout, not a slow-image hypothesis:
`httptest.Server blocked in Close` waited on an active TCP connection; the
goroutine dump places test cleanup in Server.Close and the handler at
`reconciliation_linux_test.go:75`, waiting only on request.Context().Done().
See `reports/t10-timeout-diagnostic.log` (diagnostic failure, NOT acceptance).
No pass goroutine remained in that dump. No implementation was changed.

The DAV client sends a PROPFIND body. The handler does not read it before
waiting; server-side context cancellation is not a reliable test-owned release
protocol for this active HTTP handler. Client cancellation/pass join and server
handler termination are distinct lifetimes. No production cancellation defect
is established by this cleanup hang, and increasing the check limit is not a fix.

T11 owns ONLY extraction and lifecycle repair:

- Extract the cancellation tail into
  `TestReconciliationSuccessStorageCancellation` with independent real enrolled
  storage, a local DAV server, a known success seeded through the runtime pass,
  and existing mirror/timestamp assertion helpers. Preserve the remaining test.
- The blocked handler signals entered, then selects request cancellation OR an
  explicit test-owned release, and acknowledges exit. Own release idempotently
  (for example sync.Once), even if request cancellation also fires.
- The success-path assertion cancels and joins the pass with
  errors.Is(context.Canceled) BEFORE explicitly releasing the handler: the
  release must not make an otherwise uncancelable pass appear correct.
  Then release and join the handler before Server.Close. Failure cleanup must
  release/cancel first, boundedly join every started operation/handler, close
  client/server, then repository and guard. Register cleanup before operations
  can fail; reopened storage must be owned as well. Deadlines are failure
  safeguards, not elapsed-time success conditions.
- Assert known timestamp and unchanged bytes immediately and after actual
  repository/guard close/reopen; no raw SQL deletion, fake pass, sleeps,
  production hook or dependence on previous test ordering.
- Remove cancellation-only mode/channels from the retained restart test.
  Exact focused check repeats the new test three times with a 30-second Go
  timeout (inside the unchanged 90-second worker process ceiling).

T12 retains `TestReconciliationSuccessStorage` and its existing setup,
version-2 prepared intent/replay, staged file publication and repair operations.
It is not a fresh integration rewrite. Verify all existing success, downtime,
blocker, failure and actual reopen assertions; tighten offline JSON decoding
to distinguish missing/null from an integer (current plain int64 loses that
distinction), assert the replayed directory exists and the repair marker is
actually cleared by publication. Preserve timestamp advancement only after
qualifying passes and both mirror fixtures after failure/reopen. Rerun T09's
exact compatibility selector because the file is shared; its acceptance is
unchanged. Runtime/storage production repairs require a new plan, not expansion
of these test-only tasks.

Both new packets use this section plus the small relevant function ranges and
T09/T03-T08 interface facts; no full journal/spec ingestion. Each owns one file,
targets the normal 24-step turn and has Linux-storage/linux classification.
Native Linux is sufficient; Docker is optional local infrastructure on macOS.
Review must approve the current contracts before apply reconciles affected tasks.

### 7. Uncertain record outcomes and the live publication fence

The latest REJECTED review identifies a production gap, not a T11/T12 fixture
repair. Current `runServeReconciliationPass` always requests idle/ready status
after the record call. `Repository.withTx` can successfully Commit and still
return a drained VFS error; `LastReconciliationSuccess` can subsequently return
the candidate without error. Current serve fakes only model unchanged-on-error.
Checking error class after the ready refresh, clearing the cache once, or doing
another same-session SELECT therefore cannot satisfy the product requirement.

Use a serve-only recorder decorator, implementing the unchanged
`reconciliationSuccessRecorder` interface and delegating to the real repository.
The pure pass helper, one-shot behavior, repository API, scheduler protocol,
auditGate and production/fake record contract remain unchanged. The decorator
owns this lifecycle through the session's `runtimeStatusStore`:

1. Before calling the underlying recorder, begin a transient publication fence
   under the status-store mutex. Clear cached metric evidence and expose null
   while fenced. Endpoint reads take only the existing short snapshot lock;
   never hold it over SQL, filesystem operations, network or a callback.
2. All `Replace` and `Snapshot` paths honor the fence under that SAME mutex,
   including ready snapshots collected earlier and published later. A concurrent
   status collector may see a candidate, but must not make it observable.
3. On any recorder error (including cancellation or an unclassified error), end
   the attempt by atomically converting the fence to a sticky failed-session
   latch, clearing metric evidence and forcing unavailable/waiting, storage retry
   reason and incomplete coverage. Do this BEFORE returning the error or invoking
   post-pass refresh. Preserve errors.Is identity and wrap with the existing
   `errStorageSessionRecovery` marker. There is no same-session metric retry.
4. On true/nil or false/nil, end only the transient fence. Do not resurrect an
   evidence value stored while fenced: leave it cleared until the ordinary
   post-pass repository refresh. Blockers still return ErrIncomplete, not session
   recovery; successful records retain historical semantics. Ordinary pass errors
   never enter the record decorator and retain their existing policy.
5. A latched store never resets in place. Later `Replace`, read-error handling,
   controller callbacks, audit/maintenance recovery, probes and post-pass ready
   refreshes cannot restore readiness or metric evidence. Centralize masking and
   clearing in status-store operations, not a Snapshot-then-Replace race. Keep
   general status-read errors' existing unavailable behavior; they need not by
   themselves become sticky record-failure latches.
   Reject any further record attempt on the latched session without calling the
   underlying recorder; successful finish paths must never clear a prior latch.
6. Wire serve's `StorageFailure` predicate to recognize the recovery marker OR
   existing `isStorageSessionFailure`; preserve the global syscall classifier.
   The marker must reach scheduler session exit even for non-errno record errors.
   Existing worker cancel/join, endpoint shutdown, checked close, retry delay and
   replacement opening remain owned by serve/runContinuousSessions. A close
   error prevents replacement; cancellation must still join resources.
7. Only a NEW status store in a replacement session can regain trust: normal
   guarded open verifies identity/schema and recovers SQLite/replays publication;
   initial status then successfully reads durable evidence before starting its
   endpoint. Failed open/replay/read or close does not publish a ready metric.
   Recovery may retain prior, candidate or unknown history according to actual
   recovered state; do not restore the old timestamp or assume rollback.

The linearization point for a status read is its mutex-protected snapshot copy.
A read copied before the fence may return the prior trusted history; during the
attempt it must return null; after failure it must return null/unavailable.
Candidate-bearing responses copied while the attempt is uncertain are forbidden.
No whole-status atomic SQL snapshot or physical power-loss guarantee is added.

Deterministic proof is decomposed, not a new broad integration worker:

- T13 (two state test files) exercises actual confined VFS journal-close error
  after the underlying close. Reuse the armable fault storage; add bounded
  one-shot observation only in test fixtures if needed. Seed a known prior
  timestamp, arm ONLY after setup, and demonstrate false/error with retained
  sentinel identity AND a successful same-session read of the candidate. This
  must exercise the real public recorder/withTx path, not manual SQL mutation,
  error injection into the queue, or a fake Commit. Inspect actual failure site
  and result; if that fixture cannot produce the promised visible-candidate
  outcome, stop for scoped replanning rather than weaken the assertion. Check
  close and reopen through normal recovery; record the actual recovered value
  without insisting all failures rolled back. No production state/VFS edits.
- T14 owns the indivisible decorator/fence/masking and serve predicate change,
  with a focused host test using a compatible recorder that changes its readable
  timestamp BEFORE returning an error. Barriers hold the call after mutation,
  then after error publication before scheduler recovery. Assert the real status
  store emits null while held and null/unavailable after error, and preserves
  error identity/recovery marker. Also cover true/nil, false/nil and ordinary
  pass-error controls; update misleading existing serve retry expectations.
- T15 independently proves delayed `Replace` and concurrent live endpoint
  responses cannot bypass that fence/latch. A collector obtains a candidate-
  bearing snapshot while recording, is released to Replace after failure, and
  real endpoint reads at both barriers still serialize a PRESENT null. Assert
  generated time and unaffected JSON contracts.
- T16 uses production `runContinuousSessions` with a compact continuousSession
  harness to prove
  join -> checked close -> replacement open/reload order, candidate/prior/unknown
  reload cases, and no ready metric for failed close/open/reload. The replacement
  harness uses a fresh store; do not reset the failed store. T13 supplies real
  SQLite outcome evidence; these host fakes supply deterministic orchestration,
  not Linux guard or physical durability evidence.

Use channel/acknowledgement barriers and bounded receives for all interleavings;
no sleeps or elapsed-time success assertions. Register idempotent release,
cancel, endpoint shutdown and goroutine joins before any fatal assertion.
Existing tests alone do not prove this new contract.

Affected acceptance: T07/T08 and their status/recovery evidence must be reopened
by apply reconciliation after a separately requested approval; T05's pure helper,
T06 one-shot and T01-T04/T09 product contracts are unchanged. Preserve T07/T08
attempts, earlier passes and checkmarks as historical evidence, not proof of
the revised requirement. T13-T16 implement and verify the correction; explicitly
re-review T07/T08 against them and rerun their exact checks. T11/T12 stay narrow
test-only tasks and must not absorb production repair. Former unattempted T13
Compose and T14 docs map to T17/T18; retain all 23 launches and exhausted T03/T10.
Reconcile T07/T08 and T11-T18, including dependent source/evidence changes, through
the ordinary helper after approval, without resetting budgets or deleting history.
There is no execution reconciliation, checkbox mutation, application acceptance
or worker launch in this planning phase.

## Migration plan

New version is 10 because current source is verified at 9, NOT because the archive
used 10. Before implementation reconcile if another change advances this version.

1. Operator stops service cleanly and retains a coherent, private whole-allocation
   backup (descriptor, index and control state, mirror), not a live copied DB.
   No automatic backup is introduced.
2. Writable opening under the verified guard validates application ID, exact
   enrollment/source binding, and legacy schema before upgrade writes. Separate
   common legacy-shape validation from v10 singleton validation. Preserve refusal
   of unsupported versions and nonempty unversioned DBs. Existing guarded SQLite
   journal recovery, if needed, precedes validation as today; this is not permission
   to rewrite an identity mismatch.
3. Establish/verify DELETE journal mode and FULL synchronous durability BEFORE
   the upgrade transaction (current initialize sets them after schema validation).
   One transaction adds table, unknown row, and version 10; validate resulting
   shape before commit. Do not change old rows, policies, intents, or descriptors.
4. Fresh initialization directly creates v10 with unknown row; repeat writable
   open of v10 is idempotent. Read-only opening accepts validated clean 9 or 10,
   never upgrades, and still rejects recovery artifacts.
5. Inject transaction/write/sync/commit failures and reopen using the real
   confined VFS: only intact 9 or complete 10 can be accepted; propagate close
   errors. Keep failed/interrupted artifacts for normal guarded SQLite recovery
   or intervention; never fall back to destructive initialization.
6. Old binaries refuse v10. Rollback requires stopped restoration of the coherent
   backup and old binary, with loss of later progress explicitly acknowledged.
   No manual SQL version edits, state reset, or re-enrollment advice.

## Bounded reuse assessment

Read-only archive inspected at `104ff9a32133bdcf05ded57466b4c0b8904e69a4`:
`internal/state/sync_confirmation.go`, the `upgradeSchema9` function in
`internal/state/repository.go`, and names of tracker regression tests.
The upgrade's transaction/rollback shape is a useful idea only; current identity,
VFS, initialization ordering, and NULL-history contract need new tests.
Reject old anchor/pending/restore APIs, initialization timestamps, tracker,
packed event protocol, listener hooks, and audit bracketing: unnecessary for
the selected semantics. No source is selected for verbatim import. Barrier and
reopen test techniques are retained as techniques, not imported evidence.
Uninspected archived runtime/docs candidates are unnecessary; current source
and guides are the baseline. No old task state, report, approval, or pass is reused.

## Risks / Trade-offs

- Ambiguous field name -> explicit expanded label and canonical definition,
  examples, null handling, and monitoring caveats; user approved the meaning.
- Success does not detect unseen changes -> keep authoritative polling/full
  enumeration, never advertise snapshot or replication-lag guarantees.
- More writes -> one small transaction per qualifying pass, none for metric
  reads/events/ticks; SQLite durability may cost multiple physical writes.
  No performance or flash-write measurements are claimed.
- Shared DB telemetry errors delay retry -> use existing integrity-first recovery
  rather than inventing a separate best-effort persistence subsystem.
- Upgrade introduces real maintenance cost -> narrow 9-to-10 only, transactional
  failure/reopen tests, private coherent backup, no general migration engine.
- Platform evidence -> host SQLite tests are not Linux guard proof; Linux
  regressions are not Compose or physical-power-loss evidence.

## Task interfaces and verification

Tasks.md is the authoritative ordered scope/check list. T01 establishes schema
and inspection contracts; T02 verifies upgrade failure/reopen; T03 retains atomic
success recording and real-store cases for supervisor re-review only; T04 proves
actual competing connection admission in isolation. T05 adds helper/arithmetic;
T06 integrates one-shot and T07 serve; T08 wires live/offline status; T09 checks
guarded Linux upgrade/inspection. Exhausted T10 is retired; new T11 isolates
cancellation/fixture shutdown and T12 verifies retained restart/blocker coverage;
T13 proves the real VFS ambiguity; T14 fixes publication fencing; T15 proves live
concurrency; T16 proves replacement reload; T17 adds existing Compose assertions; T18
reconciles documentation. No workers
edit workflow controls.

Earlier T03 replan (historical, already applied) affected T03 and the remaining dependent contracts, not the accepted
schema/upgrade requirements of T01/T02. Preserve their acceptance and all seven
existing launches. T03 has exhausted its three turns: narrower retained work may
be re-reviewed without launching a worker, but its attempts must never be reset.
The former queued T04-T11 had no attempts and map to T05-T12. After a separately
requested review approves this revision, apply must reconcile T03-T12 explicitly
through the existing helper before checks or continuation. New T04 is a concrete
one-file proof task, not another turn of broad production implementation.
If retained T03 needs production repair, stop for further planning; T04 must not
absorb it. No execution reconciliation, acceptance, launch or budget reset occurs
in that planning phase. Current T10 reconciliation supersedes its unstarted-task
mapping as detailed in section 6. Section 7 supersedes acceptance preservation
for T07/T08 and remaps the unattempted Compose/docs tasks again.

Each task targets one 24-step turn including compact startup and verification,
with roughly 3 startup, 14 implementation, 6 checks, 1 reporting step; split
before launch if actual scope cannot fit. T02, T09, T11 and T12 are separate from production
integration specifically to avoid recreating oversized historical T04.
Use deterministic channel barriers for DB/repair/commit/cancellation races, not
sleeps. Every newly specified focused selector must be inspected to select the
named test and its promised subcases; a successful no-tests run is not evidence.
Cheap vet/lint run as soon as production slices exist, before final integration.

All final checks require exact final-tree evidence during apply, not during this
planning-only phase. Native Linux with pinned Go and a local suitable filesystem
is sufficient for guarded regressions; Docker is optional infrastructure from
macOS, never their semantic dependency. Compose is a separate ARM64 gate.
Documentation requires local Docker, the script's digest-pinned prebuilt
`jekyll/jekyll` image, writable disposable scratch (`TMPDIR` may select the
approved session temporary area), and room for root/subpath output plus 256 MiB
container tmpfs. Acquire the pinned image separately if missing; acquisition
may need network and is not validation. The exact `scripts/check-docs.sh` gate
runs offline with `--network none`, read-only source, and no host Ruby/Bundler/
Node/npm installation. Browser evidence is separate; no theme/interaction
changes are planned.

## Open decisions

None material. Choice of a compatible local Linux execution image, if needed,
is an environment prerequisite to pin/record at apply, not a product decision.
No implementation or application-check pass is claimed by this plan.
