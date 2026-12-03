package maintenance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ncsync/internal/state"
)

func TestScanCursorPersistsAcrossReclaimerRestart(t *testing.T) {
	storage := newTestStorage(t)
	repository := &fakeRepository{}
	stage := &fakeStagingReclaimer{}
	published := &fakePublisherReclaimer{}
	first, err := newReclaimer(storage, repository, stage, published, 10)
	if err != nil {
		t.Fatal(err)
	}
	done, err := first.RunBatch(context.Background())
	if err != nil || done {
		t.Fatalf("first maintenance batch = done %v, err %v", done, err)
	}
	if repository.lastCursor != (state.ScanReclaimCursor{}) || stage.lastCursor != 0 || stage.lastCheckpointCursor != (state.CheckpointReclaimCursor{}) {
		t.Fatalf("initial cursors = scan %+v staging %d checkpoints %+v", repository.lastCursor, stage.lastCursor, stage.lastCheckpointCursor)
	}

	second, err := newReclaimer(storage, repository, stage, published, 10)
	if err != nil {
		t.Fatal(err)
	}
	done, err = second.RunBatch(context.Background())
	if err != nil || !done {
		t.Fatalf("completed maintenance cycle = done %v, err %v", done, err)
	}
	if repository.lastCursor.AfterID != 4 || repository.lastCursor.ScanID != 0 {
		t.Fatalf("restarted batch did not load durable cursor: %+v", repository.lastCursor)
	}
	if stage.lastCursor != 17 {
		t.Fatalf("restarted batch did not load durable staging cursor: %d", stage.lastCursor)
	}
	if stage.lastCheckpointCursor != (state.CheckpointReclaimCursor{AfterPath: "checkpoint-2", Valid: true}) {
		t.Fatalf("restarted batch did not load durable checkpoint cursor: %+v", stage.lastCheckpointCursor)
	}
	if !published.lastCursor.Valid || published.lastCursor.ID != "retired-2" {
		t.Fatalf("restarted batch did not load durable retired-intent cursor: %+v", published.lastCursor)
	}
}

func TestDatabaseAdvanceBeforeCursorFailureIsSafeToRepeat(t *testing.T) {
	storage := newTestStorage(t)
	storage.renameErr = errors.New("injected cursor publication failure")
	repository := &fakeRepository{}
	stage := &fakeStagingReclaimer{}
	published := &fakePublisherReclaimer{}
	reclaimer, err := newReclaimer(storage, repository, stage, published, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reclaimer.RunBatch(context.Background()); err == nil {
		t.Fatal("cursor publication failure was hidden")
	}
	if repository.calls != 1 {
		t.Fatalf("database page calls = %d, want 1", repository.calls)
	}
	storage.renameErr = nil
	restarted, err := newReclaimer(storage, repository, stage, published, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.RunBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if repository.calls != 2 || repository.lastCursor != (state.ScanReclaimCursor{}) || stage.lastCursor != 0 || stage.lastCheckpointCursor != (state.CheckpointReclaimCursor{}) {
		t.Fatalf("failed cursor transaction was not safely repeated: calls=%d scan=%+v staging=%d checkpoints=%+v", repository.calls, repository.lastCursor, stage.lastCursor, stage.lastCheckpointCursor)
	}
}

func TestUnknownCursorVersionIsPreservedAndBlocksReclamation(t *testing.T) {
	storage := newTestStorage(t)
	path := filepath.Join(storage.root, filepath.FromSlash(reclaimProgressFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":99,"scans":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	repository := &fakeRepository{}
	stage := &fakeStagingReclaimer{}
	published := &fakePublisherReclaimer{}
	reclaimer, err := newReclaimer(storage, repository, stage, published, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reclaimer.RunBatch(context.Background()); err == nil {
		t.Fatal("future cursor version was accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) || repository.calls != 0 {
		t.Fatalf("unknown cursor was changed or cleanup ran: data=%q calls=%d err=%v", after, repository.calls, err)
	}
}

type fakeRepository struct {
	lastCursor state.ScanReclaimCursor
	calls      int
}

type fakeStagingReclaimer struct {
	lastCursor           int64
	lastCheckpointCursor state.CheckpointReclaimCursor
	calls                int
	checkpointCalls      int
}

type fakePublisherReclaimer struct {
	lastCursor state.IntentCursor
	calls      int
}

func (r *fakePublisherReclaimer) ReclaimPublished(_ context.Context, cursor state.IntentCursor, _ int64, _ int, _, _ int64) (state.IntentCursor, bool, error) {
	r.lastCursor = cursor
	r.calls++
	if r.calls == 1 {
		return state.IntentCursor{CreatedUnixNS: 2, ID: "retired-2", Valid: true}, false, nil
	}
	return state.IntentCursor{}, true, nil
}

func (r *fakeStagingReclaimer) ReclaimOrphans(_ context.Context, cursor int64, _ time.Time, _ int, _ int64, _ int64) (int64, bool, int64, int64, error) {
	r.lastCursor = cursor
	r.calls++
	if r.calls == 1 {
		return 17, false, 1, 1, nil
	}
	return 0, true, 0, 0, nil
}

func (r *fakeStagingReclaimer) ReclaimAbandonedCheckpoints(_ context.Context, cursor state.CheckpointReclaimCursor, _ int64, _ int, _, _ int64) (state.CheckpointReclaimCursor, bool, int64, int64, error) {
	r.lastCheckpointCursor = cursor
	r.checkpointCalls++
	if r.checkpointCalls == 1 {
		return state.CheckpointReclaimCursor{AfterPath: "checkpoint-2", Valid: true}, false, 0, 0, nil
	}
	return state.CheckpointReclaimCursor{}, true, 0, 0, nil
}

func (r *fakeRepository) ReclaimAbandonedScanPage(_ context.Context, _ int64, cursor state.ScanReclaimCursor, _ int) (state.ScanReclaimCursor, bool, error) {
	r.lastCursor = cursor
	r.calls++
	if r.calls == 1 {
		return state.ScanReclaimCursor{AfterID: 4}, false, nil
	}
	return state.ScanReclaimCursor{}, true, nil
}

type testStorage struct {
	root      string
	renameErr error
}

func newTestStorage(t *testing.T) *testStorage {
	t.Helper()
	return &testStorage{root: t.TempDir()}
}

func (s *testStorage) OpenFile(path string, flags int, mode os.FileMode) (file, error) {
	full := filepath.Join(s.root, filepath.FromSlash(path))
	if flags&os.O_CREATE != 0 {
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			return nil, err
		}
	}
	return os.OpenFile(full, flags, mode)
}

func (s *testStorage) Rename(oldPath, newPath string) error {
	if s.renameErr != nil {
		return s.renameErr
	}
	return os.Rename(filepath.Join(s.root, filepath.FromSlash(oldPath)), filepath.Join(s.root, filepath.FromSlash(newPath)))
}

func (s *testStorage) Remove(path string) error {
	return os.Remove(filepath.Join(s.root, filepath.FromSlash(path)))
}

func (s *testStorage) SyncDirectory(path string) error {
	directory, err := os.Open(filepath.Join(s.root, filepath.FromSlash(path)))
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}
