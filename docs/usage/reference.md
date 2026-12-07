---
layout: default
title: Commands and settings reference
permalink: /usage/reference/
---

# Commands and settings reference

This page is the exhaustive reference for the version 2 JSON configuration,
environment overrides, and executable commands. For an approachable setup and
resource overview, see [configuration and resources]({{ '/usage/configuration/'
| relative_url }}). The [getting-started guide]({{ '/usage/getting-started/' |
relative_url }}) shows configuration and commands in a safe setup sequence.

## Precedence and strict validation

Effective values come from **built-in defaults, then the JSON file, then
explicit `NC_*` environment overrides**, in that order. A file may omit
optional fields. The source URL, account, secret-file path, and storage root
must be supplied by the file or corresponding environment variables. The
configuration is loaded once per command; environment values are snapshotted
for a consistent generation.

Only JSON schema version `2` is supported. The decoder rejects unknown fields,
duplicate keys in an object, explicit `null` values, malformed JSON or types,
extra trailing JSON values, and files larger than 1 MiB. `null` is rejected
even for optional objects and fields; omit an optional setting to use its
default. Missing required settings fail validation. Invalid settings and
unsupported `NC_*` names fail the command; ncsync does not silently ignore
them. An explicitly present empty or whitespace-only `NC_*` value is an error.
Duplicate environment entries are also rejected.

JSON size values and `NC_*` size values accept a positive integer byte count,
or an integer followed by `B`, `KiB`, `MiB`, or `GiB` (binary units; surrounding
whitespace is trimmed). For example, `"2GiB"` or `2147483648`. Rate values use
the same units followed by `/s`, or `unlimited` (case-insensitive), for example
`"10MiB/s"`; JSON rates must be strings. Rates are bytes per second, not bits
per second. Sizes and rates reject zero, negative values, fractions,
unsupported units, and overflow. The CPU quota may be fractional. Boolean
overrides accept Go's standard boolean spellings; the simple documented forms
are `true` and `false`.

## JSON fields

Fields are grouped as shown. A field marked **required** has no built-in
default; it can be supplied by JSON or its listed environment override.

| JSON field | Type / accepted value | Default and validation |
| --- | --- | --- |
| `schema_version` | integer | Required; exactly `2`. |
| `source.url` | string | Required; HTTPS URL with host, and no user information, query, or fragment. |
| `source.account` | string | Required; must not be empty or whitespace-only. |
| `source.root` | string | `""` (account files root); otherwise a relative path within the account. Leading/trailing `/` are trimmed; `.` by itself and any `..` segment are rejected. |
| `source.secret_file` | string | Required; absolute path to a private regular secret file. When read, the file must be nonempty and at most 64 KiB; group/other permission bits must be clear. |
| `storage.root` | string | Required; existing absolute directory, cleaned before use; `/` is rejected. |
| `policy.delete_remote` | boolean | `false`. When enabled, remote deletion still follows confirmation policy; it is not immediate deletion on one missing observation. |
| `resources.memory_budget` | positive byte count or size string | `1GiB`; minimum `256MiB`. A planning budget that can be lowered to detected hard memory. |
| `resources.go_memory_limit` | positive byte count or size string | Derived from the memory budget: budget minus the larger of 176 MiB and one quarter of the budget. Explicit values may lower, not exceed, that derived value; if a detected lower hard-memory cap makes the explicit value too high, runtime planning rejects it. |
| `resources.cpu_limit` | finite positive number of logical CPUs | Unset means allocation-aware CPU planning. For example, `1.5` means one and a half CPUs for planning. It caps the CPU quota used to size concurrency, but does not enforce CPU throttling. Values above detected CPU allocation do not expand it. |
| `resources.worker_limit` | positive integer | Unset means allocation-aware worker planning, with at most 32 reconciler workers. |
| `resources.http_request_limit` | positive integer | Unset means allocation-aware request planning. |
| `resources.tcp_connection_limit` | positive integer | Unset means allocation-aware socket planning. |
| `resources.network_bandwidth` | string containing a positive byte rate or `unlimited` | Unlimited. Shared application-payload cap for ordinary DAV, push, and remote audit traffic. |
| `resources.audit_bandwidth` | string containing a positive byte rate or `unlimited` | Unlimited. Optional audit sub-limit; audit traffic is subject to both this and the aggregate network cap. |

Example optional section:

```json
{
  "resources": {
    "memory_budget": "1GiB",
    "worker_limit": 4,
    "network_bandwidth": "10MiB/s",
    "audit_bandwidth": "2MiB/s"
  }
}
```

The memory budget is not a hard process or container limit and does not
pre-allocate memory. The Go memory limit is a soft runtime/GC target, not an RSS
cap. Set Docker/kernel hard memory limits separately and leave whole-process
headroom. When the host or container exposes less hard memory than configured,
the effective budget is reduced; below 256 MiB no runtime plan is possible.
Explicit worker, request, and socket limits are ceilings, further bounded by
detected memory, CPU, and file-descriptor availability.

`cpu_limit` is a planning quota, not a Docker/kernel CPU quota. Enforce a real
CPU cap through the supervisor. Bandwidth limits regulate application payload
bytes and have bounded bursts; they cannot cap wire bytes, retransmissions, or
other host traffic. The aggregate rate is shared by normal DAV, push, and
remote audits; normal synchronization gets priority over audit waits.

