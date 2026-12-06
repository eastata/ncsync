# Test suite refactoring plan

Status: **interrupted and archived**. The user stopped this approach because its
complexity kept increasing without a corresponding need. It is not an active
plan or authorization to continue; the text below is historical. See the
[archive overview](README.md) and [progress snapshot](refactor-progress.md).
The proposed test groups were not implemented.

## 1. Goal and review

Make the full suite explicit, complete, fast to fail, and runnable on every PR
commit, without executing the same test twice per full run. Preserve meaningful
distinct evidence, including race detection, storage modes and real-service
boundaries; do not remove assertions merely to reduce runtime. Changes include
adding, replacing and removing tests as well as restructuring test
infrastructure and documentation, but not changing production behavior.
If a product requirement is unimplemented, record the gap and stop for a user
decision rather than weaken the requirement or silently fix production code.

User-approved test-scope change: tests and profiles requiring a real filesystem
root mount specifically for dedicated/full-access disk mode are excluded from
required gates because that mode is planned for decommissioning. This applies to
every card below. Inventory and report exclusions explicitly; never call them
passed. Keep dedicated checks that do not require such a mount, and retain
directory-mode, non-root/DAC, confinement, recovery, data-integrity,
real-service and distinct resource evidence. Where an excluded fixture also
tests mode-independent behavior, preserve it in an in-scope boundary and record
the limitations. Product contracts and current implementation are unchanged;
decommissioning itself is outside this plan.

Current observations, not a complete test inventory:

- `Makefile` runs pinned lint, vet and `go test -race ./...`; the latter mixes
  cheap tests with slower non-short tests and silently skips opt-in fixtures.
  Native macOS does not execute Linux-only tests.
- Go tests have inconsistent names and selection: some `*_integration_test.go`
  files require `linux && integration`, others only `linux` or no build tag.
  `NCSYNC_*` fixture variables, `testing.Short()` and runtime privilege checks
  introduce further skips. `internal/transfer/large_test.go` and
  `internal/state/repository_test.go` contain opt-in 4-GiB and 200,000-entry
  profiles. Their cost and required resources need measurement.
- `scripts/integration.sh` offers `stage-4.4`, `stage-4.6`, `stage-5.1`,
  `stage-5.2`, `stage-5.3`, `storage-modes` and `smoke`. Most start and tear
  down the same fixed Compose project independently. `storage-modes` builds
  the production image and reruns the stage-4.6 dedicated test; stage-5.3
  compiles once and exercises four intentionally different resource/mode
  profiles. `scripts/step12-primitives.sh` tests volume and host-bind Linux
  primitives across container recreation.
- `docs/integration.md` describes real-Nextcloud evidence and cleanup.
  `docs/requirements.md` defines REC, DATA, STO, DEL, RES, CAP, CFG and OBS
  contracts, not proof they already pass. `docs/hardware.md` limits delivery
  to `linux/arm64`. The checked-in Actions workflow is a partial baseline,
  not the full PR suite planned in 3.2.
- Existing agent rules require lint, vet and race tests for every delivered
  change, including this plan. These remain effective until explicitly changed
  by a later card; planned commands below are not yet available.

## 2. Target suite contract

Leaf groups are disjoint by **test case and environment profile**, not merely
by file name. Exactly one leaf owns each in-scope runnable case/profile;
excluded dedicated real-root-mount cases have an explicit ledger disposition
instead of a required leaf. The same
assertion at unit and integration boundaries is permissible when it proves a
different failure boundary; record the distinction. Helper processes are part
of their parent test, not independent suite cases.

| Proposed entry point | Membership and environment |
| --- | --- |
| `make test-fast` | Unit and inexpensive functional cases, no Docker/build/Compose, deterministic and quick; race-enabled in the full suite. |
| `make test-functional` | Remaining functional cases, no Docker/build/Compose; may be slower or use local fakes, temporary files and subprocesses. **Does not include** `test-fast`. |
| `make test-image` | Build and verify the actual production image for every supported target, currently only `linux/arm64`; inspect architecture and exercise applicable image/runtime checks. Build once per full run and reuse the exact image for integration. No Compose required. |
| `make test-reliability` | Maintenance-free recovery cases at integration boundaries, including deterministic Linux faults and real Nextcloud/Compose when needed. |
| `make test-integration-other` | All other integration cases, including storage primitives, real service, security/deployment and representative resource profiles, where applicable. May use Compose. |
| `make test-integration-full` | Reference to the two integration leaves; each member executes once. |
| `make test-full` | Reference to all five leaves in the order below; no lint implicit. Never call aggregate targets in addition to their constituent leaves. |

