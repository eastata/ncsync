---
name: ops-archive
description: Verify and archive a completed ncsync OpenSpec change in the current primary session.
---

Read AGENTS.md, engineering and workflow specs, approved planning artifacts,
implementation and validation evidence. Run
`python3 scripts/openspec-gate.py check-archive CHANGE`; stop on failure.
If the fingerprint is stale, report the read-only `python3
scripts/openspec-gate.py drift CHANGE` diagnostic and direct the user to the
`ops-apply` reauthorization path; do not silently reapprove or archive.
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
