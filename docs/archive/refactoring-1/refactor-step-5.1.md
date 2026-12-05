# Step 5.1 — Independent local scrub and remote byte audit

Selected step: **5.1**; status: **passed local gate**. Stage 5's cumulative gate
and production acceptance remain open.

## Scope delivered

- Added `internal/audit` with bounded lexicographic pages, independent durable
  local and remote cursors, 30-day coverage targets, and explicit missed counts.
  Local scrub hashes guarded mirror files with SHA-256; remote audit performs
  unconditional identity-encoded GETs without validators or ranges.
- Connected audit reads to shared worker, memory, descriptor and request
  admission. Remote response bytes use the audit sub-limit and aggregate network
  budget. `serve` advances each audit class independently once per minute;
  `sync-once` advances one bounded page of each due class.
- Added repository schema v6 with `audit_progress` and durable `audit_repairs`.
  Schema v5 upgrades through a validated side-by-side generation; older schemas
  continue through their existing migration chain. Cursor, cycle counts and
  last-complete timestamps commit durably. A failed/mismatched cycle never moves
  its last-complete timestamp forward; a failed cycle waits one hour before a
  restart at its first key.
- Audits queue repairs through the normal reconciliation, transfer, reservation,
  staging and publisher path. A durable repair marker requests a fresh parent
  listing and forces ordinary content work even when remote metadata is
  unchanged. The publisher accepts a locally mismatched owned file only with
  that marker, records its actual prior digest in the journal intent, and clears
  the marker atomically with publication completion. Failed repair preserves the
  existing path and marker.
- Status now reports local scrub and remote byte-audit coverage independently,
  including state, last complete time, cycle entries and missed counts. Updated
  current architecture, production proposal, integration and end-user guidance.

## Contracts and recovery

- Only owned files with a local SHA-256 are candidates for byte verification.
  Excluded/encrypted and digest-less owned files count as missed coverage rather
  than being treated as verified. Directory and unowned rows advance bounded
  cursors without consuming audit I/O.
- Local reads are rooted through the verified volume guard and use a fixed
  256-KiB buffer. Remote reads are full GETs with identity encoding and are
  checked against response framing, the object cap, known size and stored digest.
  No metadata/checksum-only shortcut marks remote bytes audited.
- Each page's cursor and counts are committed together. A crash before cursor
  commit repeats that page; repair scheduling is idempotent. Restart resumes at
  the durable cursor. A failed full cycle records misses and leaves the previous
  successful coverage timestamp unchanged.
- A repair marker and its parent-directory scan work commit together. Only a
  complete listing schedules forced content work for a still-owned accessible
  file. Publication replay uses the actual prior on-disk digest stored in its
  intent. Failed validation or transfer leaves the prior local object and marker
  intact; successful publication resolves both with owned-entry/work completion.
- Status uses `pending`, `in_progress`, `incomplete`, `stale` and `current` for
  each audit track. `current` means a complete, miss-free cycle within 30 days;
  it does not assert historical correctness or substitute for an independent
  backup.

## Validation and evidence

Host checks ran on Go 1.27.4, darwin/arm64; golangci-lint 2.15.0. The disposable
real-service check ran with Docker Engine 27.5.1, linux/aarch64, against Nextcloud
32.0.5 through the isolated Caddy TLS proxy.

| Check | Result |
| --- | --- |
| Focused `go test ./internal/audit ./internal/dav ./internal/state ./internal/publisher ./cmd/ncsync` | Passed. Covers same-size local corruption, missing local files, remote bytes changing under stored metadata, inaccessible-source fairness, cursor restart, missed coverage, schema-v5 migration, forced repair after unchanged listing, publisher authorization and durable marker handling. |
| `./scripts/integration.sh stage-5.1` | Passed. Disposable real Nextcloud detected remote byte drift with the old repository observation, preserved the old complete mirror copy and repair marker through an authentication failure, then recovered and repaired. It also repaired same-size/same-mtime local corruption and checked separate status fields. Cleanup removed the generated stack, volumes, credentials, local CA and temporary mirror/lock mounts. |
| `golangci-lint run ./...` | Passed; 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. |
| `sh -n scripts/integration.sh`; `git diff --check` | Passed. |

The integration exercises real Nextcloud bytes but is not a multi-day coverage,
low-bandwidth, full-population, target-filesystem, power-loss or device test. The
30-day target against representative large trees/links remains unmeasured; status
will report stale or incomplete coverage when it cannot be met. All mapped
production acceptance remains pending.

## Handoff

- **Selected step/status:** 5.1, passed local gate only.
- **Scope delivered:** bounded independent content audits; schema-v6 progress and
  repair evidence; audit-aware publisher repair/replay; runtime scheduling and
  status; tests, real-Nextcloud integration and affected documentation.
- **Contracts/decisions:** separate local/remote cursors and freshness; only full
  byte reads count; repair requires a complete parent listing and the normal
  validated transfer path. See [Contracts and recovery](#contracts-and-recovery).
- **Requirement/case ownership:** DATA5–6, RES2–4 and OBS1–4; H03, H06–7, S05,
  S08, N04, P01/P05 and O01–5 remain production-pending in the
  [acceptance evidence map](refactor-evidence.md). The local checks above do not
  mark those production rows accepted.
- **Validation:** focused tests, disposable `stage-5.1`, pinned lint, vet, race
  suite, shell syntax and diff checks passed as listed. Go 1.27.4 darwin/arm64;
  Docker Engine 27.5.1 linux/aarch64; Nextcloud 32.0.5.
- **Remaining/blocker:** no remaining Step 5.1 local checkpoint. The 30-day
  coverage objective under minimum-profile/low-bandwidth conditions and all
  production/device evidence remain open. Stage 5 cumulative gate is not passed.
- **Recovery/compatibility:** schema v5 migrates side-by-side to v6; v1–v4 use
  the validated existing migration chain. Audit pages can repeat after a crash;
  repair markers, queued parent validation, transfer checkpoints and publisher
  intents are durable and replayable. No old writer may be pointed at the new
  repository generation.
- **Next invocation:** **5.2**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
