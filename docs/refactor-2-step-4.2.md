# Refactoring 2 — Step 4.2 handoff

Refactoring: **2**; selected ID: **4.2**; status: **passed** (2026-12-04,
orchestration round 4 of the user-authorized budget of up to eight additional
rounds).

## Delivered (cumulative)

- `cmd/ncsync/runtime.go` now routes continuous `serve` through a storage-session
  supervisor. Startup and later session failures use the same bounded retry
  policy (maximum probe interval five minutes). Each failed engine session is
  canceled/joined by `serve`, then closes its repository before its volume guard;
  only after close succeeds may a replacement session open. `openEngine` performs
  validated storage open, repository setup and durable publisher replay before
  returning the replacement.
- The controller yields recognized identity, access, I/O, read-only, capacity
  and lock failures to the session supervisor rather than retrying the revoked
  session. The existing storage probe now checks volume capacity as well as DAV.
  Audit and maintenance loops request session recovery for the same failures and
  are joined before session close. A storage failure marks the in-memory
  readiness snapshot unavailable instead of retaining stale `ready`.
- Added deterministic lifecycle tests for close-before-reopen, canceled waiting,
  scheduler handoff and the storage failure classifier. Added a Linux
  integration fixture that revokes a real directory guard on root replacement,
  verifies the wrong tree is not enrolled or mutated, then reopens successfully
  after restoring the original enrolled tree.
- Reviewed and updated the user README and `docs/architecture.md` to describe
  same-process session recovery while clearly limiting the currently verified
  matrix.
- Added a Linux integration fixture that uses actual `openEngine` assembly and
  `engine.serve`: it replaces the enrolled directory root after the private
  status endpoint starts, verifies runtime shutdown removes that endpoint from
  the revoked session, confirms the wrong tree is untouched and rejected by a
  real replacement-engine open, restores the original tree, then assembles a
  fresh engine successfully. The supervisor cannot attempt that replacement
  until the first engine's `close` completes.
- Round 3 adds deterministic supervisor lifecycle tests for repeated replacement
  open failures followed by recovery, close failure blocking replacement,
  cancellation during a blocked replacement open/replay, and cancellation during
  bounded retry waiting. The retry test also confirms the replacement cannot
  precede closure of the failed session.
- Round 4 adds a Linux dedicated-mode integration fixture that assembles actual
  engines through `openEngine` under the continuous-session supervisor, verifies
  the live engine excludes a second writer, injects a deterministic EIO recovery
  signal, and confirms a replacement engine opens only after the prior engine
  closes. The replacement also holds the exclusive writer lock. This complements
  the prior directory actual-engine/`engine.serve` fixture; the dedicated fixture
  does not inject a filesystem EIO or exercise `engine.serve`.
- Reset round 1 adds the private `openEngineWithReplay` test seam and Linux
  directory lifecycle fixtures. One replacement calls real publisher replay,
  then injects EIO at the replay boundary; construction closes, the supervisor
  retries, and a later replacement serves. A second replacement blocks at the
  replay boundary until shutdown, then calls real replay with the canceled
  context; the supervisor stops without serving it and the directory guard can
  be reacquired. These fixtures do not inject an I/O error inside the publisher
  or exercise a pending durable intent.
- Reset round 2 adds a Linux runtime fixture that creates a durable pending file
  intent through the real staging and publisher path, then removes write access
  from only its nested mirror parent. The initial publish and replacement
  `openEngine` replay both fail with real `EACCES`; the intent remains durable
  until access is restored, after which a fresh engine replays it, verifies the
  published bytes and confirms the intent is gone.
- Reset round 3 adds the corresponding dedicated-mode actual-engine fixture:
  real staging and publication create a durable pending file intent, directory
  permissions cause real `EACCES` during publish and replacement replay, and
  restoring access lets a new engine replay and verify the bytes while removing
  the intent. It uses its own disposable tmpfs root so it can run alongside the
  existing dedicated runtime-recovery fixture without reusing enrollment state.
- Reset round 4 adds a dedicated-mode shutdown fixture that assembles real
  engines, reaches replacement publisher replay, cancels the supervisor while
  replay is blocked, then invokes the real replay with the canceled context.
  Shutdown returns the expected stop result, does not serve the replacement, and
  the dedicated writer guard can be reacquired afterward. This fixture has no
  pending intent and does not exercise `engine.serve`.
