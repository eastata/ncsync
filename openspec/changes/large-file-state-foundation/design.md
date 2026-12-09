# Design

> **ABANDONED — HISTORICAL DESIGN ONLY.** Do not resume its tasks or carry its
> architecture into a new plan. See `../../records/large-file-failed-approach/README.md`.

## Context

This prerequisite decomposes the rejected `large-file-restricted-mode` plan; it is not implementation or approval of either stage. Inspected current schema-10 repository, frozen schema-9 fixtures, success transaction/VFS barriers, reconciliation scans, bounded logger and runtime/push log sites. Current runtime has no restriction activation path. Keep it that way here.

Permanent approval dependencies:

- `openspec/specs/engineering/spec.md`
- `openspec/specs/storage/spec.md`
- `openspec/specs/operations/spec.md`
- `openspec/specs/mirror/spec.md`
- `openspec/specs/integrations/spec.md`
- `openspec/specs/resources/spec.md`
- `openspec/specs/architecture/spec.md`
- `openspec/specs/documentation/spec.md`

The companion's D1/D2/D3/D6/D7/D8 explain the overall feature. The contracts below and this change's deltas are sufficient for this stage; workers receive only their scoped excerpts. No implicit cross-change approval: review both plans; after this stage archives, refresh the companion's changed permanent dependencies and interface handoff and obtain current review before its apply.

## Goals / Non-Goals

**Goals:** bounded, transactional and testable repository/logging contracts; safe independently releasable format transition.

**Non-goals:** runtime activation, changing payload caps, transfer fairness, sink-ack delivery, ignored-file CLI/status, arbitrary SQL repair, new deletion authority or workflow-control edits. Until the companion lands, public behavior must still describe the old transfer cap, not advertise large-file support.

## Decisions

### F1. Policy and evidence

`internal/largefile` has no state/logger dependency. Export `RestrictedAboveBytes=int64(4294967296)`, `Snapshot` (mode, generation, reason, activation ns, optional applicable limit), finite `Evidence` (operation, origin, errno, known/requested bytes, attempted end, observed limit, generation), typed restricted/yield/deferred outcomes and a shared RW gate.

Classification traverses every joined/unwrap branch, with bounded cycle-safe traversal. Serious identity/corruption/permission/EIO/EROFS/ENODEV/ESTALE errors outrank ENOSPC/EDQUOT/recovery/admission, then cancellation, then qualifying capability evidence. Unknown/truncated traversal cannot establish capability. Only contextual actual guarded payload EFBIG at an attempted end above threshold or finite positive Linux soft RLIMIT_FSIZE below a known intended above-threshold size qualifies. HTTP failures, strings, bare/sync-only EFBIG without extent proof, zero/invalid/infinite limits and old product cap do not. Preserve joined error identity. Read current limits, never change them or probe disk; non-Linux reports unavailable.

#### Retained T01 interface and bounded traversal repairs

Three captured T01 turns produced a partial `internal/largefile` implementation.
T18 repaired it and the supervisor subsequently accepted both T18 and T01.
Before that repair, in `Classify`, an incomplete traversal
currently checks observed capacity or cancellation before checking the incomplete
flag. An unvisited serious branch can therefore be hidden by a lower-priority
observed branch. The classifier also uses type-level comparability before map
keying and equality: a statically comparable error struct with an interface field
holding `[]byte` is not value-comparable and can panic. T18 repairs these two
closely related traversal boundaries in the retained classifier and tests; it
does not require T01 acceptance or change the policy interface. Detected
serious errors and incomplete/cyclic traversal must fail
closed before returning capacity, cancellation or capability outcomes. Preserve
the original error and `ErrIncompleteErrorTree` identity, and keep complete
trees' existing serious → capacity/recovery/admission → cancellation → capability
ordering. Do not use unbounded `errors.Is` traversal during classification.

