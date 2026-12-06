# Refactor step 1.1 — Inventory and baseline

**Archived snapshot:** the refactoring was interrupted by user decision. The
status, checkpoints and paths below describe the prior state and do not
authorize further work. See the [archive overview](README.md).

## Status and scope

- **ID:** 1.1 — inventory, measurements and requirement/evidence matrix.
- **Status:** blocked after round 38. The user explicitly authorized three
  additional ID 1.1 rounds through round 38 because requirement/evidence
  consolidation remained incomplete; this reset waived no gate or coverage.
  The authorized rounds are exhausted and the clarified per-requirement,
  per-assertion evidence reconciliation remains incomplete. A new explicit
  authorization is required to resume 1.1; 1.2 remains gated.
  Round 36 reconciled the existing source-reviewed batches against current
  requirements and tracked package paths, confirmed their combined name union
  covers all 286 declarations, and corrected three overbroad scheduler-to-clause
  claims after checking current source. Round 37 source-audited all 20 round-6
  audit/diagnostics/maintenance declarations and corrected three concrete
  overclaims: unsupported STO4 credit on a root-run audit fixture, DATA3/DATA6
  credit on a non-crash maintenance fixture, and OBS2 credit on a counter-only
  status assertion. Name coverage is not proof of assertion correctness. Other
  package assertion boundaries still need systematic source-to-mapping review,
  so the clarified 1.1 matrix gate remains incomplete. No final selector or
  successor implementation is required. The partial hosted baseline is not
  full-workflow feasibility evidence.
  Round 30 added an operational-paragraph-to-assertion
  crosswalk and reconciled each named profile against its actual execution,
  exclusion or unrun status. Current requirement/assertion reconciliation remains
  incomplete; the only workflow is a partial baseline, with full-runner duration
  and disk peak unavailable. After round 30, the user approved resolving the
  dependency cycles: candidate/unresolved leaf ownership and provisional runner
  assessment belong in 1.1, selector design in 1.2, and full-suite/hosted proof
  in 3.1/3.2. Historical round-30 conclusions below retain the then-current
  interpretation; this clarification does not mark 1.1 passed or waive coverage.
  Round 28 added explicit operational-requirement and nested-subtest ownership,
  and repeated the in-scope 200,000-entry cache and full-maintenance profiles
  under local Linux/arm64 Docker resource caps. These repeats do not establish
  hosted runner fit or disk peak.
  Round 27 added clause crosswalks for storage/configuration, capacity, recovery,
  data, resources and diagnostics; recorded shell/Compose/workflow/manual
  assertion ownership; and passed the in-scope stage-4.4 real-service profile
  locally with independent scoped cleanup inspection.
  Round 26 reconciled hosted default-selection skips, helpers, profile
  exclusions and duplicate candidates. Round 25's hosted run 47630540001 on exact commit
  `22a4837` remains partial evidence: default Linux/arm64 race passed in 4:49.49
  (957,500 KiB max RSS), and corrected native-Linux step12 volume/bind
  create/reopen and reader profiles passed with cleanup trap exit 0. Round 28
  added operational/nested ownership and two local profile repeats; round 29
  added source-verified nested publisher/push distinctions and a bounded
  feasibility screen. Complete clause/assertion ownership, remaining feasible
  profiles and full runner feasibility remain incomplete. No product behavior
  or test assertions changed.
- **Predecessor:** none. `docs/refactor-progress.md` identifies 1.1 as the
  first eligible ID.
- **Successor:** 1.2 remains gated on a passed 1.1.
- **Changed this round:** `docs/refactor-inventory-1.1.md`, this handoff and
  `docs/refactor-progress.md`.
- **Orchestration round:** 38
- **Round progress:** Source-audited the 24 round-7 DAV declarations and removed
  concrete REC3, DATA1/OBS3, DEL1, REC1 and OBS3 overclaims. Kept the
  local-HTTP/callback evidence boundaries explicit. Focused Darwin and
  Linux/arm64+integration DAV package checks, exact 286-declaration/24-DAV-row
  audit, shell syntax, diff check, lint and vet passed; race outputs were cached.
  The 1.1 gate reconciliation found the test-to-requirement assertion matrix
  still incomplete across other packages; no profile was run or promoted.
- **Next round:** None authorized. The three-round extension through round 38
  is exhausted. A new explicit user authorization is required to continue the
  same-ID source-to-requirement reconciliation; do not design selectors, invoke
  1.2 or promote an unrun/excluded profile.

## Inventory evidence collected

### Tracked tests and selection

At the round-1 snapshot, `git ls-files '*_test.go'` returned **44 tracked Go test
files** with **286 top-level Test/Benchmark/Example/Fuzz declarations**. The
repository has 15 Go packages with tests. Current test source is grouped below;
these are inventory groupings, not yet the required case-level leaf assignment:

| Package(s) | Tracked test files / evidence families |
| --- | --- |
| `cmd/ncsync` | `cli_test.go`, `loop_test.go`, `runtime_test.go`; Linux integration files for dedicated recovery, directory CLI/status/recovery and replay recovery; Linux real-service tests for stages 4.6, 5.1, 5.2 and 5.3. |
| `internal/audit` | `audit_test.go`; Linux/integration directory guard test. |
| `internal/config`, `internal/controller` | generation/secret validation and dependency retry policy. |
| `internal/dav` | `download_test.go`, `list_test.go`, `recovery_test.go`: request/list parsing, boundedness, authentication, resume metadata, retry, cancellation and admission. |
| `internal/diagnostics` | `logging_test.go`, `status_test.go`: bounded/redacted logs, status and progress monitor. |
| `internal/maintenance` | `reclaimer_test.go`; Linux/integration non-root directory and capacity-consumer fixture. |
| `internal/publisher` | `publisher_test.go`; Linux/integration dedicated pipeline, directory replay/restart/container-recreation; Linux full-intent-population profile. |
| `internal/push` | discovery and listener tests. |
| `internal/reconcile` | `reconciler_test.go`; untagged real-Nextcloud stage-4.4 test. |
| `internal/resource`, `internal/staging` | admission, resource limits, network limiter, staging, recovery reserve, quotas, checkpoint and reclamation tests. |
| `internal/state` | repository and reclaim tests; Linux volume/repository integration; Linux/integration directory repository test; opt-in full-maintenance and cache-scaling profiles. |
| `internal/transfer` | normal transfer tests; opt-in disk/network 4-GiB transfer. |
| `internal/volume` | platform-independent directory API test; Linux dedicated and directory tests; Linux disposable primitive probe. |

Selection findings:

- Default `go test ./...` on this Darwin/arm64 host omits `//go:build linux`
  files. `integration` files require both Linux and `integration` build
  constraints; naming a file `*_integration_test.go` does not consistently imply
  that tag.
- `TestNextcloudStage44` has no build tag and requires `NC_STAGE44_URL`,
  `NC_STAGE44_USER`, `NC_STAGE44_PASSWORD`, and `NC_STAGE44_PROXY_API`.
- Stage 4.6, 5.1, 5.2 and 5.3 Go acceptance tests are Linux-only (not tagged
  `integration`) and require their respective `NCSYNC_STAGE*` variables. The
  `scripts/integration.sh` stage commands provide the disposable real service
  fixtures and exact `-run` selectors.
- Linux `NCSYNC_TEST_DISPOSABLE` gates authorize filesystem writes. Other named
  selectors include `NCSYNC_TEST_VOLUME_ROOT`, directory enrollment/alias/
  publisher/recovery fixtures, `NCSYNC_STEP12_*`, and the root-only/privileged
  cases. Specific skip paths and environment names were located with
  `grep -E 'NCSYNC_|testing\\.Short|t\\.Skip|//go:build'`; the detailed
  per-test reconciliation remains outstanding.
- `TestRealFourGiBTransferResumeAndReplacement` requires
  `NCSYNC_LARGE_TRANSFER=1`; `TestRepositoryMaintenanceAtFullPopulation`
  requires `NCSYNC_TEST_FULL_MAINTENANCE=1`; and
  `TestRepositoryCacheSensitiveScalingAboveOneGiB` requires
  `NCSYNC_TEST_CACHE_SCALING=1`. No such profile was enabled in the default run.
- Additional distinct profiles are the publisher full-intent population test,
  Linux mount/privilege and directory fixtures, and the shell-driven
  `step12-primitives` experiment. The full-intent test also requires
  `NCSYNC_TEST_DISPOSABLE=1` and `NCSYNC_TEST_VOLUME_ROOT`. In contrast,
  `TestRepositoryPagesAtFullMetadataPopulation` inserts 200,000 metadata entries
  by default (unless `-short` is used); it was exercised by the baseline run.
  Exact profile-level environment and execution mapping still needs completion.

### Script, fixture and CI inputs

- `scripts/integration.sh` is the development/real-Nextcloud entry point:
  `stage-4.4`, `stage-4.6`, `stage-5.1`, `stage-5.2`, `stage-5.3`,
  `storage-modes`, plus manual `up`, `fixtures`, `push-setup`, fault controls,
  `logs` and `down`. It provisions the fixed `ncsync-integration` Compose
  project, generated credentials, Nextcloud/MariaDB/Redis/Caddy/Toxiproxy and
  disposable volumes. `docs/integration.md` documents generated state and
  cleanup. None of these integration gates was run this round.
- `stage-4.4` covers Client Push/poll recovery and listing resume. `stage-4.6`
  covers real DAV sync, cancellation/checkpoint/restart and deletion holds.
  `stage-5.1` covers local/remote byte audits and repair; `stage-5.2` covers
  bounded reclamation and deletion-disabled preservation.
- `stage-5.3` runs four intentionally different profiles: dedicated at 256 MiB,
  1 GiB and 2 GiB with one CPU, plus directory at 256 MiB/one CPU as a non-root
  user. It is a bounded soak, not a multi-day or device test.
- `storage-modes` builds the production `linux/arm64` image, verifies directory
  mode under restricted non-root runtime conditions and container recreation,
  then reruns the dedicated stage-4.6 primary-CLI smoke. The dedicated stage-4.6
  test is therefore a **duplicate-run candidate** between standalone
  `stage-4.6` and `storage-modes`; the directory-image, recreation and dedicated
  deployment evidence around it is distinct and must be retained.
- `scripts/step12-primitives.sh` tests Linux-backed volume subdirectories and
  Docker Desktop host binds across create/reopen, plus a separate read-only
  reader check. Host-bind and volume semantics are distinct evidence, not
  redundant assertions. This script was not run.
- The Docker Compose file and test fixture assets need a complete shell-assertion
  and fixture inventory in the next round. `git ls-files` found no tracked
  `.github/**` workflow inputs; no PR CI or arm64 runner configuration exists in
  this snapshot.

### Initial requirement/evidence crosswalk

This is a first-pass grouping only; it is **not** a clause-complete matrix.
`docs/requirements.md` remains authoritative for desired behavior and
`docs/architecture.md` describes current implementation.

| Requirement family | Existing implementation / candidate evidence | Outstanding distinction or limitation |
| --- | --- | --- |
| Operational requirements; REC1–5 | `cmd/ncsync` loop/runtime, `internal/controller`, `dav`, `push`, `reconcile`; unit recovery/fairness tests; stage-4.4 real Nextcloud. | Need each clause mapped to scenario and leaf; real dependency restoration, DNS/TLS, credentials and long outage coverage must be distinguished from deterministic tests. |
| STO1–6, DATA1–6 | `config`, `volume`, `state`, `staging`, `transfer`, `publisher`, `audit`, runtime; Linux directory/dedicated tests, integration-tag recovery tests, stage-4.6/5.1/5.2, storage-modes and step12. | Physical storage identity, power loss, target device and dishonest flush behavior are not established by Docker Desktop. Architecture states no supported production automatic index rebuild/repair command; DATA6 requires preservation/blocking, not inventing a repair behavior. |
| DEL1–4 | `dav` complete-list validation, `reconcile`, repository absence evidence, publisher deletion intent; reconciler/state/publisher tests and stage-4.6/5.3. | Complete clause mapping and proof boundary for consistently wrong server responses / independent backup remain to record. |
| RES1–7; CAP1–4 | `volume`, `resource`, `state`, `staging`, `transfer`, diagnostics; filesystem probes, quota/checkpoint tests, 4-GiB, 200,000-entry, cache and stage-5.3 profiles. | 4 TiB full envelope and 256 MiB combined design envelope are not demonstrated. Need durations, workload shape, peak RSS/cgroup memory and other required measurements; stress profiles cannot be silently omitted. |
| CFG1–5 | `config`, CLI/runtime; storage-modes exercises production image. Deployment docs and fixtures are relevant inputs. | No CI workflow. Need map README/deployment/systemd docs and static/runtime checks; actual Pi boot/systemd and device behavior remain unverified per `docs/hardware.md`. |
| OBS1–4 | `diagnostics`, runtime status; logging/status tests and stage-5.3 samples. | Need map every observable/status and log-budget clause; actual long-run and host log-retention measurements are not present in this baseline. |

### Round-2 clause crosswalk and selection reconciliation

The current tracked tree was re-counted: `git ls-files '*_test.go'` still
returns **44 files / 286 top-level test, benchmark, example and fuzz
declarations**. Source declaration names and build-tag/skip sites were
re-enumerated. This is a clause-oriented candidate map, not yet a durable
one-row-per-test ledger; that case-level work remains a completion criterion.

| Clause | Current candidate implementation and evidence | Evidence boundary / unresolved point |
| --- | --- | --- |
| Operational recovery and boundedness | `cmd/ncsync/{loop,runtime}_test.go`, `internal/controller/recovery_test.go`, `dav/recovery_test.go`, `push/*_test.go`; stage-4.4/4.6/5.3 profiles. | Deterministic retry and bounded fixtures do not establish physical power/network/device failures or prolonged outages. |
| STO1 | `internal/config/{generation,secret}_test.go`, `cmd/ncsync/cli_test.go`; schema/environment/profile tests. | Need assign each test name and public config example to C1, including exact error/precedence guarantees. |
| STO2 | `internal/volume/volume_linux_directory_test.go`, `volume_linux_test.go`, `internal/state/repository_test.go`; directory and dedicated enrollment/recovery integration fixtures. | Cloned descriptors and hidden backing changes are indistinguishable under the documented directory identity boundary. |
| STO3 | Volume confinement/lock tests and directory alias integration tests; `scripts/step12-primitives.sh` separately probes Linux volume and Docker Desktop bind behavior. | Host-global overlap detection is not guaranteed; Docker host-share evidence is environment-specific. |
| STO4 | Non-root directory repository, maintenance, runtime and `storage-modes` fixtures; reader checks in step12 script. | Host ACL/reader deployment and actual Pi permission behavior are not proved by local Docker fixtures. |
| STO5 | `internal/volume` Linux tests, step12 volume/bind create-reopen probes, `storage-modes`; stage-5.2 capacity/recovery reserve. | Probe results do not establish power-loss flush honesty; no target-device filesystem evidence. |
| STO6 | Runtime/status tests, directory live/offline status Linux integration, stage-5.3; `internal/volume` socket tests. | Need map all freshness/revocation clauses and retain unavailable-storage endpoint distinction. |
| CAP1 | `TestRepositoryPagesAtFullMetadataPopulation`; 4-GiB transfer profile; stage-5.3 mixed workload. | No combined 4-TiB/200k/4-GiB workload at 256 MiB/one CPU; envelope remains unverified. |
| CAP2 | Resource/admission/cache tests, stage-5.3 profiles and cache-scaling opt-in. | Full initial sync/audit/rebuild at envelope not measured. |
| CAP3 | Staging reservation and 2/4-GiB boundary tests, quota/inode failure tests, stage-5.2 reserve checks. | Shared capacity is advisory; workload-wide aggregate temporary-space envelope is not measured. |
| CAP4 | Stage-5.3 records cgroup/RSS, queues, goroutines, threads, descriptors, sockets, bytes and recovery timing; test baseline records host/package times. | No complete repeated cold/warm profile matrix, Pi/device measurements, or 4-TiB report. |
| REC1 | Loop/runtime recovery tests; stage-4.4/4.6 and stage-5.3 service recovery. | Current profiles are bounded; invalid credentials and all recovery faults are not a complete matrix. |
| REC2 | Retry-after/backoff tests in controller, DAV and push; stage-4.4 reconnection. | Server-directed delays and completed-probe interval need per-case mapping; real Internet/DNS/TLS outage not established. |
| REC3 | DAV bounds/recovery and transfer cancellation, slow-body and checkpoint tests. | Long healthy transfer and restart clock-correction boundaries need explicit case-level traceability. |
| REC4 | Scheduler polling/full-enumeration tests, reconciler etag-bypass tests, stage-4.4 push/poll recovery. | Keep push, periodic full enumeration, and audit as distinct evidence/schedules. |
| REC5 | Persistent-work/fairness tests in reconciler and scheduler; stage-5.3 queued recovery. | Need distinguish item fairness, retained work and status coverage per test case. |
| DATA1 | Descriptor/source/mode identity tests in volume/config/state; directory and dedicated recovery integrations. | Complete state-artifact loss can be indistinguishable from first use; existing files remain unproven. |
| DATA2 | No-follow/beneath-root and alias-lock tests; directory and dedicated runtime fixtures. | Hidden overlaps and hostile host changes are outside the guarantees. |
| DATA3 | Publisher intent/replay/barrier/close tests; publisher Linux integration and stage-4.6 restart. | Need name all crash boundaries and distinguish simulated fault injection from power loss. |
| DATA4 | DAV range metadata and transfer resume/checkpoint/checksum tests; opt-in 4-GiB transfer. | 4-GiB test is opt-in; missing trustworthy server version/checksum has reduced assurance. |
| DATA5 | `internal/audit/audit_test.go`, directory audit integration; stage-5.1 repair and stage-5.3 audit profiles. | Long-term audit coverage at large trees/bandwidth remains unverified. |
| DATA6 | State migration/recovery/fail-closed tests, missing/corrupt index preservation cases, offline status tests. | No production repair/rebuild command; total loss of every state artifact is not necessarily distinguishable from first use. |
| DEL1 | DAV complete-list validation and reconciler incomplete-listing tests. | Need map each malformed/failed child/out-of-scope variant; a consistently wrong successful server response cannot be detected. |
| DEL2 | Repository/reconciler absence candidate, two-observation and bulk-loss hold tests; stage-4.6 deletion and stage-5.3 profile. | Confirmation reduces mistakes but does not prove server truth or historical backup. |
| DEL3 | Config generation, encrypted/excluded work, disable-deletion and policy-generation state tests; stage-5.2 deletion-disabled evidence. | Map policy transitions individually; inaccessible content is retained/unverified rather than current. |
| DEL4 | `docs/requirements.md` and user-facing README define mirror/non-backup limit; current deletion tests exercise holds. | No test can distinguish a legitimate deletion from a consistently incorrect successful provider response; independent versioned backup is external. |
| RES1 | Volume path/name/confinement and directory primitive tests; step12 probes. | Unsupported filesystems and device semantics are not established; case-collision evidence needs assignment. |
| RES2 | Resource admission and staging quota/inode/ENOSPC tests; stage-5.2 reserve check. | Quota and concurrent external consumption remain platform-dependent; no exclusive reservation guarantee. |
| RES3 | Resource admission, bounded DAV/listing, bounded repository pages/cache, diagnostics cardinality; stage-5.3 metrics. | Full envelope and sustained workload growth are unmeasured. |
| RES4 | Staging reclamation and maintenance cursor/restart tests; stage-5.2 orphan/checkpoint checks. | Need enumerate age/byte/inode budget and unknown-artifact preservation variants. |
| RES5 | Config/resource budget tests, cache scaling profile, stage-5.3 256 MiB/1/2 GiB profiles. | Full envelope without swap is not demonstrated; memory soft limit is not a cgroup hard limit. |
| RES6 | Network limiter, audit sublimit, priority and cancellation tests; stage-5.3 capped/unlimited profiles. | Host wire overhead and strict on-wire shaping are not covered by application limiter tests. |
| RES7 | Resource profile/request/socket admission tests, push-disable one-socket tests; stage-5.3 one-CPU samples. | Need reconcile every configured/automatic ceiling with measured connections/threads and status fields. |
| CFG1 | Config schema/precedence/secret tests; README JSON and environment examples. | Public examples reviewed; per-field and secret-free check-command evidence still needs a case-level mapping. |
| CFG2 | CLI/default config tests, DAV TLS and push fallback tests; integration gates. | Actual production private-CA deployment and uninterrupted long-running service are unverified. |
| CFG3 | Config identity and repository source/mode binding tests; enrollment/recovery integrations. | Source-folder move semantics and credential rotation require precise case mapping. |
| CFG4 | State migration, interruption, downgrade and generation publication tests. | User-facing rollback requires preserving old data/deployment; no production conversion from the removed PoC is supported. |
| CFG5 | Root README systemd/Docker examples; `storage-modes` image/CLI gate. | Static unit only; actual systemd install, Pi boot/restart and host journal retention are explicitly unverified. |
| OBS1 | Runtime/diagnostic status and coverage tests; directory offline/live status integration. | Need assign each bounded status field and stale-readiness case; no actual external monitor/device validation. |
| OBS2 | Bounded logger/cardinality/recovery-event tests. | Host aggregation and long-run operational usability are not established. |
| OBS3 | Redaction, message cap, blocked-sink and logger budget tests. | Host-retained stdout/stderr volume and supervisor retention are external to these unit tests. |
| OBS4 | Short/simulated-time log and stage-5.3 bounded-outage evidence. | No multi-day test or measured host log-retention profile. |

Selection mapping verified from the current source/script inventory:

| Selection | Exact entry point / distinction |
| --- | --- |
| Host unit/functional default | `go test ./...`; Darwin excludes `//go:build linux`. `go test -list '^Test' ./...` is discovery only. |
| Linux files without `integration` tag | Linux build selection; stage-4.6, 5.1, 5.2 and 5.3 Go tests each require their `NCSYNC_STAGE*` disposable real-service variables. Linux volume/repository opt-ins require `NCSYNC_TEST_DISPOSABLE=1` plus `NCSYNC_TEST_VOLUME_ROOT`. |
| Linux `integration`-tag fixtures | `go test -tags=integration ./...` selects the `linux && integration` helper and production-guard fixtures; Docker-discovery evidence from round 1 used `docker run --rm --platform linux/arm64 -v "$PWD:/src" -w /src golang:1.27 go test -tags=integration -list '^Test' ./...` (list-only, not execution). Root-only remount and non-root group fixtures may skip without their stated runtime identity/capability. |
| Real-service stages | `./scripts/integration.sh stage-4.4`, `stage-4.6`, `stage-5.1`, `stage-5.2`, `stage-5.3`; each provisions disposable service data and runs an exact named Go selector. Stage-4.4 test is `internal/reconcile/TestNextcloudStage44`; stages 4.6/5.1/5.2/5.3 map respectively to the four `cmd/ncsync/TestStage*` declarations. |
| Image/cutover gate | `./scripts/integration.sh storage-modes`; builds linux/arm64 production image and exercises directory mode/recreation then reruns the dedicated stage-4.6 CLI smoke. That dedicated smoke is a duplicate candidate of standalone stage-4.6; image, directory-mode and recreation checks are distinct. |
| Primitive experiment | `./scripts/step12-primitives.sh`; runs `TestStep12DirectoryPrimitives` for volume create/reopen and bind create/reopen, followed by separate read-only-reader assertions. These storage substrates and reader checks are not redundant. |
| Stress opt-ins | `NCSYNC_LARGE_TRANSFER=1` → `TestRealFourGiBTransferResumeAndReplacement`; `NCSYNC_TEST_FULL_MAINTENANCE=1` → `TestRepositoryMaintenanceAtFullPopulation`; `NCSYNC_TEST_CACHE_SCALING=1` → `TestRepositoryCacheSensitiveScalingAboveOneGiB`. `TestRepositoryPagesAtFullMetadataPopulation` is instead in the default non-short test selection. The Linux publisher full-intent profile uses `NCSYNC_TEST_DISPOSABLE=1` and `NCSYNC_TEST_VOLUME_ROOT`. |
| Repository CI/manual inputs | No tracked `.github/**` workflow or `examples/` directory exists. README systemd unit is static documentation; target Pi boot, systemd and host retention remain manual/unverified evidence. |

This crosswalk is now more specific but does **not** close 1.1: the 286
declarations, runtime subtests/helpers, shell assertions/fixtures and each
profile still need one-to-one case ownership and exact selector/requirement
mapping. Round-2 did not execute any opt-in or real-service profile.

## Baseline and round-1 checks

Environment: macOS Darwin/arm64; Go `go1.27.4`; 14 logical host CPUs,
25,769,803,776 bytes host RAM, Docker Desktop Linux `aarch64`, 14 Docker CPUs
and 8,217,014,272 bytes Docker memory. Docker reported client/server 27.5.1.
This is a Mac/Docker Desktop development environment, not Raspberry Pi/device
evidence. CI runner budgets and arm64 runner availability are unknown because
this repository has no workflow.

