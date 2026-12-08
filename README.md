# ncsync

ncsync is a one-way Nextcloud-to-local mirror for constrained devices and
low-bandwidth links. It never uploads local changes. Remote deletions are
disabled by default; when enabled, removal follows a persisted confirmation
policy. A mirror is not a versioned or immutable backup.

Published setup and operations guides:
[ncsync.eastata.com](https://ncsync.eastata.com).

The goals are low CPU, memory and bandwidth use and maintenance-free routine
operation after provisioning. Production support targets **Linux ARM64 only**.
See [resource requirements and implementation assessments](openspec/specs/resources/spec.md) for the
default (1 GiB), minimal (256 MiB) and max (explicitly above 1 GiB) resource
test profiles and remaining gaps. These envelopes and effective larger-budget
scaling are not yet validated. A memory budget is a ceiling, not a reservation.
Maintenance-free does not mean automatic recovery from failed
hardware or corrupt state.

## Commands and behavior

The Linux runtime uses a bounded persistent reconciler, verified streaming
downloads, private resumable staging and a journaled publisher. Directories and
file work survive restart. Client Push is an optional accelerator; `serve`
always polls every minute and queues a full enumeration every 24 hours.

```text
ncsync check --config ncsync.json
ncsync enroll --config ncsync.json
ncsync check --readiness --config ncsync.json
ncsync sync-once --config ncsync.json
ncsync serve --config ncsync.json
ncsync status --config ncsync.json
```

`check` validates configuration without touching the service volume. `enroll`
explicitly creates an empty `mirror/` and private `control/` namespace bound to
the configured source and storage root. The first `sync-once` or `serve` initializes
state only when that enrolled control namespace has no existing state artifacts.
Only the current repository schema and enrollment format are supported; no
automatic migration is provided.
`check --readiness` is read-only and checks only the configured storage root and
enrollment; it exits 3 because it does not probe remote credentials or repository
recovery. Use `sync-once` to
exercise those runtime dependencies.

`sync-once` exits 0 when currently due reconciliation work is clear and there
are no deletion confirmations waiting on policy. It exits 3 and describes
durable failures/work, encrypted scopes or future deletion holds; it does not
wait for cooldowns or grace periods. Each one-shot run advances one bounded page
of each due content audit; `serve` advances the independent audit cursors
alongside reconciliation. Neither waits for full audit coverage. `serve` retries
automatically and preserves unfinished work. `status`
prints bounded JSON from the running service's private local socket, or reads
the existing guarded repository while the service is stopped. Status separates
reconciliation, local scrub and remote byte-audit coverage, including last
complete times and missed-item counts.
Blocked reasons are finite, actionable categories and never include arbitrary
paths or error text.
Live status also lists bounded controller, scan, transfer, publisher, audit and
maintenance worker phases with their last useful-progress times. Deliberate
network, limiter, storage and retry-backoff waits are reported as external waits,
not as stalled workers.

Scrub and remote byte-audit cycles rotate independently through owned files.
Local damage or missing content and remote byte drift queue the regular validated
transfer path for repair. Incomplete or over-target cycles stay visible in status;
a successful reconciliation alone does not prove a complete content audit.
During active reconciliation, background audits yield and resume from their
durable per-item cursors when useful synchronization work is idle or backing off.
Physical-device, target-filesystem and full-scale behavior remain unverified.

## Configure and enroll

Configuration comes from built-in defaults, then a strict versioned JSON file,
then explicit `NC_*` environment overrides. Put the Nextcloud app password in a
private regular secret file; it is never accepted as a configuration value.
See [`.env.example`](.env.example) for the environment fields and
the [architecture specification](openspec/specs/architecture/spec.md) for current runtime boundaries.

Configuration uses schema version 2 and requires an existing storage directory:

```json
{
  "schema_version": 2,
  "source": {
    "url": "https://cloud.example.com/nextcloud",
    "account": "your-login",
    "root": "SomeSmallFolder",
    "secret_file": "/run/secrets/nextcloud-app-password"
  },
  "storage": {
    "root": "/data"
  }
}
```

Directory storage binds to an existing persistent allocation as a logical identity
boundary. It does not attest physical backing or hidden host-side changes. Use
one service container, a persistent non-overlapping allocation and no other
writer. It needs no mount-identity token, device control, root runtime or host
lock mount; its permanent private `.ncsync.lock` excludes service writers in the
same allocation. It requires POSIX/Linux storage that passes the
enrollment capability probe; macOS-native runtime mutation is unsupported.

Provision the persistent tree for the container's service UID/GID (the image
defaults to `1000:1000`) before starting it; runtime never chowns host data. The
tree contains published `mirror/`, private `control/` state and a permanent
`.ncsync.lock` at the allocation root. Keep configuration
and secret files readable only by the service account. Provision the reader's
UID/GID (for example `10001:10001`) with host-side traversal/read access to
`mirror/` only; do not expose `control/`. For example, a reader
can mount `/srv/ncsync-allocation/mirror` at `/data` with Docker's `readonly`
mount option.

