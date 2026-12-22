---
layout: default
title: Troubleshooting
permalink: /usage/troubleshooting/
section: run
---

# Troubleshooting

Start with [status and recent logs]({{ '/usage/operations/' | relative_url }}#check-progress).
Choose the symptom below, change one thing at a time, and check again.

> **Preserve your files and state.** Do not re-enroll an existing mirror,
> delete `control/` or `.ncsync.lock`, or apply broad `chmod`/`chown` changes
> to make an error disappear.
{: .callout-warning }

## The container will not start

- Check `sudo systemctl status ncsync --no-pager` and the service journal.
- A container-name conflict may mean an existing installation or manual
  container is already using `ncsync`. Inspect it; do not remove an unfamiliar
  container or start a second writer.
- Verify that Docker is running and that each bind-mount source exists.
  The installation requires Linux ARM64.
- If a log reports invalid configuration, use the
  [configuration reference]({{ '/reference/configuration/' | relative_url }}).
  Unknown fields and misspelled `NC_*` variables are errors.
- The production image has no shell. Use `/ncsync` directly with `docker exec`,
  not `sh`, `curl`, or `ping` inside it.

## Files do not appear or progress says waiting

1. Read `retry_reason`, `blocked_reason`, and recent logs. A quiet log alone
   does not mean the mirror is current. Existing warning suppression can also
   make logs quiet; missing warnings do not prove a binary mismatch, nil reads,
   or that no retry occurred.
2. From the **host**, check DNS, HTTPS connectivity, firewall/proxy rules, and
   Nextcloud availability. Host connectivity is useful evidence, not proof
   that the container has the same access.
3. Check that the configured account and folder are the intended ones, and
   that the account can read the folder.
4. After a temporary outage clears, let `serve` retry. It retains saved work.
5. If logs or status indicate publisher recovery, allow `serve` to join and
   close the blocked session, reopen it, and replay unfinished publication work.
   Do not delete or move staging artifacts or checkpoints. A pre-intent failure
   may redownload after reopening; an unfinished intent replays retained bytes.
   See [publication recovery and staging timestamps]({{ '/usage/behavior/' | relative_url }}#recovering-a-blocked-publication).

For persistent server failures, ask the Nextcloud administrator to inspect
account access and server availability. Do not change deletion policy to fix
an incomplete listing.

## Push reconnects or authentication warnings

After push authentication succeeds, it queues a coalesced ordinary-sync hint.
The hint does not interrupt or restart an active transfer, and missed hints do
not replace polling. Check normal synchronization progress in status rather
than treating push connection state as proof that a pass completed. See
[push behavior]({{ '/usage/behavior/' | relative_url }}#finding-changes).

## Authentication or password-file error

- Confirm that `source.secret_file` names the **container path** and that its
  read-only mount points to the intended host file.
- On the host, check that the file is regular, nonempty, readable by the
  service user, and private (`0600` in the installation recipe). Do not print it.
- Confirm that this is a valid Nextcloud **app password**, not the regular
  account password.
- If you replaced the host file, recreate the container so it opens the new
  file. Follow [Change the app password]({{ '/usage/operations/' | relative_url }}#change-the-app-password).

A successful `check` only validates settings; it does not authenticate.
`check --readiness` is also not a remote health test; see
[command results]({{ '/usage/reference/' | relative_url }}).

## Storage, permissions, file-size, lock, or disk-space error

1. Verify that the intended persistent disk is mounted and the container
   still uses the **same enrolled folder**. An empty replacement folder at
   the same path is not equivalent storage.
2. Check for duplicate service writers. Stop a confirmed duplicate cleanly;
   do not remove the permanent lock file.
3. Check that the service account has access and the filesystem is writable.
   Correct only a confirmed provisioning error, not unfamiliar ownership.
4. Check available bytes and inodes on the host:

   ```bash
   df -h /srv/ncsync-allocation
   df -i /srv/ncsync-allocation
   ```

5. If a log reports a file-size/extent, capacity, quota, permission, or I/O
   failure, check the filesystem's per-file limits, available capacity, quota,
   and process limits as applicable. Files above 4 GiB have no arbitrary
   application payload ceiling, but actual transfer constraints still apply;
   see [large-file behavior]({{ '/usage/behavior/' | relative_url }}#copying-files).
6. If storage is full, free known, unrelated data **outside** the allocation or
   expand storage. Do not delete mirror or control files to make room. Failed
   transfers do not publish partial replacements; saved work retries while
   previously published content is preserved.

If the same enrolled storage cannot be verified, stop the service and get help.
Do not enroll a replacement directory as a repair attempt.

## Sync-once exits 3

This means saved work, deletion holds, or a runtime failure remains. Read the
message and status to distinguish waiting work from a dependency failure.
It is not a request to reset state. `sync-once` does not wait for future
deletion deadlines or a complete content audit.

For continuous operation, use `serve` under the configured supervisor rather
than repeatedly running short-lived one-shot processes.

## Deleted files remain, or coverage stays incomplete

- Local removal after deletion in Nextcloud is off by default.
- When enabled, [deletion safeguards]({{ '/usage/behavior/' | relative_url }}#deletion-safeguards)
  deliberately retain files while checks and holds remain. Restarting can
  reset elapsed-time evidence.
- `deletion_confirmations` counts files waiting for deletion checks, not files
  already deleted or hours remaining.
- `excluded_scopes` can include encrypted content. ncsync does not decrypt
  Nextcloud end-to-end encrypted files. When that is all that remains, status
  shows `retry_reason` `excluded_scope`.
- `retry_reason` `unpublished_local_content` means a folder removed on the
  server still holds files that ncsync did not publish. The mirror is
  read-only, so something else wrote them, for example an application opened
  from the mirror that left a lock or temp file. The log names the folder and
  the files (search for "did not publish"). Remove or move them and the folder
  is removed on the next pass. If the paths change while the failure stays
  active, the log records the new set.
Do not force deletion or change policy just to clear a status count.

## Synchronization is current but audits are not

These are separate checks. Local scrub reads downloaded files; remote audit
downloads source content again. Audits yield to synchronization and may be
pending, incomplete, or stale. Inspect missed counts and last-complete times
in the [status reference]({{ '/reference/status/' | relative_url }}#content-audits).
Persistent missed work after dependencies recover needs investigation, not
manual edits to the mirror.

## Docker warns about memory limits

See [Check host memory-limit support]({{ '/usage/platforms/raspberry-pi/' | relative_url }}).
Do not remove limits or apply generic boot-argument changes to silence a warning.

## Corrupt, unsupported, or unexpected state

1. Stop the service gracefully and prevent other writers from using the
   allocation.
2. Preserve the whole allocation, including `mirror/`, private `control/`, and
   `.ncsync.lock`, plus configuration and logs. Keep private material private.
3. Do not delete, rename, or edit state, copy content into a replacement
   allocation as a recovery attempt, or run `enroll` again.
4. Ask the deployment/storage administrator for help and review the
   [release notes](https://github.com/eastata/ncsync/releases).

There is no supported automatic migration, rebuild, or production repair
command in the current implementation. A readable status response is not proof
that damaged state can be recovered. See [Get help]({{ '/usage/operations/' | relative_url }}#get-help)
for safe diagnostic information to share.
