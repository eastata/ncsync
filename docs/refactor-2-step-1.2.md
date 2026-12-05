# Refactoring 2 — Step 1.2 handoff

Refactoring: **2**; selected ID: **1.2**; status: **passed** (2026-12-03).

## Delivered

- `internal/volume/directory_primitives_linux_test.go`: opt-in Linux fixture
  exercises relative path resolution, sync/rename, locks, object IDs and
  FD-anchored sockets without changing runtime behavior.
- `scripts/step12-primitives.sh`: creates and removes isolated Docker volumes and
  a temporary host-bind tree; runs the fixture as UID/GID 10000 with all
  capabilities dropped, `no-new-privileges`, default seccomp and no global lock
  mount. A separate UID/GID 10001 read-only container checks reader access.
- `docs/refactor.md`, `docs/requirements.md`: updated C4/C5 and acceptance guidance
  with observed host-share semantics and the validated APIs. No product support is
  implemented or claimed.

## Exported contracts

- Relative namespace operations work with Linux `openat2` and
  `RESOLVE_BENEATH | RESOLVE_NO_SYMLINKS | RESOLVE_NO_XDEV`; no path fallback is
  needed. Symlink traversal and a mounted child crossing are rejected. File random
  I/O, file `fsync`, same-filesystem `renameat2(RENAME_NOREPLACE)`, directory
  `fsync`, and owned scratch cleanup passed on both tested backings.
- Keep `.ncsync.lock` permanent in the allocated root. Nonblocking `flock` on an
  alias is blocked by a separate process on both tested backings; distinct roots
  on the same filesystem can hold locks concurrently. Docker Desktop host-share
  `flock` appears process-associated: independently opened aliases in one process
  both acquired it, while the child process was blocked. Use one process-level
  service lock and validate duplicate containers/aliases in 5.1.
- For directory status, use `unix.Bind`/`unix.Connect` with
  `/proc/self/fd/<controlFD>/<basename>`; the tested `sockaddr_un` paths were 26–27
  bytes despite a 198-byte long-root path. Inspect stale entries with
  `fstatat(..., AT_SYMLINK_NOFOLLOW)`, verify socket type/owner/link count, and
  remove only that entry with `unlinkat(controlFD, basename)`. Create under umask
  `0077` and verify owner-only permissions. Docker Desktop host-bind
  `chmod(0600)` returned `EINVAL`, but bind created mode `0700` under that umask;
  do not require socket chmod.
- `volume.ObjectID`'s current Linux API is `fstat` device + inode. Both values
  matched across separate container create/reopen phases for the tested
  Linux-backed volume and Docker Desktop host bind. This is evidence for these
  fixtures, not physical-root identity or a promise for arbitrary filesystems.
  Replay must preserve and block on identity mismatch rather than substitute a
  pathname or silently rewrite intent evidence.
- Minimal future enrollment probe: after locking the existing/permanently created
  root lock and establishing private `control/` (0700), use a unique private
  scratch directory (0700) and regular file (0600). Verify random-offset
  write/readback; check file sync and close; sync the directory after creation,
  after `renameat2(RENAME_NOREPLACE)`, and after removal; verify the renamed bytes
  and object identity; then remove only the exact owned names and sync the parent.
  Also bind/dial a temporary FD-anchored socket under umask 0077, verify it is
  owner-only, close it, and `unlinkat` only its verified name. Keep the root lock
  permanently. Any failed/uncertain operation blocks enrollment and preserves
  remaining evidence; readiness/check never run this mutating probe. This API
  probe cannot establish actual power-loss flush behavior.

## Checks and evidence

- `./scripts/step12-primitives.sh`: passed on Docker Desktop / Docker Engine
  **27.5.1**, LinuxKit **6.12.5**, `linux/arm64`, Go **1.27.4**. The test containers
  ran as `10000:10000`, with `--cap-drop=ALL`, `no-new-privileges`, default
  seccomp, and no `/run/lock/ncsync` mount. The source was read-only; fixtures used
  only a labeled disposable named volume, a generated temporary host bind and a
  second disposable nested volume. All were removed; no step-1.2 Docker volumes
  remain.
- The Linux-backed volume subdirectory passed create/reopen, separate-process
  lock contention, same-process alias contention, distinct-root independence,
  no-follow/no-XDEV, file/directory sync, rename, long-root socket bind/dial/stale
  cleanup and `Device:Inode` stability. A UID/GID 10001 read-only container read
  published bytes and could not read private control state.
- The disposable Docker Desktop host bind passed those same checks except
  same-process alias contention (both opens were granted); child-process lock
  contention succeeded. Socket chmod was unavailable, but umask-created mode 0700
  was private. Object IDs were stable across the two-container recreation fixture;
  a separate-container duplicate-writer alias case remains for 5.1.
- Common local gate on macOS `darwin/arm64`, Go 1.27.4 and golangci-lint 2.15.0:
  `golangci-lint run ./...` passed (0 issues); `go vet ./...` passed;
  `go test -race ./...` passed. Linux-specific behavior is evidenced by the Docker
  fixture, not by the macOS package tests. `sh -n scripts/step12-primitives.sh`
  and `git diff --check` passed.
- Additional `GOOS=linux GOARCH=arm64 golangci-lint run ./internal/volume` reported
  one pre-existing `staticcheck S1016` at unchanged `volume_linux.go:604`
  (`MirrorDescriptor` struct conversion). It is outside this experiment's scope;
  the focused Linux test compiled and passed, and the required local lint gate
  passed.
- Reviewed root `README.md` and `.env.example`: they accurately describe the
  current dedicated-only runtime and did not need changes for this experiment.

## Remaining / limitations

- No real power-loss/flush-honesty evidence, Raspberry Pi test, Linux-host bind
  evidence, or duplicate alias running as two separate containers. The tested
  Docker Desktop host bind is one host-share implementation; do not generalize its
  behavior to all bind filesystems.
- Capability probe/API decisions are design handoff only. Step 2.4 implements the
  probe; 2.3 and 5.1 verify root session and actual duplicate-container lifecycle.
- Existing developer data and runtime formats were unchanged. Directory runtime
  remains unimplemented and gated.

## Persistence / recovery

Experiments used fresh disposable fixture roots and preserved no persistent host
data. The script removed its labeled volumes and generated temporary bind after
each run. No configuration, descriptor, repository format, or runtime behavior
changed.

## Next invocation

Next eligible ID is **2.1**, which the user must explicitly invoke. No successor
was executed.

**STOP: no other ID executed.**
