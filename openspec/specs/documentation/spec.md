# Documentation Specification

## Purpose

Help a low-experience user run a local Nextcloud mirror and an integration
developer build around ncsync safely, with the least necessary reading.
Keep one authoritative explanation per topic rather than duplicating guides.
The accepted implementation is the public Jekyll site in `docs/` and the short
GitHub/GHCR README; documentation requirements do not imply unmeasured runtime
or device guarantees.

## Requirements

### Requirement: Audience-oriented information architecture
The site SHALL distinguish **Run ncsync**, **Build an integration**, and shared
**Reference** material. Users SHALL find installation, everyday tasks, and
symptom-led troubleshooting. Developers SHALL find executable integration,
supervision, storage, monitoring, and synchronization behavior before upstream
contribution details. Navigation SHALL provide a route home and identify the
current page/section without relying on color alone.

#### Scenario: First-time user
- **WHEN** a user arrives at the homepage
- **THEN** they can determine what ncsync does, its important limits, installation prerequisites, and the available installation route without reading architecture or contributor workflow material.

#### Scenario: Integration developer
- **WHEN** an add-on, router-app, or supervisor author opens the developer entry point
- **THEN** the guide starts with the CLI/configuration/status lifecycle, not cloning, installing Go, or learning the project's AI workflow.

### Requirement: Documentation ownership and a minimal README
Human user and integration guides SHALL live on the public documentation site.
Each detailed explanation, setting/default table, and deployment recipe SHALL
have one canonical home; other pages SHALL link to it. Necessary introductory
facts and warnings immediately before risky actions MAY be repeated.

The root README SHALL be a short GitHub/GHCR introduction containing the
product purpose, platform/image identity, essential one-way/mirror warning,
documentation entry points, project links, and license. It SHALL NOT contain
copied deployment scripts, configuration tables, or contributor/agent workflows.
README links SHALL be absolute HTTPS links usable outside the repository.

Permanent AI-agent requirements and process documentation SHALL live in
`openspec/`; public pages MAY point to them but SHALL NOT reproduce them.
Infrequently needed contributor, implementation, test-runner, and packaging
details SHALL use focused GitHub links rather than parallel public manuals.

#### Scenario: Finding a setting or command contract
- **WHEN** a reader needs a default, environment override, exit code, or status field
- **THEN** shared configuration, command, and status references provide it; task guides link there instead of maintaining duplicate exhaustive tables.

#### Scenario: Reading the README on GHCR
- **WHEN** a reader sees the README outside GitHub's repository page
- **THEN** its links still lead directly to installation, integration, specifications, releases/support, and licensing without needing repository-relative URL resolution.

### Requirement: Complete and safe user journey
The recommended installation SHALL be one coherent Linux ARM64 Docker +
systemd route ending with first synchronization, automatic startup, and a
progress check. It SHALL explain prerequisites, host/container paths,
substitutions, private app-password provisioning, isolated persistent storage,
explicit enrollment of new empty storage, and expected results at the relevant
steps. Optional diagnostics SHALL NOT interrupt the normal successful path.

Everyday tasks SHALL cover reader access, status/logs, start/stop/restart,
updates, password/settings changes, and safe help requests. Shared launch
settings SHALL be defined once and reused across setup/service commands.

#### Scenario: Beginner completes installation
- **WHEN** the guide is followed on a suitably provisioned host
- **THEN** the documented sequence reaches a supervised service, explains where downloaded files appear, and distinguishes a running process from current synchronization.
- **AND** the recipe preserves non-root, read-only-rootfs, capability-drop, private-secret, single-writer, and bounded-log safeguards.

#### Scenario: Supervisor settings are reviewed
- **WHEN** the canonical recipe is statically checked
- **THEN** Docker allows at least 30 seconds for stopping, systemd allows the container grace to complete, failed-process retries wait at least 30 seconds, SIGTERM cancellation is handled, and host journal retention is explicitly identified as host configuration.
- **AND** static checks are not represented as execution of systemd or a host reboot.

#### Scenario: Recovery or an identity change is uncertain
- **WHEN** storage, state, credentials, or identity fail validation
- **THEN** guidance preserves the whole allocation and does not prescribe re-enrollment, state deletion, broad permission changes, or unsupported repair.

### Requirement: Useful integration and behavior contracts
The integration guide SHALL explain provisioning, enrollment once, continuous
`serve`, monitoring, clean stop, retry/restart boundaries, upgrades, and
read-only reader access. It SHALL distinguish the CLI/configuration/status
surface from private sockets, databases, staging, and internal packages.
It SHALL NOT imply a published SDK or separately versioned status API.

Behavior/reference material SHALL explain one-way synchronization, incomplete
observations, file/encryption limits, deletion safeguards, independent content
audits, and the need for a historical backup. Status examples SHALL distinguish
process availability, reconciliation, and audit coverage.

#### Scenario: Monitoring an integration
- **WHEN** an integration reads status successfully
- **THEN** its guidance does not equate exit zero or a reachable local endpoint with current remote content, and unknown values are not treated as healthy.

#### Scenario: Deletion confirmation is pending
- **WHEN** status reports deletion confirmations
- **THEN** the reference identifies pending absence candidates, not completed deletions or a countdown, and the behavior guide owns the hold, restart, and clock explanation.

### Requirement: Honest platform guidance and actionable troubleshooting
Installation choices SHALL distinguish the Linux ARM64 target from measured
device compatibility and available packaged integrations. The site SHALL NOT
invent a Home Assistant add-on, router recipe, or platform certification.
Platform notices SHALL be reachable from the relevant symptom without requiring
an otherwise empty platform navigation hierarchy.

