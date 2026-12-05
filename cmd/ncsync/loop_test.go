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

	"ncsync/internal/config"
	"ncsync/internal/controller"
	"ncsync/internal/dav"
	"ncsync/internal/push"
	"ncsync/internal/volume"
)

type fakeHintSource struct {
	hints   chan struct{}
	status  chan bool
	initial chan error
	ready   atomic.Bool
}

func TestSchedulerYieldsStorageSessionFailureToSupervisor(t *testing.T) {
	err := runScheduler(context.Background(), schedulerOptions{
		Run: func(context.Context) error {
			return volume.ErrIdentity
		},
		StorageFailure: isStorageSessionFailure,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if !errors.Is(err, errStorageSessionRecovery) || !errors.Is(err, volume.ErrIdentity) {
		t.Fatalf("scheduler error = %v, want storage recovery marker and identity cause", err)
	}
}

func newFakeHintSource(ready bool, initial error) *fakeHintSource {
	f := &fakeHintSource{
		hints:   make(chan struct{}, 1),
		status:  make(chan bool, 1),
		initial: make(chan error, 1),
	}
	f.ready.Store(ready)
	f.initial <- initial
	return f
}

func (f *fakeHintSource) Hints() <-chan struct{}      { return f.hints }
func (f *fakeHintSource) StatusChanges() <-chan bool  { return f.status }
func (f *fakeHintSource) InitialResult() <-chan error { return f.initial }
func (f *fakeHintSource) Ready() bool                 { return f.ready.Load() }
func (f *fakeHintSource) setReady(ready bool)         { f.ready.Store(ready); f.status <- ready }
func schedulerLogger() *slog.Logger                   { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
func enqueueHint(f *fakeHintSource) {
	select {
	case f.hints <- struct{}{}:
	default:
	}
}

func TestSchedulerSerializesAndCoalescesHintsWhilePassRuns(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener := newFakeHintSource(true, nil)
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	var active, maximum, passes atomic.Int32
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run: func(context.Context) error {
				current := active.Add(1)
				for old := maximum.Load(); current > old && !maximum.CompareAndSwap(old, current); old = maximum.Load() {
				}
				passes.Add(1)
				started <- struct{}{}
				<-release
				active.Add(-1)
				return nil
			},
			Listener: listener, PushMode: config.PushModeAuto,
			Poll: time.Hour, Logger: schedulerLogger(),
		})
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("initial sync did not start")
	}
	enqueueHint(listener)
	enqueueHint(listener)
	// A late event in the same blocked pass must still leave one follow-up queued.
	enqueueHint(listener)
	close(release)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("pending notification did not trigger a follow-up pass")
	}
	time.Sleep(80 * time.Millisecond)
	if got := passes.Load(); got != 2 {
		t.Fatalf("pass count while healthy and idle = %d, want 2", got)
	}
	if got := maximum.Load(); got != 1 {
		t.Fatalf("maximum concurrent passes = %d, want 1", got)
	}
	cancel()
	if err := <-loopDone; err != nil {
		t.Fatalf("scheduler returned %v", err)
	}
}

func TestSchedulerPollingContinuesWhenPushBecomesReady(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener := newFakeHintSource(false, push.ErrAuthentication)
	var passes atomic.Int32
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run:      func(context.Context) error { passes.Add(1); return nil },
			Listener: listener, PushMode: config.PushModeAuto,
			Poll: 20 * time.Millisecond, Logger: schedulerLogger(),
		})
	}()
	waitForPassCount(t, &passes, 1)
	waitForPassCount(t, &passes, 2) // auto mode keeps polling while setup is unavailable
	beforeReady := passes.Load()
	listener.setReady(true)
	waitForPassCount(t, &passes, beforeReady+2)
	if got := passes.Load(); got < beforeReady+2 {
		t.Fatalf("independent polls stopped after push became ready: count = %d", got)
	}
	// The authentication catch-up hint remains useful in addition to polling.
	beforeHint := passes.Load()
	enqueueHint(listener)
	waitForPassCount(t, &passes, beforeHint+1)
	if got := passes.Load(); got < beforeHint+1 {
		t.Fatalf("push hint did not trigger a pass: count = %d", got)
	}
	cancel()
	if err := <-loopDone; err != nil {
		t.Fatalf("scheduler returned %v", err)
	}
}

