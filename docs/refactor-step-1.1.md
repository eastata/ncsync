# Step 1.1 — Baseline, tooling and handoff

Selected step: **1.1**. Session date: 2026-12-02. No predecessor.
Scope: [stage card 1.1](refactor-stage-1.md#11--baseline-tooling-and-handoff-record).

## Environment and initial tree

- Go: `go version go1.27.4 darwin/arm64`; `.go-version` and `go.mod` both pin
  `1.27.4`. Host `GOTOOLCHAIN` initially `auto`; Make exports `go1.27.4`.
- Linter: `golangci-lint` 2.15.0, built with go1.27.4; installed binary reports
  unknown build date/revision and module sum
  `h1:w94zf8HAYI7hm3164kwKsvZRuqXvY+YxeFoTbu1OLg8=`.
  Reproducible invocation uses the versioned Go module via `make lint`.
- Baseline tree already contained modified `AGENTS.md`, `docs/README.md`,
  `docs/architecture.md`, `docs/hardware.md`, `docs/requirements.md`,
  `docs/vocabulary.md`, and untracked operational/proposal/plan/stage documents.
  Those are pre-existing work. Only affected architecture, index/progress links
  and plan status/baseline text are updated within those files by this step.
- No production account, `.env`, mirror data or persistent state was read or used.

## Baseline results (before changes)

| Command | Result | Scope |
| --- | --- | --- |
| `golangci-lint run ./...` | **failed**, exit 1: 36 reported findings (30 errcheck, 6 staticcheck) | No checked-in config; default reporting caps hide additional instances. This is the reported count, not a complete count of faulty sites. |
| `go vet ./...` | **passed**, exit 0 | darwin/arm64 |
| `go test -race ./...` | **passed**, exit 0, all six packages cached | Existing PoC tests; no new execution implied by cached output. |

The lint findings include unchecked state/file closes, HTTP body closes, fixture
writes, temporary-file removal and `WalkDir`, plus redundant declarations,
boolean conditions, a switch simplification and one unused hash assignment.
The checked-in configuration removes reporting caps and exclusion presets, exposing
additional existing instances during remediation. No linter is broadly suppressed.

## Test inventory

`go test -list . ./...` confirms **45 baseline top-level tests**, in ten files
and six packages. Table-driven subtests and the sequential sync scenario are not
counted as separate top-level tests. No benchmarks/examples or real-Nextcloud
test harness exist in this baseline.

| Package / files | Baseline tests | Inspected coverage and limits |
| --- | --- | --- |
| `cmd/ncsync/loop_test.go` | 6 | Pass serialization, event coalescing, failed-pass delay, off/auto/required push, fallback and optional healthy reconciliation. Asserts current polling suppression, not the future independent-discovery contract. |
| `cmd/ncsync/push_integration_test.go` | 1 | Real scheduler/syncer/DAV client against **mock HTTP/WebSocket** endpoints: push hints, heartbeat while a pass blocks, disconnect/reconnect catch-up. The name `TestPushAndRealSyncerIntegration` does not mean real Nextcloud. |
| `internal/config/config_test.go` | 4 | Resume thresholds, push/reconcile/poll parsing, config description/password redaction. Not a production schema/secret-file contract. |
| `internal/dav/download_test.go` | 9 | Strong etags, request/range headers, 412/416, invalid metadata, raw/normalized listing etags, credential/query-free root identity. A 5 GiB **header offset** test transfers no 4 GiB file. |
| `internal/push/discovery_test.go` | 8 | OCS responses, endpoint validation, redirects, size/time limits, TLS opt-in, redaction and effective ports. |
| `internal/push/listener_test.go` | 8 | Auth, hints/ping, rejected-frame secrecy, cancellation/timeouts, liveness reconnect, TLS opt-in, endpoint rediscovery. |
| `internal/state/store_test.go` | 2 | Persistence/delete/reopen, valid JSON without final newline, same-state-path locking. No failed fsync/write injection, crash-safe compaction or filesystem publication replay. File is tracked but the unanchored `state/` ignore pattern hides it from some search tools; direct reads and Go discovery include it. |
| `internal/syncer/syncer_test.go` | 2 | Mock DAV initial/unchanged/deep-change passes, Unicode sample, immediate deletion, E2EE skip, failed GET retry, local missing-file repair when listed, temp cleanup and bad password. No complete-listing/deletion-confirmation proof. |
| `internal/syncer/partial_test.go` | 3 | Uncommitted-tail truncation, prefix validation, path-based scope, future-manifest preservation and scoped cleanup. Not volume identity. |
| `internal/syncer/resume_test.go` | 2 | Deliberate truncated transfer; ignored-Range restart; session recreation/checkpoint resume and preservation of prior complete regular file. Payloads are 1/3 MiB, not full-envelope capacity evidence. |

This step adds `TestCloseReportsErrorsAndReleasesLock` (state/lock subtests), for
**46** top-level tests after changes. It forces returned closed-file errors and
checks lock release/reopen; it does not model lost/reordered unsynced writes or
power loss. All ordinary tests use isolated fixtures and need no external service.

## Changes and contracts

- `.golangci.yml`: v2 schema, explicit default linter set (`errcheck`, `govet`,
  `ineffassign`, `staticcheck`, `unused`); no exclusion presets or finding caps.
- `Makefile`: `make check` runs lint/vet/race; individual targets available.
  Go 1.27.4 and golangci-lint v2.15.0 are pinned. Toolchain checks reject drift
  between Make, `.go-version` and `go.mod`; a preinstalled Go launcher and network
  access/module cache are required for initial tool downloads. Linter dependencies
  stay outside the application module; `go.mod`/`go.sum` remain unchanged.
- State open/compaction failure paths preserve both the primary and close error
  with standard-library `errors.Join`; `Close` also reports lock close errors.
  `run` logs a failed state close and returns exit code 1. No state format changed.
- HTTP read-only/discarded body close failures and test-peer socket closes are
  explicitly ignored with local reasons; copy/decode/status validation determines
  the outcome. This is not a suppression of payload/state durability errors.
- Temporary cleanup failures are joined to the original download/rename error.
  Test state closes and torn-tail setup writes are checked; `WalkDir` errors fail
  the temp-cleanup assertion. Mock response writes explicitly allow cancellation;
  the receiving client assertions validate fixture delivery.
- Staticcheck cleanups preserve control flow and validation conditions. No new
  production dependency, package, framework or custom algorithm was introduced.
- README corrects worker-pool, crash-safety, unconditional verification and
  unmeasured memory/capacity claims; adds the check command and state-close outcome.
  `.env.example`, Compose and Dockerfile were reviewed: no 1.1 setting/image change
  is needed. Docker dependency copying/stack replacement remain owned by 1.3.
  The as-is architecture now distinguishes checked shutdown errors from still
  ignored background flush errors.
- [Evidence map](refactor-evidence.md): 35 requirements and 64 operational cases,
  all pending with owners, checks and environment classes.

## Post-change validation

All results below are on Go 1.27.4, darwin/arm64, on 2026-12-02.

| Command / review | Result | Evidence scope |
| --- | --- | --- |
| `make check` | **passed**, exit 0; versioned linter reports **0 issues**, vet/race pass; repeated after documentation updates | Exercises pinned linter invocation and Go-version agreement; first run executed changed packages, later runs reused the cache. |
| `golangci-lint run ./...` | **passed**, exit 0, **0 issues** | Installed 2.15.0, checked-in config; independent standard invocation. |
| `golangci-lint config verify` | **passed**, exit 0 | Checked-in configuration is valid for 2.15.0. |
| `go vet ./...` | **passed**, exit 0 | Six packages. |
| `go test -race ./...` | **passed**, exit 0 | Six packages; repeated direct run reused the successful post-change cache. |
| `go test -race -count=1 ./...` | **passed**, exit 0, all six packages freshly executed | Confirms the complete local suite independently of baseline/post-change test caching. |
| `git diff --check` | **passed**, exit 0 | No whitespace errors in tracked changes. |
| Requirement/case set comparisons below | **passed**, both exit 0 with no differences | Every authoritative ID appears exactly once in the map: 35 requirements and 64 cases. |
| Documentation/source review | **passed** | README, examples/build inputs, as-is architecture, test inventory and ownership map reviewed against selected-step source and plan. All 99 production results are pending; all 26 execution-step IDs are represented in progress. |

Reproducible map membership checks (sorting preserves duplicates, so an extra or
duplicated mapped ID also fails the comparison):

```sh
diff -u <(rg --no-filename --only-matching --replace '$1' '^\- \*\*((?:CAP|REC|DATA|DEL|RES|CFG|OBS)[0-9]+):\*\*' docs/requirements.md | sort) <(rg --no-filename --only-matching --replace '$1' '^\| ((?:CAP|REC|DATA|DEL|RES|CFG|OBS)[0-9]+) \|' docs/refactor-evidence.md | sort)
diff -u <(rg --no-filename --only-matching --replace '$1' '^\| ([HSNRFPCO][0-9]{2}) \|' docs/operational-review.md | sort) <(rg --no-filename --only-matching --replace '$1' '^\| ([HSNRFPCO][0-9]{2}) \|' docs/refactor-evidence.md | sort)
```

These documentation checks require ripgrep and a shell with process substitution
(zsh/bash); ordinary `make check` needs neither ripgrep nor those shell features.
An intermediate `make lint` / `golangci-lint run ./...` failed with four remaining
errcheck findings (three mock response writes and a push-discovery body close);
these were corrected before the passing results above.

Validation is limited to local deterministic/macOS tooling and mock-service tests.
No Docker/real Nextcloud, Linux runtime, power-loss, actual-device or full-volume
acceptance check was run or is required to pass the 1.1 local gate; those evidence
classes remain pending with named owners in the map.

## Remaining work by owner

- **1.2:** store/filesystem/configuration/persistence/budget decisions and bounded
  metadata experiment; no such production decisions are claimed by 1.1.
- **1.3:** isolated real Nextcloud stack and Dockerfile dependency resolution.
- **2.5 / 3.1 / 3.3:** persistent error/status handling, background state durability
  failures, bounded repository and journaled mutation. Checking shutdown errors is
  not the functional redesign needed for these contracts.
- **4.1 / 4.2 / 4.5:** complete listings, bounded traversal and deletion/parent
  completion correctness. Current immediate-deletion/etag semantics are retained.
- **6.3 / 6.4:** Linux, actual-device and full-envelope capacity/recovery evidence.

## Handoff

Selected step: **1.1**; status: **passed**.

- Scope delivered: pinned check tooling, scoped lint fixes, focused close-error
  regression, corrected README/as-is claims, test inventory and complete evidence map.
- Contracts/decisions: see above; runtime/persistent formats remain PoC, except
  shutdown state errors now produce a logged failure and nonzero exit.
- Validation: separate baseline and post-change commands/results above; pinned
  lint/vet/race and config/map reviews pass. Evidence paths: this record,
  `refactor-evidence.md`, `refactor-progress.md`. Go 1.27.4, golangci-lint 2.15.0,
  darwin/arm64. No production acceptance result is inferred.
- Remaining/blocker: no unfinished 1.1 checkpoint or known blocker. Stage 1 remains
  open for the separately invoked 1.2/1.3 gates.
- Recovery/compatibility: no format migration, no data/state adoption or dual writes.
  Existing deployment can read the unchanged format; rollback loses improved error
  reporting and must not be described as crash-safe. No real mirror was exercised.
- Next invocation: **1.2**, only when explicitly invoked by the user in a new session.
- **STOP: no further step executed in this session.**