The full run is a defined supported Linux/arm64 environment, not a native macOS
run accidentally missing Linux tests. A documented macOS entry point may use
Docker for Linux leaves without rebuilding the image or rerunning native cases.
Direct fast and functional commands need no Docker on supported local hosts.
Linux-only cases need a Linux execution path. Selectors must distinguish missing
environment from a successful test: required tests, build-tag cases, privilege
fixtures and required profiles cannot silently skip in a full run. Explicitly
enumerate manual-only device/power-loss/long-run evidence separately; never call
that evidence passed or imply the PR suite proves it.

Ordering: CI runs lint first, then vet and `test-full`. Within the full suite:
fast → remaining functional → production image → reliability → other
integration. Run cheap, failure-prone checks before expensive setup within each
leaf, and use measured historical durations/failures to refine order. After
prerequisites succeed, overlap only independent cases when measurement shows a
benefit and resources/fixture isolation allow it; fail fast without canceling
cleanup. Never concurrently reuse a mutable Compose fixture. Build once; share
the already-built image and a single invocation-owned stack where safe, with
per-case reset/isolation, readiness, and deterministic cleanup. Standalone
leaves retain equivalent semantics and may start their own resources. Caches
accelerate compilation/downloads, not hide test execution: full CI executes
each intended case/profile freshly, reports duration and exact skips.

## 3. Evidence and reliability coverage

The inventory in 1.1 must map every existing test, opt-in profile, selector,
fixture and shell assertion to candidate in-scope leaf ownership, an explicit
unresolved ownership decision for 1.2, or an exclusion, with its current exact
invocation and requirements or distinct evidence, including helpers and
non-runnable manual evidence. A candidate or unresolved assignment is not a
working selector or proof of disjointness. Map
`stage-4.4`, `stage-4.6`, `stage-5.1`, `stage-5.2`, `stage-5.3`,
`storage-modes`, `step12-primitives`, 4-GiB transfer, full maintenance,
cache-scaling, Linux tagged and privileged tests, marking excluded dedicated
real-root-mount profiles and their otherwise relevant assertions. Include runtime/platform
requirements, estimates and observed cold/warm timing, skips and duplicate
assertion candidates. Do not assume a filename describes its actual group.
In 1.1 assess CI disk, memory, privilege, duration and arm64 runner availability
using current commands and representative measurements; identify unknowns,
risks and missing fixtures explicitly. This is a provisional feasibility
assessment, not proof that the future suite fits. The final full-suite and
hosted-workflow proofs belong to 3.1 and 3.2. A demonstrably unavailable
mandatory fixture or incompatible budget remains a blocker, not an excuse to
exclude or mark it passed.

Build and maintain a requirement → implementation → scenario → existing/new
test → leaf → evidence/limitation matrix. In 1.1 record current evidence and
candidate or unresolved leaf ownership; 1.2 decides the selector contract, and
2.4 completes the current-tree gap and proposed-test review. For 1.1, identify
each current requirement and its observable scenarios, named existing evidence
or explicit gap, and meaningful nested/fixture distinctions under their parent;
do not require final selector design or a separate row for every incidental
subtest. Review every current requirement,
including the operational requirements and all STO, CAP, REC, DATA, DEL, RES,
CFG and OBS clauses; do not limit the review to the examples below. For each
clause, identify relevant current code, externally observable guarantees and
failure boundaries, existing evidence, missing or obsolete cases, and
implemented versus unimplemented behavior. Identify when a requirement is
not directly automatable and what evidence remains necessary. Cover at least:

- REC1–5/STO6: dependency/network/DNS/TLS/server outage and restoration,
  429/503 retry guidance/backoff, stalls/cancellation, credential rotation,
  polling after missed push, per-item fairness and progress after restart.
