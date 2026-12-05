package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/diagnostics"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

type fakeContinuousSession struct {
	serveFn func(context.Context) (commandResult, error)
	closeFn func() error
}

func (s *fakeContinuousSession) serve(ctx context.Context) (commandResult, error) {
	return s.serveFn(ctx)
}

func (s *fakeContinuousSession) close() error { return s.closeFn() }

func TestContinuousSessionRecoveryClosesBeforeReopen(t *testing.T) {
	events := make([]string, 0, 8)
	var opens int
	var firstClosed bool
	result, err := runContinuousSessions(context.Background(), func(context.Context) (continuousSession, error) {
		opens++
		switch opens {
		case 1:
			events = append(events, "open-failed")
			return nil, volume.ErrIdentity
		case 2:
			events = append(events, "open-first")
			return &fakeContinuousSession{
				serveFn: func(context.Context) (commandResult, error) {
					events = append(events, "serve-first")
					return commandResult{}, storageRecoveryError(volume.ErrIdentity)
				},
				closeFn: func() error {
					events = append(events, "close-first")
					firstClosed = true
					return nil
				},
			}, nil
		default:
			if !firstClosed {
				t.Fatal("replacement session opened before failed session was closed")
			}
			events = append(events, "open-second")
			return &fakeContinuousSession{
				serveFn: func(context.Context) (commandResult, error) {
					events = append(events, "serve-second")
					return commandResult{ExitCode: 0, Message: "served"}, nil
				},
				closeFn: func() error {
					events = append(events, "close-second")
					return nil
				},
			}, nil
		}
	}, time.Millisecond, 2*time.Millisecond)
	if err != nil {
		t.Fatalf("run continuous sessions: %v", err)
	}
	if result.Message != "served" || opens != 3 {
		t.Fatalf("result=%+v opens=%d", result, opens)
	}
	want := []string{"open-failed", "open-first", "serve-first", "close-first", "open-second", "serve-second", "close-second"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("lifecycle events = %v, want %v", events, want)
	}
}

func TestContinuousSessionRecoveryWaitIsCancelable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	retryStarted := time.AfterFunc(10*time.Millisecond, cancel)
	defer retryStarted.Stop()
	var opens int
	result, err := runContinuousSessions(ctx, func(context.Context) (continuousSession, error) {
		opens++
		return nil, volume.ErrIdentity
	}, time.Hour, time.Hour)
	if err != nil {
		t.Fatalf("run continuous sessions: %v", err)
	}
	if result.ExitCode != 130 || opens != 1 {
		t.Fatalf("exit code = %d, open attempts=%d; want 130 and one attempt", result.ExitCode, opens)
	}
}

func TestContinuousSessionRecoveryRetriesReplacementOpenFailures(t *testing.T) {
	var opens int
	var firstClosed bool
	var replacementClosed bool
	result, err := runContinuousSessions(context.Background(), func(context.Context) (continuousSession, error) {
		opens++
		switch opens {
		case 1:
			return &fakeContinuousSession{
				serveFn: func(context.Context) (commandResult, error) {
					return commandResult{}, storageRecoveryError(syscall.EIO)
				},
				closeFn: func() error {
					firstClosed = true
					return nil
				},
			}, nil
		case 2, 3:
			if !firstClosed {
				t.Fatal("replacement open attempted before failed session close")
			}
			return nil, syscall.EROFS
		case 4:
			if !firstClosed {
				t.Fatal("replacement session opened before failed session close")
			}
			return &fakeContinuousSession{
				serveFn: func(context.Context) (commandResult, error) {
					return commandResult{Message: "recovered"}, nil
				},
				closeFn: func() error {
					replacementClosed = true
					return nil
				},
			}, nil
		default:
			t.Fatalf("unexpected open attempt %d", opens)
			return nil, nil
		}
	}, time.Millisecond, 2*time.Millisecond)
	if err != nil {
		t.Fatalf("run continuous sessions: %v", err)
	}
	if result.Message != "recovered" || opens != 4 || !replacementClosed {
		t.Fatalf("result=%+v opens=%d replacementClosed=%t", result, opens, replacementClosed)
	}
}

func TestContinuousSessionRecoveryShutdownCancelsReplacementOpen(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	openStarted := make(chan struct{})
	resultCh := make(chan commandResult, 1)
	errCh := make(chan error, 1)
	go func() {
		var opens int
		result, err := runContinuousSessions(ctx, func(openCtx context.Context) (continuousSession, error) {
			opens++
			if opens == 2 {
				close(openStarted)
				<-openCtx.Done()
				return nil, openCtx.Err()
			}
			if opens > 2 {
				t.Errorf("unexpected open attempt %d", opens)
				return nil, errors.New("unexpected open attempt")
			}
			return &fakeContinuousSession{
				serveFn: func(context.Context) (commandResult, error) {
					return commandResult{}, storageRecoveryError(volume.ErrIdentity)
				},
				closeFn: func() error { return nil },
			}, nil
		}, time.Millisecond, 2*time.Millisecond)
		resultCh <- result
		errCh <- err
	}()

	// Cancel only after the replacement open is blocked, exercising cancellation
	// during reopen/replay rather than during initial startup.
	<-openStarted
	cancel()
	result := <-resultCh
	if err := <-errCh; err != nil {
		t.Fatalf("run continuous sessions: %v", err)
	}
	if result.ExitCode != 130 {
		t.Fatalf("exit code = %d, want 130", result.ExitCode)
	}
}

