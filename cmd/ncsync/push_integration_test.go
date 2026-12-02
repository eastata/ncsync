package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"ncsync/internal/config"
	"ncsync/internal/dav"
	"ncsync/internal/push"
	"ncsync/internal/state"
	"ncsync/internal/syncer"
)

const integrationDAVRoot = "/remote.php/dav/files/alice"

type pushSyncDAV struct {
	mu         sync.Mutex
	rootETag   string
	fileETag   string
	content    []byte
	modified   int64
	blockRoot  chan struct{}
	blockEnter chan struct{}
	propfinds  atomic.Int64
	gets       atomic.Int64
}

func newPushSyncDAV() *pushSyncDAV {
	return &pushSyncDAV{
		rootETag: "root-1", fileETag: "file-1", content: []byte("initial"), modified: 1_700_000_000,
	}
}

func (m *pushSyncDAV) change(content string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.content = []byte(content)
	m.modified++
	n := m.modified - 1_700_000_000 + 1
	m.rootETag = fmt.Sprintf("root-%d", n)
	m.fileETag = fmt.Sprintf("file-%d", n)
}

func (m *pushSyncDAV) blockNextRootListing() (<-chan struct{}, chan<- struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entered := make(chan struct{})
	release := make(chan struct{})
	m.blockEnter = entered
	m.blockRoot = release
	return entered, release
}

