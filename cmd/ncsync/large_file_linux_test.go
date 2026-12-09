//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ncsync/internal/publisher"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestLargeFileGuardedStorage(t *testing.T) {
	ctx := context.Background()
	generation, root := storageFixture(t)

	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatalf("open Linux guarded storage (openat2 support is required): %v", err)
	}
	var repository *state.Repository
	t.Cleanup(func() {
		if repository != nil {
			current := repository
			repository = nil
			if err := current.Close(); err != nil {
				t.Errorf("close state repository: %v", err)
			}
		}
		if guard != nil {
			current := guard
			guard = nil
			if err := current.Close(); err != nil {
				t.Errorf("close volume guard: %v", err)
			}
		}
	})
	closeStorage := func() error {
		var closeErr error
		if repository != nil {
			current := repository
			repository = nil
			closeErr = errors.Join(closeErr, current.Close())
		}
		if guard != nil {
			current := guard
			guard = nil
			closeErr = errors.Join(closeErr, current.Close())
		}
		return closeErr
	}
	capacity, err := guard.Capacity()
	if err != nil {
		t.Fatal(err)
	}
	const minimumFreeBytes = int64(6 << 30)
	if capacity.AvailableBytes < minimumFreeBytes {
		t.Fatalf("guarded volume reports %d free bytes, need at least %d for the large-file regression", capacity.AvailableBytes, minimumFreeBytes)
	}
	repository, err = state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	admission := resource.NewAdmission(plan)
	policy := staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16}
	newManager := func() *staging.Manager {
		t.Helper()
		manager, err := staging.NewManager(guard, repository, admission, policy)
		if err != nil {
			t.Fatal(err)
		}
		return manager
	}
	manager := newManager()

	// Sparse-extent evidence: this seeks past 4 GiB and checks the reported
	// extent. The hole is synthetic metadata evidence, not 4 GiB of hashed data.
	const sparseOffset = int64(4<<30) + 8193
	sparseSize := sparseOffset + 1
	sparseOwner := staging.Owner{Path: "sparse.bin", SourceIdentity: "sparse-source", Validator: `"sparse-v1"`}
	sparse, err := manager.Create(ctx, sparseOwner, sparseSize)
	if err != nil {
		t.Fatalf("reserve sparse metadata fixture: %v", err)
	}
	sparseRef := sparse.Ref()
	if err := sparse.Close(); err != nil {
		t.Fatal(err)
	}
	sparseFile, err := guard.OpenFile(sparseRef, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("open sparse artifact through guard: %v", err)
	}
	if offset, err := sparseFile.Seek(sparseOffset, io.SeekStart); err != nil || offset != sparseOffset {
		closeLargeFileTestResource(t, "sparse artifact", sparseFile)
		t.Fatalf("seek sparse artifact to %d: offset=%d err=%v", sparseOffset, offset, err)
	}
	if n, err := sparseFile.Write([]byte{0x5a}); err != nil || n != 1 {
		closeLargeFileTestResource(t, "sparse artifact", sparseFile)
		t.Fatalf("write sparse extent: n=%d err=%v", n, err)
	}
	if err := sparseFile.Sync(); err != nil {
		closeLargeFileTestResource(t, "sparse artifact", sparseFile)
		t.Fatal(err)
	}
	sparseInfo, err := sparseFile.Stat()
	if err != nil {
		closeLargeFileTestResource(t, "sparse artifact", sparseFile)
		t.Fatal(err)
	}
	if sparseInfo.Size() != sparseSize {
		closeLargeFileTestResource(t, "sparse artifact", sparseFile)
		t.Fatalf("sparse file size=%d, want %d", sparseInfo.Size(), sparseSize)
	}
	if err := sparseFile.Close(); err != nil {
		t.Fatal(err)
	}
	if err := repository.UpdateCheckpoint(ctx, state.Checkpoint{
		Path: sparseOwner.Path, SourceIdentity: sparseOwner.SourceIdentity,
		Validator: sparseOwner.Validator, Offset: sparseSize, ArtifactRef: sparseRef,
	}); err != nil {
		t.Fatal(err)
	}

	// Close both durable owners explicitly before reopening the guard and DB.
	if err := closeStorage(); err != nil {
		t.Fatal(err)
	}
	guard, err = volume.Open(generation)
	if err != nil {
		t.Fatalf("reopen guarded volume: %v", err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatalf("reopen state repository: %v", err)
	}
	manager = newManager()
	sparseCheckpoint, found, err := repository.GetCheckpoint(ctx, sparseOwner.Path)
	if err != nil || !found || sparseCheckpoint.Offset != sparseSize || sparseCheckpoint.ArtifactRef != sparseRef {
		t.Fatalf("sparse int64 checkpoint after reopen: %+v found=%v err=%v", sparseCheckpoint, found, err)
	}
	sparseOwned, err := manager.OpenOwned(ctx, sparseOwner.Path)
	if err != nil {
		t.Fatalf("OpenOwned sparse metadata checkpoint: %v", err)
	}
	if err := sparseOwned.Close(); err != nil {
		t.Fatal(err)
	}

	// Actual-byte evidence is independent: ResumeOwned hashes this small,
	// written prefix and admits only the unreceived remainder of a 5-GiB total.
	const expectedSize = int64(5 << 30)
	const prefixSize = 2 << 20
	prefixOwner := staging.Owner{Path: "resume.bin", SourceIdentity: "prefix-source", Validator: `"resume-v1"`}
	prefix := bytes.Repeat([]byte{0x37}, prefixSize)
	prefixDigest := sha256.Sum256(prefix)
	prefixArtifact, err := manager.Create(ctx, prefixOwner, expectedSize)
	if err != nil {
		t.Fatalf("reserve >4-GiB transfer: %v", err)
	}
	prefixRef := prefixArtifact.Ref()
	if n, err := prefixArtifact.Write(ctx, prefix); err != nil || n != len(prefix) {
		closeLargeFileTestResource(t, "prefix artifact", prefixArtifact)
		t.Fatalf("write real prefix: n=%d err=%v", n, err)
	}
	if err := prefixArtifact.SyncCheckpoint(ctx, prefixDigest[:]); err != nil {
		closeLargeFileTestResource(t, "prefix artifact", prefixArtifact)
		t.Fatal(err)
	}
	if err := prefixArtifact.Close(); err != nil {
		t.Fatal(err)
	}

	if err := closeStorage(); err != nil {
		t.Fatal(err)
	}
	guard, err = volume.Open(generation)
	if err != nil {
		t.Fatalf("reopen guarded volume for prefix recovery: %v", err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatalf("reopen repository for prefix recovery: %v", err)
	}
	manager = newManager()
	persistedPrefix, found, err := repository.GetCheckpoint(ctx, prefixOwner.Path)
	if err != nil || !found || persistedPrefix.Offset != int64(prefixSize) ||
		persistedPrefix.ArtifactRef != prefixRef || !bytes.Equal(persistedPrefix.Digest, prefixDigest[:]) {
		t.Fatalf("real-prefix checkpoint after reopen: %+v found=%v err=%v", persistedPrefix, found, err)
	}
	wrongOwner := prefixOwner
	wrongOwner.SourceIdentity = "different-source"
	if artifact, err := manager.ResumeOwned(ctx, wrongOwner, expectedSize); !errors.Is(err, staging.ErrArtifact) {
		if artifact != nil {
			closeLargeFileTestResource(t, "unexpected wrong-owner artifact", artifact)
		}
		t.Fatalf("resume accepted another owner: %v", err)
	}

	tampered := append([]byte(nil), prefix...)
	tampered[0] ^= 0xff
	corruptFile, err := guard.OpenFile(prefixRef, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := corruptFile.WriteAt(tampered[:1], 0); err != nil || n != 1 {
		closeLargeFileTestResource(t, "tampered prefix file", corruptFile)
		t.Fatalf("tamper actual prefix: n=%d err=%v", n, err)
	}
	if err := corruptFile.Sync(); err != nil {
		closeLargeFileTestResource(t, "tampered prefix file", corruptFile)
		t.Fatal(err)
	}
	if err := corruptFile.Close(); err != nil {
		t.Fatal(err)
	}
	if artifact, err := manager.ResumeOwned(ctx, prefixOwner, expectedSize); !errors.Is(err, staging.ErrArtifact) {
		if artifact != nil {
			closeLargeFileTestResource(t, "unexpected digest-mismatch artifact", artifact)
		}
		t.Fatalf("resume accepted a prefix with a mismatched digest: %v", err)
	}
	corruptFile, err = guard.OpenFile(prefixRef, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := corruptFile.WriteAt(prefix[:1], 0); err != nil || n != 1 {
		closeLargeFileTestResource(t, "restored prefix file", corruptFile)
		t.Fatalf("restore actual prefix: n=%d err=%v", n, err)
	}
	if err := corruptFile.Sync(); err != nil {
		closeLargeFileTestResource(t, "restored prefix file", corruptFile)
		t.Fatal(err)
	}
	if err := corruptFile.Close(); err != nil {
		t.Fatal(err)
	}
	resumed, err := manager.ResumeOwned(ctx, prefixOwner, expectedSize)
	if err != nil {
		t.Fatalf("resume verified actual prefix: %v", err)
	}
	readPrefix := make([]byte, len(prefix))
	if n, err := resumed.Read(readPrefix); err != nil || n != len(prefix) || !bytes.Equal(readPrefix, prefix) {
		closeLargeFileTestResource(t, "resumed prefix artifact", resumed)
		t.Fatalf("read verified prefix: n=%d err=%v", n, err)
	}
	remaining := expectedSize - int64(prefixSize)
	currentCapacity, err := guard.Capacity()
	if err != nil {
		closeLargeFileTestResource(t, "resumed prefix artifact", resumed)
		t.Fatal(err)
	}
	const admissionMargin = int64(1 << 20)
	competingBytes := currentCapacity.AvailableBytes - policy.RecoveryBytes - remaining - admissionMargin
	if competingBytes <= 0 ||
		competingBytes+remaining > currentCapacity.AvailableBytes-policy.RecoveryBytes ||
		competingBytes+expectedSize <= currentCapacity.AvailableBytes-policy.RecoveryBytes {
		closeLargeFileTestResource(t, "resumed prefix artifact", resumed)
		t.Fatalf("capacity boundary does not distinguish remainder from full-size reservation: available=%d remainder=%d competitor=%d", currentCapacity.AvailableBytes, remaining, competingBytes)
	}
	competingOwner := staging.Owner{Path: "capacity-probe.bin", SourceIdentity: "capacity-probe", Validator: `"probe-v1"`}
	probe, err := manager.Create(ctx, competingOwner, competingBytes)
	if err != nil {
		closeLargeFileTestResource(t, "resumed prefix artifact", resumed)
		t.Fatalf("remainder reservation did not admit a competing allocation: %v", err)
	}
	if err := probe.Close(); err != nil {
		closeLargeFileTestResource(t, "resumed prefix artifact", resumed)
		t.Fatalf("close capacity probe: %v", err)
	}
	if err := resumed.Close(); err != nil {
		t.Fatal(err)
	}

	// Real-byte replacement evidence: a verified old publication and durable
	// work row survive a rejected replacement, then a corrected replacement is
	// published and replayed after another checked close/reopen.
	published, err := publisher.New(guard, repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := published.Replay(ctx); err != nil {
		t.Fatal(err)
	}
	oldPayload := []byte("old successful content")
	oldDigest := sha256.Sum256(oldPayload)
	oldOwner := staging.Owner{Path: "file.txt", SourceIdentity: "file-source", Validator: `"file-v1"`}
	oldRef := createLargeFileTestArtifact(t, ctx, manager, oldOwner, oldPayload, oldDigest[:])
	oldEntry := state.Entry{
		Path: oldOwner.Path, Kind: state.EntryFile, RemoteID: "remote-old",
		Validator: oldOwner.Validator, RemoteSize: int64(len(oldPayload)),
		RemoteSizeKnown: true, Owned: true, Digest: oldDigest[:],
	}
	if err := published.PublishFile(ctx, oldEntry, oldRef); err != nil {
		t.Fatalf("publish old success history: %v", err)
	}
	priorSuccess := time.Now().Add(-time.Hour).UnixNano()
	recorded, err := repository.RecordReconciliationSuccess(ctx, priorSuccess)
	if err != nil || !recorded {
		t.Fatalf("seed durable reconciliation success: recorded=%v err=%v", recorded, err)
	}
	assertLargeFileReconciliationSuccess(t, repository, priorSuccess)
	if err := repository.PutWork(ctx, state.Work{Path: oldEntry.Path, Kind: int(state.EntryFile), State: state.WorkContent}); err != nil {
		t.Fatal(err)
	}

	newPayload := []byte("verified replacement")
	newDigest := sha256.Sum256(newPayload)
	newOwner := staging.Owner{Path: oldEntry.Path, SourceIdentity: oldOwner.SourceIdentity, Validator: `"file-v2"`}
	newRef := createLargeFileTestArtifact(t, ctx, manager, newOwner, newPayload, newDigest[:])
	newEntry := state.Entry{
		Path: newOwner.Path, Kind: state.EntryFile, RemoteID: "remote-new",
		Validator: newOwner.Validator, RemoteSize: int64(len(newPayload)),
		RemoteSizeKnown: true, Owned: true, Digest: newDigest[:],
	}
	badEntry := newEntry
	badEntry.Digest = append([]byte(nil), newDigest[:]...)
	badEntry.Digest[0] ^= 0xff
	failedPassTime := time.Unix(0, priorSuccess+1)
	err = runReconciliationSuccessPass(ctx, func(passCtx context.Context) error {
		return published.PublishFile(passCtx, badEntry, newRef)
	}, repository, func() time.Time { return failedPassTime })
	if err == nil {
		t.Fatal("failing replacement pass with a digest that differs from its checkpoint succeeded")
	}
	if actual, err := os.ReadFile(filepath.Join(root, "mirror", oldEntry.Path)); err != nil || !bytes.Equal(actual, oldPayload) {
		t.Fatalf("old content after failed replacement: %q err=%v", actual, err)
	}
	work, found, err := repository.GetWork(ctx, oldEntry.Path)
	if err != nil || !found || work.State != state.WorkContent {
		t.Fatalf("durable work after failed replacement: %+v found=%v err=%v", work, found, err)
	}
	success, found, err := repository.GetEntry(ctx, oldEntry.Path)
	if err != nil || !found || !success.Owned || !bytes.Equal(success.Digest, oldDigest[:]) {
		t.Fatalf("prior success history after failed replacement: %+v found=%v err=%v", success, found, err)
	}
	assertLargeFileReconciliationSuccess(t, repository, priorSuccess)
	if err := published.Replay(ctx); err != nil {
		t.Fatalf("clear failed replacement state with replay: %v", err)
	}
	if err := published.PublishFile(ctx, newEntry, newRef); err != nil {
		t.Fatalf("publish verified replacement: %v", err)
	}
	if err := repository.ResolveWork(ctx, oldEntry.Path, state.WorkContent); err != nil {
		t.Fatal(err)
	}
	if err := closeStorage(); err != nil {
		t.Fatal(err)
	}
	guard, err = volume.Open(generation)
	if err != nil {
		t.Fatalf("reopen guarded storage for publication replay: %v", err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatalf("reopen repository for publication replay: %v", err)
	}
	published, err = publisher.New(guard, repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := published.Replay(ctx); err != nil {
		t.Fatalf("replay verified publication: %v", err)
	}
	if actual, err := os.ReadFile(filepath.Join(root, "mirror", newEntry.Path)); err != nil || !bytes.Equal(actual, newPayload) {
		t.Fatalf("published replacement after replay: %q err=%v", actual, err)
	}
	success, found, err = repository.GetEntry(ctx, newEntry.Path)
	if err != nil || !found || !success.Owned || !bytes.Equal(success.Digest, newDigest[:]) {
		t.Fatalf("replacement success history after replay: %+v found=%v err=%v", success, found, err)
	}
	assertLargeFileReconciliationSuccess(t, repository, priorSuccess)
	if _, found, err := repository.GetWork(ctx, newEntry.Path); err != nil || found {
		t.Fatalf("work after verified publication: found=%v err=%v", found, err)
	}
	if _, found, err := repository.GetCheckpoint(ctx, newEntry.Path); err != nil || found {
		t.Fatalf("checkpoint after publication: found=%v err=%v", found, err)
	}
	if err := closeStorage(); err != nil {
		t.Fatal(err)
	}
}

func createLargeFileTestArtifact(t *testing.T, ctx context.Context, manager *staging.Manager, owner staging.Owner, payload, digest []byte) string {
	t.Helper()
	artifact, err := manager.Create(ctx, owner, int64(len(payload)))
	if err != nil {
		t.Fatalf("create artifact for %q: %v", owner.Path, err)
	}
	ref := artifact.Ref()
	if n, err := artifact.Write(ctx, payload); err != nil || n != len(payload) {
		closeLargeFileTestResource(t, "artifact for "+owner.Path, artifact)
		t.Fatalf("write artifact for %q: n=%d err=%v", owner.Path, n, err)
	}
	if err := artifact.SyncCheckpoint(ctx, digest); err != nil {
		closeLargeFileTestResource(t, "artifact for "+owner.Path, artifact)
		t.Fatalf("checkpoint artifact for %q: %v", owner.Path, err)
	}
	if err := artifact.Close(); err != nil {
		t.Fatalf("close artifact for %q: %v", owner.Path, err)
	}
	return ref
}

func assertLargeFileReconciliationSuccess(t *testing.T, repository *state.Repository, want int64) {
	t.Helper()
	timestamp, known, err := repository.LastReconciliationSuccess(context.Background())
	if err != nil || !known || timestamp != want {
		t.Fatalf("durable reconciliation success=(%d, %v, %v), want (%d, true, nil)", timestamp, known, err, want)
	}
}

func closeLargeFileTestResource(t *testing.T, name string, resource interface{ Close() error }) {
	t.Helper()
	if err := resource.Close(); err != nil {
		t.Errorf("close %s: %v", name, err)
	}
}
