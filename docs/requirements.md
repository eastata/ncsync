# Goal and requirements

## Product goal

ncsync is a one-way Nextcloud **server → local** mirror service for replication
and backup use, optimized for many small files, constrained bandwidth and small
always-on devices. It never uploads local changes. Remote deletion may be
reflected locally according to configuration. A mirror is not a versioned or
immutable backup: remote deletion or corruption can propagate, so historical
recovery requires an independent backup mechanism.

## Operational requirements

- The ultimate goal is maintenance-free operation: in normal production nobody
  should need to inspect logs or manually restart the service. Recover
  automatically after service, device, container, power, disk, network, DNS and
  server interruptions whenever the underlying condition clears.
- Treat transient DNS failures, connection loss, stalls, server overload and
  rate limiting as recoverable. Use bounded, cancellable retries with backoff and
  jitter; respect server retry guidance where practical. Avoid hot loops and
  excessive traffic during prolonged outages. Reconcile missed notifications.
- A restart is appropriate if the process cannot safely continue; exit nonzero
  with an actionable, secret-free reason and rely on a configured supervisor
  with delayed restarts. Restart alone cannot fix permanent conditions such as
  invalid credentials, missing permissions, exhausted disk space, broken hardware
  or a missing mount: preserve data, expose a clear persistent failure and retry
  safely when the condition can recover. Do not silently report a stale mirror
  as healthy.
- Never publish incomplete or unverified content as complete, and never advance
  durable progress past work that failed. Design for interrupted writes,
  filesystem errors, power loss, restart and replay. Verify identity, length and
  available checksums; preserve the last complete file until a valid replacement
  is safely published. Confine paths and deletion to the intended mirror and
  ownership scope. Do not write into an unintended underlying directory when an
  external disk is absent.
- Make disk-full, inode exhaustion, read-only or disconnected volumes, partial
  downloads, filesystem limitations and conflicting processes explicit failure
  cases. Recovery must avoid corruption and unnecessary loss of progress. Account
  for replacement files, checkpoints, state, compaction and image extraction in
  disk-space planning.
- Use memory, CPU, disk I/O, file descriptors and network bandwidth efficiently.
  Bound all work queues, concurrency, buffers, retries and network responses;
  avoid resource usage proportional to file size where streaming works. Scale
  sensibly with available resources while preserving resources for router and
  Home Assistant workloads. A Go soft memory limit is not a hard container or
  RSS limit; budget headroom for the runtime, kernel and other processes.
- Support `linux/arm64` for all target devices; account for a 32-bit Raspberry Pi
  OS with `linux/arm/v7` where supported and `linux/amd64` for development and
  testing. Keep cross-builds and runtime dependencies small. See
  [hardware](hardware.md) for platform-specific constraints.
- Use safe defaults, encrypted and authenticated connections, least privilege,
  persistent storage and bounded logs. Never expose credentials in logs, state,
  URLs or examples. Shutdown should cancel work and preserve safe restart state.
- Make health and progress understandable without debug logs; distinguish a
  running process from a current mirror. Diagnostics should support occasional
  investigation without becoming a requirement for routine recovery.

These are requirements, not claims that every failure mode is already covered.
For the actual behavior and its limitations, see [architecture](architecture.md).
