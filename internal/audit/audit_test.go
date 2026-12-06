package audit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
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
	repairs  []string
}

func (r *auditRepository) EntriesPage(_ context.Context, _ *string, limit int) ([]state.Entry, error) {
	if len(r.entries) > limit {
		return r.entries[:limit], nil
	}
	return r.entries, nil
}

func (r *auditRepository) GetAuditProgress(context.Context, int) (state.AuditProgress, error) {
	return r.progress, nil
}

func (r *auditRepository) AdvanceAuditProgress(_ context.Context, _ int, path string, _ int64, _ int64, complete bool, now int64) error {
	r.advanced = append(r.advanced, path)
	if complete {
		r.progress.LastComplete = now
	}
	return nil
}

func (r *auditRepository) QueueAuditRepair(_ context.Context, path string, _ int64) error {
	r.repairs = append(r.repairs, path)
	return nil
}

type auditRemote struct {
	body  []byte
	paths []string
}

type auditLocalFiles struct{}

func (auditLocalFiles) OpenMirrorFile(string) (LocalFile, error) {
	return nil, errors.New("local file access not expected in remote audit test")
}

func (r *auditRemote) OpenAudit(_ context.Context, path string) (*dav.AuditResponse, error) {
	r.paths = append(r.paths, path)
	return &dav.AuditResponse{
		Body:          io.NopCloser(bytes.NewReader(r.body)),
		StatusCode:    200,
		ContentLength: int64(len(r.body)),
	}, nil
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
	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.June, 7, 12, 0, 0, 0, time.UTC)
	auditor, err := New(repo, auditLocalFiles{}, remote, Options{
		Admission: resource.NewAdmission(plan),
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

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
	if len(repo.advanced) != 3 || repo.advanced[0] != "drift.bin" || repo.advanced[1] != "directory" || repo.advanced[2] != "encrypted.bin" {
		t.Fatalf("durable cursor advances = %v", repo.advanced)
	}
}

func TestRunBatchRejectsInvalidKindAndPreservesRepositoryErrors(t *testing.T) {
	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	repoErr := errors.New("fixture repository error")
	repo := &failingAuditRepository{err: repoErr}
	auditor, err := New(repo, auditLocalFiles{}, &auditRemote{}, Options{Admission: resource.NewAdmission(plan)})
	if err != nil {
		t.Fatal(err)
	}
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
