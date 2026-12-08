# Proposal

## Why

The documentation assumes operators build their own image and does not direct
readers to the published documentation site. The official image and site provide
a simpler starting point.

## What Changes

- Point readers to `https://ncsync.eastata.com` and use
  `ghcr.io/eastata/ncsync:latest` for production image examples.
- Replace application-image build instructions with pulling the official image;
  point contributors to the release workflow for production build details.
- Shorten duplicated guidance where practical while preserving operational
  safety and the actual behavior of the local integration runner.
- Make the minimum existing README test assertion update needed for the changed
  image reference; do not add documentation tests.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `documentation`: Present the published site and official current production
  image as the primary entry points.

## Impact

README, the documentation site and its configuration, and one existing
documentation assertion. No application behavior, release workflow, deployment
infrastructure or documentation build tooling changes. Merging the PR to
`main` with the assertion change is intended to initiate the first release;
publication remains conditional on the existing release workflow succeeding.
