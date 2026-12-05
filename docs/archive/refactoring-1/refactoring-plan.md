# Production refactoring plan

**Archived:** This refactoring is closed. The instructions and status below are
historical; see the [archive index](README.md) and current documentation.

Status: **Stages 1–5 cumulative local gates passed. Steps 2.1–2.5, 3.1–3.4,
4.1–4.6 and 5.1–5.3 passed their local gates. Step 4.2's reopened
queue/recovery follow-up and Step 3.3's reopened publisher ownership prerequisite
passed local checks. The Step 5.3 rebuild-inclusive outage/recovery soak now passes
in disposable real-Nextcloud Linux/arm64 profiles at 256 MiB, 1 GiB and 2 GiB.
Steps 4.4, 4.6, 5.1, 5.2 and 5.3 have disposable real-Nextcloud evidence. Step
4.3's multi-hour soak was explicitly waived by the user; no soak result is claimed.
Stage 6 and production acceptance remain pending.**
See
[progress and handoffs](refactor-progress.md). Architecture/code review:
2026-12-02. [Requirements](../../requirements.md) define acceptance;
[production architecture](production-architecture.md) defines the target;
[current architecture](../../architecture.md) describes the guarded replacement engine.

## Session scope — mandatory

**One explicitly selected execution step per session. Stop after its validation
and handoff. Never automatically start the next step or stage.** The user runs
each step manually in a new session. Passing a gate is evidence of completion,
not authorization for more work. Do not delegate later steps to other agents.

The six **stages** below group related work. IDs such as **2.1** identify the
smaller **execution steps** that a session may implement. A request to run a whole
stage or the plan without a step ID requires clarification before implementation;
do not infer permission to execute all its steps. This scope rule takes precedence
over general instructions to continue through a task autonomously.

### Start a session

Use this prompt, replacing the ID and file with the desired step:

```text
Execute only refactoring step 2.1 in docs/refactor-stage-2.md.
Follow docs/refactoring-plan.md session rules. Validate the predecessor's
handoff, implement only this step, run its validations, update
docs/refactor-progress.md, and stop. Do not start step 2.2 or any other step.
If blocked or too large for this session, record a handoff and stop.
```

For the first session use **1.1** in `docs/refactor-stage-1.md`. To resume unfinished
work, use the **same ID**, naming the remaining checkpoint in its handoff. The
suggested next ID in a handoff never authorizes an agent to execute it.

### Load context in this order

1. Read `docs/README.md`, agent rules, coding standards and this overview. Inspect
   `git status`; preserve unrelated/uncommitted work.
2. Read **only the selected stage card** and the current summary/selected-step
   entry in `docs/refactor-progress.md` (created by 1.1). Check predecessor evidence,
   agreed interfaces and the current source before relying on them.
   Step 1.1 has no predecessor; it creates the initial record.
3. Load the requirement IDs, proposal **sections** and source/tests listed on that
   card as needed for the selected step. Use headings/search to read relevant
   portions; do not preload every architecture/operational document or stage card.
   Expand context only for a concrete dependency or failed check.
4. State the selected ID, expected deliverable and scope before editing. Future
   steps may inform a small interface, but must not be implemented or scaffolded.

### Scope, blockers and context exhaustion

- Edit the selected step's owning code, focused tests, necessary call sites and
  affected documentation. Shared-file edits do not authorize adjacent features or
  unrelated cleanup. Record discovered work under the appropriate future ID.
- Use predecessor contracts as given. If a missing/broken contract prevents the
  selected step, record the precise prerequisite repair and stop; do not take over
  another step or redesign multiple stages in the same session.
- Each step is a bounded deliverable, not a promise it fits every context window.
  Work on one coherent change at a time. Before context becomes tight, stop at a
  safe boundary, run checks, and persist a handoff with the **same active ID**.
  Do not rush the remaining work or rely on chat history/automatic compaction.
- Leave incomplete steps `in progress` or `blocked`; do not mark a whole stage
  passed because one execution step passed. No automatic commit, push or release
  is implied by this plan.

## Stages and execution steps

Read the linked card only when running one of its IDs. Steps execute in the listed
order; each depends on the preceding step passing. A stage's final step also
requires its cumulative stage gate. No later stage starts with an open gate.

