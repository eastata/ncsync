# Agent context index

This directory is for agents and contributors working on ncsync. The root
[README](../README.md) and examples are for end users. Read the smallest set of
documents needed for the task:

| Task | Read |
| --- | --- |
| Any change | [Agent rules](agent-rules.md), [coding standards](coding-standards.md) |
| Product behavior, resilience, resources | [Goal and requirements](requirements.md) |
| Run the isolated real-Nextcloud stack | [Integration testing](integration.md) |
| Investigate behavior or a failure | [Current architecture](architecture.md), relevant code and tests |
| Containers, builds, storage or performance | [Target hardware](hardware.md), [requirements](requirements.md) |
| Navigating or changing existing behavior | [Current architecture](architecture.md) and the linked code |
| Unfamiliar project terminology | [Vocabulary](vocabulary.md) |
| Execute the test-suite refactoring | [Active plan](refactor.md) and [progress](refactor-progress.md) |

Requirements and standards are the desired direction; the architecture describes
the implementation currently in this working tree, including known limitations.
Read the source and tests for details before modifying a subsystem.

Completed refactorings' historical plans, reviews and evidence are in
[archive/refactoring-1](archive/refactoring-1/README.md) and
[archive/refactoring-2](archive/refactoring-2/README.md). They are not current
instructions or a substitute for the current documentation and source.
