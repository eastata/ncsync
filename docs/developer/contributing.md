---
layout: default
title: Contribution workflow and site build
permalink: /developer/contributing/
---

# Contribution workflow and site build

OpenCode starts in a minimal default context: answers begin with **🪶**, and
OpenSpec is not activated by ordinary coding requests or maintenance of its
tooling. The built-in **Build** agent and default-agent setting are unchanged.
For OpenSpec work, select the **`openspec` primary agent** in OpenCode's agent
selector. Its UI color is orchid purple (`#A855F7`), and it loads `ops-context`
before its first reply, even to a greeting or "Test", without changing your
selected model. The agent definition is
`.opencode/agents/openspec.md`; OpenCode reloads it on save.

Within the `openspec` agent, invoke a phase such as **`@ops-plan`** for the
requested work. `ops-context` is an internal shared bootstrap, not an alternative
entry point from Build. Project permissions deny `ops-*` skill loading and
`ops-task` launches by default; the `openspec` agent allows the phase/context
skills and only the `ops-task` child. That child's only allowed skill is
`ops-context`. Selecting the agent alone does not run a phase or CLI.
Activated answers begin with **🔮**, the activation skill's context canary.
The feather denotes lightweight default context; the crystal ball denotes
specification and planning context. These are identity markers, not success,
failure or health indicators. Emoji artwork and colors vary by terminal/font;
the configured agent color is independent of the emoji rendering.
Machine-readable worker reports remain plain JSON, without a marker. The UI
color indicates the selected agent; the answer marker is a separate canary.
Switching from OpenSpec back to Build does not unload conversation history:
start a fresh Build session to return to a clean out-of-spec context.

In the activated context, use the project `ops-*` skills in the primary session
to guide changes through the high-level sequence below. The OpenSpec CLI helps inspect and validate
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

### How instruction loading stays small

OpenCode loads global/project `AGENTS.md` files and configured `instructions`
at startup. Skills normally contribute only their ID, name and description;
their bodies load when the skill tool is called. The root `AGENTS.md` therefore
contains only the default boundary, marker and basic safety guidance.
`ops-context` owns the opt-in bootstrap that reads the engineering/workflow
specifications and directs relevant follow-up reads.

Project phase skills and generated `.agents/skills/openspec*` skills set
`metadata.opencode/autoinvoke: false`: they remain explicitly loadable, subject
to existing permissions, but are omitted from the model's available-skill list.
The required `ops-context` bootstrap is discoverable only where permissions
allow it: in `openspec` and its authorized worker, not Build. It is not hidden
with autoinvoke metadata; permission denial keeps it out of the default context
without hiding it from the agent that must load it. The `openspec` agent names
the phase skills explicitly. If generated skills
are refreshed, preserve this metadata; `make workflow-test` checks the boundary.

`ops-context` is the single owner of common instruction loading. It reuses the
injected `AGENTS.md` and reads engineering/workflow specifications once in each
session. Phase skills reuse that bootstrap and unchanged inputs instead of
loading them again. Changed files and context lost during compaction must be
refreshed; required CLI/gate/validation calls are not skipped. This is a
cooperative reuse policy, not an automatic file-content cache.
Fresh task workers load `ops-context` themselves through a narrowly allowed
skill permission; a parent's loaded skill is not inherited conversation context.
Worker prompts identify the `openspec`/`ops-apply` assignment and do not duplicate
the shared bootstrap. No shared filesystem flag substitutes for a child's reads.

For a manual startup smoke test, start a fresh `openspec` session and send
`Test`. Before its first answer, it must load `ops-context` and read the
engineering/workflow specifications; its answer must start with **🔮**, not
**🪶**. Send another short message: unchanged context must not be loaded again.
In a separate fresh Build session, `Test` should produce **🪶** without that
bootstrap. Repository contract tests check the instructions and permissions,
not actual model/provider compliance with this sequence.

Global/ancestor instructions, configured instructions and other installed
skills can still add context. This repository does not override those sources.
Markers are cooperative instruction-following canaries, not enforcement or
proof that all instructions were read. Loaded text persists within the session,
but phase skills still require the selected `openspec` primary agent.
Start a new session to test a clean default context. Previously loaded text
cannot be removed by changing a marker. Native permissions limit the tool entry
points; they do not sandbox shell access or prevent an operator changing config.

OpenCode V2 references: [instruction loading](https://opencode.ai/docs/rules)
and [skill loading](https://opencode.ai/docs/skills), plus
[agent selection and colors](https://opencode.ai/docs/agents).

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
