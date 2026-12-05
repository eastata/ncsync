# Refactoring 2 — Dedicated-volume and directory storage modes

**Archived:** This plan is a historical snapshot, not current execution guidance.
All steps passed; see [progress](refactor-progress.md) and the
[archive index](README.md).

Status: **steps 1.1 and 1.2 passed; requirements ratified and Linux primitives
evidenced.** Reviewed against the working tree on 2026-12-03. See
[progress](refactor-progress.md), the [1.1 handoff](refactor-2-step-1.1.md) and
[1.2 handoff](refactor-2-step-1.2.md) for gate results. Runtime implementation
has not started. This is a target design and execution plan, not a description of
implemented support.

## 1. Goal and scope

Support two explicit deployment contracts using the same synchronization engine:

1. **`dedicated`** — maximum available reliability with the independently
   verified filesystem-root mount, dedicated allocation and filesystem-wide
   cooperative writer exclusion used today.
2. **`directory`** — reduced storage assurance with an ordinary persistent,
   user-writable directory, including a Docker bind-mounted subdirectory or a
   directory below a mounted volume. The service has no device, host mount,
   filesystem allocation or privileged-runtime control. Other principals may
    read published content; only this service writes its allocated subtree.
    Production Docker directory deployment uses one container mounting that
    allocation, with no other writer; recreation reuses the persistent allocation.

Both modes retain one-way mirroring, verified downloads, private state/staging,
confined paths, journaled publication, owned deletion, bounded work, independent
audits and recovery. Directory mode weakens environmental assurances, not content
verification or error checking.

No production deployment exists. Configuration and persistent formats may break;
do not build old-to-new migration, configuration aliases, dual-format writers or
mode-conversion machinery for this milestone. Preserve existing developer data;
use fresh disposable enrollments for validation. An incompatible existing
enrollment must be rejected before rewriting it. Internal migration/rebuild
machinery that remains useful can stay; historical compatibility is not a gate.

### Interpretation of the requested deployment

- “No monopoly lock” means **no filesystem-wide lock or host-shared lock mount**
  in directory mode. Retain a private advisory lock on the allocated directory
  to catch accidental duplicate ncsync instances. This needs ordinary user file
  access, not root, and does not exclude unrelated filesystem users. Fully
  lock-free concurrent writers are outside the single-writer premise. If the
  user means no advisory locking at all, revise this contract before step 1.1;
  the current SQLite VFS must not simply be used without exclusion.
- The supplied root already exists and is persistent. It need not be a mount
  point, a filesystem root, or owned by the service UID if permissions grant
  access. Newly created private objects must be service-owned and private.
- Readers are supported; another process rewriting service files, replacing the
  root, changing ACLs or mounting below it violates the operational premise.
  Detect observable conflicts and preserve data; do not claim protection from a
  hostile host administrator or arbitrary concurrent writers.
- Runtime scope remains Linux/arm64, including Docker Desktop and Raspberry Pi
  OS. This is not a macOS-native runtime, arbitrary-filesystem, NFS/SMB, or FUSE
  support project. A local POSIX filesystem with the required semantics is the
  initial directory-mode support boundary.

## 2. Review findings and refactoring boundary

The review started with `requirements.md`, `architecture.md`, current source and
tests, then the archived refactor's overview, stage cards and handoffs. The
archive supplies the **process**: selected step per session, verified predecessor
contracts, local/cumulative gates and durable handoffs. Its old next-step IDs and
unfinished stage 6 do not authorize or define this refactoring.

### Requirements that must change

| Current requirement | Required resolution | Owner |
| --- | --- | --- |
| Operational integrity / DATA1: destination volume identity and no writes when an external disk is absent | Keep the strong dedicated contract. Define descriptor-bound directory identity and the missing-mount detection limit separately. | 1.1 |
| DATA2: exclusive destination lock, reject overlap | Dedicated retains filesystem-wide exclusion. Directory uses same-root cooperative exclusion; non-overlapping allocated trees and a single writer are deployment preconditions. Do not promise detection of every ancestor/descendant or hidden alias. | 1.1, 2.3–2.4 |
| DATA3–6 / DEL1–4 | Preserve verification, ordered durability, ownership and delayed deletion in both modes; DATA6 permits fail-closed operator intervention for unrecoverable state instead of automatic rebuild. | 3.1–3.3, 5.2–5.3 |
| RES1–2 / CAP3: filesystem capabilities and recovery reserve | State required semantics explicitly; shared free space and inodes are advisory observations, not an exclusive reservation or a quota guarantee. | 1.2, 3.2 |
| CFG1 / CFG3–5: volume configuration, identity changes, deployment | Introduce explicit storage mode and fresh enrollment; document ordinary non-root Docker deployment and mode-specific supervisor duties. | 2.1, 2.4, 5.3 |
| OBS1 and operational recovery requirements | Expose storage assurance separately from freshness/readiness; recover storage sessions safely instead of retrying permanently revoked handles. | 4.1–4.3 |
| Hardware/vocabulary/README references | Generalize “service volume” where it means the allocated tree; retain mount-specific language for dedicated mode only. | 1.1, 5.3 |

### Implementation evidence

