package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReconciliationSuccessStatus(t *testing.T) {
	const completedAt = int64(1_700_000_000)
	completedNS := completedAt * reconciliationNanosPerSecond
	var nowNS atomic.Int64
	var nowCalls atomic.Int64
	nowNS.Store((completedAt + 300) * reconciliationNanosPerSecond)
	status := &runtimeStatusStore{
		snapshot: statusSnapshot{
			Readiness: "ready", Progress: "idle", RetryReason: "none",
			ReconciliationCoverage: "current", UnresolvedDurableWork: false,
			ReconciliationSuccessNS: completedNS, ReconciliationSuccessKnown: true,
		},
		now: func() time.Time {
			nowCalls.Add(1)
			return time.Unix(0, nowNS.Load())
		},
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stop, err := serveStatusEndpoint(listener, func() error { return nil }, status)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("stop status endpoint: %v", err)
		}
	})
	readLive := func() statusSnapshot {
		t.Helper()
		snapshot, err := queryStatusWithDial(context.Background(), func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", listener.Addr().String())
		})
		if err != nil {
			t.Fatalf("query live status: %v", err)
		}
		return snapshot
	}

	t.Run("live reads recompute age and encode without losing it", func(t *testing.T) {
		first := readLive()
		if first.SyncUnconfirmedSeconds == nil || *first.SyncUnconfirmedSeconds != 300 {
			t.Fatalf("first age=%v, want 300", first.SyncUnconfirmedSeconds)
		}
		if first.GeneratedAt.UnixNano() != nowNS.Load() {
			t.Fatalf("first generated_at=%s, want response time %s", first.GeneratedAt, time.Unix(0, nowNS.Load()))
		}
		if calls := nowCalls.Load(); calls != 1 {
			t.Fatalf("first response sampled its clock %d times, want once", calls)
		}
		nowNS.Store((completedAt + 3600) * reconciliationNanosPerSecond)
		second := readLive()
		if second.SyncUnconfirmedSeconds == nil || *second.SyncUnconfirmedSeconds != 3600 {
			t.Fatalf("second age=%v, want 3600 without a controller refresh", second.SyncUnconfirmedSeconds)
		}
		if second.GeneratedAt.UnixNano() != nowNS.Load() {
			t.Fatalf("second generated_at=%s, want response time %s", second.GeneratedAt, time.Unix(0, nowNS.Load()))
		}
		if calls := nowCalls.Load(); calls != 2 {
			t.Fatalf("two responses sampled their clock %d times, want twice", calls)
		}
		if second.Readiness != "ready" || second.Progress != "idle" ||
			second.ReconciliationCoverage != "current" || second.UnresolvedDurableWork {
			t.Fatalf("existing status fields changed: %+v", second)
		}
		encoded, err := encodeStatus(second)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(encoded.Message), &fields); err != nil {
			t.Fatal(err)
		}
		var got int64
		if err := json.Unmarshal(fields["sync_unconfirmed_seconds"], &got); err != nil || got != 3600 {
			t.Fatalf("re-encoded age=%d field=%s err=%v", got, fields["sync_unconfirmed_seconds"], err)
		}
		for _, key := range []string{"readiness", "progress", "generated_at", "reconciliation_coverage", "unresolved_durable_work"} {
			if _, ok := fields[key]; !ok {
				t.Errorf("re-encoded live status omitted existing field %q", key)
			}
		}
	})

	t.Run("null is always present and unavailable clears evidence", func(t *testing.T) {
		status.Replace(statusSnapshot{Readiness: "ready", Progress: "starting"})
		snapshot := readLive()
		if snapshot.SyncUnconfirmedSeconds != nil {
			t.Fatalf("unknown history age=%v, want null", snapshot.SyncUnconfirmedSeconds)
		}
		encoded, err := encodeStatus(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(encoded.Message), &fields); err != nil {
			t.Fatal(err)
		}
		value, ok := fields["sync_unconfirmed_seconds"]
		if !ok || string(value) != "null" {
			t.Fatalf("nullable age field=%s present=%v, want explicit null", value, ok)
		}

		status.Replace(statusSnapshot{
			Readiness: "ready", ReconciliationSuccessNS: completedNS,
			ReconciliationSuccessKnown: true,
		})
		readErr := errors.New("durable reconciliation timestamp read failed")
		readLastSuccess := func(context.Context) (int64, bool, error) {
			return 0, false, readErr
		}
		refreshFromRepository := func(ctx context.Context, _, _, _ string) (statusSnapshot, error) {
			_, _, err := readLastSuccess(ctx)
			if err != nil {
				return statusSnapshot{}, err
			}
			return statusSnapshot{Readiness: "ready"}, nil
		}
		engine := &engine{status: status}
		if err := engine.refreshRuntimeStatus(context.Background(), "idle", "ready", "none", refreshFromRepository); !errors.Is(err, readErr) {
			t.Fatalf("refresh error=%v, want original durable-read error", err)
		}
		unavailable := status.Snapshot()
		if unavailable.Readiness != "unavailable" || unavailable.SyncUnconfirmedSeconds != nil ||
			unavailable.ReconciliationSuccessKnown || unavailable.ReconciliationSuccessNS != 0 {
			t.Fatalf("read failure retained success evidence: %+v", unavailable)
		}
		errorJSON, err := json.Marshal(unavailable)
		if err != nil {
			t.Fatal(err)
		}
		var errorFields map[string]json.RawMessage
		if err := json.Unmarshal(errorJSON, &errorFields); err != nil {
			t.Fatal(err)
		}
		if value, ok := errorFields["sync_unconfirmed_seconds"]; !ok || string(value) != "null" {
			t.Fatalf("read-error JSON age=%s present=%v, want explicit null", value, ok)
		}
	})

	t.Run("concurrent replace and snapshot preserve paired evidence", func(t *testing.T) {
		const base = int64(1_700_000_100)
		store := &runtimeStatusStore{
			now: func() time.Time { return time.Unix(base+30, 0) },
			snapshot: statusSnapshot{
				Readiness: "first", ReconciliationSuccessNS: base * reconciliationNanosPerSecond,
				ReconciliationSuccessKnown: true,
			},
		}
		alternates := []statusSnapshot{
			{Readiness: "first", ReconciliationSuccessNS: base * reconciliationNanosPerSecond, ReconciliationSuccessKnown: true},
			{Readiness: "second", ReconciliationSuccessNS: (base + 10) * reconciliationNanosPerSecond, ReconciliationSuccessKnown: true},
		}
		var workers sync.WaitGroup
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := 0; i < 1000; i++ {
				store.Replace(alternates[i%len(alternates)])
			}
		}()
		for i := 0; i < 4; i++ {
			workers.Add(1)
			go func() {
				defer workers.Done()
				for j := 0; j < 1000; j++ {
					snapshot := store.Snapshot()
					if snapshot.SyncUnconfirmedSeconds == nil {
						t.Errorf("snapshot unexpectedly lost known evidence")
						return
					}
					want := int64(30)
					if snapshot.Readiness == "second" {
						want = 20
					} else if snapshot.Readiness != "first" {
						t.Errorf("unexpected readiness %q", snapshot.Readiness)
						return
					}
					if *snapshot.SyncUnconfirmedSeconds != want {
						t.Errorf("readiness %q age=%d, want %d", snapshot.Readiness, *snapshot.SyncUnconfirmedSeconds, want)
						return
					}
				}
			}()
		}
		workers.Wait()
	})
}
