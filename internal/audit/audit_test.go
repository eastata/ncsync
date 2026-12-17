package audit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"sort"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/resource"
	"ncsync/internal/state"
)

type auditRepository struct {
	entries  []state.Entry
	progress state.AuditProgress
	advanced []string
	missed   int64
	repairs  []string
	work     map[string]state.Work
	absent   map[string]bool
}

func (r *auditRepository) EntriesPage(_ context.Context, after *string, limit int) ([]state.Entry, error) {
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

func (r *auditRepository) GetAuditProgress(context.Context, int) (state.AuditProgress, error) {
	return r.progress, nil
}

func (r *auditRepository) AdvanceAuditProgress(_ context.Context, _ int, path string, seen, missed int64, complete bool, now int64) error {
	if complete {
		r.progress.LastMissed = r.progress.CycleMissed + missed
		if r.progress.LastMissed == 0 {
			r.progress.LastComplete = now
		}
		r.progress.Cursor = ""
		r.progress.CursorValid = false
		r.progress.CycleStarted = now
		r.progress.CycleSeen = 0
		r.progress.CycleMissed = 0
		return nil
	}
	r.advanced = append(r.advanced, path)
	r.missed += missed
	r.progress.Cursor = path
	r.progress.CursorValid = true
	if r.progress.CycleStarted == 0 {
		r.progress.CycleStarted = now
	}
	r.progress.CycleSeen += seen
	r.progress.CycleMissed += missed
	return nil
}

func (r *auditRepository) QueueAuditRepair(_ context.Context, path string, _ int64) error {
	r.repairs = append(r.repairs, path)
	return nil
}

func (r *auditRepository) ResolveAuditMisses(_ context.Context, _ int, finished, remaining int64) error {
	if r.progress.CursorValid || r.progress.CycleStarted != finished || r.progress.LastMissed <= remaining {
		return errors.New("fixture pass changed")
	}
	r.progress.LastMissed = remaining
	if remaining == 0 {
		r.progress.LastComplete = finished
	}
	return nil
}

func (r *auditRepository) GetEntry(_ context.Context, path string) (state.Entry, bool, error) {
	for _, entry := range r.entries {
		if entry.Path == path {
			return entry, true, nil
		}
	}
	return state.Entry{}, false, nil
}

func (r *auditRepository) GetWork(_ context.Context, path string) (state.Work, bool, error) {
	work, ok := r.work[path]
	return work, ok, nil
}

func (r *auditRepository) GetAbsenceCandidate(_ context.Context, path string) (state.AbsenceCandidate, bool, error) {
	return state.AbsenceCandidate{Path: path}, r.absent[path], nil
}

func (r *auditRepository) HasAuditRepair(_ context.Context, path string) (bool, error) {
	return slices.Contains(r.repairs, path), nil
}

// ListTo reports every file as present and unchanged unless a test says otherwise.
func (r *auditRemote) ListTo(_ context.Context, path string, _ int, visit func(dav.Entry) error) error {
	if err, ok := r.listErrors[path]; ok {
		return err
	}
	return visit(dav.Entry{Path: path, HTTPETag: r.etags[path]})
}

type auditRemote struct {
	body      []byte
	paths     []string
	responses map[string]*dav.AuditResponse
	err       error

	etags      map[string]string
	listErrors map[string]error
}

func (r *auditRemote) OpenAudit(_ context.Context, path string) (*dav.AuditResponse, error) {
	r.paths = append(r.paths, path)
	if r.err != nil {
		return nil, r.err
	}
	if response, ok := r.responses[path]; ok {
		return response, nil
	}
	return &dav.AuditResponse{
		Body:          io.NopCloser(bytes.NewReader(r.body)),
		StatusCode:    200,
		ContentLength: int64(len(r.body)),
	}, nil
}

type auditLocalFiles struct {
	files map[string]*auditFile
	paths []string
	err   error
}

func (f *auditLocalFiles) OpenMirrorFile(path string) (LocalFile, error) {
	f.paths = append(f.paths, path)
	if f.err != nil {
		return nil, f.err
	}
	file, ok := f.files[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return file, nil
}

type auditFile struct {
	reader   io.Reader
	stats    []os.FileInfo
	statCall int
	closeErr error
}

func (f *auditFile) Read(p []byte) (int, error) { return f.reader.Read(p) }
func (f *auditFile) Close() error               { return f.closeErr }
func (f *auditFile) Stat() (os.FileInfo, error) {
	if len(f.stats) == 0 {
		return nil, errors.New("no stat fixture")
	}
	i := f.statCall
	if i >= len(f.stats) {
		i = len(f.stats) - 1
	}
	f.statCall++
	return f.stats[i], nil
}

type auditFileInfo struct {
	size    int64
	modTime time.Time
	mode    os.FileMode
}

func (i auditFileInfo) Name() string       { return "fixture" }
func (i auditFileInfo) Size() int64        { return i.size }
func (i auditFileInfo) Mode() os.FileMode  { return i.mode }
func (i auditFileInfo) ModTime() time.Time { return i.modTime }
func (auditFileInfo) IsDir() bool          { return false }
func (auditFileInfo) Sys() any             { return nil }

type auditReadCloser struct {
	reader   io.Reader
	closeErr error
	closed   bool
}

func (r *auditReadCloser) Read(p []byte) (int, error) { return r.reader.Read(p) }
func (r *auditReadCloser) Close() error {
	r.closed = true
	return r.closeErr
}

func auditEntry(path string, body []byte) state.Entry {
	digest := sha256.Sum256(body)
	return state.Entry{Path: path, Kind: state.EntryFile, Owned: true, Digest: digest[:],
		RemoteSizeKnown: true, RemoteSize: int64(len(body))}
}

func makeAuditor(t *testing.T, repo *auditRepository, local *auditLocalFiles, remote *auditRemote, batchSize int, now time.Time) *Auditor {
	t.Helper()
	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	auditor, err := New(repo, local, remote, Options{
		Admission: resource.NewAdmission(plan),
		BatchSize: batchSize,
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	return auditor
}

func TestRunBatchQueuesDriftAndAdvancesIneligibleItems(t *testing.T) {
	expected := sha256.Sum256([]byte("expected"))
	repo := &auditRepository{entries: []state.Entry{
		{
			Path: "drift.bin", Kind: state.EntryFile, Owned: true, Digest: expected[:],
			RemoteSizeKnown: true, RemoteSize: int64(len("actual")),
		},
		{Path: "directory", Kind: state.EntryDirectory, Owned: false},
		{Path: "encrypted.bin", Kind: state.EntryFile, Owned: true, Encrypted: true, Digest: expected[:]},
	}}
	remote := &auditRemote{body: []byte("actual")}
	now := time.Date(2026, time.June, 7, 12, 0, 0, 0, time.UTC)
	auditor := makeAuditor(t, repo, &auditLocalFiles{}, remote, 8, now)

	result, err := auditor.RunBatch(context.Background(), state.AuditRemote)
	if err != nil {
		t.Fatal(err)
	}
	if result.Examined != 3 || result.Missed != 2 || result.RepairsQueued != 1 || result.CycleComplete {
		t.Fatalf("batch result = %+v", result)
	}
	if len(remote.paths) != 1 || remote.paths[0] != "drift.bin" {
		t.Fatalf("remote audit paths = %v", remote.paths)
	}
	if len(repo.repairs) != 1 || repo.repairs[0] != "drift.bin" {
		t.Fatalf("queued repairs = %v", repo.repairs)
	}
	if len(repo.advanced) != 3 || repo.advanced[0] != "directory" || repo.advanced[1] != "drift.bin" || repo.advanced[2] != "encrypted.bin" {
		t.Fatalf("durable cursor advances = %v", repo.advanced)
	}
	if repo.progress.CycleMissed != 2 || repo.missed != 2 {
		t.Fatalf("fake audit missed progress = %+v, accumulated %d", repo.progress, repo.missed)
	}
}

func TestRunBatchRejectsInvalidKindAndPreservesRepositoryErrors(t *testing.T) {
	repoErr := errors.New("fixture repository error")
	repo := &failingAuditRepository{err: repoErr}
	auditor := makeAuditor(t, &auditRepository{}, &auditLocalFiles{}, &auditRemote{}, 1, time.Now())
	auditor.repository = repo
	if _, err := auditor.RunBatch(context.Background(), 99); err == nil {
		t.Fatal("invalid audit kind accepted")
	}
	if _, err := auditor.RunBatch(context.Background(), state.AuditLocal); !errors.Is(err, repoErr) {
		t.Fatalf("repository error = %v", err)
	}
}

type failingAuditRepository struct{ err error }

func (r *failingAuditRepository) EntriesPage(context.Context, *string, int) ([]state.Entry, error) {
	return nil, r.err
}
func (r *failingAuditRepository) GetAuditProgress(context.Context, int) (state.AuditProgress, error) {
	return state.AuditProgress{}, r.err
}
func (r *failingAuditRepository) AdvanceAuditProgress(context.Context, int, string, int64, int64, bool, int64) error {
	return r.err
}
func (r *failingAuditRepository) QueueAuditRepair(context.Context, string, int64) error {
	return r.err
}
func (r *failingAuditRepository) ResolveAuditMisses(context.Context, int, int64, int64) error {
	return r.err
}
func (r *failingAuditRepository) GetEntry(context.Context, string) (state.Entry, bool, error) {
	return state.Entry{}, false, r.err
}
func (r *failingAuditRepository) GetWork(context.Context, string) (state.Work, bool, error) {
	return state.Work{}, false, r.err
}
func (r *failingAuditRepository) GetAbsenceCandidate(context.Context, string) (state.AbsenceCandidate, bool, error) {
	return state.AbsenceCandidate{}, false, r.err
}
func (r *failingAuditRepository) HasAuditRepair(context.Context, string) (bool, error) {
	return false, r.err
}

func TestAuditLargeFileEligibility(t *testing.T) {
	const largeSize = int64(4<<30) + 1
	now := time.Date(2026, time.June, 7, 12, 0, 0, 0, time.UTC)
	body := []byte("expected")
	largeEntry := auditEntry("large.bin", body)
	largeEntry.RemoteSize = largeSize
	largeEntry.RemoteSizeKnown = true
	t.Run("local reaches stat and first read", func(t *testing.T) {
		// The injected first-read failure is selection evidence only, not a large hash.
		firstRead := errors.New("injected first-read failure")
		readCount := 0
		local := &auditLocalFiles{files: map[string]*auditFile{
			"large.bin": {
				reader: errorReader{err: firstRead, reads: &readCount},
				stats:  []os.FileInfo{auditFileInfo{size: largeSize, mode: 0o600}},
			},
		}}
		repo := &auditRepository{entries: []state.Entry{largeEntry}}
		result, err := makeAuditor(t, repo, local, &auditRemote{}, 8, now).RunBatch(context.Background(), state.AuditLocal)
		if err != nil {
			t.Fatal(err)
		}
		if result.Missed != 1 || len(local.paths) != 1 || repo.missed != 1 || readCount != 1 {
			t.Fatalf("large local metadata did not reach read seam: result=%+v paths=%v missed=%d", result, local.paths, repo.missed)
		}
		if local.files["large.bin"].statCall < 1 {
			t.Fatal("large local metadata did not reach stat seam")
		}
	})
	t.Run("remote reaches open and first read", func(t *testing.T) {
		// The injected first-read failure is selection evidence only, not a large hash.
		firstRead := errors.New("injected first-read failure")
		readCount := 0
		reader := &auditReadCloser{reader: errorReader{err: firstRead, reads: &readCount}}
		remote := &auditRemote{responses: map[string]*dav.AuditResponse{
			"large.bin": {Body: reader, StatusCode: 200, ContentLength: largeSize},
		}}
		repo := &auditRepository{entries: []state.Entry{largeEntry}}
		result, err := makeAuditor(t, repo, &auditLocalFiles{}, remote, 8, now).RunBatch(context.Background(), state.AuditRemote)
		if err != nil {
			t.Fatal(err)
		}
		if result.Missed != 1 || len(remote.paths) != 1 || readCount != 1 || !reader.closed || repo.missed != 1 {
			t.Fatalf("large remote metadata did not reach read seam: result=%+v paths=%v closed=%v missed=%d", result, remote.paths, reader.closed, repo.missed)
		}
	})
}

type errorReader struct {
	err   error
	reads *int
}

func (r errorReader) Read([]byte) (int, error) {
	if r.reads != nil {
		(*r.reads)++
	}
	return 0, r.err
}

func TestAuditStreamIntegrity(t *testing.T) {
	now := time.Date(2026, time.June, 7, 12, 0, 0, 0, time.UTC)
	modTime := time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	body := []byte("small real content")
	stat := auditFileInfo{size: int64(len(body)), modTime: modTime, mode: 0o600}

	t.Run("local matching bytes", func(t *testing.T) {
		repo := &auditRepository{entries: []state.Entry{auditEntry("good.bin", body)}}
		file := &auditFile{reader: bytes.NewReader(body), stats: []os.FileInfo{stat, stat}}
		result, err := makeAuditor(t, repo, &auditLocalFiles{files: map[string]*auditFile{"good.bin": file}}, &auditRemote{}, 8, now).RunBatch(context.Background(), state.AuditLocal)
		if err != nil || result.Missed != 0 || result.RepairsQueued != 0 {
			t.Fatalf("local matching audit = %+v, %v", result, err)
		}
	})
	t.Run("mismatch queues repair", func(t *testing.T) {
		expected := []byte("different expected bytes")
		entry := auditEntry("drift.bin", expected)
		actual := []byte("different actual bytes")
		entry.RemoteSize = int64(len(actual))
		repo := &auditRepository{entries: []state.Entry{entry}}
		remote := &auditRemote{body: actual}
		result, err := makeAuditor(t, repo, &auditLocalFiles{}, remote, 8, now).RunBatch(context.Background(), state.AuditRemote)
		if err != nil || result.RepairsQueued != 1 || len(repo.repairs) != 1 || repo.repairs[0] != "drift.bin" {
			t.Fatalf("mismatch audit = %+v, repairs=%v, err=%v", result, repo.repairs, err)
		}
	})
	t.Run("local before after stat changes are missed", func(t *testing.T) {
		changed := stat
		changed.modTime = modTime.Add(time.Second)
		for name, stats := range map[string][]os.FileInfo{
			"size":    {stat, auditFileInfo{size: stat.size + 1, modTime: modTime, mode: stat.mode}},
			"modtime": {stat, changed},
		} {
			t.Run(name, func(t *testing.T) {
				repo := &auditRepository{entries: []state.Entry{auditEntry("changed.bin", body)}}
				file := &auditFile{reader: bytes.NewReader(body), stats: stats}
				result, err := makeAuditor(t, repo, &auditLocalFiles{files: map[string]*auditFile{"changed.bin": file}}, &auditRemote{}, 8, now).RunBatch(context.Background(), state.AuditLocal)
				if err != nil || result.Missed != 1 || result.RepairsQueued != 0 {
					t.Fatalf("changed local file audit = %+v, err=%v", result, err)
				}
			})
		}
	})
	t.Run("remote length framing", func(t *testing.T) {
		for name, actual := range map[string][]byte{
			"short":    body[:len(body)-1],
			"overlong": append(append([]byte(nil), body...), '!'),
		} {
			t.Run(name, func(t *testing.T) {
				repo := &auditRepository{entries: []state.Entry{auditEntry("framed.bin", body)}}
				reader := &auditReadCloser{reader: bytes.NewReader(actual)}
				remote := &auditRemote{responses: map[string]*dav.AuditResponse{
					"framed.bin": {Body: reader, StatusCode: 200, ContentLength: int64(len(body))},
				}}
				result, err := makeAuditor(t, repo, &auditLocalFiles{}, remote, 8, now).RunBatch(context.Background(), state.AuditRemote)
				if err != nil || result.Missed != 1 || result.RepairsQueued != 0 || !reader.closed {
					t.Fatalf("remote framing audit = %+v, closed=%v, err=%v", result, reader.closed, err)
				}
			})
		}
	})
	t.Run("local and remote read and close failures", func(t *testing.T) {
		for _, kind := range []int{state.AuditLocal, state.AuditRemote} {
			for _, failure := range []string{"read", "close"} {
				t.Run(fmt.Sprintf("kind-%d-%s", kind, failure), func(t *testing.T) {
					repo := &auditRepository{entries: []state.Entry{auditEntry("failure.bin", body)}}
					local := &auditLocalFiles{}
					remote := &auditRemote{}
					if kind == state.AuditLocal {
						file := &auditFile{reader: bytes.NewReader(body), stats: []os.FileInfo{stat, stat}}
						if failure == "read" {
							file.reader = errorReader{err: errors.New("read failure")}
						} else {
							file.closeErr = errors.New("close failure")
						}
						local.files = map[string]*auditFile{"failure.bin": file}
					} else {
						reader := &auditReadCloser{reader: bytes.NewReader(body)}
						if failure == "read" {
							reader.reader = errorReader{err: errors.New("read failure")}
						} else {
							reader.closeErr = errors.New("close failure")
						}
						remote.responses = map[string]*dav.AuditResponse{"failure.bin": {Body: reader, StatusCode: 200, ContentLength: int64(len(body))}}
					}
					result, err := makeAuditor(t, repo, local, remote, 8, now).RunBatch(context.Background(), kind)
					if err != nil || result.Missed != 1 || result.RepairsQueued != 0 || len(repo.repairs) != 0 {
						t.Fatalf("failed stream audit = %+v, repairs=%v, err=%v", result, repo.repairs, err)
					}
				})
			}
		}
	})
	t.Run("cancellation does not become coverage", func(t *testing.T) {
		for _, kind := range []int{state.AuditLocal, state.AuditRemote} {
			t.Run(fmt.Sprintf("kind-%d", kind), func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				repo := &auditRepository{entries: []state.Entry{auditEntry("cancel.bin", body)}}
				reader := &cancelReader{cancel: cancel}
				local := &auditLocalFiles{}
				remote := &auditRemote{}
				if kind == state.AuditLocal {
					local.files = map[string]*auditFile{"cancel.bin": {
						reader: reader,
						stats:  []os.FileInfo{stat, stat},
					}}
				} else {
					remote.responses = map[string]*dav.AuditResponse{"cancel.bin": {
						Body: &auditReadCloser{reader: reader}, StatusCode: 200, ContentLength: int64(len(body)),
					}}
				}
				_, err := makeAuditor(t, repo, local, remote, 8, now).RunBatch(ctx, kind)
				if !errors.Is(err, context.Canceled) || reader.reads != 1 || repo.missed != 0 || repo.progress.CursorValid || repo.progress.LastComplete != 0 || len(repo.repairs) != 0 {
					t.Fatalf("cancelled audit error=%v reads=%d progress=%+v repairs=%v", err, reader.reads, repo.progress, repo.repairs)
				}
			})
		}
	})
}

type cancelReader struct {
	cancel context.CancelFunc
	reads  int
}

func (r *cancelReader) Read([]byte) (int, error) {
	r.reads++
	r.cancel()
	return 0, nil
}

type joinedErrorReader struct {
	body []byte
	err  error
	done bool
}

func (r *joinedErrorReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, r.err
	}
	r.done = true
	if len(r.body) == 0 {
		return 0, r.err
	}
	return copy(p, r.body), r.err
}

func TestAuditJoinedEOFError(t *testing.T) {
	joined := errors.Join(io.EOF, syscall.EIO)
	wrapped := fmt.Errorf("wrapped read: %w", joined)
	remoteWrapped := dav.WrapRemoteError("GET", "integrity.bin", "read response body", joined)
	outerRemoteWrapped := fmt.Errorf("outer wrapper: %w", remoteWrapped)
	body := []byte("final matching bytes")
	digest := sha256.Sum256(body)
	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	admission := resource.NewAdmission(plan)
	for _, tc := range []struct {
		name string
		err  error
		body []byte
	}{
		{name: "raw zero bytes", err: joined},
		{name: "wrapped zero bytes", err: wrapped},
		{name: "remote-marked zero bytes", err: remoteWrapped},
		{name: "outer-wrapped remote zero bytes", err: outerRemoteWrapped},
		{name: "raw with final matching bytes", err: joined, body: body},
		{name: "wrapped with final matching bytes", err: wrapped, body: body},
		{name: "remote-marked with final matching bytes", err: remoteWrapped, body: body},
		{name: "outer-wrapped remote with final matching bytes", err: outerRemoteWrapped, body: body},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _, hashErr := hashReader(context.Background(), &joinedErrorReader{body: tc.body, err: tc.err}, admission)
			if hashErr == nil || got != nil || !errors.Is(hashErr, syscall.EIO) || !errors.Is(hashErr, io.EOF) {
				t.Fatalf("hash result digest=%x err=%v; want no digest and joined EOF/EIO", got, hashErr)
			}
		})
	}
	if got, size, err := hashReader(context.Background(), bytes.NewReader(body), admission); err != nil || size != int64(len(body)) || !bytes.Equal(got, digest[:]) {
		t.Fatalf("exact EOF control digest=%x size=%d err=%v", got, size, err)
	}

	now := time.Date(2026, time.June, 7, 12, 0, 0, 0, time.UTC)
	runBatchCases := []struct {
		name string
		err  error
		body []byte
	}{
		{name: "raw zero bytes", err: joined},
		{name: "wrapped zero bytes", err: wrapped},
		{name: "remote-marked zero bytes", err: remoteWrapped},
		{name: "outer-wrapped remote zero bytes", err: outerRemoteWrapped},
		{name: "raw final matching bytes", err: joined, body: body},
		{name: "wrapped final matching bytes", err: wrapped, body: body},
		{name: "remote-marked final matching bytes", err: remoteWrapped, body: body},
		{name: "outer-wrapped remote final matching bytes", err: outerRemoteWrapped, body: body},
		{name: "exact EOF positive control", body: body},
	}
	for _, kind := range []int{state.AuditLocal, state.AuditRemote} {
		for _, tc := range runBatchCases {
			t.Run(fmt.Sprintf("kind-%d-%s", kind, tc.name), func(t *testing.T) {
				priorComplete := now.Add(-31 * 24 * time.Hour).UnixNano()
				repo := &auditRepository{
					entries:  []state.Entry{auditEntry("integrity.bin", body)},
					progress: state.AuditProgress{LastComplete: priorComplete},
				}
				local := &auditLocalFiles{}
				remote := &auditRemote{}
				reader := io.Reader(bytes.NewReader(body))
				if tc.err != nil {
					reader = &joinedErrorReader{body: tc.body, err: tc.err}
				}
				if kind == state.AuditLocal {
					local.files = map[string]*auditFile{"integrity.bin": {
						reader: reader,
						stats:  []os.FileInfo{auditFileInfo{size: int64(len(body)), modTime: now, mode: 0o600}, auditFileInfo{size: int64(len(body)), modTime: now, mode: 0o600}},
					}}
				} else {
					remote.responses = map[string]*dav.AuditResponse{"integrity.bin": {
						Body: &auditReadCloser{reader: reader}, StatusCode: 200, ContentLength: int64(len(body)),
					}}
				}
				auditor := makeAuditor(t, repo, local, remote, 8, now)
				result, runErr := auditor.RunBatch(context.Background(), kind)
				if runErr != nil {
					t.Fatal(runErr)
				}
				wantMissed := 1
				if tc.err == nil {
					wantMissed = 0
				}
				if result.Missed != wantMissed || result.RepairsQueued != 0 || repo.missed != int64(wantMissed) || len(repo.repairs) != 0 {
					t.Fatalf("stream result=%+v accumulated missed=%d repairs=%v", result, repo.missed, repo.repairs)
				}
				_, runErr = auditor.RunBatch(context.Background(), kind)
				if runErr != nil {
					t.Fatal(runErr)
				}
				if tc.err != nil {
					if repo.progress.LastComplete != priorComplete || repo.progress.LastMissed != 1 {
						t.Fatalf("failed cycle completion progress = %+v", repo.progress)
					}
				} else if repo.progress.LastComplete != now.UnixNano() || repo.progress.LastMissed != 0 {
					t.Fatalf("exact EOF cycle completion progress=%+v", repo.progress)
				}
			})
		}
	}
}