Readiness is a scoped, read-only storage/enrollment check, not a remote or
repository health test. Enrollment is explicit and should use the same storage
mounts as the service. Pull the official Linux ARM64 image before running the
container examples. The `latest` tag is mutable; pulling it does not update an
already running container.

```bash
docker pull ghcr.io/eastata/ncsync:latest
```

Example enrollment:

```bash
docker run --rm --user 1000:1000 --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --mount type=bind,src=/srv/ncsync-allocation,dst=/data \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  ghcr.io/eastata/ncsync:latest enroll --config /etc/ncsync/ncsync.json
```

Run `serve` under a supervisor using the hardened launcher below. Provision
persistent storage for UID/GID `1000:1000` and grant a content reader
read/traverse access to `mirror/` only. For example, map
`/srv/ncsync-allocation/mirror` into the reader container read-only; never map
private `control/`.

### Hardened single-container launcher

Install this as `/usr/local/sbin/ncsync-serve` and make it executable. Its
arguments are Docker run options supplied by the selected profile below; the
launcher runs one persistent service container, with no sidecars or privileged
mode. The host wrapper uses a shell, but the container runs the `ncsync` binary
directly and needs no runtime shell.

```sh
#!/bin/sh
exec docker run --rm --stop-timeout=45 \
  --user 1000:1000 --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --mount type=bind,src=/srv/ncsync-allocation,dst=/data \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  --log-driver=local --log-opt max-size=10m --log-opt max-file=3 \
  "$@" \
  ghcr.io/eastata/ncsync:latest serve --config /etc/ncsync/ncsync.json
```

Run `serve` under a supervisor configured to stop/restart the process cleanly:
send SIGTERM, allow at least 30 seconds for graceful shutdown, wait at least
30 seconds before retrying a failed process, and retain its stdout/stderr logs
with bounded journal size/retention (for systemd, `journalctl -u ncsync` and
host-configured `SystemMaxUse`/`MaxRetentionSec`). Docker's `local` log driver
above also bounds each container's logs.

A static systemd unit using the default profile can be installed as follows.
Replace the `ExecStart` profile arguments below with the corresponding profile
arguments when selecting minimal or max:

```ini
[Unit]
Description=ncsync mirror service
After=docker.service
Requires=docker.service
StartLimitIntervalSec=0

[Service]
Type=simple
ExecStart=/usr/local/sbin/ncsync-serve --memory=1g --memory-swap=1g --env NC_MEMORY_BUDGET=1GiB
Restart=on-failure
RestartSec=30s
TimeoutStopSec=45s
KillSignal=SIGTERM

[Install]
WantedBy=multi-user.target
```

The grace period is at least 30 seconds and failed-process retries are delayed
at least 30 seconds. This is a static recipe, not evidence of host boot or
systemd execution. The existing bounded in-process reopen waits and durable
recovery behavior still apply when a recognized storage-session failure occurs.

