# Refactor step 1.1 — Inventory and baseline

## Status and scope

- **ID:** 1.1 — inventory, measurements and requirement/evidence matrix.
- **Status:** in progress at round 19. The user explicitly authorized four
  additional rounds for ID 1.1, resetting its budget to 20 total, because the
  inventory and evidence remain incomplete. This reset applies only to 1.1 and
  waives no gate. The user decided local Docker results are provisional and
  hosted-runner feasibility remains unverified; no hosted measurements are
  claimed. Round 18's `storage-modes` directory production-image evidence and
  round 19's `step12-primitives` volume, host-bind and reader evidence passed on
  local Linux/arm64 Docker; local observations remain provisional. The complete
  assertion/clause matrix, remaining in-scope service evidence, repeated
  resource matrix and selected-runner feasibility remain incomplete. No test
  behavior was changed.
- **Predecessor:** none. `docs/refactor-progress.md` identified 1.1 as eligible;
  there was no pre-existing handoff.
- **Successor:** 1.2 remains gated on a passed 1.1.
- **Changed this round:** `docs/refactor-inventory-1.1.md`, this handoff and
  `docs/refactor-progress.md`; no test source, script or product behavior
  changed.
- **Orchestration round:** 19
- **Round progress:** `./scripts/step12-primitives.sh` passed locally on Docker
  Linux/arm64: separate volume create/reopen, Docker Desktop host-bind
  create/reopen, and separate read-only readers for both substrates. The exact
  primitive assertions, bind socket-mode fallback, cleanup, and evidence
  boundary are recorded in `docs/refactor-inventory-1.1.md`. User-authorized
  reset to four additional rounds (20 total) because inventory and evidence
  remain incomplete; local Docker evidence is provisional and hosted-runner
  feasibility remains unverified. No gate was waived.
- **Next round:** 1.1, same-ID round 20. Continue exact requirement-to-assertion
  reconciliation and feasible remaining in-scope profile/resource evidence;
  record any actual hosted-runner feasibility evidence if available. Local
  Docker results cannot establish hosted-runner feasibility. 1.2 remains gated.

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

## Remaining work / resume checkpoint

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
   5–10 minute target, 10-minute maximum. Actual selected-runner or equivalent
   isolated workflow/resource evidence is absent. User decision: local Docker
   results are provisional; hosted-runner feasibility remains unverified. Do
   not make hosted claims, waive gates or start 1.2 before 1.1 passes.

**Checkpoint:** 1.1 is **in progress**, not passed. In round 18, the user
authorized four additional rounds (20 total for 1.1 only) because inventory and
evidence remain incomplete; the user decided local Docker results are
provisional and hosted-runner feasibility is unverified. No gate was waived.
The in-scope directory production-image path passed locally through interruption,
container recreation and resume; the script's dedicated stage-4.6 smoke also
passed but remains excluded from required gates. Exact 44-file/286-declaration
and host/Linux discovery evidence remains reusable because Go sources and
selectors did not change. First run `./scripts/step12-primitives.sh` and record
volume, host-bind and reader assertions separately; then continue the
clause/profile mapping and remaining in-scope service/resource checks. Obtain
hosted-runner feasibility evidence if available.
**Next eligible:** 1.1, same-ID round 19; 1.2 remains gated.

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
