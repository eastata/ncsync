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
the configured source and storage root. The first `sync-once` or `serve` initializes
state only when that enrolled control namespace has no existing state artifacts.
Existing repository generations migrate side-by-side before use.
`check --readiness` is read-only and checks only the configured storage root and
enrollment; it exits 3 because it does not probe remote credentials or repository
recovery. Its scope and exit code do not vary by storage mode. Use `sync-once` to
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
It reports `storage_mode` and `storage_assurance` separately: directory storage
uses `directory_identity_only` and may still be ready/current under its contract.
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
[`docs/architecture.md`](docs/architecture.md) for current runtime boundaries.

Configuration uses schema version 2 and requires an explicit storage mode and
existing root. Dedicated storage settings:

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
    "mode": "dedicated",
    "root": "/srv/ncsync",
    "mount_identity": "<supervisor-generated-token>"
  }
}
```

Directory mode uses the same schema and source settings, with this storage
object instead:

```json
{
  "mode": "directory",
  "root": "/data"
}
```

Both modes support Linux enrollment, readiness checks, synchronization,
continuous service and status. Dedicated mode binds to an independently
provisioned filesystem-root mount and its protected mount token. The supervisor
must verify that mount before enrollment and provide the token derived from its
`/proc/self/mountinfo` entry; the token binds device major/minor, mount root,
filesystem type and source. Dedicated mode also requires a service-owned `0700`
`/run/lock/ncsync` mount shared by every writer that can access that filesystem.
The mount and lock directory must remain available for the service lifetime.

Directory mode binds to an existing persistent allocation as a logical identity
boundary. It does not attest physical backing or hidden host-side changes. Use
one service container, a persistent non-overlapping allocation and no other
writer. It needs no mount-identity token, device control, root runtime or host
lock mount; its permanent private `.ncsync.lock` excludes service writers in the
same allocation. Both modes require POSIX/Linux storage that passes the
enrollment capability probe; macOS-native runtime mutation is unsupported.

Provision the persistent tree for the container's service UID/GID (the image
defaults to `1000:1000`) before starting it; runtime never chowns host data. The
tree contains published `mirror/` and private `control/` state (directory mode
also has its permanent `.ncsync.lock` at the allocation root). Keep configuration
and secret files readable only by the service account. Provision the reader's
UID/GID (for example `10001:10001`) with host-side traversal/read access to
`mirror/` only; do not expose `control/`. For example, a directory-mode reader
can mount `/srv/ncsync-allocation/mirror` at `/data` with Docker's `readonly`
mount option.

Readiness is a scoped, read-only storage/enrollment check, not a remote or
repository health test. Enrollment is explicit and should use the same storage
mounts as the service. Example directory-mode enrollment (replace the image tag
as appropriate):

```bash
docker run --rm --user 1000:1000 --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --mount type=bind,src=/srv/ncsync-allocation,dst=/data \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  ncsync:local enroll --config /etc/ncsync/ncsync.json
```

Dedicated-mode enrollment uses the same read-only config/secret mounts and
security flags, with these storage mounts and a JSON root of `/srv/ncsync`
including its dedicated mount token:

```bash
docker run --rm --user 1000:1000 --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --mount type=bind,src=/srv/ncsync,dst=/srv/ncsync \
  --mount type=bind,src=/run/lock/ncsync,dst=/run/lock/ncsync \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  ncsync:local enroll --config /etc/ncsync/ncsync.json
```

Run the matching mode-specific command with `serve` instead of `enroll` under
the supervisor. Provision persistent storage for UID/GID `1000:1000` and grant a
content reader read/traverse access to `mirror/` only. For example, map
`/srv/ncsync-allocation/mirror` (directory mode) or `/srv/ncsync/mirror`
(dedicated) into the reader container read-only; never map private `control/`.
Status reports the mode and assurance separately: `dedicated_mount_verified` or
`directory_identity_only`.

Run `serve` under a supervisor configured to stop/restart the process cleanly:
send SIGTERM, allow at least 30 seconds for graceful shutdown, wait at least
30 seconds before retrying a failed process, and retain its stdout/stderr logs
with bounded journal size/retention (for systemd, `journalctl -u ncsync` and
host-configured `SystemMaxUse`/`MaxRetentionSec`). For example, install
`/usr/local/sbin/ncsync-serve` as an executable shell wrapper whose body is
`exec` followed by the matching mode-specific foreground `docker run` command
above with `serve` instead of `enroll`. A static unit can then use:

```ini
[Unit]
Description=ncsync mirror service
After=docker.service
Requires=docker.service
StartLimitIntervalSec=0

