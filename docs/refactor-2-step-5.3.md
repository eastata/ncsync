# Refactoring 2 — Step 5.3 handoff

Refactoring: **2**; selected ID: **5.3**; status: **passed** (2026-12-04,
orchestration round 1).

## Delivered

- Updated the root README with separate schema-2 dedicated and directory
  storage examples and Docker enrollment commands. Documented the persistent
  `mirror/` and private `control/` layout; dedicated mount-token/shared-lock
  preconditions; directory single-writer, non-overlap and reduced-assurance
  assumptions; service UID/GID `1000:1000`; read-only reader provisioning; and
  `storage_assurance` output.
- Documented supervised foreground `serve`, bounded graceful stop/restart and
  log retention, plus a statically reviewed systemd unit recipe. Explicitly
  state that target boot behavior is unverified.
- Documented revised DATA6: detected unrecoverable state blocks synchronization
  and requires operator intervention; preserve state and mirror data. There is
  no supported automatic runtime rebuild or production repair command, and
  complete artifact loss may be indistinguishable from first use.
- Reconciled stale claims in `.env.example`, `docs/requirements.md`,
  `docs/architecture.md`, `docs/hardware.md`, `docs/vocabulary.md`, and
  `docs/integration.md`. Clarified that the stage-5.3 source-index rebuild is a
  test-helper action only. Corrected Dockerfile's build-target comment to the
  documented `linux/arm64` scope. `docs/README.md` was reviewed; its index
  required no change.

## Exported contracts / evidence map

| Contract | Evidence and scope |
| --- | --- |
| Dedicated deployment | README requires an independently verified filesystem-root mount and matching mount token, service-owned mode-0700 `/run/lock/ncsync` shared among filesystem writers, explicit enrollment, and preservation of the mount during service. Runtime identity/lock behavior is covered by prior steps; no target-host deployment is claimed. |
| Directory deployment | README requires one service container and no other writer to a persistent, non-overlapping allocation; provisioning for UID/GID `1000:1000`; no mount token or host lock mount; and read-only reader access only to `mirror/`. Real-Nextcloud Linux/arm64 production-image evidence is in [5.1](refactor-2-step-5.1.md); bounded resource evidence is in [5.2](refactor-2-step-5.2.md). |
| Assurance and recovery | Both modes expose `storage_mode` and `storage_assurance`; directory reports `directory_identity_only`. Detected unrecoverable state is blocked for operator intervention, with no supported production rebuild/repair command. See [4.2](refactor-2-step-4.2.md), [4.3](refactor-2-step-4.3.md), [5.2](refactor-2-step-5.2.md), and `docs/requirements.md` DATA6. |
| Test/deployment distinction | Compose remains development/integration only. The stage-5.3 rebuild helper is not a runtime repair path. Systemd configuration is an example, not boot-test evidence. Host-bind, physical power-loss, target-device, full-scale and long-run behavior remain unverified. |

## Checks and evidence

Local environment: macOS `darwin/arm64`, Go **1.27.4**,
golangci-lint **2.15.0**.

| Check | Result |
| --- | --- |
| `golangci-lint run ./...` | Passed, 0 issues. |
| `go vet ./...` | Passed. |
| `go test -race ./...` | Passed. |
| `git diff --check` | Passed after documentation and handoff updates. |
| Docs/config/deployment review | Passed by source and prior-step evidence review; current README, `.env.example`, requirements, architecture, hardware, vocabulary, integration docs, Dockerfile and docs index reviewed for scope and contradictions. |
| `storage-modes`, `stage-5.3`, Linux integration/container and systemd boot checks | Not rerun for this documentation-only step. Prior acceptance results are recorded in [5.1](refactor-2-step-5.1.md), [5.2](refactor-2-step-5.2.md), [4.2](refactor-2-step-4.2.md) and [4.3](refactor-2-step-4.3.md). No systemd boot or physical-device evidence is claimed. |

## Persistence / recovery and limitations

No production code, configuration schema, descriptor or SQLite format changed.
The Dockerfile change is comment-only. No production allocation, credentials,
or persistent state was created or modified. Documentation directs operators to
preserve existing state and mirror files during investigation; it does not
recommend discarding state or claim that total state loss can always be detected.

The Docker command snippets and systemd recipe are deployment guidance, not
evidence of a production-host or boot run. No Pi/device, Linux host-bind,
physical power-loss, full-envelope or multi-day acceptance is claimed.

## Remaining / next invocation

No same-ID gate remains. **5.3 passed.** No successor is authorized; there is
no next eligible execution ID in this plan. Further target-device, boot,
host-bind, power-loss, full-scale or long-run validation would require a
separate explicit request.

Orchestration round: **1**

Round progress: Published separate mode-specific deployment/configuration
guidance and the revised DATA6 operator-intervention contract; corrected stale
implementation claims; passed lint, vet, race and diff checks.

Next round: **none** — selected ID 5.3 passed; no successor was run.

### Orchestration history

- Round 1: added deployment guidance, revised DATA6 closeout and corrected
  current-state docs; common gates passed; checkpoint none; next eligible none;
  outcome **passed**.

**STOP: no other ID executed.**
