package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ncsync/internal/diagnostics"

	"github.com/gorilla/websocket"
)

func TestPushProductionLoggingCycles(t *testing.T) {
	var output bytes.Buffer
	logger, handler := diagnostics.NewLogger(&output, diagnostics.LogOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), time.Second)
		defer closeCancel()
		if err := handler.Close(closeCtx); err != nil {
			t.Errorf("close diagnostics handler: %v", err)
		}
	}()

	var websocketURL atomic.Value
	ocs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"ocs":{"meta":{"status":"ok","statuscode":100},"data":{"capabilities":{"notify_push":{"endpoints":{"websocket":%q}}}}}}`, websocketURL.Load().(string))
	}))
	defer ocs.Close()

	const connectionCount = 3
	release := make([]chan struct{}, connectionCount+1)
	authorize := make([]chan struct{}, connectionCount+1)
	for i := range release {
		release[i] = make(chan struct{})
		authorize[i] = make(chan struct{})
	}
	authenticated := make(chan int, connectionCount)
	var connections atomic.Int32
	upgrader := websocket.Upgrader{}
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer closeFixtureWebSocket(t, conn)
		id := int(connections.Add(1))
		for _, want := range []string{"fixture-user", "fixture-password"} {
			messageType, message, readErr := conn.ReadMessage()
			if readErr != nil {
				return
			}
			if messageType != websocket.TextMessage || string(message) != want {
				t.Errorf("authentication frame %d on connection %d was unexpected", messageType, id)
				return
			}
		}
		if id > 1 {
			<-authorize[id]
		}
		if err := conn.WriteMessage(websocket.TextMessage, []byte("authenticated")); err != nil {
			return
		}
		authenticated <- id
		if id <= connectionCount {
			<-release[id]
			closeFixtureWebSocket(t, conn)
			return
		}
	}))
	defer ws.Close()
	websocketURL.Store("ws" + strings.TrimPrefix(ws.URL, "http") + "/")

	listener := Start(ctx, ListenerOptions{
		Discovery: DiscoveryOptions{
			BaseURL:    ocs.URL,
			Username:   "fixture-user",
			Password:   "fixture-password",
			HTTPClient: ocs.Client(),
		},
		Logger:           logger,
		ReconnectMin:     time.Millisecond,
		ReconnectMax:     time.Millisecond,
		Jitter:           func(delay time.Duration) time.Duration { return delay },
		StableConnection: time.Hour,
	})
	defer func() {
		cancel()
		select {
		case <-listener.Done():
		case <-time.After(time.Second):
			t.Error("listener did not stop")
		}
		for i := 1; i < len(release); i++ {
			select {
			case <-release[i]:
			default:
				close(release[i])
			}
			releaseGate(authorize[i])
		}
	}()

	for id := 1; id <= connectionCount; id++ {
		select {
		case got := <-authenticated:
			if got != id {
				t.Fatalf("authenticated connection = %d, want %d", got, id)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for authentication cycle %d", id)
		}
		waitListenerReady(t, listener, true)
		if id < connectionCount {
			close(release[id])
			waitListenerReady(t, listener, false)
			releaseGate(authorize[id+1])
		}
	}
	cancel()
	select {
	case <-listener.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("listener did not stop")
	}

	closeCtx, closeCancel := context.WithTimeout(context.Background(), time.Second)
	if err := handler.Close(closeCtx); err != nil {
		closeCancel()
		t.Fatalf("close diagnostics handler: %v", err)
	}
	closeCancel()

	records := decodeListenerLogs(t, output.Bytes())
	startups, warnings, recovered, reconnects := 0, 0, 0, 0
	for _, record := range records {
		if record["component"] != "push" {
			t.Errorf("record component = %v, want push: %#v", record["component"], record)
		}
		fields, _ := record["fields"].(map[string]any)
		switch record["event"] {
		case "startup":
			startups++
			if record["message"] != "push listener authenticated" {
				t.Errorf("startup was not observable: %#v", record)
			}
		case "failure":
			if record["message"] == "push connection ended" {
				warnings++
				if fields["class"] != "transient" {
					t.Errorf("disconnect class = %v, want transient", fields["class"])
				}
				if fields["retry_after"] != "1ms" {
					t.Errorf("disconnect retry_after = %v, want selected 1ms", fields["retry_after"])
				}
			}
		case "recovered":
			recovered++
			if record["message"] != "dependency recovered" {
				t.Errorf("recovery was not emitted by diagnostics handler: %#v", record)
			}
		case "transition":
			reconnects++
			if record["message"] != "reconnecting push listener" {
				t.Errorf("unexpected push transition: %#v", record)
			}
			if fields["retry_after"] != "1ms" {
				t.Errorf("reconnect retry_after = %v, want selected 1ms", fields["retry_after"])
			}
		default:
			t.Errorf("unexpected push event: %#v", record)
		}
	}
	if startups != 1 || warnings != 2 || recovered != 2 || reconnects != 2 {
		t.Fatalf("startup=%d disconnect warnings=%d recovered=%d reconnects=%d; records=%#v", startups, warnings, recovered, reconnects, records)
	}
	for _, secret := range []string{"fixture-user", "fixture-password", ws.URL, "127.0.0.1"} {
		if strings.Contains(output.String(), secret) {
			t.Errorf("push logs leaked %q: %s", secret, output.String())
		}
	}
	t.Run("discovery_and_failed_authentication_do_not_recover", testPushDiscoveryAndFailedAuthenticationDoNotRecover)
}

func testPushDiscoveryAndFailedAuthenticationDoNotRecover(t *testing.T) {
	var output bytes.Buffer
	logger, handler := diagnostics.NewLogger(&output, diagnostics.LogOptions{})
	ctx, cancel := context.WithCancel(context.Background())

	var websocketURL atomic.Value
	var discoveries atomic.Int32
	nextDiscovery := make(chan struct{})
	ocs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch discoveries.Add(1) {
		case 1:
			_, _ = fmt.Fprint(w, `{"ocs":{"meta":{"status":"ok","statuscode":100},"data":{"capabilities":{}}}}`)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 3:
			_, _ = fmt.Fprintf(w, `{"ocs":{"meta":{"status":"ok","statuscode":100},"data":{"capabilities":{"notify_push":{"endpoints":{"websocket":%q}}}}}}`, websocketURL.Load().(string))
		case 4:
			close(nextDiscovery)
			<-r.Context().Done()
		default:
			t.Errorf("unexpected OCS discovery request %d", discoveries.Load())
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer ocs.Close()

	authFailed := make(chan struct{})
	upgrader := websocket.Upgrader{}
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer closeFixtureWebSocket(t, conn)
		for _, want := range []string{"fixture-user", "fixture-password"} {
			messageType, message, readErr := conn.ReadMessage()
			if readErr != nil {
				return
			}
			if messageType != websocket.TextMessage || string(message) != want {
				t.Errorf("unexpected WebSocket authentication frame")
				return
			}
		}
		if err := conn.WriteMessage(websocket.TextMessage, []byte("authentication rejected")); err != nil {
			return
		}
		close(authFailed)
	}))
	defer ws.Close()
	websocketURL.Store("ws" + strings.TrimPrefix(ws.URL, "http") + "/")

	listener := Start(ctx, ListenerOptions{
		Discovery: DiscoveryOptions{
			BaseURL:    ocs.URL,
			Username:   "fixture-user",
			Password:   "fixture-password",
			HTTPClient: ocs.Client(),
		},
		Logger:           logger,
		UnavailableRetry: time.Millisecond,
		ReconnectMin:     time.Millisecond,
		ReconnectMax:     time.Millisecond,
		Jitter:           func(delay time.Duration) time.Duration { return delay },
	})
	defer func() {
		cancel()
		select {
		case <-listener.Done():
		case <-time.After(time.Second):
			t.Error("listener did not stop")
		}
		closeCtx, closeCancel := context.WithTimeout(context.Background(), time.Second)
		defer closeCancel()
		if err := handler.Close(closeCtx); err != nil {
			t.Errorf("close diagnostics handler: %v", err)
		}
	}()

	for label, signal := range map[string]<-chan struct{}{
		"failed authentication":  authFailed,
		"next discovery request": nextDiscovery,
	} {
		select {
		case <-signal:
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for %s", label)
		}
	}
	cancel()
	select {
	case <-listener.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("listener did not stop after failed authentication")
	}
	closeCtx, closeCancel := context.WithTimeout(context.Background(), time.Second)
	if err := handler.Close(closeCtx); err != nil {
		closeCancel()
		t.Fatalf("close diagnostics handler: %v", err)
	}
	closeCancel()

	records := decodeListenerLogs(t, output.Bytes())
	foundUnavailable, foundDiscoveryFailure, foundReconnect := false, false, false
	for _, record := range records {
		if record["component"] != "push" {
			t.Errorf("record component = %v, want push: %#v", record["component"], record)
		}
		fields, _ := record["fields"].(map[string]any)
		switch record["message"] {
		case "push capability unavailable; retrying discovery":
			foundUnavailable = true
			assertPushRetryRecord(t, record, fields, "transition", "unavailable")
		case "push discovery failed":
			foundDiscoveryFailure = true
			assertPushRetryRecord(t, record, fields, "failure", "transient")
		case "push connection ended":
			assertPushRetryRecord(t, record, fields, "failure", "authentication")
		case "reconnecting push listener":
			foundReconnect = true
			assertPushRetryRecord(t, record, fields, "transition", "")
		case "push listener authenticated", "dependency recovered":
			t.Errorf("discovery or failed authentication emitted a healthy event: %#v", record)
		default:
			t.Errorf("unexpected push record: %#v", record)
		}
	}
	if !foundUnavailable || !foundDiscoveryFailure || !foundReconnect {
		t.Fatalf("missing expected push lifecycle records unavailable=%v discoveryFailure=%v reconnect=%v records=%#v",
			foundUnavailable, foundDiscoveryFailure, foundReconnect, records)
	}
	for _, secret := range []string{"fixture-user", "fixture-password", ws.URL, "127.0.0.1"} {
		if strings.Contains(output.String(), secret) {
			t.Errorf("push logs leaked %q: %s", secret, output.String())
		}
	}
}

func assertPushRetryRecord(t *testing.T, record, fields map[string]any, event, class string) {
	t.Helper()
	if record["event"] != event {
		t.Errorf("%s event = %v, want %s: %#v", record["message"], record["event"], event, record)
	}
	if class != "" && fields["class"] != class {
		t.Errorf("%s class = %v, want %s: %#v", record["message"], fields["class"], class, record)
	}
	if fields["retry_after"] != "1ms" {
		t.Errorf("%s retry_after = %v, want selected 1ms: %#v", record["message"], fields["retry_after"], record)
	}
}

func closeFixtureWebSocket(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	if err := conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Errorf("close WebSocket fixture connection: %v", err)
	}
}

func TestPushDeadlineClassification(t *testing.T) {
	wrappedDeadline := fmt.Errorf("request: %w", context.DeadlineExceeded)
	joinedDeadline := errors.Join(ErrTransient, fmt.Errorf("socket: %w", context.DeadlineExceeded))
	for _, err := range []error{wrappedDeadline, joinedDeadline} {
		if got := listenerErrorClass(err); got != "timeout" {
			t.Errorf("listenerErrorClass(%v) = %q, want timeout", err, got)
		}
		if got := discoveryErrorClass(err); got != "timeout" {
			t.Errorf("discoveryErrorClass(%v) = %q, want timeout", err, got)
		}
	}
}

func waitListenerReady(t *testing.T, listener *Listener, want bool) {
	t.Helper()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		if listener.Ready() == want {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("listener Ready() = %v, want %v", listener.Ready(), want)
		case <-ticker.C:
		}
	}
}

func releaseGate(gate chan struct{}) {
	select {
	case <-gate:
	default:
		close(gate)
	}
}

func decodeListenerLogs(t *testing.T, output []byte) []map[string]any {
	t.Helper()
	var records []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(output), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatalf("decode push log record: %v", err)
		}
		records = append(records, record)
	}
	return records
}