func TestContinuousSessionRecoveryCloseFailureBlocksReplacement(t *testing.T) {
	closeFailure := errors.New("close failed")
	var opens int
	_, err := runContinuousSessions(context.Background(), func(context.Context) (continuousSession, error) {
		opens++
		return &fakeContinuousSession{
			serveFn: func(context.Context) (commandResult, error) {
				return commandResult{}, storageRecoveryError(volume.ErrIdentity)
			},
			closeFn: func() error { return closeFailure },
		}, nil
	}, time.Millisecond, 2*time.Millisecond)
	if !errors.Is(err, closeFailure) {
		t.Fatalf("run continuous sessions error = %v, want close failure", err)
	}
	if opens != 1 {
		t.Fatalf("opened %d sessions after close failure, want no replacement", opens)
	}
}

func TestStorageSessionFailureClassification(t *testing.T) {
	for _, failure := range []error{
		volume.ErrIdentity, volume.ErrLocked, syscall.EIO, syscall.EROFS,
		syscall.EACCES, syscall.EPERM, syscall.ENOSPC, syscall.EDQUOT,
		syscall.ENODEV, syscall.ENOTCONN, syscall.ESTALE, syscall.ENOENT,
	} {
		if !isStorageSessionFailure(failure) {
			t.Errorf("isStorageSessionFailure(%v) = false", failure)
		}
	}
	if isStorageSessionFailure(errors.New("DAV request failed")) {
		t.Fatal("classified ordinary dependency error as a storage session failure")
	}
}

func TestStorageAssuranceAndBlockedReasonsAreBounded(t *testing.T) {
	if got := storageAssurance(config.StorageModeDedicated); got != "dedicated_mount_verified" {
		t.Fatalf("dedicated assurance = %q", got)
	}
	if got := storageAssurance(config.StorageModeDirectory); got != "directory_identity_only" {
		t.Fatalf("directory assurance = %q", got)
	}
	for _, reason := range []string{
		"none", "storage_identity", "storage_io", "authentication", "canceled", "unknown arbitrary error",
	} {
		got := actionableBlockedReason(reason)
		if strings.Contains(got, "unknown arbitrary error") || len(got) > 80 {
			t.Fatalf("blocked reason for %q is not bounded: %q", reason, got)
		}
	}
	if got := actionableBlockedReason("storage_identity"); got != "verify_storage_root_enrollment_and_writer_exclusion" {
		t.Fatalf("storage identity guidance = %q", got)
	}
}

func TestFailedStatusRefreshCannotRetainReadySnapshot(t *testing.T) {
	store := &runtimeStatusStore{}
	store.Replace(statusSnapshot{
		Readiness: "ready", Progress: "idle", StorageMode: string(config.StorageModeDirectory),
		StorageAssurance: "directory_identity_only", ReconciliationCoverage: "current",
	})
	markStatusUnavailable(store, "storage_io")
	snapshot := store.Snapshot()
	if snapshot.Readiness != "unavailable" || snapshot.Progress != "waiting" ||
		snapshot.RetryReason != "storage_io" ||
		snapshot.BlockedReason != "verify_storage_access_capacity_and_mount_state" ||
		snapshot.StorageMode != string(config.StorageModeDirectory) ||
		snapshot.StorageAssurance != "directory_identity_only" ||
		snapshot.ReconciliationCoverage != "incomplete" || snapshot.ContentAuditCoverage != "incomplete" {
		t.Fatalf("failed refresh retained stale ready status or lost assurance: %+v", snapshot)
	}
}

func TestUnavailableOrDegradedReadinessCannotClaimCurrentCoverage(t *testing.T) {
	for _, readiness := range []string{"degraded", "unavailable", "unknown"} {
		if got := reconciliationCoverage(false, 0, 0, readiness); got != "incomplete" {
			t.Errorf("coverage with readiness %q = %q, want incomplete", readiness, got)
		}
	}
	if got := reconciliationCoverage(false, 0, 0, "ready"); got != "current" {
		t.Fatalf("clear work with ready coverage = %q, want current", got)
	}
}

