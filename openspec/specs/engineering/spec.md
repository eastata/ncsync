# Engineering Specification

## Purpose

Mandatory repository, development and verification constraints. These are
standards for new and changed work, not evidence that all existing code meets
them. Product goals and implementation assessments are in the other capability
specifications.

## Requirements

### Requirement: Scoped and safe changes
Changes SHALL remain scoped to their request and project goals, preserve
one-way behavior, data integrity and safe recovery, and assess resource use and
target-platform constraints where relevant. Agents SHALL inspect relevant code
and tests before changing behavior and distinguish requirements from current
implementation.

#### Scenario: Investigating a subsystem
- **WHEN** a change affects an unfamiliar subsystem
- **THEN** the agent reads its relevant specifications, implementation and tests before changing behavior.

### Requirement: Go implementation conventions
Go changes SHALL use the versions pinned by `.go-version` and `go.mod` and be
formatted with `gofmt`. Code SHALL use idiomatic names, cohesive packages and
explicit ownership of goroutines, resources and cancellation, preferring the
standard library and minimal maintained dependencies.

#### Scenario: Updating Go code
- **WHEN** Go code is changed
- **THEN** it is formatted and uses the pinned toolchain.

### Requirement: Error and secret handling
Errors SHALL retain their identity while adding actionable context; retryable,
fatal and cancellation outcomes SHALL be classified. Correctness-relevant
write, flush, sync, rename and close errors SHALL be checked. Secrets SHALL NOT
appear in errors, logs, URLs, metrics, tests or fixtures.

#### Scenario: A durability operation fails
- **WHEN** a correctness-relevant sync or close fails
- **THEN** the failure is handled and is not silently reported as success.

### Requirement: Concurrency and persistence changes
Concurrent work SHALL be bounded, cancellation-aware and race-free. Large
payloads SHALL be streamed and external inputs capped. Changes to persistence,
deletion, filesystem operations or protocols SHALL document and test ownership,
invariants, on-disk formats, durability assumptions and compatibility.

#### Scenario: Changing an on-disk format
- **WHEN** an on-disk format changes
- **THEN** its ownership, compatibility and durability assumptions are documented and tested.

### Requirement: Platform and dependency constraints
The service SHALL favor safe defaults and low idle overhead, support resource
controls for small devices with measured scaling, remain portable across its
target Linux platforms and not require shell commands at runtime.

#### Scenario: Production service startup
- **WHEN** the service runs in production
- **THEN** it does not require an in-container shell.

### Requirement: Lint and vet
The repository SHALL maintain a checked-in version-compatible `golangci-lint`
configuration and pin the linter version in automated tooling. After any
change, run `go vet ./...` and `golangci-lint run ./...`. Findings SHALL be
fixed; a narrow suppression requires a reason and checks SHALL NOT be silently
disabled.

#### Scenario: A lint check fails
- **WHEN** a lint check reports a finding
- **THEN** it is fixed or narrowly suppressed with a reason rather than disabled silently.

### Requirement: Focused test policy
Unit tests SHALL be fast and deterministic, require no Compose stack or extra
services or externally provisioned environment, and run on affected package
paths only. In-process test servers and temporary local fixtures are permitted.
Meaningful functional changes SHALL add focused behavior and regression tests,
including failure, recovery, cancellation, concurrency and crash/restart
boundaries when applicable.

#### Scenario: Isolated change
- **WHEN** an isolated change is verified
- **THEN** relevant unit tests run before broader checks and the Compose stack is not run unnecessarily.

### Requirement: Check classification
Each test and task check SHALL be classified by behavior, prerequisites and
execution platform before implementation.

#### Scenario: Linux guarded-storage test
- **WHEN** a test uses the real Linux storage guard and repository without external services
- **THEN** it is classified as a Linux-only storage regression, executed on Linux, and is not counted as a Compose functional test; Docker is optional infrastructure on a non-Linux host, not a test dependency.

#### Scenario: Platform-skipped tests
- **WHEN** a test is excluded by build constraints or skipped because its required platform is absent
- **THEN** that run SHALL NOT be reported as evidence that the excluded test passed.

#### Scenario: Documentation site build
- **WHEN** a check builds and verifies a documentation site using an externally provisioned toolchain
- **THEN** it is classified separately from host unit tests, declares its tool prerequisites and reports missing tools or skipped builds rather than claiming a pass.

