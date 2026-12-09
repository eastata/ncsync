package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/controller"
	"ncsync/internal/reconcile"
)

type serveTestRecorder struct {
	mu        sync.Mutex
	calls     int
	timestamp int64
	failures  []error
}

type candidateVisibleRecorder struct {
	entered   chan struct{}
	release   chan struct{}
	timestamp atomic.Int64
	calls     atomic.Int32
	err       error
}

func (r *candidateVisibleRecorder) RecordReconciliationSuccess(_ context.Context, timestamp int64) (bool, error) {
	r.calls.Add(1)
	r.timestamp.Store(timestamp)
	close(r.entered)
	<-r.release
	return false, r.err
}

type fixedServeRecorder struct {
	recorded bool
	err      error
	calls    int
}

type modeledReconciliationEvidence struct {
	timestamp atomic.Int64
	reads     atomic.Int32
}

func (r *modeledReconciliationEvidence) LastReconciliationSuccess(ctx context.Context) (int64, bool, error) {
	r.reads.Add(1)
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	timestamp := r.timestamp.Load()
	return timestamp, timestamp > 0, nil
}

func (r *fixedServeRecorder) RecordReconciliationSuccess(context.Context, int64) (bool, error) {
	r.calls++
	return r.recorded, r.err
}

func (r *serveTestRecorder) RecordReconciliationSuccess(ctx context.Context, timestamp int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if len(r.failures) != 0 {
		err := r.failures[0]
		r.failures = r.failures[1:]
		return false, err
	}
	r.timestamp = timestamp
	return true, nil
}

func (r *serveTestRecorder) snapshot() (int, int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls, r.timestamp
}

type serveTestListener struct {
	hints      chan struct{}
	statuses   chan bool
	initial    chan error
	ready      atomic.Bool
	readySeen  atomic.Bool
	readyCalls chan struct{}
}

func newServeTestListener() *serveTestListener {
	return &serveTestListener{
		hints:      make(chan struct{}, 1),
		statuses:   make(chan bool, 1),
		initial:    make(chan error, 1),
		readyCalls: make(chan struct{}, 8),
	}
}

func (l *serveTestListener) Hints() <-chan struct{}      { return l.hints }
func (l *serveTestListener) StatusChanges() <-chan bool  { return l.statuses }
func (l *serveTestListener) InitialResult() <-chan error { return l.initial }
func (l *serveTestListener) Ready() bool {
	ready := l.ready.Load()
	if ready {
		l.readySeen.Store(true)
	}
	select {
	case l.readyCalls <- struct{}{}:
	default:
	}
	return ready
}

func serveTestSchedulerOptions(run func(context.Context) error) schedulerOptions {
	return schedulerOptions{
		Run: run, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Poll: time.Hour, RetryMin: time.Millisecond, RetryMax: time.Millisecond,
		Jitter: func(delay time.Duration) time.Duration { return delay },
	}
}

func awaitServeTest[T any](t *testing.T, channel <-chan T) T {
	t.Helper()
	select {
	case value := <-channel:
		return value
	case <-time.After(2 * time.Second):
		var zero T
		t.Fatal("timed out waiting for serve scheduler event")
		return zero
	}
}