| Inspected code/tests | Current coupling and consequence |
| --- | --- |
| `internal/config/generation.go`, `generation_test.go` | Schema v1 has mandatory `volume.{root,identity}`; JSON key tables and `NC_*` overrides also encode this assumption. A missing token cannot mean directory mode implicitly. |
| `internal/volume/volume_linux.go`: `openVerifiedRoot`, `expectedMount`, `Revalidate` | Requires an exact mount point with mount root `/`, supplied mountinfo token, `statx` mount identity and no nested mounts. Rejects normal subdirectory binds. |
| Same file: `beginMutation`, `File.withFile`, `Capacity` | A non-nil filesystem-wide lock and mount proof are prerequisites even for file reads and capacity snapshots. Deleting just the startup check cannot work. |
| Same file: enrollment/descriptor code | Source/account/root and filesystem fields are in a canonical private descriptor; `mirror/` and `control/` have ownership/mode checks. Enrollment retry and partial-enrollment behavior need explicit treatment. |
| `internal/volume/volume_linux_test.go` | Includes ordinary-directory rejection, alias lock serialization, confinement races and opt-in mount tests. Dedicated rejection expectations must remain mode-scoped. |
| `internal/state/repository.go`, `generation.go` | Repository identity requires mount fields. Public constructors take `*volume.Guard`; create/open/rebuild and maintenance identity comparisons must agree on the new binding. |
| `internal/state/sqlite_vfs.go` | Confines index and sidecars through guarded handles. Its `indexFile` supplies no cross-process lock implementation; the outer writer guard is essential. Do not assume SQLite alone excludes another service process. |
| `internal/staging/staging.go`, `internal/maintenance/reclaimer.go` | Small storage interfaces already exist, but exported constructors adapt the concrete guard. Staging uses aggregate reservations and `Capacity`; cleanup is ownership-scoped and bounded. |
| `internal/publisher/publisher.go` | One journaled publisher uses confined renames, retired objects, hashes and device/inode `ObjectID` evidence. Requires mirror/staging/retirement on one filesystem and stable replay evidence. |
| `internal/audit/audit.go` and adjacent files | Local audit uses the guard too; storage changes must not create an unguarded audit read path. |
| `cmd/ncsync/runtime.go` | Startup opens the guard before state, initializes/migrates state, then replays publication before work. `probe` currently probes DAV only; a revoked guard stays revoked and is not reopened by that probe. |
| Same file: status functions; `internal/volume/volume.go` | Live socket is rooted in `/run/lock/ncsync` and keyed by configured mount data. Stopped status calls `volume.Open` and the normal repository opener; it is not a proven mutation-free SQLite path despite the architecture's read-only wording. |
| `scripts/integration.sh`, `cmd/ncsync/stage*_integration_test.go` | Current runtime gates use full-root tmpfs mounts and a private lock mount, generally in toolchain containers. They do not demonstrate the requested non-root production-image directory deployment. |
| `Dockerfile`, `.env.example`, root README | Image already selects UID/GID 1000 and has no runtime shell. Documentation still requires dedicated mount/lock provisioning; the Dockerfile's multi-architecture build comment exceeds the documented arm64 delivery scope. |

### Intended architecture

Keep `internal/volume` as the storage boundary for this milestone; renaming every
consumer adds little value. Split the large Linux implementation by responsibility:
shared confined operations/file handles, dedicated mount proof, directory proof,
writer locking and enrollment. Use a small closed mode dispatch inside the guard,
not pluggable storage backends or a second sync engine. Existing package-local
test interfaces and concrete guard adapters can remain.

The runtime receives one validated **storage session** owning root handles,
writer exclusion, enrolled identity and assurance information. State, staging,
publisher, audit and maintenance all use that session. Shared operations enforce
confinement and session validity; mode-specific validation supplies the distinct
environmental proof. A missing dedicated proof must never select directory mode.

## 3. Target contracts

These decisions are the starting contract for 1.1. Step 1.2 validates the small
kernel/filesystem uncertainties before implementation. If an experiment disproves
a decision, update this section and the affected future cards before continuing.

### C1 — Explicit configuration

Use a new strict configuration schema with:

```json
{
  "schema_version": 2,
  "source": {
    "url": "https://cloud.example.test",
    "account": "mirror-user",
    "root": "Documents",
    "secret_file": "/etc/ncsync/app-password"
  },
  "storage": {
    "mode": "directory",
    "root": "/data/ncsync"
  }
}
```

- `storage.mode` is required: exactly `dedicated` or `directory`; no automatic
  downgrade, autodetection, or host-capability-dependent default.
- `storage.root` is an existing absolute directory other than `/`. The allocated
  layout remains `mirror/` and private `control/` beneath it. It may be a nested
  directory in a Docker mount. The service never creates missing outer roots.
- Dedicated additionally requires `storage.mount_identity`, using the current
  independently provisioned token. Directory rejects this field rather than
  implying it provides physical identity.
- Environment equivalents: `NC_STORAGE_MODE`, `NC_STORAGE_ROOT`,
  `NC_STORAGE_MOUNT_IDENTITY`. Keep defaults → strict JSON → explicit environment
  precedence. Old `volume` keys and `NC_VOLUME_*` variables are unsupported with
  field-oriented, secret-free errors. Environment-only use remains supported.
- Source, policy and resource settings retain their current meaning. No separate
  state/staging directory, relaxed-sync switch or arbitrary capability knobs.
- Until cutover in 4.3, reject public directory-mode mutations explicitly; config
  validation and tests may exercise the new type before the engine is ready.

### C2 — Identity and confinement

| Property | Dedicated | Directory |
| --- | --- | --- |
| Persistent binding | Random mirror ID + source identity + dedicated mount binding | Random mirror ID + source identity + recorded mode; descriptor establishes logical tree identity only |
| Root verification | Existing independent mount token, exact filesystem root and live mount checks | Open supplied existing directory without symlink traversal; pin root handle and live object identity, compare fresh root resolution against it during use |
| Cross-restart proof | Revalidate the configured dedicated mount and descriptor | Revalidate descriptor/source/mode; do not pin a container mount ID or device number as permanent physical identity |
| Confinement | Existing no-follow, beneath-root, no mount-crossing operations | Same relative-operation protections below the allocated root, without requiring it to be a mount point |
| External mount missing | Existing fail-closed mount proof | Missing root/descriptor or observed replacement blocks writes; an indistinguishable copied tree/descriptor or hidden host backing change cannot be proven wrong |
| Host responsibilities | Correct mount provisioning and shared lock directory | Persistent non-overlapping allocated tree; single writer; host handles storage/mount availability |

