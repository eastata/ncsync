## ADDED Requirements

### Requirement: Recover a blocked publisher session
Continuous operation SHALL recognize the first publication error requiring replay, stop new reconciliation work, cancel and join in-flight work, and use checked session close/reopening and startup replay before retrying. Recovery-required causes SHALL survive other item failures and internal cancellation. Transient failures SHALL recover without container restart; failed replay SHALL admit no transfer work.

#### Scenario: One-time publication failure
- **WHEN** a temporary publication failure blocks an engine
- **THEN** continuous operation automatically reopens the quiesced session and resumes durable work instead of repeatedly downloading against that blocked engine.

#### Scenario: Another error precedes publication failure
- **WHEN** a worker reports a recovery-required publication error after an unrelated item failed
- **THEN** no new queued work starts after recovery cancellation is signaled, in-flight work is joined, and the recovery error remains identifiable rather than only the first item error or cancellation being returned.

#### Scenario: Background publication failure
- **WHEN** maintenance encounters a publisher operation requiring recovery
- **THEN** the existing runtime recovery owner cancels and joins session work before checked close and reopening.

#### Scenario: Maintenance cancels while recovery bookkeeping completes
- **WHEN** maintenance requests recovery while a reconciliation worker is finishing recovery retry bookkeeping
- **THEN** internal session cancellation does not hide the completed pass result, and scheduler and background recovery causes, including any joined retry-write or earlier item error, remain identifiable together through the serve handoff before checked close and reopening.

#### Scenario: Recovery invalidation races status publication
- **WHEN** maintenance, an audit or a completed pass invalidates the current storage session for recovery while working, post-pass, controller or delayed status refreshes are in flight
- **THEN** invalidation is ordered at the session's live status publication boundary before recovery cancellation or post-pass publication, and later live snapshot linearizations remain unavailable with incomplete coverage and without live success evidence until trustworthy replacement; a delayed ready snapshot or record completion cannot undo it.

#### Scenario: Transient unavailable status is not session invalidation
- **WHEN** an ordinary status read fails, an ordinary item or remote request fails, or completion is blocked without an uncertain-record or recovery-required outcome
- **THEN** existing same-session retry and reliable status-refresh behavior remains possible rather than permanently latching all unavailable states; a committed historical reconciliation timestamp is not erased by subsequent session invalidation.

#### Scenario: Concurrent completed recovery outcomes
- **WHEN** a pass or periodic dependency probe returns a storage-recovery result after internal cancellation, or multiple bounded background producers return independent recovery failures
- **THEN** completed recovery results are classified before cancellation-only success handling, every reported background recovery outcome is retained through worker joins and combined with scheduler and checked-close causes without replacing independently identifiable causes.

#### Scenario: Failed open cannot finish cleanup
- **WHEN** a failed session open or startup replay also returns a cleanup-close failure
- **THEN** cleanup is attempted once and both causes remain identifiable, that failed-open outcome is terminal even with concurrent cancellation or retryable causes, and no replacement open, recovery announcement or retry promise follows it.

#### Scenario: Persistent failure, failed close or intentional stop
- **WHEN** publication or replay remains unsafe, session close fails, or the operator cancels
- **THEN** normal bounded retry/cooldown or checked-close exit behavior applies, evidence is preserved, failed replay admits no work, and cancellation does not start another session or announce false recovery.

#### Scenario: Failure before an intent was created
- **WHEN** recovery succeeds but a completed checkpoint has no publication intent
- **THEN** existing conservative discard/download rules may restart its transfer; this is not permission to reuse completed bytes without current source/version and ownership proof.

### Requirement: Push component and recovery logging
Push lifecycle logs SHALL identify the push component, retain finite failure classes including timeout and cancellation, and use the supported bounded actual retry-delay field. Successful authentication SHALL explicitly resolve the push warning episode under existing component/level suppression. Other components' warnings SHALL remain unaffected. Existing rate, queue, summary and secret-handling bounds SHALL remain.

#### Scenario: Two disconnect and authentication cycles
- **WHEN** push disconnects, authenticates, disconnects again and authenticates again through the production logger with available output budget
- **THEN** each failure can be emitted after the preceding authentication recovery resets push warning suppression, without resetting unrelated runtime or other-component warnings.

#### Scenario: No authentication recovery yet
- **WHEN** the listener repeatedly fails without authenticating
- **THEN** existing push component/level suppression and hourly summaries apply; distinct messages or classes do not create new unbounded buckets.

#### Scenario: Admission deadline reaches logging
- **WHEN** the connect request permit expires its deadline
- **THEN** the listener and production logging layers retain a finite timeout classification rather than rewriting it to other.

#### Scenario: Authentication and staging are interpreted
- **WHEN** an operator investigates reconnect logs, missing warnings, or old or changing staging mtimes
- **THEN** guidance explains lossy suppression, coalesced ordinary-sync hints and staging timestamp limits without inferring transfer restarts, completion, binary mismatch, nil connection reads or storage damage.
