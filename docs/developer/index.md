---
layout: default
title: Build an integration
permalink: /developer/
section: develop
---

# Build an integration

Use this guide when building a Home Assistant add-on, router app, or your own
supervisor around ncsync. You do **not** need to clone the repository, install
Go, or understand the contributor workflow to run the executable.

Integrate through the **CLI, configuration, and status JSON**. The private
socket, SQLite database, staging files, and internal Go packages are
implementation details, not a published SDK.

## Runtime and storage

- Production targets **Linux ARM64**. The official image is
  `ghcr.io/eastata/ncsync`; it runs `/ncsync` directly as `1000:1000` and has
  no shell.
- Provide one persistent, existing, dedicated POSIX/Linux storage directory.
  It must pass the enrollment capability probe. macOS-native runtime mutation
  is unsupported.
- Use **one writer** per allocation. Do not overlap writable allocations or
  run `sync-once` alongside `serve`. The same-root lock cannot detect all
  mount aliases, overlapping trees, or host-side changes.
- Provision host ownership before startup. Runtime does not chown host data.
  No privileged container, device control, or host lock mount is required.
- Provide configuration and a private regular app-password file, mounted
  read-only. Keep the container root filesystem read-only, drop capabilities,
  and enable no-new-privileges where supported.

For RouterOS or another appliance OS, verify that its container environment
provides these requirements; an ARM64 CPU by itself does not establish
compatibility. These docs do not include a packaged Home Assistant add-on.

The allocation contains:

```text
storage root/
  mirror/        downloaded files; expose to readers read-only
  control/       private state, staging, and recovery data
  .ncsync.lock   permanent writer-exclusion file
```

Grant readers access only to `mirror/`. A read-only mount does not bypass host
UID/GID permissions. Never expose `control/` as a public volume or integration
API. Directory identity is a logical boundary, not attestation of physical
storage or protection from hidden host-side changes.

## Provision and start

```text
Provision new storage and private configuration
  → check
  → enroll once
  → sync-once to verify remote access
  → serve under your supervisor
  → status for monitoring
```

The [installation guide]({{ '/usage/getting-started/' | relative_url }})
contains the complete Docker mounts and a systemd example. Reuse those
boundaries in your packaging rather than invoking a shell inside the image.
The [command reference]({{ '/usage/reference/' | relative_url }})
defines results and exit codes.

Enrollment is an explicit first-use action for empty storage. Do not run it on
every start. The first runtime command initializes state only when the enrolled
control namespace has no existing state artifacts.

`check` validates configuration, not connectivity. `check --readiness`
intentionally returns `3` after a verified enrollment and does not probe remote
credentials or repository recovery. Do not use it as a conventional container
health check.

## Supervise the process

Run `serve` continuously. It polls every minute and queues a full scan every
24 hours; optional Client Push accelerates discovery but does not replace
polling. Do not create a competing cron-based synchronization loop.

Your supervisor should:

1. Ensure the intended persistent storage is mounted before starting.
2. Send SIGTERM for a planned stop and allow **at least 30 seconds** to finish.
3. Wait **at least 30 seconds** before restarting a failed process.
4. Retain stdout/stderr with bounded log size and retention.
5. Preserve the same storage and source identity across restarts.

Cancellation returns `130`; account for this in planned-stop handling.
Recoverable dependency failures are retried inside `serve`, so do not restart
on every waiting/degraded status.

For recognized storage-session failures, ncsync stops session workers and closes
state and the lock before reopening with bounded waits, at most five minutes
between attempts. It replays durable publication work before resuming. If
closing fails, the process exits for delayed supervisor restart.

Unknown/corrupt state requires intervention, not a crash loop or automatic
re-enrollment. Preserve the allocation and follow
[state troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}#corrupt-unsupported-or-unexpected-state).
These mechanisms do not guarantee recovery from failed hardware or all storage
fault combinations.

## Build a useful status screen

Query `status` in the existing service container, or invoke it with the same
configuration and storage while stopped. Do not add a second service writer.
Use [Status JSON]({{ '/reference/status/' | relative_url }}) as the field reference.

Show separate indicators for:

- **Process:** running, stopped, or unavailable.
- **Synchronization:** working, waiting, current, or incomplete.
- **Content checks:** local scrub and remote-audit coverage, including missed
  counts and last-complete times.
- **Action needed:** a readable explanation of the bounded blocked reason.

A reachable local endpoint and exit `0` from `status` are not proof of remote
health. Preserve unfamiliar values as “unknown,” not “healthy.” Avoid promising
a deletion countdown or a point-in-time copy.

## Configure, update, and troubleshoot

Use the [configuration reference]({{ '/reference/configuration/' | relative_url }})
for defaults, environment overrides, and resource ceilings. Let users select a
source folder and manage credentials without exposing the password as an
environment variable. Configuration is loaded per command: restart to apply it.
Recreate containers after bind-mounted secret replacement to avoid stale inodes.

Pin and test a chosen image digest for your release. Check
[upstream releases](https://github.com/eastata/ncsync/releases) before updating.
The supported schema 9-to-10 update, clean-stop and whole-allocation backup
prerequisite, and downgrade limitation are documented in
[Update ncsync]({{ '/usage/operations/' | relative_url }}#schema-9-to-10).
Other stored-state formats are refused; never implement an “erase state and
retry” fallback.

Use [How synchronization works]({{ '/usage/behavior/' | relative_url }}) to
explain transfers, audits, and deletion to users. Start failure investigation
with [Troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}), not
direct database edits.

## Source and integration testing

For deeper investigation, use these focused repository entry points:

| Need | GitHub |
| --- | --- |
| Runtime composition, process recovery, status generation | [cmd/ncsync](https://github.com/eastata/ncsync/tree/main/cmd/ncsync) |
| Configuration validation | [internal/config](https://github.com/eastata/ncsync/tree/main/internal/config) |
| Storage identity and confinement | [internal/volume](https://github.com/eastata/ncsync/tree/main/internal/volume) |
| Disposable Nextcloud integration runner | [scripts/integration.sh](https://github.com/eastata/ncsync/blob/main/scripts/integration.sh) |
| Application checks and contributor prerequisites | [Makefile](https://github.com/eastata/ncsync/blob/main/Makefile) |
| Image packaging and licensing | [Dockerfile](https://github.com/eastata/ncsync/blob/main/Dockerfile), [third-party notices](https://github.com/eastata/ncsync/blob/main/third_party/README.md) |

The repository's Compose runner is disposable test tooling, not a production
deployment or persistent development server. Never give it production data or
credentials. Test your own host boot, reader permissions, shutdown, update, and
failure handling separately; an upstream test pass does not validate your app
or device.
