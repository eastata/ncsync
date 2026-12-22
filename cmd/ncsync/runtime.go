package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"ncsync/internal/audit"
	"ncsync/internal/config"
	"ncsync/internal/controller"
	"ncsync/internal/dav"
	"ncsync/internal/diagnostics"
	"ncsync/internal/maintenance"
	"ncsync/internal/publisher"
	"ncsync/internal/push"
	"ncsync/internal/reconcile"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/transfer"
	"ncsync/internal/volume"
)

const (
	defaultPollInterval     = time.Minute
	defaultFullScanInterval = 24 * time.Hour
	defaultReclaimInterval  = time.Minute
	maintenanceCompactPages = 32
	abandonedScanAge        = 7 * 24 * time.Hour
	indexRecoveryBytes      = int64(1 << 30)
	indexRecoveryInodes     = int64(16)
)

var errStorageSessionRecovery = errors.New("storage session requires recovery")
var errFailedEngineOpenClose = errors.New("failed-open cleanup close failed")

func failedEngineOpen(cause error, close func() error) error {
	closeErr := close()
	if closeErr != nil {
		return errors.Join(cause, closeErr, errFailedEngineOpenClose)
	}
	return errors.Join(cause, closeErr)
}

type commandResult struct {
	ExitCode int
	Message  string
}

type engine struct {
	generation  config.Generation
	guard       *volume.Guard
	repository  *state.Repository
	admission   *resource.Admission
	monitor     *diagnostics.Monitor
	auditBudget int
	client      *dav.Client
	listener    *push.Listener
	reconciler  *reconcile.Reconciler
	auditor     *audit.Auditor
	reclaimer   *maintenance.Reclaimer
	stager      *staging.Manager
	publisher   *publisher.Publisher
	secretMu    sync.Mutex
	secretHash  [sha256.Size]byte
	status      *runtimeStatusStore
	auditGate   *auditGate
}

func runRuntimeCommand(parent context.Context, command string, generation config.Generation) (result commandResult, retErr error) {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch command {
	case "status":
		return readRuntimeStatus(ctx, generation)
	case "serve":
		return serveWithStorageRecovery(ctx, generation)
	case "sync-once":
		instance, err := openEngine(ctx, generation)
		if err != nil {
			return commandResult{}, err
		}
		defer func() { retErr = errors.Join(retErr, instance.close()) }()
		return instance.syncOnce(ctx)
	default:
		return commandResult{}, errors.New("unsupported runtime command")
	}
}

type continuousSession interface {
	serve(context.Context) (commandResult, error)
	close() error
}

func serveWithStorageRecovery(ctx context.Context, generation config.Generation) (commandResult, error) {
	return runContinuousSessions(ctx, func(openCtx context.Context) (continuousSession, error) {
		return openEngine(openCtx, generation)
	}, time.Second, controller.MaximumProbeInterval)
}

// runContinuousSessions keeps serve's process lifetime independent of any one
// guarded storage session. It never opens the replacement until serve has
// stopped and joined its session workers and close has released repository and
// volume handles.
func runContinuousSessions(
	ctx context.Context,
	open func(context.Context) (continuousSession, error),
	minimum, maximum time.Duration,
) (commandResult, error) {
	policy := controller.RetryPolicy{Min: minimum, Max: maximum}
	recovering := false
	for {
		if err := ctx.Err(); err != nil {
			return commandResult{ExitCode: 130, Message: "service stopped while waiting for storage recovery\n"}, nil
		}
		session, err := open(ctx)
		if err != nil {
			if matchLocalFailures(err).failedOpenClose {
				return commandResult{}, fmt.Errorf("open guarded service session: %w", err)
			}
			if ctx.Err() != nil {
				return commandResult{ExitCode: 130, Message: "service stopped while opening storage\n"}, nil
			}
			if !isServeStorageFailure(err) {
				return commandResult{}, fmt.Errorf("open guarded service session: %w", err)
			}
			delay := policy.Next(0)
			slog.Warn(storageRecoveryWarning(err),
				"component", "runtime", "event", "failure", "class", "storage", "retry_after", delay.String())
			recovering = true
			if err := waitForStorageRetry(ctx, delay); err != nil {
				return commandResult{ExitCode: 130, Message: "service stopped while waiting for storage recovery\n"}, nil
			}
			continue
		}
		if recovering {
			slog.Info("storage session recovered; durable publication replay completed",
				"component", "runtime", "event", "recovered")
		}
		policy.Reset()

		result, serveErr := session.serve(ctx)
		closeErr := session.close()
		if ctx.Err() != nil {
			return commandResult{ExitCode: 130, Message: "service stopped; durable unfinished work will resume on the next start\n"}, nil
		}
		if isServeStorageFailure(serveErr) {
			if closeErr != nil {
				return commandResult{}, errors.Join(fmt.Errorf("close failed storage session: %w", closeErr), serveErr)
			}
			delay := policy.Next(0)
			slog.Warn(storageRecoveryWarning(serveErr),
				"component", "runtime", "event", "failure", "class", "storage", "retry_after", delay.String())
			recovering = true
			if err := waitForStorageRetry(ctx, delay); err != nil {
				return commandResult{ExitCode: 130, Message: "service stopped while waiting for storage recovery\n"}, nil
			}
			continue
		}
		if closeErr != nil {
			return commandResult{}, errors.Join(serveErr, fmt.Errorf("close service session: %w", closeErr))
		}
		return result, serveErr
	}
}

func waitForStorageRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func storageRecoveryWarning(err error) string {
	if matchLocalFailures(err).publisher {
		return "publisher recovery required; the storage session will be reopened and durable publication replayed"
	}
	return runtimeFailureDetail(err)
}

func storageRecoveryError(err error) error {
	return fmt.Errorf("%w: %w", errStorageSessionRecovery, err)
}

func isStorageSessionFailure(err error) bool {
	return matchLocalFailures(err).session
}

func isServeStorageFailure(err error) bool {
	matches := matchLocalFailures(err)
	return matches.recovery || matches.session
}

