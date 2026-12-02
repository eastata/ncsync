package push

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ncsync/internal/resource"

	"github.com/gorilla/websocket"
)

func TestOneSocketAdmissionDisablesOptionalPush(t *testing.T) {
	plan, err := resource.Derive(resource.Requested{MemoryBudgetBytes: 256 << 20, TCPConnectionLimit: 1}, resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	listener := Start(context.Background(), ListenerOptions{
		Discovery: DiscoveryOptions{BaseURL: "https://cloud.example.test"},
		Admission: resource.NewAdmission(plan),
	})
	select {
	case <-listener.Done():
	case <-time.After(time.Second):
		t.Fatal("push listener did not disable promptly with one socket")
	}
	if err := <-listener.InitialResult(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("disabled listener initial result = %v", err)
	}
	if _, ok := <-listener.StatusChanges(); ok {
		t.Fatal("disabled listener left status stream open")
	}
}

func TestListenerAuthenticatesReportsHintsAndAnswersPing(t *testing.T) {
	type authFrames struct{ username, password string }
	frames := make(chan authFrames, 1)
	connections := make(chan *websocket.Conn, 1)
	pongs := make(chan string, 1)
	upgrader := websocket.Upgrader{}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ocs/v2.php/cloud/capabilities" {
			writeOCSAt(w, "ws"+strings.TrimPrefix(server.URL, "http")+"/socket")
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_, username, err := conn.ReadMessage()
		if err != nil {
			_ = conn.Close()
			return
		}
		_, password, err := conn.ReadMessage()
		if err != nil {
			_ = conn.Close()
			return
		}
		frames <- authFrames{username: string(username), password: string(password)}
		if err := conn.WriteMessage(websocket.TextMessage, []byte("authenticated")); err != nil {
			_ = conn.Close()
			return
		}
		conn.SetPongHandler(func(data string) error {
			select {
			case pongs <- data:
			default:
			}
			return nil
		})
		connections <- conn
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	listener := Start(ctx, ListenerOptions{
		Discovery:    DiscoveryOptions{BaseURL: server.URL, Username: "alice", Password: "app-secret"},
		ReconnectMin: 10 * time.Millisecond, ReconnectMax: 20 * time.Millisecond,
		StableConnection: time.Second, Jitter: func(d time.Duration) time.Duration { return d },
	})
	defer cancel()

	waitFor(t, time.Second, listener.Ready)
	select {
	case err := <-listener.InitialResult():
		if err != nil {
			t.Fatalf("initial listener result = %v, want success", err)
		}
	case <-time.After(time.Second):
		t.Fatal("listener did not report its initial result")
	}
	select {
	case frame := <-frames:
		if frame.username != "alice" || frame.password != "app-secret" {
			t.Fatalf("authentication frames = %#v", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("listener did not send authentication frames")
	}
	select {
	case ready := <-listener.StatusChanges():
		if !ready {
			t.Fatal("first status transition = false, want ready")
		}
	case <-time.After(time.Second):
		t.Fatal("listener did not publish readiness")
	}
	select {
	case <-listener.Hints(): // successful authentication catch-up
	case <-time.After(time.Second):
		t.Fatal("missing authentication catch-up hint")
	}

	var conn *websocket.Conn
	select {
	case conn = <-connections:
	case <-time.After(time.Second):
		t.Fatal("server did not finish authentication")
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("notify_activity")); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("notify_file")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-listener.Hints():
	case <-time.After(time.Second):
		t.Fatal("notify_file did not enqueue a hint")
	}
	select {
	case <-listener.Hints():
		t.Fatal("unrelated event enqueued a hint")
	default:
	}
	if err := conn.WriteControl(websocket.PingMessage, []byte("heartbeat"), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	select {
	case payload := <-pongs:
		if payload != "heartbeat" {
			t.Fatalf("pong payload = %q, want heartbeat", payload)
		}
	case <-time.After(time.Second):
		t.Fatal("listener did not answer server ping")
	}

	cancel()
	select {
	case <-listener.Done():
	case <-time.After(time.Second):
		t.Fatal("listener did not stop after cancellation")
	}
	if listener.Ready() {
		t.Fatal("listener remained ready after cancellation")
	}
}

func TestListenerRejectsUnexpectedAuthenticationFrameWithoutLoggingIt(t *testing.T) {
	const secretPayload = "server-secret-auth-error"
	var logs lockedBuffer
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ocs/v2.php/cloud/capabilities" {
			writeOCSAt(w, "ws://"+r.Host+"/socket")
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_, _, _ = conn.ReadMessage()
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteMessage(websocket.TextMessage, []byte(secretPayload))
		_ = conn.Close()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	listener := Start(ctx, ListenerOptions{
		Discovery: DiscoveryOptions{BaseURL: server.URL, Username: "alice", Password: "password"},
		Logger:    logger, ReconnectMin: 10 * time.Millisecond, ReconnectMax: 10 * time.Millisecond,
		Jitter: func(d time.Duration) time.Duration { return d },
	})
	select {
	case err := <-listener.InitialResult():
		if !errors.Is(err, ErrAuthentication) {
			t.Fatalf("initial listener result = %v, want ErrAuthentication", err)
		}
	case <-time.After(time.Second):
		t.Fatal("listener did not report rejected authentication")
	}
	waitFor(t, time.Second, func() bool { return strings.Contains(logs.String(), `class=authentication`) })
	if listener.Ready() {
		t.Fatal("listener became ready without exact authenticated acknowledgement")
	}
	if strings.Contains(logs.String(), secretPayload) {
		t.Fatal("listener log exposed arbitrary authentication response")
	}
	cancel()
	select {
	case <-listener.Done():
	case <-time.After(time.Second):
		t.Fatal("listener did not stop after cancellation")
	}
}

func TestListenerCancellationInterruptsAuthenticationRead(t *testing.T) {
	upgrader := websocket.Upgrader{}
	credentialsRead := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ocs/v2.php/cloud/capabilities" {
			writeOCSAt(w, "ws://"+r.Host+"/socket")
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_, _, _ = conn.ReadMessage()
		_, _, _ = conn.ReadMessage()
		credentialsRead <- struct{}{}
		// Deliberately withhold the acknowledgement until the client cancels.
		_, _, _ = conn.ReadMessage()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	listener := Start(ctx, ListenerOptions{
		Discovery:             DiscoveryOptions{BaseURL: server.URL, Username: "alice", Password: "password"},
		AuthenticationTimeout: 5 * time.Second,
		ReconnectMin:          time.Second,
	})
	select {
	case <-credentialsRead:
	case <-time.After(time.Second):
		t.Fatal("listener did not send authentication frames")
	}
	cancel()
	select {
	case <-listener.Done():
	case <-time.After(300 * time.Millisecond):
		t.Fatal("cancellation did not interrupt the authentication read")
	}
}

func TestListenerAuthenticationTimeoutRemainsUnavailable(t *testing.T) {
	var attempts atomic.Int32
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ocs/v2.php/cloud/capabilities" {
			writeOCSAt(w, "ws://"+r.Host+"/socket")
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_, _, _ = conn.ReadMessage()
		_, _, _ = conn.ReadMessage()
		attempts.Add(1)
		_, _, _ = conn.ReadMessage() // no authentication acknowledgement
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	listener := Start(ctx, ListenerOptions{
		Discovery:             DiscoveryOptions{BaseURL: server.URL, Username: "alice", Password: "password"},
		AuthenticationTimeout: 40 * time.Millisecond,
		ReconnectMin:          10 * time.Millisecond,
		ReconnectMax:          10 * time.Millisecond,
		Jitter:                func(d time.Duration) time.Duration { return d },
	})
	waitFor(t, time.Second, func() bool { return attempts.Load() >= 2 })
	if listener.Ready() {
		t.Fatal("listener became ready without an authentication acknowledgement")
	}
	cancel()
	select {
	case <-listener.Done():
	case <-time.After(time.Second):
		t.Fatal("listener did not stop after cancellation")
	}
}

func TestListenerReconnectsAfterLivenessTimeout(t *testing.T) {
	var authenticated atomic.Int32
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ocs/v2.php/cloud/capabilities" {
			writeOCSAt(w, "ws://"+r.Host+"/socket")
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_, _, _ = conn.ReadMessage()
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteMessage(websocket.TextMessage, []byte("authenticated"))
		authenticated.Add(1)
		_, _, _ = conn.ReadMessage()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	listener := Start(ctx, ListenerOptions{
		Discovery:        DiscoveryOptions{BaseURL: server.URL, Username: "alice", Password: "password"},
		LivenessTimeout:  60 * time.Millisecond,
		ReconnectMin:     10 * time.Millisecond,
		ReconnectMax:     10 * time.Millisecond,
		StableConnection: time.Second,
		Jitter:           func(d time.Duration) time.Duration { return d },
	})
	waitFor(t, time.Second, func() bool { return authenticated.Load() >= 2 })
	cancel()
	select {
	case <-listener.Done():
	case <-time.After(time.Second):
		t.Fatal("listener did not stop after cancellation")
	}
}

func TestListenerCancellationInterruptsReconnectBackoff(t *testing.T) {
	var discoveries atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		discoveries.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	listener := Start(ctx, ListenerOptions{
		Discovery:    DiscoveryOptions{BaseURL: server.URL},
		ReconnectMin: 5 * time.Second, ReconnectMax: 5 * time.Second,
		Jitter: func(d time.Duration) time.Duration { return d },
	})
	select {
	case err := <-listener.InitialResult():
		if !errors.Is(err, ErrTransient) {
			t.Fatalf("initial discovery error = %v, want ErrTransient", err)
		}
	case <-time.After(time.Second):
		t.Fatal("listener did not report its failed discovery")
	}
	cancel()
	select {
	case <-listener.Done():
	case <-time.After(300 * time.Millisecond):
		t.Fatal("cancellation did not interrupt reconnect backoff")
	}
	if got := discoveries.Load(); got != 1 {
		t.Fatalf("discovery attempts after cancellation = %d, want 1", got)
	}
}

func TestListenerUsesInsecureTLSForWebSocketWhenExplicitlyEnabled(t *testing.T) {
	upgrader := websocket.Upgrader{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ocs/v2.php/cloud/capabilities" {
			writeOCSAt(w, "wss://"+r.Host+"/socket")
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }() // Peer cancellation may already have closed the test socket.
		_, username, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_, password, err := conn.ReadMessage()
		if err != nil || string(username) != "alice" || string(password) != "password" {
			return
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte("authenticated"))
		_, _, _ = conn.ReadMessage()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	listener := Start(ctx, ListenerOptions{
		Discovery:    DiscoveryOptions{BaseURL: server.URL, Username: "alice", Password: "password", InsecureTLS: true},
		ReconnectMin: 10 * time.Millisecond,
	})
	select {
	case err := <-listener.InitialResult():
		if err != nil {
			t.Fatalf("TLS push setup failed with explicit insecure TLS: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("listener did not authenticate over the TLS WebSocket")
	}
	if !listener.Ready() {
		t.Fatal("TLS WebSocket did not become ready")
	}
	cancel()
	select {
	case <-listener.Done():
	case <-time.After(time.Second):
		t.Fatal("listener did not stop after cancellation")
	}
}

func TestListenerReconnectRediscoversEndpoint(t *testing.T) {
	var discoveries atomic.Int32
	secondEndpoint := make(chan struct{}, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ocs/v2.php/cloud/capabilities" {
			n := discoveries.Add(1)
			path := "/first"
			if n > 1 {
				path = "/second"
			}
			writeOCSAt(w, "ws://"+r.Host+path)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		if r.URL.Path == "/second" {
			select {
			case secondEndpoint <- struct{}{}:
			default:
			}
		}
		_, _, _ = conn.ReadMessage()
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteMessage(websocket.TextMessage, []byte("authenticated"))
		if r.URL.Path == "/first" {
			_ = conn.Close()
			return
		}
		_, _, _ = conn.ReadMessage()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	listener := Start(ctx, ListenerOptions{
		Discovery:    DiscoveryOptions{BaseURL: server.URL, Username: "alice", Password: "password"},
		ReconnectMin: 10 * time.Millisecond, ReconnectMax: 20 * time.Millisecond,
		StableConnection: time.Second, Jitter: func(d time.Duration) time.Duration { return d },
	})
	select {
	case <-secondEndpoint:
	case <-time.After(2 * time.Second):
		t.Fatal("recovery did not rediscover the changed endpoint")
	}
	cancel()
	select {
	case <-listener.Done():
	case <-time.After(time.Second):
		t.Fatal("listener did not stop after cancellation")
	}
}

func TestListenerRefreshesRotatedCredentialsOnReconnect(t *testing.T) {
	var password atomic.Value
	password.Store("revoked")
	oldCredential := make(chan struct{}, 1)
	newCredential := make(chan struct{}, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ocs/v2.php/cloud/capabilities" {
			writeOCSAt(w, "ws://"+r.Host+"/socket")
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, username, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_, supplied, err := conn.ReadMessage()
		if err != nil || string(username) != "alice" {
			return
		}
		if string(supplied) != "rotated" {
			select {
			case oldCredential <- struct{}{}:
			default:
			}
			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4401, "rejected"), time.Now().Add(time.Second))
			return
		}
		select {
		case newCredential <- struct{}{}:
		default:
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte("authenticated"))
		_, _, _ = conn.ReadMessage()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	listener := Start(ctx, ListenerOptions{
		Discovery: DiscoveryOptions{BaseURL: server.URL, Username: "alice", Password: "initial"},
		RefreshCredentials: func(context.Context) (string, string, error) {
			return "alice", password.Load().(string), nil
		},
		ReconnectMin: 10 * time.Millisecond, ReconnectMax: 20 * time.Millisecond,
		Jitter: func(delay time.Duration) time.Duration { return delay },
	})
	select {
	case <-oldCredential:
	case <-time.After(time.Second):
		t.Fatal("listener did not attempt authentication with its initial secret")
	}
	password.Store("rotated")
	select {
	case <-newCredential:
	case <-time.After(time.Second):
		t.Fatal("listener did not reload the rotated secret on reconnect")
	}
	waitFor(t, time.Second, listener.Ready)
	cancel()
	select {
	case <-listener.Done():
	case <-time.After(time.Second):
		t.Fatal("listener did not stop after cancellation")
	}
}

func writeOCSAt(w http.ResponseWriter, endpoint string) {
	w.Header().Set("Content-Type", "application/json")
	payload := map[string]any{
		"ocs": map[string]any{
			"meta": map[string]any{"status": "ok", "statuscode": 200},
			"data": map[string]any{
				"capabilities": map[string]any{
					"notify_push": map[string]any{
						"endpoints": map[string]any{"websocket": endpoint},
					},
				},
			},
		},
	}
	_ = json.NewEncoder(w).Encode(payload)
}

type lockedBuffer struct {
	mu    sync.Mutex
	value strings.Builder
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.value.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.value.String()
}

func waitFor(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition was not met before timeout")
}