Do not fabricate mount fields for directory mode. Descriptor and repository
identity must be explicitly mode-tagged and match exactly. Credentials are not
identity. Config/source/mode changes never rebind existing ownership implicitly.
The descriptor is not a physical-device attestation or a defense against cloning.

Continue to reject symlinks and nested mount crossings inside service namespaces.
No `filepath.Join` plus unchecked host-path I/O, no follow-symlink fallback when
`openat2` is unavailable, and no `EXDEV` copy/unlink publication fallback.
`openat2` and required ordinary Linux semantics do not require super-user rights.
Directory mode must not depend on reading host device nodes, a supplied mount
table token, privileged mount operations or provisioning `/run/lock/ncsync`.

### C3 — Exclusion, enrollment and namespaces

- Dedicated retains the current filesystem-wide advisory lock and provisioning
  contract. It is cooperative, not an OS guarantee that no host program writes.
- Directory uses a permanent private regular `.ncsync.lock` in the supplied root,
  opened no-follow and locked with nonblocking advisory exclusion for enrollment,
  runtime and offline repository access. Check owner, link count and permissions;
  never unlink/replace the lock file on normal release or cleanup. Bind aliases
  of the same root must contend on the same inode, even across containers.
- Lock acquisition precedes descriptor/control creation during enrollment.
  Revalidate the root and lock path/handle relationship before granting writes.
  Unrelated roots on one filesystem must be able to run simultaneously.
  Only explicit enrollment may create the directory lock; runtime/offline status
  open the existing lock without `O_CREAT`. A missing enrollment/lock must not
  cause runtime artifacts to appear in an unexpected replacement directory.
- Reject overlaps visible from enrolled service namespaces where practical, but
  do not implement a host-global ancestor registry. Hidden/nested overlapping
  directory deployments remain unsupported operator configuration. Path strings
  alone do not establish non-overlap or serialize aliases.
- Enrollment is explicit. The supplied directory may contain unrelated siblings;
  inspect only reserved names, never adopt/delete/chmod siblings. Existing
  `mirror/` and `control/` must be absent or valid empty service namespaces for
  first enrollment. Matching completed enrollment is idempotent; foreign,
  incompatible, nonempty-unenrolled or contradictory reserved content blocks it.
- Specify safe interrupted enrollment: synced directory creation, canonical
  descriptor publication, retry of recognizable empty artifacts, preservation
  and blocked diagnosis for unexplained artifacts. No recursive cleanup.
- `control/` stays service-owned `0700`; ordinary private files are `0600`,
  regular, singly linked. Root access may be granted by the host without a
  service UID owning its ancestors; do not chown/chmod the supplied root/parents.
- Published directories/files retain the current `0755`/`0644` intent, with
  checked publication permissions and traversable host parents as provisioned
  by the operator. Readers need only `mirror/`, preferably a read-only bind.
  They must not gain access to secrets, state, partials or retired objects.

### C4 — Required filesystem semantics and capacity

Both modes require regular-file streaming/random I/O, same-filesystem atomic
rename, file/directory sync, usable object identities for journal replay,
ordinary private permissions and functional advisory exclusion. Continue checking
every correctness-relevant write/sync/close error. Reduced reliability does not
mean swallowing `fsync`, locking or rename failures. Unsupported semantics block
readiness; there is no “unsafe but healthy” fallback.

Step 1.2 determines a bounded enrollment-time capability probe in private scratch
space. It must test data/directory sync, same-filesystem rename, a nonblocking
lock conflict between service processes through aliases of the permanent root
lock, and private endpoint creation/permissions/cleanup on the selected backing.
Create the socket under umask `0077` and verify it is owner-only; do not depend on
socket chmod. `check` and `check --readiness` remain read-only and never create
probe artifacts or repair permissions. A successful probe establishes API
behavior, not that a host disk/cache honors flushes through power loss. The 1.2
Docker Desktop host-bind fixture serialized separate processes, but independent
lock opens from the same process were both granted; local Linux-backed volume
locks contended in both cases. The host share rejected socket `chmod(0600)`, yet
created an owner-only `0700` socket under umask `0077`. Keep this platform-specific
  behavior explicit; do not generalize from the one host share to all bind
  filesystems. Existing cross-process evidence suffices for this single-container
  milestone; duplicate production-container testing is not an additional gate.

Keep one-filesystem `mirror/`, staging, index and retirement layout. Capacity
comes from the opened root via `fstatfs`, not by inspecting the entire filesystem
or requiring exclusivity. Retain aggregate in-flight byte/inode accounting and
the recovery floor. On shared storage these are **service admission headroom**,
not reserved physical space: other users or quotas can exhaust it at any time.
Handle ENOSPC, EDQUOT, inode exhaustion, EROFS and I/O failure during any phase,
including index maintenance and deletion bookkeeping. Preserve the last complete
object; clean only proven owned disposable artifacts. No host repair/remount,
quota administration, global cleanup or preallocation of the whole filesystem.

Directory-mode replay must examine the current `ObjectID` assumptions. Reopening
the same tree in a recreated container must work; device/mount IDs may change
with the environment. Hashes can verify file bytes but cannot prove arbitrary
directory identity. Do not silently rewrite pending intent identities or use
names as proof. Establish the supported stable-identity boundary in 1.2 and
implement/test it in 3.3; ambiguous recovery preserves both copies and blocks.

### C5 — Status and recovery lifecycle

