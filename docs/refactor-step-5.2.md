# Step 5.2 — Independent artifact reclamation

Selected step: **5.2**; status: **passed (local gate)**. Stage 5 cumulative
validation remains open until its separately invoked step 5.3.

## Scope delivered

- Added `internal/maintenance` with a versioned, strict, synced cursor record at
  `control/reclaim-progress.json`. It advances one bounded page for staging,
  published retirement intents, and abandoned provisional scans. A cursor write
  follows the corresponding durable unlink/database transaction, so a crash
  repeats work rather than skipping it. Unknown cursor versions are preserved and
  block cleanup.
- Added Linux guarded directory pages using bounded `getdents` reads and explicit
  directory cookies. The staging collector examines at most 64 names per batch,
  observes a 7-day age cutoff, and removes only canonical fixed-length staging
  names that are regular mode-0600 files and have no checkpoint reference. It
  checks the checkpoint table while staging create/discard is excluded by the
  manager lock, uses a 4-GiB/64-inode per-batch ceiling, and syncs the directory
  before cursor publication. Active checkpoint references, symlinks, unknown
  names and future formats are retained.
- Added bounded retirement processing over state-3 completed publisher intents.
  The existing journal verifies the retirement object and removes it before
  deleting its completed intent. A persistent keyset cursor and 7-day age,
  4-GiB, 64-inode and 64-intent limits apply. Prepared/retired intents remain
  recovery evidence and are excluded.
- Added bounded deletion of observations belonging to incomplete scans older than
  the fixed process-start-minus-7-days cutoff. The scan row is removed only after
  all provisional observations are gone; completed scans remain untouched.
- Added a durable `last_progress_ns` checkpoint timestamp in schema v7. Progress
  advances only with durable checkpoint updates. The v6→v7 side-by-side migration
  initializes existing checkpoints to migration time, granting them a fresh
  seven-day grace rather than inferring age from filenames or mirror paths.
- Added persistent keyset checkpoint reclamation. It considers only checkpoints
  older than the process-start cutoff, confirms the exact private regular staging
  object and unchanged owner timestamp, and excludes every live staging handle.
  Each page is capped at 64 owners, 4 GiB and 64 inodes. The owner row is removed
  transactionally before unlink; a crash can leave an ordinary unowned staging
  orphan for the existing age-based sweep. Cursor/retry ordering is idempotent.
- Tracked active staging handles across create/open/resume and serialized
  checkpoint progress updates against reclamation. Tests verify a live handle
  remains protected even when its durable timestamp is old.
- `sync-once` advances one maintenance page. `serve` advances maintenance
  independently once per minute. Updated the current architecture page.

## Contracts and recovery

- `mirror/` is never traversed or evicted by this maintenance worker. It has no
  dependency on `delete_remote`; private staging cleanup requires both an aged
  canonical name and a live repository check proving there is no checkpoint
  owner.
- The publisher collector considers only completed intents older than the cutoff.
  It uses the publisher's identity/digest checks and namespace barriers; errors
  leave the intent as recovery evidence and pause publisher mutations until replay.
- A database observation page or staging unlink can commit before the cursor
  file. On restart the same page is safe to repeat. A failed cursor write does not
  authorize deleting further data based on an in-memory cursor.
- Cursor version 1 remains compatible: the new checkpoint cursor is optional on
  read and is written on the next successful page. Unsupported versions/fields
  still block cleanup without rewriting the record.
- Scan eligibility uses a cutoff fixed before runtime work begins, so scans
  created by the current process are not candidates even during a long run.
- The diagnostics package currently writes to stderr/status memory and has no
  owned diagnostic-artifact directory. No generic `control/` or future-format
  files are swept.

## Requirement and operational-case ownership

Step 5.2 owns **DATA5–6, RES2–4, OBS1–4** and **H03, H06–7, S05, S08, N04,
P01, P05 and O01–5**, as recorded in the [acceptance evidence map](refactor-evidence.md).
The unit, disposable-stack and repository checks listed here are local evidence;
every mapped production-acceptance row remains pending, including actual-device,
full-population and target-filesystem quota evidence.

## Validation

