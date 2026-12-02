# Agent instructions

Start with [docs/README.md](docs/README.md), then load only the documents and
code relevant to the task. Follow [docs/agent-rules.md](docs/agent-rules.md) and
[docs/coding-standards.md](docs/coding-standards.md). The documentation separates
project requirements from the current implementation; inspect the code before
assuming a requirement is already implemented.

For production refactoring, follow [the plan's session rules](docs/refactoring-plan.md).
Execute only the user-selected execution-step ID (for example `2.1`), validate and
write its handoff, then stop. Never automatically run another step/stage, including
after a successful gate. If no execution-step ID is selected, clarify before
implementation. Load only that stage card and the context needed for that step.
