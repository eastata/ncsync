//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

const (
	publisherFixturePath      = "payload.bin"
	publisherFixtureETag      = `"publisher-recovery-fixture-v1"`
	publisherFixtureSecret    = "fixture-application-secret"
	publisherFixtureMinSpace  = uint64(1 << 30)
	publisherFixtureWaitLimit = 20 * time.Second
	publisherFixtureModified  = "Wed, 21 Oct 2015 07:28:00 GMT"
)

var publisherFixturePayload = []byte("healthy publisher lifecycle payload")

type publisherFixtureFile struct {
	path     string
	payload  []byte
	etag     string
	modified string
}

type publisherRecoveryFixture struct {
	generation config.Generation
	root       string
	server     *httptest.Server
	files      []publisherFixtureFile

	mu        sync.Mutex
	gets      map[string]int
	barrier   func(context.Context, string)
	events    []string
	getNotify chan string
	getDone   chan string
}

// newPublisherRecoveryFixture prepares an enrolled real volume, a schema-2
// HTTPS source, and a bounded DAV/OCS server for production engine sessions.
func newPublisherRecoveryFixture(t *testing.T, workers int) *publisherRecoveryFixture {
	return newPublisherRecoveryFixtureWithFiles(t, workers, []publisherFixtureFile{{
		path: publisherFixturePath, payload: publisherFixturePayload,
		etag: publisherFixtureETag, modified: publisherFixtureModified,
	}})
}

func newPublisherRecoveryFixtureWithFiles(
	t *testing.T,
	workers int,
	files []publisherFixtureFile,
) *publisherRecoveryFixture {
	t.Helper()
	if workers < 1 {
		t.Fatalf("publisher recovery fixture requires at least one worker, got %d", workers)
	}
	if len(files) == 0 {
		t.Fatal("publisher recovery fixture requires at least one stable file")
	}

	fixture := &publisherRecoveryFixture{
		gets:      make(map[string]int),
		getNotify: make(chan string, 32),
		getDone:   make(chan string, 32),
		files:     make([]publisherFixtureFile, len(files)),
	}
	copy(fixture.files, files)
	for i := range fixture.files {
		fixture.files[i].payload = append([]byte(nil), files[i].payload...)
		if fixture.files[i].path == "" || fixture.files[i].etag == "" || fixture.files[i].modified == "" {
			t.Fatalf("publisher recovery fixture file %d has incomplete stable metadata", i)
		}
		for j := 0; j < i; j++ {
			if fixture.files[j].path == fixture.files[i].path {
				t.Fatalf("publisher recovery fixture has duplicate path %q", fixture.files[i].path)
			}
		}
	}
	fixture.server = httptest.NewTLSServer(http.HandlerFunc(fixture.serveHTTP))
	t.Cleanup(fixture.server.Close)
	trustPublisherFixtureCertificate(t, fixture.server.Certificate())

	base := t.TempDir()
	root := filepath.Join(base, "volume")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatalf("create fixture volume root: %v", err)
	}
	secretPath := filepath.Join(base, "secret")
	if err := os.WriteFile(secretPath, []byte(publisherFixtureSecret+"\n"), 0o600); err != nil {
		t.Fatalf("write fixture secret file: %v", err)
	}
	if err := checkPublisherFixtureCapacity(root); err != nil {
		t.Fatalf("publisher recovery fixture prerequisite: %v", err)
	}

	configData, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source": map[string]any{
			"url": fixture.server.URL, "account": "fixture", "secret_file": secretPath,
		},
		"storage": map[string]string{"root": root},
		"resources": map[string]int{
			"worker_limit": workers, "http_request_limit": workers,
			"tcp_connection_limit": workers + 1,
		},
	})
	if err != nil {
		t.Fatalf("marshal fixture configuration: %v", err)
	}
	configPath := filepath.Join(base, "config.json")
	if err := os.WriteFile(configPath, configData, 0o600); err != nil {
		t.Fatalf("write fixture configuration: %v", err)
	}
	fixture.generation, err = config.LoadGeneration(configPath)
	if err != nil {
		t.Fatalf("load fixture configuration: %v", err)
	}
	if got := fixture.generation.Source().URL; !strings.HasPrefix(got, "https://") {
		t.Fatalf("fixture source URL = %q, want HTTPS", got)
	}
	if err := volumeEnroll(fixture.generation); err != nil {
		t.Fatalf("enroll fixture volume: %v", err)
	}
	fixture.root = root
	return fixture
}

