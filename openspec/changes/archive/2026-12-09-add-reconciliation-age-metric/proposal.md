# Proposal

## Why

Operators cannot currently measure how long it has been since synchronization
was last completely reconciled, especially through outages and restarts.
A durable success age provides useful monitoring without a new push-confirmation
protocol or a misleading claim about remote replication lag.

## What Changes

- Add nullable numeric status field `sync_unconfirmed_seconds`, described as
  **Time without confirmed sync (age since last complete reconciliation)**.
- Persist the last qualifying successful reconciliation; unknown history stays
  unknown until a qualifying pass, including on pre-feature installations.
- Define completion, rounding, clock limits, cancellation ordering, telemetry
  failures, and live/offline status behavior independently of byte-audit coverage.
- Fence live metric publication before persistence; any record error makes that
  service session's metric unavailable until checked close and validated
  replacement-session reload, even if same-session SQL reads succeed.
- **BREAKING storage compatibility:** introduce schema 10 with a narrowly
  supported transactional upgrade from the currently inspected schema 9.
  Old binaries cannot open upgraded state; downgrade requires a coherent
  pre-upgrade backup, not an older image against newer state.
- Document monitoring interpretation and safe upgrade/backup limitations.

## Capabilities

### New Capabilities

None; extend the existing operations and storage boundaries.

### Modified Capabilities

- `operations`: successful-reconciliation age and the bounded supported-upgrade
  exception to refusal of unsupported state.
- `storage`: singleton durable success evidence and identity-validated,
  transactional schema-9-to-10 upgrade and read-only inspection.

## Impact

`internal/state/`, `cmd/ncsync/runtime.go`, small new reconciliation-age helper
and tests, guarded Linux regressions, existing Compose status assertions, and
`docs/reference/status.md` plus affected operations/integration guides.
No new runtime dependency, network request, timer, push callback, per-file metric
state, or general migration framework.

This is a new plan, not a continuation of the abandoned
`add-sync-unconfirmed-metric` execution. The user explicitly selected
successful-reconciliation age with JSON null before first success in this
planning session. Only planning is authorized.
