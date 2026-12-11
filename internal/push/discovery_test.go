package push

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ncsync/internal/resource"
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

func TestDiscoveryAdmissionBeforeTimeout(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = fmt.Fprint(w, `{"ocs":{"meta":{"status":"ok","statuscode":100},"data":{"capabilities":{"notify_push":{"endpoints":{"websocket":"ws://push.example.test/ws"}}}}}}`)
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
	timeout := 25 * time.Millisecond
	result := make(chan error, 1)
	go func() {
		endpoint, err := Discover(context.Background(), DiscoveryOptions{
			BaseURL:    server.URL,
			HTTPClient: server.Client(),
			Admission:  admission,
			Timeout:    timeout,
		})
		if err == nil && endpoint.String() != "ws://push.example.test/ws" {
			err = fmt.Errorf("unexpected endpoint %q", endpoint)
		}
		result <- err
	}()

	// Keep the actual control permit occupied past the configured request
	// timeout. No request timeout should run until admission succeeds.
	timer := time.NewTimer(2 * timeout)
	select {
	case err := <-result:
		timer.Stop()
		release()
		t.Fatalf("discovery finished while its request permit was held: %v", err)
	case <-timer.C:
	}
	release()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("discovery failed after delayed admission: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("discovery did not finish after permit release")
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("OCS requests = %d, want one request after permit release", got)
	}

	// A parent cancellation while queued must return without making an OCS
	// request, and the released request permit must remain reusable.
	release, err = admission.AcquireRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	result = make(chan error, 1)
	go func() {
		close(started)
		_, err := Discover(ctx, DiscoveryOptions{
			BaseURL:    server.URL,
			HTTPClient: server.Client(),
			Admission:  admission,
			Timeout:    timeout,
		})
		result <- err
	}()
	<-started
	waitTimer := time.NewTimer(timeout)
	select {
	case err := <-result:
		waitTimer.Stop()
		release()
		t.Fatalf("discovery returned before parent cancellation with permit held: %v", err)
	case <-waitTimer.C:
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("parent cancellation error = %v, want canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("discovery did not promptly cancel while waiting for admission")
	}
	release()
	if got := requests.Load(); got != 1 {
		t.Fatalf("parent cancellation made an OCS request: count = %d", got)
	}
	release, err = admission.AcquireRequest(context.Background())
	if err != nil {
		t.Fatalf("request permit was not reusable after cancellation: %v", err)
	}
	release()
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
