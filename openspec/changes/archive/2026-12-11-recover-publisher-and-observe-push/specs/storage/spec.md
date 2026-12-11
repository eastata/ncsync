## ADDED Requirements

### Requirement: Preserve staging evidence for publication recovery
Publication handoff SHALL retain live staging protection until the publisher returns. Explicit discard and abandoned-checkpoint cleanup SHALL NOT relinquish or unlink artifacts owned by unfinished publication intents. Safe cleanup SHALL compare and release exact unprotected checkpoint ownership before unlinking, retaining existing namespace durability and unknown-data safeguards.

#### Scenario: Maintenance races the publication handoff
- **WHEN** an aged completed staged transfer enters publication while maintenance examines its checkpoint
- **THEN** live protection prevents cleanup before an intent exists and unfinished intent ownership protects recovery evidence after a failed publication returns.

#### Scenario: Retry or cleanup encounters an unfinished intent
- **WHEN** a retry, explicit artifact discard or age-based checkpoint cleanup attempts to remove the artifact of an unfinished intent
- **THEN** its checkpoint and staged bytes remain available for replay regardless of changed remote observations, old mtime or closed transfer handles.

#### Scenario: Cleanup races a stale owner or is interrupted
- **WHEN** cleanup observes an obsolete checkpoint or stops after a permitted durable ownership release but before unlink or directory sync
- **THEN** it cannot remove a newer owner's artifact, failed operations remain observable, and any released artifact left behind is an orphan for existing bounded cleanup rather than missing publication recovery evidence.

#### Scenario: Recovery crosses a publication boundary
- **WHEN** publication fails or the process stops after intent creation, installation or completion commit
- **THEN** ordinary replay preserves ownership and complete old-or-new file visibility without deleting unknown data or claiming physical power-loss validation.

#### Scenario: Publication returns a failure after durable intent creation
- **WHEN** state advancement or installation returns an error after the file intent was committed
- **THEN** the first failure latches publication, retains the original cause and exact intent/checkpoint identity with its complete staged or installed recovery payload, and later mutations are refused until successful replay.

#### Scenario: Completion reports failure around its atomic effect
- **WHEN** completion returns a failure before its transaction takes effect or after an uncertain but visible atomic commit
- **THEN** publication remains recovery-required and preserves the original cause and legal recovery state: an unfinished outcome retains checkpoint ownership, while a committed outcome may have consumed it and retains complete installed bytes and a completed intent for idempotent cleanup; neither missing staged pathname nor consumed checkpoint alone authorizes destructive repair.
