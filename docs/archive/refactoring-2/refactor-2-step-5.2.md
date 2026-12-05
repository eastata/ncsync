# Refactoring 2 — Step 5.2 handoff

Refactoring: **2**; selected ID: **5.2**; status: **passed** (2026-12-04,
orchestration round 1).

## Delivered

- Extended `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` to accept an
  explicit storage mode. `stage-5.3` now reuses its dedicated-mode profiles and
  adds a 256-MiB/one-CPU, no-swap directory-mode mixed-work run on an isolated
  named volume, as UID/GID `1000:1000`, with all capabilities dropped,
  `no-new-privileges`, and no dedicated-mode lock mount.
- The directory workload closes/reopens the engine after the outage, rebuilds
  source observations, resumes reconciliation, runs local/remote audit cycles
  and bounded maintenance, and verifies the durable queue drains. Sampling now
  reports RSS/cgroup peak, queue/goroutine/thread/FD/socket counts, index/control
  artifacts, tree bytes/inodes, advisory available bytes/inodes and recovery
  duration; sampled storage bounds are asserted.
- Updated `docs/integration.md` with the mode/profile and its measurement and
  evidence limits.
- Corrected the Linux live-status integration fixture to initialize its
  mode/assurance fields; the intended contract check now passes in the Linux
  integration run.
- Added this compact requirements-to-evidence map. Existing 3.2, 3.3, 4.2,
  4.3 and 5.1 handoffs remain the detailed historical evidence sources.

## Exported contracts / evidence map

| Contract | Evidence and scope |
| --- | --- |
| DATA3, DEL1–4: ordered durability, replay, ownership and delayed deletion | Deterministic `internal/publisher/publisher_test.go` cases `TestReplayFinishesPublicationAfterBarrierAndStateFailures`, `TestCrashReplayDropsUnsyncedNamespaceChanges`, `TestPublisherPropagatesCloseAndRetirementFailures`, and deletion/ownership cases; production-guard Linux `TestDirectoryPublisherRestartBoundaryMatrixIntegration` plus the dedicated stage-3 pipeline. Both modes' representative Linux package set passed this round. See [3.3](refactor-2-step-3.3.md). |
| DATA4–5: verified transfer, local/remote audit and recovery | `./scripts/integration.sh storage-modes` passed real Nextcloud update and durable partial-download interruption/recreation/resume in the non-root production image; `stage-5.1` audit/repair evidence is in [5.1](refactor-2-step-5.1.md). The mixed-work workload runs audits after engine reopen in directory mode. No provider-checksum guarantee is inferred. |
| RES2, CAP3, STO5: advisory capacity and pressure recovery | `TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries`, `TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries`, `TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence`, and the non-root production-guard directory staging/maintenance fixture cover shared-space, quota/inode, permission-read-only/restored-access and bounded cleanup. See [3.2](refactor-2-step-3.2.md). The sampled directory `Capacity` values are shared-filesystem observations, not reservations. |
| DATA6 / STO6 / REC1–3: state, wrong-tree, close/replay and status | Linux `cmd/ncsync` integration tests passed for directory close failure, original-tree requirement, actual-engine reopen, replay failure/retry, shutdown cancellation and live/offline status. Dedicated actual-engine tests passed; real EROFS pending-intent recovery was also run separately with `CAP_SYS_ADMIN`. Deterministic refresh-failure tests ensure readiness/coverage do not retain stale `ready`/`current`. See [4.2](refactor-2-step-4.2.md) and [4.3](refactor-2-step-4.3.md). |
| Directory-mode bounded resources | The Linux/arm64 `stage-5.3` profile passed at 256 MiB, one CPU and no swap, as UID/GID `1000:1000` on an isolated Docker named-volume allocation. It contains a bounded outage, 24 incoming remote files, close/reopen and source-index rebuild, recovery, local/remote audit and maintenance. It is an engine integration harness, not a resource result from the production image or target device. |

## Checks and measured evidence

Environment: macOS `darwin/arm64`, Go **1.27.4**, golangci-lint **2.15.0**;
Docker Desktop / Engine **27.5.1**, Linux/arm64; integration image Go **1.27.4**.

