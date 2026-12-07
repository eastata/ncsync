# Design

## Context

`docs/` has no existing site. The root `README.md` is the current operator
reference; `.env.example`, `docker-compose.yml`, `Dockerfile` and
`scripts/integration.sh` are not interchangeable production recipes.
`internal/deployment/documentation_test.go` asserts README wording. Preserve
that test and the README text it checks; copy or link recipes into the site
without moving or weakening those assertions.
The engineering documentation rule currently excludes contributor guides; its
delta changes only that boundary.

Code review anchors: `cmd/ncsync/cli.go` and `runtime.go` implement commands,
exit/status fields and live/offline status; `internal/config/` implements
schema/secret handling; `internal/state/repository.go` and
`internal/reconcile/reconciler.go` implement candidate and elapsed-time policy;
`internal/volume/`, `internal/resource/`, and `internal/transfer/` own storage
and resource limits. Representative tests include
`internal/config/secret_test.go`, `internal/diagnostics/diagnostics_test.go`,
`internal/deployment/documentation_test.go`, and
`cmd/ncsync/storage_linux_test.go`. Full-scale hardware, arbitrary power loss,
upgrade migration, seven-day soak and measured envelopes remain unverified.

The integration runner now contains profile startup, stop, restart and config
assertions, although the engineering functional-test narrative still calls that
extension planned. Describe what the runner actually attempts, without claiming a
run passed or actual systemd/boot coverage. Report this stale assessment for
separate maintenance; this documentation change does not alter test requirements.

## Goals / Non-Goals

**Goals:** Deliver the complete site, not merely a collection of special-case
notes: readers can discover the product, follow a coherent operator journey,
find focused reference and troubleshooting material, and onboard as
contributors. Write Usage for people with little technical experience: explain
necessary terms, give context and safe examples, and make each guide useful on
its own with links to prerequisites and next steps. Static output is deployable
both at `/` and a prefix.

**Non-Goals:** Change application source, existing application tests or
dependencies, change runtime behavior, publish a site or image, assert a
release/upgrade policy that does not exist, tune devices, modify workflow
controls, provision a real Nextcloud or test actual Pi reboot/systemd, or invent
recovery procedures. No remote/external-link availability is guaranteed.

## Decisions

### Site and information architecture

The primary design is the reader's path through complete content. The home page
introduces ncsync, its one-way mirror and limitations, and directs readers to
Usage or Developer. Usage covers the end-to-end operator journey, with separate
reference and problem-solving pages; Developer provides practical contributor
onboarding without becoming a second copy of OpenSpec. Navigation, readable
headings, linked concepts and consistent terminology make material discoverable
without expecting a first-time reader to know the codebase. Specific examples,
including deletion holds and Raspberry Pi cgroups, support these broader guides.

### Simplicity and progressive detail

Make Usage task-oriented and approachable without assuming familiarity with
Linux, Docker, Nextcloud app passwords or ncsync terminology. Start with a short
plain-language explanation and one recommended, complete setup path. For each
step state what the reader needs, where to run it, what to replace, what result
to expect and what to do if it fails. Explain unavoidable terms on first use.
Keep navigation labels and page headings descriptive, and show clear next steps.

Show essential safety and prerequisites at the point of action: the mirror is
not a backup, protect credentials, use an appropriate persistent allocation,
and understand potentially destructive changes. Do not hide these behind an
advanced link or simplify them away. Put exhaustive settings, optional profiles,
implementation details and unusual diagnoses in linked reference or
troubleshooting material; do not repeat technical caveats on every page.
Explain that real device compatibility and resource envelopes are not yet
validated where that matters. Keep the Developer section practical for
contributors without imposing the operator's level of simplification on it.

Use `docs/_config.yml`, a small local layout and CSS, and the pinned prebuilt
Jekyll image described below, without remote themes or additional Jekyll plugins.
Use Markdown front matter with stable explicit permalinks and Jekyll
`relative_url` for internal navigation/assets; never assume a GitHub Pages root.
The ordered Usage navigation is Overview, Getting started, Configuration and
resources, Deployment and storage safety, Synchronization behavior, Operation
and status, Troubleshooting, Platforms & devices, and Commands and settings
reference. The Developer navigation is Getting started, Local development
stack, Tests and troubleshooting, Repository and architecture, OpenSpec
contribution workflow, and site build instructions.

Use `index.md`, `usage/{index,getting-started,configuration,deployment,behavior,operations,troubleshooting,reference}.md`,
`usage/platforms/{index,raspberry-pi}.md`, and
`developer/{index,local-stack,testing,architecture,contributing}.md`. Navigation
is present on every page, and pages include next-step and cross-reference links.
Provide containerized build and serve instructions, including a `--baseurl`
deployment example and the Docker and image prerequisites.
The configured destination is disposable and outside sources; avoid publishing
secrets, repo-only material or dependency caches. Alternatives: bare Markdown
does not provide navigation/build semantics; a remote theme adds availability and
version assumptions.

