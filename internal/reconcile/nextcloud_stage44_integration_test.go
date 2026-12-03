package reconcile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/push"
	"ncsync/internal/resource"
	"ncsync/internal/state"
)

func TestNextcloudStage44(t *testing.T) {
	baseURL := os.Getenv("NC_STAGE44_URL")
	if baseURL == "" {
		t.Skip("set NC_STAGE44_URL to run the disposable real-Nextcloud check")
	}
	username := os.Getenv("NC_STAGE44_USER")
	password := os.Getenv("NC_STAGE44_PASSWORD")
	proxyAPI := os.Getenv("NC_STAGE44_PROXY_API")
	if username == "" || password == "" || proxyAPI == "" {
		t.Fatal("real-Nextcloud check requires URL, test credentials, and the isolated Toxiproxy API")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var suffix [12]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal("generate disposable remote fixture name")
	}
	remoteRoot := "ncsync-stage44-" + hex.EncodeToString(suffix[:])
	davHTTP := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{Proxy: nil}}
	if err := nextcloudStage44Request(ctx, davHTTP, baseURL, username, password, remoteRoot, nil, "MKCOL", http.StatusCreated); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if err := nextcloudStage44Request(cleanupCtx, davHTTP, baseURL, username, password, remoteRoot, nil, "DELETE", http.StatusNoContent); err != nil {
			t.Errorf("remove isolated remote fixture: %v", err)
		}
	})
	if err := nextcloudStage44Request(ctx, davHTTP, baseURL, username, password, remoteRoot+"/nested", nil, "MKCOL", http.StatusCreated); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{"initial.txt": "initial", "nested/seed.txt": "seed"} {
		if err := nextcloudStage44Request(ctx, davHTTP, baseURL, username, password, remoteRoot+"/"+path, strings.NewReader(content), "PUT", http.StatusCreated, http.StatusNoContent); err != nil {
			t.Fatal(err)
		}
	}

	plan, err := resource.Derive(resource.Requested{
		MemoryBudgetBytes: 256 << 20, WorkerLimit: 2, HTTPRequestLimit: 2,
		TCPConnectionLimit: 3, NetworkBytesPerSecond: 4 << 20,
	}, resource.Host{CPUs: 1, HardMemoryBytes: 256 << 20, DescriptorLimit: 128})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Requests != 2 || plan.Sockets != 3 {
		t.Fatalf("test admission plan did not retain bounded HTTP and push capacity: %+v", plan)
	}
	admission := resource.NewAdmission(plan)
	davClient, err := dav.New(dav.Options{
		BaseURL: baseURL, User: username, Password: password, RemotePath: remoteRoot,
		Conns: int(plan.Requests), IdleTimeout: 15 * time.Second, Admission: admission,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer davClient.CloseIdleConnections()

	lister := &nextcloudStage44Lister{inner: davClient, calls: make(map[string]int)}
	repository := newMemoryRepository()
	observed := &nextcloudStage44Observations{paths: make(map[string]struct{}), changed: make(chan struct{}, 1)}
	reconciler, err := New(repository, lister, func(_ context.Context, entry state.Entry) error {
		observed.add(entry.Path)
		return nil
	}, Options{Workers: 2})
	if err != nil {
		t.Fatal(err)
	}

	listenerCtx, stopListener := context.WithCancel(ctx)
	listener := push.Start(listenerCtx, push.ListenerOptions{
		Discovery:    push.DiscoveryOptions{BaseURL: baseURL, Username: username, Password: password, Admission: admission},
		ReconnectMin: 100 * time.Millisecond, ReconnectMax: time.Second,
		StableConnection: time.Second, Admission: admission,
	})
	t.Cleanup(func() {
		stopListener()
		select {
		case <-listener.Done():
		case <-time.After(2 * time.Second):
			t.Error("Nextcloud push listener did not stop")
		}
	})
	select {
	case err := <-listener.InitialResult():
		if err != nil {
			t.Fatalf("real Nextcloud push authentication failed: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("timed out authenticating real Nextcloud push listener")
	}
	if !listener.Ready() {
		t.Fatal("push listener was not ready after successful authentication")
	}
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("initial real Nextcloud enumeration: %v", err)
	}
	waitNextcloudStage44Observed(t, observed, "initial.txt")
	waitNextcloudStage44Observed(t, observed, "nested/seed.txt")

	driver := startNextcloudStage44Driver(ctx, listener, reconciler, 400*time.Millisecond)
	t.Cleanup(driver.stop)
	driver.dropHints.Store(true)
	if err := nextcloudStage44Request(ctx, davHTTP, baseURL, username, password, remoteRoot+"/silent-loss.txt", strings.NewReader("poll must find this"), "PUT", http.StatusCreated, http.StatusNoContent); err != nil {
		t.Fatal(err)
	}
	select {
	case <-driver.dropped:
	case <-ctx.Done():
		t.Fatal("Nextcloud delivered no push hint for the silent-loss fixture")
	}
	driver.check(t)
	if !listener.Ready() {
		t.Fatal("push heartbeat disconnected while dropping a notification hint")
	}
	waitNextcloudStage44Observed(t, observed, "silent-loss.txt")
	driver.check(t)
	if !listener.Ready() {
		t.Fatal("push listener stopped being healthy during independent polling")
	}

	driver.dropHints.Store(false)
	for i := range 8 {
		path := fmt.Sprintf("burst-%02d.txt", i)
		if err := nextcloudStage44Request(ctx, davHTTP, baseURL, username, password, remoteRoot+"/"+path, strings.NewReader(path), "PUT", http.StatusCreated, http.StatusNoContent); err != nil {
			t.Fatal(err)
		}
	}
	if cap(listener.Hints()) != 1 {
		t.Fatalf("push hints are not coalesced into a capacity-one channel: capacity=%d", cap(listener.Hints()))
	}
	for i := range 8 {
		waitNextcloudStage44Observed(t, observed, fmt.Sprintf("burst-%02d.txt", i))
	}
	driver.check(t)

	driver.stop()
	before := lister.count("nested")
	if err := reconciler.ScheduleFullScan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("real Nextcloud full enumeration: %v", err)
	}
	if after := lister.count("nested"); after <= before {
		t.Fatalf("full enumeration pruned nested directory with an unchanged validator: listings before=%d after=%d", before, after)
	}

	// Force one nested listing failure after the root full-scan commit. The durable
	// SQLite reopen/retry boundary is covered by local state tests; this real-service
	// check confirms the retried request still enumerates the actual Nextcloud tree.
	lister.failNext("nested")
	if err := reconciler.ScheduleFullScan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("interrupted real Nextcloud full scan = %v, want unresolved work", err)
	}
	time.Sleep(1100 * time.Millisecond)
	restarted, err := New(repository, lister, func(_ context.Context, entry state.Entry) error {
		observed.add(entry.Path)
		return nil
	}, Options{Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.Run(ctx); err != nil {
		t.Fatalf("resume full enumeration with a new reconciler: %v", err)
	}

	if err := nextcloudStage44SetProxyEnabled(ctx, proxyAPI, false); err != nil {
		t.Fatalf("disable the real push transport through the isolated proxy: %v", err)
	}
	proxyDisabled := true
	t.Cleanup(func() {
		if proxyDisabled {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cleanupCancel()
			if err := nextcloudStage44SetProxyEnabled(cleanupCtx, proxyAPI, true); err != nil {
				t.Errorf("reenable isolated push proxy: %v", err)
			}
		}
	})
	waitNextcloudStage44(t, 5*time.Second, func() bool { return !listener.Ready() })
	if err := nextcloudStage44SetProxyEnabled(ctx, proxyAPI, true); err != nil {
		t.Fatal(err)
	}
	proxyDisabled = false
	waitNextcloudStage44(t, 10*time.Second, listener.Ready)
	driver = startNextcloudStage44Driver(ctx, listener, restarted, 400*time.Millisecond)
	t.Cleanup(driver.stop)
	driver.dropHints.Store(true)
	if err := nextcloudStage44Request(ctx, davHTTP, baseURL, username, password, remoteRoot+"/reconnect-catchup.txt", strings.NewReader("reconnect catch-up"), "PUT", http.StatusCreated, http.StatusNoContent); err != nil {
		t.Fatal(err)
	}
	waitNextcloudStage44Observed(t, observed, "reconnect-catchup.txt")
	driver.check(t)
	if !listener.Ready() {
		t.Fatal("push listener did not remain healthy after reconnect catch-up")
	}
}

type nextcloudStage44Lister struct {
	inner Lister
	mu    sync.Mutex
	calls map[string]int
	fail  string
}

func (l *nextcloudStage44Lister) ListTo(ctx context.Context, path string, depth int, visit func(dav.Entry) error) error {
	l.mu.Lock()
	l.calls[path]++
	if l.fail != "" && l.fail == path {
		l.fail = ""
		l.mu.Unlock()
		return errors.New("injected one-time listing interruption")
	}
	l.mu.Unlock()
	return l.inner.ListTo(ctx, path, depth, visit)
}

func (l *nextcloudStage44Lister) count(path string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls[path]
}

func (l *nextcloudStage44Lister) failNext(path string) {
	l.mu.Lock()
	l.fail = path
	l.mu.Unlock()
}

type nextcloudStage44Driver struct {
	dropHints atomic.Bool
	dropped   chan struct{}
	errors    chan error
	stopOnce  sync.Once
	stopFn    context.CancelFunc
	done      chan struct{}
}

func startNextcloudStage44Driver(parent context.Context, listener *push.Listener, reconciler *Reconciler, poll time.Duration) *nextcloudStage44Driver {
	ctx, cancel := context.WithCancel(parent)
	driver := &nextcloudStage44Driver{dropped: make(chan struct{}, 1), errors: make(chan error, 1), stopFn: cancel, done: make(chan struct{})}
	go func() {
		defer close(driver.done)
		ticker := time.NewTicker(poll)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-listener.Hints():
				if !ok {
					return
				}
				if driver.dropHints.Load() {
					select {
					case driver.dropped <- struct{}{}:
					default:
					}
					continue
				}
				if err := reconciler.Run(ctx); err != nil && !errors.Is(err, ErrIncomplete) {
					select {
					case driver.errors <- err:
					default:
					}
				}
			case <-ticker.C:
				if err := reconciler.Run(ctx); err != nil && !errors.Is(err, ErrIncomplete) {
					select {
					case driver.errors <- err:
					default:
					}
				}
			}
		}
	}()
	return driver
}