### Requirement: Functional and milestone checks
Functional tests SHALL verify cross-component behavior, with one ordered list
of commands and scenarios in this specification. Run the functional suite when
cross-component changes need integration coverage. After a completed milestone,
refactoring cycle or feature implementation, run all unit tests and the full
functional suite.

#### Scenario: Completed milestone
- **WHEN** work is declared complete as a milestone
- **THEN** the full unit and functional suites are run and their outcomes reported.

### Requirement: CI test scope
CI SHALL run vet, lint, all unit tests, all applicable Linux-only storage
regressions and the full functional suite. GitHub Actions SHALL NOT include
OpenSpec workflow-control tests in its test suite; these are local development
workflow checks, not application tests.

#### Scenario: GitHub Actions test suite
- **WHEN** the GitHub Actions suite is configured
- **THEN** it runs the application checks without OpenSpec workflow-control tests.

### Requirement: Check ordering and evidence
Run the most relevant likely-to-fail focused check first, followed by required
common and task-specific gates. A focused check SHALL NOT replace a required
gate. Do not rerun an identical check on the same tree and
environment during a session when intact captured evidence is available.
Run cheap relevant lint/static checks early enough for ordinary scoped repair.
Focused filters SHALL select the promised regressions; inspect actual assertions
and execution output, not test names alone. Report failures, unavailable tools,
skipped/excluded tests and unrun checks accurately. Tool-owned check records
SHALL distinguish command success from semantic acceptance.

#### Scenario: A required tool is unavailable
- **WHEN** a required check cannot run
- **THEN** the final report identifies the missing tool and unverified check.

### Requirement: Isolated integration environment
The project SHALL maintain an isolated, reproducible Compose environment for
development and integration testing, runnable on macOS with Docker Desktop.
It SHALL use disposable fixtures and volumes, readiness checks, clear teardown
and no production data or secrets. Relevant interruption, restart and cleanup
scenarios SHALL be tested.

#### Scenario: Functional suite is invoked
- **WHEN** `scripts/integration.sh` runs
- **THEN** it uses its own project, disposable credentials and volumes and removes its own resources on exit.

### Requirement: Documentation safety
The root README SHALL remain a minimal GitHub/GHCR introduction with absolute
links to public guides, not a second setup/configuration manual. `docs/` SHALL
own practical guides for low-experience users and integration developers, with
shared references and focused GitHub links for infrequent contributor details.
Permanent AI-agent requirements and process documentation SHALL live in
`openspec/`, not public guides. Each topic SHALL have one canonical explanation;
necessary local safety warnings MAY be repeated. Review affected examples
without irrelevant churn. See [documentation](../documentation/spec.md) for
the audience, presentation, accessibility, and verification contracts.

#### Scenario: Preparing an example
- **WHEN** documentation or test examples are written
- **THEN** they do not expose real credentials or destructive commands and use isolated test data.

#### Scenario: Reporting verification
- **WHEN** an agent reports work or validation results
- **THEN** it does not expose credentials or destructive commands and explains meaningful verification limitations.

### Requirement: Final documentation reconciliation
Each proposed change SHALL finish its task list by comparing the proposal and
implemented changes with `docs/`, updating affected guides or recording why
none need changes, and building the site.

#### Scenario: Completing a change
- **WHEN** implementation tasks are complete
- **THEN** the final documentation task reconciles guides with the proposal and actual implementation and runs the site build and link checks, even if no documentation edit is needed.

## Functional test plan and evidence

### Test classification and execution

