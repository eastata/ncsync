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
| `readiness` | Local ability to proceed: `ready`, `degraded`, `unavailable`, or `unknown`. Not a remote-credential or recovery test. |
| `progress` | Current phase, such as `starting`, `working`, `idle`, or `waiting`. Offline inspection uses `not_running`. |
| `retry_reason` | Finite failure category; `none` when no such reason is reported. |
| `blocked_reason` | Bounded next-check hint, such as `verify_secret_file_and_server_account_permissions` or `verify_storage_access_capacity_and_mount_state`. |
| `reconciliation_coverage` | `current` only when readiness is ready and there is no saved work, pending absence candidate, or excluded scope; otherwise `incomplete`. |
| `unresolved_durable_work` | Whether saved synchronization work remains. |
| `deletion_confirmations` | Count of files waiting for absence/deletion checks. Not deleted files, approvals, observation count, or hours remaining. |
| `excluded_scopes` | Count of excluded work, including encrypted content that cannot be inspected. A nonzero count leaves synchronization coverage incomplete. |

Blocked hints and failure categories do not contain arbitrary paths or server
error text. Use recent logs and [Troubleshooting]({{ '/usage/troubleshooting/' | relative_url }})
to narrow the cause. Do not reset state or delete content based on a count.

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
an idle-looking interval is not automatically a fault. Read
[How synchronization works]({{ '/usage/behavior/' | relative_url }}#content-checks)
for what each audit verifies.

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
