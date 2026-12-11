package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ncsync/internal/controller"
	"ncsync/internal/publisher"
)

type handoffSession struct {
	serveFn func(context.Context) (commandResult, error)
	closeFn func() error
}

func (s *handoffSession) serve(ctx context.Context) (commandResult, error) {
	return s.serveFn(ctx)
}

func (s *handoffSession) close() error {
	return s.closeFn()
}

func TestPublisherMaintenanceCancellationHandoff(t *testing.T) {
	ordinaryErr := errors.New("ordinary reconciliation detail")
	publicationErr := errors.New("publication commit detail")
	retryErr := errors.New("reconciliation retry detail")
	backgroundErrs := []error{
		errors.New("local audit recovery"),
		errors.New("remote audit recovery"),
		errors.New("maintenance recovery"),
	}
	passErr := errors.Join(ordinaryErr, publisher.ErrBlocked, storageRecoveryError(publicationErr), retryErr)

	status := &runtimeStatusStore{snapshot: statusSnapshot{
		Readiness: "ready", Progress: "idle", RetryReason: "none",
		ReconciliationSuccessNS:    1_700_000_000_000_000_000,
		ReconciliationSuccessKnown: true,
	}}
	passEntered := make(chan struct{})
	passRelease := make(chan struct{})
	recorder := &fixedServeRecorder{recorded: true}
	engine := &engine{status: status}
	idleReaderEntered := make(chan struct{})
	idleReaderRelease := make(chan struct{})
	postRefreshEntered := make(chan struct{})
	postRefreshRelease := make(chan struct{})
	idleReplaceCompleted := make(chan struct{})
	var refreshes atomic.Int32
	updateStatus := func(ctx context.Context, progress, readiness, reason string) {
		err := engine.refreshRuntimeStatus(ctx, progress, readiness, reason,
			func(_ context.Context, progress, readiness, reason string) (statusSnapshot, error) {
				refreshes.Add(1)
				if progress == "idle" {
					close(idleReaderEntered)
					<-idleReaderRelease
				}
				return statusSnapshot{
					Progress: progress, Readiness: readiness, RetryReason: reason,
					ReconciliationSuccessNS:    1_700_000_100_000_000_000,
					ReconciliationSuccessKnown: true,
				}, nil
			})
		if err != nil {
			t.Errorf("refresh runtime status: %v", err)
		}
		if progress == "idle" {
			close(idleReplaceCompleted)
			close(postRefreshEntered)
			<-postRefreshRelease
		}
	}

	serveCtx, stopRuntime := context.WithCancel(context.Background())
	defer stopRuntime()
	sessionFailure := make(chan error, 3)
	requestStorageRecovery := func(failure error) {
		if !isServeStorageFailure(failure) {
			return
		}
		engine.invalidateStorageReadiness()
		select {
		case sessionFailure <- failure:
		default:
		}
		stopRuntime()
	}

	schedulerOptions := serveTestSchedulerOptions(func(runCtx context.Context) error {
		return runServeReconciliationPass(runCtx, func(context.Context) error {
			close(passEntered)
			<-passRelease
			return passErr
		},
			serveReconciliationSuccessRecorder{recorder: recorder, status: status},
			func() time.Time { return time.Unix(1_700_000_000, 0) }, updateStatus)
	})
	schedulerOptions.StorageFailure = isServeStorageFailure
	var idleSchedulerStates atomic.Int32
	schedulerOptions.StateChanged = func(next controller.State, _ error, _ time.Duration) {
		if next == controller.StateIdle {
			idleSchedulerStates.Add(1)
		}
	}
	schedulerDone := make(chan error, 1)
	schedulerReturned := make(chan struct{})
	go func() {
		schedulerDone <- runScheduler(serveCtx, schedulerOptions)
		close(schedulerReturned)
	}()
	schedulerJoined := false
	var releasePass sync.Once
	releaseCompletedPass := func() { releasePass.Do(func() { close(passRelease) }) }
	var releaseIdleReader sync.Once
	releaseIdleStatusReader := func() { releaseIdleReader.Do(func() { close(idleReaderRelease) }) }
	var releasePostRefresh sync.Once
	releasePostRefreshCallback := func() { releasePostRefresh.Do(func() { close(postRefreshRelease) }) }
	defer func() {
		stopRuntime()
		releaseCompletedPass()
		releaseIdleStatusReader()
		releasePostRefreshCallback()
		if !schedulerJoined {
			select {
			case err := <-schedulerDone:
				if err != nil && !errors.Is(err, errStorageSessionRecovery) {
					t.Errorf("scheduler returned unexpected error during cleanup: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Error("scheduler did not stop during cleanup")
			}
		}
	}()

	awaitServeTest(t, passEntered)
	for _, failure := range backgroundErrs {
		requestStorageRecovery(storageRecoveryError(failure))
	}
	if serveCtx.Err() == nil {
		t.Fatal("background recovery did not cancel the internal serve context")
	}
	if got := len(sessionFailure); got != len(backgroundErrs) {
		t.Fatalf("reported background causes=%d, want %d before releasing completed pass",
			got, len(backgroundErrs))
	}
	if got := status.Snapshot(); got.Readiness != "unavailable" ||
		got.ReconciliationSuccessKnown || got.ReconciliationSuccessNS != 0 {
		t.Fatalf("background cancellation did not invalidate status before pass completion: %+v", got)
	}
	releaseCompletedPass()

	awaitServeTest(t, idleReaderEntered)
	if got := status.Snapshot(); got.Readiness != "unavailable" ||
		got.ReconciliationSuccessKnown || got.ReconciliationSuccessNS != 0 {
		t.Fatalf("status reader barrier exposed a ready candidate: %+v", got)
	}
	select {
	case <-schedulerReturned:
		t.Fatal("scheduler returned while the post-pass status reader was blocked")
	default:
	}

	releaseIdleStatusReader()
	awaitServeTest(t, idleReplaceCompleted)
	awaitServeTest(t, postRefreshEntered)
	if got := status.Snapshot(); got.Readiness != "unavailable" ||
		got.ReconciliationSuccessKnown || got.ReconciliationSuccessNS != 0 {
		t.Fatalf("post-pass Replace escaped storage invalidation: %+v", got)
	}
	select {
	case <-schedulerReturned:
		t.Fatal("scheduler returned before the post-refresh callback was released")
	default:
	}
	releasePostRefreshCallback()

	schedulerErr := awaitServeTest(t, schedulerDone)
	schedulerJoined = true
	for _, cause := range []error{ordinaryErr, publisher.ErrBlocked, publicationErr, retryErr,
		errStorageSessionRecovery} {
		if !errors.Is(schedulerErr, cause) {
			t.Errorf("scheduler result %v lost completed-pass cause %v", schedulerErr, cause)
		}
	}
	if !errors.Is(schedulerErr, errStorageSessionRecovery) || recorder.calls != 0 {
		t.Fatalf("scheduler result=%v completion recorder calls=%d", schedulerErr, recorder.calls)
	}
	if idleSchedulerStates.Load() != 0 {
		t.Errorf("scheduler emitted %d idle state transitions after internal cancellation",
			idleSchedulerStates.Load())
	}
	if got := status.Snapshot(); got.Readiness != "unavailable" ||
		got.ReconciliationSuccessKnown || got.ReconciliationSuccessNS != 0 {
		t.Errorf("completed pass refresh escaped storage invalidation: %+v", got)
	}
	if refreshes.Load() != 2 {
		t.Errorf("status refreshes=%d, want working and post-pass refreshes", refreshes.Load())
	}

	combined := joinServeSessionFailure(schedulerErr, sessionFailure)
	for _, cause := range backgroundErrs {
		if !errors.Is(combined, cause) {
			t.Errorf("serve handoff %v lost independent background cause %v", combined, cause)
		}
	}
	for _, cause := range []error{ordinaryErr, publisher.ErrBlocked, publicationErr, retryErr} {
		if !errors.Is(combined, cause) {
			t.Errorf("serve handoff %v lost scheduler cause %v", combined, cause)
		}
	}

	closeErr := errors.New("delegated checked close failed")
	var opens, closes atomic.Int32
	var serveJoined atomic.Bool
	session := &handoffSession{
		serveFn: func(context.Context) (commandResult, error) {
			serveJoined.Store(true)
			return commandResult{}, combined
		},
		closeFn: func() error {
			if !serveJoined.Load() {
				return errors.New("checked close began before serve handoff joined")
			}
			closes.Add(1)
			return closeErr
		},
	}
	_, continuousErr := runContinuousSessions(context.Background(),
		func(context.Context) (continuousSession, error) {
			opens.Add(1)
			return session, nil
		}, time.Millisecond, time.Millisecond)
	if opens.Load() != 1 || closes.Load() != 1 {
		t.Fatalf("continuous session opens=%d closes=%d, want one checked close and no replacement",
			opens.Load(), closes.Load())
	}
	for _, cause := range append(backgroundErrs,
		[]error{ordinaryErr, publisher.ErrBlocked, publicationErr, retryErr, closeErr, errStorageSessionRecovery}...) {
		if !errors.Is(continuousErr, cause) {
			t.Errorf("checked close result %v lost cause %v", continuousErr, cause)
		}
	}

	t.Run("handoff preserves exact scheduler error when no background failure exists", func(t *testing.T) {
		schedulerOnly := errors.New("scheduler-only result")
		if got := joinServeSessionFailure(schedulerOnly, make(chan error)); got != schedulerOnly {
			t.Fatalf("scheduler-only result identity changed: got %v, want exact %v", got, schedulerOnly)
		}
		if got := joinServeSessionFailure(nil, make(chan error)); got != nil {
			t.Fatalf("empty handoff returned %v", got)
		}
		backgroundOnly := errors.New("background-only result")
		channel := make(chan error, 1)
		channel <- backgroundOnly
		got := joinServeSessionFailure(nil, channel)
		if !errors.Is(got, errStorageSessionRecovery) || !errors.Is(got, backgroundOnly) {
			t.Fatalf("background-only handoff=%v", got)
		}
	})

	t.Run("operator stop still exits without recovery", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var closed atomic.Bool
		var opens atomic.Int32
		stopped := &handoffSession{
			serveFn: func(context.Context) (commandResult, error) {
				cancel()
				return commandResult{}, storageRecoveryError(backgroundErrs[0])
			},
			closeFn: func() error { closed.Store(true); return nil },
		}
		result, err := runContinuousSessions(ctx, func(context.Context) (continuousSession, error) {
			opens.Add(1)
			return stopped, nil
		}, time.Millisecond, time.Millisecond)
		if err != nil || result.ExitCode != 130 || opens.Load() != 1 || !closed.Load() {
			t.Fatalf("operator stop result=%+v err=%v opens=%d closed=%v",
				result, err, opens.Load(), closed.Load())
		}
	})
}

func TestPublisherProbeCancellationHandoff(t *testing.T) {
	probeFailure := errors.New("periodic probe storage failure")
	probeEntered := make(chan struct{})
	probeRelease := make(chan struct{})
	var probes, runs atomic.Int32
	var stateTransitions, transitionsAtProbeBarrier atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	options := schedulerOptions{
		Run: func(context.Context) error {
			runs.Add(1)
			return nil
		},
		Probe: func(context.Context) error {
			if probes.Add(1) == 1 {
				return nil
			}
			transitionsAtProbeBarrier.Store(stateTransitions.Load())
			close(probeEntered)
			<-probeRelease
			return storageRecoveryError(probeFailure)
		},
		StateChanged: func(controller.State, error, time.Duration) {
			stateTransitions.Add(1)
		},
		StorageFailure: isServeStorageFailure,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Poll:           time.Hour,
		ProbeInterval:  time.Millisecond,
	}
	done := make(chan error, 1)
	go func() { done <- runScheduler(ctx, options) }()
	probeJoined := false
	var releaseProbe sync.Once
	releaseProbeCall := func() { releaseProbe.Do(func() { close(probeRelease) }) }
	defer func() {
		cancel()
		releaseProbeCall()
		if !probeJoined {
			select {
			case err := <-done:
				if err != nil && (!errors.Is(err, errStorageSessionRecovery) ||
					!errors.Is(err, probeFailure)) {
					t.Errorf("scheduler returned unexpected probe error during cleanup: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Error("scheduler did not stop during cleanup")
			}
		}
	}()
	awaitServeTest(t, probeEntered)
	cancel()
	releaseProbeCall()
	err := awaitServeTest(t, done)
	probeJoined = true
	if !errors.Is(err, errStorageSessionRecovery) || !errors.Is(err, probeFailure) {
		t.Fatalf("completed periodic probe result was lost after cancellation: %v", err)
	}
	if got := runs.Load(); got != 1 {
		t.Fatalf("scheduler runs=%d, want no pass after canceled probe", got)
	}
	if got, want := stateTransitions.Load(), transitionsAtProbeBarrier.Load(); got != want {
		t.Fatalf("scheduler state transitions after canceled probe barrier=%d, want none (total %d)",
			got-want, want)
	}

	t.Run("pre-call and non-recovery cancellation remain clean", func(t *testing.T) {
		preCanceled, stop := context.WithCancel(context.Background())
		stop()
		if err := runScheduler(preCanceled, schedulerOptions{
			Run: func(context.Context) error { t.Fatal("pre-canceled scheduler ran"); return nil },
		}); err != nil {
			t.Fatalf("pre-call cancellation returned %v", err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		var called atomic.Bool
		err := runScheduler(ctx, schedulerOptions{
			Run: func(context.Context) error {
				called.Store(true)
				cancel()
				return context.Canceled
			},
			StorageFailure: isServeStorageFailure,
			Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
		if err != nil || !called.Load() {
			t.Fatalf("non-recovery cancellation result=%v called=%v", err, called.Load())
		}
	})
}

func TestJoinServeSessionFailureRetainsEveryReportedCause(t *testing.T) {
	schedulerErr := errors.New("scheduler error")
	first := errors.New("first producer")
	second := errors.New("second producer")
	third := errors.New("third producer")
	failures := make(chan error, 3)
	for _, failure := range []error{first, second, third} {
		failures <- failure
	}

	got := joinServeSessionFailure(schedulerErr, failures)
	for _, cause := range []error{schedulerErr, first, second, third, errStorageSessionRecovery} {
		if !errors.Is(got, cause) {
			t.Errorf("joined error %v does not retain %v", got, cause)
		}
	}
}

func TestPublisherMaintenanceCancellationHandoffSchedulerJoin(t *testing.T) {
	schedulerErr := errors.New("completed pass error")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	options := schedulerOptions{
		Run: func(context.Context) error {
			cancel()
			return schedulerErr
		},
		StorageFailure: func(error) bool { return true },
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if err := runScheduler(ctx, options); !errors.Is(err, schedulerErr) {
		t.Fatalf("completed storage recovery result lost to cancellation: %v", err)
	}
}

var _ continuousSession = (*handoffSession)(nil)
