package diagnostics

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestPushLoggingFields(t *testing.T) {
	var sink bytes.Buffer
	logger, handler := NewLogger(&sink, LogOptions{})
	classes := []struct {
		input string
		want  string
	}{
		{input: "none", want: "none"},
		{input: "network", want: "network"},
		{input: "authentication", want: "authentication"},
		{input: "tls", want: "tls"},
		{input: "storage", want: "storage"},
		{input: "configuration", want: "configuration"},
		{input: "policy", want: "policy"},
		{input: "internal", want: "internal"},
		{input: "unavailable", want: "unavailable"},
		{input: "malformed", want: "malformed"},
		{input: "transient", want: "transient"},
		{input: "timeout", want: "timeout"},
		{input: "canceled", want: "canceled"},
		{input: "other", want: "other"},
		{input: "unknown-private-class", want: "other"},
	}
	for _, class := range classes {
		logger.Info("push failure",
			slog.String("component", "push"),
			slog.String("class", class.input),
			slog.String("retry_after", "2h"),
			slog.String("api_key", "fixture-secret"),
			slog.String("unknown_attribute", "fixture-unknown-value"),
		)
	}
	closePushLogger(t, handler)

	records := decodePushLogRecords(t, sink.Bytes())
	if len(records) != len(classes) {
		t.Fatalf("got %d records, want %d", len(records), len(classes))
	}
	for index, record := range records {
		if record["component"] != "push" {
			t.Errorf("record %d component = %v, want push", index, record["component"])
		}
		fields, ok := record["fields"].(map[string]any)
		if !ok {
			t.Fatalf("record %d fields have unexpected type %T", index, record["fields"])
		}
		if got := fields["class"]; got != classes[index].want {
			t.Errorf("record %d class = %v, want %q", index, got, classes[index].want)
		}
		if got := fields["retry_after"]; got != "2h" {
			t.Errorf("record %d retry_after = %v, want supported server delay 2h", index, got)
		}
		if _, ok := fields["unknown_attribute"]; ok {
			t.Errorf("record %d accepted an unknown attribute: %#v", index, fields)
		}
		if _, ok := fields["api_key"]; ok {
			t.Errorf("record %d accepted a secret attribute: %#v", index, fields)
		}
	}
	for _, forbidden := range []string{"unknown-private-class", "fixture-secret", "fixture-unknown-value"} {
		if strings.Contains(sink.String(), forbidden) {
			t.Errorf("logger output leaked %q: %s", forbidden, sink.String())
		}
	}
}

func TestPushComponentSuppression(t *testing.T) {
	var sink bytes.Buffer
	now := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC)
	logger, handler := NewLogger(&sink, LogOptions{Clock: func() time.Time { return now }})
	logger.Error("push first", slog.String("component", "push"))
	logger.Error("push suppressed", slog.String("component", "push"))
	logger.Error("runtime first", slog.String("component", "runtime"))
	logger.Error("runtime suppressed", slog.String("component", "runtime"))
	logger.Info("push recovered",
		slog.String("component", "push"),
		slog.String("event", "recovered"),
	)
	logger.Error("runtime still suppressed", slog.String("component", "runtime"))
	logger.Error("push after recovery", slog.String("component", "push"))
	closePushLogger(t, handler)

	records := decodePushLogRecords(t, sink.Bytes())
	want := []struct {
		component string
		event     string
		message   string
	}{
		{component: "push", event: "event", message: "push first"},
		{component: "runtime", event: "event", message: "runtime first"},
		{component: "push", event: "recovered", message: "dependency recovered"},
		{component: "push", event: "event", message: "push after recovery"},
	}
	if len(records) != len(want) {
		t.Fatalf("got %d records, want %d: %s", len(records), len(want), sink.String())
	}
	for index, expected := range want {
		record := records[index]
		if record["component"] != expected.component || record["event"] != expected.event ||
			record["message"] != expected.message {
			t.Errorf("record %d = component %v event %v message %v, want %#v",
				index, record["component"], record["event"], record["message"], expected)
		}
	}
}

func closePushLogger(t *testing.T, handler *Handler) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := handler.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func decodePushLogRecords(t *testing.T, output []byte) []map[string]any {
	t.Helper()
	var records []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(output), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatalf("decode log record: %v", err)
		}
		records = append(records, record)
	}
	return records
}
