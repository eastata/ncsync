package main

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"ncsync/internal/reconcile"
)

type reconciliationSuccessTestRecorder struct {
	mu        sync.Mutex
	recorded  bool
	timestamp int64
	err       error
	calls     int
}

func (r *reconciliationSuccessTestRecorder) RecordReconciliationSuccess(ctx context.Context, timestamp int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if r.err != nil {
		return false, r.err
	}
	if !r.recorded {
		return false, nil
	}
	r.timestamp = timestamp
	return true, nil
}

func (r *reconciliationSuccessTestRecorder) snapshot() (int, int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls, r.timestamp
}

func TestReconciliationSuccessPass(t *testing.T) {
	t.Run("records only a clean pass with positive representable completion time", func(t *testing.T) {
		recorder := &reconciliationSuccessTestRecorder{recorded: true}
		now := time.Unix(1_700_000_000, 123)
		passCalls := 0
		err := runReconciliationSuccessPass(context.Background(), func(context.Context) error {
			passCalls++
			return nil
		}, recorder, func() time.Time { return now })
		calls, timestamp := recorder.snapshot()
		if err != nil || passCalls != 1 || calls != 1 || timestamp != now.UnixNano() {
			t.Fatalf("err=%v pass calls=%d record calls=%d timestamp=%d", err, passCalls, calls, timestamp)
		}
	})

	t.Run("pass failure is preserved without recording", func(t *testing.T) {
		failure := errors.New("pass failed")
		recorder := &reconciliationSuccessTestRecorder{recorded: true}
		err := runReconciliationSuccessPass(context.Background(), func(context.Context) error {
			return failure
		}, recorder, time.Now)
		calls, _ := recorder.snapshot()
		if err != failure || calls != 0 {
			t.Fatalf("err=%v record calls=%d", err, calls)
		}
	})

	t.Run("cancellation before or during pass prevents recording", func(t *testing.T) {
		for _, during := range []bool{false, true} {
			ctx, cancel := context.WithCancel(context.Background())
			if !during {
				cancel()
			}
			recorder := &reconciliationSuccessTestRecorder{recorded: true}
			passCalls := 0
			err := runReconciliationSuccessPass(ctx, func(context.Context) error {
				passCalls++
				if during {
					cancel()
				}
				return nil
			}, recorder, time.Now)
			calls, _ := recorder.snapshot()
			if !errors.Is(err, context.Canceled) || calls != 0 || passCalls != map[bool]int{false: 0, true: 1}[during] {
				t.Fatalf("during=%v err=%v pass calls=%d record calls=%d", during, err, passCalls, calls)
			}
			cancel()
		}
	})

	t.Run("invalid completion clocks do not reach storage", func(t *testing.T) {
		for name, now := range map[string]time.Time{
			"epoch":           time.Unix(0, 0),
			"negative":        time.Unix(-1, 999_999_999),
			"beyond int64":    time.Unix(maxUnixNanoSecond, maxUnixNanoRemainder+1),
			"outside minimum": time.Unix(minUnixNanoSecond, minUnixNanoRemainder-1),
		} {
			t.Run(name, func(t *testing.T) {
				recorder := &reconciliationSuccessTestRecorder{recorded: true}
				err := runReconciliationSuccessPass(context.Background(), func(context.Context) error {
					return nil
				}, recorder, func() time.Time { return now })
				calls, _ := recorder.snapshot()
				if err == nil || calls != 0 {
					t.Fatalf("err=%v record calls=%d", err, calls)
				}
			})
		}
	})

	t.Run("blocked pass maps to incomplete without optimistic timestamp", func(t *testing.T) {
		recorder := &reconciliationSuccessTestRecorder{timestamp: 77}
		err := runReconciliationSuccessPass(context.Background(), func(context.Context) error {
			return nil
		}, recorder, func() time.Time { return time.Unix(1_700_000_000, 0) })
		calls, timestamp := recorder.snapshot()
		if !errors.Is(err, reconcile.ErrIncomplete) || calls != 1 || timestamp != 77 {
			t.Fatalf("err=%v record calls=%d timestamp=%d", err, calls, timestamp)
		}
	})

	t.Run("storage error identity is preserved", func(t *testing.T) {
		failure := errors.New("storage failure")
		recorder := &reconciliationSuccessTestRecorder{err: failure}
		err := runReconciliationSuccessPass(context.Background(), func(context.Context) error {
			return nil
		}, recorder, func() time.Time { return time.Unix(1_700_000_000, 0) })
		calls, _ := recorder.snapshot()
		if err != failure || calls != 1 {
			t.Fatalf("err=%v record calls=%d", err, calls)
		}
	})

	t.Run("cancellation from completion clock is observed by storage", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		recorder := &reconciliationSuccessTestRecorder{
			recorded:  true,
			timestamp: 77,
		}
		passCalls := 0
		err := runReconciliationSuccessPass(ctx, func(context.Context) error {
			passCalls++
			return nil
		}, recorder, func() time.Time {
			cancel()
			return time.Unix(1_700_000_000, 0)
		})
		calls, timestamp := recorder.snapshot()
		if err != context.Canceled || passCalls != 1 || calls != 1 || timestamp != 77 {
			t.Fatalf("err=%v pass calls=%d record calls=%d timestamp=%d", err, passCalls, calls, timestamp)
		}
	})

	t.Run("cancellation after prerequisite query prevents commit", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		entered := make(chan struct{})
		release := make(chan struct{})
		recorder := &barrierReconciliationRecorder{entered: entered, release: release}
		result := make(chan error, 1)
		go func() {
			result <- runReconciliationSuccessPass(ctx, func(context.Context) error {
				return nil
			}, recorder, func() time.Time { return time.Unix(1_700_000_000, 0) })
		}()

		awaitReconciliationBarrier(t, entered, release) // Blocker/prerequisite query completed.
		cancel()
		close(release)
		if err := awaitReconciliationResult(t, result); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled record returned %v", err)
		}
		if timestamp := recorder.snapshotTimestamp(); timestamp != 0 {
			t.Fatalf("canceled record committed timestamp %d", timestamp)
		}
	})

	t.Run("cancellation after committed record does not invalidate success", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		entered := make(chan struct{})
		release := make(chan struct{})
		recorder := &barrierReconciliationRecorder{
			entered: entered, release: release, commitBeforeSignal: true,
		}
		result := make(chan error, 1)
		go func() {
			result <- runReconciliationSuccessPass(ctx, func(context.Context) error {
				return nil
			}, recorder, func() time.Time { return time.Unix(1_700_000_000, 0) })
		}()

		awaitReconciliationBarrier(t, entered, release) // Durable record query/commit completed.
		cancel()
		close(release)
		if err := awaitReconciliationResult(t, result); err != nil {
			t.Fatalf("cancellation retroactively invalidated committed success: %v", err)
		}
		if timestamp := recorder.snapshotTimestamp(); timestamp != time.Unix(1_700_000_000, 0).UnixNano() {
			t.Fatalf("committed timestamp=%d", timestamp)
		}
	})
}

