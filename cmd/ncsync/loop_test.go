package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"ncsync/internal/controller"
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
