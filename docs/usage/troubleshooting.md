---
layout: default
title: Troubleshooting
permalink: /usage/troubleshooting/
---

# Troubleshooting

Use the symptom to choose a safe check. Start with status and service logs;
change one thing at a time and check again. The mirror is one-way and is not a
historical backup. Preserve both published `mirror/` files and private
`control/` state while diagnosing. Do not reset or re-enroll, delete state,
manually edit control files, or apply broad `chmod`/`chown` changes.

## Start with status and logs

For a running Docker service, query the binary directly: the distroless
container has no shell.

```sh
docker exec ncsync /ncsync status --config /etc/ncsync/ncsync.json
docker logs --tail 100 ncsync
```

To follow new Docker log messages, use `docker logs --follow ncsync` and press
Ctrl-C when finished; this does not stop the service. For a systemd deployment:

```sh
journalctl -u ncsync -n 100 --no-pager
```

If the service is stopped, first ensure no other service writer is using the
allocation. Run `ncsync status` in a one-off container with the same storage,
configuration, and secret mounts and the same in-container paths as the service;
see the [offline status example]({{ '/usage/operations/' | relative_url }}).
This inspects saved local state and does not test the remote server or password.

Status returns JSON. `readiness: ready` or a healthy local socket does not prove
remote or repository health. `progress: waiting`, `retry_reason`, and
`blocked_reason` point to the affected area. `unresolved_durable_work: true`
means saved reconciliation work remains. `reconciliation_coverage` is separate
from `local_scrub_coverage` and `remote_byte_audit_coverage`: scrub checks
eligible local bytes, while remote audit downloads eligible source content.
Audit coverage can remain pending or incomplete even when reconciliation is
current. `excluded_scopes` indicates work, including encrypted scopes, that
could not be covered. `deletion_confirmations` counts pending absence
candidates—not deleted files, approvals, or a countdown. These fields are
diagnostic context, not instructions to remove or reset data. More field detail
is in [operation and status]({{ '/usage/operations/' | relative_url }}).

## `waiting`, degraded status, or repeated network/server failures

1. Check the recent Docker logs or systemd journal for repeated dependency or
   network failure messages and whether a recovery message appears. Logs use
   bounded failure classes; they may not include a detailed server response.
2. From the **host**, verify that the configured HTTPS server is reachable and
   that DNS, host networking, firewall rules, and any required proxy permit
   access. Compare the configured server URL and remote root with the intended
   Nextcloud instance. Do not try to run `ping`, `curl`, or a shell inside the
   ncsync container.
3. Query status again after a transient outage clears. `serve` retries eligible
   work and retains unfinished work. Expect progress to resume; a quiet period
   or a healthy status socket alone does not prove the remote content is
   current.

If host connectivity works but the same server failure persists, preserve the
logs and configuration (keep secret values private) and ask the server
administrator to check service availability and the account's access to the
configured folder. Do not change deletion policy to work around an incomplete
listing.

## `authentication` or secret-file errors

1. Check that `source.secret_file` in the configuration names the expected
   in-container path and that the container has a read-only mount from the
   intended host secret file at that exact path.
2. On the host, verify the secret is a nonempty regular file, readable by the
   service UID/GID, and not accessible to group or other users. Configuration
   and secret files should remain private. **Do not print, paste, or include
   the password in logs or support messages.**
3. Ask the Nextcloud administrator to confirm the account and app password are
   still valid and permitted to access the configured folder. If replacing a
   bind-mounted secret file, the running container may still have the old file
   inode; restart the service safely after confirming the replacement mount.
4. Check status and logs again. A corrected secret and successful server
   authentication should allow `serve` to retry; a revoked or invalid password
   will not be repaired by retries.

`check` only validates configuration and exits `0` when it is valid; it does
not read the remote secret or contact Nextcloud. A successful
`check --readiness` intentionally exits `3` after verifying storage identity
and enrollment only. It does not check remote credentials or repository
recovery.

