# Tasks

> **CANCELED — DO NOT EXECUTE.** This plan and its prerequisite are historical
> records. Use `../../replanning/large-file-support/requirements.md` instead.

## 1. Payload and notification contracts

All tasks are **unimplemented**. Prerequisite: `large-file-state-foundation` implemented, verified and archived; inspect its accepted API handoff, refresh affected permanent dependencies and obtain current review before this change applies. No requested feature was removed: foundation T01–T11 owns original T01–T04/state-success/schema integration, and foundation T12–T14 owns independent logger work. Its own last task reconciles docs.

Each task targets one 24-step turn **after allowing startup and verification**: default 4 inspection, 12 implementation, 6 verification, 2 report; T03/T04/T06/T07 use 4/11/7/2. Known interfaces and non-goals are below, not deferred integration design. Stop/replan before launch if inspection shows a larger task; no planned exhaustion rounds. Keep production/fake cancellation and resource contracts atomic. No worker may edit workflow controls.

Validation lines are exact future commands, not passes. Every task contains its own first regressions; T16–T18 add narrow real-storage evidence, not first coverage. Whole package host checks intentionally avoid nonexistent filters. Named Linux filters below are explicit required new test names; inspect assertions and actual selection, never accept skip/no-tests. Worker process limit 90 seconds; longer Linux/Compose/final checks run under supervisor 900-second limit, not repeated worker turns.

- [ ] T01: Replace lifetime byte claims with bounded staging windows
  Scope: `internal/resource/admission.go`, `internal/resource/admission_test.go`, `internal/staging/staging.go`, `internal/staging/capacity_test.go`.
  Acceptance: Requires foundation; implement indivisible D4 reservation invariant across real admission/staging/fakes: checked workers×8 MiB unmaterialized pool, materialized claims retired after sync/capacity sample before reacquisition, constant bookkeeping and no all-workers-held admission wait. A5 asserts repeated one-worker windows, unknown concurrent growth, prefix/old replacement not double counted, reserve bytes/inodes and exact-once release/cancellation. Do not remove artifact gates or rewrite resume format.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/resource ./internal/staging`.

- [ ] T02: Remove staging object gates across create growth and resume
  Scope: `internal/staging/staging.go`, `internal/staging/large_file_test.go`, `internal/staging/capacity_test.go`.
  Acceptance: Depends T01; D4 size/offset checks replace 4 GiB lifecycle gates, with contextual actual payload evidence for foundation classifier and safe empty/final resume reservations. A1/A2/A3/A5 assert large Create/Write/OpenOwned/ResumeOwned via bounded fake data, strong owner/digest/tail proof, no unsafe truncate/adopt, checked MaxInt64/partial writes and bounded canceled prefix verification. Preserve checkpoint/publication durability and fixed buffers.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/staging`.

- [ ] T03: Remove transfer arithmetic and framing object ceilings
  Scope: `internal/transfer/transfer.go`, `internal/transfer/large_file_test.go`, `internal/transfer/resume_test.go`, `internal/dav/client.go`, `internal/dav/requirements_test.go`.
  Acceptance: Depends T02; D4 checked int64 read/count/range/checkpoint helpers replace default 4 GiB checks. A1–A4 assert exact metadata/ranges/EOF and no MaxInt64+1, ignored range restart, ETag change and bad checksum/prefix handling. Production arithmetic helpers plus small real hash fixtures avoid hashing GiBs or synthetic invalid Reader counts. No discovery cancellation/policy integration here; retain existing cancellation and publisher contract.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/transfer ./internal/dav`.

- [ ] T04: Add policy-aware cancelable transfer attempt outcomes
  Scope: `internal/transfer/transfer.go`, `internal/transfer/large_file_cancel_test.go`, `internal/transfer/resume_test.go`.
  Acceptance: Depends T03; implement D1/D4a–b immutable snapshot, typed restricted/yield/deferred outcomes and synchronized per-attempt cancellation/body-close hook, atomically updating production and fake contracts. A4/A6/A7 assert policy discovery/header/unknown-crossing decisions, blocked body closes without a read returning, cancel-before-header race, hook stop/join, bounded verified checkpoint or weak restart, checked cleanup and joined serious-error precedence. Distinguish yield cause from shutdown; no manually toggled callback claimed as end-to-end discovery proof.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/transfer`.

