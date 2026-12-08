# Tasks

## 1. Durable state and event observation

- [ ] T01: Persist confirmation state and upgrade supported repositories
  Scope: `internal/state/repository.go`, `internal/state/sync_confirmation.go`, `internal/state/sync_confirmation_test.go`, `docs/usage/operations.md`
  Acceptance: Add the validated schema-10 singleton, read/invalidate/confirm methods and transactional schema-9-to-10 upgrade described in design.md; retain the original unresolved anchor and avoid repeat writes for already-pending state. Provide an explicit checked pending-anchor restoration API for an overlapping confirmation commit and out-of-order earlier events, even when the database currently contains a later completion or pending anchor. Test restoration, failures and reopen. Validate old schema and identity before mutation, establish FULL durability before upgrading, and refuse malformed/unsupported state. Add host SQLite/storage-fixture tests for initialization, write counts/idempotence, reopen, supported upgrade preserving existing rows, failed upgrade rollback/reopen, invalid singleton/source schema/identity/version and unchanged read-only inspection. Document the narrow upgrade and no-downgrade boundary in the existing update guidance; do not change reconciliation interfaces.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/state`

- [ ] T02: Observe push invalidations before coalescing
  Scope: `internal/push/listener.go`, `internal/push/listener_test.go`
  Acceptance: Add an optional context-aware error-returning listener event hook for received file hints and authenticated connection transitions; invoke it immediately on recognizing an event, before admission waits or corresponding lossy hint/readiness publication, so the runtime can register the arrival before blocking. Preserve existing nil-hook behavior, reconnect hints, capacity-one channels, network admission accounting and cancellation/join semantics. Deterministic in-process WebSocket/unit fixtures cover notification receipt during a blocked consumer, repeated/coalesced hints, disconnect/reconnect including transitions lost by the status channel, callback failure and cancellation without exposing credentials. Persistence-hook failure must be observable to the runtime and must not be swallowed as an ordinary reconnect failure.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/push`

## 2. Confirmation state machine and runtime delivery

- [ ] T03: Implement the bounded runtime confirmation tracker
  Scope: `cmd/ncsync/sync_confirmation.go`, `cmd/ncsync/sync_confirmation_test.go`
  Acceptance: Build the clock/persistence-injected tracker using T01 state APIs. Implement the atomic arrival sequence/outstanding-count fence, settled and confirmed sequences, pre-commit anchor retention and corrective restoration described in design.md; handle out-of-order concurrent events and fail closed on sequence/counter overflow. Implement all transition-table cases, active-pass zero suppression, a bracketed in-flight repair guard, sticky persistence failure, restart aging, positive ceiling rounding and overflow/backward-clock safety. Deterministic channel-barrier tests named TestSyncConfirmation hold a confirmation save with the tracker lock, register a newer push, prevent its callback taking that lock, release the save and force status to read first; assert positive age and the earlier anchor, then release the callback and verify saved anchor and reopen. Cover failed corrective persistence, status after settlement, a pass attempted with an unsettled arrival, out-of-order event timestamps, and a subsequent clean pass returning zero. Also cover first setup, healthy live zero, polling age, multi-push/outage/restart intervals, event during pass, reconnect, repair-start/queue-commit races and failing durability. Assert no writes on reads, ordinary repeated pending events or pass entry, and only one confirmation save per qualifying completion; explicitly allow corrective writes for overlaps.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^TestSyncConfirmation'`

- [ ] T04: Wire confirmation into runtime, audits and status JSON
  Scope: `cmd/ncsync/runtime.go`, `cmd/ncsync/loop.go`, `cmd/ncsync/loop_test.go`, `cmd/ncsync/sync_status_test.go`, `cmd/ncsync/sync_confirmation.go`, `internal/audit/audit.go`, `internal/audit/audit_test.go`, `docs/reference/status.md`
  Acceptance: Initialize T03 before listener/status startup; wire T02 events, scheduler pass/probe/failure paths and both serve/sync-once completion without new network calls or intervals. Register recognized events in the T03 atomic fence before callback blocking or hint/readiness publication, and have live Snapshot check that fence without holding the status-store lock. Add a nil-safe audit repair begin/finish hook registering before lock acquisition and bracketing queue mutation, preventing false confirmation during enqueue. Require successful uncanceled reconciliation and no unresolved work, absence candidates, excluded scopes or unfinished intents before saving completion; audit coverage alone is not a prerequisite. Compute the additive sync_unconfirmed_seconds integer dynamically on live Snapshot and from read-only durable state offline, preserving the live CLI decode/encode value. Surface all persistence errors, disable zero on unavailable storage and stop/join on sticky callback failure even when classified non-storage. Add focused host scheduler, audit-hook and in-process status tests for these paths, including active-pass visibility and a barrier-controlled registered-event/status race through the wired callback and Snapshot. Update the canonical status table/example with the approved label, rounding, polling/push difference, first-use/restart/outage behavior, overlapping-commit crash window and audit/snapshot caveats.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./cmd/ncsync -run '^(TestScheduler|TestSyncStatus)'`, `go test -race ./internal/audit`

## 3. Cross-component regression coverage

- [ ] T05: Verify durable metric behavior through real Linux storage
  Scope: `cmd/ncsync/storage_linux_test.go`
  Acceptance: Extend existing disposable fixtures with real guarded schema upgrade, sync-once/serve completion, invalidation, close/reopen and live/offline JSON regressions. Verify exact saved-anchor retention across repeated pushes/failures/restart after corrective persistence, unknown startup until successful remote reconciliation, first initialization retention, unchanged mirror/work evidence across upgrade, immutable offline inspection, old offline-schema refusal, and propagation of storage failures without zero. Simulate interruption after an overlapping confirmation write but before corrective save and verify recovery retains durable work and mirror evidence even though the metric anchor may be inaccurate. Use local in-process remote fixtures and controlled clocks/barriers; do not require Nextcloud, Compose, physical devices, privileged mounts or long polling sleeps. This command also runs host tests in the package; only execution on Linux supplies the guarded-storage evidence.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync`