If a README entry link is added, it points to source guides in the repository
without removing or altering the existing tested recipes. Site-internal links use
site paths rather than repository-relative `../` paths; links to OpenSpec from
the generated site use a configurable repository web URL/branch or explicitly
label a source-checkout path, never a link presumed to exist in the output.
Test generated root and `/ncsync-test` builds, relative URLs, assets and fragment
targets; root README source links are checked against checkout files separately.

| Reader need | Guide responsibility |
| --- | --- |
| Decide what ncsync does and where to begin | Home and Usage introduction: one-way mirror, backup limitation, prerequisites and links to setup |
| Provision and start | Getting started: install/build, credentials, storage, configuration, enrollment and first pass |
| Select and maintain settings | Configuration and deployment: complete reference, overrides, resource controls, Docker/systemd and storage safety |
| Understand results | Behavior and operations: synchronization, deletion, audits, status, logs and routine lifecycle |
| Resolve problems | Troubleshooting: symptoms, safe checks and limitations, with a linked Raspberry Pi memory-limit guide |
| Find device-specific information | Platforms & devices: Raspberry Pi notices now; add other platform guides only as supported and evidenced |
| Contribute or work on the site | Developer: layout, build, categorized tests, integration prerequisites, contribution workflow and local site build/serve |

### Platform and device guidance

Make Platforms & devices a discoverable section of Usage, linking back to the
general setup and troubleshooting guides. Initially it contains Raspberry Pi
notices, including the memory-limit case. It is an extensible structure for
future router operating systems and Home Assistant, not a support commitment:
do not create empty platform pages, imply their compatibility, promise dates, or
claim Raspberry Pi device/OS combinations were tested without evidence.

### Contributor journey

Explain the repository layout, pinned toolchain, focused and full checks, and
where to find the authoritative OpenSpec requirements and the project's
plan/review/apply/archive workflow. The local-stack guide describes the actual
disposable runner, local Docker/Compose and other prerequisites, isolated
fixtures, what it tests, how to diagnose startup or test failures from available
output, and automatic cleanup on exit. It must not present the runner as a
persistent interactive environment or invent unsupported troubleshooting
commands. A persistent interactive developer stack is outside this documentation
change unless separately requested; clearly state the current limitation.

### Operator journey

Follow a single set of placeholder paths and explain substitution explicitly:
Nextcloud HTTPS URL/account/relative root; app password created by the Nextcloud
user in their security settings, entered privately into a regular mode-0600
file readable by the mapped container UID, never in shell history or command
arguments. Config, allocation and secret bind sources must exist. Show image
build rather than claiming a published image; `check`, `enroll`, readiness,
`sync-once`, `serve`, status and logs with accurate exit results. Commands
executed in a running distroless container use `docker exec ... /ncsync`,
not a shell; stopped status uses a separate container with matching bindings
and no writer. Explain source identity, same-root lock, single writer and
non-overlapping allocation, reader-only `mirror/`, private `control/`, host
backing/mount risks and the 1 GiB/16-inode logical reserve, not a physical
quota. Do not suggest re-enrollment/reset on corrupt state. Bind-mounted secret
file replacement can leave a running container referencing the old inode;
instruct users to check their mount strategy and restart safely if needed,
rather than promise host-side atomic replacement becomes visible.

The deployment guide owns the existing non-root, read-only, cap-drop launcher,
systemd recipe, SIGTERM grace, restart delay and bounded Docker/journal logging,
and all three profiles. Differentiate Docker `--memory` and
`--memory-swap` from `NC_MEMORY_BUDGET`, Go soft limit, CPU quota versus
application concurrency, and wire vs application bandwidth. No resource profile
is a measured device envelope.

### Behavior and status: details to preserve

Deletion is off by default. When enabled, candidate evidence needs two
independent complete observations at least ten minutes apart, 24 hours normally
or a 72-hour bulk hold, and a completed scan started after the deadline: the
current implementation schedules a fresh full scan at expiry for **both** hold
types (`reconciler.go`), not only bulk. Bulk is currently triggered by more than
100 candidates, over 10% of owned entries, or an empty observed root with owned
entries. These are implementation details, not a user override. A restart resets
age/observations and a fresh full scan is scheduled; repeated short-lived
`sync-once` processes may therefore prevent elapsed proof. A significant
wall/monotonic clock discontinuity also resets proof; elapsed time alone is not
authorization. Explain reappearance, exclusions and inaccessible/encrypted
scopes, retention of unknown descendants and lack of exact deletion ETA.
`deletion_confirmations` is the count of durable absence candidates; it is not
the number of observations, deleted files, remaining hours or an approval knob.
`reconciliation_coverage`, audit coverage, missed counts, `readiness`,
`progress`, blocked reasons and external waits must not be conflated. Offline
status is existing-state inspection and may fail if SQLite recovery is needed.
Polling, full enumeration, push, and audits are not point-in-time snapshots;
a mirror is not historical backup.

### Platforms & devices: Raspberry Pi detail

The following is one device-specific notice, not a substitute for general
diagnosis, installation or operating guidance. Link it from both the Platforms
& devices section and the relevant troubleshooting symptom.

