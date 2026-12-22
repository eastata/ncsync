---
layout: default
title: Status JSON
permalink: /reference/status/
section: reference
---

<style>
/* Keep long JSON field names readable in this page's four-column tables. */
main table.status-table td:first-child code {
  white-space: normal;
  overflow-wrap: anywhere;
}
</style>

# Status JSON

Use `ncsync status` to see what the service knows about synchronization and
content checks. For the Docker command and stopped-service instructions, see
[Check progress]({{ '/usage/operations/' | relative_url }}#check-progress).

A successful command means the status was read, not that every file is current.
Status is not a live snapshot of Nextcloud. Check synchronization and the two
content audits separately; they do different jobs.

The tables describe a **running service**. “Requires attention” does not always
mean an emergency: startup, large files, and temporary outages can take time.
Compare successive readings. On a narrow screen, scroll each table sideways to
see all columns.

## Service availability

These fields describe the status reading and whether the local service can
proceed. They do not guarantee that Nextcloud is reachable.

| Field | Description | Healthy | Requires attention |
| --- | --- | --- | --- |
| `generated_at` | When the response was generated. Some underlying state may have been collected earlier. | A recent response. | An old response may be cached; check your monitoring system. |
| `readiness` | Whether the local service can proceed. | `ready`: the local runtime can proceed. | `degraded` or `unavailable`: check reasons and logs. `unknown` can be normal during startup; investigate if it persists. |
{: .status-table aria-label="Service availability fields" }

## Normal synchronization and reconciliation (checks: ~1 min; full scan: ~24 h)
{: #normal-synchronization-and-reconciliation }

This finds remote changes and handles the resulting work to update the local
mirror. The service checks for ordinary changes about once a minute and
schedules a full-tree scan about every 24 hours. Optional push notifications
can request extra checks. A scan observes changes over time, not at one instant.

| Field | Description | Healthy | Requires attention |
| --- | --- | --- | --- |
| `progress` | Phase of normal sync. An audit may run even when sync is idle. | `working` or `idle`. `starting` is normal during startup. | `waiting`: check reasons and logs, especially if it persists. `not_running`: check whether the service is supposed to be running. |
| `retry_reason` | Broad category of a reported problem. | `none`: no problem is reported. | Other values, such as `authentication`, `storage_identity`, `storage_io`, `storage`, `canceled`, `unpublished_local_content`, `excluded_scope`, or `dependency_or_internal`: check the hint and logs. |
| `blocked_reason` | A suggested next check, not a full diagnosis. | `none`: no blocker hint is reported. | Another value points to what to check, such as credentials, storage, server reachability, local files that ncsync did not publish, or an encrypted scope that is not mirrored. Use logs for details; they name the paths, which status never does. |
| `reconciliation_coverage` | Whether the service is ready and knows of no saved sync work, deletion candidates, or excluded scopes. It does not mean every file has been byte-checked. | `current`: no such work or exclusions are reported. | `incomplete`: check readiness, saved work, deletion checks, and excluded scopes. It can be normal while work is underway. |
| `unresolved_durable_work` | Whether saved synchronization work remains. | `false`: no saved work is reported. | `true`: work remains. Normal during syncing; investigate if it persists without progress. |
| `sync_unconfirmed_seconds` | Seconds since the last recorded successful reconciliation pass. Not an audit timer or server-lag measurement. | A recent success, allowing for normal pass duration. | An unexpectedly increasing age, or `null` that persists. `null` means unknown, **not** zero. |
{: .status-table aria-label="Synchronization fields" }

### Reconciliation age (sync checks: ~1 min)
{: #reconciliation-age }

`sync_unconfirmed_seconds` is calculated when status is read. It is historical;
it does not prove that the server is reachable now. Sync checks do not
necessarily complete successfully every minute. A successful pass must finish
cleanly with no saved work or other durable blockers. A removal still inside
its deletion hold is not a blocker. Push notifications or audits alone do not
update it.

The value can be `null` before the first recorded success, when older state has
no record, when status is unavailable, or when the local clock or stored
timestamp is invalid. It can also briefly be `null` while a success is being
saved. Clock changes can make the age jump. If a storage error prevents trusting
the record, readiness can remain unavailable until a replacement storage
session is established; see
[recovery behavior]({{ '/usage/behavior/' | relative_url }}#recovering-a-blocked-publication).

Choose alert thresholds that allow for normal pass duration, planned outages,
and recovery. If the age keeps increasing unexpectedly, compare `readiness`,
`progress`, and `reconciliation_coverage`, then check recent logs.

## Content audits (checks: ~1 min; cycle target: ~30 days)
{: #content-audits }

The local and remote audits independently read eligible file contents and
compare them with saved digests. Each has a roughly **30-day target** after its
last successful cycle. The service checks for audit work about once a minute
and gives normal synchronization priority when admitting more audit work.
Cycles can take longer because of file sizes or other activity; the interval
is not a completion guarantee.

An audit can pause between files. A file already being checked is normally
allowed to finish, even across ordinary sync polls. A large remote file can
also delay synchronization while it uses a shared connection. See
[content checks]({{ '/usage/behavior/' | relative_url }}#content-checks).

### Local content audit (cycle target: ~30 days)
{: #local-content-audit }

The local scrub reads eligible files in the mirror and compares them with
their saved digests.

| Field | Description | Healthy | Requires attention |
| --- | --- | --- | --- |
| `local_scrub_coverage` | State of the local audit. | `current`. `pending` or `in_progress` can be normal; see [coverage values](#audit-coverage-values). | `incomplete` or `stale`; also investigate `pending` or `in_progress` if it persists unexpectedly. |
| `local_scrub_last_complete_unix_nano` | Time of the last successful local cycle, in Unix nanoseconds. | A completion within the target interval. | `0` means none recorded, which is normal before the first cycle. An old or future time warrants checking coverage and the clock. |
| `local_scrub_cycle_entries` | Entries processed in the current local cycle; not a percentage. | A changing count during work, or `0` between cycles. | No change for unexpectedly long periods may warrant checking activity and logs. Large files take time. |
| `local_scrub_cycle_missed` | Items missed or found mismatched in the current cycle. | `0`: none reported this cycle. | A nonzero count means some items need further checking or repair. |
| `local_scrub_last_missed` | Items from the last finished cycle that are still unverified. It falls as retries verify them. | `0`, though this also appears before a cycle finishes. | A nonzero count means those items could not be verified yet. They are retried about hourly, and the log names each path and reason. |
| `local_scrub_last_pass_unix_nano` | When the last full cycle finished, verified or not, in Unix nanoseconds. | A time within the target interval. | `0` means no cycle has finished yet. A recent time with a nonzero `local_scrub_last_missed` means the cycle ran and some items remain unverified. |
{: .status-table aria-label="Local content audit fields" }

### Remote content audit (cycle target: ~30 days)
{: #remote-content-audit }

The remote byte audit reads eligible files from Nextcloud and compares them
with saved digests. It runs independently of the local audit.

| Field | Description | Healthy | Requires attention |
| --- | --- | --- | --- |
| `remote_byte_audit_coverage` | State of the remote audit. | `current`. `pending` or `in_progress` can be normal; see [coverage values](#audit-coverage-values). | `incomplete` or `stale`; also investigate `pending` or `in_progress` if it persists unexpectedly. |
| `remote_byte_audit_last_complete_unix_nano` | Time of the last successful remote cycle, in Unix nanoseconds. | A completion within the target interval. | `0` means none recorded, which is normal before the first cycle. An old or future time warrants checking coverage and the clock. |
| `remote_byte_audit_cycle_entries` | Entries processed in the current remote cycle; not a percentage. | A changing count during work, or `0` between cycles. | No change for unexpectedly long periods may warrant checking activity and logs. Large files take time. |
| `remote_byte_audit_cycle_missed` | Items missed or found mismatched in the current cycle. | `0`: none reported this cycle. | A nonzero count means some items need further checking or repair. |
| `remote_byte_audit_last_missed` | Items from the last finished cycle that are still unverified. It falls as retries verify them. | `0`, though this also appears before a cycle finishes. | A nonzero count means those items could not be verified yet. They are retried about hourly, and the log names each path and reason. |
| `remote_byte_audit_last_pass_unix_nano` | When the last full cycle finished, verified or not, in Unix nanoseconds. | A time within the target interval. | `0` means no cycle has finished yet. A recent time with a nonzero `remote_byte_audit_last_missed` means the cycle ran and some items remain unverified. |
{: .status-table aria-label="Remote content audit fields" }

For both audits, entry counts are **not** bytes or percentages: they can
include entries that do not require a file-content read. A count can stay
unchanged while a large file is being read; it advances after the entry is
processed. Counts reset when a cycle finishes. A cycle with missed items does
not advance the last successful completion time until its unverified items are
verified, so the last missed count and last successful completion can refer to
different cycles. Files edited, renamed or deleted during a cycle are set aside
rather than counted as missed. After a cycle with unverified items, only those
items are read again, about hourly. That list is kept in memory, so after a
restart, or if more than 256 items failed, the whole cycle repeats.

Unix nanoseconds count billionths of a second since January 1, 1970 UTC. A
date converter that accepts Unix nanoseconds can make the completion time
easier to read.

### Audit coverage values

Both `local_scrub_coverage` and `remote_byte_audit_coverage` can report:

- `current`: a successful cycle was recorded within the last 30 days, with
  no known missed items.
- `pending`: no successful cycle has been recorded yet. Normal before the
  first cycle.
- `in_progress`: a cycle is underway, with no missed items reported in the
  current or last finished cycle. It can take time.
- `stale`: the last successful cycle is more than 30 days old and no cycle is
  currently reported in progress. It may be waiting for audit work to run.
- `incomplete`: the current or last finished cycle has missed items, or an audit
  timestamp is in the future. This can remain `incomplete` while another cycle
  is running.

Missed items can result from inaccessible or encrypted content, missing
digests, failed reads, or content mismatches. Mismatches queue repair through
normal sync. If missed counts or `incomplete` persist, check logs and
[troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}).
Even a successful audit cannot prove the source is historically correct.

### Combined content-audit status

This summarizes both audits and local readiness.

| Field | Description | Healthy | Requires attention |
| --- | --- | --- | --- |
| `content_audit_coverage` | Combined state of both content audits. | `current`: both audits are current and readiness is `ready`. | `pending`: both audits are pending; normal initially. `incomplete`: check individual audits and readiness. An audit in progress can make this incomplete without indicating a fault. |
{: .status-table aria-label="Combined content audit field" }

## Deletion and excluded-area safeguards

These fields identify work that may need checks or areas that cannot be fully
synced.

| Field | Description | Healthy | Requires attention |
| --- | --- | --- | --- |
| `deletion_confirmations` | Possible remote deletions awaiting safety checks. Not a count of deleted files, approvals, or hours remaining. | `0`: no candidates are awaiting checks. | A nonzero count means checks are pending; this can be normal while safeguards run. It also stays nonzero for a removal that is held back because the folder still holds content ncsync did not publish. Investigate if it persists unexpectedly. |
| `excluded_scopes` | Excluded areas of work, such as encrypted or inaccessible content. | `0`: no exclusions are reported. | A nonzero count means some work is excluded and reconciliation coverage is incomplete. |
{: .status-table aria-label="Deletion and excluded-area fields" }

Local deletion is off by default and has additional safeguards when enabled;
see [deletion safeguards]({{ '/usage/behavior/' | relative_url }}#deletion-safeguards).
Do not delete files or reset state just because a count is nonzero.

## Worker activity (stall threshold: over 2 min)
{: #worker-activity }

`workers` gives more detail about live service activity. A worker may be idle
between tasks. The list contains entries with `name`, `state`, and
`last_progress` fields:

| Field | Description | Healthy | Requires attention |
| --- | --- | --- | --- |
| `workers` | List of worker activity signals. | A live service reports worker entries. | `null` in offline status is normal; if the service should be running, check its availability. |
| `name` | Work type: `controller`, `scanner`, `transfer`, `publisher`, `auditor`, or `maintenance`. | The name identifies the worker; it is not a health value. | No action based on the name alone. |
| `state` | Current worker state. | `running`, `not_started`, or `stopped` can be normal. `waiting_external` can be a normal network, storage, resource, or retry wait. | `stalled`: a running worker has recorded no useful progress for over two minutes. Compare later readings and logs; it is not proof of a fault. Investigate prolonged unexpected waits. |
| `last_progress` | Time of the last recorded useful progress or worker state update. A zero timestamp means none has been recorded. | A time appropriate to the worker's activity. An idle worker need not update it. | An unexpectedly old time for active work warrants checking state and logs. |
{: .status-table aria-label="Worker entry fields" }

## Offline status and monitoring

When live status cannot be read, the command may inspect saved state instead.
In that case `progress` is `not_running` and `workers` is `null`. Offline
`readiness: "ready"` means saved local state was readable; it does not verify a
running service, network connection, or password. If saved state cannot be
read, the command can fail instead of returning JSON.

Use the CLI rather than the private local socket. For monitoring integrations,
pin and test the release you use, tolerate additional fields and unknown
values, and do not treat unknown or `null` values as an all-clear. There is no
separately versioned status API or documented compatibility guarantee.