- The EROFS worker extends dedicated actual-engine pending-intent recovery: after a
  real `EACCES` publication failure leaves a durable intent, a replacement open
  while its isolated tmpfs is remounted read-only returns real `EROFS`. The
  intent is verified intact after restoring the mount, and a later replacement
  replays it and verifies the published bytes. This requires an isolated root
  test container with only `CAP_SYS_ADMIN`; it does not inject EROFS inside
  publisher replay or cover EIO, capacity recovery, root loss, or dedicated
  `engine.serve`. **Record correction:** this worker was requested as round 1 of
  the second authorized reset, but was mistakenly recorded as reset round 5;
  its implementation and evidence are preserved here under the corrected
  attribution.
- Round 2 replaces the flaky directory root-replacement runtime fixture with a
  real child-process harness. It checks old status-endpoint cleanup, wrong-tree
  non-mutation, and close-result-dependent recovery: clean close permits bounded
  in-process reopen; close error must return nonzero without replacement, then a
  fresh process opens the restored tree and replays. Ten repeated harness runs
  plus two final runs passed, but all observed clean close; the previously
  observed SQLite journal `EIO`/failed-rollback branch has not yet been exercised
  through this subprocess path.
- Newly authorized budget, round 4 adds an isolated Linux child-process fixture
  for the failed-close branch. It creates a real durable pending publication
  intent, holds a
  non-empty SQLite rollback-journal transaction, replaces the enrolled root only
  after the test observes the journal, then triggers an SQLite read error through
  the guarded VFS. `engine.close` returns the recorded VFS identity error; the
  supervisor opens no replacement and the child exits with runtime failure.
  The wrong tree remains empty. After restoring the original root, a fresh
  process opens the engine, replays the intent, verifies the published bytes and
  confirms no intent remains. The fixture is separate from the actual
  `engine.serve`/status-endpoint lifecycle test. The adjacent assertion in that
  existing fixture now recognizes the close error in its marker and the SQLite
  I/O error in child output when the previously intermittent branch occurs.

## Exported contracts / boundaries

- A storage session is reopened only after `engine.serve` has stopped the status
  endpoint and push listener and joined reconciliation, audit and maintenance
  workers; `engine.close` then closes repository before guard. A close failure
  blocks replacement rather than risking concurrent writers or stale handles.
- `serve` startup now uses the same retry path as runtime recovery. Retries call
  `openEngine`; no enrollment is called. `openEngine` opens a new validated
  volume session, opens/migrates state, constructs owners and replays publication
  intents before the service resumes.
- The controller's existing `RetryPolicy` supplies bounded exponential probes;
  production maximum is `controller.MaximumProbeInterval` (five minutes).
  Waiting is context-cancelable. One-shot `sync-once` behavior is unchanged.
- No repository schema, journal, enrollment descriptor, configuration format or
  durable work/checkpoint format changed. No test establishes a physical
  recovery-time guarantee or power-loss behavior.
- The Linux production fixture covers directory root replacement. Round 2 adds
  actual directory engine assembly and `serve` shutdown to that boundary, and
  round 4 covers dedicated actual-engine assembly/close/reopen with a deterministic
  recovery signal. Reset round 1 covers replay-boundary failure and shutdown
  cancellation; reset round 2 covers a real pending intent failing during
  directory replacement replay with `EACCES` and succeeding after restoration;
  reset round 3 covers the equivalent real pending-intent failure/restoration in
  dedicated mode; the EROFS worker (second authorized reset, round 1, previously
  misrecorded as reset round 5) covers actual read-only-mount EROFS during
  dedicated replacement open with a durable pending intent. The newly
  deterministic failed-close fixture covers actual recorded SQLite/VFS I/O
  failure, nonzero exit without replacement, and fresh-process replay after
  restoration. Dedicated `engine.serve`, EROFS inside publisher replay,
  storage-operation EIO/capacity recovery and other fault combinations remain
  untested; the revised card does not require the full fault-by-mode matrix.

## Checks and evidence

Local environment: Go **1.27.4**, `darwin/arm64`; golangci-lint **2.15.0**.
Linux fixture: Docker Engine **27.5.1**, `golang:1.27.4`, Linux/arm64, UID/GID
`10000:10000`, all capabilities dropped, `no-new-privileges`, read-only source
mount and disposable `/tmp`.