// volumeEnroll is kept as a tiny named call so fixture setup visibly uses the
// production enrollment operation rather than a pre-created storage layout.
func volumeEnroll(generation config.Generation) error {
	return volume.Enroll(generation)
}

func (f *publisherRecoveryFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ocs/v2.php/apps/notifications/api/v2/push" ||
		strings.HasPrefix(r.URL.Path, "/ocs/") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, `{"ocs":{"meta":{"status":"ok","statuscode":100},"data":{"capabilities":{}}}}`)
		return
	}
	const davRoot = "/remote.php/dav/files/fixture"
	if r.Method == "PROPFIND" && (r.URL.Path == davRoot || r.URL.Path == davRoot+"/") {
		f.waitAtBarrier(r.Context(), "propfind:"+r.URL.Path)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprintf(w, `<d:multistatus xmlns:d="DAV:">%s`,
			publisherFixtureDirectoryXML(davRoot+"/"))
		if r.Header.Get("Depth") != "0" {
			for _, file := range f.files {
				_, _ = fmt.Fprint(w, publisherFixtureFileXML(davRoot+"/"+file.path, file))
			}
		}
		_, _ = fmt.Fprint(w, `</d:multistatus>`)
		return
	}
	if r.Method == "PROPFIND" && strings.HasPrefix(r.URL.Path, davRoot+"/") {
		file, found := f.fileAtPath(strings.TrimPrefix(r.URL.Path, davRoot+"/"))
		if !found {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if !f.authorized(r) {
			w.Header().Set("WWW-Authenticate", `Basic realm="fixture"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprintf(w, `<d:multistatus xmlns:d="DAV:">%s</d:multistatus>`, publisherFixtureFileXML(r.URL.Path, file))
		return
	}
	if r.Method == http.MethodGet {
		file, found := f.fileAtPath(strings.TrimPrefix(r.URL.Path, davRoot+"/"))
		if !strings.HasPrefix(r.URL.Path, davRoot+"/") || !found {
			w.Header().Set("Allow", "PROPFIND, GET")
			http.Error(w, "fixture supports configured files only", http.StatusNotFound)
			return
		}
		if !f.authorized(r) {
			w.Header().Set("WWW-Authenticate", `Basic realm="fixture"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "fixture response does not support flushing", http.StatusInternalServerError)
			return
		}
		f.recordPayloadGET(file.path)
		defer f.finishPayloadGET(file.path)
		w.Header().Set("ETag", file.etag)
		w.Header().Set("Last-Modified", file.modified)
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprint(len(file.payload)))
		w.WriteHeader(http.StatusOK)
		flusher.Flush()
		f.waitAtBarrier(r.Context(), "payload-get:"+file.path)
		_, _ = w.Write(file.payload)
		return
	}
	w.Header().Set("Allow", "PROPFIND, GET")
	http.Error(w, "fixture supports bounded PROPFIND/GET only", http.StatusMethodNotAllowed)
}

func publisherFixtureDirectoryXML(href string) string {
	return `<d:response><d:href>` + href + `</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype><d:getetag>` +
		publisherFixtureETag + `</d:getetag></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`
}

func publisherFixtureFileXML(href string, file publisherFixtureFile) string {
	return fmt.Sprintf(`<d:response><d:href>%s</d:href><d:propstat><d:prop><d:resourcetype/><d:getetag>%s</d:getetag><d:getcontentlength>%d</d:getcontentlength><d:getlastmodified>%s</d:getlastmodified></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`,
		href, file.etag, len(file.payload), file.modified)
}

