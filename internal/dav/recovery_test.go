package dav

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ncsync/internal/resource"
)

func validRootListing() string {
	return `<d:multistatus xmlns:d="DAV:"><d:response><d:href>/remote.php/dav/files/alice/</d:href>` +
		`<d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop>` +
		`<d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`
}

func TestDAVRequestReturnsRetryAfterWithoutNestedRetries(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	client, err := New(Options{BaseURL: server.URL, User: "alice", Password: "password"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.List(context.Background(), "", 1)
	if err == nil {
		t.Fatal("List unexpectedly succeeded")
	}
	var status *StatusError
	if !errors.As(err, &status) {
		t.Fatalf("error type = %T, want *StatusError", err)
	}
	if got := status.RetryAfter(); got != 2*time.Minute {
		t.Fatalf("Retry-After = %s, want 2m", got)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("request count = %d, want one controller-owned attempt", got)
	}
}

func TestDAVRequestPermitLivesUntilBodyClose(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("payload"))
	}))
	defer server.Close()
	plan, err := resource.Derive(resource.Requested{MemoryBudgetBytes: 256 << 20, HTTPRequestLimit: 1}, resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	admission := resource.NewAdmission(plan)
	client, err := New(Options{BaseURL: server.URL, User: "alice", Password: "password", Admission: admission})
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.OpenDownload(context.Background(), "file", DownloadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := admission.AcquireDataRequest(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("request slot released before body close: %v", err)
	}
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	release, err := admission.AcquireDataRequest(context.Background())
	if err != nil {
		t.Fatalf("request slot was not released on close: %v", err)
	}
	release()
}

func TestDAVAdmissionCountsHTTP2RequestsAcrossStreams(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	var active, maximum atomic.Int32
	var http2 atomic.Bool
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor == 2 {
			http2.Store(true)
		}
		current := active.Add(1)
		for old := maximum.Load(); current > old && !maximum.CompareAndSwap(old, current); old = maximum.Load() {
		}
		started <- struct{}{}
		<-release
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(validRootListing()))
		active.Add(-1)
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	plan, err := resource.Derive(resource.Requested{MemoryBudgetBytes: 256 << 20, HTTPRequestLimit: 1}, resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	client, err := New(Options{BaseURL: server.URL, User: "alice", Password: "password", InsecureTLS: true, Admission: resource.NewAdmission(plan)})
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, listErr := client.List(context.Background(), "", 1)
			results <- listErr
		}()
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first HTTP/2 request did not start")
	}
	secondStarted := false
	select {
	case <-started:
		secondStarted = true
	case <-time.After(40 * time.Millisecond):
	}
	close(release)
	for range 2 {
		if err := <-results; err != nil {
			t.Fatalf("HTTP/2 List failed: %v", err)
		}
	}
	if secondStarted {
		t.Fatal("second request bypassed the one-request admission ceiling")
	}
	if !http2.Load() || maximum.Load() != 1 {
		t.Fatalf("HTTP/2=%t maximum concurrent request streams=%d", http2.Load(), maximum.Load())
	}
}

