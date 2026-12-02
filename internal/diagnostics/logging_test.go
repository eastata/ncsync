package diagnostics

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBoundedLoggerBudgetsHighCardinalityAndMultiDayFailures(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var output safeBuffer
	logger, handler := NewLogger(&output, LogOptions{Clock: func() time.Time { return now }})
	start := now
	for minute := 0; minute < 3*24*60; minute++ {
		logger.Error("request failed for https://u:p@example.test/file?token=secret", "component", "/unbounded/component/"+decimal(uint64(minute)))
		now = now.Add(time.Minute)
		if (minute+1)%(12*60) == 0 {
			logger.Info("", "component", "other", "event", "recovered")
		}
	}
	if err := closeHandler(t, handler); err != nil {
		t.Fatal(err)
	}
	stats := handler.Stats(now)
	maximum := uint64(defaultBurstBytes) + uint64(defaultRateBytesPerMinute)*uint64(now.Sub(start)/time.Minute)
	if stats.EmittedBytes > maximum {
		t.Fatalf("encoded log bytes = %d, exceed burst+rate budget %d", stats.EmittedBytes, maximum)
	}
	if stats.Suppressed < 3*24*60-100 {
		t.Fatalf("high-cardinality failure suppression = %d; expected repeated failures to coalesce", stats.Suppressed)
	}
	if bytes.Contains(output.Bytes(), []byte("secret")) || bytes.Contains(output.Bytes(), []byte("u:p@")) {
		t.Fatalf("redacted secret remains in output: %q", output.Bytes())
	}
	if count := bytes.Count(output.Bytes(), []byte(`"component":"other"`)); count == 0 || count > 80 {
		t.Fatalf("arbitrary component values were not coalesced into hourly summaries: %d records", count)
	}
	if bytes.Contains(output.Bytes(), []byte("/unbounded/component/")) {
		t.Fatalf("arbitrary component value leaked into output: %q", output.Bytes())
	}
}

func TestLoggerRedactsBeforeMessageCapAndBoundsDebugCapture(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	var output safeBuffer
	logger, handler := NewLogger(&output, LogOptions{Clock: func() time.Time { return now }, MessageBytes: 96})
	message := strings.Repeat("x", 64) + " https://user:pass@example.test/file?q=hidden"
	logger.Error(message, "component", "dav", "password", "attribute-hidden")
	if err := closeHandler(t, handler); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(output.Bytes(), []byte("hidden")) || bytes.Contains(output.Bytes(), []byte("user:pass")) || bytes.Contains(output.Bytes(), []byte("?")) {
		t.Fatalf("sensitive content escaped redaction: %q", output.Bytes())
	}
	if bytes.Contains(output.Bytes(), []byte("?")) || !bytes.Contains(output.Bytes(), []byte("https://example.test/file")) {
		t.Fatalf("URL query was not stripped before truncation: %q", output.Bytes())
	}
	if got := safeMessage(strings.Repeat("x", maxInputMessageBytes+1)+"token=secret", defaultMessageBytes); got != "[message omitted: input too large]" {
		t.Fatalf("oversized message was not bounded before redaction: %q", got)
	}
	if got := redact("Authorization: Bearer multiword-secret extra material"); strings.Contains(got, "multiword-secret") || strings.Contains(got, "extra material") {
		t.Fatalf("multiword authorization value was not fully redacted: %q", got)
	}
	if got := redact(`{"access_token":"json-secret","ok":true}`); strings.Contains(got, "json-secret") {
		t.Fatalf("JSON-style secret field was not redacted: %q", got)
	}

	debugLogger, debugHandler := NewLogger(io.Discard, LogOptions{Clock: func() time.Time { return now }})
	debugHandler.EnableDebug(now, time.Minute, 256)
	for i := 0; i < 10; i++ {
		debugLogger.Debug("debug event: https://user:pass@example.test/path?token=debug-secret")
	}
	debug := debugHandler.DebugSnapshot(now)
	if len(debug) > 256 || !bytes.Contains(debug, []byte("debug event")) || bytes.Contains(debug, []byte("debug-secret")) || bytes.Contains(debug, []byte("user:pass")) {
		t.Fatalf("debug capture exceeded its cap or retained secrets: %q", debug)
	}
	now = now.Add(time.Minute)
	if got := debugHandler.DebugSnapshot(now); len(got) != 0 {
		t.Fatalf("expired debug capture retained %d bytes", len(got))
	}
	if err := closeHandler(t, debugHandler); err != nil {
		t.Fatal(err)
	}
}

