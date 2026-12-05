# Refactoring 2 — Step 2.1 handoff

Refactoring: **2**; selected ID: **2.1**; status: **passed** (2026-12-03).

## Delivered

- `internal/config/generation.go`: schema-2 storage settings, explicit mode type,
  strict JSON and environment loading, precedence, mode-specific identity checks
  and existing-directory root validation. Schema 1, legacy `volume` JSON and
  `NC_VOLUME_*` overrides remain rejected. Existing source, policy and resource
  settings retain their behavior.
- `cmd/ncsync/cli.go`, `internal/volume/`: directory mode can pass config-only
  `check`, while readiness, runtime commands, enrollment and status endpoint
  addressing fail explicitly without reaching the dedicated-volume guard.
- Updated configuration builders in the focused and opt-in integration tests to
  schema 2 and dedicated storage. Updated `.env.example`, the root README,
  `docs/architecture.md` and `docs/requirements.md` to distinguish implemented
  validation from the still-gated directory runtime. Reviewed user examples for
  impact; no unrelated behavior was advertised.

## Exported contracts

- `config.StorageMode` is a string type with `StorageModeDedicated` (`dedicated`)
  and `StorageModeDirectory` (`directory`). `config.StorageSettings` contains
  `Mode`, `Root` and `MountIdentity`; `Generation.Storage()` returns the validated
  immutable-by-interface settings value.
- Schema 2 requires explicit `storage.mode` and `storage.root`. Root must be an
  existing absolute directory other than `/`; validation only stats it and never
  creates it. Dedicated requires a nonempty `storage.mount_identity`; directory
  rejects the field even if its configured value is empty. No mode defaults or
  downgrade are permitted.
- Precedence remains built-in defaults → strict JSON → snapshotted explicit
  environment. Environment-only settings work. Storage environment names are
  `NC_STORAGE_MODE`, `NC_STORAGE_ROOT` and `NC_STORAGE_MOUNT_IDENTITY`. Old
  schema, key and environment names fail with secret-free errors.
- `Generation.Volume()` is a compatibility adapter used by the existing
  dedicated-only guard. `volume.ErrUnsupportedMode` protects public guard/status
  entry points; directory storage has no runtime session, enrollment, identity
  proof or mutation support from this step.
- No persistent descriptor, repository or runtime data format changed. Existing
  developer data was not accessed or migrated.

## Checks and evidence

Environment: macOS `darwin/arm64`, Go **1.27.4**, golangci-lint **2.15.0**.

| Check | Result |
| --- | --- |
| `go test ./internal/config ./cmd/ncsync ./internal/volume` | Passed. |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. The first invocation exceeded its 120-second tool timeout while `internal/state` was running; the retry with a 300-second timeout completed successfully (state package 169.153 s). |
| `GOOS=linux GOARCH=arm64 go test -exec=/usr/bin/true ./internal/config ./internal/volume ./cmd/ncsync` | Passed as Linux/arm64 cross-compilation only; `/usr/bin/true` intentionally prevents execution of foreign-architecture test binaries. |
| `git diff --check` | Passed. |

The focused tests cover schema/version and legacy-key rejection, mode/identity
conflicts, environment precedence and environment-only use, secret-free errors,
storage-root validation, and the directory-mode check-only/runtime gate. The
opt-in integration tests were updated but not run; no Linux runtime, Docker,
real-Nextcloud, device or power-loss evidence is claimed or required by this card.

## Remaining / checkpoint

No same-ID checkpoint remains. Directory-mode confinement, sessions, enrollment,
identity and runtime cutover remain future work and were not absorbed by 2.1.

## Persistence / recovery

No persistent runtime data format changed and no migration or volume operation
was performed. Configurations now require schema 2; legacy schema 1 and
`volume`/`NC_VOLUME_*` names are intentionally rejected. Directory mode remains
fail-closed at every runtime/enrollment entry point.

## Next invocation

Next eligible ID is **2.2**, which the user must explicitly invoke. No successor
was executed.

Orchestration round: **1**

Round progress: Implemented schema-2 storage validation and the dedicated-only
runtime boundary; focused tests, lint, vet, race, Linux/arm64 cross-compilation
and diff checks completed.

Next round: **none** — the selected step passed and no same-ID action remains.

### Orchestration history

- Round 1: schema-2 configuration and directory runtime gate delivered; focused
  and common gates passed; checkpoint none; outcome **passed**.

**STOP: no other ID executed.**
