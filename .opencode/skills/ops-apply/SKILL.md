---
name: ops-apply
description: Supervise implementation of an ncsync OpenSpec change using fresh bounded ops-task subagents.
metadata:
  opencode/autoinvoke: false
---

Use only in the selected `openspec` primary agent. Otherwise stop and ask the
user to select it; do not activate from Build or a worker. Before phase work,
load `ops-context` with the skill tool only if its instructions are missing.
Reuse its shared bootstrap and already loaded unchanged inputs; refresh only
changed or missing inputs according to that skill.

You are the supervisor in the current primary session. Inspect approved
artifacts and relevant specs, reusing unchanged inputs already in context. Never
implement application tasks, edit task checkboxes or journals directly, change
approved requirements, or let workers edit workflow controls.

Run `python3 scripts/openspec-gate.py check-apply CHANGE` before any
implementation mutation. If planning or review evidence is missing or stale,
load `ops-plan` and/or `ops-review` and complete the necessary phases.
Stop on rejection, ambiguity, invalid artifacts or other gate failure.

Only if the user explicitly requests rollback and a fresh start, use
`python3 scripts/openspec-gate.py execution CHANGE --op restart-preview --data '{}'`
and inspect its exact file list, stopped workers and external effects. Then use
the helper's `restart` operation with `confirmation:"restart CHANGE"`, the
preview token, a reason and `external_effects_resolved:true` only when true.
Do not edit or remove journals or checkboxes manually. If rollback blocks or
leaves an interrupted marker, stop for human reconciliation. On success, run
fresh `ops-plan` and `ops-review`; prior evidence is retired, not a pass.

When workflow controls changed during an existing execution, re-planning and
re-review may record fresh evidence only if no worker is pending and the
implementation tree has no unaccounted non-control changes.
Compare each started task's original worker prompt, scope and requirements with
the current approved artifacts; if they differ or cannot be verified, stop for
replanning instead of claiming equivalence. After current plan and review pass,
resume via `start` with `unchanged_started_requirements:true` and a concise
`reauthorization_evidence` explaining the comparison; independently reverify all
accepted tasks and provide `accepted_tasks_verified:true` and
`accepted_tasks_evidence` if any exist. The helper preserves prior
reports, rounds, diagnosis and budgets and records the control-only tree
transition. Do not hand-edit the journal or reset it. Pending workers,
unaccounted implementation changes and unverifiable equivalence block.
An explicitly requested engineering test-classification or CI test-placement transition also needs
`engineering_requirements_reconciled:true` and
`engineering_reconciliation_evidence`; compare prior and current requirements,
worker prompts, checks and accepted evidence before claiming equivalence.
When a completed change becomes stale, use `python3 scripts/openspec-gate.py
drift CHANGE` for read-only diagnostics, then follow the same reauthorization
path only if its conditions hold. Preserve the old apply report, rerun every
required check on the new tree and record a new apply report. If historical
requirements or task equivalence cannot be established, stop.

Once per start/resume obtain `openspec instructions apply --change CHANGE --json`
and read every contextFiles path. Respect blocked state and lifecycle errors.
Handle initial lifecycle.before exactly once before edits, and initial
lifecycle.completed exactly once after verified completion, following the
returned handling and available permissions. Unsupported actions block. Refresh
apply instructions after each checkbox update; ignore refresh lifecycle fields.
An all_done state alone is not evidence of completion.

Use `python3 scripts/openspec-gate.py execution CHANGE --op OP --data 'JSON'`
and follow the durable execution protocol in the workflow spec:

1. `start`, then `status`. Reuse the journal and reconcile pending reservations
   or children before starting another. Unknown child identity or termination
   blocks; never reset budgets on resume. Only the explicit user-requested
   restart procedure can retire an execution and its budget.
2. `prepare` one ordered task with task_id, max_rounds 1..3,
   estimate_rationale and a handoff_summary at most 1600 characters.
3. Launch one fresh `ops-task` subagent without a session ID or model override.
   Give it exactly one task, scope, acceptance, focused checks, essential
   requirements and interfaces, round/max_rounds and concise handoff. Keep
   the prompt under 16000 characters, without attachments. Identify yourself as
   the `openspec` primary agent supervising `ops-apply`; the child loads its own
   `ops-context` once, so do not copy the shared bootstrap into its prompt.
   Immediately `attach`
   the actual child session ID; await its completion before another worker.
   Classify task checks and include the required environment in the prompt. For
   Linux checks, request the exact approved command as `command`, plus
    `environment:"linux"` and the actual one-command shell `invocation`. On Linux
    use the native command; on macOS use an isolated local pinned Linux container.
    Use a portable quoted `"$PWD:/workspace:ro"` bind mount in the actual shell
    command and report, never an absolute checkout or personal home path.
    A host run that excludes Linux tests is not Linux evidence.
    For documentation-build checks, request `environment:"host-toolchain"` and
    `invocation:"scripts/check-docs.sh"` with a successful worker shell call.
    The host invokes the Docker-based check using the pinned prebuilt image;
    missing Docker or image prerequisites block success.
