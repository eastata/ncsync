---
name: refactor-step
description: Historical test-suite refactoring worker; the plan is interrupted.
---

# One refactoring step, one round

**Stop:** the test-suite refactoring has been interrupted by user decision.
There is no active plan or eligible step. Do not execute a historical card or
resume a checkpoint. The archive is `docs/archive/test-suite-refactoring/`.
A new approach requires an explicit user request and a new plan. The
instructions below are historical.

Use this for one explicitly selected execution ID, not a stage or the whole
plan. If no unambiguous ID was provided, ask for it or report the ambiguity to
the invoking agent; do not pick one yourself. An orchestration round number is
optional for manual use. This skill does not authorize subsequent IDs.

## Context and execution

1. Follow `AGENTS.md`: read `docs/README.md`, `docs/agent-rules.md` and
   `docs/coding-standards.md`; inspect `git status` and preserve existing work.
2. Read section 4 of `docs/refactor.md`, the selected card and its named
   contracts using heading searches and line ranges, not the whole plan. Read
   the short summary and relevant row in `docs/refactor-progress.md`, the
    selected handoff if present, and the predecessor handoff's exported
    contracts, validation and remaining issues. For 1.1 there is no predecessor
    or pre-existing handoff. Load the card's other named context and the
   relevant source/tests; expand only for a concrete dependency or failure.
3. Verify the selected ID is eligible and its predecessor passed. State the ID
   and deliverable before editing. If prerequisites are broken or records
   conflict, document the precise blocker and stop; do not do another ID's work.
4. Implement or resume only the selected card, respecting its scope, existing
    work and the project's rules. Run likely-to-fail focused checks first, then
    its required common and named gates; reuse successful identical checks on
    the same tree and environment rather than rerunning them. Include
    named Linux/container checks. Do not claim a pass when any required gate is
   failing, unavailable or unrun. Review README/examples for impact as required.
5. Before stopping, update `docs/test-refactor-step-<ID>.md` and
    `docs/refactor-progress.md` according to section 4. Record the actual gate
    results and environments, exported contracts, remaining issues and exact
    same-ID resume checkpoint and next eligible invocation. Preserve prior evidence. A
    passed status requires every required gate to pass; a known prerequisite,
    environment, design or human-decision blocker is `blocked`. Use
    `in progress` only when a concrete, feasible same-ID continuation remains.
    If unable to persist a handoff, say so explicitly; never report a pass.

`Next eligible` means the next invocation, not just the plan successor:

- `IN_PROGRESS`: the current ID, same-ID next round; the successor remains gated.
- `PASSED`: the ordered successor, or `none` when this is the final ID.
- `BLOCKED`: `none`, with the blocker and decision or prerequisite needed.

Use the same meaning in the progress summary, current ID table row, selected
handoff and structured report. A separately named plan successor may remain
visible while gated. Before reporting, compare these records and the outcome;
correct your own inconsistent entries without changing evidence or gate results.
Do not call a successor yourself.

For an orchestrated round, also put these fields in the selected handoff, and
replace the current fields on each round while retaining other evidence:

```text
Orchestration round: <provided number>
Round progress: <specific durable changes or newly completed gate evidence>
Next round: <specific same-ID action and why it is feasible, or none>
```

Append a compact `Orchestration history` entry for each round with its number,
durable progress, checkpoint and outcome; retain earlier entries so a later
session can detect cycles. If an explicit user-authorized budget reset is
included in the invocation, record the reset and reason in that history.

If context or time is tight, stop at a safe boundary, preserve changes, record
what was actually completed and a concrete checkpoint. Do not mark a gate
passed merely because implementation looks complete. Do not troubleshoot a
blocked prerequisite by absorbing another step. Never execute a successor or
delegate work. The invoking orchestrator, if any, makes its own next decision.

## Final report

Return a concise report with these exact labels, then stop:

```text
ID: <selected ID>
Outcome: PASSED | IN_PROGRESS | BLOCKED
Handoff: <path, or NOT WRITTEN and reason>
Progress: <specific changes/evidence this round>
Checks: <required and focused commands with results; identify unrun checks>
Remaining: <exact next same-ID action or blocker; none if passed>
Next eligible: <current ID and next round if IN_PROGRESS; ordered successor if PASSED; none if BLOCKED or final>
```
