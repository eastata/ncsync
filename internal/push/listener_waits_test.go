package push

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ncsync/internal/diagnostics"
	"ncsync/internal/resource"

	"github.com/gorilla/websocket"
)

func TestPushConnectPermitDeadline(t *testing.T) {
	var requests atomic.Int32
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer closeFixtureWebSocket(t, conn)
		for _, want := range []string{"fixture-user", "fixture-password"} {
			messageType, message, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if messageType != websocket.TextMessage || string(message) != want {
				t.Errorf("authentication frame = (%d, %q), want %q", messageType, message, want)
				return
			}
		}
		if err := conn.WriteMessage(websocket.TextMessage, []byte("authenticated")); err != nil {
			t.Errorf("write authentication acknowledgement: %v", err)
		}
	}))
	defer server.Close()

	plan, err := resource.Derive(resource.Requested{HTTPRequestLimit: 1}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	admission := resource.NewAdmission(plan)
	release, err := admission.AcquireRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := url.Parse("ws" + strings.TrimPrefix(server.URL, "http"))
	if err != nil {
		t.Fatal(err)
	}
	listener := &Listener{options: (ListenerOptions{
		Admission:   admission,
		DialTimeout: 30 * time.Millisecond,
	}).withDefaults()}

	_, err = listener.connect(context.Background(), endpoint, "fixture-user", "fixture-password")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("connect error while permit held = %v, want deadline exceeded", err)
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("WebSocket dial began before admission: requests = %d", got)
	}

	release()
	conn, err := listener.connect(context.Background(), endpoint, "fixture-user", "fixture-password")
	if err != nil {
		t.Fatalf("connect did not reuse released request permit: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Errorf("close connected WebSocket: %v", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("WebSocket requests after permit release = %d, want 1", got)
	}
	release, err = admission.AcquireRequest(context.Background())
	if err != nil {
		t.Fatalf("request permit was not reusable after connect: %v", err)
	}
	release()
}

