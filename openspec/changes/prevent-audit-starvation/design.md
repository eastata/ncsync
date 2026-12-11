# Design

## Context

See proposal.md for the starvation failure. `runtime.go` starts independent local
and remote audit loops and pauses their gate for controller Starting/Syncing.
`auditGate.Pause` currently cancels every active batch. The real auditor commits
only complete items, and `OpenAudit` deliberately uses a full unconditional GET.
This is a scheduling-policy defect, not a missing transfer-resume checkpoint.

Relevant permanent dependencies:

- `openspec/specs/engineering/spec.md`: bounded concurrency, cancellation,
  verification and final documentation reconciliation.
- `openspec/specs/resources/spec.md`: bounded admission, shared rates, R7 and
  large-file audit integrity.
- `openspec/specs/architecture/spec.md`: controller scheduling ownership, shared
  admission, read-only auditing and sole publisher mutation.
- `openspec/specs/storage/spec.md`: durable item cursors/repair ordering and
  serialized publication; no change to persistence or publication.
- `openspec/specs/operations/spec.md`: parent-session cancellation/join and
  existing reconciliation-age semantics.
- `openspec/specs/documentation/spec.md`: canonical behavior/monitoring guidance.

The inspected implementation includes the gate, scheduler, runtime composition
and shutdown, real auditor/hash loop, DAV audit request, admission/priority
limiter, durable cursor and repair transactions, and existing audit, scheduler,
status and Linux large-stream regressions. Existing host stream-integrity race
tests passed during investigation, including cancellation not becoming coverage;
that is not evidence of the proposed scheduling behavior.

## Goals / Non-Goals

Allow a healthy file audit to span polls without losing its current read, with
a file-boundary pause and unchanged bounded budgets. Keep the change inside
runtime scheduling rather than implementing persisted partial hashes or HTTP
audit resume.

No investigation of the 70-entry stall, coverage-reporting changes, new metrics,
automatic alarms, configurable intervals, extra workers, guaranteed cycle
deadlines, immediate sync preemption, or transport timeout redesign.

## Decisions

### 1. Pause admission, not the active context

Keep the gate's mutex, paused flag and one-live-batch-per-kind reservation.
`Pause` only sets paused; it does not cancel active reservations. `Begin` still
returns a child of the parent storage-session context, and its idempotent finish
callback releases the reservation and cancels the finished child.

The lock provides the ordering: an item reserved before Pause may finish; one
attempting admission after Pause is refused. Resume enables later admission but
never creates overlapping same-kind work. Shutdown/recovery still cancels the
parent and the existing serve WaitGroup joins audit workers before close.

Reject longer poll intervals (only move the failure boundary), cancellation only
for changed files (still loses progress under real work), and resumable hash/GET
state (unnecessary complexity). Do not wait for audits while holding the gate
mutex or before running reconciliation.

### 2. Single-entry continuous batches, existing per-tick work budget

Preserve the current one-shot auditor construction and its
`min(16, max(1, workers*2))` batch size. At serve startup, before launching any
audit goroutine, construct its auditor with the same repository, guarded local
files, DAV client, admission and monitor but `BatchSize: 1`. A tiny constructor
helper may remove duplicated construction; no public auditor API is needed.

For each existing minute tick, each continuous loop runs at most
`min(16, max(1, workers*2))` single-entry batches in sequence. Each iteration must
call gate Begin, run the real auditor, and finish before considering the next.
Stop the tick's loop on refused admission, parent cancellation, any batch error,
zero examined entries, or cycle completion. This preserves the small-file entry
budget without starting another cycle in the same tick. Storage-class errors
retain the existing recovery callback and return behavior. A pending/coalesced
tick does not bypass the gate or start concurrent work.

Use one shared internal budget calculation for one-shot construction and serve's
per-tick bound. Do not change auditor default options, cursor semantics,
`sync-once`, transport headers, or fixed cadence.

For deterministic tests extract only a small internal loop seam:
`(*engine).runAuditLoopWithTicks(ctx context.Context, kind int,
storageFailure func(error), ticks <-chan time.Time)`. The existing production
method owns its ticker and delegates to this method. A closed tick channel
terminates it; tests use manual ticks and explicit reader/repository channels,
not minute/hour waits. This is not a second scheduler or new public interface.

### 3. Retain integrity and concurrency boundaries

