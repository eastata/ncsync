package staging

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

type reclaimTestStorage struct {
	root string
}

func (s *reclaimTestStorage) EnsurePrivateDirectory(name string) error {
	return os.MkdirAll(filepath.Join(s.root, filepath.FromSlash(name)), 0o700)
}

func (s *reclaimTestStorage) OpenPrivateDirectory(name string) (directory, error) {
	return &reclaimTestDirectory{path: filepath.Join(s.root, filepath.FromSlash(name))}, nil
}

func (*reclaimTestStorage) Capacity() (volume.Capacity, error) { return volume.Capacity{}, nil }

func (s *reclaimTestStorage) OpenFile(name string, flags int, mode os.FileMode) (file, error) {
	return os.OpenFile(filepath.Join(s.root, filepath.FromSlash(name)), flags, mode)
}

func (s *reclaimTestStorage) Remove(name string) error {
	return os.Remove(filepath.Join(s.root, filepath.FromSlash(name)))
}

func (*reclaimTestStorage) SyncDirectory(string) error { return nil }

type reclaimTestDirectory struct {
	path string
}

func (d *reclaimTestDirectory) ReadDirPage(cursor int64, limit int) ([]volume.DirectoryEntry, int64, bool, error) {
	items, err := os.ReadDir(d.path)
	if err != nil {
		return nil, cursor, false, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name() < items[j].Name() })
	if cursor < 0 || cursor > int64(len(items)) {
		return nil, cursor, false, os.ErrInvalid
	}
	start := int(cursor)
	end := start + limit
	if end > len(items) {
		end = len(items)
	}
	if start == end {
		return nil, cursor, true, nil
	}
	entries := make([]volume.DirectoryEntry, 0, end-start)
	for _, item := range items[start:end] {
		entries = append(entries, volume.DirectoryEntry{Name: item.Name()})
	}
	return entries, int64(end), false, nil
}

func (*reclaimTestDirectory) Close() error { return nil }

type reclaimTestCheckpoints struct {
	referenced  map[string]bool
	checkpoints []state.Checkpoint
	deleted     bool
}

func (*reclaimTestCheckpoints) CreateCheckpoint(context.Context, state.Checkpoint) error {
	return nil
}
func (*reclaimTestCheckpoints) UpdateCheckpoint(context.Context, state.Checkpoint) error {
	return nil
}
func (c *reclaimTestCheckpoints) GetCheckpoint(_ context.Context, path string) (state.Checkpoint, bool, error) {
	for _, checkpoint := range c.checkpoints {
		if checkpoint.Path == path && !c.deleted {
			return checkpoint, true, nil
		}
	}
	return state.Checkpoint{}, false, nil
}
func (*reclaimTestCheckpoints) DeleteCheckpoint(context.Context, string, string) error { return nil }
func (c *reclaimTestCheckpoints) HasCheckpointArtifact(_ context.Context, ref string) (bool, error) {
	return c.referenced[ref], nil
}
func (c *reclaimTestCheckpoints) ReclaimableCheckpointsPage(_ context.Context, cutoffNS int64, cursor state.CheckpointReclaimCursor, limit int) ([]state.Checkpoint, state.CheckpointReclaimCursor, bool, error) {
	for _, checkpoint := range c.checkpoints {
		if !c.deleted && checkpoint.ProgressUnixNS <= cutoffNS && (!cursor.Valid || checkpoint.Path > cursor.AfterPath) {
			return []state.Checkpoint{checkpoint}, state.CheckpointReclaimCursor{}, true, nil
		}
	}
	return nil, state.CheckpointReclaimCursor{}, true, nil
}
func (c *reclaimTestCheckpoints) DeleteAbandonedCheckpoint(_ context.Context, checkpoint state.Checkpoint, cutoffNS int64) (bool, error) {
	if c.deleted || checkpoint.ProgressUnixNS > cutoffNS {
		return false, nil
	}
	for _, current := range c.checkpoints {
		if current.Path == checkpoint.Path && current.ArtifactRef == checkpoint.ArtifactRef {
			c.deleted = true
			return true, nil
		}
	}
	return false, nil
}

func newReclaimTestManager(t *testing.T, referenced map[string]bool) (*Manager, *reclaimTestStorage) {
	t.Helper()
	root := t.TempDir()
	storage := &reclaimTestStorage{root: root}
	if err := storage.EnsurePrivateDirectory(stagingDirectory); err != nil {
		t.Fatal(err)
	}
	manager := &Manager{
		storage:         storage,
		checkpoints:     &reclaimTestCheckpoints{referenced: referenced},
		activeArtifacts: make(map[string]int),
	}
	return manager, storage
}