The repair regression constructs trees exceeding the 256-node budget with
observed ENOSPC or cancellation before a later, unvisited EIO; assert a
serious/incomplete outcome rather than deferred/yield or capability, including
the incomplete marker without invoking unbounded identity traversal on cyclic
inputs. Assert the same fail-closed boundary for a cycle with early ENOSPC or
cancellation. Guard both active-path map operations and shallow equality using
value-level comparability (or equivalent safe identity handling), including
the target; type-level comparability alone is insufficient. Non-comparable
nodes must still be walked and their shallow `Is` and unwrap branches considered;
when safe identity cannot detect a cycle, the existing node/edge budget must
terminate traversal as incomplete. Do not label every non-comparable node
incomplete merely because it cannot be keyed.

Regression cases use a value error struct with an `any` field holding `[]byte`,
as well as a directly non-comparable error: exercise an unknown terminal and
transparent wrappers around EIO and qualifying EFBIG, including a shallow `Is`
match, without panic. Assert the respective deferred, serious and restricted
outcomes, all-branch precedence and retained original cause. Exercise a
non-comparable cycle with an early lower-priority branch, asserting bounded
serious/incomplete behavior without unbounded `errors.Is` on the cycle.
Separately assert complete, acyclic joined ENOSPC/cancellation
and serious cases retain their prescribed outcomes and error identity. The
supervisor re-reviews all of T01 on the repaired tree, including its original
full assertions; T18 acceptance alone never substitutes for T01 acceptance or
Linux execution of the reader. Existing T01 attempts, limits and evidence remain.
After current product review, reconcile affected T18 and T01 with execution
order T18, T01, T02–T11, T19, T12–T17; T18 consumes its own bounded task turn, and T01 is
re-reviewed without another T01 worker. This ordering uses retained partial
interfaces, not a circular dependency or a budget reset.

### F2. Exact schema and unchanged existing formats

Freeze independent exact schema-9 and schema-10 DDL, not builders derived from new DDL. Validate application/source/allocation identity and complete prior schema before writes. Create schema 11 directly or upgrade 9/10 in one transaction; 9 creates unknown success, 10 preserves success. No entry/work rewrite, work-state renumber, checkpoint/intent format change, writable inspection or migration framework.

T02 also owns the format-dependent version dispatch in `LastReconciliationSuccess` in `internal/state/reconciliation_success.go`: valid schema 9 returns unknown; valid schema 10 and 11 use the validated success singleton; unsupported versions and malformed required history remain errors. Do not leave the schema-10 case dependent on `repositorySchemaVersion` after it becomes 11. Its host regression opens an independently frozen schema-10 fixture read-only, calls the public `LastReconciliationSuccess` reader and checks the exact saved timestamp, version and all repository artifact bytes before open and after checked close. Cover schema-9 unknown and schema-11 known/unknown/malformed cases alongside it. The later success-blocker task changes only the recording transaction, not this compatibility contract.

#### Blocked replan: schema task decomposition

The current T02 is not a bounded worker contract. `reconciliation_schema_test.go`
already contains independent frozen schema-9 DDL and `reconciliation_storage_test.go`
already exercises write, sync, commit-path, close and interrupted-journal recovery;
these must be retained and extended rather than replaced with weaker checks.
The following is a provisional decomposition, not approved task contracts:

1. Specify and implement the dormant schema-11 table/index definitions,
   singleton validation and concrete lifecycle data/SQL handoff; test valid and
   malformed standalone schema without changing the active repository version.
   The exact columns, indexes, constraints, typed method signatures and cursor
   semantics must be resolved against F3 and its dependent transactions before
   delegation, not invented independently by later workers.
2. Add independent frozen schema-10 fixture and public history-reader version
   dispatch; verify the saved timestamp, version and artifact bytes through
   read-only checked close, schema-9 unknown and malformed/future refusal. Keep
   the existing schema-9 fixture independent of current schema generation.
3. Integrate fresh schema-11 creation and atomic validated 9/10-to-11 writable
   upgrade and read-only 9/10/11 inspection using those definitions; assert
   preserved records, singleton defaults and identity/schema refusal before
   writes. Do not split the single migration transaction across workers.
4. Extend the existing fault/restart tests for both prior versions with error
   identity and valid prior-or-complete-11 recovery; preserve journal refusal
   and checked-close behavior. Reconcile upgrade/rollback documentation in T17.

