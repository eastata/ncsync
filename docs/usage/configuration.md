---
layout: default
title: Configuration and resources
permalink: /usage/configuration/
---

# Configuration and resources

ncsync reads a versioned JSON configuration and then applies any explicitly set
`NC_*` environment overrides. The environment is the final word for a setting;
an invalid or unknown override is an error, not a hint to fall back. The
[commands and settings reference]({{ '/usage/reference/' | relative_url }})
lists every field, override, default, and command.

## Start with a private configuration

The configuration identifies the Nextcloud source, a protected app-password
file, and an existing local storage directory. A small configuration looks
like this:

```json
{
  "schema_version": 2,
  "source": {
    "url": "https://cloud.example.com/nextcloud",
    "account": "your-login",
    "root": "SomeSmallFolder",
    "secret_file": "/run/secrets/nextcloud-app-password"
  },
  "storage": {
    "root": "/data"
  }
}
```

Use your HTTPS server URL and account name, and choose a folder relative to the
account's files; use `""` for the account root. `secret_file` is an absolute
path visible to the ncsync process (in a container, that means the container
path). Keep the app password out of JSON and environment variables: put it in a
private, regular secret file, mode `0600`, readable by the service user. The
storage root must already exist, be an absolute directory other than `/`, and
be dedicated to this service. Do not share it with another writer. See
[getting started]({{ '/usage/getting-started/' | relative_url }}) for the
complete safe setup sequence and
[deployment and storage safety]({{ '/usage/deployment/' | relative_url }})
for storage boundaries.

Only `schema_version: 2` is supported. Unknown JSON fields, duplicate keys,
explicit `null` values, malformed values, and unsupported schema versions are
rejected. This includes optional sections and fields: omit an optional setting
to use its default. Required settings must be supplied rather than omitted.
This strictness catches misspellings instead of silently ignoring them.

## Choose resource settings carefully

With no resource section, the memory planning budget is 1 GiB. You can set
`resources.memory_budget` to an explicit positive byte count, such as `"2GiB"`;
the minimum is 256 MiB. The budget is a planning ceiling, not memory reserved
up front or a guarantee that a workload fits. A lower hard memory limit from
the container or kernel reduces the effective budget; if that leaves less than
256 MiB, startup cannot derive a plan. Runtime supervisors should set hard
limits separately and leave enough headroom for the whole process.

The Go runtime also has a **soft** memory limit. By default ncsync derives it
from the budget, leaving at least 176 MiB or one quarter of the budget (whichever
is larger) outside that Go limit. An explicit `go_memory_limit` can lower that
derived value, not raise it. This is a garbage-collection pressure target, not
an RSS or container hard limit.

Optional CPU and concurrency settings are ceilings on ncsync's planning:
`cpu_limit` is a positive CPU quota used to size work; worker, HTTP request,
and TCP connection limits cap the corresponding concurrency. Omitted values
are allocation-aware, with reconciliation capped at 32 workers. These settings
do **not** impose a kernel CPU quota. Configure CPU quotas and hard memory
limits in the container or host supervisor.

Bandwidth settings constrain application payload bytes: the aggregate network
limit is shared by normal DAV work, push, and remote audits; an audit limit is
an optional sub-limit, so audit traffic must satisfy both. Rates default to
unlimited. These are not strict wire-rate limits: protocol overhead,
retransmissions, and unrelated host traffic are outside the application
limiter. See the full
[resource and command reference]({{ '/usage/reference/' | relative_url }}).

The project's default, minimal, and max resource profiles are acceptance
targets, **not measured device envelopes**. In particular, larger memory
budgets are accepted but useful scaling above 1 GiB has not been demonstrated.
Their target settings are summarized in the
[reference]({{ '/usage/reference/' | relative_url }}); do not treat a profile
as proof of device capacity. The
[Usage overview]({{ '/usage/' | relative_url }}) explains mirror limitations;
for lifecycle commands see [operation and status]({{ '/usage/operations/' |
relative_url }}).

## Configuration precedence

Built-in defaults are applied first, then values present in the JSON file, then
explicit `NC_*` environment values. An environment override replaces only its
matching setting. For example, `NC_MEMORY_BUDGET=2GiB` overrides
`resources.memory_budget` from the file. See the
[complete field and override tables]({{ '/usage/reference/' | relative_url }})
for defaults and accepted formats.
