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
	"unicode/utf8"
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

func TestSafeDetail(t *testing.T) {
	urlDetail := SafeDetail("remote endpoint https://alice:fixture-password@example.test/safe/path?token=fixture-token&note=fixture-secret")
	if !strings.Contains(urlDetail, "https://example.test/safe/path") {
		t.Fatalf("safe URL origin/path was not retained: %q", urlDetail)
	}
	if strings.Contains(urlDetail, "?") {
		t.Fatalf("URL query was not removed: %q", urlDetail)
	}
	for _, secret := range []string{"fixture-secret", "fixture-password", "fixture-token", "alice"} {
		if strings.Contains(urlDetail, secret) {
			t.Fatalf("URL detail contains sensitive value %q: %q", secret, urlDetail)
		}
	}

	credentialDetail := SafeDetail("password=fixture-password token=fixture-token")
	for _, secret := range []string{"fixture-password", "fixture-token"} {
		if strings.Contains(credentialDetail, secret) {
			t.Fatalf("credential assignment leaked %q: %q", secret, credentialDetail)
		}
	}

	multibyteInput := strings.Repeat("界", 300)
	multibyteDetail := SafeDetail(multibyteInput)
	if len(multibyteDetail) == 0 || len(multibyteDetail) > 512 ||
		len(multibyteDetail) < 500 || len(multibyteDetail) >= len(multibyteInput) ||
		!utf8.ValidString(multibyteDetail) {
		t.Fatalf("plain multibyte detail was not UTF-8 truncated near its bound: %d bytes", len(multibyteDetail))
	}

	hostile := SafeDetail("first\r\nsecond\x00third\u2028fourth\u202e\x1b\xff")
	if strings.ContainsAny(hostile, "\r\n\x00") || strings.Contains(hostile, "\u2028") ||
		strings.Contains(hostile, "\u202e") || strings.Contains(hostile, "\x1b") ||
		!utf8.ValidString(hostile) || !strings.Contains(hostile, "\uFFFD") {
		t.Fatalf("hostile controls or invalid UTF-8 were not normalized: %q", hostile)
	}

	if got := SafeDetail(strings.Repeat("x", maxInputMessageBytes+1)); got != "[detail omitted: input too large]" {
		t.Fatalf("oversized input was not refused: %q", got)
	}
}