func TestLoggerNeverWaitsForBlockedOrBrokenSink(t *testing.T) {
	sink := &blockingWriter{started: make(chan struct{}), release: make(chan struct{})}
	logger, handler := NewLogger(sink, LogOptions{QueueBytes: 1024})
	store := NewStore()
	store.AttachLogger(handler)
	logger.Error("initial", "component", "runtime")
	select {
	case <-sink.started:
	case <-time.After(time.Second):
		t.Fatal("sink worker did not enter blocked write")
	}
	finished := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			logger.Info("status remains local", "component", "runtime")
		}
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(500 * time.Millisecond):
		close(sink.release)
		<-finished
		t.Fatal("logging calls waited on blocked sink")
	}
	if got := handler.Stats(time.Now()).QueueDropped; got == 0 {
		t.Fatal("blocked sink did not exercise bounded queue pressure")
	}
	statusStart := time.Now()
	if snapshot := store.Snapshot(statusStart); snapshot.Liveness != "alive" {
		t.Fatalf("local snapshot unavailable while sink blocked: %+v", snapshot)
	}
	if elapsed := time.Since(statusStart); elapsed > 10*time.Millisecond {
		t.Fatalf("status snapshot waited on blocked sink: %s", elapsed)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	if err := handler.Close(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("close with blocked sink = %v, want deadline", err)
	}
	cancel()
	close(sink.release)
	if err := closeHandler(t, handler); err != nil {
		t.Fatal(err)
	}

	broken := &errorWriter{}
	brokenLogger, brokenHandler := NewLogger(broken, LogOptions{})
	brokenLogger.Error("failure", "component", "runtime")
	if err := closeHandler(t, brokenHandler); err != nil {
		t.Fatal(err)
	}
	if got := brokenHandler.Stats(time.Now()).SinkErrors; got != 1 {
		t.Fatalf("sink error counter = %d, want 1", got)
	}
}

func TestLoggerRecoveryUsesReservedBudgetAndFiniteEventFields(t *testing.T) {
	now := time.Now()
	var output safeBuffer
	logger, handler := NewLogger(&output, LogOptions{Clock: func() time.Time { return now }, RateBytesPerMinute: 256, BurstBytes: 512})
	for i := 0; i < 30; i++ {
		logger.Error("same failure", "component", "controller", "event", "unbounded-value")
	}
	now = now.Add(time.Minute)
	logger.Info("", "component", "controller", "event", "recovered")
	if err := closeHandler(t, handler); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(output.Bytes(), []byte(`"event":"recovered"`)) {
		t.Fatalf("recovery summary did not use reserved budget: %q", output.Bytes())
	}
	if bytes.Contains(output.Bytes(), []byte("unbounded-value")) {
		t.Fatalf("arbitrary event data escaped finite-cardinality filtering: %q", output.Bytes())
	}
}

func closeHandler(t *testing.T, handler *Handler) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return handler.Close(ctx)
}

type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(data)
}

func (b *safeBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

type blockingWriter struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (w *blockingWriter) Write(data []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	<-w.release
	return len(data), nil
}

type errorWriter struct{}

func (*errorWriter) Write([]byte) (int, error) { return 0, errors.New("sink unavailable") }

var _ slog.Handler = (*Handler)(nil)
