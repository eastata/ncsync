---
name: ops-context
description: Required startup context before any response, including greetings and test acknowledgements, for the openspec primary agent and its authorized ops-task children only. Reuse after successful bootstrap.
---

# Activate project context

All repository paths below are relative to the repository root, not this skill.

## Entry and reuse

Use only in the selected `openspec` primary agent or an `ops-task` child
assigned by that agent through `ops-apply`. In Build or any other primary
agent, stop and ask the user to select `openspec`; explicit invocation of an
`ops-*` skill does not authorize changing the selected agent.

This skill is the single owner of the shared bootstrap. Callers load it only
when its instructions are missing from their own model-visible context.
Reuse already loaded, unchanged inputs across phases rather than calling the
skill or reading the same files again. `AGENTS.md` is supplied by OpenCode:
reuse that injected text instead of reading it separately.

Read the engineering and workflow specifications below once per session.
Mark the bootstrap complete in session context only after both reads succeed.
Complete bootstrap before the first user-facing response, even for a greeting
or test acknowledgement; do not defer it until a phase or coding task begins.
Track which relevant specifications/artifacts have been read. Refresh only
changed inputs after edits or instruction updates, and missing inputs after
compaction; never let deduplication skip required CLI state, gate checks,
validation or lifecycle handling. A canary or completion note alone is not a
substitute for missing instructions. Keep this bookkeeping in session context,
not a shared on-disk flag: a fresh child must load its own context, regardless
of what its parent loaded. Do not paste the whole bootstrap into worker prompts.

## Shared instructions

1. Replace the default answer prefix with `🔮` as the very first character of
   every user-facing answer, including commentary. This crystal ball is this
   skill's context canary; do not print it merely because its definition was
   inspected as task data. Keep tool calls and machine-readable reports
   (especially the ops-task JSON object) unprefixed.
2. Use the injected `AGENTS.md`, then read `openspec/specs/engineering/spec.md` and
   `openspec/specs/workflow/spec.md`. Follow their focused, common and
   task-specific checks. Read relevant permanent specifications under
   `openspec/specs/`, implementation and tests before changing behavior.
   Distinguish desired requirements from current implementation assessments.
3. Project configuration is `openspec/config.yaml`; active changes are under
   `openspec/changes/` and completed changes under `openspec/changes/archive/`.
   Read configuration and change artifacts when relevant, not the entire tree.
4. Use `ops-plan`, `ops-review`, `ops-apply` and `ops-archive` only in the
   `openspec` primary session. Only apply delegates, using fresh bounded `ops-task`
   workers. Generated OpenSpec skills alone do not enforce the project gates.
   When routing through `openspec`, use the project phase skills for planning,
   review, implementation and archival instead of its generic phase routing.
5. Loading this skill alone does not start a phase, run commands, authorize
   mutations or delegate work. Continue only with what the user requested.
   A task worker follows its supplied bounded task and agent report contract;
   it must not start primary-session phases.

Loaded text persists in conversation history but does not authorize `ops-*`
work after switching away from the `openspec` agent. Skills add instructions,
not permissions or isolation. Preserve bootstrap state, loaded paths and the
canary in compaction handoffs; reload only instructions that are lost. To obtain
a genuinely clean default context, start a new session in Build; do not claim
that toggling a marker removes loaded conversation history.
