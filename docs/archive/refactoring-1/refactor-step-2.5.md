# Step 2.5 — Status and bounded diagnostics

Selected step: **2.5**; status: **passed local gate**. The [2.4 handoff](refactor-step-2.4.md)
and 2.1–2.3 handoffs were reviewed. The Stage 2 cumulative gate is **passed locally**;
all production acceptance and actual-device evidence remains pending.

## Scope delivered

- Added `internal/diagnostics/` with a local snapshot store, finite status/worker
  enums, separate liveness/readiness/progress/coverage, fixed watchdog signals,
  and logging counters included in snapshots. The store has no network or durable
  state dependency. Unstarted future workers remain `not_started`; coverage starts
  `pending`.
- Added a structured JSON `slog.Handler`: 32 fixed component/level aggregation
  buckets, repeated-failure coalescing and hourly summaries, recovery events,
  common credential and URL redaction, a 2-KiB message cap, and an encoded-byte
  token budget of 1 KiB/minute with a 16-KiB burst. A reserved share of the same
  budget is available to recovery summaries.
- Sink writes run in a separate goroutine behind a 64-KiB byte-capped queue.
  Queue loss, suppression, encoded bytes and sink errors are available through
  status. Optional debug capture expires within 15 minutes and is capped at 4 MiB.
- Installed the bounded logger as the command's default `slog` sink and updated
  the as-is [architecture](../../architecture.md). The `status` command remains
  explicitly unavailable while no runtime supplies work state.
- Reviewed the root README and examples; user-facing command behavior did not
  change.

## Contracts and decisions

- Snapshot version 1 reports independent health dimensions and bounded counters;
  it does not infer synchronization progress or current coverage. Worker liveness
  becomes `stalled` only for an explicitly running worker with a heartbeat older
  than two minutes. Callers must report external blocking as `waiting_external`,
  which is never promoted to a deadlock signal.
- Component names and event fields are allowlisted. Unknown components collapse
  to `other`; arbitrary error, path, URL, account and secret attributes are not
  emitted as aggregation keys. URL userinfo/query/fragment and common credential
  assignments are redacted before encoding and message truncation.
- The async writer never holds the status or worker lock. Its own accounting lock
  is released before calling the sink. `Close` waits only until the caller's
  context expires; a blocked sink cannot delay status or work submission.
- These are process-local primitives, not persisted status. Their counters and
  debug capture reset on restart. Host retention, supervisor restart budgets and
  actual production sink behavior remain deployment evidence.

## Validation

Environment: Go 1.27.4, darwin/arm64; golangci-lint 2.15.0.

| Command / check | Result |
| --- | --- |
| `go test ./internal/diagnostics ./cmd/ncsync -count=1 -timeout=90s` | Passed. |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed across all packages. |
| `git diff --check` | Passed. |

Focused fixtures advanced fake time through three days of repeated failures,
hourly summaries and flapping recovery with high-cardinality component inputs;
they checked the encoded-byte budget and suppression. A blocked sink exercised
nonblocking log submission, local snapshots and queue-drop counters. Other checks
covered URL/credential redaction, message/debug bounds and expiry, sink failure,
separate health dimensions, absent workers, stale internal heartbeats and external
waits. These are deterministic local fixtures, not wall-clock outage, supervisor,
retention, real-Nextcloud, Linux-device, filesystem or power-loss acceptance.

## Stage 2 cumulative local gate

- **Guard-before-state and volume identity/overlap:** the 2.2 handoff records
  identity validation before private creation and LinuxKit/tmpfs checks for
  wrong/absent/detached/restored mounts, symlink races, bind aliases and exclusive
  writers. This is not actual-device or target-filesystem acceptance.
- **Bounded shared resources:** the 2.4 handoff records derived budgets, shared
  request/socket permits, rate limits and cancellation/release tests.
- **Dependency recovery:** the 2.3 handoff records classified recovery, credential
  refresh, secure TLS behavior and fixture coverage for network/DNS/dependency
  recovery. Deployment/supervisor evidence remains open.
- **Truthful status and bounded diagnostics:** this handoff records local pending
  coverage, nonblocking snapshots, bounded logging/debug and fake-time evidence.

The Stage 2 cumulative local gate passes based on those step handoffs and their
local evidence. Current-tree revalidation for this gate:

| Command / check | Result |
| --- | --- |
| `make lint` | Passed, 0 issues; pinned golangci-lint v2.15.0. |
| `make vet` | Passed. |
| `make test` | Passed across all packages with the race detector. |
| `git diff --check` | Passed. |
| Docker LinuxKit `go vet ./...` and `go test -race ./...` with `NCSYNC_TEST_DISPOSABLE=1` and `NCSYNC_TEST_VOLUME_ROOT=/tmp/ncsync-volume` | Passed on Go 1.27.4, linux/aarch64, kernel 6.12.5-linuxkit. The test volume was a disposable 64 MiB tmpfs mounted inside an isolated container with `CAP_SYS_ADMIN`; the volume enrollment integration ran with the full package suite. |

Host checks ran on Go 1.27.4, darwin/arm64. The [evidence
map](refactor-evidence.md) remains pending for all production acceptance
requirements and operational cases; this local gate does not change those
results. LinuxKit/tmpfs evidence does not establish target-filesystem, actual
device, supervisor-retention or power-loss acceptance.

## Handoff

- **Selected step/status:** 2.5, passed local gate; Stage 2 cumulative local gate
  passed.
- **Scope delivered:** `internal/diagnostics/status.go` and `logging.go` with
  focused tests; bounded default logger setup in `cmd/ncsync/main.go`; architecture,
  progress and plan status updates.
- **Contracts/decisions:** see the contracts above; no persistent status, debug or
  log format was introduced.
- **Validation:** the step's commands passed on Go 1.27.4, darwin/arm64,
  golangci-lint 2.15.0. The cumulative gate was rerun against the current tree,
  including Docker LinuxKit mounted-volume tests; details are recorded above. No
  production or actual-device result is claimed.
- **Remaining/blocker:** CLI runtime and work-source integration, human/JSON status
  command output, host log retention/rotation, supervisor crash-loop control, and
  deployment/device acceptance remain pending under their mapped owners. This
  session did not wire the existing sync mutation path into the new status model.
- **Recovery/compatibility:** no mirror, volume, state index or secret file was
  read or modified; no persistent format changed. Status, counters and debug data
  are memory-only and reset on restart.
- **Next invocation:** **3.1**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
