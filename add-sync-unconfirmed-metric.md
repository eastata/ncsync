# Replan synchronization-confirmation monitoring

## How to use this handoff

First complete `fix-workflow.md` in its own session. Then open a NEW session on
the improved `dev` branch, select the `openspec` primary agent as required by
the current repository instructions, and ask it to perform the `ops-plan` phase
using this file. At handoff creation, `ops-plan` is a skill/phase of that primary
agent, not a separately configured primary agent.

Follow the improved framework actually present at that time, not the abandoned
framework. This request is **planning only**: do not implement, launch
implementation workers, mark tasks complete, or resume old execution.

## Prompt for the planning session

Plan this feature again from the operator's need, using the lessons below.
Do not simply copy or reapprove the abandoned design.

### Goal

Operators need an understandable measure of how long synchronization has gone
unconfirmed, covering first use, outstanding changes, remote outages, and process
restarts. It must not be confused with actual remote replication lag, transfer
duration, or independent byte-integrity audit completion.

The abandoned proposal used numeric JSON field `sync_unconfirmed_seconds` and
human label **Time without confirmed sync**. Retain these names if appropriate,
but make the selected meaning explicit. Aim for useful monitoring, low runtime
overhead, maintainable implementation, and a plan suitable for small-context,
inexpensive workers under the improved framework.

### Archive and why the work was abandoned

The former `dev` branch is preserved as `dev-abandoned` on `origin`.
The immutable backup is:

`104ff9a32133bdcf05ded57466b4c0b8904e69a4`

<https://github.com/eastata/ncsync/tree/104ff9a32133bdcf05ded57466b4c0b8904e69a4>

The fresh `dev` was created from `main`
(`5c9360993cb8de1682fdd476c65543f6cc9b12a7`) rather than carrying that unfinished
implementation forward. There was no `master`; the user confirmed `main`.
Framework improvements will subsequently change the fresh branch.

The old attempt was stopped after 19 worker launches. T01/T02/T03 were accepted
under its historical workflow, T04 was unaccepted, and T05/T06/T07 were unstarted.
Nine reports lacked a mandatory source hash; three SUCCESS claims were rejected
for substantive acceptance gaps. Recorded worker rounds occupied approximately
116 minutes over approximately 171 elapsed minutes, excluding earlier planning.
Oversized tasks, repeated fresh-context startup, rigid 24-step limits, and
administrative recovery/authorization paths compounded real concurrency defects.

The archive is evidence and an optional source of implementation ideas.
It is NOT proof that the feature works, authorization to resume, or a requirement
to retain all its semantics. Do not import old checkboxes, approval fingerprints,
execution journals, accepted-task status, or old test results as current evidence.
Do not modify or rewrite the archive. Not all historical OpenCode transcripts
are in Git; use journal evidence honestly if local session history is unavailable.

Inspect selectively with `git show <archive-commit>:<path>`. Do not merge or
cherry-pick the entire branch, which mixes feature code with workflow changes.

### First decision: select the right semantics

The simple operator question became a much stronger protocol in the old plan.
Before choosing the architecture, compare at least:

1. **Age since last complete successful reconciliation.**
   Persist a successful-completion timestamp and define first-use behavior.
   Age normally increases between polls, even with a connected push channel.
   Simpler, but not the same as preserving the first unresolved uncertainty
   interval. Explain behavior after missed/queued notifications and restart.
   Also acknowledge that a safe schema extension/upgrade still needs engineering.

2. **Durable uncertainty age with push-backed live zero**, as previously planned.
   Zero only after complete successful reconciliation while authenticated push
   remains uninterrupted and no newer event exists. Preserve the first invalidation
   anchor across further events, failures, and restart. This requires coordination
   among event receipt, passes, persistence, repairs, and status readers.

3. **Any justified intermediate conservative contract.**
   For example, weaker timestamp precision or explicitly observed/settled event
   semantics might reduce complexity. Define the loss of guarantees precisely;
   do not relabel a weaker metric as the old exact contract.

