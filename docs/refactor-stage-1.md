# Stage 1 — Contracts and verification foundation

**Session rule:** execute only the explicitly selected ID below. Follow the
[overview](refactoring-plan.md) validation/handoff rules and **stop** after that
ID, even when it passes. This card is not permission to run the whole stage.

## Context and boundaries

Start with relevant current-architecture components, build/configuration and tests.
For 1.2, read proposal storage/durability/resource/configuration sections, CAP/CFG
requirements and hardware constraints. For 1.3, read the Compose coding standard
and current README, `.env.example`, Dockerfile and Compose file. Load operational
cases by ID when mapping them; do not preload later stage cards.

Owns tooling, evidence, design decisions and isolated integration setup. Runtime,
repository and publisher implementation belongs to later steps. Small disposable
experiments are allowed; production scaffolding for those later components is not.

## 1.1 — Baseline, tooling and handoff record

- Inventory actual tests; run the baseline commands. Add version-compatible
  checked-in golangci-lint configuration and pin its version in tooling/automation.
  Resolve the existing lint findings without broad suppression or behavioral
  refactoring. If a finding needs a functional redesign, record the blocker.
- Create `docs/refactor-progress.md` with the overview's status summary/handoff
  format and an evidence map for every requirement and operational-review case.
  Assign owning IDs, leaving future evidence pending. Record exact tool versions.
- Make standard checks reproducible with the pinned Go version. Correct existing
  README worker/crash claims that exceed inspected evidence.

**Local validation:** lint/vet/race pass with the pinned tooling; record baseline
and post-change results separately. Evidence map covers all IDs and has no false
passes. Check documentation against source. Write handoff; **stop before 1.2**.

## 1.2 — Decisions and representative contract experiments

Use the overview's reuse shortlist. Resolve and record:

1. **Store:** maintained pure-Go SQLite versus bbolt, target/Go support, cache/mmap,
   durability, corruption recovery and maintenance reserve. Select one meeting
   requirements with the least application indexing/recovery code; no CGO/server
   or interchangeable-backend framework.
2. **Filesystem:** confinement APIs, alias/overlap locking, mount continuity,
   supported filesystem semantics and independent expected-volume proof per
   supervisor. macOS pathname tests cannot prove Linux bind/remount semantics.
3. **Interfaces:** configuration format/schema/precedence, command/status/exit-code
   contracts, secret refresh, enrollment/rebinding and safe legacy-setting handling
   (`NC_ONCE`, zero reconciliation, insecure TLS, separate state paths). Define
   bounded fallback and reduced-assurance reporting for missing size/validators.
4. **Persistence:** versioned independent descriptor, index, intents/checkpoints,
   transaction/barrier order, policy invalidation, replay/migration/rollback. Specify
   conservative treatment of stale/restored state when it cannot be detected.
5. **Budgets/ownership:** memory, workers, requests, connecting/idle/active sockets,
   bandwidth, descriptors, bytes/inodes/recovery reserve; 64-bit sizes/counters on
   all targets. Include runtime/TLS/parser/DB/dirty-cache overhead. Define simple
   formulas/coarse adjustments and unknown-body bounds; avoid adaptive frameworks.

Document narrow test seams for filesystem/transaction failures, volume identity,
clock/jitter and process termination. State which injections model returned errors
versus lost/reordered unsynced writes. Record responsibility/API ownership without
creating a package per component. State/repository records must not depend on a
concrete DAV client. Prefer the store's existing facilities over custom machinery.

**Local validation:** representative full metadata population (200,000 small files
plus directories/large-file records) demonstrates bounded store iteration/cache
and feasible maintenance reserve at 256 MiB/one core. Record target assumptions and
numeric limits as proposed or measured. Contracts name all mutation owners,
barriers, versions and recovery outcomes. Run standard checks on delivered code/
docs. Block on missing critical evidence; write handoff; **stop before 1.3**.

## 1.3 — Isolated Nextcloud integration foundation

- Replace the runtime Compose example with development/integration-only tooling
  runnable on macOS Docker Desktop: isolated Nextcloud/backing services, ncsync,
  optional `notify_push` and a controllable fault proxy. Pin versions, generate
  test-only credentials and use disposable named volumes/fixtures/readiness checks.
  Ordinary tests remain independent of Docker/external services.
- Document setup, fixture loading, invocation, interruption/restart and scoped
  teardown. Correct root README/examples affected by the Compose change. Verify
  clean image dependency resolution: the current Dockerfile copies `go.mod`
  without `go.sum` before building Gorilla-dependent code.
- Add a reproducible integration smoke command to automation/local tooling.

**Local validation:** on macOS Docker Desktop, a clean setup becomes ready, mirrors
fixtures in push-enabled and polling-only modes, recovers from interruption and
tears down only owned test resources. Never use the production `.env`/account/data.
Standard checks pass. Record exact commands and readiness/cleanup evidence.

## Cumulative gate 1 and stop

Before marking 1.3/stage 1 passed, verify 1.1–1.3 evidence: pinned clean checks,
complete ownership/evidence map, resolved contracts/store/volume/budget decisions,
representative metadata feasibility and reproducible real-Nextcloud stack. No
critical implementation decision is implicit. This is not full-volume acceptance.
Record handoff, eligible next ID **2.1**, and **stop; do not start stage 2**.
