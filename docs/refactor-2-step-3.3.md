# Refactoring 2 — Step 3.3 handoff

Refactoring: **2**; selected ID: **3.3**; status: **passed** (2026-12-04,
round 2).

## Delivered

- Added Linux `integration`-tagged production-guard directory fixtures for
  publisher file/directory intents interrupted after publication rename and
  before the parent-directory sync. Tests close the repository and guard, open
  a fresh validated session, then replay the retained intent. File publication
  uses `staging.NewManager`, durable checkpointing and the real state repository.
- Added an opt-in multi-container persistent-volume fixture. The first container
  enrolls a Linux named volume and leaves a prepared directory intent; a distinct
  container reopens the same volume and replays it, verifying repository
  ownership and the published directory. It then publishes a file through the
  real staging manager. A third, read-only container running as UID/GID
  `10001:10001` reads the complete `0644` file and is denied access to
  `control/mirror.json`. The writer containers ran as UID/GID `10000:10000`,
  with all capabilities dropped and `no-new-privileges`.
- Added a directory-mode local audit fixture using `audit.GuardedLocalFiles`
  and the production volume guard. It detects modified owned bytes and persists
  the normal audit-repair marker in the real repository.
- The production-guard publisher test found that Linux `volume.File` wrapped
  normal EOF in `errors.Join`; `io.Copy` then treated EOF as a read failure.
  `withFile` now returns the exact EOF sentinel only if the operation returned
  EOF and session validation still succeeds. Other access and validation errors
  remain joined and fail closed.
- Reviewed the root README and examples. Existing README text accurately says
  directory runtime remains gated; no `examples/` directory exists. No
  user-facing runtime behavior or persistence format changed.
- Reopened the gate review with explicit authorization. Added a production-guard
  directory-mode restart matrix covering new files, new empty directories,
  file↔empty-directory type changes, owned-file deletion and owned-empty-directory
  deletion at three interruption points: after a committed journal intent, after
  namespace rename but before parent sync, and before repository completion.
  Each case closes and reopens the Linux directory session and real repository,
  replays, and verifies the final object plus ownership state.
- Added an opt-in dedicated-mode cumulative stage-3 integration fixture on an
  isolated Linux mount. It traverses real repository → staging → publication →
  session reopen/replay → local audit repair evidence → bounded staging cleanup.

## Exported contracts / boundaries

- `publisher.New` and `audit.GuardedLocalFiles` continue to operate only through
  the supplied validated `volume.Guard`; no path-based fallback was added.
- Directory publisher intents continue to persist and compare the prepared
  object's `Device` and `Inode`. Reopening the tested Linux named volume in a
  recreated container retained that identity and replay succeeded. Existing
  mismatch tests still block rather than infer identity from path/hash or
  rewrite pending evidence. Other storage that changes identity remains
  unsupported for that pending operation and must preserve the intent/copies.
- The directory file publication fixture now traverses real state checkpoint
  ownership → staging manager → publisher intent/rename → session reopen/replay
  → completed repository entry. The local audit remains independent and queues
  ordinary repair work.
- No journal version, state schema, configuration format or migration changed.
  Runtime directory-mode cutover remains gated.
- Linux guarded `Read`/`ReadAt` preserves exact `io.EOF` when post-operation
  session validation succeeds. A session/access failure accompanying a read
  remains an error and cannot be mistaken for clean end-of-stream.
- Stage-3 mode coverage now includes a complete dedicated production-guard
  traversal in `pipeline_linux_integration_test.go`. The directory traversal is
  evidenced across the step-3.1 repository fixture, step-3.2 staging/maintenance
  fixture, and step-3.3 publisher/replay and audit fixtures; the new restart
  matrix exercises directory-specific publisher boundaries through the guard.

## Checks and evidence

Local environment: macOS `darwin/arm64`, Go **1.27.4**,
golangci-lint **2.15.0**. Docker Desktop / Engine **27.5.1** ran
`golang:1.27.4` Linux/arm64 containers.