- Dedicated may keep its existing protected runtime socket location. Directory
  hosts its private endpoint in `control/`, with no additional host mount. Prefer
  a short Linux FD-anchored Unix socket address to avoid long-root path limits and
  path races. On Linux, bind/dial with `unix.Bind`/`unix.Connect` using
  `/proc/self/fd/<controlFD>/<basename>` (under the `sockaddr_un` limit); inspect
  stale names with `fstatat(..., AT_SYMLINK_NOFOLLOW)` and remove only a verified
  service-owned socket via `unlinkat(controlFD, basename)`. The control directory
  remains `0700`; create the socket under umask `0077` and verify it has no group or
  other permissions. The Linux-backed volume fixture passed bind/dial/cleanup and
  long-root checks. The tested Docker Desktop host share created mode `0700` under
  that umask although chmod-to-0600 returned `EINVAL`. Allow socket handling only
  through narrow endpoint operations, not by relaxing regular-file checks for all
  of `control/`. Runtime artifacts must not look like corrupt index generations.
- Live `status` queries the service without taking its writer lock or opening
  SQLite. Offline status must acquire directory exclusion before repository
  access; no concurrent second VFS instance if a live endpoint is unreachable.
  It must not enroll, initialize/rebuild an index, migrate or replay publisher
  intents. Be precise about any SQLite journal recovery that needs writes; an
  inspection requiring mutation should report unavailable rather than claim to
  be read-only. Do not broaden this into a new snapshot database subsystem.
- Expose `storage_mode` and a fixed bounded assurance value such as
  `dedicated_mount_verified` / `directory_identity_only`, separately from
  liveness, dependency readiness and reconciliation/audit coverage. Directory
  mode can be ready/current under its contract; lower assurance is not a perpetual
  error and must not trigger a restart loop.
- Lost/changed session identity revokes all mutation capability. Stop admission,
  cancel/join workers and release state and handles before reopening a fresh
  validated session and replaying. Never “unrevoke” old handles. When release
  cannot be established, report the failure and exit nonzero for a delayed
  supervised restart rather than reopening with uncertain ownership. Recoverable
  storage/permission/capacity outages use bounded probes with a maximum five-minute
  wait between completed attempts; unsafe mismatches remain blocked until the
  configured/enrolled tree is restored. No auto-enroll. Probe, open, SQLite
  recovery, replay, kernel I/O and supervised-restart time are not part of that
  wait bound.
- Check storage as well as DAV while waiting. Invalidate stale `ready` after a
  failed refresh; if a storage-hosted status endpoint is unreachable, report
  unavailable and use supervisor diagnostics rather than promise an independent
  endpoint. Shutdown releases endpoint/session resources in order.

## 4. Independent-session execution protocol

**Run exactly one explicitly selected execution ID per session, validate it,
write its handoff, and stop.** Stages are grouping labels, not session-sized
requests. If asked to execute a stage or the whole plan without an ID, request
the desired ID before implementing. Never auto-run a successor or delegate later
steps. No commit, push, release or real-host provisioning is implied.

Start a session with:

```text
Execute only refactoring-2 step 2.3 in docs/refactor.md.
Read section 4, the selected card, its named contracts, and the short progress
summary/predecessor handoff. Verify current source and git status. Implement and
validate only this ID, update its durable handoff/progress, then stop. If blocked
or context is tight, record the exact same-ID resume checkpoint and stop.
```

### Minimal context loading

1. Follow `AGENTS.md`: read `docs/README.md`, agent rules and coding standards;
   inspect `git status` and preserve unrelated changes.
2. Read this section, the selected card, and its named C-contracts only. Use
   heading search/line ranges; do not read this entire plan on every session.
3. Read `docs/refactor-progress.md`'s short summary and the predecessor handoff's
   **exported contracts, validation and remaining issues**. Step 1.1 creates the
   progress file; no predecessor exists for it. Do not load the historical
   archive, all evidence logs, all requirements or unrelated subsystems.
4. Read only the requirement sections and source/tests named on the card. Expand
   for a concrete dependency or failed check. Verify actual symbols because the
   file map below is the review-time map, not an immutable API.
5. State the chosen ID and deliverable before editing. If a predecessor contract
   is broken, record the precise prerequisite repair and stop; do not absorb
   another step. If the selected card is still too large, persist a same-ID
   checkpoint or split it into explicit sub-IDs before further implementation.

### Common local gate and handoff

Every card includes focused behavioral checks plus the required commands:

```sh
golangci-lint run ./...
go vet ./...
go test -race ./...
```

Use pinned Go/linter versions (`.go-version`, `go.mod`, `Makefile`); `make check`
provides the pinned linter invocation if a matching binary is unavailable. Run
Linux/container checks explicitly where named: macOS Go tests omit Linux-only
guard tests. A build is not a runtime test. Failed/unavailable required checks
leave the gate open with exact reasons; no silent waivers or disabled checks.
Review new abstractions/dependencies at each gate; reuse the current guard and
engine rather than duplicating them. Review root README/examples for impact on
every delivery; distinguish planned and implemented behavior in all current docs.

Step 1.1 creates a compact `docs/refactor-progress.md` listing IDs/status, active
ID, next eligible user-invoked ID and handoff links. Put each detailed record in
`docs/refactor-2-step-<ID>.md`; later sessions need only selected/predecessor
records. Keep raw evidence out of the plan and summaries. Each handoff contains:

```text
Refactoring: 2; selected ID: <ID>; status: pending | in progress | passed | blocked
Delivered: <behavior and changed files>
Exported contract: <exact types/functions/formats/invariants needed next>
Checks: <commands, results, versions/environment, opt-in checks actually run>
Evidence: <short paths/anchors, scoped as unit/Linux/Docker/real Nextcloud>
Remaining/blocker: <precise checkpoint, affected future ID if discovered>
Persistence/recovery: <format changes, restart ordering, data preservation>
Next invocation: <same ID to resume or next eligible ID; user must invoke it>
STOP: no other ID executed.
```

Execute in listed order, each after its predecessor passes. Stage-end cumulative
gates inspect preceding evidence and add only their named cross-boundary checks;
do not rerun every historical soak on every delivery. Cards initially start
**pending**; current status is recorded in [progress](refactor-progress.md).

### Execution map

