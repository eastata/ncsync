# Step 4.6 — Engine cutover and Stage 4 cumulative gate

Selected step: **4.6**; status: **passed**. The local cutover, Stage 4 cumulative
gate and disposable real-Nextcloud checks passed. Production acceptance and
device/filesystem evidence remain pending.

## Scope delivered

- Connected `sync-once` and `serve` to the guarded replacement engine:
  verified volume, schema migration, durable repository, publisher replay,
  shared admission, DAV, private staging, validated transfer, persistent
  reconciliation, controller, polling and optional push. `status` serves a
  bounded snapshot over a private local Unix socket while running and reads the
  existing repository when stopped.
- Made one-shot results explicit for durable pending work, failed operations,
  encrypted/excluded scopes and policy-held deletion confirmations. Status keeps
  reconciliation coverage distinct from content-audit coverage, which remains
  `pending_stage_5`.
- Added journaled directory publication before nested scans and revalidated the
  repository observation before transfer publication. Publisher ownership
  evidence identifies the prior local object type during remote type changes,
  even when the new remote type was committed first.
- Persisted encrypted DAV observations in repository schema v5. `WorkExcluded`
  preserves existing owned content, invalidates absence evidence below encrypted
  directories, blocks false coverage, and is reconsidered when a later complete
  listing shows access has returned. Parent checks continue refreshing their
  observations while descendants remain unresolved.
- Removed the superseded direct-write `internal/syncer`, buffered JSON-lines
  `state.Store`, its path-lock helpers, the legacy configuration implementation
  and the old syncer-backed integration test. Useful regression cases remain in
  DAV, reconcile, transfer, state, staging and publisher tests.
- Updated current architecture, production-proposal implementation notes,
  README migration/rollback guidance, integration instructions and the Stage 4
  source map. Added a disposable TLS-proxied Nextcloud candidate-to-primary test.

## Contracts and recovery

- `sync-once` creates the repository only after enrollment and only when no
  control-state artifacts exist. It migrates recognized schemas v1–v4 through
  validated side-by-side generations to v5. Missing/corrupt state is not
  initialized over. Publisher `Replay` succeeds before mutation.
- Continuous full-scan timer ticks arriving during a controller retry are
  coalesced into the next scheduled retry rather than discarded or allowed to
  trigger an immediate retry loop.
- Durable file publication resolves its work in the same repository
  transaction as ownership/checkpoint completion; reconciliation tolerates that
  already-resolved row. Directory creation and all file/type/deletion mutations
  use the publisher. Unknown objects and non-empty directories remain blockers.
- A complete encrypted observation becomes durable excluded work and cannot
  authorize absence. Parent self-checks still run while child work is excluded,
  allowing a later access transition to be discovered. Reappearance/access
  changes replace exclusion with ordinary bounded work.
- Transfer completion checks that the current remote observation still matches
  the source version and is not excluded. Strong-version/known-size checkpoints
  resume only after prefix verification; SIGTERM retains a durable checkpoint.
- Status is local-only. The Unix socket is derived from the configured volume
  identity, mode 0600, and located inside the protected shared runtime lock
  directory. It emits fixed enums and aggregate counts only. Offline status opens
  existing state under the exclusive volume guard.
- No PoC state/partial/etag compatibility or dual writer is supported. Keep the
  old deployment and data/state preserved separately for rollback; never run an
  old writer against the new enrolled volume.

## Cumulative Stage 4 evidence

| Gate area | Evidence and result |
| --- | --- |
| Validated bounded listings and absence safety | `make check` passed DAV parser, repository and reconciliation regressions; Stage 4.5 fake-time/restart tests and publisher deletion-failure tests passed. |
| Root/source identity and durable dirty work | Volume enrollment/confinement, repository identity/migration, durable queue/restart, parent post-check and exclusion-transition tests passed in `make check`. |
| Fair retries and validated transfers | Full race suite passed; the recorded 4.2 minimum-profile 200,000-entry/wide-deep checks and 4.3 ARMv7 emulation evidence remain linked in predecessor handoffs. |
| Silent push-loss recovery | `./scripts/integration.sh stage-4.4` passed against disposable Nextcloud 32.0.5 and notify_push 1.4.2, including healthy-push silent-loss polling, forced enumeration and reconnect. |
| 4-GiB transfer bounds/resume | `NCSYNC_LARGE_TRANSFER=1 go test ./internal/transfer -run '^TestRealFourGiBTransferResumeAndReplacement$' -count=1 -timeout=15m` passed on darwin/arm64; step 4.3 also records linux/arm/v7 emulation. |
| Candidate-to-primary cutover | `./scripts/integration.sh stage-4.6` passed on a disposable Linux/aarch64 Docker stack against real Nextcloud 32.0.5 through Caddy TLS/Toxiproxy. It covered initial sync, update, file-to-directory replacement, rename, deletion holds/empty listings, SIGTERM after an 8-MiB checkpoint, 32-MiB restart/resume, and status. Cleanup removed all generated stack, volume, lock, credential and CA resources. |
| Standard checks | `make check` passed: golangci-lint v2.15.0 (0 issues), `go vet ./...`, and `go test -race ./...`. `sh -n scripts/integration.sh` and `git diff --check` passed. |

The 4.3 multi-hour slow-transfer soak remains explicitly waived by the user; no
soak result is claimed. Full 4-TiB I/O, target-filesystem crash/power-loss,
minimum-profile production resource and actual-device checks remain Stage 6
acceptance, not Stage 4 gate evidence. All mapped production requirements and
operational cases remain pending.

## Handoff

- **Selected step/status:** 4.6, passed; Stage 4 local cumulative gate passed.
- **Scope delivered:** primary guarded engine wiring and CLI result/status paths;
  schema-v5 encrypted coverage and migration; removed PoC bypasses; focused
  regression, integration, user and architecture documentation.
- **Contracts/decisions:** see [Contracts and recovery](#contracts-and-recovery).
  Only the journaled publisher mutates mirror contents. Excluded work and future
  deletion holds remain durable and visible; status never upgrades missing audit
  coverage to current.
- **Validation:** `make check`; `./scripts/integration.sh stage-4.4`;
  `./scripts/integration.sh stage-4.6`;
  `NCSYNC_LARGE_TRANSFER=1 go test ./internal/transfer -run '^TestRealFourGiBTransferResumeAndReplacement$' -count=1 -timeout=15m`;
  `sh -n scripts/integration.sh`; and `git diff --check` passed. Host: Go 1.27.4,
  darwin/arm64; linter v2.15.0. Docker integration: Docker Engine 27.5.1,
  linux/aarch64; disposable Nextcloud 32.0.5 (notify_push 1.4.2 for step 4.4).
- **Remaining/blocker:** no remaining Stage 4 local checkpoint. Production
  acceptance, target devices/filesystems, power-loss semantics, content auditing
  and the waived 4.3 soak are not claimed as passed.
- **Recovery/compatibility:** schemas v1–v4 migrate side-by-side to v5. Interrupted
  file replacement/deletion resumes through publisher intent replay; transfer
  checkpoints remain source/path/strong-version/prefix bound. No PoC-state
  adoption or rollback writer is supported on the new volume.
- **Next invocation:** **5.1**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
