---
layout: default
title: Repository and architecture
permalink: /developer/architecture/
---

# Repository and architecture

This is an orientation map for contributors, not a complete architecture
description or proof that every desired requirement has been implemented or
accepted. The [architecture specification](https://github.com/eastata/ncsync/blob/main/openspec/specs/architecture/spec.md)
is the authoritative working-tree component map; verify details against source
and tests before relying on a mechanism. The product mirrors Nextcloud content
to local storage; local changes are not uploaded.

## Where to look

| Area | Starting point |
| --- | --- |
| `cmd/ncsync` | CLI entry points and runtime composition: opens guarded storage and state, then coordinates reconciliation and supporting services. |
| `internal/config` | Configuration schema, validation, and loading. |
| `internal/volume` | Guarded volume access, root verification, and storage confinement. |
| `internal/state` | Durable SQLite state for work, scans, checkpoints, publication intents, and audit progress. |
| `internal/reconcile` | Scans and durable work scheduling that discovers mirror changes. |
| `internal/transfer` | Bounded, validated downloads and resumable transfer artifacts. |
| `internal/publisher` | Serialized, durable mutations to the local mirror and replay of unfinished intents. |
| `internal/audit` | Independent local and remote content checks; detected drift returns to ordinary work. |
| `internal/resource` | Shared resource detection and admission limits for workers, memory, storage, and requests. |
| `internal/diagnostics` | Bounded redacted logging and runtime activity tracking. |
| `scripts` | Development, validation, and disposable integration tooling; scripts are not production runtime dependencies. |
| `docs` | User-facing setup, operation, developer, and testing guides. |
| `openspec` | Authoritative permanent specifications, proposed changes, and archived change history. |

This map is intentionally selective: it omits supporting packages and detailed
ownership, ordering, and failure behavior. Read those constraints in the
[engineering](https://github.com/eastata/ncsync/blob/main/openspec/specs/engineering/spec.md),
[storage](https://github.com/eastata/ncsync/blob/main/openspec/specs/storage/spec.md),
[mirror](https://github.com/eastata/ncsync/blob/main/openspec/specs/mirror/spec.md),
[resources](https://github.com/eastata/ncsync/blob/main/openspec/specs/resources/spec.md),
and [workflow](https://github.com/eastata/ncsync/blob/main/openspec/specs/workflow/spec.md)
specifications. These are source specifications, not generated site pages.
For current proposals and historical records, see `openspec/changes/` and
`openspec/changes/archive/` in a source checkout; those paths are repository-only.

Next: [tests]({{ '/developer/testing/' | relative_url }}) and
[contribution workflow]({{ '/developer/contributing/' | relative_url }}).
For setup, see [Developer getting started]({{ '/developer/' | relative_url }}).