| Check | Result |
| --- | --- |
| `go test ./cmd/ncsync ./internal/controller` | Passed. |
| Focused lifecycle tests `go test ./cmd/ncsync -run 'Test(ContinuousSessionRecovery|SchedulerYieldsStorageSession)' -count=1` | Passed. |
| `golangci-lint run ./...` | Passed, 0 issues. An earlier run caught one ineffectual state reset; it was removed and the final rerun passed. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. |
| `git diff --check` | Passed. |
| Docker `go test -tags=integration -count=1 -run 'Test(DirectorySessionRecoveryRequiresOriginalEnrolledTree\|DirectoryStatus(LiveAndOfflineInspection\|DoesNotEnrollOrRepairState))Integration$' ./cmd/ncsync` | Passed on Linux/arm64 as UID/GID 10000. Exercises root replacement, wrong-tree non-mutation/rejection, restoration/reopen, plus the 4.1 directory live/offline status fixtures. |
| Focused `go test ./cmd/ncsync` | Passed. |
| Docker `go test -tags=integration -count=1 -run 'Test(DirectorySessionRecoveryRequiresOriginalEnrolledTree\|DirectoryRuntimeRecoveryReopensActualEngine)Integration$' ./cmd/ncsync` | Passed on Linux/arm64 as UID/GID 10000; exercises actual `openEngine`/`engine.serve` recovery plus the wrong-tree supervisor fixture. The first run exposed missing explicit resource limits in the fixture; after adding valid bounded test settings, the rerun passed. |
| Same focused Docker integration command with `-race` | Passed on Linux/arm64. |
| `GOOS=linux GOARCH=arm64 go test -c -tags=integration -o <temporary-binary> ./cmd/ncsync` | Passed; temporary output removed. |
| Final `git diff --check` | Passed. |
| Round 3 focused `go test ./cmd/ncsync -run 'TestContinuousSessionRecovery' -count=1` | Passed on Go 1.27.4, darwin/arm64. Covers replacement failures/retry, close-before-reopen, close-failure blocking and cancellation while waiting or opening. |
| Repeated focused recovery test `go test ./cmd/ncsync -run 'TestContinuousSessionRecovery' -count=10` | Passed. |
| Round 3 Docker `go test -tags=integration -count=1 -run 'Test(DirectorySessionRecoveryRequiresOriginalEnrolledTree\|DirectoryRuntimeRecoveryReopensActualEngine)Integration$' ./cmd/ncsync` | Passed on Docker Engine 27.5.1, Linux/arm64 (`aarch64`), Go 1.27, UID/GID 10000, all capabilities dropped, `no-new-privileges`, read-only source mount and disposable `/tmp`. |
| Round 3 `golangci-lint run ./...`, `go vet ./...`, `go test -race ./...`, `git diff --check` | All passed on Go 1.27.4/darwin/arm64; golangci-lint 2.15.0, 0 issues. |
| Round 4 focused `go test ./cmd/ncsync -run 'TestContinuousSessionRecovery' -count=1` | Passed on Go 1.27.4, darwin/arm64. |
| Round 4 Docker focused normal and race tests `go test [-race] -tags=integration -count=1 -run '^Test(DirectoryRuntimeRecoveryReopensActualEngine\|DedicatedRuntimeRecoveryReopensActualEngine)Integration$' ./cmd/ncsync` | Both passed on Docker Engine 27.5.1, Linux/arm64, Go 1.27, UID/GID 10000, all capabilities dropped, `no-new-privileges`, read-only source, disposable dedicated `/service-volume` and `/run/lock/ncsync` tmpfs mounts. The dedicated case verifies actual engine open/close/reopen and writer exclusion; its recovery signal is injected by the fixture. |
| Round 4 `golangci-lint run ./...`, `go vet ./...`, `go test -race ./...` | All passed on Go 1.27.4/darwin/arm64; golangci-lint 2.15.0, 0 issues. |
| Round 4 `GOOS=linux GOARCH=arm64 go test -c -tags=integration ... ./cmd/ncsync` | Passed; temporary binary removed. |
| Round 4 `git diff --check` | Passed after handoff/progress update. |
| Reset round 1 focused `go test ./cmd/ncsync -run 'Test(ContinuousSessionRecovery\|SchedulerYieldsStorageSession)' -count=1` | Passed on Go 1.27.4/darwin/arm64. |
| Reset round 1 focused Docker Linux/arm64 tests `go test [-race] -tags=integration -count=1 -run '^TestDirectoryRuntime(RecoveryReplayBoundaryFailureClosesAndRetries\|ShutdownCancelsBlockedReplacementReplay)Integration$' ./cmd/ncsync` | Both passed normally and under race on Docker Engine 27.5.1, Linux/arm64, Go 1.27, UID/GID 10000, all capabilities dropped, `no-new-privileges`, read-only source/rootfs and disposable executable `/tmp`. An initial attempt had `noexec` on `/tmp` and could not execute the test binary; rerun with executable tmpfs passed. |
| Reset round 1 `golangci-lint run ./...`, `go vet ./...`, `go test -race ./...` | All passed on Go 1.27.4/darwin/arm64; golangci-lint 2.15.0, 0 issues. |
| Reset round 1 `git diff --check` | Passed after handoff/progress update. |
| Reset round 2 focused lifecycle tests `go test ./cmd/ncsync ./internal/controller` and `go test ./cmd/ncsync -run 'Test(ContinuousSessionRecovery\|SchedulerYieldsStorageSession)' -count=1` | Passed on Go 1.27.4/darwin/arm64. |
| Reset round 2 Linux/arm64 actual-engine integration tests (new pending-intent `EACCES` case, replay-boundary retry, blocked replay cancellation, directory actual-engine recovery, dedicated actual-engine recovery), `go test [-race] -tags=integration -count=1 ... ./cmd/ncsync` | Both passed on Docker Engine 27.5.1, Linux/arm64, Go 1.27, UID/GID 10000, all capabilities dropped, `no-new-privileges`, read-only source, disposable executable `/tmp`, and dedicated `/service-volume` plus `/run/lock/ncsync` tmpfs. The first combined attempt omitted those dedicated-mode mounts and failed its mountpoint prerequisite; rerun with the required isolated mounts passed. |
| Reset round 2 `GOOS=linux GOARCH=arm64 go test -c -tags=integration ... ./cmd/ncsync` | Passed; temporary binary removed. |
| Reset round 2 `golangci-lint run ./...`, `go vet ./...`, `go test -race ./...` | All passed on Go 1.27.4/darwin/arm64; golangci-lint 2.15.0, 0 issues. |
| Reset round 2 `git diff --check` | Passed after handoff/progress update. |
| Reset round 3 focused local `go test ./cmd/ncsync ./internal/controller` | Passed on Go 1.27.4/darwin/arm64. |
| Reset round 3 Docker focused Linux/arm64 tests (directory pending-intent EACCES/replay-boundary retry/cancellation; dedicated actual-engine close/reopen and pending-intent EACCES/restoration), normal and `-race` | Passed on Docker Engine 27.5.1, Linux/arm64, Go 1.27.4, UID/GID 10000, all capabilities dropped, `no-new-privileges`, read-only source and rootfs, disposable executable `/tmp`, and isolated `/service-volume`, `/service-volume-replay`, and `/run/lock/ncsync` tmpfs mounts. Initial combined attempt exposed shared dedicated fixture enrollment; the replay fixture now has its own tmpfs root and the rerun passed. |
| Reset round 3 `golangci-lint run ./...`, `go vet ./...`, `go test -race ./...` | All passed on Go 1.27.4/darwin/arm64; golangci-lint 2.15.0, 0 issues. |
| Reset round 3 `GOOS=linux GOARCH=arm64 go test -c -tags=integration ... ./cmd/ncsync` | Passed; temporary binary removed. |
| Reset round 3 `git diff --check` | Passed after handoff/progress update. |
| Reset round 4 focused `go test ./cmd/ncsync` | Passed on Go 1.27.4/darwin/arm64. |
| Reset round 4 Docker focused Linux/arm64 actual-engine recovery tests (directory pending-intent replay/restoration, replay-boundary retry and blocked-replay shutdown; dedicated actual-engine reopen, blocked-replay shutdown and pending-intent replay/restoration), normal and `-race` | Passed on Docker Engine 27.5.1, Linux/arm64, Go 1.27.4, UID/GID 10000, all capabilities dropped, `no-new-privileges`, read-only source/rootfs, 2-GiB executable disposable `/tmp`, 2-GiB isolated storage tmpfs mounts and an owned private `/run/lock/ncsync` tmpfs. The new dedicated shutdown case reaches real `publisher.Replay` after cancellation and verifies guard reacquisition. Initial fixture attempts exposed undersized `/tmp`/storage mounts and lock-directory ownership/setup requirements; the corrected isolated setup passed both runs. |
| Reset round 4 `golangci-lint run ./...`, `go vet ./...`, `go test -race ./...` | All passed on Go 1.27.4/darwin/arm64; golangci-lint 2.15.0, 0 issues. |
| Reset round 4 `GOOS=linux GOARCH=arm64 go test -c -tags=integration ... ./cmd/ncsync` | Passed; temporary binary removed. |
| Reset round 4 `gofmt` and `git diff --check` | Passed for the changed fixture and handoff/progress updates. |
| Second authorized reset, round 1 local `go test ./cmd/ncsync ./internal/controller` and focused `go test ./cmd/ncsync -run 'Test(ContinuousSessionRecovery\|SchedulerYieldsStorageSession)' -count=1` | Passed on Go 1.27.4/darwin/arm64. |
| Second authorized reset, round 1 dedicated Linux/arm64 recovery tests, normal and `-race` | Passed in Docker Engine 27.5.1 / Go 1.27.4 with isolated tmpfs mounts for `/service-volume`, `/service-volume-shutdown`, `/service-volume-replay`, and `/run/lock/ncsync`; root test process had all capabilities dropped except `SYS_ADMIN`, `no-new-privileges`, and executable disposable `/tmp`. Covers actual dedicated engine open/close/reopen, blocked-replay shutdown, and pending-intent recovery after real EACCES then EROFS during replacement open. Previously mislabeled reset round 5. |
| Second authorized reset, round 1 `golangci-lint run ./...`, `go vet ./...`, `go test -race ./...` | All passed on Go 1.27.4/darwin/arm64; golangci-lint 2.15.0, 0 issues. |
| Second authorized reset, round 1 `GOOS=linux GOARCH=arm64 go test -c -tags=integration ... ./cmd/ncsync` | Passed; temporary binary removed. |
| Second authorized reset, round 1 `gofmt` and `git diff --check` | Passed for the fixture and handoff/progress updates. |
| Newly authorized budget, round 1 local `go test ./cmd/ncsync ./internal/controller`, focused `go test ./cmd/ncsync -run 'Test(ContinuousSessionRecovery|SchedulerYieldsStorageSession)' -count=1`, and common `golangci-lint run ./...`, `go vet ./...`, `go test -race ./...`, `git diff --check` | All passed on Go 1.27.4/darwin/arm64; golangci-lint 2.15.0, 0 issues. |
| Newly authorized budget, round 1 Linux/arm64 integration build and focused dedicated tests | `GOOS=linux GOARCH=arm64 go test -c -tags=integration ... ./cmd/ncsync` passed. In Docker Engine 27.5.1 / Go 1.27.4, isolated 2-GiB tmpfs volumes and executable `/tmp`, root with all capabilities dropped except `SYS_ADMIN`, `no-new-privileges`, focused dedicated actual-engine reopen, blocked-replay shutdown and pending-intent EACCES/EROFS-recovery tests passed normally. The durable intent survived real EROFS during replacement open and later replayed exact bytes. Temporary binary removed. |
| Newly authorized budget, round 1 Linux directory actual-engine recovery | Failed on Docker Linux/arm64 both as root with `SYS_ADMIN` and as UID/GID 10000 with all capabilities dropped. `TestDirectoryRuntimeRecoveryReopensActualEngineIntegration` reports `close failed storage session`: repository access to `control/index.sqlite-journal` is rejected after the configured root is replaced, followed by SQLite `disk I/O error (3338)`. Replacement does not proceed. This same-ID failure must be understood/fixed; no race variant was run this round. |
| Newly authorized budget, round 2 close-failure diagnosis | A repeated run of the original fixture failed once in five attempts with `control/index.sqlite-journal` access rejected after root replacement, SQLite `disk I/O error (3338)`, and `cannot rollback - no transaction is active`; the other attempts closed cleanly. `engine.close` attempts repository close and then guard close regardless, while `runContinuousSessions` returns any close error and cannot open a replacement; `runCLI` maps runtime failure to exit code 3. Errors are not suppressed. |
| Round 2 local focused and common gates | `go test ./cmd/ncsync ./internal/controller`, focused recovery lifecycle tests, `golangci-lint run ./...`, `go vet ./...`, and `go test -race ./...` passed on Go 1.27.4/darwin/arm64; golangci-lint 2.15.0, 0 issues. These commands were rerun after the final source and architecture updates. |
| Round 2 Linux/arm64 directory recovery child-process fixture | `go test -tags=integration -count=10 -run '^TestDirectoryRuntimeRecoveryReopensActualEngineIntegration$' ./cmd/ncsync` passed all ten runs on Docker Engine 27.5.1 / Go 1.27.4, UID/GID 10000, all capabilities dropped, `no-new-privileges`, read-only source and executable disposable `/tmp`. Every run took the clean-close path; each restored the enrolled root and proved a separate process could open the repository and complete publisher replay. A final `-count=2` run passed after adding bounded child waits, also clean-close only. |
| Round 2 focused Linux/arm64 actual-engine tests, normal and race | Directory wrong-tree/root-restoration, actual-engine runtime replacement, and real pending-intent permission-restoration tests passed normally and under `-race` on Docker Engine 27.5.1 / Go 1.27.4, UID/GID 10000, all capabilities dropped, `no-new-privileges`, read-only source and executable disposable `/tmp`. Linux/arm64 integration test binary cross-compilation passed. The updated subprocess assertion for nonzero exit after a real close error remains unobserved. |
| Round 2 `gofmt` and `git diff --check` | Passed. |
| Round 3 directory actual-engine recovery, Docker Linux/arm64, `-count=1` and `-count=5 -v` | Passed on Docker Engine 27.5.1 / Go 1.27.4, UID/GID 10000, all capabilities dropped, `no-new-privileges`, read-only source and executable 2-GiB disposable `/tmp`. An initial run with a non-executable `/tmp` could not execute the test binary; rerun with `exec` passed. All five repeated runs took the clean-close (`ok`) path; the actual SQLite close-error / exit-3 branch remains unobserved. |
| Round 3 `go test ./cmd/ncsync`, `golangci-lint run ./...`, `go vet ./...`, `go test -race ./...`, Linux/arm64 integration `go test -c`, `gofmt`, `git diff --check` | Passed on Go 1.27.4 / darwin/arm64; golangci-lint 2.15.0, 0 issues. |
| Round 4 Linux/arm64 deterministic close-error fixture `go test -tags=integration -count=5 -run '^TestDirectoryRuntimeRecoveryAfterSQLiteCloseFailureIntegration$' ./cmd/ncsync` | All five runs passed on Docker Engine 27.5.1 / Go 1.27.4, UID/GID 10000, all capabilities dropped, `no-new-privileges`, read-only source/rootfs, executable disposable `/tmp`, and isolated writable `/go` tmpfs. Each run proved active journal synchronization, VFS/SQLite I/O failure, engine close error, one open only, exit 3, wrong-tree non-mutation, restoration and fresh-process pending-intent replay with exact bytes. |
| Round 4 Linux/arm64 race tests `go test -race -tags=integration -count=1 -run '^Test(DirectoryRuntimeRecoveryAfterSQLiteCloseFailure\|DirectoryRuntimeRecoveryReopensActualEngine)Integration$' ./cmd/ncsync` | Passed on the same Docker Engine/Go/UID and confinement setup. The first attempt exposed that the prior actual-engine fixture looked for SQLite I/O text only in the close marker, while the marker carried the VFS identity error and the SQLite I/O text was in child output; the assertion was corrected and the final run passed, including the actual failed-close branch. |
| Round 4 local focused tests, `golangci-lint run ./...`, `go vet ./...`, `go test -race ./...`, `git diff --check`, Linux/arm64 integration cross-compilation | Passed on Go 1.27.4 / darwin/arm64; golangci-lint 2.15.0, 0 issues. |

