# Refactoring 2 — Step 2.3 handoff

Refactoring: **2**; selected ID: **2.3**; status: **passed** (2026-12-03).

## Delivered

- Resumed the partial internal directory-session implementation in
  `internal/volume/volume_linux_directory.go`. Fixed `openDirectoryLock` to pass
  `openat2` mode bits only when `O_CREAT` is set. Existing-only opens were
  previously rejected by Linux with `EINVAL`; after the fix, runtime opens can
  validate an existing lock without creating it.
- Added `internal/volume/volume_linux_directory_test.go` coverage for
  enrollment-only lock creation, existing-only opens, capacity access as an
  ordinary user, permanent lock metadata/persistence, cross-process locking
  through a bind alias, independent-root coexistence, symlink/hardlink/foreign
  owner/permissions rejection, missing-root and root/lock replacement
  revocation, and preservation of outside, parent and sibling sentinels.
- Public directory enrollment/runtime remain gated. No persistence format or
  caller-facing API changed.
- Reviewed the root README; it accurately says directory runtime remains gated.
  No `examples/` directory exists, and no user-facing documentation change was
  needed.

## Exported contracts / boundaries

- No new public directory operation is enabled. The session constructors
  `openDirectorySessionForEnrollment` and `openDirectorySessionExisting` remain
  package-internal; only enrollment may create `.ncsync.lock`.
- A session pins the configured root object and lock object; revalidation checks
  fresh root resolution and the permanent lock path/held-handle relationship.
  Close releases the lock but does not unlink it.
- The predecessor 2.2 concrete `Guard`/`File` API, dedicated mount policy,
  `sessionValidated` / `writerExclusionHeld` invariants and
  `validateSessionLocked` boundary remain intact.
- Directory operations remain no-follow and no-XDEV below the root. Missing or
  replaced roots and replaced/unsafe lock entries revoke or reject the session.
  No repository identity, descriptor format or runtime cutover was included.

## Checks and evidence

Local environment: macOS `darwin/arm64`, Go **1.27.4**,
golangci-lint **2.15.0**.

| Check | Result |
| --- | --- |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. |
| `GOOS=linux GOARCH=arm64 go test -exec=/usr/bin/true ./internal/volume` | Passed as cross-compilation only, not runtime evidence. |
| `git diff --check` | Passed. |

Linux runtime environment: Docker Desktop client/server **27.5.1**;
LinuxKit **6.12.5**, `linux/arm64`; Go **1.27.4** container. The focused
directory-session tests passed as UID:GID `10000:10000` with all capabilities
dropped and `no-new-privileges`. The disposable root was root-owned, group
10000, mode `0770`; a second mount exposed the same root as a bind alias, and a
foreign-owner lock fixture was separate. The complete Linux volume package
passed with:

```sh
go test -count=1 -v ./internal/volume
```

The focused run used `-run '^TestDirectorySession'` and passed the same
non-root session, alias, exclusion and group-access checks. A separate
root-only run of
`go test -count=1 -v -run '^TestDirectorySessionRejectsForeignLockOwner$' ./internal/volume`
passed the 0600 foreign-owner metadata rejection case. The package-wide Linux
run skipped `TestStep12DirectoryPrimitives` (its separate opt-in 1.2 fixture)
and `TestMountedVolumeEnrollmentIntegration` (the dedicated-mount integration
fixture); neither is a 2.3 directory-session gate.

An initial Linux run exposed the existing-only `openat2` mode bug described
above. After fixing it, the focused and complete Linux volume-package runs
passed. The initial package run also exposed an unrelated test assumption that
`/srv/ncsync` exists; the passing full-package rerun provided that path only in
an ephemeral container tmpfs. All named volume fixtures were disposable and
removed. No device, power-loss or production-filesystem evidence is claimed.

## Persistence / recovery

No repository or persistent descriptor format changed. Docker named-volume and
temporary-root fixtures were isolated; the session tests did not touch
developer or deployment data. Directory enrollment/runtime remain gated.

## Remaining / next invocation

No same-ID checkpoint remains. Step **2.3 passed**; the next eligible ID is
**2.4**, which must be explicitly invoked by the user. No successor was run.

Orchestration round: **2**

Round progress: Fixed existing-only lock opening and added focused session,
lock, capacity and replacement tests. Passed the non-root Linux volume package
and bind-alias exclusion checks, the foreign-owner lock check, Linux/arm64
cross-compilation, local lint/vet/race gates and diff check.

Next round: **none** — the selected step passed and no same-ID action remains.

### Orchestration history

- Round 1: prior orchestration was interrupted/cancelled without a report.
  Recovery documented partial source state and unknown checks; checkpoint:
  focused 2.3 session/lock tests and required gates; outcome **in progress, not
  passed**.
- Round 2: fixed existing-only lock open flags, added focused Linux session and
  lock lifecycle tests, and passed non-root Linux plus common gates; checkpoint
  none; outcome **passed**.

**STOP: no other ID executed.**
