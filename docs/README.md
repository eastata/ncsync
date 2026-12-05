# Agent context index

This directory is for agents and contributors working on ncsync. The root
[README](../README.md) and examples are for end users. Read the smallest set of
documents needed for the task:

| Task | Read |
| --- | --- |
| Any change | [Agent rules](agent-rules.md), [coding standards](coding-standards.md) |
| Product behavior, resilience, resources | [Goal and requirements](requirements.md) |
| Plan/execute the dual storage-mode refactor | [Plan and independent-session steps](refactor.md), [progress and selected-step handoffs](refactor-progress.md) |
| Run the isolated real-Nextcloud stack | [Integration testing](integration.md) |
| Investigate behavior or a failure | [Current architecture](architecture.md), relevant code and tests |
| Containers, builds, storage or performance | [Target hardware](hardware.md), [requirements](requirements.md) |
| Navigating or changing existing behavior | [Current architecture](architecture.md) and the linked code |
| Unfamiliar project terminology | [Vocabulary](vocabulary.md) |

Requirements and standards are the desired direction; the architecture describes
the implementation currently in this working tree, including known limitations.
Read the source and tests for details before modifying a subsystem.

The completed refactoring's historical plans, reviews, experiments and evidence
are in [archive/refactoring-1](archive/refactoring-1/README.md). They are not
current instructions or a substitute for the current documentation and source.
