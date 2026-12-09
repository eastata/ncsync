# Tasks

Current revision: T07/T08 checkmarks below retain historical progress only.
Their status/recovery acceptance and dependent evidence are reopened by design
section 7; T13-T16 supply the correction and require explicit T07/T08 re-review
after approval. No checkbox is changed or new acceptance claimed during planning.

## 1. Persistence

- [x] T01: Add schema 10 and bounded schema 9 compatibility
  Scope: `internal/state/repository.go`, `internal/state/reconciliation_schema.go`, `internal/state/reconciliation_schema_test.go`, `docs/developer/index.md`, `docs/usage/operations.md`
  Acceptance: Create unknown singleton for fresh v10; validate identity and complete legacy shape before transactional 9-to-10 addition/version advance; enforce DELETE/FULL before upgrade; reject unsupported/malformed state; permit strictly read-only v9 inspection with unknown history; tests cover fresh/open/reopen, identity/application/version refusal, preserved representative old records, and unchanged v9 inspection bytes. Update existing integration and everyday-update warnings with the narrow supported upgrade, clean-stop/coherent-backup prerequisite and downgrade limitation; keep one canonical backup/upgrade explanation and link to it.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state -run '^TestReconciliationSchema$'`, `go vet ./...`

- [x] T02: Verify interrupted upgrades through the confined SQLite VFS
  Scope: `internal/state/reconciliation_schema_test.go`, `internal/state/reconciliation_storage_test.go`, `internal/state/reconciliation_schema.go`, `internal/state/repository.go`
  Acceptance: Depends on T01; disposable host-file storageAccess fixture exercises the production VFS and upgrade, injects write/sync/commit-path/close failures, and verifies error visibility and recovery to valid 9 or complete 10 with identity and pending work preserved; rollback/journal recovery is real SQLite, not fake return values; no accepted mixed schema or destructive fallback. Make only attributable scoped upgrade repairs.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state -run '^TestReconciliationUpgradeRecovery$'`

- [x] T03: Add atomic complete-success storage operations
  Scope: `internal/state/reconciliation_success.go`, `internal/state/reconciliation_success_test.go`, `internal/state/reconciliation_storage_test.go`
  Acceptance: Depends on T01/T02; retain and inspect existing LastReconciliationSuccess and RecordReconciliationSuccess per design; real SQLite cases cover unknown/known/malformed values, canceled context before entry and during journal write with prior timestamp preserved across reopen, all work including future/excluded, holds, repair markers, intent states 1/2 versus published 3, and successful reopen; failed commits never claim success and errors retain identity. Concurrent repair ordering is independently required by T04, not accepted from the existing started-channel test. Supervisor-only re-review of stopped work: no further T03 implementation turn.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state -run '^TestReconciliationSuccess(Store|FailureReopen)$'`, `make lint`

- [x] T04: Prove competing repair and completion connection admission
  Scope: `internal/state/reconciliation_success_test.go`
  Acceptance: Depends on re-reviewed T03 and unchanged T01/T02; replace the existing RepairOrdering started-channel handshake using design section 3a. For each commit order, hold the first real transaction at the existing journal-delete barrier, then observe a fresh DB.Stats WaitCount increment from the sole competing public operation while MaxOpenConnections=1, InUse=1 and neither operation has returned, before releasing the barrier. No other DB calls run during observation. Assert repair-first returns false/nil with unknown history; completion-first returns true/nil with timestamp 555; both retain the repair marker and parent work, also after actual close/reopen. Bounded failure deadlines and cleanup release/join every started operation; no sleeps, second writer, production hooks, or production changes.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state -run '^TestReconciliationSuccessRepairOrdering$'`, `make lint`

## 2. Runtime and status

- [x] T05: Add bounded pass helper and age arithmetic
  Scope: `cmd/ncsync/reconciliation_success.go`, `cmd/ncsync/reconciliation_success_test.go`
  Acceptance: Depends on T03 interface and T04 ordering evidence; helper invokes record only after error-free uncanceled pass, maps blocked record to ErrIncomplete and propagates storage errors; tests check cancellation after prerequisite/record query using compatible store barriers, no retroactive invalidation after successful commit, and no optimistic cache result; pure nullable age tests cover unknown, exact zero, fractional ceil, 60-second boundary, future timestamp, invalid clocks and int64 boundaries without overflow.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^TestReconciliationSuccess(Pass|Age)$'`