| Check | Result |
| --- | --- |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed (command exited 0; package results were cached). |
| `git diff --check` | Passed. |
| Focused directory publisher and local-audit Linux fixtures | Passed with `-tags=integration -count=1`; source bind read-only, disposable `/tmp`, all capabilities dropped and `no-new-privileges`. |
| Separate-container named-volume replay and reader | Passed in sequential Docker containers: prepare/replay as UID/GID `10000:10000`, then a read-only mount as UID/GID `10001:10001`; all capabilities dropped and `no-new-privileges`. The reader saw complete published bytes and could not open control state. |
| Full relevant tagged Linux package set | Passed serially (`-p 1`) for staging, state, maintenance, publisher, audit and volume. Container root supervisor had only `CHOWN`, `DAC_OVERRIDE`, `SETUID` and `SETGID` capabilities, with `no-new-privileges`. |
| Round-2 `TestDirectoryPublisherRestartBoundaryMatrixIntegration` | Passed on Linux/arm64 via Docker Desktop / Engine 27.5.1 with all capabilities dropped and `no-new-privileges`; 18 production-guard cases (six object classes × three interruption boundaries) each reopened the directory session and repository before replay. |
| Round-2 `TestDedicatedStageThreePipelineIntegration` | Passed on Linux/arm64 in a disposable dedicated tmpfs mount, with all capabilities dropped and `no-new-privileges`; verified guarded state→stage→publish→reopen/replay→local audit→bounded cleanup. |
| Round-2 full relevant tagged Linux package set | Passed serially (`-p 1`) for staging, state, maintenance, publisher, audit and volume, including both new fixtures. Supervisor had `CHOWN`, `DAC_OVERRIDE`, `SETUID` and `SETGID` capabilities and `no-new-privileges`. |
| Round-2 separate-container named-volume replay and reader | Passed again using a fresh disposable named volume; prepare/replay as UID/GID `10000:10000`, then read-only reader as UID/GID `10001:10001`, all capabilities dropped and `no-new-privileges`. |
| Round-2 common local gates | `golangci-lint run ./...` passed with 0 issues; `go vet ./...` passed; `go test -race ./...` passed. |
| Round-2 `git diff --check` | Passed after source and handoff/progress updates. |

Focused Linux fixture command:

```sh
docker run --rm --cap-drop=ALL --security-opt=no-new-privileges \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --tmpfs /tmp:rw,nosuid,nodev,exec -w /src \
  -e GOCACHE=/tmp/gocache -e GOPATH=/tmp/gopath golang:1.27.4 \
  go test -tags=integration -count=1 \
  -run 'TestDirectoryPublisherReplayAfterFreshSessionIntegration|TestDirectoryLocalAuditUsesGuardAndQueuesRepairIntegration' \
  ./internal/publisher ./internal/audit
```

The multi-container fixture used a fresh disposable named volume, set its empty
mount root to mode `0777` before starting the test containers, then ran
`TestDirectoryPublisherReplayAcrossContainerRecreationIntegration` twice with
`NCSYNC_TEST_DIRECTORY_PUBLISHER_ROOT=/data`, first with
`NCSYNC_TEST_DIRECTORY_PUBLISHER_PHASE=prepare`, then `replay`. Each invocation
mounted that same named volume at `/data`, used a read-only source bind and
`--user 10000:10000`. A third invocation used
`NCSYNC_TEST_DIRECTORY_PUBLISHER_PHASE=reader`, mounted the same volume
read-only, and ran as `--user 10001:10001`; the volume was removed after the run.

The full relevant Linux package command was:

```sh
go test -p 1 -tags=integration -count=1 \
  ./internal/staging ./internal/state ./internal/maintenance \
  ./internal/publisher ./internal/audit ./internal/volume
```

It ran inside `golang:1.27.4` on Docker Engine **27.5.1**, with a read-only
source bind, disposable `/tmp`, `--cap-drop=ALL`,
`--cap-add=CHOWN --cap-add=DAC_OVERRIDE --cap-add=SETUID --cap-add=SETGID`,
and `--security-opt=no-new-privileges`. The container created an empty
`/srv/ncsync` because an existing volume unit-test fixture validates that fixed
configured path. Serial package execution passed; an initial parallel run had
the maintenance child fixture exit nonzero, while the standalone maintenance
package and subsequent serial full set passed. No failure remained.

Evidence: `internal/publisher/replay_directory_linux_integration_test.go`
(`TestDirectoryPublisherReplayAfterFreshSessionIntegration` and opt-in
`TestDirectoryPublisherReplayAcrossContainerRecreationIntegration`);
`internal/audit/audit_directory_linux_integration_test.go`
(`TestDirectoryLocalAuditUsesGuardAndQueuesRepairIntegration`);
`internal/volume/volume_linux_file.go` (`File.withFile` EOF handling);
`internal/publisher/publisher_test.go`
(`TestPublisherDirectoryReplayUsesPreparedIdentityAndPreservesRacingChildren`).
Round-2 evidence: `internal/publisher/replay_directory_linux_integration_test.go`
(`TestDirectoryPublisherRestartBoundaryMatrixIntegration`, six scenarios across
three interruption points); `internal/publisher/pipeline_linux_integration_test.go`
(`TestDedicatedStageThreePipelineIntegration`); and the existing step-3.1/3.2
and audit fixtures linked above.

Restart-boundary evidence map:

- `TestDirectoryPublisherRestartBoundaryMatrixIntegration` exercises file
  publication, empty-directory publication, file→directory and directory→file
  replacement, owned-file deletion and owned-empty-directory deletion. Each
  case interrupts after durable intent creation, after rename/before parent
  sync, and before repository completion, then closes/reopens the production
  directory guard and repository and replays.
- `TestReplayFinishesPublicationAfterBarrierAndStateFailures` covers injected
  publication rename/parent-sync, consumed staging sync, metadata/file-sync,
  retirement-state transaction, repository-completion transaction and intent
  removal failures. `TestCrashReplayDropsUnsyncedNamespaceChanges` covers
  post-rename crash replay for new/replaced files, file→directory,
  empty-directory creation, directory→file and owned deletion using the
  durable fake-storage crash model.