func TestReconciliationSuccessServe(t *testing.T) {
	t.Run("success is recorded between working and post-pass status", func(t *testing.T) {
		recorder := &serveTestRecorder{}
		now := time.Unix(1_700_000_000, 0)
		var events []string
		err := runServeReconciliationPass(context.Background(), recorderPass(&events), recorder,
			func() time.Time { return now },
			func(_ context.Context, progress, _, _ string) {
				switch progress {
				case "working":
					events = append(events, "working")
				case "idle":
					calls, _ := recorder.snapshot()
					if calls != 1 {
						t.Fatalf("post-pass status refreshed before durable record: calls=%d", calls)
					}
					events = append(events, "idle")
				}
			})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := strings.Join(events, ","), "working,pass,idle"; got != want {
			t.Fatalf("events=%q, want %q", got, want)
		}
		calls, timestamp := recorder.snapshot()
		if calls != 1 || timestamp != now.UnixNano() {
			t.Fatalf("record calls=%d timestamp=%d", calls, timestamp)
		}
	})

	t.Run("pass failure and cancellation never record", func(t *testing.T) {
		passFailure := errors.New("reconciliation failed")
		recorder := &serveTestRecorder{}
		err := runServeReconciliationPass(context.Background(), func(context.Context) error {
			return passFailure
		}, recorder, time.Now, func(context.Context, string, string, string) {})
		calls, _ := recorder.snapshot()
		if err != passFailure || calls != 0 {
			t.Fatalf("failure err=%v record calls=%d", err, calls)
		}

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err = runServeReconciliationPass(ctx, func(context.Context) error {
			t.Fatal("canceled pass was invoked")
			return nil
		}, recorder, time.Now, func(context.Context, string, string, string) {})
		calls, _ = recorder.snapshot()
		if !errors.Is(err, context.Canceled) || calls != 0 {
			t.Fatalf("canceled err=%v record calls=%d", err, calls)
		}
	})

	t.Run("persistence failure stops the session instead of retrying", func(t *testing.T) {
		failure := errors.New("timestamp persistence failed")
		recorder := &serveTestRecorder{failures: []error{failure}}
		ctx := context.Background()
		runs := 0
		options := serveTestSchedulerOptions(func(runCtx context.Context) error {
			runs++
			return runServeReconciliationPass(runCtx, func(context.Context) error { return nil },
				serveReconciliationSuccessRecorder{recorder: recorder},
				time.Now, func(context.Context, string, string, string) {})
		})
		options.StorageFailure = isServeStorageFailure
		err := runScheduler(ctx, options)
		calls, timestamp := recorder.snapshot()
		if !errors.Is(err, errStorageSessionRecovery) || !errors.Is(err, failure) ||
			runs != 1 || calls != 1 || timestamp != 0 {
			t.Fatalf("err=%v runs=%d record calls=%d timestamp=%d", err, runs, calls, timestamp)
		}
	})

	t.Run("storage-session failure classification preserves persistence error", func(t *testing.T) {
		recorder := &serveTestRecorder{failures: []error{syscall.EIO}}
		options := serveTestSchedulerOptions(func(ctx context.Context) error {
			return runServeReconciliationPass(ctx, func(context.Context) error { return nil },
				recorder, time.Now, func(context.Context, string, string, string) {})
		})
		options.StorageFailure = isStorageSessionFailure
		err := runScheduler(context.Background(), options)
		calls, timestamp := recorder.snapshot()
		if !errors.Is(err, errStorageSessionRecovery) || !errors.Is(err, syscall.EIO) ||
			calls != 1 || timestamp != 0 {
			t.Fatalf("err=%v record calls=%d timestamp=%d", err, calls, timestamp)
		}
	})

	t.Run("probe idle and push readiness do not refresh completion", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		listener := newServeTestListener()
		recorder := &serveTestRecorder{}
		initialProbe := make(chan struct{}, 1)
		laterProbe := make(chan struct{}, 1)
		probeCount := atomic.Int32{}
		runs := 0
		wantTimestamp := time.Unix(1_700_000_000, 0).UnixNano()
		idle := make(chan struct{}, 1)
		options := serveTestSchedulerOptions(func(runCtx context.Context) error {
			runs++
			return runServeReconciliationPass(runCtx, func(context.Context) error { return nil },
				recorder, func() time.Time { return time.Unix(1_700_000_000, 0) },
				func(context.Context, string, string, string) {})
		})
		options.Listener = listener
		options.Probe = func(context.Context) error {
			call := probeCount.Add(1)
			if call == 1 {
				select {
				case initialProbe <- struct{}{}:
				default:
				}
			} else if listener.readySeen.Load() {
				select {
				case laterProbe <- struct{}{}:
				default:
				}
			}
			return nil
		}
		options.ProbeInterval = time.Millisecond
		options.StateChanged = func(state controller.State, _ error, _ time.Duration) {
			if state == controller.StateIdle {
				select {
				case idle <- struct{}{}:
				default:
				}
			}
		}
		done := make(chan error, 1)
		go func() { done <- runScheduler(ctx, options) }()
		joined := false
		defer func() {
			cancel()
			if !joined {
				select {
				case err := <-done:
					if err != nil {
						t.Errorf("scheduler returned during cleanup: %v", err)
					}
				case <-time.After(2 * time.Second):
					t.Error("scheduler did not stop after cancellation")
				}
			}
		}()
		awaitServeTest(t, listener.readyCalls) // Scheduler startup readiness check.
		awaitServeTest(t, initialProbe)        // Initial dependency probe.
		awaitServeTest(t, idle)                // Initial pass completed successfully.
		assertCompletion := func(stage string) {
			calls, timestamp := recorder.snapshot()
			if runs != 1 || calls != 1 || timestamp != wantTimestamp {
				t.Fatalf("%s: runs=%d record calls=%d timestamp=%d", stage, runs, calls, timestamp)
			}
		}
		assertCompletion("initial pass")
		listener.ready.Store(true)
		listener.statuses <- true
		awaitServeTest(t, listener.readyCalls) // Push-ready notification was processed.
		assertCompletion("push-ready notification")
		awaitServeTest(t, laterProbe) // Later probe after readiness did not schedule a pass.
		assertCompletion("later probe")
		cancel()
		err := awaitServeTest(t, done)
		joined = true
		if err != nil {
			t.Fatalf("scheduler returned %v", err)
		}
		assertCompletion("scheduler stopped")
	})

	t.Run("hint during a pass requests follow-up without invalidating timestamp", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		listener := newServeTestListener()
		recorder := &serveTestRecorder{}
		firstEntered, firstRelease := make(chan struct{}), make(chan struct{})
		secondEntered, secondRelease := make(chan struct{}), make(chan struct{})
		runs := 0
		clock := time.Unix(1_700_000_000, 0)
		options := serveTestSchedulerOptions(func(runCtx context.Context) error {
			runs++
			return runServeReconciliationPass(runCtx, func(context.Context) error {
				switch runs {
				case 1:
					close(firstEntered)
					select {
					case <-firstRelease:
					case <-runCtx.Done():
						return runCtx.Err()
					}
				case 2:
					close(secondEntered)
					select {
					case <-secondRelease:
					case <-runCtx.Done():
						return runCtx.Err()
					}
					cancel()
				}
				return nil
			}, recorder, func() time.Time { return clock.Add(time.Duration(runs) * time.Second) },
				func(context.Context, string, string, string) {})
		})
		options.Listener = listener
		done := make(chan error, 1)
		go func() { done <- runScheduler(ctx, options) }()
		awaitServeTest(t, firstEntered)
		listener.hints <- struct{}{}
		close(firstRelease)
		awaitServeTest(t, secondEntered)
		calls, timestamp := recorder.snapshot()
		if calls != 1 || timestamp != clock.Add(time.Second).UnixNano() {
			t.Fatalf("queued hint invalidated completion: calls=%d timestamp=%d", calls, timestamp)
		}
		close(secondRelease)
		if err := awaitServeTest(t, done); err != nil {
			t.Fatalf("scheduler returned %v", err)
		}
		calls, timestamp = recorder.snapshot()
		if runs != 2 || calls != 1 || timestamp != clock.Add(time.Second).UnixNano() {
			t.Fatalf("runs=%d record calls=%d timestamp=%d", runs, calls, timestamp)
		}
	})
}