- DATA1–6/STO2–5: interrupted transfer/checkpoints, crash/restart/replay,
  storage loss/root replacement and restoration at in-scope boundaries, close failure
  with supervised restart, ownership/confinement, corrupted state fail-closed
  and preservation, last-complete-file and incomplete-work invariants.
- RES1–4 and OBS1–3: ENOSPC/quota/inodes/read-only/I/O/permission faults,
  bounded retries/queues, status not falsely current, secrets and log bounds;
  recovery after repair where requirements allow it. Include DEL1–3 listing
  failures and deletion holds, and independent audit/recovery (DATA5).
- Explicitly distinguish deterministic injection, real-service/container,
  actual device, power loss and sustained-time evidence. Cover modes at
  in-scope meaningful boundaries, not a gratuitous exhaustive cross-product;
  dedicated real-root-mount evidence is excluded and remains unverified.

For missing cases, write focused tests within this refactor only when product
behavior already supports the requirement. Report missing or unsafe product
behavior as a blocker. A test that fails against current code is evidence to
investigate, not permission to change production code or weaken a requirement.
Retain intentionally different in-scope stress profiles and
capability/host-share evidence unless an evidence-based comparison establishes
equivalence; e.g. Desktop host-bind observations cannot be inferred from a
Linux runner. Limit full CI to automatable profiles; enumerate existing optional
tests and either make each runnable in the suite or document a genuine external
manual-only requirement with a specific reason, without silently reclassifying
an expensive but automatable test. The user-approved dedicated real-root-mount
exclusion is an explicit scope exclusion, not a successful or manual-only run;
preserve its mode-independent assertions and distinct resource workloads in scope.

The inventory is a living ledger, not a one-time snapshot. Before each card,
compare the current requirements, implementation, test files and selectors to
the recorded baseline and predecessor handoff. From 1.2 onward assign newly
added tests and profiles to exactly one planned leaf and map them to the current requirements and
evidence; identify changed or deleted tests and document the impact. Update
the ledger and discovery audit within the selected card's scope. If an
intervening change invalidates a passed predecessor, affects a different card,
or needs a design decision, record the conflict and stop rather than silently
skip it or rewrite passed evidence. At closeout reconcile the complete current
tree again, including changes made after 1.1.

Retire a legacy case or helper only after identifying its contract and proving
that it is obsolete under current requirements and implementation, or that
another named case provides equivalent evidence at the same relevant boundary
and environment. The user-excluded dedicated real-root-mount cases may instead
be retired with an explicit exclusion rationale and a disposition for every
shared in-scope assertion; do not describe the excluded boundary as verified.
Record the old-to-new mapping and reason before removal.
Keep distinct failure, mode, platform, regression and security evidence even
when assertions look similar. An obsolete implementation detail is not, by
itself, a reason to drop a still-required behavioral guarantee.

## 4. Execution protocol and gates

Execute one ID per worker session, in table order; the predecessor must pass.
The orchestrator only coordinates and verifies durable records, never implements.
Each card names its focused gate. Every delivered change also follows the
then-current `docs/agent-rules.md` and `docs/coding-standards.md`; report exact
commands/results and any unavailable check. Avoid rerunning a gate already
passed on the identical tree and environment in the same session; a test
selection audit in 3.1 must demonstrate no case/profile runs twice in `test-full`;
earlier cards audit their own implemented scope against the 1.2 contract.
Run relevant focused checks first so likely failures appear before expensive
checks. No failed, skipped required or unavailable gate may be reported passed.

Record each round in `docs/test-refactor-step-<ID>.md`: ID, status, scope,
predecessor, changed files, contracts/evidence for successors, exact commands,
results, skips and environment, limitations, next eligible ID or precise
same-ID checkpoint/blocker, orchestration round, round progress, next round and
append-only orchestration history. Update `docs/refactor-progress.md` consistently.
`Next eligible` means the next invocation: the same ID and next round while
`in progress`, the ordered successor after a pass (or `none` for the final ID),
and `none` while blocked. The plan successor may be listed separately as gated.
The handoff, progress summary and ID row, and worker report must agree.
`in progress` requires a feasible same-ID continuation; `blocked` requires a
decision or unavailable prerequisite. Preserve prior evidence. At most four
rounds per ID unless the user explicitly authorizes a reset. A worker never
executes a successor, delegates, commits or pushes.