func TestLocalStatusSocketPublishesBoundedRuntimeSnapshot(t *testing.T) {
	directory, err := os.MkdirTemp("/tmp", "ncsync-status-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(directory); err != nil {
			t.Error(err)
		}
	})
	path := filepath.Join(directory, "status.sock")
	monitor := diagnostics.NewMonitor(nil)
	_, finishMaintenance := monitor.Begin(context.Background(), diagnostics.WorkerMaintenance)
	defer finishMaintenance()
	store := &runtimeStatusStore{monitor: monitor}
	store.Replace(statusSnapshot{
		GeneratedAt: time.Now(), Readiness: "degraded", Progress: "waiting", RetryReason: "network",
		ReconciliationCoverage: "incomplete", ContentAuditCoverage: "incomplete",
		LocalScrubCoverage: "in_progress", RemoteByteAuditCoverage: "stale", LocalScrubCycleEntries: 128,
		UnresolvedDurableWork: true, DeletionConfirmations: 2, ExcludedScopes: 1,
	})
	stop, err := startStatusEndpointAt(path, store)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, queryErr := queryStatusPath(context.Background(), path)
	stopErr := stop()
	if queryErr != nil || stopErr != nil {
		t.Fatalf("status query/stop: query=%v stop=%v", queryErr, stopErr)
	}
	if snapshot.Readiness != "degraded" || snapshot.Progress != "waiting" || snapshot.RetryReason != "network" ||
		snapshot.ReconciliationCoverage != "incomplete" || snapshot.ContentAuditCoverage != "incomplete" ||
		snapshot.LocalScrubCoverage != "in_progress" || snapshot.RemoteByteAuditCoverage != "stale" || snapshot.LocalScrubCycleEntries != 128 ||
		!snapshot.UnresolvedDurableWork || snapshot.DeletionConfirmations != 2 || snapshot.ExcludedScopes != 1 {
		t.Fatalf("status snapshot lost bounded fields: %+v", snapshot)
	}
	if len(snapshot.Workers) != 6 || snapshot.Workers[5].Name != diagnostics.WorkerMaintenance || snapshot.Workers[5].State != diagnostics.WorkerRunning {
		t.Fatalf("status snapshot lost maintenance watchdog phase: %+v", snapshot.Workers)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("status socket remains after shutdown: %v", err)
	}
}

func TestStatusEndpointRejectsForeignNamesAndActiveOwners(t *testing.T) {
	directory, err := os.MkdirTemp("/tmp", "ncsync-status-conflict-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(directory); err != nil {
			t.Error(err)
		}
	})
	path := filepath.Join(directory, "status.sock")
	store := &runtimeStatusStore{}
	if err := os.WriteFile(path, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startStatusEndpointAt(path, store); err == nil {
		t.Fatal("status endpoint accepted a foreign regular file")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "preserve" {
		t.Fatalf("foreign status name changed: data=%q err=%v", data, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	stop, err := startStatusEndpointAt(path, store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := startStatusEndpointAt(path, store); err == nil {
		t.Fatal("second status endpoint replaced an active socket")
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("active endpoint remains after stop: %v", err)
	}
}

func TestAuditCoverageNeverPromotesMissedOrOldCycles(t *testing.T) {
	now := time.Unix(2_000_000_000, 0)
	for _, test := range []struct {
		name     string
		progress state.AuditProgress
		want     string
	}{
		{name: "unstarted", want: "pending"},
		{name: "rotating", progress: state.AuditProgress{CursorValid: true}, want: "in_progress"},
		{name: "missed", progress: state.AuditProgress{LastComplete: now.Add(-time.Hour).UnixNano(), LastMissed: 1}, want: "incomplete"},
		{name: "old", progress: state.AuditProgress{LastComplete: now.Add(-31 * 24 * time.Hour).UnixNano()}, want: "stale"},
		{name: "fresh", progress: state.AuditProgress{LastComplete: now.Add(-time.Hour).UnixNano()}, want: "current"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := auditCoverage(test.progress, now); got != test.want {
				t.Fatalf("auditCoverage()=%q, want %q", got, test.want)
			}
		})
	}
}

func TestAuditGateYieldsToSyncAndResumesAfterBackoff(t *testing.T) {
	gate := newAuditGate()
	parent := context.Background()
	if _, done, allowed := gate.Begin(parent, state.AuditLocal); allowed {
		done()
		t.Fatal("audit began before the first reconciliation pass")
	}

	gate.Resume()
	batch, done, allowed := gate.Begin(parent, state.AuditRemote)
	if !allowed {
		t.Fatal("audit did not resume while synchronization was idle")
	}
	gate.Pause()
	select {
	case <-batch.Done():
	case <-time.After(time.Second):
		t.Fatal("active audit did not yield to a new synchronization pass")
	}
	done()
	if _, done, allowed := gate.Begin(parent, state.AuditRemote); allowed {
		done()
		t.Fatal("audit restarted while synchronization had priority")
	}

	gate.Resume()
	if _, done, allowed := gate.Begin(parent, state.AuditLocal); !allowed {
		t.Fatal("audit did not resume after the retry/backoff phase")
	} else {
		done()
	}
}
