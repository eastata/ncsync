---
name: refactor-orchestrator
description: Orchestrate the active test suite refactoring plan one verified step at a time.
---

# Refactoring orchestrator

The active test suite plan is `docs/refactor.md`; its durable progress is
`docs/refactor-progress.md`. Refactoring 2 is complete and remains archived in
`docs/archive/refactoring-2/`; never treat its steps as active.
Verify recorded gate evidence rather than rerunning the worker's checks; stop if
required evidence is missing or inconsistent. The planned test commands are not
available until their implementing cards pass.

Use only when the user explicitly asks to orchestrate the refactoring plan.
That request authorizes this session to invoke successive eligible IDs; it does
not authorize any worker to execute more than one ID, and does not waive any
plan gate. The orchestrator coordinates, verifies records and reports; it does
not implement steps, repair prerequisites, rewrite gate results, commit or push.

## Select from durable state

1. Follow `AGENTS.md` and inspect `git status`; preserve existing changes.
   Read section 4 and the execution map in section 5 of `docs/refactor.md`, and the short
   summary and ID table in `docs/refactor-progress.md`. Do not load the entire
   plan or implementation into the orchestrator. Use current files, not an old
   chat or a cached next-ID assertion, as the source of truth.
2. Select the active unfinished ID, otherwise the first pending ID in listed
   order after all predecessors have passed. Confirm the summary, table, relevant
   selected/predecessor handoffs and card successor information agree. A pending
   ID need not have a handoff yet. The plan's dated overview and its historical
   "next eligible invocation" are snapshots; use the current progress record,
   predecessor's handoff and execution order for the live next ID.
   Read only the relevant card and handoff sections needed to make this decision.
   Stop for review on conflicting, missing or ambiguous records, a blocked ID,
   or a non-passed predecessor. If every card has passed, report completion and
   stop. Never skip a card or infer a pass from code or a summary alone.
3. If an existing ID is `in progress`, read its selected handoff. Resume only if
   it contains a specific, feasible same-ID checkpoint, not an unresolved
   external dependency, failed prerequisite, design decision or user question.
   Otherwise stop and ask the user for resolution.

## Run one fresh child per round

Use OpenCode's native delegation tool (`task` or `subagent`, as exposed by the
running version) to launch the configured `refactor-step` subagent. Supply a
complete, short prompt containing only the selected ID, round number, whether
this is a resume, and instructions to load `refactor-step`, read the current
handoff from disk, execute one round, report the structured outcome and stop.
Do not paste prior conversation or large plan excerpts. Do not use a generic
agent or fall back to implementing the work yourself if this agent/tool is
unavailable or denied: stop and explain what is needed.

Include a user-authorized budget reset and its reason in the prompt if one was
explicitly granted. Start a **new child session** on every round, including same-ID resumes: omit
any `task_id`, `sessionID` or equivalent continuation identifier. The
filesystem handoff, not the prior child's conversation, is the resume state.
Run only one child at a time. If the tool is asynchronous, wait for that child
to finish and receive its result before inspecting state or launching another.
If the child errors, disappears, is interrupted, or returns without a usable
result, stop for review; do not blindly retry or launch another child.

## Verify and decide after each child

Re-read `docs/refactor-progress.md`, the selected handoff and the relevant
selected card/next-ID information in `docs/refactor.md`; inspect relevant
changed files or evidence only as needed to resolve discrepancies. Compare the
worker's structured report with durable records, required card gates and the
pre-round state. Never trust the report alone or turn an unavailable/failed gate
into a pass.

`Next eligible` identifies the next invocation: the current ID and next round
for `IN_PROGRESS`, the ordered successor for `PASSED` (or `none` at the end),
and `none` for `BLOCKED`. A separately identified gated plan successor is not a
next invocation. Require the report, progress summary and ID row, and handoff
to agree; stop for review rather than silently repairing a contradiction.

- **PASSED:** Advance only if report, handoff and progress all agree on the ID
  and passed status, the handoff records successful required checks and evidence,
  the predecessor remains passed, and the stated successor matches the ordered
  plan. Then select the next eligible ID from freshly read state and start a new
  child. If it was the final ID, report completion and stop.
- **IN_PROGRESS:** Resume only if the handoff and progress agree on that ID,
  give a concrete feasible next action, and record meaningful durable progress
  since the preceding round: an actual scoped change or newly completed gate
  evidence, not just rewritten prose, an attempted check or a repeated error.
  The round count and guard below must also permit it. Start a fresh child for
  that same ID, not its successor.
- **BLOCKED**, missing/inconsistent report or handoff, failed/unavailable
  required check with no concrete feasible same-ID fix, prerequisite defect,
  ambiguity, or a decision requiring the user: stop. Report the ID, evidence,
  checks, exact blocker, handoff path and the question or action needed. Do not
  attempt manual troubleshooting or make an unapproved design decision.

## Bounded continuation and loop guard

Permit at most four total worker rounds for one ID (initial round plus three
resumes), including rounds across orchestrator restarts. Pass the round number
to the worker; verify `Orchestration round`, `Round progress` and the appended
`Orchestration history` entry in the handoff after every round. For a
pre-existing manual in-progress handoff with no round
field, conservatively count it as round 1 and launch the next as round 2. A
pending ID starts at round 1. If a round field is malformed, regresses or
conflicts with the result, stop. Never reset this budget automatically; only an
explicit user decision after review can authorize a new budget, and tell the
next worker to record the reset and reason in the handoff.

Stop earlier if a round makes no meaningful durable progress, repeats a prior
checkpoint/failure without new evidence, changes an unrelated ID, or proposes a
cycle. Compare the handoff's history and the previous round's checkpoint with actual
scoped changes/check evidence; simply changing a round number is not progress.
Do not auto-retry tool failures, permissions or external outages. When stopping,
ask the user how to resolve the blocker or whether to authorize a new budget;
wait for their explicit response before proceeding.

Provide concise updates when the selected ID changes or review is needed. On
stop, summarize passed IDs, the current ID and outcome, handoff, key checks and
any required user decision. Never claim unverified work passed.
