# Proposal

## Why

The production supervision example lacks complete resource profiles and
Docker-runnable lifecycle checks. M7 should be verifiable using the available
macOS Docker environment without implying that a host boot was tested.

## What Changes

- Document secure single-container supervision and runnable default, minimal and
  larger-budget max profile settings.
- Check recipe parameters and exercise representative container startup,
  restart and graceful shutdown using disposable Docker integration fixtures.
- State explicitly what the tests do not establish, including real host boot,
  systemd behavior and larger-budget performance.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `operations`: Specify the profile recipe and Docker-runnable evidence for
  supervised deployment.

## Impact

User-facing deployment documentation, focused recipe tests, the existing
disposable Compose functional suite and its ordered test plan. No production
sidecars, schema changes, uncapped-memory mode or performance claims are added.