## 5. Execution map

| ID | Predecessor | Deliverable | Successor |
| --- | --- | --- | --- |
| 1.1 | none | Inventory, measurements and requirement/evidence matrix | 1.2 |
| 1.2 | 1.1 | Disjoint selectors and suite contract | 2.1 |
| 2.1 | 1.2 | Fast and functional test structure | 2.2 |
| 2.2 | 2.1 | Linux and reliability cases | 2.3 |
| 2.3 | 2.2 | Integration lifecycle and image reuse | 2.4 |
| 2.4 | 2.3 | Current requirements, code and test-gap review | 2.5 |
| 2.5 | 2.4 | Fill fast and functional coverage gaps; retire legacy cases | 2.6 |
| 2.6 | 2.5 | Fill integration and reliability coverage gaps; retire legacy cases | 3.1 |
| 3.1 | 2.6 | Complete suite orchestration and proof | 3.2 |
| 3.2 | 3.1 | PR CI workflow | 3.3 |
| 3.3 | 3.2 | Documentation and agent workflow closeout | none |

### Dependency and proof boundaries

Each gate uses only its card's deliverables and passed predecessors, not a
successor's future implementation. The required progression is:

- **1.1 → 1.2:** Current-source inventory, per-requirement evidence/gaps,
  candidate or explicitly unresolved ownership, current selectors and
  representative baseline observations feed selector design. Actual full-suite
  execution and final leaf ownership are not prerequisites of 1.1.
- **1.2 → 2.1–2.3:** A reproducible design/discovery audit and provisional,
  evidence-based budgets specify intended leaves, fixtures and failure behavior;
  no finished leaf, generic full-suite runner or future CI workflow is required.
  Each implementation card tests only its own implemented scope and contracts.
- **2.3 → 2.4 → 2.5/2.6:** Image/fixture APIs are independently executable
  before aggregate orchestration. The gap review assigns proposed coverage;
  subsequent cards implement and verify their respective cases. Full-suite
  exactly-once proof is not a prerequisite of those scoped tests.
- **2.6 → 3.1 → 3.2 → 3.3:** 3.1 integrates the existing leaves and proves the
  complete Linux suite and resource envelope; 3.2 proves the full hosted workflow,
  including the total 5–10 minute target and 10-minute maximum; 3.3 audits the
  resulting documentation and evidence. An unknown future measurement is not
  a present pass, and an observed incompatible budget or unavailable required
  fixture blocks the card where it is found.

### 1.1 — Inventory and baseline

Inspect all tracked tests, helpers, build tags, shell scripts, fixtures and CI
inputs; produce the matrix and environment classification required by §3.
Measure current selections and timings using representative cold/warm runs,
record precise skips and reason, runtime platform and resource needs. Identify
true redundant runs separately from independent fault/mode/profile evidence.
Classify dedicated real-root-mount cases as excluded, preserving their history
and identifying in-scope coverage for shared assertions. Record required Linux
privileges, Docker Desktop-specific tests, Go race support, CI resource budgets
and a provisional runner-feasibility assessment. Export the case-level mapping,
candidate or explicitly unresolved leaf ownership, observed timing baseline,
unrun profiles, risks and unresolved requirements for 1.2. Do not change test
behavior. Gate: verify inventory against tracked `*_test.go`, shell entry points
and `go test -list`/`-json` with relevant tags/environment; report unexecuted
profiles explicitly. Assess available representative cold/warm measurements
and record missing samples and their impact; do not require a future complete
selector or a full hosted run. If evidence establishes that CI feasibility or
product gaps prevent the requested contract, block rather than arbitrarily
remove coverage. An unknown full-workflow result stays open for 3.1/3.2.

### 1.2 — Selectors and design