func (f *publisherRecoveryFixture) fileAtPath(path string) (publisherFixtureFile, bool) {
	for _, file := range f.files {
		if file.path == path {
			return file, true
		}
	}
	return publisherFixtureFile{}, false
}

func (f *publisherRecoveryFixture) authorized(r *http.Request) bool {
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("fixture:"+publisherFixtureSecret))
	return r.Header.Get("Authorization") == want
}

func (f *publisherRecoveryFixture) recordPayloadGET(path string) {
	f.mu.Lock()
	f.gets[path]++
	f.events = append(f.events, "payload-get:"+path)
	f.mu.Unlock()
	select {
	case f.getNotify <- path:
	default:
	}
}

func (f *publisherRecoveryFixture) finishPayloadGET(path string) {
	select {
	case f.getDone <- path:
	default:
	}
}

func (f *publisherRecoveryFixture) waitAtBarrier(ctx context.Context, event string) {
	f.mu.Lock()
	barrier := f.barrier
	f.mu.Unlock()
	if barrier != nil {
		barrier(ctx, event)
	}
}

func (f *publisherRecoveryFixture) setBarrier(barrier func(context.Context, string)) {
	f.mu.Lock()
	f.barrier = barrier
	f.mu.Unlock()
}

func (f *publisherRecoveryFixture) payloadGETCount(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gets[path]
}

func (f *publisherRecoveryFixture) addEvent(event string) {
	f.mu.Lock()
	f.events = append(f.events, event)
	f.mu.Unlock()
}

func (f *publisherRecoveryFixture) eventSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.events...)
}

type publisherRecoverySession struct {
	fixture *publisherRecoveryFixture
	engine  *engine

	mu       sync.Mutex
	closed   bool
	closeErr error
}

type publisherRecoveryRun struct {
	done   chan struct{}
	result commandResult
	err    error
}

func (r *publisherRecoveryRun) wait(ctx context.Context) (commandResult, error, bool) {
	select {
	case <-r.done:
		return r.result, r.err, true
	case <-ctx.Done():
		return commandResult{}, nil, false
	}
}

func (s *publisherRecoverySession) serve(ctx context.Context) (commandResult, error) {
	result, err := s.engine.serve(ctx)
	s.fixture.addEvent("serve-joined")
	return result, err
}

func (s *publisherRecoverySession) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.closeErr
	}
	s.closed = true
	s.closeErr = s.engine.close()
	s.fixture.addEvent("engine-closed")
	return s.closeErr
}

func (s *publisherRecoverySession) inspectPublication(
	ctx context.Context,
	path string,
) (work state.Work, found bool, content []byte, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return state.Work{}, false, nil, fmt.Errorf("inspect publication after engine close")
	}
	work, found, err = s.engine.repository.GetWork(ctx, path)
	if err != nil {
		return work, found, nil, err
	}
	content, err = os.ReadFile(filepath.Join(s.fixture.root, "mirror", filepath.FromSlash(path)))
	if os.IsNotExist(err) {
		err = nil
		content = nil
	}
	return work, found, content, err
}

func (s *publisherRecoverySession) actualCloseError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeErr
}

func checkPublisherFixtureCapacity(root string) error {
	var limits syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limits); err != nil {
		return fmt.Errorf("read descriptor limit: %w", err)
	}
	if limits.Cur < 96 {
		return fmt.Errorf("effective nofile limit %d is below 96 (64 descriptors plus runtime reserve)", limits.Cur)
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(root, &stat); err != nil {
		return fmt.Errorf("read volume capacity: %w", err)
	}
	available := uint64(stat.Bavail) * uint64(stat.Bsize)
	if available <= publisherFixtureMinSpace+(1<<20) {
		return fmt.Errorf("available volume capacity %d bytes is not greater than 1 GiB plus recovery reserve", available)
	}
	if uint64(stat.Ffree) < uint64(indexRecoveryInodes)+4 {
		return fmt.Errorf("available volume inodes %d are below recovery requirement %d", stat.Ffree, indexRecoveryInodes+4)
	}
	return nil
}