- [x] T06: Record one-shot reconciliation independently of routine audits
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/reconciliation_success.go`, `cmd/ncsync/reconciliation_once_test.go`
  Acceptance: Depends on T03-T05; wrap the existing one-shot reconciliation before audit batches; success records once, pass errors/cancellation/blockers never refresh, audit-only failures do not erase success, later repair enqueue remains later work and final one-shot checks stay incomplete; persistence failure follows existing command error policy with completed mirror work retained; injectable orchestration tests run without Linux guard or remote services.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^TestReconciliationSuccessOnce$'`

- [x] T07: Integrate continuous passes without changing push or audit protocols
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/reconciliation_success.go`, `cmd/ncsync/reconciliation_serve_test.go`, `cmd/ncsync/loop_test.go`
  Acceptance: Depends on T03-T06; serve records in its Run callback before refreshing post-pass status, with the pre-record publication fence and sticky record-error session latch in design section 7. Deterministic scheduler/harness tests cover success, pass failure, persistence-error session replacement (including non-errno errors), cancellation, storage-session recovery and no refresh on probe/idle/push-ready alone; queued hint still requests follow-up without timestamp invalidation. T14-T16 supply corrected implementation/evidence before this task can be reaccepted; do not modify listener admission, scheduler ownership, auditGate or enqueue contracts.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^(TestReconciliationSuccessServe|TestSchedulerRetriesWithoutPush|TestSchedulerReturnsStorageRecovery)$'`, `make lint`

- [x] T08: Expose continuously computed nullable live and offline age
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/reconciliation_success.go`, `cmd/ncsync/reconciliation_status_test.go`, `docs/reference/status.md`, `docs/usage/operations.md`
  Acceptance: Depends on T03-T07; nullable JSON field is always present; live snapshots cache durable evidence not numeric age and recompute generated_at/age with one response time, no endpoint SQL/network/write; offline reads use same helper; live decode/re-encode preserves value. All Replace/Snapshot paths honor design section 7's pending-publication fence and sticky failed-session null/unavailable latch, including delayed candidate-bearing refreshes; same-session reads never restore trust after record error. T14-T16 supply corrected implementation/evidence before reacceptance. Response tests also assert two reads advance without controller refresh, concurrent Replace/Snapshot safety, null/error and numeric JSON, while preserving existing status fields. Document exact label, semantics, unknown/recovery handling, audit distinction, rounding, clocks and polling/outage examples.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^TestReconciliationSuccessStatus$'`, `go vet ./...`, `make lint`

## 3. Cross-component evidence and documentation

- [x] T09: Verify guarded upgrade and offline compatibility on Linux
  Scope: `cmd/ncsync/reconciliation_linux_test.go`, `cmd/ncsync/storage_linux_test.go`
  Acceptance: Depends on T01-T08; use real enrolled guard/repository and existing disposable fixtures to verify v9 offline inspection byte preservation, writable upgrade preserving pending work and identity, v10 first-use null, unchanged mirror bytes, unsupported/identity refusal, and repeated v10 opening; inspection never upgrades. This is Linux storage evidence, not Compose or physical-power-loss proof.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestReconciliationSuccessStorageCompatibility$'`

T10 is retired, not completed: all three attempts and checks/0069-0073 remain
historical evidence. Its remaining work is decomposed into T11/T12 below; do not
launch a fourth T10 turn or reuse its failed check as acceptance.

