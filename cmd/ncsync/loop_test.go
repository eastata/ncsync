package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"ncsync/internal/controller"
	"ncsync/internal/push"
	"ncsync/internal/reconcile"
)

func TestSchedulerRetriesWithoutPush(t *testing.T) {
	for _, failure := range []error{errors.New("unavailable"), reconcile.ErrIncomplete} {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		runs := 0
		err := runScheduler(ctx, schedulerOptions{
			Run: func(context.Context) error {
				runs++
				if runs == 1 {
					return failure
				}
				cancel()
				return nil
			},
			Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			Poll:   time.Millisecond, RetryMin: time.Millisecond, RetryMax: time.Millisecond,
			Jitter: func(delay time.Duration) time.Duration { return delay },
		})
		cancel()
		if err != nil || runs != 2 {
			t.Fatalf("failure=%v: runs=%d err=%v", failure, runs, err)
		}
	}
}

func TestSchedulerReturnsStorageRecovery(t *testing.T) {
	failure := errors.New("storage unavailable")
	err := runScheduler(context.Background(), schedulerOptions{
		Run:            func(context.Context) error { return failure },
		StorageFailure: func(err error) bool { return errors.Is(err, failure) },
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if !errors.Is(err, errStorageSessionRecovery) || !errors.Is(err, failure) {
		t.Fatalf("storage failure was not preserved: %v", err)
	}
	if controller.Classify(context.Canceled) != controller.OutcomeCanceled {
		t.Fatal("cancellation classification changed")
	}
}

type schedulerHintTestListener struct {
	hints   chan struct{}
	status  chan bool
	initial chan error
}

func (l *schedulerHintTestListener) Hints() <-chan struct{}      { return l.hints }
func (l *schedulerHintTestListener) StatusChanges() <-chan bool  { return l.status }
func (l *schedulerHintTestListener) InitialResult() <-chan error { return l.initial }
func (l *schedulerHintTestListener) Ready() bool                 { return false }

func TestSchedulerPushHints(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener := &schedulerHintTestListener{
		hints: make(chan struct{}, 1), status: make(chan bool), initial: make(chan error),
	}
	firstRun := make(chan struct{})
	releaseFirst := make(chan struct{})
	defer func() {
		select {
		case <-releaseFirst:
		default:
			close(releaseFirst)
		}
	}()
	var runs atomic.Int32
	var active atomic.Int32
	var maxActive atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- runScheduler(ctx, schedulerOptions{
			Listener: listener,
			Poll:     time.Hour,
			Run: func(context.Context) error {
				nowActive := active.Add(1)
				for {
					old := maxActive.Load()
					if nowActive <= old || maxActive.CompareAndSwap(old, nowActive) {
						break
					}
				}
				defer active.Add(-1)
				switch runs.Add(1) {
				case 1:
					close(firstRun)
					<-releaseFirst
				case 2:
					cancel()
				default:
					return errors.New("unexpected extra sync pass")
				}
				return nil
			},
			Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
	}()
	select {
	case <-firstRun:
	case <-time.After(time.Second):
		t.Fatal("initial sync pass did not run")
	}
	if !listenerHintAccepted(listener.hints) {
		t.Fatal("listener hint was not queued")
	}
	if listenerHintAccepted(listener.hints) {
		t.Fatal("coalesced listener accepted more than one pending hint")
	}
	close(releaseFirst)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("scheduler did not consume the coalesced follow-up hint")
	}
	if got := runs.Load(); got != 2 {
		t.Fatalf("sync passes = %d, want one ordinary follow-up pass", got)
	}
	if got := maxActive.Load(); got != 1 {
		t.Fatalf("maximum concurrent sync passes = %d, want 1", got)
	}
}

func listenerHintAccepted(hints chan struct{}) bool {
	select {
	case hints <- struct{}{}:
		return true
	default:
		return false
	}
}

func TestPushDeadlineClassification(t *testing.T) {
	wrappedDeadline := fmt.Errorf("transient wrapper: %w", push.ErrTransient)
	deadline := fmt.Errorf("request timeout: %w", context.DeadlineExceeded)
	for _, err := range []error{deadline, errors.Join(wrappedDeadline, deadline)} {
		if got := pushFailureClass(err); got != "timeout" {
			t.Errorf("pushFailureClass(%v) = %q, want timeout", err, got)
		}
	}
}
