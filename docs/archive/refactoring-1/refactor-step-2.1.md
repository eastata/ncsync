# Step 2.1 — Configuration generations and explicit commands

Selected step: **2.1**; status: **passed**. Date: 2026-12-02. This passes the
step's local gate only; it does not pass production requirements, the stage-2
cumulative gate or any device acceptance.

## Scope delivered

- Added a typed, immutable-by-interface configuration generation with schema-v1
  JSON loading, exact unknown-key rejection, duplicate-key rejection, a 1 MiB
  input limit, defaults → file → explicit environment precedence and validation
  before command work.
- Added source, secret-file reference, volume identity, deletion-policy and
  memory-budget settings. HTTPS and URL secret restrictions, absolute local paths,
  relative remote roots, required expected identity, empty overrides, unsupported
  versions and memory ranges are validated. Config errors do not include supplied
  credentials or URL userinfo/query values.
- Derived the initial memory profile from the configured total budget:
  `GoMemoryLimit = B - max(176 MiB, B/4)` and `SQLite cache target = B/64`.
  Results are 80/4 MiB at 256 MiB, 768/16 MiB at 1 GiB and 1536/32 MiB at 2 GiB.
  An optional explicit Go limit may be lower but cannot exceed the derived value.
  These are planning targets; the Go limit is not RSS or container enforcement.
- Replaced implicit startup with `serve`, `sync-once`, `status`, `check` and
  `enroll` dispatch. `check` is read-only and validates configuration; optional
  `check --readiness` and commands whose guarded runtime dependencies are not yet
  connected report unavailable with exit 3. Invalid/unsafe config and usage return
  2; unexpected output errors return 1. `NC_ONCE`, plaintext `NC_APP_PASSWORD`,
  unknown `NC_*` names and empty explicit overrides are rejected.
- Disconnected the former PoC runtime entry point from the executable. The old
  engine/config packages and their regression tests remain in the tree but no
  current CLI command invokes them. Updated README, `.env.example`, the as-is
  architecture and integration instructions. Added an early guard to the old
  integration smoke runner so it exits before touching the test stack while the
  guarded engine is unavailable.

## Contracts and decisions

The config schema uses `schema_version: 1` with `source.{url,account,root,secret_file}`,
`volume.{root,identity}`, `policy.delete_remote` and
`resources.{memory_budget,go_memory_limit}`.
Memory budgets accept decimal byte counts or explicit `B`, `KiB`, `MiB`, and
`GiB` suffixes. Supported environment overrides are `NC_URL`, `NC_ACCOUNT`,
`NC_REMOTE_ROOT`, `NC_SECRET_FILE`, `NC_VOLUME_ROOT`, `NC_VOLUME_IDENTITY`,
`NC_DELETE_REMOTE`, `NC_MEMORY_BUDGET` and `NC_GO_MEMORY_LIMIT`. The explicit Go
limit is checked against the profile derived from the effective total budget. The
secret is referenced only by path; it is never part of a generation. Source/root
and volume identity do not authorize mutation until step 2.2 proves the actual
mounted volume.

`check` does not read/create the secret, open the volume, enroll, create state or
claim runtime readiness. The old one-shot environment variable cannot select
`serve` behavior. Commands requiring volume guard, status, controller, storage or
replacement synchronization return an explicit unavailable result instead of
calling the old writer. These decisions implement the configuration/command
contracts in [step 1.2](refactor-step-1.2.md#interfaces-and-configuration) and
the scope of [stage step 2.1](refactor-stage-2.md#21--configuration-and-explicit-commands).

## Validation and evidence

Environment: Go 1.27.4, darwin/arm64; golangci-lint 2.15.0.

| Command / check | Result |
| --- | --- |
| `go test ./internal/config ./cmd/ncsync` | Passed. Covers precedence, strict/duplicate JSON, invalid ranges and cross-field Go-limit/budget constraints, unknown/empty/duplicate overrides, legacy secret/one-shot rejection, redaction, read-only check, command availability and exit modes, and 256 MiB/1 GiB/2 GiB profile derivation. |
| `go run ./cmd/ncsync help` | Passed; lists explicit commands. |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed across all packages. |
| `git diff --check` | Passed. |
| `sh -n scripts/integration.sh` | Passed. |
| `scripts/integration.sh smoke` | Returned the expected paused exit code 3 before any Docker or volume operations. The real-Nextcloud smoke was not run. |

No production acceptance item or operational-review case is marked passed by these
local checks. See the [evidence map](refactor-evidence.md) for their assigned
owners and required environments.

## Handoff

- **Selected step/status:** 2.1, passed local gate.
- **Scope delivered:** `internal/config/generation.go` and focused tests,
  `cmd/ncsync/cli.go` and tests, explicit command entry point, updated environment
  example, integration runner guard, user/config/architecture/integration docs and
  progress record.
- **Remaining/blocker:** no local 2.1 checkpoint remains. Actual identity proof,
  locking and confinement are step 2.2; runtime recovery, resource admission and
  status/logging remain assigned to later steps. The stage-2 cumulative gate stays
  open. The real-Nextcloud mirror smoke remains paused until its guarded engine
  entry point is restored.
- **Recovery/compatibility:** no mirror, state, enrollment or secret contents were
  read or changed; no new persistent format was written. The new CLI intentionally
  rejects the old implicit invocation and legacy environment settings. An old
  deployment binary remains separate from the new command path; do not use it to
  write a volume after that volume adopts future formats.
- **Next invocation:** **2.2**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
