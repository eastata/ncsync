package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/push"
)

type fakeHintSource struct {
	hints   chan struct{}
	status  chan bool
	initial chan error
	ready   atomic.Bool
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
			Poll: 20 * time.Millisecond, Logger: schedulerLogger(),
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

func TestSchedulerFallbackPollingStopsWhenPushBecomesReady(t *testing.T) {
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
	fallbackPasses := passes.Load()
	listener.setReady(true)
	time.Sleep(60 * time.Millisecond) // let any old fallback poll tick go stale
	if got := passes.Load(); got != fallbackPasses {
		t.Fatalf("stale fallback poll ran after push became ready: count = %d, want %d", got, fallbackPasses)
	}
	enqueueHint(listener) // authentication catch-up
	waitForPassCount(t, &passes, fallbackPasses+1)
	time.Sleep(100 * time.Millisecond)
	if got := passes.Load(); got != fallbackPasses+1 {
		t.Fatalf("pass count after push became healthy = %d, want %d", got, fallbackPasses+1)
	}
	cancel()
	if err := <-loopDone; err != nil {
		t.Fatalf("scheduler returned %v", err)
	}
}

func TestSchedulerRequiredFailureAndOnceBypass(t *testing.T) {
	listener := newFakeHintSource(false, push.ErrAuthentication)
	var passes atomic.Int32
	err := runScheduler(context.Background(), schedulerOptions{
		Run:      func(context.Context) error { passes.Add(1); return nil },
		Listener: listener, PushMode: config.PushModeRequired,
		Poll: time.Millisecond, Logger: schedulerLogger(),
	})
	if !errors.Is(err, push.ErrAuthentication) {
		t.Fatalf("required startup error = %v, want authentication rejection", err)
	}
	if got := passes.Load(); got != 0 {
		t.Fatalf("passes before required push readiness = %d, want 0", got)
	}

	passes.Store(0)
	err = runScheduler(context.Background(), schedulerOptions{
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

func TestSchedulerRequiredDisconnectDoesNotEnablePolling(t *testing.T) {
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
	time.Sleep(80 * time.Millisecond)
	if got := passes.Load(); got != 1 {
		t.Fatalf("required-mode disconnect triggered fallback polling: count = %d", got)
	}
	cancel()
	if err := <-loopDone; err != nil {
		t.Fatalf("scheduler returned %v", err)
	}
}

func TestSchedulerOffPollingAndHealthyReconciliation(t *testing.T) {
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
	t.Run("healthy reconciliation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		listener := newFakeHintSource(true, nil)
		var passes atomic.Int32
		loopDone := make(chan error, 1)
		go func() {
			loopDone <- runScheduler(ctx, schedulerOptions{
				Run:      func(context.Context) error { passes.Add(1); return nil },
				Listener: listener, PushMode: config.PushModeAuto,
				Poll: time.Second, Reconcile: 20 * time.Millisecond, Logger: schedulerLogger(),
			})
		}()
		waitForPassCount(t, &passes, 2)
		cancel()
		if err := <-loopDone; err != nil {
			t.Fatalf("scheduler returned %v", err)
		}
	})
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
			Poll: 100 * time.Millisecond, Logger: schedulerLogger(),
		})
	}()
	waitForPassCount(t, &passes, 1)
	enqueueHint(listener)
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