func TestSchedulerRequiredUnavailableStillPollsAndOnceBypasses(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener := newFakeHintSource(false, push.ErrAuthentication)
	var passes atomic.Int32
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run:      func(context.Context) error { passes.Add(1); return nil },
			Listener: listener, PushMode: config.PushModeRequired,
			Poll: 20 * time.Millisecond, Logger: schedulerLogger(),
		})
	}()
	waitForPassCount(t, &passes, 2)
	select {
	case err := <-loopDone:
		t.Fatalf("required listener auth failure stopped continuous runtime: %v", err)
	default:
	}
	if got := passes.Load(); got < 2 {
		t.Fatalf("required push mode disabled independent polling: %d passes", got)
	}
	listener.setReady(true)
	enqueueHint(listener)
	waitForPassCount(t, &passes, 1)
	cancel()
	if err := <-loopDone; err != nil {
		t.Fatalf("scheduler returned %v", err)
	}

	passes.Store(0)
	err := runScheduler(context.Background(), schedulerOptions{
		Run:      func(context.Context) error { passes.Add(1); return nil },
		Listener: listener, PushMode: config.PushModeRequired, Once: true,
		Poll: time.Millisecond, Logger: schedulerLogger(),
	})
	if err != nil {
		t.Fatalf("one-shot scheduler returned %v", err)
	}
	if got := passes.Load(); got != 1 {
		t.Fatalf("one-shot pass count = %d, want 1", got)
	}
}

func TestSchedulerRefreshesCredentialsAndRecoversWithOneBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var credential atomic.Value
	credential.Store("revoked")
	var seen atomic.Value
	var passes, recreates atomic.Int32
	firstFailed := make(chan struct{})
	var statesMu sync.Mutex
	var states []controller.State
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run: func(context.Context) error {
				passes.Add(1)
				if credential.Load().(string) == "revoked" {
					select {
					case <-firstFailed:
					default:
						close(firstFailed)
					}
					return dav.ErrAuth
				}
				return nil
			},
			RefreshCredentials: func(context.Context) (bool, error) {
				current := credential.Load().(string)
				previous, _ := seen.Load().(string)
				seen.Store(current)
				return previous != current, nil
			},
			RecreateTransports: func() { recreates.Add(1) },
			StateChanged: func(state controller.State, _ error, _ time.Duration) {
				statesMu.Lock()
				states = append(states, state)
				statesMu.Unlock()
			},
			PushMode: config.PushModeOff, Poll: time.Second,
			RetryMin: 20 * time.Millisecond, RetryMax: 40 * time.Millisecond,
			Jitter: func(delay time.Duration) time.Duration { return delay },
			Logger: schedulerLogger(),
		})
	}()
	waitForPassCount(t, &passes, 1)
	select {
	case <-firstFailed:
	case <-time.After(time.Second):
		t.Fatal("first authentication failure was not observed")
	}
	credential.Store("rotated")
	waitForPassCount(t, &passes, 2)
	cancel()
	if err := <-loopDone; err != nil {
		t.Fatalf("scheduler returned %v", err)
	}
	if got := recreates.Load(); got < 2 {
		t.Fatalf("transport recreation count = %d, want refresh for both credential generations", got)
	}
	statesMu.Lock()
	defer statesMu.Unlock()
	var recovering, waiting, idle bool
	for _, state := range states {
		recovering = recovering || state == controller.StateRecovering
		waiting = waiting || state == controller.StateWaiting
		idle = idle || state == controller.StateIdle
	}
	if !recovering || !waiting || !idle {
		t.Fatalf("recovery state sequence missing expected states: %v", states)
	}
}

func TestSchedulerRunsBoundedDependencyProbeIndependentOfSyncPasses(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener := newFakeHintSource(true, nil)
	var probes, passes atomic.Int32
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run: func(context.Context) error { passes.Add(1); return nil },
			Probe: func(context.Context) error {
				if probes.Add(1) == 2 {
					return errors.New("storage temporarily unavailable")
				}
				return nil
			},
			Listener: listener, PushMode: config.PushModeAuto,
			ProbeInterval: 20 * time.Millisecond,
			RetryMin:      10 * time.Millisecond, RetryMax: 20 * time.Millisecond,
			Jitter: func(delay time.Duration) time.Duration { return delay },
			Logger: schedulerLogger(),
		})
	}()
	waitForPassCount(t, &passes, 1)
	deadline := time.Now().Add(time.Second)
	for passes.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := probes.Load(); got < 3 {
		t.Fatalf("dependency probe count = %d, want independent probe, failure and recovery", got)
	}
	if got := passes.Load(); got != 2 {
		t.Fatalf("sync pass count = %d, want only recovery pass after probe failure", got)
	}
	cancel()
	if err := <-loopDone; err != nil {
		t.Fatalf("scheduler returned %v", err)
	}
}