func TestPushAdmissionTimeoutProductionLogging(t *testing.T) {
	const (
		username = "fixture-user"
		password = "fixture-password"
	)
	plan, err := resource.Derive(resource.Requested{HTTPRequestLimit: 1}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Requests != 1 || !plan.PushEnabled {
		t.Fatalf("plan must enable push with one shared request permit: %+v", plan)
	}
	admission := resource.NewAdmission(plan)
	releaseHeld, err := admission.AcquireRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var releaseOnce sync.Once
	releasePermit := func() { releaseOnce.Do(releaseHeld) }

	discoveryAdmission := resource.NewAdmission(plan)
	var websocketRequests atomic.Int32
	ws := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		websocketRequests.Add(1)
	}))
	defer ws.Close()
	websocketEndpoint := "ws" + strings.TrimPrefix(ws.URL, "http")
	ocs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"ocs":{"meta":{"status":"ok","statuscode":100},"data":{"capabilities":{"notify_push":{"endpoints":{"websocket":%q}}}}}}`, websocketEndpoint)
	}))
	defer ocs.Close()

	writer := &pushWarningSignalWriter{warning: make(chan struct{})}
	logger, handler := diagnostics.NewLogger(writer, diagnostics.LogOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	listener := Start(ctx, ListenerOptions{
		Discovery: DiscoveryOptions{
			BaseURL:    ocs.URL,
			Username:   username,
			Password:   password,
			HTTPClient: ocs.Client(),
			Admission:  discoveryAdmission,
		},
		Admission:    admission,
		Logger:       logger,
		DialTimeout:  30 * time.Millisecond,
		ReconnectMin: time.Millisecond,
		ReconnectMax: time.Millisecond,
		Jitter:       func(delay time.Duration) time.Duration { return delay },
	})

	var stopOnce sync.Once
	stopListener := func() {
		stopOnce.Do(func() {
			cancel()
			select {
			case <-listener.Done():
			case <-time.After(time.Second):
				t.Error("listener did not join after cancellation")
			}
		})
	}
	var closeHandlerOnce sync.Once
	closeHandler := func() {
		closeHandlerOnce.Do(func() {
			closeCtx, closeCancel := context.WithTimeout(context.Background(), time.Second)
			defer closeCancel()
			if err := handler.Close(closeCtx); err != nil {
				t.Errorf("close diagnostics handler: %v", err)
			}
		})
	}
	t.Cleanup(func() {
		stopListener()
		releasePermit()
		closeHandler()
	})

	select {
	case err := <-listener.InitialResult():
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("initial listener result = %v, want admission deadline exceeded", err)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial admission result")
	}
	select {
	case <-writer.warning:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for production push connection-ended warning")
	}

	stopListener()
	releasePermit()
	reusedPermit, err := admission.AcquireRequest(context.Background())
	if err != nil {
		t.Fatalf("request permit was not reusable after listener cancellation: %v", err)
	}
	reusedPermit()
	if got := websocketRequests.Load(); got != 0 {
		t.Fatalf("WebSocket requests while request permit was held = %d, want zero", got)
	}
	closeHandler()

	output := writer.Bytes()
	records := decodeListenerLogs(t, output)
	failures := 0
	for _, record := range records {
		if record["component"] != "push" {
			t.Errorf("record component = %v, want push: %#v", record["component"], record)
		}
		fields, _ := record["fields"].(map[string]any)
		if record["event"] == "startup" || record["event"] == "recovered" {
			t.Errorf("unexpected startup or recovery record for an admission timeout: %#v", record)
		}
		if record["event"] != "failure" {
			continue
		}
		failures++
		if record["message"] != "push connection ended" {
			t.Errorf("failure message = %v, want push connection ended: %#v", record["message"], record)
		}
		if fields["class"] != "timeout" {
			t.Errorf("failure class = %v, want timeout: %#v", fields["class"], record)
		}
		if fields["retry_after"] != "1ms" {
			t.Errorf("retry_after = %v, want deterministic 1ms: %#v", fields["retry_after"], record)
		}
		if fields["class"] == "canceled" || fields["class"] == "authentication" {
			t.Errorf("admission timeout was misclassified: %#v", record)
		}
	}
	if failures != 1 {
		t.Errorf("connection-ended failure records = %d, want exactly one: %#v", failures, records)
	}
	for _, secret := range []string{username, password, websocketEndpoint, ws.URL, ocs.URL} {
		if strings.Contains(string(output), secret) {
			t.Errorf("push logs leaked %q: %s", secret, output)
		}
	}
}

type pushWarningSignalWriter struct {
	mu      sync.Mutex
	output  bytes.Buffer
	warning chan struct{}
	once    sync.Once
}

func (w *pushWarningSignalWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.output.Write(p)
	if bytes.Contains(p, []byte(`"message":"push connection ended"`)) {
		w.once.Do(func() { close(w.warning) })
	}
	return n, err
}

func (w *pushWarningSignalWriter) Bytes() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]byte(nil), w.output.Bytes()...)
}

func TestPushBandwidthParentContext(t *testing.T) {
	for _, scenario := range []string{"credentials", "authentication acknowledgement", "established message"} {
		t.Run(scenario, func(t *testing.T) {
			runPushBandwidthWait(t, scenario)
		})
	}
}

func runPushBandwidthWait(t *testing.T, scenario string) {
	t.Helper()

	const (
		username        = "u"
		rateBurst       = int64(1 << 20)
		socketTimeout   = 40 * time.Millisecond
		acknowledgement = "authenticated"
	)
	password := "fixture-password"
	if scenario == "credentials" {
		// A large but bounded Basic Auth header leaves the password frame's
		// application-byte wait pending long enough to cross socket timers.
		password = strings.Repeat("p", 256<<10)
	}

	body := `{"ocs":{"meta":{"status":"ok","statuscode":100},"data":{"capabilities":{"notify_push":{"endpoints":{"websocket":"PLACEHOLDER"}}}}}}`
	var websocketURL string
	ocsBody := func() string { return strings.Replace(body, "PLACEHOLDER", websocketURL, 1) }

	plan, err := resource.Derive(resource.Requested{NetworkBytesPerSecond: 1}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	admission := resource.NewAdmission(plan)
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, nil))
	ctx, cancel := context.WithCancel(context.Background())

	var messageGate chan struct{}
	if scenario == "established message" {
		messageGate = make(chan struct{})
	}
	upgradeReached := make(chan struct{})
	acknowledgementSent := make(chan struct{})
	notifySent := make(chan struct{})
	fixtureErr := make(chan error, 1)
	upgrader := websocket.Upgrader{}
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		drain := func(consumed, leave int64) error {
			n := rateBurst - int64(len(ocsBody())) - consumed - leave
			if n <= 0 {
				return fmt.Errorf("invalid token drain amount %d", n)
			}
			drainCtx, drainCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer drainCancel()
			return admission.WaitNetwork(drainCtx, n)
		}
		if scenario == "credentials" {
			if err := drain(0, 1); err != nil {
				fixtureErr <- fmt.Errorf("drain before credentials: %w", err)
				return
			}
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			fixtureErr <- fmt.Errorf("upgrade WebSocket: %w", err)
			return
		}
		defer closeFixtureWebSocket(t, conn)
		close(upgradeReached)
		for _, want := range []string{username, password} {
			messageType, message, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if messageType != websocket.TextMessage || string(message) != want {
				fixtureErr <- fmt.Errorf("authentication frame was unexpected")
				return
			}
		}
		switch scenario {
		case "credentials":
			// The listener is blocked before its first protocol write.
			_, _, err := conn.ReadMessage()
			if err != nil {
				return
			}
		case "authentication acknowledgement":
			if err := drain(int64(len(username)+len(password)), 0); err != nil {
				fixtureErr <- fmt.Errorf("drain before acknowledgement: %w", err)
				return
			}
			if err := conn.WriteMessage(websocket.TextMessage, []byte(acknowledgement)); err != nil {
				return
			}
			close(acknowledgementSent)
			_, _, _ = conn.ReadMessage()
		case "established message":
			leave := int64(len(acknowledgement))
			if err := drain(int64(len(username)+len(password)), leave); err != nil {
				fixtureErr <- fmt.Errorf("drain before acknowledgement: %w", err)
				return
			}
			if err := conn.WriteMessage(websocket.TextMessage, []byte(acknowledgement)); err != nil {
				return
			}
			close(acknowledgementSent)
			<-messageGate
			if err := conn.WriteMessage(websocket.TextMessage, []byte("notify_file")); err != nil {
				return
			}
			close(notifySent)
			_, _, _ = conn.ReadMessage()
		}
	}))
	defer ws.Close()
	websocketURL = "ws" + strings.TrimPrefix(ws.URL, "http")

	ocs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, ocsBody())
	}))
	defer ocs.Close()

	listener := Start(ctx, ListenerOptions{
		Discovery: DiscoveryOptions{
			BaseURL:    ocs.URL,
			Username:   username,
			Password:   password,
			HTTPClient: ocs.Client(),
		},
		Admission:             admission,
		Logger:                logger,
		AuthenticationTimeout: socketTimeout,
		LivenessTimeout:       socketTimeout,
		ReconnectMin:          time.Second,
		ReconnectMax:          time.Second,
		Jitter:                func(delay time.Duration) time.Duration { return delay },
	})
	defer func() {
		cancel()
		select {
		case <-listener.Done():
		case <-time.After(time.Second):
			t.Errorf("listener did not join after cancellation")
		}
	}()

	waitSignal := func(label string, signal <-chan struct{}) {
		t.Helper()
		select {
		case <-signal:
		case err := <-fixtureErr:
			t.Fatalf("%s: %v", label, err)
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for %s", label)
		}
	}

	waitSignal("WebSocket connection", upgradeReached)
	switch scenario {
	case "credentials":
		ensureNoResultBeyondSocketTimer(t, listener, 2*socketTimeout)
	case "authentication acknowledgement":
		waitSignal("authentication acknowledgement", acknowledgementSent)
		ensureNoResultBeyondSocketTimer(t, listener, 2*socketTimeout)
	case "established message":
		waitSignal("authentication acknowledgement", acknowledgementSent)
		waitListenerReady(t, listener, true)
		select {
		case <-listener.Hints():
			// The authentication hint is queued when the connection becomes ready.
		case <-listener.Done():
			t.Fatal("listener stopped before its initial authentication hint")
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for the initial authentication hint")
		}
		close(messageGate)
		waitSignal("notify_file frame", notifySent)
		timer := time.NewTimer(2 * socketTimeout)
		select {
		case <-listener.Hints():
			timer.Stop()
			t.Fatal("notify_file was processed before bandwidth tokens were available")
		case <-listener.Done():
			timer.Stop()
			t.Fatal("listener stopped during an intentional message bandwidth wait")
		case <-timer.C:
		}
		if !listener.Ready() {
			t.Fatal("listener lost readiness during an intentional bandwidth wait")
		}
	}

	cancel()
	select {
	case <-listener.Done():
	case <-time.After(time.Second):
		t.Fatal("listener did not promptly cancel and join")
	}
	release, err := admission.AcquireRequest(context.Background())
	if err != nil {
		t.Fatalf("request permit was not reusable after cancellation: %v", err)
	}
	release()
	if strings.Contains(output.String(), "level=WARN") || strings.Contains(output.String(), "push connection ended") {
		t.Fatalf("intentional bandwidth wait emitted a network-failure warning: %s", output.String())
	}
}

func ensureNoResultBeyondSocketTimer(t *testing.T, listener *Listener, duration time.Duration) {
	t.Helper()
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case err := <-listener.InitialResult():
		t.Fatalf("listener completed while bandwidth-limited: %v", err)
	case <-listener.Done():
		t.Fatal("listener stopped during an intentional bandwidth wait")
	case <-timer.C:
	}
}