func (d *nextcloudStage44Driver) stop() {
	d.stopOnce.Do(d.stopFn)
	<-d.done
}

func (d *nextcloudStage44Driver) check(t *testing.T) {
	t.Helper()
	select {
	case err := <-d.errors:
		t.Fatalf("real Nextcloud polling or push pass failed: %v", err)
	default:
	}
}

func nextcloudStage44Request(ctx context.Context, client *http.Client, base, username, password, path string, body io.Reader, method string, statuses ...int) error {
	target, err := nextcloudStage44URL(base, username, path)
	if err != nil {
		return fmt.Errorf("build disposable WebDAV request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return fmt.Errorf("create disposable WebDAV %s request: %w", method, err)
	}
	req.SetBasicAuth(username, password)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("disposable WebDAV %s failed", method)
	}
	_, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if err := errors.Join(readErr, resp.Body.Close()); err != nil {
		return fmt.Errorf("read or close disposable WebDAV response: %w", err)
	}
	for _, status := range statuses {
		if resp.StatusCode == status {
			return nil
		}
	}
	return fmt.Errorf("disposable WebDAV %s returned HTTP %d", method, resp.StatusCode)
}

func nextcloudStage44URL(base, username, path string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	root := strings.TrimRight(u.EscapedPath(), "/") + "/remote.php/dav/files/" + url.PathEscape(username)
	if path != "" {
		for _, component := range strings.Split(path, "/") {
			root += "/" + url.PathEscape(component)
		}
	}
	u.Path, err = url.PathUnescape(root)
	if err != nil {
		return "", err
	}
	u.RawPath = root
	return u.String(), nil
}

