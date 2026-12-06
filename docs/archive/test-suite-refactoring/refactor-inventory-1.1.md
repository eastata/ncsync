# Refactor 1.1 case and profile inventory (working ledger)

**Archived snapshot:** this incomplete inventory belongs to an interrupted
refactoring, not an active plan. See the [archive overview](README.md).

Snapshot from the current tracked tree, generated on 2026-12-05 with Go 1.27.4. The table enumerates top-level Test/Benchmark/Example/Fuzz declarations in all tracked `*_test.go` files (44 files / 286 declarations). It is a **candidate mapping**, not a closed acceptance matrix: requirement references are source-family-level starting points; the exact assertion/subtest/helper semantics, runtime skip conditions, and final leaf assignments still require review. Go helper-process tests are explicitly marked parent-only where identified. Per-test commands are selectors, not proof that an environment/profile was available or passed.

`test-fast`, `test-functional`, `test-image`, `test-reliability` and `test-integration-other` are proposed plan leaves, not implemented commands yet. Do not run the inventory selectors as an aggregate; subtests/helpers and environment profiles can make individual top-level selectors incomplete.

After round 30, the user approved resolving plan dependency cycles. Under the
clarified `docs/refactor.md`, 1.1 records candidate or explicitly unresolved
leaf ownership and a provisional feasibility assessment; 1.2 determines
selectors and 3.1/3.2 prove the complete suite and hosted workflow. The
round-specific blocker statements below are historical, not a requirement that
1.1 first implement those successor deliverables. Existing evidence, unrun
profiles, exclusions and final coverage/resource requirements are unchanged.

| Declaration | Package / source | Build selection | Candidate leaf / ownership | Candidate exact selector | Requirement / evidence family |
|---|---|---|---|---|---|
| TestRunCLICheckIsReadOnlyAndExplicit | `cmd/ncsync` / `cmd/ncsync/cli_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRunCLICheckIsReadOnlyAndExplicit$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestRunCLIDirectoryModeUsesCompletedRuntimeContracts | `cmd/ncsync` / `cmd/ncsync/cli_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRunCLIDirectoryModeUsesCompletedRuntimeContracts$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestRunCLICommandAndExitBehavior | `cmd/ncsync` / `cmd/ncsync/cli_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRunCLICommandAndExitBehavior$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestRunCLIReportsConnectedRuntimeResult | `cmd/ncsync` / `cmd/ncsync/cli_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRunCLIReportsConnectedRuntimeResult$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestRunCLIUnexpectedOutputFailureUsesExitOne | `cmd/ncsync` / `cmd/ncsync/cli_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRunCLIUnexpectedOutputFailureUsesExitOne$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestRunCLIUsesGuardedVolumeOperations | `cmd/ncsync` / `cmd/ncsync/cli_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRunCLIUsesGuardedVolumeOperations$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerYieldsStorageSessionFailureToSupervisor | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerYieldsStorageSessionFailureToSupervisor$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerSerializesAndCoalescesHintsWhilePassRuns | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerSerializesAndCoalescesHintsWhilePassRuns$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerPollingContinuesWhenPushBecomesReady | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerPollingContinuesWhenPushBecomesReady$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerRequiredUnavailableStillPollsAndOnceBypasses | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerRequiredUnavailableStillPollsAndOnceBypasses$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerRunsBoundedDependencyProbeIndependentOfSyncPasses | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerRunsBoundedDependencyProbeIndependentOfSyncPasses$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerKeepsFatalOutcomeBlockedUntilCorrection | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerKeepsFatalOutcomeBlockedUntilCorrection$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerStopsAdmissionAndCancelsCurrentWorkOnShutdown | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerStopsAdmissionAndCancelsCurrentWorkOnShutdown$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerRequiredDisconnectKeepsPollingEnabled | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerRequiredDisconnectKeepsPollingEnabled$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerOffAndHealthyPushBothPoll | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerOffAndHealthyPushBothPoll$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerSchedulesFullEnumerationIndependently | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerSchedulesFullEnumerationIndependently$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerCoalescesFullScanTickWhileRetryIsPending | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerCoalescesFullScanTickWhileRetryIsPending$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestSchedulerDefersHintsUntilFailedPassRetry | `cmd/ncsync` / `cmd/ncsync/loop_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchedulerDefersHintsUntilFailedPassRetry$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDedicatedRuntimeRecoveryReopensActualEngineIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_dedicated_recovery_linux_integration_test.go` | linux + integration tag | test-reliability (Linux recovery/profile; candidate) | `Linux: go test -tags=integration -count=1 -run '^TestDedicatedRuntimeRecoveryReopensActualEngineIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDedicatedRuntimeShutdownCancelsBlockedReplacementReplayIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_dedicated_recovery_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDedicatedRuntimeShutdownCancelsBlockedReplacementReplayIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDedicatedRuntimeRecoveryReplaysPendingIntentAfterPermissionAndEROFSRestorationIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_dedicated_recovery_linux_integration_test.go` | linux + integration tag | test-reliability (Linux recovery/profile; candidate) | `Linux: go test -tags=integration -count=1 -run '^TestDedicatedRuntimeRecoveryReplaysPendingIntentAfterPermissionAndEROFSRestorationIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryCLIRuntimeCommandsIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_directory_cli_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryCLIRuntimeCommandsIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryServeChildProcess | `cmd/ncsync` / `cmd/ncsync/runtime_directory_cli_linux_integration_test.go` | linux + integration tag | parent helper only; not a standalone suite member | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryServeChildProcess$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryStatusLiveAndOfflineInspectionIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_directory_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryStatusLiveAndOfflineInspectionIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryOfflineStatusDoesNotEnrollOrRepairStateIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_directory_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryOfflineStatusDoesNotEnrollOrRepairStateIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryStatusChildProcess | `cmd/ncsync` / `cmd/ncsync/runtime_directory_linux_integration_test.go` | linux + integration tag | parent helper only; not a standalone suite member | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryStatusChildProcess$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryRuntimeRecoveryAfterSQLiteCloseFailureIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_directory_recovery_linux_integration_test.go` | linux + integration tag | test-reliability (Linux recovery/profile; candidate) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryRuntimeRecoveryAfterSQLiteCloseFailureIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectorySessionRecoveryRequiresOriginalEnrolledTreeIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_directory_recovery_linux_integration_test.go` | linux + integration tag | test-reliability (Linux recovery/profile; candidate) | `Linux: go test -tags=integration -count=1 -run '^TestDirectorySessionRecoveryRequiresOriginalEnrolledTreeIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryRuntimeRecoveryReopensActualEngineIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_directory_recovery_linux_integration_test.go` | linux + integration tag | test-reliability (Linux recovery/profile; candidate) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryRuntimeRecoveryReopensActualEngineIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryRuntimeRecoveryProcessHelper | `cmd/ncsync` / `cmd/ncsync/runtime_directory_recovery_linux_integration_test.go` | linux + integration tag | parent helper only; not a standalone suite member | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryRuntimeRecoveryProcessHelper$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryRuntimeRecoveryReplaysPendingIntentAfterPermissionRestorationIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_replay_recovery_linux_integration_test.go` | linux + integration tag | test-reliability (Linux recovery/profile; candidate) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryRuntimeRecoveryReplaysPendingIntentAfterPermissionRestorationIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryRuntimeRecoveryReplayBoundaryFailureClosesAndRetriesIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_replay_recovery_linux_integration_test.go` | linux + integration tag | test-reliability (Linux recovery/profile; candidate) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryRuntimeRecoveryReplayBoundaryFailureClosesAndRetriesIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryRuntimeShutdownCancelsBlockedReplacementReplayIntegration | `cmd/ncsync` / `cmd/ncsync/runtime_replay_recovery_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryRuntimeShutdownCancelsBlockedReplacementReplayIntegration$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestContinuousSessionRecoveryClosesBeforeReopen | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestContinuousSessionRecoveryClosesBeforeReopen$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestContinuousSessionRecoveryWaitIsCancelable | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestContinuousSessionRecoveryWaitIsCancelable$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestContinuousSessionRecoveryRetriesReplacementOpenFailures | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestContinuousSessionRecoveryRetriesReplacementOpenFailures$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestContinuousSessionRecoveryShutdownCancelsReplacementOpen | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestContinuousSessionRecoveryShutdownCancelsReplacementOpen$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestContinuousSessionRecoveryCloseFailureBlocksReplacement | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestContinuousSessionRecoveryCloseFailureBlocksReplacement$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestStorageSessionFailureClassification | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestStorageSessionFailureClassification$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestStorageAssuranceAndBlockedReasonsAreBounded | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestStorageAssuranceAndBlockedReasonsAreBounded$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestFailedStatusRefreshCannotRetainReadySnapshot | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestFailedStatusRefreshCannotRetainReadySnapshot$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestUnavailableOrDegradedReadinessCannotClaimCurrentCoverage | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestUnavailableOrDegradedReadinessCannotClaimCurrentCoverage$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestLocalStatusSocketPublishesBoundedRuntimeSnapshot | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLocalStatusSocketPublishesBoundedRuntimeSnapshot$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestStatusEndpointRejectsForeignNamesAndActiveOwners | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestStatusEndpointRejectsForeignNamesAndActiveOwners$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestAuditCoverageNeverPromotesMissedOrOldCycles | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAuditCoverageNeverPromotesMissedOrOldCycles$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestAuditGateYieldsToSyncAndResumesAfterBackoff | `cmd/ncsync` / `cmd/ncsync/runtime_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAuditGateYieldsToSyncAndResumesAfterBackoff$' ./cmd/ncsync` | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestStage46PrimaryCutoverAgainstNextcloud | `cmd/ncsync` / `cmd/ncsync/stage46_integration_test.go` | linux | test-integration-other (real Nextcloud; candidate) | `Linux: go test -count=1 -run '^TestStage46PrimaryCutoverAgainstNextcloud$' ./cmd/ncsync` Requires NCSYNC_STAGE46_* fixture variables. | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestStage51IndependentAuditsAgainstNextcloud | `cmd/ncsync` / `cmd/ncsync/stage51_integration_test.go` | linux | test-integration-other (real Nextcloud; candidate) | `Linux: go test -count=1 -run '^TestStage51IndependentAuditsAgainstNextcloud$' ./cmd/ncsync` Requires NCSYNC_STAGE51_* fixture variables. | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestStage52ReclamationAgainstNextcloud | `cmd/ncsync` / `cmd/ncsync/stage52_integration_test.go` | linux | test-integration-other (real Nextcloud; candidate) | `Linux: go test -count=1 -run '^TestStage52ReclamationAgainstNextcloud$' ./cmd/ncsync` Requires NCSYNC_STAGE52_* fixture variables. | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestStage53MixedWorkOutageRecoveryAgainstNextcloud | `cmd/ncsync` / `cmd/ncsync/stage53_soak_integration_test.go` | linux | test-reliability (Linux recovery/profile; candidate) | `Linux: go test -count=1 -run '^TestStage53MixedWorkOutageRecoveryAgainstNextcloud$' ./cmd/ncsync` Requires NCSYNC_STAGE53_* variables and a stage profile; scripts run four distinct profiles. | REC1–5; STO6; OBS1; CFG1–5 (CLI/config-facing cases) |
| TestDirectoryLocalAuditUsesGuardAndQueuesRepairIntegration | `internal/audit` / `internal/audit/audit_directory_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryLocalAuditUsesGuardAndQueuesRepairIntegration$' ./internal/audit` | DATA5; RES3/6; OBS1 |
| TestLocalScrubDetectsSameSizeCorruptionAndQueuesNormalWork | `internal/audit` / `internal/audit/audit_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLocalScrubDetectsSameSizeCorruptionAndQueuesNormalWork$' ./internal/audit` | DATA5; RES3/6; OBS1 |
| TestLocalScrubQueuesRepairForMissingOwnedFile | `internal/audit` / `internal/audit/audit_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLocalScrubQueuesRepairForMissingOwnedFile$' ./internal/audit` | DATA5; RES3/6; OBS1 |
| TestRemoteAuditDetectsBytesChangedUnderUnchangedMetadata | `internal/audit` / `internal/audit/audit_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRemoteAuditDetectsBytesChangedUnderUnchangedMetadata$' ./internal/audit` | DATA5; RES3/6; OBS1 |
| TestRemoteAuditRecordsInaccessibleItemAndContinuesFairly | `internal/audit` / `internal/audit/audit_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRemoteAuditRecordsInaccessibleItemAndContinuesFairly$' ./internal/audit` | DATA5; RES3/6; OBS1 |
| TestAuditCursorResumesFairlyAndRetainsMissedCoverage | `internal/audit` / `internal/audit/audit_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAuditCursorResumesFairlyAndRetainsMissedCoverage$' ./internal/audit` | DATA5; RES3/6; OBS1 |
| TestAuditCancellationKeepsLastDurableItemCursor | `internal/audit` / `internal/audit/audit_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAuditCancellationKeepsLastDurableItemCursor$' ./internal/audit` | DATA5; RES3/6; OBS1 |
| TestLoadGenerationPrecedenceAndImmutableSnapshot | `internal/config` / `internal/config/generation_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoadGenerationPrecedenceAndImmutableSnapshot$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestLoadGenerationValidatesCrossFieldMemoryBudget | `internal/config` / `internal/config/generation_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoadGenerationValidatesCrossFieldMemoryBudget$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestLoadGenerationProfiles | `internal/config` / `internal/config/generation_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoadGenerationProfiles$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestLoadGenerationDefaultsToOneGiBProfile | `internal/config` / `internal/config/generation_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoadGenerationDefaultsToOneGiBProfile$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestLoadGenerationResourceCeilingsAndNetworkRate | `internal/config` / `internal/config/generation_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoadGenerationResourceCeilingsAndNetworkRate$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestLoadGenerationRejectsInvalidConfigurations | `internal/config` / `internal/config/generation_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoadGenerationRejectsInvalidConfigurations$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestLoadGenerationSupportsEnvironmentOnlyStorageConfiguration | `internal/config` / `internal/config/generation_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoadGenerationSupportsEnvironmentOnlyStorageConfiguration$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestLoadGenerationEnvironmentCanCompleteAndOverrideStorageSettings | `internal/config` / `internal/config/generation_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoadGenerationEnvironmentCanCompleteAndOverrideStorageSettings$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestLoadGenerationRejectsNonDirectoryStorageRoot | `internal/config` / `internal/config/generation_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoadGenerationRejectsNonDirectoryStorageRoot$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestLoadGenerationBoundsAndValidatesConfigurationFile | `internal/config` / `internal/config/generation_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoadGenerationBoundsAndValidatesConfigurationFile$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestReadSecretFileReloadsPrivateAtomicReplacement | `internal/config` / `internal/config/secret_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestReadSecretFileReloadsPrivateAtomicReplacement$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestReadSecretFileRejectsBroadPermissionsAndOversize | `internal/config` / `internal/config/secret_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestReadSecretFileRejectsBroadPermissionsAndOversize$' ./internal/config` | STO1; CFG1/3; RES5–7 |
| TestRetryPolicyBackoffAndServerFloor | `internal/controller` / `internal/controller/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRetryPolicyBackoffAndServerFloor$' ./internal/controller` | REC1–2; STO6 |
| TestParseRetryAfterBothHTTPForms | `internal/controller` / `internal/controller/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestParseRetryAfterBothHTTPForms$' ./internal/controller` | REC1–2; STO6 |
| TestClassifyAndRestoreDelayConservatively | `internal/controller` / `internal/controller/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestClassifyAndRestoreDelayConservatively$' ./internal/controller` | REC1–2; STO6 |
| TestStrongETag | `internal/dav` / `internal/dav/download_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestStrongETag$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestOpenDownloadHeadersAndMetadata | `internal/dav` / `internal/dav/download_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestOpenDownloadHeadersAndMetadata$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestOpenAuditIsUnconditionalAndIdentityEncoded | `internal/dav` / `internal/dav/download_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestOpenAuditIsUnconditionalAndIdentityEncoded$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestOpenDownloadReturnsPreconditionStatus | `internal/dav` / `internal/dav/download_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestOpenDownloadReturnsPreconditionStatus$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestOpenDownloadKeepsUnsatisfiedRangeStatus | `internal/dav` / `internal/dav/download_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestOpenDownloadKeepsUnsatisfiedRangeStatus$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestOpenDownloadLargeInt64Offset | `internal/dav` / `internal/dav/download_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestOpenDownloadLargeInt64Offset$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestOpenDownloadRejectsMalformedMetadata | `internal/dav` / `internal/dav/download_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestOpenDownloadRejectsMalformedMetadata$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestListPreservesRawETagAndKeepsNormalizedValue | `internal/dav` / `internal/dav/download_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListPreservesRawETagAndKeepsNormalizedValue$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestRootIdentityOmitsCredentialsAndQuery | `internal/dav` / `internal/dav/download_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRootIdentityOmitsCredentialsAndQuery$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestBaseQueryRemainsOnRequestsButNotInRootIdentity | `internal/dav` / `internal/dav/download_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestBaseQueryRemainsOnRequestsButNotInRootIdentity$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestListToStreamsLegalHrefNamesDecodedOnce | `internal/dav` / `internal/dav/list_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListToStreamsLegalHrefNamesDecodedOnce$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestListToRejectsIncompleteOrAmbiguousObservations | `internal/dav` / `internal/dav/list_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListToRejectsIncompleteOrAmbiguousObservations$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestListToMarksCallbackWritesProvisionalUntilComplete | `internal/dav` / `internal/dav/list_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListToMarksCallbackWritesProvisionalUntilComplete$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestListToBoundsWideAndDeepResponses | `internal/dav` / `internal/dav/list_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListToBoundsWideAndDeepResponses$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestListToBoundsFieldsAndResponseBytes | `internal/dav` / `internal/dav/list_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListToBoundsFieldsAndResponseBytes$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestDAVRequestReturnsRetryAfterWithoutNestedRetries | `internal/dav` / `internal/dav/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDAVRequestReturnsRetryAfterWithoutNestedRetries$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestDAVRequestPermitLivesUntilBodyClose | `internal/dav` / `internal/dav/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDAVRequestPermitLivesUntilBodyClose$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestDAVAdmissionCountsHTTP2RequestsAcrossStreams | `internal/dav` / `internal/dav/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDAVAdmissionCountsHTTP2RequestsAcrossStreams$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestDAVThrottleWaitDoesNotTriggerPeerIdleTimeout | `internal/dav` / `internal/dav/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDAVThrottleWaitDoesNotTriggerPeerIdleTimeout$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestDAVCredentialSourceRefreshesPerRequest | `internal/dav` / `internal/dav/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDAVCredentialSourceRefreshesPerRequest$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestDAVAuthenticationDoesNotExposePasswordSourceError | `internal/dav` / `internal/dav/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDAVAuthenticationDoesNotExposePasswordSourceError$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestDAVTransportErrorOmitsURLCredentials | `internal/dav` / `internal/dav/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDAVTransportErrorOmitsURLCredentials$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestDAVRetriesWithFreshDialAfterAddressCorrection | `internal/dav` / `internal/dav/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDAVRetriesWithFreshDialAfterAddressCorrection$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestStandardDialerFallsBackFromFailedIPv6Address | `internal/dav` / `internal/dav/recovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestStandardDialerFallsBackFromFailedIPv6Address$' ./internal/dav` | REC2–3; DATA4; DEL1; RES3/6 |
| TestBoundedLoggerBudgetsHighCardinalityAndMultiDayFailures | `internal/diagnostics` / `internal/diagnostics/logging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestBoundedLoggerBudgetsHighCardinalityAndMultiDayFailures$' ./internal/diagnostics` | OBS1–4; RES3 |
| TestLoggerRedactsBeforeMessageCapAndBoundsDebugCapture | `internal/diagnostics` / `internal/diagnostics/logging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoggerRedactsBeforeMessageCapAndBoundsDebugCapture$' ./internal/diagnostics` | OBS1–4; RES3 |
| TestLoggerNeverWaitsForBlockedOrBrokenSink | `internal/diagnostics` / `internal/diagnostics/logging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoggerNeverWaitsForBlockedOrBrokenSink$' ./internal/diagnostics` | OBS1–4; RES3 |
| TestLoggerRecoveryUsesReservedBudgetAndFiniteEventFields | `internal/diagnostics` / `internal/diagnostics/logging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestLoggerRecoveryUsesReservedBudgetAndFiniteEventFields$' ./internal/diagnostics` | OBS1–4; RES3 |
| TestStatusIsLocalBoundedAndDoesNotInventFutureCoverage | `internal/diagnostics` / `internal/diagnostics/status_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestStatusIsLocalBoundedAndDoesNotInventFutureCoverage$' ./internal/diagnostics` | OBS1–4; RES3 |
| TestMonitorDistinguishesUsefulProgressExternalWaitsAndStalls | `internal/diagnostics` / `internal/diagnostics/status_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestMonitorDistinguishesUsefulProgressExternalWaitsAndStalls$' ./internal/diagnostics` | OBS1–4; RES3 |
| TestMonitorAggregatesConcurrentWorkerActivities | `internal/diagnostics` / `internal/diagnostics/status_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestMonitorAggregatesConcurrentWorkerActivities$' ./internal/diagnostics` | OBS1–4; RES3 |
| TestStatusSnapshotDoesNotWaitForWriterAndIncludesLogCounters | `internal/diagnostics` / `internal/diagnostics/status_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestStatusSnapshotDoesNotWaitForWriterAndIncludesLogCounters$' ./internal/diagnostics` | OBS1–4; RES3 |
| TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration | `internal/maintenance` / `internal/maintenance/reclaimer_directory_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration$' ./internal/maintenance` | RES4; DATA3/6 |
| TestDirectoryCapacityConsumerHelper | `internal/maintenance` / `internal/maintenance/reclaimer_directory_linux_integration_test.go` | linux + integration tag | parent helper only; not a standalone suite member | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryCapacityConsumerHelper$' ./internal/maintenance` | RES4; DATA3/6 |
| TestScanCursorPersistsAcrossReclaimerRestart | `internal/maintenance` / `internal/maintenance/reclaimer_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestScanCursorPersistsAcrossReclaimerRestart$' ./internal/maintenance` | RES4; DATA3/6 |
| TestDatabaseAdvanceBeforeCursorFailureIsSafeToRepeat | `internal/maintenance` / `internal/maintenance/reclaimer_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDatabaseAdvanceBeforeCursorFailureIsSafeToRepeat$' ./internal/maintenance` | RES4; DATA3/6 |
| TestUnknownCursorVersionIsPreservedAndBlocksReclamation | `internal/maintenance` / `internal/maintenance/reclaimer_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestUnknownCursorVersionIsPreservedAndBlocksReclamation$' ./internal/maintenance` | RES4; DATA3/6 |
| TestDedicatedStageThreePipelineIntegration | `internal/publisher` / `internal/publisher/pipeline_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDedicatedStageThreePipelineIntegration$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublishFileDurablyReplacesOwnedContent | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublishFileDurablyReplacesOwnedContent$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestAuditEvidenceAllowsJournaledRepairOfDamagedOwnedFile | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAuditEvidenceAllowsJournaledRepairOfDamagedOwnedFile$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublisherRequiresInitialReplayBeforeMutation | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublisherRequiresInitialReplayBeforeMutation$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublisherReplaySupportsVersionOneFileIntent | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublisherReplaySupportsVersionOneFileIntent$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestIndependentReclamationDeletesOnlyAgedCompletedIntentArtifacts | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestIndependentReclamationDeletesOnlyAgedCompletedIntentArtifacts$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestIndependentReclamationReplaysAfterUnlinkBeforeIntentDelete | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestIndependentReclamationReplaysAfterUnlinkBeforeIntentDelete$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestReplayFinishesPublicationAfterBarrierAndStateFailures | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestReplayFinishesPublicationAfterBarrierAndStateFailures$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublisherTypeChangesAndOwnedDeletion | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublisherTypeChangesAndOwnedDeletion$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublisherPreservesUnknownDestinationAndStagedBytes | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublisherPreservesUnknownDestinationAndStagedBytes$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublishFileRebuildRecoveryRequiresContentEquality | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublishFileRebuildRecoveryRequiresContentEquality$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestEnsureDirectoryTraversesUnownedRebuiltNestedDirectories | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestEnsureDirectoryTraversesUnownedRebuiltNestedDirectories$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestMatchingRebuiltFilePublicationReplaysAfterFailureAndRestart | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestMatchingRebuiltFilePublicationReplaysAfterFailureAndRestart$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublisherRepairsMissingOwnedFileFromVerifiedStage | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublisherRepairsMissingOwnedFileFromVerifiedStage$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublisherCreatesNestedDirectoriesInParentOrder | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublisherCreatesNestedDirectoriesInParentOrder$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublisherReadOnlyMutationFailureRetainsOldAndNewContent | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublisherReadOnlyMutationFailureRetainsOldAndNewContent$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestDeletionReplayDoesNotCompleteWithoutVerifiedRetirement | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDeletionReplayDoesNotCompleteWithoutVerifiedRetirement$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublisherRequiresRepeatedAbsenceBeforeOwnedDeletion | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublisherRequiresRepeatedAbsenceBeforeOwnedDeletion$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublisherDirectoryReplayUsesPreparedIdentityAndPreservesRacingChildren | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublisherDirectoryReplayUsesPreparedIdentityAndPreservesRacingChildren$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestCrashReplayDropsUnsyncedNamespaceChanges | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestCrashReplayDropsUnsyncedNamespaceChanges$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublisherPropagatesCloseAndRetirementFailures | `internal/publisher` / `internal/publisher/publisher_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublisherPropagatesCloseAndRetirementFailures$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestDirectoryPublisherReplayAfterFreshSessionIntegration | `internal/publisher` / `internal/publisher/replay_directory_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryPublisherReplayAfterFreshSessionIntegration$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestDirectoryPublisherRestartBoundaryMatrixIntegration | `internal/publisher` / `internal/publisher/replay_directory_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryPublisherRestartBoundaryMatrixIntegration$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestDirectoryPublisherReplayAcrossContainerRecreationIntegration | `internal/publisher` / `internal/publisher/replay_directory_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryPublisherReplayAcrossContainerRecreationIntegration$' ./internal/publisher` | DATA3/6; DEL2–3; STO3 |
| TestPublisherReplayAtFullIntentPopulationIntegration | `internal/publisher` / `internal/publisher/replay_linux_integration_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestPublisherReplayAtFullIntentPopulationIntegration$' ./internal/publisher` Requires NCSYNC_TEST_DISPOSABLE=1 and NCSYNC_TEST_VOLUME_ROOT. | DATA3/6; DEL2–3; STO3 |
| TestDiscoverThrottleDoesNotUseNetworkIdleTimeout | `internal/push` / `internal/push/discovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDiscoverThrottleDoesNotUseNetworkIdleTimeout$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestDiscoverUsesOCSRequestAndPreservesInstallPathAndEndpointQuery | `internal/push` / `internal/push/discovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDiscoverUsesOCSRequestAndPreservesInstallPathAndEndpointQuery$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestDiscoverClassifiesResponses | `internal/push` / `internal/push/discovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDiscoverClassifiesResponses$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestDiscoverRejectsInvalidAndDowngradedEndpoints | `internal/push` / `internal/push/discovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDiscoverRejectsInvalidAndDowngradedEndpoints$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestDiscoverDoesNotForwardCredentialsAcrossRedirect | `internal/push` / `internal/push/discovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDiscoverDoesNotForwardCredentialsAcrossRedirect$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestDiscoverBoundsResponseAndRequestTime | `internal/push` / `internal/push/discovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDiscoverBoundsResponseAndRequestTime$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestDiscoverPreservesLongRetryAfter | `internal/push` / `internal/push/discovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDiscoverPreservesLongRetryAfter$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestDiscoverHonoursInsecureTLS | `internal/push` / `internal/push/discovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDiscoverHonoursInsecureTLS$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestDiscoverErrorsDoNotExposeCredentialsOrEndpointQuery | `internal/push` / `internal/push/discovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDiscoverErrorsDoNotExposeCredentialsOrEndpointQuery$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestSameOriginUsesEffectivePorts | `internal/push` / `internal/push/discovery_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSameOriginUsesEffectivePorts$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestOneSocketAdmissionDisablesOptionalPush | `internal/push` / `internal/push/listener_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestOneSocketAdmissionDisablesOptionalPush$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestListenerAuthenticatesReportsHintsAndAnswersPing | `internal/push` / `internal/push/listener_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListenerAuthenticatesReportsHintsAndAnswersPing$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestListenerRejectsUnexpectedAuthenticationFrameWithoutLoggingIt | `internal/push` / `internal/push/listener_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListenerRejectsUnexpectedAuthenticationFrameWithoutLoggingIt$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestListenerCancellationInterruptsAuthenticationRead | `internal/push` / `internal/push/listener_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListenerCancellationInterruptsAuthenticationRead$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestListenerAuthenticationTimeoutRemainsUnavailable | `internal/push` / `internal/push/listener_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListenerAuthenticationTimeoutRemainsUnavailable$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestListenerReconnectsAfterLivenessTimeout | `internal/push` / `internal/push/listener_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListenerReconnectsAfterLivenessTimeout$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestListenerCancellationInterruptsReconnectBackoff | `internal/push` / `internal/push/listener_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListenerCancellationInterruptsReconnectBackoff$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestListenerUsesInsecureTLSForWebSocketWhenExplicitlyEnabled | `internal/push` / `internal/push/listener_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListenerUsesInsecureTLSForWebSocketWhenExplicitlyEnabled$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestListenerReconnectRediscoversEndpoint | `internal/push` / `internal/push/listener_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListenerReconnectRediscoversEndpoint$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestListenerRefreshesRotatedCredentialsOnReconnect | `internal/push` / `internal/push/listener_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestListenerRefreshesRotatedCredentialsOnReconnect$' ./internal/push` | REC2/4; RES7; OBS1 |
| TestNextcloudStage44 | `internal/reconcile` / `internal/reconcile/nextcloud_stage44_integration_test.go` | host default | test-integration-other (real Nextcloud; candidate) | `go test -count=1 -run '^TestNextcloudStage44$' ./internal/reconcile` Requires NC_STAGE44_URL/USER/PASSWORD/PROXY_API. | REC4–5; DEL1–3; DATA5 |
| TestPersistentWorkSurvivesFailureAndRestartWhileStableItemsProgress | `internal/reconcile` / `internal/reconcile/reconciler_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPersistentWorkSurvivesFailureAndRestartWhileStableItemsProgress$' ./internal/reconcile` | REC4–5; DEL1–3; DATA5 |
| TestUnownedUnchangedNestedObservationsResumeContentWork | `internal/reconcile` / `internal/reconcile/reconciler_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestUnownedUnchangedNestedObservationsResumeContentWork$' ./internal/reconcile` | REC4–5; DEL1–3; DATA5 |
| TestPostChildCheckDetectsChangingParentAndRescans | `internal/reconcile` / `internal/reconcile/reconciler_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPostChildCheckDetectsChangingParentAndRescans$' ./internal/reconcile` | REC4–5; DEL1–3; DATA5 |
| TestAccessLossKeepsDirectoryWorkAndUnrelatedFilesProgress | `internal/reconcile` / `internal/reconcile/reconciler_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAccessLossKeepsDirectoryWorkAndUnrelatedFilesProgress$' ./internal/reconcile` | REC4–5; DEL1–3; DATA5 |
| TestExcludedEncryptedScopeRetainsOwnedDataAndIncompleteCoverage | `internal/reconcile` / `internal/reconcile/reconciler_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestExcludedEncryptedScopeRetainsOwnedDataAndIncompleteCoverage$' ./internal/reconcile` | REC4–5; DEL1–3; DATA5 |
| TestEncryptedObservationIsPersistedAsExcludedWorkThenReconsidered | `internal/reconcile` / `internal/reconcile/reconciler_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestEncryptedObservationIsPersistedAsExcludedWorkThenReconsidered$' ./internal/reconcile` | REC4–5; DEL1–3; DATA5 |
| TestAbsentExcludedOwnedPathIsRetainedWithIncompleteCoverage | `internal/reconcile` / `internal/reconcile/reconciler_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAbsentExcludedOwnedPathIsRetainedWithIncompleteCoverage$' ./internal/reconcile` | REC4–5; DEL1–3; DATA5 |
| TestWideAndDeepTreeUsesFixedWorkerConcurrency | `internal/reconcile` / `internal/reconcile/reconciler_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestWideAndDeepTreeUsesFixedWorkerConcurrency$' ./internal/reconcile` | REC4–5; DEL1–3; DATA5 |
| TestFullEnumerationBypassesUnchangedEtagsAndResumesQueuedDirectories | `internal/reconcile` / `internal/reconcile/reconciler_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestFullEnumerationBypassesUnchangedEtagsAndResumesQueuedDirectories$' ./internal/reconcile` | REC4–5; DEL1–3; DATA5 |
| TestConfirmedAbsenceSurvivesRestartAndUsesPublisherAfterGrace | `internal/reconcile` / `internal/reconcile/reconciler_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestConfirmedAbsenceSurvivesRestartAndUsesPublisherAfterGrace$' ./internal/reconcile` | REC4–5; DEL1–3; DATA5 |
| TestBulkEmptyRootUsesSeventyTwoHourHoldAndDeletesDescendantsFirst | `internal/reconcile` / `internal/reconcile/reconciler_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestBulkEmptyRootUsesSeventyTwoHourHoldAndDeletesDescendantsFirst$' ./internal/reconcile` | REC4–5; DEL1–3; DATA5 |
| TestDeriveUsesAllocationAndProfiles | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDeriveUsesAllocationAndProfiles$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestDeriveClampsExplicitCeilingsAndDisablesPushAtOneSocket | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDeriveClampsExplicitCeilingsAndDisablesPushAtOneSocket$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestAdmissionCancellationReleaseAndOneSocketPushDisable | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAdmissionCancellationReleaseAndOneSocketPushDisable$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestAdmissionControlRequestSlotIsReserved | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAdmissionControlRequestSlotIsReserved$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestTrackedDialRetainsAndReleasesSocketAndDescriptor | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestTrackedDialRetainsAndReleasesSocketAndDescriptor$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestTrackedDialReleasesReservationsOnDialFailure | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestTrackedDialReleasesReservationsOnDialFailure$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestConcurrentDialRaceCandidatesShareSocketAdmission | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestConcurrentDialRaceCandidatesShareSocketAdmission$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestReservationsAreBoundedAndReleaseOnceUnderConcurrency | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestReservationsAreBoundedAndReleaseOnceUnderConcurrency$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestNetworkLimiterWaitIsCancelableAndMeasured | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestNetworkLimiterWaitIsCancelableAndMeasured$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestAuditRateIsOptionalSubLimitWithinAggregate | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAuditRateIsOptionalSubLimitWithinAggregate$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestAuditReadChunkYieldsOnlyWhenAggregateRateIsCapped | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAuditReadChunkYieldsOnlyWhenAggregateRateIsCapped$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestNormalNetworkWaitersTakePriorityOverAuditBytes | `internal/resource` / `internal/resource/admission_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestNormalNetworkWaitersTakePriorityOverAuditBytes$' ./internal/resource` | RES3/5–7; CAP2/4 |
| TestAggregateReservationsAndRecoveryFloors | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAggregateReservationsAndRecoveryFloors$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestByteReservationsCoverTwoAndFourGiBBoundaries | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestByteReservationsCoverTwoAndFourGiBBoundaries$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestCanceledAggregatePermitCanBeRetried | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestCanceledAggregatePermitCanBeRetried$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestStagingCheckpointSurvivesRestartAndUnknownLookalikesArePreserved | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestStagingCheckpointSurvivesRestartAndUnknownLookalikesArePreserved$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestReclaimOrphansRotatesAcrossRestartAndPreservesCheckpointedAndUnknownFiles | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestReclaimOrphansRotatesAcrossRestartAndPreservesCheckpointedAndUnknownFiles$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestReclaimOrphansHonorsByteInodeBudgetsAndRevisitsSkippedNames | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestReclaimOrphansHonorsByteInodeBudgetsAndRevisitsSkippedNames$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestReclaimAbandonedCheckpointsPreservesLiveOwnerAndReclaimsAgedWork | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestReclaimAbandonedCheckpointsPreservesLiveOwnerAndReclaimsAgedWork$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestCheckpointReclamationFreesOnlyDisposableBytesAboveRecoveryReserve | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestCheckpointReclamationFreesOnlyDisposableBytesAboveRecoveryReserve$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestCheckpointUnlinkFailureRestartsAsAgedUnownedOrphan | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestCheckpointUnlinkFailureRestartsAsAgedUnownedOrphan$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestResumeOwnedVerifiesPrefixAndDropsUncheckpointedTail | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestResumeOwnedVerifiesPrefixAndDropsUncheckpointedTail$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestResumeOwnedRejectsCorruptPrefixAndDiscardsOnlyOwnedArtifact | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestResumeOwnedRejectsCorruptPrefixAndDiscardsOnlyOwnedArtifact$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestShortStageWriteCannotAdvanceCheckpoint | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestShortStageWriteCannotAdvanceCheckpoint$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestPublishedLifecycleHookOnlyClearsStagingReference | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestPublishedLifecycleHookOnlyClearsStagingReference$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestFailedCheckpointCommitKeepsReservationAndArtifactEvidence | `internal/staging` / `internal/staging/staging_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestFailedCheckpointCommitKeepsReservationAndArtifactEvidence$' ./internal/staging` | DATA4; RES2/4; CAP3 |
| TestReclaimAbandonedScanObservationsResumesAndPreservesCompletedScans | `internal/state` / `internal/state/reclaim_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestReclaimAbandonedScanObservationsResumesAndPreservesCompletedScans$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestReclaimAbandonedScanDoesNotTouchNewOrCompletedScans | `internal/state` / `internal/state/reclaim_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestReclaimAbandonedScanDoesNotTouchNewOrCompletedScans$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestDirectoryRepositoryUsesProductionGuardNonRootIntegration | `internal/state` / `internal/state/repository_directory_linux_integration_test.go` | linux + integration tag | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -tags=integration -count=1 -run '^TestDirectoryRepositoryUsesProductionGuardNonRootIntegration$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryUsesVerifiedVolumeAndRejectsSymlinkedDatabaseIntegration | `internal/state` / `internal/state/repository_linux_integration_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestRepositoryUsesVerifiedVolumeAndRejectsSymlinkedDatabaseIntegration$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryRecordsIdentityAndWideIntegers | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryRecordsIdentityAndWideIntegers$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestInspectionRepositoryIsExistingOnlyAndReadOnly | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestInspectionRepositoryIsExistingOnlyAndReadOnly$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestInspectionRejectsSQLiteRecoveryArtifactsWithoutChanges | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestInspectionRejectsSQLiteRecoveryArtifactsWithoutChanges$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestDirectoryRepositoryIdentityRoundTripsWithoutMountBinding | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDirectoryRepositoryIdentityRoundTripsWithoutMountBinding$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestFirstIndexPreflightPreservesEnrollmentArtifactsAndRejectsPartialIndex | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestFirstIndexPreflightPreservesEnrollmentArtifactsAndRejectsPartialIndex$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryAcceptsDemandScaledSQLiteCacheTarget | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryAcceptsDemandScaledSQLiteCacheTarget$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestAuditProgressCursorAndIncompleteCoverageAreDurable | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAuditProgressCursorAndIncompleteCoverageAreDurable$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestMigrateV5AddsIndependentAuditProgressGeneration | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestMigrateV5AddsIndependentAuditProgressGeneration$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestMigrateV7PublishesModeTaggedIdentityGeneration | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestMigrateV7PublishesModeTaggedIdentityGeneration$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestAuditRepairForcesNormalContentWorkAfterFreshParentListing | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestAuditRepairForcesNormalContentWorkAfterFreshParentListing$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestEncryptedDirectoryPersistsUncoveredDescendantsWithoutLosingOwnership | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestEncryptedDirectoryPersistsUncoveredDescendantsWithoutLosingOwnership$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryPreservesUnknownAndKnownZeroSizesAndChecksums | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryPreservesUnknownAndKnownZeroSizesAndChecksums$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestMigrateV2AddsTransferMetadataAndTreatsOldZeroSizesAsUnknown | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestMigrateV2AddsTransferMetadataAndTreatsOldZeroSizesAsUnknown$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryCheckpointOwnershipIsBoundedAndCompareDeleted | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryCheckpointOwnershipIsBoundedAndCompareDeleted$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestCheckpointReclamationCursorAgeAndCompareDelete | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestCheckpointReclamationCursorAgeAndCompareDelete$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestSchemaV6MigrationGivesExistingCheckpointsGracePeriod | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestSchemaV6MigrationGivesExistingCheckpointsGracePeriod$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryCompletesPublicationAndOwnershipInOneTransaction | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryCompletesPublicationAndOwnershipInOneTransaction$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryDeletionIntentAtomicallyCapturesAbsenceEvidence | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryDeletionIntentAtomicallyCapturesAbsenceEvidence$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestStableCompleteListingsPersistIndependentAbsenceEvidenceAndPolicyHolds | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestStableCompleteListingsPersistIndependentAbsenceEvidenceAndPolicyHolds$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestEmptyRootBulkHoldCountsDescendantsAndReappearanceInvalidatesEvidence | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestEmptyRootBulkHoldCountsDescendantsAndReappearanceInvalidatesEvidence$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestChangedRemoteRootIdentityInvalidatesAbsenceEvidence | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestChangedRemoteRootIdentityInvalidatesAbsenceEvidence$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestV3MigrationAddsPersistedAbsenceHoldPolicy | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestV3MigrationAddsPersistedAbsenceHoldPolicy$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestNestedDirectoryAbsenceObservationsRemainIndependent | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestNestedDirectoryAbsenceObservationsRemainIndependent$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestDirectoryScanQueuesChangedChildrenAndRequiresStablePostCheck | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDirectoryScanQueuesChangedChildrenAndRequiresStablePostCheck$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestFullDirectoryScanQueuesUnchangedChildDirectories | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestFullDirectoryScanQueuesUnchangedChildDirectories$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestFullScanWorkSurvivesRepositoryRestart | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestFullScanWorkSurvivesRepositoryRestart$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestUnresolvedWorkSurvivesRestartAndIncompleteScanIsNotCoverage | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestUnresolvedWorkSurvivesRestartAndIncompleteScanIsNotCoverage$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryPagesAtFullMetadataPopulation | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryPagesAtFullMetadataPopulation$' ./internal/state` Default non-short path inserts 200,000 metadata entries; `-short` changes scope. | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryPropagatesWriteAndFileCloseErrors | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryPropagatesWriteAndFileCloseErrors$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryRejectsUnsupportedSchemaWithoutRewriting | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryRejectsUnsupportedSchemaWithoutRewriting$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryRejectsDowngradedNonemptySchemaWithoutRewriting | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryRejectsDowngradedNonemptySchemaWithoutRewriting$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryRejectsIncompleteSchema | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryRejectsIncompleteSchema$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryMigrationPublishesValidatedGenerationAndCompacts | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryMigrationPublishesValidatedGenerationAndCompacts$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestInterruptedMigrationRetainsOldGenerationAndRecovers | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestInterruptedMigrationRetainsOldGenerationAndRecovers$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestInterruptedMigrationWithMissingSourcePreservesCandidate | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestInterruptedMigrationWithMissingSourcePreservesCandidate$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestMissingPublishedGenerationDoesNotCreateEmptyIndex | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestMissingPublishedGenerationDoesNotCreateEmptyIndex$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestMigrationReserveAndFilesystemFailuresKeepOldGeneration | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestMigrationReserveAndFilesystemFailuresKeepOldGeneration$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRebuildDropsUnprovenOwnershipAndRequiresOrderedCompleteSource | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRebuildDropsUnprovenOwnershipAndRequiresOrderedCompleteSource$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRebuildPreservesCorruptSourceAndPublishesUnownedRows | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRebuildPreservesCorruptSourceAndPublishesUnownedRows$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRebuildReopenQueuesUnchangedUnownedContentThroughNestedPaths | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRebuildReopenQueuesUnchangedUnownedContentThroughNestedPaths$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestIncrementalCompactionUsesBoundedRestartableBatches | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestIncrementalCompactionUsesBoundedRestartableBatches$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestIncrementalCompactionSharesRepositoryWithSustainedDiscoveryWork | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestIncrementalCompactionSharesRepositoryWithSustainedDiscoveryWork$' ./internal/state` | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryMaintenanceAtFullPopulation | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryMaintenanceAtFullPopulation$' ./internal/state` Requires NCSYNC_TEST_FULL_MAINTENANCE=1. | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRepositoryCacheSensitiveScalingAboveOneGiB | `internal/state` / `internal/state/repository_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRepositoryCacheSensitiveScalingAboveOneGiB$' ./internal/state` Requires NCSYNC_TEST_CACHE_SCALING=1. | STO2; DATA1/3/6; DEL2–3; RES3/4; CFG4; OBS1 |
| TestRealFourGiBTransferResumeAndReplacement | `internal/transfer` / `internal/transfer/large_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestRealFourGiBTransferResumeAndReplacement$' ./internal/transfer` Requires NCSYNC_LARGE_TRANSFER=1. | DATA4; REC3; CAP1/3 |
| TestProcessVerifiesAndPublishesPrivateTransfer | `internal/transfer` / `internal/transfer/transfer_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestProcessVerifiesAndPublishesPrivateTransfer$' ./internal/transfer` | DATA4; REC3; CAP1/3 |
| TestProcessResumesOnlyTheDurableVerifiedPrefix | `internal/transfer` / `internal/transfer/transfer_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestProcessResumesOnlyTheDurableVerifiedPrefix$' ./internal/transfer` | DATA4; REC3; CAP1/3 |
| TestIgnoredRangeRestartsWithoutMixingVersions | `internal/transfer` / `internal/transfer/transfer_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestIgnoredRangeRestartsWithoutMixingVersions$' ./internal/transfer` | DATA4; REC3; CAP1/3 |
| TestInvalidResumeRangesDiscardCheckpointWithoutPublishing | `internal/transfer` / `internal/transfer/transfer_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestInvalidResumeRangesDiscardCheckpointWithoutPublishing$' ./internal/transfer` | DATA4; REC3; CAP1/3 |
| TestCancellationCheckpointsVerifiedPrefixAndAllowsRestart | `internal/transfer` / `internal/transfer/transfer_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestCancellationCheckpointsVerifiedPrefixAndAllowsRestart$' ./internal/transfer` | DATA4; REC3; CAP1/3 |
| TestUnknownSizeUsesBoundedOneShotAndStillPublishesEmptyFiles | `internal/transfer` / `internal/transfer/transfer_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestUnknownSizeUsesBoundedOneShotAndStillPublishesEmptyFiles$' ./internal/transfer` | DATA4; REC3; CAP1/3 |
| TestHealthySlowResponseCanOutlastPerReadIdleTimeout | `internal/transfer` / `internal/transfer/transfer_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestHealthySlowResponseCanOutlastPerReadIdleTimeout$' ./internal/transfer` | DATA4; REC3; CAP1/3 |
| TestInvalidChecksumAndValidatorNeverPublish | `internal/transfer` / `internal/transfer/transfer_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestInvalidChecksumAndValidatorNeverPublish$' ./internal/transfer` | DATA4; REC3; CAP1/3 |
| TestStep12DirectoryPrimitives | `internal/volume` / `internal/volume/directory_primitives_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestStep12DirectoryPrimitives$' ./internal/volume` Requires disposable Linux fixture variables; scripts run volume and host-bind create/reopen profiles. | STO2–6; RES1; CFG3 |
| TestStep12LockHelper | `internal/volume` / `internal/volume/directory_primitives_linux_test.go` | linux | parent helper only; not a standalone suite member | `Linux: go test -count=1 -run '^TestStep12LockHelper$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectorySessionCreationCapacityAndPermanentLock | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectorySessionCreationCapacityAndPermanentLock$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectoryStatusEndpointUsesPrivateFDAnchoredSocket | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectoryStatusEndpointUsesPrivateFDAnchoredSocket$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectoryStatusEndpointPreservesForeignNameAndReplacesStaleSocket | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectoryStatusEndpointPreservesForeignNameAndReplacesStaleSocket$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectoryEnrollmentIsModeBoundDurableAndIdempotent | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectoryEnrollmentIsModeBoundDurableAndIdempotent$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectoryEnrollmentProbeFailurePreservesEvidenceAndStops | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectoryEnrollmentProbeFailurePreservesEvidenceAndStops$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectoryCheckRejectsMissingAndCorruptEnrollmentReadOnly | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectoryCheckRejectsMissingAndCorruptEnrollmentReadOnly$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectoryEnrollmentWithUnownedRoot | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectoryEnrollmentWithUnownedRoot$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectoryEnrollmentRetriesOnlyEmptyReservedNamespaces | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectoryEnrollmentRetriesOnlyEmptyReservedNamespaces$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectorySessionLockRejectsUnsafeEntries | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectorySessionLockRejectsUnsafeEntries$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectorySessionRejectsForeignLockOwner | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectorySessionRejectsForeignLockOwner$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectorySessionExcludesAliasesAndAllowsDistinctRoots | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectorySessionExcludesAliasesAndAllowsDistinctRoots$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectorySessionRevokesAfterRootReplacement | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectorySessionRevokesAfterRootReplacement$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectorySessionRevokesAfterRootBecomesSymlink | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectorySessionRevokesAfterRootBecomesSymlink$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectorySessionRevokesAfterLockPathReplacement | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectorySessionRevokesAfterLockPathReplacement$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectorySessionDoesNotCreateMissingRootOrFollowRootSymlink | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDirectorySessionDoesNotCreateMissingRootOrFollowRootSymlink$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectorySessionLockHelper | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | parent helper only; not a standalone suite member | `Linux: go test -count=1 -run '^TestDirectorySessionLockHelper$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectoryLockProbeHelper | `internal/volume` / `internal/volume/volume_linux_directory_test.go` | linux | parent helper only; not a standalone suite member | `Linux: go test -count=1 -run '^TestDirectoryLockProbeHelper$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestGuardValiditySeparatesValidatedSessionFromWriterExclusion | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestGuardValiditySeparatesValidatedSessionFromWriterExclusion$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestParseMountInfoEscapedFields | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestParseMountInfoEscapedFields$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestExpectedMountRequiresExactUniqueMountpointAndSource | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestExpectedMountRequiresExactUniqueMountpointAndSource$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestMountIdentityEncodesIndependentMountFields | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestMountIdentityEncodesIndependentMountFields$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestValidateRelativePath | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestValidateRelativePath$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestOpenBeneathRejectsSymlinksAndTraversal | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestOpenBeneathRejectsSymlinksAndTraversal$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestOpenBeneathDoesNotEscapeDuringSymlinkReplacementRace | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestOpenBeneathDoesNotEscapeDuringSymlinkReplacementRace$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDescriptorWriteIsDurableAndCanonical | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDescriptorWriteIsDurableAndCanonical$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDescriptorRejectsNonCanonicalAndDuplicateKeys | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDescriptorRejectsNonCanonicalAndDuplicateKeys$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestFilesystemLockSerializesAliasesByDevice | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestFilesystemLockSerializesAliasesByDevice$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestCheckOnOrdinaryDirectoryRejectsBeforeCreatingAnything | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestCheckOnOrdinaryDirectoryRejectsBeforeCreatingAnything$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDescriptorBindingIncludesRemoteSourceAndMount | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestDescriptorBindingIncludesRemoteSourceAndMount$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestMountedVolumeEnrollmentIntegration | `internal/volume` / `internal/volume/volume_linux_test.go` | linux | test-reliability or test-integration-other (candidate; decide by boundary) | `Linux: go test -count=1 -run '^TestMountedVolumeEnrollmentIntegration$' ./internal/volume` | STO2–6; RES1; CFG3 |
| TestDirectoryStorageCheckAndEnrollment | `internal/volume` / `internal/volume/volume_test.go` | host default | test-fast or test-functional (candidate; decide by measured cost/dependency) | `go test -count=1 -run '^TestDirectoryStorageCheckAndEnrollment$' ./internal/volume` | STO2–6; RES1; CFG3 |

## Script, fixture and assertion ownership

The following is the script-level assertion/fixture crosswalk. A command group
is one inventory unit; its checks are listed explicitly so future selector work
can retain them. Script assertions are not Go test cases and must not be
double-counted as separate Go selectors.

| Script/entry | Fixture and exact invoked case/profile | Assertions/evidence preserved | Candidate leaf and limitations |
|---|---|---|---|
| `scripts/integration.sh stage-4.4` | Disposable Compose project (`db`, `redis`, Nextcloud, Caddy, Toxiproxy, notify_push); `go test -count=1 -run '^TestNextcloudStage44$' ./internal/reconcile`, with `NC_STAGE44_*`. | Push discovery/listener health; polling after silently dropped push; full enumeration despite unchanged nested etags; interrupted listing resumes in new reconciler; reconnect after proxy disconnect. | `test-integration-other` (candidate). Real service, Linux container. |
| `stage-4.6` / `smoke` / `make integration-smoke` | Isolated TLS Nextcloud, exact tmpfs mount at `/service-volume` and lock; `TestStage46PrimaryCutoverAgainstNextcloud`, `NCSYNC_STAGE46_*`. | Enrollment and primary CLI; initial content/update, file-directory replacement, rename, empty-listing hold, cancellation after durable 8-MiB checkpoint, restart/resume 32-MiB transfer, status. | Dedicated exact-root-mount scenario is excluded from required gates by current policy, not passed. Aliases are not extra cases. Real-service behavior remains an evidence need; directory-mode `storage-modes` does not cover every stage assertion. |
| `stage-5.1` | TLS service and exact tmpfs mount at `/service-volume`; `TestStage51IndependentAuditsAgainstNextcloud`, `NCSYNC_STAGE51_*`. | Same-size/same-mtime local corruption repair; remote bytes changed under unchanged repository observation; auth failure preserves old complete copy and repair marker; audit/scrub status. | Dedicated exact-root-mount scenario is excluded, not passed. Its distinct real-service DATA5 assertions are not proved by directory/image smoke; retain the evidence gap. |
| `stage-5.2` | Real service and exact tmpfs mount at `/service-volume`; `TestStage52ReclamationAgainstNextcloud`, `NCSYNC_STAGE52_*`. | Deletion-disabled mirror preservation; aged orphan/checkpoint cleanup; live checkpoint and unknown artifact preservation; abandoned scan cleanup; recovery reserve. | Dedicated exact-root-mount scenario is excluded, not passed. Its distinct real-service maintenance assertions remain mapped and must not be claimed covered without an evidence comparison. |
| `stage-5.3` | One compile, then four `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` profiles: dedicated 256 MiB/1 CPU/capped, dedicated 1 GiB/1 CPU/unlimited, dedicated 2 GiB/1 CPU/capped, directory 256 MiB/1 CPU/capped as UID/GID 1000. Dedicated profiles use exact tmpfs mount at `/service-volume`; directory uses a named volume. `NCSYNC_STAGE53_*`. | Mixed arrivals, outages, audits, maintenance/compaction, conflict preservation, index-rebuild helper semantics, queue drain, 72 simulated hours of audit coverage, resource/RSS/cgroup/FD/socket/thread/goroutine and recovery timing samples. | Dedicated exact-root-mount runs are excluded, not passed; non-root directory profile remains in scope. Keep distinct 1/2-GiB and uncapped/capped workload dimensions in the ledger; they are not equivalent to the 256-MiB directory sample and have no proven in-scope replacement yet. |
| `storage-modes` | Production `linux/arm64` image + constrained non-root directory mode, then dedicated tmpfs CLI smoke. | Image user/arch; read-only root, dropped caps, no-new-privileges; writable data/read-only config mounts and no lock mount; enrollment/sync/update/status; 16-MiB interrupted transfer, durable checkpoint visibility, graceful TERM and container recreation/resume checksum. Then runs the same dedicated exact-root-mount `TestStage46PrimaryCutoverAgainstNextcloud` as standalone stage-4.6. | Directory/image/recreation checks remain in scope. The dedicated stage-4.6 smoke is both a duplicate candidate and explicitly excluded by current policy; it is not required or passed. |
| `scripts/step12-primitives.sh` | `TestStep12DirectoryPrimitives` with volume create and reopen; same selector with Docker host-bind create and reopen; separate read-only reader checks per substrate. On Docker Desktop only, the host-share-limits flag permits the already documented socket-mode fallback. | Directory/session primitives under UID/GID 10000, no capabilities; alias-vs-distinct roots and nested mount behavior; published mirror readable while private control file is not. Volume and host-bind checks are distinct; reader checks are separate assertions, not another Go test invocation. | `test-integration-other` (candidate). Native Linux host-bind behavior and Docker Desktop host-share behavior are distinct environments; neither is inferred from the other. |
| Manual integration stack: `up`, `fixtures [polling|push|restart]`, `push-setup`, `fault-latency`, `fault-clear`, `logs`, `down` | `integration/fixtures/{polling,push,restart}.txt`; generated `.integration.env`; fixed `ncsync-integration` project. | Generated credentials, private loopback ports, stack readiness, upload, notify_push setup and proxy controls. Manual commands do not start a mirror client and are setup/fault-control tools, not acceptance suite cases. | Documented operator/developer utility. Keep isolated; no production env/data is read. |
| Compose healthchecks | `docker-compose.yml`: MariaDB `healthcheck.sh --connect --innodb_initialized`; Redis `redis-cli ping`; Nextcloud `curl -fsS http://localhost/status.php`. | Dependency readiness gates; Caddy/notify_push depend on upstream health. | Fixture plumbing, not application behavior. |

#### Harness assertions and fixture ownership

This finer-grained crosswalk separates script-owned assertions from the Go
acceptance test invoked by each script. It is an ownership/selection record, not
evidence that the commands were executed. `scripts/integration.sh` and
`scripts/step12-primitives.sh` are themselves script entry points, not tracked Go
test declarations.

| Owner | Exact harness assertions / fixture behavior | Evidence class and boundary |
|---|---|---|
| `integration.sh` shared setup (`ensure_env`, `prepare_stack`) | Creates `.integration.env` under `umask 077` with generated credentials and fixed loopback ports; chmods it `0600`; sources only that generated file; checks Docker, curl, OpenSSL and tar; builds/starts the fixed project; polls Toxiproxy API and Nextcloud `/status.php`; creates HTTP/TLS proxy entries only on 404 and rejects unexpected API status. | Disposable fixture safety/readiness only; no ncsync behavior is asserted. The script refuses an existing generated env/workspace/project state for acceptance runs rather than taking ownership of it. |
| `integration.sh stage-4.4` setup | Refuses pre-existing `.integration.env`, `.integration/`, project containers or project volumes; installs/enables pinned notify_push; checks setup output for Redis delivery, server reachability, saved config and absence of “not a trusted proxy”; polls the advertised WebSocket endpoint; uploads its phase fixture using accepted MKCOL outcomes `201`/`405`; passes generated credentials to the exact Go test. | Push/service fixture preconditions; only the invoked `TestNextcloudStage44` assertions establish recovery behavior. Stage 4.4 owns removal of its generated credentials, archive and stack only when that invocation created the env. |
| `integration.sh stage-4.6`, `stage-5.1`, `stage-5.2` TLS setup | Refuses prior state; waits for `https://cloud.test:8443/status.php`; copies only the local public Caddy root; writes mode-restricted stage env; runs one exact Go selector inside the Compose network with tmpfs `/service-volume` and lock mount. | The exact-root dedicated profiles are excluded under current policy, not passed. TLS readiness and teardown are harness behavior; they do not replace directory-mode real-service evidence. |
| `integration.sh storage-modes` image and runtime assertions | Refuses existing project resources, generated workspace/env, or image tag; builds `linux/arm64`; rejects root-configured image; provisions labeled data/config volumes; writes minimal directory config and secret fixture with restrictive modes; checks TLS DAV `PROPFIND` returns 207; inspects each client for UID 1000, read-only root, dropped capabilities, no-new-privileges, writable `/data`, read-only config and absence of dedicated lock mount. | In-scope production-image and non-root directory deployment evidence. Assertions are owned by the script, while CLI enrollment/sync/status assertions are owned by the invoked image commands. |
| `integration.sh storage-modes` content and recovery assertions | Checks initial and updated mirror bytes; checks status mode and `directory_identity_only`; throttles DAV and requires a 1-MiB range to last at least 2 seconds; observes durable staging at 8 MiB; sends TERM and rejects success/SIGKILL exit outcomes; checks status reports unresolved durable work; reruns sync and compares SHA-256 with source; checks final directory status. | Distinct directory-mode interrupted-transfer/container-removal-recreation evidence; exact bytes/status predicates are independent script assertions, not new Go selectors. The later dedicated stage-4.6 smoke is excluded and a duplicate candidate, not part of the directory-mode pass claim. |
| `integration.sh stage-5.3` harness | Refuses reused project or directory volume; compiles the Go test once; invokes four separate environment profiles; caps each at one CPU and matching memory/swap, sets `GOMAXPROCS=1`, TLS/env, and profile mode/budget/capped controls; directory profile runs UID/GID 1000 with no capabilities and no-new-privileges. | Distinct profile selection/runtime constraints; measured workload assertions are in `TestStage53MixedWorkOutageRecoveryAgainstNextcloud`. The three dedicated real-root-mount profiles are excluded; directory 256-MiB profile remains in scope. Cleanup removes the stage-owned volume only if created by this invocation. |
| `integration.sh` safety and teardown functions | For acceptance commands, checks the fixed project and workspace are unused before installing cleanup traps. Stage cleanups preserve command status, remove only invocation-created env/workspace/stack; storage-modes additionally tracks/removes its labeled client containers, created named volumes and image tag; stage 5.3 tracks its dedicated directory workload volume. `down` is an explicit manual destructive operation scoped to the named project/volumes and generated files. | Fixture-isolation and cleanup contract. This does not demonstrate that every interruption path was exercised; a failed acceptance invocation must retain its command failure even if cleanup succeeds, and cleanup failure changes the result to failure. |
| `docker-compose.yml` health/dependency wiring | MariaDB waits for initialized InnoDB; Redis requires `PING`; Nextcloud requires `/status.php`; Caddy waits for healthy Nextcloud; notify_push waits for healthy Nextcloud and Redis. Fault-proxy exposes only loopback host ports and provides `cloud.test` network alias. | Compose readiness/routing plumbing. No healthcheck proves DAV correctness, ncsync recovery or host/device behavior. |
| `step12-primitives.sh` preparation and four primitive profiles | Creates unique labeled primary/nested volumes and a disposable host bind; provisions aliases, a nested mount, and ownership/mode fixtures; then invokes `TestStep12DirectoryPrimitives` for volume `create` and `reopen`, followed by host-bind `create` and `reopen`. The script grants `NCSYNC_STEP12_HOST_SHARE_LIMITS=1` only when Docker reports Docker Desktop; native Linux keeps strict socket-mode assertions. The bind root stays host-runner-owned and is mode 01777, while its probe subtree is owned by UID/GID 10000. | Linux-backed volume create/reopen and host-bind create/reopen remain separate substrate evidence. Parent tests own child-helper results; direct helper selectors are not independent cases. Docker Desktop host-share behavior is not inferred from native Linux host binds, or vice versa. |
| `step12-primitives.sh` reader profiles | After each substrate's reopen phase, starts a read-only, capability-dropped UID/GID 10001 reader; asserts published `.step12-object` bytes are readable and private `.step12-object-id` is not readable. | Two distinct read-only reader assertions (volume, bind), separate from the parent Go probes and each other. |

### Current discovery and runner evidence

- `go test -list '^Test' ./...` completed on Darwin/arm64, Go 1.27.4 and
  confirmed the host-selected declarations. It is discovery only; test bodies
  are not executed by `-list`.
- `docker run --rm --platform linux/arm64 -v "$PWD:/src" -w /src golang:1.27
  go test -tags=integration -list '^Test' ./...` completed and listed the Linux
  plus integration selection. This is list-only; it did not execute Linux
  bodies or prove runtime capabilities. The image downloaded Go modules on this
  run.
- The Linux inventory includes `linux` files without the `integration` tag as
  well as `linux && integration` files. Filename suffixes alone do not establish
  build selection. Helper-process declarations are launched by their parent
  test via subprocess environment; running their selector directly is not an
  equivalent parent assertion.
- Runtime snapshot: macOS Darwin/arm64; Docker Desktop 27.5.1 client/server,
  Linux `aarch64`, 14 Docker CPUs, 8,217,014,272 bytes Docker memory. The host
  `docker info` observation is not an isolated cgroup quota and does not provide
  CI resource feasibility. Project has no tracked `.github/**` workflow or CI
  runner budget, and no Raspberry Pi runner evidence.
- Linux privilege boundaries include real mount/filesystem and root/non-root
  identity fixtures. Docker Desktop bind tests depend on its host-sharing
  implementation; `step12-primitives` is not interchangeable with Linux volume
  behavior. Actual device, power-loss, host systemd/boot, long-run and full
  4-TiB/256-MiB workload evidence remains manual/unverified.
- Current profiles requiring individual disposition: 4-GiB transfer
  (`NCSYNC_LARGE_TRANSFER=1`); default non-short 200,000 metadata paging;
  full-maintenance population (`NCSYNC_TEST_FULL_MAINTENANCE=1`); cache scaling
  (`NCSYNC_TEST_CACHE_SCALING=1`); publisher full-intent population
  (`NCSYNC_TEST_DISPOSABLE=1`, `NCSYNC_TEST_VOLUME_ROOT`); `step12` volume and
  host-bind create/reopen/reader subprofiles; stages 4.4/4.6/5.1/5.2 and four
  stage-5.3 resource/mode profiles; and storage-modes image/directory plus its
  duplicated dedicated smoke.
- No fresh cold/warm comparison or per-profile memory/disk/duration budget is
  established by this round. Existing round-1 baseline is a single host suite
  sample; it is not a repeatable timing matrix. The absence of a checked-in CI
  definition means runner architecture, privilege, disk, memory and timeout
  feasibility are unknown rather than satisfied.

### Round-5 clause evidence: CLI, configuration and scheduler cases

The following source review narrows three test families whose declaration-ledger
rows previously carried broad candidate families. Requirement IDs here identify
the observable claim actually asserted by these named cases; they are not a
complete requirement-to-test matrix. Exact leaf assignments remain for 1.2.
Selectors are package-local and run with `go test -count=1 -run '^<name>$'
<package>`.

| Declaration(s) | Source-confirmed behavior and assertion boundary | Narrow requirement evidence |
|---|---|---|
| `TestRunCLICheckIsReadOnlyAndExplicit` | Injected loader receives the selected config path; `check` prints configuration-valid but not readiness; the directory retains only its original config file. It does not test storage readiness or the real config parser. | CFG1 (separate config validation from readiness; no mutation). |
| `TestRunCLIDirectoryModeUsesCompletedRuntimeContracts` | Nested cases: read-only config check exits 0; readiness check exits 3 and reports `directory_identity_only`; enrollment reports that assurance; `serve`, `sync-once`, and `status` dispatch their expected command; only check/enroll invoke those dependencies. Loader parses a minimal directory config. Runtime is stubbed: no real enrollment, sync, endpoint, or storage assertion. | STO6, OBS1, CFG2/CFG5 (directory assurance/CLI dispatch boundary only). |
| `TestRunCLICommandAndExitBehavior` | Nested cases pin runtime-unavailable errors for serve/one-shot/status, unsupported off-Linux enrollment, unenrolled readiness, unknown command, invalid readiness flag placement, and unexpected argument exit classes. Dependencies are stubs. | CFG1/CFG2, STO6 (command validation/error class only; not operational recovery). |
| `TestRunCLIReportsConnectedRuntimeResult` | A stubbed `sync-once` result with exit 3 and a deletion-hold message is emitted on stderr unchanged; stdout stays empty. | DEL2, OBS1 (CLI preserves a runtime result; no deletion policy or status computation tested). |
| `TestRunCLIUnexpectedOutputFailureUsesExitOne` | A failing writer on config-check output returns exit 1. | CFG1 (output failure handling only). |
| `TestRunCLIUsesGuardedVolumeOperations` | Readiness dispatches check but not enrollment and reports unsupported remaining checks; enrollment dispatches enrollment but not readiness; identity error maps to the documented failure class. | STO2, STO6, CFG1 (guarded dependency dispatch and error mapping only). |
| `TestLoadGenerationPrecedenceAndImmutableSnapshot` | File plus environment overrides URL, root, deletion policy and memory budgets; file account/source-root and dedicated mode/token remain; effective memory profile is checked; mutating a returned source value does not mutate the generation. | STO1, CFG1 (precedence, snapshot ownership and selected fields); does not enumerate every field's precedence. |
| `TestLoadGenerationValidatesCrossFieldMemoryBudget` | Rejects an explicit Go limit above the derived budget; accepts a smaller environment limit and passes it to the resource request. | RES5, CFG1 (validation/planner propagation; no runtime RSS/cgroup evidence). |
| `TestLoadGenerationProfiles`; `TestLoadGenerationDefaultsToOneGiBProfile` | Checks derived Go soft-limit/cache targets at 256 MiB, 1 GiB and 2 GiB budgets, and the default 1 GiB profile. | RES5, CFG1 (pure derivation/default values; not measured performance or charged-memory proof). |
| `TestLoadGenerationResourceCeilingsAndNetworkRate` | Checks parsed CPU/worker/request/connection ceilings and aggregate/audit rate, selected environment overrides, resource-request propagation, and explicit unlimited rates. | RES5–7, CFG1 (settings/planner contract; not actual concurrency, on-wire rate or CPU enforcement). |
| `TestLoadGenerationRejectsInvalidConfigurations` | Nested invalid-input cases cover missing/unknown/variant/duplicate keys; unsupported schema and legacy volume fields; missing/invalid mode/mount identity/root; nulls, non-HTTPS/userinfo/query secrets, unknown password field and traversal; memory minimum/derived limit and unknown, duplicate, legacy, empty or malformed overrides; invalid resource ceilings/rates. Every error is checked for selected actionable text and secret exclusion. | STO1, CFG1, CFG2, RES5–7 (only listed invalid-input variants; no complete field crosswalk). |
| `TestLoadGenerationSupportsEnvironmentOnlyStorageConfiguration`; `TestLoadGenerationEnvironmentCanCompleteAndOverrideStorageSettings` | Environment-only directory config has no mount token; a directory file config can be explicitly overridden to dedicated with a new root and mount identity. | STO1, CFG1 (environment-only and cross-source merge cases). |
| `TestLoadGenerationRejectsNonDirectoryStorageRoot` | Rejects a regular file as storage root with a field-specific existing-absolute-directory error. | STO1, CFG1. |
| `TestLoadGenerationBoundsAndValidatesConfigurationFile` | Rejects a configuration larger than `maxConfigBytes` and malformed/trailing JSON inputs. | CFG1 (file-size and syntax boundary only). |
| `TestReadSecretFileReloadsPrivateAtomicReplacement` | Reads a 0600 secret, atomically replaces it and reads the new value on a subsequent read. | REC1, CFG2/CFG3 (secret-file reader observes replacement; does not prove a running scheduler picks up or authenticates rotated credentials). |
| `TestReadSecretFileRejectsBroadPermissionsAndOversize` | Rejects a broad-mode secret without including its contents in the error, then rejects a 0600 file exceeding `maxSecretBytes`. | CFG1, OBS3 (secret-file permission/size and error redaction; no host secret-mount ACL test). |
| `TestSchedulerYieldsStorageSessionFailureToSupervisor` | Preserves both the storage-recovery classification marker and identity cause when the sync run returns `volume.ErrIdentity`. | STO6 (failure-classification handoff only; it does not test descriptor/source identity binding or invoke a process supervisor). |
| `TestSchedulerSerializesAndCoalescesHintsWhilePassRuns` | Holds a sync pass while multiple hints arrive, including a late hint; observes exactly one queued follow-up and maximum one concurrent pass. | REC4 (hint coalescing/serialized passes; not ordered push journal semantics). |
| `TestSchedulerPollingContinuesWhenPushBecomesReady`; `TestSchedulerRequiredUnavailableStillPollsAndOnceBypasses`; `TestSchedulerRequiredDisconnectKeepsPollingEnabled`; `TestSchedulerOffAndHealthyPushBothPoll` | Separate cases cover polling before/after push readiness, required-mode auth failure/disconnect, push disabled, and healthy push; hints still trigger work, and one-shot executes once despite unavailable required push. | REC4; CFG2 for continuous-vs-one-shot distinction. Tests use fake hints and millisecond polling, not a live push server or production schedule. |
| `TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff` | Fake revoked credentials fail once, then become rotated; retries observe the new value, recreate transports, and publish recovering/waiting/idle states with deterministic jitter and short configured delays. | REC1–2 (injected credential refresh and one scheduler retry path; not real secret-file auth or server `Retry-After`). |
| `TestSchedulerRunsBoundedDependencyProbeIndependentOfSyncPasses` | Independent probe sequence succeeds, fails once, then recovers; sync pass count confirms the failed probe suppresses an extra pass until recovery. The test uses a 20-ms interval and synthetic storage failure. | STO6, REC2 (independent finite probe and recovery sequencing; does not establish the ≤5-minute production bound). |
| `TestSchedulerKeepsFatalOutcomeBlockedUntilCorrection` | Fatal identity error enters blocked state; after the fake condition clears, a later pass returns to idle. | REC1, STO6 (in-memory state transition only; does not test identity binding, persistent diagnosis or deployment recovery). |
| `TestSchedulerStopsAdmissionAndCancelsCurrentWorkOnShutdown` | Cancels a blocked pass, returns cleanly, and calls stop-admission exactly once. | Operational requirement, shutdown clause: admission/cancellation only; it does not assert preservation of durable restart state, process-signal handling or filesystem durability. |
| `TestSchedulerSchedulesFullEnumerationIndependently`; `TestSchedulerCoalescesFullScanTickWhileRetryIsPending`; `TestSchedulerDefersHintsUntilFailedPassRetry` | Verify separately scheduled full scan retries after enqueue failure; full-scan triggers coalesce while retry is pending; hints are deferred behind a failed pass retry. These exercise scheduler callbacks, not reconciliation listing or etag behavior. | REC4–5 (schedule/admission only; no proof of full-list semantics, item fairness or durable pending-work persistence). |

#### Runner budget decision and limits

The user explicitly authorized a 1.1 round-limit reset/extension to **eight total
rounds for 1.1 only**, because the case-level inventory and requirement matrix
remain incomplete. The user selected the standard free GitHub-hosted public
repository Linux arm64 runner budget: `ubuntu-24.04-arm`, 4 CPUs, 16 GB RAM,
14 GB SSD; workflow target 5–10 minutes and hard maximum 10 minutes. Source:
[GitHub-hosted runner specifications](https://docs.github.com/en/actions/reference/runners/github-hosted-runners).
This is an authorized planning budget, not evidence that a runner was provisioned
or a workflow executed. There is still no checked-in workflow and no measured
Linux runner timing/resource trace. No gate, fixture or expensive profile is
waived: any future suite design must preserve each required case/profile or
identify a separately justified manual-only boundary and must demonstrate its
runtime within the budget. Until a Linux/arm64 execution is measured, fit remains
unverified; the 14-GB SSD and 10-minute maximum are explicit feasibility risks.

### Round-6 clause evidence: audit, diagnostics and maintenance cases

This review covers the current `internal/audit`, `internal/diagnostics` and
`internal/maintenance` test declarations. The mappings narrow the assertions
actually present; they do not complete the remaining requirement matrix or
finalize leaf assignments. Case selectors use
`go test -count=1 -run '^<name>$' <package>` unless marked Linux/integration.

| Declaration | Source-confirmed behavior and assertion boundary | Narrow requirement evidence |
|---|---|---|
| `TestLocalScrubDetectsSameSizeCorruptionAndQueuesNormalWork` | Fake local bytes have the expected size but wrong digest; the auditor queues normal repair and keeps coverage incomplete. Remote content is fake and is not published by this test. | DATA5 (local digest damage is detected and repair work queued); OBS1 (missed coverage is not promoted). |
| `TestLocalScrubQueuesRepairForMissingOwnedFile` | Missing local owned file queues repair in the fake repository. It does not exercise an available remote source or actual repair. | DATA5 (missing-file detection and queue only). |
| `TestRemoteAuditDetectsBytesChangedUnderUnchangedMetadata` | Fake remote returns changed same-length bytes; audit API is unconditional and repair is queued despite a matching validator. No real service, bandwidth accounting or rate-limit measurement. | DATA5 (unconditional-content detection boundary); RES6 is not established by this case. |
| `TestRemoteAuditRecordsInaccessibleItemAndContinuesFairly` | One fake item returns an error; the next item is still examined, cursor advances and the cycle records a miss. | DATA5, REC5 (bounded batch continues and retains incomplete coverage). |
| `TestAuditCursorResumesFairlyAndRetainsMissedCoverage` | A new auditor instance resumes after the fake repository's durable cursor; completing a cycle with a prior miss does not advance `LastComplete`. The repository is in-memory, not process-persistent storage. | DATA5, REC5, OBS1 (cursor/cycle behavior and no false complete-coverage claim; persistence itself is not proved). |
| `TestAuditCancellationKeepsLastDurableItemCursor` | Cancellation during a blocked fake second item returns `context.Canceled`, preserves the first item's cursor and resumes without re-auditing that committed item. | REC3, REC5, DATA5 (deterministic cancellation and retained item progress; not a real transport/process restart). |
| `TestDirectoryLocalAuditUsesGuardAndQueuesRepairIntegration` | Linux + `integration`; disposable enrolled directory storage, production guard and repository are used. A damaged owned mirror file increments examined/missed/repair counts and queues repair; the fake remote fails if called. No environment opt-in or external service. The fixture does not control or assert a non-owner UID, group/ACL access, or reader permissions. | DATA5 (guarded local audit/repair-queue boundary); does not prove STO4 non-owner permission/reader behavior, remote repair, or device durability. |
| `TestBoundedLoggerBudgetsHighCardinalityAndMultiDayFailures` | Three simulated days of unique paths produce bounded emitted bytes, coalesced summaries and redacted URL secrets; arbitrary components are not retained. Clock is synthetic, sink is an in-memory buffer. | OBS2–4, RES3 (bounded-cardinality/log-byte behavior under simulated time; no host log-retention evidence). |
| `TestLoggerRedactsBeforeMessageCapAndBoundsDebugCapture` | Checks URL/query and authorization/JSON redaction, oversized-message omission before parsing, bounded debug capture and expiry. Sink/debug buffers are local test fixtures. | OBS3–4 (redaction, input/output/debug bounds; no deployment sink-retention test). |
| `TestLoggerNeverWaitsForBlockedOrBrokenSink` | A blocked sink is held while 1,000 log calls and a local status snapshot complete; queue drops and close timeout are checked, then an erroring sink increments its error counter. | OBS1, OBS3 (local status and nonblocking/bounded sink behavior; no production supervisor capture test). |
| `TestLoggerRecoveryUsesReservedBudgetAndFiniteEventFields` | Repeated identical failures are coalesced; a simulated later recovery event is still emitted from the reserved budget and arbitrary event values are excluded. | OBS2–3 (recovery signal/cardinality budget; no actual outage-duration measurement). |
| `TestStatusIsLocalBoundedAndDoesNotInventFutureCoverage` | Initial snapshot is alive/pending with a fixed worker set; unknown worker and arbitrary reason are normalized; degraded readiness remains distinct from coverage, stale work is marked stalled, and external wait is not called a stall. | OBS1 (bounded fields, independent health dimensions and stale-progress boundary). |
| `TestMonitorDistinguishesUsefulProgressExternalWaitsAndStalls` | Synthetic clock checks stall, long external wait, return from wait, useful progress, and nested wait reference-counting. No scheduler or real-time outage is exercised. | OBS1 (progress-state classification; elapsed time is simulated). |
| `TestMonitorAggregatesConcurrentWorkerActivities` | Two concurrent auditor activities aggregate so one waiting activity does not mask another running one; states change to waiting and stopped as activities finish. | OBS1, RES3 (bounded worker signal aggregation, not a goroutine-growth stress test). |
| `TestStatusSnapshotDoesNotWaitForWriterAndIncludesLogCounters` | A local snapshot exposes a suppressed-log counter while the logger is attached. It does not block the sink or measure snapshot latency; the separate blocked-writer case is `TestLoggerNeverWaitsForBlockedOrBrokenSink`. | OBS1, OBS3 (suppressed-counter publication; no OBS2 transition/aggregation assertion here, and no independent nonblocking-sink proof). |
| `TestScanCursorPersistsAcrossReclaimerRestart` | Reconstructs the reclaimer over shared fake scan/staging/publisher repositories and checks paging cursors resume across batches; it does not restart a process or reload all repository fakes from disk. | RES4, DATA3 (batch cursor handoff; partial durability claim only). |
| `TestDatabaseAdvanceBeforeCursorFailureIsSafeToRepeat` | Injected cursor-file rename failure is surfaced after a fake database page advances; a new reclaimer safely repeats the operation once the failure is removed. | DATA3, RES4 (idempotent retry around cursor publication failure; database is a fake). |
| `TestUnknownCursorVersionIsPreservedAndBlocksReclamation` | A future-version cursor file is rejected without rewriting its bytes or invoking repository reclamation. | DATA6, RES4 (fail-closed preservation; no broader state-corruption matrix). |
| `TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration` | Linux + `integration`; requires root supervisor capability to spawn UID/GID 10000 worker and UID 10001:10000 capacity consumer; non-root direct invocation skips. The worker owns the supplied fixture root; this is not the STO4 non-owner group/ACL-root case. Asserts read-only staging failure then retry, concurrent external capacity consumption, bounded maintenance, aged owned staging/checkpoint reclamation, and preservation of active checkpoints, unknown staging artifacts, unrelated siblings, lock and enrollment descriptor. It has no crash/fault transition or corrupted-state assertion. | RES2, RES4 (shared-capacity/advisory and owned-reclamation/preservation boundaries); the non-root-owned-root fixture is not full STO4 evidence, and does not establish DATA3 crash recovery or DATA6 corrupt-state handling. |
| `TestDirectoryCapacityConsumerHelper` | Parent-process-only helper: selected with `NCSYNC_DIRECTORY_FIXTURE_ROLE=capacity-consumer`, verifies UID/GID 10001:10000 and writes a 4-MiB fixture file. Do not assign as an independent suite case. | RES2 (fixture support only; not standalone product evidence). |

#### Round-6 local Docker measurement and verification

The user selected local Docker with an 8-GB memory limit for this case. Commands
used Docker Desktop Linux `aarch64`, `--platform linux/arm64`, `--cpus=4` and
`--memory=8g`; the container observed `memory.max=8589934592` and
`cpu.max=400000 100000`. These are **local development measurements only**:
they are not GitHub-hosted-runner evidence, do not establish fit to the separate
`ubuntu-24.04-arm` 16-GB/14-GB/10-minute planning budget, and waive no profiles or
gates.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./internal/audit ./internal/diagnostics ./internal/maintenance` | Passed on Darwin/arm64; package times 0.254s, 0.285s and 0.281s; total command wall time 0.73s. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 go test -count=1 -tags=integration ./internal/audit ./internal/diagnostics ./internal/maintenance` | Passed on local Docker Linux/arm64; package times 0.328s, 0.056s and 0.342s; total wall 16.02s including first-use module downloads. This exercised the audit guarded-directory case and the privileged maintenance parent with its non-root child processes. |
| `docker run ... --memory=8g ... go test -count=1 -run '^TestRepositoryPagesAtFullMetadataPopulation$' ./internal/state` with cgroup `memory.max`, `cpu.max`, `memory.peak` capture | Passed: default 200,000-entry paging profile reported 5.394s; cgroup peak was 1,431,449,600 bytes (about 1.33 GiB), with enforced 8-GiB memory and 4-CPU limits. Whole Docker invocation took 19.22s including module downloads/container startup. A single local sample, not cold/warm comparison, full CAP-envelope proof or GitHub-runner result. |
| Initial timing wrapper using macOS `/usr/bin/time -f` | Wrapper rejected the GNU-only option before launching Docker; no test executed. The corrected measurement used macOS `/usr/bin/time -p` and cgroup files. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed. |
| 44-file / 286-declaration source-to-ledger audit | Passed after this supplemental section: 44 tracked test files, 286 source declarations and 286 ledger declarations; exact `(source path, declaration)` multiset equality. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check` | Passed after documentation edits. |
| `golangci-lint run ./...`, `go vet ./...`, `go test -race ./...` | Passed on Darwin/arm64; lint 0 issues, vet no findings, all 15 race-test package results cached. Cached result is not fresh race execution evidence. |
| Real-service stages, `storage-modes`, `step12-primitives`, 4-GiB transfer, full maintenance/cache/full-intent profiles, and four stage-5.3 profiles | Not run in this round. No required fixture/profile or common gate is waived. |
| GitHub-hosted `ubuntu-24.04-arm` workflow timing/resource/privilege feasibility; representative cold/warm profile matrix | Not measured. Local Docker data must not be used as runner evidence; this feasibility prerequisite remains open. |

### Round-7 clause evidence: DAV request, listing and recovery cases

This pass covers all 24 top-level declarations in
`internal/dav/{download,list,recovery}_test.go`. The tests use local
`httptest` servers, injected callbacks, fake DNS, or pure inputs; they do not
depend on Nextcloud credentials or an external network. Nested case distinctions
are noted where material. These are source-confirmed assertions, not final leaf
assignments or proof of the broader production requirements.

| Declaration | Source-confirmed behavior and assertion boundary | Narrow requirement evidence |
|---|---|---|
| `TestStrongETag` | Accepts quoted strong validators, including empty opaque value; rejects weak, unquoted, malformed, multi-value, wildcard and newline forms. | DATA4 (validator syntax only; does not prove the server's validator is truthful). |
| `TestOpenDownloadHeadersAndMetadata` | Local server checks offset `Range`, `If-Range`, `If-Match`, identity encoding, partial status and parsed range/length/ETag metadata. | DATA4 (request/response metadata only; does not verify a local checkpoint or end-to-end resume). No REC3 timing, cancellation or bounds evidence. |
| `TestOpenAuditIsUnconditionalAndIdentityEncoded` | Local server sees GET without range or conditional validators, identity encoding, and caller reads the returned body. | DATA5 (unconditional audit request boundary); no audit scheduling, bandwidth budget or changed-content decision. |
| `TestOpenDownloadReturnsPreconditionStatus` | Preserves HTTP 412 as response status rather than converting it into a transport failure. | DATA4 (precondition outcome remains available to caller); no resume/restart orchestration. |
| `TestOpenDownloadKeepsUnsatisfiedRangeStatus` | Preserves HTTP 416 when an offset is unsatisfied. | DATA4 (range outcome remains available to caller); no fallback/replacement behavior. |
| `TestOpenDownloadLargeInt64Offset` | Nested offsets 2, 4 and 5 GiB are rendered without narrowing to a smaller integer; fake server returns 416. | DATA4 (large range-offset representation only; no 4-GiB transfer or resource profile). |
| `TestOpenDownloadRejectsMalformedMetadata` | Nested malformed/overflowing Content-Range and non-identity Content-Encoding responses are rejected. | DATA4 (range/representation validation only; not every range/length mismatch). It does not establish REC3 connection, duration or input-size bounds. |
| `TestListPreservesRawETagAndKeepsNormalizedValue` | Local DAV XML preserves a strong and weak wire ETag separately from the normalized value; absent ETag stays empty. | DATA4 (metadata representation only; no trustworthy-version guarantee). |
| `TestRootIdentityOmitsCredentialsAndQuery` | Root identity does not contain URL user/password or configured password. It does not assert the complete identity tuple or compare identity before/after credential rotation. | No direct DATA1/CFG3 credit: omission alone does not prove durable identity binding or rotation stability. No OBS3 credit: this is not a logging assertion. |
| `TestBaseQueryRemainsOnRequestsButNotInRootIdentity` | Request keeps the base URL path/query and root identity omits query token text. | No direct DATA1 credit: it does not validate the durable server/account/root/storage identity tuple. |
| `TestListToStreamsLegalHrefNamesDecodedOnce` | Decodes spaces, percent, UTF-8, literal encoded slash text, and ampersand once; preserves directory type and missing optional size/ETag sentinels. | RES1 (DAV name decoding only; no destination-filesystem portability evidence). This does not test complete-list validation or absence evidence under DEL1. |
| `TestListToRejectsIncompleteOrAmbiguousObservations` | Rejects truncated XML, required-property failure/absence, foreign origin, outside-root/wrong-depth paths, encoded separators, traversal, duplicates, aliases, case collisions and Unicode-normalization collisions. Optional checksum-property 404 remains accepted. These are nested subtests of one parent case. | DEL1 (complete-list validation boundaries); RES1 (reported name collisions); does not detect a consistently wrong successful provider listing. |
| `TestListToMarksCallbackWritesProvisionalUntilComplete` | Callback receives root and one file before a later child 403 makes `ListTo` return an error. The test does not assert repository persistence/rollback or that callers mark those observations provisional. | No direct DEL1 compliance credit: exposes partial callback delivery before failure, so callers must avoid treating it as a complete listing. The consumer-side absence-evidence rule is not asserted here. |
| `TestListToBoundsWideAndDeepResponses` | Nested wide response stops with error without visiting more than `maxListingEntries`; excessive XML nesting is rejected. | RES3, DEL1 (entry-count/depth parser bounds and invalid listing; no full memory envelope). |
| `TestListToBoundsFieldsAndResponseBytes` | Nested oversized XML field and oversized response body each cause an error. | RES3, DEL1 (field/response-byte bounds; no adversarial duration or aggregate multi-request stress). |
| `TestDAVRequestReturnsRetryAfterWithoutNestedRetries` | Local 503 with `Retry-After: 120` becomes `StatusError` with a two-minute delay; exactly one request is made by the DAV client. | REC2 (single-attempt handoff and delta-seconds server floor; HTTP-date form/controller behavior is covered elsewhere, not here). |
| `TestDAVRequestPermitLivesUntilBodyClose` | With one request slot, admission remains unavailable until response body close, then can be acquired. | RES3 (request-slot lifetime); does not measure descriptor/connection peaks. |
| `TestDAVAdmissionCountsHTTP2RequestsAcrossStreams` | Local TLS HTTP/2 server receives at most one concurrently active request despite two streams/tasks under a one-request admission limit. | RES3, RES7 (configured request-admission ceiling across HTTP/2 streams; not default allocation scaling). |
| `TestDAVThrottleWaitDoesNotTriggerPeerIdleTimeout` | A local 1-byte/sec application limiter causes a wait exceeding 500ms; download body still completes with a 20ms configured idle timeout and 3s context. | RES6, REC3 (throttle wait does not trigger peer-idle failure; synthetic local transfer, not strict wire-rate/overhead proof). |
| `TestDAVCredentialSourceRefreshesPerRequest` | Injected password callback changes from revoked to rotated between two requests; first gets auth error, second succeeds. | Callback refresh behavior only, not direct REC1 evidence: the test does not exercise the supported secret-file mechanism or service recovery after rotation. |
| `TestDAVAuthenticationDoesNotExposePasswordSourceError` | Error from injected password source contains a base64 secret, but returned authentication error omits the secret. | Secret-free returned-error behavior only; not OBS3 log-redaction evidence because no log sink is exercised. |
| `TestDAVTransportErrorOmitsURLCredentials` | Failed local transport error is a `RequestError` and omits URL and application credentials. | Secret-free returned-error behavior only; not OBS3 log-redaction or host-retention evidence. |
| `TestDAVRetriesWithFreshDialAfterAddressCorrection` | Injected first dial returns temporary DNS failure; after the test changes destination, a second request makes a fresh successful dial. DAV layer itself returns the first error rather than retrying internally. | REC2 (fresh request/dial after corrected address, deterministic injected DNS); no live DNS/TLS outage or retry-timing proof. |
| `TestStandardDialerFallsBackFromFailedIPv6Address` | Local fake DNS returns IPv6 loopback plus delayed IPv4; standard dialer connects to IPv4 listener. | REC2 (dual-stack fallback under a controlled local resolver; not real DNS/network restoration). |

The declaration ledger's broad DAV labels (`REC2–3; DATA4; DEL1; RES3/6`) are
candidate-family shorthand only, not credits for each declaration. The
source-reviewed rows above supersede that shorthand. This round additionally
removes the concrete overclaims for REC3 on metadata-only download assertions,
DATA1/OBS3 on identity-string observations, DEL1 on legal-name decoding and
partial callback delivery, REC1 on callback-only credential refresh, and OBS3
on returned errors with no logging assertion. Relevant implementation
observations remain recorded, but unsupported requirement claims are gaps.
Remaining REC/DATA/DEL/RES clauses and other package mappings still need
assertion-level reconciliation.

#### Round-7 focused checks and local Docker evidence

Environment: Darwin/arm64, Go 1.27.4; Docker Desktop Linux `aarch64`, Docker
client/server 27.5.1. The local container used `--platform linux/arm64
--cpus=4 --memory=8g`; its cgroup reported `memory.max=8589934592` and
`cpu.max=400000 100000`. This is the user-selected local Docker limit only,
not a GitHub-hosted runner measurement or fit claim.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./internal/dav` | Passed on Darwin/arm64; package time 1.696s. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "container-memory.max="; cat /sys/fs/cgroup/memory.max; printf "container-cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -tags=integration ./internal/dav'` | Passed in local Linux/arm64 Docker; package time 1.464s, cgroup limits as above. First use downloaded Go modules. This is focused DAV execution, not the full Linux tagged/privileged suite or a cold/warm matrix. |
| Tracked declaration-to-ledger source audit | Passed after round-7 edit: 44 tracked files, 286 declarations in source and ledger; exact `(source path, declaration)` multiset equality. First audit parser attempt incorrectly prefixed package to already-qualified source path; corrected parser passed. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed after round-7 documentation edits. |
| `git diff --check` | Passed after round-7 documentation edits. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all 15 package results cached. Common gate passed, but this is not fresh race execution evidence. |
| Real-service stages, `storage-modes`, `step12-primitives`, opt-in stress profiles and actual selected GitHub-hosted runner feasibility | Not run/measured this round. No gate/profile was waived; local Docker measurements are not GitHub-hosted evidence. |

### Round-8 clause evidence: push, reconciliation, transfer, resources and staging

This source review narrows 70 declarations in `internal/push` (20),
`internal/reconcile` (12), `internal/transfer` (9), `internal/resource` (12),
and `internal/staging` (17). These rows supplement the declaration ledger; they
do not finalize the suite-leaf assignment or complete the matrix for the other
tracked declarations. The deterministic package tests use `httptest`, fake
repositories/stores, and synthetic inputs except where explicitly identified.

| Declarations | Source-confirmed assertions | Requirement evidence and boundary |
|---|---|---|
| `TestDiscoverThrottleDoesNotUseNetworkIdleTimeout` | OCS discovery succeeds despite a local admission wait longer than its configured request idle timeout. | REC3, RES6 (application wait vs request timeout only; no strict wire-rate proof). |
| `TestDiscoverUsesOCSRequestAndPreservesInstallPathAndEndpointQuery`; `TestDiscoverClassifiesResponses` | Verifies OCS path, Basic Auth, required headers, advertised endpoint query preservation, and classifications for HTTP/OCS auth, transient, malformed and unavailable responses. | CFG2, REC1–2 (local response contract; no actual credential rotation or server outage). |
| `TestDiscoverRejectsInvalidAndDowngradedEndpoints`; `TestSameOriginUsesEffectivePorts` | Rejects unsupported/relative/userinfo/fragment/hostless endpoints and HTTPS-to-WS downgrade; compares origins by scheme, host and effective port. | CFG2 (endpoint validation and origin boundary; not TLS deployment evidence). |
| `TestDiscoverDoesNotForwardCredentialsAcrossRedirect` | Authorization is present on the first local request and absent after cross-origin redirect. | OBS3, CFG2 (redirect credential boundary; no proxy/host log-retention evidence). |
| `TestDiscoverBoundsResponseAndRequestTime` | Oversized local OCS body is malformed; delayed local response exceeds the configured request timeout and is transient. | REC3, RES3 (response-byte and elapsed-request bounds only; no aggregate memory profile). |
| `TestDiscoverPreservesLongRetryAfter` | 900-second `Retry-After` is preserved as a 15-minute retry delay. | REC2 (delta-seconds push discovery path; controller separately covers HTTP-date parsing). |
| `TestDiscoverHonoursInsecureTLS` | Default local self-signed HTTPS discovery fails; explicit insecure opt-in succeeds and dialers reflect the opt-in. | CFG2 (explicit option wiring only; production certificate validation remains required). |
| `TestDiscoverErrorsDoNotExposeCredentialsOrEndpointQuery` | Invalid advertised endpoint error excludes username, password and endpoint query token. | OBS3 (this discovery error only; not all logging or error paths). |
| `TestOneSocketAdmissionDisablesOptionalPush` | A derived one-socket plan closes the optional listener promptly with `ErrUnavailable` and closes its status stream. | RES7, REC4 (single admission profile; no general socket-ceiling measurement). |
| `TestListenerAuthenticatesReportsHintsAndAnswersPing` | Local WebSocket protocol sends credentials in auth frames, recognizes exact acknowledgement, publishes ready/catch-up hint, enqueues only file notifications, answers ping and clears readiness on cancellation. | REC4, CFG2 (local protocol and hint semantics; hints are not an ordered journal or real Nextcloud behavior). |
| `TestListenerRejectsUnexpectedAuthenticationFrameWithoutLoggingIt` | Arbitrary server auth text is rejected, not exposed in the logger, and does not set readiness. | OBS3, REC1 (bounded auth classification/redaction case; no host sink-retention assertion). |
| `TestListenerCancellationInterruptsAuthenticationRead`; `TestListenerCancellationInterruptsReconnectBackoff` | Context cancellation interrupts a blocked auth read and a five-second retry wait; only one discovery attempt occurs in the latter case. | REC3, DATA3 (deterministic cancellation boundary; not process-signal or socket-kernel failure evidence). |
| `TestListenerAuthenticationTimeoutRemainsUnavailable` | Missing auth acknowledgement times out, reconnects, and never reports ready. | REC1–3 (bounded local auth retry; no long outage or retry-budget-wide proof). |
| `TestListenerReconnectsAfterLivenessTimeout`; `TestListenerReconnectRediscoversEndpoint` | A silent connection is replaced after liveness timeout; after disconnect discovery is repeated and a changed endpoint is used. | REC1–2, REC4 (local transport reconnection; no real DNS/TLS restoration measurement). |
| `TestListenerUsesInsecureTLSForWebSocketWhenExplicitlyEnabled` | Self-signed local TLS WebSocket succeeds only through explicit insecure opt-in and authenticates. | CFG2 (opt-in wiring only; not a supported production trust-root test). |
| `TestListenerRefreshesRotatedCredentialsOnReconnect` | A callback returns a rotated secret on reconnect after old auth is rejected; the listener authenticates with the new value and becomes ready. | REC1 (injected callback/reconnect path; does not prove secret-file watcher integration or provider rotation). |
| `TestPersistentWorkSurvivesFailureAndRestartWhileStableItemsProgress` | Fake durable work remains for a failed item and root coverage; stable sibling proceeds once; a new reconciler instance clears the pending work after repair. | REC5, DATA3, OBS1 (fake in-memory repository survives object recreation, not process/disk restart). |
| `TestUnownedUnchangedNestedObservationsResumeContentWork`; `TestPostChildCheckDetectsChangingParentAndRescans` | Unowned but unchanged nested file observations are processed using observed source identity; a parent changing during child processing causes rescan until stable. | DATA1, REC5 (fake observation consistency; no persisted store or provider truth proof). |
| `TestAccessLossKeepsDirectoryWorkAndUnrelatedFilesProgress` | Failed nested listing leaves durable work/incomplete result while an unrelated file progresses; retry after access returns clears work. | REC1, REC5, DEL1 (synthetic access failure and fake durable repository). |
| `TestExcludedEncryptedScopeRetainsOwnedDataAndIncompleteCoverage`; `TestEncryptedObservationIsPersistedAsExcludedWorkThenReconsidered`; `TestAbsentExcludedOwnedPathIsRetainedWithIncompleteCoverage` | Encrypted/excluded existing content and an absent excluded owned path are retained, never sent to deletion, and keep coverage incomplete; an encrypted item is processed after it becomes accessible. | DEL1–3, OBS1 (reconciliation policy semantics on fake state; not encryption-provider integration). |
| `TestWideAndDeepTreeUsesFixedWorkerConcurrency` | Processes 1,200 wide files and a 48-level path with at most three active workers and no remaining fake work. | REC5, RES3, RES7 (bounded worker count under this in-memory fixture; not full-tree memory or goroutine measurement). |
| `TestFullEnumerationBypassesUnchangedEtagsAndResumesQueuedDirectories` | Incremental listing prunes unchanged nested etag; forced full scan discovers a hidden descendant, persists a nested listing failure, and a new reconciler resumes it. | REC4–5, DATA3 (fake store and DAV; durable database/process boundary is separate evidence). |
| `TestConfirmedAbsenceSurvivesRestartAndUsesPublisherAfterGrace` | Requires repeated full observations and a 24-hour grace; protects against wall-clock jumps and resets age after a new reconciler; eventual removal uses the fake publisher. | DEL2, DATA3 (synthetic wall/monotonic time and fake publisher; not provider correctness or actual elapsed time). |
| `TestBulkEmptyRootUsesSeventyTwoHourHoldAndDeletesDescendantsFirst` | Empty-root loss gets a 72-hour hold, does not delete at 24 hours or immediately after restart, later deletes owned descendants before parent and retains unowned data. | DEL2, DEL4 (synthetic clock/fake repository; cannot detect a consistently wrong successful provider response). |
| `TestNextcloudStage44` | Opt-in real service test creates a random isolated remote tree; validates push discovery/auth/readiness, silent notification loss recovered by polling, one-slot hint coalescing, full enumeration bypassing unchanged nested etags, queued listing retry with a new reconciler, proxy outage/reconnect and catch-up. | REC1–4, DEL1, RES7 (real Nextcloud/Toxiproxy evidence only when `NC_STAGE44_URL`, credentials and isolated proxy fixture are supplied; bounded 3-minute run, not long-duration/network-provider coverage). |
| `TestProcessVerifiesAndPublishesPrivateTransfer`; `TestProcessResumesOnlyTheDurableVerifiedPrefix`; `TestIgnoredRangeRestartsWithoutMixingVersions`; `TestInvalidResumeRangesDiscardCheckpointWithoutPublishing` | Local HTTP cases verify source validator/identity encoding, durable prefix resume, ignored-range restart from zero, and rejection of mismatched validator/offset/total without replacing prior complete content. | DATA3–4, REC3 (fake in-memory staging/repository; not disk durability or full 4-GiB transfer). |
| `TestCancellationCheckpointsVerifiedPrefixAndAllowsRestart`; `TestHealthySlowResponseCanOutlastPerReadIdleTimeout` | Cancellation leaves a verified four-byte checkpoint and next call resumes; a slowly progressing response exceeding one idle interval still completes. | REC3, DATA3–4 (local server and fake artifact; no hours-long transfer or process/power loss). |
| `TestUnknownSizeUsesBoundedOneShotAndStillPublishesEmptyFiles`; `TestInvalidChecksumAndValidatorNeverPublish` | Unknown-size files use bounded one-shot semantics, including empty content and weak/strong validator variants; invalid checksum or changed validator never publishes and preserves old bytes. | DATA4 (reduced-assurance and publication boundary; local fixtures only). |
| `TestRealFourGiBTransferResumeAndReplacement` | Explicit `NCSYNC_LARGE_TRANSFER=1` profile writes 4 GiB by fixed-size blocks, truncates at a 2-GiB checkpoint, reopens disk staging, resumes, verifies whole-object checksum, replaces destination, and clears checkpoint. | DATA3–4, CAP1, RES3 (real disk/network-loopback 4-GiB I/O when opted in; not run in round 8, and not combined full CAP envelope). |
| `TestDeriveUsesAllocationAndProfiles`; `TestDeriveClampsExplicitCeilingsAndDisablesPushAtOneSocket` | Pure planner cases cover 256-MiB/default/2-GiB profiles, explicit worker/request/socket/rate caps, hard-memory clamp, and invalid minima/soft-limit relationships. | RES5–7, CFG1 (derived values only; no runtime enforcement/performance proof). |
| `TestAdmissionCancellationReleaseAndOneSocketPushDisable`; `TestAdmissionControlRequestSlotIsReserved`; `TestTrackedDialRetainsAndReleasesSocketAndDescriptor`; `TestTrackedDialReleasesReservationsOnDialFailure`; `TestConcurrentDialRaceCandidatesShareSocketAdmission`; `TestReservationsAreBoundedAndReleaseOnceUnderConcurrency` | Deterministic permit cases cover cancellation/release, control-slot reservation, socket/descriptor lifetime, dial failure rollback, concurrent dial serialization, reservation bounds and concurrent idempotent release. | RES3, RES7 (in-process accounting invariants; not total process descriptors/connections or host allocation measurement). |
| `TestNetworkLimiterWaitIsCancelableAndMeasured`; `TestAuditRateIsOptionalSubLimitWithinAggregate`; `TestAuditReadChunkYieldsOnlyWhenAggregateRateIsCapped`; `TestNormalNetworkWaitersTakePriorityOverAuditBytes` | Limiter cases check cancellation/throttled duration, audit sublimit within aggregate, capped read-chunk sizing, and sync priority over audit traffic. | RES6, REC3 (application limiter and synthetic waits; excludes protocol overhead and strict on-wire shaping). |
| `TestAggregateReservationsAndRecoveryFloors`; `TestByteReservationsCoverTwoAndFourGiBBoundaries`; `TestCanceledAggregatePermitCanBeRetried` | Fake capacity reservations admit only one concurrent 800-byte operation, enforce recovery byte/inode floors and 2/4-GiB limits, and release canceled/discarded permits. | RES2, CAP1, DATA3 (fake capacity accounting; no physical quota guarantee or 4-GiB payload test). |
| `TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries`; `TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries`; `TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence`; `TestShortStageWriteCannotAdvanceCheckpoint`; `TestFailedCheckpointCommitKeepsReservationAndArtifactEvidence` | Injected shared ENOSPC, inode exhaustion, ENOSPC/EDQUOT/EROFS, short writes and checkpoint transaction failure retain old mirror/checkpoint evidence, roll back unsafe ownership, and permit retry when applicable. | RES2, DATA3, DATA6 (fake fault injection, not filesystem/device quota or power loss). |
| `TestStagingCheckpointSurvivesRestartAndUnknownLookalikesArePreserved`; `TestResumeOwnedVerifiesPrefixAndDropsUncheckpointedTail`; `TestResumeOwnedRejectsCorruptPrefixAndDiscardsOnlyOwnedArtifact`; `TestPublishedLifecycleHookOnlyClearsStagingReference` | Reconstructed manager reopens checkpoint-owned bytes, discards uncheckpointed tail, rejects digest-corrupt prefix, preserves unknown lookalikes, and clears private reference without deleting published mirror content. | DATA2–4, DATA6, RES4 (local filesystem with fake checkpoint repository; not durable SQLite/process-crash proof). |
| `TestReclaimOrphansRotatesAcrossRestartAndPreservesCheckpointedAndUnknownFiles`; `TestReclaimOrphansHonorsByteInodeBudgetsAndRevisitsSkippedNames`; `TestReclaimAbandonedCheckpointsPreservesLiveOwnerAndReclaimsAgedWork`; `TestCheckpointReclamationFreesOnlyDisposableBytesAboveRecoveryReserve`; `TestCheckpointUnlinkFailureRestartsAsAgedUnownedOrphan` | Reclamation rotates cursors, applies byte/inode/age budgets, revisits skipped names, preserves active/unknown artifacts and complete mirror bytes, respects recovery reserve, and resumes after unlink failure. | RES2, RES4, DATA3/6 (fake repository and temp filesystem; not sustained pressure/real inode quota). |

The rows above identify 70 declarations by exact source name (the grouped rows
list every covered declaration), but the rest of the 286-declaration ledger
still has broader candidate-family labels, unreviewed nested assertions and
unfinalized leaf ownership. Full requirement-clause coverage, exact current
skip/profile execution, cold/warm and per-profile disk/CPU/resource samples,
and selected-runner feasibility are not complete. Round-8 local Docker package
execution is not evidence for GitHub-hosted `ubuntu-24.04-arm`, and none of the
unrun real-service, image, primitive or explicit stress profiles is waived.

#### Round-8 focused and local Docker evidence

Environment: Darwin/arm64, Go 1.27.4; Docker Desktop Linux `aarch64`. The Docker
run enforced the user-selected local `--memory=8g` limit and an additional
`--cpus=4` limit. It reported cgroup `memory.max=8589934592`,
`cpu.max=400000 100000`. These local measurements are not GitHub-hosted runner
measurements or a fit claim.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./internal/push ./internal/reconcile ./internal/resource ./internal/staging ./internal/transfer` | Passed on Darwin/arm64; package times 1.988s, 0.399s, 0.331s, 0.447s, 0.409s. |
| `/usr/bin/time -p docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "container-memory.max="; cat /sys/fs/cgroup/memory.max; printf "container-cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -tags=integration ./internal/push ./internal/reconcile ./internal/resource ./internal/staging ./internal/transfer; rc=$?; printf "container-memory.peak="; cat /sys/fs/cgroup/memory.peak; exit $rc'` | Passed on local Linux/arm64+integration selection; package times 1.748s, 0.271s, 0.154s, 0.369s, 0.171s; whole Docker invocation wall 16.91s including module downloads/startup; cgroup peak 1,611,907,072 bytes. Stage 4.4 skipped without its required disposable-service variables. This is focused package execution, not the full Linux privileged/service suite, a cold/warm comparison, or GitHub runner evidence. |
| Declaration source audit (tracked test files vs ledger) | Passed after round-8 update: 44 tracked test files and 286 source declarations match 286 ledger declarations by exact `(source path, declaration)` multiset. |

### Round-9 clause evidence: Linux volume and directory storage

This review covers all 33 declarations in `internal/volume`, including three
child-process helpers. It distinguishes deterministic Linux filesystem fixtures,
host-default fail-closed behavior, and separately gated mounted-volume and
disposable primitive profiles. Docker Desktop's Linux/arm64 VM does not establish
Raspberry Pi/NVMe, power-loss flush honesty, or arbitrary-filesystem behavior.

| Declarations | Source-confirmed assertions | Requirement evidence and boundary |
|---|---|---|
| `TestDirectoryStorageCheckAndEnrollment` | Linux missing-lock check fails; explicit enrollment creates service artifacts and then passes check. Non-Linux rejects mutation without modifying the root; directory-mode status path is rejected. | STO1–2, STO6; basic cross-platform API only. |
| `TestDirectorySessionCreationCapacityAndPermanentLock` | Existing-only open does not create a lock; enrollment creates private regular single-link service-owned lock; close retains same inode; capacity and subsequent runtime open work. | STO2–5, RES2; temporary Linux directory, not quota evidence. |
| `TestDirectoryStatusEndpointUsesPrivateFDAnchoredSocket`; `TestDirectoryStatusEndpointPreservesForeignNameAndReplacesStaleSocket` | Endpoint uses a private FD-anchored address and owner-only metadata; verified stale socket can be replaced, while a foreign regular file or permissive socket is preserved and rejected; cleanup removes only the endpoint. | STO4, STO6, OBS1; Linux temp filesystem, not production host ACL evidence. |
| `TestDirectoryEnrollmentIsModeBoundDurableAndIdempotent` | Directory descriptor binds logical source and mode without fabricated mount fields; checks permissions, sibling preservation and idempotent matching enrollment; changed account is rejected. | STO2–4, DATA1–2, CFG3; does not prove physical backing identity. |
| `TestDirectoryEnrollmentProbeFailurePreservesEvidenceAndStops`; `TestDirectoryEnrollmentRetriesOnlyEmptyReservedNamespaces` | Injected probe failure leaves scratch evidence and no descriptor; retry permits only recognizable empty reserved namespaces and preserves foreign content. | STO2, STO5, DATA2, DATA6; injected failure, not power-loss evidence. |
| `TestDirectoryCheckRejectsMissingAndCorruptEnrollmentReadOnly` | Missing enrollment and malformed descriptor fail without modifying root entries. | STO2, STO6, DATA6; no SQLite inspection path. |
| `TestDirectoryEnrollmentWithUnownedRoot` | With `NCSYNC_TEST_DIRECTORY_ENROLL_ROOT`, enrolls beneath an existing other-UID group-access root without changing root metadata; otherwise skips. | STO4, CFG5; opt-in fixture only, not arbitrary ACL coverage. |
| `TestDirectorySessionLockRejectsUnsafeEntries`; `TestDirectorySessionRejectsForeignLockOwner` | Symlink, hardlink and wrong-mode lock entries fail closed without changing targets/siblings; optional `NCSYNC_TEST_FOREIGN_LOCK_ROOT` covers foreign ownership; separate foreign-owner test requires root and skips when non-root. | STO3–4; local Linux metadata, no host-global overlap registry. |
| `TestDirectorySessionExcludesAliasesAndAllowsDistinctRoots` | Child process cannot acquire the held same-root lock; a separate non-overlapping root on the same filesystem can. The source explicitly leaves bind-alias identity/flock to step12. | STO3; not bind-alias/host-share evidence. |
| `TestDirectorySessionRevokesAfterRootReplacement`; `TestDirectorySessionRevokesAfterRootBecomesSymlink`; `TestDirectorySessionRevokesAfterLockPathReplacement`; `TestDirectorySessionDoesNotCreateMissingRootOrFollowRootSymlink` | Session revokes mutation after observable root/lock changes, does not write into replacement or symlink targets, and neither recreates a now-missing root nor follows an initially symlinked root. | STO2–3, STO6, DATA1–2; temp filesystem only, not resistance to hostile host admin. |
| `TestDirectorySessionLockHelper`; `TestDirectoryLockProbeHelper` | Helpers return without parent-provided environment and are launched as subprocesses by parent tests. | Parent-only; standalone selector is not independent contention/probe evidence. |
| `TestGuardValiditySeparatesValidatedSessionFromWriterExclusion` | Session validity and writer-lock ownership are separate; a flag without a lock handle is rejected. | STO3, STO6; state-machine unit fixture, not OS contention. |
| `TestParseMountInfoEscapedFields`; `TestExpectedMountRequiresExactUniqueMountpointAndSource`; `TestMountIdentityEncodesIndependentMountFields` | Escaped mount fields parse; expected mount rejects absent, duplicate and mismatched source/device; persistent identity omits volatile mount ID. | STO2, STO5; synthetic mount tables, not actual device validation. |
| `TestValidateRelativePath`; `TestOpenBeneathRejectsSymlinksAndTraversal`; `TestOpenBeneathDoesNotEscapeDuringSymlinkReplacementRace` | Rejects absolute/traversal/malformed paths and symlink escape; concurrent symlink replacement does not modify an outside sentinel. | STO3, DATA2; Linux `openat2` temp fixtures, no unsupported-kernel guarantee. |
| `TestDescriptorWriteIsDurableAndCanonical`; `TestDescriptorRejectsNonCanonicalAndDuplicateKeys` | Descriptor round-trips canonical fields; duplicate keys are rejected. API checks are not power-cut durability evidence. | STO2, STO5, DATA1/3/6; no flush-honesty claim. |
| `TestFilesystemLockSerializesAliasesByDevice` | A second lock for a synthetic device is rejected until release. | STO3; unit fixture, not bind mount or cross-process host-share evidence. |
| `TestCheckOnOrdinaryDirectoryRejectsBeforeCreatingAnything` | Dedicated check on ordinary temp directory fails identity validation and creates no entries. | STO2, STO5–6; no mount/enrollment mutation. |
| `TestDescriptorBindingIncludesRemoteSourceAndMount` | Descriptor matches source/mount identity, rejects changed account/source and tolerates volatile mount ID. The original fixture's hard-coded `/srv/ncsync` caused a config precondition failure when absent; round 21 changed only the test root to an existing `t.TempDir()` and retained all assertions. | STO2, DATA1, CFG3; initial hosted/local fixture failure is historical; focused Linux/arm64 race test now passes locally, with no hosted rerun yet. |
| `TestMountedVolumeEnrollmentIntegration` | Requires `NCSYNC_TEST_DISPOSABLE=1` and `NCSYNC_TEST_VOLUME_ROOT`; covers mismatched identity no-write, optional nested-mount rejection, preservation of unowned data, enrollment/check, source binding, writer exclusion, confined/synced operations, permissions, retirement identity and detached-mount revocation. | STO2–6, DATA1–3, RES1–2; opt-in destructive fixture not run in round 9. |
| `TestStep12DirectoryPrimitives`; `TestStep12LockHelper` | Parent requires disposable roots, non-root identity and create/reopen phase; covers beneath/no-cross-mount access, random I/O/sync/rename, same-root inter-process lock, distinct root, object identity across recreation and FD-anchored sockets. Helper is parent-launched only. | STO3–6, DATA2–3; separate Linux-volume/host-bind and read-only-reader profiles belong to `scripts/step12-primitives.sh`, not package execution. |

The round-9 container ran as root. Root-only foreign-owner lock testing passed;
the opt-in group-access and mounted-volume cases skipped without their fixture
variables, and the primitive parent skipped without `NCSYNC_STEP12_ROOT`.
`-tags=integration` selects Linux-tagged files but does not provision these
fixtures. The round-9 `/srv/ncsync` fixture failure was addressed in round 21;
the separate opt-in group-access, mounted-volume and primitive fixtures remain
unprovisioned unless their explicit guards are satisfied.
Other still-unreviewed cases include state repository/rebuild, publisher and
remaining source families; clause-level reconciliation, complete
Compose/script/deployment ownership, profile resource evidence and selected
GitHub-runner feasibility also remain open.

#### Round-9 focused and local Docker evidence

Environment: user-selected Mac M4 Pro / Apple Silicon with Docker Desktop Linux
arm64 (`aarch64`), Go 1.27.4 on Darwin/arm64. The focused Docker run used
`--platform linux/arm64 --cpus=4 --memory=8g`; cgroup reported
`cpu.max=400000 100000`, `memory.max=8589934592`, and
`memory.peak=475856896` bytes. This is local Mac/Docker evidence, not a
GitHub-hosted `ubuntu-24.04-arm` measurement or fit claim, nor Pi/device evidence.

| Command / evidence | Result |
|---|---|
| `go test -count=1 ./internal/volume` | Passed on Darwin/arm64; package time 0.228s. Linux-only files are excluded by host selection. |
| `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g ... golang:1.27 sh -c '...; go test -json -count=1 -tags=integration ./internal/volume ...'` | **Failed** on local Linux/arm64+integration because `TestDescriptorBindingIncludesRemoteSourceAndMount` fails config validation (`storage.root must be an existing absolute directory other than /`) for its hard-coded `/srv/ncsync` fixture. `TestStep12DirectoryPrimitives`, `TestDirectoryEnrollmentWithUnownedRoot` and `TestMountedVolumeEnrollmentIntegration` skipped for missing explicit fixture variables. The root-only foreign-owner lock case passed. Cgroup peak was 475,856,896 bytes. Not a complete privileged or mounted-volume profile. |
| `scripts/step12-primitives.sh`, volume/bind create-reopen and reader profiles | Not run this round; separate evidence remains required, not waived. |
| Selected GitHub-hosted runner and cold/warm/per-profile matrix | Not measured. Local Mac/Docker does not establish the hosted runner's CPU, RAM, disk, time or privilege budget. |

### Round-10 clause evidence: state repository, scans and rebuild

This source review covers all 48 declarations in `internal/state` across
`repository_test.go`, `reclaim_test.go`, and the two Linux integration files.
It distinguishes SQLite/repository contract tests using the package's temporary
test storage and injected failures from production-guard integration fixtures.
These cases do not establish provider truth, physical power-loss durability,
production repair support, or a complete CAP/RES resource envelope.

| Declarations | Source-confirmed assertions | Requirement evidence and boundary |
|---|---|---|
| `TestRepositoryRecordsIdentityAndWideIntegers`; `TestDirectoryRepositoryIdentityRoundTripsWithoutMountBinding`; `TestRepositoryAcceptsDemandScaledSQLiteCacheTarget` | Persists source/storage identity and wide integer metadata, scan/work/checkpoint/intent records; exercises reopen, rejects changed source identity, distinguishes policy-generation changes, persists directory identity without invented mount fields, rejects cross-mode identity, and applies 4-/32-MiB SQLite cache targets. | DATA1, CFG3, RES3/5; repository fixture only, not production storage identity or cache-performance evidence. |
| `TestInspectionRepositoryIsExistingOnlyAndReadOnly`; `TestInspectionRejectsSQLiteRecoveryArtifactsWithoutChanges`; `TestFirstIndexPreflightPreservesEnrollmentArtifactsAndRejectsPartialIndex` | Inspection opens existing state read-only and unchanged, creates no artifacts, and rejects pending SQLite journals without alteration. First-index preflight allows known enrollment artifacts but blocks and preserves partial-generation evidence. | DATA6; synthetic repository files, not proof that total loss can always be distinguished from first use. |
| `TestAuditProgressCursorAndIncompleteCoverageAreDurable`; `TestMigrateV5AddsIndependentAuditProgressGeneration`; `TestAuditRepairForcesNormalContentWorkAfterFreshParentListing` | Persists local audit cursor/cycle counts, does not promote a cycle with misses, records completion after a successful cycle; migration initializes independent local/remote progress; queued repair survives reopen, forces parent listing, and schedules normal content work while retaining authorization until publication. | DATA5, OBS1, DEL1; repository state-machine tests, not actual audit scheduling, remote bandwidth budget, or digest correctness. |
| `TestEncryptedDirectoryPersistsUncoveredDescendantsWithoutLosingOwnership`; `TestRepositoryPreservesUnknownAndKnownZeroSizesAndChecksums`; `TestMigrateV2AddsTransferMetadataAndTreatsOldZeroSizesAsUnknown` | Encrypted/excluded directory observations retain descendant ownership but queue excluded work; unknown size remains distinct from known zero and checksum persists; v2 migration marks legacy zero-size values unknown while preserving nonzero-size knowledge. | DEL1/3, DATA4/6; persistence semantics only, not provider encryption or content transfer. |
| `TestRepositoryCheckpointOwnershipIsBoundedAndCompareDeleted`; `TestCheckpointReclamationCursorAgeAndCompareDelete`; `TestSchemaV6MigrationGivesExistingCheckpointsGracePeriod` | Checkpoint creation cannot replace owners; update/delete use artifact compare-and-set; pages by cursor; aged reclamation is bounded, restartable and preserves a checkpoint whose progress changes; v6 migration supplies a grace timestamp. | DATA3/4/6, RES4; local repository clock and temporary storage, not real disk-crash or inode-pressure evidence. |
| `TestRepositoryCompletesPublicationAndOwnershipInOneTransaction`; `TestRepositoryDeletionIntentAtomicallyCapturesAbsenceEvidence` | Publication completion rejects stale/wrong-owner intent, atomically transitions ownership/digest and clears checkpoint/absence/work while preserving remote observation; deletion compare-and-creates against current absence evidence and clears evidence only on completed intent. | DATA3, DEL2/3, DATA6; SQLite transaction/fake artifact boundary, not filesystem rename durability or provider deletion correctness. |
| `TestStableCompleteListingsPersistIndependentAbsenceEvidenceAndPolicyHolds`; `TestEmptyRootBulkHoldCountsDescendantsAndReappearanceInvalidatesEvidence`; `TestChangedRemoteRootIdentityInvalidatesAbsenceEvidence`; `TestV3MigrationAddsPersistedAbsenceHoldPolicy`; `TestNestedDirectoryAbsenceObservationsRemainIndependent` | Complete-list observations accumulate independent absence counts and deadlines; policy disable/change and simulated restart reset/cancel candidates; an empty root gets a 72-hour hold covering descendants, reappearance/uncertain scope invalidates candidates, changed root identity discards old evidence, v3 migration initializes persisted policy, and nested directories maintain separate observations. | DEL1–4, DATA1/3; synthetic complete listings and time, not proof a successful remote response is truthful or elapsed wall time. |
| `TestDirectoryScanQueuesChangedChildrenAndRequiresStablePostCheck`; `TestFullDirectoryScanQueuesUnchangedChildDirectories`; `TestFullScanWorkSurvivesRepositoryRestart`; `TestUnresolvedWorkSurvivesRestartAndIncompleteScanIsNotCoverage`; `TestReclaimAbandonedScanObservationsResumesAndPreservesCompletedScans`; `TestReclaimAbandonedScanDoesNotTouchNewOrCompletedScans` | Changed children enqueue directory/content work; stable post-check resolves it and changed parent schedules rescan. Full scan queues unchanged child directories, persists cooldown/work across reopen, and does not turn incomplete scans into coverage. Abandoned observation cleanup pages by cursor across repository reopen, removes only eligible incomplete scans, and preserves complete/new scans. | REC4/5, DATA3/6, DEL1/2, RES3/4; in-process SQLite state and synthetic scans, not full reconciler/provider scheduling or production filesystem restart. |
| `TestRepositoryPagesAtFullMetadataPopulation` | Inserts and pages 200,000 metadata rows plus 10,000 works with bounded pages, subtree work query and reopen lookup. Skips only under `testing.Short()`, not behind an environment variable. | CAP1/2, RES3/5, REC5; default non-short local metadata profile, not combined full CAP envelope. |
| `TestRepositoryPropagatesWriteAndFileCloseErrors`; `TestRepositoryRejectsUnsupportedSchemaWithoutRewriting`; `TestRepositoryRejectsDowngradedNonemptySchemaWithoutRewriting`; `TestRepositoryRejectsIncompleteSchema` | Injected write/sync/close errors propagate and leave no committed record; newer and downgraded populated schemas are rejected without rewriting bytes; missing required index is rejected. | DATA3/6; injected I/O and synthetic SQLite schema, not dishonest device flush or all corruption forms. |
| `TestMigrateV7PublishesModeTaggedIdentityGeneration`; `TestRepositoryMigrationPublishesValidatedGenerationAndCompacts`; `TestInterruptedMigrationRetainsOldGenerationAndRecovers`; `TestInterruptedMigrationWithMissingSourcePreservesCandidate`; `TestMissingPublishedGenerationDoesNotCreateEmptyIndex`; `TestMigrationReserveAndFilesystemFailuresKeepOldGeneration` | v7 migration publishes explicit storage mode; validated migration preserves wide metadata/ownership, enables incremental vacuum and removes completed legacy artifacts. Interrupted migration falls back to the old generation and removes only an owned partial candidate; missing source preserves candidate, missing active generation is not silently initialized, and byte/inode/ENOSPC/EROFS/pointer failures leave old generation openable. | DATA3/6, RES2/4, STO5; fault-injected/test-storage maintenance, not automatic production rebuild authorization or device power-loss evidence. |
| `TestRebuildDropsUnprovenOwnershipAndRequiresOrderedCompleteSource`; `TestRebuildPreservesCorruptSourceAndPublishesUnownedRows`; `TestRebuildReopenQueuesUnchangedUnownedContentThroughNestedPaths` | Complete ordered source observations publish alternating generations without transferring old local ownership/digest. Out-of-order input leaves old generation selected; corrupt source bytes are preserved while unowned rows are published. After reopen, unchanged nested directories are traversed and content queued without claiming ownership, retaining source metadata. | DATA1/3/6, DEL1/2, REC5; direct `rebuildRepository` tests with synthetic complete source callback. This exercises an internal recovery path, not a supported production repair command or revalidation of existing local files. |
| `TestIncrementalCompactionUsesBoundedRestartableBatches`; `TestIncrementalCompactionSharesRepositoryWithSustainedDiscoveryWork` | Compaction frees no more than requested page batches across close/reopen and passes SQLite `quick_check`; concurrent one-page compaction coexists with newly persisted/queryable work. | RES3/4, DATA3; in-process SQLite workload, not CPU/disk/RSS profile or host-workload fairness. |
| `TestRepositoryMaintenanceAtFullPopulation`; `TestRepositoryCacheSensitiveScalingAboveOneGiB` | Explicit maintenance profile requires `NCSYNC_TEST_FULL_MAINTENANCE=1`, builds 200,000 entries/22,102 replay intents, measures keyset iteration, migration, replay paging, compaction and rebuild, then checks unowned rows and SQLite integrity. Cache profile requires `NCSYNC_TEST_CACHE_SCALING=1`, compares 16- and 32-MiB cache over repeated 200,000-key lookups and records hit/miss, heap and cgroup values. | CAP1/2/4, RES3/5; separate opt-in resource profiles, not run in round 10 and not a combined-envelope or runner-feasibility result. |
| `TestRepositoryUsesVerifiedVolumeAndRejectsSymlinkedDatabaseIntegration` (`linux`, no integration tag) | Requires `NCSYNC_TEST_DISPOSABLE=1` and absolute non-root `NCSYNC_TEST_VOLUME_ROOT`; validates exact mounted root, enrollment, read-only open/no silent initialization, guarded SQLite VFS, migration/rebuild, database mode and symlink confinement to preserve outside sentinel. | STO2–6, DATA1–3/6, RES1/2; disposable mounted-volume profile, skipped without variables; Docker overlay is not a target device. |
| `TestDirectoryRepositoryUsesProductionGuardNonRootIntegration` (`linux && integration`) | Uses a temporary directory and test-only enrollment/session hooks backed by the production directory guard; create/open/rebuild/reopen through guard and verify rebuilt row replaces old row. No external variable gate appears in the test. | STO2–4, DATA1–3/6; Linux integration fixture, not actual unprivileged identity, host ACL matrix or target-device evidence (despite the historical test name). |

All 48 state declarations are named above. Guard/selection audit: ordinary
repository and reclaim tests are host-selected; the 200,000-entry paging case
skips for `-short`; maintenance/cache cases require their exact opt-in variables;
the dedicated verified-volume fixture is Linux-only and gated by disposable
volume variables; the directory production-guard case requires Linux plus the
`integration` tag. SQLite and repository state tests primarily use
`newTestStorage` with temporary local files, synthetic time/source callbacks,
and injected storage errors. Running the directory integration test as root
does not establish its named non-root condition.

The mapping narrows the state package but does not close the 286-declaration
inventory or clause matrix. `rebuildRepository` is internal testable behavior;
requirements explicitly do not imply a supported production repair command.
Full script/Compose fixture ownership, profile execution/resource samples,
cold/warm comparison and selected `ubuntu-24.04-arm` feasibility remain
outstanding.

### Round-11 clause evidence: publisher and durable publication

This review covers all 25 declarations in `internal/publisher`. The ordinary
tests use fake storage/repository implementations that model durable and
unsynced namespace state, injected filesystem barriers and repository
transactions; these are deterministic publication/replay contracts, not actual
power-loss or device-flush evidence. The Linux integration fixtures exercise
production volume/directory guards and repository state under explicit runtime
profiles.

| Declarations | Source-confirmed assertions | Requirement evidence and boundary |
|---|---|---|
| `TestPublishFileDurablyReplacesOwnedContent`; `TestAuditEvidenceAllowsJournaledRepairOfDamagedOwnedFile`; `TestPublisherRepairsMissingOwnedFileFromVerifiedStage` | A verified staged replacement publishes bytes, mode and mtime, completes ownership/digest and clears checkpoint, intent, work and staging reference. Independent audit evidence permits journaled repair of a same-size damaged owned file and is cleared on success. A missing owned file is restored from a verified stage. | DATA3–5, DEL3; fake publisher/repository and artifacts, not independent audit execution or physical flush guarantees. |
| `TestPublisherRequiresInitialReplayBeforeMutation`; `TestPublisherReplaySupportsVersionOneFileIntent` | Mutation is rejected with `ErrNeedsReplay` before initial recovery; replay of a legacy v1 file intent completes publication and ownership. | DATA3/6; startup gate and compatibility for one legacy intent shape, not exhaustive migration compatibility. |
| `TestIndependentReclamationDeletesOnlyAgedCompletedIntentArtifacts`; `TestIndependentReclamationReplaysAfterUnlinkBeforeIntentDelete` | Bounded reclamation removes an aged, completed retired artifact but retains pending retirement evidence. Injected intent-delete failure after unlink preserves the journal, and replay resolves that unlink-before-state-delete boundary. | DATA3/6, RES4; fake clock/storage and repository failure injection, not sustained inode pressure. |
| `TestReplayFinishesPublicationAfterBarrierAndStateFailures` | Nine nested faults cover namespace rename, destination/staging directory sync, file mode/time/sync, retirement-state update, completion and intent deletion. Each failure is surfaced and blocks unsafe mutation; after fault removal replay completes, clears recovery state and is idempotent. | DATA3/6; injected error ordering/replay, not crash hardware or lying flush behavior. |
| `TestPublisherTypeChangesAndOwnedDeletion` | Nested cases exercise owned file→directory→file replacement, refusal to delete a nonempty directory, confirmed owned-file deletion, and directory retirement failure followed by replay. | DATA3, DEL2–3; fake state and storage; absence evidence is seeded rather than generated by a real complete provider listing. |
| `TestPublisherPreservesUnknownDestinationAndStagedBytes`; `TestPublishFileRebuildRecoveryRequiresContentEquality` | Unknown destination data and staged bytes survive rejected overwrite. Rebuild adoption is journaled only when existing bytes equal the verified stage; conflicting unowned bytes remain untouched and unowned. | DATA1/3/6, DEL3; equality is against test-provided verified bytes; this does not grant a production repair/rebuild command. |
| `TestEnsureDirectoryTraversesUnownedRebuiltNestedDirectories`; `TestPublisherCreatesNestedDirectoriesInParentOrder` | Existing unowned nested directories are traversed without claiming ownership, new descendants are journaled/owned, and unknown siblings survive; newly created nested directories precede file publication. | DATA1–3, DEL3; fake storage/repository; no host directory-tree or power-loss proof. |
| `TestMatchingRebuiltFilePublicationReplaysAfterFailureAndRestart` | For destination-sync-before-stage-removal and staging-sync-after-removal faults, fake durable storage/repository are crashed and reopened; replay adopts matching bytes and identity, completes ownership and removes intent. | DATA1/3/6; simulated restart and sync boundary, not an OS process/device restart. |
| `TestPublisherReadOnlyMutationFailureRetainsOldAndNewContent`; `TestPublisherPropagatesCloseAndRetirementFailures` | EROFS rename failure preserves both prior complete mirror and staged replacement, then replay succeeds. Nested cases surface staging-close and retirement-unlink errors; close failure occurs before journaling or namespace mutation, and unlink failure is replayable. | DATA3, STO5; injected EROFS/close/unlink behavior, not actual read-only mount recovery. |
| `TestDeletionReplayDoesNotCompleteWithoutVerifiedRetirement`; `TestPublisherRequiresRepeatedAbsenceBeforeOwnedDeletion` | If retired-object evidence disappears before deletion intent completion, replay refuses completion and preserves ownership/intent. Missing or single-observation absence candidates do not authorize deletion or mutate the mirror. | DEL1–3, DATA3/6; repository candidates are seeded; cannot detect a consistently wrong successful remote listing. |
| `TestPublisherDirectoryReplayUsesPreparedIdentityAndPreservesRacingChildren` | Nested cases reject a replacement directory whose identity differs from the prepared object, and restore an unknown racing child and original directory when a file replacement is blocked. | DATA2–3, DEL3; identity/race behavior in fake storage, not adversarial host mutation. |
| `TestCrashReplayDropsUnsyncedNamespaceChanges` | Seven nested simulated crash cases cover file rename, new file, replacement, file→directory, new directory, directory→file and deletion retirement around failed parent-directory barriers. Fake storage discards unsynced namespace changes; restart/replay resolves each intent and leaves no unresolved journal. | DATA3/6; deterministic sync-loss model only; does not establish actual power-cut semantics or filesystem flush honesty. |
| `TestDedicatedStageThreePipelineIntegration` (`linux && integration`) | Requires `NCSYNC_TEST_DEDICATED_ROOT` naming a non-root exact mount and a private `/run/lock/ncsync` directory. Through a dedicated guard it creates repository, resource admission, staging and publisher; publishes, closes/reopens and verifies content/ownership, queues repair via local audit after same-length corruption, then reclaims an aged unreferenced stage through bounded maintenance. | DATA3/5/6, STO2–5, RES2/4; destructive disposable mounted-volume fixture and lock permissions required. Not run; no device or power-loss evidence. |
| `TestDirectoryPublisherReplayAfterFreshSessionIntegration` (`linux && integration`) | Nested `file` and `directory` cases use test-only directory enrollment/session hooks and temporary roots; injected parent sync failure leaves retirement intent, then a closed/reopened guard/repository replays and verifies published bytes or owned directory. | DATA3/6, STO2–4; fresh session and injected barrier, not container recreation or non-root identity. |
| `TestDirectoryPublisherRestartBoundaryMatrixIntegration` (`linux && integration`) | Eighteen subcases are six operations (new file, new empty directory, file→empty directory, empty directory→file, owned file deletion, owned empty-directory deletion) crossed with three failures (after journal preparation, after namespace rename before parent sync, before repository completion). Each uses an enrolled temporary directory root, closes/reopens production guard/repository, replays and verifies namespace plus ownership/deletion. | DATA3/6, DEL2–3, STO2–4; deterministic injected boundaries and test-only enrollment hooks, not device/power-loss evidence or an actual unprivileged account. |
| `TestDirectoryPublisherReplayAcrossContainerRecreationIntegration` (`linux && integration`) | Requires persistent `NCSYNC_TEST_DIRECTORY_PUBLISHER_ROOT` plus phase `prepare`, `replay` or `reader`. Prepare journals a directory at injected parent-sync failure; replay reopens the directory session/repository after external container recreation, resolves intent and publishes a complete file; separate reader phase checks mode 0644 bytes and denial of private control-file reads. | DATA3/6, STO4, OBS1; persistent volume and multiple externally orchestrated invocations required. The reader phase is separate evidence; not run in this round. |
| `TestPublisherReplayAtFullIntentPopulationIntegration` (`linux`, no integration tag) | Requires `NCSYNC_TEST_DISPOSABLE=1` and `NCSYNC_TEST_VOLUME_ROOT` as an exact mounted filesystem root. Creates a dedicated volume/repository, seeds 22,102 replay intents, runs replay, verifies no remaining intents and logs elapsed time plus cgroup peak/events where available. | DATA3/6, CAP1/4, RES3/5; distinct full-intent resource profile; not run, and it is not a complete CAP envelope or selected-runner measurement. |

Selection and profile audit: `publisher_test.go` is host-selected and has no
environment skips; nested `t.Run` cases belong to their parent declaration, not
standalone suite selectors. `pipeline_linux_integration_test.go` and
`replay_directory_linux_integration_test.go` require `linux && integration`.
The fresh-session and restart-matrix tests use private temporary roots and
test-only guard enrollment hooks without an external variable gate.
Container-recreation test phases require the named persistent-volume variables.
`replay_linux_integration_test.go` is `linux` only and skips unless both
disposable-volume variables authorize and identify a mounted root. Broad
`go test -tags=integration` selection alone does not supply any of these profiles
or prove non-root execution. The dedicated mount pipeline, external
prepare/replay/reader lifecycle and 22,102-intent profile remain distinct
evidence from ordinary tests and from each other.

The publisher mapping narrows one more package but does not close the 286-case
inventory or exact requirement-to-implementation-to-scenario matrix. Remaining
package assertions/guards, complete script/Compose/deployment crosswalk,
cold/warm and per-profile resource matrix, and actual selected
`ubuntu-24.04-arm` feasibility remain outstanding.

### Round-12 clause evidence: runtime recovery, status and controller policy

This review covers the runtime/scheduler and controller declarations in
`cmd/ncsync/{runtime,loop}_test.go`,
`cmd/ncsync/runtime_{dedicated_recovery,directory_recovery,replay_recovery,directory,directory_cli}_linux_integration_test.go`,
and `internal/controller/recovery_test.go`: 44 declarations, including three
parent-launched helpers. Ordinary tests use fake sessions, callbacks and
synthetic time; they verify local state-machine contracts, not a real outage,
provider, credential-file watcher, physical failure or device behavior.

| Declarations | Source-confirmed assertions | Requirement evidence and boundary |
|---|---|---|
| `TestContinuousSessionRecoveryClosesBeforeReopen`; `TestContinuousSessionRecoveryRetriesReplacementOpenFailures` | Injects initial-open, serving-session and replacement-open failures; verifies the failed session closes before any retry/replacement, transient replacement opens retry, and a later session serves successfully. | STO6, REC1, DATA3; fake sessions and millisecond retry intervals, not storage/device outage timing. |
| `TestContinuousSessionRecoveryWaitIsCancelable`; `TestContinuousSessionRecoveryShutdownCancelsReplacementOpen` | Cancels during a retry delay and while replacement open is blocked; requires exit code 130 and no later open attempt. | STO6, REC3, DATA3; cancellable callbacks, not kernel-blocked I/O or process-signal integration. |
| `TestContinuousSessionRecoveryCloseFailureBlocksReplacement` | A failed old-session close is returned by identity and prevents replacement open. | STO6, DATA3; injected close failure, not SQLite/device close behavior. |
| `TestStorageSessionFailureClassification`; `TestSchedulerYieldsStorageSessionFailureToSupervisor` | Classifies the enumerated storage identity/lock/I/O/permission/capacity/device errors as session failures but an ordinary DAV error as dependency failure; scheduler wraps the storage failure with a supervisor-recovery marker while preserving its cause. | STO6, REC1; explicit error-classification table and one scheduler handoff, not exhaustive production fault diagnosis. |
| `TestStorageAssuranceAndBlockedReasonsAreBounded`; `TestFailedStatusRefreshCannotRetainReadySnapshot`; `TestUnavailableOrDegradedReadinessCannotClaimCurrentCoverage` | Maps dedicated/directory assurance labels, bounds action guidance and suppresses arbitrary errors; a failed refresh invalidates ready/current coverage but retains mode/assurance; unavailable/degraded/unknown readiness cannot imply current reconciliation coverage. | STO6, OBS1; pure bounded status helpers and one in-memory snapshot, not endpoint reachability or a complete status-field matrix. |
| `TestLocalStatusSocketPublishesBoundedRuntimeSnapshot`; `TestStatusEndpointRejectsForeignNamesAndActiveOwners` | A local Unix endpoint round-trips bounded status, audit, deletion, exclusion and worker fields and removes its socket at stop; a foreign regular file and a second active endpoint are rejected without replacement. | STO6, OBS1, DATA2; local temporary socket behavior, separate from directory FD-anchored endpoint and host permissions. |
| `TestAuditCoverageNeverPromotesMissedOrOldCycles`; `TestAuditGateYieldsToSyncAndResumesAfterBackoff` | Synthetic progress maps unstarted/rotating/missed/old/fresh audit cycles to pending/in-progress/incomplete/stale/current; audit is barred before the first sync, yields to a new sync and resumes after it. | DATA5, REC4, OBS1; helper/gate state with fixed synthetic time, not an actual audit workload or schedule duration. |
| `TestSchedulerSerializesAndCoalescesHintsWhilePassRuns`; `TestSchedulerDefersHintsUntilFailedPassRetry`; `TestSchedulerCoalescesFullScanTickWhileRetryIsPending` | Proves at most one active sync, coalesces multiple hints into a follow-up, defers hints and full-scan ticks during retry backoff, and runs the coalesced work on retry rather than bypassing backoff. | REC2, REC4–5; deterministic fake listener and short wall-clock waits, not a push journal or real network timing. |
| `TestSchedulerPollingContinuesWhenPushBecomesReady`; `TestSchedulerRequiredUnavailableStillPollsAndOnceBypasses`; `TestSchedulerRequiredDisconnectKeepsPollingEnabled`; `TestSchedulerOffAndHealthyPushBothPoll` | Polling continues while push is unavailable, becomes ready, disconnects, is disabled or appears healthy; hints still trigger sync; one-shot mode runs once despite required push being unavailable. | REC1, REC4; fake hint source and 20-ms poll configuration, not Nextcloud push service integration. |
| `TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff`; `TestSchedulerRunsBoundedDependencyProbeIndependentOfSyncPasses`; `TestSchedulerKeepsFatalOutcomeBlockedUntilCorrection` | In-memory credential rotation triggers transport recreation and recovering/waiting/idle states; an independent periodic probe failure gates sync until recovery; a fatal condition stays blocked until an external fixture is corrected. | REC1–2, STO6; injected callbacks/boolean and synthetic short intervals; no secret-file watcher, provider restoration, or five-minute wall-time measurement. |
| `TestSchedulerStopsAdmissionAndCancelsCurrentWorkOnShutdown`; `TestSchedulerSchedulesFullEnumerationIndependently` | Shutdown invokes stop-admission exactly once and cancels active work; independent full-scan scheduling retries an injected enqueue failure without changing ordinary polling semantics. | REC3–4, DATA3; in-process callbacks and synthetic timers, not signal delivery or durable queue restart. |
| `TestRetryPolicyBackoffAndServerFloor`; `TestParseRetryAfterBothHTTPForms` | Checks minimum/doubling/maximum jittered backoff, preserves a 17-minute server floor, caps ordinary backoff, extracts a delay error, and parses delta-seconds plus HTTP-date `Retry-After` while ignoring past/invalid values. | REC2; pure policy/parser tests, not provider compliance or elapsed server delays. |
| `TestClassifyAndRestoreDelayConservatively` | Separates cancellation, per-item, fatal and dependency errors; restores expired local deadlines conservatively, caps future local deadlines at `MaximumProbeInterval`, and preserves a future server-directed delay. | REC1–2; pure classification and clock values, not restart across clock changes on a device. |
| `TestDedicatedRuntimeRecoveryReopensActualEngineIntegration`; `TestDedicatedRuntimeShutdownCancelsBlockedReplacementReplayIntegration` | With fixed mount roots `/service-volume` and `/service-volume-shutdown`, opens an actual engine, proves a second writer gets `ErrLocked`, closes before reopening after injected storage EIO, and cancels blocked replacement publisher replay while allowing later guard acquisition. | STO2–3/6, DATA3, REC1/3; `mountedVolumeIdentity` requires each exact root to appear in `/proc/self/mountinfo`; disposable mounted-volume fixture required. |
| `TestDedicatedRuntimeRecoveryReplaysPendingIntentAfterPermissionAndEROFSRestorationIntegration` | Root-only isolated mount test injects permission failure after durable stage/intent, checks pending intent survives replay failure and an actual read-only remount (`EROFS`), restores storage and verifies exact published bytes and cleared intents. Skips without root or `CAP_SYS_ADMIN`. | DATA3/6, STO5–6, REC1, RES2; needs exact `/service-volume-replay` mount and remount capability; not physical power-loss/flush evidence. |
| `TestDirectorySessionRecoveryRequiresOriginalEnrolledTreeIntegration`; `TestDirectoryRuntimeRecoveryReopensActualEngineIntegration` | Temporary-root test-only enrollment: replacing the original root makes old-session revalidation fail, prevents writes into the replacement and blocks reopen until restoration. Actual child-service test also checks revoked status-socket cleanup, old-session close handling, nonzero exit on uncertain close, and fresh-process recovery after restore. | STO2–3/6, DATA1/3/6, REC1; local temporary directory and child process, not hidden backing changes or host-admin interference. |
| `TestDirectoryRuntimeRecoveryAfterSQLiteCloseFailureIntegration` | Child creates durable staged bytes and pending intent, then root replacement during an active SQLite transaction must make close fail, prevent in-process replacement, exit 3, preserve the replacement tree, and allow fresh-process replay after restoration. | STO6, DATA3/6, REC1; relies on chmod-triggered `EACCES`/SQLite close fault and process/root manipulation. In a root container DAC chmod does not deny writes, so this fixture is not validly exercised there. |
| `TestDirectoryRuntimeRecoveryReplaysPendingIntentAfterPermissionRestorationIntegration` | Uses temporary enrolled directory and chmod to make publication/replay fail after a durable intent; checks intent persists after failed replacement, restores permissions, then verifies payload published and all intent states cleared. | STO5–6, DATA3/6, REC1; relies on ordinary DAC denial. Root execution bypasses this permission fault; no power-loss claim. |
| `TestDirectoryRuntimeRecoveryReplayBoundaryFailureClosesAndRetriesIntegration`; `TestDirectoryRuntimeShutdownCancelsBlockedReplacementReplayIntegration` | Exercises actual engine/publisher replay, injects EIO at the replay boundary and confirms the old engine is closed before a successful retry; separately cancels blocked replay and verifies replacement guard/repository resources are released. | STO6, DATA3/6, REC1/3; temporary directory, injected boundary error and cancellation, not process crash/device error. |
| `TestDirectoryStatusLiveAndOfflineInspectionIntegration`; `TestDirectoryOfflineStatusDoesNotEnrollOrRepairStateIntegration` | Temporary enrolled directory checks live status while writer lock is held, cross-process status without source identity disclosure, refusal to follow a replaced root, unavailable status when endpoint is unreachable under lock, then read-only offline state/work inspection. Separate cases prove offline status neither enrolls a root, creates missing index, repairs permissions nor rewrites a corrupt index. | STO2–6, DATA6, OBS1; test-only directory enrollment and local process/files; does not measure host ACLs or production monitoring. |
| `TestDirectoryCLIRuntimeCommandsIntegration`; `TestDirectoryServeChildProcess`; `TestDirectoryStatusChildProcess`; `TestDirectoryRuntimeRecoveryProcessHelper` | Non-root CLI fixture checks readiness has no implicit enrollment, explicit enrollment assurance, offline status, partial read-only readiness, incomplete one-shot behavior and live degraded status during a local unreachable-server condition. Three helpers are environment-selected child-process entry points launched only by their parent tests; standalone invocation with no helper environment returns without assertions. | STO1/4/6, CFG1–2, REC1, OBS1; CLI test explicitly skips as root; no real server, host service manager or independent helper leaf. |

Build/guard audit: `runtime_test.go`, `loop_test.go` and controller tests are
host-selected. The five Linux runtime/status/CLI files require both `linux` and
the `integration` build tag; a tag alone does not supply fixture capabilities.
Dedicated recovery uses exact mounted roots; its remount profile requires root
and `CAP_SYS_ADMIN`. Directory CLI requires a non-root UID, and two directory
permission-failure profiles rely on real DAC denial and are invalid under root.
The directory status and most recovery cases enroll temporary roots through
test-only hooks. `TestDirectoryServeChildProcess`,
`TestDirectoryStatusChildProcess` and `TestDirectoryRuntimeRecoveryProcessHelper`
are parent-only subprocess helpers, not standalone leaf cases.

The declaration-level audit confirms 44 declarations for these eight source
files; all are named in the rows above, with helper ownership kept explicit.
Darwin focused execution passed. A broad local Linux/arm64+integration package
run failed for explicit prerequisites: three dedicated cases lacked their exact
mounts, and root execution bypassed DAC chmod faults in two directory cases
(including the child close-failure scenario). A narrowed Linux run passed six
temporary-directory status/recovery cases and all three controller cases. It is
not a full privileged/non-root profile or hosted-runner evidence. The remaining
286-declaration inventory, exact clause completeness, shell/Compose/deployment
assertion ownership, all opt-in profiles, cold/warm/resource matrix, and
selected `ubuntu-24.04-arm` feasibility remain outstanding.

### Round-13 scope reconciliation: dedicated real-root mounts

The current release-evidence policy in `docs/requirements.md` and scope clauses
in `docs/refactor.md` supersede earlier handoff language that treated every
dedicated/mounted-volume profile as an unrun required gate. Only scenarios that
require an exact real filesystem-root mount specifically for dedicated
(full-access disk) mode are excluded from required test/CI gates. Product
contracts are unchanged. An excluded scenario is **not passed**, and neither
its real-mount behavior nor unrelated assertions it happens to share are
credited without separate evidence.

| Exact scenario/declaration/profile | Policy disposition for 1.1 | Retained in-scope evidence / explicit boundary |
|---|---|---|
| `internal/volume.TestMountedVolumeEnrollmentIntegration` | Excluded: dedicated enrollment and mount-revocation assertions require the supplied root to be an exact mount; destructive/opt-in. | Keep deterministic mount parsing/identity checks (`TestParseMountInfoEscapedFields`, `TestExpectedMountRequiresExactUniqueMountpointAndSource`, `TestMountIdentityEncodesIndependentMountFields`) in scope. Temporary-root directory enrollment, confinement and replacement/revalidation remain separate evidence; they do not establish dedicated physical mount verification. |
| `internal/state.TestRepositoryUsesVerifiedVolumeAndRejectsSymlinkedDatabaseIntegration` | Excluded: config explicitly selects dedicated mode and requires `NCSYNC_TEST_VOLUME_ROOT` to be an exact mounted root. | Repository fail-closed/read-only, migration/rebuild and symlink-sentinel assertions remain recorded; host-default state cases and the Linux directory production-guard fixture remain in scope, but do not reproduce this exact combined SQLite-VFS scenario. |
| `internal/publisher.TestDedicatedStageThreePipelineIntegration` | Excluded: `NCSYNC_TEST_DEDICATED_ROOT` must be a non-root exact mount. | Keep deterministic publisher/replay, local-audit and maintenance assertions, plus the directory publisher restart-boundary matrix, as distinct in-scope evidence. Their separate fixtures do not prove one combined dedicated pipeline run. |
| `internal/publisher.TestPublisherReplayAtFullIntentPopulationIntegration` (22,102 intents) | Dedicated exact-mount execution is excluded as a required gate. | Preserve this distinct population/workload in the resource inventory. The existing test has no directory-mode variant, so its workload evidence is currently unverified; exclusion is not evidence of equivalent 22,102-intent directory or hosted-runner performance. |
| `cmd/ncsync.TestDedicatedRuntimeRecoveryReopensActualEngineIntegration`, `TestDedicatedRuntimeShutdownCancelsBlockedReplacementReplayIntegration`, `TestDedicatedRuntimeRecoveryReplaysPendingIntentAfterPermissionAndEROFSRestorationIntegration` | Excluded: exact `/service-volume*` mount roots are mandatory; the last test additionally requires root and `CAP_SYS_ADMIN` to remount read-only. | Keep directory tree-replacement, close-failure, injected replay-boundary, shutdown, status and non-root/DAC cases in scope. Dedicated writer-exclusion and real remount boundaries remain unverified; directory tests are not substitutes. |
| `scripts/integration.sh stage-4.6`, `stage-5.1`, `stage-5.2` and dedicated `storage-modes` smoke | Excluded dedicated scenarios: scripts provide `/service-volume` as tmpfs, and the Go tests exercise dedicated mode. The `storage-modes` production-image build and directory-mode assertions remain in scope; only its final dedicated smoke is excluded. | Preserve real-Nextcloud evidence distinctions: directory-mode `storage-modes` covers image/enrollment/sync/checkpoint/recreation/status, not every stage-4.6/5.1/5.2 assertion. Missing service-side audit, reclamation and cutover evidence remains visible, not passed. |
| `scripts/integration.sh stage-5.3` dedicated 256-MiB, 1-GiB and 2-GiB profiles | Excluded in dedicated exact-tmpfs-root form. The directory 256-MiB/1-CPU/capped non-root profile remains in scope. | Retain all distinct memory/cap dimensions as evidence needs; 1/2-GiB and uncapped profiles have no demonstrated equivalent in-scope run. Do not turn their exclusion into a resource-coverage claim. |
| `scripts/step12-primitives.sh`, directory Linux recovery/status/CLI tests, non-root/DAC directory tests, synthetic mount parser/identity tests | Not excluded: these are directory-mode, synthetic, host-bind/volume primitive, or non-root directory scenarios, not dedicated full-access real-root-mount scenarios. | Preserve distinct substrate, reader, non-root/DAC and directory-mode assertions; determine environment prerequisites per profile and do not infer runtime capability from build tags. |

This reconciliation narrows the *gate* scope without removing dedicated product
requirements from the requirements document or erasing historical evidence.
Mode-independent assertions stay mapped to in-scope tests where direct evidence
exists; otherwise the gap is explicit. Real-service behavior and unique resource
workloads remain evidence needs even when their current dedicated fixture is
excluded. The broad round-12 root-container failure is reclassified accordingly:
missing dedicated mounts were excluded-profile prerequisites, while root-bypassed
DAC faults remain invalid execution of required non-root directory scenarios,
not a pass.

#### Round-13 focused verification

Environment: Mac M4 Pro / Apple Silicon; Docker Desktop Linux/arm64 (`aarch64`),
Go 1.27 image, `--cpus=4 --memory=8g`. The Linux directory selection ran as
UID/GID 1000 with a read-only checkout mount and private temporary Go caches.
This is local Docker evidence, not hosted-runner or target-device evidence.

| Command / evidence | Result |
|---|---|
| Focused Linux/arm64+integration directory runtime/status/recovery/CLI selection as non-root (nine exact selectors in `cmd/ncsync`) | Passed; includes both DAC-dependent cases, temporary-tree recovery/status and cancellation. No dedicated mount cases were selected. |
| Dedicated mount-only integration cases listed above | Not run; intentionally excluded by current policy, not passed. |
| Real-Nextcloud stages, full `storage-modes` script, `step12-primitives`, 4-GiB transfer, full-maintenance/cache/full-intent profiles, remaining Linux privilege profiles, cold/warm and full resource/runner matrix | Not run this round. Excluded dedicated-root scenarios are classified separately; every other missing profile remains outstanding, not waived. |

### Round-15 in-scope service claims and resource-profile reconciliation

This source-level reconciliation narrows the remaining service claims to what
the in-scope fixtures actually assert. It does not convert an unrun integration
command into evidence.

| In-scope service/profile | Exact claim and requirement clauses | Limits and distinct evidence still needed |
|---|---|---|
| `stage-4.4` / `internal/reconcile.TestNextcloudStage44` | REC4: an actual Nextcloud push hint can be consumed/dropped while independent polling discovers the new object; a full enumeration lists a nested directory despite its unchanged validator; a burst is coalesced by the capacity-one hint channel. REC1/REC4: the real push listener reconnects after its Toxiproxy path is disabled and restored, and subsequent polling catches up. REC5/DEL1: an injected nested-list failure returns `ErrIncomplete`, and a newly constructed reconciler retries the actual remote tree without treating the failed observation as complete. The test derives and checks a bounded 2-request/3-socket admission plan (RES7), but does not sample actual process/resource ceilings. | This is the only current unexcluded real-Nextcloud Go stage among stages 4.4/4.6/5.1/5.2/5.3. The listing/restart boundary uses an in-memory repository and a new reconciler object, not durable SQLite/process restart. The deterministic poll driver uses 400 ms ticks; it does not prove the production five-minute maximum. It does not exercise DNS/TLS/credential recovery, 429/503, transfer cancellation, deletion holds, or sustained-time behavior. Its real-service profile remains unrun without the disposable stage-4.4 environment. |
| `storage-modes` directory production-image path | CFG5/STO1/STO6: actual linux/arm64 image runs non-root with read-only root, dropped capabilities, no-new-privileges, read-only config, writable allocated directory, and reports `directory_identity_only`; no dedicated lock mount is present. REC3/DATA3–4: the harness interrupts a 16-MiB object after observing an 8-MiB durable staging artifact, checks nonzero/non-SIGKILL termination and unresolved durable work, removes/recreates the container, resumes, and compares the published SHA-256 with the source. A throttled 1-MiB range is a transport-delay fixture, not a measured rate-cap test. | This path preserves directory/image/recreation evidence and is in scope; it does not run the final dedicated stage-4.6 smoke as a required case. A 16-MiB object does not replace the separate 4-GiB transfer profile. It does not establish host systemd/boot, device durability, broad fault recovery, or stage-5.1/5.2 real-service audit/maintenance claims. The complete script remains unrun. |
| `stage-5.3` directory profile | The only in-scope stage-5.3 run is `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` with directory mode, 256 MiB, one CPU, network/audit caps enabled, UID/GID 1000, no capabilities and no-new-privileges. Its bounded mixed-work scenario checks durable queued work during a 10-second proxy outage, preserves an unowned publication conflict, reopens after a source-observation rebuild, drains work, reclaims seeded owned orphan/scan state, checks four days of simulated local/remote audit freshness, and samples resource/status counters. It fails if cgroup memory peak exceeds the configured 256-MiB budget and checks sampled queue, goroutine, thread, descriptor, socket, artifact and tree bounds (REC1/5, DATA3/5/6, RES3/4/5/7, OBS1/4, CAP2/4). | The 72-hour-equivalent audit is simulated clock time, not 72 hours of operation. Source rebuild in this fixture is an explicit test helper and is not a supported production repair command. Resource samples are workload-specific, bounded (up to 512 samples) and cannot prove the full 4-TiB/200,000-file/4-GiB CAP1 envelope. Profile is unrun. |
| Stage-5.3 dedicated profiles | Dedicated 256-MiB/1-CPU/capped, 1-GiB/1-CPU/unlimited, and 2-GiB/1-CPU/capped are excluded as exact dedicated real-root-mount scenarios under current policy, not passed. | Keep their distinct budget/rate dimensions visible; the in-scope directory 256-MiB/capped profile is not equivalent evidence for 1-GiB/2-GiB scaling or unlimited-rate behavior. The source supports directory mode at other budgets, but the checked-in harness does not currently run those as directory profiles. |
| `TestRealFourGiBTransferResumeAndReplacement` (`NCSYNC_LARGE_TRANSFER=1`) | Separate in-scope stress case: the loopback HTTP fixture transfers 4 GiB in bounded buffers, truncates the first response at 2 GiB, verifies the durable checkpoint and preservation of the old complete file, resumes from 2 GiB in a newly constructed transfer/stager, validates full checksum and replaces the destination (DATA3–4, RES3, CAP1 individual-file and CAP3 boundary evidence). | This is a synthetic loopback server and test-local repository/stager, not Nextcloud, production volume, full 4-TiB envelope or 256-MiB service profile. Round 15 ran it locally on Docker Desktop Linux/arm64 with `--cpus=4 --memory=8g`: test elapsed 12.775s, whole Docker invocation 29.70s including module downloads/startup, and cgroup `memory.peak=4,233,895,936` bytes. No container disk cap/peak, RSS, sustained-throughput or hosted-runner measurement was captured; the local 8-GiB sample cannot establish the selected 16-GB/14-GB/10-minute hosted budget. |

The four stress/acceptance populations remain distinct: default 200,000-entry
metadata paging (previously measured once at 1,431,449,600-byte local cgroup
peak); opt-in 22,102-intent publisher replay; opt-in full repository
maintenance/migration/replay/compaction; and opt-in cache scaling above 1 GiB.
At round 15 close, only default paging and the 4-GiB transfer had local cgroup
samples; the remaining profile and integration status is updated in the
round-16 reconciliation below. There is no cold/warm matrix or hosted-runner
result. Exclusion of an exact dedicated root mount does not waive the
independent resource dimensions or permit the directory sample to stand in for
them.

### Round-16 local stress-profile measurements

The inventory source and existing test implementations were unchanged. Two
distinct opt-in Linux/arm64 state profiles were executed on the user-selected
local Mac M4 Pro Docker environment, capped at four CPUs and 8 GiB memory. The
container reported `cpu.max=400000 100000` and `memory.max=8589934592`; both
profiles used their test-created temporary storage in the container. These are
local Docker samples, not `ubuntu-24.04-arm` runner or device measurements.

| Profile | Exact focused invocation | Result and observed measures | Requirement/evidence boundary |
|---|---|---|---|
| Full repository maintenance (`NCSYNC_TEST_FULL_MAINTENANCE=1`) | `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -e NCSYNC_TEST_FULL_MAINTENANCE=1 -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "memory.max="; cat /sys/fs/cgroup/memory.max; printf "cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -run "^TestRepositoryMaintenanceAtFullPopulation$" -v ./internal/state; rc=$?; printf "memory.peak="; cat /sys/fs/cgroup/memory.peak; printf "memory.events="; tr "\n" "," < /sys/fs/cgroup/memory.events; printf "\n"; exit $rc'` | Passed. Test elapsed 47.878s; 200,000 entries and 22,102 replay intents; open 7.041ms, keyset iteration 127.284ms, migration 1.566s, replay-intent paging 254.270ms, incremental compaction 31.467ms/2,066 pages, rebuild 4.114s; generation file 30,105,600 bytes; heap allocation 1,132,672 bytes at the test's final sample; cgroup peak 1,414,569,984 bytes; no cgroup memory events. | CAP1/2/4, RES3/5, DATA3/6. A test-local repository drives iteration, migration, replay paging, compaction and helper rebuild. This does not establish a production repair command, complete CAP envelope, disk peak/IOPS, RSS, CPU utilization, network behavior, cold/warm variance, or hosted-runner fit. |
| Cache-sensitive scaling (`NCSYNC_TEST_CACHE_SCALING=1`) | `docker run --rm --platform linux/arm64 --cpus=4 --memory=8g -e NCSYNC_TEST_CACHE_SCALING=1 -v "$PWD:/src" -w /src golang:1.27 sh -c 'printf "memory.max="; cat /sys/fs/cgroup/memory.max; printf "cpu.max="; cat /sys/fs/cgroup/cpu.max; go test -count=1 -run "^TestRepositoryCacheSensitiveScalingAboveOneGiB$" -v ./internal/state; rc=$?; printf "memory.peak="; cat /sys/fs/cgroup/memory.peak; printf "memory.events="; tr "\n" "," < /sys/fs/cgroup/memory.events; printf "\n"; exit $rc'` | Passed. Test elapsed 17.225s, 200,000 entries and 600,000 lookups per cache setting. At 16 MiB: 597,328 misses, 2,402,672 hits, 17,251,827 bytes cache used, 6.090s. At 32 MiB: 270,515 misses, 2,729,485 hits, 34,503,155 bytes used, 5.986s. Heap allocation sample 22,038,192 bytes; 3 goroutines; cgroup peak 1,446,661,144 bytes; no cgroup memory events. | CAP1/2/4, RES3/5. This verifies cache demand-fill and reduced misses in the test's 200,000-key synthetic lookup workload. It is one local run, not a broad cache/memory optimum, complete CAP envelope, cold/warm matrix or hosted-runner fit. |

The two profiles add local cgroup/timing samples for full maintenance and cache
scaling; together with round 15's separate 4-GiB transfer and the earlier
default paging sample, all three state/transfer opt-ins have now been run
locally. The round-17 directory stage-5.3 profile below is no longer unrun.
Missing measurements remain: repeated cold/warm samples, container disk
peak/throughput, detailed CPU/RSS and hosted-runner resource/time fit. Other
real-service/image/primitive commands remain unrun. The publisher 22,102-intent
test still requires the explicitly excluded dedicated exact-root-mount profile
and has no directory variant; its resource assertion remains visible but
unverified and is not substituted by the state maintenance profile.

### Round-17 local stage-5.3 measurements

The user authorized four additional rounds for ID 1.1 (20 total) because its
inventory and evidence remain incomplete, and decided that local Docker results
are provisional while hosted-runner feasibility remains unverified. This reset
applies only to 1.1 and waives no gate. The selected local measurement
environment remains Mac M4 Pro Docker Desktop, Linux/arm64 (`aarch64`), with
4-CPU and 8-GiB Docker capacity. The stage-5.3 harness itself runs each profile
in a separate cgroup with one CPU and its configured memory limit; none of
these local observations is a GitHub-hosted measurement or runner-fit claim.

`./scripts/integration.sh stage-5.3` completed successfully from an unused
disposable Compose project. The harness ran three dedicated profiles before
the required in-scope non-root directory profile. The three dedicated profiles
use an exact root tmpfs and are excluded by policy from required gates; their
execution here is recorded as incidental history only, not as required passes
or evidence resolving their exclusion. The directory profile used a disposable
named volume owned by UID/GID 1000, no capabilities, no-new-privileges, one CPU,
256 MiB memory/swap, and capped network/audit rates. The script removed its
created stack, generated credentials and volume during cleanup.

| Profile | Result and sample |
|---|---|
| Directory, 256 MiB, capped, UID/GID 1000 | Passed locally. Test elapsed 31.33s; recovery duration 18.583s. Outage sample: RSS 23,879,680 bytes, cgroup 28,499,968 bytes, cgroup peak 29,233,152 bytes, 15 goroutines, 5 threads, 12 FDs, 2 sockets, queue 2, tree 303,400 bytes/19 inodes. Completion sample: RSS 24,117,248 bytes, cgroup 30,314,496 bytes, cgroup peak 34,570,240 bytes, 16 goroutines, 5 threads, 12 FDs, 2 sockets, queue 0, tree 1,606,153 bytes/45 inodes. The test checked the configured 256-MiB ceiling and bounded work/recovery assertions. |
| Dedicated, 256 MiB capped; 1 GiB uncapped; 2 GiB capped | All three incidental harness profiles passed locally (test elapsed 31.01s, 30.51s, and 31.00s). Their exact dedicated root-mount boundary is excluded from required gates; no dedicated-mode acceptance claim is made. |

The directory profile is bounded real-Nextcloud outage/recovery evidence on
local Docker only. Its simulated audit timeline is not wall-clock longevity;
its resource samples and this single run do not establish the complete CAP
envelope, physical filesystem/device behavior, cold/warm variability, disk
throughput/peak, or hosted-runner fit.

### Round-18 local production-image and directory recovery evidence

The user authorized four additional rounds for ID 1.1, resetting the budget to
20 total because inventory and evidence remain incomplete. This reset applies
only to 1.1 and waives no gate. The user also decided local Docker results are
provisional and hosted-runner feasibility remains unverified. This run used the
local Mac M4 Pro Docker Desktop Linux/arm64 environment. No isolated
GitHub-hosted runner or resource quota was used, and no cgroup/resource sample
was captured; no hosted-runner fit is claimed.

`./scripts/integration.sh storage-modes` completed successfully from unused
disposable state. The script built the `linux/arm64` production image, then
exercised the directory-mode CLI as UID/GID 1000 with a read-only root,
capabilities dropped, no-new-privileges, a writable persistent allocation and
read-only configuration. It enrolled and synchronized, verified an update and
directory assurance/status, interrupted a 16-MiB transfer after a durable
8-MiB staging checkpoint, observed unresolved durable work, removed/recreated
the client container, resumed, and matched the final SHA-256. This provides
local evidence for CFG5, STO4/STO6 and DATA3–4 for these exact claims; it does
not establish physical durability, device behavior, systemd/boot, or the full
acceptance matrix.

The script subsequently ran the dedicated `TestStage46PrimaryCutoverAgainstNextcloud`
smoke, which passed. This exact dedicated root-mount scenario is excluded from
required gates; its incidental pass is recorded but is not credited as required
evidence. Script cleanup removed the stack, generated credentials, test CA,
volumes and image. A post-run check verified the generated workspace, image tag,
project containers and project volumes were absent.

| Command / evidence | Result and boundary |
|---|---|
| `./scripts/integration.sh storage-modes` | Passed locally: Linux/arm64 production image and directory-mode Nextcloud sync/update/status, durable partial-transfer interruption, container recreation/resume and checksum assertions. The script's final dedicated stage-4.6 smoke also passed but remains excluded from required gates and is not credited. |
| Post-run disposable-resource check | Passed: no generated `.integration.env`/`.integration`, storage-modes image tag, labeled project containers or labeled project volumes remained. |
| Resource/hosted-runner evidence | No cgroup sample or isolated runner measurement captured. Local Docker evidence is provisional; selected `ubuntu-24.04-arm` feasibility remains unverified. |

### Round-19 local step12 primitive evidence

`./scripts/step12-primitives.sh` passed on Mac M4 Pro Docker Desktop 27.5.1,
Linux/arm64 (`aarch64`), using the script's UID/GID 10000, dropped-capability,
no-new-privileges probe containers. No CPU or memory quota was applied and no
resource peak or total script duration was captured. This is provisional local
Docker evidence, not hosted-runner feasibility, Linux-host bind behavior,
physical-device, or power-loss evidence.

The script ran the parent `TestStep12DirectoryPrimitives` on four distinct
substrate/phase profiles: Docker volume create and reopen, then Docker Desktop
host-bind create and reopen. Each profile passed. The volume root alias lock
blocked a separate process and an independent root lock was acquired
concurrently; the host bind also blocked a separate process. On the bind create
phase, same-process independent alias opens both acquired `flock`, so that
subprocess result is the decisive lock-contention assertion. Both substrates
reopened the same reported device/inode object (`65025:215497` for the volume,
`50:272` for the bind) across their create/reopen containers. The probes also
passed the nested-mount boundary, relative path/symlink protections, descriptor-
anchored endpoint and file-operation checks. On Docker Desktop bind mounts,
socket chmod-to-0600 was unsupported; the test validated owner-only mode created
under umask 0077 instead, and the test passed. This fallback is a host-share
semantic, not a Linux-volume result.

After each substrate's reopen, its separate UID/GID 10001 read-only reader
passed: published `.step12-object` bytes were readable and private
`.step12-object-id` was not. Cleanup verification found no volumes carrying the
script's fixture label and no remaining `ncsync-step12-bind.*` temporary
directory. These observations satisfy only the named local primitive assertions;
they do not establish host-global overlap detection, flush honesty, or device
storage behavior.

| Command / evidence | Result and boundary |
|---|---|
| `./scripts/step12-primitives.sh` | Passed volume create/reopen, host-bind create/reopen, and two distinct read-only reader checks. Four parent Go test invocations passed; volume and host-bind results remain separate. |
| Script cleanup check: `docker volume ls -q --filter label=com.ncsync.refactor-step=1.2`; `find "${TMPDIR:-/tmp}" -maxdepth 1 -type d -name 'ncsync-step12-bind.*' -print` | Both returned no entries after successful script cleanup. |
| Resource/hosted-runner evidence | No quota, cgroup peak, or total duration collected. Local Docker results are provisional; selected `ubuntu-24.04-arm` feasibility remains unverified. |

### Round-20 observed GitHub Actions ARM64 baseline

PR #1 (`eastata/ncsync`, open; head `34dd51154094e0d3fcd896286da7c923e0b9ae21`)
now includes `.github/workflows/tests.yml`. The workflow listens to pushes on
`init` and explicitly uses `ubuntu-24.04-arm`; it is a baseline measurement, not
the planned complete PR suite. GitHub Actions run
[47627698480](https://github.com/eastata/ncsync/actions/runs/47627698480) was
queried with `gh` on 2026-12-06. At the observation point, the run was still
`in_progress`, triggered by push of the exact PR head commit. The `arm64-baseline`
job had successfully set up, checked out the pushed SHA, installed pinned Go
1.27.4, and completed its runner-environment recording step. The uncached
`go test -count=1 -race -v ./...` timing step was still running; the separate
`step12-primitives.sh` measurement had not started. The run log was unavailable
until completion, so no runner CPU/RAM/disk values or test durations/results are
claimed from the environment-recording step. This is first-party hosted-runner
execution in progress, but it is not yet feasibility evidence: success, complete
duration/resource measurements, and fit against the selected 10-minute maximum
remain unverified. Local Docker results remain provisional and are not used as
a substitute. The job's 30-minute timeout is a workflow safety timeout, not a
claim that the selected 10-minute target has been met.

| Command / evidence | Result and boundary |
|---|---|
| `gh pr view 1 --repo eastata/ncsync --json number,title,state,url,headRefName,headRefOid,baseRefName` | PR #1 is open, head branch `init`, exact head SHA matches the baseline run. |
| `gh run view 47627698480 --repo eastata/ncsync --json status,conclusion,createdAt,updatedAt,headSha,jobs,url` | At observation, run was `in_progress`; setup, checkout, pinned Go install and environment-recording steps succeeded; default race suite was in progress; primitive step was pending. |
| `gh run view 47627698480 --repo eastata/ncsync --log` | Logs not available because the run had not completed. No hosted test or resource result inferred. |
| Hosted runner measurements / selected-budget feasibility | Not yet available. Re-query completed run and inspect job log before making any feasibility conclusion. |

### Round-21 hosted failure triage and fixture correction

The round-20 baseline run completed after its initial observation. Actual
GitHub Actions evidence for
[run 47627698480](https://github.com/eastata/ncsync/actions/runs/47627698480)
shows the `arm64-baseline` job ran on `ubuntu-24.04-arm` (Linux `aarch64`,
Go 1.27.4, runner UID/GID 1001, four logical CPUs). At job start,
`free -h` reported 15 GiB RAM and 3 GiB swap; `df -h .` reported a 145-GiB root
filesystem with 106 GiB available. These are observations of this particular
hosted run, not a guarantee of allocated runner resources or a disk-usage peak.

`/usr/bin/time -v go test -count=1 -race -v ./...` ran from 08:24:24Z to
08:29:12Z, taking 4:48.05 wall time, 334.04 seconds user CPU, 12.43 seconds
system CPU and maximum RSS 914120 KiB. The command exited 1: all earlier
packages in the log passed, but `internal/volume` failed at
`TestDescriptorBindingIncludesRemoteSourceAndMount`. Its fake mount metadata
used `/srv/ncsync` as the configured storage root, but the test only supplied
synthetic mount information and did not create that directory. Config loading
correctly rejected the non-existent root before the descriptor assertions.
Consequently the following `Measure directory storage primitives` step was
skipped; it has no hosted measurement or pass result. Setup, checkout, pinned
Go install and environment capture succeeded.

The fixture was corrected in `internal/volume/volume_linux_test.go` to use
`t.TempDir()` both as the existing configured root and as the synthetic mount
point. The fake mount's major/minor/root/filesystem/source metadata, remote
account mismatch, volatile mount-ID allowance and source mismatch assertions
are unchanged. No product code, assertion, or workflow skip/failure policy was
weakened. The actual hosted failure is reproducible without creating
`/srv/ncsync`; the test fix was verified locally as follows:

| Command / evidence | Result and boundary |
|---|---|
| `gh run view 47627698480 --repo eastata/ncsync --json status,conclusion,createdAt,updatedAt,headSha,jobs,url` | Completed with conclusion `failure`, exact head SHA `34dd51154094e0d3fcd896286da7c923e0b9ae21`; step 5 race suite failed, step 6 primitive measurement skipped. |
| `gh run view 47627698480 --repo eastata/ncsync --log` | Actual failure and `/usr/bin/time -v` summary inspected; `TestDescriptorBindingIncludesRemoteSourceAndMount` failed because `storage.root` was absent. |
| Initial Linux/arm64 focused race reproduction before fixture edit | Failed at the hosted failure point (`volume_linux_test.go:329`): the hard-coded root did not exist. The first partial edit then exposed the same hard-coded root in the changed-account comparison (`:338`); that second fixture call was updated to reuse `t.TempDir()`. These were fixture failures, not assertion changes. |
| Linux/arm64 Docker focused race selection, `go test -count=1 -race -run '^TestDescriptorBindingIncludesRemoteSourceAndMount$' ./internal/volume` | Passed after fixture correction on local Docker (`--cpus=4 --memory=8g`). This is not hosted-runner evidence. |
| Linux/arm64 Docker package race selection, `go test -count=1 -race ./internal/volume` | Passed on local Docker in 8.222s. This is focused package evidence only, not a rerun of the complete hosted suite. |
| Tracked declaration audit (all `*_test.go` files vs ledger) | Passed: 44 tracked files, 286 Go declarations and 286 ledger rows; exact `(source path, name)` set equality. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh`; `git diff --check`; `gofmt -l internal/volume/volume_linux_test.go` | Passed; no shell syntax, whitespace, or formatting findings. |
| `golangci-lint run ./...`; `go vet ./...`; `go test -race ./...` | Passed on Darwin/arm64, Go 1.27.4; lint 0 issues, vet no findings, all 15 race package results cached. The common race gate is not fresh Linux race evidence. |
| README and tracked examples review | README reviewed; no user-facing behavior changed and no tracked examples directory exists. |
| Real-service stages, production-image gate, `scripts/step12-primitives.sh`, remaining privileged/opt-in profiles and repeated cold/warm resource matrix | Not run this round. These are not represented as passes; the hosted step12 action was skipped after the race failure. |
| Hosted selected-runner feasibility | The default race suite's observed wall time and process maximum RSS are under the approved 10-minute and 16-GB planning limits for this one run, but it failed and did not reach step12. Overall suite/profile fit, disk peak, repeated/cold-warm variance and the remaining full inventory are still unverified. Local Docker results remain provisional. |

The user authorized up to five additional rounds through round 25 for ID 1.1
only, to finish the incomplete inventory and assess runner feasibility, and
approved prioritizing this hosted fixture failure, batching work and recording
unexecuted profiles without claiming passes. The authorization waives no gate.
The test fix has not yet been rerun on GitHub Actions; no hosted pass is claimed.

### Round-22 hosted native-Linux bind fixture and cleanup

GitHub Actions
[run 47628708424](https://github.com/eastata/ncsync/actions/runs/47628708424)
checked out commit `7352ea384dfda0294be7d80841ad47e8946c7c39`
(`Isolate descriptor test fixture`) on `ubuntu-24.04-arm`, native Linux
`aarch64`, Docker Engine 28.0.4, runner UID/GID 1001. The uncached full
`go test -count=1 -race -v ./...` passed in 4:56.58 with maximum process RSS
968088 KiB. The subsequent primitive script created and exercised its Docker
volumes successfully: volume create/reopen and the distinct read-only volume
reader passed. The native Linux bind create probe failed before assertions:
`open fixture directory "/bind/ncsync/deep": permission denied`. The host
`mktemp -d` root remained mode 0700 and owned by runner UID 1001; provisioning
chowned `/fixture/ncsync` but not the bind-mount root `/fixture`, so UID 10000
could not traverse the parent. The EXIT cleanup then failed to remove
`control` and `other`, owned by UID 10000, because it used host-side `rm` as UID
1001. The native host-bind reopen and bind reader did not run. This is fixture
setup/cleanup failure, not evidence of a product behavior failure. The run's
overall result is failure; only its full default race step and volume profiles
passed.

The script makes the unique bind root sticky/world-writable (01777) while
preserving its host-runner ownership, and chowns only its fixture subtree to
UID/GID 10000 before the probe. This permits the non-root probe to traverse the
root while leaving the runner authorized to `rmdir` it under a sticky `/tmp`
parent. Cleanup uses a root container with that same unique temporary directory
mounted at `/fixture`, removes only entries below the mount root, then uses host
`rmdir` on the now-empty generated directory. It no longer attempts broad
host-side recursive deletion of container-owned files. The image is pulled
before the bind root is allocated so image-startup failure cannot strand this
fixture. The Docker-reported operating system gates
`NCSYNC_STEP12_HOST_SHARE_LIMITS=1`: this documented owner-only socket fallback
remains available for Docker Desktop host shares, while native Linux keeps
strict socket-mode assertions. This keeps the two host-bind environments
distinct.

The updated script was run locally on Mac M4 Pro / Darwin arm64 using Docker
Desktop 27.5.1, Linux/arm64. All four primitive parent invocations passed
(volume and Docker Desktop host-bind create/reopen), as did separate UID/GID
10001 read-only readers for each substrate. Docker Desktop still reported
`invalid argument` on socket chmod and the test verified owner-only mode under
umask 0077. Labeled volumes and `ncsync-step12-bind.*` temporary directories
were absent after cleanup. This local result validates the Docker Desktop
branch only; it does not establish native Linux bind setup, strict native
socket-mode behavior, or root-container cleanup on the hosted runner.

| Command / evidence | Result and boundary |
|---|---|
| `gh run view 47628708424 --repo eastata/ncsync --json status,conclusion,headSha,createdAt,updatedAt,jobs,url` | Completed `failure` on exact SHA `7352ea384dfda0294be7d80841ad47e8946c7c39`; full default race step passed, primitive step failed. |
| `gh run view 47628708424 --repo eastata/ncsync --log` | Inspected exact native Linux failure and cleanup output: root-volume create/reopen/read-only reader passed; bind create failed on directory traversal; host cleanup failed on `control` and `other`. Bind reopen/reader were not reached. |
| `./scripts/step12-primitives.sh` after fixture/cleanup change | Passed on Docker Desktop 27.5.1, Linux/arm64: volume create/reopen and reader; Docker Desktop bind create/reopen and reader. Both host-bind probes used Desktop-only host-share allowance and passed owner-only socket mode fallback. |
| Post-run cleanup check: `docker volume ls -q --filter label=com.ncsync.refactor-step=1.2`; `find "${TMPDIR:-/tmp}" -maxdepth 1 -type d -name 'ncsync-step12-bind.*' -print` | Both returned no entries after the local run. This does not verify hosted native Linux cleanup. |
| Native Linux `step12-primitives.sh` after change | Not run; no hosted rerun of the updated script is available in this round. Therefore native host-bind create/reopen/read-only-reader and scoped root-container cleanup remain unverified. |
| Remaining real-service/image/stress profiles and full inventory/resource/runner matrix | Not run in this round; none is waived or claimed passed. |

### Round-23 sticky-parent cleanup correction

Review found that round-22's `chown` of the unique bind root to UID 10000 also
made the host runner unable to `rmdir` that root under a sticky `/tmp` parent.
The script now leaves the root owned by the host runner, sets mode 01777, and
chowns only the probe subtree. This enables UID 10000 traversal while retaining
host-owner removal after the root-container cleanup empties the exact fixture.
The root mode and ownership distinction is reflected in the script/profile row
above. A Linux/arm64 container using a 1777 tmpfs parent reproduced the old
runner `rmdir` denial and passed corrected traversal, contents-only cleanup and
host-owner `rmdir`. The full script passed on Docker Desktop; this is not a
native Linux host-bind or hosted-runner rerun. The maintainer must push the fix
before that hosted rerun can be obtained.

| Command / evidence | Result and boundary |
|---|---|
| Linux/arm64 sticky-parent reproducer: old UID-10000-owned root vs host-runner-owned mode-01777 root, service traversal, scoped contents removal, host `rmdir` | Passed: old ownership reproduced sticky-parent denial; corrected root permitted UID 10000 traversal and UID 1001 `rmdir` after content removal. A first test setup accidentally made the parent owned by UID 1001, which bypassed sticky protection; rerun used a root-owned 1777 parent. |
| `./scripts/step12-primitives.sh` | Passed all volume and Docker Desktop bind create/reopen probes and both readers. Desktop socket chmod limitation took the existing owner-only assertion path. An initial invocation exposed an apostrophe in a shell-snippet comment; correcting the comment allowed the complete run to pass without assertion changes. |
| Cleanup audit: labeled Docker volumes and `${TMPDIR:-/tmp}/ncsync-step12-bind.*` directories | No entries remained after the full script. |
| Hosted corrected-script rerun | Pending maintainer push; no native Linux host-bind or hosted cleanup pass claimed. |

### Round-24 assertion, profile and resource reconciliation

This update batches the remaining evidence distinctions for the profiles most
relevant to runner feasibility. The requirement clauses below name only the
claims made by the corresponding assertions; a profile result does not imply
complete clause coverage or substitute for another environment/workload.

| Profile / assertions retained | Requirement evidence and boundary | Current execution disposition |
|---|---|---|
| `step12-primitives.sh`: volume create/reopen then separate UID 10001 reader; host-bind create/reopen then its separate reader. The parent Go probe owns alias-lock, distinct-root, nested-mount, file-operation, object-identity and socket assertions. | STO3/5: same-root contention and filesystem primitives, with volume, Docker Desktop host-share and native Linux host-bind semantics kept distinct. STO4: published bytes are readable while private control metadata is denied to the reader. These tests do not prove physical flush honesty or device behavior. | The full script passed locally on Docker Desktop after the sticky-parent correction. Hosted run 47628708424 passed volume profiles but failed old bind setup/cleanup and did not reach bind reopen/reader. Corrected-script run 47630540001 is currently in progress; its default race step is running and the primitive step is pending. No corrected hosted bind or cleanup result is available yet. |
| `integration.sh stage-4.4` / `TestNextcloudStage44`: push hint loss with polling fallback, full enumeration past unchanged nested etags, interrupted child listing retried by a new reconciler, and proxy outage/reconnect. | REC1/4, REC5, DEL1, RES7: real Nextcloud/Toxiproxy assertions only when the disposable service variables are supplied. New-reconciler state is in-memory; test ticks are accelerated and do not prove the production five-minute interval or durable process restart. | **In-scope profile not run.** Its package test has only been observed skipping without `NC_STAGE44_*`; no service pass is claimed. |
| `storage-modes` directory production-image path: constrained non-root image/runtime, enrollment/sync/update/status, durable partial-transfer interruption, container recreation/resume and SHA-256 equality. The final dedicated stage-4.6 smoke is a separate exact-root-mount case. | CFG5, STO4/6, DATA3/4 for the named deployment and restart assertions. The directory path does not replace stage-5.1 remote audit, stage-5.2 maintenance, the 4-GiB profile, or device/power-loss evidence. | Directory/image path passed locally on Docker Desktop in round 18; no hosted run or resource trace. Its embedded dedicated smoke passed incidentally but is excluded and not credited. |
| `stage-5.3` directory profile: directory mode, 256 MiB, one CPU, capped network/audit, UID/GID 1000, no capabilities; measured outage/recovery and status/resource samples. | REC1/5, DATA3/5/6, RES3–5/7, OBS1/4, CAP2/4 for this bounded workload only. The four-day audit period is simulated; no full 4-TiB/200,000-file/4-GiB combined envelope is proven. | Passed once locally in round 17: 31.33s test time, 18.583s recovery and 34,570,240-byte cgroup peak. No hosted repeat, cold/warm sample or full-envelope claim. The three dedicated stage-5.3 exact-root-mount profiles were run incidentally locally, but are excluded and are not credited as required passes. |
| Distinct stress populations: default non-short 200,000-entry paging; opt-in 4-GiB transfer; full maintenance (200,000 entries/22,102 intents); cache scaling (200,000-key lookups at 16/32 MiB); publisher full-intent (22,102 intents). | CAP1/2/4, RES3/5 and DATA3/4 as asserted by each profile. These populations measure different work and cannot be collapsed into one another or treated as the full combined CAP envelope. | Default paging, 4-GiB transfer, maintenance and cache scaling each have a local Docker/Linux-arm64 sample recorded in rounds 6, 15 and 16. Publisher full-intent has **no run**; its current exact-volume-root fixture is a dedicated real-root-mount profile excluded by policy, with no directory variant. |
| Stage-4.6, 5.1 and 5.2; mounted-volume enrollment; dedicated publisher pipeline; dedicated 3 profiles of stage-5.3. | Their scoped assertions include real-service cutover, remote audit/repair, reclamation, identity/mount validation, publication replay and larger/capped-resource workloads. Exact dedicated real-root-mount cases are excluded by release-evidence policy; exclusions do not establish the named behavior. Preserve any shared in-scope claims through independently identified directory/deterministic evidence. | Standalone stage-4.6/5.1/5.2 and mounted-volume/dedicated-publisher exact-root-mount cases are not required gates and are not claimed as passed. Stage-4.6's duplicate smoke ran incidentally within local `storage-modes`; stage-5.3 dedicated profiles also ran incidentally in round 17. Their respective pass records are historical only, not acceptance evidence. |
| Optional Linux directory/privilege fixtures beyond the selected passing cases, including group-access root, foreign lock owner and persistent directory publisher phases. | STO3/4, DATA3/6, RES2/4: require exact fixture paths/UID/capability and, for persistent publisher cases, prepare/replay/reader invocations. Build-tag discovery alone is not execution. | Remaining guarded variants are **not run** unless explicitly listed as passed elsewhere in this ledger. Focused non-root/directory checks and the maintenance capacity-consumer fixture are not evidence for every optional fixture. |

The updated native-Linux hosted job is not yet complete, and no measurement from
that job is inferred from its current step status. The prior hosted uncached
default race suite passed in 4:56.58 with maximum RSS 968,088 KiB on
`ubuntu-24.04-arm`; this is one observed run, not repeated variance or full-suite
fit. The current approved planning target remains 5–10 minutes with a 10-minute
maximum. No cold/warm cross-profile matrix, complete-suite disk peak, repeated
runner sample or full CAP envelope is available. Existing local Docker timings
remain provisional, and no unexecuted in-scope profile is waived by this
reconciliation.

| Evidence query | Result and boundary |
|---|---|
| `gh pr view 1 --repo eastata/ncsync --json state,headRefName,headRefOid,url` | PR #1 remains open at corrected commit `22a48379e9f1fd969f2be1da6206931c9934591c`. |
| `gh run list --repo eastata/ncsync --branch init --limit 10 --json databaseId,workflowName,status,conclusion,headSha,createdAt,updatedAt,url` | Latest run 47630540001 targets exactly `22a4837`; status `in_progress`, with no conclusion yet. |
| `gh run view 47630540001 --repo eastata/ncsync --json status,conclusion,headSha,createdAt,updatedAt,jobs,url` | Checkout, Go install and environment capture succeeded; default race step is in progress; primitive step is pending. No current corrected-script result or log-based measurements are available yet. |
| Hosted-runner feasibility | Prior default-race timing/RSS is recorded above; corrected full job, primitive timing/cleanup, repeatability and full suite feasibility remain unverified. No overall pass is claimed. |

### Round-25 hosted Linux result and profile reconciliation

GitHub Actions run
[47630540001](https://github.com/eastata/ncsync/actions/runs/47630540001)
completed successfully on PR #1 at exact commit
`22a48379e9f1fd969f2be1da6206931c9934591c`. This is the first hosted run of
the corrected sticky-parent bind fixture and cleanup path. It checked out
`ubuntu-24.04-arm` / native Linux `aarch64`, Go 1.27.4, Docker Engine 28.0.4,
runner UID/GID 1001 and four logical CPUs. At job start `free -h` reported
15 GiB RAM and 3 GiB swap; `df -h .` reported 145 GiB total and 106 GiB
available. These are run observations, not guaranteed allocations or peak disk
usage.

The uncached `go test -count=1 -race -v ./...` completed successfully in
4:49.49 wall time (338.07 user CPU seconds, 13.23 system seconds, 121% CPU)
with maximum process RSS 957,500 KiB and exit status 0. This is fresh Linux/arm64
default-selection race evidence for this run, not a complete tagged/privileged
or integration suite. In particular, the real-service stage cases and opt-in
resource/fixture tests were skipped because their disposable service/profile
variables were absent; the exact skips are listed below.

The following `./scripts/step12-primitives.sh` completed successfully in
50.35 seconds with maximum process RSS 43,968 KiB and exit status 0. Its
four parent-test invocations all passed:

* Linux-backed volume subdirectory, create and reopen. `STEP12_OBJECT_ID`
  retained the same device/inode across the separate containers.
* Native Linux Docker host bind, create and reopen. `STEP12_OBJECT_ID`
  retained the same device/inode across those containers. The corrected
  runner-owned mode-01777 bind root permitted UID/GID 10000 traversal.
* Separate UID/GID 10001 read-only volume and bind readers each read the
  published mirror bytes and could not read `.step12-object-id`.
* Parent assertions logged alias-lock exclusion, concurrent independent-root
  locking, FD-anchored socket bind/dial/stale-unlink/rebind, and the long-root
  path check for each create/reopen phase.

The script printed its fixture-removal message and exited 0; its EXIT cleanup
trap therefore completed successfully, including removal of created labeled
volumes and the exact bind fixture contents followed by host `rmdir`. The hosted
log does not include an independent post-cleanup `docker volume ls`/filesystem
residue audit, so cleanup evidence is successful scoped cleanup execution, not a
separate enumeration of the runner after teardown. The step's timing includes
the uncached `golang:1.27` image pull and Go module downloads.

| Profile / evidence | Round-25 disposition |
|---|---|
| Default Linux/arm64 race suite | **Passed hosted** on the exact corrected commit. 4:49.49, max RSS 957,500 KiB. One uncached run; no repeated variance, disk peak, or full matrix. |
| Step12 Linux volume create/reopen and reader | **Passed hosted**; distinct volume substrate; stable object identity across containers and reader permissions asserted. |
| Step12 native Linux host-bind create/reopen and reader | **Passed hosted** on corrected fixture; distinct bind substrate; create/reopen and reader assertions all ran. Docker Desktop host-share fallback was `0`, so strict native-Linux socket-mode assertions applied. |
| Step12 cleanup | **Passed by script/job exit status 0**: cleanup trap removes labeled volumes and contents under the generated bind root, then calls host `rmdir`. No independent post-run residue listing was emitted. |
| `TestNextcloudStage44` / stage-4.4 | **Not run**; default race logs skip because `NC_STAGE44_URL` was unset; real Nextcloud/Toxiproxy claims remain unverified. |
| `storage-modes` in-scope directory production-image path | **Not run hosted**; prior local Docker Desktop pass only. |
| Stage-5.3 in-scope non-root directory 256-MiB/one-CPU/capped profile | **Not run hosted**; prior local Linux/arm64 Docker pass only. The three dedicated exact-root-mount profiles are excluded, not required passes. |
| Opt-in transfer, maintenance, cache, repository-volume, publisher full-intent and optional directory privilege fixtures | **Not run in this hosted job**; logs show skips for `NCSYNC_LARGE_TRANSFER`, `NCSYNC_TEST_FULL_MAINTENANCE`, `NCSYNC_TEST_CACHE_SCALING`, `NCSYNC_TEST_DISPOSABLE`, missing directory group/foreign-owner fixture variables. Distinct local profile results remain local-only where previously recorded. |
| Stages 4.6/5.1/5.2, mounted-volume enrollment, dedicated publisher and exact-root-mount profiles | **Excluded or not run**, as classified above. Dedicated exact real-root-mount acceptance cases are excluded under the current release evidence policy; they are not passes. |

Run 47630540001 occupied 5:46 from job start to completion, within the selected
5–10-minute target range and below the 10-minute maximum for this partial
baseline job. Its two measured steps sum to about 5:40 and runner setup/image/
module acquisition are included in the job. This is useful one-run evidence for
the default race plus step12 baseline
only; it is not evidence that the full planned suite, all profiles, repeated
cold/warm matrix, disk usage or CAP envelope fits. No fixture or test assertion
was waived. The 1.1 clause/assertion inventory and in-scope real-service/image
profiles remain incomplete.

### Round-26 clause-to-evidence batch and selection/skip reconciliation

This batch narrows several previously family-level crosswalk entries to an
implementation path, an observable scenario and named existing test. Test names
below are parent selectors: nested cases remain owned by their parent. A source
test pass establishes only its asserted fixture boundary, not every clause in a
requirement. The remaining clause matrix and complete profile run are still
open.

| Requirement / observable claim | Current implementation and scenario/test evidence | What this evidence does not establish / remaining gap |
|---|---|---|
| Operational recovery: retry transient dependency failures, poll after lost push, retain incomplete work, recover when a dependency returns (REC1/2/4/5) | `internal/controller/recovery.go` retry policy plus `cmd/ncsync` scheduler/runtime and `internal/reconcile/reconciler.go`; `TestRetryPolicyBackoffAndServerFloor`, `TestParseRetryAfterBothHTTPForms`, `TestSchedulerPollingContinuesWhenPushBecomesReady`, `TestSchedulerRequiredDisconnectKeepsPollingEnabled`, `TestFullEnumerationBypassesUnchangedEtagsAndResumesQueuedDirectories`. `internal/reconcile/nextcloud_stage44_integration_test.go` (`TestNextcloudStage44`) adds actual Nextcloud/Toxiproxy push-loss/reconnect and listing-failure assertions. | Unit fixtures use callbacks/synthetic time; stage-4.4 is in scope but was not run on hosted runner (missing `NC_STAGE44_*`). No DNS/TLS outage-and-restoration, long outage, production five-minute interval, durable process restart or live credential-file rotation test is credited here. |
| DEL1: incomplete or ambiguous listings cannot create absence evidence; optional unsupported checksum does not invalidate otherwise complete listing | `internal/dav/list.go` validation and `internal/reconcile/reconciler.go` incomplete scan handling; `TestListToRejectsIncompleteOrAmbiguousObservations` covers truncated XML, required property/status, foreign/outside/aliased/colliding paths and accepts an optional-checksum gap; `TestListToMarksCallbackWritesProvisionalUntilComplete` proves callback observations are provisional after a later failure; `TestExcludedEncryptedScopeRetainsOwnedDataAndIncompleteCoverage` preserves owned data and does not create candidates. | Deterministic DAV bodies and in-memory reconciler fixture, not every provider-specific failed-child/out-of-scope permutation. A consistently wrong but syntactically complete successful provider listing cannot be independently detected. Stage-4.4's real service listing interruption/retry profile remains unrun. |
| DEL2: require independent complete absence observations, delay deletion, hold bulk-empty root, and delete only via publisher after confirmation | `internal/state/repository.go` persists scan/candidate/policy state; `internal/reconcile/reconciler.go` schedules and applies it; `TestStableCompleteListingsPersistIndependentAbsenceEvidenceAndPolicyHolds`, `TestEmptyRootBulkHoldCountsDescendantsAndReappearanceInvalidatesEvidence`, `TestConfirmedAbsenceSurvivesRestartAndUsesPublisherAfterGrace`, `TestRepositoryDeletionIntentAtomicallyCapturesAbsenceEvidence`. | SQLite and memory fakes/synthetic clocks establish logical restart/clock boundaries, not an actual process crash or truthful provider state. Grace is intentionally accelerated. Stage-4.6 real-service deletion behavior is exact-root dedicated and excluded; the current directory service suite does not exercise all deletion timing/provider-error claims end to end. |
| DEL3: exclusions and policy-generation changes retain inaccessible content, invalidate old evidence and do not report current coverage | `internal/reconcile/reconciler.go` plus persisted absence policy in `internal/state/repository.go`; `TestExcludedEncryptedScopeRetainsOwnedDataAndIncompleteCoverage`, `TestEncryptedObservationIsPersistedAsExcludedWorkThenReconsidered`, `TestAbsentExcludedOwnedPathIsRetainedWithIncompleteCoverage`, and `TestStableCompleteListingsPersistIndependentAbsenceEvidenceAndPolicyHolds`. | These tests use memory/synthetic fixtures for encrypted and excluded scopes and local SQLite repository calls for policy persistence. The full option/config transition matrix and real Nextcloud encrypted/excluded subtree behavior are not proved. |
| DEL4: mirror is not historical backup; a consistently wrong successful response is not distinguishable from a real deletion | User contract in `docs/requirements.md` DEL4 and root `README.md`; deletion confirmation/hold tests above show only the local protection mechanism. | No product test can prove provider truth or independent versioned backup. Required evidence is accurate user documentation and external backup provision; README remains unchanged by this inventory-only step. No test should claim detection of a consistently incorrect successful provider response. |
| DATA6: ambiguous/corrupt enrollment or repository state must preserve artifacts and block unsafe work; no production repair command is implied | Directory validation in `internal/volume/volume_linux_directory.go`, repository validation in `internal/state/repository.go`; `TestDirectoryCheckRejectsMissingAndCorruptEnrollmentReadOnly`, `TestDirectoryEnrollmentProbeFailurePreservesEvidenceAndStops`, `TestFirstIndexPreflightPreservesEnrollmentArtifactsAndRejectsPartialIndex`, `TestRebuildPreservesCorruptSourceAndPublishesUnownedRows`. | These are local temporary-root or test-local rebuild cases, not a supported production rebuild/repair workflow. Total loss of every state artifact remains indistinguishable from first use; previously mirrored files are unproven. Directory tagged tests require Linux; hosted default suite does not execute their test bodies. |
| RES2/4: aggregate capacity faults and reclamation preserve complete files, active checkpoints and unknown artifacts | `internal/staging/staging.go`, `internal/maintenance/reclaimer.go`; `TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries`, `TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries`, `TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence`, `TestReclaimOrphansHonorsByteInodeBudgetsAndRevisitsSkippedNames`, `TestCheckpointReclamationFreesOnlyDisposableBytesAboveRecoveryReserve`; `TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration` covers the guarded non-root directory fixture. | Injected quota/inode/capacity errors and one Linux fixture do not establish real EDQUOT, filesystem inode exhaustion, ENOSPC on every persistence phase or sustained host contention. The directory guard fixture requires Linux plus integration tag and root-supervised non-root workers; the hosted default selection skipped it absent the fixture/runtime profile. |
| RES6/7: optional aggregate app-network/audit rate limits and bounded request/socket admission | `internal/resource/{admission,priority_limiter}.go`; `TestAuditRateIsOptionalSubLimitWithinAggregate`, `TestAuditReadChunkYieldsOnlyWhenAggregateRateIsCapped`, `TestNormalNetworkWaitersTakePriorityOverAuditBytes`, `TestAdmissionCancellationReleaseAndOneSocketPushDisable`; `TestNextcloudStage44` checks a derived request/socket plan. | Unit limiter tests are synthetic; stage-4.4 is unrun. No test measures strict wire rate (TLS/TCP/DNS/retransmission overhead), whole-host resource ceilings or all automatic configuration-to-status values. |
| OBS1: status must separate liveness/readiness/progress/coverage, bound fields, not invent future coverage or retain stale readiness | `internal/diagnostics/{status,monitor}.go` and `cmd/ncsync/runtime.go`; `TestStatusIsLocalBoundedAndDoesNotInventFutureCoverage`, `TestMonitorDistinguishesUsefulProgressExternalWaitsAndStalls`, `TestFailedStatusRefreshCannotRetainReadySnapshot`, `TestUnavailableOrDegradedReadinessCannotClaimCurrentCoverage`, `TestDirectoryStatusLiveAndOfflineInspectionIntegration`. | Unit tests cover bounded/local state; the Linux integration status case uses temporary enrollment and local processes. External monitor, actual endpoint-loss supervision and complete field-by-field production freshness behavior remain unverified; tagged status tests were not part of the hosted default execution. |
| RES1/STO5: probe required filesystem primitives and fail closed without claiming power-loss flush honesty | `internal/volume/volume_linux_probe.go`, `volume_linux_directory.go`, `directory_primitives_linux_test.go`; `TestDirectoryEnrollmentProbeFailurePreservesEvidenceAndStops`, `TestStep12DirectoryPrimitives` parent-owned volume/bind create/reopen and reader assertions. | Round-25 hosted step12 passed the volume and native Linux bind create/reopen/readers, as separately logged above. No target-device filesystem, physical power loss, dishonest flush, arbitrary filesystem, or repeated primitive/resource profile is evidenced. |
| CFG5 / operational deployment: non-root directory runtime and documented supervisor recipe | Root README deployment example and `scripts/integration.sh storage-modes`; local round-18 production-image directory run exercised non-root read-only-root runtime, sync/update/status and container recreation/resume. | Production-image path is not hosted-runner execution; static systemd review is not a boot/systemd run. Actual Pi OS installation, boot/restart and host journal retention are out of scope for automated proof and remain explicitly unverified. |

#### Current tree selection and skips

The inventory declaration audit still reports 44 tracked `*_test.go` files and
286 top-level declarations. That proves source/name inventory equality only; it
does not prove exact runtime subtest ownership, executable leaf assignment, or
that every intended assertion ran. The planned `test-fast`, `test-functional`,
`test-image`, `test-reliability` and `test-integration-other` groups have no
implemented runner in this tree. Thus no dry-run union/disjointness audit or
no-duplicate execution proof exists yet.

The default hosted `go test -count=1 -race -v ./...` selection did execute its
Linux/arm64 default bodies, but the logs contain intentional environment skips:

| Skip / selector distinction | Current disposition |
|---|---|
| `TestNextcloudStage44` (`NC_STAGE44_URL` and stage service credentials/proxy API absent) | In-scope real service profile; skipped, not passed. Run `./scripts/integration.sh stage-4.4` in the disposable service environment before claiming its claims. |
| Stage 4.6/5.1/5.2 and direct stage-5.3 Go acceptance tests (`NCSYNC_STAGE*` environment absent) | Exact dedicated real-root-mount stage cases are excluded under release-evidence policy; exclusion is not pass. For in-scope stage-5.3 directory profile, hosted execution remains unrun; use the documented directory profile rather than crediting a dedicated fixture. |
| `TestRealFourGiBTransferResumeAndReplacement`, full-maintenance and cache-scaling tests | In-scope, each skipped without its distinct explicit profile variable. Prior local Linux/arm64 samples exist for these three, but hosted execution and repeated resource matrix remain unverified. |
| `TestRepositoryUsesVerifiedVolumeAndRejectsSymlinkedDatabaseIntegration`, `TestMountedVolumeEnrollmentIntegration`, dedicated publisher pipeline/full-intent test | Exact dedicated real-root-mount cases are excluded; do not count skip as execution. The 22,102-intent publisher workload has no directory equivalent and remains an unverified distinct resource workload. |
| Optional directory group-access, foreign-lock-owner, persistent publisher prepare/replay/reader, and non-root maintenance fixtures | Profile-specific variables, root supervision, UID/GID or persistent-volume phases are absent from the default hosted job. The nine round-13 non-root directory runtime cases and individual prior local samples cover only their named assertions, not every optional fixture. |
| `TestStep12LockHelper`, `TestDirectoryServeChildProcess`, `TestDirectoryStatusChildProcess`, runtime replay helpers and other helper-process declarations | Parent-only by design where documented in the inventory; direct selection does not constitute standalone evidence and helpers must not be counted as separate leaves. |
| `storage-modes` embedded final dedicated stage-4.6 smoke | This is a duplicate-run candidate against standalone stage-4.6 and is excluded as a dedicated exact-root-mount case. Its directory production image, interrupted transfer and recreation assertions are distinct and remain in scope; only local pass is recorded. |

The only fresh hosted passes from run 47630540001 remain the default Linux/arm64
race suite and `step12-primitives.sh` (including separate volume and native
host-bind profiles/readers and successful scoped cleanup). Stage-4.4, hosted
storage-modes, hosted in-scope directory stage-5.3, the remaining opt-in
resource profiles and directory privilege fixtures were not run. This table
does not treat any skip or policy exclusion as a pass. Full clause ownership,
all runtime subtest/helper and Compose assertion assignments, final selectors,
and exact skip reconciliation remain requirements for 1.1.

Concrete remaining 1.1 work: complete a one-row-per-requirement-clause and
scenario/assertion map for all current requirements (including the operational
paragraphs and every STO/CAP/REC/DATA/DEL/RES/CFG/OBS clause); audit every Go
subtest/helper, shell/Compose readiness/assertion, manual command and fixture
against one final leaf; run all feasible in-scope unexecuted profiles; gather
repeated cold/warm and per-profile CPU/RSS/cgroup-memory/disk/duration evidence;
and evaluate the complete planned runner workload against the selected
`ubuntu-24.04-arm` budget. Preserve dedicated exact-root-mount exclusions and
their unverified distinct evidence needs. No gate is waived.

### Round-27 remaining clause crosswalk and shell/fixture ownership

This batch connects requirement clauses not called out individually in the
round-26 table to the narrower source-reviewed cases already catalogued in
rounds 5–15. These are requirement-to-implementation-to-scenario/test
crosswalks; named parent declarations own their nested cases, and final suite
leaf ownership is still pending 1.2. A row does not claim more than the named
assertion or its environment proves.

| Requirement / claim | Implementation and named scenario/test evidence | Evidence boundary / still missing |
|---|---|---|
| STO1 + CFG1: explicit schema/mode/root, strict configuration, precedence, environment-only configuration, secret-free errors | `internal/config` generation/secret loader; `TestLoadGenerationPrecedenceAndImmutableSnapshot`, `TestLoadGenerationRejectsInvalidConfigurations`, `TestLoadGenerationSupportsEnvironmentOnlyStorageConfiguration`, `TestLoadGenerationEnvironmentCanCompleteAndOverrideStorageSettings`, `TestLoadGenerationRejectsNonDirectoryStorageRoot`, `TestReadSecretFileRejectsBroadPermissionsAndOversize`; CLI separation via `TestRunCLICheckIsReadOnlyAndExplicit`. | Existing config fixtures cover the enumerated values and error classes, not every field's precedence in a one-row-per-field audit. CLI loader behavior is stubbed in `TestRunCLICheckIsReadOnlyAndExplicit`; `README.md` examples are static evidence, not deployment execution. |
| STO2: mode-tagged logical identity, explicit enrollment, idempotence, preservation and replacement detection | `internal/volume` descriptor/enrollment/session logic; `TestDirectoryEnrollmentIsModeBoundDurableAndIdempotent`, `TestDirectoryEnrollmentProbeFailurePreservesEvidenceAndStops`, `TestDirectoryEnrollmentRetriesOnlyEmptyReservedNamespaces`, `TestDirectoryCheckRejectsMissingAndCorruptEnrollmentReadOnly`, `TestDirectorySessionRevokesAfterRootReplacement`; repository identity via `TestDirectoryRepositoryIdentityRoundTripsWithoutMountBinding`. | Temporary-root and synthetic mount identity assertions do not prove physical identity or hidden backing changes. Dedicated exact-root enrollment remains excluded; synthetic mount parser/identity cases do not substitute for it. |
| STO3 + DATA2: one guarded session, no-follow confinement, alias exclusion and distinct-root concurrency | `internal/volume` Linux path/session guards; `TestOpenBeneathRejectsSymlinksAndTraversal`, `TestOpenBeneathDoesNotEscapeDuringSymlinkReplacementRace`, `TestDirectorySessionExcludesAliasesAndAllowsDistinctRoots`; parent-owned `TestStep12DirectoryPrimitives` probes volume and bind substrates. | Unit/temp-root cases and Docker substrate probes cover only observable names/aliases and their tested runtime. No host-global overlap registry, hidden ancestor overlap, hostile administrator or arbitrary-filesystem guarantee is claimed. |
| STO4: non-root/group access, preservation of supplied ancestors and published-only read access | `TestDirectoryEnrollmentWithUnownedRoot`, `TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration`, `TestDirectoryCLIRuntimeCommandsIntegration`; `scripts/step12-primitives.sh`'s separate UID/GID 10001 volume/bind readers check published bytes and deny the private control file. | Group/ACL, non-root, and reader paths require their stated UID/GID and fixture conditions. Root execution is not equivalent. Docker reader checks do not establish arbitrary host ACLs or Pi permissions. |
| STO6 + REC3: revoke a failed storage session, cancel/join work, close before reopen, and expose unavailable/stale status safely | `TestContinuousSessionRecoveryClosesBeforeReopen`, `TestContinuousSessionRecoveryWaitIsCancelable`, `TestContinuousSessionRecoveryCloseFailureBlocksReplacement`, `TestDirectoryRuntimeRecoveryAfterSQLiteCloseFailureIntegration`, `TestDirectoryOfflineStatusDoesNotEnrollOrRepairStateIntegration`; status assertions in `TestFailedStatusRefreshCannotRetainReadySnapshot`. | Most session failures are injected; process/temporary-directory cases do not cover uninterruptible kernel I/O. The close-failure integration case requires Linux plus integration tag and effective non-root DAC; ordinary root container execution does not satisfy its permission fault. |
| CAP1: 4-TiB mixed tree plus 200,000 small files and 4-GiB file at 256 MiB/one CPU | `TestRepositoryPagesAtFullMetadataPopulation`, `TestRealFourGiBTransferResumeAndReplacement`, `TestRepositoryMaintenanceAtFullPopulation`, `TestRepositoryCacheSensitiveScalingAboveOneGiB`, plus the in-scope directory stage-5.3 profile. | These are distinct fixtures: metadata population, individual transfer, maintenance/cache workload, and bounded real-service soak. They are not combined at 4 TiB, 200,000 files, 4 GiB and 256 MiB/one CPU; the full envelope remains unverified. |
| CAP2: bound steady/initial sync, enumeration, audit, rebuild/compaction and recovery without unbounded growth | `TestRepositoryPagesAtFullMetadataPopulation`, `TestRepositoryMaintenanceAtFullPopulation`, `TestRepositoryCacheSensitiveScalingAboveOneGiB`, `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` (directory profile). | Local profile samples cover specific synthetic repository workloads; the stage-5.3 directory case bounds one mixed workload. No complete initial-sync/full-audit/rebuild workload at the full envelope has been run. |
| CAP3: 64-bit size accounting and aggregate staging/recovery headroom | `TestAggregateReservationsAndRecoveryFloors`, `TestByteReservationsCoverTwoAndFourGiBBoundaries`, `TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries`, `TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries`; `TestRealFourGiBTransferResumeAndReplacement`. | Fake capacity reservations and injected ENOSPC/EDQUOT/inode errors do not provide exclusive disk reservation or a full live-mirror-plus-inflight disk measurement. |
| CAP4: report environment, workload, concurrency, duration and resource peaks for each profile | `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` emits bounded per-profile status/resource samples; the state maintenance/cache profiles report their own timing, heap/cgroup values; round-25 hosted Actions log gives one full-default-suite duration and RSS sample. | The current data are heterogeneous, sparse and non-repeated. No full cold/warm matrix, per-profile disk peak, full CPU/RSS/cgroup/disk report, variance, or full planned-suite runner fit is established. |
| REC3 + DATA4: cancellation, verified checkpoint, range/version validation and healthy slow response | `TestCancellationCheckpointsVerifiedPrefixAndAllowsRestart`, `TestHealthySlowResponseCanOutlastPerReadIdleTimeout`, `TestInvalidResumeRangesDiscardCheckpointWithoutPublishing`, `TestIgnoredRangeRestartsWithoutMixingVersions`; real-image interruption in `storage-modes` is a distinct end-to-end assertion. | Test-local stores and loopback service are not physical durable media. The image fixture interrupts a 16-MiB transfer and does not replace the in-scope 4-GiB stress test or hours-long transfer evidence. |
| DATA1/3/5: preserve ownership and last-complete content across publication/audit boundaries | `TestPublisherPreservesUnknownDestinationAndStagedBytes`, `TestReplayFinishesPublicationAfterBarrierAndStateFailures`, `TestCrashReplayDropsUnsyncedNamespaceChanges`, `TestLocalScrubDetectsSameSizeCorruptionAndQueuesNormalWork`, `TestRemoteAuditDetectsBytesChangedUnderUnchangedMetadata`. | Simulated crash and injected barriers are not power-loss/flush-honesty evidence. Audit cases use test-local or fake source state; they establish queue/detection behavior, not complete independent production audit repair. |
| RES1/3/5: accepted path semantics, bounded queues/worker/cache behavior, memory-derived defaults | `TestListToRejectsIncompleteOrAmbiguousObservations`, `TestWideAndDeepTreeUsesFixedWorkerConcurrency`, `TestReservationsAreBoundedAndReleaseOnceUnderConcurrency`, `TestLoadGenerationProfiles`, `TestRepositoryCacheSensitiveScalingAboveOneGiB`; Linux directory/step12 probes exercise only named filesystem primitives. | A parser, planner or synthetic cache test is not an arbitrary-filesystem compatibility or full service memory-envelope measurement. Complete boundedness per profile and device semantics remain open. |
| CFG2/3/4: secure continuous-service defaults, identity-preserving credential rotation, restartable state migration | `TestDAVCredentialSourceRefreshesPerRequest`, `TestReadSecretFileReloadsPrivateAtomicReplacement`, `TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff`; repository migration/recovery cases `TestInterruptedMigrationRetainsOldGenerationAndRecovers`, `TestRepositoryMigrationPublishesValidatedGenerationAndCompacts`, `TestRepositoryRejectsDowngradedNonemptySchemaWithoutRewriting`. | Callback rotation does not prove the running service's file-watcher/auth path. Migration tests use temporary test storage; rollback is documented in README and does not imply conversion from the removed PoC or a production repair command. |
| OBS2–4: bounded aggregation, redaction-before-truncation, nonblocking sink, finite debug and host-log boundary | `TestBoundedLoggerBudgetsHighCardinalityAndMultiDayFailures`, `TestLoggerRedactsBeforeMessageCapAndBoundsDebugCapture`, `TestLoggerNeverWaitsForBlockedOrBrokenSink`, `TestLoggerRecoveryUsesReservedBudgetAndFiniteEventFields`; deployment sink/retention guidance is in README's supervisor section. | Multi-day behavior is simulated; local buffers do not measure supervisor/journald retention, actual emitted host bytes, or a production bounded-outage run. Those host limits are explicitly deployment-side. |

#### Shell, Compose, workflow, fixture and manual-claim ledger

The table records observed assertions in the current scripts and checked-in
fixtures. Shared helpers are owned by the profile invoking them; fixture-upload
commands are setup, not independent product acceptance cases. No proposed
`test-*` leaf exists yet, so these ownership labels are evidence classes rather
than final executable suite membership.

| Input/profile and owner | Concrete assertions / fixture contract | Requirement and disposition |
|---|---|---|
| `docker-compose.yml`; common `prepare_stack` in `scripts/integration.sh` | Pins Nextcloud/MariaDB/Redis/Caddy/Toxiproxy images; binds HTTP and proxy API ports to loopback; db/redis and Nextcloud health checks gate dependencies. `wait_for_proxy_api` and `wait_for_nextcloud` are bounded retry loops; `ensure_fault_proxy` checks or creates named HTTP/TLS routes. | Real-service fixture readiness and isolation (REC1/2, CFG2). Readiness helper tests are currently script execution, not separate unit assertions; downloaded images/upstream services remain external dependencies. |
| `.integration.env`, `ensure_env`, stage preflight and cleanup functions | Generates random DB/admin passwords under umask 077 and chmod 0600; never reads production `.env`; stage commands refuse existing project/env/resources; created-only cleanup removes stack volumes, env, generated artifacts, and profile-specific image/volumes. | Fixture secrecy/isolation and safe cleanup. A successful script/EXIT trap proves its scoped cleanup path; only separate residue queries prove absent resources. `up`/`fixtures` are manual setup commands, not acceptance passes. |
| `stage-4.4` profile, `install_notify_push_app`, `fixture_upload` | Enables pinned Notify Push, checks setup output/capability endpoint, then exact `TestNextcloudStage44` runs against Nextcloud/Toxiproxy. `polling.txt`, `push.txt` and `restart.txt` contain distinct polling, notification, and stopped-service/restart scenario payloads; `fixture_upload` allows only those phase names and accepts MKCOL 201/405 before upload. | REC1/2/4/5, DEL1 and RES7 real-service assertions. Round 27 actually ran `./scripts/integration.sh stage-4.4` locally; see verification below. The helper's restart fixture is not proof of a separate host/systemd process-manager deployment. |
| `stage-4.6`, `stage-5.1`, `stage-5.2` and dedicated `storage-modes` tail | Scripts supply exact dedicated tmpfs roots; stage-4.6 checks Nextcloud TLS readiness/CA and candidate cutover; stage-5.1 exercises independent audit; stage-5.2 reclamation/deletion-disabled preservation. `storage-modes` separately checks image non-root/security/mount settings, directory sync/update/status, durable partial checkpoint, forced stop, container recreation/resume and checksum; final embedded stage-4.6 dedicated smoke is a duplicate candidate. | Dedicated exact-root acceptance cases are excluded, not passed. In-scope directory image/recreation evidence is separate; existing local pass is recorded in rounds 18/26. Standalone 4.6/5.1/5.2 are unrun and their remaining distinct claims are not inferred from the embedded smoke. |
| `stage-5.3` shell profile harness | Builds one test binary, runs dedicated 256-MiB capped, 1-GiB uncapped and 2-GiB capped profiles, then non-root directory 256-MiB capped. Each has one CPU and equal hard memory/swap limits; directory profile uses a disposable owned volume. | Dedicated profiles are excluded; directory profile is in scope and passed locally in round 17. These settings make four distinct evidence profiles; local results do not establish hosted fit or full CAP1. |
| `scripts/step12-primitives.sh` | Allocates unique labeled volume(s) and a unique host bind; runs parent selector as UID/GID 10000, dropped caps/no-new-privileges, create then reopen on each substrate; mounts a nested volume to test no-cross-mount access; verifies a same-root alias and distinct root; runs separate UID/GID 10001 read-only readers for published bytes/private control denial; cleanup removes labeled volumes and only the unique bind fixture. Docker Desktop socket chmod fallback is conditional on reported Docker OS. | STO3–5, DATA2–3, STO4 reader boundary. Corrected script passed hosted in round 25; round-22 pre-fix hosted bind failure and local Desktop fallback remain historical. No device/power-loss claim. |
| `.github/workflows/tests.yml` | Push-to-`init` only, no PR event, repository guard, native `ubuntu-24.04-arm`, pinned Go archive+checksum, environment record, uncached full default race suite then step12 script. Timeout is 30 minutes. | This is the 1.1 measurement workflow, not the planned PR test suite. Hosted run 47630540001 completed race+step12 in 5:46 at 957,500 KiB max RSS on corrected SHA; this does not establish full planned suite, profile matrix, 14-GB disk fit or repeated variance. |
| README supervisor/storage examples and docs-only manual evidence | Dedicated and directory mount/permission recipes, read-only reader mapping, systemd ordering/restart/grace/log-retention settings; the document explicitly states boot/systemd and host retention are not exercised. `.env.example` provides config variable names. | CFG1–5, STO4/6, OBS4. Static review is not actual Raspberry Pi boot/service-manager or host journal retention evidence. |

#### Round-27 stage-4.4 execution

`./scripts/integration.sh stage-4.4` passed against the disposable local
Nextcloud/Notify Push/Toxiproxy stack on Mac M4 Pro Docker Desktop Linux/arm64
(`aarch64`). `TestNextcloudStage44` passed in 7.206 seconds; the log shows push
authentication, a transient disconnect, reconnect and re-authentication. This is
actual local real-service evidence for the claims enumerated above, not a hosted
runner measurement. No `--cpus`/`--memory` quota, whole-profile wall time, RSS,
cgroup peak or disk peak was captured. The script's cleanup trap completed with
exit 0; a post-run query found no project containers/volumes and neither
`.integration.env` nor `.integration` remained. This independent residue check
supports fixture cleanup, but the profile's resource fit and real provider/DNS/
TLS/long-duration behavior remain unmeasured.

### Round-28 operational-clause and nested-assertion reconciliation

This adds a more explicit crosswalk for the operational requirements in
`docs/requirements.md` §Operational requirements, and records exact nested
assertion ownership for representative table-driven and subtest cases. The
named test declaration remains the unit of selector ownership: nested cases are
evidence distinctions inside that parent, not independent Go declarations or
additional suite invocations.

| Operational claim | Implementation and named scenario/assertion | Evidence boundary / remaining limitation |
|---|---|---|
| Maintenance-free recovery after service/container/network/server interruptions; safely resume when a dependency returns | Scheduler/runtime retry and polling: `TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff`, `TestSchedulerPollingContinuesWhenPushBecomesReady`, `TestSchedulerRequiredDisconnectKeepsPollingEnabled`; real Notify Push/proxy reconnect: `TestNextcloudStage44`; bounded mixed outage: `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` directory profile. | The first two groups are deterministic; stage-4.4 was run locally in round 27. The directory stage-5.3 profile has one local Linux/arm64 run. None proves actual device/power-loss recovery, DNS/TLS outage, a long outage, or hosted full-suite fit. |
| Bound and cancel transient retries, respect server guidance, avoid hot loops, reconcile lost notifications | `TestRetryPolicyBackoffAndServerFloor`, `TestParseRetryAfterBothHTTPForms`, `TestDAVRequestReturnsRetryAfterWithoutNestedRetries`, `TestSchedulerRunsBoundedDependencyProbeIndependentOfSyncPasses`, `TestSchedulerOffAndHealthyPushBothPoll`, plus stage-4.4's missed-push/poll assertions. | Synthetic clocks and HTTP fixtures prove their local contracts; stage-4.4 gives a real service/proxy boundary. Internet/DNS failure, production polling interval and sustained outage traffic are not measured. |
| Unsafe continuation exits nonzero with actionable secret-free failure; permanent faults retain data and do not report healthy | `TestRunCLIUnexpectedOutputFailureUsesExitOne`, `TestStorageSessionFailureClassification`, `TestContinuousSessionRecoveryCloseFailureBlocksReplacement`, `TestDAVAuthenticationDoesNotExposePasswordSourceError`, `TestDAVTransportErrorOmitsURLCredentials`, `TestFailedStatusRefreshCannotRetainReadySnapshot`. | CLI/runtime fakes and injected close/auth failures cover named branches; no test proves supervisor policy or every persistent-failure message end-to-end. Missing mount/device and invalid-credential operator workflows remain deployment evidence. |
| Do not publish partial/unverified content or advance durable work after a failed write; preserve the last complete/unowned file | `TestCancellationCheckpointsVerifiedPrefixAndAllowsRestart`, `TestPublisherPreservesUnknownDestinationAndStagedBytes`, `TestPublisherPropagatesCloseAndRetirementFailures`, `TestReplayFinishesPublicationAfterBarrierAndStateFailures`, and `TestCrashReplayDropsUnsyncedNamespaceChanges`. | Test-local stores and injected barriers establish deterministic crash/replay boundaries, not physical power-loss or dishonest flush behavior. The stage-4.4 listing-restart result is a separate network/service boundary. |
| Make capacity, inode, read-only and disconnected-storage faults explicit and recover without losing safe progress | `TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries`, `TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries`, `TestMigrationReserveAndFilesystemFailuresKeepOldGeneration`, `TestDirectoryRuntimeRecoveryAfterSQLiteCloseFailureIntegration`; `TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration`. | Several faults are injected; the Linux fixture is a guarded non-root directory case. Actual EDQUOT, full-device inode exhaustion, uninterruptible I/O and every persistence-phase failure are not established. |
| Bound queues, concurrency, buffers, retries and remote responses; stream large content and scale with available resources | `TestWideAndDeepTreeUsesFixedWorkerConcurrency`, `TestListToBoundsWideAndDeepResponses`, `TestListToBoundsFieldsAndResponseBytes`, `TestReservationsAreBoundedAndReleaseOnceUnderConcurrency`, `TestRealFourGiBTransferResumeAndReplacement`, `TestRepositoryCacheSensitiveScalingAboveOneGiB`, and directory stage-5.3 resource samples. | These assertions/profile workloads are distinct; the 4-GiB and cache profiles do not prove the combined 4-TiB/200,000-file/4-GiB workload at 256 MiB/one CPU. Host CPU/disk and full-run RSS/resource fit remain unmeasured. |
| Use `linux/arm64`, safe defaults, authenticated connections, least privilege, persistent data and bounded diagnostics | Production-image `storage-modes` script assertions; `TestDirectoryCLIRuntimeCommandsIntegration`; `TestStep12DirectoryPrimitives` plus separate read-only readers; `TestLoggerRedactsBeforeMessageCapAndBoundsDebugCapture`, `TestBoundedLoggerBudgetsHighCardinalityAndMultiDayFailures`. | Local storage-modes/step12 results are recorded above; the step12 hosted run covers native Linux only. Static deployment text and container tests do not prove Pi boot, host ACLs, host journal retention or target-device behavior. |
| Make health/progress understandable without debug logs; distinguish process liveness from mirror currency | `TestStatusIsLocalBoundedAndDoesNotInventFutureCoverage`, `TestMonitorDistinguishesUsefulProgressExternalWaitsAndStalls`, `TestUnavailableOrDegradedReadinessCannotClaimCurrentCoverage`, `TestDirectoryStatusLiveAndOfflineInspectionIntegration`. | Local status and temporary-directory integration assertions do not exercise an external monitor, production supervisor, or every host status-consumer lifecycle. |

#### Nested assertion ownership sampled against source

These names were checked against the current test source. The exhaustive
declaration ledger remains exact at the 286 top-level declaration level; this
table narrows several nested dimensions so a later selector design cannot
mistake them for independent top-level tests.

| Parent selector | Nested scenario(s) and assertion distinction | Clauses / ownership consequence |
|---|---|---|
| `internal/dav/TestListToRejectsIncompleteOrAmbiguousObservations` | `truncated XML`, `required property failed`, `required property missing`, `foreign origin`, `outside root`, `wrong depth`, `encoded separator`, `traversal`, `duplicate path`, `href alias`, `case collision`, `unicode normalization collision` must reject; `optional property failure` must be accepted. | DEL1 / STO3: invalid observations cannot become a complete listing; the optional checksum gap is intentionally not equivalent to a required-property failure. All 13 subtests belong to this parent selector. |
| `internal/dav/TestListToBoundsWideAndDeepResponses`; `TestListToBoundsFieldsAndResponseBytes` | `wide` rejects entry-count overflow without visiting beyond the bound; `deep` rejects excessive XML nesting; `field` rejects an oversized field; `response bytes` rejects a body over the byte limit. | RES3: count, depth, field and total response-byte limits are distinct assertions under two parent selectors, not four top-level suite members. |
| `internal/state/TestRepositoryPropagatesWriteAndFileCloseErrors` | `write` and `sync` injection must preserve error identity and leave no committed row; `close` injection must propagate the close error. | DATA3 / STO5: transaction and resource-close failure boundaries differ; `write`, `sync`, `close` remain children of one selector. |
| `internal/state/TestMigrationReserveAndFilesystemFailuresKeepOldGeneration` | `reserve-bytes`, `reserve-inodes`, `enospc-write`, `readonly-sync`, `pointer-rename` each fail migration and reopen the old generation after fault removal. | DATA6 / RES2: byte reserve, inode reserve, ENOSPC, EROFS and generation-pointer publication are distinct injected failures under one parent selector. |

#### Round-28 local Linux/arm64 resource-profile repeats

Two feasible in-scope opt-in profiles were rerun with uncached test bodies in
separate Docker containers on Mac M4 Pro Docker Desktop Linux/arm64 (`aarch64`),
Go 1.27 image, `--cpus=4 --memory=8g`. Each container reported
`cpu.max=400000 100000`, `memory.max=8589934592`; the reported memory peak is
cgroup peak and the `time` wall duration includes container startup and any
module download. These are repeated local samples, not GitHub-hosted runner,
target-device or full CAP-envelope evidence.

| In-scope profile and exact selection | Round-28 result | Boundary / still open |
|---|---|---|
| `NCSYNC_TEST_CACHE_SCALING=1 go test -count=1 -run '^TestRepositoryCacheSensitiveScalingAboveOneGiB$' -v ./internal/state` | Passed: 200,000 entries / 600,000 accesses; cache16 misses 597,328, hits 2,402,672, used 17,251,827 bytes, 6.021s; cache32 misses 270,515, hits 2,729,485, used 34,503,155 bytes, 5.912s; heap alloc 34,953,776 bytes; test 17.014s, command wall 31.26s, cgroup peak 1,468,577,344 bytes, zero memory events. | A second local sample complements round 16; no disk peak, actual hosted profile, cold/warm variance series or combined envelope. |
| `NCSYNC_TEST_FULL_MAINTENANCE=1 go test -count=1 -run '^TestRepositoryMaintenanceAtFullPopulation$' -v ./internal/state` | Passed: 200,000 entries / 22,102 intents; open 6.1ms, keyset iteration 149.9ms, migration 1.588s, replay pages 237.7ms, compaction 27.0ms/2,066 pages, rebuild 4.002s, heap alloc 2,155,432 bytes, generation 30,105,600 bytes; test 43.147s, command wall 57.06s, cgroup peak 1,460,150,272 bytes, zero memory events. | A second local sample complements round 16; does not establish hosted-runner or disk-peak fit, full maintenance at 256 MiB/one CPU, or the combined workload. |

The first cache-profile invocation in this round mistakenly set the opt-in
variable on the host rather than passing it through `docker run`; the selected
test skipped and no profile result was credited from that attempt. The corrected
container invocation explicitly passed `-e NCSYNC_TEST_CACHE_SCALING=1` and
executed the profile above. The 1.1 gate requires every unexecuted profile to be
identified with its actual disposition; it does not convert an unexecuted or
skipped profile into a pass, nor does its reporting requirement by itself mean
every listed profile must be executed. Feasible representative profile runs
provide measurement evidence; remaining unrun profiles and their blockers stay
explicit below.

#### Round-28 exact remaining evidence and runner blockers

Still unrun/not established: standalone dedicated-root stages 4.6/5.1/5.2 and
the dedicated publisher/mounted-volume cases are excluded by the approved
real-root-mount scope rule (not passed); the hosted stage-4.4 profile, hosted
`storage-modes`, hosted directory stage-5.3 profile, and remaining optional
directory privilege fixtures have no completed hosted run; the 4-GiB transfer
has a local sample but no round-28 repeat or hosted sample; the publisher
full-intent profile has no in-scope directory variant and remains without
execution evidence. Actual Pi boot, power-loss/flush honesty, sustained
multi-day operation, independent backup/provider-truth, and the 4-TiB combined
envelope remain external or unverified evidence, not profile passes.

The selected `ubuntu-24.04-arm` runner has only one completed partial hosted
baseline: the default race suite plus step12 in round 25, 5:46 and 957,500 KiB
maximum RSS. No full planned leaf runner exists in this tree, so there is no
complete-workflow duration, total 14-GB disk peak, repeated cold/warm hosted
variance or end-to-end runner-resource fit to measure. The proposed test leaves
are not implemented; this is not a reason to mark their expected workloads
passed or to omit any profile. Before 1.1 can pass, the remaining profile
matrix/dispositions and clause/assertion reconciliation must be reviewed
against the current tree and the feasible complete-runner resource evaluation
must be recorded or blocked on a concrete unavailable prerequisite.

### Round-29 nested assertion and selected-runner feasibility assessment

This batch records additional exact nested ownership after reviewing the source.
As above, each Go declaration is one parent selector; subtests and table rows
are not separate suite leaves. These rows narrow the behavior that can be
credited and the profile disposition, not a claim that every assertion has run
on every platform.

| Parent selector | Nested assertion distinctions verified in source | Clause / selector disposition |
|---|---|---|
| `internal/publisher/TestReplayFinishesPublicationAfterBarrierAndStateFailures` | Nine injected boundaries: rename; destination-directory sync; staging-directory sync after move; mode metadata; time metadata; published-file sync; retirement-state transaction; completion transaction; intent-removal transaction. Each requires the initial operation to fail and block unsafe publication, then replay to publish the complete bytes, clear intent/checkpoint state, and succeed idempotently on a second replay. | DATA3: distinct durability/state-publication failure points are owned by this one selector. Fake storage/repository barriers simulate failures; this is not power-loss or flush-honesty evidence. |
| `internal/publisher/TestPublisherTypeChangesAndOwnedDeletion` | `file to directory to file`; `directory deletion refuses descendants` (preserve child and do not create intent); `owned file deletion` (remove only after confirmed candidate and clear ownership/intent); `directory retirement unlink is replayable`. | DATA3 / DEL2: type replacement, descendant safety, owned deletion, and replay are separate assertions under one parent, not four top-level tests. Test-local storage does not prove provider truth. |
| `internal/publisher/TestPublisherPropagatesCloseAndRetirementFailures` | `staging close` must return the close error before intent or destination mutation; `retirement unlink` must preserve retirement state after failure and complete on replay. | DATA3 / STO5: close and unlink are distinct fault boundaries owned by one selector. Injected filesystem errors only. |
| `internal/push/TestDiscoverClassifiesResponses` | Ten response cases distinguish HTTP auth (401/403), transient HTTP 503, malformed JSON, missing OCS metadata, OCS auth status codes (401/997), transient OCS 500, missing capability and missing endpoint by their respective `errors.Is` classifications. | REC1/2, CFG2: response/error classification only; synthetic HTTP server, not live credential or outage recovery. |
| `internal/push/TestDiscoverRejectsInvalidAndDowngradedEndpoints`; `TestDiscoverDoesNotForwardCredentialsAcrossRedirect` | Reject unsupported scheme, relative URL, endpoint userinfo, fragment and invalid host; separately reject HTTPS-to-WS downgrade. Cross-origin redirect must not forward Authorization while the initial request receives the configured credentials. | CFG2 / OBS3: endpoint transport safety and credential-boundary assertions; local HTTP fixtures, not production trust-root deployment. |
| `internal/push/TestDiscoverBoundsResponseAndRequestTime` | `response size` rejects a body above the configured byte limit; `request timeout` maps a timed-out request to transient failure. | RES3 / REC2: response and request-time bounds are separate children owned by one selector. This does not measure service resource ceilings. |

#### Selected `ubuntu-24.04-arm` feasibility: what the evidence supports

The selected budget remains 4 CPUs, 16 GB RAM, 14 GB SSD, with a 5–10 minute
target and 10-minute maximum. The strongest matching evidence is the one
completed native hosted job on corrected SHA `22a4837`: default uncached Linux/
arm64 `go test -count=1 -race -v ./...` took 4:49.49 and step12 took 50.35s;
the whole job took about 5:46 and max RSS was 957,500 KiB. Thus that *partial
measurement workflow* fit the selected duration target once. It says nothing
about repeat variance, disk peak, or the full intended workload.

For a rough serial-addition screen only, five distinct in-scope test-body
durations measured locally on Linux/arm64 are available: cache scaling 17.014s,
full maintenance 43.147s, 4-GiB transfer 12.775s, the stage-5.3 directory
profile 31.33s, and stage-4.4's selected test 7.206s. Their arithmetic sum is
111.472s; adding it to the hosted 5:46 baseline yields about 7:37.5, leaving
about 2:22.5 before the 10-minute ceiling. This is **not an estimated workflow
time or a feasibility pass**: those durations came from different local Docker
profile runs, the stage-4.4 number is test time rather than service setup, and
the sum omits image/service startup, compile and download costs, cold/warm
variance, and profiles with no comparable measurement. The default 200,000
metadata paging case and step12 are already in the hosted baseline and must not
be double-counted. The available numbers show that some measured test bodies
are modest; they do not bound the complete job.

| Resource / feasibility question | Evidence available | Conclusion / uncertainty |
|---|---|---|
| Duration of the selected partial hosted workload | One complete workflow run: 5:46, including setup, default race suite and step12; default race 4:49.49, step12 50.35s. | Demonstrated once within target. No repeated hosted run or variance distribution. |
| Added opt-in/profile body cost | Local samples as stated above; cache and maintenance each have two samples, other listed body times are single samples. | Useful screening data only; unlike hardware, workloads and phases prevent additive prediction. |
| Peak memory | Hosted partial job max RSS 957,500 KiB; local stress profiles cgroup peaks around 1.36–3.94 GiB; local directory stage-5.3 peak 34,570,240 bytes under its 256-MiB cgroup. | No peak for the full intended runner workload; local cgroup figures are not host-runner measurements. |
| Disk capacity/peak | Hosted runner environment log observed 106 GiB available on a 145-GiB root filesystem at job start; selected planning budget is 14 GB SSD. No workflow disk high-water mark was recorded. | Cannot reconcile budget to actual job disk consumption or establish full-workflow fit. Initial available space is not a peak measurement or a resource guarantee. |
| Whole intended workflow | `.github/workflows/tests.yml` is explicitly only the 1.1 baseline and runs default race plus step12. Planned test leaves are not implemented; several real-service and image profiles have no hosted execution. | No workload exists to measure end-to-end. Do not assert fit or fail solely from a modeled sum. A full native run, disk tracking and repeated duration/resource observations are still needed. |

#### Current profile disposition (round 29)

| Distinct profile / claim | Current evidence and disposition |
|---|---|
| Default Linux/arm64 uncached race suite | One hosted pass in 4:49.49; stage-4.4, resource opt-ins and optional fixtures skipped in that run. Not a complete intended selection. |
| Step12 volume and native host-bind create/reopen, separate readers | One hosted native Linux pass; cleanup trap exited 0, but no independent hosted residue enumeration. Local repeats also exist. |
| Stage-4.4 real service | One local disposable Nextcloud/Toxiproxy pass (7.206s selected test); hosted execution not performed. |
| `storage-modes` directory production image/recreation | Local pass recorded in round 18; no hosted pass or comparable hosted duration/disk sample. Its embedded dedicated stage-4.6 smoke is a duplicate candidate and excluded from required dedicated evidence. |
| Stage-5.3 directory 256-MiB/one-CPU/capped non-root profile | One local Linux/arm64 pass (31.33s test); hosted execution not performed. Dedicated 256-MiB/1-CPU, 1-GiB/1-CPU and 2-GiB/1-CPU exact-root profiles are excluded, not passed. |
| Default full-metadata paging (200,000 entries) | Runs in the ordinary non-short selection; local uncached sample and hosted default-suite execution exist. No isolated hosted peak/disk profile or repeated hosted variance. |
| Cache scaling and full maintenance | Each has two local Linux/arm64 samples (rounds 16 and 28); neither has a hosted profile run, disk peak or 256-MiB/one-CPU evidence. |
| 4-GiB transfer resume/replacement | One local Linux/arm64 sample (round 15); no round-29 repeat or hosted sample, and no disk peak. |
| Publisher full-intent population (22,102 intents) | Its current test requires the excluded dedicated exact-root-mount fixture; no directory variant exists. No in-scope execution evidence; retain the distinct resource need as unresolved rather than crediting state maintenance. |
| Optional directory group/foreign-lock/persistent publisher/reader and root-supervised non-root fixtures | Some named cases passed in earlier focused local runs; not every optional fixture has a fresh hosted execution with required identity, capabilities and persistence. Per-case skip/fixture requirements remain controlling. |
| Standalone stages 4.6/5.1/5.2 and dedicated mounted-volume cases | Excluded where they require dedicated real-root mounts; exclusion is not a pass. Their in-scope directory/mode-independent claims need separate evidence, not equivalence by assumption. |
| Physical Pi boot, power-loss/flush honesty, long-duration outage, provider-truth and independent backup | External/manual or fundamentally outside the available fixture; unverified, not executable runner profiles and not credited as passes. |

The evidence supports a limited statement: the current baseline job fits once,
and a crude local-body sum for several additional profiles does not by itself
exceed the duration ceiling. It does **not** support that the selected runner can
run the complete required profile set within 10 minutes or 14 GB. That question
remains uncertain because the complete selector/workflow is not implemented,
unmeasured setup phases and profiles are material, and no disk peak or repeat
hosted matrix exists. No profile, clause or gate is waived.

### Round-30 operational-clause and profile reconciliation

This final authorized batch compares the operational requirements in
`docs/requirements.md` §Operational requirements with named assertions and the
actual profile evidence above. It closes a traceability gap in the earlier
family-level crosswalk, but does not imply the whole requirement set is now a
complete acceptance matrix. A named declaration owns its nested children; shell
predicates remain owned by their script/profile.

| Operational requirement paragraph | Source-checked implementation and named evidence | Exact remaining boundary |
|---|---|---|
| Maintenance-free recovery after service, device, container, power, disk, network, DNS and server interruptions; operator action only for unsafe state | Scheduler/runtime recovery in `cmd/ncsync`; `TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff`, `TestSchedulerPollingContinuesWhenPushBecomesReady`, `TestSchedulerRequiredDisconnectKeepsPollingEnabled`; local real-service `TestNextcloudStage44`; directory stage-5.3 outage profile; `storage-modes` container recreation/resume. | Named unit/service fixtures cover only their injected or disposable boundaries. Physical device/power interruption, DNS/TLS restoration and long outage are not established; hosted stage-4.4/storage-modes/stage-5.3 runs are absent. |
| Recover transient DNS/connection/stall/overload/rate-limit conditions with bounded cancellable backoff and missed-notification reconciliation | `TestRetryPolicyBackoffAndServerFloor`, `TestParseRetryAfterBothHTTPForms`, `TestDAVRequestReturnsRetryAfterWithoutNestedRetries`, `TestSchedulerRunsBoundedDependencyProbeIndependentOfSyncPasses`, `TestHealthySlowResponseCanOutlastPerReadIdleTimeout`, `TestSchedulerOffAndHealthyPushBothPoll`; stage-4.4 checks push loss/reconnect and polling. | Synthetic retry clocks and local HTTP are not live Internet/DNS/TLS or sustained-outage evidence. Five-minute production probe timing is not measured. The service profile passed locally once, not hosted. |
| Unsafe continuation exits nonzero with actionable secret-free failure; permanent faults preserve data, report unhealthy state and retry safely after correction | `TestRunCLIUnexpectedOutputFailureUsesExitOne`, `TestStorageSessionFailureClassification`, `TestContinuousSessionRecoveryCloseFailureBlocksReplacement`, `TestDAVAuthenticationDoesNotExposePasswordSourceError`, `TestDAVTransportErrorOmitsURLCredentials`, `TestFailedStatusRefreshCannotRetainReadySnapshot`; README documents the supervisor recipe. | Fakes/injected faults do not prove every supervisor path, credential/permission operator workflow or persistent diagnostic end-to-end. Systemd installation/boot/restart is expressly not exercised. |
| Never publish incomplete/unverified content or advance durable work past failure; preserve last complete file and confine publication/deletion | `TestCancellationCheckpointsVerifiedPrefixAndAllowsRestart`, `TestPublisherPreservesUnknownDestinationAndStagedBytes`, `TestPublisherPropagatesCloseAndRetirementFailures`, `TestReplayFinishesPublicationAfterBarrierAndStateFailures`, `TestCrashReplayDropsUnsyncedNamespaceChanges`; `storage-modes` checks interrupted 16-MiB transfer, durable partial state, recreation/resume and checksum. | Injected sync-loss is not physical power loss/flush honesty. The image transfer does not replace the distinct 4-GiB profile or full-tree snapshot semantics. Dedicated exact-root mount tests are excluded; directory and synthetic assertions remain in scope. |
| Make capacity/inode/read-only/disconnected-storage faults explicit and recover without corrupting data or losing safe progress | `TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries`, `TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries`, `TestMigrationReserveAndFilesystemFailuresKeepOldGeneration`, `TestDirectoryRuntimeRecoveryAfterSQLiteCloseFailureIntegration`, `TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration`; stage-5.2 and directory stage-5.3 have distinct maintenance claims. | Most fault cases are injection. No comprehensive real quota/inode/ENOSPC matrix, uninterruptible-I/O test or complete stage-5.2 hosted/local accepted profile. Disk headroom and full workflow disk peak are unknown. |
| Bound resources and scale without size-proportional buffering, preserving host capacity | `TestWideAndDeepTreeUsesFixedWorkerConcurrency`, DAV listing bounds, `TestReservationsAreBoundedAndReleaseOnceUnderConcurrency`, default 200,000-entry paging, opt-in cache/full-maintenance/4-GiB profiles, and stage-5.3 directory resource samples. | Distinct workloads are not a combined 4-TiB/200,000-file/4-GiB test at 256 MiB/one CPU. Local profile data are sparse and do not prove full CAP envelope, hosted disk fit or repeated hosted variance. |
| Build/use linux/arm64 with safe defaults, authenticated connections, least privilege, persistent storage and bounded diagnostics | `storage-modes` production image and constrained non-root directory assertions; `TestDirectoryCLIRuntimeCommandsIntegration`; step12 primitive and reader assertions; logger redaction/budget tests. | `storage-modes` is local-only; step12 has one hosted pass. Neither proves Pi boot, physical storage, host ACLs, actual journal retention or multi-day behavior. |
| Expose understandable health/progress separately from mirror currency | `TestStatusIsLocalBoundedAndDoesNotInventFutureCoverage`, `TestMonitorDistinguishesUsefulProgressExternalWaitsAndStalls`, `TestUnavailableOrDegradedReadinessCannotClaimCurrentCoverage`, `TestDirectoryStatusLiveAndOfflineInspectionIntegration`; status predicates also appear in `storage-modes`. | Local state and temporary-directory tests do not prove external monitor/supervisor integration or every host consumer lifecycle. Hosted tagged status fixture execution is incomplete. |

The top-level declaration ledger remains exactly 44 tracked files / 286
declarations, but exact leaf assignment and a full nested assertion ledger are
still not delivered. In particular, planned `test-fast`, `test-functional`,
`test-image`, `test-reliability` and `test-integration-other` runner leaves do
not exist, so the current candidate leaf labels are not executable membership
and cannot support disjointness/no-duplicate claims.

#### Profile dispositions reconciled against observed evidence

The rows below replace ambiguous shorthand such as “profile covered” with the
actual environment, execution state and scope. “Not run” is not a pass; policy
exclusion is not a pass; incidental execution of an excluded case is not
acceptance evidence.

| Profile or execution group | Disposition and observed evidence | Required uncertainty / next evidence |
|---|---|---|
| Darwin default suite and Linux/arm64 default uncached race suite | Darwin suite passed in the round-1 baseline. Native `ubuntu-24.04-arm` run 47630540001 passed `go test -count=1 -race -v ./...` once in 4:49.49; maximum RSS 957,500 KiB. | Hosted suite intentionally skipped named service/opt-in/privilege profiles; neither platform result is the complete planned selector set. Repeat hosted variance is absent. |
| Linux/arm64+integration default package bodies | Focused package subsets ran locally over prior rounds; list-only all-package discovery also passed. The list-only command is not body execution. | No complete fresh tagged/privileged body selection has been demonstrated; selected roots/UID/GID/capabilities and skips must be individually satisfied. |
| `./scripts/step12-primitives.sh` volume and host-bind create/reopen and separate reader profiles | Passed locally on Docker Desktop in round 19 and hosted native Linux in run 47630540001. Hosted script/cleanup trap exited successfully; no independent hosted residue listing. Substrate and reader checks are distinct. | No repeated hosted variance, device/power-loss evidence, or independent hosted residue enumeration. Desktop host-share behavior is not inferred from native Linux. |
| `./scripts/integration.sh stage-4.4` | Local disposable Nextcloud/Toxiproxy run passed in round 27; selected test body 7.206s and independent scoped-cleanup inspection passed. | No hosted run or captured full setup/resource/disk profile. Does not establish live DNS/TLS, production five-minute schedule or prolonged outage. |
| `storage-modes` in-scope directory image/recreation profile | Local Linux/arm64 production-image and interrupted-transfer/container-recreation/resume assertions passed in round 18. | No hosted run or comparable resource trace. Its embedded dedicated stage-4.6 smoke was incidental, excluded and not credited. |
| Stage-5.3 in-scope directory 256-MiB/one-CPU/capped non-root profile | Local Linux/arm64 pass in round 17: 31.33s test time, 18.583s recovery and 34,570,240-byte cgroup peak. | No hosted execution or repeat. Simulated audit time and bounded workload do not establish the full CAP envelope. |
| Stage-5.3 dedicated 256-MiB, 1-GiB and 2-GiB exact-root-mount profiles | Excluded by the approved dedicated real-root-mount scope policy, not passed. Some ran incidentally with the local stage-5.3 harness; not credited. | Their mode-specific resource dimensions remain unverified. The in-scope directory profile is not equivalent evidence. |
| Standalone stage-4.6, stage-5.1, stage-5.2 and dedicated mounted-volume/pipeline cases | Exact dedicated real-root-mount scenarios excluded, not passed. Stage-4.6 also ran incidentally in `storage-modes`; that run is not credited. | Preserve each distinct mode-independent/service assertion as an explicit gap unless separate in-scope evidence exists; no standalone accepted service pass is claimed. |
| Default non-short `TestRepositoryPagesAtFullMetadataPopulation` (200,000 entries) | Local Linux/arm64 uncached sample passed in round 6; it was also selected in the hosted default race suite. | No isolated hosted profile/resource or disk peak; this is not the combined CAP1 envelope. `-short` omits it. |
| `NCSYNC_TEST_CACHE_SCALING=1` and `NCSYNC_TEST_FULL_MAINTENANCE=1` | Each passed twice locally on Linux/arm64 (rounds 16 and 28); latest body times 17.014s and 43.147s with cgroup peaks 1,468,577,344 and 1,460,150,272 bytes. | No hosted execution, disk peak, 256-MiB/one-CPU sample or combined envelope. |
| `NCSYNC_LARGE_TRANSFER=1` 4-GiB transfer | Passed once locally on Linux/arm64 in round 15; test time 12.775s and cgroup peak 4,233,895,936 bytes. | No repeat, hosted run or disk peak; test uses loopback and test-local staging, not real Nextcloud/durable target media. |
| Publisher 22,102-intent full-population profile | No execution evidence. Current fixture requires `NCSYNC_TEST_DISPOSABLE=1` plus an exact dedicated volume root; the dedicated real-root-mount profile is excluded and no directory variant exists. | Distinct workload remains without in-scope execution evidence; do not substitute state full-maintenance. Any new eligible profile requires a separately approved design/change, not a 1.1 inventory assumption. |
| Optional directory group-access, foreign-lock, publisher persistent-volume, root-supervised maintenance/capacity and other privilege fixtures | Some named focused cases passed locally in prior rounds; hosted default run skipped those lacking fixture variables or runtime identity. | No claim that every optional fixture passed. Reconcile each exact guard and assertion before later selector implementation; direct helper selectors remain parent-owned. |
| Manual/device/external evidence: Pi boot, power-loss/flush honesty, long-duration operation, provider-truth and independent versioned backup | Not automated or not demonstrated; documented as external/unverified rather than passed. | Keep these evidence boundaries visible; they are not justification to drop feasible automatable profiles. |

### Round-31 storage-clause evidence and ownership reconciliation

This batch makes the STO1–STO6 portion of the current requirement/evidence
crosswalk explicit at clause level. “Candidate” and “unresolved” below are
inventory ownership states, not implemented suite membership or proof of
disjointness. A declaration remains parent to its meaningful nested assertions
and helper processes. The requirement text in `docs/requirements.md` is
authoritative; these rows record what current source and recorded runs support,
not a claim that every assertion/profile has executed.

| Clause and observable scenario | Current implementation and named evidence | Candidate / unresolved ownership and exact evidence disposition |
|---|---|---|
| **STO1 — explicit mode/configuration and safe diagnostics.** Schema 2, mode/root validation, dedicated-only mount identity, precedence/environment-only configuration, and rejection without silently creating/downgrading storage. | `internal/config/{generation.go,secret.go}` and `cmd/ncsync/cli.go`; `TestLoadGenerationRejectsInvalidConfigurations`, `TestLoadGenerationSupportsEnvironmentOnlyStorageConfiguration`, `TestLoadGenerationEnvironmentCanCompleteAndOverrideStorageSettings`, `TestLoadGenerationRejectsNonDirectoryStorageRoot`, `TestLoadGenerationBoundsAndValidatesConfigurationFile`, and `TestRunCLIDirectoryModeUsesCompletedRuntimeContracts`. Existing tests establish selected validation/precedence and CLI behavior; source-family coverage does not itself establish every field/error contract. | Candidate: host `test-fast` or `test-functional` for config/CLI declarations, unresolved between them pending 1.2's selector/cost contract. Exact package selector is `go test -count=1 ./internal/config ./cmd/ncsync` with named selectors available in the ledger. Prior focused Darwin and Linux/arm64 runs of reviewed config/CLI cases passed; the normal hosted default suite is separate. No new profile run this batch. Remaining gap: one-row-per-field/error and all public-example precedence audit, plus deployment-check claim; do not broaden the generic candidate family labels into proof. |
| **STO2 — identity, explicit enrollment, root replacement and restoration boundary.** Dedicated storage binds configured source/account to expected mount identity; directory storage binds logical mode/source and blocks observable missing/replaced roots while retaining the documented hidden-backing limitation. Enrollment is lock-first, idempotent only for matching state, and preserves unrelated/unexplained artifacts. | `internal/volume/volume_linux{,_directory}.go`, `internal/state/repository.go`; named evidence includes `TestDescriptorBindingIncludesRemoteSourceAndMount`, `TestDirectoryEnrollmentIsModeBoundDurableAndIdempotent`, `TestDirectoryEnrollmentRetriesOnlyEmptyReservedNamespaces`, `TestDirectoryCheckRejectsMissingAndCorruptEnrollmentReadOnly`, `TestDirectorySessionRevokesAfterRootReplacement`, `TestDirectorySessionRevokesAfterRootBecomesSymlink`, `TestDirectorySessionDoesNotCreateMissingRootOrFollowRootSymlink`, and `TestDirectoryRepositoryIdentityRoundTripsWithoutMountBinding`. The assertions distinguish synthetic mount parsing, temporary directory identity and repository binding. | Candidate: deterministic host `test-fast`/`test-functional` for synthetic and temporary-root checks; Linux directory recovery/identity fixture candidate `test-reliability` or `test-integration-other` where integration boundary is material (unresolved at leaf granularity). Mounted dedicated enrollment remains excluded when it requires the exact dedicated real-root mount; `TestMountedVolumeEnrollmentIntegration` additionally needs `NCSYNC_TEST_DISPOSABLE=1` and `NCSYNC_TEST_VOLUME_ROOT` and was not run as an accepted profile. Local Linux tagged runs covered focused directory cases; hosted default selection skipped fixture-gated cases. Hidden backing changes, power-loss and physical device identity remain unproved, not exclusions. |
| **STO3 — confinement and single-writer exclusion.** Keep filesystem access below the validated root, reject symlinks/observable root or lock replacement, contend across aliases, and allow distinct allocations; do not claim global detection of hidden overlaps. | `internal/volume/volume_linux{,_directory,_file}.go`; `TestDirectorySessionExcludesAliasesAndAllowsDistinctRoots`, `TestDirectorySessionLockRejectsUnsafeEntries`, `TestDirectorySessionRevokesAfterLockPathReplacement`, `TestFilesystemLockSerializesAliasesByDevice`, and `TestStep12DirectoryPrimitives`. The step12 parent owns child lock helpers; volume create/reopen and Docker Desktop bind create/reopen are separate substrates, with separate reader assertions. | Candidate: deterministic path/lock assertions in host/Linux functional ownership; step12 substrate/reader profiles remain candidate integration ownership, not a final leaf assignment. Local Docker Desktop step12 passed (round 23) and native hosted Linux step12 passed in run 47630540001; native cleanup trap exited 0, without a separate residue listing. These results are distinct by substrate. Hosted default test selection does not execute step12 or all Linux helpers. Host-global overlap detection, hidden nested mounts and hostile administrator changes remain outside the guarantee. |
| **STO4 — ordinary non-root access, ownership, permissions and read-only readers.** Do not mutate unowned root/ancestors; service-private control/state, public mirror intent, only service writes, and readers cannot access private artifacts. | `internal/volume/volume_linux_directory.go` and `volume_linux_status.go`; `TestDirectoryEnrollmentIsModeBoundDurableAndIdempotent`, `TestDirectorySessionCreationCapacityAndPermanentLock`, `TestDirectoryStatusEndpointUsesPrivateFDAnchoredSocket`, `TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration`, plus step12 read-only reader assertions. The tests inspect service ownership/modes and preservation; the integration test's parent launches a distinct-identity helper. | Candidate: deterministic mode checks in functional ownership; non-root/DAC and reader checks in Linux reliability/integration ownership (final split unresolved). Nine directory runtime/status/recovery cases and the selected volume cases were run locally under UID/GID 1000 in round 13; step12 readers passed on local Docker Desktop and hosted native Linux. Other privilege/ACL/group fixtures are individually conditional and not thereby covered. Actual host ACL, Pi permissions, hostile host edits and reader deployment beyond fixtures remain unverified. |
| **STO5 — supported filesystem primitives, capacity and fail-closed behavior.** Check required POSIX-like operations and lock/socket properties without destructive probes; preserve data on ENOSPC/EDQUOT/inodes/EROFS/I/O failures; capacity is admission headroom, not reservation. Probe success is not flush-honesty evidence. | `internal/volume/volume_linux_probe.go`, `volume_linux_directory.go`, `internal/resource`, `internal/staging`, and `internal/maintenance`; named evidence includes `TestDirectoryEnrollmentProbeFailurePreservesEvidenceAndStops`, `TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries`, `TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries`, and `TestStep12DirectoryPrimitives`. Stage-5.2 has separate real-service maintenance claims; resource fault injection and probe behavior are not equivalent to physical quota/I/O or power loss. | Candidate: injected deterministic checks in functional ownership; primitive and service profile candidates remain separate Linux integration ownership, with final grouping unresolved. Step12 volume and host-bind profiles each passed locally; hosted native Linux volume and bind profiles passed once. Stage-5.2 was not run in the recorded hosted baseline; its exact dedicated-root-mount cases are excluded, not passed, and any mode-independent claims remain explicit evidence needs. No full quota/inode/ENOSPC matrix, uninterruptible I/O, dishonest flush, or target-device result is claimed. |
| **STO6 — assurance/status, offline inspection and safe session recovery.** Report mode assurance separately from readiness/freshness; offline status must not enroll/repair/replay; revoke mutation after identity loss, cancel/join before reopening, and never present stale readiness as current. | `cmd/ncsync/{runtime.go,loop.go}`, `internal/volume/volume_linux_status.go`; named evidence includes `TestStorageAssuranceAndBlockedReasonsAreBounded`, `TestFailedStatusRefreshCannotRetainReadySnapshot`, `TestUnavailableOrDegradedReadinessCannotClaimCurrentCoverage`, `TestDirectoryStatusLiveAndOfflineInspectionIntegration`, `TestDirectoryOfflineStatusDoesNotEnrollOrRepairStateIntegration`, `TestDirectoryRuntimeRecoveryReopensActualEngineIntegration`, and `TestDirectoryRuntimeShutdownCancelsBlockedReplacementReplayIntegration`. The runtime unit cases model status transitions; the Linux parents exercise real directory session/status lifecycle. | Candidate: host functional ownership for status/classification; Linux directory runtime/status/recovery cases candidate reliability ownership, with CLI/service grouping unresolved for 1.2. Six directory status/recovery cases passed local Linux tagged execution in round 12, and nine broader directory cases passed non-root in round 13; this does not establish a fresh hosted privileged run. The hosted default suite omitted fixture-gated profiles. Five-minute production probe intervals, actual supervisor restart and endpoint behavior during host-storage loss remain unmeasured. |

This STO batch closes neither all STO evidence questions nor the complete 1.1
matrix. The exact existing declaration ledger remains 44 files / 286 rows;
these clauses add named source evidence and current ownership candidates, not
new leaf commands. The table does not promote any unrun profile, replace the
round-30 profile dispositions, require a future selector/image/CI implementation,
or waive a shared in-scope assertion. Remaining work includes clause-level
implementation/gap reconciliation for CAP, REC, DATA, DEL, RES, CFG and OBS;
audit of existing selectors/fixtures and their candidate/unresolved ownership;
and the current provisional runner assessment.

#### Final gate comparison and blocker

The clarified 1.1 gate in `docs/refactor.md` §3–4 requires tracked-source,
script and relevant-selection inventory, current requirement/evidence mapping,
candidate or explicitly unresolved ownership, measurements and explicit
unexecuted-profile disposition. It does not require final selector design or
the future complete suite. The round-31 STO batch improves six clause mappings,
but CAP/REC/DATA/DEL/RES/CFG/OBS reconciliation, complete ownership review for
all declarations/helpers/scripts/fixtures, current discovery audit, and
representative measurement review remain incomplete. Existing declaration
audits prove declaration set equality, not requirement or nested assertion
completeness.

The provisional runner assessment remains uncertain: the only current workflow
is the partial 1.1 baseline, which fit once at about 5:46 with 957,500 KiB
maximum RSS. Complete intended-workflow duration, repeated hosted variance and
the 14-GB disk high-water mark are unknown; the 111.472s local profile-body sum
is screening arithmetic, not a fit estimate. Under the clarified boundary these
unknown future proofs remain for 3.1/3.2 and do not by themselves block 1.1.
No runner/profile gate is waived. The immediate 1.1 blocker is incomplete
current-tree requirement/evidence and ownership reconciliation; 1.2 remains
gated until that deliverable is complete.

### Round-32 CAP/REC and remaining-family requirement reconciliation

This continuation maps the current CAP1–4 and REC1–5 clauses to observable
scenarios, source-backed parent declarations, current ownership candidates and
the evidence actually recorded. Requirement text is authoritative in
`docs/requirements.md`. Candidate/unresolved ownership is inventory metadata,
not executable leaf membership; a parent selector owns its subtests and helper
processes. The profile dispositions in rounds 24–30 remain controlling and are
not promoted by this crosswalk.

| Clause and observable scenario | Current implementation and named evidence | Candidate/unresolved ownership; evidence state and remaining boundary |
|---|---|---|
| **CAP1 — mixed design envelope together:** 4 TiB live bytes, 200,000 small files plus directories, individual files through 4 GiB, 256 MiB hard memory and one CPU; report fixture distribution and untested parts. | `internal/state/repository.go`, `internal/transfer/transfer.go`, `internal/resource/` and `cmd/ncsync/stage53_soak_integration_test.go`; `TestRepositoryPagesAtFullMetadataPopulation` inserts/pages 200,000 metadata rows and work entries; `TestRealFourGiBTransferResumeAndReplacement` streams a 4-GiB response, checkpoints at 2 GiB, reopens, verifies and replaces; directory `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` is a bounded real-service mixed-work profile. | Candidate: metadata test in host functional ownership; 4-GiB opt-in in resource/reliability ownership; directory stage-5.3 in Linux real-service/reliability ownership (final split unresolved for 1.2). The 200k default test has a local Linux/arm64 sample and hosted default-suite execution; 4-GiB has one local Linux/arm64 pass (12.775s, cgroup peak 4,233,895,936 B); directory stage-5.3 has one local pass at 256 MiB/one CPU (31.33s body, 34,570,240 B peak). None combines all dimensions, models 4 TiB of data, or establishes the complete envelope. |
| **CAP2 — bounded work at minimum allocation:** steady/initial sync, full enumeration, audit, rebuild/compaction and outage recovery avoid OOM, payload-proportional buffering, unbounded work and manual intervention. | Bounded worker/admission and response tests: `TestWideAndDeepTreeUsesFixedWorkerConcurrency`, `TestReservationsAreBoundedAndReleaseOnceUnderConcurrency`, `TestListToBoundsWideAndDeepResponses`; repository paging/cache/maintenance: `TestRepositoryPagesAtFullMetadataPopulation`, `TestRepositoryCacheSensitiveScalingAboveOneGiB`, `TestRepositoryMaintenanceAtFullPopulation`; directory stage-5.3 adds mixed outage/recovery. | Candidate: deterministic boundedness in functional ownership; heavy opt-ins and real-service profile in reliability/resource ownership (exact leaf choice unresolved). Metadata, cache and full-maintenance profiles have local Linux/arm64 results; cache and maintenance each have two local samples at 4 CPUs/8 GiB, not at 256 MiB/one CPU. Stage-5.3 exercises one bounded directory workload; its 72-hour audit clock is simulated. Full initial sync/audit/rebuild/compaction and all CAP2 dimensions at minimum allocation remain unmeasured. |
| **CAP3 — usable disk headroom and 64-bit accounting:** retain live mirror plus aggregate replacements, complete objects, partials, state/migration, overhead and reserve; nominal live-size disk is insufficient; shared free capacity is advisory, not reservation. | `internal/resource`, `internal/staging`, `internal/transfer`; `TestAggregateReservationsAndRecoveryFloors`, `TestByteReservationsCoverTwoAndFourGiBBoundaries`, `TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries`, `TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries`, `TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence`, and the 4-GiB transfer parent. | Candidate: reservation/failure assertions in functional ownership; profile-level disk/high-water evidence unresolved. Local deterministic tests cover integer boundaries, recovery floors and injected shared-capacity/quota/inode failures; the 4-GiB profile has local test-local staging. No full mirror-plus-inflight disk workload, exclusive-space guarantee, target filesystem capacity result or per-profile disk peak is recorded. |
| **CAP4 — reproducible performance report:** hardware/filesystem/CPU/memory/app budgets/network/workload/concurrency and available CPU, RSS/container memory, threads, sockets, descriptors, bytes, throughput, scan/recovery and lag; disclose missing data. | Stage-5.3 sampler and profile logs; `TestRepositoryMaintenanceAtFullPopulation` and `TestRepositoryCacheSensitiveScalingAboveOneGiB` emit profile-specific timing/heap/cgroup observations; hosted run 47630540001 records one default race-suite duration and max RSS. | Candidate: each report remains with its owning profile/script; no aggregate suite owner exists yet (unresolved for 1.2). Existing measurements are heterogeneous and sparse. Only the partial hosted default+step12 job has a hosted measurement (5:46, 957,500 KiB max RSS); local profile values are not runner values. Repeated cold/warm measurements, consistent CPU/thread/network/FD/disk fields, complete suite disk high-water and full-envelope report remain absent. |
| **REC1 — unattended recovery and truthful fault classification:** recover dependency outages in process; unsafe teardown exits for supervised restart; distinguish dependency/item/unsafe/internal outcomes; refresh corrected secret-file credentials without fast restart loops. | `internal/controller` outcome classes plus `cmd/ncsync` scheduler/session recovery; `TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff`, `TestStorageSessionFailureClassification`, `TestContinuousSessionRecoveryCloseFailureBlocksReplacement`, `TestFailedStatusRefreshCannotRetainReadySnapshot`; `TestNextcloudStage44` and directory `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` provide service boundaries. | Candidate: deterministic controller/runtime in functional ownership; directory lifecycle and real service profiles in reliability/integration ownership (final split unresolved). Focused unit coverage and local stage-4.4/stage-5.3 directory passes exist; stage-4.4 is a bounded disposable service test and stage-5.3 is a bounded directory outage. Production supervisor restart, true DNS/TLS/device/power interruption, long outage and complete secret-file rotation lifecycle are not established by these assertions. |
| **REC2 — one bounded dependency retry budget:** exponential backoff/jitter without nested multiplication; honor Retry-After seconds/date including delay beyond ordinary cap; finite network/DNS/TLS/storage probes no more than five minutes between completed probe and next attempt, then resume promptly. | `internal/controller/recovery.go` defines `MaximumBackoff` and `MaximumProbeInterval` as five minutes and retains server-directed delay; `TestRetryPolicyBackoffAndServerFloor`, `TestParseRetryAfterBothHTTPForms`, `TestClassifyAndRestoreDelayConservatively`, `TestDAVRequestReturnsRetryAfterWithoutNestedRetries`, `TestSchedulerRunsBoundedDependencyProbeIndependentOfSyncPasses`. | Candidate: controller/DAV synthetic-clock cases in functional ownership, scheduler lifecycle in functional/reliability ownership, stage-4.4 reconnect in service profile ownership (leaf split unresolved). Deterministic tests cover retry calculations/forms and a shortened synthetic probe interval. They do not measure production completed-probe timing, real DNS/TLS recovery, scheduler delay under load or sustained server-directed delay. |
| **REC3 — bounded transport and cancellation without total-duration timeout:** bound connect/TLS/headers/list/body-idle/shutdown, allow healthy long transfer, persist verified checkpoints, revalidate wall-clock deadlines after restart without storm/immediate deletion. | `internal/dav`, `internal/transfer`, controller restore logic; `TestHealthySlowResponseCanOutlastPerReadIdleTimeout`, `TestCancellationCheckpointsVerifiedPrefixAndAllowsRestart`, `TestInvalidResumeRangesDiscardCheckpointWithoutPublishing`, `TestIgnoredRangeRestartsWithoutMixingVersions`, `TestClassifyAndRestoreDelayConservatively`; `storage-modes` has a separate interrupted 16-MiB image transfer/recreation path. | Candidate: unit transport/checkpoint cases in functional ownership; image restart in image/integration ownership; 4-GiB profile separately in resource ownership. The named deterministic checks and local `storage-modes` pass establish only their fixture boundaries. No hours-long healthy transfer or full process restart with forward/backward clock correction is evidenced; the 4-GiB test is separately opt-in and has one local sample. |
| **REC4 — push is only a hint:** polling continues when push is enabled/healthy or unavailable; full enumeration bypasses directory etags; audit, incremental poll and full scan keep separate schedule/freshness; coalesce hints and do not treat them as a journal. | `cmd/ncsync` scheduler, `internal/reconcile` and `internal/audit`; `TestSchedulerPollingContinuesWhenPushBecomesReady`, `TestSchedulerRequiredUnavailableStillPollsAndOnceBypasses`, `TestSchedulerOffAndHealthyPushBothPoll`, `TestSchedulerSchedulesFullEnumerationIndependently`, `TestFullEnumerationBypassesUnchangedEtagsAndResumesQueuedDirectories`, `TestAuditGateYieldsToSyncAndResumesAfterBackoff`, `TestAuditCoverageNeverPromotesMissedOrOldCycles`; `TestNextcloudStage44` exercises live push-loss/poll recovery. | Candidate: scheduler/reconciler/audit deterministic parents in functional ownership; stage-4.4 in real-service ownership (exact grouping unresolved). Deterministic tests cover synthetic event/schedule transitions; stage-4.4 passed locally once. No production-length schedule measurement or provider push ordering guarantee is claimed; hosted stage-4.4 was not run. Push, periodic enumeration and local scrubbing remain distinct assertions, not substitutes. |
| **REC5 — fair progress and durable incomplete work:** isolate inaccessible/changing item with bounded cooldown, preserve work over restart, report incomplete coverage and never advance last-complete time after skipped errors. | `internal/reconcile`, `internal/audit`, runtime status; `TestPersistentWorkSurvivesFailureAndRestartWhileStableItemsProgress`, `TestRemoteAuditRecordsInaccessibleItemAndContinuesFairly`, `TestAuditCursorResumesFairlyAndRetainsMissedCoverage`, `TestAuditCoverageNeverPromotesMissedOrOldCycles`, plus stage-5.3 queued recovery and stage-4.4 listing interruption/restart. | Candidate: deterministic reconciliation/audit in functional ownership; Linux service/restart scenarios in reliability/integration ownership (final leaf unresolved). Parent tests use in-memory/test-local repositories and accelerated clocks; local stage-4.4 and directory stage-5.3 provide bounded service runs. Neither proves months-long fairness, device restart behavior or production-scale backlog age/lag. |

#### Remaining current requirement families and ownership status

Rounds 26–31 already contain source-named evidence for DATA, DEL, RES, CFG and
OBS. This index pins the current family-to-evidence crosswalk and what remains
unresolved, rather than treating the earlier family map as complete. The exact
current selectors and profile guards remain in the declaration/script ledgers;
final leaf selection remains 1.2's task.

| Requirement set | Current evidence/ownership cross-reference | Current open boundary |
|---|---|---|
| **DATA1–6** | Round 27 maps DATA1/3/5 and DATA6 to named publisher, audit, migration and directory fail-closed cases; rounds 26–27 map DATA2 and checkpoint/restart boundaries; round 29 maps publisher replay fault children; round 31 maps state identity and preservation. Candidate host-functional ownership for deterministic repository/publisher/audit cases; Linux directory restart/recovery candidates in reliability/integration; dedicated exact-root-mount parents excluded where policy requires. | Physical power loss/flush honesty, total loss indistinguishability, production repair/rebuild command and actual device recovery remain unverified. Crash injection is not power-loss proof; no unsupported repair behavior is inferred. |
| **DEL1–4** | Round 26 names DAV incomplete-listing/provisional observations, reconciler absence confirmation/bulk hold/restart, excluded-scope and policy-generation cases, plus README/requirements mirror-vs-backup contract. Candidate functional ownership for parser/reconciler/publisher parents; real-service stage-4.4 listing interruption and excluded dedicated deletion service cases retain separate profile disposition. | A provider's consistently wrong successful listing cannot be detected by the client; provider truth and independent versioned backup are external. Stage-4.4 passed locally once; standalone dedicated stage-4.6 is excluded, not passed. |
| **RES1–7** | Round 27 maps filesystem probes, shared-space/quota/inode/reclaimer tests, fixed worker/list bounds, memory-derived config defaults, network/audit limiter and request/socket admission; round 31 narrows STO5/6 boundary. Candidate deterministic functional ownership; Linux primitive, non-root and resource profiles have separate integration/reliability ownership. | Real quota/inode/hostile-I/O breadth, all filesystem/device semantics, strict on-wire shaping and full 256-MiB/one-CPU workload remain unverified. Several optional UID/GID/capability profiles remain unrun. |
| **CFG1–5** | Rounds 5/27 map generation/secret precedence, transport/push config, identity/migration, README/systemd/container examples and `storage-modes`; current declarations candidate fast/functional, image profile candidate image/integration. | Per-field/example audit remains incomplete; callback credential refresh is not full service file-watcher proof. Actual private-CA deployment, systemd/Pi boot/restart and host log retention remain external/unverified. |
| **OBS1–4** | Rounds 6/26–28 map bounded status/progress/coverage, redaction, capped/nonblocking logs and simulated multi-day budgets; directory status and stage-5.3 profile own distinct runtime observations. Candidate deterministic status/log functional ownership; Linux status/service profile remains reliability/integration candidate. | External monitor/supervisor lifecycle, host aggregation/retention, emitted long-run bytes and multi-day operation are not demonstrated. Simulated clocks and bounded local buffers are not host retention evidence. |

These mappings are candidate or unresolved ownership, not a final one-case,
one-leaf suite. They do not erase meaningful nested assertions, helper parent
ownership, profile prerequisites, exact dedicated real-root-mount exclusions,
or evidence gaps. The complete inventory/source/selector audit and remaining
assertion/fixture ownership review are still required. No test, service/image,
privilege or stress profile is newly credited by this documentation crosswalk;
the focused checks below execute only the selected deterministic test cases.

#### Round-32 focused CAP/REC execution evidence

The same 21 deterministic test selectors listed in the round-32 handoff passed
uncached on Darwin/arm64 and in a local Linux/arm64 container with the
`integration` build tag. The container used 4 CPUs and an 8-GiB hard memory
limit (`cpu.max=400000 100000`, `memory.max=8589934592`) and reported
`memory.peak=1,724,227,584` bytes; first-use Go module downloads were included in
container startup. This is focused source-assertion execution evidence, not the
4-GiB opt-in, a stage profile, a complete Linux tagged/privileged suite, hosted
runner fit, or the full CAP envelope. All profile dispositions above remain
unchanged.

### Round-33 DATA/DEL/RES/CFG/OBS clause and ownership reconciliation

This table expands the round-32 family index into one row per current DATA, DEL,
RES, CFG and OBS clause. It names source-backed scenarios and their parent
declarations, records candidate or unresolved ownership under the clarified 1.1
gate, and states the exact limits of existing evidence. A Go parent owns its
nested cases and helper processes; shell predicates remain with the invoking
profile. “Candidate” is not final leaf assignment or executable membership.
Requirement text is authoritative in `docs/requirements.md`.

| Clause / observable scenario | Current implementation and named parent evidence | Candidate or unresolved owner; execution boundary and remaining gap |
|---|---|---|
| **DATA1 — bind state, partials and ownership to mirror/source/mode; block observable replacement and preserve unknown files.** | `internal/volume` descriptor/enrollment and `internal/state` identity; `TestDirectoryEnrollmentIsModeBoundDurableAndIdempotent`, `TestDirectorySessionRevokesAfterRootReplacement`, `TestRepositoryRecordsIdentityAndWideIntegers`, `TestPublisherPreservesUnknownDestinationAndStagedBytes`. | Deterministic identity/publication declarations: host functional candidate (fast vs functional unresolved). Linux directory enrollment/replacement: reliability vs integration candidate unresolved; dedicated exact-mount parents are excluded, not passed. Hidden backing changes, total state-artifact loss vs first use, and physical restoration remain unproved. |
| **DATA2 — cooperative exclusion, observable overlap rejection and confined no-follow access; never delete unowned data.** | `internal/volume` path/session guard and `internal/publisher`; `TestOpenBeneathRejectsSymlinksAndTraversal`, `TestOpenBeneathDoesNotEscapeDuringSymlinkReplacementRace`, `TestDirectorySessionExcludesAliasesAndAllowsDistinctRoots`, `TestPublisherDirectoryReplayUsesPreparedIdentityAndPreservesRacingChildren`. | Host/Linux deterministic parent candidates; the directory session/alias fixture remains a Linux reliability/integration candidate. Parent owns the symlink-race and nested publication children. Host-global ancestor registry, hidden overlaps and hostile-administrator races are outside the stated guarantee; arbitrary filesystem behavior is unverified. |
| **DATA3 — durable ordering, checked errors and idempotent recovery for publication, deletion, type changes and maintenance.** | `internal/publisher` and `internal/state`; `TestReplayFinishesPublicationAfterBarrierAndStateFailures` (nine barrier/state children), `TestCrashReplayDropsUnsyncedNamespaceChanges` (seven simulated crash boundaries), `TestRepositoryPropagatesWriteAndFileCloseErrors`, and `TestDirectoryPublisherRestartBoundaryMatrixIntegration` (18 operation/fault children). | Deterministic parents: host functional candidate; directory restart matrix: Linux reliability/integration unresolved candidate. The 9/7/18 nested cases belong to their parent, not separate selectors. Injected sync loss/reopen is not physical power-loss or dishonest-flush evidence; multi-object publication is not an atomic tree snapshot. |
| **DATA4 — resume only a verified prefix for the same strong source version; validate ranges, length and available digests.** | `internal/dav`, `internal/staging`, `internal/transfer`; `TestProcessResumesOnlyTheDurableVerifiedPrefix`, `TestInvalidResumeRangesDiscardCheckpointWithoutPublishing`, `TestInvalidChecksumAndValidatorNeverPublish`, `TestStagingCheckpointSurvivesRestartAndUnknownLookalikesArePreserved`, `TestRealFourGiBTransferResumeAndReplacement`. | Deterministic transport/checkpoint parents: host functional candidate; 4-GiB test: resource/reliability candidate with ownership unresolved. The 4-GiB test is opt-in and has one local Linux/arm64 sample, not a hosted/device run; test-local persistence does not prove target-media durability. Providers without trustworthy validator/checksum retain reduced assurance. |
| **DATA5 — bounded independent local digest and remote revalidation; repair readable-source damage and expose incomplete audit coverage.** | `internal/audit`, `internal/state`, `internal/publisher`; `TestLocalScrubDetectsSameSizeCorruptionAndQueuesNormalWork`, `TestRemoteAuditDetectsBytesChangedUnderUnchangedMetadata`, `TestAuditCursorResumesFairlyAndRetainsMissedCoverage`, `TestAuditRepairForcesNormalContentWorkAfterFreshParentListing`; distinct real-service candidate `TestStage51IndependentAuditsAgainstNextcloud`. | Deterministic audit parents: host functional candidate; guarded directory audit: Linux reliability/integration candidate. Stage-5.1’s exact dedicated-root profile is excluded, not passed; its distinct real-service assertions remain unverified. Unit fixtures prove queue/detection semantics, not production bandwidth-budget scheduling or large-tree audit completion. |
| **DATA6 — preserve and block on untrusted/ambiguous state; no implicit production rebuild or adoption.** | `internal/state` and directory check/status; `TestInspectionRepositoryIsExistingOnlyAndReadOnly`, `TestFirstIndexPreflightPreservesEnrollmentArtifactsAndRejectsPartialIndex`, `TestDirectoryCheckRejectsMissingAndCorruptEnrollmentReadOnly`, `TestRebuildPreservesCorruptSourceAndPublishesUnownedRows`. | Repository tests are host functional candidates; directory checks are Linux reliability/integration candidates. The rebuild parent tests internal machinery with synthetic source observations, not a supported production repair command or verification of old local files. Total loss indistinguishable from first use and physical device recovery remain unverified. |
| **DEL1 — only complete validated listings create absence evidence; malformed, failed, excluded or inaccessible scopes do not imply deletion.** | `internal/dav` listing validation and `internal/reconcile`; `TestListToRejectsIncompleteOrAmbiguousObservations` (malformed/status/path/alias/case/Unicode children, optional checksum distinction), `TestListToMarksCallbackWritesProvisionalUntilComplete`, `TestExcludedEncryptedScopeRetainsOwnedDataAndIncompleteCoverage`. | Parser/reconciler parents: host functional candidates. The 13 validation distinctions are children of the DAV parent; in-memory observation fixtures are not provider coverage. Provider-specific child-failure permutations remain open; consistently wrong successful listings cannot be detected. Stage-4.4 listing interruption is a separate local real-service boundary; hosted execution is absent. |
| **DEL2 — delayed repeated absence, persisted scope/policy evidence and longer bulk-empty hold; unaffected work continues.** | `internal/state` and `internal/reconcile`; `TestStableCompleteListingsPersistIndependentAbsenceEvidenceAndPolicyHolds`, `TestEmptyRootBulkHoldCountsDescendantsAndReappearanceInvalidatesEvidence`, `TestConfirmedAbsenceSurvivesRestartAndUsesPublisherAfterGrace`, `TestRepositoryDeletionIntentAtomicallyCapturesAbsenceEvidence`. | Deterministic state/reconcile parents: host functional candidate; real-service deletion candidate remains distinct. Memory/SQLite fixtures use synthetic time and logical reopen; they do not prove truthful provider state or elapsed production grace. Dedicated stage-4.6 deletion profile is excluded, not passed. |
| **DEL3 — policy/exclusion changes invalidate candidates, retain inaccessible data as unverified, cancel/restart deletion confirmation; type replacement remains journaled.** | `internal/reconcile`, `internal/state`, `internal/publisher`; `TestEncryptedObservationIsPersistedAsExcludedWorkThenReconsidered`, `TestAbsentExcludedOwnedPathIsRetainedWithIncompleteCoverage`, `TestStableCompleteListingsPersistIndependentAbsenceEvidenceAndPolicyHolds`, `TestPublisherTypeChangesAndOwnedDeletion`. | Deterministic parents: host functional candidate; any Linux service fixture unresolved between reliability/integration. The publisher’s type/deletion subcases are parent-owned and use seeded evidence; complete option-transition and real encrypted-provider behavior are not shown. |
| **DEL4 — describe mirror-not-backup and avoid claiming provider-truth/ransomware detection.** | User contract in `docs/requirements.md` and root `README.md`; local deletion-hold parents above cover only safeguards. | Documentation/manual evidence, not a test leaf. A successful but false provider response is indistinguishable; independent versioned backup is external. No test can certify provider truth; README remains the user-facing contract and was not changed by inventory work. |
| **RES1 — evaluate names, bounds and filesystem primitives read-only; isolate unsupported names/collisions; preserve zero-byte files/directories.** | `internal/dav` and `internal/volume`; `TestListToStreamsLegalHrefNamesDecodedOnce`, `TestListToRejectsIncompleteOrAmbiguousObservations`, `TestValidateRelativePath`, `TestDirectoryEnrollmentProbeFailurePreservesEvidenceAndStops`, `TestStep12DirectoryPrimitives`. | Host parser/path parents: functional candidate; volume primitive parent: Linux reliability/integration candidate; step12 parent owns volume/bind create/reopen and separate readers. Collision subtests do not prove arbitrary filesystem portability. Step12 passed locally and once hosted on native Linux; target-device, power-loss and arbitrary filesystem semantics remain unverified. |
| **RES2 — aggregate byte/inode headroom and safe retry after quota, inode, read-only or I/O fault without sacrificing last complete content.** | `internal/resource`, `internal/staging`, `internal/state`; `TestAggregateReservationsAndRecoveryFloors`, `TestByteReservationsCoverTwoAndFourGiBBoundaries`, `TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries`, `TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries`, `TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence`, `TestMigrationReserveAndFilesystemFailuresKeepOldGeneration`. | Deterministic parents: host functional candidate; guarded non-root capacity fixture: Linux integration/reliability candidate. Failures are primarily injected; no full real EDQUOT/inode/ENOSPC matrix or disk reservation guarantee. Stage-5.2’s exact dedicated-root profile is excluded, not passed; its unshared service claims remain a gap. |
| **RES3 — bound workers, queues, descriptors, connections, buffers, parser input and cache; yield useful work.** | `internal/resource`, `internal/dav`, `internal/reconcile`, `internal/state`; `TestWideAndDeepTreeUsesFixedWorkerConcurrency`, `TestListToBoundsWideAndDeepResponses`, `TestReservationsAreBoundedAndReleaseOnceUnderConcurrency`, `TestDAVAdmissionCountsHTTP2RequestsAcrossStreams`, `TestRepositoryPagesAtFullMetadataPopulation`, `TestIncrementalCompactionSharesRepositoryWithSustainedDiscoveryWork`. | Deterministic parents: host functional candidate; scale profiles in resource/reliability ownership unresolved. DAV wide/deep and per-request assertions remain parent/nested distinctions. Synthetic bounds and default paging do not measure full-service descriptors, memory/disk or host-workload contention. |
| **RES4 — independent bounded orphan/checkpoint reclamation preserving active work and recovery reserve.** | `internal/staging`, `internal/maintenance`, `internal/state`; `TestReclaimOrphansHonorsByteInodeBudgetsAndRevisitsSkippedNames`, `TestCheckpointReclamationFreesOnlyDisposableBytesAboveRecoveryReserve`, `TestReclaimAbandonedCheckpointsPreservesLiveOwnerAndReclaimsAgedWork`, `TestScanCursorPersistsAcrossReclaimerRestart`. | Deterministic parents: host functional candidate; guarded directory maintenance: Linux integration/reliability candidate. Fake clock/repository restart is not a process or filesystem-pressure profile. Real-service stage-5.2 cleanup evidence remains excluded/unrun as applicable; sustained inode pressure and disk peak are absent. |
| **RES5 — 1-GiB default and optional memory/network budgets; safe discovery of tighter limits and measured scaling above 1 GiB.** | `internal/config`, `internal/resource`, `internal/state`; `TestLoadGenerationProfiles`, `TestLoadGenerationValidatesCrossFieldMemoryBudget`, `TestRepositoryCacheSensitiveScalingAboveOneGiB`, `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` (directory profile). | Config/planner parents: host functional candidate; cache and stage profiles: resource/reliability candidates. Cache profile has two local 4-CPU/8-GiB samples, not 256-MiB/one-CPU evidence; directory stage-5.3 is one local bounded sample. Full CAP envelope, no-swap minimum allocation and hosted measurements remain unverified. |
| **RES6 — optional aggregate and audit sublimits, priority/cancel behavior; report limits while distinguishing application bytes from wire overhead.** | `internal/resource` and configuration; `TestAuditRateIsOptionalSubLimitWithinAggregate`, `TestAuditReadChunkYieldsOnlyWhenAggregateRateIsCapped`, `TestNormalNetworkWaitersTakePriorityOverAuditBytes`, `TestNetworkLimiterWaitIsCancelableAndMeasured`, `TestLoadGenerationResourceCeilingsAndNetworkRate`. | Deterministic limiter/config parents: host functional candidate; stage sampler remains profile owner. Synthetic limiter measurements do not establish strict TLS/TCP/DNS/retransmission wire shaping, complete inbound/outbound accounting or host-level ceilings; no such inference is made. |
| **RES7 — allocation-aware CPU/request/socket defaults and independent ceilings, including connecting/idle/push sockets; expose effective values.** | `internal/resource`, `internal/push`, `internal/dav`; `TestDeriveClampsExplicitCeilingsAndDisablesPushAtOneSocket`, `TestAdmissionCancellationReleaseAndOneSocketPushDisable`, `TestDAVAdmissionCountsHTTP2RequestsAcrossStreams`, `TestNextcloudStage44`. | Planner/request parents: host functional candidate; service profile: real-service/integration candidate. One-socket and HTTP/2 assertions are distinct; stage-4.4 request/socket plan is local real-service evidence, not full concurrency/CPU/FD measurement or complete status-field reconciliation. |
| **CFG1 — documented schema, precedence, ranges/defaults, secret-free check and pre-mutation validation.** | `internal/config` and CLI; `TestLoadGenerationRejectsInvalidConfigurations`, `TestLoadGenerationBoundsAndValidatesConfigurationFile`, `TestLoadGenerationPrecedenceAndImmutableSnapshot`, `TestRunCLICheckIsReadOnlyAndExplicit`; README and `.env.example`. | Config/CLI parents: host functional candidate. Current fixtures cover selected field/error classes, not a complete per-field × public-example precedence audit; CLI loader behavior is partly stubbed. Static examples do not prove deployment execution. |
| **CFG2 — continuous secure defaults, HTTPS/checksum/push fallback and explicit one-shot; private trust roots without disabling verification.** | `internal/dav`, `internal/push`, scheduler; `TestDiscoverRejectsInvalidAndDowngradedEndpoints`, `TestDiscoverDoesNotForwardCredentialsAcrossRedirect`, `TestSchedulerOffAndHealthyPushBothPoll`, `TestDAVCredentialSourceRefreshesPerRequest`, stage-4.4. | Deterministic transport/config parents: host functional candidate; stage-4.4 service profile: integration candidate. Local endpoint tests do not prove production private-CA setup or long-running defaults; stage-4.4 passed locally once, hosted run absent. |
| **CFG3 — rotate credentials without changing identity; source/account/root or storage changes require explicit fresh enrollment.** | `internal/config`, `internal/dav`, `internal/state`; `TestReadSecretFileReloadsPrivateAtomicReplacement`, `TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff`, `TestRepositoryRecordsIdentityAndWideIntegers`, `TestChangedRemoteRootIdentityInvalidatesAbsenceEvidence`. | Config/state parents: host functional candidate; directory enrollment fixture: Linux reliability/integration candidate. Secret reader and callback rotation are not the complete production watcher/auth lifecycle; identity tests do not prove source-folder move handling against a real provider. |
| **CFG4 — restartable state migration, preserve old generation, reject downgrade; document safe rollback/rebuild limits.** | `internal/state` and directory offline inspection; `TestInterruptedMigrationRetainsOldGenerationAndRecovers`, `TestRepositoryMigrationPublishesValidatedGenerationAndCompacts`, `TestRepositoryRejectsDowngradedNonemptySchemaWithoutRewriting`, `TestDirectoryOfflineStatusDoesNotEnrollOrRepairStateIntegration`. | Repository parents: host functional candidate; offline directory fixture: Linux reliability/integration candidate. Migration uses test-local storage. Internal rebuild tests do not imply a supported production repair command or legacy PoC conversion; actual deployment rollback is documented, not exercised. |
| **CFG5 — Docker/systemd deployment recipe, non-root permissions, restart/logging/health and persistent directory allocation.** | Root `README.md`, `docker-compose.yml`/`Dockerfile`, `scripts/integration.sh storage-modes`; `TestDirectoryCLIRuntimeCommandsIntegration` and image assertions cover directory runtime, status and recreation. | Image/runtime profile candidate; Docker harness owns its image predicates and service fixture. Local `storage-modes` passed; exact dedicated smoke remains excluded. CFG5 explicitly requires static systemd review and isolated Docker, not actual systemd installation/boot/log-retention proof; Pi behavior remains unverified. |
| **OBS1 — bounded local status distinguishes liveness, readiness, progress, freshness, assurance and coverage; invalidates stale readiness.** | `internal/diagnostics`, `cmd/ncsync/runtime.go`, directory status; `TestStatusIsLocalBoundedAndDoesNotInventFutureCoverage`, `TestFailedStatusRefreshCannotRetainReadySnapshot`, `TestUnavailableOrDegradedReadinessCannotClaimCurrentCoverage`, `TestDirectoryStatusLiveAndOfflineInspectionIntegration`. | Deterministic status parents: host functional candidate; directory endpoint/status: Linux reliability/integration candidate. Parent fixture owns status child process. External monitor/supervisor, every production field’s freshness and endpoint loss outside local fixtures remain unverified. |
| **OBS2 — bounded aggregation of state transitions/diagnoses/recovery; no per-file success or unbounded worker-key cardinality in normal logs.** | `internal/diagnostics/logging.go`; `TestBoundedLoggerBudgetsHighCardinalityAndMultiDayFailures`, `TestLoggerRecoveryUsesReservedBudgetAndFiniteEventFields`. | Deterministic logger parents: host functional candidate. High-cardinality/multi-day behavior uses synthetic time and in-memory sink; aggregation and actual host journal usability/retention are not established. |
| **OBS3 — cap emitted/retained logs; nonblocking sink; keep suppression/current failure visible; redact before formatting and truncation.** | `internal/diagnostics` plus push/DAV error paths; `TestLoggerRedactsBeforeMessageCapAndBoundsDebugCapture`, `TestLoggerNeverWaitsForBlockedOrBrokenSink`, `TestStatusSnapshotDoesNotWaitForWriterAndIncludesLogCounters`, `TestDiscoverErrorsDoNotExposeCredentialsOrEndpointQuery`. | Deterministic logger/status parents: host functional candidate. Their local buffers/sinks do not establish supervisor capture, host-retained bytes or every error-path redaction. The status counter parent and blocked-sink parent are distinct evidence. |
| **OBS4 — document idle/outage write and rotation budgets; debug finite; exercise bounded outages while marking long-run behavior unverified.** | `TestBoundedLoggerBudgetsHighCardinalityAndMultiDayFailures`, `TestLoggerRedactsBeforeMessageCapAndBoundsDebugCapture`, `TestStage53MixedWorkOutageRecoveryAgainstNextcloud`; README supervisor/logging guidance. | Logger parents: host functional candidate; directory stage-5.3 profile: reliability/integration candidate. Three simulated days and bounded service outage are not a multi-day device run or measured host retention. Deployment sink/rotation is manual/static evidence; no production long-run claim. |

#### Ownership and status audit for this batch

- The cited declaration names above are parent selectors; table-driven rows,
  nested assertions and subprocess helpers remain with their parent. In
  particular the DATA3 fault matrices, DEL1 listing variants, RES1 collision
  variants, and status/logger child assertions must not be made independent suite
  invocations by inventory shorthand.
- Fixture/profile ownership remains distinct: `TestStep12DirectoryPrimitives`
  owns its helper and has separate volume and host-bind create/reopen phases plus
  reader checks; the stage-5.3 harness owns four configured invocations, of which
  only the non-root directory profile is in scope; stage-5.1/5.2 exact dedicated
  mounts are exclusions, not passes; stage-4.4 is a separate service profile;
  `storage-modes` owns its image/recreation predicates and its embedded dedicated
  stage-4.6 smoke is not credited. The 4-GiB, full-maintenance, cache and
  publisher full-intent workloads remain distinct from one another.
- Ordinary Go cases are candidate host-functional work, but fast-versus-functional
  assignment remains unresolved pending 1.2's cost/selector contract. Linux
  directory/privilege parents and real-service/image/profile harnesses are
  candidates for reliability or integration ownership; exact split remains
  unresolved where both labels are plausible. Manual documentation, actual
  systemd/Pi, host log retention, provider truth, power loss/flush honesty and
  independent backup remain manual/external evidence, not invented test leaves.
- The old requirement-family shorthand in the 286-row declaration ledger remains
  a discovery index, not a precise 286-case assertion matrix. This batch narrows
  clause ownership but does not claim every declaration, selector, shell/Compose
  assertion, environment guard or fixture has been reconciled one-to-one. No
  current profile state changes: skipped/unrun remains unrun; policy exclusion
  remains excluded; local evidence is not hosted-runner evidence.

### Round-34 current-tree selector, helper, harness and fixture audit

This audit rechecked the declaration ledger and entry-point inventory against
the tracked tree at this round, rather than assuming the round-1 snapshot still
describes current CI inputs. It is an inventory consistency check, not proof
that every candidate assertion/profile has executed.

| Current-tree item | Audit result | Ownership / remaining meaning |
|---|---|---|
| Tracked Go test declarations | `git ls-files '*_test.go'` yields 44 files and 286 top-level Test/Benchmark/Example/Fuzz declarations; the ledger has 286 rows with exact `(source path, declaration)` set equality, no duplicates, missing rows or extra rows. | The declaration index is complete for current tracked Go test files. The row's requirement-family shorthand is not a per-assertion traceability result. |
| Candidate ownership classes | All 286 rows are classified: 224 host-default `test-fast`/`test-functional` candidates; 43 Linux `test-reliability`/`test-integration-other` candidates; 8 `test-reliability` candidates; 4 `test-integration-other` candidates; and 7 parent-only helpers. | Candidate owner is not final executable leaf membership. Fast-vs-functional and the 43 dual reliability/integration boundaries remain intentionally unresolved for 1.2; no selector design is performed here. The other 12 profile-specific candidates are not promoted to passes by this audit. |
| Selector spelling and package path | Each of the 286 inventory selectors contains its exact declaration as an anchored name and points to the package directory containing the declared source file; zero name/path mismatches. `Linux:`-prefixed selector annotations are descriptive, not a Go argument. | The selector index is syntactically aligned to its source declaration. Build tags, environment gates, helper parent behavior and actual execution remain separate evidence. |
| Parent-only helpers | All 7 ledger rows marked helper-only resolve to tracked declarations: `TestDirectoryServeChildProcess`, `TestDirectoryStatusChildProcess`, `TestDirectoryRuntimeRecoveryProcessHelper`, `TestDirectoryCapacityConsumerHelper`, `TestStep12LockHelper`, `TestDirectorySessionLockHelper` and `TestDirectoryLockProbeHelper`. Source references show parent subprocess or fixture invocation; the step12, directory session/status/recovery and capacity-fixture parents own their results. | Do not run or assign helper declarations as independent suite leaves. Parent assertions and the helper's runtime identity/fixture conditions remain the proof unit. |
| Tracked harness and fixture inputs | Current tracked inventory includes `scripts/integration.sh`, `scripts/step12-primitives.sh`, `docker-compose.yml`, `Dockerfile`, `Dockerfile.notify-push`, `integration/Caddyfile`, three `integration/fixtures/*.txt` files, `.env.example`, and `.github/workflows/tests.yml`. The script assertion, manual-control and Compose health/dependency rows above cover their respective ownership boundaries. | Harness predicates are not Go declarations; retain each predicate with its script/profile or Compose fixture owner. All real-service/profile execution states remain those already recorded below and in the handoff. |
| Current hosted workflow | `.github/workflows/tests.yml` is tracked. It runs only on pushes to `init`, uses `ubuntu-24.04-arm`, and measures the default uncached race suite plus `step12-primitives.sh`; its 30-minute timeout is not the planned 10-minute acceptance maximum. | This is the partial baseline, not the complete planned PR workflow. One hosted baseline pass is evidence already recorded; complete workflow duration, repeat variance and disk high-water remain unknown and belong to 3.1/3.2, not a prerequisite to 1.1 under the clarified boundary. |

The tracked workflow resolves the older round-1-snapshot note that no
`.github/**` input existed at that time; later rounds recorded its addition and
hosted runs. Current discovery and selector cross-checks do not change any
execution disposition. Linux tagged/privileged bodies and remaining service,
image, primitive and opt-in profiles remain explicitly unrun where recorded;
the policy-excluded dedicated exact-root-mount cases remain excluded, not
passed. The focused selector audit also does not close assertion-to-clause
traceability: broad declaration-family labels and candidate ownership still
need source-level reconciliation, including cases not named by the clause
crosswalks.

### Round-35 source-checked CLI/runtime assertion and harness disposition audit

This round narrows the former broad `REC1–5; STO6; OBS1; CFG1–5` shorthand for
the 51 `cmd/ncsync` declarations that carried it. Each declaration below was
checked in its named source file. The mapping identifies assertions actually
made by the parent; nested cases and child processes remain parent-owned. The
listed clause is a traceability candidate, not a claim that unrelated parts of
the clause are covered.

| Source declaration(s) | Source assertion boundary | Clause mapping and ownership |
|---|---|---|
| `TestRunCLICheckIsReadOnlyAndExplicit` | `cli_test.go`: config check reports validity, not readiness, and creates no extra files. | CFG1; read-only check behavior, parent selector. Does not validate every config field. |
| `TestRunCLIDirectoryModeUsesCompletedRuntimeContracts` | `cli_test.go`: directory check/readiness/enroll/serve/sync-once/status dispatch, exit codes and reduced assurance. | CFG5, STO6, OBS1; six command scenarios remain nested under this parent. |
| `TestRunCLICommandAndExitBehavior` | `cli_test.go`: distinguishes bounded runtime/volume errors from invalid command/argument syntax and readiness constraints. | CFG1, STO6; eight table rows remain parent-owned. |
| `TestRunCLIReportsConnectedRuntimeResult` | `cli_test.go`: propagates incomplete runtime exit and deletion-hold message to stderr, not stdout. | DEL2, OBS1, CFG5; CLI surface only, not independent deletion evidence. |
| `TestRunCLIUnexpectedOutputFailureUsesExitOne` | `cli_test.go`: failed output write returns nonzero. | Operational failure reporting; no persistent-supervisor or secret-redaction claim. |
| `TestRunCLIUsesGuardedVolumeOperations` | `cli_test.go`: readiness does not enroll, explicit enroll is separate, and identity failure is surfaced. | STO2, STO6, CFG5; injected dependency boundary. |
| `TestSchedulerYieldsStorageSessionFailureToSupervisor` | `loop_test.go`: preserves storage identity cause and supervisor recovery marker. | REC1, STO6; deterministic classification, not supervisor execution. |
| `TestSchedulerSerializesAndCoalescesHintsWhilePassRuns` | `loop_test.go`: one active pass, coalesced hints leave one follow-up pass. | REC4; concurrency/coalescing assertions are children of one selector. |
| `TestSchedulerPollingContinuesWhenPushBecomesReady`, `TestSchedulerRequiredUnavailableStillPollsAndOnceBypasses`, `TestSchedulerRequiredDisconnectKeepsPollingEnabled`, `TestSchedulerOffAndHealthyPushBothPoll` | `loop_test.go`: polling remains independent of push health/mode; a hint can add work; one-shot mode runs once. | REC4, CFG2; four distinct scheduler parents; no provider ordering guarantee. |
| `TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff` | `loop_test.go`: changed credential source triggers transport recreation, recovery states and eventual successful pass. | REC1–2, CFG3; callback fixture, not production secret watcher lifecycle. |
| `TestSchedulerRunsBoundedDependencyProbeIndependentOfSyncPasses` | `loop_test.go`: dependency probe is scheduled independently; probe failure blocks until retry and recovery. | REC1–2, STO6; shortened deterministic interval, not the production five-minute timing bound. |
| `TestSchedulerKeepsFatalOutcomeBlockedUntilCorrection` | `loop_test.go`: fatal state prevents unsafe progress and returns idle after correction. | REC1, STO6, OBS1; in-memory state transition only. |
| `TestSchedulerStopsAdmissionAndCancelsCurrentWorkOnShutdown` | `loop_test.go`: shutdown stops admission once and cancels in-flight work. | REC1, STO6; deterministic cancellation. |
| `TestSchedulerSchedulesFullEnumerationIndependently`, `TestSchedulerCoalescesFullScanTickWhileRetryIsPending`, `TestSchedulerDefersHintsUntilFailedPassRetry` | `loop_test.go`: schedules/retries independent full scan, coalesces ticks during failed-pass backoff, and does not let hints bypass retry. | REC2, REC4; schedule/retry distinctions remain under three parent selectors. |
| `TestContinuousSessionRecoveryClosesBeforeReopen`, `TestContinuousSessionRecoveryRetriesReplacementOpenFailures` | `runtime_test.go`: close old session before replacement; retry transient replacement-open failures and serve after reopen. | REC1, STO6; fake sessions, not actual device/process recovery. |
| `TestContinuousSessionRecoveryWaitIsCancelable`, `TestContinuousSessionRecoveryShutdownCancelsReplacementOpen` | `runtime_test.go`: cancellation during retry wait or blocked replacement open returns the interrupted exit without another open. | REC1–2, STO6; deterministic cancellation. |
| `TestContinuousSessionRecoveryCloseFailureBlocksReplacement` | `runtime_test.go`: close error is returned and no replacement session opens. | REC1, STO6; injected close failure. |
| `TestStorageSessionFailureClassification` | `runtime_test.go`: classifies identity/lock and storage syscall failures, but not ordinary DAV failure, as storage-session failures. | REC1, STO5–6; classification list is not a full fault-recovery matrix. |
| `TestStorageAssuranceAndBlockedReasonsAreBounded` | `runtime_test.go`: distinct mode assurance values and finite, allowlisted actionable reason. | STO6, OBS1; bounded status contract. |
| `TestFailedStatusRefreshCannotRetainReadySnapshot`, `TestUnavailableOrDegradedReadinessCannotClaimCurrentCoverage` | `runtime_test.go`: failed refresh invalidates readiness/coverage but retains mode assurance; non-ready states cannot claim current coverage. | STO6, OBS1, REC5; status derivation only. |
| `TestLocalStatusSocketPublishesBoundedRuntimeSnapshot` | `runtime_test.go`: socket round-trip preserves named bounded progress/audit/work fields and removes owned endpoint at stop. | STO6, OBS1; temporary local endpoint, not external monitor integration. |
| `TestStatusEndpointRejectsForeignNamesAndActiveOwners` | `runtime_test.go`: does not replace a foreign file or active endpoint and removes its own endpoint on stop. | STO3, STO6; local socket boundary. |
| `TestAuditCoverageNeverPromotesMissedOrOldCycles` | `runtime_test.go`: unstarted, rotating, missed, old and fresh cycles map to pending/in-progress/incomplete/stale/current. | DATA5, REC5, OBS1; synthetic time and persisted progress values. |
| `TestAuditGateYieldsToSyncAndResumesAfterBackoff` | `runtime_test.go`: audits wait for initial sync, yield to new sync, and resume only when sync is idle. | REC4–5, DATA5, CAP2; coordination semantics, not throughput evidence. |
| `TestDedicatedRuntimeRecoveryReopensActualEngineIntegration` | Dedicated Linux integration source: actual engine closes before replacement, a second writer is rejected, and recovery reopens after injected EIO. | REC1, STO6; exact dedicated real-root-mount scenario is policy-excluded, not passed. |
| `TestDedicatedRuntimeShutdownCancelsBlockedReplacementReplayIntegration` | Dedicated Linux integration source: cancels blocked replacement publisher replay and proves the guard is released. | REC1, STO6, DATA3; exact dedicated real-root-mount scenario is policy-excluded, not passed. |
| `TestDedicatedRuntimeRecoveryReplaysPendingIntentAfterPermissionAndEROFSRestorationIntegration` | Dedicated Linux integration source: permission/EROFS failure preserves staged intent and succeeds after permissions/storage are restored. | REC1, RES2, DATA3; root/CAP_SYS_ADMIN and exact dedicated mount fixture; excluded, not passed. |
| `TestDirectoryCLIRuntimeCommandsIntegration` | Linux integration source: non-root directory enrollment, no implicit readiness enrollment, live degraded service status, one-shot and offline status. | CFG5, STO4, STO6, OBS1, REC1; parent owns the child serve process. Existing Linux run evidence is individually recorded; helper is not a standalone leaf. |
| `TestDirectoryStatusLiveAndOfflineInspectionIntegration` | Linux integration source: live endpoint works under writer lock, hides source identity, rejects replaced root/socket, and offline status is read-only and preserves unresolved work. | STO3, STO6, DATA6, OBS1; one parent owns its status child and root-replacement assertions. |
| `TestDirectoryOfflineStatusDoesNotEnrollOrRepairStateIntegration` | Linux integration source: rejects unenrolled, missing-index, non-private and corrupt-index state without creating, repairing or rewriting artifacts. | STO6, DATA6, CFG4; read-only offline boundary. |
| `TestDirectoryRuntimeRecoveryAfterSQLiteCloseFailureIntegration` | Linux integration source: close under changed root fails closed, does not mutate replacement tree, exits nonzero, then fresh process replays restored state. | REC1, STO2, STO6, DATA3/6; isolated directory process fixture. |
| `TestDirectorySessionRecoveryRequiresOriginalEnrolledTreeIntegration` | Linux integration source: blocks replacement tree, closes old session before probing, then resumes only after original enrolled tree is restored. | REC1, STO2, DATA1; fixture changes root in a temporary directory. |
| `TestDirectoryRuntimeRecoveryReopensActualEngineIntegration` | Linux integration source: actual engine/session revokes on root replacement, does not mutate replacement, and fresh process recovers after restoration. | REC1, STO2, STO6, DATA1/3; close-failure branch and clean-release branch are distinct children. |
| `TestDirectoryRuntimeRecoveryReplaysPendingIntentAfterPermissionRestorationIntegration` | Linux integration source: publication failure keeps staged bytes and intent; failed replacement replay remains blocked; restoring permission replays exact bytes and clears intent. | REC1, RES2, DATA3; parent owns all three session phases. |
| `TestDirectoryRuntimeRecoveryReplayBoundaryFailureClosesAndRetriesIntegration` | Linux integration source: replacement replay error is returned only after prior close, then retry can open and serve. | REC1, DATA3, STO6; injected replay-boundary EIO. |
| `TestDirectoryRuntimeShutdownCancelsBlockedReplacementReplayIntegration` | Linux integration source: shutdown cancels replay and releases directory guard. | REC1, STO6, DATA3; parent owns cancellation and resource-release result. |
| `TestDirectoryServeChildProcess`, `TestDirectoryStatusChildProcess`, `TestDirectoryRuntimeRecoveryProcessHelper` | Linux integration source: child-process entry points activate only under parent-provided environment and are invoked by named parent fixtures. | Parent-only helpers, not independent requirements or suite members; parent clauses above own their evidence. |
| `TestStage46PrimaryCutoverAgainstNextcloud`, `TestStage51IndependentAuditsAgainstNextcloud`, `TestStage52ReclamationAgainstNextcloud` | Service-stage declarations implement cutover/checkpoint/deletion, independent audit/repair, and reclamation/deletion-disabled preservation respectively. | DATA4/DEL2/REC3; DATA5/REC5; RES2/RES4/DEL3. Their exact dedicated-root profiles are excluded, not passed; see profile ledger below. |
| `TestStage53MixedWorkOutageRecoveryAgainstNextcloud` | Stage-5.3 parent exercises bounded mixed workload/outage and records profile resources; the harness configures mode, cap, budget and Linux resources. | CAP2/4, REC1–5, RES5, OBS4; only the directory 256-MiB capped non-root invocation is in scope and its local pass remains the recorded evidence. |

The source checks reduce the ambiguity in this declaration family but do not
settle unrelated declarations. The declaration ledger still has the historical
family shorthand for other package rows; their clause crosswalks, named
declarations and specific evidence boundaries are elsewhere in this inventory,
and a fully reconciled declaration-by-declaration union remains outstanding.
This is not an assertion that every distinct subtest was executed.

#### Current harness/profile guards reconciled to disposition

The following source audit checked `scripts/integration.sh`,
`scripts/step12-primitives.sh`, `docker-compose.yml`, the Go environment guards,
`.env.example`, and `.github/workflows/tests.yml` against the profile
dispositions above. The script predicates are owned by the invoking stage or
fixture; Compose health checks are fixture-readiness predicates, not additional
Go selectors.

| Profile / guard checked | Exact invocation or relevant predicate | Current disposition |
|---|---|---|
| Compose stack and common setup | Fixed `ncsync-integration` project; generated `.integration.env` under umask 077/chmod 0600; only loopback host ports; DB/Redis/Nextcloud health dependencies; bounded proxy/Nextcloud readiness; refuse existing owned state; created-resource cleanup. | Harness/fixture assertions are inventoried; stage-4.4 exercised locally with independent cleanup inspection. This is not proof every later stage or external dependency is available. Manual `up`/`fixtures`/`push-setup`/fault/log/down commands are setup/control, not acceptance profiles. |
| `stage-4.4` | `NC_STAGE44_URL`, user/password and proxy API env file; Notify Push setup/capability checks, then exact `TestNextcloudStage44`; fixture phases restricted to `polling|push|restart`. | In-scope; local pass and residue inspection recorded in round 27. No hosted run or full profile resource trace. |
| `stage-4.6` / `storage-modes` embedded tail | Exact `TestStage46PrimaryCutoverAgainstNextcloud`; script provisions `/service-volume` tmpfs and `/run/lock/ncsync`, stage variables, TLS CA. `storage-modes` separately checks non-root read-only image, directory sync/update/status, durable partial, stop/recreate/resume/checksum, then repeats the dedicated test. | Exact dedicated mount test is excluded, not passed; its `storage-modes` repeat is incidental and not credited. The distinct in-scope directory production-image profile passed locally in round 18. |
| `stage-5.1`, `stage-5.2` | Exact `TestStage51IndependentAuditsAgainstNextcloud` and `TestStage52ReclamationAgainstNextcloud`; each uses a dedicated `/service-volume` tmpfs and lock mount with stage-specific variables. | Dedicated-root profiles excluded, not passed. Their independent audit, repair, reclamation and preservation claims are retained as gaps unless separately evidenced; no directory stage substitutes for them. |
| `stage-5.3` | One binary, exact parent `TestStage53MixedWorkOutageRecoveryAgainstNextcloud`, `NCSYNC_STAGE53_MODE/BUDGET/CAPPED`, `GOMAXPROCS=1`, matching `--cpus`, `--memory`, `--memory-swap`; three dedicated invocations (256 MiB capped, 1 GiB uncapped, 2 GiB capped) and one directory 256 MiB capped non-root invocation. | Directory invocation is in scope and has one local pass. Three dedicated exact-root invocations are excluded, not passed. Four modes/budgets are not duplicate runs; the simulated audit clock is not a long-duration/device result. |
| `step12-primitives` | `TestStep12DirectoryPrimitives` with explicit root/alias/distinct/phase variables, Linux volume and host bind each in create and reopen; separate UID 10001 read-only readers; nested-volume and alias predicates; cleanup owns only generated resources. | Distinct volume, bind and reader checks passed locally and in the one hosted native-Linux run. No device/power-loss or repeated hosted-variance claim. Docker Desktop host-share allowance is environment-conditional. |
| Directory Linux fixture selectors | Parents require Linux plus `integration`; CLI parent skips as root; directory test parents configure temp roots and subprocesses via `NCSYNC_TEST_DIRECTORY_*`; status/recovery child declarations return without running unless parent env is set. | Parent owns assertion and identity/fixture state. Direct helper selector is not an independent pass. Prior focused local runs are limited to their named cases; complete tagged/privileged bodies remain unrun. |
| Dedicated and mounted-volume fixture guards | `NCSYNC_TEST_DISPOSABLE=1` plus `NCSYNC_TEST_VOLUME_ROOT`, exact dedicated root identity; publisher has `NCSYNC_TEST_DEDICATED_ROOT`; directory publisher has its own root/phase fixture. | Dedicated exact-root profiles excluded, not passed. Directory publisher fixture guard is separate; it is not implicitly run by dedicated profiles. |
| Opt-in stress cases | `NCSYNC_LARGE_TRANSFER=1`; `NCSYNC_TEST_FULL_MAINTENANCE=1`; `NCSYNC_TEST_CACHE_SCALING=1`. Default metadata-paging parent has only its `testing.Short()` guard. | 4-GiB passed once locally; full-maintenance and cache scaling each passed twice locally; default 200,000-entry paging ran in baseline and hosted default suite. These remain separate workloads with no combined CAP envelope or disk peak. |
| Publisher full-intent population | Distinct 22,102-intent workload requires disposable dedicated-volume root; source has no directory-variant path. | No accepted in-scope execution evidence; do not substitute state full-maintenance. The required fixture/design gap remains explicit and is not waived by the dedicated-root policy. |
| Tracked hosted workflow | `tests.yml` is push-on-`init`, `ubuntu-24.04-arm`, 30-minute timeout; uncached default race suite then step12 only. | One hosted partial baseline pass (5:46, 957,500 KiB max RSS) recorded; not a complete planned workflow, not PR CI, and no repeat variance/disk high-water. These full-workflow proofs belong to 3.1/3.2 under the clarification. |
| Manual/user-facing evidence | README examples, `.env.example`, static supervisor/systemd and storage guidance. | Static contracts are source inventory, not actual systemd/Pi boot, host ACL/journal-retention, power-loss, independent-backup, or provider-truth evidence. These remain explicitly unverified. |

### Round-36 crosswalk reconciliation and source-boundary audit

This round reconciles the existing source-reviewed declaration tables with the
current requirements and tracked source paths; it does not repeat their
per-declaration descriptions. A read-only audit of the first declaration cells
in the cited tables found 295 name references across rounds 5–12, collapsing to
282 distinct tracked declaration names. Round 35 names 51 `cmd/ncsync`
declarations, 47 already present in that union and four additional names. The
combined 286-name union matches all current declarations. This establishes name
coverage only. It does not independently prove a mapped assertion, clause,
profile run, or leaf assignment.

| Source-reviewed batch | Current source scope and declaration names | Requirements reconciled | Assertion boundary retained by the existing mapping |
|---|---|---|---|
| Round 5 | `cmd/ncsync` CLI/scheduler and `internal/config`; 31 names across 4 tracked test files. | STO1/6, REC1–5, DATA1/3, RES5–7, CFG1–3/5, DEL2, OBS1/3, and the shutdown paragraph. | CLI dispatch/config checks use stubs; config rows cover selected fields, not every field/precedence combination; scheduler clocks and dependencies are deterministic. |
| Round 6 | `internal/audit`, `internal/diagnostics`, `internal/maintenance`; 20 names across 6 files. | DATA5/6, REC3/5, RES2–4, STO4, OBS1–4. | Audit/maintenance fakes and simulated time are not process/disk restart or real quota evidence; non-root directory guards are separate Linux fixture evidence; in-memory log sinks do not establish host retention. |
| Round 7 | `internal/dav`; 24 names across 3 files. | DATA1/4/5, DEL1, REC2/3, RES1/3/6, OBS3. | Local HTTP, injected DNS and parser inputs establish only the named request/validation boundary; they do not establish provider truth, live network recovery, target-filesystem portability or the full transfer profile. |
| Round 8 | `internal/push`, `internal/reconcile`, `internal/transfer`, `internal/resource`, `internal/staging`; 70 names across 8 files. | DATA1–6, DEL1–4, REC1–5, RES2–7, CAP1/3, CFG1/2, OBS1/3. | Fake repositories/stores, injected faults and local HTTP stay distinct from real service. The 4-GiB selector is a separate opt-in workload; neither it nor the default cases proves the combined CAP envelope. |
| Round 9 | `internal/volume`; 33 names across 4 files. | STO1–6, DATA1/2/6, RES1/2, CFG3/5, OBS1. | Synthetic mount identity and temporary Linux directory assertions are not physical mount/device or power-loss evidence. Parent-owned helpers are not standalone cases; exact dedicated-root fixtures retain their explicit exclusion. |
| Round 10 | `internal/state`; 48 names across 4 files. | DATA1/3/5/6, DEL2/3, REC5, RES2/3/4, STO2/5/6, CFG3/4, CAP1/2. | Local SQLite/fake repositories and test-only rebuild paths do not imply a supported production repair/rebuild command; exact mounted-volume acceptance remains a separate guarded/excluded profile. |
| Round 11 | `internal/publisher`; 25 names across 4 files. | DATA1–3/6, DEL2/3, STO3/5, RES4. | Injected durability barriers are not physical power loss. Directory restart and dedicated exact-mount pipelines remain distinct; full-intent population has no in-scope directory variant and is not credited by other state profiles. |
| Round 12 | `cmd/ncsync` runtime and `internal/controller`; 44 names across 8 files. | DATA1/3/6, REC1–5, RES2/7, STO2–6, CFG5, OBS1. | Fake sessions and controller clocks show named state transitions; Linux directory parents own subprocesses and require their actual UID/GID/capability fixtures. Dedicated mount exclusions and root-bypassed DAC failures are not passes. |
| Round 35 | `cmd/ncsync`; 51 names across 12 files (47 overlap the earlier union; four add coverage). | Operational requirements, STO2–6, REC1–5, DATA1/3/6, RES2/5, CFG1–5, DEL2, OBS1. | The source-specific table narrows each parent assertion and preserves helper ownership. Profile disposition review checks the actual guard/invocation; it does not execute unrun profiles or convert excluded profiles into evidence. |

The clause-level matrix already in rounds 26–33 is the crosswalk target, rather
than a second copy of its scenario rows: round 28 and 30 cover the operational
paragraphs; round 31 covers STO1–6; round 32 covers CAP1–4 and REC1–5; round 33
covers DATA1–6, DEL1–4, RES1–7, CFG1–5 and OBS1–4. Their current-source claims
must be read with the exact named parent tables above and with the suite-level
profile ledger. The profile ledger remains authoritative for execution,
exclusion and unrun status; requirements remain authoritative for intended
behavior. Meaningful distinctions retained include parser versus caller
semantics, fake versus disk-backed state, injected failure versus real service,
Linux temporary-root versus exact dedicated mount, and profile subcases owned
by one parent.

#### Round-36 source review corrections and remaining audit boundary

Reviewing `cmd/ncsync/loop_test.go` against the crosswalk found three older
round-5 labels broader than the observable assertion:

| Declaration | Current source assertion | Reconciled mapping |
|---|---|---|
| `TestSchedulerYieldsStorageSessionFailureToSupervisor` | `loop_test.go:27–37` checks that the returned error preserves `errStorageSessionRecovery` and `volume.ErrIdentity`. It does not inspect descriptor/source binding. | Retain STO6 failure-classification handoff; remove DATA1 identity-binding credit. It does not invoke a supervisor. |
| `TestSchedulerKeepsFatalOutcomeBlockedUntilCorrection` | `loop_test.go:304–366` observes `starting → blocked → idle` as an in-memory fake condition changes. | Retain REC1/STO6 state transition; remove DATA1 identity-binding credit and make clear that persistence/deployment recovery are not asserted. |
| `TestSchedulerStopsAdmissionAndCancelsCurrentWorkOnShutdown` | `loop_test.go:368–401` cancels a blocked callback and checks clean scheduler return plus one stop-admission call. | Map only to the operational shutdown cancellation/admission portion; remove REC3/DATA3 durability credit because no checkpoint or durable restart state is inspected. |

These corrections narrow mappings; they do not change tests or requirements.
The source-path audit matched every name in the existing round-5–12 and
round-35 tables to a tracked declaration in the batch's stated package scope;
there were no out-of-scope names. They do not amount to a fresh exhaustive
source review of every assertion description: the complete assertion-boundary
union still needs line-by-line reconciliation against each current test body,
especially package tables where a declaration has multiple scenarios, and
against the operational and acceptance clauses. Current candidate ownership
remains candidate/unresolved, not final suite membership.

**Round-35 clarified 1.1 gate reconciliation (historical checkpoint).** The
round-34 exact tracked declaration, selector path, helper, current harness and
workflow inventories remain valid. Round 35 added a source-level traceability
batch for all 51 `cmd/ncsync` rows that used one particularly broad family
shorthand and checked the stage/profile environment guards against each
invocation's actual mode and disposition.
The clause matrix covers the operational requirements and STO, CAP, REC, DATA,
DEL, RES, CFG and OBS clauses with named source evidence and limitations.
However, the rest of the declaration ledger still uses grouped family labels
and does not yet have a source-audited one-to-one declaration/assertion-to-clause
review; exact set equality is only inventory completeness, not assertion
traceability. Therefore the requirements/evidence and every-test ownership part
of the clarified 1.1 gate was **not complete** at the round-35 checkpoint.

Other gate findings: source/script/profile discovery and current tracked-input
inventory are reconciled; parent-only helper ownership is verified; candidate or
explicitly unresolved owners are recorded without designing final selectors;
relevant selection evidence and exact prior skip reasons are recorded; baseline
timings and profile measurements are reported with environment and uncertainty;
all profile execution, exclusion and unrun states are explicit. Provisional
runner feasibility is honestly assessed but unknown: only one partial hosted
baseline exists, and complete-workflow duration, repeated variance and disk
high-water are not available. Under the dependency clarification this unknown
future complete-workflow proof is not by itself a 1.1 failure and is not a 1.1
pass requirement; an observed incompatibility or missing required fixture is
still a blocker. The publisher full-intent fixture remains a specific unrun
candidate with no directory variant.

No unrun or excluded profile is credited, no coverage is waived, and no final
selector or later full-suite proof is required here. The round-35 checkpoint did
not pass 1.1. Round 36's reconciliation and corrections are recorded above; the
remaining assertion-boundary source audit is still incomplete.

#### Round-36 verification and disposition

Environment: Darwin/arm64, Go 1.27.4. This was documentation and source-review
work; no Go source, test behavior, selectors or runtime profile changed.

| Command / evidence | Result |
|---|---|
| Focused Python crosswalk audit: tracked test declarations versus first cells of round-5–12 and round-35 source-reviewed tables; validate batch package scope | Passed: 44 tracked test files / 286 declarations; round-5–12 tables contain 295 references / 282 unique source-matching names; round 35 contains 51 references (47 overlap, four additional); union is 286/286 with no out-of-scope package names. This verifies names and stated package scope, not assertion correctness. |
| Source review: `cmd/ncsync/loop_test.go` against the three cited round-5 mappings | Passed with three mapping corrections recorded above: DATA1 identity-binding credit removed from classification/state-transition cases; REC3/DATA3 durability credit removed from scheduler cancellation-only case. |
| `sh -n scripts/integration.sh scripts/step12-primitives.sh` | Passed; scripts unchanged. |
| `git diff --check` | Passed after inventory, handoff and progress updates. |
| `golangci-lint run ./...` | Passed on Darwin/arm64; 0 issues. |
| `go vet ./...` | Passed on Darwin/arm64; no findings. |
| `go test -race ./...` | Passed on Darwin/arm64; all package outputs cached. Required common-gate result, not fresh race execution. |
| Darwin and Linux/arm64+integration list-only discovery | Reused prior successful results; no Go sources, tags or selectors changed. Discovery is not body execution. |
| README / tracked examples review | Reused round-35 review; no user-facing behavior changed and no tracked `examples/` directory exists. |
| Real-service/image/privileged/stress profiles, repeated resource matrix, full hosted workflow | Not run/measured this round. Prior execution, exclusion and unrun states remain unchanged; none is promoted or waived. |

**Disposition:** **in progress**, not passed. The round-5–12 and round-35
source-reviewed tables now reconcile by exact declaration name and package
scope to the current 286-name inventory, and three claims were narrowed to
observable behavior. This is not an exhaustive fresh source verification of
every existing assertion description. Next, source-audit the round-6
`internal/audit`, `internal/diagnostics` and `internal/maintenance` assertion
descriptions against their current requirement citations, retaining unsupported
clauses as explicit gaps.
The explicit three-round budget reset through round 38 applies only to ID 1.1;
the reason is incomplete requirement/evidence consolidation, and no gate or
coverage is waived. 1.2 remains gated. **Next eligible: 1.1, same-ID round 37.**

### Round-37 source audit: audit, diagnostics and maintenance crosswalk

The round-6 assertion rows were checked against their current test bodies and
the cited STO/DATA/REC/RES/OBS clauses. The focused source review found three
overclaims and tightened the affected rows rather than rewriting the table:

| Declaration(s) | Source-to-mapping correction or confirmation |
|---|---|
| `TestDirectoryLocalAuditUsesGuardAndQueuesRepairIntegration` | Uses an enrolled directory guard and disk-backed repository to detect a damaged owned file and queue repair; a fake remote errors if called. It does not set/assert a non-owner identity or test group/ACL access or readers. Removed STO4 credit; retained the narrow DATA5 guard/queue claim. |
| `TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration` | The UID 10000 worker creates/owns the fixture root. It demonstrates selected non-root staging and maintenance operations plus a distinct UID/GID capacity consumer, but not STO4 access to a root/ancestor the service does not own. It tests no crash/fault transition or corrupt-state path. Removed DATA3/DATA6 credit for this row; retained RES2/RES4 claims and recorded the STO4/DATA3/DATA6 gaps. |
| `TestStatusSnapshotDoesNotWaitForWriterAndIncludesLogCounters` | Its body attaches a logger and observes a suppressed counter in a local snapshot; it neither blocks a sink nor asserts transition aggregation. Narrowed OBS1–3 to OBS1/OBS3. The blocked-sink latency assertion remains credited only to `TestLoggerNeverWaitsForBlockedOrBrokenSink`. |

The remaining round-6 rows were reviewed at their named assertion boundaries:
local/remote audit tests use fake sources or in-memory repositories; the new
auditor instance reuses the same fake progress store; the cancellation case
preserves only the committed fake cursor; diagnostics use synthetic time/local
sinks; reclaimer restart shares fake repository collaborators while exercising
the test storage cursor; and the future cursor case preserves its file and
prevents cleanup. Their existing limitations remain explicit. In particular,
these tests do not establish periodic audit bandwidth budgets, process/power-loss
durability, host log retention, general quota/inode recovery, or the full STO4,
DATA3/DATA6 contracts. No unsupported requirement was promoted to evidence,
and no test, product behavior, or final leaf assignment changed.
