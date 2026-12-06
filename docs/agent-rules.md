# Rules of engagement for agents

1. Read [the context index](README.md), these rules and the
   [coding standards](coding-standards.md). Load task-specific documents and
   inspect the relevant source and tests before changing behavior.
2. Respect existing uncommitted work. Keep changes scoped and consistent with
   project goals. Preserve one-way behavior, data integrity and safe recovery;
   assess resource use and target-platform constraints for relevant changes.
3. Update affected `docs/` pages and the root README/examples after implementing
   changes when their content or user-facing behavior is affected. Review both
   even for internal changes; do not add irrelevant churn. Clearly distinguish
   requirements from implemented behavior.
4. Run the linter and tests after **any** delivered change, including docs:
    `golangci-lint run ./...`, `go vet ./...`, and `go test -race ./...`. Run
    relevant integration and platform checks as appropriate. If a check fails or
    cannot run, report the command and reason; never claim it passed. Run the
    most relevant, likely-to-fail focused check first. Reuse a successful
    identical check on the same tree and environment within the session rather
    than run it twice; focused checks do not replace required common gates.
5. Do not expose credentials or destructive commands in examples or output.
   Use isolated test data, preserve user data and state, and explain any
   meaningful verification limitations in the final report.
