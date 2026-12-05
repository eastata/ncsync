# Step 1.3 — Isolated Nextcloud integration foundation

Selected step: **1.3**; status: **passed**. Date: 2026-12-02. This completes
cumulative **stage 1** with steps 1.1 and 1.2; it does not pass production
acceptance requirements or device-specific evidence.

## Scope delivered

- Replaced the deployment-oriented Compose sample with an isolated development
  stack: Nextcloud 32.0.5, MariaDB 11.4.5, Redis 7.4.2, Caddy 2.9.1, Toxiproxy
  2.12.0, ncsync and an optional `notify_push` profile. Disposable named volumes
  and test fixtures belong to Compose project `ncsync-integration`.
- Added generated random credentials in mode-0600 `.integration.env`; this path is
  distinct from production `.env`. `.dockerignore` excludes both env files and
  host `data/`/`state/` from image build context. The ncsync Dockerfile now copies
  `go.sum` and downloads its modules before compiling.
- Pinned Client Push app/binary to v1.4.2; the architecture-specific binary
  downloads verify published SHA-256 values. Added loopback-only proxy controls,
  readiness checks, fixture upload/verification, restart catch-up and scoped
  teardown in `scripts/integration.sh`.
- Added `make integration-smoke`, user instructions in
  [`docs/integration.md`](../../integration.md), and updated the root Docker run
  example to no longer use the integration-only Compose file.

## Contracts and decisions

The integration Compose project always uses the fixed project name and named
volumes; only its script issues `down --volumes --remove-orphans`. Credentials
are newly generated for the disposable Nextcloud admin and are not sourced from
production `.env`. Nextcloud HTTP is confined to the local integration network and the
published app/proxy ports bind to loopback. The stack is development/integration
tooling, not a production deployment recipe. No application data/state format or
runtime behavior changed.

## Validation and evidence

Environment: macOS `darwin/arm64`, Go 1.27.4; Docker Desktop Engine 27.5.1
(`linux/aarch64`), Docker Compose v2.32.4-desktop.1.

| Command / check | Result |
| --- | --- |
| `./scripts/integration.sh down && make integration-smoke` | Passed from a clean stack. MariaDB/Redis/Nextcloud readiness succeeded; ncsync image built for Linux/arm64 with `go.sum` dependency resolution; polling fixture mirrored; notify_push setup checks passed; push listener authenticated; push event and upload-during-stop/restart catch-up mirrored; final fixture trees matched byte-for-byte. A Toxiproxy latency toxic was applied and cleared. |
| Smoke cleanup | Compose containers/network and all four project volumes were removed. `docker ps` and `docker volume ls`, filtered by the `ncsync-integration` project label, returned no resources. Generated `.integration.env` and app archive were absent. The production `.env` and host `data/`/`state/` were not sourced by the script or mounted into containers. |
| `make check` | Passed: pinned golangci-lint v2.15.0 (0 issues), `go vet ./...`, `go test -race ./...`. |
| `sh -n scripts/integration.sh` | Passed. |
| `git diff --check` | Passed. |

The stack pinned Nextcloud 32.0.5-apache, MariaDB 11.4.5, Redis 7.4.2-alpine,
Caddy 2.9.1-alpine, Toxiproxy 2.12.0 and notify_push v1.4.2. Test-only HTTP is
not evidence for production TLS, target-device operation, storage durability,
resource limits or the operational acceptance cases. No production account or
dataset was used.

## Handoff

Selected step: **1.3**; status: **passed**.

- Scope delivered: isolated Compose stack, version-pinned Nextcloud/sidecars,
  generated credentials, fixture loader/checker, proxy controls, push setup,
  interruption/restart smoke, Make target, Docker dependency fix and affected
  docs. Changed files include `docker-compose.yml`, `Dockerfile`,
  `Dockerfile.notify-push`, `.dockerignore`, `.gitignore`, `integration/`,
  `scripts/integration.sh`, `Makefile`, root/docs guidance and this handoff.
- Contracts/decisions: all test services and disposable volumes use the fixed
  `ncsync-integration` project. Test credentials are random and separate from
  `.env`; the script only removes resources in that project. Production/runtime
  behavior and persistent formats were not changed.
- Validation: fresh `make integration-smoke` passed on Docker Desktop/Compose
  versions above, including polling, actual notify_push WebSocket authentication,
  push-triggered mirroring, SIGTERM/restart catch-up, exact fixture comparison,
  proxy latency injection, and cleanup. `make check`, `sh -n` and
  `git diff --check` passed. No Docker resources or generated test credentials
  remained afterward.
- Remaining/blocker: no unfinished local step 1.3 checkpoint. Production
  acceptance evidence remains pending under its mapped owners; macOS Docker does
  not substitute for Linux target/device, power-loss, full-volume or supervisor
  evidence. The complete evidence map remains pending for production acceptance.
- Recovery/compatibility: only disposable project volumes were created and then
  removed. The production `.env` was not sourced by the integration script; the
  prior mirror, state files and user data were not mounted, migrated or modified.
- Next eligible invocation: **2.1**, only when explicitly started by the user.
- **STOP: no later execution step ran.**