- `TestPublisherTypeChangesAndOwnedDeletion`,
  `TestDeletionReplayDoesNotCompleteWithoutVerifiedRetirement`,
  `TestPublisherRequiresRepeatedAbsenceBeforeOwnedDeletion`, and
  `TestPublisherDirectoryReplayUsesPreparedIdentityAndPreservesRacingChildren`
  cover ownership validation, nonempty-directory preservation, delayed deletion,
  missing retirement evidence, identity mismatch and racing unknown children.

Cumulative stage-3 mode map:

- **Directory:** `TestDirectoryRepositoryUsesProductionGuardNonRootIntegration`
  (3.1 state create/reopen/rebuild);
  `TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration`
  (3.2 guarded staging and bounded cleanup);
  `TestDirectoryPublisherReplayAfterFreshSessionIntegration` and
  `TestDirectoryPublisherRestartBoundaryMatrixIntegration` (3.3 staging,
  publication and reopened replay); and
  `TestDirectoryLocalAuditUsesGuardAndQueuesRepairIntegration` (3.3 guarded
  local audit/repair evidence).
- **Dedicated:** `TestDedicatedStageThreePipelineIntegration` traverses
  repository, staging, publication, volume/repository reopen and replay, local
  audit repair evidence and bounded cleanup through the dedicated production
  guard on an isolated Linux mount.

The opt-in dedicated-mode fixture ran with a disposable tmpfs mounted at `/data`,
`/run/lock/ncsync` supplied as a private tmpfs, and
`NCSYNC_TEST_DEDICATED_ROOT=/data`. Its focused command was:

```sh
docker run --rm --cap-drop=ALL --security-opt=no-new-privileges \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --tmpfs /tmp:rw,nosuid,nodev,exec \
  --tmpfs /data:rw,nosuid,nodev,mode=0700 \
  --tmpfs /run/lock/ncsync:rw,nosuid,nodev,mode=0700 \
  -w /src -e GOCACHE=/tmp/gocache -e GOPATH=/tmp/gopath \
  -e NCSYNC_TEST_DEDICATED_ROOT=/data golang:1.27.4 \
  go test -tags=integration -count=1 \
  -run '^TestDedicatedStageThreePipelineIntegration$' ./internal/publisher
```

The directory boundary matrix used the same read-only source bind, disposable
`/tmp`, `--cap-drop=ALL` and `no-new-privileges`, selecting
`TestDirectoryPublisherRestartBoundaryMatrixIntegration` from
`./internal/publisher`.

## Persistence / recovery

No persistent schema or journal format changed. The interrupted directory
publication intent retained the existing serialized object ID; replay on the
recreated container verified that same identity before completing. On the tested
Linux named volume, publication and replay passed. No power-loss or
Linux-host-bind behavior is claimed. Unknown/contradictory identity remains a
blocking condition; no object or pending intent is rewritten or cleaned up.
The new matrix confirms the existing durable intent remains replay authority for
all tested directory publication/type-change/deletion interruptions. The
dedicated pipeline uses the existing journal and repository formats unchanged.

## Remaining / next invocation

No same-ID checkpoint remains. The completed restart matrix and cumulative
stage-3 traversal for both modes pass, along with common gates, the full relevant
tagged Linux package set, and replay/read-only access across actual container
recreation on a persistent named volume. Power-loss, Linux-host-bind,
real-Nextcloud and device evidence remain unclaimed. Step **4.1** is next
eligible and requires explicit invocation; no successor was run.

Orchestration round: **2**

Round progress: Reopened the prior pass only under explicit authorization to
complete the restart-boundary matrix and cumulative both-mode review. Added
18 directory production-guard restart cases plus a dedicated-mode end-to-end
stage-3 fixture. Mapped the existing unit crash/replay matrix and step-3.1/3.2
directory contracts to the card. The focused fixtures, full serial relevant
Linux package set, fresh named-volume container-recreation/reader run, lint,
vet, race and diff checks passed.

Next round: **none** — selected ID 3.3 passed; no same-ID continuation remains.

### Orchestration history

- Round 1: added the directory publisher/replay/audit production-guard fixtures,
  validated replay across separate containers on a persistent Linux named
  volume, fixed exact EOF preservation for guarded reads, and passed the
  focused, common and full relevant Linux gates; checkpoint none; outcome
  **passed**.
- Round 2: reopened with explicit authorization to close the selected card's
  restart matrix and cumulative both-mode traversal evidence; added six
  directory-mode object scenarios across journal, namespace-sync and completion
  boundaries, plus a dedicated-mode end-to-end pipeline with audit and bounded
  cleanup; all focused/common/full relevant Linux and persistent-volume gates
  passed; checkpoint none; outcome **passed**.

**STOP: no other ID executed.**
