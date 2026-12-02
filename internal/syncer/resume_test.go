package syncer_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/dav"
	"ncsync/internal/state"
	"ncsync/internal/syncer"
)

type resumeFixture struct {
	mu          sync.Mutex
	data        []byte
	requests    []string
	first       bool
	ignoreRange bool
}

func (f *resumeFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "PROPFIND" {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		// Fixture writes may meet client cancellation; the client assertions verify the received data.
		_, _ = fmt.Fprint(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns"><d:response><d:href>/remote.php/dav/files/alice/</d:href><d:propstat><d:prop><d:getetag>"root-v1"</d:getetag><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)
		if r.Header.Get("Depth") == "1" {
			sum := sha256.Sum256(f.data)
			_, _ = fmt.Fprintf(w, `<d:response><d:href>/remote.php/dav/files/alice/large.bin</d:href><d:propstat><d:prop><d:getetag>"file-v1"</d:getetag><d:getcontentlength>%d</d:getcontentlength><d:getlastmodified>%s</d:getlastmodified><d:resourcetype/><oc:checksums><oc:checksum>SHA256:%s</oc:checksum></oc:checksums></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, len(f.data), time.Unix(1_700_000_000, 0).UTC().Format(http.TimeFormat), hex.EncodeToString(sum[:]))
		}
		_, _ = fmt.Fprint(w, `</d:multistatus>`)
		return
	}
	if r.Method != "GET" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	f.mu.Lock()
	data := f.data
	first := f.first
	ignoreRange := f.ignoreRange
	if first {
		f.first = false
	}
	rangeHeader := r.Header.Get("Range")
	f.requests = append(f.requests, rangeHeader)
	f.mu.Unlock()
	if r.Header.Get("If-Match") != `"file-v1"` {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	w.Header().Set("ETag", `"file-v1"`)
	if rangeHeader != "" && !ignoreRange {
		offset, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(rangeHeader, "bytes="), "-"), 10, 64)
		if err != nil || offset < 0 || offset >= int64(len(data)) {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		remaining := data[offset:]
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, len(data)-1, len(data)))
		w.Header().Set("Content-Length", strconv.Itoa(len(remaining)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(remaining)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if first {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data[:len(data)/3])
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		return // deliberate early close against the declared full Content-Length
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func TestIgnoredRangeRestartsFromZero(t *testing.T) {
	data := make([]byte, 1<<20)
	for i := range data {
		data[i] = byte(i % 239)
	}
	fixture := &resumeFixture{data: data, first: true}
	srv := httptest.NewServer(fixture)
	defer srv.Close()
	root := t.TempDir()
	dest, statePath := filepath.Join(root, "data"), filepath.Join(root, "state", "sync.state")
	cfg := &config.Config{URL: srv.URL, User: "alice", Password: "secret", Dest: dest, StatePath: statePath, Downloads: 1, Listers: 1, IdleTimeout: 5 * time.Second, Resume: true, ResumeMinBytes: 1, Verify: false}
	newSession := func() (*syncer.Syncer, *state.Store) {
		t.Helper()
		client, err := dav.New(dav.Options{BaseURL: cfg.URL, User: cfg.User, Password: cfg.Password, Conns: 2, IdleTimeout: cfg.IdleTimeout})
		if err != nil {
			t.Fatal(err)
		}
		st, err := state.Open(cfg.StatePath)
		if err != nil {
			t.Fatal(err)
		}
		return syncer.New(cfg, client, st, slog.New(slog.NewTextHandler(io.Discard, nil))), st
	}
	first, st := newSession()
	if err := first.Run(context.Background()); err == nil {
		t.Fatal("first transfer should be interrupted")
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	fixture.mu.Lock()
	fixture.ignoreRange = true
	fixture.mu.Unlock()
	second, st := newSession()
	if err := second.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "large.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Fatal("ignored Range response was appended instead of replacing from byte zero")
	}
	fixture.mu.Lock()
	requests := append([]string(nil), fixture.requests...)
	fixture.mu.Unlock()
	if len(requests) != 2 || requests[0] != "" || !strings.HasPrefix(requests[1], "bytes=") {
		t.Fatalf("GET ranges = %#v", requests)
	}
}

func TestLargeDownloadResumesAfterRecreatedSession(t *testing.T) {
	data := make([]byte, 3<<20)
	for i := range data {
		data[i] = byte((i*31 + 7) % 251)
	}
	fixture := &resumeFixture{data: data, first: true}
	srv := httptest.NewServer(fixture)
	defer srv.Close()
	root := t.TempDir()
	dest := filepath.Join(root, "data")
	statePath := filepath.Join(root, "state", "sync.state")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	old := []byte("previous complete version")
	if err := os.WriteFile(filepath.Join(dest, "large.bin"), old, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{URL: srv.URL, User: "alice", Password: "secret", Dest: dest, StatePath: statePath, Downloads: 1, Listers: 1, IdleTimeout: 5 * time.Second, Resume: true, ResumeMinBytes: 1, Verify: true}
	newSession := func() (*syncer.Syncer, *state.Store) {
		t.Helper()
		client, err := dav.New(dav.Options{BaseURL: cfg.URL, User: cfg.User, Password: cfg.Password, Conns: 2, IdleTimeout: cfg.IdleTimeout})
		if err != nil {
			t.Fatal(err)
		}
		st, err := state.Open(cfg.StatePath)
		if err != nil {
			t.Fatal(err)
		}
		return syncer.New(cfg, client, st, slog.New(slog.NewTextHandler(io.Discard, nil))), st
	}
	first, store := newSession()
	if err := first.Run(context.Background()); err == nil {
		t.Fatal("first transfer should be interrupted")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dest, "large.bin")); err != nil || string(got) != string(old) {
		t.Fatalf("previous destination changed: %q err=%v", got, err)
	}
	second, store := newSession()
	if err := second.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "large.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Fatal("published file differs from remote content")
	}
	info, err := os.Stat(filepath.Join(dest, "large.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if info.ModTime().Unix() != 1_700_000_000 {
		t.Fatalf("mtime = %d", info.ModTime().Unix())
	}
	checkStore, err := state.Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if entry, ok := checkStore.Get("large.bin"); !ok {
		t.Fatal("completed file was not committed to state")
	} else if entry.HTTPETag != `"file-v1"` {
		t.Fatalf("raw ETag state = %q", entry.HTTPETag)
	}
	if _, ok := checkStore.Get(""); !ok {
		t.Fatal("successful root directory was not committed")
	}
	if err := checkStore.Close(); err != nil {
		t.Fatal(err)
	}
	fixture.mu.Lock()
	requests := append([]string(nil), fixture.requests...)
	fixture.mu.Unlock()
	if len(requests) != 2 || requests[0] != "" || !strings.HasPrefix(requests[1], "bytes=") {
		t.Fatalf("GET ranges = %#v, want initial GET then resumed range", requests)
	}
	offset, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(requests[1], "bytes="), "-"), 10, 64)
	if err != nil || offset <= 0 || offset >= int64(len(data)) {
		t.Fatalf("resume offset = %d, err=%v", offset, err)
	}
	ents, err := os.ReadDir(dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 1 || ents[0].Name() != "large.bin" {
		t.Fatalf("resume artifacts remain: %v", ents)
	}
}
