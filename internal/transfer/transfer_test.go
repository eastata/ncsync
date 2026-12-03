package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
)

func TestProcessVerifiesAndPublishesPrivateTransfer(t *testing.T) {
	data := []byte("verified payload")
	checksum := sha256.Sum256(data)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("If-Match") != `"version-1"` || r.Header.Get("Accept-Encoding") != "identity" {
			t.Errorf("unexpected GET: method=%q if-match=%q encoding=%q", r.Method, r.Header.Get("If-Match"), r.Header.Get("Accept-Encoding"))
		}
		w.Header().Set("ETag", `"version-1"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	}))
	defer server.Close()
	transferer, repo, stager, published := newFixture(t, server)
	entry := observedFile(data, true, `"version-1"`, "SHA256:"+hex.EncodeToString(checksum[:]))
	if err := transferer.Process(context.Background(), entry); err != nil {
		t.Fatal(err)
	}
	if len(published.entries) != 1 || !bytes.Equal(published.data, data) {
		t.Fatalf("published files=%d bytes=%q", len(published.entries), published.data)
	}
	got := published.entries[0]
	if !got.Owned || !got.RemoteSizeKnown || got.RemoteSize != int64(len(data)) || got.Validator != entry.Validator || !bytes.Equal(got.Digest, checksum[:]) {
		t.Fatalf("published metadata = %+v", got)
	}
	if _, exists, err := repo.GetCheckpoint(context.Background(), entry.Path); err != nil || exists {
		t.Fatalf("completed checkpoint remains: exists=%v err=%v", exists, err)
	}
	if len(stager.files) != 0 {
		t.Fatalf("staging artifacts remain: %d", len(stager.files))
	}
}

func TestProcessResumesOnlyTheDurableVerifiedPrefix(t *testing.T) {
	data := []byte("0123456789abcdef")
	var mu sync.Mutex
	requests := 0
	var ranges []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		call := requests
		ranges = append(ranges, r.Header.Get("Range"))
		mu.Unlock()
		w.Header().Set("ETag", `"version-1"`)
		if call == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			if _, err := w.Write(data[:5]); err != nil {
				return
			}
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			return
		}
		offset, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Range"), "bytes="), "-"))
		if err != nil || offset != 5 {
			t.Errorf("range offset = %q, err=%v", r.Header.Get("Range"), err)
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, len(data)-1, len(data)))
		w.Header().Set("Content-Length", strconv.Itoa(len(data)-offset))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[offset:])
	}))
	defer server.Close()
	transferer, _, _, published := newFixture(t, server)
	entry := observedFile(data, true, `"version-1"`, "")
	if err := transferer.Process(context.Background(), entry); err == nil {
		t.Fatal("first truncated response unexpectedly succeeded")
	}
	if err := transferer.Process(context.Background(), entry); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotRanges := append([]string(nil), ranges...)
	mu.Unlock()
	if requests != 2 || gotRanges[0] != "" || gotRanges[1] != "bytes=5-" {
		t.Fatalf("requests=%d Range headers=%q", requests, gotRanges)
	}
	if !bytes.Equal(published.data, data) {
		t.Fatalf("resumed bytes = %q, want %q", published.data, data)
	}
}

func TestIgnoredRangeRestartsWithoutMixingVersions(t *testing.T) {
	data := []byte("content from one immutable version")
	var mu sync.Mutex
	var ranges []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ranges = append(ranges, r.Header.Get("Range"))
		call := len(ranges)
		mu.Unlock()
		w.Header().Set("ETag", `"version-1"`)
		if call == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			_, _ = w.Write(data[:7])
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data) // deliberately ignores the resumed Range request
	}))
	defer server.Close()
	transferer, _, _, published := newFixture(t, server)
	entry := observedFile(data, true, `"version-1"`, "")
	if err := transferer.Process(context.Background(), entry); err == nil {
		t.Fatal("first truncated response unexpectedly succeeded")
	}
	if err := transferer.Process(context.Background(), entry); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotRanges := append([]string(nil), ranges...)
	mu.Unlock()
	if len(gotRanges) != 3 || gotRanges[0] != "" || gotRanges[1] != "bytes=7-" || gotRanges[2] != "" {
		t.Fatalf("Range requests = %q", gotRanges)
	}
	if !bytes.Equal(published.data, data) {
		t.Fatalf("ignored Range produced %q, want %q", published.data, data)
	}
}

func TestInvalidResumeRangesDiscardCheckpointWithoutPublishing(t *testing.T) {
	for _, invalid := range []struct {
		name  string
		etag  string
		start int
		total int
	}{
		{name: "validator", etag: `"version-2"`, start: 4, total: 10},
		{name: "offset", etag: `"version-1"`, start: 3, total: 10},
		{name: "total", etag: `"version-1"`, start: 4, total: 11},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			data := []byte("0123456789")
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests++
				if requests == 1 {
					w.Header().Set("ETag", `"version-1"`)
					w.Header().Set("Content-Length", strconv.Itoa(len(data)))
					_, _ = w.Write(data[:4])
					if flusher, ok := w.(http.Flusher); ok {
						flusher.Flush()
					}
					return
				}
				w.Header().Set("ETag", invalid.etag)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", invalid.start, len(data)-1, invalid.total))
				w.Header().Set("Content-Length", strconv.Itoa(len(data)-invalid.start))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(data[invalid.start:])
			}))
			defer server.Close()
			transferer, repo, _, published := newFixture(t, server)
			entry := observedFile(data, true, `"version-1"`, "")
			if err := transferer.Process(context.Background(), entry); err == nil {
				t.Fatal("truncated initial response unexpectedly succeeded")
			}
			if err := transferer.Process(context.Background(), entry); err == nil {
				t.Fatal("invalid range response unexpectedly succeeded")
			}
			if len(published.entries) != 0 || string(published.data) != "previous complete version" {
				t.Fatalf("invalid range changed publication: entries=%d data=%q", len(published.entries), published.data)
			}
			if _, exists, err := repo.GetCheckpoint(context.Background(), entry.Path); err != nil || exists {
				t.Fatalf("invalid range checkpoint remains: exists=%v err=%v", exists, err)
			}
		})
	}
}

func TestCancellationCheckpointsVerifiedPrefixAndAllowsRestart(t *testing.T) {
	data := []byte("cancellation-resume")
	started := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"version-1"`)
		if r.Header.Get("Range") == "" {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			_, _ = w.Write(data[:4])
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			once.Do(func() { close(started) })
			<-r.Context().Done()
			return
		}
		if r.Header.Get("Range") != "bytes=4-" {
			t.Errorf("resumed Range = %q", r.Header.Get("Range"))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 4-%d/%d", len(data)-1, len(data)))
		w.Header().Set("Content-Length", strconv.Itoa(len(data)-4))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[4:])
	}))
	defer server.Close()
	transferer, repo, stager, published := newFixture(t, server)
	entry := observedFile(data, true, `"version-1"`, "")
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- transferer.Process(ctx, entry) }()
	<-started
	deadline := time.After(3 * time.Second)
	for {
		stager.mu.Lock()
		ref := stager.refs[entry.Path]
		written := len(stager.files[ref])
		stager.mu.Unlock()
		if written >= 4 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("transfer did not stage response bytes before cancellation")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled transfer error = %v", err)
	}
	checkpoint, found, err := repo.GetCheckpoint(context.Background(), entry.Path)
	if err != nil || !found || checkpoint.Offset != 4 {
		t.Fatalf("canceled transfer checkpoint=%+v found=%v err=%v", checkpoint, found, err)
	}
	if err := transferer.Process(context.Background(), entry); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(published.data, data) {
		t.Fatalf("restarted transfer data=%q", published.data)
	}
}

