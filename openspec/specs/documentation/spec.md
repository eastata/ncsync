# documentation Specification

## Purpose

Provide accessible, reliable guides for operators of the mirror and contributors
to the project, without mistaking goals for verified behavior.

## Requirements

### Requirement: Navigable portable site
The repository SHALL provide a Jekyll documentation site with discoverable Usage
and Developer sections, local build and serve instructions, and links that work
at the site root and under a deployment subpath.

#### Scenario: First-time visitor
- **WHEN** a visitor opens the site home or any guide
- **THEN** navigation identifies the operator and contributor guides and provides a route back to the home page.

#### Scenario: Site built under a subpath
- **WHEN** the site is built with a nonempty base path
- **THEN** local navigation and assets resolve beneath that base path.

### Requirement: Independent documentation toolchain
Site building, preview and documentation checks SHALL run in a pinned,
prebuilt container without installing Ruby, Bundler, Node or npm on the host.
The site SHALL not require changes to application code, application dependencies
or existing application tests.

#### Scenario: Building documentation
- **WHEN** a contributor builds or checks the site with the provisioned container image
- **THEN** the site is built without modifying application files or tests or installing a host language toolchain.

#### Scenario: Checking generated links
- **WHEN** documentation checks run against root and subpath builds
- **THEN** missing local pages, assets and supported fragments fail the check without contacting external sites.

#### Scenario: Tooling is unavailable
- **WHEN** Docker or the required pinned image is unavailable
- **THEN** the documentation build and checks are reported as not run or failed, not as passing.

### Requirement: Platform and device guidance
Usage SHALL provide a discoverable, extensible area for hardware- and
platform-specific guidance, initially containing Raspberry Pi notices.

#### Scenario: New platform guidance is unavailable
- **WHEN** a platform has no verified guide
- **THEN** the site does not imply it is supported or link to a nonexistent guide.

#### Scenario: Raspberry Pi operator finds a device notice
- **WHEN** a reader browses platform-specific guidance or the relevant troubleshooting symptom
- **THEN** the reader can find Raspberry Pi notices and navigate back to general setup and troubleshooting.

### Requirement: Reader-oriented content
The site SHALL provide complete, human-oriented guides organized around operator
and contributor needs, with clear explanations, consistent terminology, safe
examples and links between prerequisites, related topics and next steps. Usage
SHALL be understandable to readers with little technical experience.

#### Scenario: A reader is new to the product
- **WHEN** a first-time reader starts at the site
- **THEN** the site explains what the mirror does and does not do and provides an understandable route through setup, operation and troubleshooting.

#### Scenario: A beginner follows setup
- **WHEN** a reader with little technical experience follows the recommended setup
- **THEN** the guide explains necessary terms, prerequisites, substitutions, expected results and safety warnings at the relevant steps, linking optional details separately.

#### Scenario: A reader seeks a specific answer
- **WHEN** a reader opens a configuration, behavior, operations, troubleshooting or contributor guide directly
- **THEN** the guide gives enough context to use it and links to relevant prerequisites and related information.

### Requirement: Safe operator journey
The Usage guides SHALL cover prerequisites, installation, authentication,
enrollment, supervised deployment, configuration, storage, resources, operation,
status, logs and troubleshooting with safe, consistent examples.

#### Scenario: New operator provisions a mirror
- **WHEN** an operator follows the setup sequence
- **THEN** the guide distinguishes host and container paths, uses placeholder credentials and an existing isolated allocation, and explains the checks and their limits.

#### Scenario: Recovery is uncertain
- **WHEN** storage identity, state, authentication or capacity fails
- **THEN** guidance preserves the mirror and private state and does not prescribe destructive reset or unsupported repair.

### Requirement: Understand synchronization
The guides SHALL explain one-way synchronization, incomplete observations,
deletion safeguards, status and the need for an independent historical backup.

#### Scenario: Deletion confirmation is pending
- **WHEN** a status snapshot reports deletion confirmations
- **THEN** the guide identifies the field as a count of pending absence candidates, not completed deletions or a countdown, and explains the normal and bulk holds and restart and clock effects.

### Requirement: Actionable troubleshooting
Troubleshooting SHALL address common operating failures with safe checks,
limitations and next steps, including version-aware Raspberry Pi memory-limit
diagnosis supported by authoritative upstream references.

#### Scenario: Docker reports missing memory limit support
- **WHEN** a Raspberry Pi operator investigates the warning
- **THEN** the guide distinguishes the application planning budget from Docker's hard limit, checks active boot arguments and the applicable cgroup hierarchy, addresses conflicting settings and explains safe reboot and post-change verification without claiming a universal fix.

### Requirement: Contributor onboarding
The Developer section SHALL describe repository layout, building, categorized
tests, integration prerequisites and contribution workflow, linking to OpenSpec
for authoritative constraints rather than duplicating internal specifications.

#### Scenario: Contributor selects a test
- **WHEN** a contributor looks for verification instructions
- **THEN** the guide distinguishes host unit, Linux storage, local workflow and disposable Compose checks, their prerequisites and coverage limitations.

#### Scenario: Contributor runs the local stack
- **WHEN** a contributor follows local integration guidance
- **THEN** it explains the existing disposable runner, prerequisites, available diagnostic output, automatic cleanup and limitations without claiming a persistent interactive stack exists.

### Requirement: Accurate and maintainable documentation
The documentation SHALL match the current implementation and examples, label
unverified deployment and resource claims, and include automated consistency,
site-build and local-link checks.

#### Scenario: Source and documentation differ
- **WHEN** code, tests or measured evidence support less than a specification's aspiration
- **THEN** guides describe the current evidence and limitations instead of asserting the aspiration was verified.

### Requirement: Published documentation and production image
The README and guides SHALL direct readers to the published documentation and
use the official latest ncsync image for production examples, without requiring
a local application-image build.

#### Scenario: Operator starts installation
- **WHEN** an operator follows the recommended setup
- **THEN** the guide identifies `https://ncsync.eastata.com` and uses `ghcr.io/eastata/ncsync:latest`, with Linux ARM64 and existing safety limitations stated accurately.

#### Scenario: Contributor seeks production build details
- **WHEN** a contributor needs to understand production image building
- **THEN** the documentation points to the release workflow rather than duplicating its build procedure.

#### Scenario: Contributor runs local integration
- **WHEN** a contributor reads the local integration instructions
- **THEN** the guide accurately distinguishes its locally built test images from the published production image.