Use these links to load a selected card directly. Each card lists its own context;
the overview/review above is not mandatory context for every implementation step.

| Stage | Independently invoked steps |
| --- | --- |
| 1. Contracts | [1.1 Requirements/progress](#11--ratify-mode-requirements-and-establish-progress); [1.2 Linux primitive experiments](#12--prove-directory-primitives-in-disposable-linux-fixtures) |
| 2. Guarded sessions | [2.1 Configuration](#21--introduce-explicit-storage-configuration); [2.2 Guard separation](#22--separate-confinement-from-dedicated-mount-policy); [2.3 Directory sessions/lock](#23--implement-directory-root-sessions-and-local-exclusion); [2.4 Enrollment](#24--implement-mode-bound-enrollment-and-capability-checks) |
| 3. Persistence | [3.1 Repository identity](#31--bind-repository-identity-to-either-validated-mode); [3.2 Staging/capacity/cleanup](#32--integrate-staging-capacity-and-owned-maintenance); [3.3 Publisher/replay/audit](#33--verify-publication-replay-and-local-audits-in-directory-mode) |
| 4. Runtime | [4.1 Status endpoint](#41--remove-directory-statuss-host-lock-directory-dependency); [4.2 Session recovery](#42--reopen-storage-sessions-safely-after-dependency-recovery); [4.3 Assurance/CLI cutover](#43--expose-assurance-and-enable-the-directory-cli-path) |
| 5. Acceptance | [5.1 Non-root real Nextcloud](#51--exercise-real-nextcloud-with-the-non-root-production-image); [5.2 Fault/resource evidence](#52--close-dual-mode-fault-and-bounded-resource-evidence); [5.3 Documentation/closeout](#53--publish-deployment-guidance-and-close-the-milestone) |

The first implementation invocation was **1.1**. The next eligible invocation is
**2.1**. To resume an unfinished step, invoke that same ID and its handoff
checkpoint, not its successor.

## 5. Execution cards

### Stage 1 — Requirements and uncertain contracts

#### 1.1 — Ratify mode requirements and establish progress

**Context:** sections 1–3; requirement sections DATA, RES1–2, CFG, OBS1 and
operational recovery; `docs/{hardware,vocabulary,architecture}.md`. Archive process
is already summarized in section 4; historical design documents are not inputs.

**Deliver:** update `requirements.md` with stable storage-mode requirement IDs
(e.g. STO1–STO6 for selection, identity, confinement/exclusion, reader/private
permissions, shared capacity and assurance/recovery). Qualify DATA1–2/CFG/RES
instead of leaving contradictory universal mount claims. Capture C1–C5 and the
single-writer/local advisory-lock interpretation explicitly. Update desired
hardware/vocabulary wording and link the plan from current architecture as a
future change, without claiming it is implemented. Create progress and a concise
new-requirement-to-step/evidence ownership table in the 1.1 handoff. Include
unchanged DATA3–6/DEL coverage owners; do not copy the old 64-case review wholesale.

**Gate:** requirements agree with both requested deployments, all new requirements
have an owning step/check, and current-versus-target wording is unambiguous.
Common local gate. **Stop; next 1.2.**

#### 1.2 — Prove directory primitives in disposable Linux fixtures

**Context:** C2–C5; `internal/volume/volume_linux.go`, Linux tests;
`internal/state/sqlite_vfs.go`; publisher object-identity helpers; current
integration runner mount/container setup. Do not read the reconciliation engine.

**Deliver:** small focused experiments/tests with bounded fixtures, not a second
storage implementation. Verify ordinary nested directories, bind-subdirectory
roots and recreated-container access using non-root UID/GID, default seccomp,
dropped capabilities and no global lock mount. Prove relative no-follow/no-XDEV
access, file/directory sync, atomic rename, advisory lock alias contention and
distinct-root independence. Measure which object IDs remain stable across
process/container recreation. Prove private FD-anchored socket bind/dial/stale
cleanup and long-root handling. Record how a separate read-only reader sees
publication. Determine a minimal private capability probe/cleanup protocol. The
probe must fail closed when cross-process alias locking or owner-only endpoint
permissions fail. Record process-associated lock behavior on host shares; the
later single-container scope revision removes duplicate-container testing in 5.1.

**Gate:** record commands and observed semantics separately for a Linux-backed
Docker volume subdirectory and a disposable host bind. Explicitly record
unsupported host-share semantics; do not generalize from tmpfs. The Docker Desktop
host bind observed here differs for same-process lock aliases and does not allow
socket chmod, but separate-process locking and owner-only socket creation under
umask passed. Record these semantics; existing cross-process evidence is reused.
Resolve object-ID and socket decisions in C4/C5 with exact APIs for successors. If
a necessary primitive fails, revise the design before passing; do not add unsafe
fallback.
Common local gate and **cumulative stage 1:** agreed requirements + evidenced
primitives, no runtime support claimed. **Stop; next 2.1.**

### Stage 2 — Storage configuration and guarded sessions

#### 2.1 — Introduce explicit storage configuration

**Context:** C1; `internal/config/generation{,_test}.go`, CLI loader tests;
new requirement map in 1.1. Read CLI dispatch only for necessary field call sites.

**Deliver:** strict schema 2 storage settings, mode type/accessor, environment
overrides and cross-field errors. Remove mandatory mount identity in directory
configuration only; dedicated stays mandatory. Adapt compilation call sites and
test config builders without enabling directory mutations yet. Update relevant
configuration docs/`.env.example` to identify implemented validation and pending
runtime support. Do not add legacy aliases or optional durability flags.

**Gate:** table-driven precedence, environment-only, missing/unknown mode,
directory+mount-identity conflict, dedicated-without-identity, old-schema/key/env
rejection, path validation and secret-free diagnostics. `check` remains read-only;
directory runtime/enrollment fail explicitly until cutover. Common local gate.
**Stop; next 2.2.**

#### 2.2 — Separate confinement from dedicated mount policy

**Context:** C2–C3; `internal/volume/volume{,_linux,_other}.go` and adjacent tests;
2.1 exported settings. Consumers need inspection only if signatures change.

**Deliver:** split the monolithic Linux guard into cohesive responsibility files;
retain the concrete `Guard`/`File` boundary. Replace “non-nil filesystem lock” as
the implicit definition of all session validity with explicit validated-session
and held-writer-exclusion invariants. Keep dedicated proof/lock behavior intact.
All confined operations, file handles and capacity snapshots share one validity
check boundary; introduce only the small internal mode-policy seam needed next.
Keep unsupported-platform stubs compiling. Do not implement directory enrollment.

**Gate:** dedicated ordinary-dir rejection, wrong/absent/restored/nested mounts,
bind aliases, symlink races, revoked-handle rejection and at-most-one writer.
Run Linux guard tests explicitly, including the opt-in mounted fixture. This is
a behavior-preserving dedicated gate, not only a rename/build check. Common local
gate. Export split-file map/invariants. **Stop; next 2.3.**

#### 2.3 — Implement directory root sessions and local exclusion

**Context:** C2–C3, agreed 1.2 APIs; split guard/root/lock files and tests from 2.2.
No repository, transfer or remote tests needed.

**Deliver:** non-root opening/revalidation of an existing root at any directory
depth, per-session root-object pinning, local `.ncsync.lock` acquisition and
ordinary-user capacity access. Preserve no-follow/no-crossing handles below the
root. Root absence/replacement revokes the session; missing outer roots are never
created. Dedicated and directory policies cannot silently select each other.
Distinguish enrollment-only lock creation from existing-only runtime access.
Use internal tests while public enrollment/runtime stay gated.

**Gate:** no device-node/host lock-dir requirement; group/ACL-granted root access;
same-root/bind-alias duplicate rejection across processes; distinct roots on one
filesystem coexist; lock not unlinked on close; lock symlink/hardlink/foreign
owner rejected; renamed/replaced root and symlink races preserve outside sentinels.
Test no writes into parent/sibling trees. Run non-root Linux tests + common gate.
Export exact lifecycle/lock ownership APIs. **Stop; next 2.4.**

#### 2.4 — Implement mode-bound enrollment and capability checks

**Context:** C2–C4; volume enrollment/descriptor helpers and tests; 1.2 probe
protocol; 2.3 lock/session handoff. No SQLite schema changes in this card.

**Deliver:** new canonical mode-tagged descriptor with shared source/mirror ID
and dedicated-only mount binding. Implement explicit directory enrollment under
the local lock, private probe and ordered durability, including interrupted
enrollment retries. Preserve unknown siblings; enforce reserved namespaces and
reader/private permissions. `Check` verifies enrollment without mutation.
Keep user-facing directory runtime cutover gated until 4.3; internal entry points
must be testable. Reject old/foreign descriptors without rewriting them.

**Gate:** fresh/idempotent/interrupted enrollment, mode/source mismatch, missing or
corrupt descriptor, unknown/nonempty reserved objects, parent access without
ownership, zero-byte/empty mirror, existing siblings unchanged, no recursive
permission repair, read-only readiness creates nothing, probe failures preserve
evidence and stop. Dedicated descriptor checks remain strong. Linux + common gate.
**Cumulative stage 2:** guard-before-control/state ordering, both session policies,
no dedicated downgrade and no host provisioning in directory fixtures.
**Stop; next 3.1.**

### Stage 3 — State and mutation integration

#### 3.1 — Bind repository identity to either validated mode

**Context:** C2–C4; `internal/state/{repository,generation,sqlite_vfs}.go` and
identity/generation tests; 2.4 descriptor handoff. Avoid unrelated SQL work queues.

**Deliver:** mode-tagged repository identity matching the descriptor; no dummy
mount source/filesystem for directory mode. Update create/open/maintenance/rebuild
identity validation and index schema/version as necessary. Preserve guard-confined
SQLite/sidecars and outer lock ownership. First-index creation accepts valid
enrollment runtime/lock/probe artifacts but refuses existing corrupt/partial state.
Reject incompatible old identity/schema without destructive initialization; no
historical-format migration is required. Keep bounded generation maintenance.

**Gate:** both mode identities round-trip, changed source/mode/descriptor/index
binding blocks access, runtime artifacts do not trigger accidental reinitialization,
partial/corrupt/missing active generations remain preserved, sidecars confined,
close/sync failures propagate. Exercise create/reopen and rebuild in a non-root
directory Linux fixture, not just the host-path test fake. Common local gate.
**Stop; next 3.2.**

#### 3.2 — Integrate staging, capacity and owned maintenance

**Context:** C3–C4; `internal/staging/staging{,_test}.go`,
`internal/maintenance/reclaimer{,_test}.go`, state maintenance capacity helpers;
3.1 session/repository handoff. Resource admission internals only as needed.

**Deliver:** use the mode-neutral session for staging/reservations and cleanup.
Retain aggregate reservation accounting, byte/inode recovery floor, bounded
checkpoints/cursors and unknown-artifact preservation. Classify shared-capacity,
quota and permission failures for safe retry without implying physical reservation.
Ensure cleanup never considers the root lock, descriptor, status socket or
unrelated siblings disposable. Do not introduce full-filesystem scans or quotas.

**Gate:** another filesystem user consumes space between admission and write;
ENOSPC/EDQUOT/inode exhaustion during staging/checkpoint/index/maintenance;
read-only and restored access; aggregate workers respect headroom; active and
unknown artifacts survive; bounded owned cleanup recovers and unrelated sibling
bytes/modes remain unchanged. Combine deterministic faults with actual non-root
directory fixture operations. Common local gate. **Stop; next 3.3.**

#### 3.3 — Verify publication, replay and local audits in directory mode

**Context:** C2–C4 and 1.2 object-ID decision;
`internal/publisher/publisher.go`, `publisher_test.go`,
`replay_linux_integration_test.go`; guarded local-file adapter under
`internal/audit/`; 3.1–3.2 exported contracts. Do not redesign transfer/reconciliation.

**Deliver:** adapt only proven dedicated-only assumptions in publisher/replay and
audit access. Preserve old/new evidence checks, ownership, prepared directories,
retirement, data/directory barriers and replay-before-write. Apply the agreed
object-ID scope across process/container recreation; never replace proof with
an unverified path. Keep reader permissions and no cross-filesystem copy fallback.

**Gate:** restart at journal preparation, retirement, publish rename, parent sync
and repository-completion boundaries for files, empty directories, type changes
and owned deletion. Last complete data retained; ambiguous objects/unknown children
block rather than delete. Recreated-container replay on supported persistent
storage succeeds; changed/unstable identity fails safely. Read-only reader sees
complete bytes and cannot open control artifacts; local audit still detects and
queues repair. Run Linux fixture + common gate.
**Cumulative stage 3:** both modes traverse state→stage→publish→reopen/replay→audit
and bounded cleanup without an unguarded path or weakened durability check.
**Stop; next 4.1.**

### Stage 4 — Commands, lifecycle and truthful assurance

#### 4.1 — Remove directory status's host lock-directory dependency

**Context:** C5 and 1.2 socket result; `internal/volume/volume.go`, narrow endpoint
helpers; status functions/tests in `cmd/ncsync/runtime.go`, `runtime_test.go`.
Repository open/VFS flags only for offline inspection behavior.

**Deliver:** mode-aware private endpoint addressing and lifecycle. Directory
endpoint is FD-anchored in control as agreed, including long roots, permissions,
stale socket ownership and close-before-handle-release ordering. Live status never
opens state or takes the writer lock. Offline status takes exclusion and uses an
existing-only, inspection-safe repository path; report unavailable if recovery
would require prohibited mutation. Do not relax all private-file type checks.

**Gate:** non-root live/stopped status, second process during active service,
unreachable live socket with held writer lock, stale/foreign/non-socket endpoint,
long root, root replacement, missing/corrupt state, no enrollment/index creation
or publisher replay, no migration/permission repair from status, no leaked source
or credentials. Dedicated status remains functional. Linux + common gate.
**Stop; next 4.2.**

#### 4.2 — Reopen storage sessions safely after dependency recovery

**Context:** C5; `cmd/ncsync/{runtime,loop,audit_gate}.go` and lifecycle tests;
`internal/controller/` error/retry boundaries; 3.3 and 4.1 lifecycle handoffs.

**Deliver:** separate storage-session ownership from the continuous supervisor's
retry/status lifetime only as needed. Storage failure cancels and joins
reconciliation/audit/maintenance, closes repository/session in order, then uses
bounded storage probes to open a fresh validated session, replay and resume.
Classify the actual revoked-root SQLite close failure: distinguish recorded I/O
errors from proven resource release, without suppressing correctness errors. If
release is uncertain, exit nonzero for delayed supervised restart; never reopen
while old ownership may remain.
Integrate storage probes with existing DAV/dependency retry authority. Preserve
checkpoint and durable queued work; never reopen while old workers/VFS remain.
Unsafe descriptor/source/mode mismatch is blocked without automatic enrollment.
Apply the same bounded waiting policy when `serve` starts during a recoverable
storage outage; initialization must not bypass the supervisor lifecycle.

**Gate:** deterministic lifecycle tests cover error classes, bounded waits,
reopen failure, shutdown while waiting/replaying and uncertain close blocking
in-process replacement. Linux fixtures cover directory root replacement/wrong-tree
rejection and restoration, actual permission loss with pending-intent replay, and
one actual read-only or capacity failure; reuse existing evidence in both modes.
For revoked-root close, prove either safe same-process release and restoration, or
nonzero exit followed by fresh-process recovery after the original tree returns;
test the selected path and preserve close errors and durable work. Verify no stale
mutation, unsafe enrollment or simultaneous writer, and no busy retry loop. Probe
wait is at most five minutes plus scheduling delay; actual probe/open/replay and
supervised-restart time are excluded. No fault × mode × replay-phase Cartesian
matrix is required; record untested combinations. Common local gate.
**Stop; next 4.3.**

#### 4.3 — Expose assurance and enable the directory CLI path

**Context:** C1/C5; `cmd/ncsync/{cli,runtime}.go`, status/error-classification tests;
diagnostics snapshot boundaries; predecessor command/session contracts.

**Deliver:** wire `enroll`, `check --readiness`, `sync-once`, `serve`, and `status`
to the completed mode contracts and remove the temporary directory-runtime gate.
Expose finite-cardinality mode/assurance and actionable storage blocked reasons;
separate supported lower assurance from unavailable storage. Failed disk refresh
must not leave a stale ready snapshot. Readiness remains explicitly scoped and
read-only; document its existing partial-readiness exit behavior accurately.
Update user-facing command/config sections for implemented support.

**Gate:** CLI matrix for both modes, invalid combinations and exit codes;
directory with no mount token/global lock mount; no implicit enrollment/downgrade;
live/offline assurance consistent; current directory mirror can be ready while
retaining reduced assurance; outages report unavailable/stale coverage honestly.
Common gate + **cumulative stage 4:** reuse 4.1/4.2 evidence and exercise the
newly wired commands together in a non-root Linux fixture; do not duplicate the
prior fault matrix. **Stop; next 5.1.**

### Stage 5 — Deployment evidence and closeout

#### 5.1 — Exercise real Nextcloud with the non-root production image

**Context:** C1–C5; `Dockerfile`, `scripts/integration.sh`, `docker-compose.yml`,
`docs/integration.md`, existing stage-4.6 integration test pattern; current CLI.
Reuse fixtures/server tooling; do not load archived stage plans.

**Deliver:** new isolated `./scripts/integration.sh storage-modes` gate. Run the
actual built Linux/arm64 service image as a nonzero UID/GID, read-only rootfs,
`--cap-drop=ALL`, no-new-privileges and default seccomp. Directory setup has only
its writable persistent allocation plus read-only config/secret/test CA; no
mount-identity env, privileged client helper or `/run/lock/ncsync` mount. Test one
supported persistent directory allocation; additional backing types remain
conditional on their capability probe and are not a second end-to-end gate. Arrange
fixture ownership externally once; runtime cannot depend on root/chown.

Verify initial sync, update, partial download/resume, container removal/recreation
on the same storage, status and recovery of durable work. Use one service
container at a time with no other writer. Reuse earlier focused evidence for
empty entries, type changes, deletion holds, local repair, reader permissions,
cleanup and duplicate-writer exclusion instead of duplicating all of it against
Nextcloud. Include a dedicated-mode smoke using the existing correctly provisioned
fixture. A bind subdirectory is supported only when its backing passes the
capability probe; record tested backing and limits.

**Gate:** the new command plus common local gate; record image digest/build,
UID/capability/mount settings and filesystem backing, not only toolchain-container
unit-test output. Use generated test credentials and disposable project-owned
resources only; preserve existing integration isolation/refusal/cleanup rules.
**Stop; next 5.2.**

#### 5.2 — Close dual-mode fault and bounded-resource evidence

**Context:** requirement/evidence map from 1.1 and outstanding handoff gaps;
focused fault fixtures from 2.3–4.3, stage-5.3 resource sampling pattern. Read only
the owning code of a discovered failure, not every engine package in advance.

**Deliver:** consolidate a compact requirement-to-evidence map using existing
deterministic and Linux cases. Fill genuinely missing production-critical boundaries:
process interruption/replay, failed close or sync, capacity/read-only recovery,
wrong-tree rejection, and unavailable rather than stale status. Reuse prior
permission, quota/inode, identity, confinement and reader evidence; do not
require every failure at every phase in both modes or another copy of a covered
fixture. Distinguish expected directory
limits (cloned descriptor/backing-device uncertainty, nonexclusive free space,
undetectable hidden overlap) from regressions; no false dedicated-level claims.

Measure a bounded representative mixed workload at 256 MiB/one CPU without swap,
including audit and maintenance after restart, in the production directory mode.
Reuse dedicated-mode resource evidence where applicable rather than duplicating
the workload solely for comparison. Record RSS/container memory, queue/goroutine/FD growth, bytes/inodes and
recovery duration. Keep the 4-TiB/200k-file/4-GiB envelope as a design target, not
an inferred pass. Reuse existing large-file verification evidence where unchanged.

**Gate:** focused deterministic/Linux checks + `storage-modes` fault/resource
coverage + common gate. No unrelated performance overhaul. Record all untested
host-share, physical power-loss, Pi/systemd/boot and long-run behavior explicitly.
New prerequisite defects keep this ID blocked until their named repair is passed.
**Stop; next 5.3.**

#### 5.3 — Publish deployment guidance and close the milestone

**Context:** final 1.1 requirement map and summaries for 5.1–5.2; current
`README.md`, `.env.example`, `docs/{README,requirements,architecture,hardware,vocabulary,integration}.md`,
Dockerfile and relevant deployment examples.

**Deliver:** short separate dedicated and directory setup examples with actual
supported configuration, explicit enrollment, UID/GID/reader provisioning,
persistent layout, identity assumptions, failure behavior and assurance output.
Document that detected unrecoverable state requires operator intervention and
there is no supported automatic rebuild/repair command; do not advise discarding
state or claim completely lost artifacts can always be distinguished from first use.
Directory recipe needs no host lock mount/device control/root runtime. Dedicated
recipe retains independent mount verification and lock sharing. Document supervisor
restart/stop/log bounds and a statically reviewed systemd recipe where relevant;
do not claim actual boot testing. Keep development Compose distinct from runtime
deployment examples. Remove obsolete universal dedicated-only setup language and
Dockerfile target-architecture comment drift. Do not carry PoC compatibility
instructions forward as a new migration obligation.

Replace architecture target descriptions with verified as-is behavior and known
limits. Link a concise evidence table by requirement/mode/environment, update
progress, and retain this plan as the execution record until explicitly archived.

**Gate:** docs/examples match commands actually exercised; all STO and affected
DATA/DEL/RES/CFG/OBS owners have passed evidence or explicitly open limitations
that do not contradict the supported contract. Common local gate and cumulative
closeout review of 5.1–5.2 evidence. If a required capability is unverified, leave
milestone acceptance pending instead of treating documentation as proof.
**Stop; no automatic release or subsequent milestone.**

## 6. Completion criteria

The milestone is complete only when all selected-step gates pass and:

- Dedicated mode still enforces independent mount identity, no underlying-path
  fallback writes, confinement, filesystem-wide writer exclusion and ordered
  publication/recovery.
- Directory mode completes the documented real-Nextcloud lifecycle using the
  production image with ordinary directory access, no supplied mount identity,
  no host-global lock mount and no super-user runtime privileges.
- Both modes preserve complete bytes, ownership and unknown data across the
  tested interruption/pressure/recovery cases. A read-only content consumer can
  use the mirror without access to private artifacts.
- Mode selection, persistent identity, lower-assurance limits and shared-capacity
  behavior are explicit in requirements, status and deployment guidance.
- A new session can resume any unfinished ID from its bounded handoff without
  loading prior chat, the archived refactor or the whole codebase.

This plan does not establish physical-device reliability, dishonest-filesystem
durability, arbitrary network filesystem semantics, actual systemd boot behavior,
full-envelope scale or long-run acceptance. Report those as unverified until
separately exercised; neither mode's name is evidence of those guarantees.
