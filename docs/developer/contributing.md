---
layout: default
title: Contribution workflow and site build
permalink: /developer/contributing/
---

# Contribution workflow and site build

Use the project `ops-*` skills in the primary session to guide changes through
the high-level sequence below. The OpenSpec CLI helps inspect and validate
change artifacts; follow the skill prompts for the appropriate commands and
phase. The [workflow specification](https://github.com/eastata/ncsync/blob/main/openspec/specs/workflow/spec.md)
and [engineering specification](https://github.com/eastata/ncsync/blob/main/openspec/specs/engineering/spec.md)
are authoritative for process and engineering constraints. This overview does
not restate their detailed rules.

1. **Plan — `ops-plan`:** Find the permanent requirements relevant to the work
   and shape a change proposal, design, and bounded implementation tasks.
2. **Review — `ops-review`:** Review the planned artifacts and validate the
   change before implementation begins.
3. **Apply — `ops-apply`:** Implement the approved tasks and gather the checks
   and evidence required for the change.
4. **Archive — `ops-archive`:** Once the change is complete and accepted, archive
   its proposal and record.

In a source checkout, permanent specifications live under
`openspec/specs/`; active proposals and designs are under `openspec/changes/`,
and completed history is under `openspec/changes/archive/`. These are
repository-only source paths, not generated-site URLs. The project skills are
in `.opencode/skills/` in the checkout.

For component orientation, see [Repository and architecture]({{
'/developer/architecture/' | relative_url }}). For the test categories and
their prerequisites, see [Tests and troubleshooting]({{
'/developer/testing/' | relative_url }}); start with [Developer getting
started]({{ '/developer/' | relative_url }}) for checkout and toolchain setup.

The site's source is under `docs/`; `scripts/check-docs.sh` builds root and
subpath variants with a pinned prebuilt Jekyll image, then checks generated
local links, assets and fragments without requesting external URLs. Docker and
the pinned image are prerequisites. The script uses read-only repository
inputs and removes its private scratch output on exit.

The checker does not verify external-link availability or freshness. Its
README-link check confirms that local source paths exist, not that their
fragments work. Automated checks also cannot establish that examples are safe
for a particular system, that a device is compatible, or that the guides are
clear in actual use; review examples and external references manually. These
checks are not independent user testing or runtime/hardware validation.

## Third-party notices

For production image build and release details, see the
[release workflow](https://github.com/eastata/ncsync/blob/main/.github/workflows/release.yml).
The production image collects the reviewed Linux ARM64 binary notices during
its build. To prepare notices for a standalone binary, follow
[the repository's third-party notice instructions](https://github.com/eastata/ncsync/blob/main/third_party/README.md)
and distribute the resulting directory with the binary. Dependency and Go
toolchain changes require a fresh license review; the image build rejects
changes to the reviewed linked module versions. The distroless base and
development-only images have separate licensing considerations.

See [Developer getting started]({{ '/developer/' | relative_url }}) and the
[project's Usage guides]({{ '/usage/' | relative_url }}).