- [x] T11: Isolate guarded cancellation and own DAV fixture shutdown
  Scope: `cmd/ncsync/reconciliation_linux_test.go`
  Acceptance: Depends on T09 and T03-T08; follow design section 6. Extract the retained cancellation scenario into independent TestReconciliationSuccessStorageCancellation with its own enrolled repository and seeded successful pass. After a request-entered barrier, cancel the real runtime pass and require errors.Is(context.Canceled) and pass join BEFORE releasing the handler. Use an idempotent test-owned release and handler-exited acknowledgement; cleanup releases every handler, cancels/joins started passes, then closes server/client and storage on normal and fatal paths. Never rely only on request.Context cancellation for server shutdown. Verify prior timestamp and mirror bytes immediately and after actual close/reopen. Remove cancellation-only mode/channels from retained restart test without weakening its success/replay/repair/failure assertions. No production or T09 compatibility changes, sleeps, longer worker limits or workflow edits.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race -count=3 -timeout=30s ./cmd/ncsync -run '^TestReconciliationSuccessStorageCancellation$'`

- [x] T12: Verify retained guarded restart and blocker evidence
  Scope: `cmd/ncsync/reconciliation_linux_test.go`
  Acceptance: Depends on T11; re-review and run retained TestReconciliationSuccessStorage, not rewrite it: local DAV success persists through close/reopen; offline status has a PRESENT NON-NULL numeric age including stopped time; deterministic helper check retains exact 48-hour age; valid version-2 prepared directory intent blocks refresh until real publisher replay; queued repair/work blocks guarded recorder, actual publication resolves it and subsequent pass refreshes; malformed DAV failure preserves timestamp and both mirror fixtures immediately and after reopen. Tighten offline JSON presence/null assertions and explicitly verify replayed directory and resolved repair marker, retaining checked close/guard ownership. Preserve T09 assertions. Make only attributable test-fixture/assertion repairs; any production defect or further broad redesign stops for planning. Cancellation proof belongs exclusively to T11.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race -count=1 -timeout=30s ./cmd/ncsync -run '^TestReconciliationSuccessStorage$'`, `go test -race ./cmd/ncsync -run '^TestReconciliationSuccessStorageCompatibility$'`

- [x] T13: Prove a visible candidate after a real VFS record error
  Scope: `internal/state/reconciliation_success_test.go`, `internal/state/reconciliation_storage_test.go`
  Acceptance: Depends on retained T03 API; follow design section 7. Seed prior history, arm the existing journal-close fault only after setup, and exercise the real public recorder/withTx and confined VFS: require false/error preserving the injected error identity while a successful same-session LastReconciliationSuccess returns the candidate, not just the prior value. Verify the actual injected close site fired; no fake transaction, direct error-queue injection or SQL candidate write. Check close errors and actual normal reopen/recovery with valid recovered evidence; do not assume all failures roll back or permit silent close errors. Add only test-fixture observation needed for this one error shape. If the real fixture cannot establish candidate-visible/error, stop for replanning rather than substitute unchanged-on-error evidence. Production state/VFS contracts stay unchanged.
  Category: host-unit
  Environment: host
  Validation: `go test -race -count=3 -timeout=30s ./internal/state -run '^TestReconciliationSuccessUncertainCommit$'`

- [x] T14: Fence live publication across uncertain record outcomes
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/reconciliation_success.go`, `cmd/ncsync/reconciliation_serve_test.go`, `docs/reference/status.md`
  Acceptance: Depends on T13 and retained T05-T08 interfaces; implement the indivisible serve recorder decorator and mutex-owned status fence/latch per design section 7. Fence before calling the real recorder; clear evidence through all Replace/Snapshot paths while recording; atomically latch null/unavailable on ANY record error before post-pass refresh/return. Preserve original error identity plus recovery marker, wire serve StorageFailure to recognize that marker, and never retry recording or reset trust in the failed session. Success/blocker finish does not restore discarded evidence; only post-pass reliable refresh repopulates it. No SQL/callback under status mutex, endpoint SQL, scheduler protocol, auditGate, repository or one-shot changes. Focused test uses a compatible candidate-visible-on-error recorder and deterministic barriers before return and before scheduler handling; assert pending null, latched null/unavailable, true/nil and false/nil controls, unchanged ordinary pass-error policy and recovery-marker classification. Adapt existing serve retry tests to replacement-session recovery policy. Explain temporary unknown and validated-reopen policy in the canonical status reference.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^TestReconciliationSuccessPublicationFence$'`, `go test -race ./cmd/ncsync -run '^(TestReconciliationSuccessServe|TestSchedulerRetriesWithoutPush|TestSchedulerReturnsStorageRecovery)$'`, `go test -race ./cmd/ncsync -run '^TestReconciliationSuccessStatus$'`, `go vet ./...`, `make lint`

