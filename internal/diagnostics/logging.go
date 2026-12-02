package diagnostics

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	defaultRateBytesPerMinute = 1024
	defaultBurstBytes         = 16 * 1024
	defaultQueueBytes         = 64 * 1024
	defaultMessageBytes       = 2 * 1024
	maxInputMessageBytes      = 64 * 1024
	maxHandlerAttrs           = 64
	maxDebugDuration          = 15 * time.Minute
	maxDebugBytes             = 4 * 1024 * 1024
	summaryInterval           = time.Hour
)

var (
	secretAssignment = regexp.MustCompile(`(?i)(["']?(?:password|passwd|app[_-]?password|token|access[_-]?token|refresh[_-]?token|client[_-]?secret|secret|authorization|proxy-authorization|cookie|credential|api[_-]?key)["']?\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^,\r\n}]*)`)
	urlPattern       = regexp.MustCompile(`(?i)https?://[^\s"'<>]+`)
)

var componentNames = [...]string{"runtime", "controller", "dav", "push", "storage", "worker", "resource", "other"}
var levelNames = [...]slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError}

type LogOptions struct {
	Clock              func() time.Time
	RateBytesPerMinute int
	BurstBytes         int
	QueueBytes         int
	MessageBytes       int
}

type logBucket struct {
	lastEmit   time.Time
	firstError time.Time
	suppressed uint64
	active     bool
}

type logCore struct {
	mu               sync.Mutex
	sink             io.Writer
	queue            chan []byte
	done             chan struct{}
	closed           bool
	queueBytes       int
	queueLimit       int
	ratePerSecond    float64
	reservePerSecond float64
	burst            float64
	reserveBurst     float64
	tokens           float64
	reserveTokens    float64
	lastRefill       time.Time
	clock            func() time.Time
	messageBytes     int
	buckets          [len(componentNames)][len(levelNames)]logBucket
	stats            LogStats
	debug            []byte
	debugDeadline    time.Time
	debugLimit       int
}

// Handler is a bounded slog.Handler. It filters attributes to fixed fields,
// redacts before JSON encoding and truncation, and sends records through an
// asynchronous byte-capped queue. Writer calls never hold its accounting lock.
type Handler struct {
	core  *logCore
	attrs []slog.Attr
}

// NewLogger constructs a bounded logger and its handler. The caller may attach
// the handler to a local status store and should Close it with a bounded context.
func NewLogger(sink io.Writer, options LogOptions) (*slog.Logger, *Handler) {
	if sink == nil {
		sink = io.Discard
	}
	if options.Clock == nil {
		options.Clock = time.Now
	}
	if options.RateBytesPerMinute <= 0 {
		options.RateBytesPerMinute = defaultRateBytesPerMinute
	}
	if options.BurstBytes <= 0 {
		options.BurstBytes = defaultBurstBytes
	}
	if options.QueueBytes <= 0 {
		options.QueueBytes = defaultQueueBytes
	}
	if options.MessageBytes <= 0 || options.MessageBytes > defaultMessageBytes {
		options.MessageBytes = defaultMessageBytes
	}
	now := options.Clock()
	core := &logCore{
		sink:             sink,
		queue:            make(chan []byte, 64),
		done:             make(chan struct{}),
		queueLimit:       options.QueueBytes,
		ratePerSecond:    float64(options.RateBytesPerMinute) / 60,
		reservePerSecond: float64(options.RateBytesPerMinute) / 300,
		burst:            float64(options.BurstBytes),
		reserveBurst:     float64(options.BurstBytes) / 5,
		tokens:           float64(options.BurstBytes),
		reserveTokens:    float64(options.BurstBytes) / 5,
		lastRefill:       now,
		clock:            options.Clock,
		messageBytes:     options.MessageBytes,
		debugLimit:       maxDebugBytes,
	}
	handler := &Handler{core: core}
	go core.writeLoop()
	return slog.New(handler), handler
}

func (h *Handler) Enabled(context.Context, slog.Level) bool { return true }

