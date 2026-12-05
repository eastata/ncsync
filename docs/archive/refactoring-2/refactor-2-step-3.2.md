# Refactoring 2 — Step 3.2 handoff

Refactoring: **2**; selected ID: **3.2**; status: **passed** (2026-12-04,
round 3).

## Delivered

- Confirmed staging and owned maintenance use the same `volume.Guard` boundary
  for dedicated and directory sessions; clarified `staging.NewManager`'s
  mode-neutral contract without changing public runtime gating.
- Added deterministic staging-write failure coverage for `ENOSPC`, `EDQUOT` and
  `EROFS`. Wrapped failures retain their identity, leave the last complete mirror
  bytes unchanged and do not advance checkpoint ownership.
- Fixed failed staging-file creation to roll back the checkpoint written before
  `O_CREAT`, joining any rollback error with the original error. This prevents a
  failed allocation from blocking a retry after access or inode availability is
  restored.
- Added deterministic races for shared byte capacity consumed after admission
  but before a write (`ENOSPC` with unchanged checkpoint, then successful retry)
  and inode exhaustion during staging-file creation (ownership/reservations
  released, then same-owner retry succeeds).
- Added a Linux `integration`-tagged, production-guard-backed directory fixture.
  As a non-root process it enrolls and opens a directory session, creates the
  repository and staging manager, checkpoints old and active replacements,
  exercises bounded owned cleanup and verifies that active/unknown staging
  artifacts, the permanent lock and descriptor survive, and operator-owned root
  siblings retain their bytes and permissions.
- Corrected the earlier fixture: its capacity consumer was another write in the
  same UID/process, not a separate filesystem user. The revised Linux fixture
  runs directory operations as UID/GID `10000:10000`, coordinates an independent
  writer as UID/GID `10001:10000` through a group-shared sticky (`01770`) test
  root, verifies the consumer's file ownership, and observes reduced shared
  capacity before the already-admitted staging write. The sticky root prevents
  the consumer from unlinking service-owned siblings.
- Retained the permission-read-only staging check: access fails, then the same
  owner retries successfully after access is restored.
- Reviewed root README/examples. README statements remain accurate; no
  `examples/` directory exists. No user-facing behavior or persistence format
  changed.

## Exported contracts / boundaries

- `staging.NewManager(guard, repository, admission, policy)` accepts a retained
  `volume.Guard` for either validated storage mode. The caller continues to own
  the guard and repository.
- Capacity from `Guard.Capacity()` is an advisory snapshot, not an exclusive
  reservation or quota guarantee. Staging retains aggregate byte/inode
  reservations and recovery floors, and surfaces actual write errors with their
  `errors.Is` identity intact.
- If checkpoint ownership is committed but staging `O_CREAT` fails, the manager
  attempts to delete that newly created checkpoint with a non-cancelled context;
  it returns both the allocation and cleanup errors if rollback itself fails.
- `Manager.ReclaimOrphans` removes only aged canonical unreferenced staging files;
  `Manager.ReclaimAbandonedCheckpoints` removes only exact aged owned artifacts,
  after the checkpoint transaction succeeds. Unknown/noncanonical artifacts and
  active ownership are preserved.
- `maintenance.New(...).RunBatch` advances bounded cleanup pages and persists
  cursors atomically under `control/`. It does not treat `.ncsync.lock`,
  `control/mirror.json` or unrelated siblings as disposable.
- No publisher/replay, state schema or public directory runtime contract was
  changed. The Linux fixture and enrollment/session seams compile only with
  `-tags=integration`.

## Checks and evidence

Local environment: macOS `darwin/arm64`, Go **1.27.4**,
golangci-lint **2.15.0**. Docker Desktop / Engine **27.5.1** ran Linux
`aarch64` containers.

