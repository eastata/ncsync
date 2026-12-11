package staging

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"ncsync/internal/state"
)

type discardTestCheckpoints struct {
	reclaimTestCheckpoints
	events    *[]string
	deleteErr error
}

func (c *discardTestCheckpoints) DeleteCheckpoint(_ context.Context, path, ref string) error {
	if c.events != nil {
		*c.events = append(*c.events, "release:"+path+":"+ref)
	}
	if c.deleteErr != nil {
		return c.deleteErr
	}
	for _, checkpoint := range c.checkpoints {
		if checkpoint.Path == path && checkpoint.ArtifactRef == ref && !c.deleted {
			c.deleted = true
			return nil
		}
	}
	return ErrArtifact
}

func (c *discardTestCheckpoints) GetCheckpoint(ctx context.Context, path string) (state.Checkpoint, bool, error) {
	if err := ctx.Err(); err != nil {
		return state.Checkpoint{}, false, err
	}
	return c.reclaimTestCheckpoints.GetCheckpoint(ctx, path)
}

type discardTestStorage struct {
	*reclaimTestStorage
	removeErr error
	closeErr  error
}

func (s *discardTestStorage) OpenFile(name string, flags int, mode os.FileMode) (file, error) {
	opened, err := s.reclaimTestStorage.OpenFile(name, flags, mode)
	if err != nil || opened == nil || s.closeErr == nil {
		return opened, err
	}
	return discardTestFile{file: opened, closeErr: s.closeErr}, nil
}

func (s *discardTestStorage) Remove(name string) error {
	if s.events != nil {
		*s.events = append(*s.events, "remove:"+name)
	}
	if s.removeErr != nil {
		return s.removeErr
	}
	return os.Remove(filepath.Join(s.root, filepath.FromSlash(name)))
}

type discardTestFile struct {
	file
	closeErr error
}

func (f discardTestFile) Close() error {
	return errors.Join(f.file.Close(), f.closeErr)
}