Second authorized reset, round 1 fixture setup notes (previously recorded as
reset round 5): the first run mounted an ancestor instead of the
configured mount root and correctly failed its mountpoint prerequisite. An
initial attempt to remount read-only while SQLite still held writable files
returned `EBUSY`; the fault is now applied between fully closed sessions.
Reusing the same tmpfs for normal and race tests also correctly exposed the
fixture's existing enrollment state; the final normal/race run used a cleared
disposable mount between invocations.

Not run: dedicated-mode `engine.serve`; EROFS inside publisher replay (the
dedicated EROFS fixture occurs during replacement session open); storage-operation
EIO/capacity recovery; root disappearance/reappearance and wrong-tree restoration
in dedicated mode; failures at other reopen/replay boundaries; recovery-time
measurement after dependencies clear. The dedicated EIO signal remains injected
at the supervisor boundary. These combinations are recorded as untested and are
not required by the revised card's representative-evidence gate. No power-loss,
device, or recovery-time guarantee is claimed.

## Persistence / recovery

No persistent format changed. The existing repository, staging checkpoints and
pending publisher intents remain the recovery authority. Recovery closes the
old repository and guard, then constructs a fresh validated session and completes
`publisher.Replay` before starting normal work. The integration fixture confirms
that an identity-mismatched replacement tree remains untouched and that reopening
works after the original enrolled tree is restored. The round-2 runtime fixture
also exercises initial and replacement `openEngine` assembly and confirms the
actual `engine.serve` path terminates and removes its revoked-session status
endpoint before replacement is attempted. It does not inject a pending publisher
intent in that root-replacement fixture. The reset-round-2 fixture now creates a
pending intent through real staging/publication, fails its guarded install with
`EACCES` during replacement replay, and confirms the same intent completes after
permission restoration. Reset round 3 exercises the same durable-intent contract
in dedicated mode using an isolated mounted volume; actual publish and replacement
replay encounter `EACCES`, preserve the intent, and complete it after access
restoration. The EROFS worker (second authorized reset, round 1; previously
misrecorded as reset round 5) starts from a durable pending intent and confirms a
read-only dedicated mount causes `EROFS` during replacement session open; after
mount restoration, the next actual engine replays the same intent and verifies
its exact bytes. It does not prove EROFS from an operation inside
`publisher.Replay`.

