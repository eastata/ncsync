# Refactoring 2 — Step 4.1 handoff

Refactoring: **2**; selected ID: **4.1**; status: **passed** (2026-12-04,
orchestration round 1).

## Delivered

- `internal/volume/volume_linux_status.go` provides the directory-mode private
  endpoint lifecycle. The listener and dialer use `/proc/self/fd/<controlFD>/status.sock`;
  the listener validates the guarded control directory, creates under umask
  `0077`, verifies the socket's owner/type/link count/permissions, and only
  removes an owned socket whose device/inode still match. Dialing checks the
  configured directory descriptor and endpoint without acquiring the writer lock.
- `cmd/ncsync/runtime.go` routes live directory status to the private endpoint.
  Dedicated mode retains its protected host socket, now with owner/type checks
  and identity-checked stale/close cleanup. Directory `status` is allowed by the
  CLI; enrollment, readiness, `serve` and `sync-once` remain gated.
- `internal/state/repository.go` adds `OpenInspectionRepository`, an existing-only
  status path. It rejects pending maintenance/control publication and SQLite
  journal/WAL/SHM recovery artifacts. `internal/state/sqlite_vfs.go` opens SQLite
  with `mode=ro`, refuses writable/create/delete/sync operations, and the
  inspection opener validates identity/schema without initialization, migration
  or maintenance recovery.
- Added regression coverage for read-only inspection, preserved state/recovery
  artifacts, endpoint permissions/stale/foreign names, live and offline status,
  active writer exclusion, a second status process, long roots, root replacement,
  missing/corrupt/non-private state and no enrollment or state creation.
- Reviewed and updated the root README and `docs/architecture.md`; no
  `examples/` directory exists. Directory synchronization/readiness/enrollment
  remains described as gated; directory status is now documented.

## Exported contracts / boundaries

- `volume.ListenDirectoryStatusEndpoint` requires the already-open, validated
  directory writer guard. Its cleanup closes the listener, identity-checks and
  unlinks only its own endpoint, then closes the retained control-directory
  handle. Runtime shutdown invokes this cleanup before closing the repository
  and guard.
- `volume.DialDirectoryStatusEndpoint` opens and verifies the configured root,
  private control namespace, enrollment descriptor and private socket; it takes
  no writer lock and does not open SQLite.
- Dedicated status continues to use `volume.StatusSocketPath`; directory mode
  does not use `/run/lock/ncsync`.
- `state.OpenInspectionRepository` requires a caller-held `volume.Guard` for its
  full lifetime. It does not create, rebuild, migrate, repair or replay state.
  Pending maintenance/publication or SQLite recovery artifacts make offline
  status unavailable and remain untouched.
- No repository format, journal format, enrollment descriptor or persistent
  ownership changed. CLI synchronization and readiness cutover remains gated.
- The following ID, **4.2**, must independently implement session recovery; no
  recovery behavior was pulled into 4.1.

## Checks and evidence

Local environment: macOS `darwin/arm64`, Go **1.27.4**, golangci-lint
**2.15.0**. Linux checks ran in Docker Desktop / Engine **27.5.1**, Go
**1.27.4**, `linux/arm64`, as UID/GID `10000:10000`, with all capabilities
dropped, `no-new-privileges`, a read-only source mount and disposable `/tmp`.

| Check | Result |
| --- | --- |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. An initial run found the new dedicated socket fixture's too-long macOS temp path; the fixture now uses a short `/tmp` path and the full rerun passed. |
| `go test ./internal/state -run 'TestInspection' -count=1` | Passed; verifies read-only query/write rejection, no state artifact creation, and preservation of pending SQLite recovery data. |
| `go test ./cmd/ncsync -run 'TestStatusEndpointRejectsForeignNamesAndActiveOwners\|TestLocalStatusSocketPublishesBoundedRuntimeSnapshot' -count=1` | Passed; dedicated socket operation and protected endpoint conflict behavior. |
| Docker `go test -tags=integration -count=1 -run 'Test(LocalStatusSocketPublishesBoundedRuntimeSnapshot\|StatusEndpointRejectsForeignNamesAndActiveOwners\|DirectoryStatus(LiveAndOfflineInspection\|DoesNotEnrollOrRepairState)Integration)' ./cmd/ncsync` | Passed on Linux/arm64 as UID/GID 10000. Covers dedicated status, directory live/offline status, second-process query, endpoint unavailability while the writer is held, root replacement, long-root addressing, preserved work/intent state, missing/corrupt/non-private index and absence of enrollment/repair. |
| Docker `go test -count=1 -run '^TestDirectoryStatusEndpoint' ./internal/volume` | Passed on Linux/arm64 as UID/GID 10000; covers private FD-anchored bind/dial/cleanup plus stale, foreign regular-file and non-private socket handling. |
| `GOOS=linux GOARCH=arm64 go test -c -tags=integration ... ./cmd/ncsync` | Passed. |
| `git diff --check` | Passed after handoff/progress updates. |

No real-Nextcloud, power-loss, Linux host-bind or device evidence is claimed.

## Persistence / recovery

No persistent format changed. Live status only reads the bounded in-memory
snapshot. Offline status holds the selected storage guard and uses read-only
SQLite; if state requires mutation for recovery, or if a recognized recovery
artifact is present, it reports unavailable without changing the artifact.
Directory endpoint addressing remains anchored to the private control directory,
not a long configured-root pathname. Shutdown closes the endpoint before
repository and guard release.

## Remaining / next invocation

No same-ID checkpoint remains. The focused Linux integration matrix, Linux
directory volume endpoint tests and all common lint/vet/race gates passed.
Step **4.2** is next eligible and requires explicit invocation; no successor was
run.

Orchestration round: **1**

Round progress: Added mode-aware live status endpoints, locked offline
inspection-only SQLite opening, focused native and Linux/arm64 regression
coverage, and README/architecture updates. Common gates and focused Linux tests
passed. The first common race run caught and led to correction of a long
macOS socket-fixture path; the final common rerun passed.

Next round: **none** — selected ID 4.1 passed; no same-ID continuation remains.

### Orchestration history

- Round 1: implemented directory FD-anchored status and read-only stopped
  inspection, kept synchronization/readiness/enrollment gated, added status
  lifecycle and no-mutation coverage, and updated user/architecture docs; fixed
  one long macOS test path found by the first race run; final focused Linux and
  common gates passed; checkpoint none; outcome **passed**.

**STOP: no other ID executed.**