The auditor remains read-only; mismatch repairs still use QueueAuditRepair and
ordinary fresh parent validation/transfer/publication. Cursor updates occur
only after a complete read and existing local stability/framing/digest checks.
Parent cancellation still leaves the interrupted item uncommitted.

Finishing an audit can overlap publication. Cancellation previously did not join
audits before reconciliation, so it was not a mutual-exclusion guarantee.
Existing open-file/atomic-publication behavior and comparison with a selected
digest may produce conservative missed coverage or a redundant validated repair
under source changes; this proposal does not establish snapshot semantics.
Repair enqueue validates current owned accessible state transactionally and
never publishes stale audit bytes. Preserve these contracts, including error
behavior if the selected entry disappears. No schema/checkpoint changes.

### 4. Make the resource trade-off explicit, not invisible

Keep aggregate and audit byte limits and current normal-traffic token priority.
They do not provide HTTP-slot preemption: an admitted remote audit may hold the
only data/request/socket capacity for its entire file read. Reconciliation may
wait as long as that audit takes, including an hour, subject to existing I/O
failure/cancellation behavior. Do not increase resource ceilings or claim a
hard bound on that delay.

Existing `sync_unconfirmed_seconds` increases at response time if no successful
reconciliation completes; it can remain low if passes still complete, and stays
null with unknown history. It is neither an audit timer nor an automatic alarm.
Document these facts without changing monitoring code or status fields.

## Task boundaries and verification

T01 owns gate semantics and race/cancellation tests. T02 depends on T01 and owns
single-entry serve composition, bounded multi-item ticks and the manual-tick seam.
T03-T06 split local and remote poll survival, cancellation/recovery, and actual
DAV request contention into independently focused host regressions. T07-T08
exercise replacement and removal with a real guarded repository on Linux.
T09-T10 independently verify actual one-shot and serve composition; T11 proves
the real fresh-listing repair boundary after replacement. T12 reconciles public
guides. No worker edits workflow controls. Each task targets
one 24-step turn, allocating approximately 4 steps to startup/inspection, 15 to
implementation, 4 to focused verification, and 1 to reporting; actual work and
checks must fit the worker limit rather than treating these estimates as evidence.

T03 supplies a test-only fixture in `audit_scheduling_fixture_test.go`: a
mutex-protected `audit.Repository` implementing the exact production interface,
with two eligible ordered entries and inspectable progress/repair calls; a
channel-controlled local `audit.LocalFiles` reader that exposes opened, release
and closed signals; and construction/cleanup helpers for an engine, gate,
single-entry real auditor, manual tick channel and joined loop. Expose snapshots
under the mutex, not shared mutable fields. T04/T05 may construct their own
controlled remote `audit.Remote` response implementing the existing interface;
do not generalize the engine auditor. T06 uses the real DAV client and admission
against a local HTTP server; it may use the T03 repository/loop helper. Handshake
on reader entry and completion, never infer ordering from a long sleep. Enforce
bounded failure deadlines and cleanup/join all goroutines. These tests use small
matching bodies, not a real 12-GB file or hour-long wait.

T07 supplies `audit_overlap_fixture_linux_test.go`, including a reusable
replacement-overlap setup returning the live repository, guard, path,
replacement entry and bytes after the audit joins: use
`createReconciliationLinuxStorageFixture`, `volume.Open`, `state.OpenRepository`,
real admission, staging and publisher; publish an owned file with known digest,
and seed a known pre-item cursor using `AdvanceAuditProgress` if needed to skip
root. A test-only controlled `audit.Remote` signals after selection on OpenAudit
and blocks a valid-length mismatching body until released. Run the real auditor
under an admitted gate reservation, Pause while the read is blocked, mutate
through the real publisher, release and join before storage close. T07 extends
the existing publication fixture pattern to accept different payloads rather
than changing its other callers. Check `GetEntry`, mirror bytes,
`HasAuditRepair`, `GetWork` and `GetAuditProgress` against explicit baselines.
T08 reuses that fixture and uses `ConfigureAbsencePolicy`, two complete
directory listings each followed by a stable `CompleteDirectoryCheck`, and
`DeleteOwned` with a confirmed repeated-absence candidate. Resolve unrelated
fixture descendant work so checks can complete. Capture the work baseline after
deletion and before audit release, distinguishing scan/deletion work from new
audit work. If the removal contract or assertion fails, retain evidence and
reopen the relevant design/implementation rather than weakening the test.
Replacement queues current path ownership and a fresh parent scan, not a stale
byte publication; removal makes `QueueAuditRepair` fail before cursor advance.
Neither test claims snapshot isolation or covers every possible interleaving.

