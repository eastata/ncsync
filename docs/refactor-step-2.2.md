# Step 2.2 — Volume identity, enrollment and confinement

Selected step: **2.2**; status: **passed local gate**. Date: 2026-12-02. This
completes only the local Step 2.2 deliverable. Stage 2's cumulative gate and all
production requirement/operational-case evidence remain open.

## Scope delivered

- Added `internal/volume` with Linux mount proof from `/proc/self/mountinfo`,
  `openat2` root/relative handles, `statx` mount-ID/device checks, nested-mount
  rejection and fail-closed unsupported-platform behavior.
- Added supervisor-provisioned `linux-mount-v1` identity tokens containing device
  major/minor, mount root, filesystem type and source. The token excludes transient
  mount ID and must be generated only after the supervisor independently verifies
  the intended filesystem. The durable descriptor records source/account/remote
  root and stable mount-root/filesystem/source facts, not credentials.
- Added an exclusive filesystem-device lock using a protected shared
  `/run/lock/ncsync` directory. `volume.Open` returns a locked root capability;
  its operations are relative, no-follow and no-cross-device. Handles revoke after
  detected identity/I/O uncertainty and are closed with the guard.
- Added explicit Linux `enroll`: it validates identity before private creation,
  accepts only empty initial `mirror/` and `control/` directories, writes
  `control/mirror.json` through synced temporary-file/rename/directory barriers,
  and refuses conflicting enrollment. `check --readiness` checks mount and
  descriptor read-only; it still returns exit 3 while later runtime readiness is
  incomplete. Plain `check` remains config-only.
- Kept the PoC syncer/state startup disconnected. Updated the root README,
  `.env.example`, as-is architecture, plan and progress handoff.

## Contracts and Linux assumptions

- `volume.identity` format:
  `linux-mount-v1:<major>:<minor>:<base64url-root>:<base64url-fstype>:<base64url-source>`
  using unpadded URL-safe base64. The supervisor derives it from the service
  namespace's mountinfo only after verifying the configured filesystem identity
  (for example UUID); it regenerates it when device numbers change. A token copied
  from an untrusted mount is not independent proof.
- The configured path must be the mount point's filesystem root (`mountinfo` root
  `/`), with no nested mounts. Linux `openat2` with
  `RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS|RESOLVE_NO_XDEV`, `statx` mount IDs and
  `/proc/self/mountinfo` are required. Unsupported operations block mutation.
- `/run/lock/ncsync` must already exist, be owned by the service with mode `0700`,
  and be shared by every process/container that could write the same filesystem.
  The lock key is the mount device's major/minor, independent of state-file paths,
  conservatively allowing only one writer per filesystem. The service does not
  create or repair this runtime lock directory. `flock` and filesystem barrier
  semantics still require target-filesystem validation.
- The host/supervisor must keep mount topology stable during I/O. The guard checks
  mount continuity before capability use and revokes itself on detected changes;
  a privileged concurrent remount between a check and a kernel I/O operation is
  outside the service's control. External writers ignoring the common lock are
  not excluded.
- The descriptor is version 1, randomly identifies the mirror and binds remote
  URL/account/root plus filesystem root/type/source. Mount ID is session-local and
  is checked only by a live guard, so a fresh guard can accept the same verified
  filesystem after remount. Duplicate filesystem IDs and device identity must be
  resolved by the independent supervisor; a consistent whole-volume rollback is
  not detectable here.

## Validation and evidence

Host: Go 1.27.4, darwin/arm64; golangci-lint 2.15.0. Linux integration:
Docker Desktop LinuxKit, linux/aarch64, kernel `6.12.5-linuxkit`, Go image
`golang:1.27.4` (`sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5`).
The integration used a disposable tmpfs mount and a private temporary lock folder;
it enabled `CAP_SYS_ADMIN` in the isolated container for bind/detach/restore tests.

| Check | Result |
| --- | --- |
| `golangci-lint run ./...` (darwin) | Passed, 0 issues. |
| `GOOS=linux GOARCH=amd64 golangci-lint run ./...` | Passed, 0 issues; Linux implementation included. |
| `go vet ./...` (darwin) | Passed. |
| `go test -race ./...` (darwin) | Passed. |
| Docker Linux `go vet ./... && go test -race ./...` with disposable mount integration enabled | Passed across all packages. |
| Linux mounted-volume integration | Passed absent/wrong identity with zero volume writes, nested-mount rejection, empty enrollment, descriptor sync/readback, read-only checks, source/account mismatch, exclusive bind-alias writer rejection, detached-mount revocation (including an already-open guarded file), no underlying-path fallback write, and fresh guard acceptance after restoring the same filesystem under a new mount ID. |
| Symlink replacement race / relative access | Passed on Linux with `openat2`; outside sentinel unchanged. |
| `GOOS=linux GOARCH=arm64 go test -c ./internal/volume` | Passed cross-compilation. |
| `gofmt` and `git diff --check` | Passed. |

This is LinuxKit/tmpfs evidence, not a production filesystem, actual device,
supervisor package, power-loss or real bind/remount deployment acceptance test.
Requirements and operational cases mapped to Step 2.2 remain pending in
[`refactor-evidence.md`](refactor-evidence.md); these local checks do not change
their production status.

## Handoff

- **Selected step/status:** 2.2, passed local gate.
- **Scope delivered:** `internal/volume/`, explicit CLI readiness/enrollment,
  dependency `golang.org/x/sys v0.38.0`, and affected README/config/architecture/
  progress documentation.
- **Remaining/blocker:** no remaining local Step 2.2 checkpoint. Production
  supervisor identity attestation/token generation, shared lock provisioning
  across deployment instances, target filesystem/device barriers, remount races
  under the actual supervisor and power-loss behavior remain assigned to the
  mapped owners. The stage-2 cumulative gate stays open.
- **Recovery/compatibility:** no old state/index or mirror data was read or
  modified. Enrollment is explicit and creates only the sibling directories and
  independent descriptor after identity validation. Empty directories left by an
  interrupted initial enrollment can be retried; nonempty or conflicting content
  is preserved and rejected. A process crash after writing a descriptor temporary
  but before its rename leaves that artifact in `control/`; retry refuses the
  nonempty directory rather than guessing ownership. A live guard is irreversibly
  revoked after detected uncertainty; close it and open a fresh guard after the
  expected filesystem is restored. No legacy writer is connected to this boundary.
- **Next invocation:** **2.3**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
