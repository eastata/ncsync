---
layout: default
title: Local development stack
permalink: /developer/local-stack/
---

# Local development stack

This repository provides a disposable Compose integration runner, not a
persistent local development stack. It exercises the application against a
temporary Nextcloud environment; it is not an interactive environment to keep
running between sessions and does not prove host boot or systemd behavior.

## Prerequisites and run

Run the integration suite from the repository root on Linux ARM64 or macOS
ARM64 with Docker (Docker Desktop on macOS), Docker Compose v2, OpenSSL, network
access to the required container images and Go dependencies, and the Go version
pinned by `.go-version` and `go.mod`. Invoke the runner with:

```sh
scripts/integration.sh
```

The runner assigns the invocation a unique Compose project, creates a temporary
environment file with random credentials, and starts disposable Nextcloud,
MariaDB, Redis, and Caddy TLS-proxy services. It builds the application
containers and initializes the isolated test allocation and credentials.

## What it checks

The runner uses the read-only fixtures in `integration/fixtures/`. It publishes
`polling.txt` to the test Nextcloud, enrolls ncsync, performs a one-shot sync,
and compares the synchronized bytes with the fixture. It then updates the
remote file with `restart.txt`, runs further one-shot passes, and verifies the
updated bytes across fresh process runs.

It also starts the default, minimal, and max container profiles with the
enrolled volume. For each profile it checks effective container settings,
readiness, graceful stop, restart with persisted enrollment and data, and ready
offline status. These are the scenarios covered by the current runner.

It does **not** exercise push notifications, outages, interrupted transfers,
device validation, or soak behavior. Those are not established by a successful
integration run.

## Failures and cleanup

If a run fails, check the prerequisites above and review the output from the
failing runner or Compose operation to identify where it stopped. The runner's
cleanup trap tears down that invocation's Compose project, volumes, locally
built images, and temporary credentials on exit. This environment is for
disposable test data only; never use production data or credentials with it.

For the separate test categories and their limits, see
[tests and troubleshooting]({{ '/developer/testing/' | relative_url }}).
For contributor orientation, see the
[developer overview]({{ '/developer/' | relative_url }}).
