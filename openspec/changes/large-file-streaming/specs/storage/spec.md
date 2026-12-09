# Storage delta

## ADDED Requirements

### Requirement: Oversized artifact reclamation
A cleanup byte target SHALL NOT impose a maximum deletable object size.
An otherwise empty batch SHALL admit one eligible staging, checkpoint or
completed retirement object above its byte target within its inode limit,
then stop. Counters SHALL NOT overflow. Existing bounded reclamation age,
ownership, intent, namespace durability and cursor safeguards SHALL remain.

#### Scenario: Eligible object exceeds the byte target
- **WHEN** an aged unreferenced staging artifact, abandoned inactive checkpoint artifact or completed retirement object exceeds the cleanup byte target
- **THEN** a later otherwise empty batch reclaims that object within its inode limit, stops after it and preserves namespace durability before publishing cursor progress.

#### Scenario: Oversized object is not proven eligible
- **WHEN** a large artifact has a live owner, a retained checkpoint, an unfinished intent, an unknown name or insufficient age
- **THEN** its size does not authorize deletion or weaken the existing ownership proof.
