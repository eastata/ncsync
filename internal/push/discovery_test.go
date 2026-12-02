package push

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"ncsync/internal/resource"
)

func TestDiscoverThrottleDoesNotUseNetworkIdleTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeOCS(t, w, "wss://push.example.test/socket")
	}))
	defer server.Close()
	plan, err := resource.Derive(resource.Requested{MemoryBudgetBytes: 256 << 20, NetworkBytesPerSecond: 100}, resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	admission := resource.NewAdmission(plan)
	if err := admission.WaitNetwork(context.Background(), 1<<20); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	_, err = Discover(context.Background(), DiscoveryOptions{
		BaseURL: server.URL, Timeout: 20 * time.Millisecond, Admission: admission,
	})
	if err != nil {
		t.Fatalf("rate-limited OCS discovery failed: %v", err)
	}
	if elapsed := time.Since(started); elapsed < time.Second {
		t.Fatalf("fixture did not exercise a throttle wait: %s", elapsed)
	}
}

func TestDiscoverUsesOCSRequestAndPreservesInstallPathAndEndpointQuery(t *testing.T) {
	var gotPath, gotUser, gotPassword, gotAccept, gotOCS string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUser, gotPassword, _ = r.BasicAuth()
		gotAccept = r.Header.Get("Accept")
		gotOCS = r.Header.Get("OCS-APIRequest")
		writeOCS(t, w, "wss://push.example.test/custom/socket?token=private&x=1")
	}))
	defer server.Close()

	endpoint, err := Discover(context.Background(), DiscoveryOptions{
		BaseURL: server.URL + "/nextcloud/", Username: "alice", Password: "secret",
	})
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}
	if gotPath != "/nextcloud/ocs/v2.php/cloud/capabilities" {
		t.Errorf("request path = %q", gotPath)
	}
	if gotUser != "alice" || gotPassword != "secret" || gotAccept != "application/json" || gotOCS != "true" {
		t.Errorf("unexpected OCS request: user=%q password=%q accept=%q OCS-APIRequest=%q", gotUser, gotPassword, gotAccept, gotOCS)
	}
	if endpoint.String() != "wss://push.example.test/custom/socket?token=private&x=1" {
		t.Errorf("endpoint = %q", endpoint)
	}
}

func TestDiscoverClassifiesResponses(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{name: "http auth", status: http.StatusUnauthorized, want: ErrAuthentication},
		{name: "http forbidden", status: http.StatusForbidden, want: ErrAuthentication},
		{name: "server error", status: http.StatusServiceUnavailable, want: ErrTransient},
		{name: "malformed json", status: http.StatusOK, body: "{", want: ErrMalformed},
		{name: "missing OCS metadata", status: http.StatusOK, body: `{"ocs":{"data":{}}}`, want: ErrMalformed},
		{name: "OCS HTTP-style auth", status: http.StatusOK, body: `{"ocs":{"meta":{"status":"failure","statuscode":401},"data":{}}}`, want: ErrAuthentication},
		{name: "OCS auth", status: http.StatusOK, body: `{"ocs":{"meta":{"status":"failure","statuscode":997},"data":{}}}`, want: ErrAuthentication},
		{name: "OCS failure", status: http.StatusOK, body: `{"ocs":{"meta":{"status":"failure","statuscode":500},"data":{}}}`, want: ErrTransient},
		{name: "missing capability", status: http.StatusOK, body: `{"ocs":{"meta":{"status":"ok","statuscode":200},"data":{"capabilities":{}}}}`, want: ErrUnavailable},
		{name: "missing endpoint", status: http.StatusOK, body: `{"ocs":{"meta":{"status":"ok","statuscode":200},"data":{"capabilities":{"notify_push":{"endpoints":{}}}}}}`, want: ErrUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()
			_, err := Discover(context.Background(), DiscoveryOptions{BaseURL: server.URL})
			if !errors.Is(err, tt.want) {
				t.Fatalf("Discover() error = %v, want errors.Is(_, %v)", err, tt.want)
			}
		})
	}
}

func TestDiscoverRejectsInvalidAndDowngradedEndpoints(t *testing.T) {
	tests := []struct {
		name     string
		baseURL  string
		endpoint string
	}{
		{name: "unsupported scheme", baseURL: "http://cloud.example.test", endpoint: "https://push.example.test/ws"},
		{name: "relative URL", baseURL: "http://cloud.example.test", endpoint: "/push/ws"},
		{name: "userinfo", baseURL: "http://cloud.example.test", endpoint: "wss://alice:secret@push.example.test/ws"},
		{name: "fragment", baseURL: "http://cloud.example.test", endpoint: "ws://push.example.test/ws#fragment"},
		{name: "invalid host", baseURL: "http://cloud.example.test", endpoint: "wss:///push/ws"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeOCS(t, w, tt.endpoint)
			}))
			defer server.Close()
			baseURL := tt.baseURL
			if strings.HasPrefix(baseURL, "http://cloud.example.test") {
				baseURL = server.URL
			}
			_, err := Discover(context.Background(), DiscoveryOptions{BaseURL: baseURL})
			if !errors.Is(err, ErrMalformed) {
				t.Fatalf("Discover() error = %v, want ErrMalformed", err)
			}
		})
	}
	source, _ := url.Parse("https://cloud.example.test")
	if _, err := validateEndpoint(source, "ws://push.example.test/ws"); err == nil {
		t.Fatal("validateEndpoint accepted an HTTPS-to-WS downgrade")
	}
}