### Resource profiles

These are runnable Docker options for the launcher above. Run the selected
command under the systemd unit by putting the same options on `ExecStart`.
Container memory and application budgets are ceilings, not reservations or
measured operating envelopes. `--memory` and `--memory-swap` set the container
hard memory and swap ceilings; the application's `NC_MEMORY_BUDGET` is its
planning ceiling. Omitting `NC_MEMORY_BUDGET` always selects the 1 GiB default,
not unlimited or automatically expanded memory.

Default (1 GiB application budget and matching container hard limit; no CPU or
bandwidth ceiling):

```sh
sudo /usr/local/sbin/ncsync-serve --memory=1g --memory-swap=1g \
  --env NC_MEMORY_BUDGET=1GiB
```

Minimal (256 MiB application budget and matching hard limit, one CPU, 1 MiB/s
aggregate and 64 KiB/s audit application-byte limits). The container has no
extra memory headroom beyond its 256 MiB hard limit.

```sh
sudo /usr/local/sbin/ncsync-serve --memory=256m --memory-swap=256m --cpus=1 \
  --env NC_MEMORY_BUDGET=256MiB \
  --env NC_CPU_LIMIT=1 \
  --env NC_NETWORK_BANDWIDTH=1MiB/s \
  --env NC_AUDIT_BANDWIDTH=64KiB/s
```

Max (explicit 2 GiB application budget and matching hard limit; no CPU or
bandwidth ceilings):

```sh
sudo /usr/local/sbin/ncsync-serve --memory=2g --memory-swap=2g \
  --env NC_MEMORY_BUDGET=2GiB
```

The bandwidth values limit application bytes, not all wire traffic; strict
wire-rate shaping also requires host-level controls. These static recipe checks
do not demonstrate actual host boot or systemd behavior. They also make no R2
performance claim: useful scaling above 1 GiB remains unmeasured.

When a recognized storage-session failure occurs, `serve` cancels and joins
session workers and closes state and the volume lock. If close reports an error,
the process exits instead of reopening; its supervisor must restart it with a
delay. Otherwise it performs bounded reopen waits (at most five minutes between
attempts). A reopened session replays durable publication work before
synchronization resumes. Representative recovery cases are covered; behavior
for untested storage-fault combinations remains unverified. SIGINT and SIGTERM
also cancel network and transfer work, preserve verified durable checkpoints,
close state, and release the volume lock.

## Deletion, exclusions and transfers

`policy.delete_remote` defaults to `false`. When enabled, normal removal needs
two independent complete observations at least ten minutes apart and a 24-hour
grace. Suspected bulk loss extends the hold to 72 hours and requires a fresh full
enumeration at expiry. Restart or wall-clock uncertainty resets elapsed-time
proof. Until policy permits removal, `sync-once` reports the durable hold and
keeps the previously mirrored content.

Nextcloud end-to-end encrypted content is not decrypted. Encrypted files and
directories retain existing local bytes and keep reconciliation coverage
incomplete until a later complete observation shows the content is accessible.
Local-only and unknown descendants are never recursively removed.

Files are streamed with bounded memory and checked against size, framing and
supported source checksums; accepted files also receive a local SHA-256 digest.
Objects are capped at 4 GiB. Resume requires a known size, strong ETag and a
verified source/path/version-bound checkpoint. Other objects use a bounded
one-shot transfer with reduced assurance. Only the journaled publisher changes
mirror contents. Detected unrecoverable state blocks synchronization and requires
operator intervention; no supported automatic state rebuild or production repair
command is provided. Preserve the existing state and mirror when investigating.
If every state artifact disappears, that loss may be indistinguishable from first
use. Existing files without ownership evidence remain unproven and are not
deleted or adopted without verification.

## Docker and development integration

Run configuration validation with the official image:

