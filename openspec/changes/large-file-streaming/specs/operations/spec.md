# Operations delta

## ADDED Requirements

### Requirement: Ordinary actionable size and capacity failures
Local size, capacity, quota, permission and I/O failures SHALL retain their
causes. Bounded, redacted logs and CLI SHALL expose actionable diagnostics and
available operation, extent and safe source-relative context. Status SHALL
retain a failure reason without new fields. Remote network causes SHALL NOT
alone be treated as local filesystem evidence; independent joined local causes
SHALL remain actionable.

#### Scenario: Filesystem rejects an extent
- **WHEN** a local operation fails with EFBIG
- **THEN** diagnostics explain that the filesystem or process rejected the operation, recommend checking filesystem support and service process limits, and include the attempted size or offset when available without claiming which specific limit applied.

#### Scenario: Capacity or quota is exhausted
- **WHEN** staging capacity admission fails or local I/O reports ENOSPC or EDQUOT
- **THEN** bounded user-visible diagnostics distinguish insufficient capacity or quota from size, permission, I/O and remote failures rather than reducing the available cause to a generic message.

#### Scenario: Remote and local causes are wrapped or joined
- **WHEN** a DAV request or response-body error wraps a network EIO or permission errno, alone or joined with a distinct local failure
- **THEN** the remote cause alone does not trigger local storage diagnosis, status, or storage-session recovery; any independent local cause remains identifiable and follows its normal recovery policy.

#### Scenario: Production serve enters storage-session recovery
- **WHEN** a wrapped ENOSPC, EDQUOT, EACCES, EPERM or EIO leaves the production scheduler through its storage-failure predicate, or a recognized storage failure prevents opening a session
- **THEN** the session-recovery owner exposes bounded, redacted actionable diagnosis and available operation/source-relative path/extent context with supported failure fields and the actual retry delay, without depending on scheduler retry logging or changing existing joined-worker, checked-close and replacement ordering.

#### Scenario: Reopen failures and actual session recovery
- **WHEN** storage-session recovery encounters repeated failures before successfully opening and recovering a replacement
- **THEN** the first unsuppressed failure retains actionable detail, repeated failures obey existing output/suppression bounds, failed probes do not announce recovery, and the successful replacement emits the supported recovered event so a later failure can be logged again; status retains finite existing reasons without paths or raw errors.

#### Scenario: Failed replacement remains incomplete
- **WHEN** a replacement fails during write, partial write, truncate, seek, sync or close
- **THEN** no partial replacement is published, valid old published content and durable work survive, existing checkpoint retention/discard rules apply, and the failure does not refresh complete-success history.

#### Scenario: Environment is corrected
- **WHEN** a filesystem or process constraint is corrected after an operation failure
- **THEN** existing queue/backoff processing can retry without a persistent restriction, schema migration, ignored-file ledger, new command or queue reset.

#### Scenario: Bounded diagnostics are under load
- **WHEN** repeated failures or oversized/secret-bearing input reach the diagnostic path
- **THEN** existing output, queue, suppression and redaction bounds remain in force; no lossless per-file delivery guarantee is implied.