The failed-close Linux fixture separately keeps a real SQLite rollback journal
and pending publication intent live across root replacement. Its raw SQLite read
forces a guarded VFS I/O error that remains recorded until `engine.close`;
`Repository.Close` propagates it, the supervisor does not reopen in-process, and
the fresh-process replay verifies the durable intent's exact bytes after the
original tree is restored.

## Remaining / next invocation

**Scope revision:** The user approved the revised 4.2 card and STO6/REC1–2:
production Docker directory mode uses one container and no other writer;
uncertain release may exit nonzero for delayed supervised restart; the five-minute
bound applies to retry waits, not complete replay; and representative existing
fault evidence is reused rather than requiring every mode/fault/phase combination.
This revision does not waive the close-error recovery gate.

The approved revision makes representative fault evidence sufficient; the
complete Cartesian fault/mode/phase matrix is explicitly not a gate. The required
revoked-root close path is now proven deterministically, including the real
`engine.close` return of a recorded VFS error, child exit 3 without a replacement
open, durable pending-intent preservation and fresh-process replay after restoring
the enrolled tree. Wrong-tree non-mutation is checked. The root README remains
accurate because it does not claim recovery after every storage fault. No examples
directory exists. `docs/architecture.md` now records the verified boundary and
remaining untested combinations.

