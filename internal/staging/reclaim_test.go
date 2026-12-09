package staging

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

type reclaimTestStorage struct {
	root     string
	sizes    map[string]int64
	events   *[]string
	syncErr  error
	openHook func(string)
}

func (s *reclaimTestStorage) EnsurePrivateDirectory(name string) error {
	return os.MkdirAll(filepath.Join(s.root, filepath.FromSlash(name)), 0o700)
}

func (s *reclaimTestStorage) OpenPrivateDirectory(name string) (directory, error) {
	return &reclaimTestDirectory{path: filepath.Join(s.root, filepath.FromSlash(name))}, nil
}

func (*reclaimTestStorage) Capacity() (volume.Capacity, error) { return volume.Capacity{}, nil }

func (s *reclaimTestStorage) OpenFile(name string, flags int, mode os.FileMode) (file, error) {
	if s.openHook != nil {
		s.openHook(name)
	}
	opened, err := os.OpenFile(filepath.Join(s.root, filepath.FromSlash(name)), flags, mode)
	if err != nil {
		return nil, err
	}
	if size, ok := s.sizes[name]; ok {
		return reclaimSizedFile{File: opened, size: size}, nil
	}
	return opened, nil
}

func (s *reclaimTestStorage) Remove(name string) error {
	if s.events != nil {
		*s.events = append(*s.events, "remove:"+name)
	}
	return os.Remove(filepath.Join(s.root, filepath.FromSlash(name)))
}

func (s *reclaimTestStorage) SyncDirectory(string) error {
	if s.events != nil {
		*s.events = append(*s.events, "sync")
	}
	return s.syncErr
}

type reclaimSizedFile struct {
	*os.File
	size int64
}

func (f reclaimSizedFile) Stat() (os.FileInfo, error) {
	info, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	return reclaimSizedInfo{FileInfo: info, size: f.size}, nil
}

type reclaimSizedInfo struct {
	os.FileInfo
	size int64
}

func (i reclaimSizedInfo) Size() int64 { return i.size }

type reclaimTestDirectory struct {
	path string
}

func (d *reclaimTestDirectory) ReadDirPage(cursor int64, limit int) ([]volume.DirectoryEntry, int64, bool, error) {
	items, err := os.ReadDir(d.path)
	if err != nil {
		return nil, cursor, false, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name() < items[j].Name() })
	if cursor < 0 {
		return nil, cursor, false, os.ErrInvalid
	}
	entries := make([]volume.DirectoryEntry, 0, limit)
	position := cursor
	for _, item := range items {
		cookie := reclaimTestDirectoryCookie(item.Name())
		if cookie <= cursor {
			continue
		}
		entries = append(entries, volume.DirectoryEntry{Name: item.Name(), Cookie: cookie})
		position = cookie
		if len(entries) == limit {
			break
		}
	}
	if len(entries) == 0 {
		return nil, cursor, true, nil
	}
	return entries, position, false, nil
}

