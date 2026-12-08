---
layout: default
title: Deployment and storage safety
permalink: /usage/deployment/
---

# Deployment and storage safety

This guide describes a single Linux ARM64 service container supervised by
systemd. Its launcher and resource-profile examples mirror the recipes in the
repository's root README. The README recipe tests assert example text; they do
not execute the host launcher or systemd unit. The separate Compose runner
exercises the container profiles, but not host boot or systemd. Production
support targets Linux ARM64, but a cross-build or a static recipe is not
evidence that a particular device, filesystem, host boot, or systemd setup has
been validated.

> **A mirror is not a backup.** It is not versioned or immutable. Arrange a
> separate historical backup if earlier versions must be recoverable.
{: .callout-warning }

## Image and storage allocation

Use the official production image, targeting Linux ARM64:

```sh
docker pull ghcr.io/eastata/ncsync:latest
```

The `latest` tag is mutable, and pulling does not update an already-running
container; recreate it under its supervisor to use a newly pulled image. The
image runs as UID/GID `1000:1000` and contains no shell: the container starts
`/ncsync` directly. Production needs one persistent service container, no
sidecars and no privileged mode.

Provision an existing, persistent, non-overlapping directory allocation for
UID/GID `1000:1000` before startup; ncsync does not chown host storage. Enroll
only a deliberately provisioned, empty allocation. Do not run `enroll` against
an existing mirror or previously enrolled volume. If the allocation is not
known to be empty, stop and investigate rather than trying to replace its
contents. Enroll the new allocation using the same storage and read-only
configuration and secret mounts used by the service:

```sh
docker run --rm --user 1000:1000 --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --mount type=bind,src=/srv/ncsync-allocation,dst=/data \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  ghcr.io/eastata/ncsync:latest enroll --config /etc/ncsync/ncsync.json
```

Use configuration with `storage.root` set to `/data` and the secret file set
to `/run/secrets/nextcloud-app-password`. Keep both host files private and
readable by the service account. Enrollment creates the published `mirror/`,
private `control/` state, and permanent `.ncsync.lock` in the allocation.
There must be only one service writer for this allocation; do not share it with
another writer. The lock excludes service writers using that allocation, but
does not prove that host-side changes or physical storage are safe.

The storage must be POSIX/Linux storage that passes the enrollment capability
probe. Runtime mutation on macOS-native storage is unsupported. Host backing,
filesystem behavior, hidden host-side writes, and device durability remain
outside the container's protection. Do not treat a successful readiness check
as a remote-credential or repository-recovery check.

If another container or process needs content, grant its account host-side
traversal/read access to **only** `mirror/`. For example, mount
`/srv/ncsync-allocation/mirror` at its `/data` using a read-only mount. Never
publish or mount private `control/` for a reader.

## Hardened launcher

Install this executable host wrapper as `/usr/local/sbin/ncsync-serve`. It
accepts Docker run options for the selected profile before the image command.
The root filesystem is read-only; all capabilities are dropped and
no-new-privileges is enabled. Configuration and secret mounts are read-only.
The container runs the binary directly, with no runtime shell.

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

The Docker `local` log driver rotates at 10 MiB across at most three files per
container. Run the launcher under a supervisor that sends SIGTERM, allows at
least 30 seconds for graceful shutdown, and waits at least 30 seconds before
retrying a failed process. The launcher gives Docker 45 seconds to stop the
container.

For systemd, also bound journal storage in the host's journald configuration
using `SystemMaxUse` and `MaxRetentionSec`; inspect service output with
`journalctl -u ncsync`. These host-wide journald settings are not established
by the unit below, so set and verify them on the host. The Docker log bound and
journal bound serve different layers.

## systemd service

For example, save the following as `/etc/systemd/system/ncsync.service`. This
uses the default profile; replace the `ExecStart` arguments with the chosen
profile options in the next section.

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

`RestartSec=30s` delays a failed-process retry by 30 seconds. The systemd stop
timeout is 45 seconds, while the service receives SIGTERM and has at least 30
seconds for graceful shutdown. This static recipe and the documentation's
static checks do not demonstrate actual host boot or systemd behavior.

When a recognized storage-session failure occurs, `serve` cancels and joins
session workers, then closes state and the volume lock. It uses bounded reopen
waits (at most five minutes between attempts); a reopened session replays
durable publication work before synchronization resumes. If closing reports
an error, the process exits for the supervisor to restart after its delay.
Untested storage-fault combinations remain unverified.

## Resource profiles

These profile commands pass Docker options through the launcher. To run one
under systemd, put the same options on `ExecStart`. Container limits are hard
limits: `--memory` limits non-swap memory. `--memory-swap` sets the combined
memory-plus-swap limit, not a separate swap ceiling; when it equals `--memory`,
the container has no swap access. Thus each equal-value profile below limits
memory to its stated amount and allows no swap. `--cpus` sets a CPU quota.
`NC_MEMORY_BUDGET` is the application's planning ceiling, not a reservation or
a host-enforced limit; `NC_CPU_LIMIT` sizes application concurrency and does not
throttle CPU use. The Go memory limit is a soft garbage-collection pressure
target, not a hard RSS limit. Omitting `NC_MEMORY_BUDGET` always selects the
1 GiB default, not unlimited or automatically expanded memory.

### Default (1 GiB)

The default profile sets a 1 GiB application budget and matching container
hard limit, with no CPU or bandwidth ceiling:

```sh
sudo /usr/local/sbin/ncsync-serve --memory=1g --memory-swap=1g \
  --env NC_MEMORY_BUDGET=1GiB
```

### Minimal (256 MiB)

The minimal profile sets a 256 MiB application budget and matching hard limit,
one CPU, a 1 MiB/s aggregate application-byte limit, and a 64 KiB/s audit
application-byte limit. The container has no extra memory headroom beyond its
256 MiB hard limit:

```sh
sudo /usr/local/sbin/ncsync-serve --memory=256m --memory-swap=256m --cpus=1 \
  --env NC_MEMORY_BUDGET=256MiB \
  --env NC_CPU_LIMIT=1 \
  --env NC_NETWORK_BANDWIDTH=1MiB/s \
  --env NC_AUDIT_BANDWIDTH=64KiB/s
```

### Max (explicit 2 GiB)

This example explicitly raises the application planning budget and matching
container hard limit to 2 GiB; it sets no CPU or bandwidth ceiling:

```sh
sudo /usr/local/sbin/ncsync-serve --memory=2g --memory-swap=2g \
  --env NC_MEMORY_BUDGET=2GiB
```

The bandwidth values limit application bytes, not all wire traffic; strict
wire-rate shaping also requires host-level controls for protocol overhead,
retransmissions, and other host traffic. These profiles are targets, not
measured device envelopes. Useful scaling above 1 GiB remains unmeasured, and
these examples make no performance claim.

Continue to [operation and status]({{ '/usage/operations/' | relative_url }})
and [troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}).
