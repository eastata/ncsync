# Tasks

> **CANCELED — DO NOT EXECUTE.** Checkboxes and execution reports below record
> historical work, not current authorization. The implementation was removed
> from the build and retained as text under
> `../../records/large-file-failed-approach/implementation/`.

## 1. Policy repository

This stage replaces original T01–T04, state-success work from T17, schema-storage work from T18 and independent logger work from T12/T13/T17 in `large-file-restricted-mode`. It must finish and archive before that change starts. No workflow-control edits. Each task normally budgets 4 startup, 12 implementation, 6 verification and 2 reporting steps (24 total); bounded gates longer than a worker's 90 seconds run under the supervisor's 900-second limit. Estimates are not measured guarantees. Stop to replan if a scoped task cannot fit; no planned exhaustion rounds.

Checks below are required commands, not claims of final-tree passes. Whole-package checks run actual regressions without speculative name filters, except the explicitly named Linux regressions. Production and fake interfaces change together. Each accepted task publishes its concrete small interface handoff for dependents. T18 and T01 are accepted after the bounded repair and supervisor re-review; preserve their attempts and evidence. T02 is blocked pending the decomposition and milestone-boundary decision described in design F2; its retained contract is not ready for delegation. Task IDs preserve existing journal history and T17 remains the last documentation task.

- [x] T01: Define policy snapshots and contextual capability evidence
  Scope: `internal/largefile/policy.go`, `internal/largefile/policy_test.go`, `internal/largefile/limits_linux.go`, `internal/largefile/limits_other.go`.
  Acceptance: Implement F1 snapshot/evidence/outcome/gate and injected process-limit reader. Assert exact threshold, signed-int64 arithmetic, all-branch/cycle-bounded classification, unknown-origin/HTTP non-evidence, finite/infinite/zero limits and EFBIG joined with EIO/ENOSPC/cancellation. Never raise limits or probe disk. Non-Linux explicitly reports unavailable.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/largefile`.

- [x] T18: Repair bounded error traversal safety
  Scope: `internal/largefile/policy.go`, `internal/largefile/policy_test.go`.
  Acceptance: Use retained partial T01 interfaces without requiring T01 acceptance. Fail closed on incomplete/cyclic traversal before capacity, cancellation or capability, retaining cause and incomplete marker. Guard active-path map operations and shallow equality on actual value comparability, including target; still traverse and shallow-match non-comparable nodes, with budget-bounded cycles. Assert no panic for a statically comparable error struct whose `any` holds `[]byte` and for a directly non-comparable error: unknown terminal defers, transparent EIO wrapper is serious, qualifying EFBIG wrapper and shallow `Is` match restrict, with original cause retained and joined serious precedence. Assert over-budget trees with earlier ENOSPC or cancellation and later unvisited EIO, plus comparable and non-comparable cycles with earlier ENOSPC or cancellation, return serious/incomplete; complete acyclic joined serious, capacity and cancellation preserve ordering and error identity. Never use unbounded `errors.Is` on cyclic inputs. Supervisor re-reviews all original T01 acceptance after T18 passes; no runtime, policy lifecycle or limit-reader edits.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/largefile`.

- [ ] T02: Add exact schema-11 open and prior-schema upgrade contracts
  Scope: `internal/state/repository.go`, `internal/state/reconciliation_schema.go`, `internal/state/reconciliation_success.go`, `internal/state/large_file_schema.go`, `internal/state/large_file_schema_test.go`, `docs/usage/operations.md`.
  Acceptance: Depends T01; F2 exact frozen 9/10 fixtures, strict new DDL/indexes/data structs and atomic 9/10→11 open/read-only inspection. Own LastReconciliationSuccess version dispatch: 9 unknown, 10/11 validated singleton, unsupported/malformed errors; do not change RecordReconciliationSuccess blockers here. Assert exact saved schema-10 timestamp through public LastReconciliationSuccess on a frozen read-only fixture with unchanged version/artifact bytes from before open through checked close, plus 9 unknown and 11 known/unknown/malformed. Preserve numeric states; assert identity/malformed/future refusal without writes and injected transaction prior-or-11 recovery. Publish structs/column constraints for T03–T10. Add whole-allocation backup/rollback guidance without advertising payload-cap removal; no policy lifecycle SQL here.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state`.

- [ ] T03: Commit compare-observation ledger transitions and aggregate deltas
  Scope: `internal/state/large_file_ledger.go`, `internal/state/large_file_ledger_test.go`.
  Acceptance: Depends T02; implement F3 IgnoreLargeFile/ClearIgnoredLargeFile and transaction-local helpers, including immutable outbox insertion, independent revision and checked count/known/unknown deltas. Assert atomic matching-work retirement, idempotent unchanged polls, generation/observation stale refusal, concurrent newer-work retention, explicit overflow and rollback on write/sequence exhaustion. Saturated removals mark recompute pending; do not implement recompute/pages/activation here.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state`.

