# Step 4.3 — Validated transfers and version-bound resume

Selected step: **4.3**; status: **passed local gate (multi-hour soak waived by
user)**. Transfer implementation and local checks are delivered. Stage 4
cumulative and production acceptance remain open.

## Scope delivered

- Added isolated `internal/transfer`, which acquires shared worker and bounded
  memory admission, uses the same admission object as DAV, streams ordinary and
  resumable GETs into private staging, validates responses, hashes locally and
  submits only verified checkpoint-owned artifacts to `internal/publisher`.
  It is not wired into reconciliation or production CLI traffic.
- Resume requires a known total size and strong listed ETag. Checkpoints bind the
  enrolled mirror/source identity, remote path, validator, opaque staging ref,
  durable byte offset and SHA-256 of the verified prefix. Reopen verifies the
  prefix and safely truncates an uncheckpointed tail before issuing the next
  range. A response that ignores Range discards the old artifact and starts a new
  full GET; it is never appended.
- Added staging `ResumeOwned` and `DiscardOwned` operations. Resume checks the
  durable owner, exact version and size, verifies prefix digest before reuse, and
  reserves only the remaining bytes. Corrupt/mismatched artifacts can be removed
  only through their durable private checkpoint owner.
- Added schema v3 source metadata: an explicit known-size bit and the raw reported
  checksum. `internal/reconcile` preserves DAV's unknown-size distinction instead
  of converting it to a zero-byte file. V1/v2 migration uses validated
  side-by-side generations; old zero sizes are conservatively marked unknown.
  Publisher intents retain source metadata for replayed file completion.
- The one-shot fallback for missing size or a strong validator remains bounded to
  4 GiB, checks any supplied HTTP length and supported server checksum, does not
  reuse partial bytes after interruption, and always computes local SHA-256.
  Supported source checksum algorithms are SHA-256, SHA-1 and MD5; SHA-256 is the
  preferred algorithm when multiple values are present.
- Updated the current architecture and transfer proposal. Reviewed README and
  examples; no end-user behavior changed because the replacement path remains
  disconnected.

## Contracts and recovery

- The checkpoint source identity is a hash of repository mirror/source/account/
  remote-root identity plus credential-free DAV root identity. The remote object
  key is its validated root-relative path; the raw source validator is retained,
  and range reuse requires it to parse as a strong ETag.
- Resume also requires known size. Every resumed `206` must echo the exact strong
  ETag and satisfy the requested start, final byte, total and remaining
  `Content-Length`. Offset-zero `206`, malformed/mismatched ranges, changed
  validators, transformed bodies, size overruns and checksum mismatches never
  publish. `412`/`416` discard the checkpoint and leave reconciliation to obtain
  a fresh observation.
- The shared network request permit remains held through body close and byte-rate
  waits; the transfer also holds one shared worker and a 256-KiB memory permit.
  Transfer buffers and prefix rehashes are bounded. Checkpoints are written every
  8 MiB and on resumable interruption; their payload sync precedes checkpoint
  advancement. An uncheckpointed suffix is discarded on reopen.
- Validated unknown-size/weak-validator transfers use a one-shot GET and no
  reusable prefix. If canceled or interrupted, their owned stage is discarded so
  the next work attempt starts over. Staged bytes do not mutate the mirror; only
  the publisher may install completed content.
- Schema v3 adds `remote_size_known` and `remote_checksum` to entries and scan
  observations. The side-by-side v1→v2→v3 path retains the previous generation
  until the active pointer and candidate have been validated. Because v2 stored
  missing size as zero, all migrated zero-size observations are conservatively
  treated as unknown; a later complete DAV scan restores exact metadata.
- A complete durable checkpoint after process restart can proceed directly to
  publication once its prefix digest matches and the current observation still
  matches the strong validator and known size. Publisher/replay remains the sole
  destination ownership and durability boundary.

## Focused evidence