| Check | Result |
| --- | --- |
| `go test ./internal/staging ./internal/maintenance ./internal/state ./internal/volume` | Passed. |
| `make lint` (`golangci-lint run ./...`) | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. |
| `git diff --check` | Passed after handoff/progress updates. |
| Linux integration package checks (exact commands below) | Both passed on Linux/aarch64 as UID:GID `10000:10000`, all capabilities dropped, `no-new-privileges`; the combined run includes the directory production-guard fixture and the full tagged state package. |
| Round-2 `go test ./internal/staging -run 'TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries\|TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries\|TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence' -count=1` | Passed. |
| Round-2 `golangci-lint run ./...` | Passed, 0 issues (Go 1.27.4, golangci-lint 2.15.0, darwin/arm64). |
| Round-2 `go vet ./...` | Passed (Go 1.27.4, darwin/arm64). |
| Round-2 `go test -race ./...` | Passed (Go 1.27.4, darwin/arm64). |
| Round-2 full relevant Linux integration package set | Passed on Linux/arm64 as UID:GID `10000:10000`, all capabilities dropped, `no-new-privileges`; includes production-guard shared-capacity and permission-read-only/restored-access operations. The capacity write was same-process/same-UID, not separate-user evidence. |
| Non-root directory maintenance fixture sibling check | Passed; asserts the original sibling and same-process capacity-consumer sibling retain contents and mode `0640` after bounded cleanup. |
| Round-3 focused distinct-user Linux fixture | Passed on Linux/arm64 with Docker Engine 27.5.1; root supervisor had only `SETUID`/`SETGID` capabilities and `no-new-privileges`. The production-guard directory worker ran as UID/GID `10000:10000`; the post-admission capacity writer ran as UID/GID `10001:10000`. |
| Round-3 focused Go tests | `go test ./internal/staging ./internal/maintenance ./internal/state ./internal/volume` passed (Go 1.27.4, darwin/arm64). |
| Round-3 `golangci-lint run ./...` | Passed, 0 issues (Go 1.27.4, golangci-lint 2.15.0, darwin/arm64). |
| Round-3 `go vet ./...` | Passed (Go 1.27.4, darwin/arm64). |
| Round-3 `go test -race ./...` | Passed (Go 1.27.4, darwin/arm64). |
| Round-3 full relevant Linux integration package set | Passed on Linux/arm64 in Docker Engine 27.5.1 with the root supervisor limited to `SETUID`/`SETGID` and `no-new-privileges`; the directory fixture itself delegates all production-guard operations to UID/GID `10000:10000` and its consumer to `10001:10000`. Other tests in this package command ran under the container's root identity. |

The focused Linux command was:

```sh
docker run --rm --cap-drop=ALL --security-opt=no-new-privileges \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --tmpfs /tmp:rw,nosuid,nodev,exec -w /src \
  -e GOCACHE=/tmp/gocache -e GOPATH=/tmp/gopath \
  --user 10000:10000 golang:1.27.4 \
  go test -tags=integration -count=1 ./internal/maintenance
```

The full relevant tagged Linux package command was:

```sh
docker run --rm --cap-drop=ALL --security-opt=no-new-privileges \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --tmpfs /tmp:rw,nosuid,nodev,exec -w /src \
  -e GOCACHE=/tmp/gocache -e GOPATH=/tmp/gopath \
  --user 10000:10000 golang:1.27.4 \
  go test -tags=integration -count=1 \
  ./internal/staging ./internal/state ./internal/maintenance
```

Both Linux commands used a read-only source bind, disposable `/tmp` tmpfs,
`golang:1.27.4`, and Docker Engine **27.5.1**. The Linux fixture uses disposable
roots and a production directory guard; it is not real-Nextcloud, power-loss,
Linux-host-bind or device evidence.

Round 2 reran the full relevant Linux package command:

```sh
docker run --rm --cap-drop=ALL --security-opt=no-new-privileges \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --tmpfs /tmp:rw,nosuid,nodev,exec -w /src \
  -e GOCACHE=/tmp/gocache -e GOPATH=/tmp/gopath \
  --user 10000:10000 golang:1.27.4 \
  go test -tags=integration -count=1 \
  ./internal/staging ./internal/state ./internal/maintenance
```

Docker Desktop / Engine **27.5.1** ran these commands on Linux/arm64. The
permission-read-only fixture changes the owned staging namespace to mode `0500`
as the non-root owner, observes `EACCES`, restores `0700`, and retries the same
checkpoint owner successfully. A remounted read-only filesystem was not tested
(the container has all capabilities dropped); deterministic `EROFS` staging and
index-sync failures remain covered by unit tests.

Round 3 used the same disposable read-only source bind and `/tmp` tmpfs, with
`--cap-drop=ALL --cap-add=SETUID --cap-add=SETGID
--security-opt=no-new-privileges` (container root for the supervisor). The
focused command was:

```sh
docker run --rm --cap-drop=ALL --cap-add=SETUID --cap-add=SETGID \
  --security-opt=no-new-privileges \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --tmpfs /tmp:rw,nosuid,nodev,exec -w /src \
  -e GOCACHE=/tmp/gocache -e GOPATH=/tmp/gopath golang:1.27.4 \
  go test -tags=integration -count=1 \
  -run '^TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration$' \
  ./internal/maintenance
```

The same container options ran the full relevant tagged package set:

```sh
docker run --rm --cap-drop=ALL --cap-add=SETUID --cap-add=SETGID \
  --security-opt=no-new-privileges \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --tmpfs /tmp:rw,nosuid,nodev,exec -w /src \
  -e GOCACHE=/tmp/gocache -e GOPATH=/tmp/gopath golang:1.27.4 \
  go test -tags=integration -count=1 \
  ./internal/staging ./internal/state ./internal/maintenance
```

The root test supervisor copies the test binary to an accessible disposable
directory, starts the full directory fixture as UID/GID `10000:10000`, then
starts the one-shot capacity consumer as UID/GID `10001:10000` only after stage
admission. The fixture verifies the consumer inode's UID/GID and observed
capacity decrease before proceeding. This is actual separate-user evidence, not
a different process under the same filesystem UID. The rest of the full tagged
package command ran as container root. The fixture is scoped to disposable
storage; it does not claim quota exhaustion, remount-readonly, Linux-host-bind,
power-loss, real-Nextcloud or device behavior.

Evidence: `internal/staging/staging.go` (`NewManager`, capacity admission and
bounded cleanup and failed-create ownership rollback);
`internal/staging/staging_test.go`
(`TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence`,
`TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries`,
`TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries`);
`internal/maintenance/reclaimer_directory_linux_integration_test.go`
(`TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration`,
including the new shared-capacity and read-only/restored-access fixture steps);
`internal/maintenance/reclaimer.go` (`RunBatch` and durable progress cursor).

## Persistence / recovery

No persistent format or schema changed. Existing checkpoint ownership ordering,
permanent directory lock, descriptor and unknown-artifact preservation remain
unchanged. The new integration fixture uses disposable data only.

## Remaining / next invocation

No same-ID checkpoint remains. Round 3 corrected the previous separate-user
claim, then verified the capacity consumer's distinct UID/GID while preserving
the previously added inode-allocation, rollback/retry and read-only/restored-
access coverage. Common gates, focused tests and the relevant Linux integration
package set passed. A filesystem-wide read-only remount, real quota exhaustion,
power-loss, Linux-host-bind, real-Nextcloud and device evidence are not claimed.
Step **3.3** is next eligible and requires explicit invocation; no successor was
run.

Orchestration round: **3**

Round progress: Reopened the recorded pass at explicit authorization because
round 2's capacity consumer was same-process UID/GID `10000:10000`, contrary to
the handoff's separate-user claim. Replaced it with a root-supervised,
production-guard fixture running the service as UID/GID `10000:10000` and a
distinct capacity consumer as UID/GID `10001:10000`. Focused, common and full
relevant tagged Linux gates passed.

Next round: **none** — selected ID 3.2 passed; no same-ID continuation remains.

### Orchestration history

- Round 1: added mode-neutral manager wording, deterministic capacity/write
  failure coverage and a production-guard-backed directory staging/maintenance
  fixture; common and relevant Linux gates passed; checkpoint none; outcome
  **passed**.
- Round 2: reopened only by explicit authorization to close the missing
  shared-capacity and read-only/restored-access evidence; added deterministic
  post-admission byte/inode exhaustion and rollback/retry tests, production-guard
  non-root same-process shared-capacity and permission-read-only/restored-access
  operations, and failed-create checkpoint rollback; focused/common/Linux gates
  passed. The round-2 separate-filesystem-user claim was inaccurate because its
  consumer ran as the fixture process identity; outcome **passed with that
  evidence limitation**.
- Round 3: reopened with explicit authorization to correct the round-2 evidence;
  added a UID/GID `10001:10000` writer coordinated after admission with service
  fixture UID/GID `10000:10000`, verified ownership and reduced capacity, and
  reran focused/common/full relevant Linux gates; checkpoint none; outcome
  **passed**.

**STOP: no other ID executed.**
