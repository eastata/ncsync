---
layout: default
title: Synchronization behavior
permalink: /usage/behavior/
---

# Synchronization behavior

## A one-way mirror, not a backup

ncsync copies the selected Nextcloud folder to its local mirror. **It never
uploads local changes to Nextcloud.** A local edit, replacement, or deletion is
not a way to change the source; do not use the mirror as a second place to edit
files.

> **The mirror is not a historical backup.** It is neither versioned nor
> immutable. Changes, deletions, or corruption at the source can be reflected
> locally. Keep a separate, independent backup if you need to recover earlier
> versions or protect against source loss.
{: .callout-warning }

See the [Usage overview]({{ '/usage/' | relative_url }}) and
[operation and status]({{ '/usage/operations/' | relative_url }}) for related
guidance.

## How changes are found

ncsync polls Nextcloud and performs full enumerations to discover changes over
time. An incremental poll checks selected metadata and can skip unchanged
directories; a full enumeration traverses the remote tree without relying on
directory ETag pruning. Both kinds of work can be interrupted, retried, or
resumed. **Neither is a point-in-time snapshot:** files may change while a
listing is in progress, so a completed pass describes observations gathered
over time, not one atomic view of the server.

Optional Nextcloud Client Push can make discovery quicker. Its notifications
are coalesced change hints that request an ordinary synchronization pass—not a
durable, ordered record of every change. Push can disconnect, be unavailable, or
merge several changes into one hint. It never replaces polling or full
enumeration; those remain necessary to discover changes eventually.

Remote listings are streamed in bounded form and checked against the configured
server, DAV root, and expected paths/depth. A truncated, malformed, duplicate,
aliased, or out-of-scope response is not accepted as a complete listing. Entries
seen before a listing fails are only provisional observations; they cannot
prove that other entries are absent.

## Transfers and content assurance

When a file needs copying, ncsync streams it into private staging, checks
response framing and size, verifies supported server checksums, and computes a
local digest before publishing the file. If a transfer is interrupted, a saved
checkpoint may be resumed only when the size and strong ETag are known, the
checkpoint matches the source and path, and the server returns a valid range for
that same version. Otherwise ncsync safely starts over. A changed source,
missing or weak validator, rejected range, or insufficient checkpoint evidence
can mean bytes are transferred again; **zero retransmission is not promised**.

An ETag is a change validator, not a content checksum. Size and modification
time alone do not prove that bytes are identical. When reliable source
verification metadata is unavailable, content assurance is reduced; even a
matching digest cannot establish that Nextcloud's current bytes are historically
correct.

### Reconciliation is not a byte audit

Reconciliation observes remote names and metadata, schedules changed content,
and records whether work completed. That coverage is distinct from the two
separate content audits:

- A **local scrub** reads eligible owned local files and checks their bytes
  against the stored digest.
- A **remote byte audit** downloads eligible source files and checks their
  bytes against the stored digest. If it finds a mismatch, it requests repair
  through the normal validated transfer and publication path.

The local and remote audits have independent progress and coverage. Encrypted
files, files without a usable digest, inaccessible files, and failed reads or
requests may be counted as missed rather than verified. A completed
reconciliation does not mean either audit has checked every byte, and an audit
is not a point-in-time snapshot either.

## Ownership, unknown data, and encrypted scopes

An entry observed in Nextcloud is not automatically a locally owned file:
ownership is established when ncsync publishes content into its mirror.
Unknown files and local-only descendants are not adopted as source data or
recursively removed to make a directory match. In particular, deletion applies
only to entries ncsync owns; keep unrelated data outside the mirror allocation
and do not assume the mirror is a general-purpose local workspace.

ncsync does not decrypt encrypted Nextcloud scopes. It may observe that an
encrypted item or directory exists, but it cannot inspect its contents.
Incomplete, failed, excluded, encrypted, or inaccessible observations leave
coverage incomplete and cannot authorize absence or deletion. Previously
mirrored content under an inaccessible scope is retained. Excluding a scope
also prevents its absence from being treated as evidence.

## Deletion holds

**Removal from the local mirror because an item disappeared remotely is off by
default.** Enabling this policy never deletes anything from Nextcloud; it only
governs when an owned local copy may be removed. An item missing from one
completed observation is only a *pending absence candidate*, not a deletion
authorization. Removal requires all of the following:

1. Two independent, complete observations find the item absent, at least
   **10 minutes apart**.
2. The applicable hold has elapsed: **24 hours** for an ordinary candidate or
   **72 hours** when the observation indicates possible bulk loss.
3. A **fresh full scan started after that hold's deadline completes**, and the
   item is still absent.

That fresh post-expiry scan is required for **both** ordinary and bulk holds.
Merely reaching the deadline, scheduling a scan, or completing an older scan
does not satisfy it. Polls and full scans are still observations over time, not
server snapshots, so this policy reduces risk but cannot prove that the server's
view is semantically correct.

Bulk-loss protection is automatic. The current implementation classifies a
listing as bulk when there are more than 100 pending candidates, candidates
exceed 10% of owned entries, or the observed root is empty while owned entries
exist. These are implementation thresholds, not user settings.

If an item reappears, its absence evidence is cleared. A changed or excluded
scope, or an incomplete or inaccessible listing, cannot continue to confirm
absence. If the candidate no longer qualifies at the final check, its local
content is retained.

### Restarts, clocks, and waiting

Restarting the process resets the age and observation proof for pending
candidates and schedules a fresh full scan. Repeated short-lived `sync-once`
processes may therefore keep resetting the elapsed-time proof before a hold can
mature. A wall-clock change that differs from monotonic elapsed time by more
than two minutes also resets that proof and schedules fresh validation. Time
passing by itself is never enough to authorize deletion.

The status field `deletion_confirmations` counts pending absence candidates. It
does **not** count observations, deletions, approvals, or remaining hours. There
is no exact deletion ETA: independent observations, retries, exclusions,
process lifetime, and the required fresh full scan all affect when a candidate
could qualify.

For setup and policy details, see [configuration and resources]({{ '/usage/configuration/' | relative_url }}).