func TestSchedulerKeepsFatalOutcomeBlockedUntilCorrection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var unsafe atomic.Bool
	unsafe.Store(true)
	var passes atomic.Int32
	states := make(chan controller.State, 16)
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run: func(context.Context) error {
				passes.Add(1)
				if unsafe.Load() {
					return controller.Fatal(errors.New("volume identity uncertain"))
				}
				return nil
			},
			PushMode: config.PushModeOff, Poll: time.Second,
			RetryMin: 10 * time.Millisecond, RetryMax: 20 * time.Millisecond,
			Jitter:       func(delay time.Duration) time.Duration { return delay },
			StateChanged: func(state controller.State, _ error, _ time.Duration) { states <- state },
			Logger:       schedulerLogger(),
		})
	}()
	select {
	case state := <-states:
		if state != controller.StateStarting {
			t.Fatalf("first controller state = %q, want starting", state)
		}
	case <-time.After(time.Second):
		t.Fatal("controller did not report starting")
	}
	waitedBlocked := false
	deadline := time.After(time.Second)
forStates:
	for !waitedBlocked {
		select {
		case state := <-states:
			waitedBlocked = state == controller.StateBlocked
		case <-deadline:
			break forStates
		}
	}
	if !waitedBlocked {
		t.Fatal("fatal outcome did not enter blocked state")
	}
	unsafe.Store(false)
	waitForPassCount(t, &passes, 2)
	waitedIdle := false
	idleDeadline := time.After(time.Second)
	for !waitedIdle {
		select {
		case state := <-states:
			waitedIdle = state == controller.StateIdle
		case <-idleDeadline:
			t.Fatal("corrected fatal condition did not return to idle")
		}
	}
	cancel()
	if err := <-loopDone; err != nil {
		t.Fatalf("scheduler returned %v", err)
	}
}

func TestSchedulerStopsAdmissionAndCancelsCurrentWorkOnShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	var stopped atomic.Int32
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run: func(ctx context.Context) error {
				close(started)
				<-ctx.Done()
				return ctx.Err()
			},
			StopAdmission: func() { stopped.Add(1) },
			PushMode:      config.PushModeOff, Logger: schedulerLogger(),
		})
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("sync work did not start")
	}
	cancel()
	select {
	case err := <-loopDone:
		if err != nil {
			t.Fatalf("scheduler returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("scheduler did not stop after work cancellation")
	}
	if got := stopped.Load(); got != 1 {
		t.Fatalf("stop-admission calls = %d, want exactly one", got)
	}
}

func TestSchedulerRequiredDisconnectKeepsPollingEnabled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener := newFakeHintSource(true, nil)
	var passes atomic.Int32
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run:      func(context.Context) error { passes.Add(1); return nil },
			Listener: listener, PushMode: config.PushModeRequired,
			Poll: 20 * time.Millisecond, Logger: schedulerLogger(),
		})
	}()
	waitForPassCount(t, &passes, 1)
	listener.setReady(false)
	waitForPassCount(t, &passes, 3)
	if got := passes.Load(); got < 3 {
		t.Fatalf("required-mode disconnect stopped polling: count = %d", got)
	}
	cancel()
	if err := <-loopDone; err != nil {
		t.Fatalf("scheduler returned %v", err)
	}
}