| Command | Result |
| --- | --- |
| `go test ./... -list '^Test'` | Passed discovery on Darwin; listed host-selected tests only and did not execute test bodies. |
| `docker run --rm --platform linux/arm64 -v "$PWD:/src" -w /src golang:1.27 go test -tags=integration -list '^Test' ./...` | Passed Linux/arm64+integration discovery, including Linux-tagged files; list-only, no test bodies. The container downloaded Go modules. |
| `go test -json ./...` | Executed host-selected suite; 15 package passes, no package/test failures. 4 precise skips: `TestNextcloudStage44` (missing `NC_STAGE44_URL`), 4-GiB transfer (missing `NCSYNC_LARGE_TRANSFER=1`), full-maintenance profile (missing `NCSYNC_TEST_FULL_MAINTENANCE=1`), cache-scaling profile (missing `NCSYNC_TEST_CACHE_SCALING=1`). No package result was cached. Package elapsed times ranged from 0.085s to 35.463s; `internal/state` was 35.463s and included the default 200,000-entry metadata paging test. This is one run, not a cold/warm comparison. JSON evidence was captured under the session temp directory, not committed. |
| Linux tagged/privileged runtime suites, `step12-primitives`, real-service gates, image gate | Not run. Inventory/discovery only this round; unexecuted profiles are not claimed as passing. |
| Race support, cold/warm baseline, CI disk/memory/runner feasibility | Not established yet. |
| `golangci-lint run ./...` | Passed on Darwin/arm64, Go 1.27.4; `0 issues`. |
| `go vet ./...` | Passed on Darwin/arm64, Go 1.27.4; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64, Go 1.27.4; Go reported every package result `(cached)`. Valid common gate result for the unchanged Go sources, but not fresh race execution evidence for the Linux/tagged suite. |

These common gates passed for the current tree. They do not close the 1.1
inventory gate: Linux-only tests, named profiles and integration fixtures remain
unrun/unmapped, and the full deliverable is still in progress.

## Round-2 checks and limitations

Environment is the same Darwin/arm64 host and Go 1.27.4 described above. Focused
check ran first. `sh -n` checked the two current shell entry points. The common
gates below were rerun after this round's documentation change. The Linux/arm64
tagged list-only command remains the successful round-1 evidence because test
sources, tags, environment and container runtime have not changed; it was not
executed a second time.

| Command | Result |
| --- | --- |
| `go test -count=1 -run '^TestDeriveUsesAllocationAndProfiles$' ./internal/resource` | Passed; focused resource/profile contract. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `golangci-lint run ./...` | Passed; 0 issues. |
| `go vet ./...` | Passed; no findings. |
| `go test -race ./...` | Passed; all 15 package results reported cached. |
| `docker run --rm --platform linux/arm64 -v "$PWD:/src" -w /src golang:1.27 go test -tags=integration -list '^Test' ./...` | Reused passed round-1 discovery evidence; same test source and Linux/arm64 Docker environment. Discovery/list-only, not test execution. |
| `scripts/integration.sh` stages, `storage-modes`, `scripts/step12-primitives.sh`, opt-in stress profiles, actual Linux-tagged runtime tests | Not run this round. Disposable environment/runtime fixture evidence remains outstanding; none is claimed passed. |

The README and examples were reviewed for impact. README remains unchanged
because this inventory-only refactor does not alter user-facing behavior;
there is no tracked `examples/` directory.

## Round-3 inventory, checks and limitations

The durable working ledger is [`refactor-inventory-1.1.md`](refactor-inventory-1.1.md).
It contains a declaration-level row for each of the 286 declarations in the
44 tracked Go test files, including candidate selector/leaf and requirement
family. It separately maps all six documented real-service/image gates, the
four distinct stage-5.3 profiles, the step12 volume/bind and reader assertions,
manual fixture commands, and Compose readiness checks. The exact duplicate
candidate remains the dedicated stage-4.6 smoke embedded in `storage-modes`;
directory mode, image, recreation and resume evidence remains distinct.

The new rows are intentionally a **working inventory, not a case-complete
crosswalk**: requirement family mappings are inferred at source-family level,
candidate leaf choices are not finalized, and assertion-level subtests/helpers,
skip environments, profile resource requirements, and all operational/acceptance
clauses have not yet been reconciled one by one. The ledger is not authority to
execute 286 isolated commands: helper subprocess declarations and shared fixtures
must be assigned with their parent and profile by 1.2.

Environment: Darwin/arm64, Go 1.27.4; Docker Desktop client/server 27.5.1,
Linux `aarch64`, 14 Docker CPUs, 8,217,014,272 bytes Docker memory. This is not
an isolated runner quota or device evidence.

| Command | Result |
|---|---|
| Declaration-ledger audit (Python: compare every tracked top-level `Test`/`Benchmark`/`Example`/`Fuzz` name and source against ledger; validate package-local selector paths) | Passed: 44 files / 286 rows; exact name+source set equality; selectors use local package paths. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `go test -list '^Test' ./...` | Passed host-selected discovery; list-only, no test bodies. |
| `docker run --rm --platform linux/arm64 -v "$PWD:/src" -w /src golang:1.27 go test -tags=integration -list '^Test' ./...` | Passed Linux/arm64 plus integration-tag discovery; list-only, no test bodies. Go modules were downloaded by the container. |
| `golangci-lint run ./...` | Passed; 0 issues. |
| `go vet ./...` | Passed; no findings. |
| `go test -race ./...` | Passed; all 15 package results were cached. This is required common-gate evidence but not fresh race execution. |
| Linux tagged runtime tests, real-service stages, storage-modes, step12 execution, opt-in 4-GiB/full-maintenance/cache/full-intent profiles | Not run. No disposable test fixtures were provisioned. |
| Cold/warm comparison, per-profile RSS/disk/duration sampling, CI resource/privilege/arm64 runner assessment | Not completed. No tracked CI workflow or configured runner budget exists in this snapshot. |

README and examples were reviewed; no user-facing impact and no tracked
`examples/` directory. Existing cold/warm and package timing evidence remains
the single round-1 default-suite sample, not a matrix. No platform-specific
result is inferred from host or Docker Desktop inventory.

## Round-4 guard and profile audit

The source review makes several distinctions that a top-level declaration row
alone cannot express. The following are confirmed examples from the current
source; they supplement, but do not complete, the 286-row working ledger.

| Selection / declaration | Source-confirmed scope and guard | Inventory consequence |
|---|---|---|
| `TestRepositoryPagesAtFullMetadataPopulation` | Default non-short run inserts and pages 200,000 entries; `testing.Short()` skips it. | It is part of ordinary non-short test selection, not an opt-in environment profile. A `-short` leaf would omit this evidence. |
| `TestRepositoryMaintenanceAtFullPopulation` | Requires `NCSYNC_TEST_FULL_MAINTENANCE=1`; populates 200,000 entries plus 22,102 replay intents and exercises paging, migration, replay, compaction and rebuild. It logs timings, heap allocation and cgroup peak/events when available. | Must remain an explicit profile. Its reported cgroup/heap measurements are not a complete CAP4 profile: it does not report every required RSS, CPU, disk, descriptor, network and workload dimension. |
| `TestRepositoryCacheSensitiveScalingAboveOneGiB` | Requires `NCSYNC_TEST_CACHE_SCALING=1`; separate cache-sensitive population profile. | Must not be treated as covered by the default 200,000-entry paging case or the full-maintenance profile. |
| `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` | Linux-only (not `integration`-tagged); missing any required proxy URL, direct URL, proxy API, user, password or budget causes a skip. Storage mode defaults to dedicated; directory is a separate mode. `NCSYNC_STAGE53_CAPPED=1` changes resource limits. Script provisions four invocations: dedicated 256 MiB capped, dedicated 1 GiB unlimited, dedicated 2 GiB capped, and directory 256 MiB capped/non-root. | These are four distinct environment profiles, not four repeats. The 72-hour audit timeline is simulated; the bounded soak is not a long-duration or device result. The script's cgroup is the resource boundary, not a standalone Go selector. |
| `TestStep12DirectoryPrimitives` and `TestStep12LockHelper` | Linux-only; the parent test requires `NCSYNC_STEP12_ROOT`, non-root execution, alias/distinct roots and `create`/`reopen` phase. The helper is invoked by the parent using a child process and lock-result environment. `step12-primitives.sh` separately runs volume and Docker Desktop bind substrates in both phases and reader checks. | The helper selector is not an independent case. Volume vs host bind, create vs reopen, and reader checks must remain separately recorded evidence; listing one parent declaration does not prove those profiles ran. |
| Directory recovery/status child helpers | Linux plus `integration` tag; helpers selected by fixture environment and launched by parent-process tests. Directory CLI fixture explicitly skips as root. A recovery fixture includes process markers/config and mode; the capacity helper is part of a privileged distinct-user fixture. | Parent-only/helper rows must not become standalone leaf members. Build selection alone does not establish the required UID/GID, root capability, fixture, or assertion execution. |
| Stage 4.4/4.6/5.1/5.2 and opt-in transfer | Stage 4.4 is untagged and checks `NC_STAGE44_URL`; stages 4.6/5.1/5.2 are Linux-only and their Go tests skip without stage-specific disposable service variables. The 4-GiB transfer test is host-selected but skips unless `NCSYNC_LARGE_TRANSFER=1`. | These are real-service and large-resource profiles with explicit prerequisite and skip behavior, not satisfied by host `go test ./...` success. |

The review also found that the ledger's generic candidate requirement families
are not exact traceability. For example, many CLI-only declarations currently
carry the entire `REC1–5`, `STO6`, `OBS1`, `CFG1–5` family label, while several
state declarations inherit broad families without naming the individual
assertions or requirement clauses. Those labels must be narrowed to verified
observable claims, with the failure boundary and limitation recorded per case.
`docs/requirements.md` remains the authority for the required clauses; this
round did not infer missing product behavior from test names or alter tests.

### Round-4 verification and disposition

The focused check for this documentation-only update was shell syntax plus
ledger/source-count consistency. Common gates were required by agent rules and
were run after the edits. The prior successful Linux/arm64 list-only discovery
and round-1 default suite evidence are retained as prior evidence; neither is
runtime execution of the opt-in or privileged cases.

Environment for round-4 commands: Darwin/arm64, Go 1.27.4. Tracked test sources,
build tags, scripts and execution environment were not changed, so the earlier
host and Linux/arm64+integration list-only discovery evidence was reused rather
than rerun.

| Command | Result |
|---|---|
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| Python declaration inventory audit (tracked Go declarations against ledger) | Passed: 44 tracked test files and 286 declarations; exact source/name set equality. |
| `git diff --check` | Passed. |
| `go test -list '^Test' ./...` | Reused prior passed Darwin host discovery; list-only, does not execute bodies. |
| `docker run --rm --platform linux/arm64 -v "$PWD:/src" -w /src golang:1.27 go test -tags=integration -list '^Test' ./...` | Reused prior passed Linux/arm64 plus integration-tag discovery; list-only, does not execute bodies. |
| `golangci-lint run ./...` | Passed; 0 issues. |
| `go vet ./...` | Passed; no findings. |
| `go test -race ./...` | Passed; all package results were cached. This is common-gate evidence, not fresh race execution. |
| Linux tagged runtime tests, real-service stages, `storage-modes`, `step12-primitives`, and all opt-in stress/resource profiles | Not run this round; no runtime pass is claimed. |
| Cold/warm timing matrix, per-profile resource measurements, and CI/runner feasibility | Not completed. Docker Desktop host resource information is not an isolated CI quota; this repository has no tracked CI workflow or runner budget. |

README/examples were reviewed for impact; no user-facing behavior changed and
there is no tracked `examples/` directory. The unresolved matrix and feasibility
work is not a permissible 1.1 pass. The active plan allows at most four rounds
without explicit user-authorized reset, so this handoff is **blocked** rather
than falsely marking the work complete or silently using another round.

## Round-5 source review, runner authorization and verification

`docs/refactor-inventory-1.1.md` now supplements the 286-declaration ledger
with source-confirmed behavior and narrowed requirement evidence for CLI,
configuration and scheduler cases. The mappings name the exact cases and
document important boundaries (stubbed runtime, synthetic timing, and claims
not established); these families are improved but do not complete the full
requirement matrix. No implementation or test behavior changed.

### Authorized reset and selected runner budget

