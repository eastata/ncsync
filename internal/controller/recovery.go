// Package controller contains the dependency and outcome contracts shared by
// the long-running runtime controller and its isolated lifecycle tests.
package controller

import (
	"context"
	"errors"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// MaximumBackoff is the ordinary dependency retry cap. Retry-After can
	// explicitly request a longer delay.
	MaximumBackoff = 5 * time.Minute
	// MaximumProbeInterval bounds the interval between dependency probes.
	MaximumProbeInterval = 5 * time.Minute
)

// State is the externally observable phase of the runtime event loop.
type State string

const (
	StateStarting   State = "starting"
	StateRecovering State = "recovering"
	StateSyncing    State = "syncing"
	StateIdle       State = "idle"
	StateWaiting    State = "waiting"
	StateBlocked    State = "blocked"
)

// Outcome distinguishes work that can be retried from dependency failures and
// failures that need external correction. Unknown errors are dependencies so
// an ordinary outage never turns into a process restart loop.
type Outcome uint8

const (
	OutcomeSuccess Outcome = iota
	OutcomeCanceled
	OutcomeDependency
	OutcomeItem
	OutcomeFatal
)

type classifiedError struct {
	outcome Outcome
	err     error
}

func (e *classifiedError) Error() string { return e.err.Error() }
func (e *classifiedError) Unwrap() error { return e.err }

// Dependency marks an error as a recoverable dependency failure.
func Dependency(err error) error { return classify(err, OutcomeDependency) }

// Item marks a per-item failure that must not be treated as a whole-service
// dependency outage.
func Item(err error) error { return classify(err, OutcomeItem) }

// Fatal marks an error that requires external correction. The controller stays
// blocked but continues its bounded probes so a corrected dependency can recover.
func Fatal(err error) error { return classify(err, OutcomeFatal) }

func classify(err error, outcome Outcome) error {
	if err == nil {
		return nil
	}
	return &classifiedError{outcome: outcome, err: err}
}

// Classify returns the operational class of err. Cancellation takes precedence
// over wrappers so shutdown can never be mistaken for retryable work.
func Classify(err error) Outcome {
	if err == nil {
		return OutcomeSuccess
	}
	if errors.Is(err, context.Canceled) {
		return OutcomeCanceled
	}
	var classified *classifiedError
	if errors.As(err, &classified) {
		return classified.outcome
	}
	return OutcomeDependency
}

// RetryAfter exposes a server-directed delay on errors returned by HTTP/DAV
// operations. It is intentionally an interface to keep the controller decoupled
// from transport packages.
type RetryAfter interface {
	RetryAfter() time.Duration
}

// RetryPolicy implements one exponential dependency backoff. A server delay is
// a lower bound and is not truncated to Max; this allows a dependency to request
// a delay longer than the ordinary retry cap.
type RetryPolicy struct {
	Min     time.Duration
	Max     time.Duration
	Jitter  func(time.Duration) time.Duration
	attempt int
}

func (p *RetryPolicy) Reset() { p.attempt = 0 }

func (p *RetryPolicy) Next(serverDelay time.Duration) time.Duration {
	minimum, maximum := p.Min, p.Max
	if minimum <= 0 || minimum > MaximumBackoff {
		minimum = time.Second
	}
	if maximum <= 0 || maximum > MaximumBackoff {
		maximum = MaximumBackoff
	}
	if maximum < minimum {
		minimum = maximum
	}
	delay := minimum
	for i := 0; i < p.attempt && delay < maximum; i++ {
		if delay > maximum/2 {
			delay = maximum
		} else {
			delay *= 2
		}
	}
	p.attempt++
	if delay > maximum {
		delay = maximum
	}
	if p.Jitter != nil {
		if jittered := p.Jitter(delay); jittered > 0 {
			delay = jittered
		}
	} else {
		delay = time.Duration(float64(delay) * (0.8 + rand.Float64()*0.4))
	}
	if delay > maximum {
		delay = maximum
	}
	if delay < time.Millisecond {
		delay = time.Millisecond
	}
	if serverDelay > delay {
		delay = serverDelay
	}
	return delay
}

// DelayFrom returns the server's retry delay when present and non-negative.
func DelayFrom(err error) time.Duration {
	var retryAfter RetryAfter
	if errors.As(err, &retryAfter) {
		if delay := retryAfter.RetryAfter(); delay > 0 {
			return delay
		}
	}
	return 0
}

// ParseRetryAfter implements both HTTP Retry-After forms. Date values use the
// supplied wall clock only to compute a duration; callers wait with a monotonic
// timer. Invalid and expired values produce no server delay.
func ParseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds <= 0 {
			return 0
		}
		maxSeconds := int64((1<<63 - 1) / int64(time.Second))
		if seconds > maxSeconds {
			return time.Duration(1<<63 - 1)
		}
		return time.Duration(seconds) * time.Second
	}
	deadline, err := http.ParseTime(value)
	if err != nil {
		return 0
	}
	delay := deadline.Sub(now)
	if delay < 0 {
		return 0
	}
	return delay
}

// RestoreDelay conservatively reconstructs a persisted wall-clock deadline.
// An expired deadline is re-probed after the minimum delay rather than retried
// immediately. A local deadline is capped to the probe interval after a backward
// clock jump; server-directed Retry-After deadlines retain their full delay.
func RestoreDelay(deadline, now time.Time, minimum time.Duration, serverDirected bool) time.Duration {
	if minimum <= 0 {
		minimum = time.Second
	}
	if deadline.IsZero() {
		return minimum
	}
	remaining := deadline.Sub(now)
	if remaining <= 0 {
		return minimum
	}
	if !serverDirected && remaining > MaximumProbeInterval {
		return MaximumProbeInterval
	}
	return remaining
}

// HTTPRetryAfter extracts Retry-After without imposing the ordinary backoff cap.
func HTTPRetryAfter(header http.Header, now time.Time) time.Duration {
	return ParseRetryAfter(header.Get("Retry-After"), now)
}
