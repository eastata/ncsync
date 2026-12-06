# Disposable Nextcloud integration stack

The root `docker-compose.yml` is for development/integration only. Scripts use
the fixed `ncsync-integration` Compose project, generated test credentials, and
named service volumes. They never source production `.env` or mount host
`data/`, `state/`, or deployment volumes. Each opt-in gate refuses to run if the
fixed project, generated credential file or `.integration/` workspace already
exists, and removes only resources/files created by that invocation.

## Real-service gates

Requirements: Docker Desktop with Compose v2, `curl`, `openssl`, `tar`, and
outbound access for the pinned container images and notify_push archive.

The commands below describe the current implementation. The active test-suite
plan excludes dedicated-mode scenarios requiring a real filesystem root mount
from required gates; it has not yet rewritten these scripts. Directory-mode and
other in-scope evidence remain required. Excluded runs are not claimed as passed.

```sh
./scripts/integration.sh stage-4.4
./scripts/integration.sh stage-4.6
./scripts/integration.sh stage-5.1
./scripts/integration.sh stage-5.2
./scripts/integration.sh stage-5.3
./scripts/integration.sh storage-modes
# Equivalent primary cutover smoke:
make integration-smoke
```

`stage-4.4` provisions Nextcloud 32.0.5, Client Push 1.4.2, Caddy and
Toxiproxy. It verifies a healthy push listener while polling recovers a silently
dropped notification, forced enumeration bypasses unchanged nested etags, an
interrupted listing resumes in a new reconciler, and push reconnects after proxy
disconnection. The check runs the candidate discovery components in the Compose
network; it does not mutate a mirror.

`stage-4.6` uses an internal test CA and an isolated tmpfs mounted as a filesystem
root, plus a private tmpfs writer-lock directory. The integration test derives a
fixture identity from that disposable mount, explicitly enrolls it, initializes
the candidate engine, and then continues through the primary CLI. Real Nextcloud
scenarios include initial content, update, file-to-directory replacement,
rename and empty-listing deletion holds, cancellation after an 8-MiB durable
checkpoint, process restart/resume of a 32-MiB transfer, and status output. A
Toxiproxy bandwidth toxic is removed by the test before resume. Cleanup removes
the test process/containers, temporary mounts, volumes, generated credentials
and local CA.

`stage-5.1` provisions a fresh TLS-proxied Nextcloud and disposable tmpfs mirror.
It verifies a same-size/same-mtime local corruption is found and repaired, then
changes remote bytes while the repository retains the prior observation and
verifies the unconditional byte audit queues the standard validated repair path.
An authentication failure during remote repair confirms the previous complete
local copy and durable repair marker survive until access returns. The run also
checks independent scrub/audit coverage status and removes the temporary volume,
stack, credentials and test CA.

`stage-5.2` performs a real Nextcloud sync on a disposable tmpfs mirror, removes
the remote source object with deletion disabled, then runs the bounded maintenance
worker. It checks aged orphan and checkpoint-owned staging reclamation, live
checkpoint and unknown-format preservation, abandoned provisional-scan cleanup,
the mounted-volume recovery reserve, and that the complete deletion-disabled
mirror file remains intact. Cursor/replay failures, quota-like ENOSPC injection,
byte/inode budgets and reserve boundaries are covered by focused Go tests.

`stage-5.3` runs a mixed-work outage/recovery soak in three isolated Linux
cgroups for dedicated mode: 256 MiB, 1 GiB and 2 GiB, each with one CPU. It
also runs the 256-MiB/one-CPU workload against a disposable named allocation in
directory mode as UID/GID `1000:1000`, without a dedicated-mode lock mount. It produces new files
directly on Nextcloud while the client-facing DAV proxy is disabled, maintains
discovery/retries alongside local and remote audits, reclamation and compaction,
and injects a durable local publication conflict while checking preservation of
unowned child data; the test clears the disposable conflict during
recovery. Each run closes and quiesces the engine with queued work; the test
harness explicitly rebuilds the state index from recursively enumerated Nextcloud
observations and verifies rebuilt arrivals remain unowned until normal
reconciliation and verified publication. This test-helper rebuild does not imply
an automatic runtime rebuild or supported repair command (DATA6). It then
checks that all arrivals publish, queued work drains, audit
cursors complete across four cycles spanning 72 simulated hours, and the previously
conflicting item publishes.
The 256-MiB and 2-GiB runs use aggregate/audit bandwidth caps; the 1-GiB run is
unlimited. The directory profile uses the capped workload and runs local/remote
audits and bounded maintenance after closing and reopening the engine. Bounded
samples report queues, goroutines, threads, descriptors,
sockets, RSS/cgroup memory, index/artifact size, tree bytes/inodes, advisory
available capacity and worker phases; recovery duration is logged from restored
proxy through queue drain and post-restart audit/maintenance. Directory-mode
capacity remains a shared-filesystem observation, not a reservation. This is a
bounded mixed-work soak, not multi-day wall-clock or actual-device evidence.

`storage-modes` is the dual-mode acceptance gate. It builds the actual Linux/arm64
production image and runs its directory-mode CLI as UID/GID `1000:1000`, with a
read-only root filesystem, all capabilities dropped, no-new-privileges, default
seccomp, a writable project-owned persistent allocation, and read-only config,
secret and test CA mounts. The service has no mount-identity setting or
`/run/lock/ncsync` mount. It checks enrollment, initial Nextcloud sync, update,
status, a durable partial-download interruption, removal/recreation of the
service container on the same storage, and recovery of the interrupted object.
It then reuses the established stage-4.6 dedicated tmpfs/lock fixture for a
dedicated-mode primary-CLI smoke. Storage ownership is provisioned externally
once by the disposable fixture; the production runtime does not chown or require
root. The gate removes only its generated project resources and image tag.

These checks use disposable Docker Desktop storage and a local service; they are
not target-filesystem, power-loss, device, or production acceptance evidence.
The stage-4.4 repository-backed restart/cooldown cases and stage-4.6 migration,
publisher, scheduler, parser and worker-bound cases also run in the Go test suite.

## Manual stack and fixtures

```sh
./scripts/integration.sh up
./scripts/integration.sh fixtures polling
./scripts/integration.sh push-setup
./scripts/integration.sh logs nextcloud
./scripts/integration.sh down
```

`up` generates `.integration.env` with random integration-only passwords and
starts Nextcloud, MariaDB, Redis, Caddy and Toxiproxy. Its HTTP and proxy-control
ports bind to loopback. `fixtures` uploads one of the checked-in `polling`,
`push` or `restart` fixtures to the disposable Nextcloud account. `push-setup`
installs/configures the version-pinned notify_push app and daemon for manual
inspection. Manual setup does not start a mirror client.

The test Caddy TLS route uses an isolated internal CA. The stage-4.6 runner
copies that public test root only into its disposable container; no certificate
or credential is reused outside the project.

## Fault controls and cleanup

The Toxiproxy API is available on `127.0.0.1:18474`; the helper commands add or
clear a 150-ms downstream latency toxic on the HTTP path:

```sh
./scripts/integration.sh fault-latency
./scripts/integration.sh fault-clear
```

`down` removes only the `ncsync-integration` project, its volumes, generated
credentials, downloaded notify_push archive and test CA. It never prunes Docker
globally or touches another Compose project or host data path. For recovery from
an interrupted manual setup, inspect the project before cleanup; do not delete
another invocation's state.
