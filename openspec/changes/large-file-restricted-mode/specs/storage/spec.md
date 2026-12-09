## ADDED Requirements

### Requirement: Durable allocation-scoped restriction evidence
Restriction and ignored observations SHALL be bound to the enrolled source/allocation, survive restart and be transactionally validated. Capability activation, policy generation, ignored state and diagnostic delivery progress SHALL preserve exclusive writers, checkpoints and publication ownership. Failed persistence SHALL not acknowledge an ignore or mask storage failure.

#### Scenario: Restart while restricted
- **WHEN** a restricted allocation restarts
- **THEN** its restriction and ignored evidence survive without retrying the entire ignored list or affecting another enrolled allocation.

#### Scenario: Activation races publication
- **WHEN** capability activation overlaps other transfers or queued publication
- **THEN** new oversized publication is fenced by the policy generation, unfinished durable intents are replayed safely and no checkpoint is reclaimed while actively owned.

### Requirement: Oversized reclamation progress
Maintenance byte budgets SHALL remain batch budgets rather than permanent object exclusions. Each aged, provably reclaimable large artifact SHALL eventually be visited and reclaimed without deleting live owners, unfinished intents or unknown objects.

#### Scenario: Artifact exceeds batch budget
- **WHEN** an eligible abandoned or completed retired artifact exceeds a 4 GiB maintenance batch target
- **THEN** a bounded sweep can process that single oversized artifact with checked accounting instead of skipping it forever.