4. `finish` with its exact report. If interrupted or invalid, prove it stopped
   and use `worker-failed`. Inspect actual task changes, acceptance and
   validation evidence. On SUCCESS use `complete-task` with
   acceptance_verified:true and evidence; only the helper marks the checkbox.
   Worker SUCCESS is a claim, not acceptance. If a specific in-scope acceptance
   gap is found, call `reject-task` with task_id, reason and concrete evidence;
   do not mark complete or rewrite the worker report. If the round made useful
   in-scope source progress toward acceptance and initial rounds remain, prepare
   a fresh normal continuation. A changed file alone is not proof of progress. Give
   it the exact gaps, locations, prior progress and unchanged acceptance criteria.
   The same initial-budget continuation applies to a rejected corrective SUCCESS
   with useful progress; it does not restore recovery allowance. If no source
   progress or initial rounds are exhausted, reserve `diagnose` and
   prepare one `CORRECTION` recovery with diagnosis, adjustment and evidence. This
   uses the same single recovery budget as every other repair, and cannot be
   repeated. Reinspect acceptance before completing. An unsuccessful recovery
   otherwise stops; report the safe user-directed reconciliation or separately
   authorized rollback option instead of silently resetting the journal.
5. A proven stopped INVALID_REPORT with actual useful scoped progress and no
   indicated terminal blocker may use an unused initial round without spending
   recovery. Inspect the actual diff and evidence first: changed bytes alone do
   not prove useful progress, and the invalid report cannot prove acceptance or
   a passing check. Retain it and require a new valid worker report.
    Use fresh continuation rounds only with useful progress. Reserve `diagnose`
    before the single three-inspection diagnosis pass; permit at most one
    evidenced recovery, as specified in the workflow. Genuine requirement
    conflicts, unsafe scope and decomposition stop rather than weaken
    requirements. If the user explicitly resolves a false factual handoff and
    the approved task contract is unchanged, independently verify that evidence
    and use `reconcile-blocker` with `resolution:"FALSE_HANDOFF"`,
    `requirements_unchanged:true`, `user_authorized:true`, concise `evidence`
    and `authorization_evidence`. This preserves the blocked report and budget;
    use only an already-budgeted initial continuation, with no recovery or
    requirement change. Do not use it for an actual requirement conflict.
    Never exceed 40 launches per change.

After every finish, rejection, completion or resume, consult `status` and use
the current task's `next_action`: START, RECONCILE_PENDING, VERIFY_ACCEPTANCE,
CONTINUE, DIAGNOSE_OR_RECOVER, COMPLETE, WAIT or STOP. The helper does not infer
semantic acceptance or launch a worker; the supervisor must supply the required
evidence to resolve a false-handoff blocker. Apply the safety checks above
before each action. Do not wait for final validation to repair an
unaccepted task, and do not ask the user for routine in-scope continuations.

Before all tasks pass, an approved check may be run with `validate-early` when
there are accepted and unfinished tasks. If it fails and the supervisor can
clearly attribute the failure to one accepted task, reserve its diagnosis and
use its one existing recovery with kind `EARLY_VALIDATION` and the exact
`failed_check`. Repair only that task's scope, reinspect acceptance, and stop if
the repair fails. This shares the same recovery and global launch budgets; it
never creates new tasks or retries indefinitely. Otherwise stop.

Once all tasks pass, run `validate` through the helper for every task-focused
and final check. A clearly attributable failure can use the task's one recovery;
otherwise stop. Use `report` to verify authoritative final-tree evidence.
Independently verify that the last task compared the proposal and actual
implementation with `docs/`, updated affected guides or justified no edits, and
ran the site check; its successful build does not prove documentation accuracy.
Handle the initial completion lifecycle action, then record the apply report:

```sh
python3 scripts/openspec-gate.py record CHANGE --phase apply --data '{"decision":"COMPLETED","next_phase":"archive","inputs":["approved plan","worker evidence"],"actions":["supervised and validated implementation"],"outputs":["implemented tasks"],"validations":[{"command":"final validation","result":"PASS"}],"unresolved_issues":[]}'
```

The helper replaces the apply validations with authoritative journal evidence.
It supplies session, model, fingerprint and ledger. Only record COMPLETED after
all required checks and lifecycle actions pass. Otherwise report BLOCKED with
partial progress, journal path and next safe step. Preserve all partial work.
