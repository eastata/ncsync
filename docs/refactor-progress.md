# Test suite refactoring progress

Active plan: [test suite refactoring](refactor.md). Historical work remains in
`docs/archive/`. This record governs the next eligible ID.

## Short summary

- Active ID: **1.1**, round 19 (**in progress**); see the
  [step 1.1 handoff](test-refactor-step-1.1.md).
- Next eligible: **1.1, same-ID round 20**. The user explicitly authorized a
  reset of four additional rounds (20 total) for 1.1 because inventory and
  evidence remain incomplete; this applies only to 1.1 and waives no gate. The
  user decided local Docker results are provisional and hosted-runner feasibility
  remains unverified; do not claim hosted measurements or waive gates. 1.2
  remains gated. The user selected local Mac M4 Pro
  Docker for ARM64 measurements with an 8-GiB memory cap and 4-CPU run limit;
  these are not actual GitHub-hosted measurements. Round 11 mapped all 25
  `internal/publisher` declarations; focused Darwin and Linux/arm64+integration
  package checks and exact publisher/full 286-case inventory audits passed.
  Round 12 mapped 44 `cmd/ncsync` runtime/recovery/status and controller
  declarations. Round 13 reconciled exact dedicated real-root-mount exclusions,
  retaining shared assertions and distinct service/resource evidence needs.
  Nine in-scope directory runtime/status/recovery/CLI cases passed on local
  Linux/arm64+integration as non-root, including DAC-dependent cases; five
  deterministic volume cases, the exact 44-file/286-declaration audit, host and
  Linux tagged discovery, shell syntax, lint, vet and race gates passed (race
  outputs cached). Round 14 added detailed shell/Compose/fixture assertion
  ownership for isolation/readiness, production-image predicates, stage-5.3
  constraints, teardown and step12 substrate/reader checks. Exact declaration
  audit, shell syntax, diff check, lint, vet and race gates passed (race outputs
  cached); round-13 host/Linux discovery was reused. Round 15 mapped exact
  stage-4.4 and directory production-image service claims to requirement
  clauses, retained uncovered stage-5.1/5.2 evidence, and ran the in-scope
  4-GiB transfer locally on Linux/arm64: 12.775s test time and a
  4,233,895,936-byte cgroup peak under 8 GiB. This is not hosted-runner evidence.
  Round-15 exact declaration audit, shell syntax, diff check, lint and vet passed;
  race gate passed with cached results.
  Round 16 ran full-maintenance (47.878s, 1,414,569,984-byte cgroup peak) and
  cache-scaling (17.225s, 1,446,661,144-byte peak) profiles on local
  Linux/arm64 Docker; both passed and recorded exact workload/cache results.
  This is not hosted-runner evidence. Round 17 ran the stage-5.3 harness: its
  in-scope non-root directory profile passed locally on Linux/arm64 Docker
  (31.33s test time, 18.583s recovery, 34,570,240-byte cgroup peak). The script
  also ran three dedicated root-mount profiles; these remain excluded from
  required gates and are not claimed as acceptance passes. Full matrix, other
  service/image/primitive evidence, repeated resource matrix and hosted-runner
  feasibility remain open. Round 18 ran `storage-modes`: the directory
  production-image Nextcloud sync/update/status and interrupted-transfer/
  container-recreation/resume checks passed locally; the embedded dedicated
  stage-4.6 smoke also passed incidentally but remains excluded. Cleanup was
   verified. Round 19 passed `./scripts/step12-primitives.sh` locally on
   Linux/arm64 Docker: distinct volume and Docker Desktop host-bind create/reopen
   probes and separate read-only readers passed; cleanup was verified. Bind
   socket chmod-to-0600 was unsupported and the test passed its owner-only
   umask fallback. The user authorized four additional rounds (20 total for 1.1
   only) because inventory and evidence remain incomplete, and decided local
   Docker results are provisional while hosted-runner feasibility is unverified;
   no gate was waived.
