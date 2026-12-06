# Rules of engagement for agents

1. Read [the context index](README.md), these rules and the
   [coding standards](coding-standards.md). Load task-specific documents and
   inspect the relevant source and tests before changing behavior.
2. Keep changes scoped and consistent with project goals. Preserve one-way behavior, data integrity and safe recovery;
   assess resource use and target-platform constraints for relevant changes.
3. Update affected `docs/` pages and the root README/examples after implementing
   changes when their content or user-facing behavior is affected. Review both
   even for internal changes; do not add irrelevant churn. Clearly distinguish
   requirements from implemented behavior.
4. Do not expose credentials or destructive commands in examples or output.
   Use isolated test data, preserve user data and state, and explain any
   meaningful verification limitations in the final report.
5. Follow the [test policy](coding-standards.md#tests-and-checks): after each
   change run vet, lint and only the relevant unit tests; use the Compose stack
   only when a change spans components and needs functional coverage. Run the
   full suite when a milestone or refactoring/feature cycle is complete, and
   keep CI configured for the full suite.
