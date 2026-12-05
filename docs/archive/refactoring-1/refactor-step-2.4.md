# Step 2.4 — Shared resource admission

Selected step: **2.4**; status: **passed local gate**. Date: 2026-12-02. The
[2.3 handoff](refactor-step-2.3.md) was reviewed. This completes only this step;
Stage 2's cumulative gate and all production acceptance evidence remain open.

## Scope delivered

- Added `internal/resource/` with allocation detection, a derived effective
  `Plan`, weighted cancellable permits for workers, queues, descriptors, memory,
  aggregate staging bytes/inodes, HTTP requests and TCP sockets, and a shared
  cancellable rate limiter using `golang.org/x/time/rate`.
- Added optional config-v1 fields and `NC_*` overrides for CPU quota, worker,
  HTTP-request and TCP-connection ceilings, aggregate network bandwidth, and an
  audit bandwidth sub-limit. Existing memory and explicit Go-limit settings feed
  the planner through `Generation.ResourceRequest()`.
- Integrated optional admission into DAV and push. HTTP/2 request permits remain
  held through response-body close; socket/descriptor permits cover connecting,
  active and idle connections and release on close or failed dial. OCS redirects,
  WebSocket handshakes, DAV bodies and push messages share the same admission
  object. One-socket plans disable push; otherwise one control request slot is
  reserved when the effective request ceiling permits it.
- Added tests for minimum/default and larger allocation scaling, explicit
  ceilings, hard-memory clamping, one-socket behavior, control capacity, bounded
  reservations, dial cancellation/failure/release, concurrent dial candidates,
  HTTP/2 stream counting, aggregate/audit rate limits, and throttling outside
  peer-idle timeouts.
- Updated the as-is [architecture](../../architecture.md), [production resource
  contract](production-architecture.md), root README and `.env.example`.

## Contracts and decisions

- `resource.Detect()` reads Linux cgroup-v1/v2 CPU and memory limits (including
  ancestors) and `RLIMIT_NOFILE`; Darwin uses available CPU and descriptor data.
  An unavailable CPU quota falls back to `runtime.NumCPU`; absent descriptor data
  uses a conservative planning fallback. Effective budget is the lower of the
  configured memory budget and detected hard limit; below 256 MiB is rejected.
- The Go soft-limit profile is `B - max(176 MiB, B/4)`; cache target is `B/64`.
  Initial class ceilings are `ceil(2*C)` download and `ceil(C)` listing slots;
  their combined active-worker gate is bounded by a coarse 8-MiB-per-worker
  memory allowance and any configured worker ceiling. `cpu_limit` guides this
  derivation but is not a CPU-time throttle. Request and socket ceilings are
  further clamped by explicit settings
  and descriptor availability (32 descriptors remain reserved).
- A one-socket limit serializes HTTP requests and disables optional push. With
  more than one request slot, one remains for OCS/push control; DAV requests use
  the data slots. The shared dial path disables speculative Happy-Eyeballs races
  so every connection attempt has a socket/descriptor reservation, while
  sequential address fallback remains enabled. HTTP/2 streams each consume one
  request permit.
- The aggregate rate is unlimited by default and has a maximum 1-MiB burst when
  enabled. HTTP readers split that burst across request slots while reserving
  64 KiB for one bounded push message. `audit_bandwidth` adds a second optional bucket and still consumes the
  aggregate bucket. `Admission.Throttled()` records wait time. DAV, OCS and push
  rate waits are cancellable and are excluded from their peer-idle timers.
- Byte/inode permits bound in-flight reservation totals, not actual filesystem
  free space, quota or recovery reserve. Durable storage checks and integration
  belong to 3.2. The planner and transport hooks remain isolated; no admission is
  constructed by the CLI yet. Audit work is not present, so the audit bucket is
  an available future-facing API only.

## Focused and standard validation

Environment: Go 1.27.4, darwin/arm64; golangci-lint 2.15.0.

| Command / check | Result |
| --- | --- |
| `gofmt -w` on changed Go files | Passed. |
| `go test ./internal/resource ./internal/config ./internal/dav ./internal/push -count=1 -timeout=90s` | Passed. |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed across all packages. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...` | Passed cross-build; Linux/arm64 binary was not executed. |
| `git diff --check` | Passed. |

The local fixtures covered HTTP/2 requests, cancellation/release, concurrent
dial attempts, low aggregate/audit rates and idle-timeout separation. No real
Nextcloud, Linux runtime/cgroup fixture, physical device, production filesystem,
power-loss or full-volume performance test ran. CAP2, REC2–3, RES3/5–7, CFG1 and
the mapped operational cases remain pending production evidence in
[`refactor-evidence.md`](refactor-evidence.md); unit/local gate success does not
pass those acceptances.

## Handoff

- **Selected step/status:** 2.4, passed local gate.
- **Scope delivered:** shared budget planner and reservation pools in
  `internal/resource/`; config fields in `internal/config/generation.go`; shared
  transport/accounting hooks in `internal/dav/` and `internal/push/`; focused
  tests and architecture/user configuration updates.
- **Contracts/decisions:** effective memory is host-clamped; CPU-, memory- and
  descriptor-aware concurrency uses coarse formulas above; HTTP/2 requests and
  all managed sockets share permits; optional push is disabled at one socket;
  unlimited-by-default aggregate bandwidth has a 1-MiB burst and audit work can
  apply a subordinate rate cap.
- **Validation:** all commands in the table above passed on Go 1.27.4,
  darwin/arm64, golangci-lint 2.15.0. Linux/arm64 was cross-built only; no
  production or actual-device result is claimed.
- **Remaining/blocker:** no unfinished local 2.4 checkpoint. CLI runtime
  construction/wiring, engine work/queue ownership, status exposure and
  audit-specific scheduling remain with later owners; Step 3.2 owns actual
  filesystem space/inode and durable staging reservations. The cumulative Stage
  2 gate and all mapped production evidence remain open.
- **Recovery/compatibility:** config schema stays at version 1 with additive
  optional resource keys. No on-disk state, mirror contents or credentials
  changed. Added direct dependencies `golang.org/x/sync v0.12.0` and
  `golang.org/x/time v0.12.0`.
- **Next invocation:** **2.5**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