- [ ] T06: Assert the metric in existing Compose status and restart scenarios
  Scope: `scripts/integration.sh`
  Acceptance: Add narrow additive-field assertions to the existing disposable sync-once/offline-status and profile live/restart paths; check a nonnegative integer and positive aging offline/polling-only rather than assuming push or a fixed completion deadline. Preserve existing byte comparisons, security/resource assertions, credentials redaction and cleanup. Use available fixture/container tools, not a new host dependency. Run the complete existing suite; this task does not add or claim real Client Push/outage/soak coverage.
  Category: compose-functional
  Environment: compose
  Validation: `scripts/integration.sh`

## 4. Documentation reconciliation

- [ ] T07: Reconcile documentation
  Scope: `docs/**`
  Acceptance: Compare the proposal and implemented changes with `docs/`; update affected guides or record why no update is needed; build the site. Reconcile the canonical status reference and T01 upgrade note with actual behavior; update everyday monitoring and integration guidance to link to the metric contract, explain positive polling age versus sustained push-backed zero, rounding, incomplete work/deletion holds/exclusions, restart/outage/first-use aging and clock/push latency limits. Keep audit integrity separate and avoid unconditional health claims or duplicated exhaustive explanations; no site presentation or interaction change is planned.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

## Final validation

- `go test -race ./internal/state`
- `go test -race ./internal/push`
- `go test -race ./cmd/ncsync -run '^TestSyncConfirmation'`
- `go test -race ./cmd/ncsync -run '^(TestScheduler|TestSyncStatus)'`
- `go test -race ./internal/audit`
- `go test -race ./cmd/ncsync`
- `go vet ./...`
- `make lint`
- `make workflow-test`
- `go test -race ./...`
- `scripts/integration.sh`
- `scripts/check-docs.sh`

## Linux validation

- `go test -race ./cmd/ncsync`
- `go test -race ./...`

## Check classifications and prerequisites

| Commands | Category | Required environment |
| --- | --- | --- |
| Focused state, push, audit and named cmd tests above | host-unit | Host, pinned Go 1.27.4 and race support; standard-library/local temporary/in-process fixtures, no external service |
| Full cmd tests and full Go suite | host-unit plus linux-storage | Linux, pinned Go/race toolchain and filesystem support for the real guard; no Compose or external service |
| go vet and make lint | Static engineering gates | Host, pinned Go and repository-pinned golangci-lint v2.15.0; provision dependencies/tool cache separately where needed |
| make workflow-test | workflow-control | Host Python standard library and mocked OpenCode fixtures; local development check, not an application/CI test |
| scripts/integration.sh | compose-functional | Local Docker/Compose v2 on supported ARM64 Linux or ARM64 macOS Docker Desktop, openssl, disposable fixtures/volumes, image/Go dependency acquisition access |
| scripts/check-docs.sh | documentation-build | host-toolchain: local Docker, Python 3 and locally provisioned digest-pinned prebuilt documentation image; writable disposable scratch space under TMPDIR and 256 MiB container tmpfs |

For documentation provision `jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4`
as a separate acquisition step if missing. Acquisition may need network; the
exact site check is offline, uses read-only sources and disposable output, and
includes root/subpath build/link/asset checks plus checker fixtures. Do not
install host Ruby, Bundler, Node or npm. Missing Docker/image/scratch capacity
blocks the documentation task and final check, not a skip/pass.

Linux runs are mandatory even when planning/applying on macOS. Native Linux
does not require Docker; a local pinned disposable container is optional
platform infrastructure on macOS. Preserve exact canonical Go commands and
record the actual portable Linux invocation. Do not credit platform-excluded
tests in host runs. Full application and Compose checks are required for this
feature milestone; focused tests do not replace them. The site gate runs again
on the completed final tree. Reuse helper same-tree/environment results rather
than rerunning identical checks without a tree/environment change.

All commands above are supported by the current setup-managed check allowlist.
No task authorizes workflow-control, permanent-spec, configuration-schema,
dependency, deployment-profile or production-data edits. Text-only documentation
does not require or imply browser interaction verification.

## Workflow follow-up

- Stop after planning; review and implementation require separately requested phases.
- The primary session reconciles the architecture schema-version assessment and
  the operations roadmap's obsolete "no migration" assessment when merging the
  approved spec deltas; workers must not edit permanent specifications.
