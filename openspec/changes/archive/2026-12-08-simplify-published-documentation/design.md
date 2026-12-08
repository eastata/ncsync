# Design

## Context

README and three usage guides refer to `ncsync:local`; the getting-started and
deployment guides and README instruct application-image builds. The site
configuration has a placeholder URL. The existing README launcher test
hard-codes the old image. The integration runner actually builds local test
images; the release workflow publishes an ARM64 image when its release
conditions are met.

## Goals / Non-Goals

Use the published site and official image in reader-facing guidance, simplify
where practical, and preserve accurate, safe setup and developer instructions.
Do not change application behavior, the workflow, infrastructure, dependencies,
or test-runner behavior; add no documentation tests.

## Decisions

- Use `https://ncsync.eastata.com` for the README entry point and site
  configuration. Keep internal site navigation relative and subpath-compatible.
- Replace local application-image build steps with
  `docker pull ghcr.io/eastata/ncsync:latest` and use that full reference in
  production examples. `latest` is mutable and a local cached image is not
  necessarily current; do not imply automatic updates or validate an image
  before it exists. Preserve the ARM64 target, shell-free image, secure mounts,
  single-writer safeguards, and status/recovery caveats.
- Link the developer-facing production build explanation to
  `.github/workflows/release.yml` rather than maintaining another recipe.
  Keep the local Compose runner description truthful: it builds the checked-out
  application for integration testing, not the published image.
- Keep the pinned Jekyll tool image and preview/build instructions: they are
  required independently for offline documentation validation and are not
  production image version recommendations.
- Change only the old image literal in the existing README launcher assertion.
  This preserves the existing check without adding a documentation test or
  weakening its safety assertions.

## Risks / Trade-offs

- The planned edit to `internal/deployment/documentation_test.go` is not
  ignored by the release workflow: a push to `main` containing it can trigger
  that workflow, even though README and `docs/` edits alone are ignored. The
  intended PR merge should initiate the first release, but does not guarantee
  publication: semantic-release must calculate a valid version and the build,
  release and GHCR push must succeed. Without a valid version, the Docker build
  step fails; a successful release can publish versioned and `latest` tags and
  run GHCR cleanup. This plan neither changes the workflow nor performs a merge
  or release. Image availability and package visibility remain unverified; docs
  must not assert they have been verified.
- `latest` favors simplicity over reproducibility; explicitly pulling retrieves
  the current published tag but does not update an already running container.
- Offline site checks do not establish that external links or the GHCR image
  exist. Preserve this limitation rather than representing them as checked.