No same-ID checkpoint remains. Step **4.2 passed**; **4.3** is next eligible and
requires explicit invocation.

Orchestration round: **4 of the authorized eight-round budget**

Round progress: Added and repeated a deterministic Linux child-process test with
an active SQLite rollback journal and pending publisher intent across enrolled
root replacement. The actual engine close returned the recorded VFS identity
error, the child exited 3 without an in-process replacement, the wrong tree stayed
empty, and a fresh process replayed exact bytes after restoration. Five normal
Linux runs and Linux race tests passed. The actual-engine fixture's close-error
assertion now checks both the VFS close marker and SQLite I/O output. Local
focused/common gates, Linux cross-compilation and `git diff --check` passed.

Next round: **none** — selected ID 4.2 passed; 4.3 remains gated on explicit
invocation.

### Orchestration history

- Round 1: implemented bounded same-process session close/reopen/replay flow and
  focused tests; Linux directory root-replacement fixture passed and confirmed
  wrong-tree rejection without mutation. Common gates and Linux cross-compilation
  passed; dedicated and full storage-fault matrix remains; checkpoint: add/run
  those actual runtime fixtures; outcome **in progress**.
- Round 2: added the actual directory engine-assembly/runtime root-replacement
  fixture, including revoked-session endpoint cleanup and close-before-reopen;
  focused Docker Linux tests (normal and race), Linux/arm64 integration
  cross-compilation, and common local gates passed. Dedicated-mode and the
  remaining fault matrix are still open; checkpoint: add those runtime fault
  fixtures; outcome **in progress**.