func (m *pushSyncDAV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, password, ok := r.BasicAuth()
	if !ok || user != "alice" || password != "secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodGet {
		m.gets.Add(1)
		m.mu.Lock()
		data := append([]byte(nil), m.content...)
		m.mu.Unlock()
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
		return
	}
	if r.Method != "PROPFIND" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	m.propfinds.Add(1)
	m.mu.Lock()
	rootETag, fileETag := m.rootETag, m.fileETag
	contentSize, modified := len(m.content), m.modified
	release, entered := m.blockRoot, m.blockEnter
	if release != nil {
		m.blockRoot, m.blockEnter = nil, nil
	}
	m.mu.Unlock()
	if release != nil {
		close(entered)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
	}

	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusMultiStatus)
	// Client cancellation is allowed; assertions verify the received fixture.
	_, _ = fmt.Fprint(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><d:response><d:href>`+integrationDAVRoot+`/</d:href><d:propstat><d:prop><d:getetag>"`+rootETag+`"</d:getetag><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)
	if r.Header.Get("Depth") == "1" {
		_, _ = fmt.Fprintf(w, `<d:response><d:href>%s/note.txt</d:href><d:propstat><d:prop><d:getetag>"%s"</d:getetag><d:getcontentlength>%d</d:getcontentlength><d:getlastmodified>%s</d:getlastmodified><d:resourcetype/></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, integrationDAVRoot, fileETag, contentSize, time.Unix(modified, 0).UTC().Format(http.TimeFormat))
	}
	_, _ = fmt.Fprint(w, `</d:multistatus>`)
}

func TestPushAndRealSyncerIntegration(t *testing.T) {
	davMock := newPushSyncDAV()
	upgrader := websocket.Upgrader{}
	firstSocket := make(chan *websocket.Conn, 1)
	secondAuthPending := make(chan struct{}, 1)
	allowSecondAuth := make(chan struct{})
	pong := make(chan string, 1)
	var socketCount atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ocs/v2.php/cloud/capabilities":
			w.Header().Set("Content-Type", "application/json")
			payload := map[string]any{
				"ocs": map[string]any{
					"meta": map[string]any{"status": "ok", "statuscode": 200},
					"data": map[string]any{
						"capabilities": map[string]any{
							"notify_push": map[string]any{
								"endpoints": map[string]any{
									"websocket": "ws" + strings.TrimPrefix(server.URL, "http") + "/push/socket",
								},
							},
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(payload)
		case "/push/socket":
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
			if err != nil || string(username) != "alice" || string(password) != "secret" {
				_ = conn.Close()
				return
			}
			conn.SetPongHandler(func(data string) error {
				select {
				case pong <- data:
				default:
				}
				return nil
			})
			n := socketCount.Add(1)
			if n == 2 {
				secondAuthPending <- struct{}{}
				select {
				case <-allowSecondAuth:
				case <-r.Context().Done():
					_ = conn.Close()
					return
				}
			}
			if err := conn.WriteMessage(websocket.TextMessage, []byte("authenticated")); err != nil {
				_ = conn.Close()
				return
			}
			if n == 1 {
				firstSocket <- conn
			}
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
			}
		default:
			davMock.ServeHTTP(w, r)
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener := push.Start(ctx, push.ListenerOptions{
		Discovery:    push.DiscoveryOptions{BaseURL: server.URL, Username: "alice", Password: "secret"},
		ReconnectMin: 10 * time.Millisecond, ReconnectMax: 10 * time.Millisecond,
		StableConnection: time.Second, Jitter: func(d time.Duration) time.Duration { return d },
	})
	defer func() {
		cancel()
		select {
		case <-listener.Done():
		case <-time.After(time.Second):
			t.Error("listener did not stop during cleanup")
		}
	}()
	select {
	case err := <-listener.InitialResult():
		if err != nil {
			t.Fatalf("initial push setup failed: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("push listener did not authenticate")
	}

	dir := t.TempDir()
	cfg := &config.Config{
		URL: server.URL, User: "alice", Password: "secret",
		Dest: filepath.Join(dir, "data"), StatePath: filepath.Join(dir, "state", "ncsync.state"),
		Downloads: 2, Listers: 2, IdleTimeout: time.Second,
		Delete: true, SkipE2EE: true,
		Resume: false, ResumeMinBytes: 64 << 20,
	}
	davClient, err := dav.New(dav.Options{BaseURL: cfg.URL, User: cfg.User, Password: cfg.Password, Conns: 4, IdleTimeout: cfg.IdleTimeout})
	if err != nil {
		t.Fatal(err)
	}
	store, err := state.Open(cfg.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	}()
	syncerInstance := syncer.New(cfg, davClient, store, slog.New(slog.NewTextHandler(io.Discard, nil)))

	initialGate := make(chan struct{})
	initialStarted := make(chan struct{})
	passCompleted := make(chan error, 8)
	var runs atomic.Int32
	loopDone := make(chan error, 1)
	schedulerDone := make(chan struct{})
	go func() {
		defer close(schedulerDone)
		loopDone <- runScheduler(ctx, schedulerOptions{
			Run: func(runCtx context.Context) error {
				if runs.Add(1) == 1 {
					close(initialStarted)
					select {
					case <-initialGate:
					case <-runCtx.Done():
						return runCtx.Err()
					}
				}
				err := syncerInstance.Run(runCtx)
				passCompleted <- err
				return err
			},
			Listener: listener, PushMode: config.PushModeAuto,
			Poll: 15 * time.Millisecond, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
	}()
	defer func() {
		cancel()
		select {
		case <-schedulerDone:
		case <-time.After(time.Second):
			t.Error("scheduler did not stop during cleanup")
		}
	}()
	select {
	case <-initialStarted:
	case <-time.After(time.Second):
		t.Fatal("initial sync did not start")
	}
	close(initialGate)
	awaitPass(t, passCompleted)
	assertSyncedContent(t, cfg.Dest, "initial")

	// An idle window longer than several fallback polling periods must produce
	// no DAV traffic while the authenticated push connection remains healthy.
	davMock.propfinds.Store(0)
	davMock.gets.Store(0)
	time.Sleep(100 * time.Millisecond)
	if got := davMock.propfinds.Load(); got != 0 {
		t.Fatalf("healthy idle window made %d PROPFIND requests, want zero", got)
	}
	if got := davMock.gets.Load(); got != 0 {
		t.Fatalf("healthy idle window made %d GET requests, want zero", got)
	}

	var conn *websocket.Conn
	select {
	case conn = <-firstSocket:
	case <-time.After(time.Second):
		t.Fatal("first push socket was not established")
	}
	davMock.change("pushed change")
	entered, release := davMock.blockNextRootListing()
	if err := conn.WriteMessage(websocket.TextMessage, []byte("notify_file")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("push notification did not start a real sync pass")
	}
	if err := conn.WriteControl(websocket.PingMessage, []byte("while-sync-blocked"), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	select {
	case payload := <-pong:
		if payload != "while-sync-blocked" {
			t.Fatalf("pong payload = %q, want matching ping payload", payload)
		}
	case <-time.After(time.Second):
		t.Fatal("listener did not answer ping while DAV sync was blocked")
	}
	close(release)
	awaitPass(t, passCompleted)
	assertSyncedContent(t, cfg.Dest, "pushed change")

	if err := conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "test disconnect"), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	waitForPushIntegration(t, time.Second, func() bool { return !listener.Ready() })
	davMock.change("changed while disconnected")
	select {
	case <-secondAuthPending:
	case <-time.After(time.Second):
		t.Fatal("listener did not reconnect")
	}
	close(allowSecondAuth)
	waitForPushIntegration(t, time.Second, listener.Ready)
	awaitPass(t, passCompleted)
	assertSyncedContent(t, cfg.Dest, "changed while disconnected")

	davMock.propfinds.Store(0)
	davMock.gets.Store(0)
	time.Sleep(100 * time.Millisecond)
	if got := davMock.propfinds.Load(); got != 0 {
		t.Fatalf("recovered healthy idle window made %d PROPFIND requests, want zero", got)
	}
	if got := davMock.gets.Load(); got != 0 {
		t.Fatalf("recovered healthy idle window made %d GET requests, want zero", got)
	}

	cancel()
	select {
	case err := <-loopDone:
		if err != nil {
			t.Fatalf("scheduler returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("scheduler did not stop after cancellation")
	}
	select {
	case <-listener.Done():
	case <-time.After(time.Second):
		t.Fatal("listener did not stop after cancellation")
	}
}

func awaitPass(t *testing.T, completed <-chan error) {
	t.Helper()
	select {
	case err := <-completed:
		if err != nil {
			t.Fatalf("sync pass failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sync pass did not complete")
	}
}

func assertSyncedContent(t *testing.T, dest, want string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(dest, "note.txt"))
	if err != nil {
		t.Fatalf("read mirrored file: %v", err)
	}
	if string(got) != want {
		t.Fatalf("mirrored file = %q, want %q", got, want)
	}
}

func waitForPushIntegration(t *testing.T, timeout time.Duration, condition func() bool) {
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
