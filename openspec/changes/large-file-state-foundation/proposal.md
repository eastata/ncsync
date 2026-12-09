# Proposal

> **ABANDONED — DO NOT IMPLEMENT OR RESUME.** The user canceled this approach.
> This directory is a historical record, not an active requirement or dependency.
> See `../../records/large-file-failed-approach/README.md` for the decision and
> `../../replanning/large-file-support/requirements.md` for the replacement brief.

## Why

Semantic review of `large-file-restricted-mode` found that its persistence and runtime tasks could not credibly fit bounded worker turns. Stage the independently testable schema/policy repository and finite logging contracts first, without dropping any requested end-to-end behavior.

## What Changes

- **BREAKING persisted-format boundary:** exact, atomic schema 9/10→11 upgrade and read-only prior-schema inspection, preserving allocation identity, work numbers, checkpoints, intents and success history.
- Add dormant allocation-scoped policy, compare-observation ignored ledger, bounded classification/requeue, revision-bound pages, checked summaries and durable diagnostic outbox APIs.
- Extend scan/completion transactions to interpret that evidence safely; production policy stays normal because runtime activation/clear commands are not wired in this stage.
- Repair finite logger fields, suppression identity and existing call-site adapters independently of large-file activation.
- Prepare separately tested, development-only bounded DAV fixture and guarded stopped seed tools so the dependent runner task only wires an already known fixture contract.
- Document whole-allocation upgrade/rollback safety. This stage does not remove the current payload caps or claim incident-sized transfers.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `storage`: schema-11 upgrade/inspection and transactional policy repository invariants.
- `operations`: supported-format boundary, completion blockers and finite actionable logging.

## Impact

`internal/largefile`, `internal/state`, `internal/diagnostics`, finite runtime/push logging adapters, development fixture tools and upgrade guides. No production network scheduling, transfer/staging/publisher behavior, operator recovery command, workflow-control edits or workers are authorized by planning. `large-file-restricted-mode` depends on this stage being implemented, verified and archived first; it retains runtime activation, payload support, CLI/status, sink delivery and integration evidence.
