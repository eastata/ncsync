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
	"unicode"

	"ncsync/internal/controller"
	"ncsync/internal/diagnostics"
)

type storageVisibilitySession struct {
	serveFn func(context.Context) (commandResult, error)
	closeFn func() error
}

func (s *storageVisibilitySession) serve(ctx context.Context) (commandResult, error) {
	return s.serveFn(ctx)
}

func (s *storageVisibilitySession) close() error {
	return s.closeFn()
}

func TestStorageSessionFailureVisibility(t *testing.T) {
	for _, tc := range []struct {
		name   string
		errno  syscall.Errno
		advice string
	}{
		{name: "ENOSPC", errno: syscall.ENOSPC, advice: "verify available local storage capacity"},
		{name: "EDQUOT", errno: syscall.EDQUOT, advice: "verify the local storage quota"},
		{name: "EACCES", errno: syscall.EACCES, advice: "verify local storage access permissions"},
		{name: "EPERM", errno: syscall.EPERM, advice: "verify local storage access permissions"},
		{name: "EIO", errno: syscall.EIO, advice: "verify local storage I/O and mount availability"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sink bytes.Buffer
			logger, handler := diagnostics.NewLogger(&sink, diagnostics.LogOptions{})
			previousLogger := slog.Default()
			slog.SetDefault(logger)
			defer slog.SetDefault(previousLogger)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var opens atomic.Int32
			var oldJoined, oldReturned, oldClosed atomic.Bool
			var replacementJoined, replacementClosed atomic.Bool

			failure := func(operation, path string) error {
				return fmt.Errorf("%s %s offset=4096 extent=8192 password=fixture-secret token=fixture-token "+
					"url=https://user:pass@example.test/file?auth=fixture-query\x01control: %w",
					operation, path, tc.errno)
			}
			runFailingScheduler := func(err error) error {
				return runScheduler(context.Background(), schedulerOptions{
					Run:            func(context.Context) error { return err },
					StorageFailure: isServeStorageFailure,
				})
			}
			oldSession := &storageVisibilitySession{
				serveFn: func(parent context.Context) (commandResult, error) {
					workerCtx, stopWorkers := context.WithCancel(parent)
					workerDone := make(chan struct{})
					go func() {
						<-workerCtx.Done()
						oldJoined.Store(true)
						close(workerDone)
					}()
					sessionErr := failure("write", "/safe/cache/first.bin")
					schedulerErr := runFailingScheduler(sessionErr)
					if !errors.Is(schedulerErr, errStorageSessionRecovery) ||
						!errors.Is(schedulerErr, tc.errno) || !isServeStorageFailure(schedulerErr) {
						stopWorkers()
						<-workerDone
						return commandResult{}, fmt.Errorf("scheduler lost recovery cause: %w", schedulerErr)
					}
					stopWorkers()
					<-workerDone
					oldReturned.Store(true)
					return commandResult{}, schedulerErr
				},
				closeFn: func() error {
					if !oldJoined.Load() || !oldReturned.Load() {
						return errors.New("old session closed before serve workers joined")
					}
					oldClosed.Store(true)
					return nil
				},
			}

			replacement := &storageVisibilitySession{
				serveFn: func(parent context.Context) (commandResult, error) {
					workerCtx, stopWorkers := context.WithCancel(parent)
					workerDone := make(chan struct{})
					go func() {
						<-workerCtx.Done()
						replacementJoined.Store(true)
						close(workerDone)
					}()
					sessionErr := failure("replace", "/safe/cache/later.bin")
					schedulerErr := runFailingScheduler(sessionErr)
					stopWorkers()
					<-workerDone
					return commandResult{}, schedulerErr
				},
				closeFn: func() error {
					if !replacementJoined.Load() {
						return errors.New("replacement closed before serve workers joined")
					}
					replacementClosed.Store(true)
					return nil
				},
			}

			open := func(context.Context) (continuousSession, error) {
				switch opens.Add(1) {
				case 1:
					return oldSession, nil
				case 2, 3:
					if !oldClosed.Load() {
						return nil, errors.New("failed probe preceded checked close")
					}
					return nil, failure("open", "/safe/cache/probe.bin")
				case 4:
					if !oldClosed.Load() {
						return nil, errors.New("replacement preceded checked close")
					}
					return replacement, nil
				default:
					if !replacementClosed.Load() {
						return nil, errors.New("retry preceded replacement close")
					}
					cancel()
					return nil, ctx.Err()
				}
			}

			result, err := runContinuousSessions(ctx, open, 10*time.Millisecond, 10*time.Millisecond)
			if err != nil || result.ExitCode != 130 || opens.Load() != 5 {
				t.Fatalf("continuous recovery result=%+v err=%v opens=%d", result, err, opens.Load())
			}
			if !oldJoined.Load() || !oldReturned.Load() || !oldClosed.Load() ||
				!replacementJoined.Load() || !replacementClosed.Load() {
				t.Fatal("session workers were not joined and sessions checked-closed before replacement")
			}
			closeRuntimeVisibilityLogger(t, handler)

			records := decodeRuntimeLogs(t, sink.Bytes())
			failures, recovered := 0, 0
			var events []string
			for _, record := range records {
				events = append(events, record.Event)
				switch record.Event {
				case "failure":
					failures++
					if record.Component != "runtime" || record.Fields["class"] != "storage" {
						t.Fatalf("failure record has wrong runtime storage retry fields: %+v", record)
					}
					assertRuntimeStorageRetry(t, record)
					if len(record.Message) > maxRuntimeFailureDetailBytes {
						t.Fatalf("failure detail exceeds bound: %d bytes", len(record.Message))
					}
					wantOperation, wantPath := "write", "/safe/cache/first.bin"
					if failures == 2 {
						wantOperation, wantPath = "replace", "/safe/cache/later.bin"
					}
					if !strings.Contains(record.Message, tc.advice) ||
						!strings.Contains(record.Message, wantOperation+" "+wantPath) ||
						!strings.Contains(record.Message, "extent=8192") {
						t.Fatalf("actionable failure detail missing operation/path/extent: %q", record.Message)
					}
				case "recovered":
					recovered++
					if record.Component != "runtime" {
						t.Fatalf("recovered event has wrong component: %+v", record)
					}
				}
			}
			if failures != 2 || recovered != 1 {
				t.Fatalf("failure/recovered events=%d/%d, want fresh failures on either side of one successful reopen; records=%+v",
					failures, recovered, records)
			}
			if strings.Join(events, ",") != "failure,recovered,failure" {
				t.Fatalf("failed probes emitted a false recovery or duplicate warning: events=%v", events)
			}
			for _, secret := range []string{
				"fixture-secret", "fixture-token", "fixture-query", "user:pass@", "\x01",
			} {
				if strings.Contains(sink.String(), secret) {
					t.Fatalf("runtime recovery log leaked %q: %s", secret, sink.String())
				}
			}
		})
	}

	t.Run("fresh initial open failure is bounded and cancellation stops probes", func(t *testing.T) {
		var sink bytes.Buffer
		logger, handler := diagnostics.NewLogger(&sink, diagnostics.LogOptions{})
		previousLogger := slog.Default()
		slog.SetDefault(logger)
		defer slog.SetDefault(previousLogger)

		ctx, cancel := context.WithCancel(context.Background())
		var opens atomic.Int32
		result, err := runContinuousSessions(ctx, func(context.Context) (continuousSession, error) {
			if opens.Add(1) == 4 {
				cancel()
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("open /safe/cache/initial.bin extent=8192 "+
				"url=https://user:fixture-url-secret@example.test/safe?note=fixture-query-secret \x01\n "+
				"password=initial-assignment-secret: %w", syscall.ENOSPC)
		}, 10*time.Millisecond, 10*time.Millisecond)
		if err != nil || result.ExitCode != 130 || opens.Load() != 4 {
			t.Fatalf("initial open recovery result=%+v err=%v opens=%d", result, err, opens.Load())
		}
		closeRuntimeVisibilityLogger(t, handler)

		records := decodeRuntimeLogs(t, sink.Bytes())
		failures, recovered := 0, 0
		for _, record := range records {
			if record.Event == "failure" {
				failures++
				if record.Component != "runtime" || record.Fields["class"] != "storage" ||
					!strings.Contains(record.Message, "open /safe/cache/initial.bin") ||
					!strings.Contains(record.Message, "extent=8192") ||
					!strings.Contains(record.Message, "https://example.test/safe") ||
					len(record.Message) > maxRuntimeFailureDetailBytes {
					t.Fatalf("fresh open failure was not actionable: %+v", record)
				}
				for _, hostile := range []string{
					"fixture-url-secret", "fixture-query-secret", "initial-assignment-secret", "user:", "note=",
				} {
					if strings.Contains(record.Message, hostile) {
						t.Errorf("decoded initial-open detail leaked %q: %q", hostile, record.Message)
					}
				}
				for _, char := range record.Message {
					if unicode.IsControl(char) {
						t.Errorf("decoded initial-open detail contains control/newline %U: %q", char, record.Message)
						break
					}
				}
				assertRuntimeStorageRetry(t, record)
			}
			if record.Event == "recovered" {
				recovered++
			}
		}
		if failures != 1 || recovered != 0 {
			t.Fatalf("failed probes logged failures=%d recovered=%d or leaked secret: %s", failures, recovered, sink.String())
		}
	})

	t.Run("failed close preserves both causes and prevents reopen", func(t *testing.T) {
		var sink bytes.Buffer
		logger, handler := diagnostics.NewLogger(&sink, diagnostics.LogOptions{})
		previousLogger := slog.Default()
		slog.SetDefault(logger)
		defer slog.SetDefault(previousLogger)

		closeFailure := errors.New("checked session close failed")
		serveFailure := fmt.Errorf("write /safe/cache/close.bin extent=8: %w", syscall.EIO)
		workerJoined := atomic.Bool{}
		closeCalled := atomic.Bool{}
		var opens atomic.Int32
		session := &storageVisibilitySession{
			serveFn: func(parent context.Context) (commandResult, error) {
				workerCtx, stopWorkers := context.WithCancel(parent)
				workerDone := make(chan struct{})
				go func() {
					<-workerCtx.Done()
					workerJoined.Store(true)
					close(workerDone)
				}()
				schedulerErr := runScheduler(context.Background(), schedulerOptions{
					Run:            func(context.Context) error { return serveFailure },
					StorageFailure: isServeStorageFailure,
				})
				stopWorkers()
				<-workerDone
				if !errors.Is(schedulerErr, errStorageSessionRecovery) || !errors.Is(schedulerErr, syscall.EIO) {
					return commandResult{}, fmt.Errorf("scheduler lost failure cause: %w", schedulerErr)
				}
				return commandResult{}, schedulerErr
			},
			closeFn: func() error {
				if !workerJoined.Load() {
					return errors.New("close started before worker join")
				}
				closeCalled.Store(true)
				return closeFailure
			},
		}
		_, runErr := runContinuousSessions(context.Background(), func(context.Context) (continuousSession, error) {
			if opens.Add(1) == 1 {
				return session, nil
			}
			return nil, errors.New("replacement opened after failed close")
		}, time.Millisecond, time.Millisecond)
		closeRuntimeVisibilityLogger(t, handler)
		if !closeCalled.Load() || opens.Load() != 1 ||
			!errors.Is(runErr, closeFailure) || !errors.Is(runErr, syscall.EIO) ||
			!errors.Is(runErr, errStorageSessionRecovery) {
			t.Fatalf("failed close outcome=%v opens=%d close_called=%v", runErr, opens.Load(), closeCalled.Load())
		}
		for _, record := range decodeRuntimeLogs(t, sink.Bytes()) {
			if record.Event == "recovered" {
				t.Fatalf("failed close emitted a false recovery event: %+v", record)
			}
		}
	})

	t.Run("storage failure status stays finite and uncertainty is latched", func(t *testing.T) {
		err := fmt.Errorf("read /safe/private/item offset=12 extent=20: %w", syscall.EIO)
		progress, readiness, reason := controllerStatus(controller.StateWaiting, err)
		status := &runtimeStatusStore{snapshot: statusSnapshot{
			Readiness: "ready", Progress: "idle", RetryReason: "none",
			ReconciliationCoverage: "current", ContentAuditCoverage: "current",
			ReconciliationSuccessNS: 1_700_000_000_000_000_000, ReconciliationSuccessKnown: true,
		}}
		status.failReconciliationRecord()
		status.Replace(statusSnapshot{Readiness: readiness, Progress: progress, RetryReason: reason,
			BlockedReason: actionableBlockedReason(reason), ReconciliationSuccessNS: 1_700_000_000_000_000_000,
			ReconciliationSuccessKnown: true})
		status.MarkUnavailable("storage", time.Now())
		snapshot := status.Snapshot()
		if snapshot.Readiness != "unavailable" || snapshot.RetryReason != "storage" ||
			snapshot.ReconciliationSuccessKnown || snapshot.ReconciliationSuccessNS != 0 ||
			snapshot.SyncUnconfirmedSeconds != nil {
			t.Fatalf("storage recovery status did not retain unavailable/uncertainty latch: %+v", snapshot)
		}
		encoded, encodeErr := encodeStatus(snapshot)
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		if strings.Contains(encoded.Message, "/safe/private/item") || strings.Contains(encoded.Message, "offset=12") ||
			strings.Contains(encoded.Message, "extent=20") || strings.Contains(encoded.Message, "storage_io") {
			t.Fatalf("storage status contains unbounded path/extent detail: %s", encoded.Message)
		}
	})
}

func closeRuntimeVisibilityLogger(t *testing.T, handler *diagnostics.Handler) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := handler.Close(ctx); err != nil {
		t.Fatalf("flush and close diagnostics handler: %v", err)
	}
}

func assertRuntimeStorageRetry(t *testing.T, record runtimeLogRecord) {
	t.Helper()
	delay, err := time.ParseDuration(record.Fields["retry_after"])
	if err != nil || delay < 8*time.Millisecond || delay > 12*time.Millisecond {
		t.Fatalf("retry_after=%q outside the actual bounded initial retry interval: %+v", record.Fields["retry_after"], record)
	}
}