## Resource profile targets (not measured results)

The profile values below are project acceptance targets, not ready-made
presets or demonstrated capacity on a particular device. Platform, resource
profile, and sustained-operation measurements remain incomplete.

| Profile target | Application memory budget | Container/kernel hard memory | CPU planning / hard quota | Aggregate / audit bandwidth |
| --- | --- | --- | --- | --- |
| Default | 1 GiB | 1 GiB | No application CPU ceiling / no quota | Unlimited / unlimited |
| Minimal | 256 MiB | 256 MiB | 1 CPU / one-core quota | 1 MiB/s / 64 KiB/s |
| Max | Explicitly above 1 GiB (for example, 2 or 3 GiB) | Not specified; must accommodate the chosen budget | No application CPU ceiling / no quota | Unlimited / unlimited |

Omitting a memory budget for the max target still selects the 1 GiB default.
None of these targets is a validated device envelope. Useful performance
scaling above 1 GiB has not been demonstrated.

## Environment overrides

Every environment setting must use one of these exact names. An unknown name
beginning `NC_` is rejected rather than ignored.

| Environment variable | Overrides | Default / format |
| --- | --- | --- |
| `NC_URL` | `source.url` | No default; valid HTTPS URL. |
| `NC_ACCOUNT` | `source.account` | No default; nonempty account. |
| `NC_REMOTE_ROOT` | `source.root` | `""`; relative path within account. |
| `NC_SECRET_FILE` | `source.secret_file` | No default; absolute path to protected file. |
| `NC_STORAGE_ROOT` | `storage.root` | No default; existing absolute directory other than `/`. |
| `NC_DELETE_REMOTE` | `policy.delete_remote` | `false`; `true` or `false`. |
| `NC_MEMORY_BUDGET` | `resources.memory_budget` | `1GiB`; positive integer bytes or `B`, `KiB`, `MiB`, `GiB`; at least `256MiB`. |
| `NC_GO_MEMORY_LIMIT` | `resources.go_memory_limit` | Derived soft limit; positive size no greater than the derived limit. |
| `NC_CPU_LIMIT` | `resources.cpu_limit` | Unset; finite positive number of logical CPUs, such as `1.5`. |
| `NC_WORKER_LIMIT` | `resources.worker_limit` | Unset; positive integer ceiling. |
| `NC_HTTP_REQUEST_LIMIT` | `resources.http_request_limit` | Unset; positive integer ceiling. |
| `NC_TCP_CONNECTION_LIMIT` | `resources.tcp_connection_limit` | Unset; positive integer ceiling. |
| `NC_NETWORK_BANDWIDTH` | `resources.network_bandwidth` | Unlimited; positive byte rate such as `10MiB/s`, or `unlimited`. |
| `NC_AUDIT_BANDWIDTH` | `resources.audit_bandwidth` | Unlimited; positive byte rate such as `2MiB/s`, or `unlimited`. |

The same validation applies to JSON and environment values. Explicit settings
only reduce automatic CPU or concurrency ceilings; they cannot make the
detected allocation larger. Bandwidth settings have no finite default.

## Commands

The executable syntax is `ncsync <command> [--config PATH]`. `--config` names
the versioned JSON file; if omitted, the command uses built-in defaults plus
environment overrides. A usable configuration must supply the source URL,
account, secret-file path, and storage root either way; the remote root defaults
to the account's files root. The operational commands below accept
`--config PATH`; `--readiness` is supported only by `check`.

| Command | Behavior and exit result |
| --- | --- |
| `ncsync help`, `ncsync --help`, or `ncsync -h` | Print command usage; exit `0`. Invoking with no command prints usage and exits `2`. |
| `ncsync check --config PATH` | Validate settings only; does not contact Nextcloud or mutate enrollment/data. On success prints `configuration valid`; exit `0`. |
| `ncsync check --readiness --config PATH` | Read-only check of volume identity and enrollment. A verified enrollment intentionally exits `3`; it does not check remote credentials or repository recovery. |
| `ncsync enroll --config PATH` | Enroll an empty service volume; success exits `0`. Do not use it to overwrite or reset an existing mirror. |
| `ncsync sync-once --config PATH` | Run one bounded synchronization pass and report durable pending work. Exit `0` when due reconciliation work is clear; exit `3` when work, deletion confirmations, or a runtime failure leave it incomplete. |
| `ncsync serve --config PATH` | Run continuous polling, full enumeration, maintenance and optional push until stopped. Graceful stop returns `130` and retains durable unfinished work for a later start. |
| `ncsync status --config PATH` | Print JSON status from the running service or inspect persisted state when stopped; success exits `0`. It reports progress and coverage, not a historical backup or point-in-time snapshot. |

Unknown commands, unexpected positional arguments, invalid options, and
`--readiness` on commands other than `check` are rejected. Configuration errors
exit `2`; runtime/volume failures can have distinct nonzero exit codes. For
safe setup, volume mounts, and examples, follow
[getting started]({{ '/usage/getting-started/' | relative_url }}); see
[operation and status]({{ '/usage/operations/' | relative_url }}) for status
context and the [Usage overview]({{ '/usage/' | relative_url }}) for product
behavior and limitations.
