---
layout: default
title: Status JSON
permalink: /reference/status/
section: reference
---

# Status JSON

Use `ncsync status` to read local operational state. See
[Check progress]({{ '/usage/operations/' | relative_url }}#check-progress)
for Docker and stopped-service commands.

The response is bounded JSON, not a point-in-time view of Nextcloud. Exit `0`
means the status query succeeded. It does not mean every file is current.

## Example

This **illustrative subset** shows a live service with no pending
synchronization work, while its independent byte checks are still pending:

```json
{
  "readiness": "ready",
  "progress": "idle",
  "retry_reason": "none",
  "blocked_reason": "none",
  "reconciliation_coverage": "current",
  "sync_unconfirmed_seconds": 300,
  "content_audit_coverage": "pending",
  "local_scrub_coverage": "pending",
  "remote_byte_audit_coverage": "pending",
  "unresolved_durable_work": false,
  "deletion_confirmations": 0,
  "excluded_scopes": 0
}
```
{: .no-copy }

Do not turn this into a single unconditional “healthy” indicator. Report process
availability, synchronization progress, and content-audit coverage separately.

## Runtime and synchronization

| Field | Meaning |
| --- | --- |
| `generated_at` | Timestamp for the status snapshot. Compare with observation time when displaying cached information. |
| `readiness` | Local ability to proceed: `ready`, `degraded`, `unavailable`, or `unknown`. Not a remote-credential or recovery test. A session whose recovery invalidated readiness remains unavailable with incomplete reconciliation coverage until a trustworthy replacement session is established; see [recovery behavior]({{ '/usage/behavior/' | relative_url }}#recovering-a-blocked-publication). |
| `progress` | Current phase, such as `starting`, `working`, `idle`, or `waiting`. Offline inspection uses `not_running`. |
| `retry_reason` | Finite failure category; `none` when no such reason is reported. |
| `blocked_reason` | Bounded next-check hint, such as `verify_secret_file_and_server_account_permissions` or `verify_storage_access_capacity_and_mount_state`. |
| `reconciliation_coverage` | `current` only when readiness is ready and there is no saved work, pending absence candidate, or excluded scope; otherwise `incomplete`. |
| `sync_unconfirmed_seconds` | Nullable whole seconds since the last durably recorded successful reconciliation pass. `null` means the age is unknown, not zero. |
| `unresolved_durable_work` | Whether saved synchronization work remains. |
| `deletion_confirmations` | Count of files waiting for absence/deletion checks. Not deleted files, approvals, observation count, or hours remaining. |
| `excluded_scopes` | Count of excluded work, including encrypted content that cannot be inspected. A nonzero count leaves synchronization coverage incomplete. |

Blocked hints and failure categories do not contain arbitrary paths or server
error text. Use recent logs and [Troubleshooting]({{ '/usage/troubleshooting/' | relative_url }})
to narrow the cause. Do not reset state or delete content based on a count.

### Reconciliation age

**Time without confirmed sync (age since last complete reconciliation)**,
`sync_unconfirmed_seconds`, is calculated at response time from the durable
completion timestamp. The live endpoint retains the timestamp as evidence and
recomputes the age for every read; serving a response does not query the
database or contact the server. Offline status reads the same durable evidence.
The value is always present in JSON: it is an integer or `null`.

The age is historical, not a measure of remote replication lag, a prediction
that files are stale, proof that the remote side is currently reachable, or a
snapshot of remote state. It is not an audit timer: the age may rise when no
reconciliation pass completes, or remain low while passes continue completing.
A complete pass must finish cleanly and pass the
durable blocker gate before its success time is committed. **All durable work
blocks qualification**, including
future-due and excluded work, as do absence or deletion holds, unfinished
publication intents, and audit repairs. `reconciliation_coverage`,
`unresolved_durable_work`, `deletion_confirmations`, and `excluded_scopes`
remain separate current indicators. A later queued-work hint does not erase or
replace the historical completion time. For example, a completion at 12:00 is
300 seconds old at 12:05 and 3,600 seconds old at 13:00. Normal polling and
push-triggered synchronization can both lead to a successful pass; neither an
audit cycle nor a push event by itself updates this value. Local scrub and
remote byte-audit coverage remain separate indicators.

The value is `null` before any successful completion has been recorded
(including when reading older state with no such history), when stored evidence
is invalid, when status is unavailable, or when the local response clock is
invalid or earlier than the recorded timestamp. A known completion at the
current instant is `0`; positive fractional seconds round up to the next whole
second. The timestamp and response use the local wall clock, so clock jumps can
make the age jump, or temporarily become `null` if the clock moves behind the
completion time. `null` must not be converted to zero or interpreted as a fresh
success. When live status is unavailable it reports `null`; if offline
inspection cannot read the repository, the status command can fail instead of
returning JSON.

During the serve process's durable completion write, the live endpoint
temporarily reports `null`: until the write outcome is known, the cached
timestamp is not trusted. If the write returns any error, status becomes
unavailable with incomplete reconciliation coverage and remains so for that
storage session.
The write may have committed despite its error, so the process neither retries
it nor restores the discarded timestamp; a later pass or successful same-session
read is not sufficient evidence. Trust resumes only in a replacement session
after the old session has been checked closed and identity, schema, recovery,
and durable-read checks succeed. The initial reliable status read in that
replacement session can repopulate the age from durable state as the prior,
candidate, or unknown value; a new successful reconciliation record is not
required. Later reliable status refreshes can also update that evidence.
This session-boundary rule is distinct from ordinary temporary unavailability,
which remains recoverable. See [troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}#files-do-not-appear-or-progress-says-waiting).

Alert thresholds are operator policy: choose them against the deployment's
expected polling interval and normal pass duration, allowing for planned
outages and recovery. For example, an increasing age during an outage is
expected; compare it with readiness, progress, `reconciliation_coverage`, and
recent logs. Do not use this field as an audit-age threshold or as a replacement
for the independent content-audit fields.

## Content audits

`local_scrub_coverage` and `remote_byte_audit_coverage` track independent cycles.
Both can be `pending`, `in_progress`, `incomplete`, `stale`, or `current`.
`content_audit_coverage` combines them; it is current only when both are current
and local readiness is ready.

The following fields exist with **both** prefixes, `local_scrub` and
`remote_byte_audit`:

| Suffix | Meaning |
| --- | --- |
| `_last_complete_unix_nano` | Last complete-cycle time as Unix nanoseconds; zero means no recorded completion. |
| `_cycle_entries` | Entries processed in the current cycle. |
| `_cycle_missed` | Entries missed in the current cycle. |
| `_last_missed` | Missed entries recorded for the last completed cycle. |

Encrypted or inaccessible files, unusable digests, and failed reads/requests
can prevent complete coverage. Audits yield to useful synchronization work;
an idle-looking interval is not automatically a fault. Audit coverage describes
the independent audit cycles, not reconciliation age or their scheduling
delay. Read [How synchronization works]({{ '/usage/behavior/' | relative_url }}#content-checks)
for what each audit verifies and how file-boundary admission can affect
reconciliation.

## Worker activity

Live `workers` entries describe the controller, scanner, transfer, publisher,
auditor, and maintenance activity, with useful-progress timing.

- `waiting_external` can mean a known network, rate-limit, storage, or backoff
  wait—not a stuck worker.
- `stalled` means a worker marked running has recorded no useful progress for
  over two minutes. Compare with overall progress and logs before restarting.

For exact worker fields and current status generation, see
[diagnostics source](https://github.com/eastata/ncsync/tree/main/internal/diagnostics)
and [runtime source](https://github.com/eastata/ncsync/blob/main/cmd/ncsync/runtime.go).

## Integration and compatibility

Use the CLI to read status; the local socket is private implementation detail.
Internal Go structures are not a published SDK. No separately versioned status
API or compatibility guarantee is documented here: pin and test your chosen
image, tolerate additional JSON fields, and handle unknown values without
showing a false all-clear.

Offline status inspects saved state without synchronizing. `readiness: "ready"`
in that response means stored local state could be inspected, not that a live
service, network connection, or valid remote password was verified.
