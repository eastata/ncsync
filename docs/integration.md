# Disposable Nextcloud integration stack

The root `docker-compose.yml` is for development/integration only, not for
production data or credentials.

## Compose functional suite

Requirements: Linux ARM64 or macOS ARM64 with Docker Desktop, Compose v2,
`openssl`, and outbound access for the container images and Go dependencies.
The only Nextcloud server used by these tests is the disposable Compose
container; no external Nextcloud server or production credentials are needed.

Run the complete currently implemented functional suite:

```sh
scripts/integration.sh
```

The runner creates a unique Compose project, disposable credentials and named
volumes, builds ncsync, and removes its own project resources on exit. It uses
the isolated Caddy CA for TLS and sets a four-worker ceiling because automatic
worker sizing currently can exceed the reconciler's limit on large hosts.

## Test categories and execution order

Run relevant Go unit tests without Docker first. The functional suite uses one
stack in this order:

1. Start Nextcloud, its dependencies and the TLS proxy; enroll an empty volume.
2. Upload and synchronize a fixture, then compare the published bytes.
3. Update the remote fixture, restart ncsync for subsequent one-shot passes,
   and check the new bytes and offline status.
4. Tear down the disposable project.

This does not yet exercise push, interrupted transfers, outages, or the
resource-profile and soak scenarios below. Add each future workflow once here
and to the runner; do not treat these planned scenarios as passing tests.

### Resource-profile acceptance scenarios (planned)

All service containers under test must use Linux ARM64. Use the
[three required profiles](requirements.md#required-resource-test-profiles) as the
single source of settings:

1. **Default:** 1 GiB application budget and container memory limit, no CPU quota
   or application CPU ceiling, unlimited aggregate/audit bandwidth.
2. **Optional minimal:** 256 MiB application budget and container memory limit,
   one-core CPU quota/application ceiling, 1 MiB/s aggregate bandwidth and
   64 KiB/s remote-audit sub-limit. No extra memory allowance for this profile.
3. **Optional max:** no application memory ceiling or container memory limit,
   no CPU quota/application ceiling, unlimited aggregate/audit bandwidth.
   Use a host with at least 4 GiB available to the service; detected allocation
   constraints and safety headroom still apply.

For each profile, run initial sync, a 1% file-update pass, restart/resume and one
local/remote audit cycle on the common fixture. Record actual limits, peak
container memory/RSS, CPU time, network bytes, storage I/O and completion time.
For max, additionally compare a memory-sensitive workload larger than 1 GiB
against the same workload capped at 1 GiB on the same host (at least three runs
per setting). Require useful memory/cache above 1 GiB and a repeatable throughput
or storage-I/O benefit; larger RSS alone is not evidence of effective scaling.
Then run the seven-day churn/outage/restart/storage-recovery soak in each
profile, tracking resource growth, backlog and reclamation.

These are required future scenarios, not implemented test commands or passing
results. The current parser does not accept unlimited memory: omitting
`NC_MEMORY_BUDGET` still selects 1 GiB. Do not silently substitute that default
or an arbitrary large fixed budget for the max profile. The profile scenarios
and uncapped memory planning must be implemented before all three can pass.

The storage regression tests run directly on Linux with
`go test -race ./cmd/ncsync ./internal/config ./internal/diagnostics`; they
require no Compose stack, device mounts or elevated capabilities. They cover
enrollment, writer exclusion, scan commit, staged publication/reopen/replay,
read-only offline status, lost state and root replacement. They do not contact
Nextcloud or simulate a physical power loss, and should be run as relevant
package tests rather than counted as the Compose functional gate.

The Compose configuration includes a Toxiproxy API on `127.0.0.1:18474`.
