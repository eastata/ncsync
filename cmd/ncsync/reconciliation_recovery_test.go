package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type reconciliationRecoverySession struct {
	serveFn func(context.Context) (commandResult, error)
	closeFn func() error
}

type reconciliationReloadEvidence struct {
	evidence *modeledReconciliationEvidence
	readErr  error
}

func (r reconciliationReloadEvidence) LastReconciliationSuccess(ctx context.Context) (int64, bool, error) {
	if r.readErr != nil {
		return 0, false, r.readErr
	}
	return r.evidence.LastReconciliationSuccess(ctx)
}

func (s *reconciliationRecoverySession) serve(ctx context.Context) (commandResult, error) {
	return s.serveFn(ctx)
}

func (s *reconciliationRecoverySession) close() error {
	return s.closeFn()
}

func TestReconciliationSuccessSessionReload(t *testing.T) {
	const (
		previousNS  = int64(1_700_000_000_000_000_000)
		candidateNS = previousNS + 5*reconciliationNanosPerSecond
	)

	type testCase struct {
		name       string
		recordErr  error
		reload     string
		failAt     string
		closeErr   error
		reloadErr  error
		wantStatus bool
	}
	cases := []testCase{
		{name: "EIO reload prior", recordErr: syscall.EIO, reload: "prior", wantStatus: true},
		{name: "EIO reload candidate", recordErr: syscall.EIO, reload: "candidate", wantStatus: true},
		{name: "EIO reload unknown", recordErr: syscall.EIO, reload: "unknown", wantStatus: true},
		{name: "non-errno reload prior", recordErr: errors.New("ambiguous write failure"), reload: "prior", wantStatus: true},
		{name: "non-errno reload candidate", recordErr: errors.New("ambiguous write failure"), reload: "candidate", wantStatus: true},
		{name: "non-errno reload unknown", recordErr: errors.New("ambiguous write failure"), reload: "unknown", wantStatus: true},
		{name: "failed close prevents replacement", recordErr: syscall.EIO, closeErr: errors.New("close failed")},
		{name: "identity open failure", recordErr: syscall.EIO, failAt: "open", reloadErr: errors.New("replacement identity/schema validation failed")},
		{name: "replay failure", recordErr: syscall.EIO, failAt: "replay", reloadErr: errors.New("replacement replay failed")},
		{name: "timestamp reload failure", recordErr: syscall.EIO, failAt: "timestamp", reloadErr: errors.New("replacement timestamp reload failed")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			recorder := &candidateVisibleRecorder{
				entered: make(chan struct{}), release: make(chan struct{}), err: tc.recordErr,
			}
			var releaseRecord sync.Once
			releaseRecordNow := func() { releaseRecord.Do(func() { close(recorder.release) }) }

			oldStatus := &runtimeStatusStore{
				snapshot: statusSnapshot{
					Readiness: "ready", Progress: "idle", RetryReason: "none",
					ReconciliationCoverage: "current", ContentAuditCoverage: "current",
					ReconciliationSuccessNS: previousNS, ReconciliationSuccessKnown: true,
				},
				now: func() time.Time { return time.Unix(1_700_000_100, 0) },
			}
			var (
				openCalls          atomic.Int32
				workerStarted      atomic.Bool
				workerJoined       atomic.Bool
				oldServeReturned   atomic.Bool
				oldCloseSucceeded  atomic.Bool
				replacementReady   atomic.Bool
				replacementRecords atomic.Int32
			)
			oldSchedulerErr := make(chan error, 1)
			events := map[string]chan struct{}{}
			releases := map[string]chan struct{}{}
			var releaseOnce sync.Map
			for _, name := range []string{
				"worker-started", "old-close-entered", "old-close-returned",
				"replacement-open", "identity", "replay", "timestamp",
				"replacement-ready", "replacement-serving",
			} {
				events[name] = make(chan struct{}, 1)
				releases[name] = make(chan struct{})
			}
			release := func(name string) {
				onceValue, _ := releaseOnce.LoadOrStore(name, &sync.Once{})
				onceValue.(*sync.Once).Do(func() { close(releases[name]) })
			}
			releaseAll := func() {
				for name := range releases {
					release(name)
				}
			}

			oldSession := &reconciliationRecoverySession{}
			oldSession.serveFn = func(parent context.Context) (commandResult, error) {
				serveCtx, stopWorkers := context.WithCancel(parent)
				workerDone := make(chan struct{})
				go func() {
					workerStarted.Store(true)
					events["worker-started"] <- struct{}{}
					<-serveCtx.Done()
					workerJoined.Store(true)
					close(workerDone)
				}()

				options := serveTestSchedulerOptions(func(runCtx context.Context) error {
					return runServeReconciliationPass(runCtx, func(context.Context) error { return nil },
						serveReconciliationSuccessRecorder{recorder: recorder, status: oldStatus},
						func() time.Time { return time.Unix(0, candidateNS) },
						func(_ context.Context, progress, readiness, reason string) {
							oldStatus.Replace(statusSnapshot{
								Readiness: readiness, Progress: progress, RetryReason: reason,
								ReconciliationCoverage: "current", ContentAuditCoverage: "current",
								ReconciliationSuccessNS: previousNS, ReconciliationSuccessKnown: true,
							})
						})
				})
				options.StorageFailure = isServeStorageFailure
				schedulerErr := runScheduler(serveCtx, options)
				oldSchedulerErr <- schedulerErr

				// The session owns its worker lifetime: stop and join before serve
				// returns and before the production runner can call close.
				stopWorkers()
				<-workerDone
				oldServeReturned.Store(true)
				return commandResult{}, schedulerErr
			}
			oldSession.closeFn = func() error {
				if !workerStarted.Load() || !workerJoined.Load() || !oldServeReturned.Load() {
					return errors.New("old session closed before serve worker joined")
				}
				events["old-close-entered"] <- struct{}{}
				<-releases["old-close-entered"]
				if tc.closeErr == nil {
					oldCloseSucceeded.Store(true)
				}
				events["old-close-returned"] <- struct{}{}
				return tc.closeErr
			}

			var replacementStatus *runtimeStatusStore
			evidence := &modeledReconciliationEvidence{}
			reloadEvidence := reconciliationReloadEvidence{evidence: evidence}
			open := func(openCtx context.Context) (continuousSession, error) {
				if openCalls.Add(1) == 1 {
					return oldSession, nil
				}
				if !oldCloseSucceeded.Load() {
					return nil, errors.New("replacement opened before successful old close")
				}
				if openCalls.Load() != 2 {
					return nil, errors.New("unexpected additional session open")
				}
				events["replacement-open"] <- struct{}{}
				select {
				case <-releases["replacement-open"]:
				case <-openCtx.Done():
					return nil, openCtx.Err()
				}
				reloadStep := func(name string) error {
					events[name] <- struct{}{}
					select {
					case <-releases[name]:
						return nil
					case <-openCtx.Done():
						return openCtx.Err()
					}
				}

				if err := reloadStep("identity"); err != nil {
					return nil, err
				}
				if tc.failAt == "open" {
					return nil, tc.reloadErr
				}
				if err := reloadStep("replay"); err != nil {
					return nil, err
				}
				switch tc.reload {
				case "prior":
					evidence.timestamp.Store(previousNS)
				case "candidate":
					evidence.timestamp.Store(candidateNS)
				}
				if tc.failAt == "replay" {
					return nil, tc.reloadErr
				}
				if err := reloadStep("timestamp"); err != nil {
					return nil, err
				}
				if tc.failAt == "timestamp" {
					reloadEvidence.readErr = tc.reloadErr
				}
				timestamp, known, err := reloadEvidence.LastReconciliationSuccess(openCtx)
				if err != nil {
					return nil, err
				}

				// Publication starts only after identity/schema validation, replay,
				// and a successful timestamp read on this replacement session.
				replacementStatus = &runtimeStatusStore{now: oldStatus.now}
				replacementStatus.Replace(statusSnapshot{
					Readiness: "ready", Progress: "idle", RetryReason: "none",
					ReconciliationCoverage: "current", ContentAuditCoverage: "current",
					ReconciliationSuccessNS: timestamp, ReconciliationSuccessKnown: known,
				})
				replacementReady.Store(true)
				events["replacement-ready"] <- struct{}{}

				return &reconciliationRecoverySession{
					serveFn: func(context.Context) (commandResult, error) {
						events["replacement-serving"] <- struct{}{}
						<-releases["replacement-serving"]
						if recorder.calls.Load() != 1 {
							return commandResult{}, errors.New("replacement recorded reconciliation success")
						}
						replacementRecords.Add(recorder.calls.Load() - 1)
						return commandResult{}, nil
					},
					closeFn: func() error { return nil },
				}, nil
			}

			runDone := make(chan struct {
				result commandResult
				err    error
			}, 1)
			runFinished := make(chan struct{})
			go func() {
				result, err := runContinuousSessions(ctx, open, time.Millisecond, time.Millisecond)
				runDone <- struct {
					result commandResult
					err    error
				}{result: result, err: err}
				close(runFinished)
			}()
			defer func() {
				releaseRecordNow()
				releaseAll()
				cancel()
				select {
				case <-runFinished:
				case <-time.After(2 * time.Second):
					t.Error("continuous sessions did not stop during cleanup")
				}
			}()

			awaitServeTest(t, events["worker-started"])
			awaitServeTest(t, recorder.entered)
			inFlight := oldStatus.Snapshot()
			if inFlight.ReconciliationSuccessKnown || inFlight.ReconciliationSuccessNS != 0 ||
				inFlight.SyncUnconfirmedSeconds != nil {
				t.Fatalf("old session exposed candidate during record: %+v", inFlight)
			}
			if recorder.timestamp.Load() != candidateNS {
				t.Fatalf("candidate timestamp=%d, want %d", recorder.timestamp.Load(), candidateNS)
			}
			releaseRecordNow()
			awaitServeTest(t, events["old-close-entered"])
			schedulerErr := awaitServeTest(t, oldSchedulerErr)
			if !errors.Is(schedulerErr, errStorageSessionRecovery) ||
				!errors.Is(schedulerErr, tc.recordErr) ||
				!isServeStorageFailure(schedulerErr) ||
				(tc.recordErr == syscall.EIO && !isStorageSessionFailure(schedulerErr)) ||
				(tc.recordErr != syscall.EIO && isStorageSessionFailure(schedulerErr)) {
				t.Fatalf("old scheduler error=%v, want recovery marker and original non-errno/errno identity", schedulerErr)
			}
			assertOldStoreLatched(t, oldStatus)
			if !workerJoined.Load() || !oldServeReturned.Load() {
				t.Fatal("close began before old serve worker was joined and serve returned")
			}
			release("old-close-entered")

			if tc.closeErr != nil {
				outcome := awaitServeTest(t, runDone)
				if !errors.Is(outcome.err, tc.closeErr) || !errors.Is(outcome.err, tc.recordErr) {
					t.Fatalf("runContinuousSessions err=%v, want close and record errors", outcome.err)
				}
				if openCalls.Load() != 1 || replacementReady.Load() {
					t.Fatalf("failed close allowed replacement: opens=%d ready=%v", openCalls.Load(), replacementReady.Load())
				}
				assertOldStoreLatched(t, oldStatus)
				return
			}
			awaitServeTest(t, events["replacement-open"])
			awaitServeTest(t, events["old-close-returned"])
			assertOldStoreLatched(t, oldStatus)
			release("replacement-open")

			stages := []string{"identity", "replay", "timestamp"}
			for _, stage := range stages {
				if tc.failAt == "open" && stage != "identity" {
					break
				}
				awaitServeTest(t, events[stage])
				assertOldStoreLatched(t, oldStatus)
				if replacementReady.Load() {
					t.Fatalf("replacement published ready before %s completed", stage)
				}
				release(stage)
				if tc.failAt == stage || (tc.failAt == "open" && stage == "identity") {
					break
				}
			}

			if tc.failAt != "" {
				outcome := awaitServeTest(t, runDone)
				if outcome.err == nil {
					t.Fatal("failed replacement reload returned success")
				}
				if replacementReady.Load() || replacementStatus != nil {
					t.Fatalf("failed reload published a replacement status: ready=%v status=%+v",
						replacementReady.Load(), replacementStatus)
				}
				if !errors.Is(outcome.err, tc.reloadErr) {
					t.Fatalf("reload error=%v, want identity %v", outcome.err, tc.reloadErr)
				}
				assertOldStoreLatched(t, oldStatus)
				return
			}

			awaitServeTest(t, events["replacement-ready"])
			if replacementStatus == nil || !replacementReady.Load() {
				t.Fatal("successful checked reload did not create a fresh replacement status")
			}
			got := replacementStatus.Snapshot()
			wantKnown, wantNS := tc.reload != "unknown", int64(0)
			switch tc.reload {
			case "prior":
				wantNS = previousNS
			case "candidate":
				wantNS = candidateNS
			}
			if tc.wantStatus && (got.Readiness != "ready" || got.ReconciliationSuccessKnown != wantKnown ||
				got.ReconciliationSuccessNS != wantNS || (wantKnown && got.SyncUnconfirmedSeconds == nil) ||
				(!wantKnown && got.SyncUnconfirmedSeconds != nil)) {
				t.Fatalf("replacement status=%+v, want ready known=%v timestamp=%d", got, wantKnown, wantNS)
			}
			awaitServeTest(t, events["replacement-serving"])
			assertOldStoreLatched(t, oldStatus)
			if recorder.calls.Load() != 1 || replacementRecords.Load() != 0 {
				t.Fatalf("record calls=%d replacement record delta=%d", recorder.calls.Load(), replacementRecords.Load())
			}
			release("replacement-serving")
			outcome := awaitServeTest(t, runDone)
			if outcome.err != nil || outcome.result.ExitCode != 0 {
				t.Fatalf("recovered sessions result=%+v err=%v", outcome.result, outcome.err)
			}
			assertOldStoreLatched(t, oldStatus)
			if openCalls.Load() != 2 {
				t.Fatalf("session open calls=%d, want old and one checked replacement", openCalls.Load())
			}
		})
	}
}

func assertOldStoreLatched(t *testing.T, status *runtimeStatusStore) {
	t.Helper()
	got := status.Snapshot()
	if got.Readiness != "unavailable" || got.Progress != "waiting" || got.RetryReason != "storage" ||
		got.ReconciliationCoverage != "incomplete" || got.ContentAuditCoverage != "incomplete" ||
		got.ReconciliationSuccessKnown || got.ReconciliationSuccessNS != 0 ||
		got.SyncUnconfirmedSeconds != nil {
		t.Fatalf("old session store lost its permanent recovery latch: %+v", got)
	}
}