func openEngine(ctx context.Context, generation config.Generation) (*engine, error) {
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Detect())
	if err != nil {
		return nil, fmt.Errorf("derive runtime resource plan: %w", err)
	}
	debug.SetMemoryLimit(plan.GoMemoryLimitBytes)
	guard, err := volume.Open(generation)
	if err != nil {
		return nil, fmt.Errorf("open guarded service volume: %w", err)
	}
	instance := &engine{generation: generation, guard: guard, admission: resource.NewAdmission(plan), monitor: diagnostics.NewMonitor()}
	fail := func(cause error) (*engine, error) {
		return nil, failedEngineOpen(cause, instance.close)
	}
	repositoryOptions := state.Options{CacheKiB: int(plan.CacheTargetBytes / 1024)}
	instance.repository, err = state.OpenRepository(guard, 0, repositoryOptions)
	if err != nil {
		// First use after explicit enrollment may create an index only when the
		// guarded control namespace contains no existing state artifacts. The
		// creator itself refuses corrupt, partial, or mismatched state.
		openErr := err
		instance.repository, err = state.CreateRepository(guard, 0, repositoryOptions)
		if err != nil {
			return fail(fmt.Errorf("open or safely initialize state repository: %w", errors.Join(openErr, err)))
		}
	}
	password, err := config.ReadSecretFile(generation.Source().SecretFile)
	if err != nil {
		return fail(fmt.Errorf("read configured secret file: %w", err))
	}
	instance.secretHash = sha256.Sum256([]byte(password))
	passwordSource := func(context.Context) (string, error) {
		return config.ReadSecretFile(generation.Source().SecretFile)
	}
	instance.client, err = dav.New(dav.Options{
		BaseURL: generation.Source().URL, User: generation.Source().Account, Password: password,
		RemotePath: generation.Source().Root, Conns: int(plan.Requests),
		PasswordSource: passwordSource, Admission: instance.admission,
	})
	if err != nil {
		return fail(fmt.Errorf("create bounded DAV client: %w", err))
	}
	manager, err := staging.NewManager(guard, instance.repository, instance.admission,
		staging.Policy{RecoveryBytes: indexRecoveryBytes, RecoveryInodes: indexRecoveryInodes})
	if err != nil {
		return fail(fmt.Errorf("open private staging manager: %w", err))
	}
	instance.stager = manager
	instance.publisher, err = publisher.New(guard, instance.repository)
	if err != nil {
		return fail(fmt.Errorf("open journaled publisher: %w", err))
	}
	if err := instance.publisher.Replay(ctx); err != nil {
		return fail(fmt.Errorf("replay durable publication intents: %w", err))
	}
	instance.reclaimer, err = maintenance.New(guard, instance.repository, manager, instance.publisher, abandonedScanAge)
	if err != nil {
		return fail(fmt.Errorf("create bounded artifact reclaimer: %w", err))
	}
	transferer, err := transfer.New(instance.client, instance.repository, transfer.ManagerAdapter{Manager: manager}, instance.publisher,
		transfer.Options{Admission: instance.admission, Monitor: instance.monitor, ValidateObservation: instance.validateObservation})
	if err != nil {
		return fail(fmt.Errorf("create validated transfer owner: %w", err))
	}
	instance.reconciler, err = reconcile.New(instance.repository, instance.client, transferer.Process, reconcile.Options{
		Workers: int(plan.Workers), DeleteRemote: generation.Policy().DeleteRemote,
		Publisher: instance.publisher, Directories: instance.publisher, Monitor: instance.monitor,
	})
	if err != nil {
		return fail(fmt.Errorf("create persistent reconciler: %w", err))
	}
	instance.auditBudget = auditBatchBudget(plan.Workers)
	instance.auditor, err = instance.newAuditor(instance.auditBudget)
	if err != nil {
		return fail(fmt.Errorf("create independent content auditor: %w", err))
	}
	return instance, nil
}

func auditBatchBudget(workers int64) int {
	return int(min(int64(16), max(int64(1), workers*2)))
}

func (e *engine) newAuditor(batchSize int) (*audit.Auditor, error) {
	return audit.New(e.repository, audit.GuardedLocalFiles{Guard: e.guard}, e.client,
		audit.Options{Admission: e.admission, BatchSize: batchSize, Monitor: e.monitor})
}

func (e *engine) validateObservation(ctx context.Context, expected state.Entry) error {
	current, found, err := e.repository.GetEntry(ctx, expected.Path)
	if err != nil {
		return err
	}
	if !found || current.Encrypted || current.Kind != expected.Kind || current.RemoteID != expected.RemoteID ||
		current.Validator != expected.Validator || current.RemoteSize != expected.RemoteSize || current.RemoteSizeKnown != expected.RemoteSizeKnown ||
		current.RemoteChecksum != expected.RemoteChecksum || current.ModifiedUnixNano != expected.ModifiedUnixNano {
		return errors.New("file observation changed or became excluded")
	}
	return nil
}

func (e *engine) syncOnce(ctx context.Context) (commandResult, error) {
	return runOneShot(
		ctx,
		e.runMaintenanceBatch,
		e.reconciler.Run,
		e.repository,
		func(batchCtx context.Context, kind int) error {
			_, err := e.auditor.RunBatch(batchCtx, kind)
			return err
		},
		time.Now,
	)
}

type oneShotRepository interface {
	reconciliationSuccessRecorder
	HasWork(context.Context) (bool, error)
	AbsenceCounts(context.Context) (int64, int64, error)
	ExcludedWorkCount(context.Context) (int64, error)
	GetAuditProgress(context.Context, int) (state.AuditProgress, error)
}

