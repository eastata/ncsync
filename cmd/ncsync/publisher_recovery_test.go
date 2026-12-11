package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/diagnostics"
	"ncsync/internal/publisher"
)

func TestPublisherFailedOpenClose(t *testing.T) {
	for _, tc := range []struct {
		name              string
		cause             error
		closeFailure      error
		cancelDuringClose bool
		wantCauses        []error
	}{
		{
			name: "publisher replay with nested joins",
			cause: errors.Join(
				fmt.Errorf("replay failed: %w", publisher.ErrNeedsReplay),
				errors.Join(errors.New("replay detail"), fmt.Errorf("nested publisher failure: %w", publisher.ErrBlocked)),
			),
			closeFailure: errors.New("partial engine close failed"),
			wantCauses:   []error{publisher.ErrNeedsReplay, publisher.ErrBlocked},
		},
		{
			name:         "retryable storage cleanup close",
			cause:        fmt.Errorf("repository open failed: %w", syscall.ENOSPC),
			closeFailure: fmt.Errorf("partial engine close failed: %w", syscall.EIO),
			wantCauses:   []error{syscall.ENOSPC, syscall.EIO},
		},
		{
			name:              "concurrent cancellation during cleanup close",
			cause:             fmt.Errorf("replay failed: %w", publisher.ErrNeedsReplay),
			closeFailure:      errors.New("partial engine close failed"),
			cancelDuringClose: true,
			wantCauses:        []error{publisher.ErrNeedsReplay, context.Canceled},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sink bytes.Buffer
			logger, handler := diagnostics.NewLogger(&sink, diagnostics.LogOptions{})
			previousLogger := slog.Default()
			slog.SetDefault(logger)
			defer slog.SetDefault(previousLogger)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			closeCalls := 0
			opens := 0
			serves := 0
			result, err := runContinuousSessions(ctx, func(context.Context) (continuousSession, error) {
				opens++
				if opens > 1 {
					return &storageVisibilitySession{
						serveFn: func(context.Context) (commandResult, error) {
							serves++
							return commandResult{}, nil
						},
						closeFn: func() error { return nil },
					}, nil
				}
				return nil, failedEngineOpen(tc.cause, func() error {
					closeCalls++
					if tc.cancelDuringClose {
						cancel()
						return errors.Join(tc.closeFailure, ctx.Err())
					}
					return tc.closeFailure
				})
			}, time.Millisecond, time.Millisecond)
			closeRuntimeVisibilityLogger(t, handler)

			if result != (commandResult{}) || opens != 1 || serves != 0 || closeCalls != 1 ||
				!errors.Is(err, tc.cause) || !errors.Is(err, tc.closeFailure) {
				t.Fatalf("failed-open cleanup result=%+v err=%v opens=%d serves=%d close_calls=%d",
					result, err, opens, serves, closeCalls)
			}
			if !matchLocalFailures(err).failedOpenClose {
				t.Fatalf("failed-open close provenance was lost: %v", err)
			}
			for _, cause := range tc.wantCauses {
				if !errors.Is(err, cause) {
					t.Errorf("failed-open cleanup lost cause %v: %v", cause, err)
				}
			}
			if records := decodeRuntimeLogs(t, sink.Bytes()); len(records) != 0 {
				t.Fatalf("terminal failed-open cleanup emitted recovery diagnostics: %+v", records)
			}
		})
	}

	t.Run("successful cleanup permits replay recovery", func(t *testing.T) {
		var sink bytes.Buffer
		logger, handler := diagnostics.NewLogger(&sink, diagnostics.LogOptions{})
		previousLogger := slog.Default()
		slog.SetDefault(logger)
		defer slog.SetDefault(previousLogger)

		ctx, cancel := context.WithCancel(context.Background())
		var opens, closeCalls, serves int
		replayFailure := fmt.Errorf("initial replay failed: %w", publisher.ErrNeedsReplay)
		replacement := &storageVisibilitySession{
			serveFn: func(context.Context) (commandResult, error) {
				serves++
				cancel()
				return commandResult{}, nil
			},
			closeFn: func() error { return nil },
		}
		result, err := runContinuousSessions(ctx, func(context.Context) (continuousSession, error) {
			opens++
			if opens == 1 {
				return nil, failedEngineOpen(replayFailure, func() error {
					closeCalls++
					return nil
				})
			}
			return replacement, nil
		}, 10*time.Millisecond, 10*time.Millisecond)
		closeRuntimeVisibilityLogger(t, handler)

		if err != nil || result.ExitCode != 130 || opens != 2 || closeCalls != 1 || serves != 1 ||
			!errors.Is(replayFailure, publisher.ErrNeedsReplay) {
			t.Fatalf("successful cleanup recovery result=%+v err=%v opens=%d close_calls=%d serves=%d",
				result, err, opens, closeCalls, serves)
		}
		records := decodeRuntimeLogs(t, sink.Bytes())
		var failures, recovered int
		for _, record := range records {
			switch record.Event {
			case "failure":
				failures++
				assertRuntimeStorageRetry(t, record)
			case "recovered":
				recovered++
			}
		}
		if failures != 1 || recovered != 1 {
			t.Fatalf("successful cleanup did not retain normal retry/recovery diagnostics: %+v", records)
		}
	})
}

