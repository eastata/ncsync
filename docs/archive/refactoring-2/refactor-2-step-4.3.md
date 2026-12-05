# Refactoring 2 — Step 4.3 handoff

Refactoring: **2**; selected ID: **4.3**; status: **passed** (2026-12-04,
orchestration round 1).

## Delivered

- Removed the temporary directory-mode CLI gate. `enroll` now dispatches to the
  explicit lock-first directory enrollment/probe path; `check --readiness`,
  `sync-once`, `serve`, and `status` use the already-implemented mode-specific
  storage/session operations. Directory mode requires no mount token or
  `/run/lock/ncsync`.
- CLI enrollment/readiness output states storage assurance. Readiness remains
  read-only and intentionally partial: after storage/enrollment checks it exits
  3 because remote credentials and repository recovery are not checked.
- Runtime status now emits bounded `storage_mode`, `storage_assurance`, and
  actionable `blocked_reason` fields. Assurance is `dedicated_mount_verified`
  or `directory_identity_only`; lower directory assurance does not make an
  otherwise ready/current mirror unavailable.
- Failed durable-status refreshes mark readiness unavailable and reconciliation/
  aggregate audit coverage incomplete instead of retaining stale `ready` or
  `current`. Dependency outages likewise report degraded readiness and incomplete
  reconciliation/audit coverage. Blocked reasons are finite categories, not
  arbitrary errors or paths.
- Added CLI dispatch, assurance and stale-status regression tests plus a
  non-root Linux integration fixture covering unenrolled failure without
  mutation, directory enrollment, readiness exit behavior, initial runtime
  setup, current offline status with reduced assurance, one-shot synchronization,
  live `serve` outage status with incomplete coverage, and graceful process
  shutdown.
- Updated the root README, architecture and requirements for the implemented
  mode support, readiness scope, status fields and deployment preconditions.

## Exported contracts / boundaries

- `volume.Enroll` and `volume.Check` dispatch by explicitly selected mode.
  Directory enrollment is the only path that may create the permanent
  `.ncsync.lock`; it runs the existing bounded capability probe and publishes a
  mode-bound descriptor. Runtime and readiness open the lock existing-only.
  Unsupported platforms fail closed.
- The public CLI does not infer or downgrade storage mode. Directory deployment
  still requires one service container, a persistent non-overlapping allocation
  and no other writer; the private root lock excludes service writers but is not
  a host-global allocation registry.
- `status_snapshot` retains assurance independently of readiness. A storage or
  durable-status refresh failure invalidates readiness/aggregate coverage while
  preserving the configured mode and assurance. Live directory status uses the
  private `control/` endpoint; offline status uses existing-only inspection.
- `check --readiness` neither enrolls nor repairs and exits 3 after successful
  storage checks because its remote/repository checks remain outside its scope.
- No persistent state, descriptor or configuration format changed. No
  real-Nextcloud, production host-bind, power-loss or device behavior is claimed.

## Checks and evidence

Local environment: Go **1.27.4**, `darwin/arm64`; golangci-lint **2.15.0**.
Linux integration ran in Docker Engine **27.5.1**, `linux/arm64`, Go **1.27.4**,
UID/GID `10000:10000`, all capabilities dropped, `no-new-privileges`, read-only
container rootfs and source mount, and executable disposable `/tmp` plus `/go`
tmpfs mounts.

| Check | Result |
| --- | --- |
| `gofmt` on changed Go files | Passed. |
| `go test ./cmd/ncsync ./internal/volume` | Passed on Go 1.27.4/darwin/arm64. |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. |
| Non-root Linux/arm64 focused `go test -tags=integration -count=1 -run '^TestDirectoryCLIRuntimeCommandsIntegration$' ./cmd/ncsync` | Passed in Docker. |
| Same focused Docker integration test with `-race` | Passed. Covers both mode assurance in directory status, no implicit enrollment, no host lock mount, and wired CLI lifecycle. |
| `GOOS=linux GOARCH=arm64 go test -c -tags=integration -o <temporary-binary> ./cmd/ncsync` | Passed; temporary binary removed. |
| `git diff --check` | Passed after handoff/progress update. |

The test uses a generated secret and a deliberately unreachable local HTTPS
endpoint for the one-shot/outage path; it does not claim remote Nextcloud
synchronization evidence.

## Persistence / recovery

No persistent format changed. Directory enrollment uses the existing
mode-tagged descriptor and capability-probe artifacts. Runtime state initialization,
replay, publication and session-recovery ordering remain those implemented and
verified by steps 3.3 and 4.2. Readiness and status do not auto-enroll or rebuild
offline state.

## Remaining / next invocation

No same-ID checkpoint remains. Step **4.3 passed**; **5.1** is next eligible and
requires explicit invocation. No production Nextcloud or physical-device evidence
is claimed.

Orchestration round: **1**

Round progress: Enabled the directory CLI path, exposed mode/assurance and
actionable blocked reasons, prevented failed status refreshes from retaining
ready/current state, updated user/architecture docs, and added a non-root
Linux/arm64 command lifecycle fixture. Focused native tests, common gates, Linux
integration cross-compilation and focused Docker integration normal/race runs
passed.

Next round: **none** — selected ID 4.3 passed; 5.1 requires explicit invocation.

### Orchestration history

- Round 1: implemented mode-aware assurance/status, removed the directory CLI
  gate, added read-only/blocked-status coverage and the non-root Linux command
  lifecycle fixture, and updated documentation; focused native, lint, vet, race,
  cross-compilation and Linux/arm64 normal/race gates passed; checkpoint none,
  next eligible 5.1; outcome **passed**.

**STOP: no other ID executed.**