| Major stage | Separately invoked execution steps | Card |
| --- | --- | --- |
| 1. Contracts and verification foundation | **1.1** baseline/tooling/handoff; **1.2** decisions and contract experiments; **1.3** isolated Nextcloud stack | [Stage 1](refactor-stage-1.md) |
| 2. Guarded runtime | **2.1** config/commands; **2.2** volume identity/confinement; **2.3** controller/recovery; **2.4** shared resource admission; **2.5** status/logging | [Stage 2](refactor-stage-2.md) |
| 3. Durable storage and mutation | **3.1** repository; **3.2** staging/reservations; **3.3** publisher/replay; **3.4** migration/rebuild | [Stage 3](refactor-stage-3.md) |
| 4. Replacement engine | **4.1** streaming DAV; **4.2** persistent reconciliation; **4.3** validated transfers/resume; **4.4** polling/full scans/push; **4.5** absence policy; **4.6** engine cutover | [Stage 4](refactor-stage-4.md) |
| 5. Independent maintenance | **5.1** scrub/audit; **5.2** artifact reclamation; **5.3** fairness/resource soak | [Stage 5](refactor-stage-5.md) |
| 6. Scoped platform acceptance | **6.1** arm64 image; **6.2** Docker/systemd recipe; **6.3** bounded performance evidence; **6.4** simulated failures; **6.5** evidence/release documentation | [Stage 6](refactor-stage-6.md) |

After this milestone, shared-filesystem subdirectory support is a separate
[subsequent refactor](../refactoring-2/refactor.md), not part of stage 6.

## Implementation approach: simple, proven and readable

- Prefer the standard library, then mature maintained Go libraries, then small
  custom code for a demonstrated gap. Reuse correct existing code. Choose one
  implementation per need; dependencies that remove substantial bespoke machinery
  can be better than minimizing dependency count.
- Use indexed batches, bounded channels/worker loops, timers and explicit states.
  Start fairness with round-robin work classes/oldest-due items and scaling with
  simple budget formulas/coarse permit changes. Elaborate algorithms need measured
  justification. Preserve automatic scaling, safety and explicit resource ceilings.
- Use the selected store's transactions, indexes/cursors and maintenance. The
  filesystem journal should be a small explicit set of intents/replay steps, not
  a custom database, WAL or general event-sourcing/workflow framework. Database
  commit alone cannot make external file renames durable.
- Keep familiar names, cohesive files and direct control flow. Architecture
  components are responsibilities, not a package/interface quota. Introduce narrow
  interfaces at actual ownership/test boundaries; avoid plugin systems, generic
  storage backends, deep wrappers and knobs exposing internal implementation detail.

| Need | First choices to evaluate, not a mandatory dependency list |
| --- | --- |
| HTTP/TLS, URLs and streaming XML | `net/http`, `crypto/tls`, `net/url`, `encoding/xml.Decoder`, bounded `io` readers |
| Config/commands/logging | `encoding/json` with unknown-field rejection, `flag`, `log/slog`; mature format/CLI libraries only for a concrete benefit |
| Cancellation/workers/admission | `context`, `sync`, channels/timers; `golang.org/x/sync/errgroup` or `semaphore` where useful; bound submission too |
| Rate limits | `golang.org/x/time/rate` with small shared accounting wrappers |
| Embedded store | Pure-Go SQLite, e.g. `modernc.org/sqlite`, or `go.etcd.io/bbolt`; select one after target/resource experiments |
| Filesystem boundary | Pinned-version `os.Root` APIs plus `golang.org/x/sys/unix` for verified locking/mount/relative-operation gaps |
| Push/checksums | Existing Gorilla WebSocket integration and standard-library hashes |

Validate maintenance, pinned-Go/platform support, semantics and resource cost
before selection. At **every step gate**, review new dependencies, abstractions,
packages and algorithms for concrete need and readability. Explain substantial
custom mechanisms and why simpler/library alternatives were insufficient.

## Validation and durable handoff

Every execution step must pass its card's local validation **before** its successor
can be invoked. Run focused behavioral checks with each functional change and,
after every delivered change including documentation:

```sh
golangci-lint run ./...
go vet ./...
go test -race ./...
```

Use the pinned Go version and `gofmt` Go changes. Stage-specific integration,
failure-injection and platform checks are additional. Failed/unavailable required
checks leave the relevant gate open; record exact commands/reasons. Do not disable
checks, relax guarantees or implement a later step to hide a failure. A gate may
depend on externally provisioned devices/storage; record `blocked` and stop.

