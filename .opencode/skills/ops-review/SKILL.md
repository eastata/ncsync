---
name: ops-review
description: Critically self-review an ncsync OpenSpec plan and automatically record its outcome before apply.
metadata:
  opencode/autoinvoke: false
---

Use only in the selected `openspec` primary agent. Otherwise stop and ask the
user to select it; do not activate from Build or a worker. Before phase work,
load `ops-context` with the skill tool only if its instructions are missing.
Reuse its shared bootstrap and already loaded unchanged inputs; refresh only
changed or missing inputs according to that skill.

Review in the current primary session; this is self-review, not an independent
review. Inspect all proposal, delta, design and task artifacts, relevant
permanent specs, code and tests, reusing unchanged inputs already in context.
Run `python3 scripts/openspec-gate.py check-review CHANGE`. If the plan report
is missing or stale, use `ops-plan` to validate and record the current plan
first. Never bypass a failing planning gate.

Critically inspect requirements, design, feasibility, risks, test coverage,
task dependency order, scope, independent testability and useful 24-step worker
budget after startup and checks. Reject oversized integration or planned repeated
exhaustion. Require known interfaces, relevant invariants, compact packet inputs
and compatible fake/production contracts. Check explicit requirement dependencies
in design.md. Check supported validations and all applicable final checks.
Tie promised regressions to actual assertions and verify focused filters select
them; require proportional semantic review for persistence/concurrency risks.
Keep inexpensive workers normal; do not silently change the configured model.
Verify each test category, required platform and actual execution route;
excluded/skipped Linux tests are not evidence, and Compose is not required for
Docker-free Linux storage regressions.
Documentation builds are not host unit tests: require the supported
`documentation-build`/`host-toolchain` contract, local Docker and the pinned
prebuilt documentation image; no host Ruby, Bundler, Node or npm installation.
Require the last implementation task to reconcile the proposal and actual
implementation with `docs/`, update affected guides or explain no changes, and
build the site; verify the task scope and final-tree check as well as structure.
Require portable checkout references and no personal paths in new workflow
instructions, artifacts and evidence; historical archives remain unchanged.
Run `openspec validate CHANGE --strict --no-interactive`. If anything material
is missing, inconsistent or infeasible, record REJECTED with
`python3 scripts/openspec-gate.py record CHANGE --phase review --data
'{"decision":"REJECTED","reason":"specific finding, severity, affected artifact
and correction"}'`, then report the finding to the user. This invalidates any
older approval. Do not implement; return to planning when requested. Never edit
requirements to make the review pass.

If and only if all checks pass with no material unresolved issues, record:

```sh
python3 scripts/openspec-gate.py record CHANGE --phase review --data '{"decision":"APPROVED","next_phase":"apply","inputs":["planning artifacts","relevant implementation"],"actions":["self-reviewed plan and feasibility"],"outputs":["review"],"validations":[{"command":"openspec validate CHANGE --strict --no-interactive","result":"PASS"}],"unresolved_issues":[]}'
```

Replace CHANGE throughout with the actual change ID. The helper supplies
session, agent, model and fingerprint. If recording fails, report BLOCKED.
Stop after review unless the user requested additional phases.
