# Refactoring 2 — Step 1.1 handoff

Refactoring: **2**; selected ID: **1.1**; status: **passed** (2026-12-03).

## Delivered

- `docs/requirements.md`: stable STO1–STO6 requirements capturing C1–C5; qualified
  operational integrity, CAP3, REC2, DATA1–2, RES1–2, CFG1/3–5 and OBS1. DATA3–6
  and DEL1–4 retain their existing guarantees in both modes.
- `docs/hardware.md`, `docs/vocabulary.md`: allocated-tree terminology, explicit
  dedicated/directory deployment duties, ordinary non-root access, reader/private
  separation and advisory shared capacity.
- `docs/architecture.md`: linked future design, retained dedicated-only as-is
  contract, corrected offline-status mutation-free implication, and recorded
  current DAV-only probing/revoked-session/stale-status limitations.
- `docs/README.md`, `docs/refactor.md`, `docs/refactor-progress.md`: current links,
  execution status and compact independently resumable progress.
- Reviewed root `README.md` and `.env.example`: their existing `volume` schema,
  mount/lock provisioning and environment names describe current implementation.
  No examples were changed to advertise future runtime support. Configuration
  documentation updates belong to 2.1; runtime/deployment guidance to 4.3/5.3.

## Exported contracts

The normative requirement IDs are
[STO1–STO6](../../requirements.md#sto--explicit-storage-modes-and-assurance).
The plan's [C1–C5](refactor.md#3-target-contracts) remain their detailed target
design. This step introduces no Go types, functions or persistent formats.

- Schema 2 is explicitly mode-selected; no fallback or legacy aliases. Dedicated
  requires mount identity; directory rejects it. Public directory mutations stay
  gated until 4.3, including enrollment.
- Dedicated retains exact filesystem-root mount proof and filesystem-wide
  cooperative exclusion. Directory is an existing allocated tree with logical
  enrolled identity, pinned live root identity and private same-root exclusion;
  it cannot attest to copied descriptors or hidden host backing changes.
- “No monopoly lock” excludes directory filesystem-wide/host-shared locks, not
  the permanent private `.ncsync.lock`. Only enrollment may create it; runtime/
  offline access use existing-only exclusion. The SQLite VFS still needs an outer
  writer guard. Single writer/non-overlap are explicit deployment preconditions;
  hidden ancestor/descendant overlaps are not promised detectable.
- Preserve siblings, reserved foreign content and existing developer data. No
  old-to-new migration, rebinding or mode-conversion obligation. Incompatible
  enrollments must be rejected before rewriting; validation uses fresh fixtures.
- Ordinary non-root access and read-only content consumers are supported target
  contracts; private objects remain service-owned and protected. Shared free
  bytes/inodes are admission observations, not a physical reservation/quota.
- Verification, checked durability, owned deletion, independent audits and bounded
  recovery apply equally in both modes. Ambiguous replay preserves copies/blocks.
- Mode/assurance is separate from readiness, freshness and source checksum
  assurance. Offline status must be inspection-safe; recovery replaces revoked
  sessions only after workers/state/handles close, with storage and DAV probes
  no more than five minutes apart and truthful storage-independent diagnostics.

### Requirement → step / evidence ownership

These are future validation obligations, **not passed implementation evidence**.
Every row receives consolidated mode/environment evidence in 5.2 and closeout
review in 5.3. All implementation cards also require the common local gate.

| Requirement / contract | Owning steps | Required focused evidence |
| --- | --- | --- |
| STO1, CFG1; C1 | 2.1, 4.3 | Strict schema/precedence/env-only matrix, secret-free old-key/env rejection, mode/identity conflicts, read-only check and pre-cutover mutation gating; final both-mode CLI matrix. |
| STO2, DATA1, CFG3–4; C2–C3 | 1.2, 2.3–2.4, 3.1, 4.2 | Root/alias/container identity observations; missing/replaced roots; fresh/idempotent/interrupted enrollment; descriptor/source/mode/index mismatch rejection without rewriting; restoration and no auto-enroll. |
| STO3, DATA2; C2–C3 | 1.2, 2.2–2.4, 3.1, 5.1 | Dedicated mounted-fixture regression; non-root same-root/bind-alias lock contention and distinct-root independence; no-follow/no-XDEV races; permanent lock ownership/link checks; confined VFS with held exclusion. |
| STO4; C3 | 2.3–2.4, 3.3, 5.1 | Group/ACL-granted root access without root/parent ownership or chmod; sibling sentinels preserved; checked published modes; read-only consumer sees complete content but no private artifacts. |
| STO5, RES1; C4 | 1.2, 2.4, 3.3 | Linux-backed volume-subdirectory and disposable host-bind API experiments; bounded private probe/cleanup, read-only readiness; usable object-ID boundary and recreated-container replay; unsupported semantics fail closed. |
| STO5, RES2, CAP3; C4 | 3.2, 5.2 | Shared-space competition and ENOSPC/EDQUOT/inode/EROFS/I/O faults through staging, index and deletion bookkeeping; aggregate headroom, retained complete/unknown objects, bounded owned cleanup. |
| STO6, OBS1; C5 | 1.2, 4.1, 4.3 | FD-anchored socket bind/dial/stale cleanup and long roots; live status without lock/SQLite; offline exclusion and no prohibited mutation; finite mode/assurance independent of readiness/coverage and failed-refresh invalidation. |
| STO6, REC1–3, operational recovery; C5 | 4.2–4.3, 5.2 | Cancel/join/close-before-reopen lifecycle under storage faults at startup/runtime, restored original tree, one writer/session, replay-before-resume, bounded storage/DAV probes and truthful diagnostics/shutdown. |
| DATA3 (unchanged); C4 | 3.1–3.3, 5.2 | Checked write/sync/close and journal crash boundaries, files/directories/type changes/deletion, last complete bytes retained and replay ambiguity blocked in both modes. |
| DATA4 (unchanged) | 3.2–3.3, 5.1–5.2 | Retained transfer verification and source/version/checkpoint binding; real Nextcloud partial/resume, update and zero-byte files after restart; reuse unchanged large-file boundary evidence where applicable. |
| DATA5 (unchanged) | 3.3, 5.1–5.2 | Guarded local digest scrub detects drift/queues repair; independent remote byte-audit/coverage remains intact; bounded audit after restart in both modes. |
| DATA6 (unchanged) | 3.1, 3.3, 4.1–4.2, 5.2 | Mode-bound create/reopen/rebuild and preserved corrupt/partial generations; no unproven ownership; ambiguous replay blocks; status does not rebuild/migrate/replay. Automatic runtime rebuild remains a requirement, not an as-is claim. |
| DEL1–4 (unchanged) | 3.3, 5.1–5.2 | Retained complete-listing/ownership checks, delayed/bulk absence confirmation, exclusion/deletion-policy and type-change rules, unknown-descendant preservation; no historical-backup claim. |
| CFG5, hardware/vocabulary; C1–C5 | 5.1, 5.3 | Production arm64 image, nonzero UID/GID, read-only rootfs, dropped caps/default seccomp/no-new-privileges; directory volume/bind with no global lock/token plus dedicated smoke; exercised recipes and statically reviewed systemd duties. |

## Checks and evidence

- Source inspection (not runtime acceptance):
  `internal/config/generation.go` still selects schema 1 and `volume`/`NC_VOLUME_*`;
  `internal/volume/volume_linux.go` requires mount-root proof and lock, including
  capacity/mutation access; `internal/volume/volume.go` has mount-only descriptor
  fields and `/run/lock/ncsync` status addressing.
- `cmd/ncsync/runtime.go`: `probe` checks DAV only;
  `updateRuntimeStatus` retains its old snapshot on refresh error;
  `readRuntimeStatus` takes `volume.Open` and `state.OpenRepository`, not a proven
  mutation-free inspection path. Future owning steps are listed above.
- Environment: macOS (`darwin/arm64`); `go version` reports **go1.27.4**;
  `golangci-lint version` reports **2.15.0**, built with **go1.27.4**, matching
  `.go-version`, `go.mod` and `Makefile` pins.
- `golangci-lint run ./...`: passed, **0 issues**.
- `go vet ./...`: passed, exit 0.
- `go test -race ./...`: passed (package results cached). macOS omits Linux-only
  guard tests; `internal/volume` reported no test files on this platform.
- `git diff --check`: passed.
- Documentation/contract gate: passed by review against C1–C5 and the selected
  card. Both deployment contracts are explicit; dedicated mount guarantees and
  directory detection/overlap/capacity limits agree across requirements,
  hardware and vocabulary. All STO requirements and affected DATA/RES/CFG/OBS/
  recovery contracts have implementation/check owners above; unchanged DATA3–6/
  DEL1–4 remain required. Current architecture and user examples do not claim
  schema 2 or directory support is implemented.
- No Linux/Docker/real-Nextcloud runtime evidence is claimed by this
  documentation-only card; primitive experiments belong to 1.2.

## Remaining / checkpoint

No blocker remains for 1.1. The requirements, ownership map, common local gate and
documentation/contract review are complete. No implementation successor ran.

Step 1.2 must settle the bounded capability probe/cleanup protocol, supported
object-ID lifetime across container recreation, and exact FD-anchored endpoint
APIs before successor implementation. These are explicit experiment obligations,
not waived requirements or evidence of runtime support.

## Persistence / recovery

Documentation only: no configuration parser, descriptor/index format, runtime or
developer data changed. Existing uncommitted documentation/archive work was
inspected and preserved. The removed historical progress path is intentionally
reused for this new refactoring-2 record; the archived refactoring-1 record remains
the historical source.

## Next invocation

Next eligible ID is **1.2**, which the user must explicitly invoke:

```text
Execute only refactoring-2 step 1.2 in docs/refactor.md.
```

**STOP: no other ID executed.**
