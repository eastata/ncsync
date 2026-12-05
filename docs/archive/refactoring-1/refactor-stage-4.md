# Stage 4 — Bounded replacement engine

**Session rule:** only the selected ID is authorized. Apply the
[overview](refactoring-plan.md) validations and handoff, then **stop**. Gate 3 is
required before 4.1; each later ID needs its predecessor's local gate.

## Context and boundaries

Load agreed repository/publisher/runtime interfaces plus the proposal discovery/
absence/transfer sections relevant to the selected ID. Inspect existing DAV,
syncer, resume, push and scheduler fixtures only as needed. Primary requirements:
REC2–5, DATA4, DEL1–4, RES1/3/5–7; cases S04–9, N04/N07, R01–11, F01–4,
C03–6, O01–3/O05. Keep development/test entry points isolated until 4.6. No content
audit/orphan maintenance or platform work; those belong to stages 5/6.

Source entry points: `internal/dav/{client,list}.go` for 4.1;
`internal/reconcile/` and repository work APIs for 4.2/4.5;
`internal/transfer/`, staging and DAV download tests for 4.3;
`cmd/ncsync/loop.go`, `internal/push/` and their integration tests for 4.4;
`cmd/ncsync/{cli,runtime}.go`, publisher integration and the primary-path test for
4.6. The former direct-write PoC syncer/state store are removed at cutover.

## 4.1 — Streaming validated DAV observations

Replace slice decoding with bounded streaming XML into provisional repository
observations. Validate origin/root/depth, decode href once and detect aliases,
duplicates, traversal, encoded separators and local case/normalization collisions.
Parse response/propstat statuses, distinguishing required/optional properties.
Malformed/truncated/error/oversized listings are incomplete, never authoritative
absence. Keep source metadata gaps distinct from access/listing errors.

**Local validation:** parser/proxy fixtures for all invalid cases and legal spaces,
`%`, Unicode/XML characters/literal encoded-looking names. Optional checksum gaps
are acceptable; missing required properties are not. Wide/deep/over-limit inputs
stay bounded; incomplete scans cannot commit absence/coverage. Standard checks;
handoff and **stop before 4.2**.

## 4.2 — Persistent bounded reconciliation

Replace recursive goroutines/tree maps with indexed work/due batches, simple
bounded worker loops and disk-backed scan generations. Separate scan/content/
coverage completion. Pre/post directory observations and durable dirty descendants
prevent old parent etags hiding failed/unfinished work. Use round-robin classes,
oldest-due work and item cooldowns; coarse admission adjustments, no general
scheduler. Transfer outcomes may be fixture-fed until 4.3.

**Local validation:** changing parent/children, a permanently failing/changing item,
access loss, restart and unchanged etags preserve unresolved work while stable
items progress. Full metadata population/wide/deep fixtures bound queues/goroutines/
descriptors on minimum profile. Rebuild/reopen fixtures also verify that unchanged
unowned observations enqueue content and nested-directory work without restoring
ownership from source metadata. Standard checks; **stop before 4.3**.

## 4.3 — Validated transfers and version-bound resume

Route ordinary/resumable GETs through shared admission, private staging and sole
publisher. Bind strong versions when available; validate response encoding/body
bounds/size/range/validator/server checksum and always retain a local digest.
Checkpoint identity includes mirror/source/object/version and verified durable
prefix. Missing reliable size/validator uses agreed bounded reduced assurance,
never invented proof/permanent invisibility. Reuse correct range/prefix algorithms;
replace string-matched error classes. Do not add audit scheduling.

**Local validation:** range/version/body/checksum errors, ignored Range, checkpoint
corruption, disconnect/restart, quota/cancel and healthy multi-hour slow transfers.
Old content survives; net progress and small-file/discovery fairness remain. Real
4 GiB download/checksum/resume/replacement/restart and 2/4-GiB offsets, including
supported ARMv7 runtime checks. Standard checks; **stop before 4.4**.

## 4.4 — Independent polling/full enumeration and push

Wire mandatory incremental checks and resumable full enumeration bypassing etag
pruning, independent of healthy push. Adapt OCS/push credentials, transports,
admission and controller retries; preserve coalescing/reconnect catch-up without
competing retry authority. Keep scan freshness distinct from content audit.

**Local validation:** healthy-heartbeat silent event loss still discovers changes;
push bursts/reorder/disconnect and scheduled work remain bounded and fair. Full
scan bypasses unchanged etags, resumes after restart and obeys shared retry/request/
socket/rate limits. Real Nextcloud push/poll tests and standard checks pass.
Handoff and **stop before 4.5**.

## 4.5 — Absence confirmation and deletion policy

Persist candidates scoped to identity/config policy and complete observations;
remove only owned entries through publisher. Proposed normal policy: two independent
complete observations ≥10 minutes apart and 24-hour grace. Suspected bulk loss
(>100 entries, >10%, or populated root becoming empty) extends to 72 hours and a
fresh scan at expiry. Count descendants; repeated identical scans retain candidate
generation. Reappearance, identity/access uncertainty and policy changes invalidate
evidence. Disable cancels removals; enable starts fresh confirmation despite old
etags. Preserve inaccessible/E2EE/excluded/local-only content with truthful coverage.

**Local validation:** fake-time plus restart at every threshold/hold boundary,
clock jumps, transient empty root, root reuse/move, access/E2EE transitions,
policy toggles, rename/type/bulk changes and unknown descendants. No premature
deletion; persistent genuine absence eventually follows policy without approval.
Other work progresses during holds. Standard checks; **stop before 4.6**.

## 4.6 — End-to-end cutover and removal of old paths

Connect primary commands, truthful coverage/durable progress/shutdown and documented
`sync-once` results for failures/exclusions/future holds. Validate the integrated
candidate on isolated fixtures before selecting it as primary. Remove superseded
scheduler/syncer/state bypasses and unsafe assertions, retaining useful regressions.
Document explicit PoC migration/rollback and update current architecture/user docs.
Do not implement missing maintenance to make pending audit coverage look complete.

**Local validation:** real Nextcloud/proxy initial/update/empty/rename/type/delete/
resume/cancel/restart scenarios through candidate then primary entry point; no
direct writer bypass. Confirm policy-driven changes to old tests. Standard checks.

## Cumulative gate 4 and stop

Verify all 4.1–4.6 evidence together: listing/absence safety, source/root identity,
durable dirty work, fair retries/transfers, silent push-loss recovery, 4-GiB bounds
and minimum-profile large metadata behavior. Deletion/removal failure prevents
false parent/full-reconciliation success. Full 4-TiB I/O is waived and unverified;
audit coverage remains pending for stage 5. Record engine contracts/cutover evidence, eligible
next ID **5.1** and **stop; do not start stage 5**.
