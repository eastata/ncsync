---
layout: default
title: How synchronization works
permalink: /usage/behavior/
section: develop
---

# How synchronization works

ncsync maintains a **one-way mirror** of selected Nextcloud content. It never
uploads local edits. Treat downloaded files as read-only: local changes are
not a way to update the source and may be repaired by later synchronization.

A mirror is neither versioned nor immutable. Source changes or corruption can
reach the local copy; keep a separate historical backup if you need recovery
of older versions.

## From Nextcloud to local files

```text
Nextcloud listings → saved synchronization work
  → verified download in private staging
  → journaled publication into mirror/

Local scrub / remote byte audit → repair through the same download path
```

### Finding changes

`serve` polls every minute and queues a full enumeration every 24 hours.
Incremental polls may skip directories with unchanged metadata; a full
enumeration traverses the remote tree without that shortcut.

Optional Nextcloud Client Push sends hints to request an ordinary pass. Hints
can merge or disappear during outages; push does not replace polling.
Authentication after a push reconnect also queues only an ordinary-sync hint:
it does not restart or interrupt a transfer already in progress.

Listings are checked for expected paths, depth, and scope. Malformed,
truncated, duplicate, aliased, or out-of-scope responses cannot establish a
complete listing or prove that files are missing.

Scans observe changes **over time**, not an atomic server snapshot. Files can
change during a pass.

### Copying files

Downloads stream into private staging with bounded memory. ncsync checks size,
response framing, and supported server checksums, and computes a local SHA-256
digest before publication. There is no arbitrary 4-GiB application payload
ceiling: larger files are eligible, subject to signed 64-bit protocol sizes,
process and filesystem limits (including per-file limits), available capacity,
quotas, and permissions. These constraints vary; eligibility is not a guarantee
that a particular device can store or transfer a file. See
[storage troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}#storage-permissions-file-size-lock-or-disk-space-error)
for local failures.

Interrupted downloads can resume only when the original observation had a known
size and strong ETag, the original response's ETag exactly matched it, a durable
verified prefix matches the source/path/version checkpoint, and the server
returns a valid matching range response. Otherwise, the transfer safely starts
again from zero; bytes may be downloaded again. ETags are change validators,
not checksums; when reliable source verification metadata is unavailable,
assurance is reduced.

Only the journaled publisher changes mirror contents. Saved publication work
is replayed during recovery before normal synchronization resumes. A failed
download does not publish a partial replacement; saved work is retried and
previously published content is preserved.

### Recovering a blocked publication

When a publication error requires replay, that engine stops accepting further
publication work. `serve` stops dispatching the current pass, cancels and joins
its workers, checked-closes the storage session, then reopens it and replays
durable unfinished publication intents before synchronization resumes. It does
not repeatedly transfer against the same blocked engine.

