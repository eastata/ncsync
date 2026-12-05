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

type commandResult struct {
	ExitCode int
	Message  string
}

type runtimeCommand func(context.Context, string, config.Generation) (commandResult, error)

type engine struct {
	generation config.Generation
	guard      *volume.Guard
	repository *state.Repository
	admission  *resource.Admission
	monitor    *diagnostics.Monitor
	client     *dav.Client
	listener   *push.Listener
	reconciler *reconcile.Reconciler
	auditor    *audit.Auditor
	reclaimer  *maintenance.Reclaimer
	stager     *staging.Manager
	publisher  *publisher.Publisher
	secretMu   sync.Mutex
	secretHash [sha256.Size]byte
	status     *runtimeStatusStore
	auditGate  *auditGate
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
			if ctx.Err() != nil {
				return commandResult{ExitCode: 130, Message: "service stopped while opening storage\n"}, nil
			}
			if !isStorageSessionFailure(err) {
				return commandResult{}, fmt.Errorf("open guarded service session: %w", err)
			}
			slog.Warn("storage session unavailable; bounded recovery probe scheduled", "class", runtimeErrorClass(err))
			recovering = true
			if err := waitForStorageRetry(ctx, policy.Next(0)); err != nil {
				return commandResult{ExitCode: 130, Message: "service stopped while waiting for storage recovery\n"}, nil
			}
			continue
		}
		if recovering {
			slog.Info("storage session recovered; durable publication replay completed")
		}
		policy.Reset()

		result, serveErr := session.serve(ctx)
		closeErr := session.close()
		if ctx.Err() != nil {
			return commandResult{ExitCode: 130, Message: "service stopped; durable unfinished work will resume on the next start\n"}, nil
		}
		if errors.Is(serveErr, errStorageSessionRecovery) || isStorageSessionFailure(serveErr) {
			if closeErr != nil {
				return commandResult{}, errors.Join(fmt.Errorf("close failed storage session: %w", closeErr), serveErr)
			}
			slog.Warn("storage session stopped; bounded recovery probe scheduled", "class", runtimeErrorClass(serveErr))
			recovering = true
			if err := waitForStorageRetry(ctx, policy.Next(0)); err != nil {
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

func storageRecoveryError(err error) error {
	return fmt.Errorf("%w: %w", errStorageSessionRecovery, err)
}

func isStorageSessionFailure(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, volume.ErrIdentity) || errors.Is(err, volume.ErrLocked) {
		return true
	}
	for _, storageErr := range []error{
		syscall.EIO, syscall.EROFS, syscall.EACCES, syscall.EPERM,
		syscall.ENOSPC, syscall.EDQUOT, syscall.ENODEV, syscall.ENOTCONN,
		syscall.ESTALE, syscall.ENOENT,
	} {
		if errors.Is(err, storageErr) {
			return true
		}
	}
	return false
}

func openEngine(ctx context.Context, generation config.Generation) (*engine, error) {
	return openEngineWithReplay(ctx, generation, func(ctx context.Context, instance *publisher.Publisher) error {
		return instance.Replay(ctx)
	})
}

// openEngineWithReplay keeps replay inside the storage-session construction and
// close boundary while allowing lifecycle tests to control that boundary.
func openEngineWithReplay(
	ctx context.Context,
	generation config.Generation,
	replay func(context.Context, *publisher.Publisher) error,
) (*engine, error) {
	processStarted := time.Now()
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Detect())
	if err != nil {
		return nil, fmt.Errorf("derive runtime resource plan: %w", err)
	}
	debug.SetMemoryLimit(plan.GoMemoryLimitBytes)
	guard, err := volume.Open(generation)
	if err != nil {
		return nil, fmt.Errorf("open guarded service volume: %w", err)
	}
	instance := &engine{generation: generation, guard: guard, admission: resource.NewAdmission(plan), monitor: diagnostics.NewMonitor(nil)}
	fail := func(cause error) (*engine, error) {
		return nil, errors.Join(cause, instance.close())
	}
	repositoryOptions := state.Options{CacheKiB: int(plan.CacheTargetBytes / 1024)}
	instance.repository, err = state.OpenRepository(guard, 0, repositoryOptions)
	if err != nil {
		// First use after explicit enrollment may create an index only when the
		// guarded control namespace contains no existing state artifacts. The
		// creator itself refuses corrupt, partial, or mismatched state.
		instance.repository, err = state.CreateRepository(guard, 0, repositoryOptions)
		if err != nil {
			return fail(fmt.Errorf("open or safely initialize state repository: %w", err))
		}
	}
	if err := instance.repository.Migrate(ctx); err != nil {
		return fail(fmt.Errorf("migrate guarded state repository: %w", err))
	}
	cutoff := processStarted.Add(-abandonedScanAge).UnixNano()
	if cutoff < 0 {
		cutoff = 0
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
	if replay == nil {
		replay = func(ctx context.Context, instance *publisher.Publisher) error {
			return instance.Replay(ctx)
		}
	}
	if err := replay(ctx, instance.publisher); err != nil {
		return fail(fmt.Errorf("replay durable publication intents: %w", err))
	}
	instance.reclaimer, err = maintenance.New(guard, instance.repository, manager, instance.publisher, cutoff)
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
	auditBatch := int(min(int64(16), max(int64(1), plan.Workers*2)))
	instance.auditor, err = audit.New(instance.repository, audit.GuardedLocalFiles{Guard: guard}, instance.client,
		audit.Options{Admission: instance.admission, BatchSize: auditBatch, Monitor: instance.monitor})
	if err != nil {
		return fail(fmt.Errorf("create independent content auditor: %w", err))
	}
	return instance, nil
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
	_, maintenanceErr := e.runMaintenanceBatch(ctx)
	err := errors.Join(maintenanceErr, e.runWorkPass(ctx))
	if ctx.Err() != nil {
		return commandResult{ExitCode: 130, Message: "sync-once canceled; completed durable work is retained and unfinished work will resume"}, nil
	}
	hasWork, statusErr := e.repository.HasWork(ctx)
	holds, _, holdErr := e.repository.AbsenceCounts(ctx)
	excluded, excludedErr := e.repository.ExcludedWorkCount(ctx)
	localAudit, remoteAudit, auditStatusErr := e.auditProgress(ctx)
	if statusErr != nil || holdErr != nil || excludedErr != nil || auditStatusErr != nil {
		return commandResult{}, errors.Join(statusErr, holdErr, excludedErr, auditStatusErr)
	}
	localCoverage := auditCoverage(localAudit, time.Now())
	remoteCoverage := auditCoverage(remoteAudit, time.Now())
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
		if err != nil && err != reconcile.ErrIncomplete {
			parts = append(parts, "one or more reconciliation operations failed", "failure_class="+runtimeErrorClass(err))
		}
		parts = append(parts, "local_scrub="+localCoverage, "remote_byte_audit="+remoteCoverage)
		return commandResult{ExitCode: 3, Message: strings.Join(parts, "; ") + "\n"}, nil
	}
	return commandResult{ExitCode: 0, Message: fmt.Sprintf("sync-once complete; durable reconciliation work is clear; deletion holds=0; local_scrub=%s; remote_byte_audit=%s\n", localCoverage, remoteCoverage)}, nil
}

