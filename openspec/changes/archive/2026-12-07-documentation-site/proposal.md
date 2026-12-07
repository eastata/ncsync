# Proposal

## Why

The project needs a complete, human-oriented documentation site: a clear
structure and practical content that help people understand, install, operate
and troubleshoot ncsync, and help contributors work on it. The current README
combines these journeys in one long document and does not provide a navigable
guide to the whole product.

## What Changes

- Build a complete Jekyll site in `docs/`, organized around a first-time
  operator's journey and a practical Developer section, with clear navigation
  and standalone, cross-linked guides. Usage targets people with little
  technical experience: keep the main path simple and move optional detail to
  reference or troubleshooting pages.
- Cover prerequisites through installation, credentials, enrollment,
  configuration, deployment, storage safety, resources, synchronization,
  everyday operations, status, logs and troubleshooting. Include accurate,
  safe examples and clearly identify limitations and unverified behavior.
- Address deletion confirmation and Raspberry Pi memory-limit diagnosis as
  specific details within the broader behavior and troubleshooting guides,
  not as the purpose or primary focus of the site.
- Include a Usage section for platform- and hardware-specific guidance,
  initially containing Raspberry Pi notices and extensible to other platforms.
- Provide contributor onboarding, local build and serve instructions, and
  portable site links for root and subpath deployments. Explain how to run and
  troubleshoot the existing disposable local development stack and its limits.
- Retain the existing README recipes and their exact tested assertions; add a
  source-guide entry link only if it does not disturb existing tests. Validate
  site quality, consistency and links independently of application tests.
- Use a pinned ready-made Jekyll container for building, previewing and
  documentation checks; no host Ruby, Bundler, Node or npm installation.
- Amend engineering's documentation rule to permit contributor-facing guides,
  while retaining internal constraints and specifications in OpenSpec.

## Capabilities

### New Capabilities

- `documentation`: Operator and contributor documentation, safety, navigation
  and portable site builds.

### Modified Capabilities

- `engineering`: Allow practical contributor guides in `docs/` alongside
  end-user guides without moving internal operational constraints from OpenSpec.

## Impact

Documentation and documentation-only build configuration/checks change. Do
not add application packages, change application code, its dependencies or its
existing tests, or modify production deployment. Docker and a pinned prebuilt
image are required for the site; pulling the image requires network access. The
image contains its own tools and caches must not modify the application checkout.
Existing project-wide validation remains required separately under engineering.
The prior execution was explicitly rolled back and its evidence retained;
the revised plan requires fresh review before implementation. Workers cannot
change workflow controls or discard execution evidence.
