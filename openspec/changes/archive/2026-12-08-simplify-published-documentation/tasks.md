# Tasks

Documentation-only behavior change: no application or workflow changes and no
new documentation tests. The sole test edit is the existing README assertion's
image literal. Preserve safety guidance and the documented integration runner's
actual behavior. No worker may edit workflow controls or permanent specs.
The test file is not ignored by the release workflow; a push containing it to
`main` can trigger the workflow. The intended first release on PR merge depends
on a valid semantic-release version and successful build, release and GHCR push;
it is not guaranteed or performed by these tasks.

Documentation checks require a local Docker daemon, the preprovisioned pinned
Jekyll image specified by `scripts/check-docs.sh`, and writable disposable
scratch space. Image acquisition may require network access; the check itself
runs offline with read-only inputs. Do not install Ruby, Bundler, Node or npm
on the host.

## Implementation

- [x] T01: Update README image and site references
  Scope: `README.md`, `internal/deployment/documentation_test.go`
  Acceptance: Link the published site, replace local production-image builds and all `ncsync:local` commands with the official `ghcr.io/eastata/ncsync:latest` pull and references, and simplify relevant text while preserving tested launcher, profile and storage safety guidance. Update only the existing launcher's image literal assertion; add no tests or application changes.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/deployment`

- [x] T02: Update site guides and canonical URL
  Scope: `docs/**`
  Acceptance: Set the site URL to `https://ncsync.eastata.com` and visibly identify that published site in the recommended getting-started guide; replace production `ncsync:local` and application-image build instructions throughout guides with the official latest image and pull step. Simplify relevant prose; retain ARM64, storage, credentials, supervision and recovery caveats, and explain that pulling does not update a running container. Point developer production-build guidance to `.github/workflows/release.yml`, while accurately retaining the locally built Compose test images and pinned documentation toolchain. Preserve root and subpath navigation and avoid claims of verified image publication or external-link availability.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

- [x] T03: Reconcile documentation
  Scope: `docs/**`, `README.md`
  Acceptance: Compare the proposal and implemented changes with `docs/`; update affected guides or record why no update is needed; build the site. Review all README and site image and site references for consistency, simplicity and safe operator guidance; preserve the separate local test and documentation-build toolchains.
  Category: documentation-build
  Environment: host-toolchain
  Validation: `scripts/check-docs.sh`

## Final validation

- `scripts/check-docs.sh`
- `go vet ./...`
- `make lint`
- `make workflow-test`
- `go test -race ./...`
- `scripts/integration.sh`

The documentation build uses the host-toolchain prerequisites above. Vet and
lint require the pinned Go toolchain and repository-pinned linter;
`make workflow-test` is host workflow-control with Python. The full Go test is
host-unit and, only on Linux, linux-storage. The milestone Compose functional
suite requires a supported Linux ARM64 or macOS ARM64 host, local Docker and
Compose v2, OpenSSL, outbound access for images and Go dependencies, and
disposable resources. Report missing prerequisites and unrun checks accurately.

## Linux validation

- `go test -race ./...`

Run on Linux to include guarded-storage regressions; native Linux does not
require Docker for this check. A macOS run cannot count skipped Linux tests as
passing; a local Linux environment may be used.