func createOldReclaimCandidate(t *testing.T, storage *reclaimTestStorage, name string) {
	t.Helper()
	path := filepath.Join(storage.root, filepath.FromSlash(stagingPrefix+name))
	if err := os.WriteFile(path, []byte("reclaim me"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
}

func runOrphanSweep(t *testing.T, manager *Manager, ctx context.Context, cutoff time.Time) (int64, int64, error) {
	t.Helper()
	_, _, bytes, inodes, err := manager.ReclaimOrphans(ctx, 0, cutoff, 32, 1<<20, 16)
	return bytes, inodes, err
}

func TestReclaimOrphansWaitsForActiveArtifactRelease(t *testing.T) {
	manager, storage := newReclaimTestManager(t, nil)
	name := stagingPrefix + "0123456789abcdef0123456789abcdef"
	createOldReclaimCandidate(t, storage, filepath.Base(name))

	opened, err := storage.OpenFile(name, unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	manager.activateArtifactLocked(name)
	handle := &Artifact{manager: manager, name: name, file: opened, active: true}

	bytes, inodes, err := runOrphanSweep(t, manager, context.Background(), time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if bytes != 0 || inodes != 0 {
		t.Fatalf("active unreferenced artifact reclaimed: bytes=%d inodes=%d", bytes, inodes)
	}
	if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(name))); err != nil {
		t.Fatalf("active artifact was unlinked: %v", err)
	}

	if err := handle.Close(); err != nil {
		t.Fatal(err)
	}
	bytes, inodes, err = runOrphanSweep(t, manager, context.Background(), time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if bytes != int64(len("reclaim me")) || inodes != 1 {
		t.Fatalf("released artifact was not reclaimed on later sweep: bytes=%d inodes=%d", bytes, inodes)
	}
	if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(name))); !os.IsNotExist(err) {
		t.Fatalf("released artifact still exists or stat failed unexpectedly: %v", err)
	}
}

func TestReclaimAbandonedCheckpointsWaitsForActiveArtifactRelease(t *testing.T) {
	name := stagingPrefix + "33333333333333333333333333333333"
	const path = "/active-checkpoint"
	oldNS := time.Now().Add(-48 * time.Hour).UnixNano()
	checkpoints := &reclaimTestCheckpoints{checkpoints: []state.Checkpoint{{
		Path: path, SourceIdentity: "source", ArtifactRef: name,
		Offset: int64(len("reclaim me")), ProgressUnixNS: oldNS,
	}}}
	manager, storage := newReclaimTestManager(t, nil)
	manager.checkpoints = checkpoints
	createOldReclaimCandidate(t, storage, filepath.Base(name))

	handle, err := manager.OpenOwned(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	cutoffNS := time.Now().Add(-24 * time.Hour).UnixNano()
	_, done, bytes, inodes, err := manager.ReclaimAbandonedCheckpoints(context.Background(), state.CheckpointReclaimCursor{}, cutoffNS, 32, 1<<20, 16)
	if err != nil {
		t.Fatal(err)
	}
	if !done || bytes != 0 || inodes != 0 {
		t.Fatalf("active checkpoint was reclaimed: done=%t bytes=%d inodes=%d", done, bytes, inodes)
	}
	if checkpoints.deleted {
		t.Fatal("active checkpoint ownership was deleted")
	}
	if checkpoint, ok, err := checkpoints.GetCheckpoint(context.Background(), path); err != nil || !ok || checkpoint.ArtifactRef != name {
		t.Fatalf("active checkpoint was not retained: checkpoint=%+v ok=%t err=%v", checkpoint, ok, err)
	}
	if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(name))); err != nil {
		t.Fatalf("active checkpoint artifact was unlinked: %v", err)
	}

	if err := handle.Close(); err != nil {
		t.Fatal(err)
	}
	_, done, bytes, inodes, err = manager.ReclaimAbandonedCheckpoints(context.Background(), state.CheckpointReclaimCursor{}, cutoffNS, 32, 1<<20, 16)
	if err != nil {
		t.Fatal(err)
	}
	if !done || bytes != int64(len("reclaim me")) || inodes != 1 {
		t.Fatalf("released checkpoint was not reclaimed on later sweep: done=%t bytes=%d inodes=%d", done, bytes, inodes)
	}
	if !checkpoints.deleted {
		t.Fatal("released checkpoint ownership was not deleted")
	}
	if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(name))); !os.IsNotExist(err) {
		t.Fatalf("released checkpoint artifact still exists or stat failed unexpectedly: %v", err)
	}
}

func TestReclaimOrphansPreservesCheckpointUnknownNameAndCancellation(t *testing.T) {
	checkpointRef := stagingPrefix + "11111111111111111111111111111111"
	canceledRef := stagingPrefix + "22222222222222222222222222222222"
	unknownName := "unknown"
	checkpointName := filepath.Base(checkpointRef)
	manager, storage := newReclaimTestManager(t, map[string]bool{checkpointRef: true})
	createOldReclaimCandidate(t, storage, checkpointName)
	createOldReclaimCandidate(t, storage, unknownName)

	bytes, inodes, err := runOrphanSweep(t, manager, context.Background(), time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if bytes != 0 || inodes != 0 {
		t.Fatalf("checkpoint-owned or unknown entry counted as reclaimed: bytes=%d inodes=%d", bytes, inodes)
	}
	for _, name := range []string{checkpointName, unknownName} {
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(stagingPrefix+name))); err != nil {
			t.Errorf("protected entry %q was removed: %v", name, err)
		}
	}

	createOldReclaimCandidate(t, storage, filepath.Base(canceledRef))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	bytes, inodes, err = runOrphanSweep(t, manager, ctx, time.Now().Add(-24*time.Hour))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled sweep error = %v, want context canceled", err)
	}
	if bytes != 0 || inodes != 0 {
		t.Fatalf("canceled sweep reclaimed entries: bytes=%d inodes=%d", bytes, inodes)
	}
	if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(canceledRef))); err != nil {
		t.Fatalf("canceled sweep removed eligible orphan: %v", err)
	}
}
