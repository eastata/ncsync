# Refactoring 2 progress

This is the archived dual storage-mode execution record, formerly governed by
[the one-ID-per-session protocol](refactor.md#4-independent-session-execution-protocol).
Historical refactoring-1 progress is preserved in the
[archive](../refactoring-1/refactor-progress.md).

## Short summary

- **Scope revision:** The user approved supervised restart when session release
  is uncertain, a bounded probe-wait rather than end-to-end recovery deadline,
  and reuse of representative fault evidence. Production Docker directory mode
  assumes one container mounting the allocation and no other writer. See the
  revised requirements and 4.2–5.3 cards; earlier handoffs remain historical.
- **DATA6 revision:** The user approved operator intervention rather than
  automatic rebuild for detected unrecoverable state. Existing data remains
  protected; no production repair command or complete loss detection is claimed.
- **Active ID:** **none**. **5.1**, **5.2** and **5.3 passed** in orchestration
  round 1. Step 5.3 published separate dedicated/directory deployment examples,
  revised DATA6 operator-intervention guidance and corrected stale current-state
  claims. Its common local gates passed. `storage-modes`
  built and exercised the Linux/arm64 production image against real Nextcloud
  as UID/GID `1000:1000`, with a read-only root filesystem, dropped capabilities,
  no-new-privileges, and a persistent directory allocation. Initial sync, update,
  interrupted durable download, container recreation/recovery and status passed;
  the existing dedicated-mode stage-4.6 fixture also passed.
- **4.2 recovery history:** The session supervisor now
  cancels/joins workers, closes failed storage sessions, and retries validated
  open/replay with bounded probes. Earlier rounds recorded a Linux fixture
  exercising actual `openEngine` assembly and `engine.serve` shutdown across directory
  root-replacement recovery; focused Linux tests (including race), integration
  cross-compilation and common local gates passed. Round 3 adds deterministic
  coverage for repeated replacement-open failures, close-failure blocking, and
  cancellation during retry wait/reopen. Round 4 adds a Linux fixture assembling
  actual dedicated-mode engines through close/reopen and verifying writer
  exclusion after a deterministic EIO recovery signal. Reset round 1 added
  replay-boundary failure/retry and blocked-replay shutdown tests. Reset round 2
  adds a real pending file intent whose guarded rename gets `EACCES` during
  replacement replay; the intent survives until permission is restored, then
  replay completes and verifies bytes. Reset round 3 adds the same real
  pending-intent EACCES/replay/restoration coverage to a dedicated-mode actual
  engine using its own isolated tmpfs root. Reset round 4 adds dedicated
  actual-engine shutdown while replacement publisher replay is blocked, then
  verifies cancellation and writer-guard reacquisition. The second authorized
  reset, round 1 injects actual EROFS from a dedicated tmpfs remounted read-only
  between sessions while a pending publication intent exists; after restoring
  the mount, the next actual engine replays the intent and verifies bytes.
  **Record correction:** the EROFS worker was requested as round 1 of the second
  authorized reset, but was mistakenly recorded as reset round 5; its existing
  evidence is preserved under the corrected attribution. The former exhaustive
  fault matrix is no longer the 4.2 gate; untested combinations must remain
  explicit. The newly authorized budget, round 1, passed focused dedicated
  pending-intent EROFS recovery and common gates, but exposed directory-engine
  close failure after root replacement. Round 2 reproduced it once in five runs:
  journal access was rejected, SQLite reported `disk I/O error (3338)` and
  rollback failed. The runtime returns that close error, still attempts guard
  close, and cannot reopen the replacement; CLI runtime failures map to exit 3.
  A child-process fixture checks wrong-tree non-mutation and clean recovery, or
  nonzero exit followed by fresh-process open/replay after restoration. Round 2's
  ten repeated plus two final runs passed via clean close. Round 3 repeated the
  fixture five times; all five again took clean close. A temporary pending-intent
  extension failed the status-endpoint cleanup assertion and was reverted; the
  unchanged fixture passed once and five times. At the end of round 3, actual
  failed-close/supervised-restart recovery remained unverified. Round 4 adds a
  separate deterministic Linux fixture with an active rollback journal and
  durable pending intent; after root replacement, the guarded SQLite read fails,
  `engine.close` returns the recorded VFS identity error, and the child exits 3
  without replacement. The wrong tree stays empty; after restoration a fresh
  process replays the intent and verifies exact bytes. Five normal runs and Linux
  race tests passed. The revised representative-evidence gate is complete;
  untested fault combinations remain explicit and are not claimed as covered.
  Focused Linux tests, integration cross-compilation and local common gates passed.
- **Delivered:** 1.1 requirements/progress ratification; 1.2 disposable Linux
  primitive fixtures and evidence; 2.1 strict schema-2 storage settings and
  configuration validation; 2.2 responsibility-separated dedicated guard files
  with explicit validated-session and held-writer-exclusion invariants. The Linux
  mounted-guard fixture passed on a disposable tmpfs, including nested mount,
  bind-alias exclusion, revocation and restored-mount checks. Step 2.3 fixed
  existing-only lock opening and verified directory session lifecycle, root/lock
  revalidation, local exclusion, capacity access and permanent lock behavior.
  Step 2.4 added mode-tagged canonical descriptors, internal directory enrollment,
  ordered private capability probes and read-only enrollment checks. Its round-2
  failure-preservation test confirms a failed probe leaves its durable artifact,
  stops before descriptor publication and blocks retry without cleanup.
- **Runtime:** schema-2 configuration and dedicated runtime behavior are
  retained. Directory enrollment and readiness checking are implemented
  internally; public directory enrollment, readiness and runtime cutover remain
  gated. Existing developer data is preserved.
- **Validation through 3.1:** Go 1.27.4 and golangci-lint 2.15.0 on
  `darwin/arm64`; common lint, vet and race gates passed. Linux/arm64 volume
  cross-compilation passed. The full Linux volume package passed in disposable
  Docker Desktop 27.5.1 (`linux/arm64`) fixtures as UID/GID 10000, with all
  capabilities dropped and `no-new-privileges`; the configured root was
  root-owned/group-accessible, and enrollment on an unowned root passed.
  Step 3.1 additionally passed its full Linux state package with the
  production-guard-backed directory create/reopen/rebuild fixture as UID/GID
  10000, with all capabilities dropped and `no-new-privileges`.
  No power-loss, Linux-host-bind, or device evidence is claimed.
- Step 3.2 passed round 3 after correcting the round-2 handoff: its 4-MiB
  capacity consumer had actually run in the service process, not as another
  filesystem user. The corrected production-guard fixture runs staging as
  UID/GID 10000 and a post-admission capacity consumer as UID/GID 10001:10000,
  verifies the consumer's ownership and the capacity decrease, and passed in
  Docker Desktop / Engine 27.5.1 (`linux/arm64`) with only `SETUID`/`SETGID`
  capabilities in the root supervisor and `no-new-privileges`. Deterministic
  post-admission byte/inode exhaustion, checkpoint rollback, read-only/restored
  access, active/unknown artifact preservation, bounded cleanup, and sibling
  bytes/permissions remain covered. Common lint/vet/race and full relevant
  tagged Linux package gates passed.
  Deterministic staging `ENOSPC`/`EDQUOT`/`EROFS`, index reservation/write/sync
  failures and maintenance `ENOSPC` handling remain covered. No filesystem
  remount-readonly, power-loss, Linux-host-bind, real-Nextcloud or device
  evidence is claimed.
- Step 3.3 round 1 added production-guard directory tests for file/directory
  publication interrupted at the parent-sync boundary and replayed after a fresh
  session; file publication uses the real staging manager/checkpoint path. A
  separate-container Docker named-volume run replayed a pending directory intent
  as UID/GID 10000:10000 with all capabilities dropped; a third, read-only
  UID/GID 10001:10001 reader saw complete 0644 bytes and could not open control
  state. The guarded local-audit fixture detected damaged owned bytes and
  persisted normal repair evidence.
  That fixture exposed wrapped EOF from Linux guarded reads, which broke
  `io.Copy`; `volume.File` now preserves exact EOF only when post-I/O session
  validation succeeds. Common lint/vet/race and the full relevant tagged Linux
  package set passed. No power-loss, Linux-host-bind, real-Nextcloud or device
  evidence is claimed.
- Step 3.3 round 2 added 18 Linux production-guard restart cases (six object
  classes across durable-intent, namespace-sync and repository-completion
  interruptions), each reopened and replayed through a new validated directory
  session. A dedicated-mode Linux tmpfs fixture now traverses repository,
  staging, publication, reopen/replay, local audit and bounded cleanup. Common
  lint/vet/race, the full serial tagged Linux package set, and a fresh
  separate-container named-volume prepare/replay/read-only-reader run passed.
  The handoff maps existing unit crash/replay tests and the stage-3.1/3.2
  directory integration contracts to the cumulative gates. No power-loss,
  Linux-host-bind, real-Nextcloud or device evidence is claimed.
- Step 4.1 added a mode-aware status lifecycle: directory status binds/dials
  `control/status.sock` through `/proc/self/fd`, while dedicated status retains
  its protected host socket. Live status performs no state open or writer-lock
  attempt; stopped status acquires exclusion and uses an existing-only read-only
  SQLite opener that refuses pending maintenance/publication or SQLite recovery
  artifacts. Linux/arm64 tests passed as UID/GID `10000:10000` for live and
  offline status, a second process, unavailable sockets with the writer lock
  held, long roots, root replacement, missing/corrupt and non-private state,
  and no artifact creation or repair. Common lint, vet and race gates passed on
  macOS; Linux endpoint and dedicated status tests passed. No real-Nextcloud,
  power-loss, host-bind or device evidence is claimed.
- Step 4.2 round 1 added a continuous `serve` session supervisor with bounded
  storage probes, worker cancellation/join, repository-before-guard close,
  validated reopen and publication replay. It handles startup outages through
  the same path, escalates storage failures from reconciliation/audit/
  maintenance, and invalidates stale readiness. Deterministic supervisor tests
  and a Linux directory root-replacement/wrong-tree/restoration fixture passed.
  Round 2 added a Linux/arm64 test using actual `openEngine` assembly and
  `engine.serve`; it verifies revoked-session endpoint cleanup, close-before-
  reopen, wrong-tree non-mutation/rejection and successful assembly after
  restoring the enrolled tree. Round 3 adds deterministic tests for repeated
  replacement-open failure and recovery, close-failure blocking, and cancellation
  during retry waiting and blocked replacement open. Focused Docker directory
  runtime tests and common local gates passed. Round 4's dedicated-mode fixture
  passed normally and under race; it assembles actual engines, verifies
  second-writer exclusion, and confirms close-before-reopen following an injected
  recovery signal. Authorized reset round 1 added a replay-boundary failure/
  retry test and a shutdown cancellation test. Reset round 2 adds an actual
  pending file intent with guarded-rename `EACCES` during replacement replay;
  the durable intent survived the failed replay and completed after permission
  restoration. Reset round 3 adds corresponding dedicated-mode actual-engine
   pending-intent EACCES/replay/restoration coverage on an isolated tmpfs root.
    Reset round 4 adds dedicated actual-engine shutdown during blocked replacement
   replay and verifies guard reacquisition. Focused Linux/arm64 directory and
   dedicated runtime tests passed normally and under race as UID/GID 10000 with
   dropped capabilities, `no-new-privileges`, read-only source/rootfs, executable
   disposable `/tmp`, isolated storage tmpfs mounts and a private lock tmpfs.
     The second-authorized-reset round-1 EROFS fixture (previously mislabeled
     reset round 5) passed normally and under race in an isolated root container
     with only `SYS_ADMIN` retained. Linux integration cross-compilation and
     common gates passed. Actual EROFS inside publisher replay, EIO/capacity
     faults, dedicated root-loss restoration and dedicated `engine.serve` remain
     untested, not required by the revised representative-evidence gate. The
     authorized budget's first round found an intermittent SQLite close error
     after directory root replacement. Round 2 reproduced it once in five
     original-fixture attempts, then added a subprocess harness that verifies
     wrong-tree non-mutation and either clean in-process recovery or nonzero
     close-error exit followed by fresh-process open/replay. Ten repeated and two
     final updated runs passed through clean close only. Round 3 also passed
     clean-close only. Round 4 deterministically synchronized on an active
     rollback journal plus pending intent, proved the actual VFS close error and
     nonzero/no-replacement branch, then restored and replayed in a fresh process.
      Five normal Linux runs and Linux race tests passed; local focused/common
      gates and Linux/arm64 integration cross-compilation passed. Step 4.2 is
      **passed**.
 - Step 4.3 exposes `storage_mode`, finite `storage_assurance` and bounded
  actionable `blocked_reason` fields; disk/status refresh failures now invalidate
  readiness and coverage; dependency outages report degraded readiness and
  incomplete reconciliation/audit coverage. Public directory CLI dispatch now
  supports enrollment, readiness, `sync-once`, `serve` and `status` without a
  mount token or host lock mount. The read-only readiness command retains its
  partial check and exit 3.
  Updated README, architecture and requirements. Native focused tests, common
  lint/vet/race gates, Linux/arm64 integration cross-compilation and a non-root
  Docker Linux/arm64 end-to-end directory CLI fixture (normal and race) passed.
  No real-Nextcloud, host-bind or device evidence is claimed. Step 4.3 is
  **passed**.
- Step 5.1 added the isolated `./scripts/integration.sh storage-modes` gate and
  updated integration/user guidance. The actual Linux/arm64 production image
  (UID/GID `1000:1000`) passed real Nextcloud enrollment, initial sync, update,
  status and 8-MiB durable partial-download interruption/recovery after container
  recreation on the same Docker Desktop named-volume allocation. It ran with
  read-only rootfs/config/secret/CA, `--cap-drop=ALL`, no-new-privileges and
  default seccomp; directory mode had no mount-identity setting or
  `/run/lock/ncsync` mount. The dedicated-mode stage-4.6 tmpfs/lock CLI smoke also
  passed. Focused storage-modes, common lint/vet/race, shell syntax and diff checks
  passed. No physical-device, production host-bind or power-loss behavior is
  claimed. Step 5.1 is **passed**.
- Step 5.2 added a 256-MiB/one-CPU/no-swap directory-mode mixed-work profile on
  an isolated named volume as UID/GID `1000:1000`, with no dedicated lock mount.
  The Linux/arm64 run passed through outage, close/reopen, source rebuild,
  reconciliation, post-reopen local/remote audits and bounded maintenance:
  cgroup peak 32,047,104 bytes, queue 2→0, goroutines 22→16, FDs 12, tree
  1,606,153 bytes/45 inodes, and 18.28-s measured recovery. Capacity readings
  remain advisory. `storage-modes`, dedicated 256-MiB/1-GiB/2-GiB resource
  profiles, focused Linux fault/status/replay suites, lint, vet, race, shell
  syntax and diff checks passed. The evidence map is in
  [step 5.2](refactor-2-step-5.2.md). The prior automatic runtime rebuild
  requirement was explicitly revised; Step 5.2 is **passed**.
- Step 5.3 updated end-user configuration and deployment guidance for both
  modes, including explicit enrollment, persistent layout, UID/GID and reader
  provisioning, assurance output, supervisor bounds and a static systemd unit.
  DATA6 now clearly requires operator intervention for detected unrecoverable
  state; no supported automatic rebuild or production repair command is claimed.
  Architecture, requirements, hardware, vocabulary, integration guidance,
  `.env.example` and the Dockerfile target comment were reconciled. Common local
  gates passed. See [step 5.3](refactor-2-step-5.3.md). Step 5.3 is **passed**.
- **Next eligible ID:** **none**; no later milestone or release is authorized
  automatically. Target-device, boot/systemd, host-bind, power-loss, full-scale
  and long-run behavior remain explicitly unverified; this closeout is not
  evidence for those environments.
- **Handoffs / requirement ownership:** [step 1.1](refactor-2-step-1.1.md);
  [step 1.2](refactor-2-step-1.2.md); [step 2.1](refactor-2-step-2.1.md);
  [step 2.2](refactor-2-step-2.2.md); [step 2.3](refactor-2-step-2.3.md);
  [step 2.4](refactor-2-step-2.4.md); [step 3.1](refactor-2-step-3.1.md);
  [step 3.2](refactor-2-step-3.2.md); [step 3.3](refactor-2-step-3.3.md);
  [step 4.1](refactor-2-step-4.1.md); [step 4.2](refactor-2-step-4.2.md);
  [step 4.3](refactor-2-step-4.3.md); [step 5.1](refactor-2-step-5.1.md);
  [step 5.2](refactor-2-step-5.2.md); [step 5.3](refactor-2-step-5.3.md).

## Execution IDs

| ID | Deliverable | Status | Handoff |
| --- | --- | --- | --- |
| 1.1 | Requirements and progress | passed | [1.1](refactor-2-step-1.1.md) |
| 1.2 | Linux primitive experiments | passed | [1.2](refactor-2-step-1.2.md) |
| 2.1 | Configuration | passed | [2.1](refactor-2-step-2.1.md) |
| 2.2 | Guard separation | passed | [2.2](refactor-2-step-2.2.md) |
| 2.3 | Directory sessions and lock | passed | [2.3](refactor-2-step-2.3.md) |
| 2.4 | Enrollment and capability checks | passed | [2.4](refactor-2-step-2.4.md) |
| 3.1 | Repository identity | passed | [3.1](refactor-2-step-3.1.md) |
| 3.2 | Staging, capacity and cleanup | passed | [3.2](refactor-2-step-3.2.md) |
| 3.3 | Publisher, replay and audit | passed | [3.3](refactor-2-step-3.3.md) |
| 4.1 | Status endpoint and offline inspection | passed | [4.1](refactor-2-step-4.1.md) |
| 4.2 | Session recovery | passed | [4.2](refactor-2-step-4.2.md) |
| 4.3 | Assurance and CLI cutover | passed | [4.3](refactor-2-step-4.3.md) |
| 5.1 | Non-root real Nextcloud | passed | [5.1](refactor-2-step-5.1.md) |
| 5.2 | Fault and resource evidence | passed | [5.2](refactor-2-step-5.2.md) |
| 5.3 | Deployment documentation and closeout | passed | [5.3](refactor-2-step-5.3.md) |

No successor is authorized automatically. Invoke exactly one ID after its
predecessor passes; resume an unfinished ID from its handoff.