func TestDAVThrottleWaitDoesNotTriggerPeerIdleTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("x"))
	}))
	defer server.Close()
	plan, err := resource.Derive(resource.Requested{MemoryBudgetBytes: 256 << 20, NetworkBytesPerSecond: 1}, resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	admission := resource.NewAdmission(plan)
	if err := admission.WaitNetwork(context.Background(), 1<<20); err != nil {
		t.Fatal(err)
	}
	client, err := New(Options{BaseURL: server.URL, User: "alice", Password: "password", IdleTimeout: 20 * time.Millisecond, Admission: admission})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := time.Now()
	response, err := client.OpenDownload(ctx, "file", DownloadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	data, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil || string(data) != "x" {
		t.Fatalf("throttled download = %q, read error=%v close error=%v", data, readErr, closeErr)
	}
	if elapsed := time.Since(started); elapsed < 500*time.Millisecond {
		t.Fatalf("fixture did not exercise a throttle wait: %s", elapsed)
	}
}

func TestDAVCredentialSourceRefreshesPerRequest(t *testing.T) {
	var password atomic.Value
	password.Store("revoked")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		user, got, ok := r.BasicAuth()
		want := password.Load().(string)
		if !ok || user != "alice" || got != want || want == "revoked" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(validRootListing()))
	}))
	defer server.Close()
	client, err := New(Options{
		BaseURL: server.URL,
		User:    "alice",
		PasswordSource: func(context.Context) (string, error) {
			return password.Load().(string), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.List(context.Background(), "", 1); !errors.Is(err, ErrAuth) {
		t.Fatalf("revoked credential error = %v, want ErrAuth", err)
	}
	password.Store("rotated")
	if _, err := client.List(context.Background(), "", 1); err != nil {
		t.Fatalf("rotated credential request failed: %v", err)
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("request count = %d, want one request per credential generation", got)
	}
}

func TestDAVAuthenticationDoesNotExposePasswordSourceError(t *testing.T) {
	secret := "do-not-disclose"
	client, err := New(Options{
		BaseURL: "https://example.invalid",
		User:    "alice",
		PasswordSource: func(context.Context) (string, error) {
			return "", errors.New("read failed: " + base64.StdEncoding.EncodeToString([]byte(secret)))
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.List(context.Background(), "", 1)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("password source error was absent or leaked: %v", err)
	}
}

func TestDAVTransportErrorOmitsURLCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	endpoint := server.URL
	server.Close()
	parsed, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	parsed.User = url.UserPassword("url-user-secret", "url-password-secret")
	client, err := New(Options{BaseURL: parsed.String(), User: "alice", Password: "app-password-secret"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.List(context.Background(), "", 1)
	if err == nil {
		t.Fatal("request to closed server unexpectedly succeeded")
	}
	var requestErr *RequestError
	if !errors.As(err, &requestErr) {
		t.Fatalf("transport error type = %T, want *RequestError", err)
	}
	for _, secret := range []string{"url-user-secret", "url-password-secret", "app-password-secret"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("transport error exposed %q: %v", secret, err)
		}
	}
}

func TestDAVRetriesWithFreshDialAfterAddressCorrection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(validRootListing()))
	}))
	defer server.Close()
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	var destination atomic.Value
	destination.Store("")
	var dials atomic.Int32
	client, err := New(Options{
		BaseURL:  server.URL,
		User:     "alice",
		Password: "password",
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			if dials.Add(1) == 1 {
				return nil, &net.DNSError{Err: "temporary name resolution failure", Name: "cloud.example.test"}
			}
			return (&net.Dialer{}).DialContext(ctx, network, destination.Load().(string))
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.List(context.Background(), "", 1)
	if err == nil {
		t.Fatal("first dial unexpectedly succeeded")
	}
	var requestErr *RequestError
	if !errors.As(err, &requestErr) {
		t.Fatalf("first dial error type = %T, want *RequestError", err)
	}
	destination.Store(serverURL.Host)
	if _, err := client.List(context.Background(), "", 1); err != nil {
		t.Fatalf("request after dial/address correction failed: %v", err)
	}
	if got := dials.Load(); got != 2 {
		t.Fatalf("new dial count = %d, want a fresh resolution after the correction", got)
	}
}

func TestStandardDialerFallsBackFromFailedIPv6Address(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("IPv4 loopback listener unavailable: %v", err)
	}
	defer func() {
		if err := listener.Close(); err != nil {
			t.Errorf("close IPv4 loopback listener: %v", err)
		}
	}()
	port := listener.Addr().(*net.TCPAddr).Port
	dnsServer, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := dnsServer.Close(); err != nil {
			t.Errorf("close fake DNS server: %v", err)
		}
	}()
	go serveDualStackDNS(dnsServer)
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "udp", dnsServer.LocalAddr().String())
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	dialer := &net.Dialer{Resolver: resolver}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("dualstack.test", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("dual-stack dial did not fall back to IPv4: %v", err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close dual-stack connection: %v", err)
		}
	}()
	remote, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok || remote.IP.To4() == nil {
		t.Fatalf("fallback remote address = %v, want IPv4 loopback", conn.RemoteAddr())
	}
}

func serveDualStackDNS(server net.PacketConn) {
	for {
		query := make([]byte, 4096)
		n, addr, err := server.ReadFrom(query)
		if err != nil {
			return
		}
		go answerDualStackDNS(server, addr, query[:n])
	}
}

func answerDualStackDNS(server net.PacketConn, addr net.Addr, query []byte) {
	if len(query) < 17 {
		return
	}
	offset := 12
	for offset < len(query) {
		labelLength := int(query[offset])
		offset++
		if labelLength == 0 {
			break
		}
		if labelLength&0xc0 == 0xc0 {
			offset++
			break
		}
		offset += labelLength
	}
	if offset+4 > len(query) {
		return
	}
	question := append([]byte(nil), query[12:offset+4]...)
	queryType := binary.BigEndian.Uint16(query[offset : offset+2])
	var address []byte
	switch queryType {
	case 1:
		address = net.IPv4(127, 0, 0, 1).To4()
		// Delay the IPv4 answer so the resolver returns IPv6 first and the
		// standard dialer's fallback path is exercised deterministically.
		time.Sleep(100 * time.Millisecond)
	case 28:
		address = net.IPv6loopback.To16()
	default:
		return
	}
	response := make([]byte, 12, 12+len(question)+16+len(address))
	copy(response[:2], query[:2])
	binary.BigEndian.PutUint16(response[2:4], 0x8180)
	binary.BigEndian.PutUint16(response[4:6], 1)
	binary.BigEndian.PutUint16(response[6:8], 1)
	response = append(response, question...)
	response = append(response, 0xc0, 0x0c)
	response = binary.BigEndian.AppendUint16(response, queryType)
	response = binary.BigEndian.AppendUint16(response, 1)
	response = binary.BigEndian.AppendUint32(response, 30)
	response = binary.BigEndian.AppendUint16(response, uint16(len(address)))
	response = append(response, address...)
	_, _ = server.WriteTo(response, addr)
}