func runOneShot(
	ctx context.Context,
	maintenance func(context.Context) (bool, error),
	reconcilePass func(context.Context) error,
	repository oneShotRepository,
	runAuditBatch func(context.Context, int) error,
	now func() time.Time,
) (commandResult, error) {
	if ctx == nil || maintenance == nil || reconcilePass == nil || repository == nil || runAuditBatch == nil || now == nil {
		return commandResult{}, errors.New("one-shot synchronization requires context, maintenance, reconciliation, repository, audits, and clock")
	}

	_, maintenanceErr := maintenance(ctx)
	var reconcileErr error
	if !isServeStorageFailure(maintenanceErr) {
		reconcileErr = runReconciliationSuccessPass(ctx, reconcilePass, repository, now)
	}
	if ctx.Err() != nil {
		// Keep the previous sync-once cancellation classification. Do not start
		// audit batches once reconciliation has observed cancellation.
		return commandResult{ExitCode: 130, Message: "sync-once canceled; completed durable work is retained and unfinished work will resume"}, nil
	}
	var localAuditErr, remoteAuditErr error
	if !isServeStorageFailure(errors.Join(maintenanceErr, reconcileErr)) {
		localAuditErr = runAuditBatch(ctx, state.AuditLocal)
		remoteAuditErr = runAuditBatch(ctx, state.AuditRemote)
	}
	if ctx.Err() != nil {
		return commandResult{ExitCode: 130, Message: "sync-once canceled; completed durable work is retained and unfinished work will resume"}, nil
	}
	err := errors.Join(maintenanceErr, reconcileErr, localAuditErr, remoteAuditErr)

	hasWork, statusErr := repository.HasWork(ctx)
	holds, _, holdErr := repository.AbsenceCounts(ctx)
	excluded, excludedErr := repository.ExcludedWorkCount(ctx)
	localAudit, localStatusErr := repository.GetAuditProgress(ctx, state.AuditLocal)
	remoteAudit, remoteStatusErr := repository.GetAuditProgress(ctx, state.AuditRemote)
	auditStatusErr := errors.Join(localStatusErr, remoteStatusErr)
	if statusErr != nil || holdErr != nil || excludedErr != nil || auditStatusErr != nil {
		return commandResult{}, errors.Join(statusErr, holdErr, excludedErr, auditStatusErr)
	}
	localCoverage := auditCoverage(localAudit, now())
	remoteCoverage := auditCoverage(remoteAudit, now())
	if err != nil || hasWork || holds > 0 {
		parts := []string{"sync-once incomplete"}
		if hasWork {
			parts = append(parts, "unresolved durable work remains")
		}
		if holds > 0 {
			parts = append(parts, fmt.Sprintf("%d deletion confirmation(s) are still held by policy", holds))
		}
		if excluded > 0 {
			parts = append(parts, fmt.Sprintf("%d encrypted/excluded scope(s) remain uncovered", excluded))
		}
		if failed := failedBeyondIncomplete(err); failed || incompleteBlock(err) != "" {
			if failed {
				parts = append(parts, "one or more reconciliation operations failed")
			}
			parts = append(parts, "failure_class="+runtimeErrorClass(err), "failure_detail="+runtimeFailureDetail(err))
		}
		parts = append(parts, "local_scrub="+localCoverage, "remote_byte_audit="+remoteCoverage)
		return commandResult{ExitCode: 3, Message: strings.Join(parts, "; ") + "\n"}, nil
	}
	return commandResult{ExitCode: 0, Message: fmt.Sprintf("sync-once complete; durable reconciliation work is clear; deletion holds=0; local_scrub=%s; remote_byte_audit=%s\n", localCoverage, remoteCoverage)}, nil
}

func (e *engine) serve(ctx context.Context) (commandResult, error) {
	if err := ctx.Err(); err != nil {
		return commandResult{}, err
	}
	// Continuous serving admits one file at a time; sync-once retains the
	// worker-sized bounded batch created by openEngine.
	serveAuditor, err := e.newAuditor(1)
	if err != nil {
		return commandResult{}, fmt.Errorf("create single-entry continuous auditor: %w", err)
	}
	e.auditor = serveAuditor
	serveCtx, stopRuntime := context.WithCancel(ctx)
	defer stopRuntime()
	secretRefresh := func(context.Context) (string, string, error) {
		password, err := config.ReadSecretFile(e.generation.Source().SecretFile)
		if err != nil {
			return "", "", err
		}
		return e.generation.Source().Account, password, nil
	}
	e.listener = push.Start(serveCtx, push.ListenerOptions{
		Discovery:          push.DiscoveryOptions{BaseURL: e.generation.Source().URL, Admission: e.admission},
		RefreshCredentials: secretRefresh, Admission: e.admission,
	})
	e.status = &runtimeStatusStore{monitor: e.monitor}
	e.auditGate = newAuditGate()
	sessionFailure := make(chan error, 3)
	requestStorageRecovery := func(failure error) {
		if !isServeStorageFailure(failure) {
			return
		}
		e.invalidateStorageReadiness()
		select {
		case sessionFailure <- failure:
		default:
		}
		stopRuntime()
	}
	initialStatus, err := e.statusSnapshot(ctx, "starting", "ready", "none")
	if err != nil {
		return commandResult{}, fmt.Errorf("read initial durable status: %w", err)
	}
	e.status.Replace(initialStatus)
	stopStatus, err := startStatusEndpoint(e.guard, e.status)
	if err != nil {
		return commandResult{}, fmt.Errorf("start local status endpoint: %w", err)
	}
	// serve owns these workers: cancellation stops their loops, and this join
	// completes before the session can close its repository and guarded volume.
	var auditWorkers sync.WaitGroup
	for _, kind := range []int{state.AuditLocal, state.AuditRemote} {
		auditWorkers.Add(1)
		go func(auditKind int) {
			defer auditWorkers.Done()
			e.runAuditLoop(serveCtx, auditKind, requestStorageRecovery)
		}(kind)
	}
	auditWorkers.Add(1)
	go func() {
		defer auditWorkers.Done()
		e.runMaintenanceLoop(serveCtx, requestStorageRecovery)
	}()
	err = runScheduler(serveCtx, schedulerOptions{
		Run: func(runCtx context.Context) error {
			recorder := serveReconciliationSuccessRecorder{recorder: e.repository, status: e.status}
			return runServeReconciliationPass(runCtx, e.reconciler.Run, recorder, time.Now,
				e.updateRuntimeStatus)
		}, ScheduleFullScan: e.reconciler.ScheduleFullScan,
		Listener: e.listener,
		Poll:     defaultPollInterval, FullScanInterval: defaultFullScanInterval,
		Logger: slog.Default(), Probe: e.probe, StorageFailure: isServeStorageFailure,
		RefreshCredentials: e.refreshCredentials, RecreateTransports: e.client.CloseIdleConnections,
		StateChanged: func(next controller.State, stateErr error, retry time.Duration) {
			e.recordControllerState(next, stateErr, retry)
			if next == controller.StateStarting || next == controller.StateSyncing {
				e.auditGate.Pause()
			} else {
				e.auditGate.Resume()
			}
			if isServeStorageFailure(stateErr) {
				e.invalidateStorageReadiness()
				return
			}
			// The controller waits for the pass callback while scanner/transfer
			// activities report their own progress and external waits.
			e.monitor.Set(diagnostics.WorkerController, diagnostics.WorkerWaitingExternal)
			progress, readiness, reason := controllerStatus(next, stateErr)
			e.updateRuntimeStatus(context.WithoutCancel(serveCtx), progress, readiness, reason)
		},
	})
	if matchLocalFailures(err).recovery {
		e.invalidateStorageReadiness()
	}
	stopRuntime()
	e.monitor.Set(diagnostics.WorkerController, diagnostics.WorkerStopped)
	auditWorkers.Wait()
	statusErr := stopStatus()
	if e.listener != nil {
		<-e.listener.Done()
	}
	err = joinServeSessionFailure(err, sessionFailure)
	if err != nil {
		return commandResult{}, errors.Join(fmt.Errorf("run continuous synchronization controller: %w", err), statusErr)
	}
	if statusErr != nil {
		return commandResult{}, fmt.Errorf("stop local status endpoint: %w", statusErr)
	}
	return commandResult{ExitCode: 0, Message: "service stopped; durable unfinished work will resume on the next start\n"}, nil
}

