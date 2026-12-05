---
name: refactor-step
description: Historical workflow for a single refactoring-2 step; the completed plan is archived.
---

# One refactoring step, one round

**Archived:** Refactoring 2 is complete and has no eligible steps. If invoked,
report completion and stop; do not execute the historical workflow below. The
records are in `docs/archive/refactoring-2/`.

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
   or pre-existing progress file. Load the card's other named context and the
   relevant source/tests; expand only for a concrete dependency or failure.
3. Verify the selected ID is eligible and its predecessor passed. State the ID
   and deliverable before editing. If prerequisites are broken or records
   conflict, document the precise blocker and stop; do not do another ID's work.
4. Implement or resume only the selected card, respecting its scope, existing
   work and the project's rules. Run its focused and common gates, including
   named Linux/container checks. Do not claim a pass when any required gate is
   failing, unavailable or unrun. Review README/examples for impact as required.
5. Before stopping, update `docs/refactor-2-step-<ID>.md` and
   `docs/refactor-progress.md` according to section 4. Record the actual gate
   results and environments, exported contracts, remaining issues and exact
   same-ID resume checkpoint or next eligible ID. Preserve prior evidence. A
   passed status requires every required gate to pass; a known prerequisite,
   environment, design or human-decision blocker is `blocked`. Use
   `in progress` only when a concrete, feasible same-ID continuation remains.
   If unable to persist a handoff, say so explicitly; never report a pass.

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
Next eligible: <ID or none>
```
