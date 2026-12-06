# Disposable Nextcloud integration stack

The root `docker-compose.yml` is for development/integration only, not for
production data or credentials.

## Real-service gates

Requirements: Docker Desktop with Compose v2, `curl`, `openssl`, `tar`, and
outbound access for the pinned container images and notify_push archive.

The integration runner is currently unavailable; this working tree therefore
has no runnable functional test commands. Do not treat the Compose
configuration or fixture files as a passing functional suite.

## Test categories and execution order

Run relevant Go unit tests without Docker for isolated changes. For changes
that span components and require functional coverage, run the relevant unit
tests first so inexpensive failures are found before starting containers. Then
run the functional suite in this order, reusing one stack and its disposable
test data for the whole run:

1. Start the isolated Compose stack once and wait for service readiness.
2. Run each distinct end-to-end workflow once (the push and polling workflows
   use `integration/fixtures/push.txt` and `integration/fixtures/polling.txt`).
3. Run restart/interruption and recovery scenarios
   (`integration/fixtures/restart.txt`) after normal workflows.
4. Run the resource-profile acceptance scenarios below, reusing the stack but
   isolating each service allocation and resetting fixtures/state between
   comparative runs.
5. Tear down the stack and disposable test data once, after all scenarios.

Keep this as the canonical functional test order when a runner is added; do not
repeat a workflow in multiple scripts or suites without a distinct coverage
need. At present, steps 1–5 are a required ordering policy, not runnable tests.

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
or an arbitrary large fixed budget for the max profile. The functional runner
and uncapped memory planning must be implemented before all three can pass.

The storage regression tests run directly on Linux with
`go test -race ./cmd/ncsync ./internal/config ./internal/diagnostics`; they
require no Compose stack, device mounts or elevated capabilities. They cover
enrollment, writer exclusion, scan commit, staged publication/reopen/replay,
read-only offline status, lost state and root replacement. They do not contact
Nextcloud or simulate a physical power loss, and should be run as relevant
package tests rather than counted as a real-service functional gate.

The Compose configuration includes a Toxiproxy API on `127.0.0.1:18474`.