The user explicitly authorized resetting/extending the per-ID orchestration
budget from four to **eight total rounds for ID 1.1 only**, because the
inventory remains incomplete. The authorization does not apply to any other ID.
The user selected the standard free GitHub-hosted public-repository Linux arm64
runner budget: **`ubuntu-24.04-arm`, 4 CPUs, 16 GB RAM, 14 GB SSD**, target
workflow duration **5–10 minutes**, hard maximum **10 minutes**. Source:
[GitHub-hosted runner specifications](https://docs.github.com/en/actions/reference/runners/github-hosted-runners).
This records the approved budget and its provenance only: there is no checked-in
workflow, runner allocation, job log, or measured timing/resource profile in
this round. The budget does not waive any inventory item, test, profile,
validation gate or evidence requirement. The 14-GB disk and hard 10-minute
ceiling remain feasibility constraints to validate; no fit is claimed.

### Round-5 checks and results

Environment: Darwin/arm64, Go 1.27.4. The Linux focused run used Docker Desktop
Linux `aarch64` with Docker client/server 27.5.1; its previously recorded host
limit is 14 Docker CPUs and 8,217,014,272 bytes memory. This local Docker
environment does **not** match the selected GitHub runner resource budget and
is not runner-feasibility evidence.

| Command / evidence | Result |
|---|---|
| Focused `go test -count=1 -run '^(...31 reviewed CLI/config/scheduler names...)$' ./cmd/ncsync ./internal/config` | Passed on Darwin/arm64: `cmd/ncsync`, `internal/config`. All 31 named source-reviewed cases selected. |
| Same focused case selection in `docker run --rm --platform linux/arm64 ... golang:1.27 go test -tags=integration -count=1 ... ./cmd/ncsync ./internal/config` | Passed in Linux/arm64 container: both packages; selected cases passed. This is focused runtime evidence, not the complete Linux tagged/privileged suite. |
| Python declaration audit (tracked Go declarations vs inventory rows) | Passed: 44 tracked test files, 286 source declarations and 286 ledger rows; no missing, extra or duplicate declaration names. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `git diff --check` | Passed after inventory/handoff/progress edits. |
| Linux/arm64+`integration` list-only discovery: `docker run --rm --platform linux/arm64 -v "$PWD:/src" -w /src golang:1.27 go test -tags=integration -list '^Test' ./...` | Reused successful prior evidence: test sources, tags and Docker environment were unchanged; this round's change was inventory/handoff/progress documentation. List-only discovery is not execution evidence. |
| `go test -list '^Test' ./...` | Reused prior successful Darwin discovery because test sources and selection did not change; list-only. |
| `golangci-lint run ./...` | Passed; 0 issues. |
| `go vet ./...` | Passed; no findings. |
| `go test -race ./...` | Passed; all 15 package results were cached. Required common gate result, but not fresh race execution evidence. |
| Real-service stages, `storage-modes`, `step12-primitives`, all other Linux tagged/privileged test bodies, 4-GiB transfer, full maintenance, cache scaling, full-intent, and four stage-5.3 profiles | Not run this round; do not claim pass. |
| Cold/warm comparison, per-profile CPU/RSS/container-memory/disk/duration measurements, actual selected GitHub runner feasibility | Not completed. Authorized budget is recorded, but no matching runner/workflow was provisioned or measured. |

README and examples were reviewed; this is inventory-only work, so no
user-facing changes were needed. No tracked `examples/` directory exists.

## Round-6 case inventory, measurements and verification

Source reviewed: `internal/audit/audit_test.go`,
`internal/audit/audit_directory_linux_integration_test.go`,
`internal/diagnostics/{logging,status}_test.go`, and
`internal/maintenance/{reclaimer_test,reclaimer_directory_linux_integration_test}.go`,
along with `docs/requirements.md` clauses DATA5, OBS1–4, RES2–4, REC3/5 and
STO4. The inventory narrows the covered assertions and explicitly notes fake
repositories, synthetic time, helper ownership, and Linux privilege/skip
conditions. It remains a working ledger, not a complete matrix. No tests or
product behavior changed.

### Round-6 focused checks and local resource sample

Environment: Darwin/arm64, Go 1.27.4; Docker Desktop 27.5.1, Linux `aarch64`,
container constrained to `--platform linux/arm64 --cpus=4 --memory=8g`. The user
selected this local Docker limit. The cgroup reported `memory.max=8589934592`,
`cpu.max=400000 100000`; local values are not GitHub-hosted runner evidence.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./internal/audit ./internal/diagnostics ./internal/maintenance` | Passed on Darwin/arm64; package times 0.254s, 0.285s, 0.281s; total wall time 0.73s. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 go test -count=1 -tags=integration ./internal/audit ./internal/diagnostics ./internal/maintenance` | Passed; package times 0.328s, 0.056s, 0.342s. Total wall time 16.02s included first-use module downloads. Ran Linux/integration audit and root-supervised, non-root maintenance fixture. |
| Default 200,000-entry profile: `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "container-memory.max="; cat /sys/fs/cgroup/memory.max; printf "container-cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -run "^TestRepositoryPagesAtFullMetadataPopulation$" ./internal/state; printf "container-memory.peak="; cat /sys/fs/cgroup/memory.peak'` | Passed; test time 5.394s; cgroup peak 1,431,449,600 bytes (about 1.33 GiB); overall Docker wall time 19.22s with module downloads/startup. One local sample only, not full CAP-envelope or runner feasibility evidence. |
| Initial attempt to time the profile with macOS `/usr/bin/time -f` | Failed before launching Docker because macOS `time` rejects GNU `-f`; corrected run used `/usr/bin/time -p` and cgroup counters. No test was executed by the failed attempt. |
| Python declaration-ledger audit (compare tracked Go declaration name/source pairs against the first inventory table) | Passed: 44 tracked test files; 286 declarations in source and ledger; exact multiset match, no missing/extra/duplicate pairs. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check` | Passed after documentation edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Required common-gate result, not fresh race execution evidence. |
| Linux/arm64 list-only discovery | Reuse prior successful round-1/3/5 evidence: code, tags and Linux test environment are unchanged; it remains discovery only. |
| Real-service stages, `storage-modes`, `step12-primitives`, 4-GiB, full-maintenance/cache/full-intent and stage-5.3 profiles; GitHub-hosted runner and cold/warm resource matrix | Not run/measured this round; no gate or profile is waived. Local 8-GiB Docker is not the selected `ubuntu-24.04-arm` runner. |

README and examples were reviewed for impact. No end-user behavior changed and
there is no tracked `examples/` directory.

## Round-7 DAV inventory and verification

The durable inventory section
[`Round-7 clause evidence`](refactor-inventory-1.1.md) reviews all 24
declarations in `internal/dav/{download,list,recovery}_test.go`, including the
nested listing and offset cases. It distinguishes the requirements directly
supported by each assertion from real-service behavior, production credential
rotation, audit scheduling/budgeting, full resume/checkpoint behavior and
resource envelopes that these tests do not prove. The declaration-level ledger
still has candidate leaf assignments and is not yet a complete test-to-clause
matrix.

Environment: Darwin/arm64, Go 1.27.4; Docker Desktop Linux `aarch64`, Docker
client/server 27.5.1. The Docker command enforced `--platform linux/arm64
--cpus=4 --memory=8g` and observed cgroup `memory.max=8589934592`,
`cpu.max=400000 100000`. These are local Docker measurements only; no
GitHub-hosted measurement or budget fit is claimed.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./internal/dav` | Passed on Darwin/arm64; package time 1.696s. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "container-memory.max="; cat /sys/fs/cgroup/memory.max; printf "container-cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -tags=integration ./internal/dav'` | Passed; Linux/arm64 package time 1.464s. Container reported the enforced 8-GiB/4-CPU limits; first-use module downloads occurred. Focused package run only, not the complete Linux tagged/privileged suite. |
| Python declaration-ledger audit: compare `(source path, declaration)` multisets in all tracked `*_test.go` files against the inventory's declaration table | Passed: 44 tracked files, 286 source declarations and 286 ledger declarations; exact multiset equality. First audit attempt failed because its parser incorrectly prefixed the package to the already-qualified source path; corrected parser passed without changing source or inventory. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `git diff --check` | Passed. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results cached. Required common gate passed, but this was not fresh race execution. |
| `README.md` / tracked `examples/**` review | README reviewed; no user-facing behavior changed and no tracked `examples/` files exist. |
| `scripts/integration.sh` service stages, `storage-modes`, `scripts/step12-primitives.sh`, remaining opt-in stress/privilege profiles, cold/warm resource matrix and selected GitHub-hosted runner feasibility | Not run/measured. No required gate/profile waived; local Docker measurements are not GitHub-hosted evidence. |

### Round-7 disposition and resume checkpoint

Status remains **in progress**: DAV assertion mappings are improved, but the
required full inventory, script/fixture crosswalk, cold/warm resource evidence
and runner feasibility are incomplete. No tests or product behavior changed.
The user explicitly authorized eight total rounds for ID 1.1 because its
inventory is incomplete; this is round 7 of that extension.

## Round-8 source inventory, checks and disposition

The inventory now narrows 70 additional source declarations across
`internal/push` (20), `internal/reconcile` (12), `internal/transfer` (9),
`internal/resource` (12), and `internal/staging` (17). The new mappings describe
the observable assertions, requirement clauses, fake/local-service boundary,
and opt-in constraints, including push credential/poll fallback, reconciliation
fairness and deletion holds, transfer checkpoint validation, admission/resource
limiting, and staging fault/reclamation behavior. The complete 286-case matrix
and final leaf ownership are still incomplete. No test or product behavior was
changed.

Environment: Darwin/arm64, Go 1.27.4; Docker Desktop Linux `aarch64`. Focused
Linux execution used `--platform linux/arm64 --cpus=4 --memory=8g`, selected by
the user as a local Docker limit. The cgroup reported `memory.max=8589934592`,
`cpu.max=400000 100000`, and peak memory `1,611,907,072` bytes. These are local
measurements only and are not GitHub-hosted `ubuntu-24.04-arm` measurements or a
fit claim.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./internal/push ./internal/reconcile ./internal/resource ./internal/staging ./internal/transfer` | Passed on Darwin/arm64; package times 1.988s, 0.399s, 0.331s, 0.447s and 0.409s. |
| `/usr/bin/time -p docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "container-memory.max="; cat /sys/fs/cgroup/memory.max; printf "container-cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -tags=integration ./internal/push ./internal/reconcile ./internal/resource ./internal/staging ./internal/transfer; rc=$?; printf "container-memory.peak="; cat /sys/fs/cgroup/memory.peak; exit $rc'` | Passed on local Linux/arm64+integration package selection; package times 1.748s, 0.271s, 0.154s, 0.369s and 0.171s; invocation wall time 16.91s including module downloads/startup; cgroup peak 1,611,907,072 bytes. `TestNextcloudStage44` skipped because its disposable-service variables were not supplied. This was focused package execution, not the complete Linux privileged/service suite. |
| Python 3 declaration audits (tracked Go test files vs inventory source/name pairs; the five round-8 packages vs the supplemental source-mapping table) | Passed: 44 tracked files, 286 declarations in source and ledger; exact multiset equality. Round-8 packages had 70 source declarations and exactly 70 mapped names, with no missing, extra or duplicate names. Two initial all-ledger audit attempts failed in the one-off parser (first expected backticks around the declaration cell; second duplicated the package prefix already present in the source path). Corrected parser passed; repository source and inventory rows were not changed to accommodate the parser. |
| `go test -count=1 -run '^TestNextcloudStage44$' -v ./internal/reconcile` | Passed with the exact expected skip: `set NC_STAGE44_URL to run the disposable real-Nextcloud check`. Required environment was unavailable; real-service behavior is not claimed. |
| `go test -list '^Test' ./...` and Linux/arm64+`integration` list-only discovery | Reused prior passed Darwin and Linux/arm64+integration discovery evidence: round 8 changed no Go source or build tags. Discovery is not test-body execution; opt-in and service profiles remain unrun as listed below. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `git diff --check` | Passed after round-8 docs edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 packages reported cached. Common gate passed; not fresh race execution evidence. |
| Full real-service stages, `storage-modes`, `scripts/step12-primitives.sh`, opt-in 4-GiB/full-maintenance/cache/full-intent and stage-5.3 profiles, full Linux privileged/tagged suite | Not run. No profile or gate is waived. |
| Cold/warm and per-profile CPU, cgroup memory, disk, duration, privilege measurements; selected GitHub-hosted runner workflow/feasibility | Not completed. Local Docker is not runner evidence; the repository has no checked-in workflow or runner allocation. |

README and examples were reviewed for impact; no end-user behavior changed and
there is no tracked `examples/` directory. A package-level declaration count and
ledger/source equality audit does not establish complete assertion/requirement
traceability or full profile execution.

**Disposition:** blocked, not passed. This is the final round of the explicit
eight-round authorization, granted because the inventory remains incomplete.
Round 8 does not authorize a ninth round. The source/requirement matrix and
selected-runner evidence remain incomplete; 1.2 stays gated. No gates or profiles
were waived.

## Round-9 source mapping, checks and disposition

The new [`Round-9 clause evidence`](refactor-inventory-1.1.md) subsection maps
all 33 `internal/volume` declarations. It distinguishes fail-closed directory
and dedicated storage behavior, helper/parent ownership, actual runtime guards,
and boundaries between synthetic mount tables, Linux temporary fixtures,
opt-in mounted-volume tests and `scripts/step12-primitives.sh`. No tests or
product behavior changed.

Environment: Mac M4 Pro / Apple Silicon; Darwin/arm64 Go 1.27.4; Docker Desktop
Linux/arm64 (`aarch64`) with the user's retained 8-GiB memory cap and 4-CPU
measurement cap. On the corrected container run, cgroup reported
`memory.max=8589934592`, `cpu.max=400000 100000`, and peak
`498,642,944` bytes. This is local Docker evidence only, not GitHub-hosted
`ubuntu-24.04-arm`, runner-fit, Raspberry Pi or device evidence.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./internal/volume` | Passed on Darwin/arm64; 0.228s. Linux-only tests are excluded by this host selection. |
| Initial `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g ... go test -json -count=1 -tags=integration ./internal/volume` | Failed because `TestDescriptorBindingIncludesRemoteSourceAndMount` requires an existing absolute test root but its fixture hard-codes `/srv/ncsync`, absent in the ephemeral image. The test failed at config validation before its assertions. cgroup peak: 475,856,896 bytes. |
| Corrected Docker package check: same platform/cpu/memory caps, first `mkdir -p /srv/ncsync`, then `go test -count=1 -tags=integration ./internal/volume` | Passed locally on Linux/arm64+integration; package elapsed 0.057s; invocation wall 4.34s including image/module startup/download; cgroup peak 498,642,944 bytes. Creating the needed directory only in the disposable container does not alter repository files. `TestStep12DirectoryPrimitives`, `TestDirectoryEnrollmentWithUnownedRoot` and `TestMountedVolumeEnrollmentIntegration` skipped because their explicit fixture variables were not supplied. Root-only foreign-owner test ran and passed. |
| Python declaration audit (tracked source pairs vs ledger; round-9 source declarations vs clause table) | Passed after correcting the audit parser: 44 tracked files / 286 declarations exactly match the ledger; all 33 volume declarations are mapped exactly once. The first parser attempt matched no rows because it assumed backticks surrounded the entire package/source cell; source and inventory were unchanged. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed after the round-9 inventory, handoff and progress updates. |
| `git diff --check` | Passed after the round-9 inventory, handoff and progress updates. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Required common-gate result, not fresh race execution. |
| `scripts/step12-primitives.sh`, mounted-volume opt-in, all real-service/image/stress profiles, cold/warm/per-profile resource matrix, actual selected GitHub-hosted runner | Not run/measured. No gate or profile waived. |

README and examples were reviewed; this internal inventory update changes no
end-user behavior, and no tracked `examples/` directory exists.

## Round-10 state inventory and verification

`docs/refactor-inventory-1.1.md` now has a clause-evidence subsection naming all
48 declarations in `internal/state`. It identifies the exact assertions for
identity and read-only inspection, audit and absence state, scan/reclaim work,
migrations and fail-closed handling, ownership-safe rebuild, bounded compaction,
and the separate full-population/cache profiles. It records the build/environment
guards and the test-storage boundary: internal rebuild tests are not a supported
production repair path, and the Linux mounted-volume test remains explicitly
gated. The directory integration fixture uses production guard hooks but is not
evidence of non-root execution simply because of its test name. Full suite
inventory, exact clause completeness, resource and runner evidence remain open.

Environment: Mac M4 Pro / Apple Silicon, Darwin/arm64, Go 1.27.4; Docker Desktop
Linux/arm64 (`aarch64`), Docker Desktop 27.5.1. The Docker package run used
`--cpus=4 --memory=8g`; cgroup reported `cpu.max=400000 100000` and
`memory.max=8589934592`. Local Docker results are not hosted-runner, Pi or device
evidence.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./internal/state` | Passed on Darwin/arm64; 30.847s. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 sh -c 'mkdir -p /srv/ncsync && ... && go test -count=1 -tags=integration ./internal/state'` | Passed on local Linux/arm64+integration; package time 6.998s; provisioned `/srv/ncsync` in the ephemeral container. The disposable mounted-volume case skipped because `NCSYNC_TEST_DISPOSABLE` and `NCSYNC_TEST_VOLUME_ROOT` were not supplied. No cgroup peak was captured. |
| 48-case state mapping audit (source declarations against round-10 subsection) | Passed: exact match of 48 names; no missing, extra or duplicate declarations. |
| Full ledger/source declaration audit (44 files / 286 declarations) | Passed: exact source/name match, 286 rows. First audit attempt incorrectly expected backticks around the declaration cell; corrected parser passed without source or inventory workarounds. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check` | Passed after inventory/handoff/progress edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed; all 15 Darwin/arm64 package results reported cached. Common gate passed, not fresh race execution. |
| Default host and Linux/arm64+integration list-only discovery | Reused successful prior evidence: round 10 changed only inventory/handoff/progress documentation, not Go source or build tags. Discovery is not test-body execution. |
| Real-service stages, `storage-modes`, `scripts/step12-primitives.sh`, remaining opt-in/privileged profiles, cold/warm matrix and actual selected GitHub-hosted runner feasibility | Not run/measured this round; none is waived. |

README and examples were reviewed for impact; no user-facing behavior changed
and no tracked `examples/` directory exists.

## Round-11 publisher inventory and verification

The durable [`Round-11 clause evidence`](refactor-inventory-1.1.md) subsection
maps all 25 `internal/publisher` declarations, including subtest ownership,
injected durability/replay boundaries, integration fixtures and opt-in profiles.
It separates deterministic fake-storage sync-loss modeling from guarded Linux
directory/mounted-volume profiles and the 22,102-intent resource profile. No
Go source or product behavior changed.

Environment: Mac M4 Pro / Apple Silicon, Darwin/arm64, Go 1.27.4; Docker Desktop
Linux/arm64 (`aarch64`), Docker client/server 27.5.1. The focused container
command used `--cpus=4 --memory=8g`, per the user's selected local cap. This is
not GitHub-hosted `ubuntu-24.04-arm`, runner-fit, Raspberry Pi or device evidence.

| Command / evidence | Result |
|---|---|
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 go test -count=1 -tags=integration ./internal/publisher` | Passed local Linux/arm64+integration package selection; package time 0.929s; container module downloads occurred. The temporary-root fresh-session and 18-case restart-boundary matrix executed. Dedicated mount, external container-recreation and full-intent profiles require their documented fixture variables and were not exercised. |
| `go test -count=1 ./internal/publisher` | Passed on Darwin/arm64; package time 0.268s. Linux-only fixtures are excluded by host selection. |
| Publisher source-mapping audit | Passed: exact 25 source declarations / 25 uniquely mapped names across the four publisher test files. |
| Full inventory source audit | Passed after correcting the audit script's source-cell parser: 44 tracked files / 286 source declarations exactly match 286 ledger rows. The first round-11 attempt failed in the one-off parser because it split the package/source cell incorrectly; no repository source or inventory was changed to satisfy that parser. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check` | Passed after inventory/handoff/progress edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; `0 issues`. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Required common gate result, not fresh race execution evidence. |
| Real-service stages, `storage-modes`, `scripts/step12-primitives.sh`, dedicated-mount publisher pipeline, persistent-container phases, full-intent replay, other opt-in/privileged profiles | Not run this round; no profile/gate is waived. |
| Cold/warm and per-profile CPU/RSS/cgroup memory/disk/duration matrix; actual selected hosted-runner feasibility | Not completed. Local Docker is not runner evidence; no CI workflow/allocation is present. |

README and examples were reviewed for impact; this inventory-only work changes
no user-facing behavior, and no tracked `examples/` directory exists.

## Round-12 runtime inventory and verification

The durable [`Round-12 clause evidence`](refactor-inventory-1.1.md) subsection
maps all 44 declarations across the selected `cmd/ncsync` runtime/scheduler,
Linux recovery/status/CLI, and `internal/controller` sources. It identifies
exact local assertions, parent-only subprocess helpers and the fixed mount,
root/CAP_SYS_ADMIN, non-root, and DAC-dependent selection constraints. The
focused Linux subset passed, but the broad Linux package run demonstrated that
the local root container cannot execute mount- or ordinary-DAC-dependent
profiles as valid pass evidence.

Environment: Mac M4 Pro / Apple Silicon, Darwin/arm64, Go 1.27.4; Docker Desktop
Linux/arm64 (`aarch64`), Go 1.27 image, `--cpus=4 --memory=8g`. These local
Docker results are not GitHub-hosted `ubuntu-24.04-arm`, Raspberry Pi or device
evidence.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./cmd/ncsync ./internal/controller` | Passed on Darwin/arm64; package times 0.919s and 0.275s. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 sh -c 'mkdir -p /srv/ncsync && go test -count=1 -tags=integration ./cmd/ncsync ./internal/controller'` | `internal/controller` passed. Broad `cmd/ncsync` selection failed: three dedicated tests require `/service-volume*` mountpoints; directory chmod/permission cases expected EACCES but the container ran as root, which bypasses ordinary DAC. This is an environment/fixture limitation, not a pass. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 sh -c 'mkdir -p /srv/ncsync && go test -count=1 -tags=integration -run "^Test(DirectorySessionRecoveryRequiresOriginalEnrolledTreeIntegration|DirectoryRuntimeRecoveryReopensActualEngineIntegration|DirectoryRuntimeRecoveryReplayBoundaryFailureClosesAndRetriesIntegration|DirectoryRuntimeShutdownCancelsBlockedReplacementReplayIntegration|DirectoryStatusLiveAndOfflineInspectionIntegration|DirectoryOfflineStatusDoesNotEnrollOrRepairStateIntegration)$" ./cmd/ncsync && go test -count=1 -tags=integration -run "^(TestRetryPolicyBackoffAndServerFloor|TestParseRetryAfterBothHTTPForms|TestClassifyAndRestoreDelayConservatively)$" ./internal/controller'` | Passed on local Linux/arm64+integration: six temporary-directory runtime/status cases and all three controller declarations. Does not cover dedicated mount, root-DAC failure, or non-root CLI profiles. |
| Source audit (eight selected source files vs Round-12 table) | Passed: exact 44 declaration names, including three helpers with parent-only ownership; no missing, extra or duplicate names. First audit attempt selected no ledger rows because its parser incorrectly assumed backticks around declaration cells; the corrected audit passed without source or inventory workarounds. |
| Full ledger/source audit | Passed: exact `(source path, declaration)` equality for 44 tracked Go test files / 286 declarations. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check` | Passed after Round-12 edits. |
| `golangci-lint run ./...`; `go vet ./...`; `go test -race ./...` | Passed on Darwin/arm64; lint 0 issues, vet no findings, all race package results cached. Race gate passed but did not freshly execute race tests. |
| Real-service stages, `storage-modes`, `step12-primitives`, dedicated-mount and non-root/DAC runtime profiles, stress profiles, cold/warm resource matrix and actual selected hosted-runner feasibility | Not run/measured this round. No gate/profile is waived; no hosted-runner fit or physical-device evidence is claimed. |

README and examples were reviewed for impact; this inventory-only update changes
no user-facing behavior, and there is no tracked `examples/` directory.

## Round-13 scope reconciliation, verification and disposition

The current `docs/requirements.md` release-evidence policy excludes only tests
that require an exact real filesystem-root mount specifically for dedicated
(full-access disk) mode. Dedicated product contracts remain unchanged. The
inventory now distinguishes those excluded gates from deterministic dedicated
checks, directory and non-root/DAC profiles, synthetic mount parsing, Docker
host-bind/volume primitives, and unique real-service/resource evidence. Excluded
scenarios are not passed. The stage-4.6/5.1/5.2 and dedicated stage-5.3 service
profiles, full-intent population, and exact dedicated mount/recovery cases are
explicitly classified in `docs/refactor-inventory-1.1.md`; directory `storage-modes`
and the stage-5.3 non-root directory profile remain in scope. Missing real-service
assertions and distinct resource dimensions remain visible as unverified needs,
not silently equated or removed.

The round-12 broad Linux failure is now interpreted against this policy: absent
dedicated mounts were excluded-profile prerequisites; root execution bypassing
DAC faults still invalidated the directory permission cases and does not satisfy
their in-scope non-root gate. This round reran the nine directory runtime/status/
recovery/CLI cases as a non-root user rather than treating the old root run as
evidence.

Environment: Mac M4 Pro / Apple Silicon, Darwin/arm64, Go 1.27.4; Docker Desktop
Linux/arm64 (`aarch64`), Go 1.27 container, `--cpus=4 --memory=8g`. Focused Linux
directory runtime checks used UID/GID 1000, a read-only source bind, and private
temporary Go caches. Local Docker is not selected GitHub-hosted runner or device
evidence.

| Command / evidence | Result |
|---|---|
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g --user 1000:1000 -v "$PWD:/src:ro" -w /src -e GOCACHE=/tmp/ncsync-gocache -e GOPATH=/tmp/ncsync-gopath -e GOMODCACHE=/tmp/ncsync-gopath/pkg/mod golang:1.27 go test -count=1 -tags=integration -run '^(TestDirectoryCLIRuntimeCommandsIntegration|TestDirectoryStatusLiveAndOfflineInspectionIntegration|TestDirectoryOfflineStatusDoesNotEnrollOrRepairStateIntegration|TestDirectoryRuntimeRecoveryAfterSQLiteCloseFailureIntegration|TestDirectorySessionRecoveryRequiresOriginalEnrolledTreeIntegration|TestDirectoryRuntimeRecoveryReopensActualEngineIntegration|TestDirectoryRuntimeRecoveryReplaysPendingIntentAfterPermissionRestorationIntegration|TestDirectoryRuntimeRecoveryReplayBoundaryFailureClosesAndRetriesIntegration|TestDirectoryRuntimeShutdownCancelsBlockedReplacementReplayIntegration)$' ./cmd/ncsync` | Passed all nine selected Linux/arm64+integration cases, including directory non-root CLI and both DAC-dependent tests; no dedicated mount test selected. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g --user 1000:1000 -v "$PWD:/src:ro" -w /src -e GOCACHE=/tmp/ncsync-gocache -e GOPATH=/tmp/ncsync-gopath -e GOMODCACHE=/tmp/ncsync-gopath/pkg/mod golang:1.27 go test -count=1 -tags=integration -run '^(TestGuardValiditySeparatesValidatedSessionFromWriterExclusion|TestParseMountInfoEscapedFields|TestExpectedMountRequiresExactUniqueMountpointAndSource|TestMountIdentityEncodesIndependentMountFields|TestCheckOnOrdinaryDirectoryRejectsBeforeCreatingAnything)$' ./internal/volume` | Passed on local Linux/arm64+integration; deterministic session/identity and ordinary-directory rejection assertions ran without a real dedicated mount. |
| `go test -count=1 -run '^(TestGuardValiditySeparatesValidatedSessionFromWriterExclusion|TestParseMountInfoEscapedFields|TestExpectedMountRequiresExactUniqueMountpointAndSource|TestMountIdentityEncodesIndependentMountFields|TestCheckOnOrdinaryDirectoryRejectsBeforeCreatingAnything)$' ./internal/volume` | Darwin command exited successfully but selected no tests because these cases are Linux build-tagged. It is not execution evidence; corrected Linux run above passed. |
| Python declaration audit: tracked `*_test.go` `(source path, declaration)` pairs versus first 286-row ledger | Passed: 44 tracked files, 286 declarations in source and ledger, exact multiset equality; no missing, extra or duplicate rows. First audit attempt parsed only the `Test` prefix rather than the full declaration name; corrected parser passed without repository source or ledger workarounds. |
| `go test -list '^Test' ./...` | Passed Darwin host discovery: 225 listed test declarations across 15 packages; list-only, no bodies executed. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g ... golang:1.27 go test -tags=integration -list '^Test' ./...` | Passed Linux/arm64+integration discovery: 286 listed test declarations across 15 packages; list-only, no bodies executed. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check` | Both passed after inventory, handoff and progress edits; the diff check was rerun after the final handoff/progress update. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. This is the required common gate result, not fresh race execution evidence. |
| `README.md` / tracked `examples/**` review | README reviewed; no product/user-facing behavior changed, so no README edit. No tracked examples exist. |
| Dedicated real-root-mount cases; real-Nextcloud stages; full `storage-modes` script; `step12-primitives`; 4-GiB, full-maintenance/cache/full-intent and remaining stage-5.3 profiles; cold/warm/resource matrix and selected hosted-runner feasibility | Not run this round. Dedicated exact-root-mount cases are excluded, not passed; every other profile/evidence gap remains outstanding. |

**Disposition:** **in progress**, not passed. The scope reconciliation resolves
which dedicated exact-root-mount gates are excluded, but complete clause-level
traceability, shell/Compose/deployment assertion ownership, unique in-scope
service/resource evidence, cold/warm/profile measurements and selected-runner
feasibility remain incomplete. The user explicitly authorized/reaffirmed the
1.1-only reset/extension of up to eight additional rounds (16 total) because the
inventory remains incomplete; no gate is waived.

## Round-14 script/fixture ownership, verification and disposition

The durable [`Script, fixture and assertion ownership`](refactor-inventory-1.1.md)
section now decomposes the script-level rows into explicit harness predicates and
ownership boundaries. It records generated credential/env isolation, API and
service readiness, push setup, TLS and profile setup, production-image settings,
directory sync/status/checkpoint/recovery predicates, stage-5.3 profile limits,
scoped teardown, Compose health/dependency wiring, and step12 volume/bind
create/reopen plus separate reader checks. It distinguishes these script-owned
assertions from the Go case invoked underneath, keeps parent-only helper work
with its parent and preserves the exact dedicated real-root-mount exclusions.
This is inventory documentation only; no test or product behavior changed.

The explicit 1.1-only authorization remains a reset/extension of up to eight
additional rounds (16 total), because the inventory is still incomplete. It
waives no gate. The active selected-runner budget remains the planned
`ubuntu-24.04-arm` 4-CPU/16-GB/14-GB runner with 5–10 minute target and 10-minute
maximum; this round did not provision or measure that runner.

Environment: Darwin/arm64, Go 1.27.4; the previously selected local Docker
environment is Mac M4 Pro Docker Desktop Linux/arm64 with 4 CPUs and 8 GiB. No
Docker test body was executed in round 14. Linux and host discovery results from
round 13 remain reusable because tracked Go source, tags and selection did not
change.

| Command / evidence | Result |
|---|---|
| Python declaration audit: tracked test source `(path, declaration)` pairs versus the 286-row inventory | First one-off parser attempt failed because it prefixed the package name to the already package-qualified source path; corrected parser passed with exact 44-file/286-declaration equality. No source or ledger workaround was made. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `git diff --check` | Passed after inventory, handoff and progress edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Required common gate passed, but no fresh race execution. |
| `go test -list '^Test' ./...` and Linux/arm64+`integration` list-only discovery | Reused round-13 successful host (225 declarations) and Linux/arm64+integration (286 declarations) discovery. List-only; no bodies executed. Go source and selection did not change. |
| Linux tagged runtime profiles, real-service stages, `storage-modes`, `step12-primitives`, remaining opt-in workloads, cold/warm resource measurements and selected hosted-runner feasibility | Not run/measured this round. No profile or gate is waived; local Docker is not hosted-runner evidence. |
| README and tracked examples review | README reviewed; no user-facing behavior changed and no tracked `examples/` directory exists. |

**Disposition:** **in progress**, not passed. Shell/Compose/fixture harness
ownership is more specific, but the complete requirement-to-assertion matrix,
unique in-scope real-service/resource claims, remaining profile measurements and
selected-runner feasibility are still incomplete. The 1.1-only reset is recorded
above and in the orchestration history with its reason; no gate is waived.

## Round-15 service/profile reconciliation and verification

The durable [`Round-15 in-scope service claims and resource-profile
reconciliation`](refactor-inventory-1.1.md) section maps stage-4.4 and the
directory production-image path to exact requirement clauses and observable
claims, and records what those boundaries do not prove. It keeps the stage-5.1
remote audit/repair and stage-5.2 real-service maintenance evidence distinct
from the excluded dedicated exact-root-mount tests. It also distinguishes the
single in-scope stage-5.3 directory profile from the three excluded dedicated
profiles, and retains the separate default paging, 4-GiB, full-maintenance,
cache-scaling and 22,102-intent resource populations. No test or product behavior
changed.

The in-scope opt-in `TestRealFourGiBTransferResumeAndReplacement` was executed
on Mac M4 Pro Docker Desktop Linux/arm64 (`aarch64`), Go 1.27, with
`--cpus=4 --memory=8g`; cgroup confirmed `cpu.max=400000 100000` and
`memory.max=8589934592`. This is local Docker evidence, not selected hosted-runner
or target-device evidence. The test used a loopback HTTP fixture and temporary
filesystem; it exercised 4 GiB total streamed I/O, a 2-GiB checkpoint/reopen,
full checksum, and replacement. Whole Docker invocation time includes first-use
module downloads and startup.

| Command / evidence | Result |
|---|---|
| `/usr/bin/time -p docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "container-memory.max="; cat /sys/fs/cgroup/memory.max; printf "container-cpu.max="; cat /sys/fs/cgroup/cpu.max; NCSYNC_LARGE_TRANSFER=1 go test -count=1 -run "^TestRealFourGiBTransferResumeAndReplacement$" ./internal/transfer; rc=$?; printf "container-memory.peak="; cat /sys/fs/cgroup/memory.peak; exit $rc'` | Passed; test package elapsed 12.775s. cgroup `memory.peak=4,233,895,936` bytes; full Docker invocation wall time 29.70s including module downloads/startup. No container disk peak/quota, process RSS, hosted-runner timing or sustained-throughput result was collected. |
| Python declaration audit: tracked Go `(source path, declaration)` pairs vs inventory ledger | Passed: 44 tracked files / 286 source declarations / 286 inventory rows; exact multiset equality. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| Linux/arm64+`integration` and Darwin list-only discovery | Reused round-13 successful evidence: Go source, tags and selection are unchanged. Discovery only; no bodies executed. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Common gate passed, not fresh race execution. |
| `git diff --check` | Passed after final inventory, handoff and progress edits. |
| Stage-4.4, full directory `storage-modes`, step12 volume/bind/reader profiles, full-maintenance, cache-scaling, 22,102-intent replay, in-scope stage-5.3 directory profile, cold/warm matrix and selected hosted-runner feasibility | Not run/measured this round; no in-scope profile or gate is waived. |
| `README.md` / tracked examples review | README reviewed; no user-facing behavior changed and no tracked `examples/` directory exists. |

**Disposition:** **in progress**, not passed. Exact stage-4.4 and directory
image claim boundaries are more precise, and the 4-GiB profile now has one local
Linux/arm64 cgroup measurement. The full clause/assertion map, remaining
in-scope profiles, cold/warm/resource dimensions and selected-runner feasibility
are still incomplete. In this invocation, the user reaffirmed the 1.1-only
extension up to 16 total rounds because inventory remains incomplete; no gate
is waived.

## Historical remaining-work checkpoint (round 16; superseded)

This checkpoint is retained as historical round-16 evidence. Later round
records below supersede its budget, environment and next-eligible statements;
see the current status and the most recent disposition at the end of this handoff.

1. Finish exact requirement-to-assertion mapping for remaining declarations,
   shell/Compose predicates and profile selectors. Narrow generic family labels
   to clauses actually asserted; keep helper ownership with parents, leaf
   ownership provisional until 1.2, and distinguish deterministic, service,
   image, manual and excluded dedicated-mount evidence.
2. Run and reconcile remaining in-scope real-service/image/primitive profiles.
   The non-root directory stage-5.3 profile now has one provisional local Docker
   sample; full-maintenance, cache-scaling, 4-GiB and default 200,000-entry
   profiles also have only local samples. The publisher 22,102-intent profile
   remains explicitly excluded in its exact dedicated-mount form and has no
   directory variant. Gather repeated cold/warm and per-profile CPU, cgroup
   memory, disk, duration and privilege evidence without substituting workloads.
3. Reconcile host and Linux `go test -list`/`-json` selections against tracked
   sources, tags, variables and exact skip reasons; current discovery is
   225 host / 286 Linux+integration declarations and does not prove all bodies
   or fixture profiles ran.
4. The selected `ubuntu-24.04-arm` budget remains 4 CPUs/16 GB RAM/14 GB SSD,
   5–10 minute target, 10-minute maximum. The selected hosted ARM64 baseline
   workflow has now started on PR #1, but its measured race-suite and primitive
   steps have not completed and its logs are unavailable; feasibility is still
   unverified. User decision: local Docker results are provisional. Do not make
   hosted feasibility claims, waive gates or start 1.2 before 1.1 passes.

**Checkpoint:** 1.1 is **blocked**, not passed: the user-authorized 1.1 round
budget ends at round 20 and further work requires new explicit authorization.
The user
authorized four additional rounds (20 total for 1.1 only) because inventory and
evidence remain incomplete; the user decided local Docker results are
provisional and hosted-runner feasibility is unverified. No gate was waived.
The in-scope directory production-image path passed locally through interruption,
container recreation and resume; the script's dedicated stage-4.6 smoke also
passed but remains excluded from required gates. Exact 44-file/286-declaration
and host/Linux discovery evidence remains reusable because Go sources and
selectors did not change. Round 19 passed `./scripts/step12-primitives.sh`;
volume, host-bind and reader assertions are recorded separately below. Continue
the clause/profile mapping and remaining in-scope service/resource checks.
Obtain hosted-runner feasibility evidence if available.
**Next eligible:** none until new explicit round-budget authorization; 1.2
remains gated.

## Orchestration history

- **Round 1:** Durable progress: test-file inventory (44 files/286 declarations),
  host and Linux/integration discovery, four default skips with reasons, one
  suite timing sample, high-level requirement mapping, integration profile and
  environment baseline. Checkpoint: finish case-level and clause-level mapping,
  cold/warm/resource/runner assessment, and validation reconciliation. Outcome:
  **in progress**; complete 1.1 deliverable is not yet evidenced.
- **Round 2:** Durable progress: verified tracked count remains 44 files/286
  declarations; added requirement-clause candidate/evidence/limitation map and
  exact selection/profile entry-point distinctions; documented README/examples/CI
  review and re-ran focused, shell syntax and common gates. Checkpoint: complete
  one-row-per-case/profile ownership, shell assertion/fixture inventory,
  cold/warm/resource and runner feasibility baseline. Outcome: **in progress**;
  1.1 deliverable remains incomplete.
- **Round 3:** Durable progress: added declaration-level inventory for all 286
  tracked declarations, candidate selector/leaf/clause/source mappings, script/
  fixture/assertion ledger, current host/Linux list-only discovery and Docker
  resource snapshot; exact ledger/source audit, shell syntax and common gates
  passed. Checkpoint: resolve candidate rows to exact assertion/subtest/helper/
  skip/profile ownership; finish clause-level review and cold/warm/resource/CI
  feasibility assessment. Outcome: **in progress**; full 1.1 matrix and
  feasibility evidence remain incomplete.
- **Round 4:** Durable progress: source-audited representative nested subtests,
  helper ownership, runtime skip guards and distinct profile semantics; recorded
  exact selection consequences and confirmed that generic family labels and
  declaration rows are not a clause/assertion-complete matrix. Focused shell and
  inventory audits plus common gates passed; tagged runtime, opt-in, service and
  resource profiles remain unrun. Checkpoint: clause/assertion-level mapping,
  cold/warm and resource measurements, and runner feasibility require an
  authorized round-limit reset and a defined Linux/arm64 budget. Outcome:
  **blocked**; 1.1 is not passed, and 1.2 remains gated.
- **Round 5:** User-authorized reset/extension to eight total rounds for 1.1
  only, due to incomplete inventory; user-selected budget is the standard free
  GitHub public-repository `ubuntu-24.04-arm` runner (4 CPUs, 16 GB RAM, 14 GB
  SSD; 5–10 minute target, 10-minute maximum), sourced to GitHub runner
  specifications. Durable progress: source-confirmed narrow mappings for CLI,
  config and scheduler declarations, including assertion boundaries; focused
  Darwin and Linux/arm64 container tests passed; declaration audit and common
  gates passed/reused as recorded. Checkpoint: continue assertion/clause mapping
  for remaining packages, then finish script/fixture mapping and measure cold/
  warm/resource feasibility on the selected runner. No gates were waived; runner
  fit and full inventory remain unverified. Outcome: **in progress**; 1.2 stays
  gated.
- **Round 6:** The user confirmed the eight-total-round extension for 1.1 only
  because the inventory is incomplete; the user-selected local Docker memory
  limit is 8 GiB (the run also used a 4-CPU cap) and is explicitly not
  GitHub-runner evidence.
  Durable progress: narrowed audit, diagnostics and maintenance case assertions,
  helper and privilege boundaries; host and Linux/arm64+integration focused
  package checks passed; default 200,000-entry profile passed locally with a
  1,431,449,600-byte cgroup peak. Declaration/source audit (44 files/286
  declarations), shell syntax, diff check and common gates passed; race results
  were cached. Checkpoint: continue remaining package and clause mapping, finish
  shell/fixture crosswalk, gather representative cold/warm/resource evidence and
  obtain an actual or equivalent isolated selected-runner measurement. Local
  Docker sample cannot satisfy runner feasibility; no gates/profile were waived.
  Outcome: **in progress**; 1.2 remains gated.
- **Round 7:** The user-authorized extension to eight total rounds for 1.1 only
  remains in effect because the inventory is incomplete; the user selected local
  Docker with an 8-GiB memory cap for this case. Durable progress: source-audited
  all 24 DAV test declarations, narrowing assertions for DAV listing validity,
  resume metadata, Retry-After handoff, admission, throttling, credential refresh
  and redaction; Darwin and local Linux/arm64+integration focused package runs
  passed. The Linux container used 4 CPUs and 8 GiB, and is explicitly not
  GitHub-hosted runner evidence. Declaration/source audit passed (44 files/286
  declarations); shell syntax, diff check, lint, vet and race common gates passed
  (race results cached). The first audit script attempt was malformed by its path
  parser and the corrected audit passed. Checkpoint: map remaining package cases
  and clauses, finish shell/fixture ownership, extend local cold/warm/resource
   samples, and resolve selected-runner feasibility without treating local Docker
   data as runner evidence. No gate/profile was waived. Outcome: **in progress**;
   1.2 remains gated.
 - **Round 8:** The explicit user-authorized extension to eight total rounds for
  ID 1.1 only was granted because the inventory was incomplete; the user selected
  local Docker with an 8-GiB memory cap. Durable progress: added assertion/
  requirement-boundary mappings for 70 declarations across push, reconciliation,
  transfer, resource and staging; focused Darwin and local Linux/arm64+integration
  package checks passed, with Docker additionally limited to 4 CPUs and reporting
  a 1,611,907,072-byte cgroup peak. The selected-service `TestNextcloudStage44`
  skip was confirmed due to missing disposable fixture variables. Exact 44-file/
  286-declaration source audit, shell syntax, diff check, lint, vet and race gates
  passed; race results were cached. No real-service, image, primitive, stress,
  full privileged-suite, cold/warm matrix or selected GitHub-runner feasibility
  was claimed or waived. Checkpoint: 1.1 remains incomplete and blocked after its
  final authorized round; a further same-ID round needs new explicit
   authorization, and 1.2 remains gated. Outcome: **blocked**.
 - **Round 9:** The user explicitly authorized a second budget reset, adding up
  to eight rounds for a maximum of 16 total on 1.1 only, because the inventory
  remains incomplete. The user selected local Mac M4 Pro Docker for ARM64
  measurements while retaining the 8-GiB memory limit; this is not actual
  GitHub-hosted evidence and no gate is waived. Durable progress: mapped all 33
  volume declarations and exact STO/DATA/RES boundaries; Darwin package check
  passed. Initial local Linux/arm64+integration package run failed because the
  ephemeral container lacked `/srv/ncsync`; after creating that expected test
  fixture inside the disposable container, the package passed at 498,642,944
  bytes cgroup peak (8-GiB memory and 4-CPU caps). Three opt-in fixture cases
  skipped as recorded. Exact 44-file/286-declaration audit and 33-case
  round-9 mapping audit passed after correcting the audit parser. Checkpoint:
  continue same-ID state repository/rebuild mapping, then remaining
   script/profile/resource/runner work. Actual selected-runner feasibility,
   complete requirement matrix and unrun profiles remain open. Outcome:
   **in progress**; 1.2 remains gated.
 - **Round 10:** Durable progress: mapped all 48 `internal/state` test
  declarations to source-confirmed repository, absence, migration, scan/reclaim,
  rebuild, compaction and profile assertions, including build/environment guards
  and evidence limitations. Darwin focused state tests passed (30.847s), and
  local Docker Linux/arm64+integration state tests passed (6.998s) after
  provisioning `/srv/ncsync`; the mounted-volume test remained skipped without
  its explicit disposable-volume variables. Docker used 4 CPUs/8 GiB and is not
  selected GitHub-runner evidence. Full 44-file/286-declaration and 48-case
  audits, shell syntax, diff check, lint and vet passed; the race gate passed
  with all 15 package results cached. Real-service/stress profiles and
  cold/warm/runner matrix remain incomplete. This round follows the user's
  explicit second budget reset
  of up to eight additional rounds (16 total) for 1.1 only, because the
  inventory remains incomplete; no gate is waived. Checkpoint: continue
  publisher/remaining package mapping and complete fixture/profile/resource/
  runner evidence. Outcome: **in progress**; 1.2 remains gated.
 - **Round 11:** The user reaffirmed the explicit 1.1-only budget reset/extension
   of up to eight additional rounds, for 16 total, because the inventory remains
   incomplete; no gate is waived. Durable progress: mapped all 25 publisher
   declarations, nested assertions and guards, including fake-storage replay
   versus Linux guarded fixtures, persistent-container phases and the
   22,102-intent profile. Darwin and local Linux/arm64+integration focused
   package checks passed under the selected 8-GiB/4-CPU Docker cap. Exact
   publisher and full 44-file/286-declaration audits passed after correcting the
   first audit parser attempt. Shell syntax, diff check, lint, vet and race common
   gates passed; race results were cached. Checkpoint: map remaining
    `cmd/ncsync` runtime/recovery and controller cases/guards; complete
    script/profile/resource/runner evidence. Outcome: **in progress**; 1.2 stays
    gated. Next eligible is 1.1 round 12.
  - **Round 12:** The user authorized up to eight additional rounds (16 total)
    for 1.1 because its inventory remains incomplete; this reset applies only to
    1.1 and waives no gate. Durable progress: mapped all 44 runtime/scheduler/
    controller and related Linux recovery/status/CLI declarations, including
    parent-only helper ownership and exact UID/mount/capability/DAC guards.
    Darwin focused packages passed. Broad local Linux/arm64+integration execution
    failed because dedicated mountpoints were absent and root bypassed DAC
    permission faults; a narrow selection of six temporary-root status/recovery
    declarations and all three controller cases passed. Exact round table and
    full 44-file/286-declaration audits passed; shell syntax, diff check and
   common gates passed (race outputs cached). Dedicated mount, non-root/DAC,
   real-service, image, primitive, stress, cold/warm/resource and hosted-runner
   evidence remain outstanding. Checkpoint: finish script/Compose/fixture/
   deployment assertion ownership and requirement-clause reconciliation, then
   remaining profiles/resource/runner evidence. Outcome: **in progress**;
   1.2 remains gated. Next eligible is 1.1 round 13.
  - **Round 13:** The user reaffirmed the 1.1-only reset/extension of up to eight
    additional rounds (16 total) because the inventory remains incomplete; this
    reason and reset apply only to 1.1, and no gate is waived. Durable progress:
    reconciled exact dedicated real-root-mount exclusions against updated
    requirements, preserving directory/non-root/DAC/synthetic/step12 evidence
    and retaining unique stage 4.6/5.1/5.2 service assertions, the 22,102-intent
    population, and stage-5.3 1/2-GiB distinctions as unverified evidence needs.
    Nine directory runtime/status/recovery/CLI cases passed as non-root on local
    Linux/arm64+integration, including both DAC-dependent cases; five focused
    volume identity/guard cases passed on Linux/arm64. Exact tracked declaration
    audit (44 files/286 rows), Darwin and Linux tagged discovery, shell syntax,
    lint, vet and race gates passed; race results were cached. The broad round-12
    mount prerequisite failures are now classified as excluded-profile evidence;
    root-bypassed DAC remains invalid, corrected here by non-root execution.
    Checkpoint: complete shell/Compose/fixture assertion ownership and reconcile
     unique service/resource claims to in-scope profiles, then measure remaining
     profiles/resource dimensions and runner fit. Outcome: **in progress**;
     1.2 remains gated. Next eligible is 1.1 round 14.
    - **Round 14:** The user authorized up to eight additional rounds (16 total)
     for ID 1.1 only because the inventory remains incomplete; this reset applies
     only to 1.1 and waives no gate. Durable progress: expanded script-level
     inventory into assertion ownership for generated env/project isolation,
     service/push readiness, TLS/profile setup, production-image predicates,
     directory-mode transfer/status/recovery predicates, stage-5.3 limits,
     scoped teardown, Compose health dependencies, and distinct step12
     volume/bind/create/reopen/reader checks. Exact tracked inventory audit
     passed (44 files/286 declarations) after correcting a one-off parser's
     duplicated package prefix; shell syntax, diff check, lint and vet passed;
     race gate passed with cached package results. Round-13 host and
     Linux/arm64+integration list-only discoveries were reused; no Linux runtime
      profile or hosted-runner measurement was run this round. Checkpoint: map
      remaining unique service/resource evidence and requirement clauses, finish
      profile reconciliation, and gather feasible resource/runner measurements.
      Outcome: **in progress**; 1.2 remains gated. Next eligible is 1.1 round 15.
    - **Round 15:** The user reaffirmed the 1.1-only budget reset/extension up to
      eight additional rounds (16 total) because the inventory remains incomplete;
      this applies only to 1.1 and waives no gate. Durable progress: mapped exact
      stage-4.4 push/poll/full-scan/retry claims and directory production-image
      recovery claims to requirements; retained stage-5.1/5.2 real-service gaps;
      clarified in-scope vs excluded stage-5.3 profiles; and ran the distinct
      4-GiB transfer locally on Docker Linux/arm64 with 4 CPUs/8 GiB. It passed
      in 12.775s test time with a 4,233,895,936-byte cgroup peak (29.70s whole
      invocation including downloads/startup). Exact 44-file/286-declaration
      audit, shell syntax, lint (0 issues), vet and race gates passed; race
      outputs were cached. Host/Linux list-only discoveries were reused because
      Go sources and selection did not change. The full matrix, other in-scope
      profiles, cold/warm resource matrix and selected hosted-runner evidence
      remain incomplete. Checkpoint: finish exact clause/profile mappings, run
      feasible distinct profiles and continue runner-feasibility assessment.
      Outcome: **in progress**; 1.2 remains gated. **Next eligible:** 1.1, same-ID
      round 16.
    - **Round 16:** The user authorized up to eight additional rounds (16 total)
      for 1.1 because the inventory remains incomplete; the reset applies only
      to 1.1 and waives no gate. Durable progress: ran the opt-in full repository
      maintenance profile (200,000 entries/22,102 intents) and the distinct
      cache-scaling profile (200,000 keys, 600,000 lookups at each of 16/32-MiB
      cache targets) on the selected local Mac M4 Pro Docker Linux/arm64
      environment with 4 CPUs/8 GiB. Both passed: maintenance 47.878s and
      1,414,569,984-byte cgroup peak; cache 17.225s and 1,446,661,144-byte
      peak, with misses falling 597,328→270,515 and cache use rising
      17,251,827→34,503,155 bytes. These are local samples, not hosted-runner
      evidence. The full clause/assertion reconciliation, in-scope directory
      stage-5.3/service/primitive evidence, repeated resource matrix, and
      selected `ubuntu-24.04-arm` feasibility remain incomplete. The authorized
      16-round budget is exhausted; further 1.1 work needs new explicit
      authorization and outstanding prerequisite/decision resolution. Outcome:
      **blocked**; 1.2 remains gated. **Next eligible: none.**

## Round-16 verification and blocker

Environment: Darwin/arm64 host, Go 1.27.4; Docker Desktop Linux/arm64 on the
user-selected Mac M4 Pro, capped at 4 CPUs/8 GiB. Both focused profiles ran in
fresh containers and reported `cpu.max=400000 100000`,
`memory.max=8589934592`, and no cgroup memory events. Detailed commands and
profile metrics are in the round-16 section of `docs/refactor-inventory-1.1.md`.

| Command / evidence | Result |
|---|---|
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -e NCSYNC_TEST_CACHE_SCALING=1 -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "memory.max="; cat /sys/fs/cgroup/memory.max; printf "cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -run "^TestRepositoryCacheSensitiveScalingAboveOneGiB$" -v ./internal/state; rc=$?; printf "memory.peak="; cat /sys/fs/cgroup/memory.peak; printf "memory.events="; tr "\n" "," < /sys/fs/cgroup/memory.events; printf "\n"; exit $rc'` | Passed; 17.225s, cgroup peak 1,446,661,144 bytes; cache misses decreased from 597,328 to 270,515 as target grew 16 to 32 MiB. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -e NCSYNC_TEST_FULL_MAINTENANCE=1 -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "memory.max="; cat /sys/fs/cgroup/memory.max; printf "cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -run "^TestRepositoryMaintenanceAtFullPopulation$" -v ./internal/state; rc=$?; printf "memory.peak="; cat /sys/fs/cgroup/memory.peak; printf "memory.events="; tr "\n" "," < /sys/fs/cgroup/memory.events; printf "\n"; exit $rc'` | Passed; 47.878s, cgroup peak 1,414,569,984 bytes; 200,000 entries and 22,102 intents; submeasurements recorded in the inventory. |
| Initial cache-profile attempt using `/usr/bin/time` | Failed before `go test`: this container has no `/usr/bin/time`. Corrected plain `go test -v` invocation passed and reports test elapsed time. |
| Second cache-profile attempt using shell `time` | Failed before `go test`: this minimal container has no `time` utility. Corrected plain `go test -v` invocation passed. |
| Exact 44-file/286-declaration audit | Reuse prior successful audit: test sources and declaration ledger are unchanged; this round only adds profile results. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `git diff --check` | Passed. |
| `golangci-lint run ./...` | Passed; 0 issues. |
| `go vet ./...` | Passed; no findings. |
| `go test -race ./...` | Passed; all 15 package results were cached. Required common gate passed, but this is not fresh race execution evidence. |
| Linux/tagged discovery and README/examples review | Reuse prior passed discovery because no Go sources, tags or selectors changed. README/examples review remains applicable; no user-facing behavior changed and there is no tracked `examples/` directory. |
| In-scope directory stage-5.3, real-service, image and step12 profiles; repeated cold/warm and resource matrix; actual selected hosted-runner feasibility | Not run/measured. The runner has not been provisioned and local Docker is not hosted-runner evidence. These and exact clause-to-assertion completion prevent 1.1 passing. |

No test or production behavior changed. The authorized 16 rounds for 1.1 are
exhausted. Status is **blocked**, not passed: resumption requires new explicit
authorization and resolution/provisioning of remaining evidence prerequisites.
1.2 remains gated. **Next eligible: none.**

## Round-17 verification and continuation

Environment: Mac M4 Pro / Darwin arm64, Go 1.27.4; Docker Desktop Linux/arm64
(`aarch64`), Docker client/server 27.5.1. `docker info` reported 14 CPUs and
8,217,014,272 bytes Docker memory. The user-selected measurement cap is 4 CPUs
and 8 GiB; individual stage-5.3 profile containers enforce one CPU and their
profile-specific memory/swap limits. This is local Docker evidence only and is
provisional; hosted-runner feasibility remains unverified.

| Command / evidence | Result |
|---|---|
| `./scripts/integration.sh stage-5.3` | Script completed successfully on the local disposable Linux/arm64 stack. In-scope non-root directory profile passed: 31.33s test time, 18.583s recovery, 34,570,240-byte cgroup peak; detailed RSS/cgroup/resource samples are in `docs/refactor-inventory-1.1.md`. The harness also ran three dedicated profiles using excluded exact-root-mount scenarios; their execution is incidental and is not counted as required pass evidence. Script cleanup removed the stack, credentials and created volumes. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `git diff --check` | Passed after the final handoff/history edits, alongside the final common gates. |
| `golangci-lint run ./...` | Passed; 0 issues. |
| `go vet ./...` | Passed; no findings. |
| `go test -race ./...` | Passed; all 15 package results were cached. Required common gate passed, but no fresh race execution is claimed. |
| Exact 44-file/286-declaration source audit and Darwin/Linux+integration list-only discovery | Reused successful prior evidence: no Go sources, tags or selectors changed. Discovery remains list-only, not body execution. |
| README and tracked examples review | README review remains applicable; no user-facing behavior changed, and no tracked examples exist. |
| Other in-scope real-service/image/primitive profiles, repeated cold/warm/resource matrix, actual selected hosted-runner feasibility | Not run/measured; no gate or profile waived. Local Docker is not hosted-runner evidence. |

No test or production behavior changed. The user explicitly authorized a reset
of four additional rounds (20 total) for ID 1.1 because inventory and evidence
remain incomplete. The user decided to record local Docker results as
provisional, with hosted-runner feasibility unverified; no hosted measurements
are claimed and no gate is waived. Status is **in progress**, not passed:
exact clause/assertion traceability, remaining service/image/primitive evidence,
repeated resource measurements and hosted-runner feasibility remain open.
**Next eligible: 1.1, same-ID round 18; 1.2 remains gated.**

### Round-17 orchestration history

- **Round 17:** User-authorized four-additional-round budget reset, 20 total for
  ID 1.1 only, because inventory and evidence remain incomplete; this reset
  waives no gate. User decision: local Docker results are provisional and
  hosted-runner feasibility remains unverified; do not claim hosted measurements.
  Durable progress: completed `./scripts/integration.sh stage-5.3`; the in-scope
  non-root directory 256-MiB/one-CPU/capped profile passed locally and its
  resource/recovery samples and cleanup were recorded. Three exact dedicated
  root-mount profiles also ran as part of the script but remain excluded from
  required gates and are not claimed as acceptance passes. Shell syntax, diff
  check, lint, vet and race common gates passed; race results were cached.
   Checkpoint: continue clause/assertion completion and remaining in-scope
   service/image/primitive and repeated resource/runner assessment. Outcome:
   **in progress**; 1.2 remains gated. **Next eligible: 1.1 round 18.**

## Round-18 verification and continuation

Environment: Mac M4 Pro / Darwin arm64, Go 1.27.4; local Docker Desktop
Linux/arm64 (`aarch64`), Docker client/server 27.5.1. The storage-modes script
did not impose a cgroup quota or collect resource samples. This is local,
provisional evidence only; hosted-runner feasibility remains unverified.

| Command / evidence | Result |
|---|---|
| `./scripts/integration.sh storage-modes` | Passed. The local Linux/arm64 production image passed the directory-mode Nextcloud sync/update/status and interrupted-transfer/container-recreation/resume checks. The embedded dedicated stage-4.6 smoke also passed but is excluded from required gates and is not credited. |
| Post-run disposable-resource check | Passed: generated workspace/env, image tag, project containers and project volumes were absent after cleanup. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `git diff --check` | Passed after the inventory, handoff and progress edits. |
| `golangci-lint run ./...` | Passed; 0 issues. |
| `go vet ./...` | Passed; no findings. |
| `go test -race ./...` | Passed; all 15 package results were cached. Required common gate passed, but this is not fresh race execution evidence. |
| Exact 44-file/286-declaration source audit and Darwin/Linux+integration list-only discovery | Reuse prior successful evidence: no Go sources, tags or selectors changed. Discovery remains list-only, not body execution. |
| Remaining in-scope primitive/service profiles, repeated cold/warm/resource matrix and selected hosted-runner feasibility | Not run/measured this round; no gate or profile waived. Local Docker evidence is not hosted-runner evidence. |
| README and tracked examples review | README reviewed; no user-facing behavior changed and no tracked examples exist. |

No test or production behavior changed. The user explicitly authorized the
1.1-only reset of four additional rounds (20 total) because inventory and
evidence remain incomplete; local Docker evidence is provisional, hosted-runner
feasibility remains unverified, and no gate was waived. Status remains **in
progress**, not passed: clause/assertion traceability, remaining in-scope
primitive/service evidence, repeated resource measurements and hosted-runner
feasibility remain open. **Next eligible: 1.1, same-ID round 19; 1.2 remains
gated.**

### Round-18 orchestration history

- **Round 18:** User-authorized four-additional-round budget reset, 20 total for
  ID 1.1 only, because inventory and evidence remain incomplete; this reset
  waives no gate. User decision: local Docker results are provisional and
  hosted-runner feasibility remains unverified; no hosted measurements are
  claimed. Durable progress: `./scripts/integration.sh storage-modes` passed on
  local Linux/arm64 for the directory production-image and real-Nextcloud
  interruption/recreation/resume path. Its embedded dedicated stage-4.6 smoke
  passed incidentally but is excluded from required gates. Script cleanup and
  absence of project resources were verified. Checkpoint: first run
  `./scripts/step12-primitives.sh`, preserving separate volume, host-bind and
  reader evidence; then continue the requirement/assertion matrix and remaining
  in-scope service/resource checks. Resolve hosted-runner feasibility if
  available. Common gates are recorded in the round-18 verification table.
   Outcome: **in progress**; 1.2 remains gated. **Next eligible: 1.1 round 19.**

## Round-19 step12 verification and continuation

Environment: Mac M4 Pro / Darwin arm64, Go 1.27.4; Docker Desktop 27.5.1,
Linux/arm64 (`aarch64`). The script did not impose CPU/memory quotas; no cgroup
peak or total elapsed duration was collected. Results are provisional local
Docker evidence, not selected hosted-runner, native Linux host-bind, device, or
power-loss evidence.

| Command / evidence | Result |
|---|---|
| `./scripts/step12-primitives.sh` | Passed. Four `TestStep12DirectoryPrimitives` parent invocations passed: Docker volume create/reopen and Docker Desktop bind create/reopen. Separate UID/GID 10001 read-only readers passed for both substrates. The volume and bind results remain distinct. |
| Primitive assertions | Create/reopen identity remained stable within each substrate; alias-root separate-process lock contention passed, independent-root concurrency passed, and bind socket chmod-to-0600 fell back to owner-only mode under umask 0077 because the host share reported `invalid argument`. Reader assertions confirmed published bytes readable and private control file unreadable. The precise claim boundaries are in `docs/refactor-inventory-1.1.md`. |
| Disposable-resource check | Passed: no volumes with the script fixture label and no `ncsync-step12-bind.*` temporary directory remained. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `git diff --check` | Passed after final handoff edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Common gate passed; no fresh race execution is claimed. |
| Exact 44-file/286-declaration source audit and Darwin/Linux+integration list-only discovery | Reused successful prior evidence: no Go sources, tags or selectors changed. Discovery remains list-only, not test-body execution. |
| `README.md` / tracked examples review | README reviewed; no user-facing behavior changed and no tracked examples exist. |
| Remaining in-scope real-service/image profiles, repeated cold/warm/resource matrix, exact clause/assertion completion and selected hosted-runner feasibility | Not completed; no gate/profile waived. Local Docker evidence remains provisional and hosted-runner feasibility unverified. |

No test or product behavior changed. The user explicitly authorized four
additional rounds (20 total) for 1.1 because inventory and evidence remain
incomplete; this reset applies only to 1.1 and waives no gate. Status remains
**in progress**, not passed: exact clause/assertion traceability, remaining
in-scope service evidence, repeated resource measurements and hosted-runner
feasibility remain open. **Next eligible: 1.1, same-ID round 20; 1.2 remains
gated.**

### Round-19 orchestration history

- **Round 19:** User-authorized four-additional-round reset, 20 total for 1.1
  only, because inventory and evidence remain incomplete; the reset waives no
  gate. User decision: local Docker evidence is provisional and hosted-runner
  feasibility remains unverified; no hosted measurements are claimed. Durable
  progress: `./scripts/step12-primitives.sh` passed separate volume and
  Docker Desktop host-bind create/reopen probes and distinct read-only reader
  checks; cleanup was verified. The host-bind socket mode limitation and
  owner-only fallback are recorded in the inventory. Common gates and exact
  command results are recorded above after verification. Checkpoint: continue
  exact requirement/assertion reconciliation and feasible in-scope
  service/resource evidence; obtain hosted-runner feasibility evidence if
  available. Outcome: **in progress**; 1.2 remains gated. **Next eligible:
  1.1, same-ID round 20.**
- **Round 20:** Durable progress: queried open PR #1 and the actual GitHub Actions
  ARM64 baseline run on commit `34dd511`; job setup, exact-SHA checkout, pinned
  Go installation and environment-recording step succeeded. The race suite was
  still running and the primitive measurement pending; logs and completed
  measurements were not available, so no hosted feasibility conclusion is
  claimed. The declaration-ledger exact audit and shell syntax passed. Checkpoint:
  inspect the completed run/log and continue the incomplete clause/assertion and
  in-scope profile/resource reconciliation only after a new explicit round
  authorization. Outcome: **blocked**; 1.2 remains gated. **Next eligible: none
  until authorization.**

## Round-20 hosted-runner inspection and verification

Environment: local inspection and validation ran on Darwin/arm64 with Go
1.27.4. The hosted measurement is GitHub Actions run 47627698480 on the actual
`ubuntu-24.04-arm` runner, commit `34dd51154094e0d3fcd896286da7c923e0b9ae21`.
At the last query, it remained in progress: environment recording had completed,
the uncached full default race suite was running, and the primitive step was
pending. The GitHub job log was not available yet. No completed hosted test,
resource, or duration result is asserted.

| Command / evidence | Result |
|---|---|
| Python declaration audit: tracked Go declarations vs `docs/refactor-inventory-1.1.md` | First one-off parser attempt failed because it did not parse the ledger's backtick-delimited source path; corrected parser passed exact multiset equality: 44 tracked files / 286 declarations. No source or inventory row was changed to accommodate the parser. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `git diff --check` | Passed after handoff, progress and inventory edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. This is the common gate result, not fresh race execution. |
| `gh pr view 1 --repo eastata/ncsync ...`; `gh run view 47627698480 --repo eastata/ncsync ...` | PR open and run head SHA matched. Setup, exact-SHA checkout, pinned Go install and environment-recording steps succeeded; race suite in progress; primitive step pending. |
| `gh run view 47627698480 --repo eastata/ncsync --log` | Logs unavailable while run was still in progress. Hosted results and selected-budget fit remain unverified. |
| Darwin and Linux/arm64+integration list-only discovery | Reused earlier successful evidence because Go sources, tags and selectors are unchanged. Discovery is list-only, not runtime evidence. |
| Real-service stages, `storage-modes`, `step12-primitives`, remaining opt-in/resource profiles, repeated cold/warm matrix, completed hosted-runner feasibility | Not run/measured this round, except the hosted baseline workflow still in progress; no profile or gate is waived. |
| README and tracked examples review | README reviewed; no user-facing behavior changed and no tracked examples exist. |

**Disposition:** **blocked**, not passed. The round-20 authorization is
exhausted and further 1.1 work needs explicit new user authorization. Required
inventory and evidence remain incomplete; when authorized, the next concrete
work is to inspect the completed hosted baseline run and continue exact
clause/assertion and in-scope profile/resource reconciliation. The hosted run's
eventual outcome alone will not complete the rest of the 1.1 matrix.

## Round-21 hosted failure triage, fixture repair and verification

The user authorized up to five additional rounds through round 25 for ID 1.1
only, because the inventory/evidence remain incomplete. The authorization
prioritizes the hosted fixture failure, batching remaining work and explicitly
reporting unexecuted profiles; it waives no gate. The completed Actions run is
the actual run on `ubuntu-24.04-arm`, SHA
`34dd51154094e0d3fcd896286da7c923e0b9ae21`, queried 2026-12-06. It failed
inside `go test -count=1 -race -v ./...` because
`TestDescriptorBindingIncludesRemoteSourceAndMount` loaded hard-coded
`/srv/ncsync` as its configured root without creating it. The existing-directory
configuration precondition correctly failed before the descriptor assertions.
The next `step12-primitives.sh` measurement was skipped. This was a test-fixture
failure, not a product defect.

The test now creates `root := t.TempDir()` and uses it for both the synthetic
mountpoint and config storage root, including the changed-account comparison.
This isolates the fixture and preserves all assertions on mount/source/account
binding and remount stability. No product code, test assertion, skip condition,
or workflow failure behavior changed.

Hosted runner evidence: setup, exact-SHA checkout, pinned Go install and
environment capture succeeded. The runner reported Linux `aarch64`, UID/GID
1001, four CPUs, `free -h` total 15 GiB RAM / 3 GiB swap, and `df -h .`
145-GiB root filesystem / 106 GiB available at start. The uncached full default
race command took 4:48.05 wall time (334.04 user seconds, 12.43 system seconds,
120% CPU) and maximum RSS 914120 KiB, then exited 1 at the fixture failure.
This is an actual partial hosted measurement, not a passing suite or overall
runner-feasibility conclusion. The worktree's fixed runner budget remains
`ubuntu-24.04-arm`, nominal 4 CPU / 16 GB RAM / 14 GB SSD, target 5–10 minutes,
hard maximum 10; one failed default suite under five minutes does not establish
the full suite/profile fit, disk peak or cold/warm variance.

Environment for local verification: Darwin/arm64, Go 1.27.4; Linux-focused
commands ran in Docker Desktop `linux/arm64` with `--cpus=4 --memory=8g`.
Local Docker results remain provisional and do not replace the hosted result.

| Command / evidence | Result |
|---|---|
| `gh run view 47627698480 --repo eastata/ncsync --json status,conclusion,createdAt,updatedAt,headSha,jobs,url` | Completed `failure`; exact SHA matched; race step failed and primitive step skipped. |
| `gh run view 47627698480 --repo eastata/ncsync --log` | Actual failure inspected; `/usr/bin/time -v` reports 4:48.05 wall time and 914120 KiB max RSS; failure at missing `/srv/ncsync`. |
| Linux/arm64 focused race test before fix: `go test -count=1 -race -run '^TestDescriptorBindingIncludesRemoteSourceAndMount$' ./internal/volume` | Reproduced failure at config validation. The first partial edit then failed on the second fixture call still using `/srv/ncsync`; that call was corrected to use the same temp root. |
| Linux/arm64 focused race test after correction, same selector | Passed. |
| Linux/arm64 package race test: `go test -count=1 -race ./internal/volume` | Passed; package time 8.222s. Focused package evidence only, not full-suite hosted evidence. |
| Python declaration audit (tracked `*_test.go` declarations vs inventory) | Passed exact match: 44 tracked files / 286 declarations and ledger rows. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check`; `test -z "$(gofmt -l internal/volume/volume_linux_test.go)"` | Passed. |
| `golangci-lint run ./...`; `go vet ./...`; `go test -race ./...` | Passed on Darwin/arm64; lint 0 issues, vet no findings, all race package outputs cached. Required common gates passed; no fresh host Linux race evidence implied. |
| README and tracked examples review | README reviewed; no end-user behavior changed and no tracked examples directory exists. |
| Real-service stages, production-image gate, step12 primitives, remaining privileged/opt-in profiles and repeated cold/warm/resource matrix | Not run this round; no pass claimed. Hosted step12 was skipped after the race-suite failure. |
| Hosted rerun with the fixed test | Not yet run. No hosted pass or complete feasibility result is claimed. |

Status is **in progress**: the concrete hosted fixture failure is corrected and
verified locally, but the full inventory, remaining service/profile evidence,
repeated resource matrix and overall selected-runner feasibility are incomplete.
**Next eligible: 1.1, same-ID round 22; 1.2 remains gated.** Next round should
batch the remaining assertion/clause and profile/resource inventory, record all
profiles not executed, and inspect a hosted rerun if one is triggered after the
fixture change reaches the upstream branch.

### Round-21 orchestration history

- **Round 21:** User authorized up to five additional rounds through round 25
  for 1.1 only, prioritizing the hosted fixture failure, batching work and
  reporting unexecuted profiles without claiming passes. Durable progress:
  inspected Actions run 47627698480 and recorded its actual failure,
  4:48.05 runtime and 914120 KiB max RSS; fixed the test fixture using
  `t.TempDir()` without changing assertions; Linux/arm64 focused and package
  race tests passed locally. The full hosted race suite failed and the hosted
  primitive step skipped. Exact declaration audit and common gates passed
  (Darwin common race output cached). Checkpoint: batch remaining exact
  requirement/assertion reconciliation and feasible profile/resource evidence;
  request/review a hosted rerun after the fixture update is pushed by an
  authorized maintainer. Outcome: **in progress**. **Next eligible: 1.1,
  same-ID round 22.**

## Round-22 hosted bind failure, fixture repair and verification

Run 47628708424 on PR #1 checked out `7352ea384dfda0294be7d80841ad47e8946c7c39`
(`Isolate descriptor test fixture`) on GitHub-hosted `ubuntu-24.04-arm`, native
Linux/arm64 with Docker Engine 28.0.4. The default uncached race suite passed;
the next step12 script passed its Docker volume create/reopen and separate
read-only reader profiles, then failed at native Linux host-bind create:
UID/GID 10000 could not open `/bind/ncsync/deep`. Cleanup used the host runner
UID/GID 1001 and could not remove fixture entries owned by UID 10000. The
upstream run's overall conclusion is **failure**; bind reopen and bind reader
were not reached. Exact details are recorded in
[`docs/refactor-inventory-1.1.md`](refactor-inventory-1.1.md).

The script now transfers ownership of the unique bind root itself, as well as
its descendants, to UID/GID 10000 before the probe. Cleanup mounts only that
generated temp directory into a root container, removes its contents there, and
uses `rmdir` (not host `rm -rf`) for the now-empty temp path. It pulls the image
before allocating the bind fixture. The `Docker Desktop` host-share allowance is
now selected from Docker's reported OS, so native Linux keeps strict socket-mode
assertions; Docker Desktop retains its recorded owner-only-under-umask fallback.
No product code or assertions changed.

Environment for local verification: Mac M4 Pro / Darwin arm64, Go 1.27.4;
Docker Desktop 27.5.1, Linux/arm64 (`aarch64`). This verifies the Docker Desktop
branch and is not native Linux or hosted-runner evidence.

| Command / evidence | Result |
|---|---|
| `gh run view 47628708424 --repo eastata/ncsync --json status,conclusion,headSha,createdAt,updatedAt,jobs,url` | Completed `failure` on exact SHA `7352ea384dfda0294be7d80841ad47e8946c7c39`; default race step passed, primitive step failed. |
| `gh run view 47628708424 --repo eastata/ncsync --log` | Inspected actual log: default race suite passed in 4:56.58 with maximum RSS 968088 KiB; volume create/reopen and read-only reader passed; bind create failed with permission denied; host cleanup failed for `control` and `other`. |
| `./scripts/step12-primitives.sh` (updated script) | Passed on Docker Desktop: volume create/reopen; volume read-only reader; Desktop bind create/reopen; bind read-only reader. The documented socket chmod limitation was detected and owner-only mode under umask 0077 verified. |
| Post-run cleanup audit: `docker volume ls -q --filter label=com.ncsync.refactor-step=1.2`; `find "${TMPDIR:-/tmp}" -maxdepth 1 -type d -name 'ncsync-step12-bind.*' -print` | Passed: neither script-labeled volumes nor bind temp directories remained. Local Docker Desktop only; no hosted cleanup pass claimed. |
| `python3` tracked declaration audit (44 tracked `*_test.go` files vs inventory) | Passed: 286 source declarations and 286 ledger rows; exact `(source, declaration)` multiset match. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check` | Passed after script and inventory edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64, Go 1.27.4; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64, Go 1.27.4; no findings (chained command exited successfully). |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. This satisfies the common gate for this tree but is not fresh race execution. |
| Host and Linux/arm64+integration list-only discovery | Reused previous passed evidence: no Go sources, build tags or test selectors changed; list-only and not runtime test-body evidence. |
| Native Linux rerun of updated `step12-primitives.sh` | Not run. The hosted run corresponds to the pre-fix script; no native Linux ownership, socket-mode, bind reopen/reader, or scoped-cleanup pass is claimed. |
| Real-service stages, production-image gate, remaining opt-in/privileged profiles, repeated cold/warm/resource matrix, complete case/clause map, and overall selected-runner feasibility | Not completed this round; no profile or gate waived. |
| README and tracked examples review | Reviewed for impact; no user-facing behavior change and no tracked `examples/` directory. |

Status remains **in progress**: the actual native Linux failure is now
source-confirmed and the fixture setup/cleanup is repaired and locally
regression-checked on Docker Desktop, but the hosted native Linux rerun,
complete inventory, remaining in-scope evidence and selected-runner feasibility
remain open. The only hosted step12 execution remains a failure overall, even
though its volume subprofiles passed. **Next eligible: 1.1, same-ID round 23;
1.2 remains gated.** Continue the exact assertion/clause and remaining
profile/resource inventory; obtain and inspect an authorized hosted rerun of the
updated script, and list unexecuted profiles explicitly.

### Round-22 orchestration history

- **Round 22:** Durable progress: inspected completed hosted Actions run
  47628708424 on `7352ea3`; recorded full-race and volume-profile passes plus
  native Linux bind-create permission failure and host cleanup failures. Fixed
  the fixture root ownership, scoped cleanup and Docker Desktop-only socket
  allowance. Local Docker Desktop volume and bind create/reopen, separate
  readers and cleanup passed. Declaration audit, shell syntax, diff check,
  lint, vet and cached Darwin race gate passed. Checkpoint: get an authorized
  hosted rerun of the revised native Linux bind setup/cleanup and continue
  exact clause/assertion and in-scope profile/resource reconciliation. Native
  host-bind reopen/readers and cleanup remain unverified; overall hosted runner
  feasibility and full inventory remain incomplete. Outcome: **in progress**;
  1.2 remains gated. **Next eligible: 1.1, same-ID round 23.**

## Round-23 sticky-parent cleanup correction and verification

The selected deliverable remains ID 1.1: inventory, measurements and the
requirement/evidence matrix. Review of the uncommitted round-22
`scripts/step12-primitives.sh` change found a cleanup defect: the script chowned
the `mktemp` bind root to UID 10000, then attempted host `rmdir`. Under a native
Linux sticky `/tmp` parent, the host runner (UID 1001 in the observed hosted
job) is neither the parent-directory owner nor the child-directory owner and
cannot remove it, even after scoped content cleanup.

The script now preserves the mktemp root's host-runner ownership, sets only that
unique root to mode 01777, and continues to chown its `ncsync` probe subtree to
UID/GID 10000. The sticky bit prevents the service UID from removing entries
owned by others; root-container cleanup remains mounted only at the generated
fixture and removes entries below it. Once empty, host `rmdir` is authorized by
the root's ownership. This does not relax any primitive assertion or alter
product/test behavior. The inventory description was corrected to distinguish
the host-owned bind root from the service-owned subtree.

Environment: Darwin/arm64, Go 1.27.4; Docker Desktop 27.5.1, Linux/arm64
(`aarch64`). The sticky-parent check ran inside a Linux/arm64 container using a
1777 tmpfs `/tmp`; this exercises Linux kernel sticky-directory semantics, not
native Linux host-bind or hosted-runner behavior. The full primitive script ran
against Docker Desktop host shares, so its bind evidence is explicitly local
and provisional.

| Command / evidence | Result and boundary |
|---|---|
| Linux sticky-parent reproducer: disposable Linux/arm64 container with `--tmpfs /tmp:...,mode=1777`; test old root chowned to UID 10000, then corrected host-owned 01777 root; UID 10000 traversal, scoped child removal and UID 1001 `rmdir` | Passed: old ownership caused expected runner `rmdir` denial; corrected root remained UID 1001/mode 1777, service UID 10000 traversed and wrote beneath its owned subtree, scoped contents removal left root removable by UID 1001. The first attempt used a parent owned by UID 1001 and therefore did not model `/tmp` sticky restrictions; corrected fixture used a root-owned sticky parent. |
| `./scripts/step12-primitives.sh` | Passed on Docker Desktop 27.5.1/Linux arm64: volume create/reopen and reader; Desktop bind create/reopen and reader. Bind socket chmod was unsupported and the existing owner-only/umask assertion passed. Initial attempt exposed an apostrophe terminating the embedded shell snippet in a comment; comment was rewritten, then the complete script passed. No assertion was weakened. |
| Post-run cleanup audit: `docker volume ls -q --filter label=com.ncsync.refactor-step=1.2`; `find "${TMPDIR:-/tmp}" -maxdepth 1 -type d -name 'ncsync-step12-bind.*' -print` | Passed: no labeled volumes or bind fixture directories remained. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check` | Passed after the script correction and final documentation edits. |
| Full declaration inventory audit (tracked test declarations vs ledger) | First audit parser duplicated package prefixes from already-qualified source paths; corrected parser passed exact multiset equality: 44 files / 286 declarations / 286 rows. No source or inventory row was changed to fit the parser. |
| `golangci-lint run ./...`; `go vet ./...`; `go test -race ./...` | Passed on Darwin/arm64: lint 0 issues, vet no findings, all 15 race package results cached. Required common gates passed; race tests were not freshly executed. |
| `README.md` and tracked `examples/**` review | README reviewed; no user-facing change and no tracked examples directory. |
| Hosted rerun of the corrected script | Not available: maintainer must push the fix before a hosted rerun can be triggered. Native Linux host-bind behavior and hosted scoped cleanup remain unverified. |
| Remaining real-service/image/stress profiles, complete case/clause matrix, repeated cold/warm resource matrix and selected-runner feasibility | Not completed this round; no gate/profile is waived or claimed passed. |

**Disposition:** **in progress**, not passed. The sticky-parent defect is
corrected and exercised under Linux kernel semantics plus the full local Docker
Desktop script, but no native Linux host-bind or hosted rerun is available until
the maintainer pushes the fix. The broader inventory, unrun profiles and
runner-feasibility work remain incomplete. **Next eligible: 1.1, same-ID round
24; 1.2 remains gated.**

### Round-23 orchestration history

- **Round 23:** Durable progress: preserved host-runner ownership of the
  `mktemp` bind root, set it to 01777, retained service ownership of the probe
  subtree, and kept cleanup scoped to the exact generated fixture. Linux/arm64
  sticky-parent reproduction and corrected cleanup passed; full local
  `step12-primitives.sh`, post-cleanup audit, shell syntax, declaration audit,
  lint, vet and cached race gate passed. An invalid first sticky-parent setup,
  initial audit-parser mismatch and embedded-comment quoting failure were
  corrected and documented; no product behavior/assertion changed. Checkpoint:
  obtain a hosted native-Linux rerun after the maintainer pushes, then continue
   the incomplete 1.1 matrix. Outcome: **in progress**; 1.2 remains gated.
   **Next eligible: 1.1, same-ID round 24.**

## Round-24 assertion/profile reconciliation and verification

The inventory now groups remaining execution evidence by assertion boundary
and requirement clauses, with profile outcomes classified as local-only pass,
hosted failure on the previous script, currently pending, explicitly excluded,
or not run. This includes separate step12 volume/bind/reader claims, stage-4.4
service evidence, directory image recovery, the in-scope directory stage-5.3
resource sample, distinct 4-GiB/metadata/maintenance/cache populations, exact
dedicated root-mount exclusions and optional Linux privilege fixtures. It names
unrun profiles explicitly; local evidence is not described as hosted acceptance
or full CAP-envelope proof. The corrected sticky-parent script is unchanged
this round; no product behavior or test assertion changed.

The correction is pushed to open PR #1 at
`22a48379e9f1fd969f2be1da6206931c9934591c`. Hosted Actions run
[47630540001](https://github.com/eastata/ncsync/actions/runs/47630540001)
checked out that exact SHA. The latest status query in this round reported
`in_progress`: setup, checkout, pinned Go install and runner-environment capture
succeeded, the uncached default race suite was in progress, and
`step12-primitives.sh` was pending. No output, corrected bind assertion,
cleanup, resource measurement or overall pass is yet available from this run.

Environment for local checks: Darwin/arm64, Go 1.27.4. The hosted runner is
GitHub `ubuntu-24.04-arm`; local Docker results from prior rounds remain
provisional and are not substituted for this native Linux execution.

| Command / evidence | Result and boundary |
|---|---|
| Focused shell syntax: `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| Tracked declaration audit: Python `git ls-files '*_test.go'` source declarations vs first 286-row inventory table | Passed: 44 files, 286 source declarations and 286 inventory rows; exact `(source path, declaration)` multiset equality. |
| `git diff --check` | Passed after round-24 inventory, handoff and progress edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Required common gate passed; this is not fresh race execution. |
| `gh pr view 1 --repo eastata/ncsync --json state,headRefName,headRefOid,url` | PR #1 is open at corrected commit `22a48379e9f1fd969f2be1da6206931c9934591c`. |
| `gh run list --repo eastata/ncsync --branch init --limit 10 --json databaseId,workflowName,status,conclusion,headSha,createdAt,updatedAt,url` | Latest run 47630540001 targets exact corrected SHA and is `in_progress`, with no conclusion. |
| `gh run view 47630540001 --repo eastata/ncsync --json status,conclusion,headSha,createdAt,updatedAt,jobs,url` (queried twice during round) | Both observations: runner setup/checkout/Go/environment steps succeeded; default race step `in_progress`; primitive step `pending`. No hosted pass/failure result available. |
| `go test -list '^Test' ./...` and Linux/arm64+`integration` list-only discovery | Reused prior successful host and Linux/arm64+integration discovery: this round changed only inventory/handoff/progress documentation, not Go sources, build tags or selectors. Discovery is not body execution. |
| Host/Linux full discovery, real-service stages, full Linux privileged suite, mounted-volume and full-intent profiles, and completed corrected hosted primitive run | Not run or not yet complete in this round. The inventory lists exact unrun/excluded profiles; hosted step12 is pending, not passed. |
| Repeated cold/warm and full per-profile CPU/RSS/cgroup-memory/disk/duration matrix; full CAP envelope and selected-runner total-suite feasibility | Not completed. Existing isolated local measurements and the prior hosted default-race sample do not establish full suite fit. |
| README and tracked examples review | Reviewed for impact; no user-facing behavior changed, and there is no tracked `examples/` directory. |

**Disposition:** **in progress**, not passed. Assertion/clause and profile/resource
distinctions are more explicit, but the complete case-to-clause matrix and
unexecuted in-scope profiles remain. The corrected hosted run is still active,
and runner feasibility, repeated resource evidence and full-envelope claims are
unresolved. No gate/profile was waived.
**Next eligible: 1.1, same-ID round 25; 1.2 remains gated.**

### Round-24 orchestration history

- **Round 24:** Durable progress: added a batched assertion-to-clause/profile
  resource reconciliation and explicitly labeled local-only passes, exclusions,
  unrun profiles and the currently pending hosted step. Confirmed PR #1 contains
  corrected sticky-parent commit `22a4837`; hosted run 47630540001 checked out
  that SHA, but its race step remained active and primitive step pending at the
  last query. Shell syntax, exact 44-file/286-declaration audit, diff check,
  lint, vet and cached Darwin race gate passed. Checkpoint: inspect the completed
  hosted run and record actual corrected native-Linux bind/readers/cleanup and
  overall result; continue remaining inventory and resource feasibility work.
  Outcome: **in progress**; 1.2 remains gated. **Next eligible: 1.1, same-ID
  round 25.**

## Round-25 hosted result, profile reconciliation and verification

Run 47630540001 completed successfully on exact PR #1 commit
`22a48379e9f1fd969f2be1da6206931c9934591c`. The hosted `ubuntu-24.04-arm`
runner was native Linux/arm64, Go 1.27.4, Docker Engine 28.0.4, UID/GID 1001
and four logical CPUs. Start observations were 15 GiB RAM, 3 GiB swap and
106 GiB available on a 145-GiB root filesystem; these are not resource
allocation guarantees or disk-peak measurements.

The full default `go test -count=1 -race -v ./...` passed uncached in 4:49.49
wall time (338.07 user CPU seconds, 13.23 system seconds, 121% CPU), max RSS
957,500 KiB. This is fresh hosted race evidence for the default Linux/arm64
selection only. Stage 4.4 skipped without `NC_STAGE44_URL`; stages 4.6/5.1/5.2
and the direct stage-5.3 test skipped without their service environment; the
4-GiB transfer, full maintenance, cache scaling, full-intent publisher,
repository-volume and optional directory privilege fixtures skipped without
their explicit opt-in/fixture variables. Skips are not passes.

`./scripts/step12-primitives.sh` then passed on the same native runner. Its four
parent invocations passed: Linux volume create/reopen and host-bind create/reopen.
For each substrate, the separate UID/GID 10001 reader read the published bytes
and was denied the private control file. Object identity remained stable across
create/reopen containers; assertions also logged alias lock behavior, nested
mounts and FD-anchored socket lifecycle. `Docker Desktop host-share allowance=0`,
so these were strict native-Linux host-bind checks. The script printed that
fixtures were being removed and exited 0 after its cleanup trap. The trap removes
the created labeled volumes, deletes only content beneath the generated bind
mount from a root container and then applies host `rmdir`. There is no separate
post-run residue enumeration in the log. The step took 50.35 seconds and max RSS
was 43,968 KiB; this includes the first `golang:1.27` image pull and module
downloads. The complete job ran about 5:46, within the selected 5–10-minute
target range and below the 10-minute maximum for this partial baseline only.

| Profile / evidence | Status after round 25 |
|---|---|
| Default hosted Linux/arm64 race suite | Passed once on corrected commit, 4:49.49 / 957,500 KiB max RSS. No repeated variance, full tagged/privileged selection or full-suite resource matrix. |
| Step12 volume and native Linux host-bind create/reopen | Passed hosted, separately; both retained object identity. |
| Step12 volume and bind read-only readers | Passed hosted, separately; published bytes readable and private control file unreadable. |
| Step12 cleanup | Cleanup trap completed with script exit 0. No independent hosted residue listing. |
| Stage 4.4 real Nextcloud/Toxiproxy | Not run; missing disposable service variables. |
| `storage-modes` directory image/recreation path | Not run hosted; the prior local Docker Desktop pass remains local-only. |
| In-scope stage-5.3 non-root directory 256-MiB/one-CPU/capped profile | Not run hosted; the prior local Linux/arm64 pass remains local-only. Dedicated exact-root-mount stage-5.3 profiles are excluded, not passed. |
| Opt-in 4-GiB transfer, full maintenance, cache scaling and publisher full-intent | Not run in this hosted run. Local results exist for the first three; publisher full-intent remains unrun and its dedicated exact-root-mount form is excluded with no directory variant. |
| Stages 4.6/5.1/5.2, mounted-volume enrollment, dedicated publisher exact-root-mount cases and optional Linux privilege fixtures | Excluded or not run as detailed in the inventory; not claimed passed. |
| Repeated cold/warm and per-profile CPU/RSS/cgroup/disk/duration/privilege matrix; full CAP envelope; whole planned suite runner fit | Not completed. The successful 5:46 hosted run is partial baseline evidence, not proof of full suite/profile feasibility. |

The complete durable hosted logs and individual assertion/profile boundaries are
recorded in [`Round-25 hosted Linux result and profile reconciliation`](refactor-inventory-1.1.md).
No Go source, test behavior or assertion changed. README/examples were reviewed;
no user-facing behavior changed and there is no tracked `examples/` directory.

| Command / evidence | Result |
|---|---|
| `gh run view 47630540001 --repo eastata/ncsync --json status,conclusion,headSha,createdAt,updatedAt,jobs,url` | Passed: conclusion `success`; exact corrected SHA; setup, environment, race and primitive steps all succeeded. |
| `gh run view 47630540001 --repo eastata/ncsync --log` | Inspected actual assertions and profile skips; recorded race and primitive wall times/RSS, native bind create/reopen/readers, cleanup trap exit status and overall conclusion. |
| Python source/ledger audit (`git ls-files '*_test.go'` vs first inventory table) | Passed: 44 tracked files, 286 source declarations and 286 inventory rows; exact `(source path, declaration)` multiset equality. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed before documentation changes this round; scripts were unchanged. |
| `git diff --check` | Passed after the round-25 handoff, progress and inventory edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64, Go 1.27.4; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64, Go 1.27.4; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64, Go 1.27.4; all 15 package outputs were cached. Required common gate passed; not fresh Linux/tagged execution evidence. |
| Host and Linux/arm64+integration `go test -list` discovery | Reused prior successful list-only evidence; Go sources/tags/selectors are unchanged. Discovery does not imply body/profile execution. |
| Real-service/image, remaining opt-in/privileged profiles, repeated resource matrix and full-suite runner feasibility | Not run or measured in this round, except for the named default race and step12 profiles above. No gate/profile is waived. |

**Disposition:** **blocked**, not passed. The hosted runner corrected and passed
the concrete step12 bind/cleanup issue, and gives one partial default-suite
measurement, but the full assertion/clause matrix, in-scope service/image
profiles and repeated/full resource feasibility remain incomplete. The
user-authorized five-round extension through round 25 is exhausted. A new
explicit 1.1-only round-budget authorization is required before resuming; 1.2
remains gated. **Next eligible: none.**

### Round-25 orchestration history

- **Round 25:** Durable progress: inspected completed hosted run 47630540001 on
  corrected SHA `22a4837`; recorded the fresh Linux/arm64 race pass and exact
  timing/RSS, native Linux volume/bind create/reopen and reader passes, and
  successful cleanup-trap exit with the limitation that no separate residue
  listing was emitted. Reconciled hosted skips and remaining profiles in the
  ledger. Exact 44-file/286-declaration audit passed. Checkpoint: blocked on
  incomplete case/clause and in-scope profile/resource evidence; resume only
  after explicit new 1.1 round-budget authorization. Outcome: **blocked**;
  1.2 remains gated. **Next eligible: none.**

## Round-26 clause matrix and selection reconciliation

The durable inventory now adds a bounded requirement-to-implementation-to-
scenario/test matrix for operational recovery; DEL1–4; DATA6; RES2/4/6/7;
OBS1; STO5; and CFG5. Each row names current code, one or more concrete test
scenarios, and the specific evidence boundary. It avoids promoting fake/local
fixtures into real-service or physical evidence, notes the consistent-wrong-
provider limitation for deletion, and identifies manual deployment/backup
evidence. This is a batch, not the complete clause matrix: unmatched clauses,
test assertion/subtest ownership, and shell/Compose/manual assertions remain.

The selection reconciliation names the hosted default-run skips and missing
profiles, distinguishes the excluded exact dedicated root-mount cases from
in-scope directory assertions, keeps helper subprocesses parent-owned, and
flags the `storage-modes` embedded dedicated stage-4.6 smoke as a duplicate
candidate rather than a second required pass. The exact 44-file/286-declaration
ledger remains a source inventory only; the proposed test leaves are not
implemented, so no final selector union/disjointness or duplicate-run proof
exists. No test or product behavior changed.

The user explicitly authorized up to five additional rounds through round 30
for ID 1.1 only because the clause matrix and full runner feasibility remain
incomplete; no gate is waived. Environment: Darwin/arm64, Go 1.27.4. This round
ran no integration profile or Linux runtime body.

| Command / evidence | Result |
|---|---|
| Focused Python source/ledger audit (`git ls-files '*_test.go'`, Go declaration names versus first inventory table; round-26 `Test*` references versus tracked declarations) | Passed: 44 tracked files, 286 declarations exactly match inventory; all 41 distinct round-26 `Test*` references resolve to tracked declarations. Initial audit attempts exposed mistakes in the one-off Markdown parser (incorrect row prefix/source-path handling); corrected parser passed without changing inventory or source. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `git diff --check` | Passed after inventory, handoff and progress updates. |
| `golangci-lint run ./...` | Passed on Darwin/arm64, Go 1.27.4; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed; all 15 package results were cached. This is the required common gate, not fresh execution evidence. |
| `go test -list '^Test' ./...` | Reused prior successful Darwin discovery. Go sources/build tags/selectors did not change; discovery is list-only. |
| `docker run --rm --platform linux/arm64 -v "$PWD:/src" -w /src golang:1.27 go test -tags=integration -list '^Test' ./...` | Reused prior successful Linux/arm64+integration discovery because test sources/build tags/selectors did not change; list-only, not runtime evidence. |
| README/examples impact review | README reviewed; no user-facing behavior changed and no tracked `examples/` directory exists. |
| Stage-4.4, `storage-modes`, in-scope directory stage-5.3, remaining opt-in stress and directory privilege profiles | Not run this round. Their precise dispositions and prerequisite skips are in the inventory; no skipped or excluded profile is credited as a pass. |
| Repeated cold/warm matrix, per-profile CPU/RSS/cgroup-memory/disk/duration, complete planned-runner feasibility and full CAP envelope | Not completed. Round-25 hosted run remains one partial 5:46 baseline; no full-suite/profile fit is claimed. |

**Disposition:** **in progress**, not passed. The batch improves clause and
selection traceability but cannot satisfy 1.1 while complete clause/test/script
ownership, feasible in-scope profiles and full resource/runner evidence remain.
Checkpoint: continue 1.1 by mapping remaining requirements and exact nested/
shell/Compose/manual assertions to one final leaf, then execute remaining
feasible in-scope profiles and collect repeated resource/runner evidence.
The user authorization makes this same-ID continuation feasible through round
30. 1.2 remains gated. **Next eligible: 1.1, same-ID round 27.**

### Round-26 orchestration history

- **Round 26:** Durable progress: added a clause-to-implementation-to-scenario/
  test batch and reconciled hosted skips, helper ownership, dedicated exclusions
  and the embedded duplicate candidate. The focused 44-file/286-declaration
  audit and 41-reference validation passed; shell syntax, diff check, lint, vet
  and cached race gates passed. Prior host/Linux list-only discovery evidence
  was reused because Go source and selectors were unchanged. Checkpoint: map
  unmatched clauses and shell/Compose/manual assertions, run remaining feasible
  in-scope profiles, and complete repeated resource and runner-feasibility
  evidence. Outcome: **in progress**; 1.2 remains gated. **Next eligible: 1.1,
  same-ID round 27.**

## Round-27 clause, fixture and stage-4.4 verification

The inventory adds a further clause-to-implementation-to-scenario/test batch
for STO1–4/6, CAP1–4, REC3, DATA1–5, RES1/3/5, CFG1–4 and OBS2–4, referencing
the named source-reviewed assertions and explicitly preserving their test
fixture boundaries. A separate ledger now identifies shell/Compose readiness,
generated credential and cleanup ownership; stage helper assertions; fixture
file roles; profile-specific exact assertions; the arm64 measurement workflow;
and static/manual README supervisor evidence. These are not final `test-*` leaf
assignments, and the full one-row-per-requirement/assertion reconciliation
remains incomplete.

The in-scope stage-4.4 real-service profile was executed locally:
`./scripts/integration.sh stage-4.4` completed successfully against disposable
Nextcloud/Notify Push/Toxiproxy on Mac M4 Pro Docker Desktop Linux/arm64
(`aarch64`). `TestNextcloudStage44` passed in 7.206 seconds; the trace showed
push authentication, a transient disconnect, reconnect and re-authentication.
The service assertions are real local integration evidence but do not establish
hosted-runner fit, resource ceilings, provider DNS/TLS outage, production
credential-file rotation, durable process restart or long-duration behavior.
No Docker CPU/memory cap or cgroup/RSS/disk sample was collected. Cleanup trap
exited successfully; independent post-run container/volume and generated-path
checks were clean.

### Round-27 verification and limitations

Environment: Darwin/arm64, Go 1.27.4; integration service and test ran on local
Docker Desktop Linux/arm64 (`aarch64`), Docker 27.5.1. Docker info reported 14
CPUs and 8,217,014,272 bytes memory, but stage-4.4 did not enforce a quota or
sample resource peaks. No hosted measurement is inferred.

| Command / evidence | Result |
|---|---|
| `./scripts/integration.sh stage-4.4` | Passed. Disposable Nextcloud/Notify Push/Toxiproxy stack; `TestNextcloudStage44` passed in 7.206s and exercised actual push auth/disconnect/reconnect alongside polling/full-enumeration/listing assertions. |
| Post-run scope/cleanup check (`docker ps -aq` and `docker volume ls -q` filtered to `com.docker.compose.project=ncsync-integration`; `test ! -e .integration.env && test ! -e .integration`) | Passed: no project containers, volumes, environment file or generated integration directory remained. The script's EXIT cleanup completed with exit 0. |
| Focused `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check` | Passed after edits. |
| Python exact source/ledger declaration audit | Passed: 44 tracked `*_test.go` files, 286 declarations; exact source-name multiset match. |
| Python round-27 test-reference audit | Passed: all 59 distinct named `Test*` references resolve to tracked declarations. Initial audit attempt failed because the reference regex admitted a standalone prose `Test`; corrected regex passed without source or ledger changes. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed; all 15 package results were cached. This is the required common gate result, not fresh race execution. |
| Darwin `go test -list '^Test' ./...` and Docker Linux/arm64+integration list-only discovery | Reused earlier successful evidence: Go source/build tags/selectors did not change. Discovery remains list-only and does not prove test-body execution. |
| README and tracked examples review | Reviewed; no user-facing behavior changed and no tracked `examples/` directory exists. |
| Stage-4.6, stage-5.1, stage-5.2 standalone, remaining directory privilege fixtures, full-intent population, hosted directory stage-5.3/storage-modes and other unrun in-scope integration profiles | Not run this round. Existing local/hosted evidence remains as earlier recorded; dedicated exact-root-mount executions remain excluded and are not claimed as passes. |
| Repeated cold/warm profile matrix, per-profile CPU/RSS/cgroup-memory/disk/duration and complete selected-runner workload fit | Not completed. One partial hosted default-race+step12 job and local profile samples are not the full matrix or full workflow feasibility result. |

No Go test or product behavior changed. The clause/test/script inventory is
improved but remains a working crosswalk: nested assertions and manual evidence
still need exhaustive ownership; all feasible in-scope profiles and repeated
resource/runner evidence are not complete. Status remains **in progress**, not
passed. The concrete next checkpoint is to reconcile remaining per-clause and
shell/Compose assertions, run any still-feasible distinct in-scope profiles,
and collect repeated profile and hosted-runner resource evidence. The user
authorized continuation through round 30; no gate is waived. 1.2 remains gated.
**Next eligible: 1.1, same-ID round 28.**

## Round-28 operational mapping, profile repeats and verification

The inventory adds an operational-requirement crosswalk for maintenance-free
recovery, retry/polling, unsafe continuation and secret-free failure, publication
integrity, storage faults, bounded resources, least privilege/deployment, and
status/progress. It also records source-verified nested cases for DAV listing
validation and bounds, repository write/sync/close propagation, and migration
reserve/filesystem failure recovery. Parent test selectors retain ownership; the
nested labels are not separate top-level tests. The complete current-tree
requirement-to-assertion matrix and all nested/helper assignments are still not
closed.

Two feasible, distinct in-scope stress profiles were repeated locally on the
user-selected Mac M4 Pro Docker/Linux arm64 environment, constrained to four
CPUs and 8 GiB. Cache scaling passed in 17.014s (31.26s invocation wall time),
with 200,000 entries/600,000 accesses, 34,953,776-byte heap allocation and
1,468,577,344-byte cgroup peak. Full maintenance passed in 43.147s (57.06s
invocation wall time), with 200,000 entries/22,102 intents, 2,155,432-byte heap
allocation, 30,105,600-byte generation and 1,460,150,272-byte cgroup peak.
Neither sample measured disk peak or represents GitHub-hosted resources. The
first cache attempt skipped because its opt-in variable was not forwarded into
the container; the corrected invocation explicitly forwarded it and passed.

The 1.1 gate requires inventory reconciliation against tracked tests,
shell entry points and relevant discovery/JSON selections, and explicit reporting
of unexecuted profiles. Reporting an unexecuted profile is not a pass, but does
not itself impose a requirement to execute every inventory entry. Profile runs
remain necessary where needed for representative timing/resource evidence or
where a mandatory in-scope environment is available. Exact profile status is
listed in the inventory; exclusions and missing hosted results are not promoted
to passes.

### Round-28 verification and limitations

Environment: Darwin/arm64, Go 1.27.4; focused stress runs used Docker Desktop
27.5.1 Linux/arm64 (`aarch64`), `--cpus=4 --memory=8g`. The measured test
details and profile boundaries are in
[`Round-28 local Linux/arm64 resource-profile repeats`](refactor-inventory-1.1.md).

| Command / evidence | Result |
|---|---|
| Exact Go declaration audit against inventory | Passed: 44 tracked test files, 286 source declarations and 286 inventory rows; exact source/name multiset match. Two initial one-off audit parsers failed from row/source-path parsing assumptions; the corrected parser passed without source or ledger changes. |
| Round-28 test-reference audit | Passed: 43 distinct `Test*` references in the new section resolve to tracked declarations. |
| Exact command: `/usr/bin/time -p docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -e NCSYNC_TEST_CACHE_SCALING=1 -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "container-memory.max="; cat /sys/fs/cgroup/memory.max; printf "container-cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -run "^TestRepositoryCacheSensitiveScalingAboveOneGiB$" -v ./internal/state; rc=$?; printf "container-memory.peak="; cat /sys/fs/cgroup/memory.peak; printf "container-memory.events="; tr "\n" "," </sys/fs/cgroup/memory.events; printf "\n"; exit $rc'` | Passed, 17.014s test time; cgroup peak 1,468,577,344 bytes; zero cgroup memory events. The logged profile values are preserved in the inventory. |
| Exact command: `/usr/bin/time -p docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -e NCSYNC_TEST_FULL_MAINTENANCE=1 -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "container-memory.max="; cat /sys/fs/cgroup/memory.max; printf "container-cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -run "^TestRepositoryMaintenanceAtFullPopulation$" -v ./internal/state; rc=$?; printf "container-memory.peak="; cat /sys/fs/cgroup/memory.peak; printf "container-memory.events="; tr "\n" "," </sys/fs/cgroup/memory.events; printf "\n"; exit $rc'` | Passed, 43.147s test time; cgroup peak 1,460,150,272 bytes; zero cgroup memory events. |
| Initial cache-profile attempt (host opt-in not forwarded): `env NCSYNC_TEST_CACHE_SCALING=1 /usr/bin/time -p docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "container-memory.max="; cat /sys/fs/cgroup/memory.max; printf "container-cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -run "^TestRepositoryCacheSensitiveScalingAboveOneGiB$" -v ./internal/state; rc=$?; printf "container-memory.peak="; cat /sys/fs/cgroup/memory.peak; printf "container-memory.events="; tr "\n" "," </sys/fs/cgroup/memory.events; printf "\n"; exit $rc'` | Test skipped because host environment variables are not inherited by Docker unless passed with `-e`; the command was `PASS` with a skipped test, not profile evidence. Corrected invocation above passed. |
| Darwin host `go test -list '^Test' ./...`; Linux/arm64 plus `integration` list-only discovery | Reused successful prior discovery evidence because Go sources/tags/selectors are unchanged. List-only evidence does not establish execution of skipped or profile cases. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check` | Passed after final documentation edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Required common gate passed; this is not fresh race execution evidence. |
| Other Go test bodies, real-service/image/privileged profiles, cold/warm matrix and hosted runner feasibility | Not run/measured this round except the two local stress repeats. Unexecuted profiles remain listed in the inventory, not passed. No full-suite runner duration/resource fit, disk peak or complete cold/warm matrix is established. |
| README and tracked examples review | Reviewed root `README.md`; no user-facing behavior changed. `git ls-files 'examples/**'` returned no tracked examples. |

**Disposition:** **in progress**. The declaration/reference and selected profile
checks close only this round's evidence batch. Complete clause/subtest/script
ownership, remaining feasible profile assessment, repeated cold/warm resource
matrix, and full `ubuntu-24.04-arm` planned-workload duration/disk/resource fit
remain concrete open items. No gate is waived. The user-authorized same-ID
continuation remains feasible through round 30; 1.2 is gated.
**Next eligible: 1.1, same-ID round 29.**

### Round-27 orchestration history

- **Round 27:** User authorization through round 30 applies only to 1.1 because
  the clause matrix and full runner feasibility remain incomplete; no gates were
  waived. Durable progress: added remaining clause crosswalks plus shell/
  Compose/workflow/fixture/manual assertion ownership; ran the in-scope
  `stage-4.4` real-service profile locally and independently verified scoped
  cleanup. The exact declaration and 59-reference audits passed; shell syntax,
  diff check, lint, vet and cached race gates passed. Prior host/Linux discovery
  was reused. Checkpoint: complete remaining clause/nested assertion ownership,
  execute feasible distinct profiles, and obtain repeated profile and complete
  hosted-runner resource/fit evidence. Outcome: **in progress**; 1.2 remains
  gated. **Next eligible: 1.1, same-ID round 28.**

### Round-28 orchestration history

- **Round 28:** Durable progress: added operational requirement and nested
  assertion crosswalks; obtained second local Linux/arm64 samples for cache
  scaling and full maintenance under the selected 4-CPU/8-GiB Docker limit.
  Corrected source/ledger audit verified 44 files/286 declarations and all 43
  new test references. Checkpoint: finish remaining clause/nested assertion
  ownership and feasible profile/resource assessment; full hosted-runner and
  disk-fit evidence are still unavailable. Outcome: **in progress**; 1.2 remains
  gated. **Next eligible: 1.1, same-ID round 29.**

## Round-29 assertion and feasibility assessment

The durable inventory adds verified nested ownership for publisher replay,
type-change/deletion, close/unlink, and push discovery/endpoint cases. Each
nested scenario remains parent-owned; no selector count or suite invocation was
inflated. The inventory also lists each remaining distinct profile's actual
status and gives a quantitative but explicitly non-predictive screen: the
hosted partial baseline is 5:46; adding five locally measured profile-body
durations arithmetically yields about 7:37.5. This is not a full-runner fit
claim because setup, compilation/downloads, unmeasured profiles, variance and
disk peak are not included. The full intended workflow is not present in this
tree and the 14-GB disk fit remains unknown.

No Go source, tests, product behavior or test assertions changed. No runtime
profile was executed in round 29. Existing statuses remain precise: hosted
default race and step12 passed once; stage-4.4, storage-modes, and directory
stage-5.3 have local passes but no hosted result; cache and maintenance have
two local profile samples each but no hosted result; 4-GiB transfer has one
local sample; publisher full-intent has no in-scope directory variant; exact
dedicated root-mount profiles are excluded, not passed. Optional directory
privilege cases are only individually evidenced where noted in earlier
rounds. All these distinctions are retained in the inventory.

### Round-29 focused verification and required gates

Environment: Darwin/arm64, Go 1.27.4. This round changes documentation only;
the runtime/profile data are prior evidence from the recorded local and hosted
environments, not new executions.

| Command / evidence | Result |
|---|---|
| Focused Python source-reference audit for new nested assertion table | Passed: all 7 distinct `Test*` references resolve to tracked declarations; all 26 checked nested case labels are present in the reviewed publisher/push source files. |
| Exact 44-file/286-declaration ledger audit | Reused previous passed round-28 audit: no Go source or declaration inventory changed. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Reused prior passed result; scripts unchanged. |
| `git diff --check` | Passed after round-29 documentation edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64, Go 1.27.4; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64, Go 1.27.4; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 packages reported cached. Required common gate passed; no fresh race execution. |
| Host and Linux/arm64+integration list-only discovery | Reused prior successful evidence because Go sources, tags and selectors are unchanged; discovery remains list-only. |
| Hosted complete planned suite, hosted service/image/stress profiles, repeated full-runner matrix and disk high-water measurement | Not run/measured this round. No complete suite or profile is claimed passed; fit remains uncertain. |
| README/examples review | README reviewed for impact; no user-facing behavior change. No tracked `examples/` directory. |

**Disposition:** **in progress**, not passed. Nested clause mapping and runner
feasibility are more explicit, but complete assertion ownership, remaining
feasible profile evidence and full resource fit remain open. The selected
runner's partial workflow fit is demonstrated once; complete workflow fit is
not established. The final user-authorized same-ID continuation is round 30;
1.2 remains gated. **Next eligible: 1.1, same-ID round 30.**

### Round-29 orchestration history

- **Round 29:** Durable progress: source-reviewed and mapped nested publisher
  failure/replay and type/deletion assertions plus push discovery classifications,
  endpoint validation, credential redirect and bounds assertions. Added explicit
  dispositions for unexecuted/local-only/excluded profiles and computed a
  transparent 5:46 + 111.472s local-body arithmetic screen without presenting it
  as fit evidence. The source-reference/nested-label audit, diff check, lint,
  vet and cached race gate passed; the prior declaration audit and shell syntax
  checks were reused because sources and scripts are unchanged. Checkpoint:
  complete remaining exact clause/assertion
  assignment; pursue a full native-runner workflow/disk/resource measurement only
  if the workflow and runner are available, otherwise preserve the concrete
  uncertainty and unrun-profile inventory. Outcome: **in progress**; 1.2 remains
  gated. **Next eligible: 1.1, same-ID round 30.**

## Round-30 clause/profile reconciliation and disposition

The durable inventory now maps all eight operational-requirement paragraphs to
source-reviewed test assertions and names their evidence boundaries. Its
profile-disposition table reconciles actual hosted/local passes, skips,
exclusions and unrun profiles without crediting incidental dedicated-root runs.
The current exact declaration multiset remains 44 tracked test files and 286
declarations. This work does not finish a one-row-per-current-clause/assertion
matrix or final suite-leaf assignment; candidate leaf labels are not implemented
selectors. The 1.1 gate therefore remains unmet.

The precise feasibility blocker is that the only workflow in the tree is the
partial 1.1 baseline; the complete planned test selection does not exist to run.
The one hosted partial workflow passed once in about 5:46 with 957,500 KiB
maximum RSS, but full workflow time, repeated hosted variance and the 14-GB
disk high-water mark are unknown. The local 111.472-second added-body sum is
screening arithmetic only. Required evidence is not waived and 1.2 remains
gated. The user's round budget ends at round 30, so this handoff is **blocked**
pending both explicit authorization for further same-ID work and an executable
complete selection/measurement path.

### Round-30 focused verification and required gates

Environment: Darwin/arm64, Go 1.27.4. This round changed inventory/handoff/
progress documentation only; no Go source, shell scripts, test selection or
runtime profile changed.

| Command / evidence | Result |
|---|---|
| Python audit: tracked `*_test.go` declaration multiset versus inventory, plus all `Test*`/`Benchmark*`/`Example*`/`Fuzz*` references in the round-30 crosswalk | Passed: 44 tracked files, 286 source declarations and 286 ledger rows match exactly; 34 distinct round-30 test references all resolve to tracked declarations. |
| `git diff --check` | Passed after round-30 inventory, handoff and progress edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. This is the required common-gate result, not fresh race execution. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Reused the prior passed result; scripts are unchanged. |
| Darwin and Linux/arm64+integration list-only discovery | Reused prior successful evidence; sources/tags/selectors are unchanged. List-only is not runtime execution. |
| README / tracked `examples/**` review | README deployment/configuration and evidence-boundary sections reviewed; no user-facing behavior changed. No tracked `examples/` directory. |
| Runtime/profile execution this round | None. No stage, image, primitive, stress or privilege profile is claimed newly passed. |
| Full planned hosted suite, repeated hosted cold/warm/resource matrix and disk high-water measurement | Not run/measured: complete intended selector/workflow is not implemented in this tree. The partial baseline is not full-runner feasibility evidence. |

**Disposition:** **blocked**, not passed. Exact same-ID checkpoint if explicitly
reauthorized: finish clause/assertion/leaf assignment against the current
requirements and sources; then run the complete intended selection on the
selected native ARM64 runner with repeated duration, RSS/cgroup, disk peak and
profile evidence. Until then, preserve unrun/excluded distinctions and do not
advance to 1.2. **Next eligible: none.**

### Round-30 orchestration history

- **Round 30:** Last user-authorized 1.1 round through 30; authorization waived
  no gate. Durable progress: added the eight-paragraph operational
  requirement-to-assertion crosswalk and reconciled current profile execution,
  skip, exclusion and missing-evidence status. Focused declaration/reference
  audit, diff check, lint, vet and cached race gate passed; shell syntax and
  unchanged host/Linux discovery were reused. No runtime profile was run.
  Checkpoint: a complete planned selector/workflow must exist before full hosted
  runner time/disk/resource feasibility can be measured; complete clause and
  leaf assignment remains. Outcome: **blocked** because the authorized round
  budget is exhausted and the measurement prerequisite is unavailable.
  **Next eligible: none.**

## Post-round-30 user-approved dependency review

The user approved resolving all plan dependency cycles. The plan now separates
1.1's current-source inventory, candidate/unresolved ownership and provisional
runner assessment from 1.2's selector design, scoped implementation checks in
2.1–2.6, full-suite proof in 3.1 and actual hosted-workflow proof in 3.2.
Earlier gates do not require successor implementations. These changes preserve
all required coverage, the selected 10-minute workflow maximum, and the rule
that an observed incompatible budget or missing mandatory fixture blocks.
Unknown final measurements remain unknown, not passed.

This review was not a worker round and did not change round-30 evidence or
authorize another round at that time. Its historical status was **blocked**,
with **next eligible: none**, pending new authorization. Round 31 below
supersedes that current status after the user authorized five further rounds
through round 35; the clarified selector dependency remains unchanged. 1.2
remains gated until 1.1's clarified gate passes.

Remaining 1.1 work: reconcile the current requirement-to-implementation-to-
scenario/test evidence and explicitly record gaps; check each declaration,
fixture, selector, skip and meaningful nested boundary against candidate or
unresolved ownership; audit the current tracked sources and relevant discovery;
and export a provisional, evidence-based runner assessment with unknowns and
unexecuted profiles. Do not build the future selector or claim its final proof.

Planning estimate: **3–5 focused worker rounds**, subject to review, assuming
no newly confirmed product defect or unavailable mandatory fixture. The current
source has 41 numbered requirement IDs plus nine operational bullets; the
existing declaration ledger has 286 rows, 267 of which still name multiple
candidate leaves. The latter count is not a count of unreviewed tests: later
crosswalks already provide additional evidence, and 1.2 owns the final choice.
The estimate covers batched evidence reconciliation, a reproducible inventory/
discovery audit and disposition/feasibility review, not implementation of 1.2
or full-suite measurements. Genuine missing evidence or a failed check may
increase it.

## Round-31 STO clause reconciliation, verification and disposition

The user explicitly authorized five additional rounds for ID 1.1, through
round 35, because current requirement/evidence reconciliation remained
incomplete after the dependency-cycle clarification. This reset applies only
to 1.1. It does not waive coverage, require 1.2/3.1/3.2 implementations, or
make unrun evidence pass. The clarified 1.1 gate allows candidate or explicitly
unresolved ownership and a provisional runner assessment; final selector
design and complete hosted-workflow proof remain successor work.

The inventory now has a six-row STO1–STO6 crosswalk linking current guarantees
to implementation and named declarations, candidate/unresolved ownership,
recorded execution or skip/exclusion state, and unverified boundaries. It
separates deterministic tests, Linux directory integration, dedicated exact
root-mount exclusions, step12 volume/bind/reader profiles and status/recovery
profiles. This is partial requirement reconciliation: CAP, REC, DATA, DEL, RES,
CFG and OBS clause evidence, full selector/fixture ownership audit, and current
discovery reconciliation remain. No Go source, test assertion, product behavior
or shell script changed. Unrun profiles remain unrun, including stage-5.2 in the
hosted baseline, all unmeasured hosted stress/service profiles, and the repeated
full-runner/disk matrix; see the inventory's explicit profile dispositions.

Environment for this documentation-only round: Darwin/arm64, Go 1.27.4. No
runtime or profile execution was performed.
The first declaration-audit parser attempt assumed backticks around declaration
names in the ledger and therefore matched no rows; the corrected parser below
read the actual plain-text first column and passed. This was an audit-script
format mismatch only; repository files were not altered to accommodate it.

| Command / evidence | Result |
|---|---|
| Focused STO-reference audit (six STO IDs, cited tracked Go test declarations and implementation paths in the new matrix) | Passed: all six requirement IDs occur in `docs/requirements.md`; all 33 unique cited test declarations resolve to tracked test source; all cited implementation files exist. |
| Exact tracked declaration multiset audit against the inventory ledger | First parser attempt failed because it expected backticks around declaration names; corrected audit passed: 44 tracked `*_test.go` files / 286 declarations match the 286 inventory rows. |
| `git diff --check` | Passed after inventory, handoff and progress updates. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results cached. Required common-gate result; no fresh race execution is claimed. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Reused previous passed result; scripts are unchanged. |
| Darwin and Linux/arm64+integration `go test -list` discovery | Reused prior passed list-only evidence; source, tags and selectors are unchanged. Discovery is not test-body execution. |
| README / tracked examples review | Reviewed for user-facing impact; no behavior change, no README edit, and no tracked `examples/` directory. |
| Linux tagged/privileged runtime bodies, real-service stages, image and primitive runs, remaining opt-in stress/resource profiles, repeated cold/warm matrix and new hosted-runner measurements | Not run this round. Prior results and exact unrun/excluded statuses remain as recorded; no profile or gate is waived. |

**Disposition:** **in progress**, not passed. The STO clause map is a durable
increment, but current requirement/evidence mapping and candidate/unresolved
ownership are not complete across the required requirement set and existing
fixtures/selectors. Runner feasibility remains provisional: one hosted partial
baseline passed once (about 5:46 / 957,500 KiB max RSS); full-workflow duration,
repeat variance and disk high-water remain unknown and belong to later full-suite
proof. Continue ID 1.1; do not invoke 1.2.

**Orchestration round:** 31
**Round progress:** Source-mapped STO1–STO6, named exact tests and current
ownership/evidence boundaries; preserved unrun and excluded profile status.
**Next round:** Map CAP and REC clauses to implementation, evidence and gaps,
then continue through remaining clause families; feasible under the explicit
reset through round 35.
**Next eligible:** 1.1, same-ID round 32; 1.2 remains gated.

### Round-31 orchestration history

- **Round 31:** User explicitly reset the ID-1.1-only budget by five additional
  rounds through round 35 because requirement/evidence reconciliation remained
  incomplete after the dependency-cycle clarification. No gate or coverage was
  waived. Durable progress: added the source-backed STO1–STO6 clause matrix,
  retaining candidate/unresolved ownership, parent/helper distinctions and
  exact execution, skip, exclusion and unknown boundaries. The focused STO
  reference audit, declaration multiset audit, diff check, lint, vet and cached
  race gate passed; unchanged shell syntax and host/Linux list-only discovery
  were reused. No runtime profile was run. Checkpoint: reconcile CAP and REC
  clauses with source-backed named evidence/gaps and maintain the unrun-profile
  ledger. Outcome: **in progress**; 1.2 remains gated. **Next eligible: 1.1,
  same-ID round 32.**

## Round-32 CAP/REC requirement reconciliation, verification and disposition

The inventory now adds clause-level CAP1–4 and REC1–5 rows with the current
implementation, named evidence, candidate/unresolved ownership and exact limits
on what the recorded tests establish. It distinguishes the default 200,000-entry
repository test, 4-GiB transfer, maintenance/cache stress and bounded directory
stage-5.3 workloads; these do not jointly prove the 4-TiB/200k/4-GiB/256-MiB/
one-CPU envelope. Recovery evidence now distinguishes deterministic retry,
credential, checkpoint, polling, fairness and freshness assertions from the
local stage-4.4 and stage-5.3 service boundaries and from unverified DNS/TLS,
long-duration, supervisor and device behavior. An additional index ties DATA,
DEL, RES, CFG and OBS clauses to the existing round-26/27/31 evidence, ownership
candidates and remaining external/unrun boundaries. All ownership remains
candidate or explicitly unresolved for 1.2; no tests, assertions or behavior
changed, and no skipped, excluded or unrun profile is promoted.

Environment: Darwin/arm64, Go 1.27.4; Docker Desktop Linux/arm64 (`aarch64`)
using `golang:1.27`, `--cpus=4 --memory=8g`. The 21 focused deterministic
CAP/REC selectors ran uncached on both environments. No opt-in 4-GiB, Linux
service, image, privilege or hosted profile was run this round; prior profile
states remain authoritative.

| Command / evidence | Result |
|---|---|
| `go test -count=1 -run '^(TestRepositoryPagesAtFullMetadataPopulation|TestAggregateReservationsAndRecoveryFloors|TestByteReservationsCoverTwoAndFourGiBBoundaries|TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries|TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries|TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence|TestRetryPolicyBackoffAndServerFloor|TestParseRetryAfterBothHTTPForms|TestClassifyAndRestoreDelayConservatively|TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff|TestSchedulerRunsBoundedDependencyProbeIndependentOfSyncPasses|TestSchedulerSchedulesFullEnumerationIndependently|TestSchedulerOffAndHealthyPushBothPoll|TestSchedulerRequiredUnavailableStillPollsAndOnceBypasses|TestFullEnumerationBypassesUnchangedEtagsAndResumesQueuedDirectories|TestPersistentWorkSurvivesFailureAndRestartWhileStableItemsProgress|TestRemoteAuditRecordsInaccessibleItemAndContinuesFairly|TestAuditCursorResumesFairlyAndRetainsMissedCoverage|TestAuditCoverageNeverPromotesMissedOrOldCycles|TestCancellationCheckpointsVerifiedPrefixAndAllowsRestart|TestHealthySlowResponseCanOutlastPerReadIdleTimeout)$' ./cmd/ncsync ./internal/controller ./internal/audit ./internal/reconcile ./internal/staging ./internal/state ./internal/transfer` | Passed on Darwin/arm64; all seven selected packages passed. The 4-GiB opt-in test was not selected or run. |
| Local Linux/arm64 Docker (`docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27`); inside, ran the same exact 21-test regex as the preceding command with `go test -count=1 -tags=integration` across the same seven packages, while reading cgroup max/cpu/peak counters. | Passed locally on Linux/arm64+integration; all seven packages passed. cgroup reported 4 CPUs/8 GiB and peak 1,724,227,584 bytes; first-use module downloads occurred. Focused cases only, not an integration/service/profile suite or hosted-runner evidence. |
| Round-32 focused crosswalk reference audit (CAP1–4/REC1–5 and 37 unique cited Go test declarations) | Passed: all nine clause IDs occur in `docs/requirements.md`, all 37 cited test declarations resolve to tracked test source, and all checked implementation paths exist. |
| `git diff --check` | Passed after final handoff, inventory and progress edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Required common gate passed, but this was not fresh race execution evidence. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed on the current tree. |
| Exact declaration audit against tracked Go sources | Passed this round: 44 tracked `*_test.go` files and 286 source declarations exactly match the inventory's 286 `(source path, declaration)` rows. |
| Darwin and Linux/arm64+integration list-only discovery | Reused prior passed evidence because Go sources, tags and selectors are unchanged. Discovery is not test-body execution and does not establish nested assertion completeness. |
| Linux tagged/privileged bodies, stage-4.4/4.6/5.1/5.2/5.3, `storage-modes`, `step12-primitives`, remaining opt-ins, repeated cold/warm/per-profile resource matrix and full hosted-runner feasibility | Not run/measured this round. No gate/profile is waived; partial hosted baseline remains not full-workflow feasibility evidence. |
| README / tracked examples review | Reviewed for impact; no user-facing behavior changed and no tracked `examples/` directory exists. |

**Disposition:** **in progress**, not passed. CAP/REC are now mapped more
specifically and remaining families have a consolidated evidence/ownership
index, but complete current-tree requirement/selector/fixture and nested
assertion ownership reconciliation remains. The declaration audit is exact only
at top-level declaration level; final leaf assignment remains 1.2. Full
planned-runner duration, repeated variance, disk high-water and complete
resource-feasibility evidence are still unknown; no future complete selector is
required for this step. **Next eligible: 1.1, same-ID round 33; 1.2 remains
gated.**

**Orchestration round:** 32
**Round progress:** Added a clause-level CAP/REC matrix and indexed the prior
DATA/DEL/RES/CFG/OBS evidence and ownership gaps; 21 focused tests and a
  37-reference and exact 44-file/286-declaration audits passed; the 21 focused
  assertions also passed in local Linux/arm64+integration. No unrun profile was
  credited.
**Next round:** Reconcile remaining current clauses and audit exact declaration,
subtest/helper, script/fixture ownership against candidate/unresolved groups;
feasible under the explicit through-round-35 reset. Preserve any unresolved
scope/evidence and reuse unchanged source/discovery audits.
**Next eligible:** 1.1, same-ID round 33; 1.2 remains gated.

### Round-32 orchestration history

- **Round 32:** Durable progress: added the source-backed CAP1–4/REC1–5
  requirement/evidence/ownership matrix and an index of existing DATA/DEL/RES/
  CFG/OBS crosswalks, with exact limitations and unrun/excluded status retained.
  The 21-case focused test selection, 37-reference audit, diff check, lint, vet
  and required race gate passed (all package outputs cached). The focused
  assertions passed on Darwin and local Linux/arm64+integration; shell syntax
  and the exact declaration audit passed this round; prior host/Linux list-only
  discovery was reused. No opt-in/service runtime profile was run.
  Checkpoint: continue current requirement and exact test/subtest/helper/
  script/fixture ownership reconciliation, then retain the explicit feasibility
  and profile gaps. Outcome: **in progress**; 1.2 remains gated.
   **Next eligible: 1.1, same-ID round 33.**

## Round-33 DATA/DEL/RES/CFG/OBS reconciliation and verification

The durable inventory now contains one source-backed row for each current clause
DATA1–6, DEL1–4, RES1–7, CFG1–5 and OBS1–4. The rows connect the observable
scenario to named parent declarations, candidate or unresolved ownership and
specific evidence boundaries. They distinguish deterministic host-functional
candidates from Linux directory/reliability and real-service/image/profile
candidates, retain parent ownership for nested assertions/helpers, and mark
documentation/manual evidence separately. The accompanying ownership audit
reconciles distinct step12 substrates/readers, stage-5.3 modes, the stage-4.4
service, storage-modes and its excluded embedded dedicated smoke, plus distinct
stress populations. No Go source, test, script or product behavior changed.
Unrun profiles remain unrun and excluded dedicated exact-root-mount cases remain
excluded, not passed.

Environment: Darwin/arm64, Go 1.27.4. This round's focused verification is a
source/reference and clause-row audit of the new documentation. No test body or
runtime/profile was run. The exact 44-file/286-declaration audit and host/Linux
list-only discovery remain reusable from round 32 because Go sources, tags and
selection are unchanged; they are not nested-assertion or execution evidence.
The selected runner assessment remains provisional: the partial hosted baseline
is one 5:46 run (957,500 KiB maximum RSS), not full workflow, repeat-variance or
disk high-water evidence. These unknown future proofs do not by themselves block
1.1 under the clarified dependency boundary.

| Command / evidence | Result |
|---|---|
| Focused round-33 crosswalk audit (Python: all cited `Test*` names resolve to tracked Go test declarations; verify one row each for DATA1–6, DEL1–4, RES1–7, CFG1–5, OBS1–4) | Passed: 94 unique cited test declarations resolved; all 26 required clause rows present exactly once. |
| `git diff --check` | Passed after inventory, handoff and progress edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Required common gate result, not fresh race execution evidence. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Reuse prior pass; scripts unchanged. |
| Host and Linux/arm64+integration list-only discovery; exact declaration audit | Reuse round-32 passes; Go sources/tags unchanged. Discovery and top-level declaration equality do not establish the new requirement/assertion mapping. |
| Linux tagged/privileged bodies, service/image/primitive runs, remaining opt-in profiles, repeated cold/warm/per-profile resource matrix, complete hosted-runner feasibility | Not run/measured this round; all prior unrun/excluded states remain controlling, no gate or profile waived. |
| `README.md` / tracked `examples/**` review | README reviewed for impact; no user-facing change and no tracked `examples/` directory (`git ls-files` returned only `README.md`). |

**Disposition:** **in progress**, not passed. The requirement-level crosswalk is
more specific, but the current-tree assertion/fixture audit is not yet complete
for every tracked declaration and every script/Compose/manual input. Candidate
ownership still needs a final reconciliation where the inventory records broad
families or ambiguous functional/reliability/integration placement. No selector
design or executable leaf membership is claimed. The partial hosted baseline,
unknown disk peak and absent repeat variance remain explicitly unmeasured; 3.1/
3.2 own complete workflow proof. No skipped, excluded or unrun profile is
promoted. Continue ID 1.1; 1.2 remains gated.

**Orchestration round:** 33
**Round progress:** Added 26 clause-level DATA/DEL/RES/CFG/OBS rows and a
parent/helper/fixture ownership audit; 94 cited source declarations and all
clause IDs passed the focused reference audit. Prior profile evidence and
unrun/excluded states were preserved.
**Next round:** Continue exact current-tree selector/assertion/fixture and
shell/Compose/manual ownership reconciliation; identify any remaining clause or
profile mismatch without designing selectors. This remains feasible within the
explicit through-round-35 reset.
**Next eligible:** 1.1, same-ID round 34; 1.2 remains gated.

### Round-33 orchestration history

- **Round 33:** Durable progress: expanded the remaining requirement-family
  index into 26 source-backed DATA/DEL/RES/CFG/OBS clause rows, with 94 unique
  cited declarations resolved to tracked Go test source. Added candidate or
  unresolved ownership and precise nested/helper, Linux fixture, service/image,
  excluded-profile and manual-evidence boundaries; retained all prior
  unrun/excluded status. Focused source/reference audit passed. No runtime
  profile was run. Common gates and final diff check are recorded in the table
  above. Checkpoint: continue exact selector/assertion/fixture and
  shell/Compose/manual ownership reconciliation under the explicit reset
  through round 35. Outcome: **in progress**; 1.2 remains gated.
   **Next eligible: 1.1, same-ID round 34.**

## Round-34 current-tree audit and verification

The durable
[`Round-34 current-tree selector, helper, harness and fixture audit`](refactor-inventory-1.1.md)
reconciles the current tracked tree against the declaration and harness indexes.
The focused audit found exact equality for all 286 `(source path, declaration)`
pairs across 44 tracked test files; every inventory selector uses the exact
anchored declaration and matching package directory. Seven helper declarations
remain explicitly parent-only. The audit enumerates candidate ownership classes
(224 host fast/functional, 43 reliability/integration, 8 reliability, 4
integration, and 7 helpers) without converting any candidate into executable
leaf membership. It also identifies current tracked scripts, Compose, Docker,
fixture, `.env.example`, and hosted-workflow inputs. The tracked workflow is a
partial baseline only; full-workflow proof remains a later card's responsibility
under the clarified dependency boundary.

This is documentation/inventory work only; no Go source, tests or scripts
changed. No test body or runtime profile was run. Previously recorded
host/Linux discovery and profile evidence remain reusable only for their
documented scopes. Explicitly unrun profiles remain unrun, and dedicated
exact-root-mount exclusions remain excluded, not passed. The selector audit
proves name/path consistency, not assertion-to-clause completeness or execution.

| Command / evidence | Result |
|---|---|
| Focused current-tree audit (Python: tracked test declarations vs inventory `(path,name)` pairs; exact anchored selector and package-path checks; ownership category/helper row counts) | Passed: 44 files/286 declarations; exact set equality; zero missing/extra/duplicate pairs or selector/path mismatches; ownership counts 224/43/8/4/7 as documented. |
| Focused helper ownership source review (`grep` of helper declarations and parent `exec.Command`/fixture references) | Passed for all 7 explicit parent-only helpers; their parent test/profile owns the results. |
| Current tracked harness inventory (`git ls-files` over scripts, Compose, Dockerfiles, fixtures, `.env.example` and `.github/**`) and workflow source review | Passed: all current tracked inputs are named in the round-34 inventory section; `.github/workflows/tests.yml` is a partial push-on-`init` ARM64 baseline, not the complete planned workflow. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed; unchanged scripts, rechecked for this round. |
| `git diff --check` | Passed after round-34 inventory, handoff and progress edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Common gate result, not fresh race execution evidence. |
| Host and Linux/arm64+integration `go test -list`/`-json` evidence | Reused prior successful discoveries/selection evidence because Go sources, build tags and runtime environment did not change. List-only evidence is not test-body execution; precise prior skip reasons remain controlling. |
| Full Linux tagged/privileged suite; remaining real-service/image/primitive/opt-in profiles; cold/warm resource matrix and complete hosted workflow feasibility | Not run/measured this round. Existing unrun/excluded states are unchanged; no gate/profile waived. Full workflow duration, repeated hosted variance and disk peak remain unknown and belong to 3.1/3.2. |
| `README.md` / tracked examples review | README reviewed; no user-facing change. No tracked `examples/` directory. |

**Disposition:** **in progress**, not passed. The current declaration catalog,
selector spelling/path and helper ownership have been mechanically reconciled;
this closes those inventory consistency checks but not the assertion-to-clause
crosswalk. Remaining work is to source-audit the declarations still represented
only by broad family labels, narrow each supported assertion or mark its specific
gap/unresolved owner, and check the remaining script/Compose/manual predicates
and profile guards against their invocation and explicit execution disposition.
The known 1.1-owned requirement/evidence reconciliation is feasible within the
user's through-round-35 authorization. No selector membership or successor
implementation is required. 1.2 remains gated.

**Orchestration round:** 34
**Round progress:** Added a current-tree declaration/selector/helper/harness
audit; exact 286-row path/name and selector checks passed, all seven helper
declarations remain parent-owned, and current tracked CI/harness inputs are
accounted for. Existing unrun and excluded states remain unchanged.
**Next round:** Continue source-level assertion-to-clause mapping for the
remaining broad-family declaration rows and reconcile script/Compose/manual
predicates plus profile guards and their precise evidence status. This is
feasible in the explicitly authorized final round 35; do not design selectors
or promote a profile.
**Next eligible:** 1.1, same-ID round 35; 1.2 remains gated.

### Round-34 orchestration history

- **Round 34:** Durable progress: exact current-tree audit matched 44 tracked
  test files and all 286 `(path,name)` declaration pairs; all 286 selector
  names/package paths matched; seven helper declarations were verified as
  parent-only; current scripts, Compose, Docker, fixtures, `.env.example` and
  `.github/workflows/tests.yml` were inventoried. Candidate-owner categories and
  partial-workflow boundary were recorded without changing test execution or
  profile states. Focused source/tree audits, shell syntax, diff check and common
  gates passed (race results cached). Checkpoint: continue assertion-to-clause
  reconciliation for remaining broad-family declaration rows and close the
  script/fixture/profile-disposition cross-check. Outcome: **in progress**;
  1.2 remains gated. **Next eligible: 1.1, same-ID round 35.**

## Round-35 source reconciliation, verification and disposition

The inventory now narrows the broad `REC1–5; STO6; OBS1; CFG1–5` label for all
51 `cmd/ncsync` declarations that used it. The source-checked table records the
observable assertion and relevant clause(s), preserving nested-case and
parent-helper ownership. A second audit compared current script and Compose
predicates, Go environment guards, `.env.example`, and the hosted workflow with
the precise profile invocation and state. In particular, the stage-5.3 directory
run remains distinct from its three excluded dedicated-root profiles; the
`storage-modes` dedicated stage-4.6 tail remains incidental and uncredited; the
publisher full-intent test remains without in-scope execution evidence; and
manual/device claims remain unverified.

**Clarified gate evaluation:** the 44-file/286-declaration inventory,
selector-name/path consistency, seven parent-only helpers, tracked scripts/
fixtures/Compose/workflow inventory, profile dispositions, prior discovery and
skip reasons, representative measurement record, and candidate/unresolved
ownership are evidenced. The clause crosswalk covers operational requirements
and every current STO/CAP/REC/DATA/DEL/RES/CFG/OBS clause; each row records
source evidence and its limitation. The new 51-declaration batch improves
declaration-to-clause traceability, but the other package rows still use grouped
family labels and the declaration/assertion-to-clause union has not been audited
source-by-source. Thus the clarified 1.1 matrix/ownership gate is **not
complete**. This is not blocked by absent final selectors or by the later
complete hosted-workflow proof: those are not 1.1 prerequisites. Nor is the
partial runner result treated as a fit pass; complete-workflow duration,
repeated hosted variance and disk high-water remain unknown, while the
provisional assessment and its risks are explicit. No coverage is waived and no
unrun or excluded state is promoted.

This round exhausts the user's explicit through-round-35 authorization. Status
is **blocked**, not passed: the precise remaining 1.1 deliverable is a
source-audited declaration/assertion-to-clause reconciliation for the grouped
family rows outside the 51-entry batch, marking unsupported claims as gaps and
preserving the recorded profile dispositions. Further same-ID work requires
explicit new user authorization. 1.2 remains gated.

Environment: Darwin/arm64, Go 1.27.4. No Go source, shell script, test behavior,
selector or runtime profile changed. No runtime profile was run this round.

| Command / evidence | Result |
|---|---|
| Focused source-reference audit for the new declaration crosswalk | Passed: all 51 cited `cmd/ncsync` declarations resolve uniquely to tracked test source. An initial ad-hoc inventory-row parser undercounted rows because it filtered on command formatting; the corrected column parser passed the exact tracked multiset audit below. |
| Corrected exact tracked declaration audit | Passed: 44 tracked `*_test.go` files, 286 source declarations and 286 inventory `(path,name)` rows; exact set equality, no duplicate/missing/extra entries. |
| Script/profile source review | Passed as an inventory audit: current stage selectors, environment variables, Compose readiness/ports, test parent/helper guards, resource-mode settings, cleanup predicates, manual controls and workflow commands match the stated owners/dispositions. Source review does not execute the profiles. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed after documentation edits. |
| `git diff --check` | Passed after final inventory, handoff and progress edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Required common gate result, not fresh race execution. |
| Darwin and Linux/arm64+integration `go test -list`/`-json` discovery | Reused prior successful evidence; Go sources, build tags and selectors are unchanged. List-only discovery does not prove bodies or nested assertions ran. |
| README / tracked examples review | README command/configuration/deployment/integration guidance and `.env.example` reviewed; no user-facing behavior changed. `git ls-files 'examples/**'` returned no tracked examples. |
| Linux tagged/privileged bodies, remaining real-service/image/primitive/opt-in profiles, repeated cold/warm resource matrix and complete hosted workflow | Not run/measured this round. Existing execution, exclusion and unrun states are unchanged; do not claim these profiles passed. |

**Orchestration round:** 35
**Round progress:** Source-mapped 51 broad-family `cmd/ncsync` declarations and
checked the current script/Compose/manual/profile predicates against exact
invocations and recorded dispositions. The focused source audit, corrected exact
declaration audit, shell syntax, diff check, lint and vet passed; race gate passed
with cached results. No runtime profile was run or credited.
**Next round:** None authorized. A new explicit user authorization is required
to continue 1.1; then reconcile the remaining grouped-family declarations against
source and preserve any uncovered assertion as an explicit evidence gap.
**Next eligible:** none; 1.2 remains gated.

### Round-35 orchestration history

- **Round 35:** Final round of the user's explicit 1.1 authorization through
  round 35; no gates or coverage were waived. Durable progress: source-checked
  the 51 declarations with the broad CLI/config family label, reconciled current
  script/Compose/manual/profile guards and exact profile disposition, and
  evaluated every clarified 1.1 gate without requiring final selectors or later
  full-workflow proof. Focused 51-reference and corrected 44-file/286-declaration
  audits, shell syntax, diff check, lint and vet passed; race passed with all
  outputs cached. No runtime profile was run; unrun/excluded states remain
  unchanged. The remaining requirement/ownership matrix is incomplete because
  other declarations still use grouped family labels. Outcome: **blocked**
  pending explicit new same-ID authorization; 1.2 remains gated.
  **Next eligible: none.**

## Round-36 source-crosswalk reconciliation and verification

The user explicitly authorized three additional ID 1.1 rounds through round 38
because requirement/evidence consolidation remains incomplete. This is an
ID-specific budget reset only; no required gate, profile or coverage is waived.

This round reconciled the already source-reviewed round-5–12 and round-35
crosswalk tables instead of copying their declaration rows. The first-cell audit
found 295 references and 282 distinct names in rounds 5–12; round 35's 51 names
overlap by 47 and add four, yielding all 286 tracked declarations. Each reference
matched a tracked declaration and the package scope stated for its batch. This
is exact name/package coverage, not proof that every recorded assertion mapping
is correct. The inventory now points the batch tables to the current clause
matrix in rounds 26–33 and preserves the test-parent, nested assertion, fake/
injected versus real-service, Linux directory versus dedicated-mount, and
profile execution/exclusion/unrun boundaries.

Source review of three scheduler cases found overbroad older round-5 clause
labels. `TestSchedulerYieldsStorageSessionFailureToSupervisor` preserves an
error classification/cause, not storage identity binding; the fatal-blocked
case observes in-memory state transitions, not identity persistence; and the
shutdown case checks cancellation/admission, not durable checkpoint preservation.
The DATA1 labels were removed from the first two, and REC3/DATA3 durability
credit was removed from the third. Existing detailed tables were reconciled;
no test, requirement or runtime evidence changed. Other package assertion
descriptions still require bounded source-to-mapping review.

Environment: Darwin/arm64, Go 1.27.4. No Go source, selector or test behavior
changed; no runtime profile was run this round.

| Command / evidence | Result |
|---|---|
| Focused Python audit of round-5–12 and round-35 crosswalk first cells against tracked Go declarations and batch package scope | Passed: 44 tracked test files / 286 declarations; 295 references / 282 unique names in rounds 5–12; 51 round-35 references, 47 overlapping and four additional; exact 286-name union and no package-scope mismatch. Name equality is not assertion correctness. |
| Source review of `cmd/ncsync/loop_test.go` lines 27–37, 304–366, 368–401 against three round-5 mappings | Passed; the three narrowed mappings and exact boundary are recorded in the inventory. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed; scripts unchanged. |
| `git diff --check` | Passed after final handoff/progress edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all package results cached. This is the required common-gate result, not fresh race evidence. |
| Darwin and Linux/arm64+integration list-only discovery | Reused prior successful evidence: Go source, tags and selectors did not change. Discovery is not body execution. |
| README / tracked examples review | Reused round-35 review; no user-facing behavior changed and no tracked `examples/` directory exists. |
| Remaining Linux tagged/privileged bodies, service/image/primitive/stress profiles, repeated resource matrix and complete hosted workflow | Not run/measured this round; existing execution/exclusion/unrun states remain unchanged. No gate or profile is waived. |

**Outcome:** **in progress**, not passed. Continue by source-auditing the round-6
audit, diagnostics and maintenance assertion descriptions against their current
clause citations; preserve unsupported requirements as explicit gaps and keep
profile dispositions unchanged. This is feasible within the explicit 1.1
authorization through round 38; no selector design or successor work is
authorized. **Next eligible: 1.1, same-ID round 37; 1.2 remains gated.**

### Round-36 orchestration history

- **Round 36:** The user authorized three more rounds for 1.1 through round 38
  because requirement/evidence consolidation remains incomplete; this reset is
  recorded here and no gate is waived. Durable progress: reconciled source-
  reviewed crosswalk names/package scopes across rounds 5–12 and 35 against all
  286 tracked declarations; mapped those batches to the current clause-matrix
  sections; and narrowed three source-overbroad scheduler claims. The focused
  audit, shell syntax, diff check, lint and vet passed; race results were cached.
  No profile was run or promoted. Checkpoint: source-audit the round-6
  `internal/audit`, `internal/diagnostics` and `internal/maintenance` mappings
  against current source and clauses, and preserve explicit gaps. Outcome:
  **in progress**; 1.2 remains gated. **Next eligible: 1.1, same-ID round 37.**

## Round-37 source audit, verification and disposition

The user explicitly authorized three additional rounds for ID 1.1 through round
38 because requirement/evidence consolidation remains incomplete. This reset
applies only to 1.1; no gate, profile or coverage is waived.

This round source-audited all 20 declarations in the round-6
`internal/audit`, `internal/diagnostics` and `internal/maintenance` tables.
Three mappings were narrowed in the inventory: the directory audit fixture does
not prove STO4's non-owner permission/reader behavior; the non-root maintenance
fixture owns its root and does not exercise DATA3 crash recovery or DATA6 corrupt
state; and the status-counter case does not assert OBS2 transition aggregation.
Those unsupported claims are now explicit evidence gaps. Other round-6 rows were
checked against their test bodies and retain their fake repository/source,
synthetic clock, test-storage and guarded-fixture boundaries. No test, product
behavior or final leaf assignment changed.

Environment: Darwin/arm64, Go 1.27.4. No Linux container profile or other runtime
profile was run this round. Prior Linux/arm64+integration round-6 execution
remains historical evidence only; no profile is promoted by this source review.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./internal/audit ./internal/diagnostics ./internal/maintenance` | Passed on Darwin/arm64; package times 0.487s, 0.394s and 0.369s. Linux-only fixtures are excluded by host selection. |
| Focused round-6 crosswalk reference audit | First parser attempt failed because it expected source paths in each table row; the table scopes files in its heading and rows do not repeat paths. Corrected audit matched all 20 named declarations uniquely to the six scoped source files and verified all three correction records. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed; scripts unchanged. |
| `git diff --check` | Passed after final inventory, handoff and progress edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results were cached. Required common-gate result, not fresh race execution. |
| Exact 44-file/286-declaration inventory audit and Darwin/Linux tagged list-only discovery | Reused prior successful evidence; tracked Go tests, tags and selectors are unchanged. Exact declaration equality and discovery do not establish assertion correctness or body execution. |
| README / tracked examples review | Reused prior review; no user-facing behavior changed and `git ls-files README.md 'examples/**'` lists only `README.md`. |
| Linux tagged/privileged bodies beyond prior round-6 evidence, service/image/primitive/stress profiles, repeated resource matrix and complete hosted workflow | Not run/measured this round; existing execution/exclusion/unrun state remains unchanged. No gate/profile is waived. |

**Disposition:** **in progress**, not passed. Round-6 assertions now have
source-reviewed boundaries and three overclaims have been removed, but the
assertion-boundary audit remains incomplete for other package tables. A concrete
same-ID continuation remains feasible under the explicit authorization: source-
audit the round-7 DAV mappings, prioritizing clause overclaims and preserving
fake/local-HTTP and profile evidence limits. The complete requirement/evidence
matrix is still not closed; 1.2 remains gated.

**Orchestration round:** 37
**Round progress:** Source-audited all 20 round-6 declarations; narrowed
unsupported STO4, DATA3/DATA6 and OBS2 credit and recorded the gaps. Focused
Darwin package tests, corrected source-reference audit, shell syntax, diff
check, lint and vet passed; race outputs were cached. No runtime profile was
run or promoted.
**Next round:** Source-audit round-7 DAV mappings for concrete clause
overclaims, preserving local/fake-source boundaries and unrun profile status;
feasible within the explicit 1.1 authorization through round 38.
**Next eligible:** 1.1, same-ID round 38; 1.2 remains gated.

### Round-37 orchestration history

- **Round 37:** The user authorized three additional 1.1 rounds through round
  38 because requirement/evidence consolidation remains incomplete; no gate or
  coverage was waived. Durable progress: source-audited the 20 round-6 audit,
  diagnostics and maintenance declarations, removing unsupported STO4 on the
  audit fixture, DATA3/DATA6 on the non-crash maintenance fixture, and OBS2 on a
  counter-only status assertion. Focused Darwin package tests, corrected
  20-reference audit, shell syntax, diff check, lint and vet passed; race outputs
  were cached. No runtime profile was run or promoted. Checkpoint: source-audit
  round-7 DAV mappings and retain explicit evidence gaps. Outcome: **in
  progress**; 1.2 remains gated. **Next eligible: 1.1, same-ID round 38.**

## Round-38 DAV review, gate assessment and disposition

This is the final round covered by the user's explicit three-round extension
through round 38. No gate, profile or coverage was waived.

### DAV source review

The round-7 table already had source-reviewed assertions for all 24 declarations
in `internal/dav/{download,list,recovery}_test.go`. This round reused the
accurate narrow mappings and corrected the concrete clause overclaims:

| Declaration(s) | Correction and evidence boundary |
|---|---|
| `TestOpenDownloadHeadersAndMetadata`; `TestOpenDownloadRejectsMalformedMetadata` | Retained DATA4 request/response metadata and range/representation validation only; removed REC3 credit because these cases do not establish connection, duration, input-size or cancellation bounds. |
| `TestRootIdentityOmitsCredentialsAndQuery`; `TestBaseQueryRemainsOnRequestsButNotInRootIdentity` | Removed DATA1/OBS3 credit for string omissions that do not validate durable identity binding, credential-rotation stability or log redaction. The request/query and identity-string observations remain recorded. |
| `TestListToStreamsLegalHrefNamesDecodedOnce` | Removed DEL1 credit: legal href decoding does not validate a complete listing or absence evidence. Retained only the narrow DAV-name decoding observation under RES1, without claiming destination-filesystem portability. |
| `TestListToMarksCallbackWritesProvisionalUntilComplete` | Removed DEL1 compliance credit: it demonstrates callback observations can precede a later error, but does not assert consumer-side provisional handling or repository absence policy. |
| `TestDAVCredentialSourceRefreshesPerRequest` | Removed direct REC1 credit: the injected callback rotates between requests, but the test does not exercise supported secret-file refresh or service recovery. |
| `TestDAVAuthenticationDoesNotExposePasswordSourceError`; `TestDAVTransportErrorOmitsURLCredentials` | Removed OBS3 credit: both assert returned error text, not emitted/retained log behavior. Secret-free error observations remain useful, but log-redaction and host-retention requirements are gaps here. |

Other DAV rows were checked against the cited bodies and retained only with
their stated limits: local `httptest` servers, injected callbacks/fake DNS,
or pure inputs; no live Nextcloud, production secret-file rotation,
controller-owned retry timing, complete checkpoint/resume, or resource-envelope
claim is inferred. The broad DAV labels in the declaration ledger remain
candidate-family shorthand, explicitly superseded by the detailed source-reviewed
table; this round did not mechanically rewrite unrelated crosswalks.

### Clarified 1.1 gate assessment

| Gate / deliverable | Evidence available and disposition |
|---|---|
| Current tracked tests, selectors, helpers, shell/Compose/workflow inputs and profiles inventoried | Existing tracked-source audit covers 44 files / 286 declarations. Selection, scripts, fixtures, helper ownership and profile dispositions are inventoried; 286-name equality alone does not prove each assertion mapping. **Inventory/discovery evidence recorded; assertion traceability incomplete.** |
| Every operational and STO/CAP/REC/DATA/DEL/RES/CFG/OBS requirement mapped to observable scenarios, named tests or explicit gaps, meaningful nested/fixture distinctions, and candidate/unresolved leaf ownership | Clause matrices and named examples exist, but the source-to-assertion review is not exhaustive across the remaining package tables. Round 38 corrects the DAV rows; unresolved/overbroad mappings elsewhere remain. **Not met; confirmed 1.1 blocker.** Candidate/unresolved ownership is allowed; final selectors/ownership are not required. |
| Linux/platform/profile, exclusions, duplicate candidates, exact invocations and unrun status | Existing inventory distinguishes directory from dedicated/root-mount exclusions, shared in-scope assertions, profile commands, helpers and execution/exclusion/unrun states. No unrun or excluded profile is promoted. **Recorded; this round ran no opt-in or real-service profile.** |
| Representative timing/resource evidence and provisional runner feasibility | Prior host, local Linux/arm64 Docker and partial hosted observations are retained with environments and limitations. The selected runner budget and risks are recorded; missing cold/warm samples, disk peak and complete-workflow/repeat evidence remain explicit. These unknown future full-workflow proofs belong to 3.1/3.2 and are not independently treated as a reason to require a full hosted run in 1.1. **Provisional assessment recorded; no fit claimed.** |
| No behavior changes, and README/examples impact reviewed | Documentation-only consolidation; README/examples were reviewed and no user-facing change was found. There is no tracked `examples/` directory. **Satisfied.** |

The outstanding source-to-requirement assertion matrix is a genuine 1.1
deliverable gap. It is not a demand to run every unrun profile, rewrite every
crosswalk mechanically, implement selectors, or prove the future full hosted
workflow. The explicitly authorized rounds through 38 are exhausted, so no
feasible same-ID continuation is currently authorized. A new explicit user
authorization is the prerequisite to resume. 1.2 remains gated.

Environment: Darwin/arm64, Go 1.27.4; Docker Desktop Linux `aarch64`. The
focused container used `--platform linux/arm64 --cpus=4 --memory=8g`. No Go
source, test behavior, selector or runtime profile outside the focused DAV
package checks changed.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./internal/dav` | Passed on Darwin/arm64; package time 1.690s. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 go test -tags=integration -count=1 ./internal/dav` | Passed; Linux/arm64+integration package time 1.423s. First-use module downloads occurred. Focused package evidence only, not the complete tagged/privileged suite. |
| Focused Python source/reference audit | Initial parser attempt failed because it did not account for the ledger's package/source formatting; corrected parser passed: 44 tracked files / 286 declarations exactly matched the 286 inventory rows, and all 24 DAV declarations matched 24 unique detailed rows. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| `git diff --check` | Passed after round-38 edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed; all 15 package results were cached. Required common-gate result, not fresh race execution. |
| Darwin / Linux/arm64+integration list-only discovery | Reused prior successful evidence because Go sources, tags and selectors are unchanged; list-only and not body execution. |
| Real-service, image, step12, remaining opt-in/privileged profiles, repeated cold/warm matrix and full hosted workflow | Not run/measured this round. Prior disposition and limitations are retained; no profile is claimed passed or waived. |
| README / tracked examples review | Reused prior review; no user-facing behavior changed and no tracked `examples/` directory exists. |

**Outcome:** **blocked**, not passed. The DAV overclaims are corrected and the
clarified gates are explicitly assessed, but the requirement-to-assertion
matrix remains incomplete for other source tables. The authorization through
round 38 is exhausted; a new explicit same-ID authorization is required.
**Next eligible: none.** 1.2 remains gated.

### Round-38 orchestration history

- **Round 38:** Used the explicitly authorized final additional round; no gate
  or coverage was waived. Durable progress: source-audited all 24 DAV
  declarations, removed unsupported REC3, DATA1/OBS3, DEL1, REC1 and OBS3
  credits, and added explicit current-tree 1.1 gate assessment. Focused Darwin
  and Linux/arm64+integration DAV tests, corrected 286-declaration/24-DAV-row
  audit, shell syntax, diff check, lint and vet passed; race outputs were
  cached. No runtime profile was run or promoted. Checkpoint: other package
  source-to-assertion mappings remain incomplete; no round 39 is authorized.
  Outcome: **blocked** pending new explicit user authorization; 1.2 remains
  gated. **Next eligible: none.**
