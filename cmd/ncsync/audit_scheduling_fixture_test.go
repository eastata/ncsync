package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	"ncsync/internal/audit"
	"ncsync/internal/dav"
	"ncsync/internal/resource"
	"ncsync/internal/state"
)

const auditSchedulingDeadline = 5 * time.Second

type auditSchedulingFixture struct {
	engine     *engine
	repository *auditSchedulingRepository
	local      *auditSchedulingLocalFiles
	ticks      chan time.Time

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	started bool
	stop    sync.Once
}

func newAuditSchedulingFixture(t *testing.T) *auditSchedulingFixture {
	t.Helper()

	firstBody := []byte("first matching local audit body")
	secondBody := []byte("second matching local audit body")
	repository := newAuditSchedulingRepository(firstBody, secondBody)
	local := newAuditSchedulingLocalFiles(map[string][]byte{
		"/a-first":  firstBody,
		"/b-second": secondBody,
	})
	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	auditor, err := audit.New(repository, local, auditSchedulingRemote{},
		audit.Options{Admission: resource.NewAdmission(plan), BatchSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	fixture := &auditSchedulingFixture{
		engine: &engine{
			auditor: auditor, auditGate: newAuditGate(), auditBudget: 1,
		},
		repository: repository,
		local:      local,
		ticks:      make(chan time.Time),
		ctx:        ctx,
		cancel:     cancel,
		done:       make(chan struct{}),
	}
	t.Cleanup(fixture.close)
	return fixture
}

func (f *auditSchedulingFixture) start() {
	f.started = true
	go func() {
		defer close(f.done)
		f.engine.runAuditLoopWithTicks(f.ctx, state.AuditLocal, func(error) {}, f.ticks)
	}()
}

func (f *auditSchedulingFixture) tick(t *testing.T) {
	t.Helper()
	timer := time.NewTimer(auditSchedulingDeadline)
	defer timer.Stop()
	select {
	case f.ticks <- time.Now():
	case <-f.done:
		t.Fatal("audit loop stopped before accepting a manual tick")
	case <-timer.C:
		t.Fatal("timed out sending a manual audit tick")
	}
}

func (f *auditSchedulingFixture) close() {
	f.stop.Do(func() {
		f.cancel()
		f.local.releaseAll()
		if !f.started {
			return
		}
		timer := time.NewTimer(auditSchedulingDeadline)
		defer timer.Stop()
		select {
		case <-f.done:
		case <-timer.C:
			panic("timed out joining local audit loop")
		}
	})
}

type auditSchedulingRepository struct {
	noPendingAuditWork
	mu       sync.Mutex
	entries  []state.Entry
	progress map[int]state.AuditProgress
	advances []auditSchedulingAdvance
	repairs  []string
	advanced chan auditSchedulingAdvance
}

type auditSchedulingAdvance struct {
	kind     int
	path     string
	seen     int64
	missed   int64
	complete bool
	now      int64
}

type auditSchedulingSnapshot struct {
	progress state.AuditProgress
	advances []auditSchedulingAdvance
	repairs  []string
}

func newAuditSchedulingRepository(firstBody, secondBody []byte) *auditSchedulingRepository {
	firstDigest := auditDigest(firstBody)
	secondDigest := auditDigest(secondBody)
	return &auditSchedulingRepository{
		entries: []state.Entry{
			{Path: "/a-first", Kind: state.EntryFile, Owned: true, Digest: firstDigest, RemoteSizeKnown: true, RemoteSize: int64(len(firstBody))},
			{Path: "/b-second", Kind: state.EntryFile, Owned: true, Digest: secondDigest, RemoteSizeKnown: true, RemoteSize: int64(len(secondBody))},
		},
		progress: make(map[int]state.AuditProgress),
		advanced: make(chan auditSchedulingAdvance, 8),
	}
}

func auditDigest(body []byte) []byte {
	digest := sha256.Sum256(body)
	return digest[:]
}

func (r *auditSchedulingRepository) EntriesPage(_ context.Context, after *string, limit int) ([]state.Entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entries := append([]state.Entry(nil), r.entries...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	page := make([]state.Entry, 0, limit)
	for _, entry := range entries {
		if after != nil && entry.Path <= *after {
			continue
		}
		entry.Digest = append([]byte(nil), entry.Digest...)
		page = append(page, entry)
		if len(page) == limit {
			break
		}
	}
	return page, nil
}

func (r *auditSchedulingRepository) GetAuditProgress(_ context.Context, kind int) (state.AuditProgress, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.progress[kind], nil
}

func (r *auditSchedulingRepository) AdvanceAuditProgress(
	_ context.Context, kind int, path string, seen, missed int64, complete bool, now int64,
) error {
	advance := auditSchedulingAdvance{
		kind: kind, path: path, seen: seen, missed: missed, complete: complete, now: now,
	}
	r.mu.Lock()
	progress := r.progress[kind]
	if complete {
		progress.Cursor = ""
		progress.CursorValid = false
		progress.CycleStarted = now
		progress.CycleSeen = 0
		progress.CycleMissed = 0
		progress.LastComplete = now
	} else {
		progress.Cursor = path
		progress.CursorValid = true
		progress.CycleStarted = now
		progress.CycleSeen += seen
		progress.CycleMissed += missed
	}
	r.progress[kind] = progress
	r.advances = append(r.advances, advance)
	r.mu.Unlock()
	r.advanced <- advance
	return nil
}

func (r *auditSchedulingRepository) GetEntry(_ context.Context, path string) (state.Entry, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, found := findAuditEntry(r.entries, path)
	return entry, found, nil
}

func (r *auditSchedulingRepository) QueueAuditRepair(_ context.Context, path string, _ int64) error {
	r.mu.Lock()
	r.repairs = append(r.repairs, path)
	r.mu.Unlock()
	return nil
}

func (r *auditSchedulingRepository) snapshot() auditSchedulingSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return auditSchedulingSnapshot{
		progress: r.progress[state.AuditLocal],
		advances: append([]auditSchedulingAdvance(nil), r.advances...),
		repairs:  append([]string(nil), r.repairs...),
	}
}

type auditSchedulingLocalFiles struct {
	mu      sync.Mutex
	bodies  map[string][]byte
	files   map[string]*auditSchedulingLocalFile
	opens   []string
	opened  chan string
	entered chan string
	closed  chan string
}

func newAuditSchedulingLocalFiles(bodies map[string][]byte) *auditSchedulingLocalFiles {
	copyBodies := make(map[string][]byte, len(bodies))
	for path, body := range bodies {
		copyBodies[path] = append([]byte(nil), body...)
	}
	return &auditSchedulingLocalFiles{
		bodies: copyBodies,
		files:  make(map[string]*auditSchedulingLocalFile),
		opened: make(chan string, 8), entered: make(chan string, 8), closed: make(chan string, 8),
	}
}

func (f *auditSchedulingLocalFiles) OpenMirrorFile(path string) (audit.LocalFile, error) {
	f.mu.Lock()
	body, ok := f.bodies[path]
	if !ok {
		f.mu.Unlock()
		return nil, os.ErrNotExist
	}
	file := &auditSchedulingLocalFile{
		path: path, body: append([]byte(nil), body...), entered: f.entered, closed: f.closed,
		release: make(chan struct{}),
	}
	f.files[path] = file
	f.opens = append(f.opens, path)
	f.mu.Unlock()
	f.opened <- path
	return file, nil
}

func (f *auditSchedulingLocalFiles) openSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.opens...)
}