- [ ] T04: Activate restriction and resume bounded classification
  Scope: `internal/state/large_file_policy.go`, `internal/state/large_file_policy_test.go`.
  Acceptance: Depends T03; implement F3 LargeFilePolicy/ActivateLargeFileRestriction/ClassifyLargeFilesPage with gate-write→transaction order and indexed ≤128-row generation cursor. Assert single activation under races, durable pending-classification state immediately at activation, source scope, interrupted/reopened pages and storage failure identity. Publish committed generation/cursor for T05's separately owned immediate DueWork fence. Use T03 helpers; no query integration, runtime activation or clear/requeue implementation.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state`.

- [ ] T05: Fence due-work selection before bounded classification
  Scope: `internal/state/repository.go`, `internal/state/large_file_eligibility.go`, `internal/state/large_file_eligibility_test.go`.
  Acceptance: Depends T04; implement F3's existing DueWork signature with policy/current-entry/active-generation matching-ignore predicate in one SQL snapshot before LIMIT/cursor; publish reusable transaction-local predicate for T09. With ≥257 oversized queued current observations before small due work, assert first eligible page returns small work immediately after activation before any classification, during a ≤128-row page, after checked reopen with pending classification, and after completion. Assert bounded exclusive cursor pages, normal-mode legacy results, exact threshold/unknown/stale-identity/encrypted/non-content cases and storage errors. Raw GetWork/HasWork retain unresolved rows; pending classification is not complete coverage. No descendant/scan mutation, caller/fake signature change, runtime activation or publisher fence.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state`.

- [ ] T06: Implement explicit generation reset and restart-safe requeue
  Scope: `internal/state/large_file_requeue.go`, `internal/state/large_file_requeue_test.go`.
  Acceptance: Depends T04/T05; implement F3 ClearLargeFileRestriction/RequeueLargeFilesPage, commit normal-generation cursor before pages, compare latest observations and preserve checkpoint/intent ownership. Assert repeated clear preserves cursor, interruption resumes, newer work is not erased and reactivation supersedes old requeue. No operator command or automatic background probe.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state`.

- [ ] T07: Provide bounded revision-consistent pages and summary recomputation
  Scope: `internal/state/large_file_summary.go`, `internal/state/large_file_summary_test.go`.
  Acceptance: Depends T06; implement F3 LargeFileSummary/IgnoredLargeFilesPage/RecomputeLargeFileSummaryPage. Assert stable complete pagination with >128 rows, identity/generation/revision stale rejection, bounded bytes and unknown bounds, no status full-table SUM, overflow retained until revision-consistent recompute; insertion/removal during recompute restarts safely. Summary includes logical pending classification and requeue without falsely claiming completeness.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state`.

- [ ] T08: Expose ordered durable diagnostic read and compare-ack APIs
  Scope: `internal/state/large_file_diagnostics.go`, `internal/state/large_file_diagnostics_test.go`.
  Acceptance: Depends T03/T07; implement F3 LargeFileDiagnosticsPage/AcknowledgeLargeFileDiagnostic against T03 events. Assert bounded event/chunk pages, invalid/out-of-order/stale ack refusal, removed-row tombstones, reopen resume and pruning of fully acknowledged history only. No sink, logger pump or implicit delivery acknowledgment.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state`.

- [ ] T09: Integrate ignored presence with scan and descendant transactions
  Scope: `internal/state/repository.go`, `internal/state/large_file_scan.go`, `internal/state/large_file_scan_test.go`.
  Acceptance: Depends T04–T08; implement F4 transaction-local scan adapters; reuse T05 predicate in HasWorkBelow, DeferWhileDescendants and CompleteDirectoryCheck's transaction-local descendant query. Assert unchanged ignores do not recreate work, 56 ignored descendants/nine parent checks drain eligible work, and shrink/version/rename/type/removal reclassify. Before classification completes, assert parents can drain eligible descendants without erasing raw unresolved work or classification evidence. Incomplete listings never remove evidence; present ignored content never authorizes absence/deletion; existing encrypted precedence/absence assertions remain. Do not change T05 DueWork interface or raw HasWork semantics. Runtime policy remains normal.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state`.

