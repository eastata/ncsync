package diagnostics

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

func TestStatusIsLocalBoundedAndDoesNotInventFutureCoverage(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	store := NewStore()
	initial := store.Snapshot(now)
	if initial.Liveness != "alive" || initial.Progress != ProgressNotRunning || initial.Coverage != CoveragePending {
		t.Fatalf("initial snapshot claims unavailable work: %+v", initial)
	}
	if len(initial.Workers) != maxWorkers {
		t.Fatalf("worker signal count = %d, want %d", len(initial.Workers), maxWorkers)
	}
	for _, worker := range initial.Workers {
		if worker.State != WorkerNotStarted {
			t.Fatalf("absent worker %q has state %q", worker.Name, worker.State)
		}
	}

	store.Replace(Status{
		Readiness:     ReadinessDegraded,
		Progress:      ProgressWorking,
		Coverage:      CoverageCurrent,
		RetryReason:   Reason("secret / arbitrary remote error"),
		BlockedReason: ReasonStorage,
		Workers: []WorkerSignal{
			{Name: WorkerController, State: WorkerRunning, LastProgress: now.Add(-3 * time.Minute)},
			{Name: WorkerTransfer, State: WorkerWaitingExternal, LastProgress: now.Add(-24 * time.Hour)},
			{Name: WorkerName("/private/path"), State: WorkerRunning, LastProgress: now},
		},
	})
	status := store.Snapshot(now)
	if status.RetryReason != ReasonOther || strings.Contains(string(status.RetryReason), "private") {
		t.Fatalf("arbitrary status reason leaked: %q", status.RetryReason)
	}
	if status.Coverage != CoverageCurrent || status.Readiness != ReadinessDegraded {
		t.Fatalf("independent health dimensions lost: %+v", status)
	}
	if status.Workers[0].State != WorkerStalled {
		t.Fatalf("stale active worker state = %q, want stalled", status.Workers[0].State)
	}
	if status.Workers[2].State != WorkerWaitingExternal {
		t.Fatalf("external wait was treated as a stall: %q", status.Workers[2].State)
	}
	if status.Workers[1].Name != WorkerScanner || status.Workers[1].State != WorkerNotStarted {
		t.Fatalf("unknown worker replaced a future worker signal: %+v", status.Workers[1])
	}
}

func TestMonitorDistinguishesUsefulProgressExternalWaitsAndStalls(t *testing.T) {
	store := NewStore()
	monitor := NewMonitor(store)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	monitor.now = func() time.Time { return now }
	ctx, finish := monitor.Begin(context.Background(), WorkerTransfer)
	defer finish()
	start := now

	store.SetWorker(WorkerTransfer, WorkerRunning, start.Add(-3*time.Minute))
	if got := monitor.Snapshot(start).Workers[2].State; got != WorkerStalled {
		t.Fatalf("old internal progress state = %q, want stalled", got)
	}

	endWait := Waiting(ctx)
	if got := monitor.Snapshot(start.Add(72 * time.Hour)).Workers[2].State; got != WorkerWaitingExternal {
		t.Fatalf("long external wait state = %q, want waiting_external", got)
	}
	endWait()
	if got := monitor.Snapshot(start.Add(72 * time.Hour)).Workers[2].State; got != WorkerStalled {
		t.Fatalf("ending a wait invented progress: state = %q", got)
	}

	now = start.Add(72 * time.Hour)
	MarkProgress(ctx)
	if got := monitor.Snapshot(now).Workers[2].State; got != WorkerRunning {
		t.Fatalf("useful progress state = %q, want running", got)
	}

	outer := Waiting(ctx)
	inner := Waiting(ctx)
	outer()
	if got := monitor.Snapshot(now).Workers[2].State; got != WorkerWaitingExternal {
		t.Fatalf("nested wait was ended too early: %q", got)
	}
	inner()
	if got := monitor.Snapshot(now).Workers[2].State; got != WorkerRunning {
		t.Fatalf("worker did not return to running after waits: %q", got)
	}
}

func TestMonitorAggregatesConcurrentWorkerActivities(t *testing.T) {
	monitor := NewMonitor(nil)
	first, finishFirst := monitor.Begin(context.Background(), WorkerAuditor)
	_, finishSecond := monitor.Begin(context.Background(), WorkerAuditor)
	defer finishFirst()
	defer finishSecond()

	endWait := Waiting(first)
	if got := monitor.Snapshot(time.Now()).Workers[4].State; got != WorkerRunning {
		t.Fatalf("one external activity hid concurrent internal work: %q", got)
	}
	finishSecond()
	if got := monitor.Snapshot(time.Now()).Workers[4].State; got != WorkerWaitingExternal {
		t.Fatalf("remaining external activity state = %q, want waiting_external", got)
	}
	endWait()
	finishFirst()
	if got := monitor.Snapshot(time.Now()).Workers[4].State; got != WorkerStopped {
		t.Fatalf("finished activities state = %q, want stopped", got)
	}
}

func TestStatusSnapshotDoesNotWaitForWriterAndIncludesLogCounters(t *testing.T) {
	store := NewStore()
	now := time.Now()
	logger, handler := NewLogger(io.Discard, LogOptions{Clock: func() time.Time { return now }})
	store.AttachLogger(handler)
	logger.Error("network failed", "component", "controller")
	logger.Error("different remote path failed", "component", "controller")
	if got := store.Snapshot(now).Logging.Suppressed; got != 1 {
		t.Fatalf("status suppressed counter = %d, want 1", got)
	}
	if err := handler.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}
