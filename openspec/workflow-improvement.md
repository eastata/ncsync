# Execution framework improvement

## Outcome and scope

The normal implementation mechanism remains the configured inexpensive
`openai/gpt-6-luna-flex` ops-task worker with 24 steps. Independent tasks get fresh
children; a small correction may reuse the stopped child's context. The primary
plans, inspects acceptance and supervises; it does not take over feature work.
No metric implementation, abandoned journal mutation, branch merge, migration,
rollback or second planning session occurred.

## Evidence and root causes

Read-only inspection of archive
`104ff9a32133bdcf05ded57466b4c0b8904e69a4` confirmed:

- T01/T02/T03/T04 used 4/4/6/5 launches; T04 was still unaccepted; T05–T07 unstarted.
- Nine reports had empty/invalid required hashes; three SUCCESS claims were
  rejected on real acceptance gaps.
- Recorded preparation-to-finish intervals sum to 116.2 minutes across 170.8
  elapsed minutes. This does not measure tokens/cost or establish that the
  remaining supervision time was waste.
- T04 joined runtime, scheduler, audit, persistence, status, cancellation/races
  and documentation in one contract. Repeated fresh workers rebuilt coupled
  understanding. The retained review/reconciliation reports also show real
  assertion gaps and genuine user-withheld continuation, not merely bureaucracy.

Root causes were oversized integration, excessive required bootstrap, metadata
left to a near-exhausted model, compulsory context destruction for corrections,
exception-specific repairs and approval dependencies covering unrelated tooling.

## Resulting normal path

1. Plan/review narrow behavior and interfaces against the useful budget after
   startup/checks. Declare relevant requirement dependencies in design.md.
2. Start/resume with an environment identity. Prepare a compact task packet,
   launch ops-task, and attach its native ID (or make a bounded same-task follow-up).
3. Run focused checks through the helper. It captures source, actual invocation,
   environment, outcomes and logs; obvious empty focused filters fail.
4. Capture the known-stopped child automatically, inspect real implementation
   and assertions, and accept or give an exact scoped correction. No model-owned
   tree hash, file list or validation array is needed.
5. Run all applicable focused/release checks on the final tree/environment,
   reconcile documentation, then complete lifecycle handling and record apply.

Tasks use queued/running/needs-work/blocked/done. Routine lint/assertion fixes,
useful partial work and semantic rejection use the same path. Malformed reporting
can be repaired by inspection/checks without another implementation turn.
Two no-progress turns, two budget-exhausted turns, three task turns or 40 total
turns stop implementation. Reconciliation preserves history and ceilings; changed
decomposition can replace tasks while retaining retired work.

User pauses survive start/resume; only explicit later continuation clears them.
Unknown/live/background children prevent another launch. Product/scope/safety
changes need appropriate affected-requirement review; equivalent tooling edits
do not automatically require product replanning. Source/environment changes still
invalidate check reuse.

Removed: diagnosis reservations, exception-specific recovery/lint/grant paths,
compulsory fresh continuation, worker metadata reconstruction, whole-control-tree
approval invalidation, and the automatic rollback/restart/migration subsystem.
Existing archived evidence remains untouched.

## Measured context and overhead

Compared with this session's original HEAD, the mandatory worker-specific source
text (old agent + ops-context + engineering + workflow specifications) was
62,332 UTF-8 bytes / 8,377 whitespace words. The new worker agent is 6,216 bytes /
878 whitespace words, including permissions; its instruction body is 388 words.
That is a **90.0% reduction in fixed source bytes**, not measured token savings.
Both counts exclude injected global/project/tool instructions, task packet,
implementation/tests and tool-output formatting. Packets are capped at 8,000
characters instead of 16,000.

Old startup mandated one skill call and two specification reads before relevant
code inspection, plus a final hash shell call. New startup mandates none of
those four worker calls. The captured check wrapper replaces an ordinary check
shell call; failures return a compact output excerpt and retained log path.
Prepare/attach/finish/review remain four supervisor operations per fresh turn.
These are instruction-path counts, not a live measured turn/latency benchmark.

The model catalog confirmed Luna Flex availability, and a read-only live agent
API request confirmed ops-task/subagent, Luna Flex, 24 steps. Current V2 docs
confirm background completion notifications and same-child follow-ups resetting
the step allowance: <https://opencode.ai/docs/agents>.
No live worker smoke was launched: this Build session does not activate the
OpenSpec agent and its project permissions deny ops-task delegation.
Live worker behavior and token/cost savings therefore remain unmeasured.
The helper's usage snapshot deduplicates phase/worker sessions and leaves missing
cost/tokens unknown; compare total bootstrap, supervision, retries, checks and
human effort rather than worker price alone.

## Verification

- `make workflow-test`: 47 tests and repository workflow-path scan passed.
  OpenCode sessions are mocked; checks include real subprocess exit/failure,
  timeout cleanup and real Git/source-mutation fixtures. They cover success,
  partial work, missing/malformed reporting, scoped repair, no-progress/effort
  stops, pauses, resume, changed requirements, unknown/live/background children,
  model/identity checks, final evidence/cache/log integrity and portable paths.
- `make check`: pinned lint (zero issues), vet, macOS race/unit suite and workflow
  tests passed; final rerun includes the current workflow suite.
- Actual Linux ARM64 `go test -race ./...` passed in the local `golang:1.27.4`
  container with read-only source, isolated caches and automatic removal.
- `scripts/integration.sh` passed using its isolated Compose project, including
  startup, publish/update/restart and profile checks. Its project containers were
  confirmed removed afterward.
- `scripts/check-docs.sh` passed actual root/subpath builds, link/asset/fragment
  fixtures and offline contracts. Public guides did not need edits: this changes
  AI execution tooling, not product behavior or public usage.
- `python3 -m unittest scripts/test_collect_licenses.py scripts/test_check_docs.py`:
  19 tests passed. `git diff --check` passed.

No browser/presentation review, soak measurement, physical crash/power-loss test
or live worker benchmark is claimed. Workflow fixtures do not supply application,
Linux, Compose or site evidence; the separate commands above do.

## Separate metric-planning session

Select the `openspec` primary agent in a **new** session and supply
`add-sync-unconfirmed-metric.md`. Let its required supervisor bootstrap run, then
plan from fresh dev and inspect selected archive evidence read-only. Decompose
the prior broad integration before apply; do not resume the old execution journal.