## `storage_identity`, mount, permission, or capacity errors

1. Check that the configured `storage.root` and the container's storage bind
   mount still refer to the **same enrolled allocation** used by the service.
   Verify that the mount exists on the host and is available at the expected
   container path. A replacement, empty, or wrong host directory is not a
   valid substitute just because its path is the same.
2. Confirm there is only one writer for this allocation. Stop duplicate
   `serve` or `sync-once` processes and wait for the service to stop cleanly.
   Do not remove `.ncsync.lock`; it protects writer exclusion.
3. Check host-side ownership and access for the service account (the image
   defaults to UID/GID `1000:1000`) and whether the filesystem is mounted
   read-write. Do not fix an uncertain ownership problem with recursive or
   broad permission changes. Ask the storage administrator to verify the
   allocation and correct only a confirmed host-side provisioning error.
4. If writes fail or progress stops, check available bytes and inodes on the
   host allocation, for example:

   ```sh
   df -h /srv/ncsync-allocation
   df -i /srv/ncsync-allocation
   ```

   Expect adequate free space and inodes for incoming files and private work.
   If full, free capacity only from unrelated, known data outside the ncsync
   allocation, then allow the service to retry. Never delete files from
   `mirror/` or `control/` to make room.
5. Recheck status and logs after the mount or capacity issue is resolved.
   `storage_identity` suggests checking the configured root, enrollment, and
   writer lock. A storage I/O failure suggests access, capacity, or mount
   availability. If the same enrolled allocation cannot be verified, stop and
   get help rather than trying enrollment on another path.

## `sync-once` exit `3`, unresolved work, or incomplete coverage

`sync-once` exits `0` only when currently due durable reconciliation work is
clear and deletion holds are zero. It exits `3` when durable work remains,
deletion holds remain, or a runtime operation failed. The command advances
bounded work and does not wait for future holds or complete a full byte audit.
Check status and logs to distinguish a retryable dependency problem from work
that simply remains queued.

A nonzero `deletion_confirmations` value is a count of pending absence
candidates, not deleted files, approvals, or remaining hours. `excluded_scopes`
can include encrypted content that cannot be inspected. Neither count is a
reason to reset state, alter the mirror manually, or force a deletion. If the
count of unresolved work or missed audit items persists after dependencies
recover, keep the allocation intact and use the behavior guide to interpret
coverage.

## Docker memory-limit warning on a Raspberry Pi

Docker's requested memory setting and the application's planning budget are not
proof that the kernel enforces a container limit. Use the
[Raspberry Pi memory-limit diagnostic guide]({{
'/usage/platforms/raspberry-pi/' | relative_url }}) for read-only checks of
Docker warnings, active boot arguments, and the service's cgroup v1/v2
hierarchy. It explains when to stop for OS-specific guidance and why a generic
boot-argument change is not a safe fix.

## Corrupt, unsupported, or unexpected state

If status or logs report corrupt/unsupported repository state, a source or
storage identity mismatch, an unexpected existing allocation, or repeated
inspection failure:

1. Stop `serve` gracefully and prevent other processes from writing to the
   allocation. Do not keep restarting a failing service to see if state
   disappears.
2. Preserve the **whole allocation**, including `mirror/`, private `control/`,
   and `.ncsync.lock`; keep the original configuration and logs private. If
   advised by a storage specialist, make a consistent copy without changing
   the original.
3. Do not run `enroll`, delete or rename state files, recreate the control
   directory, or copy files into a replacement allocation as a recovery
   attempt. Enrollment is only for a deliberately provisioned empty volume;
   the current repository format has no automatic migration or rebuild.
4. Ask the operator responsible for the deployment or storage to review the
   preserved evidence and supported recovery options before restarting.

Unknown or corrupt state is intentionally not silently adopted or reset.
Readiness checks and a successful local status query are not proof that a
repository can recover or that the remote source is healthy. For setup and
mount safety, see [deployment and storage safety]({{
'/usage/deployment/' | relative_url }}).