func TestPublisherSessionRecovery(t *testing.T) {
	t.Run("failed checked close refuses replacement after publisher recovery", func(t *testing.T) {
		publisherCause := errors.New("publisher journal append failed")
		serveFailure := errors.Join(publisher.ErrBlocked, publisherCause)
		closeFailure := errors.New("checked session close failed")
		closeCalled := false
		var opens int
		session := &storageVisibilitySession{
			serveFn: func(context.Context) (commandResult, error) {
				return commandResult{}, serveFailure
			},
			closeFn: func() error {
				closeCalled = true
				return closeFailure
			},
		}
		_, err := runContinuousSessions(context.Background(), func(context.Context) (continuousSession, error) {
			opens++
			if opens == 1 {
				return session, nil
			}
			return nil, errors.New("replacement opened after failed close")
		}, time.Millisecond, time.Millisecond)
		if !closeCalled || opens != 1 || !errors.Is(err, closeFailure) ||
			!errors.Is(err, publisher.ErrBlocked) || !errors.Is(err, publisherCause) {
			t.Fatalf("failed publisher-session close err=%v opens=%d close_called=%v",
				err, opens, closeCalled)
		}
	})

	for _, cause := range []error{
		fmt.Errorf("publish failed: %w", publisher.ErrBlocked),
		errors.Join(errors.New("non-errno publication failure"), publisher.ErrNeedsReplay),
	} {
		if !isServeStorageFailure(cause) || isStorageSessionFailure(cause) {
			t.Fatalf("publisher cause classification: serve=%v session=%v cause=%v",
				isServeStorageFailure(cause), isStorageSessionFailure(cause), cause)
		}
	}
	remote := &dav.RequestError{Method: "PUT", Path: "/remote/item", Cause: publisher.ErrBlocked}
	if isServeStorageFailure(remote) {
		t.Fatalf("remote DAV publisher cause was classified as local recovery: %v", remote)
	}
	if !isServeStorageFailure(errors.Join(remote, fmt.Errorf("local publisher: %w", publisher.ErrNeedsReplay))) {
		t.Fatal("independent local publisher cause was hidden by remote DAV boundary")
	}
	compacted := false
	if err := compactAfterMaintenanceError(publisher.ErrBlocked, func() error {
		compacted = true
		return nil
	}); !errors.Is(err, publisher.ErrBlocked) || compacted {
		t.Fatalf("recovery-required maintenance compacted or lost its cause: err=%v compacted=%v", err, compacted)
	}

	var sink bytes.Buffer
	logger, handler := diagnostics.NewLogger(&sink, diagnostics.LogOptions{})
	previousLogger := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(previousLogger)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var opens atomic.Int32
	var oldClosed, replacementClosed atomic.Bool
	var served atomic.Int32
	oldSession := &storageVisibilitySession{
		serveFn: func(context.Context) (commandResult, error) {
			served.Add(1)
			return commandResult{}, fmt.Errorf("publish /private/hostile-path token=publisher-secret: %w", publisher.ErrBlocked)
		},
		closeFn: func() error {
			oldClosed.Store(true)
			return nil
		},
	}
	replacement := &storageVisibilitySession{
		serveFn: func(context.Context) (commandResult, error) {
			served.Add(1)
			cancel()
			return commandResult{}, nil
		},
		closeFn: func() error {
			replacementClosed.Store(true)
			return nil
		},
	}
	open := func(context.Context) (continuousSession, error) {
		switch opens.Add(1) {
		case 1:
			// A failed initial replay prevents the session from admitting work.
			return nil, fmt.Errorf("replay /private/hostile-path: %w", publisher.ErrNeedsReplay)
		case 2:
			if served.Load() != 0 {
				return nil, errors.New("publisher work ran before initial replay admission")
			}
			return oldSession, nil
		case 3:
			if !oldClosed.Load() {
				return nil, errors.New("replacement opened before old session close")
			}
			return replacement, nil
		default:
			return nil, errors.New("unexpected storage session probe")
		}
	}
	result, err := runContinuousSessions(ctx, open, 10*time.Millisecond, 10*time.Millisecond)
	if err != nil || result.ExitCode != 130 || opens.Load() != 3 || served.Load() != 2 ||
		!oldClosed.Load() || !replacementClosed.Load() {
		t.Fatalf("publisher session recovery result=%+v err=%v opens=%d served=%d old_closed=%v replacement_closed=%v",
			result, err, opens.Load(), served.Load(), oldClosed.Load(), replacementClosed.Load())
	}
	closeRuntimeVisibilityLogger(t, handler)

	records := decodeRuntimeLogs(t, sink.Bytes())
	failures, recovered := 0, 0
	for _, record := range records {
		switch record.Event {
		case "failure":
			failures++
			if record.Component != "runtime" || record.Fields["class"] != "storage" {
				t.Fatalf("publisher recovery warning has incorrect fields: %+v", record)
			}
			assertRuntimeStorageRetry(t, record)
			if record.Message != "publisher recovery required; the storage session will be reopened and durable publication replayed" {
				t.Fatalf("publisher recovery warning is not fixed and safe: %q", record.Message)
			}
		case "recovered":
			recovered++
		}
	}
	if failures != 2 || recovered != 2 {
		t.Fatalf("publisher recovery diagnostics failures=%d recovered=%d records=%+v", failures, recovered, records)
	}
	for _, secret := range []string{"/private/hostile-path", "publisher-secret"} {
		if strings.Contains(sink.String(), secret) {
			t.Fatalf("publisher recovery diagnostics leaked %q: %s", secret, sink.String())
		}
	}
}

