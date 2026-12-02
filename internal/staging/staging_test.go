package staging

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
	"ncsync/internal/resource"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestAggregateReservationsAndRecoveryFloors(t *testing.T) {
	store := newFakeStorage(t, 1500, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 200, RecoveryInodes: 2})

	type result struct {
		artifact *Artifact
		err      error
	}
	results := make(chan result, 2)
	var workers sync.WaitGroup
	for _, path := range []string{"remote/one", "remote/two"} {
		workers.Add(1)
		go func(path string) {
			defer workers.Done()
			artifact, err := manager.Create(context.Background(), Owner{Path: path, SourceIdentity: "source"}, 800)
			results <- result{artifact: artifact, err: err}
		}(path)
	}
	workers.Wait()
	close(results)
	succeeded := 0
	for result := range results {
		if result.err == nil {
			succeeded++
			if err := result.artifact.Discard(context.Background()); err != nil {
				t.Fatal(err)
			}
		} else if !errors.Is(result.err, ErrCapacity) {
			t.Fatalf("unexpected reservation error: %v", result.err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("aggregate capacity admitted %d concurrent 800-byte reservations, want 1", succeeded)
	}
	afterCancel, err := manager.Create(context.Background(), Owner{Path: "remote/after-release", SourceIdentity: "source"}, 800)
	if err != nil {
		t.Fatalf("capacity was not released after discard: %v", err)
	}
	if err := afterCancel.Discard(context.Background()); err != nil {
		t.Fatal(err)
	}

	bytesLimited := testManager(t, newFakeStorage(t, 100, 10), newFakeCheckpoints(), Policy{RecoveryBytes: 50, RecoveryInodes: 1})
	if _, err := bytesLimited.Create(context.Background(), Owner{Path: "remote/bytes", SourceIdentity: "source"}, 51); !errors.Is(err, ErrCapacity) {
		t.Fatalf("recovery byte floor error = %v", err)
	}
	inodesLimited := testManager(t, newFakeStorage(t, 100, 1), newFakeCheckpoints(), Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	if _, err := inodesLimited.Create(context.Background(), Owner{Path: "remote/inodes", SourceIdentity: "source"}, 0); !errors.Is(err, ErrCapacity) {
		t.Fatalf("recovery inode floor error = %v", err)
	}
}

func TestByteReservationsCoverTwoAndFourGiBBoundaries(t *testing.T) {
	for _, size := range []int64{2 << 30, 4 << 30} {
		t.Run(map[int64]string{2 << 30: "2GiB", 4 << 30: "4GiB"}[size], func(t *testing.T) {
			manager := testManager(t, newFakeStorage(t, size+1, 4), newFakeCheckpoints(), Policy{RecoveryBytes: 1, RecoveryInodes: 1})
			artifact, err := manager.Create(context.Background(), Owner{Path: "remote/large", SourceIdentity: "source"}, size)
			if err != nil {
				t.Fatalf("reserve %d bytes: %v", size, err)
			}
			if err := artifact.Discard(context.Background()); err != nil {
				t.Fatal(err)
			}
		})
	}
	manager := testManager(t, newFakeStorage(t, 5<<30, 4), newFakeCheckpoints(), Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	if _, err := manager.Create(context.Background(), Owner{Path: "remote/too-large", SourceIdentity: "source"}, (4<<30)+1); err == nil {
		t.Fatal("staging accepted an object above the 4-GiB limit")
	}
}

func TestCanceledAggregatePermitCanBeRetried(t *testing.T) {
	store := newFakeStorage(t, 1000, 10)
	manager, err := newManager(store, newFakeCheckpoints(), resource.NewAdmission(resource.Plan{StagingBytes: 100, StagingInodes: 2}), Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	if err != nil {
		t.Fatal(err)
	}
	first, err := manager.Create(context.Background(), Owner{Path: "remote/first", SourceIdentity: "source"}, 100)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := manager.Create(ctx, Owner{Path: "remote/canceled", SourceIdentity: "source"}, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled reservation error = %v", err)
	}
	if err := first.Discard(context.Background()); err != nil {
		t.Fatal(err)
	}
	if second, err := manager.Create(context.Background(), Owner{Path: "remote/retry", SourceIdentity: "source"}, 100); err != nil {
		t.Fatalf("permit was not released after cancellation/discard: %v", err)
	} else if err := second.Discard(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestStagingCheckpointSurvivesRestartAndUnknownLookalikesArePreserved(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 100, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 10, RecoveryInodes: 1})
	artifact, err := manager.Create(ctx, Owner{Path: "deep/remote-name-with-a-long-component", SourceIdentity: "source", Validator: "v1"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(artifact.Ref()) == artifact.owner.Path || len(filepath.Base(artifact.Ref())) != artifactIDBytes*2 {
		t.Fatalf("staging name is not fixed-length and opaque: %q", artifact.Ref())
	}
	if n, err := artifact.Write(ctx, []byte("data")); err != nil || n != 4 {
		t.Fatalf("Write() = (%d, %v)", n, err)
	}
	if manager.reservedBytes != 4 {
		t.Fatalf("unsynced payload released capacity early: reserved=%d", manager.reservedBytes)
	}
	if _, err := artifact.Read(make([]byte, 4)); err == nil {
		t.Fatal("read exposed bytes before the checkpoint was durable")
	}
	if err := artifact.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if manager.reservedBytes != 0 {
		t.Fatalf("durably checkpointed bytes remain reserved: %d", manager.reservedBytes)
	}
	readback := make([]byte, 4)
	if n, err := artifact.Read(readback); err != nil || n != len(readback) || string(readback) != "data" {
		t.Fatalf("checkpointed read = (%d, %q, %v)", n, readback, err)
	}
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}

	unknownName := stagingPrefix + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	unknownPath := filepath.Join(store.root, filepath.FromSlash(unknownName))
	if err := os.WriteFile(unknownPath, []byte("unknown"), 0o600); err != nil {
		t.Fatal(err)
	}
	remoteLookalike := filepath.Join(store.root, "mirror", filepath.Base(unknownName))
	if err := os.MkdirAll(filepath.Dir(remoteLookalike), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(remoteLookalike, []byte("remote content"), 0o644); err != nil {
		t.Fatal(err)
	}

	restarted := testManager(t, store, repository, Policy{RecoveryBytes: 10, RecoveryInodes: 1})
	owned, err := restarted.OpenOwned(ctx, "deep/remote-name-with-a-long-component")
	if err != nil {
		t.Fatalf("open checkpoint-owned artifact after restart: %v", err)
	}
	got, err := io.ReadAll(owned)
	if err != nil || string(got) != "data" {
		t.Fatalf("reopened artifact bytes = %q, err=%v", got, err)
	}
	if _, err := restarted.Create(ctx, Owner{Path: "remote/over-capacity", SourceIdentity: "source"}, 87); !errors.Is(err, ErrCapacity) {
		t.Fatalf("restart capacity did not account for staged bytes: %v", err)
	}
	if err := owned.Discard(ctx); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{unknownPath, remoteLookalike} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("unowned lookalike %q was removed: %v", path, err)
		}
	}
}

func TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 100, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	if err := os.MkdirAll(filepath.Join(store.root, "mirror"), 0o755); err != nil {
		t.Fatal(err)
	}
	complete := filepath.Join(store.root, "mirror", "current")
	if err := os.WriteFile(complete, []byte("complete old bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.writeErr = unix.ENOSPC
	store.mu.Unlock()
	artifact, err := manager.Create(ctx, Owner{Path: "remote/current", SourceIdentity: "source"}, 32)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := artifact.Write(ctx, []byte("replacement")); !errors.Is(err, unix.ENOSPC) {
		t.Fatalf("quota-like write failure = %v", err)
	}
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(complete)
	if err != nil || string(got) != "complete old bytes" {
		t.Fatalf("complete mirror content changed after staging failure: %q err=%v", got, err)
	}
	checkpoint, ok, err := repository.GetCheckpoint(ctx, "remote/current")
	if err != nil || !ok || checkpoint.Offset != 0 {
		t.Fatalf("failed staged artifact evidence = (%+v, %v, %v)", checkpoint, ok, err)
	}
}

func TestShortStageWriteCannotAdvanceCheckpoint(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 100, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	artifact, err := manager.Create(ctx, Owner{Path: "remote/short", SourceIdentity: "source"}, 16)
	if err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.shortWrite = true
	store.mu.Unlock()
	if n, err := artifact.Write(ctx, []byte("replacement")); n == len("replacement") || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short staged write = (%d, %v)", n, err)
	}
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	checkpoint, found, err := repository.GetCheckpoint(ctx, "remote/short")
	if err != nil || !found || checkpoint.Offset != 0 {
		t.Fatalf("short write advanced durable checkpoint: %+v found=%v err=%v", checkpoint, found, err)
	}
	if _, err := manager.OpenOwned(ctx, "remote/short"); err == nil {
		t.Fatal("partial uncheckpointed tail was exposed after short write")
	}
}

func TestPublishedLifecycleHookOnlyClearsStagingReference(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 100, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	artifact, err := manager.Create(ctx, Owner{Path: "remote/published", SourceIdentity: "source"}, 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := artifact.Write(ctx, []byte("done")); err != nil {
		t.Fatal(err)
	}
	if err := artifact.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(store.root, "mirror"), 0o755); err != nil {
		t.Fatal(err)
	}
	published := filepath.Join(store.root, "mirror", "published")
	if err := os.Rename(filepath.Join(store.root, filepath.FromSlash(artifact.Ref())), published); err != nil {
		t.Fatal(err)
	}
	if err := artifact.ForgetPublished(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := repository.GetCheckpoint(ctx, "remote/published"); err != nil || ok {
		t.Fatalf("published checkpoint remains: found=%v err=%v", ok, err)
	}
	contents, err := os.ReadFile(published)
	if err != nil || string(contents) != "done" {
		t.Fatalf("publisher-owned file was removed or changed: %q err=%v", contents, err)
	}
}

func TestFailedCheckpointCommitKeepsReservationAndArtifactEvidence(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 100, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	artifact, err := manager.Create(ctx, Owner{Path: "remote/checkpoint-failure", SourceIdentity: "source"}, 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := artifact.Write(ctx, []byte("data")); err != nil {
		t.Fatal(err)
	}
	repository.mu.Lock()
	repository.updateErr = errors.New("injected checkpoint transaction failure")
	repository.mu.Unlock()
	if err := artifact.SyncCheckpoint(ctx, nil); err == nil {
		t.Fatal("checkpoint commit failure was hidden")
	}
	if manager.reservedBytes != 4 {
		t.Fatalf("failed checkpoint released staged-byte reservation: %d", manager.reservedBytes)
	}
	checkpoint, ok, err := repository.GetCheckpoint(ctx, "remote/checkpoint-failure")
	if err != nil || !ok || checkpoint.Offset != 0 {
		t.Fatalf("failed commit advanced checkpoint: (%+v, %v, %v)", checkpoint, ok, err)
	}
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(store.root, filepath.FromSlash(artifact.Ref()))); err != nil {
		t.Fatalf("failed checkpoint artifact was not preserved: %v", err)
	}
}

func testManager(t *testing.T, store storage, checkpoints checkpointStore, policy Policy) *Manager {
	t.Helper()
	plan := resource.Plan{StagingBytes: 16 << 30, StagingInodes: 64}
	manager, err := newManager(store, checkpoints, resource.NewAdmission(plan), policy)
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

type fakeStorage struct {
	root       string
	mu         sync.Mutex
	capacity   volume.Capacity
	writeErr   error
	shortWrite bool
}

func newFakeStorage(t *testing.T, bytes, inodes int64) *fakeStorage {
	t.Helper()
	root := t.TempDir()
	return &fakeStorage{root: root, capacity: volume.Capacity{AvailableBytes: bytes, AvailableInodes: inodes}}
}

func (s *fakeStorage) EnsurePrivateDirectory(name string) error {
	return os.MkdirAll(filepath.Join(s.root, filepath.FromSlash(name)), 0o700)
}

func (s *fakeStorage) Capacity() (volume.Capacity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.capacity, nil
}

func (s *fakeStorage) OpenFile(name string, flags int, mode os.FileMode) (file, error) {
	if !validArtifactName(name) {
		return nil, errors.New("fake storage rejected non-opaque name")
	}
	opened, err := os.OpenFile(filepath.Join(s.root, filepath.FromSlash(name)), flags, mode)
	if err == nil && flags&os.O_CREATE != 0 {
		s.mu.Lock()
		s.capacity.AvailableInodes--
		s.mu.Unlock()
	}
	if err != nil {
		return nil, err
	}
	return &fakeFile{File: opened, owner: s}, nil
}

func (s *fakeStorage) Remove(name string) error {
	if !validArtifactName(name) {
		return errors.New("fake storage rejected non-opaque name")
	}
	path := filepath.Join(s.root, filepath.FromSlash(name))
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	s.mu.Lock()
	s.capacity.AvailableBytes += info.Size()
	s.capacity.AvailableInodes++
	s.mu.Unlock()
	return nil
}

func (s *fakeStorage) SyncDirectory(name string) error {
	directory, err := os.Open(filepath.Join(s.root, filepath.FromSlash(name)))
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}

type fakeFile struct {
	*os.File
	owner *fakeStorage
}

func (f *fakeFile) Write(payload []byte) (int, error) {
	f.owner.mu.Lock()
	err := f.owner.writeErr
	shortWrite := f.owner.shortWrite
	f.owner.mu.Unlock()
	if err != nil {
		return 0, err
	}
	if shortWrite && len(payload) > 0 {
		payload = payload[:len(payload)-1]
	}
	n, err := f.File.Write(payload)
	f.owner.mu.Lock()
	f.owner.capacity.AvailableBytes -= int64(n)
	f.owner.mu.Unlock()
	return n, err
}

type fakeCheckpoints struct {
	mu        sync.Mutex
	items     map[string]state.Checkpoint
	updateErr error
}

func newFakeCheckpoints() *fakeCheckpoints {
	return &fakeCheckpoints{items: make(map[string]state.Checkpoint)}
}

func (r *fakeCheckpoints) CreateCheckpoint(_ context.Context, checkpoint state.Checkpoint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.items[checkpoint.Path]; exists {
		return errors.New("checkpoint path already owned")
	}
	r.items[checkpoint.Path] = checkpoint
	return nil
}

func (r *fakeCheckpoints) UpdateCheckpoint(_ context.Context, checkpoint state.Checkpoint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.updateErr != nil {
		return r.updateErr
	}
	if current, exists := r.items[checkpoint.Path]; !exists || current.ArtifactRef != checkpoint.ArtifactRef {
		return ErrArtifact
	}
	r.items[checkpoint.Path] = checkpoint
	return nil
}

func (r *fakeCheckpoints) GetCheckpoint(_ context.Context, path string) (state.Checkpoint, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	checkpoint, ok := r.items[path]
	return checkpoint, ok, nil
}

func (r *fakeCheckpoints) DeleteCheckpoint(_ context.Context, path, artifactRef string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	checkpoint, exists := r.items[path]
	if !exists || checkpoint.ArtifactRef != artifactRef {
		return ErrArtifact
	}
	delete(r.items, path)
	return nil
}