func reclaimTestDirectoryCookie(name string) int64 {
	if len(name) == artifactIDBytes*2 {
		cookie, err := strconv.ParseInt(name[len(name)-15:], 16, 64)
		if err == nil {
			return cookie + 1
		}
	}
	return int64(1<<63 - 1)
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

type largeReclaimCheckpoints struct {
	reclaimTestCheckpoints
	deletedByPath map[string]bool
	events        *[]string
}

func (c *largeReclaimCheckpoints) GetCheckpoint(_ context.Context, path string) (state.Checkpoint, bool, error) {
	for _, checkpoint := range c.checkpoints {
		if checkpoint.Path == path && !c.deletedByPath[path] {
			return checkpoint, true, nil
		}
	}
	return state.Checkpoint{}, false, nil
}

func (c *largeReclaimCheckpoints) ReclaimableCheckpointsPage(_ context.Context, cutoffNS int64, cursor state.CheckpointReclaimCursor, limit int) ([]state.Checkpoint, state.CheckpointReclaimCursor, bool, error) {
	var eligible []state.Checkpoint
	for _, checkpoint := range c.checkpoints {
		if !c.deletedByPath[checkpoint.Path] && checkpoint.ProgressUnixNS <= cutoffNS &&
			(!cursor.Valid || checkpoint.Path > cursor.AfterPath) {
			eligible = append(eligible, checkpoint)
		}
	}
	sort.Slice(eligible, func(i, j int) bool { return eligible[i].Path < eligible[j].Path })
	if len(eligible) > limit {
		page := eligible[:limit]
		last := page[len(page)-1].Path
		return page, state.CheckpointReclaimCursor{AfterPath: last, Valid: true}, false, nil
	}
	return eligible, state.CheckpointReclaimCursor{}, true, nil
}

func (c *largeReclaimCheckpoints) DeleteAbandonedCheckpoint(_ context.Context, checkpoint state.Checkpoint, cutoffNS int64) (bool, error) {
	for _, current := range c.checkpoints {
		if current.Path == checkpoint.Path && current.ArtifactRef == checkpoint.ArtifactRef &&
			!c.deletedByPath[current.Path] && current.ProgressUnixNS <= cutoffNS {
			c.deletedByPath[current.Path] = true
			if c.events != nil {
				*c.events = append(*c.events, "delete:"+current.Path)
			}
			return true, nil
		}
	}
	return false, nil
}

func newLargeReclaimCheckpoints(checkpoints []state.Checkpoint, events *[]string) *largeReclaimCheckpoints {
	return &largeReclaimCheckpoints{
		reclaimTestCheckpoints: reclaimTestCheckpoints{checkpoints: checkpoints},
		deletedByPath:          make(map[string]bool),
		events:                 events,
	}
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
	youngName := "33333333333333333333333333333333"
	nonregularName := "44444444444444444444444444444444"
	manager, storage := newReclaimTestManager(t, map[string]bool{checkpointRef: true})
	createOldReclaimCandidate(t, storage, checkpointName)
	createOldReclaimCandidate(t, storage, unknownName)
	if err := os.WriteFile(filepath.Join(storage.root, filepath.FromSlash(stagingPrefix+youngName)), []byte("young"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(storage.root, filepath.FromSlash(stagingPrefix+nonregularName)), 0o700); err != nil {
		t.Fatal(err)
	}

	bytes, inodes, err := runOrphanSweep(t, manager, context.Background(), time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if bytes != 0 || inodes != 0 {
		t.Fatalf("checkpoint-owned or unknown entry counted as reclaimed: bytes=%d inodes=%d", bytes, inodes)
	}
	for _, name := range []string{checkpointName, unknownName, youngName, nonregularName} {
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

func TestReclaimLargeStagingArtifacts(t *testing.T) {
	const (
		target  = int64(10)
		maxSize = int64(1<<63 - 1)
	)
	cutoff := time.Now().Add(-24 * time.Hour)
	cutoffNS := cutoff.UnixNano()
	maxArtifactInodes := int64(4)

	createSizedCandidate := func(t *testing.T, storage *reclaimTestStorage, name string, size int64) string {
		t.Helper()
		createOldReclaimCandidate(t, storage, name)
		ref := stagingPrefix + name
		storage.sizes[ref] = size
		return ref
	}
	assertExists := func(t *testing.T, storage *reclaimTestStorage, ref string, want bool) {
		t.Helper()
		_, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref)))
		if want && err != nil {
			t.Fatalf("expected %q to remain: %v", ref, err)
		}
		if !want && !os.IsNotExist(err) {
			t.Fatalf("expected %q to be removed, stat error = %v", ref, err)
		}
	}

	t.Run("orphans oversized singleton stops and wraps", func(t *testing.T) {
		var events []string
		manager, storage := newReclaimTestManager(t, nil)
		storage.sizes, storage.events = make(map[string]int64), &events
		first := createSizedCandidate(t, storage, "11111111111111111111111111111111", target+1)
		second := createSizedCandidate(t, storage, "22222222222222222222222222222222", maxSize)

		next, done, bytes, inodes, err := manager.ReclaimOrphans(context.Background(), 0, cutoff, 32, target, maxArtifactInodes)
		if err != nil || done || bytes != target+1 || inodes != 1 {
			t.Fatalf("first oversized orphan sweep = (%d, %t, %d, %d, %v), want cursor, not done, target+1 and one inode", next, done, bytes, inodes, err)
		}
		assertExists(t, storage, first, false)
		assertExists(t, storage, second, true)
		if !reflect.DeepEqual(events, []string{"remove:" + first, "sync"}) {
			t.Fatalf("oversized orphan durability order = %v", events)
		}

		_, done, _, _, err = manager.ReclaimOrphans(context.Background(), next, cutoff, 32, target, maxArtifactInodes)
		if err != nil || !done {
			t.Fatalf("finish orphan cursor pass = (done=%t, err=%v), want wrapped cursor", done, err)
		}
		next, done, bytes, inodes, err = manager.ReclaimOrphans(context.Background(), 0, cutoff, 32, target, maxArtifactInodes)
		if err != nil || done || next == 0 || bytes != maxSize || inodes != 1 {
			t.Fatalf("later wrapped orphan sweep = (%d, %t, %d, %d, %v), want second singleton reclaimed", next, done, bytes, inodes, err)
		}
		assertExists(t, storage, second, false)
	})

	t.Run("zero orphan consumes inode and prevents oversized second", func(t *testing.T) {
		manager, storage := newReclaimTestManager(t, nil)
		storage.sizes = make(map[string]int64)
		zero := createSizedCandidate(t, storage, "00000000000000000000000000000000", 0)
		large := createSizedCandidate(t, storage, "11111111111111111111111111111111", maxSize)

		next, _, bytes, inodes, err := manager.ReclaimOrphans(context.Background(), 0, cutoff, 32, target, 2)
		if err != nil || bytes != 0 || inodes != 1 || next == 0 {
			t.Fatalf("zero-size first orphan = (cursor=%d, bytes=%d, inodes=%d, err=%v), want inode budget consumed", next, bytes, inodes, err)
		}
		assertExists(t, storage, zero, false)
		assertExists(t, storage, large, true)
		_, done, _, _, err := manager.ReclaimOrphans(context.Background(), next, cutoff, 32, target, 2)
		if err != nil || !done {
			t.Fatalf("finish zero-size orphan cursor pass = (done=%t, err=%v), want wrapped cursor", done, err)
		}
		_, _, bytes, inodes, err = manager.ReclaimOrphans(context.Background(), 0, cutoff, 32, target, 2)
		if err != nil || bytes != maxSize || inodes != 1 {
			t.Fatalf("later oversized orphan sweep = (bytes=%d, inodes=%d, err=%v), want singleton reclaimed", bytes, inodes, err)
		}
		assertExists(t, storage, large, false)
	})

	t.Run("inode limit independently bounds both cleanup paths", func(t *testing.T) {
		t.Run("orphans", func(t *testing.T) {
			manager, storage := newReclaimTestManager(t, nil)
			storage.sizes = make(map[string]int64)
			first := createSizedCandidate(t, storage, "11111111111111111111111111111111", 1)
			second := createSizedCandidate(t, storage, "22222222222222222222222222222222", 1)
			_, _, bytes, inodes, err := manager.ReclaimOrphans(context.Background(), 0, cutoff, 32, target, 1)
			if err != nil || bytes != 1 || inodes != 1 {
				t.Fatalf("inode-limited orphan sweep = (bytes=%d, inodes=%d, err=%v), want one inode", bytes, inodes, err)
			}
			assertExists(t, storage, first, false)
			assertExists(t, storage, second, true)
		})
		t.Run("checkpoints", func(t *testing.T) {
			manager, storage := newReclaimTestManager(t, nil)
			storage.sizes = make(map[string]int64)
			checkpoints := []state.Checkpoint{
				{Path: "/a-first", SourceIdentity: "source", ArtifactRef: stagingPrefix + "11111111111111111111111111111111", ProgressUnixNS: cutoffNS - 1},
				{Path: "/z-second", SourceIdentity: "source", ArtifactRef: stagingPrefix + "22222222222222222222222222222222", ProgressUnixNS: cutoffNS - 1},
			}
			manager.checkpoints = newLargeReclaimCheckpoints(checkpoints, nil)
			for _, checkpoint := range checkpoints {
				createSizedCandidate(t, storage, filepath.Base(checkpoint.ArtifactRef), 1)
			}
			_, done, bytes, inodes, err := manager.ReclaimAbandonedCheckpoints(context.Background(), state.CheckpointReclaimCursor{}, cutoffNS, 32, target, 1)
			if err != nil || !done || bytes != 1 || inodes != 1 {
				t.Fatalf("inode-limited checkpoint sweep = (done=%t, bytes=%d, inodes=%d, err=%v), want one inode", done, bytes, inodes, err)
			}
			assertExists(t, storage, checkpoints[0].ArtifactRef, false)
			assertExists(t, storage, checkpoints[1].ArtifactRef, true)
		})
	})

	t.Run("missing orphan does not consume empty batch", func(t *testing.T) {
		manager, storage := newReclaimTestManager(t, nil)
		storage.sizes = make(map[string]int64)
		missing := createSizedCandidate(t, storage, "00000000000000000000000000000000", 1)
		large := createSizedCandidate(t, storage, "11111111111111111111111111111111", maxSize)
		storage.openHook = func(name string) {
			if name == missing {
				err := os.Remove(filepath.Join(storage.root, filepath.FromSlash(name)))
				if err != nil && !os.IsNotExist(err) {
					t.Errorf("simulate concurrent orphan removal: %v", err)
				}
			}
		}
		_, _, bytes, inodes, err := manager.ReclaimOrphans(context.Background(), 0, cutoff, 32, target, 1)
		if err != nil || bytes != maxSize || inodes != 1 {
			t.Fatalf("missing then oversized orphan = (bytes=%d, inodes=%d, err=%v), want missing skipped and singleton reclaimed", bytes, inodes, err)
		}
		assertExists(t, storage, large, false)
	})

	t.Run("canceled orphan sweep preserves candidate", func(t *testing.T) {
		manager, storage := newReclaimTestManager(t, nil)
		storage.sizes = make(map[string]int64)
		ref := createSizedCandidate(t, storage, "33333333333333333333333333333333", maxSize)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, _, bytes, inodes, err := manager.ReclaimOrphans(ctx, 0, cutoff, 32, target, maxArtifactInodes)
		if !errors.Is(err, context.Canceled) || bytes != 0 || inodes != 0 {
			t.Fatalf("canceled orphan sweep = (bytes=%d, inodes=%d, err=%v), want no reclamation", bytes, inodes, err)
		}
		assertExists(t, storage, ref, true)
		_, _, bytes, inodes, err = manager.ReclaimOrphans(context.Background(), 0, cutoff, 32, target, maxArtifactInodes)
		if err != nil || bytes != maxSize || inodes != 1 {
			t.Fatalf("orphan sweep after cancellation = (bytes=%d, inodes=%d, err=%v), want candidate reclaimed", bytes, inodes, err)
		}
		assertExists(t, storage, ref, false)
	})

	t.Run("orphan directory sync failure is reported", func(t *testing.T) {
		var events []string
		manager, storage := newReclaimTestManager(t, nil)
		storage.sizes, storage.events = make(map[string]int64), &events
		ref := createSizedCandidate(t, storage, "33333333333333333333333333333333", maxSize)
		syncFailure := errors.New("injected staging directory sync failure")
		storage.syncErr = syncFailure
		_, _, bytes, inodes, err := manager.ReclaimOrphans(context.Background(), 0, cutoff, 32, target, maxArtifactInodes)
		if !errors.Is(err, syncFailure) || bytes != maxSize || inodes != 1 {
			t.Fatalf("orphan sweep after sync failure = (bytes=%d, inodes=%d, err=%v), want failed durable barrier", bytes, inodes, err)
		}
		assertExists(t, storage, ref, false)
		if !reflect.DeepEqual(events, []string{"remove:" + ref, "sync"}) {
			t.Fatalf("orphan sync failure order = %v", events)
		}
	})

	t.Run("abandoned checkpoint oversized singleton stops and wraps", func(t *testing.T) {
		var events []string
		manager, storage := newReclaimTestManager(t, nil)
		storage.sizes, storage.events = make(map[string]int64), &events
		oldCheckpoints := []state.Checkpoint{
			{Path: "/first", SourceIdentity: "source", ArtifactRef: stagingPrefix + "11111111111111111111111111111111", ProgressUnixNS: cutoffNS - 1},
			{Path: "/second", SourceIdentity: "source", ArtifactRef: stagingPrefix + "22222222222222222222222222222222", ProgressUnixNS: cutoffNS - 1},
		}
		checkpoints := newLargeReclaimCheckpoints(oldCheckpoints, &events)
		manager.checkpoints = checkpoints
		createSizedCandidate(t, storage, filepath.Base(oldCheckpoints[0].ArtifactRef), target+1)
		createSizedCandidate(t, storage, filepath.Base(oldCheckpoints[1].ArtifactRef), maxSize)

		next, done, bytes, inodes, err := manager.ReclaimAbandonedCheckpoints(context.Background(), state.CheckpointReclaimCursor{}, cutoffNS, 32, target, maxArtifactInodes)
		if err != nil || !done || bytes != target+1 || inodes != 1 {
			t.Fatalf("first oversized checkpoint sweep = (%+v, %t, %d, %d, %v), want done, target+1 and one inode", next, done, bytes, inodes, err)
		}
		assertExists(t, storage, oldCheckpoints[0].ArtifactRef, false)
		assertExists(t, storage, oldCheckpoints[1].ArtifactRef, true)
		if !reflect.DeepEqual(events, []string{
			"delete:/first", "remove:" + oldCheckpoints[0].ArtifactRef, "sync",
		}) {
			t.Fatalf("checkpoint owner/unlink/sync order = %v", events)
		}

		next, done, bytes, inodes, err = manager.ReclaimAbandonedCheckpoints(context.Background(), state.CheckpointReclaimCursor{}, cutoffNS, 32, target, maxArtifactInodes)
		if err != nil || !done || bytes != maxSize || inodes != 1 {
			t.Fatalf("later checkpoint sweep = (%+v, %t, %d, %d, %v), want second singleton reclaimed", next, done, bytes, inodes, err)
		}
		assertExists(t, storage, oldCheckpoints[1].ArtifactRef, false)
	})

	t.Run("missing checkpoint does not consume empty batch", func(t *testing.T) {
		manager, storage := newReclaimTestManager(t, nil)
		storage.sizes = make(map[string]int64)
		checkpoints := []state.Checkpoint{
			{Path: "/a-missing", SourceIdentity: "source", ArtifactRef: stagingPrefix + "00000000000000000000000000000000", ProgressUnixNS: cutoffNS - 1},
			{Path: "/z-large", SourceIdentity: "source", ArtifactRef: stagingPrefix + "11111111111111111111111111111111", ProgressUnixNS: cutoffNS - 1},
		}
		manager.checkpoints = newLargeReclaimCheckpoints(checkpoints, nil)
		createSizedCandidate(t, storage, filepath.Base(checkpoints[1].ArtifactRef), maxSize)
		_, done, bytes, inodes, err := manager.ReclaimAbandonedCheckpoints(context.Background(), state.CheckpointReclaimCursor{}, cutoffNS, 32, target, maxArtifactInodes)
		if err != nil || !done || bytes != 0 || inodes != 0 {
			t.Fatalf("missing then oversized checkpoint = (done=%t, bytes=%d, inodes=%d, err=%v), want owner cleared but oversized object deferred", done, bytes, inodes, err)
		}
		if !manager.checkpoints.(*largeReclaimCheckpoints).deletedByPath["/a-missing"] {
			t.Fatal("missing artifact did not clear its exact abandoned owner")
		}
		assertExists(t, storage, checkpoints[1].ArtifactRef, true)
		_, done, bytes, inodes, err = manager.ReclaimAbandonedCheckpoints(context.Background(), state.CheckpointReclaimCursor{}, cutoffNS, 32, target, maxArtifactInodes)
		if err != nil || !done || bytes != maxSize || inodes != 1 {
			t.Fatalf("checkpoint sweep after cursor wrap = (done=%t, bytes=%d, inodes=%d, err=%v), want oversized singleton reclaimed", done, bytes, inodes, err)
		}
		assertExists(t, storage, checkpoints[1].ArtifactRef, false)
	})

	t.Run("young and nonregular checkpoints are retained", func(t *testing.T) {
		manager, storage := newReclaimTestManager(t, nil)
		nonregular := state.Checkpoint{
			Path: "/a-nonregular", SourceIdentity: "source", ArtifactRef: stagingPrefix + "00000000000000000000000000000000",
			ProgressUnixNS: cutoffNS - 1,
		}
		young := state.Checkpoint{
			Path: "/z-young", SourceIdentity: "source", ArtifactRef: stagingPrefix + "11111111111111111111111111111111",
			ProgressUnixNS: cutoffNS + 1,
		}
		checkpoints := newLargeReclaimCheckpoints([]state.Checkpoint{nonregular, young}, nil)
		manager.checkpoints = checkpoints
		nonregularPath := filepath.Join(storage.root, filepath.FromSlash(nonregular.ArtifactRef))
		if err := os.Mkdir(nonregularPath, 0o700); err != nil {
			t.Fatal(err)
		}
		_, done, bytes, inodes, err := manager.ReclaimAbandonedCheckpoints(context.Background(), state.CheckpointReclaimCursor{}, cutoffNS, 32, target, maxArtifactInodes)
		if err != nil || !done || bytes != 0 || inodes != 0 {
			t.Fatalf("protected checkpoint sweep = (done=%t, bytes=%d, inodes=%d, err=%v), want no reclamation", done, bytes, inodes, err)
		}
		if checkpoints.deletedByPath[nonregular.Path] || checkpoints.deletedByPath[young.Path] {
			t.Fatal("young or nonregular checkpoint owner was deleted")
		}
		if info, err := os.Stat(nonregularPath); err != nil || !info.IsDir() {
			t.Fatalf("nonregular checkpoint artifact was removed or changed: info=%v err=%v", info, err)
		}
	})

	t.Run("zero checkpoint consumes inode and prevents oversized second", func(t *testing.T) {
		manager, storage := newReclaimTestManager(t, nil)
		storage.sizes = make(map[string]int64)
		checkpoints := []state.Checkpoint{
			{Path: "/a-zero", SourceIdentity: "source", ArtifactRef: stagingPrefix + "00000000000000000000000000000000", ProgressUnixNS: cutoffNS - 1},
			{Path: "/z-large", SourceIdentity: "source", ArtifactRef: stagingPrefix + "11111111111111111111111111111111", ProgressUnixNS: cutoffNS - 1},
		}
		manager.checkpoints = newLargeReclaimCheckpoints(checkpoints, nil)
		createSizedCandidate(t, storage, filepath.Base(checkpoints[0].ArtifactRef), 0)
		createSizedCandidate(t, storage, filepath.Base(checkpoints[1].ArtifactRef), maxSize)
		_, done, bytes, inodes, err := manager.ReclaimAbandonedCheckpoints(context.Background(), state.CheckpointReclaimCursor{}, cutoffNS, 32, target, 2)
		if err != nil || !done || bytes != 0 || inodes != 1 {
			t.Fatalf("zero checkpoint sweep = (done=%t, bytes=%d, inodes=%d, err=%v), want one zero-byte inode", done, bytes, inodes, err)
		}
		assertExists(t, storage, checkpoints[0].ArtifactRef, false)
		assertExists(t, storage, checkpoints[1].ArtifactRef, true)
		_, _, bytes, inodes, err = manager.ReclaimAbandonedCheckpoints(context.Background(), state.CheckpointReclaimCursor{}, cutoffNS, 32, target, 2)
		if err != nil || bytes != maxSize || inodes != 1 {
			t.Fatalf("later checkpoint sweep = (bytes=%d, inodes=%d, err=%v), want oversized singleton", bytes, inodes, err)
		}
		assertExists(t, storage, checkpoints[1].ArtifactRef, false)
	})

	t.Run("canceled checkpoint sweep preserves owner and artifact", func(t *testing.T) {
		manager, storage := newReclaimTestManager(t, nil)
		storage.sizes = make(map[string]int64)
		checkpoint := state.Checkpoint{
			Path: "/canceled", SourceIdentity: "source", ArtifactRef: stagingPrefix + "33333333333333333333333333333333",
			ProgressUnixNS: cutoffNS - 1,
		}
		checkpoints := newLargeReclaimCheckpoints([]state.Checkpoint{checkpoint}, nil)
		manager.checkpoints = checkpoints
		createSizedCandidate(t, storage, filepath.Base(checkpoint.ArtifactRef), maxSize)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, _, bytes, inodes, err := manager.ReclaimAbandonedCheckpoints(ctx, state.CheckpointReclaimCursor{}, cutoffNS, 32, target, maxArtifactInodes)
		if !errors.Is(err, context.Canceled) || bytes != 0 || inodes != 0 {
			t.Fatalf("canceled checkpoint sweep = (bytes=%d, inodes=%d, err=%v), want no reclamation", bytes, inodes, err)
		}
		if checkpoints.deletedByPath[checkpoint.Path] {
			t.Fatal("canceled checkpoint sweep deleted ownership")
		}
		assertExists(t, storage, checkpoint.ArtifactRef, true)
		_, _, bytes, inodes, err = manager.ReclaimAbandonedCheckpoints(context.Background(), state.CheckpointReclaimCursor{}, cutoffNS, 32, target, maxArtifactInodes)
		if err != nil || bytes != maxSize || inodes != 1 {
			t.Fatalf("checkpoint sweep after cancellation = (bytes=%d, inodes=%d, err=%v), want candidate reclaimed", bytes, inodes, err)
		}
		assertExists(t, storage, checkpoint.ArtifactRef, false)
	})
}
