# Design

## Context

The README has a static systemd example and hardened Docker enrollment example;
the Compose runner tests one-shot synchronization, not long-running supervision.
The application accepts budgets above 1 GiB, but R2 performance is unproven.
Docker Desktop provides Linux ARM64 containers, not a tested target host boot.

## Goals / Non-Goals

**Goals:** Supply runnable secure profile settings and practical automated
evidence without new hardware, VMs, reboots or privileged containers.

**Non-Goals:** Real systemd or host-boot testing, proving restart-delay timing in
systemd, R2 performance benchmarks, profile acceptance/soak claims, production
Compose or changes to application memory behavior.

## Decisions

1. Extend the existing README's single-container Docker/systemd recipe. The
   default sets a 1 GiB application budget and hard container limit; minimal sets
   256 MiB, one CPU, 1 MiB/s aggregate and 64 KiB/s audit; max explicitly sets
   a 2 GiB budget and a 2 GiB hard container limit, with no CPU or bandwidth
   ceiling. These are ceilings, not reservations or measured envelopes. An
   omitted budget is always 1 GiB. Use read-only configuration and secret
   mounts, persistent allocation, read-only root, dropped capabilities,
   no-new-privileges and non-root UID. No runtime shell or sidecars are needed.
2. Add a small host-unit test to inspect the maintained recipe for profile and
   supervisor settings, and run existing config package tests. It checks
   documentation consistency, not systemd execution. This is preferable to a
   separate VM, host reboot or a falsely equivalent systemd-in-container test.
3. Extend `scripts/integration.sh` and the disposable Compose fixture: for each
   profile start `serve`, inspect the actual container security and profile
   configuration, stop gracefully with at least 30 seconds allowed, restart
   against the same enrollment/volume, check fixture bytes and offline status.
   Assertions must establish clean termination rather than merely accept Docker
   reporting a stopped container; bounded waits must fail on timeout. Use the
   existing isolated project and secret setup, unique resources and its cleanup
   trap. Inspect effective limits and mounts without printing secret values.
   Do not infer real boot, systemd behavior, fault recovery or performance from
   Docker lifecycle results. Retain the original ordered integration scenarios.
4. Keep Go tests fast and Docker-free. Test actual container behavior only in
   `scripts/integration.sh`, on local Docker/Compose. The Linux storage suite
   remains a separate Linux gate and is not replaced by Compose.

## Risks / Trade-offs

- [Host supervision is not executed] → Static checks cover settings only; README
  and test plan explicitly state that systemd and boot remain unverified.
- [Profile checks can drift from the README] → Assertions inspect documented
  settings and actual Docker container configuration, without exposing secrets.
- [Container hard limits may be too small for some workloads] → Preserve the
  existing caveat that profiles are unvalidated targets, not guarantees.
- [Functional resources may outlive failures] → Reuse isolated project naming
  and cleanup on success, failure and interruption; never touch other projects.

## Migration Plan

Documentation and tests only; existing deployments and state do not change.
Operators can continue their current configuration. Reverting the examples and
tests does not require state or configuration migration.