```bash
docker run --rm --read-only --env-file .env \
  --mount type=bind,src="$(pwd)/ncsync.json",dst=/etc/ncsync/ncsync.json,readonly \
  ghcr.io/eastata/ncsync:latest check --config /etc/ncsync/ncsync.json
```

The repository Compose project builds local test images from the checkout for
isolated development and integration; it does not build the production image.
For production build details, see the [release workflow](.github/workflows/release.yml).
See the [functional test plan](openspec/specs/engineering/spec.md#functional-test-plan-and-evidence) for its current limitations.

## Settings and checks

Supported environment variables:

| Variable | Default | Description |
| --- | --- | --- |
| `NC_URL` | — | Required HTTPS Nextcloud base URL without userinfo, query or fragment. |
| `NC_ACCOUNT` | — | Required Nextcloud account name. |
| `NC_REMOTE_ROOT` | empty | Optional relative folder under the account. |
| `NC_SECRET_FILE` | — | Required absolute path to the protected app-password file. |
| `NC_STORAGE_ROOT` | — | Required existing absolute path to the allocated directory root. |
| `NC_DELETE_REMOTE` | `false` | Enable policy-confirmed local removal of remotely absent owned content. |
| `NC_MEMORY_BUDGET` | `1GiB` | Total planning budget; accepts bytes or `B`, `KiB`, `MiB`, `GiB`. Minimum 256 MiB. |
| `NC_GO_MEMORY_LIMIT` | derived | Optional lower Go soft memory limit. |
| `NC_CPU_LIMIT` | automatic | Optional positive allocation ceiling, including fractional CPU quotas. |
| `NC_WORKER_LIMIT` | automatic | Optional positive worker ceiling; automatic planning uses at most 32 workers. |
| `NC_HTTP_REQUEST_LIMIT` | automatic | Optional shared HTTP request ceiling. |
| `NC_TCP_CONNECTION_LIMIT` | automatic | Optional shared connecting/active/idle socket ceiling. |
| `NC_NETWORK_BANDWIDTH` | unlimited | Optional aggregate byte cap, e.g. `10MiB/s`. |
| `NC_AUDIT_BANDWIDTH` | unlimited | Optional content-audit sub-limit; also obeys the aggregate bandwidth cap. |

The equivalent JSON keys are `schema_version`, `source.{url,account,root,secret_file}`, `storage.root`, `policy.delete_remote`, and
`resources.{memory_budget,go_memory_limit,cpu_limit,worker_limit,http_request_limit,tcp_connection_limit,network_bandwidth,audit_bandwidth}`.
Unknown/duplicate JSON keys, unknown/duplicate `NC_*` overrides, plaintext
`NC_APP_PASSWORD`, and implicit `NC_ONCE` are rejected.

```bash
make check
```

This runs the pinned `golangci-lint`, `go vet`, race tests and workflow gate
tests using the Go version in `.go-version` and `go.mod` and Python 3.9+.

## Commit messages and releases

Use Conventional Commits:

`<type>[optional scope][!]: <description>`

Examples:

| Commit | Release |
| --- | --- |
| `feat(sync): add selective sync` | Minor |
| `fix(config): handle empty path` | Patch |
| `perf(sync): reduce memory usage` | Patch |
| `feat(api)!: remove the v1 endpoint` | Major |
| `docs: clarify setup instructions` | No release by default |
| `test: add sync regression coverage` | No release by default |
| `chore: update tooling` | No release by default |

For a breaking change, add `!` after the type (and optional scope), or include a `BREAKING CHANGE:` footer:

    feat(api): replace the sync endpoint

    BREAKING CHANGE: clients must use the new endpoint.

The release workflow analyzes commits since the previous release tag. Without a tag, it analyzes the commit history; at least one release-triggering commit is needed for an initial release.

## License

Copyright 2026 ncsync contributors. ncsync is licensed under the
[Apache License 2.0](LICENSE). Third-party license notices are included in the
image under `/licenses/ncsync`; see [third-party notices](third_party/README.md)
for standalone binaries and base-image licensing.
