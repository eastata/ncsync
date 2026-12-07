package diagnostics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestMonitorPreservesExternalWaits(t *testing.T) {
	monitor := NewMonitor()
	now := time.Now()
	monitor.now = func() time.Time { return now }
	ctx, finish := monitor.Begin(context.Background(), WorkerTransfer)
	wait := Waiting(ctx)
	signals := monitor.Snapshot(now.Add(3 * time.Minute))
	for _, signal := range signals {
		if signal.Name == WorkerTransfer && signal.State != WorkerWaitingExternal {
			t.Fatalf("external wait reported as %s", signal.State)
		}
	}
	wait()
	signals = monitor.Snapshot(now.Add(3 * time.Minute))
	for _, signal := range signals {
		if signal.Name == WorkerTransfer && signal.State != WorkerStalled {
			t.Fatalf("stale active worker reported as %s", signal.State)
		}
	}
	finish()
	signals[0].State = WorkerStalled
	if monitor.Snapshot(now)[0].State != WorkerNotStarted {
		t.Fatal("snapshot aliases monitor state")
	}
}

func TestLoggerRedactsAndFlushes(t *testing.T) {
	var sink bytes.Buffer
	logger, handler := NewLogger(&sink, LogOptions{})
	logger.Debug("not emitted")
	logger.Info("password=fixture-secret", slog.String("account", "private-account"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := handler.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sink.Bytes(), []byte("fixture-secret")) ||
		bytes.Contains(sink.Bytes(), []byte("private-account")) ||
		bytes.Contains(sink.Bytes(), []byte("not emitted")) {
		t.Fatal("logger emitted secret fields or disabled debug data")
	}
	var record map[string]any
	if err := json.Unmarshal(sink.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
}

type failingSink struct{}

func (failingSink) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestLoggerReportsSinkFailure(t *testing.T) {
	logger, handler := NewLogger(failingSink{}, LogOptions{})
	logger.Info("fixture")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := handler.Close(ctx); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("sink failure was not preserved: %v", err)
	}
}

func TestLoggerBoundsOutputAndRedactsURLs(t *testing.T) {
	var sink bytes.Buffer
	logger, handler := NewLogger(&sink, LogOptions{BurstBytes: 1024, QueueBytes: 1024, MessageBytes: 64})
	for range 1000 {
		logger.Info("https://alice:fixture-secret@example.test/path?token=fixture-secret " + strings.Repeat("x", 1024))
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := handler.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sink.Bytes(), []byte("fixture-secret")) || bytes.Contains(sink.Bytes(), []byte("alice")) {
		t.Fatal("URL credentials leaked in diagnostics")
	}
	if sink.Len() == 0 || sink.Len() > 4096 {
		t.Fatalf("unexpected log output size: %d", sink.Len())
	}
}