T09 supplies a test-only Linux composition fixture based on
`newPublisherRecoveryFixture(t, 1)`, its in-process TLS/DAV server, real
`openEngine` and checked engine cleanup. This existing fixture requires a local
CA bundle, at least 96 available descriptors, and more than 1 GiB plus 1 MiB of
free scratch space; it needs no Compose. Actual `syncOnce` must reconcile its
one file and run both real audits; root plus file produce a two-entry batch at
one worker. Confirm the owned file and exact progress rather than inferring
sizing from the budget helper. T10 reuses the fixture, creates a known root and
file observation through real scan APIs, then blocks the server's initial root
PROPFIND until cancellation as in `publisher_maintenance_linux_test.go`.
Waiting for that request establishes that `serve` reached its scheduler after
the audit workers were launched. Cancel and join `serve`, keep the engine open,
then run exactly one batch on the auditor actually installed by serve and check
its one-entry durable advance. Source inspection must also verify installation
occurs before worker launch; the post-stop batch alone does not prove timing.
No real minute tick, live Nextcloud or test replacement of the auditor is used.

T11 reruns the T07 overlap helper on a fresh fixture. Resolve any preexisting
target content work before the audit, retain the repair marker and capture the
published entry. Assert no target content work after enqueue or provisional
listing. Commit a fresh listing with self and the current file observation
unchanged in all comparison fields (path, kind, identity, validator, size,
checksum, encryption and modified time). `CommitDirectoryScan` must schedule
`WorkContent` through its forced-audit-repair branch, retain the marker and
leave replacement bytes and ownership intact. This establishes durable fresh
parent scheduling, not transfer completion or snapshot isolation.

Host unit checks need pinned Go 1.27.4 and no external service. Existing real
guarded-storage/reopen/large-stream harness tests require Linux; full Linux race
tests are a separate final check, not evidence supplied by macOS. Native Linux
is sufficient; on macOS the gate can use its pinned `golang:1.27.4` local Linux
ARM64 container. The opt-in real >4-GiB test is not newly required: this change
does not alter hashing/counting/storage extents; report its normal skip honestly.
The existing small Linux stream harness remains included in the full suite.

Compose functional validation uses `scripts/integration.sh`, isolated
Nextcloud/TLS fixtures and disposable volumes. It requires local Docker,
Compose v2, openssl, ARM64 and access to images/dependencies; it checks lifecycle
regressions, not the repeated-poll assertion established by deterministic tests.
Keep its suite unchanged; no new functional scenario is being claimed.

Documentation validation requires local Docker with the prebuilt image pinned
in `scripts/check-docs.sh`:
`jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4`.
Acquire the image separately if absent (network may be needed); the validation
does not acquire it. Site builds/checks run offline with read-only repository
input, disposable writable scratch under TMPDIR, and a 256-MiB container tmpfs.
Ensure enough free scratch for root/subpath builds and fixtures and host Python
3 for the checkers. Do not install host Ruby/Bundler/Node/npm. Missing
Docker/image/scratch prerequisites block the check, never count as a pass.
No visual/interaction changes are intended, so browser review is not a substitute
for or an additional required acceptance gate.

## Risks / Trade-offs

- A very long file delays sync with scarce request capacity → disclose this
  deliberate trade-off and test release/cancellation, not a fictitious deadline.
- Leaving the original multi-entry batch active would prolong interference →
  serve uses exactly one entry per admission and rechecks between entries.
- Globally setting BatchSize to one would change sync-once and reduce throughput
  → preserve one-shot sizing and reuse its current budget across per-tick items.
- Sustained foreground traffic or transport errors can still prevent completion
  → promise removal of poll-induced restart only, not universal audit liveness.
- A loop may spin on a not-due/completed cycle or closed tick channel → explicit
  stop conditions and deterministic regressions.

## Migration Plan

No data migration, re-enrollment or configuration change. Deploy through normal
clean stop/start; interrupted work resumes under existing item-level rules.
Rollback needs no schema downgrade, but restores the starvation behavior.
During final spec synchronization/archive, the primary reconciles the
architecture map's old "Active sync cancels audit reads" assessment with the
implemented file-boundary admission policy; this is product context, not a
worker assignment to workflow controls.