func TestPublisherOneShotStops(t *testing.T) {
	for _, tc := range []struct {
		name             string
		maintenanceError error
		reconcileError   error
		wantReconcile    int
	}{
		{name: "maintenance recovery", maintenanceError: fmt.Errorf("publish /private/path: %w", publisher.ErrBlocked)},
		{name: "reconciliation recovery", reconcileError: errors.Join(errors.New("journal failure"), publisher.ErrNeedsReplay), wantReconcile: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repository := &oneShotTestRepository{recordAllowed: true}
			reconciliations, audits := 0, 0
			result, err := runOneShot(context.Background(),
				func(context.Context) (bool, error) { return true, tc.maintenanceError },
				func(context.Context) error {
					reconciliations++
					return tc.reconcileError
				},
				repository,
				func(context.Context, int) error { audits++; return nil },
				func() time.Time { return time.Unix(1_700_000_000, 0) },
			)
			if err != nil || result.ExitCode != 3 || reconciliations != tc.wantReconcile ||
				audits != 0 || repository.recordCalls != 0 {
				t.Fatalf("result=%+v err=%v reconciliation=%d audits=%d records=%d",
					result, err, reconciliations, audits, repository.recordCalls)
			}
			if !strings.Contains(result.Message, "sync-once incomplete") ||
				!strings.Contains(result.Message, "failure_class=") ||
				strings.Contains(result.Message, "/private/path") ||
				strings.Contains(result.Message, "journal failure") {
				t.Fatalf("publisher recovery result was incomplete or unsafe: %q", result.Message)
			}
		})
	}
}
