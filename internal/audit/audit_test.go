package audit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/resource"
	"ncsync/internal/state"
)

func TestLocalScrubDetectsSameSizeCorruptionAndQueuesNormalWork(t *testing.T) {
	good := []byte("same-size-content")
	bad := []byte("wrong-size-content")
	repository := newAuditRepository(state.Entry{Path: "owned.bin", Kind: state.EntryFile, Owned: true, Digest: sum(good), RemoteSize: int64(len(good)), RemoteSizeKnown: true})
	files := fakeLocalFiles{"owned.bin": &fakeLocalFile{Reader: bytes.NewReader(bad), info: fakeInfo{size: int64(len(bad)), modified: time.Unix(100, 0)}}}
	remote := &fakeAuditRemote{contents: map[string][]byte{"owned.bin": good}}
	auditor := newTestAuditor(t, repository, files, remote, 1)

	result, err := auditor.RunBatch(context.Background(), state.AuditLocal)
	if err != nil {
		t.Fatal(err)
	}
	if result.RepairsQueued != 1 || result.Missed != 1 || !repository.queued["owned.bin"] {
		t.Fatalf("local audit result=%+v queued=%v", result, repository.queued)
	}
	if repository.progress[state.AuditLocal].LastComplete != 0 || repository.progress[state.AuditLocal].CycleMissed != 1 {
		t.Fatalf("corrupt bytes were reported as complete coverage: %+v", repository.progress[state.AuditLocal])
	}
}

func TestLocalScrubQueuesRepairForMissingOwnedFile(t *testing.T) {
	content := []byte("missing local bytes")
	entry := state.Entry{Path: "missing.bin", Kind: state.EntryFile, Owned: true, Digest: sum(content), RemoteSize: int64(len(content)), RemoteSizeKnown: true}
	repository := newAuditRepository(entry)
	auditor := newTestAuditor(t, repository, fakeLocalFiles{}, &fakeAuditRemote{contents: map[string][]byte{}}, 1)
	result, err := auditor.RunBatch(context.Background(), state.AuditLocal)
	if err != nil || result.RepairsQueued != 1 || !repository.queued[entry.Path] {
		t.Fatalf("missing owned file audit = %+v err=%v queued=%v", result, err, repository.queued)
	}
}

func TestRemoteAuditDetectsBytesChangedUnderUnchangedMetadata(t *testing.T) {
	oldBytes := []byte("same-length-old")
	newBytes := []byte("same-length-new")
	entry := state.Entry{Path: "unchanged-etag.bin", Kind: state.EntryFile, Owned: true, Digest: sum(oldBytes), Validator: `"unchanged"`, RemoteSize: int64(len(oldBytes)), RemoteSizeKnown: true, ModifiedUnixNano: 123}
	repository := newAuditRepository(entry)
	remote := &fakeAuditRemote{contents: map[string][]byte{entry.Path: newBytes}}
	auditor := newTestAuditor(t, repository, fakeLocalFiles{}, remote, 1)

	result, err := auditor.RunBatch(context.Background(), state.AuditRemote)
	if err != nil {
		t.Fatal(err)
	}
	if !remote.unconditional || remote.calls != 1 || result.RepairsQueued != 1 || !repository.queued[entry.Path] {
		t.Fatalf("remote audit did not perform and schedule an unconditional byte check: result=%+v remote=%+v repairs=%v", result, remote, repository.queued)
	}
}

func TestRemoteAuditRecordsInaccessibleItemAndContinuesFairly(t *testing.T) {
	content := []byte("remote-is-readable")
	repository := newAuditRepository(
		state.Entry{Path: "a-inaccessible", Kind: state.EntryFile, Owned: true, Digest: sum(content)},
		state.Entry{Path: "b-readable", Kind: state.EntryFile, Owned: true, Digest: sum(content)},
	)
	remote := &fakeAuditRemote{contents: map[string][]byte{"b-readable": content}}
	auditor := newTestAuditor(t, repository, fakeLocalFiles{}, remote, 2)
	result, err := auditor.RunBatch(context.Background(), state.AuditRemote)
	if err != nil {
		t.Fatal(err)
	}
	progress := repository.progress[state.AuditRemote]
	if result.Examined != 2 || result.Missed != 1 || progress.Cursor != "b-readable" || progress.CycleMissed != 1 || remote.calls != 2 {
		t.Fatalf("inaccessible source starved later audit work: result=%+v progress=%+v calls=%d", result, progress, remote.calls)
	}
}