- [ ] T05: Fence new publication while preserving committed-intent replay
  Scope: `internal/publisher/publisher.go`, `internal/publisher/large_file_test.go`, `internal/publisher/replay_test.go`.
  Acceptance: Depends T04; D2 publisher-lock→policy-gate→transaction ordering and generation eligibility check immediately around new intent. A1/A10 assert large exact metadata/digests, activation racing pre-intent verification, no new ineligible intent and normal committed replay/old-content retention. Hash outside gate, no adoption shortcut. Restriction refusal is typed, not corruption; unrestricted defaults only in explicit fixtures.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/publisher`.

- [ ] T06: Add reconciliation discovery mailbox and metadata preemption barrier
  Scope: `internal/reconcile/reconciler.go`, `internal/reconcile/discovery.go`, `internal/reconcile/discovery_test.go`, `internal/state/large_file_schedule.go`, `internal/state/large_file_schedule_test.go`.
  Acceptance: Depends T04/T05 and foundation APIs; implement D4a–b RequestDiscovery/full-bit/epoch/wake, select wake/results/cancel while all slots occupied, attempt registry and cancel/join-before-metadata barrier. Indexed size/aging queue selection never loads full cohort; directory traversal exposes changed descendants before same-large redispatch. A6 tests with fake lister/process and shared admission assert sole-slot close/join→metadata→new-small→large order, deep descendant, no attempts increment, no repeated same-epoch cancellation, no-change resumption, full-scan coalescing and metadata/cleanup failure precedence. No controller event forwarding or runtime activation yet.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/reconcile ./internal/state`.

- [ ] T07: Keep discovery events responsive during active serve and one-shot passes
  Scope: `cmd/ncsync/loop.go`, `cmd/ncsync/discovery.go`, `cmd/ncsync/discovery_test.go`, `cmd/ncsync/runtime.go`.
  Acceptance: Depends T06; implement D4a controller single Run goroutine with buffered result and event-select forwarding, serialized probes/transports and cancel/join on shutdown; sync-once run-scoped discovery ticker uses same mailbox and no duplicate serve ticker. A6 integrated host fixtures compose actual scheduler/reconciler/transfer adapters: no prequeued small work, remote change after blocked large GET, separate hint/no-push poll/one-shot cases, max workers and shared requests both 1, close/join→metadata→small publication before large retry, deep change, full tick coalescing and shutdown join. Inject time/events, not sleeps or a manually toggled yield flag. Preserve failed-pass backoff; no status/partial-result rewrite.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync ./internal/reconcile ./internal/transfer`.

- [ ] T08: Integrate restriction activation and eligible reconciliation results
  Scope: `internal/reconcile/reconciler.go`, `internal/reconcile/large_file_test.go`, `cmd/ncsync/runtime.go`, `cmd/ncsync/large_file_runtime_test.go`.
  Acceptance: Depends T05–T07; wire one shared policy/gate through runtime construction; serialize activation and cancel/join affected attempts before successful ignore, then foundation bounded classification/requeue APIs. Restriction-only and yield outcomes bypass RetryWork; storage/persistence/mixed failures retain identity. A7–A10 assert 56+9 incident queue, no unchanged ignored GET/reservation, new-small/parent progress, no immediate large redispatch, attempts stable on yield and no ignore acknowledgment on failed persistence. No CLI/status/scheduler presentation or logger redesign.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/reconcile ./cmd/ncsync`.

## 2. Audit diagnostics and operator behavior

- [ ] T09: Support both large-file audits and restricted repair evidence
  Scope: `internal/audit/audit.go`, `internal/audit/large_file_test.go`, `internal/audit/audit_test.go`.
  Acceptance: Depends T08; D5 bounded int64 hashes, policy-aware remote misses/unknown crossing, retained owned-byte local scrub and repair evidence without ineligible dispatch via foundation API. A2/A11 assert no normal large-metadata cap miss, real small-stream checksums, ignored unowned aggregate incomplete coverage, advancing cursors/no repair storm and serious-error/cancel/rate priority unchanged. No real incident-size hash claimed.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/audit`.

- [ ] T10: Let reclamation batches progress over large artifacts
  Scope: `internal/maintenance/reclaimer.go`, `internal/maintenance/reclaimer_test.go`, `internal/staging/staging.go`, `internal/staging/reclaim_test.go`, `internal/publisher/publisher.go`, `internal/publisher/reclaim_test.go`.
  Acceptance: Depends T02/T05; D5 one-oversized-eligible-item rule is one small shared admission decision applied to orphan/checkpoint/retirement paths, not three new state machines. A12 asserts eventual >4 GiB reclaim, checked counters/stop after item, cancel/wrap/restart and live/unknown/unfinished retention with namespace barrier before cursor. No ownership/maintenance redesign.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/maintenance ./internal/staging ./internal/publisher`.