These four pieces plus the existing 18 other tasks exceed the workflow limit of
20. Moving independent work to a separate prerequisite would alter the milestone
boundary; the dependent change already has 20 tasks and cannot simply absorb
it. Obtain a milestone-boundary decision, then produce exact scoped contracts,
dependencies, supported checks and journal reconciliation before review.
Until then the original T02 text is retained for traceability, not delegation.

T19 separately updates the existing guarded CLI compatibility regression after
T02 and T11. Its current fixture starts with a current repository and drops only
the success table to imitate schema 9; that would leave schema-11 tables behind.
Construct schema 9 from frozen prior-writer DDL independent of current schema
creation and validation, with the enrolled fixture identity and pending work.
Keep the fresh-current and unsupported-version cases distinct, retain checked
closes and offline-status, preservation, refusal and reopen assertions, and
expect writable upgrade to 11. The test-only fixture operates exclusively on
disposable storage; it is not a production rollback or repair procedure.

New strict tables/indexes:

- `large_file_policy`: required singleton; normal/restricted mode; positive generation/revision/diagnostic sequence; finite reason; nullable activation/limit; classification/requeue flags and keyset cursors; nonnegative ignored count/known-byte/unknown-count aggregates; overflow/recompute flag, cursor and checked accumulator. Normal has no activation/reason, restricted does. Validate combinations, SQL types and required singleton on open. Exhaustion is an error, never wrap.
- `ignored_large_files`: one source-relative path, generation, full validated observation identity (remote ID, validator, metadata signature), nullable exact size and nonnegative lower bound, finite trigger/policy reason, first/last meaningful observation times. Existing repository identity supplies source/allocation scope.
- `large_file_diagnostics`: monotonic event ID, bounded path/observation/size/evidence, delivery chunk cursor and removed-path tombstone. Retain pending transitions, prune acknowledged history. Fixed schema supports later sink acknowledgments; this stage never acknowledges enqueue as delivery.

### F3. Repository interfaces and transactions

All public methods take `context.Context`; pages are 1–128 rows with bounded byte sizes. Contract names below are fixed interfaces, not a requirement to invent a broad generic framework:

| Methods | Atomic contract / owner |
| --- | --- |
| `LargeFilePolicy`, `ActivateLargeFileRestriction` | read singleton; compare expected generation, persist evidence and classification cursor once; activation takes gate write side, then repository transaction |
| `DueWork(ctx context.Context, state int, nowNS int64, after WorkCursor, limit int) ([]Work, error)` | existing caller-facing signature retained; policy-aware SQL eligibility filter before ordering/LIMIT, owned by T05 |
| `IgnoreLargeFile`, `ClearIgnoredLargeFile` | compare current observation and policy generation; retire only matching content work; write ledger, increment independent revision, checked aggregate delta and transition event in one transaction |
| `ClassifyLargeFilesPage` | indexed keyset ≤128; generation-bound restart-safe classification, no full-table materialization |
| `ClearLargeFileRestriction`, `RequeueLargeFilesPage` | normal generation plus cursor committed first under gate; idempotent repeated clear; pages compare latest observation and cannot overwrite newer work/restriction |
| `LargeFileSummary`, `IgnoredLargeFilesPage`, `RecomputeLargeFileSummaryPage` | summary singleton, conservative overflow; cursor bound to identity/generation/**dataset revision**; stale cursor explicitly requires restart |
| `LargeFileDiagnosticsPage`, `AcknowledgeLargeFileDiagnostic` | event/chunk cursor ordered and compare-ack; tombstone survives removal, ack prunes only fully delivered records |

Except for the retained `DueWork` slice signature, each method returns typed structs and an error, retaining storage identities; mutations also indicate whether they applied vs stale/no-op. Page results include next cursor and completion; stale is not successful completion. `Summary` includes recorded ignored-row totals, classification/requeue/recompute/diagnostic-pending flags and eligible/unresolved states, not an unbounded list. During classification, totals describe committed ledger rows, not a claimed complete count of not-yet-classified observations; eligibility immediately excludes known oversized work and completion stays pending. T02 publishes exact column/types and exported data structs before lifecycle workers. Packets use concrete signatures from that handoff; material interface changes stop for reconciliation.

On ledger overflow retain MaxInt64/overflow=true; removals request bounded recomputation, never subtract from a saturated sum. Publish a recomputed total only at the unchanged revision; concurrent changes restart computation. Unknown lower bounds are excluded from exact-byte sum.

Insertion of the immutable outbox event belongs to the ledger transaction (T03), not the later delivery-query task. Activation/classification (T04), due-work eligibility (T05), clear/requeue (T06), page/recompute (T07) and outbox read/ack (T08) have separate owners. This replaces the former monolithic T03.

#### Immediate dispatch eligibility boundary (T05)

Use the existing `Repository.DueWork` interface, not a new optional API that current callers could bypass. `internal/reconcile/reconciler.go:nextDue` already consumes it; its interface and fakes do not change. T05 may replace the SQL construction in `repository.go` with a helper in `large_file_eligibility.go`. The helper exposes the same transaction-local predicate for T09 descendant queries.

For schema 11, evaluate the policy singleton, current committed `entries` observation and work in one SQL read snapshot. A restricted policy excludes only `WorkContent` rows for a current unencrypted file when (a) `remote_size_known=1` and `remote_size>4294967296`, or (b) an ignored ledger row for the active policy generation matches that current path and full observation identity. This includes contextual unknown-size ignores without treating arbitrary unknown sizes as oversized. Compare all F2 observation identity fields, not path or validator alone; provisional `scan_observations` never establish the filter. Missing observations, changed/stale ignored identity, exact-threshold and smaller/unknown-without-evidence files remain subject to the existing work rules, not silently discarded. Non-content work and encrypted precedence stay unchanged. Normal mode retains existing dispatch behavior; pending reset/requeue still blocks full success separately. Inspection of supported schema 9/10 retains the prior query without referencing schema-11 tables.

Apply the predicate **before** the SQL limit and cursor page, preserving `(due_ns,path)` ordering and exclusive `WorkCursor` semantics, a maximum 128 returned rows and checked storage-error identity. Never fetch one raw page and filter it in Go: an oversized prefix must not starve later small work. Use indexed work selection and path lookups, not tree-sized materialization. Required malformed/missing schema-11 policy is an error, never an implicit normal snapshot.

T05 regression fixture: enqueue at least 257 known oversized current file observations ahead of due small content plus directory/check work, in bounded batches. Immediately after activation with **zero classification pages** committed, every returned content item is eligible and small work appears on the first requested eligible page. Repeat after one ≤128-row classification page (unclassified oversized rows still remain), after checked close/reopen with pending classification, and after classification completes. Assert bounded/exclusive cursor pages, exact-threshold and unknown-size cases, matching vs stale ledger identity, encrypted/non-content behavior, and normal-mode legacy dispatch. Raw `GetWork`/`HasWork` continue to expose unresolved queued rows before retirement; classification pending and ignored evidence are not coverage completion. T04 hands off a committed activation generation/cursor; T05 hands off this predicate and regression to T09 scan/descendant integration and to the companion's runtime integration.

This is a query-snapshot eligibility fence, not a claim that previously selected/in-flight work is revoked. Runtime activation remains unwired here. Cancel/join and the publisher-lock→policy-gate→transaction new-intent fence remain the companion's responsibility before enabling runtime activation.

### F4. Scan and completion invariants

T09 scan commit calls transaction-local ledger helpers, never nested public transactions. Unchanged ignored observations do not recreate runnable work; shrink/version/rename/type/removal reclassify current observations; encryption precedence is unchanged. Reuse T05's eligibility predicate in `HasWorkBelow`, `DeferWhileDescendants` and the descendant check inside `CompleteDirectoryCheck`, retaining the latter two checks in their existing transactions. This lets eligible descendant work drain parents even before classification finishes, but ignored **presence** is never absence or full coverage. Do not weaken raw `HasWork`, deletion/absence queries or atomic full-success blockers to match eligible dispatch. Incomplete scans retain evidence and invalidate deletion proof as before.

`RecordReconciliationSuccess` adds ignored/classification/requeue blockers inside its existing transaction; normal policy without ignores is not itself a blocker. Preserve current uncertain-write latch contract and checked VFS/close error handling. Do not change scheduler result handling in this stage.

### F5. Finite logger contracts

Use components runtime/controller/dav/push/storage/worker/resource/reconcile/transfer/audit/maintenance/publisher/other. Class is none/network/authentication/tls/storage/configuration/policy/internal/canceled, separate from item/dependency/restricted/yielded outcome. Finite reasons: storage_identity/storage_io/capacity/large_file_capability/large_file_ignored/network_unavailable/throttled/authentication/tls/checksum/remote_version/protocol/admission/canceled/internal/none. Operations: poll/full_scan/transfer/publish/local_audit/remote_audit/maintenance/status/push/policy. Preserve `retry_after`; `event=recovered` closes only matching reason/operation.

Use fixed component×severity×reason×operation suppression buckets, first/last time and actionable summary fields, independent recovery and reserved allowance for unrelated errors. No arbitrary error attrs/per-path keys. Typed validated source-relative paths preserve legitimate secret-looking names and controls through JSON escaping; non-UTF-8 uses identified base64. Chunk typed path evidence losslessly into encoded records ≤2048 bytes including envelope; do not permit raw URL/error strings in that surface. Generic messages remain redacted/bounded. Sink-ack delivery is deferred, not pretended by ordinary logging.

Existing runtime/push sites adopt these fields via narrow adapters in T14; waiting retains actual cause. No scheduling rewrite, pump lifecycle or new activation.

### F6. Bounded development fixture tools, not production faults

Split fixture implementation from the dependent Compose wiring task. A Go
development-only DAV reverse proxy under `scripts/large-file-fixture/dav`
defaults to pass-through for the disposable Nextcloud. An isolated fixture-control
surface toggles injection of one fixed source-relative file into bounded
PROPFIND fixtures (exact size 41690460664, fixed strong validator); its GET
counter never serves GiBs. Keep request/response caps and only accept the
fixture root/depth shapes needed by the runner, rejecting partial/aliased
fixtures rather than fabricating complete absence evidence. Real small updates
still proxy to Nextcloud. Do not log secrets or add a production runtime switch.

The stopped `scripts/large-file-fixture/seed` tool loads the fixture config,
requires a matching disposable fixture manifest, uses `volume.Open`,
`state.OpenRepository` and ordinary publisher replay, then calls the F3
activation boundary with a fixed typed contextual fixture evidence record.
It requires exclusive writer, checked close and preexisting enrollment; no
direct SQL, enrollment reset or mutation through the service socket. Its Linux
test proves live-writer refusal and persisted restriction/reopen. These tools
are not installed in the production image. The dependent runner wires proxy
and harness services, stable source URL/TLS and isolated controls; this stage
does not add them to the current Compose scenario order.

## Migration Plan

Stop old binary, coherently back up **whole allocation** and protected config/secret by existing safe procedure, retain old digest, reopen as UID/GID 1000:1000. Interrupted migration recovers valid 9/10 or complete 11. Prior readers refuse 11; downgrade only stopped, preserving current evidence and restoring whole pre-upgrade backup (post-backup progress lost), never database-only restoration, re-enrollment or state deletion.

## Evidence and Risks / Trade-offs

- Each task includes host fake/VFS tests; Linux upgrade coverage adds real guarded directory evidence, not Compose or power-loss simulation.
- Full `go test -race ./...` is **Linux** under helper command-identity routing. On macOS the helper uses its local pinned `golang:1.27.4` Linux ARM64 container; native Linux needs no Docker for storage tests. Focused host package commands are distinct and are not Linux evidence.
- Logger byte/field and suppression assertions are separate tasks before adapter work. No claim external collectors retain every event.
- Dormant restriction APIs are exercised by fixtures only; companion must wire shared gate into publisher before runtime activation. Independent shipping changes format but not large-file eligibility.
- Final unit/Linux, vet/lint/workflow, existing full Compose and offline pinned-container documentation checks remain mandatory even for this prerequisite. Missing tools/image/space and skipped tests are not passes.