func TestDiscoverDoesNotForwardCredentialsAcrossRedirect(t *testing.T) {
	var redirectedAuthorization string
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectedAuthorization = r.Header.Get("Authorization")
		writeOCS(t, w, "wss://push.example.test/ws")
	}))
	defer second.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, ok := r.BasicAuth(); !ok || user != "alice" || password != "secret" {
			t.Errorf("initial request BasicAuth = %q/%q/%t", user, password, ok)
		}
		http.Redirect(w, r, second.URL, http.StatusFound)
	}))
	defer first.Close()

	_, err := Discover(context.Background(), DiscoveryOptions{BaseURL: first.URL, Username: "alice", Password: "secret"})
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}
	if redirectedAuthorization != "" {
		t.Errorf("cross-origin redirect forwarded Authorization: %q", redirectedAuthorization)
	}
}

func TestDiscoverBoundsResponseAndRequestTime(t *testing.T) {
	t.Run("response size", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("x", 64)))
		}))
		defer server.Close()
		_, err := Discover(context.Background(), DiscoveryOptions{BaseURL: server.URL, MaxResponseBytes: 16})
		if !errors.Is(err, ErrMalformed) {
			t.Fatalf("Discover() error = %v, want ErrMalformed", err)
		}
	})

	t.Run("request timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(50 * time.Millisecond)
			writeOCS(t, w, "wss://push.example.test/ws")
		}))
		defer server.Close()
		_, err := Discover(context.Background(), DiscoveryOptions{BaseURL: server.URL, Timeout: time.Millisecond})
		if !errors.Is(err, ErrTransient) {
			t.Fatalf("Discover() error = %v, want ErrTransient", err)
		}
	})
}

func TestDiscoverPreservesLongRetryAfter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "900")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	_, err := Discover(context.Background(), DiscoveryOptions{BaseURL: server.URL})
	if !errors.Is(err, ErrTransient) {
		t.Fatalf("Discover() error = %v, want transient", err)
	}
	var retryAfter interface{ RetryAfter() time.Duration }
	if !errors.As(err, &retryAfter) {
		t.Fatalf("Discover() error %T does not expose Retry-After", err)
	}
	if got := retryAfter.RetryAfter(); got != 15*time.Minute {
		t.Fatalf("Retry-After = %s, want 15m", got)
	}
}

func TestDiscoverHonoursInsecureTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeOCS(t, w, "wss://push.example.test/ws")
	}))
	defer server.Close()
	if _, err := Discover(context.Background(), DiscoveryOptions{BaseURL: server.URL}); !errors.Is(err, ErrTransient) {
		t.Fatalf("secure discovery error = %v, want ErrTransient", err)
	}
	if _, err := Discover(context.Background(), DiscoveryOptions{BaseURL: server.URL, InsecureTLS: true, HTTPClient: &http.Client{}}); err != nil {
		t.Fatalf("insecure discovery error = %v", err)
	}
	if !NewWebSocketDialer(true).TLSClientConfig.InsecureSkipVerify {
		t.Fatal("WebSocket dialer did not enable explicitly requested insecure TLS")
	}
	if NewWebSocketDialer(false).TLSClientConfig.InsecureSkipVerify {
		t.Fatal("WebSocket dialer unexpectedly disabled TLS verification")
	}
}

func TestDiscoverErrorsDoNotExposeCredentialsOrEndpointQuery(t *testing.T) {
	secretEndpoint := "wss://push.example.test/ws?token=endpoint-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeOCS(t, w, secretEndpoint+"#invalid")
	}))
	defer server.Close()
	_, err := Discover(context.Background(), DiscoveryOptions{BaseURL: server.URL, Username: "user-secret", Password: "password-secret"})
	if err == nil {
		t.Fatal("Discover() unexpectedly succeeded")
	}
	for _, secret := range []string{"user-secret", "password-secret", "endpoint-secret"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error %q exposes %q", err, secret)
		}
	}
}

func writeOCS(t *testing.T, w http.ResponseWriter, endpoint string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	payload := map[string]any{
		"ocs": map[string]any{
			"meta": map[string]any{"status": "ok", "statuscode": 200},
			"data": map[string]any{"capabilities": map[string]any{
				"notify_push": map[string]any{"endpoints": map[string]any{"websocket": endpoint}},
			}},
		},
	}
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(b); err != nil {
		t.Errorf("write OCS response: %v", err)
	}
}

func TestSameOriginUsesEffectivePorts(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{a: "https://cloud.example.test", b: "https://CLOUD.example.test:443/path", want: true},
		{a: "http://cloud.example.test", b: "https://cloud.example.test", want: false},
		{a: "https://cloud.example.test", b: "https://cloud.example.test:444", want: false},
	} {
		a, _ := url.Parse(tt.a)
		b, _ := url.Parse(tt.b)
		if got := sameOrigin(a, b); got != tt.want {
			t.Errorf("sameOrigin(%q, %q) = %t, want %t", tt.a, tt.b, got, tt.want)
		}
	}
}