- [x] T15: Reject stale refreshes during concurrent live status reads
  Scope: `cmd/ncsync/reconciliation_status_test.go`, `cmd/ncsync/reconciliation_serve_test.go`
  Acceptance: Depends on T14; use the real status store and in-process live endpoint with candidate-visible-on-error recorder. Acknowledged barriers hold record after candidate mutation and hold error handling before scheduler recovery; a separate collector captures candidate evidence during recording and delays Replace until after the error latch. Concurrent endpoint reads at each boundary must encode a PRESENT JSON null, never candidate age; after error require unavailable readiness/incomplete coverage even after repeated ready Replace, controller-like updates and successful same-session reads. Require cache evidence cleared, response-time generated_at and no endpoint repository calls; reads copied before the fence may retain only prior trusted history. Also cover latch permanence against another attempted record, and successful/blocked controls without false session failure. Join all readers, collector, pass and endpoint on fatal/normal paths; no sleeps, production hooks or elapsed-time ordering.
  Category: host-unit
  Environment: host
  Validation: `go test -race -count=3 -timeout=30s ./cmd/ncsync -run '^TestReconciliationSuccessLiveUncertainty$'`

- [x] T16: Verify checked session replacement before trustworthy reload
  Scope: `cmd/ncsync/reconciliation_recovery_test.go`, `cmd/ncsync/reconciliation_serve_test.go`
  Acceptance: Depends on T13-T15; run production runContinuousSessions with a compact continuousSession harness using the real pass decorator/status store and compatible recorder. Assert candidate-visible record error (EIO and non-errno) exits its scheduler with identity preserved; harness serve owns a barrier-controlled worker, cancels/joins it before returning, and close asserts that join occurred. Replacement open is forbidden until serve returns and checked close succeeds. Keep old store latched forever; only fresh replacement store after successful modeled identity/schema/replay/read may serve recovered prior/candidate/legitimate-unknown evidence without a new record. Negative subcases fail close, identity/open, replay and timestamp reload: no ready numeric publication and no replacement after failed close. Acknowledge worker/close/open/reload events rather than infer ordering from delay; cancellation releases/joins all started sessions/endpoints. Harness proves runtime orchestration, not real Linux guard validation or physical durability; T13 supplies actual SQLite outcome/reopen evidence. No production changes or larger integration fixture.
  Category: host-unit
  Environment: host
  Validation: `go test -race -count=3 -timeout=30s ./cmd/ncsync -run '^TestReconciliationSuccessSessionReload$'`

- [x] T17: Assert success age in the existing Compose lifecycle
  Scope: `scripts/integration.sh`
  Acceptance: Depends on re-reviewed T07/T08 and T09/T11-T16; strengthen existing post-sync and stopped/restarted profile status checks to require a present nonnegative integer age after successful fixture reconciliation, never accepting null or missing as zero; retain byte comparisons, isolated credentials, readiness, lifecycle and cleanup; no new outage/push scenario, dependency or production side effect; reuse the current ordered suite rather than creating another runner.
  Category: compose-functional
  Environment: compose
  Validation: `scripts/integration.sh`

- [x] T18: Reconcile documentation
  Scope: `docs/**`
  Acceptance: Compare the proposal and implemented changes with `docs/`; update affected guides or record why no update is needed; build the site.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

## Dependencies and execution constraints

Execute in listed order. Each task owns its tests and affected documentation;
T18 is reconciliation, not a deferral of T01/T08/T14 guidance. Interfaces and
non-goals are in design.md sections 2-7 (including 3a); compact packets must include those
excerpts and specific predecessor facts, not whole specifications.
Each task is budgeted for one 24-step inexpensive turn: 3 startup, 14 useful
implementation, 6 verification, 1 reporting. Supervisor owns workflow-control
commands and final checks; workers never edit controls or mark checkboxes.

Earlier T03 replan reconciliation (historical, already applied): T01/T02 contracts and checked state were unchanged. T03
retains all three attempts and is eligible only for supervisor re-review of its
existing API/store/failure work, never a fourth worker turn. New T04 isolates
the missing overlap proof to one test file and a specified observation interface.
Previously queued T04-T11 become T05-T12 respectively; none had worker attempts.
This is a changed decomposition, not a reset or relaunch of the old broad T03.
After approval, the supervisor must explicitly reconcile changed contracts
T03-T12 with the retained execution journal before re-review/continuation.
Keep all seven prior launches, failures, logs and source evidence. T03/T04 and
dependent acceptance need current approved checks; old passes do not prove the
new contracts. If existing T03 work cannot be accepted without production
changes, stop for planning rather than spending a fourth turn or widening T04.