func TestSchedulerOffAndHealthyPushBothPoll(t *testing.T) {
	t.Run("off polls", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var passes atomic.Int32
		loopDone := make(chan error, 1)
		go func() {
			loopDone <- runScheduler(ctx, schedulerOptions{
				Run:      func(context.Context) error { passes.Add(1); return nil },
				PushMode: config.PushModeOff, Poll: 20 * time.Millisecond, Logger: schedulerLogger(),
			})
		}()
		waitForPassCount(t, &passes, 2)
		cancel()
		if err := <-loopDone; err != nil {
			t.Fatalf("scheduler returned %v", err)
		}
	})
	t.Run("healthy push", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		listener := newFakeHintSource(true, nil)
		var passes atomic.Int32
		loopDone := make(chan error, 1)
		go func() {
			loopDone <- runScheduler(ctx, schedulerOptions{
				Run:      func(context.Context) error { passes.Add(1); return nil },
				Listener: listener, PushMode: config.PushModeAuto,
				Poll: 20 * time.Millisecond, FullScanInterval: time.Hour, Logger: schedulerLogger(),
			})
		}()
		waitForPassCount(t, &passes, 2)
		cancel()
		if err := <-loopDone; err != nil {
			t.Fatalf("scheduler returned %v", err)
		}
	})
}

func TestSchedulerSchedulesFullEnumerationIndependently(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var scheduled, runs atomic.Int32
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run: func(context.Context) error { runs.Add(1); return nil },
			ScheduleFullScan: func(context.Context) error {
				if scheduled.Add(1) == 1 {
					return errors.New("temporary full-scan enqueue failure")
				}
				return nil
			},
			PushMode: config.PushModeOff, Poll: time.Hour, FullScanInterval: 20 * time.Millisecond,
			RetryMin: 10 * time.Millisecond, RetryMax: 10 * time.Millisecond,
			Jitter: func(delay time.Duration) time.Duration { return delay },
			Logger: schedulerLogger(),
		})
	}()
	waitForPassCount(t, &runs, 2)
	if got := scheduled.Load(); got < 2 {
		t.Fatalf("full enumeration schedule retries = %d, want at least 2", got)
	}
	cancel()
	if err := <-loopDone; err != nil {
		t.Fatalf("scheduler returned %v", err)
	}
}

func TestSchedulerCoalescesFullScanTickWhileRetryIsPending(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var scheduled, runs atomic.Int32
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run: func(context.Context) error {
				if runs.Add(1) == 1 {
					return errors.New("temporary dependency failure")
				}
				cancel()
				return nil
			},
			ScheduleFullScan: func(context.Context) error { scheduled.Add(1); return nil },
			PushMode:         config.PushModeOff, Poll: time.Hour, FullScanInterval: 10 * time.Millisecond,
			RetryMin: 120 * time.Millisecond, RetryMax: 120 * time.Millisecond,
			Jitter: func(delay time.Duration) time.Duration { return delay }, Logger: schedulerLogger(),
		})
	}()
	waitForPassCount(t, &runs, 1)
	time.Sleep(40 * time.Millisecond) // at least one full-scan tick while the retry timer is pending.
	if runs.Load() != 1 || scheduled.Load() != 0 {
		t.Fatalf("failed-pass full-scan tick bypassed retry: runs=%d schedules=%d", runs.Load(), scheduled.Load())
	}
	select {
	case err := <-loopDone:
		if err != nil {
			t.Fatalf("scheduler returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("coalesced full scan did not run on the scheduled retry")
	}
	if runs.Load() != 2 || scheduled.Load() != 1 {
		t.Fatalf("coalesced retry result: runs=%d schedules=%d", runs.Load(), scheduled.Load())
	}
}

func TestSchedulerDefersHintsUntilFailedPassRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener := newFakeHintSource(true, nil)
	var passes atomic.Int32
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run: func(context.Context) error {
				if passes.Add(1) == 1 {
					return errors.New("temporary DAV failure")
				}
				return nil
			},
			Listener: listener, PushMode: config.PushModeAuto,
			Poll: 100 * time.Millisecond, RetryMin: 100 * time.Millisecond,
			RetryMax: 200 * time.Millisecond, Jitter: func(delay time.Duration) time.Duration { return delay },
			Logger: schedulerLogger(),
		})
	}()
	waitForPassCount(t, &passes, 1)
	for range 100 {
		enqueueHint(listener)
	}
	time.Sleep(40 * time.Millisecond)
	if got := passes.Load(); got != 1 {
		t.Fatalf("failed pass retried immediately on hint: count = %d", got)
	}
	waitForPassCount(t, &passes, 2)
	cancel()
	if err := <-loopDone; err != nil {
		t.Fatalf("scheduler returned %v", err)
	}
}

func waitForPassCount(t *testing.T, passes *atomic.Int32, want int32) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if passes.Load() >= want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("pass count = %d, want at least %d", passes.Load(), want)
}
