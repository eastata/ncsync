# Agent context index

This directory is for agents and contributors working on ncsync. The root
[README](../README.md) and examples are for end users. Read the smallest set of
documents needed for the task:

| Task | Read |
| --- | --- |
| Any change | [Agent rules](agent-rules.md), [coding standards](coding-standards.md) |
| Product behavior, resilience, resources | [Goal and requirements](requirements.md) |
| Execute a production refactor step | [Plan/session rules](refactoring-plan.md), [progress/handoffs](refactor-progress.md), then only the selected stage card and its scoped inputs |
| Future shared-filesystem storage refactor | [Brief recap](refactor-shared-storage.md) |
| Run the isolated real-Nextcloud stack | [Integration testing](integration.md) |
| Investigate a production failure/design | Relevant sections of [operational cases](operational-issues.md), [case-by-case review](operational-review.md) and [proposed architecture](production-architecture.md) |
| Containers, builds, storage or performance | [Target hardware](hardware.md), [requirements](requirements.md) |
| Navigating or changing existing behavior | [Current architecture](architecture.md) and the linked code |
| Unfamiliar project terminology | [Vocabulary](vocabulary.md) |

Requirements and standards are the desired direction; the architecture describes
the implementation currently in this working tree, including known limitations.
Read the source and tests for details before modifying a subsystem.
