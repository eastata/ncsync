# Step 4.5 — Absence confirmation and deletion policy

Selected step: **4.5**; status: **passed**. This passes the local step gate only;
the Stage 4 cumulative gate and production acceptance remain open.

## Scope delivered

- Added durable candidate evaluation to the isolated reconciler. Only a complete
  parent listing that passes its stable post-child check contributes evidence.
  Missing owned descendants are counted individually; local-only/unowned entries
  never become deletion candidates.
- Implemented the normal policy of two distinct complete observations at least
  10 minutes apart, a 24-hour grace, and a new full enumeration started at or
  after expiry. Repeated identical observations retain the original candidate
  age while updating the latest scan evidence.
- Persisted bulk-loss holds in repository schema v4. More than 100 missing owned
  entries, more than 10% of owned entries, or a populated root becoming empty
  starts a 72-hour hold. A full enumeration started after that deadline is
  required before removal. Candidates cover descendants of an absent directory;
  publisher ordering removes descendants before parents.
- Policy disablement and generation changes clear candidates. Process startup
  and detected forward/backward wall-clock discontinuities reset elapsed-time
  proof and request a fresh full scan. Reappearing paths/directories, changed
  remote directory identity, failed listings and excluded scopes invalidate
  affected evidence. Excluded work remains durably unresolved, so coverage is
  reported incomplete; inaccessible work remains retryable.
- All removals are passed to `publisher.DeleteOwned`, which still requires
  durable ownership and repeated-absence evidence, journals retirement, refuses
  non-empty directories and preserves unknown descendants. Updated
  `docs/architecture.md`. Reviewed the README/examples; no user-facing sync path
  is connected before 4.6, so no user documentation change was needed.

## Contracts and recovery

- Repository schema v4 adds `absence_policy` and persisted candidate
  `bulk_hold`/`delete_after_ns` state. Schemas v1–v3 migrate through the existing
  validated side-by-side generation protocol and synced active pointer. Existing
  candidates from a migrated schema are not trusted on enable; policy setup
  invalidates them before new confirmation.
- `ConfigureAbsencePolicy` compares deletion enablement and caller-supplied policy
  generation transactionally. The engine caller must advance/change that
  generation for other effective exclusion/deletion-policy changes. Disabling
  always cancels pending candidates; re-enabling starts with a forced enumeration.
- Elapsed grace is checked against process-monotonic time anchored to the
  persisted wall-time evidence. Restart conservatively resets candidate age and
  requires a new full scan. A detected clock discontinuity similarly resets
  evidence and schedules a full scan; a wall-clock jump alone cannot mature a
  candidate.
- Stable observations use the last completed scan ID for deletion-intent
  compare-and-create. Reappearance of an entry clears its candidate; reappearance
  of a directory clears descendant candidates so its children must be observed
  again. A root/directory remote-ID change invalidates the scope for that pass.
- Policy holds do not block unrelated work. Publisher failures remain failures;
  reconciliation cannot report successful removal when ownership, retirement,
  empty-directory checks or durable intent completion fail. The replacement
  engine and CLI remain disconnected until step 4.6.

## Focused evidence

- `internal/state/repository_test.go` covers independent scan observations,
  normal and bulk deadlines, restart invalidation at 10-minute/24-hour/72-hour
  boundaries, policy disable/re-enable,
  empty-root descendant accounting, reappearance, uncertain-scope invalidation,
  root identity changes, nested-scope SQL and v3-to-v4 migration.
- `internal/reconcile/reconciler_test.go` covers fake-time 10-minute/24-hour/
  72-hour behavior, restart at normal and bulk expiry, forward/backward clock jumps, automatic
  publisher-mediated deletion, deepest-first directory removal, unowned local-only
  retention and excluded-scope incomplete coverage. Existing access-loss tests
  continue to verify retryable directory work and unrelated progress.
- `internal/publisher/publisher_test.go` retains type-change, owned-deletion,
  unknown-destination, repeated-absence and racing-child regressions.
- These are deterministic local/repository tests. No production CLI path, real
  Nextcloud deletion scenario, Linux target filesystem, or device acceptance was
  exercised by this step; those remain pending under their owning steps.

## Validation

Environment: macOS arm64 (`darwin/arm64`), Go 1.27.4, golangci-lint 2.15.0.

| Check | Result |
| --- | --- |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed across all packages. |
| `git diff --check` | Passed. |

## Handoff

- **Selected step/status:** 4.5, passed local gate.
- **Scope delivered:** persistent absence candidates and policy; 24-hour normal
  and 72-hour bulk holds; fresh full-scan confirmation; policy/identity/access/
  exclusion invalidation; publisher-only deletion; schema-v4 migration; focused
  state/reconciler tests; as-is architecture update.
- **Contracts/decisions:** see [Contracts and recovery](#contracts-and-recovery).
  Candidate evidence is tied to complete stable scans, ownership, policy
  generation and enrolled repository identity. Startup/clock uncertainty resets
  age-based proof. Excluded scopes stay unresolved rather than appearing covered.
- **Validation:** all standard checks and `git diff --check` passed on macOS
  arm64 with Go 1.27.4 and golangci-lint 2.15.0. Focused state/reconciler tests
  passed; no real-service or target-device claim is made.
- **Remaining/blocker:** no local 4.5 checkpoint remains. Production acceptance,
  CLI wiring, and real-Nextcloud deletion behavior remain open for their owners.
- **Recovery/compatibility:** schema v1–v3 state upgrades side-by-side to v4.
  Existing deletion evidence is invalidated on policy enable/change; startup
  resets elapsed age and full-scans before new evidence can mature. Publisher
  intent replay remains the only deletion recovery path.
- **Next invocation:** eligible next user-invoked ID is **4.6**.
- **STOP: no further execution step ran in this session.**
