# Abandoned large-file approach

## Decision

On 2026-12-09 the user canceled both `large-file-restricted-mode` and
`large-file-state-foundation`, including further implementation and replanning
of that architecture. They remain records of a failed approach, not prerequisites
for future work. Historical requirements, accepted tasks and passing checks do
not override this cancellation.

Replacement planning input:

- [Requirements and simplest proposed solution](../../replanning/large-file-support/requirements.md)
- [Prompt for a new OpenSpec planning session](../../replanning/large-file-support/planning-prompt.md)

## Why it failed

The actual incident was an application-imposed payload ceiling on storage that
was reported to support large files. The plan coupled removing that ceiling to
a capability-management product unnecessary for the core goal:

- persistent restricted mode, generations, ignored observations and requeue;
- new schema, migration and compatibility obligations;
- dispatch and publication fences, parent-completion changes and recovery CLI;
- durable diagnostic delivery, logger redesign and bespoke fixture tooling;
- new scheduling/fairness behavior.

Each additional guarantee created cross-layer dependencies and more tests.
The foundation did not itself enable a single large transfer. Its 19-task plan
and the companion's 20-task plan still contained an infeasibly broad schema
task. The handoff proposed further splitting while preserving all accumulated
scope. That optimized task packaging instead of questioning the product scope.
Worker budgets exposed the problem; they were not the root cause.

Even the first isolated policy classifier needed repeated repairs for joined
errors, cycles and dynamic comparability, before any payload cap was removed.
That complexity was a consequence of inventing service-wide capability policy.
Ordinary filesystem errors do not require that machinery.

Useful findings survive: hidden staging admission and audit limits, cleanup
starvation above batch budgets, signed arithmetic hazards and lossy runtime
diagnostics. Those are a checklist, not an obligation to reuse the old design.

## Rollback and preserved evidence

- At cancellation, the only implementation was four untracked files in
  `internal/largefile/`; the execution journal attributes them to T01/T18.
  They were not wired into production.
- Those files were moved byte-for-byte to `implementation/*.go.txt` here.
  They no longer form a Go package or participate in builds/tests.
- No state migration, transfer-cap removal or production runtime integration
  from these changes had been implemented. Existing schema 10 and its earlier
  schema-9 compatibility were not rolled back.
- The restricted-mode addition to the permanent engineering functional-test
  plan was removed, restoring that section's pre-approach content.
- Original proposals, designs, task details, delta specs, journals, reviews,
  handoff and check logs remain in the two original change directories.
  Their historical statuses are preserved, not rewritten to fabricate a clean
  execution history. Cancellation notices supersede their continuation text.
- No unrelated changes or git history were reset. No production data was
  touched. This is a source rollback, not a deployed binary/database downgrade.

Original evidence:

- `openspec/changes/large-file-state-foundation/reports/replan-handoff.md`
- `openspec/changes/large-file-state-foundation/reports/execution.json`
- both changes' proposals, designs, tasks, specs and reports.

Do not resume either journal or treat an old passing check as evidence for the
replacement solution.

## Rollback checks

- Host macOS `go test ./...` passed after removing the abandoned package
  (most package results were cached).
- `git diff --check` passed.
- The permanent engineering specification matches its pre-approach
  `f341273` content exactly.
- No Go source imports `internal/largefile`; no source files remain in that
  package directory.

No Linux storage, integration or real large-stream verification was run for
this rollback. Existing production payload caps remain unchanged; removing
them belongs to the new, separately approved implementation.