- Round 3: added deterministic recovery tests for repeated replacement-open
  failure and recovery, close-failure blocking, cancellation during a blocked
  replacement open, and cancellation during retry waiting. Focused tests,
  directory Linux runtime fixtures and common local gates passed; checkpoint:
  implement dedicated-mode and remaining production fault/replay/shutdown
  fixtures; outcome **in progress**.
- Round 4: added dedicated-mode Linux/arm64 actual-engine open/close/reopen and
  second-writer exclusion coverage with a deterministic EIO recovery signal.
  Focused directory/dedicated integration tests passed normally and under race;
  common local gates, focused lifecycle tests and Linux/arm64 integration
  cross-compilation passed. Checkpoint: test actual replacement replay failure
  and shutdown during blocked replay, then the full fault matrix; outcome
  **in progress**.
- Reset round 1 (explicitly authorized after four prior rounds): the invoking
  user authorized a new budget because replay-failure, replay cancellation and
  storage-fault gates remained incomplete. Added replay-boundary failure/retry
  and blocked-replay shutdown/cancellation integration coverage; actual
  publisher replay runs in the fixtures, while EIO is injected after successful
  replay and cancellation enters actual replay with no pending intent. Focused
  Linux/arm64 tests passed normally and under race as UID/GID 10000 with dropped
  capabilities and read-only source/rootfs; focused local tests and common
  lint/vet/race passed. Checkpoint: inject an actual storage-operation failure
  while replaying a durable intent, then complete the two-mode storage-fault
  matrix; outcome **in progress**.