- [ ] T10: Extend atomic complete-success blockers
  Scope: `internal/state/reconciliation_success.go`, `internal/state/large_file_success_test.go`.
  Acceptance: Depends T09; add ignored/classification/requeue blockers in the existing F4 success transaction, not preliminary queries. Assert blocked false/nil without age refresh, normal with no ignores can succeed, concurrent ignore/repair ordered before-or-after commit, and VFS/cancellation/close errors retain identity. Preserve T02's 9/10/11 public history-reader compatibility; no runtime/scheduler/latch rewrite.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state`.

- [ ] T11: Verify schema upgrades on real guarded Linux storage
  Scope: `internal/state/large_file_schema_linux_test.go`.
  Acceptance: Depends T10; add TestLargeFileSchemaStorage with frozen 9/10 fixtures in guarded disposable directories. Assert exact state/ownership/success preservation, normal policy, schema-10 saved history through public LastReconciliationSuccess during read-only byte-unchanged inspection, valid prior-or-11 reopening and future/malformed refusal. Use existing guard/VFS safety helpers. No end-to-end transfer, rlimit, logging, operator-command or incident-queue integration in this task.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./internal/state -run '^TestLargeFileSchemaStorage$'`.

- [ ] T19: Preserve guarded CLI schema compatibility regression
  Scope: `cmd/ncsync/reconciliation_linux_test.go`, `cmd/ncsync/reconciliation_schema_fixture_linux_test.go`.
  Acceptance: Depends T02 and T11; update TestReconciliationSuccessStorageCompatibility for F2 using independent frozen schema-9 writer DDL, not a current schema stripped of selected tables. Seed matching enrolled identity and pending work in disposable test storage, preserving existing fixture consumers. Assert schema-9 offline null status and unchanged index/mirror bytes, writable upgrade to schema 11 with identity, work, unknown history and mirror preserved through checked close/reopen; fresh schema-11 null status and repeated guarded opens; unsupported-version and mismatched-identity refusal with unchanged evidence. Keep schema-9 fixture exact for identity-refusal coverage; update stale schema-10 descriptions. No production changes or weakening of existing assertions.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestReconciliationSuccessStorageCompatibility$'`.

## 2. Independent finite diagnostics

- [ ] T12: Define recognized finite fields and lossless bounded typed records
  Scope: `internal/diagnostics/logging.go`, `internal/diagnostics/logging_contract.go`, `internal/diagnostics/logging_contract_test.go`.
  Acceptance: Depends T01 only; implement F5 enums and typed source-relative size/path chunk encoding. Assert every allowed class/reason/operation/retry field survives, external secrets redact, secret-looking legitimate filenames survive and Unicode/control/non-UTF-8 long paths reconstruct from records each ≤2048 encoded bytes including envelope. Keep ordinary messages bounded; no sink ack or suppression rewrite.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/diagnostics`.

- [ ] T13: Suppress and recover by finite failure identity
  Scope: `internal/diagnostics/logging.go`, `internal/diagnostics/suppression_test.go`.
  Acceptance: Depends T12; implement F5 fixed reason/operation buckets, first/last/summary context, matching recovery and bounded priority allowance for unrelated failures. Assert distinct same-component/severity failures both surface, summaries keep finite actionable identity/retry_after and recovery affects only matching bucket; unknown attrs cannot grow per-path buckets. No runtime or durable delivery changes.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/diagnostics`.

