package controller

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

type retryDelayError time.Duration

func (e retryDelayError) Error() string             { return "retry later" }
func (e retryDelayError) RetryAfter() time.Duration { return time.Duration(e) }

func TestRetryPolicyBackoffAndServerFloor(t *testing.T) {
	policy := RetryPolicy{Min: time.Second, Max: 4 * time.Second, Jitter: func(d time.Duration) time.Duration { return d }}
	for i, want := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second} {
		if got := policy.Next(0); got != want {
			t.Fatalf("attempt %d delay = %s, want %s", i+1, got, want)
		}
	}
	if got := policy.Next(17 * time.Minute); got != 17*time.Minute {
		t.Fatalf("server-directed delay = %s, want 17m", got)
	}
	ordinary := RetryPolicy{Min: time.Second, Max: 30 * time.Minute, Jitter: func(d time.Duration) time.Duration { return d }}
	for range 8 {
		got := ordinary.Next(0)
		if got > MaximumBackoff {
			t.Fatalf("ordinary retry delay = %s, exceeds %s cap", got, MaximumBackoff)
		}
	}
	upperJitter := RetryPolicy{Min: MaximumBackoff, Max: MaximumBackoff, Jitter: func(d time.Duration) time.Duration { return d + time.Minute }}
	if got := upperJitter.Next(0); got != MaximumBackoff {
		t.Fatalf("jittered ordinary cap = %s, want %s", got, MaximumBackoff)
	}
	if got := DelayFrom(retryDelayError(23 * time.Minute)); got != 23*time.Minute {
		t.Fatalf("extracted Retry-After = %s, want 23m", got)
	}
}

func TestParseRetryAfterBothHTTPForms(t *testing.T) {
	now := time.Date(2026, time.December, 2, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		value string
		want  time.Duration
	}{{"90", 90 * time.Second}, {now.Add(3 * time.Minute).Format(http.TimeFormat), 3 * time.Minute}, {"yesterday", 0}, {"0", 0}} {
		if got := ParseRetryAfter(test.value, now); got != test.want {
			t.Errorf("ParseRetryAfter(%q) = %s, want %s", test.value, got, test.want)
		}
	}
}

func TestClassifyAndRestoreDelayConservatively(t *testing.T) {
	if got := Classify(context.Canceled); got != OutcomeCanceled {
		t.Fatalf("cancellation class = %v", got)
	}
	if got := Classify(Item(errors.New("one object failed"))); got != OutcomeItem {
		t.Fatalf("item class = %v", got)
	}
	if got := Classify(Fatal(errors.New("volume identity mismatch"))); got != OutcomeFatal {
		t.Fatalf("fatal class = %v", got)
	}
	if got := Classify(errors.New("connection reset")); got != OutcomeDependency {
		t.Fatalf("unknown error class = %v", got)
	}

	now := time.Now()
	if got := RestoreDelay(now.Add(-time.Hour), now, 5*time.Second, false); got != 5*time.Second {
		t.Fatalf("expired persisted deadline delay = %s, want conservative 5s", got)
	}
	if got := RestoreDelay(now.Add(20*time.Minute), now, time.Second, false); got != MaximumProbeInterval {
		t.Fatalf("future local deadline delay = %s, want bounded %s", got, MaximumProbeInterval)
	}
	if got := RestoreDelay(now.Add(20*time.Minute), now, time.Second, true); got != 20*time.Minute {
		t.Fatalf("server-directed persisted deadline delay = %s, want 20m", got)
	}
}
