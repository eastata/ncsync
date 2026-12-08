---
layout: default
title: Configuration
permalink: /reference/configuration/
section: reference
---

# Configuration

For a complete initial configuration and private password-file setup, follow
[Install and first sync]({{ '/usage/getting-started/' | relative_url }}#2-create-configuration-and-a-private-password-file).
This reference lists settings without repeating that setup.

## Loading and validation

Settings are applied in this order: **built-in defaults → JSON file → explicit
`NC_*` environment overrides**. An override changes only its matching setting.
Configuration is loaded once per command; restart the service to apply changes.

The JSON file must contain `"schema_version": 2`. Required source/storage
settings can come from JSON or their environment overrides. Unknown or duplicate
JSON keys, explicit `null`, malformed values, extra trailing JSON, unsupported
versions, and files above 1 MiB are rejected. Omit optional fields to use defaults.

Unknown `NC_*` names, duplicate entries, and empty/whitespace-only override
values are errors. The password itself is **not** a setting: `NC_APP_PASSWORD`
is rejected, as is the unsupported `NC_ONCE` switch.

All paths are those visible to the ncsync process. For Docker, use container
paths in the JSON.

## Source and storage

| JSON key | Environment override | Default / accepted value |
| --- | --- | --- |
| `schema_version` | — | Required integer, exactly `2` in a JSON file. |
| `source.url` | `NC_URL` | Required HTTPS base URL with a host; no user information, query, or fragment. |
| `source.account` | `NC_ACCOUNT` | Required nonempty account login. |
| `source.root` | `NC_REMOTE_ROOT` | `""` for the account's files root, or a relative folder path. Leading/trailing `/` are trimmed; `.` alone and any `..` segment are rejected. |
| `source.secret_file` | `NC_SECRET_FILE` | Required absolute path to a private, regular app-password file. When read, it must be nonempty, at most 64 KiB, with no group/other permission bits. |
| `storage.root` | `NC_STORAGE_ROOT` | Required existing absolute directory other than `/`. The path is cleaned before use. |

The [installation guide]({{ '/usage/getting-started/' | relative_url }})
uses files owned by the service's UID/GID `1000:1000`, mode `0600`.
Keep passwords out of JSON, environment values, command arguments, and logs.

Enrollment binds the source and storage identity. Do not change these fields
and re-enroll an existing mirror to bypass a mismatch.

## Local deletion policy

| JSON key | Environment override | Default / accepted value |
| --- | --- | --- |
| `policy.delete_remote` | `NC_DELETE_REMOTE` | Boolean; `false`. |

Despite its name, this setting **never deletes anything from Nextcloud**.
Setting it to `true` allows ncsync to remove its owned **local copies** after
the source files disappear and [deletion safeguards]({{ '/usage/behavior/' | relative_url }}#deletion-safeguards)
are satisfied. It does not delete on the first missing observation.

## Resources

Automatic CPU and concurrency planning is normally the best starting point.
Use bandwidth limits for a slow connection; change memory only with an
appropriate host/container limit.

| JSON key under `resources` | Environment override | Default / accepted value |
| --- | --- | --- |
| `memory_budget` | `NC_MEMORY_BUDGET` | `1GiB`; size or integer bytes, minimum `256MiB`. Application planning ceiling. |
| `go_memory_limit` | `NC_GO_MEMORY_LIMIT` | Derived: budget minus the larger of 176 MiB and one quarter of the budget. An explicit size may lower, not exceed, this value. |
| `cpu_limit` | `NC_CPU_LIMIT` | Automatic; finite positive number of CPUs, including fractions such as `1.5`. |
| `worker_limit` | `NC_WORKER_LIMIT` | Automatic; positive integer ceiling. Automatic reconciler planning uses at most 32 workers. |
| `http_request_limit` | `NC_HTTP_REQUEST_LIMIT` | Automatic; positive integer ceiling on shared HTTP requests. |
| `tcp_connection_limit` | `NC_TCP_CONNECTION_LIMIT` | Automatic; positive integer ceiling on shared connecting, active, and idle sockets. |
| `network_bandwidth` | `NC_NETWORK_BANDWIDTH` | `unlimited`; application-payload rate shared by DAV, push, and remote audit traffic. |
| `audit_bandwidth` | `NC_AUDIT_BANDWIDTH` | `unlimited`; audit sub-limit, also subject to the aggregate rate. |

For example, **add** this optional section to your existing configuration:

```json
{
  "resources": {
    "network_bandwidth": "1MiB/s",
    "audit_bandwidth": "64KiB/s"
  }
}
```

This fragment is not a complete configuration. See
[Change settings]({{ '/usage/operations/' | relative_url }}#change-settings)
for the stop, validate, and restart sequence.

### Memory and CPU limits

The memory budget does not reserve RAM or enforce an RSS limit. A detected
lower hard-memory cap reduces the effective budget; below 256 MiB, runtime
planning fails. A configured Go limit that is too high for the reduced budget
also fails. Go's limit is a soft garbage-collection target.

Set hard limits in Docker or your supervisor and allow headroom for the whole
process. In the installation launcher, `--memory=1g --memory-swap=1g` allows
1 GiB memory and **no swap**: Docker's `--memory-swap` is a combined
memory-plus-swap ceiling. Editing JSON does not change these Docker options.

CPU and concurrency settings only reduce allocation-aware planning ceilings;
they cannot enlarge detected CPU, memory, or file-descriptor capacity.
`cpu_limit` does not throttle CPU usage—use a host/container quota for that.

The 1 GiB default and 256 MiB minimum are not measured device capacities.
Useful scaling above 1 GiB has not been demonstrated. For project acceptance
profiles and checks, see the
[integration runner](https://github.com/eastata/ncsync/blob/main/scripts/integration.sh).

### Value formats

- Sizes accept positive integer bytes or an integer with `B`, `KiB`, `MiB`,
  or `GiB`, for example `"256MiB"` or `268435456`.
- Rates are strings using the same units followed by `/s`, or `unlimited`
  (case-insensitive). They are **bytes**, not bits, per second.
- Surrounding whitespace is trimmed for sizes and rates. Zero, negative
  values, fractions, unsupported units, and overflow are rejected.
- Boolean environment overrides should use `true` or `false`.

Bandwidth limits cover application payload with bounded bursts, not protocol
overhead, retransmissions, or other host traffic. Use host-level shaping for a
strict wire-rate limit. Normal synchronization has priority over audit waits.
