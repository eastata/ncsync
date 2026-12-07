---
layout: default
title: Tests and troubleshooting
permalink: /developer/testing/
---

# Tests and troubleshooting

Use the Go version pinned by `.go-version` and `go.mod` (**1.27.4**). The
Makefile verifies this with `make check-toolchain`. These checks cover different
behavior and need different environments; choose the relevant category rather
than treating one successful command as evidence for another.

## Docker-free Go tests

Run tests for changed packages first, for example:

```sh
go test -race ./internal/config
```

For all Go packages on the current host:

```sh
go test -race ./...
```

These commands need the pinned Go toolchain and Go module dependencies, but no
Compose stack. The all-package command includes Linux-only guarded-storage
tests when run on Linux; macOS excludes those tests, so a macOS result does not
verify that behavior. Use Linux for that category below.

`make test` checks the toolchain and runs `go test -race ./...`. `make check`
adds repository lint, vet, and workflow-control checks; it does not run the
Compose integration suite or documentation build.

## Linux guarded-storage tests

On Linux, the focused storage regression and related package tests can be run
with:

```sh
go test -race ./cmd/ncsync ./internal/config ./internal/diagnostics
```

This exercises guarded storage and local recovery scenarios without Docker,
Nextcloud, device mounts, or elevated capabilities. It does not simulate
physical power loss or contact an external service. Run it on Linux: build-tag
exclusion on macOS is not a pass.

## Local workflow-control tests

Run:

```sh
make workflow-test
```

This uses Python 3 and deterministic tests with mocked OpenCode APIs; it does
not contact a live provider and is separate from application tests. It is part
of `make check`, but is not included in the GitHub Actions application suite.
The current GitHub Actions job runs vet, lint, `go test -count=1 -race ./...`,
and `scripts/integration.sh` on Linux ARM64; it does not run this workflow test
or the documentation build.

## Disposable Compose integration

For the end-to-end functional suite, use Linux ARM64 or macOS ARM64 with a
working local Docker daemon, Docker Compose v2, `openssl`, network access to
container images and Go dependencies, and the pinned Go toolchain. Run:

```sh
scripts/integration.sh
```

The script creates its own disposable project, credentials, and volumes,
starts the test Nextcloud and supporting services, builds the application
images, then checks enrollment, synchronization, restart behavior, and the
documented container profiles. It tears down its resources automatically on
exit. This is the Compose functional suite; it is not replaced by Go tests.
The current runner does not cover every outage, interrupted-transfer, or
long-running/soak scenario.

## Documentation site build

Run the site checker as a separate documentation build:

```sh
scripts/check-docs.sh
```

It requires local Docker and the preprovisioned digest-pinned
`jekyll/jekyll` image described in the [getting-started site instructions]({{
'/developer/' | relative_url }}#build-and-preview-this-site). Provisioning the
image may need network access; the check itself uses no network. It builds at
the root and a subpath, then checks local links, assets, and fragments. Jekyll
and HTML Proofer run in the container, with read-only source and disposable
output; do not install Ruby, Bundler, Node, or npm on the host for this check.

## Authoritative project guidance

For requirements beyond this quick test catalog, consult the permanent
[engineering specification](https://github.com/eastata/ncsync/blob/main/openspec/specs/engineering/spec.md)
and [workflow specification](https://github.com/eastata/ncsync/blob/main/openspec/specs/workflow/spec.md).
They are authoritative; this user-facing guide summarizes commands and does not
copy their internal rules.

See [local development stack]({{ '/developer/local-stack/' | relative_url }})
and [contribution workflow]({{ '/developer/contributing/' | relative_url }}).
