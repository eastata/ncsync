---
name: ops-archive
description: Verify and archive a completed ncsync OpenSpec change in the current primary session.
metadata:
  opencode/autoinvoke: false
---

Use only in the selected `openspec` primary agent. Otherwise stop and ask the
user to select it; do not activate from Build or a worker. Before phase work,
load `ops-context` with the skill tool only if its instructions are missing.
Reuse its shared bootstrap and already loaded unchanged inputs; refresh only
changed or missing inputs according to that skill.

Inspect approved planning artifacts, implementation and validation evidence,
reusing unchanged inputs already in context. Run
`python3 scripts/openspec-gate.py check-archive CHANGE`; stop on failure.
If requirements or source evidence is stale, direct the user to ops-apply's
affected-task reconciliation; do not silently reapprove, reuse stale checks or
archive. Equivalent tooling edits alone do not invalidate product approval.
Critically verify task completion, semantic acceptance, worker scopes and
reports, journal, checks, source tree and lifecycle evidence. Self-review is
not independent scrutiny. Do not implement unfinished work or invent evidence.

Obtain `openspec instructions archive --change CHANGE`, respect its state and
lifecycle handling, and use `openspec archive CHANGE --yes` without
`--no-validate` or `--skip-specs`. Verify the archived change and synchronized
permanent specs. Report ARCHIVED only after success, otherwise BLOCKED.
On success, write `reports/archive.json` inside the archived change with the
change ID, ARCHIVED decision, checks performed and any limitations. Preserve
any existing report under a distinct name. Do not claim independence.
Stop after archive unless the user requested further work.