func trustPublisherFixtureCertificate(t *testing.T, certificate *x509.Certificate) {
	t.Helper()
	if certificate == nil || len(certificate.Raw) == 0 {
		t.Fatal("HTTPS fixture has no server certificate")
	}
	var bundle []byte
	if path := os.Getenv("SSL_CERT_FILE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read SSL_CERT_FILE %q: %v", path, err)
		}
		bundle = append(bundle, data...)
	} else {
		for _, path := range []string{
			"/etc/ssl/certs/ca-certificates.crt",
			"/etc/ssl/cert.pem",
			"/etc/pki/tls/certs/ca-bundle.crt",
		} {
			data, err := os.ReadFile(path)
			if err == nil {
				bundle = append(bundle, data...)
				break
			}
		}
		if len(bundle) == 0 {
			t.Fatal("cannot locate the Linux system CA bundle for HTTPS fixture")
		}
	}
	bundle = append(bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Raw})...)
	certFile := filepath.Join(t.TempDir(), "system-and-fixture-roots.pem")
	if err := os.WriteFile(certFile, bundle, 0o600); err != nil {
		t.Fatalf("write HTTPS fixture trust bundle: %v", err)
	}
	t.Setenv("SSL_CERT_FILE", certFile)
}

func TestPublisherRecoveryFixture(t *testing.T) {
	for _, workers := range []int{1, 3} {
		t.Run(fmt.Sprintf("workers-%d", workers), func(t *testing.T) {
			fixture := newPublisherRecoveryFixture(t, workers)
			ctx, cancel := context.WithCancel(context.Background())
			run := &publisherRecoveryRun{done: make(chan struct{})}
			releasePayload := make(chan struct{}, 1)
			barrierReached := make(chan string, 32)
			sessionOpened := make(chan *publisherRecoverySession, 1)
			go func() {
				run.result, run.err = runContinuousSessions(ctx, func(openCtx context.Context) (continuousSession, error) {
					actual, err := openEngine(openCtx, fixture.generation)
					if err != nil {
						return nil, err
					}
					plan := actual.admission.Plan()
					if workers == 3 {
						if plan.Workers != 3 || plan.Requests != 3 || plan.DataRequests != 2 ||
							plan.Sockets != 4 || plan.Descriptors < 32 {
							closeErr := actual.close()
							return nil, fmt.Errorf("effective workers=3 plan = %+v; want workers=3 requests=3 data_requests=2 sockets=4 descriptors>=32 (close: %v)", plan, closeErr)
						}
					} else if plan.Workers != 1 || plan.Requests != 1 || plan.DataRequests != 1 ||
						plan.Sockets != 2 || plan.Descriptors < 32 {
						closeErr := actual.close()
						return nil, fmt.Errorf("effective workers=1 plan = %+v; want workers=1 requests=1 data_requests=1 sockets=2 descriptors>=32 (close: %v)", plan, closeErr)
					}
					session := &publisherRecoverySession{fixture: fixture, engine: actual}
					sessionOpened <- session
					fixture.setBarrier(func(barrierCtx context.Context, event string) {
						fixture.addEvent("barrier:" + event)
						select {
						case barrierReached <- event:
						case <-barrierCtx.Done():
							return
						}
						if event == "payload-get:"+publisherFixturePath {
							select {
							case <-releasePayload:
							case <-barrierCtx.Done():
							}
						}
					})
					return session, nil
				}, time.Millisecond, time.Millisecond)
				close(run.done)
			}()
			t.Cleanup(func() {
				cancel()
				cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
				defer cleanupCancel()
				result, err, completed := run.wait(cleanupCtx)
				if !completed {
					t.Error("runContinuousSessions did not join during fixture cleanup")
				} else if err != nil || result.ExitCode != 130 {
					t.Errorf("fixture cleanup result=%+v err=%v; want intentional cancellation exit 130", result, err)
				}
			})

			var session *publisherRecoverySession
			select {
			case session = <-sessionOpened:
			case <-run.done:
				t.Fatalf("runContinuousSessions ended before opening a production session: result=%+v err=%v", run.result, run.err)
			case <-time.After(publisherFixtureWaitLimit):
				t.Fatal("timed out waiting for production session publication")
			}
			select {
			case path := <-fixture.getNotify:
				if path != publisherFixturePath {
					t.Fatalf("payload GET path = %q, want %q", path, publisherFixturePath)
				}
			case <-run.done:
				t.Fatalf("runContinuousSessions ended before payload GET: result=%+v err=%v", run.result, run.err)
			case <-time.After(publisherFixtureWaitLimit):
				t.Fatalf("timed out waiting for payload GET; effective plan should honor workers=%d", workers)
			}
			waitForPublisherFixtureBarrier(t, barrierReached, "propfind:/remote.php/dav/files/fixture/")
			waitForPublisherFixtureBarrier(t, barrierReached, "payload-get:"+publisherFixturePath)
			mirrorPath := filepath.Join(fixture.root, "mirror", filepath.FromSlash(publisherFixturePath))
			if _, err := os.Stat(mirrorPath); err == nil {
				t.Fatalf("mirror payload appeared while payload GET barrier was held")
			} else if !os.IsNotExist(err) {
				t.Fatalf("check mirror payload while GET barrier was held: %v", err)
			}
			releasePayload <- struct{}{}
			work, found, got, err := waitForPublisherFixtureCompletion(t, session, publisherFixturePath)
			if err != nil || found {
				t.Fatalf("resolved durable work = %+v found=%v err=%v", work, found, err)
			}
			if !bytes.Equal(got, publisherFixturePayload) {
				t.Fatalf("durable mirror bytes = %q; want %q", got, publisherFixturePayload)
			}
			if fixture.payloadGETCount(publisherFixturePath) != 1 {
				t.Fatalf("payload GET count = %d, want exactly one before cancellation", fixture.payloadGETCount(publisherFixturePath))
			}
			cancel()
			waitCtx, waitCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
			result, runErr, completed := run.wait(waitCtx)
			waitCancel()
			if !completed {
				t.Fatal("runContinuousSessions did not return after intentional cancellation")
			}
			if runErr != nil || result.ExitCode != 130 {
				t.Fatalf("intentional cancellation result=%+v err=%v", result, runErr)
			}
			if closeErr := session.actualCloseError(); closeErr != nil {
				t.Fatalf("checked production engine close: %v", closeErr)
			}
			session.mu.Lock()
			closed := session.closed
			session.mu.Unlock()
			if !closed {
				t.Fatal("production engine session was not closed after cancellation")
			}
			events := fixture.eventSnapshot()
			serveIndex, closeIndex := eventIndex(events, "serve-joined"), eventIndex(events, "engine-closed")
			if serveIndex < 0 || closeIndex <= serveIndex {
				t.Fatalf("serve/close lifecycle events = %v, want serve joined before checked engine close", events)
			}
		})
	}
}

