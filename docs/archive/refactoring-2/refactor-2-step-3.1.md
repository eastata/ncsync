# Refactoring 2 — Step 3.1 handoff

Refactoring: **2**; selected ID: **3.1**; status: **passed** (2026-12-03).

## Delivered

- Added `Identity.Mode` from the already validated enrollment descriptor. Dedicated
  identities require mount root/filesystem/source; directory identities require
  those fields to remain empty. Persisted identity matching now includes mode and
  retains the source, mirror, remote root and policy checks.
- Bumped the repository schema to 8 with a constrained `storage_mode` identity
  column and a side-by-side v7-to-v8 migration. Existing pre-mode schemas remain
  dedicated-only; a directory identity cannot open or migrate a legacy index.
- Added focused coverage for dedicated/directory identity round trips, mode
  mismatch rejection, directory descriptor mapping without fabricated mount
  fields, migration, first-index artifact preservation, and rebuild/reopen.
- Added a Linux production-guard-backed directory repository integration test.
  It uses internal enrollment and an existing directory session, then creates,
  reopens and rebuilds the repository through `volume.Guard` as a non-root user.
  The bridge and test compile only with the `integration` build tag on Linux, so
  they do not enter production builds or enable the user-facing directory path.
- Reviewed root README and examples; repository generation migration wording
  remains accurate and no `examples/` directory exists. No documentation or
  user-facing runtime behavior changed.

## Exported contracts / boundaries

- `state.Identity.Mode` is `config.StorageMode`, exactly `dedicated` or
  `directory`, copied from `volume.MirrorDescriptor.Mode`.
- A dedicated identity requires and compares `MountRoot`, `Filesystem`, and
  `MountSource`. Directory identity requires all three to be empty and persists
  those empty fields; it does not encode a device, inode, mount ID, or fabricated
  physical identity.
- Schema 8 stores `storage_mode` in `repository_identity`. Schema 1–7 identities
  are interpreted as dedicated for existing migration/reopen behavior only;
  directory mode rejects them before state access. Schema 7 upgrades to
  `index-v8.sqlite` by the existing validated side-by-side generation protocol.
- Create/open/rebuild continue to derive identity from the validated descriptor,
  use the existing `volume.Guard`-confined SQLite VFS and sidecars, and leave
  outer writer-lock ownership with the caller. Public directory runtime remains
  gated; no volume CLI cutover or SQL work-queue redesign was made.
- Linux tests built with `-tags=integration` may use
  `volume.EnrollDirectoryForRepositoryTest` and
  `volume.OpenDirectorySessionForRepositoryTest` to reach internal directory
  enrollment and the production guard. These tagged test seams do not enter
  production builds or alter public mode gates.

## Checks and evidence

Local environment: macOS `darwin/arm64`, Go **1.27.4**,
golangci-lint **2.15.0**.

| Check | Result |
| --- | --- |
| `go test ./...` | Passed. |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. |
| Focused mode identity, v7 migration and first-index preservation tests | Passed. |
| `git diff --check` | Passed after source and handoff updates. |
| Round-1 non-root Linux/arm64 state package (storage test adapter) | Passed as UID:GID `10000:10000`, all capabilities dropped, `no-new-privileges`, source mounted read-only, using Docker Desktop / Engine **27.5.1** and `golang:1.27.4`. |
| Focused production-guard-backed directory test with `-tags=integration` | Passed under non-root Linux/arm64 container. |
| Full `go test -tags=integration -count=1 ./internal/state` including production-guard directory fixture | Passed under non-root Linux/arm64 container. |

Evidence: `internal/state/repository.go` (`validateIdentity`, schema creation and
identity matching); `internal/state/generation.go` (v7-to-v8 maintenance
generation); `internal/state/repository_test.go` (mode round trip, artifact
preflight, migration and rebuild);
`internal/state/repository_directory_linux_integration_test.go` (production-
guard-backed directory create/reopen/rebuild).

The round-2 full Linux command was:

```sh
docker run --rm --cap-drop=ALL --security-opt=no-new-privileges \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --tmpfs /tmp:rw,nosuid,nodev,exec \
  -w /src -e GOCACHE=/tmp/gocache -e GOPATH=/tmp/gopath \
  --user 10000:10000 golang:1.27.4 go test -tags=integration -count=1 ./internal/state
```

The focused integration test used the same container flags with:

```sh
go test -tags=integration -count=1 \
  -run '^TestDirectoryRepositoryUsesProductionGuardNonRootIntegration$' ./internal/state
```

The original mode-specific unit test uses the state package's `testStorage`
adapter. Round 2 closes that limitation with
`TestDirectoryRepositoryUsesProductionGuardNonRootIntegration`: it performs
internal enrollment, opens a descriptor-validated directory session, and
exercises create/reopen/rebuild through the live confined guard. The bridge and
test are compiled only under the Linux `integration` build tag. The Linux check
ran under `UID:GID 10000:10000`, with all capabilities dropped and
`no-new-privileges`, in a `golang:1.27.4` `linux/arm64` container via Docker
Desktop client/server **27.5.1**. Opt-in real-volume tests were not run. No
device, power-loss or real-Nextcloud evidence is claimed.

## Persistence / recovery

Schema 8 adds a mode tag to repository identity. Existing schema 1–7 indexes are
treated as dedicated and can follow the existing migration chain to schema 8;
the v7-to-v8 candidate is validated before its active pointer is published.
Directory mode never adopts an untagged legacy index. Existing source generations
and unexplained partial/corrupt artifacts remain protected by the established
maintenance/rebuild protocol. Runtime descriptor, lock, mirror and control
artifacts are not treated as disposable index state.

## Remaining / next invocation

No same-ID checkpoint remains. Step **3.1 passed** after the production
guard-backed non-root directory create/reopen/rebuild fixture and all common
gates passed. **3.2** is the next eligible ID and requires an explicit
invocation; no successor was run.

Orchestration round: **2**

Round progress: Added a Linux `integration`-tagged production-guard directory
fixture (the bridge is excluded from normal builds) that enrolls, creates,
reopens and rebuilds state as UID/GID 10000:10000 with all capabilities dropped
and `no-new-privileges`. Focused and full tagged Linux state package tests,
common local gates and final diff check passed.

Next round: **none** — selected ID 3.1 passed; no same-ID continuation remains.

### Orchestration history

- Round 1: implemented mode-bound repository identity and the v7-to-v8 schema
  path; common gates and non-root Linux state tests passed; checkpoint: add and
  run production-guard-backed non-root directory create/reopen/rebuild evidence;
  outcome **in progress**.
- Round 2: added the integration-tagged production-guard-backed non-root
  directory create/reopen/rebuild fixture without enabling public directory CLI
  operations; focused and full tagged Linux state tests plus common gates passed;
  checkpoint none; outcome **passed**.

**STOP: no other ID executed.**