func TestReconciliationSuccessPublicationFence(t *testing.T) {
	t.Run("candidate visible during uncertain record then latched before scheduler handling", func(t *testing.T) {
		failure := errors.New("ambiguous completion write")
		recorder := &candidateVisibleRecorder{
			entered: make(chan struct{}), release: make(chan struct{}), err: failure,
		}
		const previous = int64(1_700_000_000_000_000_000)
		status := &runtimeStatusStore{
			snapshot: statusSnapshot{
				Readiness: "ready", Progress: "idle", RetryReason: "none",
				ReconciliationCoverage: "current", ContentAuditCoverage: "current",
				ReconciliationSuccessNS: previous, ReconciliationSuccessKnown: true,
			},
			now: func() time.Time { return time.Unix(1_700_000_100, 0) },
		}
		ctx, cancel := context.WithCancel(context.Background())
		postPassEntered := make(chan struct{})
		postPassRelease := make(chan struct{})
		var releaseRecord, releasePost sync.Once
		options := serveTestSchedulerOptions(func(runCtx context.Context) error {
			return runServeReconciliationPass(runCtx, func(context.Context) error { return nil },
				serveReconciliationSuccessRecorder{recorder: recorder, status: status},
				func() time.Time { return time.Unix(1_700_000_001, 0) },
				func(_ context.Context, progress, _, _ string) {
					if progress == "idle" {
						close(postPassEntered)
						<-postPassRelease
					}
				})
		})
		options.StorageFailure = isServeStorageFailure
		done := make(chan error, 1)
		go func() { done <- runScheduler(ctx, options) }()
		joined := false
		defer func() {
			cancel()
			releaseRecord.Do(func() { close(recorder.release) })
			releasePost.Do(func() { close(postPassRelease) })
			if !joined {
				select {
				case schedulerErr := <-done:
					if schedulerErr != nil && !errors.Is(schedulerErr, errStorageSessionRecovery) {
						t.Errorf("scheduler returned during cleanup: %v", schedulerErr)
					}
				case <-time.After(2 * time.Second):
					t.Error("scheduler did not stop during cleanup")
				}
			}
		}()

		awaitServeTest(t, recorder.entered)
		candidate := statusSnapshot{
			Readiness: "ready", Progress: "idle",
			ReconciliationSuccessNS: recorder.timestamp.Load(), ReconciliationSuccessKnown: true,
		}
		status.Replace(candidate)
		pending := status.Snapshot()
		if pending.SyncUnconfirmedSeconds != nil || pending.ReconciliationSuccessKnown ||
			pending.ReconciliationSuccessNS != 0 || pending.Readiness != "ready" {
			t.Fatalf("in-flight record exposed candidate evidence: %+v", pending)
		}

		releaseRecord.Do(func() { close(recorder.release) })
		awaitServeTest(t, postPassEntered)
		latched := status.Snapshot()
		if latched.SyncUnconfirmedSeconds != nil || latched.ReconciliationSuccessKnown ||
			latched.ReconciliationSuccessNS != 0 || latched.Readiness != "unavailable" ||
			latched.Progress != "waiting" || latched.RetryReason != "storage" ||
			latched.BlockedReason != actionableBlockedReason("storage") ||
			latched.ReconciliationCoverage != "incomplete" || latched.ContentAuditCoverage != "incomplete" {
			t.Fatalf("record error did not latch unavailable status before scheduler handling: %+v", latched)
		}
		status.Replace(candidate) // A delayed ready candidate cannot undo the latch.
		if got := status.Snapshot(); got.Readiness != "unavailable" || got.SyncUnconfirmedSeconds != nil {
			t.Fatalf("replacement escaped failure latch: %+v", got)
		}
		releasePost.Do(func() { close(postPassRelease) })
		err := awaitServeTest(t, done)
		joined = true
		if !errors.Is(err, errStorageSessionRecovery) || !errors.Is(err, failure) ||
			isStorageSessionFailure(err) || !isServeStorageFailure(err) || recorder.calls.Load() != 1 {
			t.Fatalf("scheduler error=%v calls=%d", err, recorder.calls.Load())
		}
		if _, err := (serveReconciliationSuccessRecorder{recorder: recorder, status: status}).
			RecordReconciliationSuccess(context.Background(), previous+1); !errors.Is(err, errStorageSessionRecovery) ||
			!errors.Is(err, errReconciliationRecorderSessionFailed) || recorder.calls.Load() != 1 {
			t.Fatalf("latched recorder accepted a retry: err=%v calls=%d", err, recorder.calls.Load())
		}
	})

	t.Run("successful and blocked outcomes clear only the transient fence", func(t *testing.T) {
		for _, outcome := range []struct {
			name     string
			recorded bool
			wantErr  error
		}{
			{name: "recorded", recorded: true},
			{name: "blocked", recorded: false, wantErr: reconcile.ErrIncomplete},
		} {
			t.Run(outcome.name, func(t *testing.T) {
				const previous = int64(1_700_000_000_000_000_000)
				status := &runtimeStatusStore{snapshot: statusSnapshot{
					Readiness: "ready", ReconciliationSuccessNS: previous, ReconciliationSuccessKnown: true,
				}}
				recorder := &fixedServeRecorder{recorded: outcome.recorded}
				err := runServeReconciliationPass(context.Background(), func(context.Context) error { return nil },
					serveReconciliationSuccessRecorder{recorder: recorder, status: status}, time.Now,
					func(context.Context, string, string, string) {})
				if !errors.Is(err, outcome.wantErr) || recorder.calls != 1 {
					t.Fatalf("err=%v calls=%d, want %v and one call", err, recorder.calls, outcome.wantErr)
				}
				got := status.Snapshot()
				if got.Readiness != "ready" || got.ReconciliationSuccessKnown ||
					got.ReconciliationSuccessNS != 0 || got.SyncUnconfirmedSeconds != nil {
					t.Fatalf("transient fence restored discarded evidence or latched failure: %+v", got)
				}
				const refreshed = int64(1_700_000_010_000_000_000)
				status.Replace(statusSnapshot{
					Readiness: "ready", ReconciliationSuccessNS: refreshed,
					ReconciliationSuccessKnown: true,
				})
				if got := status.Snapshot(); !got.ReconciliationSuccessKnown ||
					got.ReconciliationSuccessNS != refreshed || got.SyncUnconfirmedSeconds == nil {
					t.Fatalf("reliable later refresh did not repopulate evidence: %+v", got)
				}
			})
		}
	})

	t.Run("record errors preserve identity and latch unavailable status", func(t *testing.T) {
		for _, failure := range []error{context.Canceled, syscall.EIO} {
			t.Run(failure.Error(), func(t *testing.T) {
				const previous = int64(1_700_000_000_000_000_000)
				status := &runtimeStatusStore{snapshot: statusSnapshot{
					Readiness: "ready", ReconciliationSuccessNS: previous, ReconciliationSuccessKnown: true,
				}}
				recorder := &fixedServeRecorder{err: failure}
				err := runServeReconciliationPass(context.Background(), func(context.Context) error { return nil },
					serveReconciliationSuccessRecorder{recorder: recorder, status: status}, time.Now,
					func(context.Context, string, string, string) {})
				got := status.Snapshot()
				if !errors.Is(err, failure) || !errors.Is(err, errStorageSessionRecovery) ||
					got.Readiness != "unavailable" || got.SyncUnconfirmedSeconds != nil ||
					got.ReconciliationSuccessKnown || got.ReconciliationSuccessNS != 0 {
					t.Fatalf("record err=%v status=%+v", err, got)
				}
			})
		}
	})

	t.Run("ordinary pass failure keeps the prior publication policy", func(t *testing.T) {
		passErr := errors.New("ordinary reconciliation failure")
		const previous = int64(1_700_000_000_000_000_000)
		status := &runtimeStatusStore{snapshot: statusSnapshot{
			Readiness: "ready", ReconciliationSuccessNS: previous, ReconciliationSuccessKnown: true,
		}}
		recorder := &fixedServeRecorder{recorded: true}
		err := runServeReconciliationPass(context.Background(), func(context.Context) error { return passErr },
			serveReconciliationSuccessRecorder{recorder: recorder, status: status}, time.Now,
			func(context.Context, string, string, string) {})
		got := status.Snapshot()
		if err != passErr || recorder.calls != 0 || !got.ReconciliationSuccessKnown ||
			got.ReconciliationSuccessNS != previous || isStorageSessionFailure(err) {
			t.Fatalf("ordinary pass err=%v calls=%d status=%+v", err, recorder.calls, got)
		}
	})
}

