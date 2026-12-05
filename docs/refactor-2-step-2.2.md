# Refactoring 2 — Step 2.2 handoff

Refactoring: **2**; selected ID: **2.2**; status: **passed** (2026-12-03).

## Delivered

- Split Linux guarded file-handle operations into `internal/volume/volume_linux_file.go`
  and isolated root-proof policy/types in `internal/volume/volume_linux_policy.go`.
  The public concrete `volume.Guard` / `volume.File` API remains unchanged;
  enrollment and descriptor formats/behavior are unchanged.
- `Guard` now explicitly tracks `sessionValidated` and
  `writerExclusionHeld`. The common `validateSessionLocked(requireWriter)` gate
  checks session state, writer exclusion when required, and the mode-specific
  root policy. Namespace operations, open-file handles and capacity snapshots
  use that gate; handle operations validate both before and after I/O.
- `rootSessionPolicy` is the narrow policy seam. The only implementation is
  `dedicatedMountPolicy`, preserving the existing mount identity, exact-root,
  nested-mount and fresh-root resolution proof. Directory enrollment/session
  behavior was not added. `volume_other.go` remains the fail-closed platform
  implementation.
- Reviewed root README and examples; no user-visible behavior changed, so no
  user-facing edits were needed.

## Exported contracts

- Public `Guard` and `File` methods and the concrete type boundary are retained.
  No caller-facing API or persistent format changed.
- Internal Linux invariants: `sessionValidated` records a constructed session
  with a verified root and active policy; `writerExclusionHeld` is set only
  after dedicated filesystem lock acquisition and cleared on close. Operations
  that require writer access validate both the explicit state and live lock
  handle. Root proof is delegated through `rootSessionPolicy.revalidateRoot`.
- File map: `volume_linux.go` retains dedicated open/enroll/descriptor and
  confined namespace operations; `volume_linux_policy.go` owns dedicated root
  revalidation and its policy seam; `volume_linux_file.go` owns `File` methods
  and the common guarded-handle path. `volume_other.go` keeps unsupported stubs.
- Dedicated lock semantics, descriptors, mount identity encoding, `openat2`
  confinement and public runtime gating are unchanged. Directory mode remains
  rejected by runtime operations until later cutover.

## Checks and evidence

Environment: macOS `darwin/arm64`, Go **1.27.4**, golangci-lint **2.15.0**;
Docker Desktop / Engine **27.5.1**, Linux `arm64`, Go **1.27.4** container.

| Check | Result |
| --- | --- |
| `go test ./internal/volume ./internal/config ./cmd/ncsync` | Passed on macOS. |
| Full Linux volume package and opt-in mounted guard fixture | Passed on Linux. The mounted test confirmed nested mount rejection, bind-alias writer exclusion, revoked-handle rejection after detach, and success only with a fresh guard after restoration. Ordinary-directory rejection, wrong/absent mount identity, symlink-race and other volume tests passed. `TestStep12DirectoryPrimitives` skipped because it is a separate step-1.2 fixture. Exact command below. |
| `GOOS=linux GOARCH=arm64 go test -exec=/usr/bin/true ./internal/volume` | Passed as Linux/arm64 cross-compilation only; this is not runtime evidence. |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. |
| `git diff --check` | Passed. |

Linux runtime command (source bind was read-only; the service root was a
disposable tmpfs, removed with the container):

```sh
docker run --rm \
  --cap-add=SYS_ADMIN \
  --security-opt seccomp=unconfined \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --tmpfs /srv/ncsync:rw,nosuid,nodev \
  -w /src \
  -e NCSYNC_TEST_DISPOSABLE=1 \
  -e NCSYNC_TEST_VOLUME_ROOT=/srv/ncsync \
  golang:1.27.4 go test ./internal/volume -count=1 -v
```

An initial attempt using a Docker named volume was rejected by the guard because
that fixture was not a filesystem-root mount. It was discarded and replaced with
the disposable tmpfs root fixture above; no named-volume data was retained.
No Linux-host-bind, device, power-loss or production-filesystem evidence is
claimed.

## Remaining / checkpoint

No same-ID checkpoint remains. No repository or runtime format changed. Existing
developer data was not opened, migrated or rewritten. README/examples were
reviewed and remain accurate.

## Next invocation

Next eligible ID is **2.3**, which the user must explicitly invoke. No successor
was executed.

Orchestration round: **1**

Round progress: Split the retained Linux guard boundary into file-handle and
root-policy responsibilities, added explicit session/writer-exclusion state and
common validation, and passed focused macOS, Linux mounted-fixture, lint, vet,
race, cross-compilation and diff checks.

Next round: **none** — the selected step passed and no same-ID action remains.

### Orchestration history

- Round 1: dedicated guard responsibilities separated; explicit session and
  writer-exclusion invariants added; Linux mounted fixture and common gates
  passed; checkpoint none; outcome **passed**.

**STOP: no other ID executed.**