func waitForPublisherFixtureBarrier(t *testing.T, barrierReached <-chan string, event string) {
	t.Helper()
	timer := time.NewTimer(publisherFixtureWaitLimit)
	defer timer.Stop()
	for {
		select {
		case got := <-barrierReached:
			if got == event {
				return
			}
			if event == "payload-get:"+publisherFixturePath &&
				got == "propfind:/remote.php/dav/files/fixture/" {
				continue
			}
			t.Fatalf("fixture barrier event = %q while waiting for %q", got, event)
		case <-timer.C:
			t.Fatalf("timed out waiting for fixture barrier %q", event)
		}
	}
}

func waitForPublisherFixtureCompletion(
	t *testing.T,
	session *publisherRecoverySession,
	path string,
) (state.Work, bool, []byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
	defer cancel()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		work, found, content, err := session.inspectPublication(ctx, path)
		if err != nil {
			return work, found, nil, fmt.Errorf("inspect publication state while engine is open: %w", err)
		}
		if !found && bytes.Equal(content, publisherFixturePayload) {
			return work, found, content, nil
		}
		select {
		case <-ctx.Done():
			return work, found, content, fmt.Errorf("timed out waiting for durable publication; work=%+v found=%v", work, found)
		case <-ticker.C:
		}
	}
}