[Service]
Type=simple
ExecStart=/usr/local/sbin/ncsync-serve
Restart=on-failure
RestartSec=30s
TimeoutStopSec=45s
KillSignal=SIGTERM

[Install]
WantedBy=multi-user.target
```

Set mount dependencies and independent mount verification for dedicated mode;
a systemd mount dependency alone does not prove mount identity. This is a
statically reviewed configuration example, not evidence of boot testing.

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

## Migration and rollback

The former JSON-lines proof-of-concept state and direct-write engine are not
compatible with the guarded runtime. Do not point the new runtime at old state,
reuse old etags/partials as ownership proof, or run an old writer against the
new `mirror/` and `control/` layout. Start with a separately preserved, empty
service volume and enroll it. Keep the old deployment and its original data/state
untouched for rollback; rollback means restoring that preserved deployment and
storage, not switching writers on the new volume. The active SQLite repository
upgrades schemas v1–v6 through validated side-by-side generations to v7. The
mode-tagged volume descriptor rejects the previous descriptor format without
rewriting it; there is no in-place descriptor migration. Do not remove or replace
an existing descriptor to force enrollment—use a separately preserved, empty
service volume for a fresh enrollment.

## Docker and development integration

Build the Linux image and run configuration validation:

```bash
docker buildx build --load -t ncsync:local .
docker run --rm --read-only --env-file .env \
  --mount type=bind,src="$(pwd)/ncsync.json",dst=/etc/ncsync/ncsync.json,readonly \
  ncsync:local check --config /etc/ncsync/ncsync.json
```

For runtime deployment, use the separate dedicated and directory-mode examples
above. Dedicated requires the independently verified mount, its token and shared
protected lock directory; directory requires only its persistent allocated root
and does not mount `/run/lock/ncsync`. Mount configuration and secret files
read-only in either mode.

The repository Compose project is isolated and disposable. Run the real-service
checks with Docker Desktop:

```bash
./scripts/integration.sh stage-4.4
./scripts/integration.sh stage-4.6
./scripts/integration.sh stage-5.1
./scripts/integration.sh stage-5.2
./scripts/integration.sh stage-5.3
./scripts/integration.sh storage-modes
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
`storage-modes` builds and exercises the non-root Linux/arm64 production image
against real Nextcloud in directory mode, then runs the dedicated-mode CLI smoke
on the established tmpfs/lock fixture. It checks sync, update, status and
interrupted-download recovery after container recreation.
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
| `NC_STORAGE_MODE` | — | Required explicit mode: `dedicated` or `directory`. |
| `NC_STORAGE_ROOT` | — | Required existing absolute path to the dedicated mount root or allocated directory root. |
| `NC_STORAGE_MOUNT_IDENTITY` | — | Required dedicated-mode token for the independently verified mount; rejected in directory mode. |
| `NC_DELETE_REMOTE` | `false` | Enable policy-confirmed local removal of remotely absent owned content. |
| `NC_MEMORY_BUDGET` | `1GiB` | Total planning budget; accepts bytes or `B`, `KiB`, `MiB`, `GiB`. Minimum 256 MiB. |
| `NC_GO_MEMORY_LIMIT` | derived | Optional lower Go soft memory limit. |
| `NC_CPU_LIMIT` | automatic | Optional positive allocation ceiling, including fractional CPU quotas. |
| `NC_WORKER_LIMIT` | automatic | Optional positive worker ceiling. |
| `NC_HTTP_REQUEST_LIMIT` | automatic | Optional shared HTTP request ceiling. |
| `NC_TCP_CONNECTION_LIMIT` | automatic | Optional shared connecting/active/idle socket ceiling. |
| `NC_NETWORK_BANDWIDTH` | unlimited | Optional aggregate byte cap, e.g. `10MiB/s`. |
| `NC_AUDIT_BANDWIDTH` | unlimited | Optional content-audit sub-limit; also obeys the aggregate bandwidth cap. |

The equivalent JSON keys are `schema_version`, `source.{url,account,root,secret_file}`, `storage.{mode,root,mount_identity}`, `policy.delete_remote`, and
`resources.{memory_budget,go_memory_limit,cpu_limit,worker_limit,http_request_limit,tcp_connection_limit,network_bandwidth,audit_bandwidth}`.
Unknown/duplicate JSON keys, unknown/duplicate `NC_*` overrides, plaintext
`NC_APP_PASSWORD`, and implicit `NC_ONCE` are rejected.

```bash
make check
```

This runs the pinned `golangci-lint`, `go vet` and race tests using the Go version
in `.go-version` and `go.mod`.