Use 1.1 to define deterministic, maintainable case/profile selectors and
discoverability/coverage checks, including tests in mixed files, explicit
dedicated real-root-mount exclusions and all skip paths. Specify how added tests
are assigned and unassigned/duplicate/empty
groups fail; distinguish platform-conditional/manual evidence. Choose
concrete commands, Linux execution model, fixture ownership, failure and skip
semantics, race settings, single image identity and per-case reset model. Set
provisional time budgets and concurrency limits using 1.1 evidence, with
explicit unknowns; revise them from actual measurements in 3.1/3.2. Plan
deduplication with a per-case evidence ledger. Export the contract and migrate
order; do not yet change test execution. Gate: check the proposed selection
against the inventory with a reproducible design-time dry-run/discovery audit
of existing declarations and proposed assignments, including specified failure
behavior for missing privileges and fixture variables. It need not execute
unimplemented leaves or the future full-suite runner; actual negative-path
behavior is tested when its implementation exists.

### 2.1 — Fast and functional leaves

Implement disjoint fast and remaining functional selection without Docker or
Compose, including clear file/test/helper organization and meaningful names.
Reduce redundant setup and duplicate cases only with recorded equivalent
evidence; preserve race coverage and behavioral assertions. Ensure local
targeted commands work independently and discover new/unassigned tests.
Gate: execute both leaves on the supported local host and Linux target,
audit their union/disjointness within their scoped membership against 1.2 and
record timings; run focused self-tests for their implemented failure, selection
and skip reporting. Do not require 3.1's aggregate runner or full-suite proof.

### 2.2 — Reliability and Linux fixtures

Classify Linux tagged/untagged tests, opt-ins and recovery cases per §3.
Add missing deterministic reliability scenarios supported by current product,
refactor fixture helpers and isolate privileged/disposable operations. Keep
in-scope recovery assertions, directory-mode guarantees and dedicated checks
that do not require real root mounts; stop on real product
defects. Give required fixtures explicit preflight and fail on unexpected
skips. Gate: targeted fault tests on Linux/arm64 including required privilege
paths, selector/disjointness and fault-recovery assertions; verify failures
when required prerequisites are deliberately absent. Report unverified faults.

### 2.3 — Image and integration lifecycle

Refactor stage-named helpers/files into intent-based structure, retaining
traceability to 1.1. Implement one image build for supported target(s),
image verification and reuse by container integration. Consolidate stack
provisioning where safe; preserve individual leaf invocation, isolated test
data, generated credentials, ownership/collision checks, cleanup on failure
and interruption, and non-root deployment evidence. Avoid the duplicate
stage-4.6 run inside `storage-modes`; its dedicated real-root-mount fixture is
excluded, while shared real-service assertions remain in scope through an
appropriate directory-mode fixture. Separate Desktop bind evidence from portable
CI without claiming equivalence. Preserve distinct stage-5.3 resource workloads
at in-scope boundaries and other in-scope automatable opt-ins. Gate: image test
plus in-scope real-Nextcloud and Linux fixture selections;
simulate collision, setup/test failure and interruption, verify only owned
resources removed; demonstrate distinct standalone and shared-stack runs.

### 2.4 — Requirements, implementation and gap review

Reconcile the 1.1 inventory with the current tree, including tests added during
the cycle. Review all current requirements and their relevant production code
against actual tests and evidence, using the matrix in §3. Distinguish missing
tests from incorrect/unimplemented product behavior and manual-only evidence.
For every meaningful gap, specify the requirement, observable behavior, fault
boundary, proposed test and leaf, prerequisites, and whether current code can
support it. Identify obsolete or duplicate legacy cases and the exact retained
replacement/evidence, without removing them in this card. Classify dedicated
real-root-mount exclusions and separately account for shared assertions. Divide work between
2.5 and 2.6; if a gap requires a product fix, changed requirements or an
unavailable prerequisite, record it and block for a user decision. Gate: audit
the complete requirement set and current discovered tests against the updated
matrix; verify every gap and proposed removal has an owner and disposition.

### 2.5 — Fast and functional coverage gaps

Implement the 2.4 fast/functional cases for supported current behavior,
including newly discovered tests or requirements where they fall within this
card. Prefer focused deterministic tests and meaningful behavioral assertions.
Remove or replace only legacy cases/helpers whose obsolete or equivalent
evidence was established under §3; update the ledger and selectors together.
Do not remove independent evidence or modify product behavior to force a pass.
Gate: run changed cases and affected leaf selections; verify new and retained
tests in this card's scope are discovered exactly once, required behaviors remain
covered, and each
removal has a recorded rationale and replacement where applicable.