func joinServeSessionFailure(schedulerErr error, failures <-chan error) error {
	joined := schedulerErr
	for {
		select {
		case failure, ok := <-failures:
			if !ok {
				if joined == nil {
					return schedulerErr
				}
				return joined
			}
			if failure != nil {
				joined = errors.Join(joined, storageRecoveryError(failure))
			}
		default:
			if joined == nil {
				return schedulerErr
			}
			return joined
		}
	}
}

func (e *engine) invalidateStorageReadiness() {
	if e.status == nil {
		return
	}
	e.status.invalidateRecovery(time.Now())
}

func markStatusUnavailable(status *runtimeStatusStore, reason string) {
	if status == nil {
		return
	}
	status.MarkUnavailable(reason, time.Now())
}

func (e *engine) runAuditLoop(ctx context.Context, kind int, storageFailure func(error)) {
	ticker := time.NewTicker(defaultPollInterval)
	defer ticker.Stop()
	e.runAuditLoopWithTicks(ctx, kind, storageFailure, ticker.C)
}

// runAuditLoopWithTicks owns no scheduler; production owns the minute ticker,
// while tests supply deterministic ticks. The serve caller owns cancellation
// and joining this worker.
func (e *engine) runAuditLoopWithTicks(ctx context.Context, kind int, storageFailure func(error), ticks <-chan time.Time) {
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-ticks:
			if !ok {
				return
			}
		}
		budget := max(1, e.auditBudget)
		for i := 0; i < budget; i++ {
			if ctx.Err() != nil {
				return
			}
			batchCtx, finish, allowed := e.auditGate.Begin(ctx, kind)
			if !allowed {
				break
			}
			result, err := e.auditor.RunBatch(batchCtx, kind)
			finish()
			if err != nil && isServeStorageFailure(err) {
				storageFailure(err)
				return
			}
			if err != nil {
				if ctx.Err() == nil && batchCtx.Err() == nil {
					name := "local"
					if kind == state.AuditRemote {
						name = "remote"
					}
					slog.Warn("independent content audit batch failed", "audit", name, "class", runtimeErrorClass(err))
				}
				break
			}
			if ctx.Err() != nil || result.Examined == 0 || result.CycleComplete {
				if ctx.Err() != nil {
					return
				}
				break
			}
		}
	}
}