func TestAuditCursorResumesFairlyAndRetainsMissedCoverage(t *testing.T) {
	content := []byte("correct")
	entries := []state.Entry{
		{Path: "a-missing", Kind: state.EntryFile, Owned: true, Digest: sum(content)},
		{Path: "b-valid", Kind: state.EntryFile, Owned: true, Digest: sum(content)},
	}
	repository := newAuditRepository(entries...)
	files := fakeLocalFiles{"b-valid": &fakeLocalFile{Reader: bytes.NewReader(content), info: fakeInfo{size: int64(len(content)), modified: time.Unix(200, 0)}}}
	remote := &fakeAuditRemote{contents: map[string][]byte{}}
	auditor := newTestAuditor(t, repository, files, remote, 1)

	first, err := auditor.RunBatch(context.Background(), state.AuditLocal)
	if err != nil || first.Examined != 1 {
		t.Fatalf("first batch = %+v, %v", first, err)
	}
	if progress := repository.progress[state.AuditLocal]; !progress.CursorValid || progress.Cursor != "a-missing" {
		t.Fatalf("first cursor was not durably advanced: %+v", progress)
	}
	// A new auditor instance models process restart; it must resume after the
	// persisted cursor rather than restarting at the first key.
	auditor = newTestAuditor(t, repository, files, remote, 1)
	second, err := auditor.RunBatch(context.Background(), state.AuditLocal)
	if err != nil || second.Examined != 1 {
		t.Fatalf("resumed batch = %+v, %v", second, err)
	}
	if !repository.progress[state.AuditLocal].CursorValid || repository.progress[state.AuditLocal].Cursor != "b-valid" {
		t.Fatalf("resumed cursor did not reach the next path: %+v", repository.progress[state.AuditLocal])
	}
	completed, err := auditor.RunBatch(context.Background(), state.AuditLocal)
	if err != nil || !completed.CycleComplete {
		t.Fatalf("cycle completion = %+v, %v", completed, err)
	}
	progress := repository.progress[state.AuditLocal]
	if progress.LastComplete != 0 || progress.LastMissed != 1 || progress.CursorValid {
		t.Fatalf("incomplete cycle was promoted to complete coverage: %+v", progress)
	}
}

func TestAuditCancellationKeepsLastDurableItemCursor(t *testing.T) {
	content := []byte("audit-content")
	repository := newAuditRepository(
		state.Entry{Path: "a-complete", Kind: state.EntryFile, Owned: true, Digest: sum(content)},
		state.Entry{Path: "b-slow", Kind: state.EntryFile, Owned: true, Digest: sum(content)},
	)
	remote := &fakeAuditRemote{contents: map[string][]byte{"a-complete": content, "b-slow": content}, blockPath: "b-slow", started: make(chan struct{}, 1)}
	auditor := newTestAuditor(t, repository, fakeLocalFiles{}, remote, 2)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := auditor.RunBatch(ctx, state.AuditRemote)
		result <- err
	}()
	select {
	case <-remote.started:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("audit did not reach the deliberately slow second item")
	}
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled audit batch error = %v, want context.Canceled", err)
	}
	if progress := repository.progress[state.AuditRemote]; !progress.CursorValid || progress.Cursor != "a-complete" || progress.CycleSeen != 1 {
		t.Fatalf("cancellation lost completed audit progress: %+v", progress)
	}

	remote.blockPath = ""
	resumed := newTestAuditor(t, repository, fakeLocalFiles{}, remote, 2)
	if _, err := resumed.RunBatch(context.Background(), state.AuditRemote); err != nil {
		t.Fatalf("resume audit after normal work: %v", err)
	}
	if got := strings.Join(remote.paths, ","); got != "a-complete,b-slow,b-slow" {
		t.Fatalf("audit restart repeated committed items: calls=%q", got)
	}
}

