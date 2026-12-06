package controller

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestClassifyPreservesWrappedOutcomeAndCancellation(t *testing.T) {
	itemErr := errors.New("item failed")
	if got := Classify(Item(itemErr)); got != OutcomeItem {
		t.Fatalf("item outcome = %v", got)
	}
	dependencyErr := errors.New("dependency failed")
	if got := Classify(Dependency(dependencyErr)); got != OutcomeDependency {
		t.Fatalf("dependency outcome = %v", got)
	}
	if got := Classify(Dependency(context.Canceled)); got != OutcomeCanceled {
		t.Fatalf("cancellation outcome = %v", got)
	}
	if got := Classify(nil); got != OutcomeSuccess {
		t.Fatalf("nil outcome = %v", got)
	}
	if !errors.Is(Item(itemErr), itemErr) {
		t.Fatal("classification wrapper did not preserve error identity")
	}
}

func TestRetryPolicyBackoffAndServerMinimum(t *testing.T) {
	policy := RetryPolicy{
		Min:    time.Second,
		Max:    4 * time.Second,
		Jitter: func(delay time.Duration) time.Duration { return delay },
	}
	for i, want := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second} {
		if got := policy.Next(0); got != want {
			t.Fatalf("attempt %d delay = %s, want %s", i+1, got, want)
		}
	}
	if got := policy.Next(8 * time.Second); got != 8*time.Second {
		t.Fatalf("server-directed delay = %s", got)
	}
	policy.Reset()
	if got := policy.Next(0); got != time.Second {
		t.Fatalf("delay after reset = %s", got)
	}
}

func TestParseRetryAfterSupportsSecondsAndHTTPDates(t *testing.T) {
	now := time.Date(2025, time.March, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		value string
		want  time.Duration
	}{
		{value: " 3 ", want: 3 * time.Second},
		{value: now.Add(5 * time.Minute).Format(http.TimeFormat), want: 5 * time.Minute},
		{value: now.Add(-time.Second).Format(http.TimeFormat), want: 0},
		{value: "nonsense", want: 0},
		{value: "-1", want: 0},
	} {
		if got := ParseRetryAfter(tc.value, now); got != tc.want {
			t.Errorf("ParseRetryAfter(%q) = %s, want %s", tc.value, got, tc.want)
		}
	}
}
