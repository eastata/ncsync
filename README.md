# ncsync

ncsync is a one-way Nextcloud-to-local mirror for constrained devices and
low-bandwidth links. It never uploads local changes. Remote deletions are
disabled by default; when enabled, removal follows a persisted confirmation
policy. A mirror is not a versioned or immutable backup.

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
the configured source and volume. The first `sync-once` or `serve` initializes
state only when that enrolled control namespace has no existing state artifacts.
Existing repository generations migrate side-by-side before use.
`check --readiness` verifies only the mount and enrollment descriptor; it exits 3
because that read-only command does not probe remote credentials or repository
recovery. Use `sync-once` to exercise those runtime dependencies.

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
Production/device and target-filesystem acceptance also remain open.

## Configure and enroll

Configuration comes from built-in defaults, then a strict versioned JSON file,
then explicit `NC_*` environment overrides. Put the Nextcloud app password in a
private regular secret file; it is never accepted as a configuration value.
See [`.env.example`](.env.example) for the environment fields and
[`docs/architecture.md`](docs/architecture.md) for current runtime boundaries.

Before enrollment, the supervisor must independently verify and mount the
intended Linux filesystem. Configure `volume.root` to the filesystem-root mount
point, and provide the protected identity token derived from that mount's
`/proc/self/mountinfo` entry. The token binds device major/minor, mount root,
filesystem type and source. The runtime rejects bind-mounted subdirectories,
nested mounts, unsupported `openat2`/`statx` environments and mismatched
enrollment descriptors. Other operating systems support configuration checks
but fail closed for runtime mutation.

The supervisor must provision `/run/lock/ncsync` as service-owned mode `0700`
and share it across every writer that could access the filesystem. This lock
directory also hosts the private status socket while `serve` runs. Keep the
secret file and JSON configuration readable only by the service account.

```bash
go run ./cmd/ncsync check --config ncsync.json
go run ./cmd/ncsync enroll --config ncsync.json
go run ./cmd/ncsync check --readiness --config ncsync.json
go run ./cmd/ncsync sync-once --config ncsync.json
```

Run `serve` under a supervisor configured to stop/restart the process cleanly.
SIGINT and SIGTERM cancel network and transfer work, preserve verified durable
checkpoints, close state, and release the volume lock.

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
mirror contents. After an index rebuild, existing directories can be traversed
without being claimed, while an existing file is adopted only when its local
SHA-256 matches a freshly validated download; conflicting local data is retained.

## Migration and rollback

The former JSON-lines proof-of-concept state and direct-write engine are not
compatible with the guarded runtime. Do not point the new runtime at old state,
reuse old etags/partials as ownership proof, or run an old writer against the
new `mirror/` and `control/` layout. Start with a separately preserved, empty
service volume and enroll it. Keep the old deployment and its original data/state
untouched for rollback; rollback means restoring that preserved deployment and
storage, not switching writers on the new volume. The active SQLite repository
upgrades schemas v1–v6 through validated side-by-side generations to v7.

## Docker and development integration

Build the Linux image and run configuration validation:

```bash
docker buildx build --load -t ncsync:local .
docker run --rm --read-only --env-file .env \
  --mount type=bind,src="$(pwd)/ncsync.json",dst=/etc/ncsync/ncsync.json,readonly \
  ncsync:local check --config /etc/ncsync/ncsync.json
```

For runtime deployment, mount the independently verified service filesystem at
its configured root and mount the shared protected lock directory at
`/run/lock/ncsync`. Mount configuration and secret files read-only. The volume
identity must describe the mount visible in the runtime's mount namespace.

The repository Compose project is isolated and disposable. Run the real-service
checks with Docker Desktop:

```bash
./scripts/integration.sh stage-4.4
./scripts/integration.sh stage-4.6
./scripts/integration.sh stage-5.1
./scripts/integration.sh stage-5.2
./scripts/integration.sh stage-5.3
```

Stage 4.4 exercises real Nextcloud discovery, polling, full enumeration and
Client Push. Stage 4.6 drives a candidate engine and then the primary CLI through
real Nextcloud updates, type changes, rename/deletion holds, transfer
cancellation/resume after restart, and status. Stage 5.1 validates local
same-size/mtime damage, remote byte drift against the stored observation,
guarded repair and separate audit status. `make integration-smoke` aliases the
Stage 4.6 disposable run. Stage 5.2 checks aged owned-artifact reclamation,
checkpoint activity, recovery reserve and deletion-disabled mirror preservation.
Stage 5.3 runs the mixed-work outage/recovery soak under 256-MiB, 1-GiB and
2-GiB Linux memory limits.
See [`docs/integration.md`](docs/integration.md)
for stack boundaries and cleanup behavior. No production `.env` or data volume
is read by the test scripts.

## Settings and checks

Supported environment variables:

| Variable | Default | Description |
| --- | --- | --- |
| `NC_URL` | — | Required HTTPS Nextcloud base URL without userinfo, query or fragment. |
| `NC_ACCOUNT` | — | Required Nextcloud account name. |
| `NC_REMOTE_ROOT` | empty | Optional relative folder under the account. |
| `NC_SECRET_FILE` | — | Required absolute path to the protected app-password file. |
| `NC_VOLUME_ROOT` | — | Required absolute path to the filesystem-root mount point. |
| `NC_VOLUME_IDENTITY` | — | Required protected token for the independently verified mount. |
| `NC_DELETE_REMOTE` | `false` | Enable policy-confirmed local removal of remotely absent owned content. |
| `NC_MEMORY_BUDGET` | `1GiB` | Total planning budget; accepts bytes or `B`, `KiB`, `MiB`, `GiB`. Minimum 256 MiB. |
| `NC_GO_MEMORY_LIMIT` | derived | Optional lower Go soft memory limit. |
| `NC_CPU_LIMIT` | automatic | Optional positive allocation ceiling, including fractional CPU quotas. |
| `NC_WORKER_LIMIT` | automatic | Optional positive worker ceiling. |
| `NC_HTTP_REQUEST_LIMIT` | automatic | Optional shared HTTP request ceiling. |
| `NC_TCP_CONNECTION_LIMIT` | automatic | Optional shared connecting/active/idle socket ceiling. |
| `NC_NETWORK_BANDWIDTH` | unlimited | Optional aggregate byte cap, e.g. `10MiB/s`. |
| `NC_AUDIT_BANDWIDTH` | unlimited | Optional content-audit sub-limit; also obeys the aggregate bandwidth cap. |

The equivalent JSON keys are `schema_version`, `source.{url,account,root,secret_file}`, `volume.{root,identity}`, `policy.delete_remote`, and
`resources.{memory_budget,go_memory_limit,cpu_limit,worker_limit,http_request_limit,tcp_connection_limit,network_bandwidth,audit_bandwidth}`.
Unknown/duplicate JSON keys, unknown/duplicate `NC_*` overrides, plaintext
`NC_APP_PASSWORD`, and implicit `NC_ONCE` are rejected.

```bash
make check
```

This runs the pinned `golangci-lint`, `go vet` and race tests using the Go version
in `.go-version` and `go.mod`.