func TestReconciliationSuccessLiveUncertainty(t *testing.T) {
	const (
		readers          = 6
		previousNS       = int64(1_700_000_000_000_000_000)
		candidateNS      = previousNS + 5*reconciliationNanosPerSecond
		firstResponseNS  = previousNS + 20*reconciliationNanosPerSecond
		secondResponseNS = previousNS + 30*reconciliationNanosPerSecond
		thirdResponseNS  = previousNS + 40*reconciliationNanosPerSecond
	)
	failure := errors.New("ambiguous completion write")
	recorder := &candidateVisibleRecorder{
		entered: make(chan struct{}), release: make(chan struct{}), err: failure,
	}
	evidence := &modeledReconciliationEvidence{}
	var nowNS atomic.Int64
	var nowCalls atomic.Int32
	nowNS.Store(firstResponseNS)
	status := &runtimeStatusStore{
		snapshot: statusSnapshot{
			Readiness: "ready", Progress: "idle", RetryReason: "none",
			ReconciliationCoverage: "current", ContentAuditCoverage: "current",
			ReconciliationSuccessNS: previousNS, ReconciliationSuccessKnown: true,
		},
		now: func() time.Time {
			nowCalls.Add(1)
			return time.Unix(0, nowNS.Load())
		},
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stopEndpoint, err := serveStatusEndpoint(listener, func() error { return nil }, status)
	if err != nil {
		_ = listener.Close()
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var releaseRecord, releaseCollector, releasePostPass sync.Once
	postPassEntered := make(chan struct{})
	postPassRelease := make(chan struct{})
	collectorCaptured := make(chan struct{})
	collectorRelease := make(chan struct{})
	collectorDone := make(chan struct{})
	schedulerDone := make(chan error, 1)
	var readersDone sync.WaitGroup
	schedulerStarted, collectorStarted := false, false
	schedulerJoined, collectorJoined, endpointStopped := false, false, false
	var stopOnce sync.Once
	var endpointStopErr error
	stopEndpointOnce := func() error {
		stopOnce.Do(func() { endpointStopErr = stopEndpoint() })
		return endpointStopErr
	}
	defer func() {
		cancel()
		releaseRecord.Do(func() { close(recorder.release) })
		releaseCollector.Do(func() { close(collectorRelease) })
		releasePostPass.Do(func() { close(postPassRelease) })
		if collectorStarted && !collectorJoined {
			select {
			case <-collectorDone:
			case <-time.After(2 * time.Second):
				t.Error("candidate collector did not stop during cleanup")
			}
		}
		if schedulerStarted && !schedulerJoined {
			select {
			case schedulerErr := <-schedulerDone:
				if schedulerErr != nil && !errors.Is(schedulerErr, errStorageSessionRecovery) {
					t.Errorf("scheduler returned during cleanup: %v", schedulerErr)
				}
			case <-time.After(2 * time.Second):
				t.Error("scheduler did not stop during cleanup")
			}
		}
		readersDone.Wait()
		if !endpointStopped {
			if stopErr := stopEndpointOnce(); stopErr != nil {
				t.Errorf("stop status endpoint: %v", stopErr)
			}
		}
	}()
	httpClient := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}

	readLive := func(requestCtx context.Context) (snapshot statusSnapshot, age json.RawMessage, retErr error) {
		requestCtx, requestCancel := context.WithTimeout(requestCtx, 2*time.Second)
		defer requestCancel()
		request, err := http.NewRequestWithContext(requestCtx, http.MethodGet,
			"http://"+listener.Addr().String()+"/status", nil)
		if err != nil {
			return statusSnapshot{}, nil, err
		}
		response, err := httpClient.Do(request)
		if err != nil {
			return statusSnapshot{}, nil, err
		}
		defer func() {
			retErr = errors.Join(retErr, response.Body.Close())
		}()
		if response.StatusCode != http.StatusOK {
			return statusSnapshot{}, nil, fmt.Errorf("status endpoint returned %s", response.Status)
		}
		body, err := io.ReadAll(response.Body)
		if err != nil {
			return statusSnapshot{}, nil, err
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(body, &fields); err != nil {
			return statusSnapshot{}, nil, err
		}
		if err := json.Unmarshal(body, &snapshot); err != nil {
			return statusSnapshot{}, nil, err
		}
		var present bool
		age, present = fields["sync_unconfirmed_seconds"]
		if !present {
			return statusSnapshot{}, nil, errors.New("response omitted sync_unconfirmed_seconds")
		}
		return snapshot, age, nil
	}
	readConcurrentBatch := func(label string, wantGeneratedAt int64, wantReadiness string) {
		t.Helper()
		beforeReads, beforeRecords, beforeClockCalls := evidence.reads.Load(), recorder.calls.Load(), nowCalls.Load()
		start := make(chan struct{})
		type result struct {
			snapshot statusSnapshot
			age      json.RawMessage
			err      error
		}
		results := make(chan result, readers)
		var batch sync.WaitGroup
		batch.Add(readers)
		for i := 0; i < readers; i++ {
			readersDone.Add(1)
			go func() {
				defer readersDone.Done()
				defer batch.Done()
				<-start
				snapshot, age, err := readLive(ctx)
				results <- result{snapshot: snapshot, age: age, err: err}
			}()
		}
		close(start)
		batch.Wait()
		for i := 0; i < readers; i++ {
			got := <-results
			if got.err != nil {
				t.Errorf("%s live read: %v", label, got.err)
				continue
			}
			if string(got.age) != "null" || got.snapshot.SyncUnconfirmedSeconds != nil {
				t.Errorf("%s exposed sync_unconfirmed_seconds=%s (%v), want present null",
					label, got.age, got.snapshot.SyncUnconfirmedSeconds)
			}
			if got.snapshot.Readiness != wantReadiness {
				t.Errorf("%s readiness=%q, want %q", label, got.snapshot.Readiness, wantReadiness)
			}
			if got.snapshot.GeneratedAt.UnixNano() != wantGeneratedAt {
				t.Errorf("%s generated_at=%s, want response clock %s", label,
					got.snapshot.GeneratedAt, time.Unix(0, wantGeneratedAt))
			}
		}
		if got := nowCalls.Load() - beforeClockCalls; got != readers {
			t.Errorf("%s endpoint sampled its clock %d times for %d reads", label, got, readers)
		}
		if got := evidence.reads.Load(); got != beforeReads {
			t.Errorf("%s live endpoint touched modeled repository: reads %d -> %d", label, beforeReads, got)
		}
		if got := recorder.calls.Load(); got != beforeRecords {
			t.Errorf("%s live endpoint touched recorder: calls %d -> %d", label, beforeRecords, got)
		}
	}

	trusted := status.Snapshot()
	if trusted.SyncUnconfirmedSeconds == nil || *trusted.SyncUnconfirmedSeconds != 20 ||
		trusted.ReconciliationSuccessNS != previousNS || !trusted.ReconciliationSuccessKnown {
		t.Fatalf("pre-fence copied trusted history was not retained: %+v", trusted)
	}

	options := serveTestSchedulerOptions(func(runCtx context.Context) error {
		return runServeReconciliationPass(runCtx, func(context.Context) error { return nil },
			serveReconciliationSuccessRecorder{recorder: recorder, status: status},
			func() time.Time { return time.Unix(0, candidateNS) },
			func(_ context.Context, progress, _, _ string) {
				if progress == "working" {
					status.Replace(statusSnapshot{
						Readiness: "ready", Progress: "working", RetryReason: "none",
						ReconciliationCoverage: "current", ContentAuditCoverage: "current",
						ReconciliationSuccessNS: previousNS, ReconciliationSuccessKnown: true,
					})
				}
				if progress == "idle" {
					status.Replace(statusSnapshot{
						Readiness: "ready", Progress: "idle", RetryReason: "none",
						ReconciliationCoverage: "current", ContentAuditCoverage: "current",
						ReconciliationSuccessNS: recorder.timestamp.Load(), ReconciliationSuccessKnown: true,
					})
					close(postPassEntered)
					<-postPassRelease
				}
			})
	})
	options.StorageFailure = isServeStorageFailure
	schedulerStarted = true
	go func() { schedulerDone <- runScheduler(ctx, options) }()

	awaitServeTest(t, recorder.entered)
	evidence.timestamp.Store(recorder.timestamp.Load())
	collectorStarted = true
	go func() {
		defer close(collectorDone)
		timestamp, known, readErr := evidence.LastReconciliationSuccess(ctx)
		if readErr == nil && known {
			evidence.timestamp.Store(timestamp)
		}
		close(collectorCaptured)
		<-collectorRelease
		if readErr == nil && known {
			status.Replace(statusSnapshot{
				Readiness: "ready", Progress: "idle", RetryReason: "none",
				ReconciliationCoverage: "current", ContentAuditCoverage: "current",
				ReconciliationSuccessNS: timestamp, ReconciliationSuccessKnown: true,
			})
		}
	}()
	awaitServeTest(t, collectorCaptured)
	if recorder.timestamp.Load() != candidateNS {
		t.Fatalf("recorder candidate=%d, want %d", recorder.timestamp.Load(), candidateNS)
	}
	if evidence.timestamp.Load() != candidateNS || evidence.reads.Load() != 1 {
		t.Fatalf("collector captured timestamp=%d reads=%d, want candidate %d and one read",
			evidence.timestamp.Load(), evidence.reads.Load(), candidateNS)
	}
	inFlight := status.Snapshot()
	if inFlight.SyncUnconfirmedSeconds != nil || inFlight.ReconciliationSuccessKnown ||
		inFlight.ReconciliationSuccessNS != 0 || inFlight.Readiness != "ready" {
		t.Fatalf("recording fence exposed candidate evidence: %+v", inFlight)
	}
	readConcurrentBatch("record held", firstResponseNS, "ready")

	releaseRecord.Do(func() { close(recorder.release) })
	awaitServeTest(t, postPassEntered)
	latched := status.Snapshot()
	if latched.SyncUnconfirmedSeconds != nil || latched.ReconciliationSuccessKnown ||
		latched.ReconciliationSuccessNS != 0 || latched.Readiness != "unavailable" ||
		latched.Progress != "waiting" || latched.RetryReason != "storage" ||
		latched.BlockedReason != actionableBlockedReason("storage") ||
		latched.ReconciliationCoverage != "incomplete" || latched.ContentAuditCoverage != "incomplete" {
		t.Fatalf("record error did not latch unavailable status before scheduler handling: %+v", latched)
	}
	nowNS.Store(secondResponseNS)
	releaseCollector.Do(func() { close(collectorRelease) })
	awaitServeTest(t, collectorDone)
	collectorJoined = true
	readConcurrentBatch("error latched before scheduler recovery", secondResponseNS, "unavailable")

	for i := 0; i < 3; i++ {
		timestamp, known, readErr := evidence.LastReconciliationSuccess(ctx)
		if readErr != nil || !known || timestamp != candidateNS {
			t.Fatalf("modeled same-session read %d=(%d,%v,%v), want candidate success", i, timestamp, known, readErr)
		}
		status.Replace(statusSnapshot{
			Readiness: "ready", Progress: "idle", RetryReason: "none",
			ReconciliationCoverage: "current", ContentAuditCoverage: "current",
			ReconciliationSuccessNS: timestamp, ReconciliationSuccessKnown: true,
		})
		got := status.Snapshot()
		if got.Readiness != "unavailable" || got.ReconciliationCoverage != "incomplete" ||
			got.ContentAuditCoverage != "incomplete" || got.SyncUnconfirmedSeconds != nil ||
			got.ReconciliationSuccessKnown || got.ReconciliationSuccessNS != 0 {
			t.Fatalf("ready replacement %d escaped failure latch or retained cached evidence: %+v", i, got)
		}
	}
	nowNS.Store(thirdResponseNS)
	readConcurrentBatch("repeated updates after error", thirdResponseNS, "unavailable")
	releasePostPass.Do(func() { close(postPassRelease) })
	schedulerErr := awaitServeTest(t, schedulerDone)
	schedulerJoined = true
	if !errors.Is(schedulerErr, errStorageSessionRecovery) ||
		!errors.Is(schedulerErr, failure) || !isServeStorageFailure(schedulerErr) {
		t.Fatalf("scheduler error=%v, want storage recovery preserving %v", schedulerErr, failure)
	}
	if retryRecorded, retryErr := (serveReconciliationSuccessRecorder{recorder: recorder, status: status}).
		RecordReconciliationSuccess(context.Background(), candidateNS+1); retryRecorded ||
		!errors.Is(retryErr, errStorageSessionRecovery) ||
		!errors.Is(retryErr, errReconciliationRecorderSessionFailed) || recorder.calls.Load() != 1 {
		t.Fatalf("latched retry recorded=%v err=%v underlying calls=%d", retryRecorded, retryErr, recorder.calls.Load())
	}
	afterRetry := status.Snapshot()
	if afterRetry.Readiness != "unavailable" || afterRetry.ReconciliationSuccessKnown ||
		afterRetry.ReconciliationSuccessNS != 0 || afterRetry.SyncUnconfirmedSeconds != nil {
		t.Fatalf("rejected retry changed the failure latch: %+v", afterRetry)
	}
	if err := stopEndpointOnce(); err != nil {
		t.Fatalf("stop status endpoint: %v", err)
	}
	endpointStopped = true

	for _, outcome := range []struct {
		name     string
		recorded bool
		wantErr  error
	}{
		{name: "true nil", recorded: true},
		{name: "false nil", recorded: false, wantErr: reconcile.ErrIncomplete},
	} {
		t.Run(outcome.name+" permits reliable refresh", func(t *testing.T) {
			controlStatus := &runtimeStatusStore{snapshot: statusSnapshot{
				Readiness: "ready", ReconciliationSuccessNS: previousNS, ReconciliationSuccessKnown: true,
			}}
			controlRecorder := &fixedServeRecorder{recorded: outcome.recorded}
			runErr := runServeReconciliationPass(context.Background(),
				func(context.Context) error { return nil },
				serveReconciliationSuccessRecorder{recorder: controlRecorder, status: controlStatus},
				func() time.Time { return time.Unix(0, candidateNS) },
				func(context.Context, string, string, string) {})
			if !errors.Is(runErr, outcome.wantErr) || controlRecorder.calls != 1 {
				t.Fatalf("pass err=%v calls=%d, want %v and one call", runErr, controlRecorder.calls, outcome.wantErr)
			}
			controlEvidence := &modeledReconciliationEvidence{}
			controlEvidence.timestamp.Store(candidateNS)
			timestamp, known, readErr := controlEvidence.LastReconciliationSuccess(context.Background())
			if readErr != nil || !known {
				t.Fatalf("reliable post-pass read=(%d,%v,%v)", timestamp, known, readErr)
			}
			controlStatus.Replace(statusSnapshot{
				Readiness: "ready", ReconciliationSuccessNS: timestamp, ReconciliationSuccessKnown: true,
			})
			got := controlStatus.Snapshot()
			if got.Readiness != "ready" || !got.ReconciliationSuccessKnown ||
				got.ReconciliationSuccessNS != candidateNS || got.SyncUnconfirmedSeconds == nil {
				t.Fatalf("reliable refresh after non-error outcome failed: %+v", got)
			}
		})
	}
}

func recorderPass(events *[]string) func(context.Context) error {
	return func(context.Context) error {
		*events = append(*events, "pass")
		return nil
	}
}
