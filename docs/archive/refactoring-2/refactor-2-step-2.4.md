# Refactoring 2 — Step 2.4 handoff

Refactoring: **2**; selected ID: **2.4**; status: **passed** (2026-12-03).

## Delivered

- Added a canonical mode-tagged enrollment descriptor. The schema is now 2;
  source identity and random mirror ID are shared by both modes, while mount
  root/filesystem/source fields are populated only for dedicated mode. Directory
  descriptors do not fabricate physical mount identity. Older, noncanonical,
  foreign-mode and source-mismatched descriptors are rejected, never rewritten.
- Added internal directory enrollment under the permanent `.ncsync.lock`.
  Enrollment accepts absent or valid empty `control/` and `mirror/` namespaces,
  preserves unrelated siblings, creates service-owned `control/` as `0700` and
  `mirror/` as `0755`, and publishes the descriptor as a private singly-linked
  `0600` file. Matching completed enrollment is idempotent. Unknown/nonempty
  reserved content and source/mode mismatch block without cleanup.
- Added an enrollment-only capability probe for child-process lock conflict,
  random-offset read/write, file and directory sync, same-filesystem
  `RENAME_NOREPLACE`, byte/object-identity verification, and a private
  FD-anchored Unix socket created under umask `0077`. It removes only exact
  verified artifacts after successful checks; failures stop enrollment and
  preserve remaining evidence.
- Linux `Check` now opens only the existing directory lock and verifies the
  descriptor without creating artifacts. Public `Enroll` and CLI readiness,
  enrollment and runtime operations remain gated for directory mode until the
  later cutover. Added an internal process-helper CLI entry for the enrollment
  lock probe.
- Round 2 added deterministic Linux coverage for failure after the capability
  probe's scratch directory is durably created: enrollment stops before writing
  the descriptor, preserves the probe artifact, and a retry blocks without
  altering that evidence.
- Updated `docs/architecture.md` to distinguish implemented internal enrollment
  from the still-gated public runtime. Updated the README migration section to
  warn that old volume descriptors are rejected without in-place migration;
  reviewed `.env.example`, whose dedicated-only configuration remains accurate.
  No `examples/` directory exists.

## Exported contracts / boundaries

- Descriptor fields remain `version`, `schema_version`, `policy_version`,
  `mode`, `mirror_id`, `source_url`, `account`, `remote_root`, `mount_root`,
  `filesystem`, and `mount_source`. The descriptor uses version 1, schema 2,
  policy 1; `mode` is exactly `dedicated` or `directory`.
- `MirrorDescriptor.Mode` exports the validated `config.StorageMode`. Directory
  matching requires all dedicated-only mount fields to be empty. Dedicated
  matching still requires the validated mount root, filesystem and source.
- `enrollDirectoryStorage` is package-internal. `openDirectorySessionForEnrollment`
  alone may create `.ncsync.lock`; `openDirectorySessionExisting` and directory
  `Check` refuse to create a missing lock. Check is non-mutating but takes the
  existing advisory lock while validating the namespace.
- Successful directory enrollment establishes the permanent root lock before
  reserved namespaces, runs the capability probe before descriptor publication,
  and uses synced directory creation, synced descriptor contents and atomic
  no-replace publication. A retry can continue from recognizable empty reserved
  directories; unknown artifacts are preserved and block enrollment. No
  recursive cleanup or SQLite schema work was added.
- The child process helper is invoked through the hidden
  `__ncsync-lock-probe` command and reports success only when it cannot acquire a
  lock held by the enrolling process. It is not a public runtime command.

## Checks and evidence

Local environment: macOS `darwin/arm64`, Go **1.27.4**, golangci-lint **2.15.0**.

| Check | Result |
| --- | --- |
| `go test ./internal/volume ./cmd/ncsync` | Passed. |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. |
| `GOOS=linux GOARCH=arm64 go test -exec=/usr/bin/true ./internal/volume ./cmd/ncsync` | Passed as cross-compilation only; not runtime evidence. |
| Focused Linux failure-preservation test (exact invocation below) | Passed on Linux/arm64 as UID:GID `10000:10000`, all capabilities dropped, `no-new-privileges`; verified failure stops publication and preserves the exact scratch artifact through a blocked retry. |
| Full Linux `internal/volume` package (exact invocation below) | Passed on Linux/arm64 as UID:GID `10000:10000`, all capabilities dropped, `no-new-privileges`; full volume package rerun including the new failure-preservation test. |
| Round 2 `golangci-lint run ./...` | Passed, 0 issues. |
| Round 2 `go vet ./...` | Passed. |
| Round 2 `go test -race ./...` | Passed. |
| Round 2 `git diff --check` | Passed after handoff/progress updates. |
| `git diff --check` | Passed. |