| Category | Current tests and requirements | Focused execution |
| --- | --- | --- |
| Host unit | Docker-free package tests and in-process fakes, including `internal/*/*_test.go` and `cmd/ncsync/loop_test.go`; no independently provisioned service | `go test -race` on affected packages |
| Documentation contracts and gate fixtures | Static canonical deployment checks in `internal/deployment`, Python standard-library generated-site/contrast/link checker fixtures in `scripts/test_check_docs.py`; no browser, Docker, or external services for these focused tests | `go test -race ./internal/deployment`; `PYTHONDONTWRITEBYTECODE=1 python3 -m unittest scripts/test_check_docs.py` |
| Linux storage regression | `cmd/ncsync/storage_linux_test.go`, real guarded storage and cross-component recovery with disposable local directories; Linux and filesystem guard prerequisites, no Compose or external service | `go test -race ./cmd/ncsync` on Linux |
| Workflow controls | `scripts/test_openspec_gate.py`; Python and mocked OpenCode APIs, no external service | `make workflow-test` |
| Third-party notice collector | `scripts/test_collect_licenses.py`; Python standard library and local fixtures | `PYTHONDONTWRITEBYTECODE=1 python3 -m unittest scripts/test_collect_licenses.py` |
| Compose functional | `scripts/integration.sh`; disposable Nextcloud, dependencies and TLS proxy, local Docker/Compose | `scripts/integration.sh` when relevant and at milestones |
| Documentation build | `scripts/check-docs.sh`; root/subpath Jekyll and local HTML/CSS/font/redirect/README checks plus positive/negative fixtures, local Docker and a pinned prebuilt image, read-only inputs and disposable output; acquisition may need network but checks are offline | `scripts/check-docs.sh` for every proposed change |
| Documentation browser review | Home/user/developer pages at desktop/narrow widths, dark-only appearance, font success/failure, keyboard focus/navigation, copy feedback, code/tables/callouts; browser required | Report browser checks separately when presentation or interaction changes; static success is not browser evidence |
| Resource/performance/soak | Profile and seven-day scenarios in resources specification; not implemented | Not represented as passing suite commands |

Go package commands may include more than one category depending on build tags.
On Linux, `go test -race ./...` includes Linux-only storage regression tests;
on macOS it does not. A Linux VM or disposable local Docker container can provide
Linux where the host cannot, but a passing host-only run is not equivalent.
GitHub Actions SHALL run the complete applicable Go suite on Linux ARM64, vet,
pinned lint, third-party notice collector tests and the Compose functional
suite, with failures propagated. The current workflow does not run the
documentation build or its Python fixtures.

The complete currently implemented Compose functional suite is `scripts/integration.sh`. It needs
Linux ARM64 or macOS ARM64 with Docker Desktop, Compose v2, `openssl` and
outbound access to container images and Go dependencies. It uses only the
disposable Compose Nextcloud, an isolated Caddy CA and a four-worker ceiling.
Automatic worker planning is currently capped at 32; the prior claim that it
could exceed the reconciler limit was stale. The Compose configuration exposes
the Toxiproxy API at `127.0.0.1:18474`.

After relevant Docker-free unit tests, the canonical ordered functional plan is
below. Step 4 is planned by `large-file-restricted-mode`, not implemented or
validated by the current runner; it is not part of the prerequisite
`large-file-state-foundation` milestone. The other steps are currently implemented.

1. Start Nextcloud, dependencies and TLS proxy; enroll an empty volume.
2. Upload and synchronize a fixture; compare published bytes.
3. Update the fixture, restart for one-shot passes and check new bytes and
   offline status.
4. **Planned, not yet implemented:** exercise mixed eligible/ignored oversized
   work using bounded test-only metadata/failure fixtures and real Nextcloud
   small-byte updates; verify no repeated oversized GET, restart-persisted mode,
   discovery/publication of a new small change while restricted, stopped-service
   explicit clear and recovery. Preserve old local bytes and truthful incomplete
   coverage. This simulation is not incident-sized target/hash evidence.
5. Exercise the default, minimal, and max acceptance containers with startup,
   graceful stop, restart, persisted state, fixture-byte comparisons, and
   effective security/resource checks. These are project integration profiles,
   not three required copies of public installation recipes. This does not
   execute the public host launcher, test host boot/systemd, or establish
   measured resource envelopes.
6. Tear down the disposable project.

Push, interrupted transfer, outage and soak workflows are **not**
currently covered by that runner. Add future functional, performance and soak
scenarios once to this ordered plan and to the runner, minimizing duplication.
The profile acceptance and seven-day soak targets are specified in
[resources](../resources/spec.md), not represented as passing commands.

On Linux, `go test -race ./cmd/ncsync ./internal/config ./internal/diagnostics`
directly tests enrollment, exclusion, scan commit, staged publication and
reopen/replay, offline status, lost state and root replacement. It needs no
Compose, device mounts or elevated capabilities; it neither contacts Nextcloud
nor simulates physical power loss and is not the Compose functional gate.
