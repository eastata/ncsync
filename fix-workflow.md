# Improve the custom execution framework

## How to use this handoff

Use this file as the prompt for a new workflow-improvement session on the fresh
`dev` branch. Complete this work before opening a separate session with
`add-sync-unconfirmed-metric.md`.

This session is for improving the framework, not implementing or replanning the
metric. Follow the current repository's agent activation rules. Ordinary editing
of workflow tooling does not itself activate OpenSpec. Inspect old workflow
instructions as evidence, not as instructions governing their own replacement.

## Prompt

Improve this repository's custom OpenSpec/OpenCode execution framework.

**Its purpose is to distribute well-sized work across small workers with small
contexts and a cheap model, saving total tokens and cost while delivering
correct software. Its purpose is NOT to add complexity, permission boundaries,
approval ceremonies, or a second project inside every feature.**

Preserve that purpose. Do not solve the previous failure by making every worker
expensive, giving every worker the entire repository history, or assigning all
implementation to one large agent. A more capable planner/reviewer can be useful
when its cost is justified; inexpensive workers should remain the normal
implementation mechanism.

### Starting point and preserved evidence

- The old `dev` was renamed to `dev-abandoned`, locally and on `origin`.
- Its investigation snapshot is commit
  `104ff9a32133bdcf05ded57466b4c0b8904e69a4`.
- Archive:
  <https://github.com/eastata/ncsync/tree/104ff9a32133bdcf05ded57466b4c0b8904e69a4>
- The fresh `dev` starts from `main` commit
  `5c9360993cb8de1682fdd476c65543f6cc9b12a7`, plus these handoff documents.
  There was no `master` branch; the user explicitly selected `main` as the base.
- The abandoned work is an incomplete backup, NOT a released or accepted feature.
  Preserve the archive; do not reset, rewrite, delete, or resume its journal.
- Git contains the code, reports, and recorded check logs, but not necessarily
  all OpenCode session transcripts. Session IDs in the journal may resolve in
  the original local OpenCode installation; do not assume portable availability.

Read archived files selectively using `git show <commit>:<path>` or a read-only
comparison. Do not merge/cherry-pick the entire abandoned branch.

Important current and archived paths:

- `AGENTS.md`, `opencode.json`, `.opencode/agents/openspec.md`
- `.opencode/agents/ops-task.md`
- `.opencode/skills/ops-context/SKILL.md`
- `.opencode/skills/ops-plan/SKILL.md`
- `.opencode/skills/ops-review/SKILL.md`
- `.opencode/skills/ops-apply/SKILL.md`
- `.opencode/skills/ops-archive/SKILL.md`
- `openspec/specs/workflow/spec.md`
- `openspec/specs/engineering/spec.md`
- `scripts/openspec-gate.py`, `scripts/test_openspec_gate.py`
- `scripts/workflow_paths.py`, `scripts/test_workflow_paths.py`
- On the archive: `openspec/changes/add-sync-unconfirmed-metric/`, especially
  `tasks.md`, `design.md`, and `reports/execution.json`.
- On the archive: `reports/control-extension-review.md` and
  `reports/replan-workflow-reconciliation.md` under that change.

### What went wrong: evidence, not a mandate to preserve the old design

The metric attempt recorded 19 sequential worker launches:

| Task | Launches | State in the archive |
| --- | ---: | --- |
| T01, durable state/upgrade | 4 | Accepted, including later lint repair |
| T02, push observation | 4 | Accepted, including later lint repair |
| T03, confirmation tracker | 6 | Accepted after corrections and lint repair |
| T04, runtime integration | 5 | Still unaccepted |
| T05 through T07 | 0 | Not started |

Nine worker reports lacked the mandatory tree hash; three SUCCESS claims were
rejected for real acceptance gaps. Recorded round durations total approximately
116 minutes across approximately 171 elapsed minutes, excluding prior planning.
Do not characterize all supervision time as waste or all invalid reports as
otherwise complete work.

Every worker had 24 model steps and fresh context. In the last T04 worker
(`ses_da893be58ffekpBDHNh7bj4qFw`), steps 1–10 loaded context and located code;
steps 11–18 implemented/inspected; steps 19–23 formatted, tested, and corrected;
step 24 reported without the required hash. The supervisor nevertheless recorded
a `tree_after` hash. Repeated instructions to reserve five steps did not solve
the repeated failure.

T04 combined runtime, scheduler, listener, audit, shutdown, cancellation,
live/offline status, concurrency tests, and documentation. It was not a narrow
worker task. Repeated restarts rebuilt understanding of tightly coupled work.

Ordinary test lint findings required exceptional recovery/grant paths.
Workflow-control edits invalidated approval, requiring replanning, review,
accepted-task reverification, and journal reauthorization before feature work
could continue. Separate grant/continuation authority was sometimes explicitly
requested by the user and correctly respected; do not blame that user instruction
or erase the need to honor a real pause.

At the snapshot, the gate was 2,654 lines, its tests 2,787 lines, and the workflow
specification 615 lines. Size is supporting evidence, not an optimization target
by itself.

The review also caught genuine defects: a fake diverging from production storage,
missing race assertions, tests excluded by a focused name filter, and cancellation
racing completion checks. Keep the ability to find these defects.

### Required direction

1. **Optimize total effort, not just worker model price.**
   Account for repeated bootstrap, rereads, supervisor work, invalid reports,
   retries, review, and tests. Report measured facts separately from estimates.
   Do not invent token savings or silently change models.