func TestAuditCountBounds(t *testing.T) {
	const maxInt64 = int64(^uint64(0) >> 1)
	for _, tc := range []struct {
		name    string
		size    int64
		amount  int64
		want    int64
		wantErr bool
	}{
		{name: "uint32 max", size: 0, amount: 1<<32 - 1, want: 1<<32 - 1},
		{name: "uint32", size: 0, amount: 1 << 32, want: 1 << 32},
		{name: "uint32 plus one", size: 0, amount: 1<<32 + 1, want: 1<<32 + 1},
		{name: "large fixture size", size: 0, amount: 41690460664, want: 41690460664},
		{name: "max minus one", size: maxInt64 - 2, amount: 1, want: maxInt64 - 1},
		{name: "max", size: maxInt64 - 1, amount: 1, want: maxInt64},
		{name: "overflow retains count", size: maxInt64, amount: 1, want: maxInt64, wantErr: true},
		{name: "negative size", size: -1, amount: 1, want: 0, wantErr: true},
		{name: "negative amount", size: 1, amount: -1, want: 1, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := addHashCount(tc.size, tc.amount)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("addHashCount(%d, %d) = %d, %v; want %d, error=%v", tc.size, tc.amount, got, err, tc.want, tc.wantErr)
			}
			if got > maxInt64 {
				t.Fatalf("count overflowed int64: %d", got)
			}
		})
	}
}
