---
layout: default
title: Everyday tasks
permalink: /usage/operations/
section: run
---

# Everyday tasks

These commands match the [Docker + systemd installation]({{ '/usage/getting-started/' | relative_url }}).
Run them **on the Linux device**. If an app manages ncsync for you, use that
app's controls instead of starting another service.

## Check progress

```bash
sudo docker exec ncsync /ncsync status --config /etc/ncsync/ncsync.json
```

The command prints JSON. Read these fields first:

| Field | What to look for |
| --- | --- |
| `readiness` | `ready` means the local runtime can proceed. It is not proof that Nextcloud is reachable. |
| `progress` | `working` or `idle` can be normal. `waiting` means check the reason and recent logs. |
| `reconciliation_coverage` | `current` means no saved synchronization work, deletion checks, or excluded scopes remain. |
| `blocked_reason` | A hint about what to check if work cannot proceed. |

After a large first download, allow time for work to finish. Content audits
have their own progress; synchronization being current does not mean every
byte has been audited. See the [status reference]({{ '/reference/status/' | relative_url }})
for all fields and an example. In particular, `sync_unconfirmed_seconds` is
the nullable age of the last durable successful reconciliation, not an audit
age or a live reachability check; its unknown and outage behavior is described
there.

For recent logs:

```bash
sudo journalctl -u ncsync -n 100 --no-pager
```

To follow new messages, use `sudo journalctl -u ncsync -f`.
Press Ctrl-C to stop following logs; this does not stop ncsync.

If the service is stopped, inspect saved state with:

```bash
sudo /usr/local/sbin/ncsync-container status
```

Run the launcher only after the service and its container have stopped.
Offline status says `progress: "not_running"` and does not test the server.

## Use downloaded files

Files are under `/srv/ncsync-allocation/mirror` on the host. Do not use the
mirror as a second place to edit files.

For another container, give its account read/traverse access to **only**
`mirror/`, then bind-mount that folder read-only. For example, the Docker mount
option for the reader is:

```text
--mount type=bind,src=/srv/ncsync-allocation/mirror,dst=/data,readonly
```

This is an option for the **reader's** container, not a command to run by
itself. Host permissions still apply: the installation deliberately makes the
parent folder private. Ask the host administrator to grant the reader's
specific UID/GID narrowly scoped traversal/read access. A read-only mount does
not grant that access automatically. Do not make the whole allocation public,
apply broad recursive permission changes, or expose private `control/`.

## Stop, start, or restart

Stop:

```bash
sudo systemctl stop ncsync
```

Start:

```bash
sudo systemctl start ncsync
```

Restart:

```bash
sudo systemctl restart ncsync
```

Choose the command you need. A clean stop preserves unfinished work for the
next start. Do not start a separate `sync-once` while the service is running.

## Update ncsync

1. Read the [release notes](https://github.com/eastata/ncsync/releases).
   Confirm that the image supports your configuration and stored-state format.
   This release supports only the narrow automatic schema 9-to-10 upgrade
   described below; other stored-state formats are refused.
2. Pull the image while the current service is still running:

   ```bash
   sudo docker pull ghcr.io/eastata/ncsync:latest
   ```

3. Stop ncsync cleanly through its supervisor:

   ```bash
   sudo systemctl stop ncsync
   ```

   Wait for the container to disappear and confirm that no other writer is
   using the allocation.
4. With ncsync stopped, complete the
   [whole-allocation backup prerequisite](#schema-9-to-10) below. Do not run a
   writable command with the new image before the backup is complete.
5. Start the new container through its supervisor:

   ```bash
   sudo systemctl start ncsync
   ```

6. Check progress and logs using the commands above.

Pulling alone does not update a running container. The `latest` tag can change;
for controlled deployments, use the same tested image digest in the launcher
for setup, service, and inspection commands. Do not assume an older image can
read state written by a newer one.

### Local state size

`control/index.sqlite` keeps only the state ncsync needs to finish
synchronizing, not a history of past passes. Earlier releases kept every
listing. After updating, background maintenance removes that history, and the
file then shrinks gradually, by up to about 7 MiB an hour. No action is needed;
do not edit or delete the file.

### Schema 9 to 10

The first writable startup of this release upgrades a valid schema 9 index to
schema 10 in one transaction. No records are rebuilt or discarded. Inspection
commands remain read-only and do not upgrade the index. After the clean stop
in step 3 and **before the first writable startup** in step 5, make a private,
coherent backup of the **entire allocation**
(including `control/`, metadata and ownership), not just `mirror/`. Keep that
backup separate and protected; it may contain sensitive state.

If you must return to an older release, stop ncsync and restore the whole
pre-upgrade allocation backup. Restoring it also discards synchronization
progress made after that backup. Do not downgrade by editing SQLite, deleting
state, or re-enrolling the allocation. No downgrade from an upgraded index is
supported.

## Change the app password

1. Create a replacement app password in Nextcloud. Keep the old one valid
   until you verify the replacement, where possible.
2. Stop ncsync with `sudo systemctl stop ncsync` and wait for its container to
   disappear. Confirm no other writer is using the allocation.
3. Have the administrator replace `/etc/ncsync/nextcloud-app-password` using a
   private file-editing method. Enter the password privately, never as a shell
   argument or in configuration JSON. Keep the file regular, nonempty, owned by
   `1000:1000`, with mode `0600`. Never print it to check it.
4. Start ncsync, then check status and logs for successful access to Nextcloud.
5. Revoke the old app password after confirming that the replacement works.

Recreating the container matters: a running bind mount may still refer to the
old file even after the host file has been replaced.

## Change settings

Stop the service, edit `/etc/ncsync/ncsync.json`, and validate it:

```bash
sudo /usr/local/sbin/ncsync-container check
```

If validation succeeds, start the service and inspect status. The
[configuration reference]({{ '/reference/configuration/' | relative_url }})
explains bandwidth and memory settings. Changing JSON does not change Docker's
hard limits in the launcher.

Changing the source account, folder, or storage root is **not** a routine
setting change: enrollment binds that identity. Do not re-enroll or reset an
existing allocation to bypass an identity error. Preserve it and plan a
separate installation with new storage if you need a different source.

## Get help

Start with [Troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}).
For a [GitHub issue](https://github.com/eastata/ncsync/issues), include:

- Your host OS, CPU architecture, installation method, and image tag/digest.
- What you expected, what happened, and when progress last worked.
- Relevant status output and recent logs, reviewed for private information.

Never attach the password file, credentials, private `control/` contents, or
an unreviewed diagnostic archive.