func (e *engine) runMaintenanceLoop(ctx context.Context, storageFailure func(error)) {
	ticker := time.NewTicker(defaultReclaimInterval)
	defer ticker.Stop()
	for {
		if _, err := e.runMaintenanceBatch(ctx); err != nil {
			if isServeStorageFailure(err) {
				storageFailure(err)
				return
			}
			if ctx.Err() == nil {
				slog.Warn("bounded maintenance batch failed", "class", runtimeErrorClass(err))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (e *engine) runMaintenanceBatch(ctx context.Context) (bool, error) {
	if e.reclaimer == nil {
		return true, nil
	}
	workerCtx, finish := e.monitor.Begin(ctx, diagnostics.WorkerMaintenance)
	defer finish()
	endWait := diagnostics.Waiting(workerCtx)
	done, reclaimErr := e.reclaimer.RunBatch(workerCtx)
	endWait()
	if reclaimErr == nil {
		diagnostics.MarkProgress(workerCtx)
	}
	err := compactAfterMaintenanceError(reclaimErr, func() error {
		endWait = diagnostics.Waiting(workerCtx)
		_, compactErr := e.repository.Compact(workerCtx, maintenanceCompactPages)
		endWait()
		if compactErr == nil {
			diagnostics.MarkProgress(workerCtx)
		}
		return compactErr
	})
	return done, err
}

func compactAfterMaintenanceError(reclaimErr error, compact func() error) error {
	if isServeStorageFailure(reclaimErr) {
		return reclaimErr
	}
	return errors.Join(reclaimErr, compact())
}

func controllerStatus(next controller.State, err error) (progress, readiness, reason string) {
	reason = "none"
	if err != nil {
		reason = runtimeErrorClass(err)
	}
	switch next {
	case controller.StateStarting:
		return "starting", "unknown", reason
	case controller.StateSyncing:
		return "working", "ready", reason
	case controller.StateIdle:
		return "idle", "ready", reason
	case controller.StateWaiting:
		return "waiting", "degraded", reason
	default:
		return "waiting", "degraded", reason
	}
}

// actionableBlockedReason maps internal failure classes to bounded, finite
// diagnostics. Never include paths or arbitrary external error text in status.
func actionableBlockedReason(reason string) string {
	switch reason {
	case "", "none":
		return "none"
	case "storage", "storage_identity":
		return "verify_storage_root_enrollment_and_writer_exclusion"
	case "storage_io":
		return "verify_storage_access_capacity_and_mount_state"
	case "authentication":
		return "verify_secret_file_and_server_account_permissions"
	case "canceled":
		return "service_is_stopping"
	case "unpublished_local_content":
		return "remove_local_content_not_published_by_ncsync"
	case "excluded_scope":
		return "review_encrypted_or_inaccessible_scope_that_is_not_mirrored"
	default:
		return "verify_server_reachability_storage_capacity_and_service_logs"
	}
}

func reconciliationCoverage(hasWork bool, confirmations, excluded int64, readiness string) string {
	if readiness != "ready" || hasWork || confirmations > 0 || excluded > 0 {
		return "incomplete"
	}
	return "current"
}

func (e *engine) statusSnapshot(ctx context.Context, progress, readiness, reason string) (statusSnapshot, error) {
	if readiness != "ready" && (reason == "" || reason == "none") {
		reason = "dependency_or_internal"
	}
	hasWork, err := e.repository.HasWork(ctx)
	if err != nil {
		return statusSnapshot{}, err
	}
	confirmations, _, err := e.repository.AbsenceCounts(ctx)
	if err != nil {
		return statusSnapshot{}, err
	}
	excluded, err := e.repository.ExcludedWorkCount(ctx)
	if err != nil {
		return statusSnapshot{}, err
	}
	coverage := reconciliationCoverage(hasWork, confirmations, excluded, readiness)
	localAudit, remoteAudit, err := e.auditProgress(ctx)
	if err != nil {
		return statusSnapshot{}, err
	}
	var lastReconciliationSuccessNS int64
	var lastReconciliationSuccessKnown bool
	if readiness != "unavailable" {
		lastReconciliationSuccessNS, lastReconciliationSuccessKnown, err = e.repository.LastReconciliationSuccess(ctx)
		if err != nil {
			return statusSnapshot{}, err
		}
	}
	responseTime := time.Now()
	localCoverage := auditCoverage(localAudit, responseTime)
	remoteCoverage := auditCoverage(remoteAudit, responseTime)
	contentCoverage := combinedAuditCoverage(localCoverage, remoteCoverage)
	if readiness != "ready" {
		contentCoverage = "incomplete"
	}
	return statusSnapshot{GeneratedAt: responseTime, Readiness: readiness, Progress: progress,
		BlockedReason: actionableBlockedReason(reason),
		Workers:       e.monitor.Snapshot(responseTime),
		RetryReason:   reason, ReconciliationCoverage: coverage, ContentAuditCoverage: contentCoverage,
		LocalScrubCoverage: localCoverage, LocalScrubLastCompleteNS: localAudit.LastComplete, LocalScrubCycleEntries: localAudit.CycleSeen,
		LocalScrubCycleMissed: localAudit.CycleMissed, LocalScrubLastMissed: localAudit.LastMissed,
		LocalScrubLastPassNS: auditLastPass(localAudit), RemoteByteAuditLastPassNS: auditLastPass(remoteAudit),
		RemoteByteAuditCoverage: remoteCoverage, RemoteByteAuditLastCompleteNS: remoteAudit.LastComplete,
		RemoteByteAuditCycleEntries: remoteAudit.CycleSeen, RemoteByteAuditCycleMissed: remoteAudit.CycleMissed,
		RemoteByteAuditLastMissed: remoteAudit.LastMissed,
		UnresolvedDurableWork:     hasWork, DeletionConfirmations: confirmations, ExcludedScopes: excluded,
		ReconciliationSuccessNS: lastReconciliationSuccessNS, ReconciliationSuccessKnown: lastReconciliationSuccessKnown}, nil
}

func (e *engine) auditProgress(ctx context.Context) (state.AuditProgress, state.AuditProgress, error) {
	local, err := e.repository.GetAuditProgress(ctx, state.AuditLocal)
	if err != nil {
		return state.AuditProgress{}, state.AuditProgress{}, err
	}
	remote, err := e.repository.GetAuditProgress(ctx, state.AuditRemote)
	if err != nil {
		return state.AuditProgress{}, state.AuditProgress{}, err
	}
	return local, remote, nil
}

// auditLastPass is when the latest full pass finished, verified or not. During a
// later pass the cycle start still holds that time. Zero means none has.
func auditLastPass(progress state.AuditProgress) int64 {
	if progress.LastComplete == 0 && progress.LastMissed == 0 {
		return 0
	}
	return progress.CycleStarted
}

func auditCoverage(progress state.AuditProgress, now time.Time) string {
	if progress.CycleMissed > 0 || progress.LastMissed > 0 {
		return "incomplete"
	}
	if progress.CycleStarted > now.UnixNano() || progress.LastComplete > now.UnixNano() {
		return "incomplete"
	}
	if progress.CursorValid {
		return "in_progress"
	}
	if progress.LastComplete == 0 {
		return "pending"
	}
	if now.Sub(time.Unix(0, progress.LastComplete)) > 30*24*time.Hour {
		return "stale"
	}
	return "current"
}

func combinedAuditCoverage(local, remote string) string {
	if local == "current" && remote == "current" {
		return "current"
	}
	if local == "pending" && remote == "pending" {
		return "pending"
	}
	return "incomplete"
}

func (e *engine) updateRuntimeStatus(ctx context.Context, progress, readiness, reason string) {
	if e.status == nil {
		return
	}
	_ = e.refreshRuntimeStatus(ctx, progress, readiness, reason, e.statusSnapshot)
}

type runtimeStatusSnapshotFunc func(context.Context, string, string, string) (statusSnapshot, error)

func (e *engine) refreshRuntimeStatus(
	ctx context.Context,
	progress, readiness, reason string,
	refresh runtimeStatusSnapshotFunc,
) error {
	if e.status == nil {
		return nil
	}
	if refresh == nil {
		return errors.New("runtime status refresh requires a snapshot reader")
	}
	snapshot, err := refresh(ctx, progress, readiness, reason)
	if err != nil {
		slog.Warn("could not refresh durable status snapshot", "class", runtimeErrorClass(err))
		markStatusUnavailable(e.status, runtimeErrorClass(err))
		return err
	}
	e.status.Replace(snapshot)
	return nil
}

func (e *engine) refreshCredentials(context.Context) (bool, error) {
	password, err := config.ReadSecretFile(e.generation.Source().SecretFile)
	if err != nil {
		return false, err
	}
	hash := sha256.Sum256([]byte(password))
	e.secretMu.Lock()
	changed := hash != e.secretHash
	e.secretHash = hash
	e.secretMu.Unlock()
	return changed, nil
}

func (e *engine) probe(ctx context.Context) error {
	probeCtx, finish := e.monitor.Begin(ctx, diagnostics.WorkerController)
	defer finish()
	if _, err := e.guard.Capacity(); err != nil {
		return err
	}
	return e.client.ListTo(probeCtx, "", 0, func(dav.Entry) error {
		diagnostics.MarkProgress(probeCtx)
		return nil
	})
}

func (e *engine) close() error {
	var errs []error
	if e.listener != nil {
		<-e.listener.Done()
	}
	if e.client != nil {
		e.client.CloseIdleConnections()
	}
	if e.repository != nil {
		errs = append(errs, e.repository.Close())
	}
	if e.guard != nil {
		errs = append(errs, e.guard.Close())
	}
	return errors.Join(errs...)
}

func (e *engine) recordControllerState(state controller.State, err error, retry time.Duration) {
	slog.Debug("runtime state changed", "state", state, "class", runtimeErrorClass(err), "retry_after", retry.String())
}

type statusSnapshot struct {
	GeneratedAt                   time.Time                  `json:"generated_at"`
	Readiness                     string                     `json:"readiness"`
	Progress                      string                     `json:"progress"`
	RetryReason                   string                     `json:"retry_reason"`
	BlockedReason                 string                     `json:"blocked_reason"`
	ReconciliationCoverage        string                     `json:"reconciliation_coverage"`
	ContentAuditCoverage          string                     `json:"content_audit_coverage"`
	LocalScrubCoverage            string                     `json:"local_scrub_coverage"`
	LocalScrubLastCompleteNS      int64                      `json:"local_scrub_last_complete_unix_nano"`
	LocalScrubCycleEntries        int64                      `json:"local_scrub_cycle_entries"`
	LocalScrubCycleMissed         int64                      `json:"local_scrub_cycle_missed"`
	LocalScrubLastMissed          int64                      `json:"local_scrub_last_missed"`
	LocalScrubLastPassNS          int64                      `json:"local_scrub_last_pass_unix_nano"`
	RemoteByteAuditLastPassNS     int64                      `json:"remote_byte_audit_last_pass_unix_nano"`
	RemoteByteAuditCoverage       string                     `json:"remote_byte_audit_coverage"`
	RemoteByteAuditLastCompleteNS int64                      `json:"remote_byte_audit_last_complete_unix_nano"`
	RemoteByteAuditCycleEntries   int64                      `json:"remote_byte_audit_cycle_entries"`
	RemoteByteAuditCycleMissed    int64                      `json:"remote_byte_audit_cycle_missed"`
	RemoteByteAuditLastMissed     int64                      `json:"remote_byte_audit_last_missed"`
	UnresolvedDurableWork         bool                       `json:"unresolved_durable_work"`
	DeletionConfirmations         int64                      `json:"deletion_confirmations"`
	ExcludedScopes                int64                      `json:"excluded_scopes"`
	SyncUnconfirmedSeconds        *int64                     `json:"sync_unconfirmed_seconds"`
	Workers                       []diagnostics.WorkerSignal `json:"workers"`

	ReconciliationSuccessNS    int64 `json:"-"`
	ReconciliationSuccessKnown bool  `json:"-"`
}

type runtimeStatusStore struct {
	mu                      sync.RWMutex
	snapshot                statusSnapshot
	monitor                 *diagnostics.Monitor
	now                     func() time.Time
	recordingReconciliation bool
	reconciliationFailed    bool
	recoveryInvalidated     bool
}

func (s *runtimeStatusStore) Replace(snapshot statusSnapshot) {
	s.mu.Lock()
	if s.recordingReconciliation || s.reconciliationFailed || s.recoveryInvalidated {
		clearReconciliationEvidence(&snapshot)
	}
	if s.reconciliationFailed {
		applyReconciliationFailure(&snapshot)
	}
	if s.recoveryInvalidated {
		applyRecoveryInvalidation(&snapshot)
	}
	s.snapshot = snapshot
	s.mu.Unlock()
}

func (s *runtimeStatusStore) Snapshot() statusSnapshot {
	s.mu.RLock()
	snapshot := s.snapshot
	recording := s.recordingReconciliation
	failed := s.reconciliationFailed
	recoveryInvalidated := s.recoveryInvalidated
	s.mu.RUnlock()
	if recording || failed || recoveryInvalidated {
		clearReconciliationEvidence(&snapshot)
	}
	if failed {
		applyReconciliationFailure(&snapshot)
	}
	if recoveryInvalidated {
		applyRecoveryInvalidation(&snapshot)
	}
	now := time.Now
	if s.now != nil {
		now = s.now
	}
	responseTime := now()
	snapshot.GeneratedAt = responseTime
	snapshot.SyncUnconfirmedSeconds = reconciliationSuccessAgeSeconds(
		snapshot.ReconciliationSuccessNS, snapshot.ReconciliationSuccessKnown, responseTime,
	)
	if s.monitor != nil {
		snapshot.Workers = s.monitor.Snapshot(responseTime)
	}
	return snapshot
}

func (s *runtimeStatusStore) beginReconciliationRecord() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reconciliationFailed || s.recoveryInvalidated {
		return false
	}
	s.recordingReconciliation = true
	clearReconciliationEvidence(&s.snapshot)
	return true
}

func (s *runtimeStatusStore) finishReconciliationRecord() {
	s.mu.Lock()
	if !s.reconciliationFailed && !s.recoveryInvalidated {
		s.recordingReconciliation = false
	}
	s.mu.Unlock()
}

func (s *runtimeStatusStore) failReconciliationRecord() {
	s.mu.Lock()
	s.recordingReconciliation = false
	s.reconciliationFailed = true
	applyReconciliationFailure(&s.snapshot)
	s.mu.Unlock()
}

func (s *runtimeStatusStore) MarkUnavailable(reason string, generatedAt time.Time) {
	s.mu.Lock()
	s.snapshot.GeneratedAt = generatedAt
	s.snapshot.Readiness = "unavailable"
	s.snapshot.Progress = "waiting"
	s.snapshot.RetryReason = reason
	s.snapshot.BlockedReason = actionableBlockedReason(reason)
	s.snapshot.ReconciliationCoverage = "incomplete"
	s.snapshot.ContentAuditCoverage = "incomplete"
	clearReconciliationEvidence(&s.snapshot)
	if s.reconciliationFailed {
		applyReconciliationFailure(&s.snapshot)
	}
	if s.recoveryInvalidated {
		applyRecoveryInvalidation(&s.snapshot)
	}
	s.mu.Unlock()
}

func (s *runtimeStatusStore) invalidateRecovery(generatedAt time.Time) {
	s.mu.Lock()
	s.recoveryInvalidated = true
	s.snapshot.GeneratedAt = generatedAt
	applyRecoveryInvalidation(&s.snapshot)
	s.mu.Unlock()
}

func clearReconciliationEvidence(snapshot *statusSnapshot) {
	snapshot.ReconciliationSuccessNS = 0
	snapshot.ReconciliationSuccessKnown = false
	snapshot.SyncUnconfirmedSeconds = nil
}

func applyReconciliationFailure(snapshot *statusSnapshot) {
	clearReconciliationEvidence(snapshot)
	snapshot.Readiness = "unavailable"
	snapshot.Progress = "waiting"
	snapshot.RetryReason = "storage"
	snapshot.BlockedReason = actionableBlockedReason("storage")
	snapshot.ReconciliationCoverage = "incomplete"
	snapshot.ContentAuditCoverage = "incomplete"
}

func applyRecoveryInvalidation(snapshot *statusSnapshot) {
	clearReconciliationEvidence(snapshot)
	snapshot.Readiness = "unavailable"
	snapshot.Progress = "waiting"
	snapshot.RetryReason = "storage"
	snapshot.BlockedReason = actionableBlockedReason("storage")
	snapshot.ReconciliationCoverage = "incomplete"
	snapshot.ContentAuditCoverage = "incomplete"
}

func startStatusEndpoint(guard *volume.Guard, status *runtimeStatusStore) (func() error, error) {
	listener, cleanup, err := volume.ListenDirectoryStatusEndpoint(guard)
	if err != nil {
		return nil, err
	}
	return serveStatusEndpoint(listener, cleanup, status)
}

func serveStatusEndpoint(listener net.Listener, cleanup func() error, status *runtimeStatusStore) (func() error, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			writer.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("Cache-Control", "no-store")
		if err := json.NewEncoder(writer).Encode(status.Snapshot()); err != nil {
			slog.Debug("local status response write failed", "class", "local_io")
		}
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(listener) }()
	stop := func() error {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		shutdownErr := server.Shutdown(shutdownCtx)
		if shutdownErr != nil {
			shutdownErr = errors.Join(shutdownErr, server.Close())
		}
		serveErr := <-serveDone
		if errors.Is(serveErr, http.ErrServerClosed) {
			serveErr = nil
		}
		removeErr := cleanup()
		return errors.Join(shutdownErr, serveErr, removeErr)
	}
	return stop, nil
}

func readRuntimeStatus(ctx context.Context, generation config.Generation) (result commandResult, retErr error) {
	if snapshot, err := queryStatusEndpoint(ctx, generation); err == nil {
		return encodeStatus(snapshot)
	}
	guard, err := volume.Open(generation)
	if err != nil {
		return commandResult{}, fmt.Errorf("open guarded service volume for status: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, guard.Close()) }()
	repository, err := state.OpenInspectionRepository(guard, 0, state.Options{})
	if err != nil {
		return commandResult{}, fmt.Errorf("inspect existing state repository for status: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, repository.Close()) }()
	hasWork, err := repository.HasWork(ctx)
	if err != nil {
		return commandResult{}, err
	}
	confirmations, _, err := repository.AbsenceCounts(ctx)
	if err != nil {
		return commandResult{}, err
	}
	excluded, err := repository.ExcludedWorkCount(ctx)
	if err != nil {
		return commandResult{}, err
	}
	coverage := reconciliationCoverage(hasWork, confirmations, excluded, "ready")
	localAudit, err := repository.GetAuditProgress(ctx, state.AuditLocal)
	if err != nil {
		return commandResult{}, err
	}
	remoteAudit, err := repository.GetAuditProgress(ctx, state.AuditRemote)
	if err != nil {
		return commandResult{}, err
	}
	lastReconciliationSuccessNS, lastReconciliationSuccessKnown, err := repository.LastReconciliationSuccess(ctx)
	if err != nil {
		return commandResult{}, err
	}
	responseTime := time.Now()
	localCoverage := auditCoverage(localAudit, responseTime)
	remoteCoverage := auditCoverage(remoteAudit, responseTime)
	snapshot := statusSnapshot{GeneratedAt: responseTime, Readiness: "ready", Progress: "not_running",
		RetryReason: "none", BlockedReason: "none",
		ReconciliationCoverage: coverage, ContentAuditCoverage: combinedAuditCoverage(localCoverage, remoteCoverage),
		LocalScrubCoverage: localCoverage, LocalScrubLastCompleteNS: localAudit.LastComplete,
		LocalScrubCycleEntries: localAudit.CycleSeen, LocalScrubCycleMissed: localAudit.CycleMissed, LocalScrubLastMissed: localAudit.LastMissed,
		LocalScrubLastPassNS: auditLastPass(localAudit), RemoteByteAuditLastPassNS: auditLastPass(remoteAudit),
		RemoteByteAuditCoverage: remoteCoverage, RemoteByteAuditLastCompleteNS: remoteAudit.LastComplete,
		RemoteByteAuditCycleEntries: remoteAudit.CycleSeen, RemoteByteAuditCycleMissed: remoteAudit.CycleMissed,
		RemoteByteAuditLastMissed: remoteAudit.LastMissed,
		UnresolvedDurableWork:     hasWork, DeletionConfirmations: confirmations, ExcludedScopes: excluded,
		ReconciliationSuccessNS: lastReconciliationSuccessNS, ReconciliationSuccessKnown: lastReconciliationSuccessKnown,
		SyncUnconfirmedSeconds: reconciliationSuccessAgeSeconds(lastReconciliationSuccessNS, lastReconciliationSuccessKnown, responseTime)}
	return encodeStatus(snapshot)
}

func queryStatusEndpoint(parent context.Context, generation config.Generation) (snapshot statusSnapshot, retErr error) {
	return queryStatusWithDial(parent, func(ctx context.Context) (net.Conn, error) {
		return volume.DialDirectoryStatusEndpoint(ctx, generation)
	})
}

func queryStatusWithDial(parent context.Context, dial func(context.Context) (net.Conn, error)) (snapshot statusSnapshot, retErr error) {
	ctx, cancel := context.WithTimeout(parent, 750*time.Millisecond)
	defer cancel()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) }}
	client := &http.Client{Transport: transport, Timeout: 750 * time.Millisecond}
	defer transport.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://ncsync/status", nil)
	if err != nil {
		return statusSnapshot{}, err
	}
	response, err := client.Do(request)
	if err != nil {
		return statusSnapshot{}, err
	}
	defer func() { retErr = errors.Join(retErr, response.Body.Close()) }()
	if response.StatusCode != http.StatusOK {
		return statusSnapshot{}, fmt.Errorf("status endpoint returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 16<<10+1))
	if err != nil || len(data) > 16<<10 {
		return statusSnapshot{}, errors.Join(errors.New("status response is incomplete or over limit"), err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return statusSnapshot{}, fmt.Errorf("decode bounded local status: %w", err)
	}
	return snapshot, nil
}

func encodeStatus(snapshot statusSnapshot) (commandResult, error) {
	data, err := json.Marshal(snapshot)
	if err != nil {
		return commandResult{}, fmt.Errorf("encode bounded runtime status: %w", err)
	}
	return commandResult{Message: string(data) + "\n"}, nil
}

func runtimeErrorClass(err error) string {
	if err == nil {
		return "none"
	}
	matches := matchLocalFailures(err)
	switch {
	case hasLocalVolumeFailure(err, volume.ErrIdentity, volume.ErrNotEnrolled, volume.ErrUnsupported, volume.ErrLocked):
		return "storage_identity"
	case matches.capacity || matches.fileTooLarge || matches.quota || matches.permission || matches.io || matches.session:
		return "storage_io"
	case errors.Is(err, dav.ErrAuth), errors.Is(err, push.ErrAuthentication):
		return "authentication"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "canceled"
	case hasUnpublishedContent(err):
		return "unpublished_local_content"
	case incompleteBlock(err) == reconcile.BlockExcluded:
		return "excluded_scope"
	default:
		return "dependency_or_internal"
	}
}

func hasLocalVolumeFailure(err error, sentinels ...error) bool {
	if err == nil {
		return false
	}
	pending := []error{err}
	visited := 0
	for len(pending) > 0 && visited < maxFailureTreeNodes {
		last := len(pending) - 1
		current := pending[last]
		pending = pending[:last]
		if current == nil {
			continue
		}
		visited++
		if isRemoteFailureBoundary(current) {
			continue
		}
		for _, sentinel := range sentinels {
			if sameError(current, sentinel) {
				return true
			}
		}
		if joined, ok := current.(interface{ Unwrap() []error }); ok {
			children := joined.Unwrap()
			remaining := maxFailureTreeNodes - visited - len(pending)
			if remaining > 0 {
				if len(children) > remaining {
					children = children[:remaining]
				}
				pending = append(pending, children...)
			}
			continue
		}
		if wrapped, ok := current.(interface{ Unwrap() error }); ok {
			pending = append(pending, wrapped.Unwrap())
		}
	}
	return false
}

func renderRuntimeFailure(err error) string {
	message := "runtime unavailable: " + runtimeErrorClass(err)
	switch runtimeErrorClass(err) {
	case "storage_identity":
		message += "; verify the configured storage root, enrollment descriptor, and exclusive writer lock"
	case "storage_io":
		message += "; verify storage access, free capacity, and mount availability"
	case "authentication":
		message += "; verify the protected app-password file and server account permissions"
	default:
		message += "; verify server reachability, dependency health, and service logs"
	}
	if detail := runtimeFailureDetail(err); detail != "" {
		message += "; failure_detail=" + detail
	}
	return message + "\n"
}
