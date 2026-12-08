# Proposal

## Why

Operators need one understandable measure of how long synchronization has gone
unconfirmed, including first use, pending changes, outages and process restarts.
Existing queue and coverage fields do not provide this durable elapsed time.

## What Changes

- Add the numeric status JSON field `sync_unconfirmed_seconds`, displayed as
  **Time without confirmed sync**. It measures reconciliation confirmation, not
  independent byte-audit completion or actual remote replication lag.
- Keep it at zero only after successful complete reconciliation while an
  authenticated push connection remains uninterrupted and no newer hint exists.
  Without push, age from the last successful complete reconciliation; ordinary
  healthy operation is approximately a 0–60 second cycle, not a promised bound.
- Persist an uncertainty anchor at the first invalidation and retain it across
  further notifications, failed passes and restarts until complete reconciliation,
  subject to the explicitly documented unsaved-event/overlapping-commit crash window.
  First use starts at repository initialization; offline inspection never renews
  confirmation.
- Reuse existing polling, push and SQLite transactions. Do not introduce
  per-second writes, new network requests, per-file metric state or dependencies.
- Add a narrowly defined transactional schema-9-to-10 upgrade for existing
  installations; no index replacement, general migration API or downgrade.
  **BREAKING for downgrade:** older binaries cannot open the upgraded schema.
- Update the canonical status reference, everyday monitoring guidance and
  integration guidance with plain-language semantics, examples and limitations.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `operations`: durable synchronization-confirmation age, its live/offline JSON
  contract, and the explicitly supported single-step state upgrade.
- `storage`: durable singleton confirmation state and safe, atomic upgrade
  without changing existing mirror or reconciliation evidence.

## Impact

Primarily `internal/state/`, `internal/push/listener.go`,
`cmd/ncsync/runtime.go`, `cmd/ncsync/loop.go`, focused host/Linux tests,
`scripts/integration.sh` and `docs/`. Existing audit, transfer and reconciliation
algorithms, intervals, resource limits, configuration and secrets remain unchanged.
The primary session will reconcile the architecture's schema-version assessment
when merging specs; workers will not edit permanent specs or workflow controls.
