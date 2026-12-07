---
name: ops-plan
description: Plan or revise an ncsync OpenSpec change and automatically record planning evidence. Use for OpenSpec planning, including existing plans.
---

Work in the current primary session. Read AGENTS.md, the engineering and workflow
specs, relevant permanent specs, implementation and tests. For a new change use
`openspec new change`, `openspec status` and `openspec instructions` to create
proposal, delta specs, design and tasks. For an existing change, inspect and
validate its existing artifacts; do not rewrite a sound plan unnecessarily.
Ask about material ambiguities. Never implement tasks or mark checkboxes.

Follow the task artifact format in the workflow spec: at most 20 ordered TNN
tasks, each with scoped paths, acceptance and supported exact focused validation,
plus all applicable final checks. Tasks must fit bounded independent workers.
Classify every task check by test category and required environment using the
engineering specification; distinguish host unit, Linux storage, workflow and
Compose functional tests. Identify Linux checks even on macOS and list Linux
final checks separately. Do not assume Linux storage regressions require Docker.
Include `go vet ./...`, `make lint`, `make workflow-test`, and applicable full
unit and functional checks. Do not assign workflow-control edits to workers.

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