func newTestAuditor(t *testing.T, repository *fakeAuditRepository, files fakeLocalFiles, remote *fakeAuditRemote, batch int) *Auditor {
	t.Helper()
	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1, HardMemoryBytes: 256 << 20, DescriptorLimit: 128})
	if err != nil {
		t.Fatal(err)
	}
	value, err := New(repository, files, remote, Options{Admission: resource.NewAdmission(plan), BatchSize: batch, Now: func() time.Time { return time.Unix(1_700_000_000, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	return value
}

type fakeAuditRepository struct {
	entries  []state.Entry
	progress map[int]state.AuditProgress
	queued   map[string]bool
}

func newAuditRepository(entries ...state.Entry) *fakeAuditRepository {
	return &fakeAuditRepository{entries: entries, progress: map[int]state.AuditProgress{}, queued: map[string]bool{}}
}

func (r *fakeAuditRepository) EntriesPage(_ context.Context, after *string, limit int) ([]state.Entry, error) {
	entries := append([]state.Entry(nil), r.entries...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	page := make([]state.Entry, 0, limit)
	for _, entry := range entries {
		if after != nil && entry.Path <= *after {
			continue
		}
		page = append(page, entry)
		if len(page) == limit {
			break
		}
	}
	return page, nil
}

func (r *fakeAuditRepository) GetAuditProgress(_ context.Context, kind int) (state.AuditProgress, error) {
	progress, ok := r.progress[kind]
	if !ok {
		progress.Kind = kind
	}
	return progress, nil
}

func (r *fakeAuditRepository) AdvanceAuditProgress(_ context.Context, kind int, cursor string, seen, missed int64, done bool, nowNS int64) error {
	progress, _ := r.GetAuditProgress(context.Background(), kind)
	if done {
		progress.LastMissed = progress.CycleMissed + missed
		if progress.LastMissed == 0 {
			progress.LastComplete = nowNS
		}
		progress.CursorValid, progress.Cursor = false, ""
		progress.CycleStarted, progress.CycleSeen, progress.CycleMissed = nowNS, 0, 0
	} else {
		progress.Cursor, progress.CursorValid = cursor, true
		if progress.CycleStarted == 0 {
			progress.CycleStarted = nowNS
		}
		progress.CycleSeen += seen
		progress.CycleMissed += missed
	}
	r.progress[kind] = progress
	return nil
}

func (r *fakeAuditRepository) QueueAuditRepair(_ context.Context, path string, _ int64) error {
	r.queued[path] = true
	return nil
}

type fakeLocalFiles map[string]*fakeLocalFile

func (files fakeLocalFiles) OpenMirrorFile(path string) (LocalFile, error) {
	file, ok := files[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	copyFile := *file
	copyFile.Reader = bytes.NewReader(mustReadAll(file.Reader))
	return &copyFile, nil
}

func mustReadAll(reader io.Reader) []byte {
	value, _ := io.ReadAll(reader)
	return value
}

type fakeLocalFile struct {
	io.Reader
	info fakeInfo
}

func (f *fakeLocalFile) Stat() (os.FileInfo, error) { return f.info, nil }
func (f *fakeLocalFile) Close() error               { return nil }

type fakeInfo struct {
	size     int64
	modified time.Time
}

func (i fakeInfo) Name() string       { return "fixture" }
func (i fakeInfo) Size() int64        { return i.size }
func (i fakeInfo) Mode() os.FileMode  { return 0o600 }
func (i fakeInfo) ModTime() time.Time { return i.modified }
func (i fakeInfo) IsDir() bool        { return false }
func (i fakeInfo) Sys() any           { return nil }

type fakeAuditRemote struct {
	contents      map[string][]byte
	calls         int
	unconditional bool
	paths         []string
	blockPath     string
	started       chan struct{}
	startOnce     sync.Once
}

func (r *fakeAuditRemote) OpenAudit(ctx context.Context, path string) (*dav.AuditResponse, error) {
	r.calls++
	r.paths = append(r.paths, path)
	r.unconditional = true // OpenAudit is the unconditional API surface.
	if path == r.blockPath {
		r.startOnce.Do(func() { r.started <- struct{}{} })
		<-ctx.Done()
		return nil, ctx.Err()
	}
	content, ok := r.contents[path]
	if !ok {
		return nil, errors.New("not found")
	}
	return &dav.AuditResponse{Body: io.NopCloser(strings.NewReader(string(content))), StatusCode: 200, ContentLength: int64(len(content))}, nil
}

func sum(value []byte) []byte {
	digest := sha256.Sum256(value)
	return digest[:]
}
