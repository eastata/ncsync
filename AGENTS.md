# Agent instructions

Start with [docs/README.md](docs/README.md), then load only the documents and
code relevant to the task. Follow [docs/agent-rules.md](docs/agent-rules.md) and
[docs/coding-standards.md](docs/coding-standards.md). The documentation separates
project requirements from the current implementation; inspect the code before
assuming a requirement is already implemented.

Run the most relevant, likely-to-fail focused check first, then the required
common and task-specific gates in `docs/agent-rules.md`. Do not rerun an
identical check on the same tree and environment in the same session; keep its
result as evidence. Never substitute a focused check for a required gate.
The interrupted test-suite refactoring is archived in
`docs/archive/test-suite-refactoring/`; its proposed test groups were not
implemented and its steps are not active instructions.
