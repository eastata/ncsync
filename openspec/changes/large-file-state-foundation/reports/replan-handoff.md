# Replanning handoff

The plan is **BLOCKED** and the self-review **REJECTED**; strict OpenSpec
validation passed, but that does not establish worker feasibility. No
implementation or worker launch is authorized by this handoff.

T01 and T18 are accepted in the existing execution journal. The user reports
that Linux ARM64 `go test -race ./...` passed, including the T01 limit reader,
and host lint and vet passed. Retain captured evidence and attempts; do not
reset the journal. Execution status showed T02 queued and no pending worker.

## Finding

T02 combines schema design and interface handoff, independent frozen
compatibility fixtures, public history reading, fresh creation, atomic
9/10-to-11 upgrades, read-only inspection, injected recovery and operator
guidance. This is not a credible single 24-step worker contract. The current
change has 19 tasks; only one additional task fits the 20-task limit. The
dependent `large-file-restricted-mode` already has 20 tasks.

`internal/state/reconciliation_schema_test.go` already has independent frozen
schema-9 DDL. `internal/state/reconciliation_storage_test.go` already tests
injected write, sync, commit-path and close failures plus interrupted journal
recovery. Extend those checks; do not replace them with weaker fixtures.
`LastReconciliationSuccess` currently recognizes schema 9 and the current
version 10, so schema-10 history must remain explicitly supported when the
current version advances to 11.

## Provisional decomposition

Design F2 records four proposed pieces: dormant schema-11 definitions and
concrete interfaces; frozen schema-10 fixture and history-reader compatibility;
atomic creation/upgrade and inspection; and fault/restart recovery. Resolve
exact columns, indexes, constraints, typed signatures and cursor semantics
against F3 before worker delegation. Keep the migration transaction indivisible.
Move upgrade guidance to the final documentation reconciliation.

This is a starting point, not four approved task contracts. Specify focused
assertions, scopes, prerequisites and supported exact checks, and reassess
whether each fits one worker turn. Do not weaken refusal, byte-preservation,
checked-close, durable recovery or numeric work-state assertions.

## Milestone decision needed

Recommended: move independent fixture tasks T15 and T16 into a new follow-up
change after this foundation and before the companion. Preserve their complete
requirements and checks, make the companion depend on that follow-up, and
review the changed stage boundaries. This frees two slots in the foundation;
the four-way T02 split can then fit at 20 tasks, subject to feasibility review.
Alternatively, create a separate schema prerequisite or examine a genuinely
bounded two-task split without lowering requirements. None of these options has
been selected or authorized yet.

Replan all affected artifacts and cross-change dependencies, retain the
existing journal and accepted work, then validate and record a new plan and
self-review. Reconcile affected task contracts and execution order after
approval before any apply continuation. Preserve T17 as the final documentation
task and all required host, Linux, workflow, Compose and documentation checks.
