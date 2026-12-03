package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ncsync/internal/diagnostics"
	"ncsync/internal/state"
)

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