- [ ] T14: Adapt existing runtime and push diagnostic sites
  Scope: `cmd/ncsync/loop.go`, `cmd/ncsync/runtime.go`, `cmd/ncsync/logging_contract_test.go`, `internal/push/listener.go`, `internal/push/logging_contract_test.go`.
  Acceptance: Depends T13; narrow F5 adapters/call-site edits only: explicit component, class distinct from outcome, retry_after, recognized matching recovery and actual error passed into StateWaiting. Tests exercise existing failure/recovery sites with the real bounded handler and assert no known class becomes other and unrelated failures remain visible. Do not change synchronous scheduling, success recording, activation or pump lifecycle.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync ./internal/push ./internal/diagnostics`.

## 3. Separately tested functional fixture tools

- [ ] T15: Build the bounded disposable DAV fixture
  Scope: `scripts/large-file-fixture/dav/**`.
  Acceptance: Depends T01; implement F6 pass-through proxy, bounded fixed-root/depth oversized metadata injection and GET/control counters, disabled by default. Host in-process Nextcloud stub tests assert real small-byte forwarding, exact synthetic size/validator, no large body, caps/partial/alias refusal, reset/coalesced counters and no credential output. No Compose/TLS wiring, state mutation, scenario runner or production fault switch.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./scripts/large-file-fixture/dav`.

- [ ] T16: Build the stopped guarded fixture activation harness
  Scope: `scripts/large-file-fixture/seed/**`.
  Acceptance: Depends T04/T11; implement F6 manifest-scoped fixture harness with config/guard/repository/replay/activation/checked-close adapters. Linux disposable-storage tests assert manifest/identity refusal without mutation, exclusive live-writer refusal, fixed typed seed evidence, persisted mode on reopen and no SQL/re-enrollment. Keep helper out of production image; no proxy/runner/status/clear command.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./scripts/large-file-fixture/seed`.

## 4. Documentation

- [ ] T17: Reconcile documentation
  Scope: `docs/**`.
  Acceptance: Compare the proposal and implemented changes with `docs/`; update affected guides or record why no update is needed; build the site.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`.

## Final validation

Future final-tree checks, not planning evidence:

| Category | Environment / prerequisite | Command |
| --- | --- | --- |
| host-unit/static | host pinned Go | `go vet ./...` |
| host-unit/static | host pinned linter provisioning | `make lint` |
| host-unit + linux-storage | **linux**, full Go suite; no separate host pass claimed | `go test -race ./...` |
| workflow-control | host Python, local workflow only | `make workflow-test` |
| compose-functional | local Docker/Compose v2, openssl, disposable existing suite; image/dependency acquisition may use network | `scripts/integration.sh` |
| documentation-build | host-toolchain, local Docker, pinned pre-acquired image, disposable scratch; offline check | `scripts/check-docs.sh` |

- `go vet ./...`
- `make lint`
- `go test -race ./...`
- `make workflow-test`
- `scripts/integration.sh`
- `scripts/check-docs.sh`

## Linux validation

Native Linux with repository guard prerequisites suffices; no Compose or external service. On macOS the unchanged helper uses a **local** Unix-socket Docker daemon and pinned `golang:1.27.4` Linux ARM64 image, read-only source and disposable Go caches; image/dependency acquisition may need network. This is the helper's actual route, not an application dependency. Exact command identity selects Linux; neither command below is advertised as host evidence. Skips/exclusions and unavailable Linux infrastructure are not passes.

- `go test -race ./internal/state -run '^TestLargeFileSchemaStorage$'`
- `go test -race ./cmd/ncsync -run '^TestReconciliationSuccessStorageCompatibility$'`
- `go test -race ./scripts/large-file-fixture/seed`
- `go test -race ./...`

## Documentation build prerequisites

Acquire `jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4` into the local Docker daemon separately; acquisition may use network. `scripts/check-docs.sh` then runs offline with read-only inputs, two disposable outputs and 256 MiB tmpfs. Supply disposable `TMPDIR` and Docker scratch/storage capacity. No host Ruby/Bundler/Node/npm. Missing daemon/image/space or skipped builds are not passes.

## Workflow follow-up

- Stop after planning. Review this prerequisite and companion separately; no implementation is authorized by their planning reports.
- Apply/verify/archive this stage first. Refresh companion permanent dependencies and concrete handoff after archive, reconcile changed requirements, and obtain current review before companion apply.
- Retain the existing execution journal, accepted T18/T01, attempts, check evidence and limits. After replanning and approved review, reconcile affected tasks and the full execution order before apply resumes; no journal reset or additional T01 worker.
