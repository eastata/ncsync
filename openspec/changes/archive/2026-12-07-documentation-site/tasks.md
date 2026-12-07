# Tasks

The documentation stack is independent: do not create or edit Go packages,
application code, dependencies or existing application tests. Read them only
to establish accurate documentation. Keep tested README recipes intact; only
add a guide link if it preserves all existing assertions. All focused tasks use
the same documentation-build check; Docker and the pinned preprovisioned
Jekyll image are host-toolchain prerequisites. No worker may modify workflow
controls or permanent OpenSpec specs.

The prior execution was explicitly rolled back and its evidence retained.
Obtain fresh planning and review before applying this revised task list.
Verify the image and HTML Proofer on the target Docker platform; do not
install host Ruby, Bundler, Node or npm.

## Implementation

- [x] T01: Establish the independent site shell and check.
  Scope: `docs/**`, `scripts/check-docs.sh`
  Acceptance: Pin the prebuilt multi-platform Jekyll image by digest without installing gems, and implement a thin Docker wrapper using read-only inputs and isolated scratch output. Prove its bundled HTML Proofer checks root and subpath local links, assets and supported fragments offline using passing and broken fixtures; detect unresolved Liquid. Create the layout, navigation and minimal valid targets for all planned routes so the full check passes from this task onward; clearly label unfinished content rather than imply completion. Explain the product and mirror limitation on the landing pages. No application file or test changes.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T02: Write the first-time setup guide.
  Scope: `docs/usage/getting-started.md`
  Acceptance: Provide one complete beginner-oriented path covering Linux ARM64, image build, HTTPS and app-password creation, protected file permissions and safe entry, provisioned non-overlapping storage, consistent host/container paths, config, check, enrollment, readiness and first sync. Explain necessary terms, where commands run, substitutions, expected results and safety caveats; link optional details separately.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T03: Document configuration and resource settings.
  Scope: `docs/usage/configuration.md`, `docs/usage/reference.md`
  Acceptance: Provide approachable configuration guidance and discoverable resource and command references; list every current JSON field, `NC_*` override and command with defaults, precedence, strict rejection, units and examples consistent with existing code and `.env.example`. Distinguish hard, soft, planning, CPU and bandwidth limits and identify unmeasured profiles.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T04: Document supervised deployment.
  Scope: `docs/usage/deployment.md`, `README.md`
  Acceptance: Describe complete hardened launcher, systemd, storage access and default/minimal/max profiles with bounded logs, grace/retry settings and clear limitations. Preserve the existing README recipe text and all existing tests; an optional README link must not disturb their assertions. Compare site recipes with the existing tested README.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T05: Explain expected synchronization behavior.
  Scope: `docs/usage/behavior.md`
  Acceptance: Explain one-way synchronization, polling and optional push, transfers and audits, independent backup, observations and encrypted scopes, owned versus unknown data, and limitations. Include precise normal and bulk deletion holds, fresh post-expiry scan for both, restart/clock resets and the repeated one-shot caveat; compare explanations with existing code and tests without modifying them.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T06: Document operation, status and general troubleshooting.
  Scope: `docs/usage/operations.md`, `docs/usage/troubleshooting.md`
  Acceptance: Provide symptom-oriented, beginner-readable steps and expected results for live and stopped status with matching mounts, no in-container shell, logs, status interpretation including candidate count, audit distinction and exit codes. Address network, credentials, identity, storage/capacity and corrupt state safely.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T07: Add platform and device guidance.
  Scope: `docs/usage/platforms/**`, `docs/usage/troubleshooting.md`
  Acceptance: Provide a discoverable extensible Platforms & devices area with Raspberry Pi notices and links to and from the general guide; do not imply verified hardware support or create empty future platform pages. Cover the memory-limit case using the design's upstream-cited diagnostic sequence, v1/v2, requested/effective settings, memory and swap, boot conflicts, reboot/encryption warning and verification.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T08: Write contributor onboarding and test guidance.
  Scope: `docs/developer/index.md`, `docs/developer/testing.md`
  Acceptance: Provide contributor getting-started, build and categorized host/Linux/workflow/Compose test instructions with pinned Go and prerequisites; link authoritative OpenSpec without copying internal constraints. Explain Docker-only site build/serve and subpath instructions and required image provisioning, without host language-tool installation.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T09: Document the local development stack.
  Scope: `docs/developer/local-stack.md`
  Acceptance: Explain the existing disposable Compose integration runner, prerequisites, fixtures, startup/failure diagnostics, test coverage and automatic cleanup; explicitly state the lack of a supported persistent interactive stack and do not invent troubleshooting commands. Inspect the runner without changing it.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T10: Guide contributors through the repository and OpenSpec workflow.
  Scope: `docs/developer/architecture.md`, `docs/developer/contributing.md`
  Acceptance: Map repository and component responsibilities, show how contributors find specifications and progress through plan, review, apply and archive, and link authoritative constraints without duplicating them.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T11: Verify the finished site independently.
  Scope: `docs/**`, `scripts/check-docs.sh`
  Acceptance: Check all finished navigation, source README links, root and subpath output, local assets and supported fragment targets with the pinned container tool; retain intentionally broken fixtures proving failures are detected. Review unsafe examples and unresolved Liquid, document checker limitations, and remove unfinished-content labels only where guides are complete. Do not modify application files or tests.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T12: Reconcile documentation
  Scope: `docs/**`, `README.md`
  Acceptance: Compare the proposal and implemented changes with `docs/`; update affected guides or record why no update is needed; build the site. Walk through the complete first-time operator and contributor journeys, checking beginner clarity, expected results, essential safety, optional detail, current behavior, navigation and limitations against implementation and tests. Preserve README assertions and do not claim independent user testing.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

## Final validation

- `scripts/check-docs.sh`
- `go vet ./...`
- `make lint`
- `make workflow-test`
- `go test -race ./...`
- `scripts/integration.sh`

`scripts/check-docs.sh`: documentation-build, host Docker with the pinned
prebuilt Jekyll/HTML Proofer image and isolated writable scratch output;
offline after image acquisition. Go vet and lint are common static checks with
the pinned Go toolchain and linter; `make workflow-test` is host workflow-control
with Python. `go test -race ./...` is host-unit plus linux-storage only on Linux.
`scripts/integration.sh` is compose-functional on supported Linux ARM64 or
macOS ARM64 with local Docker/Compose v2, OpenSSL, outbound image and Go
dependency access, and disposable resources. These required existing project
checks do not authorize edits to application files or tests.

## Linux validation

- `go test -race ./...`

Linux includes guarded-storage regressions; native Linux needs no Docker for
that Go check. Never count platform exclusions as Linux passes. Report missing
tools, skipped checks and limitations honestly.
