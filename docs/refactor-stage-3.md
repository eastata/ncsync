# Stage 3 — Durable storage and sole mutation owner

**Session rule:** run only the selected ID; follow the
[overview](refactoring-plan.md) validation/handoff rules and **stop** afterward.
Gate 2 must pass before 3.1; each later ID requires its predecessor's local gate.

## Context and boundaries

Load the chosen store/descriptor/intent contracts, verified volume interfaces and
proposal durable-index/publication sections. Inspect current state/publication/
checkpoint tests as regressions. Primary requirements: DATA2–3/6, CFG4, RES1–2;
cases H01/H03/H06, F02/F05–6, P01–6/P08, C08, mutation aspects of R04–6.
No DAV traversal, transfer engine or live cutover in this stage. Feed publisher/
rebuild fixtures through isolated entry points; stage 4 wires real discovery.

Source entry points: `internal/state/store.go`, `store_test.go` and lock files for
3.1/3.4; the chosen private-storage/admission boundary for 3.2; the chosen publisher
boundary plus `internal/syncer/{syncer,download,partial}.go` as protocol regressions
for 3.3. Do not rewrite the old transfer engine during publisher implementation.

## 3.1 — Transactional bounded repository

Replace the store foundation with the selected library under the verified guard.
Implement schema/mirror/config identity, owned entries/digests, provisional scans,
indexed work/due records, absence candidates, checkpoint references and intent
storage per contract. Use transactions/indexed batches/bounded cache, not tree-sized
startup maps/replay. Expose durable errors to controller/status, including close.
Store records should not depend on a concrete DAV client. Keep APIs narrowly tied
to current contracts; do not build multiple backends or the publisher itself.

**Local validation:** transaction/error/close propagation, identity/schema rejection,
bounded iteration/open at full metadata population, 64-bit records, documented
library durability behavior. Preserve meaningful state regressions. Standard checks
pass; handoff and **stop before 3.2**.

## 3.2 — Private staging and aggregate reservations

Implement fixed-length opaque private staging, artifact ownership/checkpoint
references and durable lifecycle hooks needed by publication. Connect admission to
aggregate replacement bytes/inodes, retirement and recovery/index/migration reserve.
Handle quota and inaccurate free-space reports; no basename collisions or state in
the remote namespace. Do not delete complete content to admit replacement. Leave
the mirror unchanged; publisher/replay belongs to 3.3 and network resume to 4.3.

**Local validation:** aggregate concurrent reservations, bytes/inodes/quota pressure,
cancel/restart accounting, private names versus remote lookalikes, safe orphan
preservation and reserve exhaustion. No unknown artifact removal or mirror mutation.
Standard checks pass; handoff and **stop before 3.3**.

## 3.3 — Journaled publisher and replay

Implement publisher/recovery as the sole mirror mutation owner, including directory
creation, repair, metadata, owned deletion and file↔directory changes. Keep explicit
intent states and direct control flow:

1. Sync prepared content/required metadata and staging namespace.
2. Durably commit intent with expected old/new identities/digests.
3. Rename ordinary files, or retire old owned objects then install prepared types.
4. Sync affected directories, then transactionally complete work.
5. Reclaim retired artifacts only after recovery no longer needs them.

Do not destroy the old object to start preparation; unknown descendants block
destructive scope changes. Recovery validates staged/retired/destination objects,
then finishes or restores/reschedules idempotently before new mutations. Storage
failure pauses unsafe publication/reclamation and preserves evidence. Atomic file
visibility does not imply atomic tree snapshots. No unscoped recursive deletion.
After source-index rebuild, an existing confined directory may be used as a
non-owned traversal container without claiming it or authorizing its deletion.
An unowned existing file may be adopted only when its locally computed SHA-256
matches the source-validated staged file; record that digest as both expected
destination and desired content so replay rechecks it. Otherwise preserve the
destination and leave work unresolved. New publisher intents use v2, including
the adoption contract; retain replay support for existing v1 intents. The
repository schema does not change.

**Local validation:** inject short/failed writes, flush, file/directory sync, rename,
unlink, transaction and close failures at every protocol barrier, including state
failure after publish. Kill/restart plus simulated lost/reordered unsynced writes
cover new files/directories, replacements/types, deletion and partial reclamation.
Repeat replay; retain recoverable complete old data until new publication is durable,
preserve unknown children and never complete ahead of durable bytes/namespace.
Test capacity/read-only faults in those paths. Linux verifies required namespace
barriers; physical power evidence is waived and unverified. Standard checks;
**stop before 3.4**.

## 3.4 — Migration, compaction and safe rebuild

Use library facilities for restartable migration/compaction with reserve and a
usable old generation until new state is durable. Reject unsupported newer schemas
without rewriting. Under independent valid descriptor, rebuild missing/corrupt/
stale index in bounded batches with local validation; old completion/unproven
ownership is untrusted. Preserve bounded diagnostics, never guess ownership from
filenames. Contradictory/lost identity blocks. Accept bounded source observations
through the agreed seam; stage 4 connects DAV, not this step.

**Local validation:** missing/truncated/middle-corrupt/restored state, copied/wrong
identity, interrupted migration/compaction, unsupported downgrade, ENOSPC/inodes/
quota/read-only failures. Verify usable generations, conservative ownership,
bounded artifacts and explicit replay/rebuild/block outcomes. Measure open/batched
iteration/replay/rebuild/compaction at full metadata population on 256 MiB/one core.
Standard checks pass.

## Cumulative gate 3 and stop

Verify 3.1–3.4 evidence against every data/state/namespace barrier and format.
Publication never outruns durability; errors remain visible; recovery does not
need clean shutdown, lost evidence or removal of the last complete object. Record
formats/state machines, failure matrix and publisher/rebuild API. Actual power-loss
evidence is waived and unverified. Eligible next ID **4.1**; **stop, do not start
stage 4**.
