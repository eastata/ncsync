package resource

import (
	"context"
	"math"
	"sync"
	"time"
)

// priorityLimiter is one aggregate token bucket with normal work ahead of
// independent audits. Audit reservations never sit in a future-token queue, so
// normal synchronization arriving during a low-bandwidth audit can use the next
// available tokens immediately.
type priorityLimiter struct {
	mu            sync.Mutex
	ratePerSecond float64
	burst         float64
	tokens        float64
	last          time.Time
	normalWaiters int
	changed       chan struct{}
}

func newPriorityLimiter(ratePerSecond int64, burst int) *priorityLimiter {
	now := time.Now()
	return &priorityLimiter{
		ratePerSecond: float64(ratePerSecond), burst: float64(burst), tokens: float64(burst),
		last: now, changed: make(chan struct{}),
	}
}

func (l *priorityLimiter) wait(ctx context.Context, n int64, audit bool) error {
	if n <= 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !audit {
		l.mu.Lock()
		l.normalWaiters++
		l.signalLocked()
		l.mu.Unlock()
		defer func() {
			l.mu.Lock()
			l.normalWaiters--
			l.signalLocked()
			l.mu.Unlock()
		}()
	}

	for n > 0 {
		chunk := min(int64(l.burst), n)
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			l.mu.Lock()
			l.refillLocked(time.Now())
			if audit && l.normalWaiters > 0 {
				changed := l.changed
				l.mu.Unlock()
				if err := waitForSignal(ctx, changed, 0); err != nil {
					return err
				}
				continue
			}
			if l.tokens >= float64(chunk) {
				l.tokens -= float64(chunk)
				l.signalLocked()
				l.mu.Unlock()
				n -= chunk
				break
			}
			seconds := (float64(chunk) - l.tokens) / l.ratePerSecond
			delay := time.Duration(math.Ceil(seconds * float64(time.Second)))
			if delay < time.Nanosecond {
				delay = time.Nanosecond
			}
			changed := l.changed
			l.mu.Unlock()
			if err := waitForSignal(ctx, changed, delay); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *priorityLimiter) refillLocked(now time.Time) {
	elapsed := now.Sub(l.last).Seconds()
	if elapsed > 0 {
		l.tokens = math.Min(l.burst, l.tokens+elapsed*l.ratePerSecond)
		l.last = now
	}
}

func (l *priorityLimiter) signalLocked() {
	close(l.changed)
	l.changed = make(chan struct{})
}

func waitForSignal(ctx context.Context, changed <-chan struct{}, delay time.Duration) error {
	if delay <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
			return nil
		}
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-changed:
		return nil
	case <-timer.C:
		return nil
	}
}