func (h *Handler) Handle(_ context.Context, record slog.Record) error {
	if record.Level < slog.LevelDebug {
		return nil
	}
	attrs := appendBoundedAttrs(nil, h.attrs)
	record.Attrs(func(attr slog.Attr) bool {
		if len(attrs) < maxHandlerAttrs {
			attrs = append(attrs, attr)
		}
		return len(attrs) < maxHandlerAttrs
	})
	component, fields := safeFields(attrs)
	now := h.core.clock()
	if record.Level == slog.LevelDebug {
		encoded := encodeRecord(now, "debug", component, "debug", safeMessage(record.Message, h.core.messageBytes), fields, h.core.messageBytes)
		h.core.captureDebug(now, encoded)
		return nil
	}

	level, levelIndex := normalizeLevel(record.Level)
	componentIndex := componentIndex(component)
	message := safeMessage(record.Message, h.core.messageBytes)
	event := fields["event"]
	h.core.mu.Lock()
	bucket := &h.core.buckets[componentIndex][levelIndex]
	if event == "recovered" {
		for _, errorLevel := range []int{3, 2} {
			failure := &h.core.buckets[componentIndex][errorLevel]
			if !failure.active {
				continue
			}
			elapsed := now.Sub(failure.firstError).Round(time.Second).String()
			count := failure.suppressed
			failure.active = false
			failure.suppressed = 0
			failure.lastEmit = now
			data := encodeRecord(now, "info", component, "recovered", "dependency recovered", map[string]string{"elapsed": elapsed, "suppressed": decimal(count)}, h.core.messageBytes)
			h.core.enqueueLocked(now, data, true)
			break
		}
		h.core.mu.Unlock()
		return nil
	}
	if levelIndex >= 2 {
		if bucket.active {
			bucket.suppressed++
			h.core.stats.Suppressed++
			if now.Sub(bucket.lastEmit) < summaryInterval {
				h.core.mu.Unlock()
				return nil
			}
			data := encodeRecord(now, level, component, "failure_summary", "failure remains active", map[string]string{"suppressed": decimal(bucket.suppressed)}, h.core.messageBytes)
			bucket.suppressed = 0
			bucket.lastEmit = now
			h.core.enqueueLocked(now, data, false)
			h.core.mu.Unlock()
			return nil
		}
		bucket.active = true
		bucket.firstError = now
		bucket.lastEmit = now
	}
	data := encodeRecord(now, level, component, event, message, fields, h.core.messageBytes)
	h.core.enqueueLocked(now, data, false)
	h.core.mu.Unlock()
	return nil
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	copy := &Handler{core: h.core, attrs: appendBoundedAttrs(append([]slog.Attr(nil), h.attrs...), attrs)}
	return copy
}

func (h *Handler) WithGroup(string) slog.Handler {
	return &Handler{core: h.core, attrs: append([]slog.Attr(nil), h.attrs...)}
}

func appendBoundedAttrs(destination, values []slog.Attr) []slog.Attr {
	remaining := maxHandlerAttrs - len(destination)
	if remaining <= 0 {
		return destination[:maxHandlerAttrs]
	}
	if len(values) > remaining {
		values = values[:remaining]
	}
	return append(destination, values...)
}

// EnableDebug captures already-redacted structured debug records for at most
// 15 minutes and 4 MiB. Enabling with shorter limits is supported.
func (h *Handler) EnableDebug(now time.Time, duration time.Duration, byteLimit int) {
	if duration <= 0 || duration > maxDebugDuration {
		duration = maxDebugDuration
	}
	if byteLimit <= 0 || byteLimit > maxDebugBytes {
		byteLimit = maxDebugBytes
	}
	h.core.mu.Lock()
	h.core.debug = nil
	h.core.debugLimit = byteLimit
	h.core.debugDeadline = now.Add(duration)
	h.core.mu.Unlock()
}

// DebugSnapshot returns a copy of active redacted debug data. Expired capture is
// erased automatically when observed.
func (h *Handler) DebugSnapshot(now time.Time) []byte {
	h.core.mu.Lock()
	defer h.core.mu.Unlock()
	h.core.expireDebugLocked(now)
	return append([]byte(nil), h.core.debug...)
}

