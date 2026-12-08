---
layout: default
title: Commands and exit codes
permalink: /usage/reference/
section: reference
---

# Commands and exit codes

```text
ncsync <command> [--config PATH]
```

`--config` selects the versioned JSON file. Without it, required settings must
come from environment overrides; see [Configuration]({{ '/reference/configuration/' | relative_url }}).
For actual host/container commands, use the
[installation guide]({{ '/usage/getting-started/' | relative_url }}).

## Commands

| Command | Result |
| --- | --- |
| `check` | Validates settings only; prints `configuration valid` and exits `0`. Does not contact Nextcloud, read its password for authentication, or inspect/change enrollment. |
| `enroll` | Explicitly enrolls a new empty storage folder and binds source/storage identity. Exits `0` on success. Never use it to reset an existing mirror. |
| `sync-once` | Runs currently due synchronization work and advances a bounded batch of each due audit. Exits `0` when due reconciliation work is clear and no deletion holds remain; `3` if work, holds, or a runtime failure leaves it incomplete. |
| `serve` | Runs continuous polling, full scans, audits, maintenance, and optional push until stopped. Retries recoverable failures and preserves unfinished work. |
| `status` | Prints JSON from the running service's private local endpoint, or inspects existing state when stopped. Success exits `0`; inspect the JSON to judge progress. |
| `check --readiness` | Read-only storage-identity/enrollment check. **Intentionally exits `3` even when enrollment is verified**, because remote credentials and repository recovery are not checked. |
| `help`, `--help`, `-h` | Prints usage and exits `0`. No command prints usage and exits `2`. |

`--readiness` is accepted only with `check`. Unknown commands, options, and
unexpected positional arguments are rejected.

## Exit codes

Interpret a code together with its command and diagnostic message.

| Code | Meaning |
| --- | --- |
| `0` | The command completed successfully within its stated scope. A successful `status` means status was read, not that synchronization is current. |
| `1` | General failure, including some storage-check or output failures. |
| `2` | Usage/configuration error; storage identity checks can also use this code. |
| `3` | Incomplete work or runtime/storage unavailability. Also the intentional result of a verified `check --readiness`. |
| `130` | Cancellation of `serve` or `sync-once` by SIGINT/SIGTERM; durable unfinished work is retained. |

The nonzero result of `check --readiness` makes it unsuitable as a simple
zero-means-healthy container probe. Do not chain it with `&&` expecting verified
enrollment to return `0`.

## Automation boundaries

- Prefer `serve` under a supervisor for continuous operation. `sync-once`
  neither waits for future deletion holds nor proves full audit coverage.
- A configuration check is not a connectivity test. Use the first
  `sync-once` to exercise remote access and repository opening.
- Query `status` inside the existing running container. Do not create another
  service writer for monitoring. When stopped, inspect with the same storage,
  configuration, user, and secret mounts.
- Successful reconciliation is not an atomic server snapshot or a versioned
  backup. Use the [status fields]({{ '/reference/status/' | relative_url }})
  rather than an exit code alone for a UI or alert.

See [Build an integration]({{ '/developer/' | relative_url }}) for lifecycle
and supervision requirements. For exact current implementation details, see
the [CLI source](https://github.com/eastata/ncsync/blob/main/cmd/ncsync/cli.go).