func awaitReconciliationBarrier(t *testing.T, entered <-chan struct{}, release chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("timed out waiting for reconciliation storage barrier")
	}
}

func awaitReconciliationResult(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for reconciliation pass result")
		return nil
	}
}

type barrierReconciliationRecorder struct {
	mu                 sync.Mutex
	entered            chan struct{}
	release            chan struct{}
	commitBeforeSignal bool
	timestamp          int64
}

func (r *barrierReconciliationRecorder) RecordReconciliationSuccess(ctx context.Context, timestamp int64) (bool, error) {
	if r.commitBeforeSignal {
		r.mu.Lock()
		r.timestamp = timestamp
		r.mu.Unlock()
	}
	close(r.entered)
	<-r.release
	if r.commitBeforeSignal {
		return true, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.timestamp = timestamp
	return true, nil
}

func (r *barrierReconciliationRecorder) snapshotTimestamp() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.timestamp
}

func TestReconciliationSuccessAge(t *testing.T) {
	type ageCase struct {
		name      string
		timestamp int64
		known     bool
		now       time.Time
		want      *int64
	}
	age := func(value int64) *int64 { return &value }
	base := int64(1_700_000_000_000_000_000)
	tests := []ageCase{
		{name: "unknown", timestamp: base, known: false, now: time.Unix(1_700_000_000, 0)},
		{name: "nonpositive stored timestamp", timestamp: 0, known: true, now: time.Unix(1_700_000_000, 0)},
		{name: "exact zero", timestamp: base, known: true, now: time.Unix(1_700_000_000, 0), want: age(0)},
		{name: "fractional second rounds up", timestamp: base, known: true, now: time.Unix(1_700_000_001, 1), want: age(2)},
		{name: "one fractional nanosecond rounds up", timestamp: base, known: true, now: time.Unix(1_700_000_000, 1), want: age(1)},
		{name: "exact sixty seconds", timestamp: base, known: true, now: time.Unix(1_700_000_060, 0), want: age(60)},
		{name: "sixty seconds plus fraction", timestamp: base, known: true, now: time.Unix(1_700_000_060, 1), want: age(61)},
		{name: "future timestamp", timestamp: base + 1, known: true, now: time.Unix(1_700_000_000, 0)},
		{name: "clock beyond int64", timestamp: 1, known: true, now: time.Unix(maxUnixNanoSecond, maxUnixNanoRemainder+1)},
		{name: "clock below int64", timestamp: 1, known: true, now: time.Unix(minUnixNanoSecond, minUnixNanoRemainder-1)},
		{name: "maximum timestamp equality", timestamp: math.MaxInt64, known: true,
			now: time.Unix(maxUnixNanoSecond, maxUnixNanoRemainder), want: age(0)},
		{name: "maximum timestamp one nanosecond old", timestamp: math.MaxInt64 - 1, known: true,
			now: time.Unix(maxUnixNanoSecond, maxUnixNanoRemainder), want: age(1)},
		{name: "maximum elapsed difference does not overflow", timestamp: 1, known: true,
			now: time.Unix(maxUnixNanoSecond, maxUnixNanoRemainder), want: age(math.MaxInt64/reconciliationNanosPerSecond + 1)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := reconciliationSuccessAgeSeconds(test.timestamp, test.known, test.now)
			if test.want == nil {
				if got != nil {
					t.Fatalf("age=%d, want unknown", *got)
				}
				return
			}
			if got == nil || *got != *test.want {
				t.Fatalf("age=%v, want %d", got, *test.want)
			}
		})
	}
}
