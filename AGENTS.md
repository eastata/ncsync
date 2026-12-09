# Default context

- Begin every user-facing answer, including commentary, with `🪶` as its first
  character. An activated context skill replaces this with its own marker.
  Tool calls and machine-readable reports keep their required format.
- OpenSpec is inactive by default. Do not load its skills, read its specs as
  instructions, run its CLI/helpers, or apply its workflow automatically.
- Activate only when the user selects the `openspec` primary agent, or in its
  authorized `ops-task` children (compact worker instructions, not the supervisor
  bootstrap). The selected `openspec` agent must complete
  `ops-context` before any reply, even a greeting. `ops-*` skills are not entry points from
  Build or other primary agents; ask the user to select `openspec` instead.
  Merely mentioning OpenSpec, editing its tooling, or requesting ordinary
  coding work is not activation. Such files may be inspected as task data,
  without adopting the workflow.
- Stay within the request, preserve unrelated work and secrets, inspect relevant
  implementation/tests, and report actual checks and limitations honestly.
