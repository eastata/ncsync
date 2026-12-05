# Step 2.3 — Controller and dependency recovery

Selected step: **2.3**; status: **passed local gate**. Date: 2026-12-02. The
predecessor's [Step 2.2 handoff](refactor-step-2.2.md) was reviewed. This completes
the isolated Step 2.3 deliverable only; Stage 2's cumulative gate and all
production requirement/operational-case evidence remain open.

## Scope delivered

- Extended `cmd/ncsync/loop.go` into an explicit serial controller loop with
  `starting`, `recovering`, `syncing`, `idle`, `waiting`, and `blocked` states;
  cancellation, dependency, per-item and fatal outcome classification; an
  independently scheduled dependency probe; and a once-only stop-admission hook.
- Added `internal/controller` retry and recovery contracts. Ordinary retries use
  exponential backoff with jitter from 1 second to a 5-minute cap. `Retry-After`
  seconds and HTTP dates are honored beyond that cap. Retry timers are monotonic;
  restored local wall-clock deadlines use a minimum delay when expired and a
  bounded probe delay if a backward clock jump makes the deadline implausibly far
  away. Server-directed deadlines retain their full delay.
- Changed DAV to make one request per controller attempt, expose `Retry-After`,
  refresh the password source for each request, redact network URLs while retaining
  the underlying error identity, and close idle connections after transport errors.
- Changed push discovery/reconnect to use the same retry rules, preserve long
  `Retry-After` values, reload credentials before each discovery/reconnect, close
  owned discovery transports, and continue waiting on authentication failures.
- Added `config.ReadSecretFile`: each read is bounded to 64 KiB and requires a
  private regular file. Secret values are not included in its errors.
- Updated the as-is [architecture](../../architecture.md). The controller remains
  disconnected from the CLI; `serve`, `sync-once` and `status` remain unavailable.

## Contracts and recovery behavior

- The controller serializes sync passes and coalesces push hints. A failed pass
  defers queued hints until the scheduled retry, preventing event-driven retry
  storms. Unknown errors default to recoverable dependencies; callers explicitly
  mark item and fatal outcomes. Fatal state is retained while bounded probes and
  retries continue, then clears after successful recovery.
- Dependency refresh/probe work has a 15-second context timeout and is independently
  scheduled no more than 5 minutes apart. Required push waits for authenticated
  reconnect and does not turn its probe ticks into sync polling. Cancellation stops
  admission once and reaches current work through its context.
- HTTP/DAV attempts do not contain their own retry loops. Their errors preserve a
  retry delay for the controller. Standard `net.Dialer`/`http.Transport` behavior
  resolves names on new connections and provides dual-stack fallback; stale idle
  DAV connections are closed after network errors. Push reconnects rediscover the
  endpoint and create a new WebSocket connection.
- `ReadSecretFile` can be called from the scheduler's refresh callback and the
  listener's reconnect callback. Credential rotation changes authentication only;
  source/account/volume identity is not rebound.
- `RestoreDelay` is a helper only. Durable retry-deadline storage/replay is not
  connected because the new repository belongs to Step 3.1. Retry-After remains
  uncapped in the live controller; callers must preserve its server-directed
  classification if/when deadlines are persisted.

## Focused validation

Focused tests cover secret-file replacement/permissions/size, DAV auth rotation,
single-attempt `Retry-After`, URL-credential redaction and a fresh dial after
simulated name/address correction; controller backoff/cap/date parsing/outcome and
deadline behavior; scheduler authentication recovery, independent storage probes,
fatal-to-corrected recovery, bounded hint retries and shutdown; push credential
rotation/reconnect, endpoint rediscovery and TLS behavior. The standard-Dialer
IPv6-to-IPv4 loopback test uses a deterministic local DNS fixture that returns an
unserved IPv6 address followed by IPv4.

Local validation environment: Go 1.27.4, darwin/arm64, golangci-lint 2.15.0.
Final command results are recorded below.

| Command / check | Result |
| --- | --- |
| `gofmt -w` on changed Go files | Passed. |
| `go test ./cmd/ncsync ./internal/config ./internal/controller ./internal/dav ./internal/push -count=1 -timeout=60s` | Passed. |
| `go test -v ./internal/dav -run TestStandardDialerFallsBackFromFailedIPv6Address -count=1` | Passed with deterministic local DNS; IPv6 connection failure fell back to IPv4 loopback. |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed across all packages. |
| `git diff --check` | Passed. |

No real Nextcloud, Linux target, physical device, mounted production filesystem,
power-loss, or actual supervisor restart test was run. The controller and network
fixtures are isolated; all mapped REC1–3 and operational-review acceptance remains
pending under its owners. Step 2.3's related cases are H02/H04/H05/H08, S01–S03,
N01–N03/N05–N06, F04/F07, P07–P08, C01–C02/C05–C07 and O02/O04–O05; see the
[evidence map](refactor-evidence.md) for assigned owners, checks and environments.
The root README and `.env.example` were reviewed; user commands/configuration are
unchanged, so neither needed edits.

## Handoff

- **Selected step/status:** 2.3, passed local gate.
- **Scope delivered:** controller lifecycle/retry behavior in `cmd/ncsync/loop.go`
  and `internal/controller/`; retry, credential and transport changes in
  `internal/dav/`, `internal/push/` and `internal/config/`; focused tests and the
  as-is architecture update.
- **Contracts/decisions:** one retry strategy for controller-owned requests and
  passes; one DAV attempt per retry; 1-second–5-minute jittered ordinary backoff;
  longer server Retry-After preserved; independent probes at most five minutes
  apart with 15-second timeout; secret files refreshed without changing identity.
- **Validation:** see the final command table above. Evidence is host darwin/arm64
  fixture/unit coverage, not production deployment evidence.
- **Remaining/blocker:** no remaining local Step 2.3 checkpoint. The durable
  repository/deadline consumer, guarded CLI connection and cumulative Stage 2 gate
  remain with their later owners. Production Linux/device, real Nextcloud, IPv6/DNS
  deployment, crash/restart and supervisor retention evidence remains pending.
- **Recovery/compatibility:** no on-disk state, mirror content, or config schema was
  modified. DAV now surfaces retryable dependency responses to its controller
  rather than retrying internally. The old sync path remains disconnected from the
  CLI; no migration or format compatibility action is required.
- **Next invocation:** **2.4**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