- The user excluded real filesystem-root-mount scenarios for dedicated
  full-access disk mode from required test gates because decommissioning is
  planned. The product implementation is unchanged. Dedicated mount cases are
  excluded, not passed; directory/non-root/DAC and distinct in-scope resource
  assertions remain required. The round-12 root/DAC failure is not a pass; round
  13 supplied non-root execution evidence for the selected directory cases.
- Plan-only review identified mixed selection, repeated Compose setup and the
  duplicate dedicated stage-4.6 execution. Rounds 1–2 established file and
  selection discovery, a first timing sample, clause-oriented candidate mapping
  and precise profile entry points. Round 3 added a 286-declaration candidate
  ledger, script/fixture assertions and host/Linux list-only discovery. Exact
  assertion/subtest/skip/profile ownership, complete clause mapping,
  cold/warm/resource measurements and CI/runner feasibility remain incomplete.
  Round 4 audited representative subtest/helper ownership and profile guards.
  Round 5 narrowed source-confirmed CLI/config/scheduler case mappings. The
  user-selected standard free GitHub public-repository runner budget is
  `ubuntu-24.04-arm` (4 CPUs, 16 GB RAM, 14 GB SSD; 5–10 minute target, 10-minute
  maximum); this is a planning budget, not an allocated runner or measured fit.
  The user selected local Docker measurements with an 8 GB memory limit; these
  are not measurements on a GitHub-hosted runner.
  Round 6 narrowed audit/diagnostics/maintenance cases and ran host plus local
  Linux/arm64+integration focused checks. The default 200,000-entry profile
  completed in 5.394s with 1.33-GiB cgroup peak under the user-selected local
  Docker 8-GiB memory cap (the run additionally used a 4-CPU cap). This is not
  GitHub-runner evidence. Round 7 narrowed source-confirmed DAV mappings across
  all 24 declarations and ran focused Darwin plus Linux/arm64+integration
  package checks. Round 8 narrowed 70 push, reconciliation, transfer, resource
  and staging declarations and passed focused Darwin and Linux/arm64+integration
  package checks. Round 9 mapped 33 volume declarations; Darwin checks passed,
  and a local Linux/arm64+integration package run passed after provisioning its
  expected `/srv/ncsync` fixture inside the disposable container. Docker retained
  the user-selected 8-GiB memory and 4-CPU caps; peak was 498,642,944 bytes. An
  initial unprepared run failed at config validation and is recorded. Exact
  declaration audits, shell syntax, diff check, lint and vet passed; race gate
  passed with all results cached. No GitHub-hosted measurement, complete
  inventory, cold/warm/profile matrix or selected-runner fit is claimed.
  Remaining gates and profiles are not waived.

## ID table

| ID | Status | Handoff | Next |
| --- | --- | --- | --- |
| 1.1 | in progress | `docs/test-refactor-step-1.1.md` | 1.1, same-ID round 20; continue exact clause/assertion reconciliation and feasible in-scope profile/resource evidence; hosted-runner feasibility unverified; 1.2 gated |
| 1.2 | pending | `docs/test-refactor-step-1.2.md` | 2.1 |
| 2.1 | pending | `docs/test-refactor-step-2.1.md` | 2.2 |
| 2.2 | pending | `docs/test-refactor-step-2.2.md` | 2.3 |
| 2.3 | pending | `docs/test-refactor-step-2.3.md` | 2.4 |
| 2.4 | pending | `docs/test-refactor-step-2.4.md` | 2.5 |
| 2.5 | pending | `docs/test-refactor-step-2.5.md` | 2.6 |
| 2.6 | pending | `docs/test-refactor-step-2.6.md` | 3.1 |
| 3.1 | pending | `docs/test-refactor-step-3.1.md` | 3.2 |
| 3.2 | pending | `docs/test-refactor-step-3.2.md` | 3.3 |
| 3.3 | pending | `docs/test-refactor-step-3.3.md` | none |