Recommend the least complex contract that meets the actual monitoring need.
Show operational examples and the correctness/cost trade-offs. Obtain user
agreement on material semantic differences before finalizing the plan. If no
answer is available, record the decision as unresolved rather than guessing.
Do not insist on sustained zero just because the abandoned proposal did.

### Lessons that apply to any selected design

- Distinguish observation of a remote state from proof of an atomic remote
  snapshot. Push connectivity cannot reveal unseen remote changes instantly.
- Define exactly what "complete" means: reconciliation errors/cancellation,
  outstanding work, deletion holds, excluded scopes, and unfinished publication
  intents must be considered explicitly. A successful probe or idle scheduler is
  not necessarily a successful complete reconciliation.
- Independent routine audits are a different signal. If known corruption/repair
  invalidates confirmation, define the enqueue/completion ordering without
  unnecessarily redesigning the audit subsystem.
- Specify first use, pre-feature installations, polling-only operation, live
  status, stopped/offline status, restart, outage, and reconnection.
- Define rounding and whether zero is reserved. The old design rounded positive
  ages upward with minimum one; do not silently promise a hard 60-second bound.
- State wall-clock/backward-clock limits and avoid inventing a trustworthy
  historical initialization/sync time when none exists.
- Keep status reads cheap and write-free. Avoid new network requests, per-second
  writes, per-file metric state, dependencies, and unbounded event buffering.
- Distinguish metric persistence failure from mirror/work integrity failure.
  Explicitly justify whether telemetry failure stops synchronization, degrades
  status, or follows another existing recovery policy. Do not silently weaken
  repository durability or hide an unknown value as a healthy zero.
- If a schema change is needed, inspect the CURRENT schema first. The archive's
  9-to-10 upgrade is historical, not a version choice to copy blindly. Plan safe
  identity/source validation, transaction boundaries, supported versions,
  read-only inspection, failure recovery, backups, and downgrade limitations.
  Do not introduce a general migration framework for one bounded need.

### Additional lessons if retaining the stronger push-backed contract

The old design's central race was:

1. A pass completes and starts a confirmation save while holding a tracker lock.
2. A push is recognized while that save is blocked.
3. Its callback waits for the same lock.
4. A status reader gets the lock first and might incorrectly return zero.

A mutex or a capacity-one hint channel alone does not solve this. Define the
event registration, confirmation, and status linearization points. Compare
coordination alternatives instead of assuming the archived packed atomic
sequence/outstanding-count protocol is necessary or optimal.

If events register before persistence/callback settlement, cover:

- Events during passes, prerequisite queries, and confirmation writes.
- A new pass beginning while an event is already unsettled.
- Status overtaking a registered-but-blocked callback.
- Out-of-order callbacks/timestamps and connection transitions.
- Audit repair registration versus enqueue/commit and pass completion.
- Corrective persistence failure and sticky error propagation where applicable.
- Cached versus durable anchor agreement after correction and reopen.
- Bounded producer/counter behavior for the chosen mechanism.

The old design accepted a crash window after an overlapping confirmation write
but before corrective invalidation persistence. It could not reconstruct that
unpersisted event/earlier anchor after a crash. Either explicitly retain and
explain such a limitation or justify a different persistence protocol. Do not
claim exact crash durability that the implementation cannot provide.

Cancellation also needs a precise contract: checks before queries are not checks
after queries, and cancellation can race persistence. Define the ordering at
which confirmation commits; do not prescribe an impossible guarantee that any
later cancellation retroactively invalidates a previously valid confirmation.
Avoid piling on post-write repairs without first deciding the required semantics.

### Reusable code: optional, inspect before selecting

At the archive commit, inspect only relevant candidates:

| Paths | Possible value and caution |
| --- | --- |
| `internal/state/sync_confirmation.go`, `internal/state/sync_confirmation_test.go` | Singleton state, pending/confirm/restore operations, failure/reopen tests; APIs are coupled to the old contract. |
| `internal/state/repository.go` | Transactional upgrade and validation ideas; do not import unrelated schema assumptions. |
| `internal/push/listener.go`, `internal/push/listener_test.go` | Optional pre-coalescing event hooks and deterministic WebSocket fixtures; review admission, cancellation, reconnect, and failure behavior. |
| `cmd/ncsync/sync_confirmation.go`, `cmd/ncsync/sync_confirmation_test.go` | Tracker and barrier tests; substantial protocol complexity, not a default architecture. |
| `cmd/ncsync/runtime.go`, `cmd/ncsync/loop.go`, `cmd/ncsync/loop_test.go`, `cmd/ncsync/sync_status_test.go` | Integration ideas and cancellation/status regressions; T04 was never accepted. |
| `internal/audit/audit.go`, `internal/audit/audit_test.go` | Bracketed repair-hook ideas if needed by the newly selected semantics. |
| `docs/reference/status.md`, `docs/usage/operations.md` | Contract examples, limitations, upgrade warnings; update to actual new decisions. |

Archived change artifacts are under
`openspec/changes/add-sync-unconfirmed-metric/`: `proposal.md`, `design.md`,
`tasks.md`, `specs/operations/spec.md`, `specs/storage/spec.md`, and `reports/`.

Actual review findings to learn from:

- A fake restoration store overwrote a confirmed anchor while the real store
  minimized against it, masking cached/durable disagreement. Prefer a shared
  storage contract test or focused real-SQLite evidence for these semantics.
- Some race tests asserted a different ordering from the promised acceptance.
  Test exact interleavings with channel barriers, not names or sleeps.
- Some prerequisite/cancellation tests did not match the required focused `-run`
  filter. Verify test selection before claiming those scenarios were executed.
- A barrier installed too early blocked setup confirmation itself.
- The final T04 worker changed cancellation handling and reported focused checks
  passing, but lacked a valid report hash and had not finished acceptance review.
  Treat that code as unverified candidate work, not a completed fix.

Record a brief reuse assessment: selected/rejected candidates, reasons, necessary
adaptation, and new verification. Reuse is allowed only when it makes the new
design simpler or better tested; prior effort is not a reason to preserve it.

### Required planning output

- A concise recommended semantic contract, alternatives/trade-offs, and any user
  decisions that remain open.
- New proposal/specification/design/task artifacts using the improved workflow.
  A new planning record, not continuation of the old journal, is required; choose
  an appropriate change identifier using the current repository conventions.
- A small explicit state/transition model proportional to the chosen contract.
  Separate product requirements from optional implementation mechanisms.
- A bounded reuse assessment and compatibility/upgrade plan.
- Tasks sized for actual cheap workers after minimal startup and verification
  overhead. Define interface contracts before dependent tasks and split runtime,
  scheduler/audit, status, and documentation work where independently feasible.
  Do not recreate the oversized old T04 or assume repeated exhaustion is normal.
- Concrete acceptance outcomes and focused checks whose test selectors actually
  execute the required scenarios. Keep real storage/API contract verification
  close enough to implementation to catch fake/production mismatches early.
- Relevant lint/static checks early, plus applicable final application, Linux
  storage, integration, and documentation checks. Distinguish host execution,
  Linux-only coverage, mocked workflow tests, Compose, and documentation tooling.
  Do not credit platform-excluded or unrun tests. Declare prerequisites without
  turning each prerequisite into an extra approval ceremony.
- Honest limitations, expected runtime/write overhead, and maintenance cost.
  Do not invent performance measurements.

Stop after planning and the phase's applicable validation. State the recommended
next step for separately requested review/implementation. Do not implement the
metric or alter the framework in this session; if the improved framework still
has a material blocker, report it rather than expanding it inside the feature.