- [ ] T11: Deliver durable ignored diagnostics with sink acknowledgments
  Scope: `internal/diagnostics/ignored_delivery.go`, `internal/diagnostics/ignored_delivery_test.go`, `internal/diagnostics/logging.go`.
  Acceptance: Depends T08 and foundation logger/outbox APIs; D7 bounded page/chunk pump and narrow handler ack result only after full sink write. A14 asserts reject/rate/partial-write leaves cursor pending, sink-success then commit-failure may duplicate identifiable chunks, long paths/1000+ entries reconstruct, removed tombstones deliver, restart cursor resumes and acknowledged history prunes. Use prerequisite encoding/suppression, no SQL/runtime lifecycle edits, unbounded queues or application log file.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/diagnostics`.

- [ ] T12: Add paginated ignored inspection and stopped recovery commands
  Scope: `cmd/ncsync/cli.go`, `cmd/ncsync/large_file_commands.go`, `cmd/ncsync/large_file_commands_test.go`, `docs/usage/reference.md`.
  Acceptance: Depends T08/T11; implement D7 ignored-files default/max/byte bounds and allocation/generation/revision cursor/private endpoint contract, plus stopped-only retry-large-files guarded writer/recovery/replay/reset. A10/A14 host fakes assert command/flag/exit contracts, stable complete pages/stale restart, live-writer refusal and interrupted/idempotent clear/requeue exit 0 only after commit. Reuse foundation SQL APIs, no direct SQL/re-enrollment. Document commands now; real guarded commands are T18.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync`.

- [ ] T13: Expose truthful bounded normal and restricted snapshots
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/large_file_status.go`, `cmd/ncsync/large_file_status_test.go`, `docs/reference/status.md`.
  Acceptance: Depends T09/T12; D6 shared live/offline assembly reads summary, never full ledger. A15 asserts ready/idle/none for restriction-only eligible completion, unresolved true/incomplete combined coverage, actual unrelated outage separate, exact threshold/count/known/unknown/overflow/null-unavailable values and strict ≤16 KiB decoder parity. Preserve response-time age and uncertainty latch; document fields now, not an unbounded list.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync`.

- [ ] T14: Interpret eligible partial completion without full-success refresh
  Scope: `cmd/ncsync/loop.go`, `cmd/ncsync/large_file_loop_test.go`, `cmd/ncsync/reconciliation_success.go`, `cmd/ncsync/large_file_success_test.go`, `cmd/ncsync/runtime.go`.
  Acceptance: Depends T08/T13; D3/D6 narrow restricted-partial branch skips full-success recorder, returns sync-once exit 3 and leaves serve eligible-idle without retry/recovery/probe loop. A8/A15 assert hints/polls/full scans remain active, age unchanged, real mixed failures follow existing recovery, record uncertainty latch unchanged and audit/maintenance scheduling preserved. State blocker transaction is already foundation T10; no SQL/logging/pump rewrite.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync`.

- [ ] T15: Own diagnostic pump startup shutdown and session replacement
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/ignored_delivery_test.go`.
  Acceptance: Depends T11/T14; D7 adapter-only lifecycle: one bounded pump per verified session, canceled/joined before state close/replacement, bounded logger shutdown and pending flag refreshed. Assert no use-after-close, duplicate pumps or indefinite shutdown on blocked sink; ignored backlog does not suppress unrelated failures or starve audit/maintenance. Use existing F5 finite call sites and T11 pump; no logger algorithms/scheduler semantics/SQL edits.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync ./internal/diagnostics`.

## 3. Narrow real-storage and release evidence

- [ ] T16: Verify sparse artifact and process-limit recovery on Linux
  Scope: `cmd/ncsync/large_file_artifacts_linux_test.go`.
  Acceptance: Depends T02–T05/T10; add TestLargeFileStorageArtifacts using existing guarded disposable-directory helpers, sparse >4 GiB offsets, bounded small checkpoint/intent payloads and subprocess finite rlimit reader. A1/A5/A7/A12 assert exact stat/offset/reserve behavior, contextual limit classification, retained owned checkpoints/old bytes, replay and orphan/checkpoint/retirement cleanup eligibility. No tens-of-GiB hashing, elevated caps, operator commands or incident-queue/status integration; schema upgrade evidence is foundation T11.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestLargeFileStorageArtifacts$'`.

- [ ] T17: Verify persisted restriction and publication fence on Linux
  Scope: `cmd/ncsync/large_file_restriction_linux_test.go`.
  Acceptance: Depends T08/T14/T16; add TestLargeFileRestrictionLifecycle with real guarded repository/publisher and bounded fake remote. A7–A10/A15 assert incident-shaped 56+9 ignored queue drains eligible work, barrier-controlled activation vs new-intent race, committed-intent replay/old-byte retention, reopen persisted mode, shrink/new-small progress and no age refresh. No schema fixture matrix, sink/CLI tests or full hashes; reuse existing safety helpers unchanged.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestLargeFileRestrictionLifecycle$'`.

- [ ] T18: Verify guarded operator pagination and interrupted clear on Linux
  Scope: `cmd/ncsync/large_file_operator_linux_test.go`.
  Acceptance: Depends T12/T13/T15/T17; add TestLargeFileOperatorRecovery exercising actual private live endpoint and stopped guarded command. A10/A14/A15 assert >128-row stable pages, stale revision restart, outbox cursor after restart/removed tombstone, live-writer refusal, interrupted clear/reopen/requeue idempotency and matching bounded live/offline summaries. No migration/publication-race matrix or rlimit/large files; these have separate tasks.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync -run '^TestLargeFileOperatorRecovery$'`.

- [ ] T19: Implement canonical mixed-size Compose functional scenario
  Scope: `scripts/integration.sh`, `scripts/large-file-fixture/**`, `docker-compose.yml`, `integration/Caddyfile`.
  Acceptance: Depends T18 and foundation T15/T16; wire already tested F6 proxy/seed tools into existing canonical engineering step 4 between update/offline and profile lifecycles, not a new proxy/harness implementation. Keep source URL/TLS identity stable: test Caddy forwards DAV through pass-through-by-default fixture proxy; isolated controls enable its one bounded synthetic observation only for step 4. Assert no repeat ignored GET, persisted mode/restart, new real Nextcloud small publication, old-byte retention and stopped explicit clear/recovery; preserve isolation/profile/teardown. Scope permits only fixture build/service/Caddy wiring and runner assertions. Worker never edits OpenSpec; primary-only canonical evidence update follows the lifecycle note below. No SQL, production fault flags, workflow edits or realistic full-hash claims.
  Category: compose-functional
  Environment: compose
  Validation: `scripts/integration.sh`.

- [ ] T20: Reconcile documentation
  Scope: `docs/**`.
  Acceptance: Compare the proposal and implemented changes with `docs/`; update affected guides or record why no update is needed; build the site.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`.

## Interface and dependency handoff

- Foundation F1–F5/design and accepted T01–T14 handoffs supply concrete `largefile.Snapshot`, `Evidence`, classifier/gate, schema-11 types, compare-observation repository APIs, pages/summaries/outbox and finite logger encoding/suppression. Main workers do not reimplement them or read whole foundation specs. Shared gate order is publisher lock→policy gate→repository transaction; activation never takes publisher lock.
- Foundation F6/T15–T16 supplies bounded proxy/control/counter and manifest-scoped stopped seed interfaces. T19 wires their known binaries/config into the disposable runner; it does not implement their algorithms.
- T03 owns int64 helper behavior; T04 owns per-attempt cancel cause, synchronized body registration/close, cleanup result and typed outcomes, including compatible real/fake transports. T06 owns `RequestDiscovery(full bool)`, bounded epoch/full mailbox and active-attempt selection; T07 invokes it from active serve or one-shot event sources and proves integrated remote-arrival route.
- T06 must not mutate state/network from notification goroutines or dispatch metadata before required content cleanup/permit release. Metadata traversal uses existing durable pages/validated listings, not an in-memory tree. The smaller cohort is indexed work, not a snapshot promised to be atomic remote state.
- T08 wires actual activation only after T05 gate and T04/T06 join invariants exist. Persist/close/cleanup failure is not successful ignore. Foundation success blockers are atomic; T14 only interprets results, preserving the existing uncertainty latch.
- T11 uses sink acknowledgment, not enqueue; T12 cursors bind policy generation **and independent ignored revision**; T13 consumes maintained summary. T15 lifecycle is deliberately separate from T11 sink algorithm and T14 scheduler semantics (old T17 split).
- T16/T17/T18 split old T18 into artifact/limit, restriction/publication and operator/delivery fixtures respectively. No one worker owns thirteen acceptance categories end to end.
- T20 includes D8 upgrade cross-links/release notes and delivers A17 opt-in realistic verification under `docs/developer/large-file-verification.md`: exact runnable fixture/interrupt/resume/replay/audit/checksum commands and evidence template for image/revision, Linux ARM64/UID:GID 1000, kernel/fs/capacity/rlimit, **41,690,460,664 actual bytes**, old replacement/staging/source/recovery space, independent checksum/both audits, small-work latency and peak RSS/container memory under 256 MiB. This is documentation of a procedure, not a claim it ran. No new script/tool production interface is deferred here.
- Every task retains its own behavior tests/docs. If a material interface or useful-turn conflict is found, stop for decomposition/review instead of attempting repeated exhaustion or silently broadening scope.

## Final validation

All commands below are required on the final implemented tree. Planning claims none passed. Actual helper routing uses exact command identity; there is **one Linux full-suite record**, not a Docker-free host run plus a Linux run.

| Category | Environment / prerequisites | Exact command |
| --- | --- | --- |
| host-unit/static | host pinned Go | `go vet ./...` |
| host-unit/static | host repository-pinned linter provisioning | `make lint` |
| host-unit + linux-storage | **linux**, full applicable Go suite; no separate full host evidence claimed | `go test -race ./...` |
| workflow-control | host Python standard library; local workflow only, not application CI | `make workflow-test` |
| compose-functional | local disposable Docker/Compose v2, openssl; image/dependency acquisition may need network | `scripts/integration.sh` |
| documentation-build | host-toolchain, local Docker, pinned pre-acquired image and writable disposable scratch; offline validation | `scripts/check-docs.sh` |

- `go vet ./...`
- `make lint`
- `go test -race ./...`
- `make workflow-test`
- `scripts/integration.sh`
- `scripts/check-docs.sh`

## Linux validation

Required separately from focused macOS host checks. Native Linux with the real guard/filesystem prerequisites is sufficient: no Compose, production data, root or external services. On macOS the unchanged helper routes these exact commands to its local Unix-socket Docker daemon with pinned `golang:1.27.4` Linux ARM64 image, read-only source and disposable Go caches. Image/module acquisition can require network; this is optional platform infrastructure, not an intrinsic storage-test dependency. All task commands not listed here remain host (except Compose/docs). Excluded/skipped Linux tests and missing daemon/image are not passes; one record cannot establish two platforms.

- `go test -race ./cmd/ncsync -run '^TestLargeFileStorageArtifacts$'`
- `go test -race ./cmd/ncsync -run '^TestLargeFileRestrictionLifecycle$'`
- `go test -race ./cmd/ncsync -run '^TestLargeFileOperatorRecovery$'`
- `go test -race ./...`

A17 realistic target execution is separate opt-in release evidence, not the sparse suite or bounded Compose fixture. Run it before claiming incident-sized target/device support, retaining exact commands/measurements; otherwise explicitly report unverified.

## Documentation build prerequisites

Acquire `jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4` into the local Docker daemon separately (acquisition may use network). `scripts/check-docs.sh` requires it present, checks offline/read-only inputs, generates two disposable outputs and uses a 256 MiB tmpfs. Supply sufficient disposable `TMPDIR`/Docker scratch and storage. No host Ruby/Bundler/Node/npm. Missing daemon/image/space or skipped build is not a pass. T20 covers behavior/status/troubleshooting/upgrade/release/configuration/developer cross-links and A17, not README expansion or presentation redesign.

## Workflow follow-up

- Stop after planning and record actual strict OpenSpec validation; review is a separate requested phase.
- Apply only after prerequisite archive, refreshed requirements/interfaces and current approval, with compact bounded workers and captured checks.
- Primary-only lifecycle action after inspected T19 coverage and before T20/final checks: edit only the planned/evidence wording for canonical step 4 in `openspec/specs/engineering/spec.md`, removing its planned marker only when the runner exists and reporting actual outcomes. The single ordered plan was already updated during planning; this is factual reconciliation, not a second scenario plan or a worker assignment. The helper reserves all `openspec/*` paths from workers. Refresh the dependency, record current plan/review and reconcile T19/T20 against the unchanged approved scenario, retaining prior evidence; final checks bind the resulting tree. If behavior changes rather than evidence wording, stop for material review.
- Archive only after accepted tasks/final validation. Merge the engineering requirement delta while retaining the already explicit single ordered plan, not a second list.