func (e *engine) runWorkPass(ctx context.Context) error {
	reconcileErr := e.reconciler.Run(ctx)
	if err := ctx.Err(); err != nil {
		return errors.Join(reconcileErr, err)
	}
	_, localErr := e.auditor.RunBatch(ctx, state.AuditLocal)
	_, remoteErr := e.auditor.RunBatch(ctx, state.AuditRemote)
	return errors.Join(reconcileErr, localErr, remoteErr)
}

func (e *engine) serve(ctx context.Context) (commandResult, error) {
	if err := ctx.Err(); err != nil {
		return commandResult{}, err
	}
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
	sessionFailure := make(chan error, 1)
	requestStorageRecovery := func(failure error) {
		if !isStorageSessionFailure(failure) {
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
	stopStatus, err := startStatusEndpoint(e.generation, e.guard, e.status)
	if err != nil {
		return commandResult{}, fmt.Errorf("start local status endpoint: %w", err)
	}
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
			e.updateRuntimeStatus(runCtx, "working", "ready", "none")
			runErr := e.reconciler.Run(runCtx)
			e.updateRuntimeStatus(context.WithoutCancel(runCtx), "idle", "ready", runtimeErrorClass(runErr))
			return runErr
		}, ScheduleFullScan: e.reconciler.ScheduleFullScan,
		Listener: e.listener, PushMode: config.PushModeAuto,
		Poll: defaultPollInterval, FullScanInterval: defaultFullScanInterval,
		Logger: slog.Default(), Probe: e.probe, StorageFailure: isStorageSessionFailure,
		RefreshCredentials: e.refreshCredentials, RecreateTransports: e.client.CloseIdleConnections,
		StateChanged: func(next controller.State, stateErr error, retry time.Duration) {
			e.recordControllerState(next, stateErr, retry)
			if next == controller.StateStarting || next == controller.StateSyncing {
				e.auditGate.Pause()
			} else {
				e.auditGate.Resume()
			}
			if isStorageSessionFailure(stateErr) {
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
	if errors.Is(err, errStorageSessionRecovery) {
		e.invalidateStorageReadiness()
	}
	stopRuntime()
	e.monitor.Set(diagnostics.WorkerController, diagnostics.WorkerStopped)
	auditWorkers.Wait()
	statusErr := stopStatus()
	if e.listener != nil {
		<-e.listener.Done()
	}
	select {
	case failure := <-sessionFailure:
		err = storageRecoveryError(failure)
	default:
	}
	if err != nil {
		return commandResult{}, errors.Join(fmt.Errorf("run continuous synchronization controller: %w", err), statusErr)
	}
	if statusErr != nil {
		return commandResult{}, fmt.Errorf("stop local status endpoint: %w", statusErr)
	}
	return commandResult{ExitCode: 0, Message: "service stopped; durable unfinished work will resume on the next start\n"}, nil
}

func (e *engine) invalidateStorageReadiness() {
	if e.status == nil {
		return
	}
	markStatusUnavailable(e.status, "storage")
}

func markStatusUnavailable(status *runtimeStatusStore, reason string) {
	if status == nil {
		return
	}
	snapshot := status.Snapshot()
	snapshot.GeneratedAt = time.Now()
	snapshot.Readiness = "unavailable"
	snapshot.Progress = "waiting"
	snapshot.RetryReason = reason
	snapshot.BlockedReason = actionableBlockedReason(reason)
	snapshot.ReconciliationCoverage = "incomplete"
	snapshot.ContentAuditCoverage = "incomplete"
	status.Replace(snapshot)
}

func (e *engine) runAuditLoop(ctx context.Context, kind int, storageFailure func(error)) {
	ticker := time.NewTicker(defaultPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		batchCtx, finish, allowed := e.auditGate.Begin(ctx, kind)
		if !allowed {
			continue
		}
		_, err := e.auditor.RunBatch(batchCtx, kind)
		finish()
		if err != nil && isStorageSessionFailure(err) {
			storageFailure(err)
			return
		}
		if err != nil && ctx.Err() == nil && batchCtx.Err() == nil {
			name := "local"
			if kind == state.AuditRemote {
				name = "remote"
			}
			slog.Warn("independent content audit batch failed", "audit", name, "class", runtimeErrorClass(err))
		}
	}
}

func (e *engine) runMaintenanceLoop(ctx context.Context, storageFailure func(error)) {
	ticker := time.NewTicker(defaultReclaimInterval)
	defer ticker.Stop()
	for {
		if _, err := e.runMaintenanceBatch(ctx); err != nil && ctx.Err() == nil {
			if isStorageSessionFailure(err) {
				storageFailure(err)
				return
			}
			slog.Warn("bounded maintenance batch failed", "class", runtimeErrorClass(err))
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
	endWait = diagnostics.Waiting(workerCtx)
	_, compactErr := e.repository.Compact(workerCtx, maintenanceCompactPages)
	endWait()
	if compactErr == nil {
		diagnostics.MarkProgress(workerCtx)
	}
	return done, errors.Join(reclaimErr, compactErr)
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
	case controller.StateBlocked:
		return "blocked", "blocked", reason
	default:
		return "waiting", "degraded", reason
	}
}

func storageAssurance(mode config.StorageMode) string {
	switch mode {
	case config.StorageModeDedicated:
		return "dedicated_mount_verified"
	case config.StorageModeDirectory:
		return "directory_identity_only"
	default:
		return "unavailable"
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
	localCoverage := auditCoverage(localAudit, time.Now())
	remoteCoverage := auditCoverage(remoteAudit, time.Now())
	contentCoverage := combinedAuditCoverage(localCoverage, remoteCoverage)
	if readiness != "ready" {
		contentCoverage = "incomplete"
	}
	return statusSnapshot{GeneratedAt: time.Now(), StorageMode: string(e.generation.Storage().Mode),
		StorageAssurance: storageAssurance(e.generation.Storage().Mode), Readiness: readiness, Progress: progress,
		BlockedReason: actionableBlockedReason(reason),
		Workers:       e.monitor.Snapshot(time.Now()).Workers,
		RetryReason:   reason, ReconciliationCoverage: coverage, ContentAuditCoverage: contentCoverage,
		LocalScrubCoverage: localCoverage, LocalScrubLastCompleteNS: localAudit.LastComplete, LocalScrubCycleEntries: localAudit.CycleSeen,
		LocalScrubCycleMissed: localAudit.CycleMissed, LocalScrubLastMissed: localAudit.LastMissed,
		RemoteByteAuditCoverage: remoteCoverage, RemoteByteAuditLastCompleteNS: remoteAudit.LastComplete,
		RemoteByteAuditCycleEntries: remoteAudit.CycleSeen, RemoteByteAuditCycleMissed: remoteAudit.CycleMissed,
		RemoteByteAuditLastMissed: remoteAudit.LastMissed,
		UnresolvedDurableWork:     hasWork, DeletionConfirmations: confirmations, ExcludedScopes: excluded}, nil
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
	snapshot, err := e.statusSnapshot(ctx, progress, readiness, reason)
	if err != nil {
		slog.Warn("could not refresh durable status snapshot", "class", runtimeErrorClass(err))
		markStatusUnavailable(e.status, runtimeErrorClass(err))
		return
	}
	e.status.Replace(snapshot)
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
	if err == nil {
		slog.Debug("runtime state changed", "state", state)
		return
	}
	slog.Warn("runtime work is waiting for recovery", "state", state, "class", runtimeErrorClass(err), "retry_in", retry)
}

type statusSnapshot struct {
	GeneratedAt                   time.Time                  `json:"generated_at"`
	StorageMode                   string                     `json:"storage_mode"`
	StorageAssurance              string                     `json:"storage_assurance"`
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
	RemoteByteAuditCoverage       string                     `json:"remote_byte_audit_coverage"`
	RemoteByteAuditLastCompleteNS int64                      `json:"remote_byte_audit_last_complete_unix_nano"`
	RemoteByteAuditCycleEntries   int64                      `json:"remote_byte_audit_cycle_entries"`
	RemoteByteAuditCycleMissed    int64                      `json:"remote_byte_audit_cycle_missed"`
	RemoteByteAuditLastMissed     int64                      `json:"remote_byte_audit_last_missed"`
	UnresolvedDurableWork         bool                       `json:"unresolved_durable_work"`
	DeletionConfirmations         int64                      `json:"deletion_confirmations"`
	ExcludedScopes                int64                      `json:"excluded_scopes"`
	Workers                       []diagnostics.WorkerSignal `json:"workers"`
}

type runtimeStatusStore struct {
	mu       sync.RWMutex
	snapshot statusSnapshot
	monitor  *diagnostics.Monitor
}

func (s *runtimeStatusStore) Replace(snapshot statusSnapshot) {
	s.mu.Lock()
	s.snapshot = snapshot
	s.mu.Unlock()
}

func (s *runtimeStatusStore) Snapshot() statusSnapshot {
	s.mu.RLock()
	snapshot := s.snapshot
	s.mu.RUnlock()
	if s.monitor != nil {
		snapshot.Workers = s.monitor.Snapshot(time.Now()).Workers
	}
	return snapshot
}

func startStatusEndpoint(generation config.Generation, guard *volume.Guard, status *runtimeStatusStore) (func() error, error) {
	if generation.Storage().Mode == config.StorageModeDirectory {
		listener, cleanup, err := volume.ListenDirectoryStatusEndpoint(guard)
		if err != nil {
			return nil, err
		}
		return serveStatusEndpoint(listener, cleanup, status)
	}
	path, err := volume.StatusSocketPath(generation)
	if err != nil {
		return nil, err
	}
	return startStatusEndpointAt(path, status)
}

func startStatusEndpointAt(path string, status *runtimeStatusStore) (func() error, error) {
	if info, err := os.Lstat(path); err == nil {
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || info.Mode()&os.ModeSocket == 0 || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 || info.Mode().Perm()&0o077 != 0 {
			return nil, errors.New("status endpoint path is occupied by a non-private service-owned socket")
		}
		connection, dialErr := net.DialTimeout("unix", path, 200*time.Millisecond)
		if dialErr == nil {
			_ = connection.Close()
			return nil, errors.New("status endpoint is already active")
		}
		if err := removeStatusSocketPath(path, stat); err != nil {
			return nil, fmt.Errorf("remove stale local status socket: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect local status socket: %w", err)
	}
	listener, err := volume.ListenStatusSocket(path)
	if err != nil {
		return nil, fmt.Errorf("bind local status socket: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, errors.Join(fmt.Errorf("protect local status socket: %w", err), listener.Close())
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("inspect local status socket: %w", err), listener.Close())
	} else if stat, ok := info.Sys().(*syscall.Stat_t); !ok || info.Mode()&os.ModeSocket == 0 ||
		stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.Join(fmt.Errorf("local status socket is not private and service-owned: mode=%v uid/link=%v", info.Mode(), info.Sys()), listener.Close())
	}
	boundStat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, errors.Join(errors.New("cannot record local status socket identity"), listener.Close())
	}
	if unixListener, ok := listener.(*net.UnixListener); ok {
		unixListener.SetUnlinkOnClose(false)
	}
	cleanup := func() error {
		return removeStatusSocketPath(path, boundStat)
	}
	return serveStatusEndpoint(listener, cleanup, status)
}

func removeStatusSocketPath(path string, expected *syscall.Stat_t) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	current, ok := info.Sys().(*syscall.Stat_t)
	if !ok || expected == nil || info.Mode()&os.ModeSocket == 0 ||
		current.Uid != uint32(os.Geteuid()) || current.Nlink != 1 ||
		current.Dev != expected.Dev || current.Ino != expected.Ino {
		return errors.New("local status socket changed before cleanup")
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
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
	var localAudit, remoteAudit state.AuditProgress
	schema, err := repository.SchemaVersion(ctx)
	if err != nil {
		return commandResult{}, err
	}
	if schema >= 6 {
		localAudit, err = repository.GetAuditProgress(ctx, state.AuditLocal)
		if err != nil {
			return commandResult{}, err
		}
		remoteAudit, err = repository.GetAuditProgress(ctx, state.AuditRemote)
		if err != nil {
			return commandResult{}, err
		}
	}
	localCoverage := auditCoverage(localAudit, time.Now())
	remoteCoverage := auditCoverage(remoteAudit, time.Now())
	snapshot := statusSnapshot{GeneratedAt: time.Now(), StorageMode: string(generation.Storage().Mode),
		StorageAssurance: storageAssurance(generation.Storage().Mode), Readiness: "ready", Progress: "not_running",
		RetryReason: "none", BlockedReason: "none",
		ReconciliationCoverage: coverage, ContentAuditCoverage: combinedAuditCoverage(localCoverage, remoteCoverage),
		LocalScrubCoverage: localCoverage, LocalScrubLastCompleteNS: localAudit.LastComplete,
		LocalScrubCycleEntries: localAudit.CycleSeen, LocalScrubCycleMissed: localAudit.CycleMissed, LocalScrubLastMissed: localAudit.LastMissed,
		RemoteByteAuditCoverage: remoteCoverage, RemoteByteAuditLastCompleteNS: remoteAudit.LastComplete,
		RemoteByteAuditCycleEntries: remoteAudit.CycleSeen, RemoteByteAuditCycleMissed: remoteAudit.CycleMissed,
		RemoteByteAuditLastMissed: remoteAudit.LastMissed,
		UnresolvedDurableWork:     hasWork, DeletionConfirmations: confirmations, ExcludedScopes: excluded}
	return encodeStatus(snapshot)
}

func queryStatusEndpoint(parent context.Context, generation config.Generation) (snapshot statusSnapshot, retErr error) {
	if generation.Storage().Mode == config.StorageModeDirectory {
		return queryStatusWithDial(parent, func(ctx context.Context) (net.Conn, error) {
			return volume.DialDirectoryStatusEndpoint(ctx, generation)
		})
	}
	path, err := volume.StatusSocketPath(generation)
	if err != nil {
		return statusSnapshot{}, err
	}
	return queryStatusPath(parent, path)
}

func queryStatusPath(parent context.Context, path string) (snapshot statusSnapshot, retErr error) {
	return queryStatusWithDial(parent, func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{Timeout: 500 * time.Millisecond}).DialContext(ctx, "unix", path)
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
	switch {
	case errors.Is(err, volume.ErrIdentity), errors.Is(err, volume.ErrNotEnrolled), errors.Is(err, volume.ErrUnsupported),
		errors.Is(err, volume.ErrUnsupportedMode), errors.Is(err, volume.ErrLocked):
		return "storage_identity"
	case isStorageSessionFailure(err):
		return "storage_io"
	case errors.Is(err, dav.ErrAuth), errors.Is(err, push.ErrAuthentication):
		return "authentication"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "canceled"
	default:
		return "dependency_or_internal"
	}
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
		message += "; verify the protected secret file, server reachability, and service-volume capacity"
	}
	return message + "\n"
}