func eventIndex(events []string, event string) int {
	for i, got := range events {
		if got == event {
			return i
		}
	}
	return -1
}

func TestPublisherRecoveryFixtureMultiFile(t *testing.T) {
	const davRoot = "/remote.php/dav/files/fixture"
	files := []publisherFixtureFile{
		{path: "alpha.bin", payload: []byte("alpha fixture bytes"), etag: `"alpha-v1"`, modified: "Wed, 21 Oct 2015 07:28:00 GMT"},
		{path: "beta.bin", payload: []byte("beta has different bytes"), etag: `"beta-v2"`, modified: "Thu, 22 Oct 2015 08:29:00 GMT"},
		{path: "release.bin", payload: []byte("release only after barrier"), etag: `"release-v3"`, modified: "Fri, 23 Oct 2015 09:30:00 GMT"},
		{path: "cancel.bin", payload: []byte("cancellation keeps this withheld"), etag: `"cancel-v4"`, modified: "Sat, 24 Oct 2015 10:31:00 GMT"},
	}
	fixture := newPublisherRecoveryFixtureWithFiles(t, 1, files)
	client := fixture.server.Client()

	propfind, err := http.NewRequest("PROPFIND", fixture.server.URL+davRoot+"/", nil)
	if err != nil {
		t.Fatalf("create fixture PROPFIND request: %v", err)
	}
	propfind.Header.Set("Depth", "1")
	listingResponse, err := client.Do(propfind)
	if err != nil {
		t.Fatalf("request fixture listing: %v", err)
	}
	listingData, readErr := io.ReadAll(listingResponse.Body)
	closeErr := listingResponse.Body.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read fixture listing: read=%v close=%v", readErr, closeErr)
	}
	if listingResponse.StatusCode != http.StatusMultiStatus {
		t.Fatalf("PROPFIND status = %d, want %d", listingResponse.StatusCode, http.StatusMultiStatus)
	}
	var listing struct {
		Responses []struct {
			Href     string `xml:"href"`
			Propstat []struct {
				Prop struct {
					ETag          string `xml:"getetag"`
					ContentLength string `xml:"getcontentlength"`
					LastModified  string `xml:"getlastmodified"`
				} `xml:"prop"`
			} `xml:"propstat"`
		} `xml:"response"`
	}
	if err := xml.Unmarshal(listingData, &listing); err != nil {
		t.Fatalf("parse fixture listing XML: %v", err)
	}
	if len(listing.Responses) != len(files)+1 {
		t.Fatalf("PROPFIND response count = %d, want directory plus %d files", len(listing.Responses), len(files))
	}
	listed := make(map[string]struct {
		etag     string
		length   string
		modified string
	}, len(files))
	for _, response := range listing.Responses {
		if response.Href == davRoot+"/" {
			continue
		}
		if len(response.Propstat) != 1 {
			t.Fatalf("listing entry %q has %d propstats, want 1", response.Href, len(response.Propstat))
		}
		prop := response.Propstat[0].Prop
		if _, duplicate := listed[response.Href]; duplicate {
			t.Fatalf("duplicate listing entry %q", response.Href)
		}
		listed[response.Href] = struct {
			etag     string
			length   string
			modified string
		}{etag: prop.ETag, length: prop.ContentLength, modified: prop.LastModified}
	}
	if len(listed) != len(files) {
		t.Fatalf("listing has %d distinct files, want %d", len(listed), len(files))
	}
	for _, file := range files {
		href := davRoot + "/" + file.path
		metadata, ok := listed[href]
		if !ok {
			t.Fatalf("PROPFIND omitted configured file %q", href)
		}
		if metadata.etag != file.etag || metadata.length != fmt.Sprint(len(file.payload)) ||
			metadata.modified != file.modified {
			t.Errorf("listing metadata for %q = %+v, want etag=%q length=%d modified=%q",
				href, metadata, file.etag, len(file.payload), file.modified)
		}
	}

	releasePath, cancelPath := "release.bin", "cancel.bin"
	releaseBody := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(releaseBody) })
	barriers := make(chan string, 8)
	fixture.setBarrier(func(ctx context.Context, event string) {
		if !strings.HasPrefix(event, "payload-get:") {
			return
		}
		select {
		case barriers <- event:
		default:
		}
		switch strings.TrimPrefix(event, "payload-get:") {
		case releasePath:
			select {
			case <-releaseBody:
			case <-ctx.Done():
			}
		case cancelPath:
			<-ctx.Done()
		}
	})

	readAndCheck := func(file publisherFixtureFile) {
		t.Helper()
		response := publisherFixtureGET(t, client, fixture.server.URL, davRoot, file)
		body, err := io.ReadAll(response.Body)
		closeErr := response.Body.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("read %s response: read=%v close=%v", file.path, err, closeErr)
		}
		if !bytes.Equal(body, file.payload) {
			t.Errorf("GET %s bytes = %q, want %q", file.path, body, file.payload)
		}
		awaitPublisherFixtureSignal(t, fixture.getDone, file.path, "handler completion")
		if got := fixture.payloadGETCount(file.path); got != 1 {
			t.Errorf("GET count for %s = %d, want exactly 1", file.path, got)
		}
		awaitPublisherFixtureSignal(t, barriers, "payload-get:"+file.path, "payload barrier callback")
	}
	readAndCheck(files[0])
	readAndCheck(files[1])

	releaseResponse := publisherFixtureGET(t, client, fixture.server.URL, davRoot, files[2])
	defer func() {
		if err := releaseResponse.Body.Close(); err != nil {
			t.Errorf("close released response body: %v", err)
		}
	}()
	awaitPublisherFixtureSignal(t, barriers, "payload-get:"+releasePath, "release barrier")
	releaseRead := make(chan struct {
		body []byte
		err  error
	}, 1)
	go func() {
		body, err := io.ReadAll(releaseResponse.Body)
		releaseRead <- struct {
			body []byte
			err  error
		}{body: body, err: err}
	}()
	select {
	case got := <-releaseRead:
		t.Fatalf("release response completed before release: body=%q err=%v", got.body, got.err)
	default:
	}
	releaseOnce.Do(func() { close(releaseBody) })
	released := awaitPublisherFixtureResult(t, releaseRead, "released response")
	if released.err != nil || !bytes.Equal(released.body, files[2].payload) {
		t.Fatalf("released response body=%q err=%v, want %q", released.body, released.err, files[2].payload)
	}
	awaitPublisherFixtureSignal(t, fixture.getDone, releasePath, "handler completion")
	if got := fixture.payloadGETCount(releasePath); got != 1 {
		t.Errorf("GET count for %s = %d, want exactly 1", releasePath, got)
	}

	cancelCtx, cancelRequest := context.WithCancel(context.Background())
	defer cancelRequest()
	cancelResponse := publisherFixtureGETWithContext(t, cancelCtx, client, fixture.server.URL, davRoot, files[3])
	defer func() {
		if err := cancelResponse.Body.Close(); err != nil {
			t.Errorf("close canceled response body: %v", err)
		}
	}()
	awaitPublisherFixtureSignal(t, barriers, "payload-get:"+cancelPath, "cancellation barrier")
	cancelRead := make(chan error, 1)
	go func() {
		_, err := io.ReadAll(cancelResponse.Body)
		cancelRead <- err
	}()
	cancelRequest()
	readErr = awaitPublisherFixtureResult(t, cancelRead, "canceled response")
	if readErr == nil {
		t.Fatal("canceled response body read succeeded while payload remained behind its barrier")
	}
	awaitPublisherFixtureSignal(t, fixture.getDone, cancelPath, "canceled handler completion")
	if got := fixture.payloadGETCount(cancelPath); got != 1 {
		t.Errorf("GET count for %s = %d, want exactly 1", cancelPath, got)
	}

	unknown, err := http.NewRequest(http.MethodGet, fixture.server.URL+davRoot+"/unknown.bin", nil)
	if err != nil {
		t.Fatalf("create unknown-path request: %v", err)
	}
	unknownResponse, err := client.Do(unknown)
	if err != nil {
		t.Fatalf("request unknown fixture path: %v", err)
	}
	_, _ = io.Copy(io.Discard, unknownResponse.Body)
	_ = unknownResponse.Body.Close()
	if unknownResponse.StatusCode != http.StatusNotFound {
		t.Errorf("unknown path status = %d, want %d", unknownResponse.StatusCode, http.StatusNotFound)
	}
	for _, file := range files {
		wantCount := 1
		if got := fixture.payloadGETCount(file.path); got != wantCount {
			t.Errorf("isolated GET count for %s = %d, want %d", file.path, got, wantCount)
		}
	}
}