// Stats returns process-local counters without touching the sink.
func (h *Handler) Stats(now time.Time) LogStats {
	h.core.mu.Lock()
	defer h.core.mu.Unlock()
	h.core.expireDebugLocked(now)
	stats := h.core.stats
	stats.DebugBytes = len(h.core.debug)
	stats.DebugExpiresAt = h.core.debugDeadline
	return stats
}

// Close stops accepting records and waits only until ctx expires. A blocked sink
// can therefore never hold shutdown indefinitely.
func (h *Handler) Close(ctx context.Context) error {
	h.core.mu.Lock()
	if !h.core.closed {
		h.core.closed = true
		close(h.core.queue)
	}
	h.core.mu.Unlock()
	select {
	case <-h.core.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *logCore) writeLoop() {
	defer close(c.done)
	for data := range c.queue {
		c.mu.Lock()
		c.queueBytes -= len(data)
		c.mu.Unlock()
		n, err := c.sink.Write(data)
		c.mu.Lock()
		if n > 0 {
			c.stats.EmittedBytes += uint64(n)
		}
		if err != nil || n != len(data) {
			c.stats.SinkErrors++
		} else {
			c.stats.EmittedRecords++
		}
		c.mu.Unlock()
	}
}

func (c *logCore) enqueueLocked(now time.Time, data []byte, priority bool) {
	if c.closed {
		c.stats.QueueDropped++
		return
	}
	if !c.takeTokensLocked(now, len(data), priority) {
		c.stats.Suppressed++
		return
	}
	if c.queueBytes+len(data) > c.queueLimit {
		c.stats.QueueDropped++
		return
	}
	select {
	case c.queue <- data:
		c.queueBytes += len(data)
	default:
		c.stats.QueueDropped++
	}
}

func (c *logCore) takeTokensLocked(now time.Time, size int, priority bool) bool {
	if now.After(c.lastRefill) {
		elapsed := now.Sub(c.lastRefill).Seconds()
		c.tokens += elapsed * c.ratePerSecond
		if c.tokens > c.burst {
			c.tokens = c.burst
		}
		c.reserveTokens += elapsed * c.reservePerSecond
		if c.reserveTokens > c.reserveBurst {
			c.reserveTokens = c.reserveBurst
		}
		c.lastRefill = now
	}
	amount := float64(size)
	if amount > c.tokens || (!priority && amount > c.tokens-c.reserveTokens) {
		return false
	}
	c.tokens -= amount
	if priority {
		c.reserveTokens -= amount
		if c.reserveTokens < 0 {
			c.reserveTokens = 0
		}
	}
	return true
}

func (c *logCore) captureDebug(now time.Time, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expireDebugLocked(now)
	if c.debugDeadline.IsZero() || !now.Before(c.debugDeadline) {
		return
	}
	if len(data) > c.debugLimit {
		data = data[len(data)-c.debugLimit:]
	}
	combined := append(c.debug, data...)
	if len(combined) > c.debugLimit {
		combined = combined[len(combined)-c.debugLimit:]
		if newline := strings.IndexByte(string(combined), '\n'); newline >= 0 {
			combined = combined[newline+1:]
		}
	}
	c.debug = append(c.debug[:0], combined...)
}

func (c *logCore) expireDebugLocked(now time.Time) {
	if !c.debugDeadline.IsZero() && !now.Before(c.debugDeadline) {
		c.debug = nil
		c.debugDeadline = time.Time{}
	}
}

func encodeRecord(now time.Time, level, component, event, message string, fields map[string]string, limit int) []byte {
	if !allowedEvent(event) {
		event = "event"
	}
	entry := struct {
		Time      time.Time         `json:"time"`
		Level     string            `json:"level"`
		Component string            `json:"component"`
		Event     string            `json:"event"`
		Message   string            `json:"message,omitempty"`
		Fields    map[string]string `json:"fields,omitempty"`
	}{Time: now, Level: level, Component: component, Event: event, Message: truncateUTF8(redact(message), limit)}
	if len(fields) > 0 {
		entry.Fields = fields
	}
	encoded, _ := json.Marshal(entry)
	encoded = append(encoded, '\n')
	return encoded
}

func safeFields(attrs []slog.Attr) (string, map[string]string) {
	component := "other"
	fields := make(map[string]string, 4)
	visited := 0
	var visit func(slog.Attr, int)
	visit = func(attr slog.Attr, depth int) {
		if visited >= maxHandlerAttrs {
			return
		}
		visited++
		attr.Value = attr.Value.Resolve()
		if attr.Value.Kind() == slog.KindGroup {
			if depth < 8 {
				for _, nested := range attr.Value.Group() {
					visit(nested, depth+1)
					if visited >= maxHandlerAttrs {
						break
					}
				}
			}
			return
		}
		key := strings.ToLower(attr.Key)
		value, ok := safeAttrString(attr.Value)
		if !ok {
			return
		}
		if key == "component" {
			component = normalizeComponent(value)
			return
		}
		switch key {
		case "event":
			if allowedEvent(value) {
				fields[key] = value
			}
		case "class":
			fields[key] = string(validReason(Reason(value)))
		case "state":
			if allowedState(value) {
				fields[key] = value
			}
		case "count", "attempt":
			fields[key] = numericOnly(value)
		case "duration", "retry_after", "elapsed", "suppressed":
			if len(value) <= 128 {
				fields[key] = truncateUTF8(redact(value), 32)
			} else {
				fields[key] = "omitted"
			}
		}
	}
	for _, attr := range attrs {
		visit(attr, 0)
		if visited >= maxHandlerAttrs {
			break
		}
	}
	return component, fields
}

func safeAttrString(value slog.Value) (string, bool) {
	switch value.Kind() {
	case slog.KindString:
		return value.String(), true
	case slog.KindBool, slog.KindInt64, slog.KindUint64, slog.KindFloat64, slog.KindDuration, slog.KindTime:
		return value.String(), true
	default:
		return "", false
	}
}

func normalizeComponent(value string) string {
	for _, name := range componentNames[:len(componentNames)-1] {
		if value == name {
			return name
		}
	}
	return "other"
}

func componentIndex(value string) int {
	for index, name := range componentNames {
		if name == value {
			return index
		}
	}
	return len(componentNames) - 1
}

func normalizeLevel(level slog.Level) (string, int) {
	if level >= slog.LevelError {
		return "error", 3
	}
	if level >= slog.LevelWarn {
		return "warn", 2
	}
	if level >= slog.LevelInfo {
		return "info", 1
	}
	return "debug", 0
}

func allowedEvent(value string) bool {
	switch value {
	case "event", "transition", "failure", "recovered", "failure_summary", "startup", "shutdown", "progress":
		return true
	default:
		return false
	}
}

func allowedState(value string) bool {
	switch value {
	case "starting", "recovering", "syncing", "idle", "waiting", "blocked", "ready", "degraded", "stopped":
		return true
	default:
		return false
	}
}

func numericOnly(value string) string {
	if value == "" {
		return "0"
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return "0"
		}
	}
	return truncateUTF8(value, 20)
}

func redact(value string) string {
	value = secretAssignment.ReplaceAllString(value, "$1\"[REDACTED]\"")
	return urlPattern.ReplaceAllStringFunc(value, func(raw string) string {
		parsed, err := url.Parse(raw)
		if err != nil {
			return "[REDACTED_URL]"
		}
		parsed.User = nil
		parsed.RawQuery = ""
		parsed.ForceQuery = false
		parsed.Fragment = ""
		return parsed.String()
	})
}

func safeMessage(value string, maxBytes int) string {
	if len(value) > maxInputMessageBytes {
		return "[message omitted: input too large]"
	}
	return truncateUTF8(redact(value), maxBytes)
}

func truncateUTF8(value string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(value) <= maxBytes {
		return value
	}
	value = value[:maxBytes]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}

func decimal(value uint64) string {
	if value == 0 {
		return "0"
	}
	var buffer [20]byte
	index := len(buffer)
	for value > 0 {
		index--
		buffer[index] = byte('0' + value%10)
		value /= 10
	}
	return string(buffer[index:])
}