If failure happened before a durable publication intent was created, the
replacement session may safely download the file again. If an unfinished
intent exists, recovery replays its retained staged bytes instead. A closed
staging artifact or checkpoint may remain; its presence is not evidence that a
transfer is active or complete. Staging-file modification time is not transfer
creation or completion time: writes and resume-tail truncation can change it,
and publication applies the remote modification time to the mirror destination
before recording completion. See [status recovery semantics]({{ '/reference/status/' | relative_url }}#reconciliation-age)
and [troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}#files-do-not-appear-or-progress-says-waiting).

Existing component/level warning suppression can make logs quiet. A quiet log
does not establish a binary mismatch, a nil read, or that a retry did not
occur; use status and the recovery behavior above rather than inferring those
facts from missing warnings.

## Content checks

Reconciliation tracks remote names, metadata, and saved synchronization work.
It is separate from two independent byte-checking cycles:

- **Local scrub** reads eligible owned local files and compares them with
  stored digests.
- **Remote byte audit** downloads eligible source files and compares their
  bytes with stored digests.

Detected missing/damaged local content or remote byte drift queues repair
through the normal validated transfer path. During `serve`, reconciliation
pauses admission of another audit file; it does not cancel a file already
admitted. That file can finish across routine polls, and audits continue on
later ticks within their existing per-tick budget. In particular, an admitted
remote audit may hold the only request/connection slot while reading a file,
delaying reconciliation until that file completes. There is no guaranteed time
bound for that delay. Shutdown and storage-session recovery still cancel and
join audit workers.

Audits resume from durable per-item cursors and yield to useful synchronization
work at file boundaries.

Files that change while a pass runs are normal. If an audit fails on a file
that was edited, renamed or deleted after the audit read its entry, the file is
set aside: it is not counted as missed and no repair is queued. The validated
download that delivers new content verifies it, and the next pass checks it
again. The remote audit confirms a change by asking the server about that one
file. A failure the server does not explain still counts. Each failed or
set-aside file is logged with its path and reason.

After a pass with unverified items, only those items are read again, about
hourly, instead of the whole mirror. The list is kept in memory, so after a
restart, or if more than 256 items failed, the whole pass repeats.

Encrypted/inaccessible content, missing digests, or failed reads can leave
coverage incomplete. A successful reconciliation or `sync-once` does not mean
either audit checked every byte. Even a matching digest cannot prove the
source is historically correct. See the
[audit status fields]({{ '/reference/status/' | relative_url }}#content-audits).

## Ownership and encrypted content

ncsync establishes ownership when it publishes content. Unknown files and
local-only descendants are not automatically adopted or recursively removed.
Keep unrelated data outside the allocation.

Nextcloud end-to-end encrypted content is not decrypted. Existing local bytes
under inaccessible scopes are retained; encrypted, excluded, incomplete, or
failed observations cannot authorize deletion.

## Deletion safeguards

Removal of local copies after remote deletion is **off by default**. To opt in,
use [`policy.delete_remote`]({{ '/reference/configuration/' | relative_url }}#local-deletion-policy).
Despite the setting's name, ncsync never deletes source files from Nextcloud.
With the setting off, files removed on the server are kept locally on purpose.

With the setting on, the goal is that once changes on the server stop, the
local mirror becomes a copy of the server. That holds for every kind of
server-side change, in any order and at any depth: deleting a file or a whole
folder tree, moving or renaming a file or folder, recreating a folder, and
replacing a folder with a file or a file with a folder. Each local copy that
ncsync published and that no longer exists on the server is removed once the
safeguards below are met. Removal normally takes a little over 10 minutes. A held
removal does not interrupt other synchronization.

For an owned local file to be removed:

1. Two independent complete observations must find it absent, at least
   **10 minutes apart**. For a file in a subfolder, these are complete listings
   of that subfolder; listing its parent folders again does not discard them
   while the subfolder is unchanged.
2. A **10-minute hold** must elapse, extended to **72 hours** for suspected bulk
   loss: more than 100 pending removals, more than one pending removal covering
   over 10% of the mirror, or an empty server root.
3. A listing **started after the hold deadline** must still find it absent. For
   an ordinary hold this re-lists only the folder that showed it missing; a bulk
   hold requires a fresh full scan.

An incomplete or inaccessible listing cannot confirm absence. If content
reappears, the absence evidence is cleared. So is evidence about a folder that
was missing from its parent's listing, or that was recreated as a new folder,
once the folder is listed again.

Only unresolved work that can affect a file holds back its removal: work for
that file, below it, or for a folder above it. Unrelated work does not. For
example, an encrypted folder elsewhere on the server, a file still being
downloaded elsewhere, or a file that disappeared before it could be downloaded
never keeps other removed files. When a folder is replaced by a file, the files
ncsync published inside the old folder are removed first, after the same
safeguards, and the replacing file is published once the folder is empty.

What is never removed:

- Content ncsync did not publish. The mirror is read-only, so such content is a
  fault. Local-only unknown descendants are not recursively removed. A folder
  that still holds such content stays, and its confirmed removal remains
  pending, so `deletion_confirmations` stays above `0` and reconciliation
  coverage stays incomplete. Status reports `retry_reason`
  `unpublished_local_content`, and the log names the folder and the files.
  Other removals continue. The folder is removed once the content is gone.
- A folder that already existed locally before ncsync used it. Its presence
  does not establish ownership. Files ncsync published inside it are removed,
  but the empty folder remains.
- Content inside encrypted or inaccessible scopes, which is retained while the
  scope is excluded. If the server deletes such a scope, what ncsync published
  there is removed like any other deleted content.

Restarting resets elapsed-time/observation proof and schedules a fresh full
scan. Significant wall-clock uncertainty also resets proof. Repeated
short-lived `sync-once` processes can therefore prevent holds from maturing.
Time passing alone never authorizes removal. A folder that the server keeps
refusing to list also keeps removals above it unconfirmed, and can delay fresh
full scans, until the server can list it again.

`deletion_confirmations` counts pending absence candidates, not observations,
approvals, deletions, or remaining hours. There is no exact deletion ETA.
This policy reduces risk but cannot establish that the server's view is
semantically correct.

For implementation thresholds and ordering details, inspect
[reconciliation](https://github.com/eastata/ncsync/tree/main/internal/reconcile)
and [publication](https://github.com/eastata/ncsync/tree/main/internal/publisher).

## Recovery limits

Unfinished work survives clean restarts. That is not a guarantee against failed
hardware, corrupt state, or every filesystem fault. The current implementation
has no supported automatic state migration, rebuild, or production repair
command.

If all state artifacts disappear, loss may be indistinguishable from first
use; existing files without ownership evidence remain unproven. Never delete
state to repair synchronization. Follow
[state troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}#corrupt-unsupported-or-unexpected-state)
and preserve the allocation.
