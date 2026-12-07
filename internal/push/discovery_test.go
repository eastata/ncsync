package push

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDiscoverUsesOCSAuthAndReturnsValidatedEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/nc/ocs/v2.php/cloud/capabilities" {
			t.Errorf("request = %s %s", r.Method, r.URL.String())
		}
		user, password, ok := r.BasicAuth()
		if !ok || user != "fixture-user" || password != "fixture-password" {
			t.Errorf("unexpected Basic Auth credentials")
		}
		if r.Header.Get("OCS-APIRequest") != "true" || r.Header.Get("Accept") != "application/json" {
			t.Errorf("missing OCS request headers: %v", r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"ocs":{"meta":{"status":"ok","statuscode":100},"data":{"capabilities":{"notify_push":{"endpoints":{"websocket":"ws://push.example.test/ws"}}}}}}`)
	}))
	defer server.Close()

	endpoint, err := Discover(context.Background(), DiscoveryOptions{
		BaseURL:    server.URL + "/nc/",
		Username:   "fixture-user",
		Password:   "fixture-password",
		HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if endpoint.String() != "ws://push.example.test/ws" {
		t.Fatalf("endpoint = %q", endpoint)
	}
}

func TestDiscoverClassifiesFailuresWithoutLeakingCredentialsOrBody(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{name: "authentication", status: http.StatusUnauthorized, body: "fixture-password leaked?", want: ErrAuthentication},
		{name: "transient status", status: http.StatusServiceUnavailable, body: "sensitive response", want: ErrTransient},
		{name: "malformed OCS", status: http.StatusOK, body: `{"ocs":{"meta":{"status":"ok","statuscode":100},"data":{"capabilities":{"notify_push":{"endpoints":{"websocket":"https://wrong.example.test"}}}}}}`, want: ErrMalformed},
		{name: "missing capability", status: http.StatusOK, body: `{"ocs":{"meta":{"status":"ok","statuscode":100},"data":{"capabilities":{}}}}`, want: ErrUnavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			_, err := Discover(context.Background(), DiscoveryOptions{
				BaseURL:    server.URL,
				Username:   "fixture-user",
				Password:   "fixture-password",
				HTTPClient: server.Client(),
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if strings.Contains(err.Error(), "fixture-password") || strings.Contains(err.Error(), tc.body) {
				t.Fatalf("error exposed secret or response content: %v", err)
			}
		})
	}
}

func TestDiscoverRejectsInsecureEndpointDowngrade(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"ocs":{"meta":{"status":"ok","statuscode":100},"data":{"capabilities":{"notify_push":{"endpoints":{"websocket":"ws://push.example.test/ws"}}}}}}`)
	}))
	defer server.Close()

	_, err := Discover(context.Background(), DiscoveryOptions{
		BaseURL:     server.URL,
		HTTPClient:  server.Client(),
		InsecureTLS: false,
	})
	// The injected client trusts this test server; endpoint validation remains
	// responsible for enforcing secure WebSocket transport for HTTPS origins.
	if !errors.Is(err, ErrMalformed) {
		t.Fatalf("error = %v, want malformed endpoint", err)
	}
}