#### Scenario: Platform-specific setup is unavailable
- **WHEN** a reader looks for Home Assistant, RouterOS, or a particular Pi model
- **THEN** the site states what is and is not provided and links to applicable requirements rather than implying architecture alone establishes compatibility.

#### Scenario: Docker memory limits are unavailable
- **WHEN** an operator investigates a memory-controller or swap warning
- **THEN** guidance distinguishes requested Docker limits from application planning and actual cgroup enforcement, provides read-only initial checks and authoritative OS/Docker references, and avoids generic boot edits or destructive stress tests.

### Requirement: Portable URLs and preserved entry points
Jekyll navigation, assets, canonical URLs, and internal redirects SHALL work
both at the root and under a nonempty base path. Retired guide URLs SHALL
provide a redirect and a visible fallback link to the replacement page or
focused GitHub resource, without duplicating the retired guide.
Internal redirect targets and their fragments SHALL exist.

#### Scenario: Site deployed under a subpath
- **WHEN** the site is built with a base path
- **THEN** relative CSS font URLs, navigation, redirect destinations, and canonical URLs contain the base path exactly once.

### Requirement: Calm dark presentation and local typography
The site SHALL remain intentionally dark (`color-scheme: dark`), with a neutral
graphite canvas, restrained mineral-teal navigation accents, aqua article links,
and a visible warm-amber focus ring. Root tokens SHALL own surface, text,
semantic callout, interaction, and Rouge syntax colors. Syntax selector coverage
SHALL remain consistent; no light-theme override or theme-switcher dependency
is required.

Inter SHALL serve reading/interface text and IBM Plex Mono technical text,
using local WOFF2 assets, accurate variable/static weight declarations,
`font-display: swap`, and system fallbacks. Bundled font licenses and source
notices SHALL accompany the assets. No runtime third-party font request,
remote font import, or additional UI framework SHALL be required.
Typography SHALL retain comfortable reading size, line-height, and measure;
cosmetic refinements SHALL NOT require layout or responsive-behavior changes.

#### Scenario: Font loading fails
- **WHEN** local fonts cannot load
- **THEN** readable sans/monospace system fallbacks remain available and the page does not depend on successful font loading for access to content.

### Requirement: Accessible progressive enhancement
Normal text, muted text, links, code syntax, and callout text SHALL meet at
least 4.5:1 contrast on their actual surfaces. Large text and essential focus,
active-marker, and semantic-edge indicators SHALL meet at least 3:1.
Article links SHALL remain visibly underlined; current navigation SHALL have
non-color cues; keyboard focus SHALL remain obvious.

The site SHALL retain skip navigation, responsive collapsed navigation with
correct expansion state and Escape/focus return, keyboard-reachable overflowing
code/tables, optional heading links/page outlines, and accessible copy feedback.
Examples of output/diagrams SHALL NOT be presented as copyable commands.
Without JavaScript the documentation navigation/content SHALL remain usable.

#### Scenario: Narrow-screen reader
- **WHEN** navigation, long commands, tables, nested lists, or inline identifiers are viewed at narrow widths
- **THEN** content remains accessible without horizontal page overflow; intentionally overflowing regions remain independently scrollable and keyboard reachable.

### Requirement: Layered documentation verification
`scripts/check-docs.sh` SHALL remain the exact offline documentation-gate entry
point. Local checks SHALL use a provisioned digest-pinned Jekyll/HTML Proofer
container, read-only sources, and disposable output without installing host
Ruby/Bundler/Node/npm or modifying application/docs implementation files.
Python standard-library checks MAY validate generated artifacts and local
source contracts. Cloudflare's hosted Bundler/Jekyll build is a separate
deployment environment, not evidence that the local gate ran.

The gate SHALL build root/subpath variants and reject broken pages, supported
fragments, HTML assets, relative CSS/font assets, internal redirect targets,
incorrect canonical URLs, and unresolved Liquid. README links to public routes
and known GitHub repository targets SHALL be validated locally without
requesting external sites. Positive and negative fixtures SHALL establish
that rejection paths fail for the intended reason.
The static theme check SHALL evaluate the configured token pairs for text,
syntax, callouts, focus and active navigation; it SHALL NOT be presented as a
browser-based accessibility or interaction review.

#### Scenario: Checks follow documentation consolidation
- **WHEN** README material moves to its canonical public guide or a guide becomes a redirect
- **THEN** tests follow the canonical source and preserve the underlying safety contract rather than forcing old headings, duplicate prose, or retired recipe copies back into the README.

#### Scenario: Documentation task evidence is recorded
- **WHEN** the workflow gate records `scripts/check-docs.sh`
- **THEN** its `documentation-build` / `host-toolchain` classification and successful exact-command evidence remain required; a missing tool, skipped build, or failed check is not a pass.

#### Scenario: A visual or interaction change is accepted
- **WHEN** presentation or progressive-enhancement behavior changes
- **THEN** browser review covers home/user/developer pages, desktop/narrow widths, focus/link states, code/tables/callouts, and font failure; browser evidence is reported separately from static build/link/contrast checks.

#### Scenario: Tooling or runtime evidence is absent
- **WHEN** Docker, the pinned image, browser tooling, or target-device verification is unavailable
- **THEN** the corresponding check is reported as unavailable/not run, and a successful site build does not claim usability, external-link freshness, application correctness, systemd execution, or device/resource validation.