| Check | Result |
| --- | --- |
| `./scripts/integration.sh storage-modes` | Passed. Built and exercised the Linux/arm64 production image as UID/GID `1000:1000`; real Nextcloud initial sync, update, durable partial transfer interruption, container recreation/recovery and status passed, as did the dedicated stage-4.6 CLI smoke. Generated integration resources were cleaned. |
| `./scripts/integration.sh stage-5.3` | Passed after the final measurement/bounds change: dedicated 256-MiB, 1-GiB and 2-GiB profiles, plus the directory 256-MiB profile. All used one CPU and no swap; directory used a named volume and non-root UID/GID `1000:1000`. |
| Directory 256-MiB resource sample | Cgroup peak **32,047,104 bytes** (about 30.6 MiB); sampled RSS **25,694,208 bytes** at completion; queue **2 → 0**, goroutines **22 → 16**, threads **5**, FDs **12**, sockets **2**; tree **1,606,153 bytes / 45 inodes**, index **81,920 bytes**, control artifacts **205,321 bytes / 9 files**; measured recovery **18.28 s** from proxy restoration through queue drain and post-reopen audits/maintenance. The reported available capacity (about 1.01 TB / 66.8 million inodes) is advisory and reflects the Docker-backed filesystem, not an allocation reservation or target filesystem guarantee. |
| `go test -tags=integration -count=1 ./cmd/ncsync` | Passed on Linux/arm64 with disposable tmpfs mounts for the dedicated roots and lock path, read-only source bind, all capabilities dropped, `no-new-privileges` and disposable `/tmp`. |
| Dedicated EROFS recovery fixture | Passed separately with only `CAP_SYS_ADMIN` added: `TestDedicatedRuntimeRecoveryReplaysPendingIntentAfterPermissionAndEROFSRestorationIntegration`. It preserved and replayed the pending intent after restoration. |
| Tagged Linux packages | Passed serially with `-p 1` for `./internal/staging ./internal/state ./internal/maintenance ./internal/publisher ./internal/audit ./internal/volume`, using disposable `/srv/ncsync` and `/tmp`, read-only source bind and only `CHOWN`, `DAC_OVERRIDE`, `SETUID`, `SETGID` capabilities. An initial invocation omitted `/srv/ncsync` and failed the existing volume fixture's configured-root precondition; adding the documented disposable mount made the full set pass. |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. |
| `sh -n scripts/integration.sh`; `git diff --check` | Passed. |

The broad tagged `cmd/ncsync` invocation without dedicated tmpfs mounts initially
failed its mount-specific fixtures. The corrected invocation supplied those
fixtures and passed. The broad invocation also lacks `CAP_SYS_ADMIN`, so the
separate dedicated EROFS run above is the evidence for the real remount fault.
The directory status fixture previously initialized a status store without
mode/assurance, causing its contract assertion to fail; its fixture now supplies
the same expected mode and assurance that a runtime snapshot publishes.

## Persistence / recovery and limitations

No production configuration, descriptor, SQLite schema or journal format changed.
The workload's named volume, Nextcloud stack, credentials, CA and test binary
were disposable and cleaned. No production state was created or migrated.

The workload's 72-hour audit cadence is simulated, not 72 wall-clock hours.
The directory available-capacity reading is not a quota or exclusivity claim.
No Linux host-bind, physical power-loss, target-device, Pi/systemd/boot or
multi-day long-run evidence is claimed. Directory mode retains its documented
limits around backing-device/descriptor uncertainty, shared capacity and
undetectable hidden overlap; dedicated mode claims only its independently
verified mount contract.

**Requirement revision after review:** The original DATA6 required automatic
runtime rebuild of corrupt/missing state, which was not wired or demonstrated.
The user authorized changing DATA6 to fail closed and require operator
intervention for detected unrecoverable state. The test still explicitly calls
the rebuild helper; it is not evidence of an automatic runtime rebuild or a
supported production repair command. Total loss of all state artifacts may be
indistinguishable from first use. Step 5.3 must document these limits and preserve
the requirement not to delete or claim unverified files.

## Remaining / next invocation

No same-ID gate remains. Step **5.2 passed**; **5.3** is next eligible and
requires explicit invocation. Its closeout must document the revised DATA6
contract and the lack of a production automatic-rebuild or repair command.

Orchestration round: **1**

Round progress: Added and passed the bounded non-root directory resource profile
with post-reopen audit/maintenance and resource sampling; passed both disposable
Nextcloud gates, the focused Linux fault/status/replay suites and common local
checks; persisted the compact dual-mode evidence map and explicit DATA6 caveat.

Next round: **none** — selected ID 5.2 passed. The orchestrator may explicitly
invoke 5.3; no successor was run here.

### Orchestration history

- Round 1: added directory-mode resource sampling and recovery-duration
  evidence; passed storage-modes, stage-5.3, Linux integration/fault suites and
  common gates; checkpoint none; next eligible 5.3; outcome **passed**.

**STOP: no other ID executed.**