func publisherFixtureGET(
	t *testing.T,
	client *http.Client,
	serverURL string,
	davRoot string,
	file publisherFixtureFile,
) *http.Response {
	t.Helper()
	return publisherFixtureGETWithContext(t, context.Background(), client, serverURL, davRoot, file)
}

func publisherFixtureGETWithContext(
	t *testing.T,
	ctx context.Context,
	client *http.Client,
	serverURL string,
	davRoot string,
	file publisherFixtureFile,
) *http.Response {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, serverURL+davRoot+"/"+file.path, nil)
	if err != nil {
		t.Fatalf("create GET request for %s: %v", file.path, err)
	}
	request.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("fixture:"+publisherFixtureSecret)))
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("GET %s: %v", file.path, err)
	}
	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()
		t.Fatalf("GET %s status = %d, want %d", file.path, response.StatusCode, http.StatusOK)
	}
	if response.Header.Get("ETag") != file.etag ||
		response.Header.Get("Last-Modified") != file.modified ||
		response.Header.Get("Content-Length") != fmt.Sprint(len(file.payload)) ||
		response.Header.Get("Accept-Ranges") != "bytes" ||
		response.Header.Get("Content-Type") != "application/octet-stream" {
		_ = response.Body.Close()
		t.Fatalf("GET %s headers = %v; want etag=%q modified=%q length=%d ranges=bytes content-type=application/octet-stream",
			file.path, response.Header, file.etag, file.modified, len(file.payload))
	}
	return response
}

func awaitPublisherFixtureSignal[T comparable](t *testing.T, signals <-chan T, want T, name string) {
	t.Helper()
	timer := time.NewTimer(publisherFixtureWaitLimit)
	defer timer.Stop()
	select {
	case got := <-signals:
		if got != want {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
	case <-timer.C:
		t.Fatalf("timed out waiting for %s %v", name, want)
	}
}

func awaitPublisherFixtureResult[T any](t *testing.T, results <-chan T, name string) T {
	t.Helper()
	timer := time.NewTimer(publisherFixtureWaitLimit)
	defer timer.Stop()
	select {
	case result := <-results:
		return result
	case <-timer.C:
		t.Fatalf("timed out waiting for %s", name)
		var zero T
		return zero
	}
}
