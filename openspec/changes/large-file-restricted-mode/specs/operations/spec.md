## ADDED Requirements

### Requirement: Evidence-based restricted mode
Restriction SHALL activate only for a confirmed applicable large-file capability failure, not merely a large failed transfer. Finite process limits and contextual local size-limit failures SHALL be distinguished from temporary capacity, network, authentication, cancellation and integrity errors. Serious joined storage/identity failures SHALL retain fail-closed precedence.

#### Scenario: Applicable size failure
- **WHEN** an actual confined payload allocation/write reports EFBIG with evidence that the attempted object exceeds an applicable size capability above the restricted threshold
- **THEN** the allocation durably enters restricted mode with a finite reason, activation time and triggering evidence.

#### Scenario: Nonqualifying failure
- **WHEN** a large transfer fails with ENOSPC, EDQUOT, admission pressure, network loss, authentication, throttling, checksum mismatch or ambiguous server failure
- **THEN** no large-file restriction is inferred and existing appropriate retry/recovery continues with actionable finite diagnostics.

#### Scenario: Joined serious error
- **WHEN** a qualifying capability failure is joined with EIO, permission, identity, corruption or another serious storage error
- **THEN** the serious failure governs recovery and is not consumed as an ignorable item restriction.

### Requirement: Explicit restriction recovery
Restriction SHALL survive restart without automatic repeated large-file probes. An explicit exclusive-writer operator command SHALL clear it and initiate bounded, restart-safe requeue of current ignored observations. The command SHALL NOT claim capability was proven or discard checkpoint, local-content or deletion evidence.

#### Scenario: Operator retries capability
- **WHEN** the stopped allocation receives the explicit large-file retry command
- **THEN** restriction clears durably, requeue resumes by bounded cursor across restarts and a new genuine failure can re-enter restriction without downloading the whole ignored list.

### Requirement: Restricted partial completion status
Bounded live and offline status SHALL expose normal/restricted mode, reason, activation time, threshold, ignored count, known bytes, unknown-size count, overflow indication and eligible-work state. Ignored content SHALL keep reconciliation/content coverage incomplete and block success-age refresh, without alone implying unavailable readiness or dependency retry. One-shot partial completion SHALL exit 3.

#### Scenario: Eligible work completes
- **WHEN** all eligible work finishes but ignored content remains
- **THEN** readiness is ready, progress is idle, retry reason is none, the restriction is explicit, unresolved durable work is true and complete reconciliation success is not recorded.

#### Scenario: Unrelated outage
- **WHEN** a network or serious storage failure occurs while restricted
- **THEN** availability and retry fields show that failure independently rather than being overwritten by the restriction.

#### Scenario: Aggregate overflow
- **WHEN** ignored known sizes exceed signed 64-bit aggregation
- **THEN** known bytes saturate at the maximum with an explicit overflow flag; unknown sizes are counted separately and never treated as zero-byte exact observations.

### Requirement: Complete safe ignored-file diagnostics
Each new or meaningfully changed ignored observation SHALL have durable diagnostic evidence and error-level delivery with escaped source-relative path, size evidence and finite trigger/policy reason. Bounded paginated inspection SHALL recover the complete ignored list independent of log retention, rate limits, suppression or restarts. Long paths SHALL remain losslessly identifiable without credential redaction destroying legitimate filenames.

#### Scenario: Many ignored paths
- **WHEN** ignored observations exceed the logging queue or rate
- **THEN** durable delivery progress and paginated diagnostics preserve access to every current ignored filename, exact known size and reason, without complete-list dumps on each poll.

#### Scenario: Long unsafe-looking filename
- **WHEN** a filename contains Unicode, quotes, control characters or words such as password and token
- **THEN** structured escaping or identified ordered chunks preserve its identity, no record injects log lines and no credentials, URL secrets or contents are included.