- `go test ./internal/state ./internal/staging ./internal/maintenance ./internal/publisher ./internal/volume ./cmd/ncsync -count=1`: passed. Covers schema-v6 migration grace, age-filtered cursor pages and compare-delete, cursor restart/publication failure, live-handle protection, old checkpoint reclamation, unlink-failure restart, recovery-reserve enforcement, byte/inode ceilings and ENOSPC injection.
- `./scripts/integration.sh stage-5.2`: passed on the disposable real-Nextcloud stack and mounted Linux tmpfs. Verified initial sync, remote removal with deletion disabled, aged orphan and abandoned-checkpoint reclamation, live checkpoint and unknown-format preservation, abandoned-scan reclamation, mounted-volume recovery reserve, and intact old mirror content. The script removed its isolated stack, credentials and temporary volume.
- `GOOS=linux GOARCH=arm64 go test -c -o /var/folders/4p/npwbwjxx5_xc7r6wn9nzx0sr0000gn/T/opencode/step52-volume-linux-arm64.test ./internal/volume` and the equivalent command targeting `./cmd/ncsync`: passed (cross-compilation only).
- `golangci-lint run ./...`: passed, 0 issues.
- `go vet ./...`: passed.
- `go test -race ./...`: passed.
- `sh -n scripts/integration.sh`; `git diff --check`: passed.

Checks ran locally with Go 1.27.4 darwin/arm64 and golangci-lint 2.15.0. The
disposable service run used Docker Engine 27.5.1 and Compose v2.32.4-desktop.1.

## Remaining / blocker

- No unfinished local step-5.2 work remains. Target-device quota behavior,
  full-population resource costs and Stage 5 fairness/soak evidence remain open
  under their mapped production owners and step 5.3.
- This runtime has no separate diagnostic artifact namespace to reclaim. Recheck
  that inventory when any diagnostic file capture is introduced; do not broaden
  cleanup to unknown files.
- Orphaned retired names without a live publication intent are deliberately
  preserved because their ownership cannot be proven from a filename alone.
  Diagnostics currently have no on-disk artifact namespace. Revisit both only
  with a durable ownership contract.
- Local step 5.2 gate passed. The disposable stack verifies mounted-volume
  recovery-reserve enforcement, live checkpoint protection, aged abandoned
  checkpoint cleanup, unknown-format preservation and unchanged mirror content.
  Unit tests additionally inject ENOSPC during staging writes and checkpoint
  unlink, verify bounded byte/inode budgets and exercise the restart orphan path.
- Production acceptance evidence remains pending for actual target-filesystem
  quota behavior, full-population resource costs, device failures and Stage 5's
  fairness/soak gate. These remain with their mapped owners; step 5.3 is still
  separately user-invoked.

## Recovery / compatibility

- Schema v6 migrates side-by-side to v7; prior generations and mirror content are
  preserved. Existing checkpoint ages start at migration time. The cursor file is
  a private control artifact; missing cursors restart scans from the beginning,
  and strict version checks preserve unsupported formats.
- Reclamation never touches mirror paths, live/recent checkpoint work or
  unfinished publisher intents. Completed retirement evidence receives a 7-day
  retention window before cleanup.

## Handoff

- **Selected step/status:** 5.2, passed its local gate.
- **Scope delivered:** bounded staging, abandoned-checkpoint, completed-retirement
  and abandoned-scan reclamation; schema-v7 timestamp migration; live-owner
  exclusion; durable cursors; focused tests; architecture/integration docs.
- **Contracts/decisions:** see [Contracts and recovery](#contracts-and-recovery).
- **Validation:** focused package tests, `./scripts/integration.sh stage-5.2`,
  Linux/arm64 cross-compilation, `golangci-lint run ./...`, `go vet ./...`,
  `go test -race ./...` and `git diff --check` passed. Exact environments and
  versions are listed under [Validation](#validation).
- **Remaining/blocker:** no unfinished local step-5.2 checkpoint. Production
  acceptance and the Stage 5 cumulative gate remain open.
- **Recovery/compatibility:** schema v6→v7 grants old checkpoints a fresh age
  window; cursor version 1 accepts its prior form and preserves unknown formats.
- **Next invocation:** step **5.3** is eligible and requires a new explicit user
  request.
- **STOP: no further execution step ran in this session.**