func (f *auditSchedulingLocalFiles) releaseAll() {
	f.mu.Lock()
	files := make([]*auditSchedulingLocalFile, 0, len(f.files))
	for _, file := range f.files {
		files = append(files, file)
	}
	f.mu.Unlock()
	for _, file := range files {
		file.releaseRead()
	}
}

func (f *auditSchedulingLocalFiles) release(path string) {
	f.mu.Lock()
	file := f.files[path]
	f.mu.Unlock()
	if file == nil {
		panic("release requested for unopened audit fixture file")
	}
	file.releaseRead()
}

type auditSchedulingLocalFile struct {
	path    string
	body    []byte
	offset  int
	entered chan<- string
	closed  chan<- string
	release chan struct{}

	enterOnce   sync.Once
	closeOnce   sync.Once
	releaseOnce sync.Once
}

func (f *auditSchedulingLocalFile) Read(p []byte) (int, error) {
	f.enterOnce.Do(func() {
		f.entered <- f.path
		<-f.release
	})
	if f.offset == len(f.body) {
		return 0, io.EOF
	}
	n := copy(p, f.body[f.offset:])
	f.offset += n
	return n, nil
}

func (f *auditSchedulingLocalFile) Stat() (os.FileInfo, error) {
	return auditSchedulingFileInfo{size: int64(len(f.body)), modTime: time.Unix(1, 0)}, nil
}

func (f *auditSchedulingLocalFile) Close() error {
	f.closeOnce.Do(func() { f.closed <- f.path })
	return nil
}

func (f *auditSchedulingLocalFile) releaseRead() {
	f.releaseOnce.Do(func() { close(f.release) })
}

type auditSchedulingFileInfo struct {
	size    int64
	modTime time.Time
}

func (i auditSchedulingFileInfo) Name() string       { return "audit-fixture" }
func (i auditSchedulingFileInfo) Size() int64        { return i.size }
func (i auditSchedulingFileInfo) Mode() os.FileMode  { return 0o600 }
func (i auditSchedulingFileInfo) ModTime() time.Time { return i.modTime }
func (auditSchedulingFileInfo) IsDir() bool          { return false }
func (auditSchedulingFileInfo) Sys() any             { return nil }

type auditSchedulingRemote struct{ auditFollowUp }

func (auditSchedulingRemote) OpenAudit(context.Context, string) (*dav.AuditResponse, error) {
	return nil, errors.New("remote audit is outside this fixture")
}
