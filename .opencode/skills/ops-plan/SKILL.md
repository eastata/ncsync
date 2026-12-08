---
name: ops-plan
description: Plan or revise an ncsync OpenSpec change and automatically record planning evidence. Use for OpenSpec planning, including existing plans.
metadata:
  opencode/autoinvoke: false
---

Use only in the selected `openspec` primary agent. Otherwise stop and ask the
user to select it; do not activate from Build or a worker. Before phase work,
load `ops-context` with the skill tool only if its instructions are missing.
Reuse its shared bootstrap and already loaded unchanged inputs; refresh only
changed or missing inputs according to that skill.

Work in the current primary session. Inspect relevant permanent specs,
implementation and tests not already current in context. For a new change use
`openspec new change`, `openspec status` and `openspec instructions` to create
proposal, delta specs, design and tasks. For an existing change, inspect and
validate its existing artifacts; do not rewrite a sound plan unnecessarily.
Ask about material ambiguities. Never implement tasks or mark checkboxes.

Follow the task artifact format in the workflow spec: at most 20 ordered TNN
tasks, each with scoped paths, acceptance and supported exact focused validation,
plus all applicable final checks. Size each task for one 24-step inexpensive
worker turn AFTER startup and verification, with known interfaces, a small file
set and concrete assertions. Split broad integration before launch; preserve
indivisible concurrency invariants and compatible production/fake contracts.
Record dependencies/interfaces, non-goals and relevant invariants for compact
worker packets, not full-spec rereads. Declare relevant permanent product specs
as backticked `openspec/specs/CAPABILITY/spec.md` paths in design.md; engineering
is always a dependency. Only changed requirements and their dependent evidence
need renewed review; equivalent tooling edits do not invalidate product approval.
Classify every task check by test category and required environment using the
engineering specification; distinguish host unit, Linux storage, workflow and
Compose functional tests, and toolchain-dependent documentation builds. Identify
Linux checks even on macOS and list Linux final checks separately. Do not assume
Linux storage regressions require Docker.
For documentation builds require local Docker and the pinned prebuilt image,
not host Ruby, Bundler, Node or npm; declare offline check and scratch-space
prerequisites and distinguish image acquisition from validation.
Include `go vet ./...`, `make lint`, `make workflow-test`, and applicable full
unit and functional checks. Do not assign workflow-control edits to workers.
Reserve the last task for documentation reconciliation using the exact title,
acceptance sentence, scope, classification and check in the workflow spec. It
compares proposed and implemented behavior with `docs/`, updates affected
guides or records why none need edits, and builds the site; include the site
check in final validation. Earlier tasks retain their own documentation/tests.

Run `openspec status --change CHANGE --json` and
`openspec validate CHANGE --strict --no-interactive`. If complete, valid and
without material unresolved issues, record the report automatically:

```sh
python3 scripts/openspec-gate.py record CHANGE --phase plan --data '{"decision":"READY_FOR_REVIEW","next_phase":"review","inputs":["planning artifacts"],"actions":["planned and validated"],"outputs":["planning artifacts"],"validations":[{"command":"openspec validate CHANGE --strict --no-interactive","result":"PASS"}],"unresolved_issues":[]}'
```

Replace CHANGE throughout with the actual change ID. Use PASS only for a
command actually run successfully. The helper supplies session, agent, model
and fingerprint. If the existing artifacts are present but not ready, record
BLOCKED with `python3 scripts/openspec-gate.py record CHANGE --phase plan
--data '{"decision":"BLOCKED","reason":"specific blocker"}'` to invalidate
any older ready report. If recording fails, report the error. Preserve existing
work; do not claim the plan is ready.
Stop after planning unless the user requested additional phases.