type nextcloudStage44Observations struct {
	mu      sync.Mutex
	paths   map[string]struct{}
	changed chan struct{}
}

func (o *nextcloudStage44Observations) add(path string) {
	o.mu.Lock()
	o.paths[path] = struct{}{}
	o.mu.Unlock()
	select {
	case o.changed <- struct{}{}:
	default:
	}
}

func (o *nextcloudStage44Observations) has(path string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, found := o.paths[path]
	return found
}

func waitNextcloudStage44Observed(t *testing.T, observed *nextcloudStage44Observations, want string) {
	t.Helper()
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	for {
		if observed.has(want) {
			return
		}
		select {
		case <-observed.changed:
		case <-deadline.C:
			t.Fatalf("Nextcloud reconciliation did not discover %q", want)
		}
	}
}

func waitNextcloudStage44(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("Nextcloud integration condition was not met before timeout")
}

func nextcloudStage44SetProxyEnabled(ctx context.Context, proxyAPI string, enabled bool) error {
	encoded, err := json.Marshal(map[string]any{
		"name": "ncsync-cloud", "listen": "0.0.0.0:8080", "upstream": "caddy:80", "enabled": enabled,
	})
	if err != nil {
		return err
	}
	endpoint := strings.TrimRight(proxyAPI, "/") + "/proxies/ncsync-cloud"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(encoded)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}).Do(req)
	if err != nil {
		return errors.New("call isolated proxy control API")
	}
	_, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if err := errors.Join(readErr, resp.Body.Close()); err != nil {
		return fmt.Errorf("read or close isolated proxy response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("isolated proxy rejected enabled=%t update with HTTP %d", enabled, resp.StatusCode)
	}
	return nil
}