func newDiscardTestManager(t *testing.T, path, ref string) (*Manager, *discardTestStorage, *discardTestCheckpoints) {
	t.Helper()
	var events []string
	root := t.TempDir()
	baseStorage := &reclaimTestStorage{root: root, events: &events}
	if err := baseStorage.EnsurePrivateDirectory(stagingDirectory); err != nil {
		t.Fatal(err)
	}
	checkpoints := &discardTestCheckpoints{
		reclaimTestCheckpoints: reclaimTestCheckpoints{checkpoints: []state.Checkpoint{{
			Path: path, SourceIdentity: "source", ArtifactRef: ref, Offset: int64(len("payload")),
		}}},
		events: &events,
	}
	storage := &discardTestStorage{reclaimTestStorage: baseStorage}
	filename := filepath.Join(root, filepath.FromSlash(ref))
	if err := os.WriteFile(filename, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager := &Manager{storage: storage, checkpoints: checkpoints, activeArtifacts: make(map[string]int)}
	return manager, storage, checkpoints
}

func TestStagingProtectedDiscard(t *testing.T) {
	const (
		path = "/protected"
		ref  = stagingPrefix + "0123456789abcdef0123456789abcdef"
	)
	manager, storage, checkpoints := newDiscardTestManager(t, path, ref)
	first, err := manager.OpenOwned(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.OpenOwned(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}

	if err := first.Discard(context.Background()); !errors.Is(err, ErrArtifact) {
		t.Fatalf("discard with another active owner = %v, want ErrArtifact", err)
	}
	if err := manager.DiscardOwned(context.Background(), path); !errors.Is(err, ErrArtifact) {
		t.Fatalf("owned discard with active handles = %v, want ErrArtifact", err)
	}
	if first.closed || first.file == nil || second.closed || manager.activeArtifacts[ref] != 2 {
		t.Fatalf("protected discard changed handles or active count: first=%+v second=%+v active=%d",
			first, second, manager.activeArtifacts[ref])
	}
	if checkpoints.deleted || len(*storage.events) != 0 {
		t.Fatalf("protected discard changed durable or filesystem state: deleted=%t events=%v", checkpoints.deleted, *storage.events)
	}
	if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); err != nil {
		t.Fatalf("protected artifact was removed: %v", err)
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	if manager.activeArtifacts[ref] != 0 {
		t.Fatalf("closing protected handles left active count %d", manager.activeArtifacts[ref])
	}
}

func TestStagingDiscardOrdering(t *testing.T) {
	const (
		ref = stagingPrefix + "11111111111111111111111111111111"
	)
	t.Run("owned checkpoint", func(t *testing.T) {
		manager, storage, checkpoints := newDiscardTestManager(t, "/owned", ref)
		if err := manager.DiscardOwned(context.Background(), "/owned"); err != nil {
			t.Fatal(err)
		}
		want := []string{"release:/owned:" + ref, "remove:" + ref, "sync"}
		if !reflect.DeepEqual(*storage.events, want) {
			t.Fatalf("discard durability order = %v, want %v", *storage.events, want)
		}
		if !checkpoints.deleted {
			t.Fatal("owned checkpoint was not released")
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); !os.IsNotExist(err) {
			t.Fatalf("discarded artifact remains or stat failed unexpectedly: %v", err)
		}
	})

	t.Run("artifact handle", func(t *testing.T) {
		manager, storage, checkpoints := newDiscardTestManager(t, "/artifact", ref)
		artifact, err := manager.OpenOwned(context.Background(), "/artifact")
		if err != nil {
			t.Fatal(err)
		}
		if err := artifact.Discard(context.Background()); err != nil {
			t.Fatal(err)
		}
		want := []string{"release:/artifact:" + ref, "remove:" + ref, "sync"}
		if !reflect.DeepEqual(*storage.events, want) {
			t.Fatalf("artifact discard durability order = %v, want %v", *storage.events, want)
		}
		if !checkpoints.deleted || !artifact.closed || artifact.file != nil || manager.activeArtifacts[ref] != 0 {
			t.Fatalf("artifact discard did not close/release ownership: deleted=%t closed=%t file=%v active=%d",
				checkpoints.deleted, artifact.closed, artifact.file, manager.activeArtifacts[ref])
		}
	})

	t.Run("close error preserves checkpoint and bytes", func(t *testing.T) {
		manager, storage, checkpoints := newDiscardTestManager(t, "/close-error", ref)
		closeErr := errors.New("injected close failure")
		storage.closeErr = closeErr
		artifact, err := manager.OpenOwned(context.Background(), "/close-error")
		if err != nil {
			t.Fatal(err)
		}
		if err := artifact.Discard(context.Background()); !errors.Is(err, closeErr) {
			t.Fatalf("discard close error = %v, want injected close failure", err)
		}
		if checkpoints.deleted || !artifact.closed || artifact.file != nil || manager.activeArtifacts[ref] != 0 {
			t.Fatalf("close failure changed ownership or leaked active state: deleted=%t closed=%t file=%v active=%d",
				checkpoints.deleted, artifact.closed, artifact.file, manager.activeArtifacts[ref])
		}
		if len(*storage.events) != 0 {
			t.Fatalf("close failure reached release or namespace: %v", *storage.events)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); err != nil {
			t.Fatalf("close failure removed artifact: %v", err)
		}
	})

	t.Run("stale artifact and published ownership refusal", func(t *testing.T) {
		manager, storage, checkpoints := newDiscardTestManager(t, "/stale", ref)
		artifact, err := manager.OpenOwned(context.Background(), "/stale")
		if err != nil {
			t.Fatal(err)
		}
		checkpoints.checkpoints[0].ArtifactRef = stagingPrefix + "22222222222222222222222222222222"
		if err := artifact.Discard(context.Background()); !errors.Is(err, ErrArtifact) {
			t.Fatalf("stale artifact discard = %v, want ErrArtifact", err)
		}
		if err := artifact.ForgetPublished(context.Background()); !errors.Is(err, ErrArtifact) {
			t.Fatalf("stale artifact publish release = %v, want ErrArtifact", err)
		}
		if artifact.closed || artifact.file == nil || manager.activeArtifacts[ref] != 1 || len(*storage.events) != 0 {
			t.Fatalf("stale owner operation mutated active handle: closed=%t file=%v active=%d events=%v",
				artifact.closed, artifact.file, manager.activeArtifacts[ref], *storage.events)
		}
		if err := artifact.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("release failure preserves bytes", func(t *testing.T) {
		manager, storage, checkpoints := newDiscardTestManager(t, "/release-failure", ref)
		releaseErr := errors.New("protected by unfinished intent")
		checkpoints.deleteErr = releaseErr
		if err := manager.DiscardOwned(context.Background(), "/release-failure"); !errors.Is(err, releaseErr) {
			t.Fatalf("release error = %v, want protected release failure", err)
		}
		if checkpoints.deleted || !reflect.DeepEqual(*storage.events, []string{"release:/release-failure:" + ref}) {
			t.Fatalf("failed release proceeded to namespace cleanup: deleted=%t events=%v", checkpoints.deleted, *storage.events)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); err != nil {
			t.Fatalf("failed release removed artifact: %v", err)
		}
	})

	t.Run("artifact release refusal preserves intent ownership", func(t *testing.T) {
		path := "/artifact-release-refusal"
		manager, storage, checkpoints := newDiscardTestManager(t, path, ref)
		releaseErr := errors.New("protected by unfinished intent")
		checkpoints.deleteErr = releaseErr
		artifact, err := manager.OpenOwned(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		if err := artifact.Discard(context.Background()); !errors.Is(err, releaseErr) {
			t.Fatalf("artifact discard release error = %v, want protected release failure", err)
		}
		checkpoint, ok, err := checkpoints.GetCheckpoint(context.Background(), path)
		if err != nil || !ok || checkpoint.ArtifactRef != ref {
			t.Fatalf("protected artifact checkpoint was lost: checkpoint=%+v ok=%t err=%v", checkpoint, ok, err)
		}
		if !artifact.closed || artifact.file != nil || manager.activeArtifacts[ref] != 0 {
			t.Fatalf("release refusal retained handle state: closed=%t file=%v active=%d", artifact.closed, artifact.file, manager.activeArtifacts[ref])
		}
		if !reflect.DeepEqual(*storage.events, []string{"release:" + path + ":" + ref}) {
			t.Fatalf("release refusal reached namespace operations: %v", *storage.events)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); err != nil {
			t.Fatalf("release refusal removed staged bytes: %v", err)
		}
		owner, err := manager.OpenOwned(context.Background(), path)
		if err != nil {
			t.Fatalf("protected checkpoint could not reopen its retained artifact: %v", err)
		}
		if err := owner.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("unlink failure leaves released orphan", func(t *testing.T) {
		manager, storage, checkpoints := newDiscardTestManager(t, "/unlink-failure", ref)
		removeErr := errors.New("injected unlink failure")
		storage.removeErr = removeErr
		if err := manager.DiscardOwned(context.Background(), "/unlink-failure"); !errors.Is(err, removeErr) {
			t.Fatalf("unlink error = %v, want injected failure", err)
		}
		if !checkpoints.deleted || !reflect.DeepEqual(*storage.events, []string{
			"release:/unlink-failure:" + ref, "remove:" + ref,
		}) {
			t.Fatalf("unlink failure did not leave released orphan: deleted=%t events=%v", checkpoints.deleted, *storage.events)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); err != nil {
			t.Fatalf("unlink failure lost safe retained data: %v", err)
		}
	})

	t.Run("ForgetPublished release refusal preserves intent ownership", func(t *testing.T) {
		path := "/published-release-refusal"
		manager, storage, checkpoints := newDiscardTestManager(t, path, ref)
		releaseErr := errors.New("protected by unfinished intent")
		checkpoints.deleteErr = releaseErr
		artifact, err := manager.OpenOwned(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		if err := artifact.ForgetPublished(context.Background()); !errors.Is(err, releaseErr) {
			t.Fatalf("published release error = %v, want protected release failure", err)
		}
		checkpoint, ok, err := checkpoints.GetCheckpoint(context.Background(), path)
		if err != nil || !ok || checkpoint.ArtifactRef != ref {
			t.Fatalf("unfinished-intent checkpoint was lost: checkpoint=%+v ok=%t err=%v", checkpoint, ok, err)
		}
		if artifact.closed || artifact.file != nil || manager.activeArtifacts[ref] != 1 {
			t.Fatalf("failed publish release corrupted active handle: closed=%t file=%v active=%d", artifact.closed, artifact.file, manager.activeArtifacts[ref])
		}
		if !reflect.DeepEqual(*storage.events, []string{"release:" + path + ":" + ref}) {
			t.Fatalf("failed publish release reached namespace operations: %v", *storage.events)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); err != nil {
			t.Fatalf("failed publish release removed staged bytes: %v", err)
		}
		if err := artifact.Close(); err != nil {
			t.Fatalf("close handle after protected publish release: %v", err)
		}
		if manager.activeArtifacts[ref] != 0 {
			t.Fatalf("closing handle after protected release left active count %d", manager.activeArtifacts[ref])
		}
	})
}

func TestStagingCleanupNamespaceFailure(t *testing.T) {
	const (
		unknown = stagingPrefix + "unknown"
		extra   = stagingPrefix + "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	)
	syncErr := errors.New("injected staging namespace sync failure")

	t.Run("discard release survives failed namespace barrier", func(t *testing.T) {
		ref := stagingPrefix + "33333333333333333333333333333333"
		manager, storage, checkpoints := newDiscardTestManager(t, "/discard-sync", ref)
		storage.syncErr = syncErr
		if err := os.WriteFile(filepath.Join(storage.root, filepath.FromSlash(unknown)), []byte("unknown"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(storage.root, filepath.FromSlash(extra)), []byte("published"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := manager.DiscardOwned(context.Background(), "/discard-sync")
		if !errors.Is(err, syncErr) {
			t.Fatalf("discard sync error = %v, want original sync failure", err)
		}
		if !checkpoints.deleted || !reflect.DeepEqual(*storage.events, []string{
			"release:/discard-sync:" + ref, "remove:" + ref, "sync",
		}) {
			t.Fatalf("discard failure order/ownership = deleted %t events %v", checkpoints.deleted, *storage.events)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); !os.IsNotExist(err) {
			t.Fatalf("unlinked discard artifact remains: %v", err)
		}
		for _, retained := range []string{unknown, extra} {
			if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(retained))); err != nil {
				t.Errorf("unrelated or published bytes %q were changed: %v", retained, err)
			}
		}
		if err := manager.DiscardOwned(context.Background(), "/discard-sync"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("failed barrier resurrected checkpoint: repeated discard error = %v", err)
		}
	})

	t.Run("artifact discard sync failure leaves released orphan state", func(t *testing.T) {
		ref := stagingPrefix + "33333333333333333333333333333334"
		path := "/artifact-discard-sync"
		manager, storage, checkpoints := newDiscardTestManager(t, path, ref)
		storage.syncErr = syncErr
		artifact, err := manager.OpenOwned(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		if err := artifact.Discard(context.Background()); !errors.Is(err, syncErr) {
			t.Fatalf("artifact discard sync error = %v, want original sync failure", err)
		}
		if !checkpoints.deleted || !artifact.closed || artifact.file != nil || manager.activeArtifacts[ref] != 0 {
			t.Fatalf("failed namespace barrier resurrected ownership or active state: deleted=%t closed=%t file=%v active=%d",
				checkpoints.deleted, artifact.closed, artifact.file, manager.activeArtifacts[ref])
		}
		if !reflect.DeepEqual(*storage.events, []string{
			"release:" + path + ":" + ref, "remove:" + ref, "sync",
		}) {
			t.Fatalf("artifact discard sync failure order = %v", *storage.events)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); !os.IsNotExist(err) {
			t.Fatalf("artifact discard did not unlink released bytes: %v", err)
		}
		if _, ok, err := checkpoints.GetCheckpoint(context.Background(), path); err != nil || ok {
			t.Fatalf("artifact discard sync failure resurrected checkpoint: ok=%t err=%v", ok, err)
		}
	})

	t.Run("abandoned cleanup returns unadvanced cursor on failed barrier", func(t *testing.T) {
		ref := stagingPrefix + "44444444444444444444444444444444"
		manager, storage := newReclaimTestManager(t, nil)
		var events []string
		storage.events = &events
		storage.syncErr = syncErr
		checkpoint := state.Checkpoint{
			Path: "/abandoned", SourceIdentity: "source", ArtifactRef: ref,
			Offset: int64(len("reclaim me")), ProgressUnixNS: time.Now().Add(-48 * time.Hour).UnixNano(),
		}
		checkpoints := newLargeReclaimCheckpoints([]state.Checkpoint{checkpoint}, &events)
		manager.checkpoints = checkpoints
		createOldReclaimCandidate(t, storage, filepath.Base(ref))
		if err := os.WriteFile(filepath.Join(storage.root, filepath.FromSlash(unknown)), []byte("unknown"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(storage.root, filepath.FromSlash(extra)), []byte("published"), 0o600); err != nil {
			t.Fatal(err)
		}

		next, done, bytes, inodes, err := manager.ReclaimAbandonedCheckpoints(
			context.Background(), state.CheckpointReclaimCursor{}, time.Now().Add(-24*time.Hour).UnixNano(), 16, 1<<20, 4)
		if !errors.Is(err, syncErr) || next.Valid || done || bytes != 0 || inodes != 0 {
			t.Fatalf("failed abandoned cleanup = (%+v, %t, %d, %d, %v), want original cursor, zero reclaimed counts and sync error", next, done, bytes, inodes, err)
		}
		if !checkpoints.deletedByPath[checkpoint.Path] || !reflect.DeepEqual(events, []string{
			"delete:/abandoned", "remove:" + ref, "sync",
		}) {
			t.Fatalf("abandoned cleanup order/ownership = deleted %t events %v", checkpoints.deletedByPath[checkpoint.Path], events)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); !os.IsNotExist(err) {
			t.Fatalf("released abandoned artifact remains: %v", err)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(unknown))); err != nil {
			t.Fatalf("unknown bytes were changed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(extra))); err != nil {
			t.Fatalf("published bytes were changed: %v", err)
		}
	})

	t.Run("orphan sweep returns unadvanced cursor on failed barrier", func(t *testing.T) {
		ref := stagingPrefix + "55555555555555555555555555555555"
		manager, storage := newReclaimTestManager(t, nil)
		var events []string
		storage.events = &events
		storage.syncErr = syncErr
		createOldReclaimCandidate(t, storage, filepath.Base(ref))
		if err := os.WriteFile(filepath.Join(storage.root, filepath.FromSlash(unknown)), []byte("unknown"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(storage.root, filepath.FromSlash(extra)), []byte("published"), 0o600); err != nil {
			t.Fatal(err)
		}

		next, done, bytes, inodes, err := manager.ReclaimOrphans(
			context.Background(), 0, time.Now().Add(-24*time.Hour), 16, 1<<20, 4)
		if !errors.Is(err, syncErr) || next != 0 || done || bytes != int64(len("reclaim me")) || inodes != 1 {
			t.Fatalf("failed orphan cleanup = (%d, %t, %d, %d, %v), want original cursor and sync error", next, done, bytes, inodes, err)
		}
		if !reflect.DeepEqual(events, []string{"remove:" + ref, "sync"}) {
			t.Fatalf("orphan cleanup order = %v", events)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); !os.IsNotExist(err) {
			t.Fatalf("orphan remains after unlink: %v", err)
		}
		for _, retained := range []string{unknown, extra} {
			if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(retained))); err != nil {
				t.Errorf("unknown or published bytes %q were changed: %v", retained, err)
			}
		}
	})

	t.Run("canceled discard does not release", func(t *testing.T) {
		ref := stagingPrefix + "66666666666666666666666666666666"
		manager, storage, checkpoints := newDiscardTestManager(t, "/canceled", ref)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := manager.DiscardOwned(ctx, "/canceled"); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled discard = %v, want context cancellation", err)
		}
		if checkpoints.deleted || len(*storage.events) != 0 {
			t.Fatalf("canceled discard changed ownership or namespace: deleted=%t events=%v", checkpoints.deleted, *storage.events)
		}
		if _, err := os.Stat(filepath.Join(storage.root, filepath.FromSlash(ref))); err != nil {
			t.Fatalf("canceled discard removed artifact: %v", err)
		}
	})
}
