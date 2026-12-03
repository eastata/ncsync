# Step 4.4 — Independent polling, full enumeration and push

Selected step: **4.4**; status: **passed**. The implementation, deterministic
checks, disposable real-Nextcloud push/poll/full-enumeration validation and
standard checks passed. Stage 4 cumulative and production acceptance remain
open.

## Scope delivered

- The isolated scheduler now runs its incremental poll interval regardless of
  push readiness or mode. Push hints remain capacity-one, coalesced accelerators;
  a disconnect or silent event loss does not disable polling. Poll and full-scan
  ticks remain bounded while a pass runs or a controller retry is pending.
- Added a separate full-scan scheduling callback and 24-hour default interval.
  Enqueue failures use the controller retry; after a successful enqueue, retries
  drain durable work without restarting the enumeration.
- Added `WorkFullScan` to the existing indexed state work table. The reconciler's
  `ScheduleFullScan` durably queues the remote root. A full directory commit queues
  every direct child directory for forced enumeration, irrespective of etag, while
  file content work remains limited to changed observations. Work uses the existing
  fixed worker pool, class rotation and item cooldowns; incomplete scans remain
  provisional and resume from durable work after restart.
- Added scheduler, state and reconciler regressions for healthy-push polling,
  full-scan scheduling retry, unchanged-etag descendant discovery, durable queue
  reopen and restart after an interrupted nested listing. Updated the as-is
  architecture; reviewed README/examples and found no end-user behavior change
  because no synchronization command is connected.
- Added `scripts/integration.sh stage-4.4` and an opt-in test-runner check that
  exercises real Nextcloud DAV, OCS and Client Push in the isolated Compose
  network. The test uses generated credentials and a unique remote fixture,
  exercises shared resource admission, drops a delivered hint while push remains
  ready, verifies polling discovery and forced nested enumeration, retries an
  interrupted listing with a new reconciler, sends a burst, and disables/re-enables
  the isolated Toxiproxy route to verify push reconnect. The runner refuses to
  touch an existing integration project and cleans up its own generated volumes
  and credentials.

## Contracts and recovery

- A caller supplies `ScheduleFullScan` to the scheduler. The callback only queues
  durable full-scan work; `Run` drains it serially with incremental discoveries.
  The callback is retried only if queueing failed. If draining fails, the same
  controller retry resumes persisted work instead of re-enqueueing the root.
- Full traversal is represented by indexed `WorkFullScan` rows for directories.
  Committing a complete directory listing transactionally schedules its child
  directories in that state even when their metadata is unchanged. Normal changed
  file work and post-child checks remain in their existing classes.
- A partial/failed listing cannot commit scan coverage. Failed full-scan work stays
  indexed with its existing cooldown; restarting the reconciler processes it when
  due. Poll and full-scan timers are capacity-one tick sources and all passes are
  serialized. Push is not interpreted as an ordered change log.
- No repository schema version change was needed: state v3 already stores integer
  work states without a closed set constraint. A pre-4.4 reconciler would not
  service state 4 work, so do not resume a pending full scan with that older
  candidate. No production CLI/runtime path or format migration was added.
- Enumeration refreshes metadata/freshness only; it does not detect content changes
  hidden behind unchanged metadata. Content audit remains a separate stage-5 owner.

## Focused evidence

- Scheduler tests verify independent polls in healthy and required push modes,
  continued push-hint handling, serial/coalesced execution and one retry authority
  for scheduled full scans.
- The local WebDAV/OCS/WebSocket integration fixture keeps the push heartbeat
  healthy while dropping a notification; the poll observes the changed remote
  object. Existing push coverage also exercises notification catch-up and
  reconnect-after-disconnect.
- Reconciler tests leave a nested directory etag unchanged while adding a child;
  incremental discovery does not descend, while full enumeration discovers it.
  A failed nested listing leaves `WorkFullScan`, and a new reconciler instance
  resumes it. State tests confirm forced work is durable across repository reopen
  and that unchanged directories are queued without scheduling unchanged files.
- The opt-in real-service test uses Nextcloud 32.0.5 and Client Push 1.4.2. With
  a healthy authenticated listener, it intentionally discards a delivered hint
  and confirms a subsequent poll discovers the new remote file. Eight rapid
  uploads are observed; a full scan relists a nested directory despite unchanged
  metadata; a one-time nested listing interruption is retried by a newly created
  reconciler; and proxy disable/enable causes push disconnect/reconnect while
  polling catches up. This test uses the reconciler's in-memory test repository;
  durable work/reopen and cooldown behavior remains supported by the local SQLite
  state/reconciler tests. No sync transfer, mirror mutation or production CLI path
  is exercised here.

## Validation

Environment: macOS arm64; Go 1.27.4 and Docker Desktop 4.38.0 (Docker Engine
27.5.1, Linux arm64); isolated test runner in the `golang:1.27` container. The
real-service stack used the checked-in Nextcloud 32.0.5 image and notify_push
1.4.2.

| Check | Result |
| --- | --- |
| `./scripts/integration.sh stage-4.4` | Passed after final code changes against a fresh disposable Nextcloud/Client Push stack; the script removed its containers, volumes, generated credential file and downloaded app archive. |
| `sh -n scripts/integration.sh` | Passed. |
| `make check` | Passed on the final working tree: pinned golangci-lint v2.15.0 (0 issues), `go vet ./...`, `go test -race ./...`. |
| `git diff --check` | Passed on the final working tree. |
| `make integration-smoke` | Remains paused until 4.6 because it exercises the legacy production mirror path; it is separate from the step-specific real-service check. |

## Handoff

- **Selected step/status:** 4.4, passed.
- **Scope delivered:** independent scheduler polling and full-scan scheduling;
  persistent forced directory enumeration; focused scheduler, reconciler and
  repository tests; disposable real-Nextcloud DAV/OCS/Client Push test path;
  integration instructions, README and current architecture updates.
- **Contracts/decisions:** push only accelerates serialized checks; periodic polls
  are unconditional in continuous push modes. Full scans bypass directory etags
  by storing forced work for each listed child directory. Existing v3 state format
  is retained. See Contracts and recovery above.
- **Validation:** `./scripts/integration.sh stage-4.4` passed on the fresh
  disposable real-service stack; its cleanup removed all resources it created.
  `make check` and `git diff --check` passed on the final working tree. The legacy
  `make integration-smoke` stays paused by design.
- **Remaining/blocker:** no remaining work for step 4.4. Stage 4 cumulative and
  production/device acceptance remain open. Keep the production CLI disconnected;
  its integration remains reserved for 4.6.
- **Recovery/compatibility:** queued full-scan work survives repository restart and
  incomplete listings do not commit coverage. Schema remains v3; older candidate
  reconcilers do not understand `WorkFullScan` and must not resume such a queue.
- **Next invocation:** eligible next user-invoked ID is **4.5**.
- **STOP: no further execution step ran in this session.**