Cite the current [Raspberry Pi kernel command-line documentation](https://www.raspberrypi.com/documentation/computers/configuration.html#kernel-command-line),
[Linux kernel parameters](https://docs.kernel.org/admin-guide/kernel-parameters.html),
[cgroup v2 controller documentation](https://docs.kernel.org/admin-guide/cgroup-v2.html)
and [Docker resource limits](https://docs.docker.com/engine/containers/resource_constraints/).
Current Raspberry Pi OS documents `/boot/firmware/cmdline.txt`, but older or
custom boots may differ. Show read-only `docker info`, `/proc/cmdline`,
`findmnt` and cgroup v2 `cgroup.controllers` inspection, explaining v1 has
different interfaces and `/proc/cgroups` alone is not authoritative for v2.
Inspect enabled controller and actual service cgroup `memory.max`, ancestors
and optional swap controls, plus Docker's targeted `HostConfig.Memory` inspect;
inspect verifies requested settings, not kernel enforcement by itself. Docker
warnings can differ for memory and swap.

For supported OS/kernel only, consult its guidance; inspect the actual active
boot arguments and active boot configuration before editing. Preserve the
single line and unrelated settings; specifically diagnose
`cgroup_disable=memory` and other conflicts, which can be injected outside the
file. Do not claim that adding `cgroup_enable=memory cgroup_memory=1` universally
overrides a disable or solves cgroup v2/kernel configuration. If sources conflict,
are injected elsewhere, the kernel lacks support, or the correct boot file is
unclear, stop and use OS-specific guidance rather than patching a device tree or
switching cgroup versions blindly. Note reboot interrupts services and encrypted
volumes may need manual unlocking. After an operator-planned reboot, recheck
active arguments, `docker info`, hierarchy and actual container limits; if not
enforced, stop and investigate rather than removing resource limits. Avoid
production workload/OOM stress tests.

### Verification and gating

Preserve the existing static deployment tests and their README inputs unchanged.
Use `jekyll/jekyll:4.4.1` pinned by its verified multi-platform image digest for
both Jekyll and the image's bundled HTML Proofer, not a new application package
or bespoke Go link checker. The documented published image index is currently
`sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4`;
verify the pin and ARM64 compatibility before adoption. The abandoned site's
Gemfile and lock were removed during restart; do not add a Gemfile that forces
an incompatible dependency install. Verify the selected
image actually builds and its checker runs without fetching or installing gems
after the image is present; a missing tool or incompatibility blocks the task.

Provide `scripts/check-docs.sh` as a thin Docker wrapper; build with the
documentation source read-only and scratch output and caches isolated from the
checkout. Do not mount application sources writable or run the application.
Check generated local pages, assets and supported fragments offline for root
and subpath builds, plus checkout README source links without changing it.
Verify checker configuration using passing and deliberately broken fixture
links/anchors, including subpath paths; do not infer support merely from a
successful build. Check for unresolved Liquid and obvious unsafe examples with
documentation-only tooling where needed, without claiming automated checks
prove absence of secrets or safety. Do not fetch external URLs during checks;
review their currency against cited sources. Clean only owned scratch output.
Document what the automated checks cannot establish;
the final task reconciles this proposal and the completed implementation with the
site and performs a first-time human walkthrough of every example and navigation,
updating affected guides or recording why no edits are needed. Walk through the
Usage path as a low-experience operator: check clarity, necessary context, expected
results, safety warnings and whether optional detail interrupts the main path.
This is a review, not a claim that independent user testing was performed.

The workflow requires `scripts/check-docs.sh` with
`documentation-build`/`host-toolchain`, using local Docker and a pinned
prebuilt image while retaining exact command evidence and final-tree
validation; no task below authorizes control edits.
Docker is a host prerequisite, image acquisition may need network, and image
storage is not free. Site checks run offline after provisioning and must not
modify tracked or nonignored source. The image runs as root by default; use
read-only mounts, isolated writable output, and suitable UID/GID handling.

The user explicitly requested a fresh start. The prior stopped execution and
its reports were retired through the workflow helper, and its partial site and
`internal/documentation/` files were rolled back. The retained history is not
evidence of progress under this revised plan; obtain fresh plan and review.

## Risks / Trade-offs

- [Copyable commands can touch real data] → placeholders, explicit paths and
  no destructive recovery; manually walk the sequence.
- [Actual boot configuration differs] → diagnostics first, no universal edit,
  reboot/unlocking warning, links to upstream.
- [Duplicated README recipes become stale] → retain existing assertions and
  compare both copies during documentation review against code and test runner.
- [Static site links fail under prefixes] → build and inspect root and subpath
  output and fragments; explicitly separate source links and generated URLs.
- [Tool or network unavailable] → record NOT_RUN and block completion; never
  claim skipped Linux or Compose checks passed.

## Migration Plan

After workflow and started-execution reconciliation, plan and self-review,
develop the site without changing existing application code or tests. Keep
tested README recipes in place and validate the site independently. Archive
applies the engineering delta through the normal OpenSpec workflow. No service
data, configuration migration or runtime change is involved.