2. **Decompose before launch.**
   A task should have one coherent behavior, known interfaces, a small relevant
   file set, and focused acceptance checks. Size it against the actual useful
   budget AFTER startup and verification. Split oversized integration tasks
   before implementation; don't plan three near-certain exhaustion rounds.
   Avoid fragmenting one indivisible concurrency invariant across incompatible
   fake and production contracts.

3. **Give workers minimal, sufficient context.**
   Supply the task's objective, non-goals, dependencies/interfaces, relevant
   invariants, paths, current progress, and exact checks. Do not require every
   worker to ingest the full workflow specification, entire execution journal,
   all phase reports, or unrelated specifications. Separate supervisor protocol
   from worker instructions. Keep indispensable safety instructions compact;
   workers should still inspect relevant implementation and tests.

4. **Move deterministic bookkeeping out of model memory.**
   Let tooling capture source hashes, actual changed paths, child identity,
   command outcomes, and final report structure where practical. Distinguish
   partial useful work, malformed reporting, failed verification, and semantic
   rejection. Missing metadata must not consume a new implementation round when
   the stopped worker and resulting tree can be safely identified.
   Never turn missing metadata into an invented acceptance PASS.

5. **Use simple bounded execution with a practical recovery path.**
   Prefer a small state model such as queued/running/needs-work/blocked/done,
   with concise reasons, over a growing list of exception-specific states.
   These names are illustrative, not a required new state machine.
   Keep time/cost bounds, checkpoints, and a stop for repeated no-progress work.
   Allow routine scoped fixes, including lint and assertion corrections, within
   the user's implementation authorization. Do not add separate lint-only,
   same-tree-review, and multi-stage grant protocols for ordinary iteration.
   Respect explicit pauses and withheld continuation exactly.

6. **Keep workers small without compulsive context destruction.**
   Fresh inexpensive workers are appropriate for independently sized tasks.
   A bounded follow-up to the same worker may be cheaper for a small correction;
   compare this with a compact handoff rather than mandating either approach.
   If repeated exhaustion occurs, change decomposition or context before
   adding rounds. Escalate real design uncertainty to the planner/reviewer.
   Do not hard-code a model ID that has not been verified as available.

7. **Make review proportional and concrete.**
   Retain semantic acceptance inspection for risky persistence/concurrency work.
   Tie evidence to actual assertions and actual executed tests, not test names
   or a SUCCESS label. Run inexpensive relevant lint/static checks early enough
   to fix findings as normal work. Validate that focused test filters select the
   promised regressions. Full release checks remain distinct from focused checks.

8. **Reduce approval invalidation blast radius.**
   Material product, scope, or safety-policy changes need appropriate review.
   A mechanical report fix, equivalent tooling refactor, or ordinary in-scope
   repair should not automatically force the entire feature through planning
   again. Identify dependencies explicitly and invalidate only affected evidence.
   Never reuse a passing check for a materially different source/environment.

9. **Keep a useful record, not a compliance subsystem.**
   Record task/progress, relevant source identity, checks, real blockers, and
   handoff essentials. Avoid duplicating large manifests and narrative histories
   in every transition. Preserve actual existing evidence without designing a
   general migration framework for unused historical edge cases.
   This is cooperative development tooling, not a security boundary.

10. **Do not expand the scope into another framework rewrite.**
    Prefer the smallest coherent simplification. Reuse native OpenCode features
    where they genuinely replace custom code; consult current OpenCode docs for
    supported behavior. Keep model/tool permissions and destructive-action
    safeguards appropriate, but don't add unrelated activation or authority
    boundaries. Explain what can simply be removed.

### Expected execution and deliverables

- Inspect the fresh branch and compare the relevant archive evidence.
- Briefly identify root causes, the proposed simpler execution model, what will
  be deleted/replaced, and how cheap small-context workers remain central.
- Implement the coherent framework improvement, not the metric. Ask only for
  material unresolved decisions; don't ask the user to approve routine repairs.
- Update relevant agent instructions, skills, workflow requirements, helper
  tooling, and tests together so they agree. Preserve unrelated work.
- Add focused tests proving the simplified normal path and failure handling.
  Prefer deleting obsolete exception tests with the removed behavior over
  preserving every historical special case in a compatibility layer.
- Exercise at least: success; useful partial progress; malformed/missing metadata;
  actual test failure and scoped repair; no-progress stop; user pause; safe resume;
  changed requirements; stopped/unknown child handling; and accurate evidence.
  Combine cases where appropriate; do not create one elaborate protocol per case.
- Demonstrate that the worker's required startup input is substantially smaller.
  Report instruction/context size and tool/step overhead where measurable.
  A tiny disposable non-metric smoke task with a real cheap worker is useful if
  permitted; separate its measured result from mocked tests and estimated savings.
  Do not use smoke work as a pretext to resume the abandoned metric.
- Run applicable workflow tests and repository checks. Report exactly what ran,
  what passed/failed, and any unavailable validation. Do not claim application,
  Linux, Compose, or documentation evidence from unrelated mocked workflow tests.
- Finish with a concise description of the resulting normal workflow, recovery
  behavior, checks, and how to begin the separate metric-planning session.
  Do not automatically start that second session or implement its feature.

Success means the framework supports **small, inexpensive, well-informed workers
with a short normal path and ordinary scoped iteration**, while retaining honest
verification. It does not mean maximizing the number of gates or minimizing
Python lines at the expense of clarity.