func TestUnknownSizeUsesBoundedOneShotAndStillPublishesEmptyFiles(t *testing.T) {
	for _, test := range []struct {
		name      string
		data      []byte
		validator string
		ifMatch   string
	}{
		{name: "empty with no validator", data: nil},
		{name: "unknown size with weak validator", data: []byte("length omitted at listing"), validator: `W/"weak"`},
		{name: "unknown size with strong validator", data: []byte("length omitted at listing"), validator: `"strong-but-no-size"`, ifMatch: `"strong-but-no-size"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Range") != "" || r.Header.Get("If-Match") != test.ifMatch {
					t.Errorf("reduced-assurance request Range=%q If-Match=%q", r.Header.Get("Range"), r.Header.Get("If-Match"))
				}
				w.Header().Set("Transfer-Encoding", "chunked")
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
				_, _ = w.Write(test.data)
			}))
			defer server.Close()
			transferer, _, _, published := newFixture(t, server)
			entry := state.Entry{Path: "unknown", Kind: state.EntryFile, Validator: test.validator, RemoteSize: 0, RemoteSizeKnown: false}
			if err := transferer.Process(context.Background(), entry); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(published.data, test.data) || !published.entries[0].RemoteSizeKnown || published.entries[0].RemoteSize != int64(len(test.data)) {
				t.Fatalf("published unknown-size data=%q metadata=%+v", published.data, published.entries)
			}
		})
	}
}

func TestHealthySlowResponseCanOutlastPerReadIdleTimeout(t *testing.T) {
	data := []byte("slow")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		for _, value := range data {
			time.Sleep(40 * time.Millisecond)
			if _, err := w.Write([]byte{value}); err != nil {
				return
			}
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		}
	}))
	defer server.Close()
	transferer, _, _, published := newFixtureWithIdle(t, server, 75*time.Millisecond)
	if err := transferer.Process(context.Background(), observedFile(data, true, "", "")); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(published.data, data) {
		t.Fatalf("slow transfer data=%q", published.data)
	}
}

func TestInvalidChecksumAndValidatorNeverPublish(t *testing.T) {
	for _, test := range []struct {
		name      string
		etag      string
		checksum  string
		wantBytes []byte
	}{
		{name: "checksum", etag: `"version-1"`, checksum: "SHA256:" + strings.Repeat("0", 64), wantBytes: []byte("actual")},
		{name: "validator", etag: `"different"`, wantBytes: []byte("actual")},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("ETag", test.etag)
				w.Header().Set("Content-Length", strconv.Itoa(len(test.wantBytes)))
				_, _ = w.Write(test.wantBytes)
			}))
			defer server.Close()
			transferer, repo, _, published := newFixture(t, server)
			entry := observedFile(test.wantBytes, true, `"version-1"`, test.checksum)
			if err := transferer.Process(context.Background(), entry); err == nil {
				t.Fatal("invalid transfer unexpectedly succeeded")
			}
			if len(published.entries) != 0 {
				t.Fatalf("invalid content was published: %+v", published.entries)
			}
			if string(published.data) != "previous complete version" {
				t.Fatalf("invalid transfer replaced previous content: %q", published.data)
			}
			if _, exists, err := repo.GetCheckpoint(context.Background(), entry.Path); err != nil || exists {
				t.Fatalf("invalid checkpoint remains: exists=%v err=%v", exists, err)
			}
		})
	}
}

func newFixture(t *testing.T, server *httptest.Server) (*Transferer, *testRepository, *testStager, *testPublisher) {
	return newFixtureWithIdle(t, server, 3*time.Second)
}

func newFixtureWithIdle(t *testing.T, server *httptest.Server, idle time.Duration) (*Transferer, *testRepository, *testStager, *testPublisher) {
	t.Helper()
	plan := resource.Plan{Workers: 2, MemoryReservations: 1 << 20, StagingBytes: 8 << 30, StagingInodes: 8,
		Requests: 3, DataRequests: 2, Sockets: 3, Descriptors: 64, Queue: 4}
	admission := resource.NewAdmission(plan)
	client, err := dav.New(dav.Options{BaseURL: server.URL, User: "user", Password: "fixture", IdleTimeout: idle, Admission: admission})
	if err != nil {
		t.Fatal(err)
	}
	repo := &testRepository{checkpoints: make(map[string]state.Checkpoint), identity: state.Identity{
		MirrorID: "mirror-identity", SourceURL: "https://cloud.invalid", Account: "user", RemoteRoot: "root",
	}}
	stager := &testStager{repo: repo, files: make(map[string][]byte), refs: make(map[string]string)}
	publisher := &testPublisher{repo: repo, stager: stager, data: []byte("previous complete version")}
	transferer, err := New(client, repo, stager, publisher, Options{Admission: admission})
	if err != nil {
		t.Fatal(err)
	}
	return transferer, repo, stager, publisher
}

func observedFile(data []byte, known bool, validator, checksum string) state.Entry {
	return state.Entry{Path: "dir/file.bin", Kind: state.EntryFile, Validator: validator,
		RemoteSize: int64(len(data)), RemoteSizeKnown: known, RemoteChecksum: checksum, ModifiedUnixNano: 17}
}

type testRepository struct {
	mu          sync.Mutex
	checkpoints map[string]state.Checkpoint
	identity    state.Identity
}

func (r *testRepository) Identity() state.Identity { return r.identity }

func (r *testRepository) GetCheckpoint(_ context.Context, path string) (state.Checkpoint, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	checkpoint, ok := r.checkpoints[path]
	checkpoint.Digest = append([]byte(nil), checkpoint.Digest...)
	return checkpoint, ok, nil
}

func (r *testRepository) setCheckpoint(checkpoint state.Checkpoint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if current, ok := r.checkpoints[checkpoint.Path]; !ok || current.ArtifactRef != checkpoint.ArtifactRef {
		return errors.New("checkpoint ownership changed")
	}
	checkpoint.Digest = append([]byte(nil), checkpoint.Digest...)
	r.checkpoints[checkpoint.Path] = checkpoint
	return nil
}

func (r *testRepository) createCheckpoint(checkpoint state.Checkpoint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.checkpoints[checkpoint.Path]; exists {
		return errors.New("checkpoint already exists")
	}
	r.checkpoints[checkpoint.Path] = checkpoint
	return nil
}

func (r *testRepository) deleteCheckpoint(path, ref string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if checkpoint, ok := r.checkpoints[path]; ok && checkpoint.ArtifactRef == ref {
		delete(r.checkpoints, path)
	}
	return nil
}

type testStager struct {
	repo  *testRepository
	mu    sync.Mutex
	next  int
	files map[string][]byte
	refs  map[string]string
}

func (s *testStager) Create(_ context.Context, owner staging.Owner, _ int64) (Artifact, error) {
	s.mu.Lock()
	s.next++
	ref := fmt.Sprintf("control/staging/%032x", s.next)
	s.files[ref] = nil
	s.refs[owner.Path] = ref
	s.mu.Unlock()
	if err := s.repo.createCheckpoint(state.Checkpoint{Path: owner.Path, SourceIdentity: owner.SourceIdentity, Validator: owner.Validator, ArtifactRef: ref}); err != nil {
		return nil, err
	}
	return &testArtifact{stager: s, repo: s.repo, owner: owner, ref: ref}, nil
}

func (s *testStager) ResumeOwned(_ context.Context, owner staging.Owner, size int64) (Artifact, error) {
	checkpoint, exists, _ := s.repo.GetCheckpoint(context.Background(), owner.Path)
	if !exists || checkpoint.SourceIdentity != owner.SourceIdentity || checkpoint.Validator != owner.Validator || checkpoint.Offset < 0 || checkpoint.Offset > size {
		return nil, staging.ErrArtifact
	}
	s.mu.Lock()
	data := append([]byte(nil), s.files[checkpoint.ArtifactRef]...)
	if int64(len(data)) < checkpoint.Offset {
		s.mu.Unlock()
		return nil, staging.ErrArtifact
	}
	data = data[:checkpoint.Offset]
	if checkpoint.Offset > 0 {
		digest := sha256.Sum256(data)
		if !bytes.Equal(digest[:], checkpoint.Digest) {
			s.mu.Unlock()
			return nil, staging.ErrArtifact
		}
	}
	s.files[checkpoint.ArtifactRef] = data
	s.mu.Unlock()
	return &testArtifact{stager: s, repo: s.repo, owner: owner, ref: checkpoint.ArtifactRef, writeAt: int(checkpoint.Offset)}, nil
}

func (s *testStager) DiscardOwned(_ context.Context, path string) error {
	s.mu.Lock()
	ref := s.refs[path]
	delete(s.refs, path)
	delete(s.files, ref)
	s.mu.Unlock()
	return s.repo.deleteCheckpoint(path, ref)
}

type testArtifact struct {
	stager  *testStager
	repo    *testRepository
	owner   staging.Owner
	ref     string
	writeAt int
	readAt  int
	closed  bool
}

func (a *testArtifact) Ref() string { return a.ref }

func (a *testArtifact) Write(ctx context.Context, payload []byte) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if a.closed {
		return 0, errors.New("closed artifact")
	}
	a.stager.mu.Lock()
	defer a.stager.mu.Unlock()
	data := a.stager.files[a.ref]
	if a.writeAt != len(data) {
		return 0, errors.New("write offset differs from staged length")
	}
	a.stager.files[a.ref] = append(data, payload...)
	a.writeAt += len(payload)
	return len(payload), nil
}

func (a *testArtifact) Read(payload []byte) (int, error) {
	a.stager.mu.Lock()
	defer a.stager.mu.Unlock()
	data := a.stager.files[a.ref]
	if a.readAt == len(data) {
		return 0, io.EOF
	}
	n := copy(payload, data[a.readAt:])
	a.readAt += n
	return n, nil
}

func (a *testArtifact) SyncCheckpoint(_ context.Context, digest []byte) error {
	a.stager.mu.Lock()
	length := len(a.stager.files[a.ref])
	a.stager.mu.Unlock()
	return a.repo.setCheckpoint(state.Checkpoint{Path: a.owner.Path, SourceIdentity: a.owner.SourceIdentity,
		Validator: a.owner.Validator, Offset: int64(length), Digest: append([]byte(nil), digest...), ArtifactRef: a.ref})
}

func (a *testArtifact) Close() error {
	a.closed = true
	return nil
}

type testPublisher struct {
	repo    *testRepository
	stager  *testStager
	entries []state.Entry
	data    []byte
}

func (p *testPublisher) PublishFile(_ context.Context, entry state.Entry, ref string) error {
	p.stager.mu.Lock()
	p.data = append([]byte(nil), p.stager.files[ref]...)
	delete(p.stager.files, ref)
	delete(p.stager.refs, entry.Path)
	p.stager.mu.Unlock()
	p.entries = append(p.entries, entry)
	return p.repo.deleteCheckpoint(entry.Path, ref)
}

var _ io.Reader = (*testArtifact)(nil)