- DAV tests cover 2-, 4- and 5-GiB range offsets. Transfer fixtures cover ordinary
  verified publication; interrupted/restarted and canceled transfers; prefix
  recovery; ignored/malformed ranges; weak/missing validator and size fallback;
  server checksum/ETag mismatch; unknown-length and empty files; and a healthy
  response slower than the configured per-read idle timeout. Staging tests cover
  verified restart prefixes, uncheckpointed tails, corrupt-prefix rejection,
  quota-like write failures and aggregate reservation behavior.
- The opt-in real 4-GiB fixture streamed a generated object over HTTP, interrupted
  at a 2-GiB durable checkpoint, recreated the transfer/staging owners, resumed,
  verified the server checksum and local digest, and atomically replaced a prior
  complete file. It passed on darwin/arm64 and under linux/arm/v7 emulation.
- ARMv7 runtime fixtures also passed cancellation/restart/range validation and
  2/4/5-GiB DAV offsets. This is QEMU/container runtime evidence, not physical
  ARMv7 hardware acceptance.

## Validation

Environment: Go 1.27.4, darwin/arm64; golangci-lint v2.15.0; Docker Desktop
4.38.0, Linux arm64; `arm32v7/alpine:3.21` under linux/arm/v7 emulation.

| Check | Result |
| --- | --- |
| Focused DAV/state/staging/publisher/reconcile/transfer tests | Passed. |
| `NCSYNC_LARGE_TRANSFER=1 go test ./internal/transfer -run '^TestRealFourGiBTransferResumeAndReplacement$' -count=1 -timeout=15m` | Passed on darwin/arm64. |
| `make check` | Passed after final implementation/docs: pinned lint (0 issues), vet and race tests. |
| `GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go test -c` for DAV, state, staging, publisher, reconcile and transfer | Passed. |
| ARMv7-emulated transfer resume/cancel tests, DAV large offsets and opt-in 4-GiB end-to-end fixture | Passed in Docker Desktop. |
| `git diff --check` | Passed after handoff/progress edits. |

No real Nextcloud/proxy, physical ARMv7 device, target filesystem, quota device,
power-loss test, or multi-hour low-rate soak was run. The healthy slow fixture
crosses the DAV per-read idle timeout. The user explicitly marked the multi-hour
soak **not wanted and waived** for this step; no multi-hour evidence is claimed.
Production N04/RES/target-device evidence remains pending.

## User decision

On 2026-12-03, the user declined the multi-hour low-rate soak and asked to move
forward. This local check is waived for step 4.3; its absence is not represented as
a test pass or production acceptance.

## Handoff

- **Selected step/status:** 4.3, passed local gate with the multi-hour soak
  explicitly waived by the user; functional implementation, large-object and
  emulated ARMv7 checks are complete.
- **Scope delivered:** version-bound transfer package and tests; staging resume
  ownership/recovery; repository schema v3 and v1/v2 migration; publisher replay
  metadata; reconcile metadata preservation; DAV offset tests; architecture and
  proposal updates.
- **Contracts/decisions:** resumable bytes require both strong validator and
  known size; every reuse rehashes the durable local prefix. Missing reliable
  metadata falls back to a bounded 4-GiB one-shot transfer with local SHA-256 and
  any available supported server checksum. Only the journaled publisher changes
  mirror content.
- **Validation:** focused tests, 4-GiB host transfer, `make check`, Linux/ARMv7
  cross-builds, ARMv7-emulated runtime/4-GiB transfer and `git diff --check`
  passed as recorded. The multi-hour soak was not run and is waived for this step;
  no physical device, Nextcloud/proxy, or target-filesystem result is claimed.
- **Remaining/blocker:** no remaining local 4.3 checkpoint under the user's
  waiver. Production integration and mapped acceptance remain pending for their
  assigned owners.
- **Recovery/compatibility:** completed content remains until verified staging
  and publisher barriers succeed. Staged checkpoint reuse is source/path/strong
  version/size/prefix bound. Schema v1/v2 state upgrades through side-by-side
  generations; legacy zero sizes become unknown until rescanned. No PoC writer
  compatibility or runtime cutover was added.
- **Next invocation:** **4.4**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
