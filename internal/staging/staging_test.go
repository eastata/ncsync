package staging

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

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

func TestSharedCapacityConsumedAfterAdmissionPreservesCheckpointAndRetries(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 100, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	artifact, err := manager.Create(ctx, Owner{Path: "remote/shared-capacity", SourceIdentity: "source"}, 4)
	if err != nil {
		t.Fatalf("admit staging before shared capacity use: %v", err)
	}

	// Model another filesystem user consuming shared free space after the
	// advisory admission snapshot but before the staged write reaches storage.
	store.mu.Lock()
	store.consumeBeforeWrite = 99
	store.mu.Unlock()
	if n, err := artifact.Write(ctx, []byte("data")); n != 0 || !errors.Is(err, unix.ENOSPC) {
		t.Fatalf("write after shared capacity consumption = (%d, %v), want ENOSPC", n, err)
	}
	checkpoint, found, err := repository.GetCheckpoint(ctx, "remote/shared-capacity")
	if err != nil || !found || checkpoint.Offset != 0 {
		t.Fatalf("failed shared-capacity write advanced checkpoint: (%+v, %t, %v)", checkpoint, found, err)
	}
	if manager.reservedBytes != 4 {
		t.Fatalf("failed write released its retry reservation: %d", manager.reservedBytes)
	}

	// Simulate the other user releasing the space. The same artifact and
	// checkpoint can then complete without discarding the last ownership record.
	store.mu.Lock()
	store.capacity.AvailableBytes += 99
	store.mu.Unlock()
	if n, err := artifact.Write(ctx, []byte("data")); n != 4 || err != nil {
		t.Fatalf("write after shared capacity restoration = (%d, %v)", n, err)
	}
	if err := artifact.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatalf("checkpoint after restored capacity: %v", err)
	}
	checkpoint, found, err = repository.GetCheckpoint(ctx, "remote/shared-capacity")
	if err != nil || !found || checkpoint.Offset != 4 {
		t.Fatalf("restored write checkpoint = (%+v, %t, %v)", checkpoint, found, err)
	}
	if err := artifact.Discard(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestStagingInodeExhaustionAfterAdmissionRollsBackOwnershipAndRetries(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 100, 2)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	store.mu.Lock()
	store.openErr = unix.ENOSPC
	store.mu.Unlock()

	owner := Owner{Path: "remote/shared-inodes", SourceIdentity: "source"}
	if _, err := manager.Create(ctx, owner, 4); !errors.Is(err, unix.ENOSPC) {
		t.Fatalf("staging create after shared inode exhaustion = %v, want ENOSPC", err)
	}
	if _, found, err := repository.GetCheckpoint(ctx, owner.Path); err != nil || found {
		t.Fatalf("failed inode allocation left a checkpoint: found=%t err=%v", found, err)
	}
	if manager.reservedBytes != 0 || manager.reservedInodes != 0 {
		t.Fatalf("failed inode allocation retained reservations: bytes=%d inodes=%d", manager.reservedBytes, manager.reservedInodes)
	}

	store.mu.Lock()
	store.openErr = nil
	store.mu.Unlock()
	artifact, err := manager.Create(ctx, owner, 4)
	if err != nil {
		t.Fatalf("retry staging after inode availability restored: %v", err)
	}
	if err := artifact.Discard(ctx); err != nil {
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

func TestReclaimOrphansRotatesAcrossRestartAndPreservesCheckpointedAndUnknownFiles(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 1<<20, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	active, err := manager.Create(ctx, Owner{Path: "active/transfer", SourceIdentity: "source"}, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := active.Close(); err != nil {
		t.Fatal(err)
	}

	orphanRef := stagingPrefix + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	orphanPath := filepath.Join(store.root, filepath.FromSlash(orphanRef))
	if err := os.WriteFile(orphanPath, []byte("orphan"), 0o600); err != nil {
		t.Fatal(err)
	}
	unknownPath := filepath.Join(store.root, filepath.FromSlash(stagingDirectory), "future-format")
	if err := os.WriteFile(unknownPath, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	lookalikePath := filepath.Join(store.root, filepath.FromSlash(stagingPrefix+"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"))
	if err := os.Symlink(unknownPath, lookalikePath); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().Add(-time.Hour)
	old := cutoff.Add(-time.Hour)
	if err := os.Chtimes(orphanPath, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(store.root, filepath.FromSlash(active.Ref())), old, old); err != nil {
		t.Fatal(err)
	}

	var cursor int64
	removed := false
	for page := 0; page < 12; page++ {
		var done bool
		cursor, done, _, _, err = manager.ReclaimOrphans(ctx, cursor, cutoff, 1, 64, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(orphanPath); errors.Is(err, os.ErrNotExist) {
			removed = true
		}
		if done {
			break
		}
		// Reconstructing the manager simulates process restart while retaining
		// the caller-owned durable directory cursor.
		manager = testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	}
	if !removed {
		t.Fatal("aged unreferenced staging artifact was not reclaimed")
	}
	for _, path := range []string{filepath.Join(store.root, filepath.FromSlash(active.Ref())), unknownPath, lookalikePath} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("active or unknown staging artifact %q was not preserved: %v", path, err)
		}
	}
}

func TestReclaimOrphansHonorsByteInodeBudgetsAndRevisitsSkippedNames(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 1<<20, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	largeRef := stagingPrefix + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	smallRef := stagingPrefix + "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	for ref, contents := range map[string][]byte{largeRef: []byte("large"), smallRef: []byte("ok")} {
		if err := os.WriteFile(filepath.Join(store.root, filepath.FromSlash(ref)), contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cutoff := time.Now().Add(-time.Hour)
	old := cutoff.Add(-time.Hour)
	for _, ref := range []string{largeRef, smallRef} {
		if err := os.Chtimes(filepath.Join(store.root, filepath.FromSlash(ref)), old, old); err != nil {
			t.Fatal(err)
		}
	}
	cursor, done, freed, inodes, err := manager.ReclaimOrphans(ctx, 0, cutoff, 2, 3, 1)
	if err != nil || done || freed != 2 || inodes != 1 || cursor == 0 {
		t.Fatalf("first constrained cleanup = cursor %d done %v bytes %d inodes %d err %v", cursor, done, freed, inodes, err)
	}
	if _, err := os.Stat(filepath.Join(store.root, filepath.FromSlash(largeRef))); err != nil {
		t.Fatalf("over-budget object was reclaimed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(store.root, filepath.FromSlash(smallRef))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("within-budget object was not reclaimed: %v", err)
	}
	if _, done, _, _, err := manager.ReclaimOrphans(ctx, cursor, cutoff, 2, 3, 1); err != nil || !done {
		t.Fatalf("finish first directory pass = done %v err %v", done, err)
	}
	_, _, freed, inodes, err = manager.ReclaimOrphans(ctx, 0, cutoff, 2, 8, 1)
	if err != nil || freed != 5 || inodes != 1 {
		t.Fatalf("next pass did not revisit previously skipped work: bytes %d inodes %d err %v", freed, inodes, err)
	}
}

func TestReclaimAbandonedCheckpointsPreservesLiveOwnerAndReclaimsAgedWork(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 1<<20, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	cutoff := time.Now().Add(-time.Hour).UnixNano()

	abandoned, err := manager.Create(ctx, Owner{Path: "files/a-abandoned", SourceIdentity: "source"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := abandoned.Write(ctx, []byte("ok")); err != nil {
		t.Fatal(err)
	}
	if err := abandoned.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatal(err)
	}
	abandonedRef := abandoned.Ref()
	if err := abandoned.Close(); err != nil {
		t.Fatal(err)
	}

	active, err := manager.Create(ctx, Owner{Path: "files/z-active", SourceIdentity: "source"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := active.Write(ctx, []byte("ok")); err != nil {
		t.Fatal(err)
	}
	if err := active.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatal(err)
	}
	activeRef := active.Ref()
	repository.mu.Lock()
	for path, checkpoint := range repository.items {
		checkpoint.ProgressUnixNS = cutoff - 1
		repository.items[path] = checkpoint
	}
	repository.mu.Unlock()

	cursor, done, freed, inodes, err := manager.ReclaimAbandonedCheckpoints(ctx, state.CheckpointReclaimCursor{}, cutoff, 1, 2, 1)
	if err != nil || done || cursor.AfterPath != "files/a-abandoned" || freed != 2 || inodes != 1 {
		t.Fatalf("first checkpoint reclamation = cursor %+v done=%t bytes=%d inodes=%d err=%v", cursor, done, freed, inodes, err)
	}
	if _, err := os.Stat(filepath.Join(store.root, filepath.FromSlash(abandonedRef))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("aged abandoned artifact remains: %v", err)
	}
	if _, err := os.Stat(filepath.Join(store.root, filepath.FromSlash(activeRef))); err != nil {
		t.Fatalf("active checkpoint artifact was reclaimed: %v", err)
	}
	if _, found, err := repository.GetCheckpoint(ctx, "files/z-active"); err != nil || !found {
		t.Fatalf("active checkpoint evidence was removed: found=%t err=%v", found, err)
	}
	_, done, _, _, err = manager.ReclaimAbandonedCheckpoints(ctx, cursor, cutoff, 1, 2, 1)
	if err != nil || !done {
		t.Fatalf("finish checkpoint reclamation pass: done=%t err=%v", done, err)
	}
	if err := active.Discard(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestCheckpointReclamationFreesOnlyDisposableBytesAboveRecoveryReserve(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 100, 3)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 80, RecoveryInodes: 1})
	if err := os.MkdirAll(filepath.Join(store.root, "mirror"), 0o700); err != nil {
		t.Fatal(err)
	}
	oldMirror := filepath.Join(store.root, "mirror", "complete")
	if err := os.WriteFile(oldMirror, []byte("complete previous bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	artifact, err := manager.Create(ctx, Owner{Path: "files/abandoned", SourceIdentity: "source"}, 20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := artifact.Write(ctx, []byte("01234567890123456789")); err != nil {
		t.Fatal(err)
	}
	if err := artifact.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().Add(-time.Hour).UnixNano()
	repository.mu.Lock()
	checkpoint := repository.items["files/abandoned"]
	checkpoint.ProgressUnixNS = cutoff - 1
	repository.items[checkpoint.Path] = checkpoint
	repository.mu.Unlock()

	if _, done, freed, inodes, err := manager.ReclaimAbandonedCheckpoints(ctx, state.CheckpointReclaimCursor{}, cutoff, 8, 20, 1); err != nil || !done || freed != 20 || inodes != 1 {
		t.Fatalf("reclaim at pressure = done=%t bytes=%d inodes=%d err=%v", done, freed, inodes, err)
	}
	if got, err := os.ReadFile(oldMirror); err != nil || string(got) != "complete previous bytes" {
		t.Fatalf("reclamation changed complete mirror content: %q err=%v", got, err)
	}
	replacement, err := manager.Create(ctx, Owner{Path: "files/replacement", SourceIdentity: "source"}, 20)
	if err != nil {
		t.Fatalf("reclaimed disposable capacity did not admit work above the reserve: %v", err)
	}
	if _, err := manager.Create(ctx, Owner{Path: "files/over-reserve", SourceIdentity: "source"}, 1); !errors.Is(err, ErrCapacity) {
		t.Fatalf("staging crossed the recovery reserve: %v", err)
	}
	if err := replacement.Discard(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestCheckpointUnlinkFailureRestartsAsAgedUnownedOrphan(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 1<<20, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	artifact, err := manager.Create(ctx, Owner{Path: "files/unlink-failure", SourceIdentity: "source"}, 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := artifact.Write(ctx, []byte("data")); err != nil {
		t.Fatal(err)
	}
	if err := artifact.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatal(err)
	}
	ref := artifact.Ref()
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.root, filepath.FromSlash(ref))
	cutoff := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, cutoff.Add(-time.Hour), cutoff.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	repository.mu.Lock()
	checkpoint := repository.items["files/unlink-failure"]
	checkpoint.ProgressUnixNS = cutoff.UnixNano() - 1
	repository.items[checkpoint.Path] = checkpoint
	repository.mu.Unlock()
	store.mu.Lock()
	store.removeErr = unix.ENOSPC
	store.mu.Unlock()
	if _, _, _, _, err := manager.ReclaimAbandonedCheckpoints(ctx, state.CheckpointReclaimCursor{}, cutoff.UnixNano(), 4, 16, 1); !errors.Is(err, unix.ENOSPC) {
		t.Fatalf("checkpoint unlink pressure error = %v", err)
	}
	if _, found, err := repository.GetCheckpoint(ctx, "files/unlink-failure"); err != nil || found {
		t.Fatalf("checkpoint transaction was not durable before unlink: found=%t err=%v", found, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("failed unlink did not preserve the remaining owned-name orphan: %v", err)
	}
	store.mu.Lock()
	store.removeErr = nil
	store.mu.Unlock()
	manager = testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	if _, done, freed, inodes, err := manager.ReclaimOrphans(ctx, 0, cutoff, 4, 16, 1); err != nil || done || freed != 4 || inodes != 1 {
		t.Fatalf("restart orphan sweep = done=%t bytes=%d inodes=%d err=%v", done, freed, inodes, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan survived restart sweep: %v", err)
	}
}

func TestResumeOwnedVerifiesPrefixAndDropsUncheckpointedTail(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 1<<20, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	owner := Owner{Path: "tree/object", SourceIdentity: "enrollment", Validator: `"version-1"`}
	artifact, err := manager.Create(ctx, owner, 10)
	if err != nil {
		t.Fatal(err)
	}
	prefix := []byte("prefix")
	if n, err := artifact.Write(ctx, prefix); err != nil || n != len(prefix) {
		t.Fatalf("write prefix = %d, %v", n, err)
	}
	prefixDigest := sha256.Sum256(prefix)
	if err := artifact.SyncCheckpoint(ctx, prefixDigest[:]); err != nil {
		t.Fatal(err)
	}
	ref := artifact.Ref()
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	payloadPath := filepath.Join(store.root, filepath.FromSlash(ref))
	if err := os.WriteFile(payloadPath, []byte("prefix-uncheckpointed"), 0o600); err != nil {
		t.Fatal(err)
	}

	resumed, err := manager.ResumeOwned(ctx, owner, 10)
	if err != nil {
		t.Fatal(err)
	}
	remainder := []byte("DATA")
	if n, err := resumed.Write(ctx, remainder); err != nil || n != len(remainder) {
		t.Fatalf("write resumed suffix = %d, %v", n, err)
	}
	full := append(append([]byte(nil), prefix...), remainder...)
	digest := sha256.Sum256(full)
	if err := resumed.SyncCheckpoint(ctx, digest[:]); err != nil {
		t.Fatal(err)
	}
	if err := resumed.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(payloadPath)
	if err != nil || string(got) != string(full) {
		t.Fatalf("recovered staged bytes = %q, err=%v", got, err)
	}
	checkpoint, ok, err := repository.GetCheckpoint(ctx, owner.Path)
	if err != nil || !ok || checkpoint.Offset != int64(len(full)) || !bytes.Equal(checkpoint.Digest, digest[:]) {
		t.Fatalf("resumed checkpoint = %+v, found=%v, err=%v", checkpoint, ok, err)
	}
}

func TestResumeOwnedRejectsCorruptPrefixAndDiscardsOnlyOwnedArtifact(t *testing.T) {
	ctx := context.Background()
	store := newFakeStorage(t, 1<<20, 10)
	repository := newFakeCheckpoints()
	manager := testManager(t, store, repository, Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	owner := Owner{Path: "tree/corrupt", SourceIdentity: "enrollment", Validator: `"version-1"`}
	artifact, err := manager.Create(ctx, owner, 8)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := artifact.Write(ctx, []byte("verified")); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("verified"))
	if err := artifact.SyncCheckpoint(ctx, digest[:]); err != nil {
		t.Fatal(err)
	}
	ref := artifact.Ref()
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.root, filepath.FromSlash(ref)), []byte("corrupt!"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.ResumeOwned(ctx, owner, 8); !errors.Is(err, ErrArtifact) {
		t.Fatalf("corrupt prefix error = %v", err)
	}
	if err := manager.DiscardOwned(ctx, owner.Path); err != nil {
		t.Fatal(err)
	}
	if _, found, err := repository.GetCheckpoint(ctx, owner.Path); err != nil || found {
		t.Fatalf("corrupt checkpoint remains: found=%v err=%v", found, err)
	}
	if _, err := os.Stat(filepath.Join(store.root, filepath.FromSlash(ref))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owned corrupt artifact remains, stat error=%v", err)
	}
}

func TestQuotaWriteFailurePreservesMirrorAndOwnedEvidence(t *testing.T) {
	for _, failure := range []error{unix.ENOSPC, unix.EDQUOT, unix.EROFS} {
		t.Run(failure.Error(), func(t *testing.T) {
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
			artifact, err := manager.Create(ctx, Owner{Path: "remote/current", SourceIdentity: "source"}, 32)
			if err != nil {
				t.Fatal(err)
			}
			store.mu.Lock()
			store.writeErr = failure
			store.mu.Unlock()
			if _, err := artifact.Write(ctx, []byte("replacement")); !errors.Is(err, failure) {
				t.Fatalf("write error %v does not preserve %v identity", err, failure)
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
		})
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
	root               string
	mu                 sync.Mutex
	capacity           volume.Capacity
	writeErr           error
	openErr            error
	removeErr          error
	shortWrite         bool
	consumeBeforeWrite int64
}

func newFakeStorage(t *testing.T, bytes, inodes int64) *fakeStorage {
	t.Helper()
	root := t.TempDir()
	return &fakeStorage{root: root, capacity: volume.Capacity{AvailableBytes: bytes, AvailableInodes: inodes}}
}

func (s *fakeStorage) EnsurePrivateDirectory(name string) error {
	return os.MkdirAll(filepath.Join(s.root, filepath.FromSlash(name)), 0o700)
}

func (s *fakeStorage) OpenPrivateDirectory(name string) (directory, error) {
	if name != stagingDirectory {
		return nil, errors.New("fake storage rejected private directory")
	}
	entries, err := os.ReadDir(filepath.Join(s.root, filepath.FromSlash(name)))
	if err != nil {
		return nil, err
	}
	page := make([]volume.DirectoryEntry, 0, len(entries))
	for index, entry := range entries {
		page = append(page, volume.DirectoryEntry{Name: entry.Name(), Cookie: int64(index + 1)})
	}
	return &fakeDirectory{entries: page}, nil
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
	s.mu.Lock()
	openErr := s.openErr
	s.mu.Unlock()
	if flags&os.O_CREATE != 0 && openErr != nil {
		return nil, openErr
	}
	path := filepath.Join(s.root, filepath.FromSlash(name))
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, unix.ELOOP
	}
	opened, err := os.OpenFile(path, flags, mode)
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
	s.mu.Lock()
	removeErr := s.removeErr
	s.mu.Unlock()
	if removeErr != nil {
		return removeErr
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

type fakeDirectory struct {
	entries []volume.DirectoryEntry
}

func (d *fakeDirectory) ReadDirPage(cursor int64, limit int) ([]volume.DirectoryEntry, int64, bool, error) {
	start := int(cursor)
	if start >= len(d.entries) {
		return nil, cursor, true, nil
	}
	end := min(start+limit, len(d.entries))
	page := append([]volume.DirectoryEntry(nil), d.entries[start:end]...)
	return page, int64(end), false, nil
}

func (*fakeDirectory) Close() error { return nil }

func (f *fakeFile) Write(payload []byte) (int, error) {
	f.owner.mu.Lock()
	err := f.owner.writeErr
	shortWrite := f.owner.shortWrite
	f.owner.capacity.AvailableBytes -= f.owner.consumeBeforeWrite
	f.owner.consumeBeforeWrite = 0
	if f.owner.capacity.AvailableBytes < 0 {
		f.owner.capacity.AvailableBytes = 0
	}
	if err == nil && int64(len(payload)) > f.owner.capacity.AvailableBytes {
		err = unix.ENOSPC
	}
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
	checkpoint.ProgressUnixNS = time.Now().UnixNano()
	r.items[checkpoint.Path] = checkpoint
	return nil
}

func (r *fakeCheckpoints) UpdateCheckpoint(_ context.Context, checkpoint state.Checkpoint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.updateErr != nil {
		return r.updateErr
	}
	current, exists := r.items[checkpoint.Path]
	if !exists || current.ArtifactRef != checkpoint.ArtifactRef {
		return ErrArtifact
	}
	checkpoint.ProgressUnixNS = max(current.ProgressUnixNS, time.Now().UnixNano())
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

func (r *fakeCheckpoints) HasCheckpointArtifact(_ context.Context, artifactRef string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, checkpoint := range r.items {
		if checkpoint.ArtifactRef == artifactRef {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeCheckpoints) ReclaimableCheckpointsPage(_ context.Context, cutoffNS int64, cursor state.CheckpointReclaimCursor, limit int) ([]state.Checkpoint, state.CheckpointReclaimCursor, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	paths := make([]string, 0, len(r.items))
	for path, checkpoint := range r.items {
		if checkpoint.ProgressUnixNS <= cutoffNS && (!cursor.Valid || path > cursor.AfterPath) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	done := len(paths) <= limit
	if len(paths) > limit {
		paths = paths[:limit]
	}
	page := make([]state.Checkpoint, 0, len(paths))
	for _, path := range paths {
		page = append(page, r.items[path])
	}
	next := state.CheckpointReclaimCursor{}
	if !done && len(paths) > 0 {
		next = state.CheckpointReclaimCursor{AfterPath: paths[len(paths)-1], Valid: true}
	}
	return page, next, done, nil
}

func (r *fakeCheckpoints) DeleteAbandonedCheckpoint(_ context.Context, checkpoint state.Checkpoint, cutoffNS int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, exists := r.items[checkpoint.Path]
	if !exists || current.ArtifactRef != checkpoint.ArtifactRef || current.ProgressUnixNS != checkpoint.ProgressUnixNS || current.ProgressUnixNS > cutoffNS {
		return false, nil
	}
	delete(r.items, checkpoint.Path)
	return true, nil
}