Previous T10 replan: preserve historical T01-T09 checkboxes, all 23
launches (including exhausted T03/T10), failures and logs; final-tree checks
remain necessary. Remove T10 from active contracts so ordinary reconciliation
retires its blocked state without erasing attempts. Former unattempted Compose
T11 and docs T12 move to T13/T14; new T11/T12 have no prior attempts.
After separately requested review, apply explicitly reconciles current
T11-T14, retaining source and history. This phase does not reconcile execution,
accept tasks, reset budgets or launch workers. T11 is a one-file cancellation
lifecycle extraction/repair; T12 reuses retained restart coverage with concrete
assertion improvements. Neither is another broad T10 implementation turn.
Diagnostic evidence and exact packet interfaces are in design section 6 and
reports/t10-timeout-diagnostic.log. Workers do not reread execution history.

Current uncertainty replan supersedes earlier acceptance-preservation statements
for T07/T08. Reopen their acceptance/evidence via ordinary apply reconciliation
after a separately requested review approves; do not erase attempts or interpret
existing checkmarks/passes as meeting the revised boundary. T13-T16 are four
bounded new contracts: real storage error shape; indivisible runtime fence and
controls; live stale-refresh regression; replacement-session ordering. Each
targets one normal 24-step turn, not an extension of exhausted T03/T10.
T11/T12 remain test-only. Former UNATTEMPTED T13 Compose/T14 docs map to T17/T18;
explicitly reconcile T07/T08 and T11-T18, including those ID/contract changes,
before continuation. Retain all source, failures, logs and 23 launches; no budget
reset. Re-review T07/T08 with corrected source and their exact approved checks,
then renew dependent final-tree evidence. T01-T06/T09 product requirements remain
unchanged. Planning performs no execution reconciliation, launches or acceptance.

Named new tests/selectors above are required implementation contracts, not
claims that tests already exist. Use subtests within these exact top-level names
so the approved filters select every promised case. Inspect assertions/output
before acceptance; no-tests or platform-excluded runs do not count.

## Final validation

- `go vet ./...`
- `make lint`
- `make workflow-test`
- `go test -race ./...`
- `go test -race ./cmd/ncsync ./internal/config ./internal/diagnostics`
- `scripts/integration.sh`
- `scripts/check-docs.sh`

Classification: vet/lint are host static gates using pinned Go 1.27.4 and
Makefile-pinned lint; the all-package Go suite is host-unit on macOS and also
includes Linux storage on Linux. `make workflow-test` is workflow-control/host
(Python standard library and mocked APIs). The explicit cmd/config/diagnostics
regression command requires Linux here and is not a Compose test.
Compose-functional/compose needs local Docker/Compose v2, openssl, supported
ARM64 platform, image/Go dependency acquisition and isolated disposable volumes.
Full functional checks are required at feature completion even if a smaller
focused slice already passed.

Documentation-build/host-toolchain requires local Docker and pre-acquired
`jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4`,
Python 3 and writable disposable scratch with space for two site builds and
256 MiB container tmpfs. Image acquisition is a separate potentially networked
prerequisite, not validation. The exact site command runs offline, read-only
source, and root/subpath build/link/fixture checks; no host Ruby/Bundler/Node/npm.
Use the approved session temporary directory via TMPDIR when needed. Missing
Docker/image/space is blocked or not-run evidence, never a pass. No presentation
or interaction changes are planned; browser checks are separate if scope changes.

## Linux validation

- `go test -race ./cmd/ncsync -run '^TestReconciliationSuccessStorageCompatibility$'`
- `go test -race -count=3 -timeout=30s ./cmd/ncsync -run '^TestReconciliationSuccessStorageCancellation$'`
- `go test -race -count=1 -timeout=30s ./cmd/ncsync -run '^TestReconciliationSuccessStorage$'`
- `go test -race ./...`
- `go test -race ./cmd/ncsync ./internal/config ./internal/diagnostics`

Run on native Linux with pinned Go and a filesystem supporting the guard; no
Compose, Nextcloud, mounts or elevated capabilities are required. On macOS,
a pinned local Linux container or VM may supply that environment; record its
identity before checks. A macOS suite pass excludes these regressions.

## Workflow follow-up

- Review only after a current READY_FOR_REVIEW plan record.
- Apply and final application checks require separately requested phases.
- Archive only after current approval, accepted tasks, and final-tree evidence.
