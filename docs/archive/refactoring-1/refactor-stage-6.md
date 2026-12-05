# Stage 6 — Platform delivery and scoped production acceptance

**Session rule:** execute only the selected ID, follow the
[overview](refactoring-plan.md) checks/handoff and **stop**. Gate 5 precedes 6.1;
each later ID requires its predecessor's local gate. Resume the same ID when
needed; never report an unperformed test as passed.

## Scope and evidence

Deliver a Linux `arm64` Docker image for Apple Silicon Docker Desktop and
Raspberry Pi 5 with 64-bit Raspberry Pi OS. Both use the same architecture.
Do not build amd64 or arm/v7 images, add GitHub Actions, or implement or validate
RouterOS, Home Assistant or other supervisors. Production uses Docker with
container start/stop managed by a systemd unit; provide a recipe without installing
or testing the unit on the Pi. Compose remains development/integration-only.

All physical-device tests are waived for this milestone: there is no dedicated
test disk on the Pi. Use the Mac, Docker Desktop Linux containers, deterministic
fault injection and existing isolated real-Nextcloud evidence. Never use a real
production Nextcloud server or data. No 4 TiB live-content I/O, long-running tests,
physical reboot, power cut, disk removal/remount or hardware stress tests are
required. Existing relevant evidence can be reused without rerunning a passing
test unless changes or a specific unresolved concern justify it.

If the user later chooses to run an optional live test, it is manual: supply
numbered steps, expected results, safe cleanup and the exact redacted output to
report, then wait for the user. No agent SSH, package installation or host changes;
use only Docker, Docker build, read-only common Linux commands and test files in
`/data/ncsync/` (Docker's normal image/container storage is allowed). Do not
require such a test to pass this milestone. Do not change the current filesystem-
root volume contract as a workaround: shared-filesystem subdirectory support is a
[separate subsequent milestone](../refactoring-2/refactor.md). In particular, scoped
acceptance does not claim the user's `/data/ncsync/` production layout is supported.

## 6.1 — Reproducible Linux image

Produce a pinned-dependency, CGO-free `linux/arm64` image. Check clean builds,
non-root/read-only-root operation, private trust roots, status/health and shutdown
behavior and persistent-volume assumptions with isolated Linux fixtures. Record
builder/base versions, architecture and image IDs/digests.

Preserve standard OCI/Docker image and index/manifest conventions so future
architectures can be added without changing consumers' references. Document future
`ghcr.io/<owner>/<image>:<tag>` names, immutable version/revision tags and an
optional moving release tag; use truthful OCI source, revision, version, creation
and license metadata when known at image/index level. Inspect a locally exported
OCI index/manifest and image labels; one tested platform is not a multi-architecture
image. Do not push, publish or create CI workflows. Run standard checks, hand off
and **stop before 6.2**.

## 6.2 — Docker deployment and systemd recipe

Provide a Raspberry Pi OS Docker recipe and systemd unit example for starting and
stopping the container. Cover the existing filesystem-root mount identity contract,
non-root permissions, private control and read-only consumer access, boot ordering,
graceful stop, restart/backoff, resource limits, status/health and bounded Docker
logs. External outages must not cause restart loops. Document later installation
without installing or modifying a host unit during this milestone.

Review the recipe/unit statically and test applicable Docker lifecycle, identity,
permissions, health and short log behavior with isolated Linux fixtures. Do not
claim Pi, actual systemd/boot or host log-retention testing. Run standard checks,
hand off and **stop before 6.3**.

## 6.3 — Bounded resource and performance evidence

Use existing step 1.2/5.3 evidence and, where needed, short, explicitly sized
isolated Linux workloads with real bytes. Cover representative initial/warm work,
enumeration, maintenance and recovery at 256 MiB/one core/no swap; review the
existing 1 GiB/2 GiB profiles and 2 GiB/4 GiB boundary evidence. Use focused
tests for configured limits and bounded admission. Do not rerun a long soak or
require full 4 TiB I/O.

Record fixture distribution, filesystem, Docker/Linux versions, effective limits,
elapsed time and available charged memory, CPU, throughput and status. Report
unavailable metrics. Small fixtures and simulations do not establish 4 TiB,
200,000-file, long-run or Pi performance. Run standard checks for changes, hand
off and **stop before 6.4**.

## 6.4 — Simulated interruption and recovery evidence

Review prior deterministic injected filesystem/protocol fault and isolated Linux
process/container interruption, identity and recovery evidence. Add focused short
isolated checks only for concrete gaps. Do not test physical power loss, reboot,
storage disconnection/remount or stress on a device. Simulated lost writes and
process kills are not physical power-loss evidence. Record untested Pi, filesystem
and boot behavior explicitly. Run standard checks for changes, hand off and
**stop before 6.5**.

## 6.5 — Final evidence and release documentation

Review every requirement and operational case against the revised
[evidence map](refactor-evidence.md), linking existing and new evidence and
classifying each as passed within scope, limited or unresolved. Address genuine
failures through the owning step rather than marking them passed. Document tested
Mac/Linux/Docker versions, image architecture, fixtures/limits and untested Pi,
physical, full-scale, long-run and actual systemd conditions. Provide current-
contract setup/enrollment, systemd/Docker configuration, storage sizing, secret
rotation, upgrade/rollback and short user examples; check feasible workflows on
disposable fixtures. Reconcile current architecture and README with delivery.

Run standard checks and review relevant existing isolated real-Nextcloud, image
and Linux evidence; rerun only when changes or a concrete gap warrant it. Write
the final handoff.

## Cumulative gate 6 and final stop

The gate passes when each step's scoped checks pass, each case has a justified
evidence classification, and no genuine failure in the tested scope remains
unresolved. Unperformed physical-device, systemd/boot, long-run and full-envelope
tests are documented limitations, not passing results and not blockers to this
scoped milestone. Record **scoped production acceptance**, not a full-envelope or
physically proven resilience claim. Stop; no commit, push, publication or further
implementation is authorized.
