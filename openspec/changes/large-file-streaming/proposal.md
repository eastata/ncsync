# Proposal

## Why

The current streaming pipeline rejects files above 4 GiB, including the reported
41,690,460,664-byte object, before actual storage limits can decide feasibility.
Remove these arbitrary restrictions with local changes rather than introducing
a capability-management product.

## What Changes

- Remove payload ceilings in transfer, staging lifecycle and local/remote audits;
  retain signed-int64, framing, integrity, ownership and durability checks.
- Delete the redundant weighted staging-byte semaphore and per-growth release
  closures; retain serialized aggregate capacity accounting, inode admission,
  fixed buffers and recovery headroom. Use existing checkpoint barriers
  periodically for all streams to release materialized capacity claims, with
   response eligibility bound into the existing opaque source-identity digest;
   keep original validators and the existing persisted representation.
- Permit one over-byte-target eligible cleanup object in an empty batch, then
  stop, without relaxing ownership, age, inode or unfinished-intent safeguards.
- Expose ordinary filesystem/capacity failures through existing bounded,
  redacted log/CLI diagnostics and existing status fields, explicitly covering
  production session-open and serving-session recovery as well as scheduler
  work retries. Keep retry,
  incomplete coverage, old-content preservation and success-history semantics.
- Add focused boundary, failure, recovery and Linux sparse-storage regressions,
   plus one opt-in real >4-GiB stream verification using existing test seams.
- Reject legacy checkpoint/validator aliasing on restart and treat joined
  EOF/I/O audit errors as missed coverage, never successful completion.
- Reconcile public guides after implementation; distinguish eligible sizes from
  actual filesystem/process constraints and measured support.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `mirror`: files above 4 GiB are eligible by default through the existing pipeline.
- `resources`: capacity-based staging without worker-derived payload ceilings,
  bounded stream accounting and unrestricted-size byte audits.
- `storage`: byte-target cleanup progresses for oversized eligible artifacts.
- `operations`: actionable ordinary size/capacity failures without a new mode,
  schema, command, setting or status field.

## Impact

Production scope: `internal/{staging,resource,transfer,audit,publisher,maintenance}`,
`cmd/ncsync/{loop,runtime}.go` and a small reuse of existing diagnostics
sanitization. Tests stay in these packages and existing Linux guarded-storage
fixtures; public prose changes remain in `docs/`.

No dependency additions, schema changes, queue resets, re-enrollment, restricted
mode, ignored-file ledger, durable diagnostic outbox, capability probes, rolling
admission windows or scheduling/fairness guarantees. Both abandoned changes and
their journals remain untouched historical records, not dependencies.