### 2.6 — Integration and reliability coverage gaps

Implement the 2.4 integration and reliability cases for supported current
behavior, using the cheapest appropriate fault boundary while retaining
distinct in-scope Linux, storage-mode and real-service evidence. Include new tests
added during the cycle, update selectors and the matrix, and remove only
legacy cases/helpers meeting §3's evidence standard. Do not claim simulated
faults prove physical-device behavior or silently fix product defects. Gate:
run the affected required Linux/arm64 and real-service cases, verify scoped
discovery and leaf assignment, and audit each removal against its retained
evidence. Record environmental limits and block on missing required fixtures.

### 3.1 — Full suite and efficiency proof

Integrate the leaves implemented in earlier cards and implement remaining
leaf/aggregate entry points from §2 with fail-fast ordering,
dependency-aware bounded parallelism only where safe, and machine-readable
per-case/profile results. `test-full` invokes each leaf once; image and stack
reuse must not cause duplicate cases. Cover in-scope opt-in profiles, report the
dedicated real-root-mount exclusions and reject required skips. Validate selection
with instrumentation independent of names/cache;
exercise new/unassigned, duplicate, empty, failed and skipped scenarios.
Measure baseline vs final cold/warm wall time, setup/build counts and stage
durations under comparable resources; explain regressions and improvements.
Measure CPU, memory and disk high-water marks and required privileges against
the selected runner budget. Each full invocation must satisfy the exactly-once
contract; independent cold/warm measurements are separate invocations.
Gate: reconcile the current inventory and matrix, then one fresh full
Linux/arm64 run with evidence of every expected case/profile, including tests
added during the cycle, exactly once and cleanup; exercise negative paths with
focused runner tests. If the resource budget is incompatible with required
coverage, block for a decision instead of removing coverage.
Do not claim macOS/device evidence from Linux.

### 3.2 — GitHub Actions

Add PR workflow triggered for every PR commit (`opened`, `synchronize`,
`reopened`, including ready-for-review as appropriate). Use supported arm64
runner and provision required Docker/Compose, disk, memory, network, privileges
and pinned tools; if hosted runner cannot support a required fixture, block and
ask for a suitable runner, not a green partial suite. Lint first, then vet and
the full suite once for the exact PR commit; fail on missing required cases,
skips or unavailable in-scope prerequisites; explicitly report excluded
dedicated real-root-mount cases rather than running them as required. Pin
actions/tool versions, apply least
privilege, safe handling for fork PRs and no production secrets. Use safe
dependency/build caches only; always execute tests. Preserve useful timing and
failure reports even on failure, never upload credentials. Gate: validate workflow
syntax/triggers, local equivalent commands, selection/result reporting and
failure propagation; require an actual PR Actions run when available, otherwise
record it as an explicit blocker rather than claim CI passed. Verify the total
workflow duration including setup, lint, vet and the full suite, plus hosted
resource and disk fit, against the selected 5–10 minute target and 10-minute
maximum. A partial baseline is not a pass.

### 3.3 — Documentation and closeout

Update `AGENTS.md`, `docs/README.md`, agent rules, coding standards,
`docs/integration.md`, all relevant AI-used skills/agents and helper/fixture
documentation to describe current leaf selection, fail-fast change-based
workflow, when to run full suite, platform/privilege requirements, timings,
cleanup, skip semantics and evidence limits. Review root README/examples for
impact without unrelated churn. Establish an efficient development policy:
focused likely-to-fail tests first, do not repeat identical checks on an
unchanged tree/environment, then only necessary cumulative gates; CI remains
the authoritative full run for every PR commit. Update common gate instructions
consistently and do not reduce safety/coverage silently. Gate: audit all
AI-facing instructions for contradictions and stale names, verify every
documented command, run appropriate current common checks, reconcile current
requirements, code and tests with the requirements/inventory matrix, audit
new tests, explicit dedicated real-root-mount exclusions and legacy removals,
and confirm all mandatory in-scope coverage and CI
evidence, reporting any remaining limits.