- Reset round 2 (user-authorized continuation): added real pending-intent
  directory replay failure and restoration coverage using `EACCES` at the
  publisher's actual guarded rename; verified durable intent preservation,
  replacement-open retry, replayed bytes and intent removal. Focused Linux/arm64
  actual-engine tests passed normally and under race, alongside the directory
  and dedicated runtime fixtures; Linux integration cross-compilation and common
  lint/vet/race passed. The invoking user authorized this reset continuation
  because the broader storage-fault/reopen/shutdown gate remained incomplete
  after reset round 1. Checkpoint: extend actual-engine fault coverage to other
  storage faults, root loss/restoration and dedicated `engine.serve`; outcome
  **in progress**.
- Reset round 3 (authorized reset budget): added actual dedicated-mode
  pending-intent replay failure/restoration coverage for real `EACCES`, with
  durable-intent preservation and exact-byte completion after access returns.
  Focused Linux/arm64 normal and race tests, common lint/vet/race and Linux
  integration cross-compilation passed. Checkpoint: cover actual storage-
  operation EROFS/EIO, capacity, dedicated root loss and `engine.serve`
  shutdown/reopen; outcome **in progress**.
- Reset round 4 (user-authorized reset budget): added dedicated actual-engine
  shutdown during blocked publisher replay, verifies cancellation and subsequent
  writer-guard reacquisition; focused recovery integration tests passed normally
  and under race, as did cross-compilation and common lint/vet/race gates.
  Checkpoint: inject actual pending-intent storage-operation EROFS/EIO and
  capacity loss/restoration, then cover dedicated root loss and `engine.serve`;
  outcome **in progress**.
- Second authorized reset, round 1 (previously and incorrectly recorded as
  reset round 5): added real read-only-mount EROFS during dedicated replacement
  session open with a durable pending intent, verified preservation, then
  restored the mount and replayed exact bytes in a later actual engine. Focused
  dedicated Linux/arm64 tests passed normally and under race; common lint/vet/race
  and Linux integration cross-compilation passed. EROFS inside publisher replay,
  EIO, capacity recovery, dedicated `engine.serve` and root-loss restoration
  remain open. Checkpoint: add actual EIO/capacity recovery, then dedicated
  `engine.serve` and root-loss fixtures; outcome **in progress**.
- Newly authorized budget, round 1 (up to eight additional rounds): corrected
  the preceding EROFS worker attribution while retaining implementation and
  evidence; dedicated pending-intent EROFS/recovery tests and common gates passed.
  Found a reproducible Linux directory actual-engine root-replacement failure:
  repository close rejects the revoked root and SQLite returns disk I/O error
  3338, preventing recovery. Checkpoint: diagnose/fix this same-ID close boundary,
  then continue the required fault/runtime matrix; outcome **in progress**.
- Newly authorized budget, round 2: diagnosed that close failure is intermittent;
  a repeated original Linux run reproduced it once with journal access rejection,
  SQLite I/O error 3338 and failed rollback. Confirmed errors remain returned,
  guard close is attempted, and the CLI reports a nonzero runtime failure. Added
  a child-process root-replacement fixture that branches on actual close result
  and verifies wrong-tree non-mutation plus fresh-process repository open/replay
  after restoration. Ten repeated and two final updated runs, focused Linux
  normal/race checks, local focused/common gates and Linux cross-compilation
  passed, but all updated runs took the clean-close path. Checkpoint:
   deterministically exercise the actual SQLite close-error branch and
   fresh-process recovery from it; outcome **in progress**.
- Newly authorized budget, round 3: repeated the directory actual-engine
  subprocess fixture once and five times on Docker Linux/arm64; all runs closed
  cleanly and recovered through the clean-close path, leaving the SQLite
  close-error branch unobserved. A temporary real pending-intent extension
  failed the fixture's status-endpoint cleanup assertion and was reverted; the
  unchanged fixture then passed. Local focused/common gates, Linux integration
  cross-compilation, formatting and diff checks passed. Checkpoint: add a
  deterministic in-flight SQLite journal/transaction synchronization point and
  prove nonzero exit plus fresh-process replay after restoration; outcome
  **in progress**.
- Newly authorized budget, round 4: added a separate deterministic Linux
  failed-close fixture, isolated from status-endpoint cleanup. It synchronizes on
  a real active rollback journal and pending publisher intent, replaces the root,
  triggers a guarded SQLite I/O failure, and proves `engine.close` returns the
  recorded VFS error. The child exits 3 with no replacement session; after root
  restoration a fresh process replays the intent and verifies the published
  bytes. Five normal runs and Linux race tests passed; the actual-engine fixture's
  close-error assertion was corrected to check the VFS marker plus SQLite I/O
  output and passed. Local focused/common gates, Linux cross-compilation and
  diff check passed. The revised representative-evidence gate is complete;
  checkpoint none, next eligible 4.3 requires explicit invocation; outcome
  **passed**.

**STOP: no other ID executed.**
