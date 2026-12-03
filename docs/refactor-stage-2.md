# Stage 2 — Guarded runtime

**Session rule:** run only the selected ID, validate, write the
[overview](refactoring-plan.md) handoff and **stop**. Stage 1's cumulative gate must
be passed before 2.1; subsequent IDs require their predecessor's local gate.

## Context and boundaries

Read the stage 1 contract decisions and relevant config/runtime/volume/status code.
Load proposal configuration/storage-identity/runtime/resource/logging sections only
for their owning ID. Primary requirements: CFG1–3, REC1–3, DATA1–2, OBS1–3,
RES5–7 foundations. Cases: H02/H04/H05/H08, S01–3, N01–3/N05–6, F04/F07,
P07–8, C01–2/C05–7, O02/O04–5. Stage 6 reviews scoped evidence; actual-device
checks are waived and remain unverified.

This stage builds isolated runtime components, not the new repository or sync
engine. Use narrow fakes/fixtures where those dependencies do not yet exist. Do not
wire old mutation code around the guard or pre-implement stage 3/4 to test runtime.

Source entry points: 2.1 uses `internal/config/config.go` and
`cmd/ncsync/main.go`; 2.2 uses the chosen volume boundary and current state/lock
startup call sites; 2.3 uses `cmd/ncsync/loop.go`, DAV and push lifecycle boundaries;
2.4 uses transport/dial/admission call sites; 2.5 uses the selected status boundary
and existing `slog` sinks. Read adjacent tests for the selected area only.

## 2.1 — Configuration and explicit commands

Implement typed immutable config generations and `serve`, `sync-once`, `status`,
`check`, `enroll` command dispatch per agreed contract. Validate defaults → file →
explicit env overrides, unknown keys, units/ranges, secret conflicts and cross-field
budgets before mutation. `check` stays read-only; inherited environment cannot turn
`serve` into one-shot. Commands needing later components report explicit unavailable
behavior until their owning step connects them; do not invent successful status.

**Local validation:** focused precedence/invalid/cross-field/secret-redaction tests;
read-only check/no implicit enrollment; correct mode/exit behavior; supported
256 MiB/default 1 GiB/above-1-GiB profile derivation. Standard checks pass. Update
affected command/config docs; handoff and **stop before 2.2**.

## 2.2 — Volume identity, enrollment and confinement

Implement independent expected-mount proof, source/root binding, exclusive
destination/overlap locking, verified capabilities/root handles and durable
descriptor. Separate `mirror/`/`control/`; credentials are not identity. Identity
validation precedes state/private creation, including first enrollment. Use
no-follow relative access, reject state/mirror overlap, alias writers and unknown
volumes; revoke mutation capability on uncertainty. Revalidate/remount with fresh
handles, never a fallback pathname into an underlying/detached filesystem.

**Local validation:** Linux absent/wrong/detached/restored mounts, symlink races,
different-state-path/bind-alias/ancestor-descendant writers; zero fallback writes
and at most one writer. Verify descriptor durability, mismatched identities and
read-only check. Standard checks pass. Record Linux assumptions; **stop before 2.3**.

## 2.3 — Controller and dependency recovery

Implement a readable event loop with explicit starting/recovering/syncing/idle/
waiting/blocked states, classified cancellation/dependency/item/fatal outcomes and
one shared retry policy. Honor seconds/date Retry-After beyond the ordinary cap,
jittered backoff, monotonic runtime timing and conservative persisted deadlines.
Bound auth/TLS/storage probe intervals; refresh secret files without rebinding
identity. Recreate stale transports, close obsolete connections and resolve DNS on
new dials with normal dual-stack fallback. Shutdown stops admission/cancels work
within a bound. Do not build competing circuit-breaker/state-machine frameworks.

**Local validation:** credential revocation/rotation, TLS/DNS/network/storage
outage/correction, IPv6 failure/address change, retry bursts and clock jumps using
fixtures. Recovery within documented probe bounds without manual restart; secure
TLS/no leaked secrets, no outage restart loop. Standard checks; **stop before 2.4**.

## 2.4 — Shared resource admission

Implement simple bounded permits/reservations for workers, queues, descriptors,
bytes/inodes and memory; automatic allocation-aware values and explicit ceilings.
Count HTTP/2 requests and connecting/idle/active sockets across DAV/OCS/push/dial
races/redirects. Meter inbound/outbound application bytes with shared cancellable
aggregate/audit limits (unlimited by default). One socket must progress with optional
push disabled. Use mature rate/concurrency facilities and small accounting wrappers.
Durable staging/reservation integration is 3.2; engine integration is stage 4.

**Local validation:** count concurrent transports, HTTP/2, dial races and released
permits on cancellation/failure; exercise one-slot and explicit ceilings, low rates
and coarse automatic scaling. Throttle waits neither trigger peer-idle failure nor
starve control/shutdown. Standard checks; handoff and **stop before 2.5**.

## 2.5 — Status and bounded diagnostics

Provide local bounded status independent of remote/state writes; separate liveness,
readiness, progress and coverage (future engine coverage remains pending). Implement
redacted finite-cardinality logging with encoded-byte rate/burst, bounded queues/
messages, suppression counters and expiring byte-capped debug. Slow/broken sinks
cannot hold worker/state/volume locks. Define watchdog signals for later workers;
do not pretend absent workers make progress.

**Local validation:** fake-time multi-day/flapping/high-cardinality emission budgets,
real blocked sink/nonblocking status, redaction before formatting/truncation and
bounded debug. External waits do not imply deadlock. Standard checks pass.

## Cumulative gate 2 and stop

Verify 2.1–2.5 evidence together: guard-before-state ordering, identity/overlap
safety on Linux, bounded automatic/shared resources, secure automatic dependency
recovery, truthful status and bounded diagnostics. Stage 6 reviews simulated
crash-loop evidence; actual host retention and device behavior are waived and
remain unverified. Record runtime interfaces,
commands and evidence; eligible next ID **3.1**. **Stop; do not start stage 3**.