Linux runtime environment: Docker Desktop / Engine **27.5.1**, LinuxKit
**6.12.5**, `linux/arm64`, Go **1.27.4** container. The full volume package
passed as UID:GID `10000:10000` with `--cap-drop=ALL` and
`no-new-privileges`, using disposable tmpfs roots and a read-only source bind:

```sh
docker run --rm --cap-drop=ALL --security-opt=no-new-privileges \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --tmpfs /tmp:rw,nosuid,nodev,exec \
  --tmpfs /srv/ncsync:rw,nosuid,nodev,mode=0770,gid=10000 \
  --tmpfs /srv/ncsync-enroll:rw,nosuid,nodev,mode=0770,gid=10000 \
  -w /src -e GOCACHE=/tmp/gocache -e GOPATH=/tmp/gopath \
  -e NCSYNC_TEST_DIRECTORY_ROOT=/srv/ncsync \
  -e NCSYNC_TEST_DIRECTORY_ENROLL_ROOT=/srv/ncsync-enroll \
  --user 10000:10000 golang:1.27.4 go test -count=1 ./internal/volume
```

The round-2 focused Linux test used the same flags, mounts and environment, with
this final command argument:

```sh
docker run --rm --cap-drop=ALL --security-opt=no-new-privileges \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --tmpfs /tmp:rw,nosuid,nodev,exec \
  --tmpfs /srv/ncsync:rw,nosuid,nodev,mode=0770,gid=10000 \
  --tmpfs /srv/ncsync-enroll:rw,nosuid,nodev,mode=0770,gid=10000 \
  -w /src -e GOCACHE=/tmp/gocache -e GOPATH=/tmp/gopath \
  -e NCSYNC_TEST_DIRECTORY_ROOT=/srv/ncsync \
  -e NCSYNC_TEST_DIRECTORY_ENROLL_ROOT=/srv/ncsync-enroll \
  --user 10000:10000 golang:1.27.4 go test -count=1 \
  -run '^TestDirectoryEnrollmentProbeFailurePreservesEvidenceAndStops$' ./internal/volume
```

This exercised successful fresh/idempotent enrollment, process-level lock
conflict, private filesystem/socket probes and cleanup, empty-namespace retry,
source/mode mismatch, corrupt/missing descriptor checks, exact reserved
permissions, unrelated sibling preservation, and enrollment/check below a
root-owned group-accessible root without changing its owner or mode.
`TestStep12DirectoryPrimitives` and `TestMountedVolumeEnrollmentIntegration`
were skipped because they are separate opt-in 1.2 and dedicated-mount fixtures;
the root-only foreign-lock-owner test was skipped in the non-root run (it passed
in the 2.3 predecessor gate). No power-loss, Linux-host-bind, device, or real
Nextcloud evidence is claimed.

For round 2, the focused test was first run with the same disposable Linux/arm64
non-root container restrictions, then the full `internal/volume` package was
rerun under those restrictions. The injected failure occurs only after the
random scratch directory has been synced in `control/`; the test checks that no
descriptor exists, the scratch directory remains, and retry returns
`ErrIdentity` without changing the artifact. The local macOS package check does
not execute this Linux-only test and is not Linux runtime evidence.

## Persistence / recovery

The descriptor schema changes from 1 to 2 so mode is explicit. Old descriptors
are intentionally rejected and are not rewritten; deployments with an older
descriptor require explicit operator-directed re-enrollment before use. No
SQLite schema or repository state changed. All runtime fixtures were disposable;
existing developer and deployment data was not opened or modified.

## Remaining / next invocation

No same-ID checkpoint remains. Step **2.4 passed**; the next eligible ID is
**3.1**, which must be explicitly invoked by the user. Public directory
enrollment/readiness/runtime cutover remains assigned to its later planned step.
No successor was run.

Orchestration round: **2**

Round progress: Reopened passed 2.4 solely because probe-failure preservation
lacked recorded test evidence. Added a durable scratch-directory interruption
test proving enrollment stops before descriptor publication and retries preserve
the artifact; the focused and full Linux non-root volume tests, common lint/vet/
race gates, Linux/arm64 cross-compilation and final diff check passed.

Next round: **none** — the selected step passed and no same-ID action remains.

### Orchestration history

- Round 1: implemented directory enrollment, canonical mode descriptors and
  capability probes; passed common and Linux container gates; checkpoint none;
  outcome **passed**.
- Round 2: user-authorized reopening to close the missing probe-failure
  preservation evidence gap; added the focused failure/blocked-retry test and
  passed focused plus full Linux non-root package checks and common gates;
  checkpoint none; outcome **passed**.

**STOP: no other ID executed.**
