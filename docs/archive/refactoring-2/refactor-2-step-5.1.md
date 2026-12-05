# Refactoring 2 — Step 5.1 handoff

Refactoring: **2**; selected ID: **5.1**; status: **passed** (2026-12-04,
orchestration round 1).

## Delivered

- Added `./scripts/integration.sh storage-modes`, an isolated disposable
  real-Nextcloud acceptance gate. It builds the actual `Dockerfile` image for
  Linux/arm64 and exercises directory mode using the image's CLI.
- The production image ran as UID/GID `1000:1000`, with a read-only rootfs,
  `--cap-drop=ALL`, no-new-privileges and default seccomp. Its only writable
  service mount was the provisioned project-owned persistent allocation at
  `/data`; config, app password and test CA were mounted read-only. Directory
  mode used no mount-identity field or `/run/lock/ncsync` mount.
- The gate verified enrollment, initial sync, update, status, a throttled
  16-MiB transfer interrupted after an 8-MiB durable staging checkpoint, durable
  unresolved-work status, container removal/recreation on the same allocation,
  resumed sync and exact SHA-256 equality with the source fixture.
- Reused the existing stage-4.6 tmpfs/lock fixture for the dedicated-mode
  primary-CLI smoke. The test clears the directory-mode remote fixtures before
  reusing that isolated Nextcloud account.
- Updated `docs/integration.md`, the root README integration command list and
  this progress record. The existing `stage-5.1` command remains the independent
  audit/repair fixture; `storage-modes` is the dual-mode acceptance gate.

## Exported contracts / boundaries

- Run `./scripts/integration.sh storage-modes` only with the fixed
  `ncsync-integration` Compose project, `.integration.env`, `.integration/` and
  image tag unused. The gate refuses existing state and removes only resources
  created by its invocation.
- The tested directory backing was a Docker Desktop project-owned named-volume
  allocation. A disposable provisioning helper set its owner to UID/GID
  `1000:1000` once, before service startup; the production image did not use
  root or `chown`. The service had one writer at a time.
- Container settings are inspected before each service command to assert
  UID/GID, read-only rootfs, all capabilities dropped, no-new-privileges, the
  writable `/data` and read-only `/run/config` mounts, and absence of the
  directory-mode host lock mount.
- Dedicated mode was a separate smoke on the existing tmpfs mount plus private
  lock tmpfs fixture, running `TestStage46PrimaryCutoverAgainstNextcloud` in the
  Go test harness. It is not a claim that dedicated mode ran from the production
  image in this gate.
- No persistent descriptor, repository or configuration format changed. No
  host-bind, physical-device, power-loss, or production deployment behavior is
  claimed.

## Checks and evidence

Environment: macOS `darwin/arm64`; Go **1.27.4**; golangci-lint **2.15.0**;
Docker Desktop / Engine **27.5.1** (`linux/arm64`); Compose **2.32.4**. The
production image built from `Dockerfile` had image ID
`sha256:dfccb182ec37c77dbe3ee1555d8966e2b41fd03155c9d8d03b3f8e05e7e83320`
and configured user `1000:1000`.

| Check | Result |
| --- | --- |
| `./scripts/integration.sh storage-modes` | Passed. Real Nextcloud directory lifecycle, durable interrupted transfer/recovery, actual Linux/arm64 production image constraints, and dedicated stage-4.6 CLI smoke all passed. |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. |
| `sh -n scripts/integration.sh` | Passed. |
| `git diff --check` | Passed after the implementation and handoff update. |
| Disposable cleanup | Passed; project containers, volumes, credentials, CA, and tagged production image were removed. |

The test used Nextcloud 32.0.5, the isolated Caddy TLS CA, and a generated
integration-only account/password. This is Docker Desktop evidence, not
target-filesystem or physical-device acceptance.

## Persistence / recovery

No persistent format changed. The directory-mode container received the same
named allocation for each CLI run. A SIGTERM interruption retained the durable
8-MiB checkpoint; status reported unresolved durable work, and a newly created
container resumed to the exact 16-MiB source bytes. Dedicated smoke used its
existing fresh tmpfs plus lock fixture. All test storage and credentials were
disposable and removed.

## Remaining / next invocation

No same-ID checkpoint remains. Step **5.1 passed**; **5.2** is next eligible and
requires explicit invocation. Linux host-bind, physical-device, power-loss,
production-host and long-run evidence remain unclaimed.

Orchestration round: **1**

Round progress: Added the isolated production-image storage-modes gate, passed
its non-root Linux/arm64 real-Nextcloud directory workflow through durable
interruption and container-recreated recovery, and passed the existing
dedicated-mode stage-4.6 CLI smoke. Documentation, common local gates and
disposable cleanup checks passed.

Next round: **none** — selected ID 5.1 passed; 5.2 requires explicit invocation.

### Orchestration history

- Round 1: added and passed `storage-modes` with the actual non-root Linux/arm64
  image, directory transfer resume/recovery, and dedicated stage-4.6 CLI smoke;
  common lint, vet, race, shell syntax and diff gates passed; checkpoint none,
  next eligible 5.2; outcome **passed**.

**STOP: no other ID executed.**