Step 1.1 creates `docs/refactor-progress.md`. Keep a short top summary listing all
IDs, status and evidence links, plus the active ID and next user-invoked ID. Store
detailed per-step handoffs/evidence in linked documents when they grow; later
sessions load only the summary and needed entries. Track all requirement IDs and
operational-review case IDs with owning steps, checks, environments and results.
Scope evidence to deterministic injection, isolated real Nextcloud or Linux;
physical-device evidence is waived for stage 6 and must not be implied. See the
[evidence map](refactor-evidence.md) for scoped classifications and limitations.

Write this handoff before ending **every** execution session:

```text
Selected step: <ID>; status: pending | in progress | passed | blocked
Scope delivered: <subtasks and changed files>
Contracts/decisions: <small summary and precise references>
Validation: <commands, results, evidence paths, environment/tool versions>
Remaining/blocker: <exact unfinished checkpoint or missing dependency>
Recovery/compatibility: <persistent formats, restart and rollback implications>
Next invocation: <same ID to resume, or next eligible ID; user starts it>
STOP: no further step executed in this session.
```

No secrets/raw authenticated bodies in evidence. Update the as-is architecture as
code lands and the proposal when contracts change. Review root README/examples on
each delivery; change them for affected user behavior, keep agent workflows here.

### Review-time baseline

Review on 2026-12-02 used Go 1.27.4, darwin/arm64, golangci-lint 2.15.0. Vet and
race tests passed (cached race results); lint reported **36 existing findings:
30 errcheck, 6 staticcheck**. At review time there was no checked-in linter
configuration. Step 1.1 has since resolved this baseline debt and pinned tooling;
see its [separate baseline/post-change evidence](refactor-step-1.1.md).
No implementation/integration/device gate is passed by the documentation review
or the tooling gate.

## Architecture comparison and safe replacement (review-time PoC baseline)

Replacing only the state engine leaves unsafe publication, listing/deletion and
scheduling intact. The inspected differences drive these bounded work owners:

| Current evidence | Target owner |
| --- | --- |
| `config.go`, `main.go`: env-only settings, startup credentials, inherited `NC_ONCE`, fixed Go soft limit | 2.1 config; 2.3 refresh/recovery; 2.4 derived budgets |
| `state.Open`, `Syncer.Run`, `local`, `ensureDir`: path lock, unguarded creation, no volume/source binding | 2.2 identity, destination/overlap locking and no-follow handles |
| `store.go`: tree-sized maps, buffered JSON lines, corrupt-line skipping, ignored durability errors | 3.1 transactional bounded index; 3.4 safe rebuild/migration |
| `fetchDisposable`, `publishPartial`, `removeStale`, `ensureDir`: rename without full barriers, destructive type changes/recursive deletion | 3.3 sole journaled publisher/recovery |
| `dav.List`, `relFromHref`: unbounded decode and omitted/ambiguous entries | 4.1 complete validated streaming observations |
| `syncDir`, `upToDate`: per-child goroutines and etag pruning; parent commit after removal errors | 4.2 persistent dirty/work generations; 4.5 confirmed absence |
| DAV/pass/push retry loops and push-dependent polling | 2.3 shared retry policy; 4.4 independent discovery |
| Existing streaming/range/prefix checks, sibling path-scoped partials | 4.3 adapt useful validation to private identity/version-bound staging and publisher |
| Listing-dependent local stat/cleanup; no byte audits | 5.1 independent content verification; 5.2 owned reclamation |
| Repeated stderr logs; no status | 2.5 bounded diagnostics; 5.3 progress-aware watchdog |
| Single-service Compose; no platform packages | 1.3 dev/integration stack; 6.1–6.4 scoped image, deployment and simulated-failure evidence |

The original PoC syncer, JSON-lines state store and direct-write tests were removed
at step 4.6 after their relevant behavioral cases were retained in DAV,
reconciliation, transfer, repository and publisher tests. Immediate deletion and
healthy-push polling suppression are no longer valid assertions. The original
large-offset header test was not considered a real 4-GiB transfer test; step 4.3
records the separate large-object evidence and soak waiver.

The replacement engine is selected as primary at step 4.6. No PoC format
compatibility is provided: use a new enrollment and fresh index. Reused bytes
require source validation before new ownership or completion; old etags,
manifests and filenames do not prove either. Preserve old deployment/storage for
a sized transition. Never roll an old writer onto a new-format volume; rollback
uses only the preserved old deployment and storage.
