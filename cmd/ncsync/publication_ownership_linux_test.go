//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"os"
	"testing"
	"time"

	"ncsync/internal/publisher"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestPublicationIntentRetention(t *testing.T) {
	ctx := context.Background()
	fixture := newPublicationOwnershipFixture(t)

	publishedPayload := []byte("owned published control bytes")
	publishedDigest := sha256.Sum256(publishedPayload)
	publishedEntry := state.Entry{
		Path: "published-control.txt", Kind: state.EntryFile, RemoteID: "control-remote",
		Validator: `"control-v1"`, RemoteSize: int64(len(publishedPayload)), RemoteSizeKnown: true,
		ModifiedUnixNano: 1700000001, ObservedUnixNano: 1700000002, Owned: true,
		Digest: append([]byte(nil), publishedDigest[:]...),
	}
	publishedRef := stagePublicationPayload(t, fixture, publishedEntry, publishedPayload)
	pub, err := publisher.New(fixture.guard, fixture.repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := pub.Replay(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pub.PublishFile(ctx, publishedEntry, publishedRef); err != nil {
		t.Fatalf("publish control file: %v", err)
	}
	publishedPath := "mirror/" + publishedEntry.Path
	unknownMirrorPath := "mirror/untracked-control.bin"
	unknownMirrorBytes := []byte("unowned mirror bytes")
	writeGuardedFile(t, fixture.guard, unknownMirrorPath, unknownMirrorBytes)
	unknownStagePath := "control/staging/unknown.tmp"
	unknownStageBytes := []byte("unknown staging bytes")
	writeGuardedFile(t, fixture.guard, unknownStagePath, unknownStageBytes)

	targetPayload := []byte("complete prepared payload retained despite stale observation")
	targetDigest := sha256.Sum256(targetPayload)
	target := state.Entry{
		Path: "unfinished.txt", Kind: state.EntryFile,
		Validator: `"version-before-change"`, RemoteSize: int64(len(targetPayload)),
		RemoteSizeKnown: true, ModifiedUnixNano: 1700000101, ObservedUnixNano: 1700000102,
		Owned: true, Digest: append([]byte(nil), targetDigest[:]...),
	}
	oldStagedPayload := []byte("previous staged attempt for the same path")
	oldAttempt := target
	oldAttempt.RemoteID = "previous-attempt-remote"
	oldRef := stagePublicationPayload(t, fixture, oldAttempt, oldStagedPayload)
	oldCheckpoint, found, err := fixture.repo.GetCheckpoint(ctx, target.Path)
	if err != nil || !found || oldCheckpoint.ArtifactRef != oldRef {
		t.Fatalf("old checkpoint before explicit discard: %+v found=%v err=%v", oldCheckpoint, found, err)
	}
	if err := fixture.stager.DiscardOwned(ctx, target.Path); err != nil {
		t.Fatalf("discard prior unprotected checkpoint: %v", err)
	}
	intent := seedPreparedPublication(t, fixture.guard, fixture.repo, fixture.stager, target, targetPayload)
	checkpoint, found, err := fixture.repo.GetCheckpoint(ctx, target.Path)
	if err != nil || !found {
		t.Fatalf("seeded checkpoint: found=%v err=%v", found, err)
	}
	if checkpoint.ArtifactRef == oldRef {
		t.Fatalf("new staged artifact reused previously discarded reference %q", oldRef)
	}
	if checkpoint.ArtifactRef == "" || checkpoint.Offset != int64(len(targetPayload)) ||
		!bytes.Equal(checkpoint.Digest, targetDigest[:]) {
		t.Fatalf("seeded checkpoint does not own complete target: %+v", checkpoint)
	}
	artifact, err := fixture.guard.OpenFile(checkpoint.ArtifactRef, os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	info, statErr := artifact.Stat()
	closeErr := artifact.Close()
	if statErr != nil || closeErr != nil {
		t.Fatalf("inspect seeded closed stage: stat=%v close=%v", statErr, closeErr)
	}
	if !info.ModTime().Before(time.Unix(100, 0)) {
		t.Fatalf("staged artifact was not old-mtime: %v", info.ModTime())
	}
	if checkpoint.ProgressUnixNS <= 0 || checkpoint.ProgressUnixNS <= info.ModTime().UnixNano() {
		t.Fatalf("checkpoint progress should remain real and newer than stage mtime: %+v mtime=%v",
			checkpoint, info.ModTime())
	}

	commitChangedTargetObservation(t, fixture, target, publishedEntry)
	assertPublicationOwnershipRetained(t, fixture, intent, checkpoint, targetPayload,
		publishedPath, publishedPayload, unknownMirrorPath, unknownMirrorBytes,
		unknownStagePath, unknownStageBytes)
	if err := fixture.repo.DeleteCheckpoint(ctx, target.Path, oldRef); err == nil {
		t.Fatal("stale old-ref DeleteCheckpoint released the replacement checkpoint")
	}
	assertPublicationOwnershipRetained(t, fixture, intent, checkpoint, targetPayload,
		publishedPath, publishedPayload, unknownMirrorPath, unknownMirrorBytes,
		unknownStagePath, unknownStageBytes)

	cutoffNS := checkpoint.ProgressUnixNS + int64(time.Second)
	if cutoffNS <= checkpoint.ProgressUnixNS {
		t.Fatalf("cutoff %d must be later than checkpoint progress %d", cutoffNS, checkpoint.ProgressUnixNS)
	}
	if candidates, _, _, err := fixture.repo.ReclaimableCheckpointsPage(
		ctx, cutoffNS, state.CheckpointReclaimCursor{}, 16); err != nil {
		t.Fatal(err)
	} else if len(candidates) != 1 || candidates[0].Path != target.Path ||
		candidates[0].ArtifactRef != checkpoint.ArtifactRef ||
		candidates[0].ProgressUnixNS != checkpoint.ProgressUnixNS {
		t.Fatalf("checkpoint is not cleanup-eligible at explicit cutoff: %+v", candidates)
	}

	assertPublicationOwnershipRetained(t, fixture, intent, checkpoint, targetPayload,
		publishedPath, publishedPayload, unknownMirrorPath, unknownMirrorBytes,
		unknownStagePath, unknownStageBytes)

	if err := fixture.stager.DiscardOwned(ctx, target.Path); err == nil {
		t.Fatal("DiscardOwned released a checkpoint protected by an unfinished intent")
	}
	assertPublicationOwnershipRetained(t, fixture, intent, checkpoint, targetPayload,
		publishedPath, publishedPayload, unknownMirrorPath, unknownMirrorBytes,
		unknownStagePath, unknownStageBytes)

	next, done, removedBytes, removedInodes, err := fixture.stager.ReclaimAbandonedCheckpoints(
		ctx, state.CheckpointReclaimCursor{}, cutoffNS, 16, 1<<20, 16)
	if err != nil {
		t.Fatalf("reclaim eligible abandoned checkpoint: %v", err)
	}
	if !done || next != (state.CheckpointReclaimCursor{}) || removedBytes != 0 || removedInodes != 0 {
		t.Fatalf("protected abandoned checkpoint cleanup = (%+v,%v,%d,%d), want no removal",
			next, done, removedBytes, removedInodes)
	}
	assertPublicationOwnershipRetained(t, fixture, intent, checkpoint, targetPayload,
		publishedPath, publishedPayload, unknownMirrorPath, unknownMirrorBytes,
		unknownStagePath, unknownStageBytes)

	if err := fixture.repo.DeleteCheckpoint(ctx, target.Path, checkpoint.ArtifactRef); err == nil {
		t.Fatal("stale exact-ref DeleteCheckpoint released a checkpoint protected by an unfinished intent")
	}
	assertPublicationOwnershipRetained(t, fixture, intent, checkpoint, targetPayload,
		publishedPath, publishedPayload, unknownMirrorPath, unknownMirrorBytes,
		unknownStagePath, unknownStageBytes)

	orphanCutoff := time.Unix(0, cutoffNS)
	var cursor int64
	for page := 0; page < 4; page++ {
		next, done, removedBytes, removedInodes, err := fixture.stager.ReclaimOrphans(
			ctx, cursor, orphanCutoff, 256, 1<<20, 16)
		if err != nil {
			t.Fatalf("sweep staging orphans page %d: %v", page+1, err)
		}
		if removedBytes != 0 || removedInodes != 0 {
			t.Fatalf("orphan sweep removed bytes/inodes (%d,%d) from protected fixture", removedBytes, removedInodes)
		}
		assertPublicationOwnershipRetained(t, fixture, intent, checkpoint, targetPayload,
			publishedPath, publishedPayload, unknownMirrorPath, unknownMirrorBytes,
			unknownStagePath, unknownStageBytes)
		if done {
			break
		}
		if page == 3 {
			t.Fatal("orphan sweep did not finish within four bounded directory pages")
		}
		cursor = next
	}
}

func stagePublicationPayload(t *testing.T, fixture *publicationOwnershipFixture,
	entry state.Entry, payload []byte) string {
	t.Helper()
	digest := sha256.Sum256(payload)
	artifact, err := fixture.stager.Create(context.Background(), staging.Owner{
		Path: entry.Path, SourceIdentity: entry.RemoteID, Validator: entry.Validator,
	}, int64(len(payload)))
	if err != nil {
		t.Fatal(err)
	}
	if n, err := artifact.Write(context.Background(), payload); err != nil || n != len(payload) {
		closeErr := artifact.Close()
		t.Fatalf("write control publication payload: n=%d err=%v close=%v", n, err, closeErr)
	}
	if err := artifact.SyncCheckpoint(context.Background(), digest[:]); err != nil {
		closeErr := artifact.Close()
		t.Fatalf("sync control publication checkpoint: %v (close: %v)", err, closeErr)
	}
	ref := artifact.Ref()
	if err := artifact.Close(); err != nil {
		t.Fatalf("close control publication artifact: %v", err)
	}
	return ref
}

func commitChangedTargetObservation(t *testing.T, fixture *publicationOwnershipFixture,
	target, published state.Entry) {
	t.Helper()
	ctx := context.Background()
	scan, err := fixture.repo.StartScan(ctx, "", time.Now().UnixNano())
	if err != nil {
		t.Fatal(err)
	}
	defer fixture.repo.ReleaseScan(scan)
	changed := target
	changed.RemoteID = "remote-after-change"
	changed.Validator = `"version-after-change"`
	changed.ModifiedUnixNano++
	changed.ObservedUnixNano++
	if err := fixture.repo.PutScanObservations(ctx, []state.ScanObservation{
		{ScanID: scan.ID, Entry: state.Entry{Kind: state.EntryDirectory}},
		{ScanID: scan.ID, Entry: changed},
		{ScanID: scan.ID, Entry: published},
	}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repo.CommitDirectoryScan(ctx, scan.ID, time.Now().UnixNano(), time.Now().UnixNano()); err != nil {
		t.Fatal(err)
	}
	stored, found, err := fixture.repo.GetEntry(ctx, target.Path)
	if err != nil || !found || stored.RemoteID != changed.RemoteID ||
		stored.Validator != changed.Validator || stored.ObservedUnixNano != changed.ObservedUnixNano {
		t.Fatalf("changed remote observation not committed: entry=%+v found=%v err=%v", stored, found, err)
	}
}

func assertPublicationOwnershipRetained(t *testing.T, fixture *publicationOwnershipFixture,
	intent state.Intent, checkpoint state.Checkpoint, payload []byte,
	publishedPath string, publishedBytes []byte, unknownMirrorPath string, unknownMirrorBytes []byte,
	unknownStagePath string, unknownStageBytes []byte) {
	t.Helper()
	ctx := context.Background()
	gotCheckpoint, found, err := fixture.repo.GetCheckpoint(ctx, checkpoint.Path)
	if err != nil || !found || gotCheckpoint.Path != checkpoint.Path ||
		gotCheckpoint.SourceIdentity != checkpoint.SourceIdentity ||
		gotCheckpoint.Validator != checkpoint.Validator || gotCheckpoint.Offset != checkpoint.Offset ||
		gotCheckpoint.ArtifactRef != checkpoint.ArtifactRef ||
		gotCheckpoint.ProgressUnixNS != checkpoint.ProgressUnixNS ||
		!bytes.Equal(gotCheckpoint.Digest, checkpoint.Digest) {
		t.Fatalf("checkpoint ownership changed: %+v found=%v err=%v; want %+v",
			gotCheckpoint, found, err, checkpoint)
	}
	intents, err := fixture.repo.IntentsPage(ctx, 1, state.IntentCursor{}, 8)
	if err != nil || len(intents) != 1 || !samePreparedIntent(intents[0], intent) {
		t.Fatalf("prepared intent changed: intents=%+v err=%v; want %+v", intents, err, intent)
	}
	if got := readGuardedFile(t, fixture.guard, checkpoint.ArtifactRef); !bytes.Equal(got, payload) {
		t.Fatalf("staged bytes changed: got=%q want=%q", got, payload)
	}
	if got := readGuardedFile(t, fixture.guard, publishedPath); !bytes.Equal(got, publishedBytes) {
		t.Fatalf("published control bytes changed: got=%q want=%q", got, publishedBytes)
	}
	if got := readGuardedFile(t, fixture.guard, unknownMirrorPath); !bytes.Equal(got, unknownMirrorBytes) {
		t.Fatalf("unknown mirror bytes changed: got=%q want=%q", got, unknownMirrorBytes)
	}
	if got := readGuardedFile(t, fixture.guard, unknownStagePath); !bytes.Equal(got, unknownStageBytes) {
		t.Fatalf("unknown staging bytes changed: got=%q want=%q", got, unknownStageBytes)
	}
}

func samePreparedIntent(got, want state.Intent) bool {
	return got.ID == want.ID && got.Version == want.Version && got.Kind == want.Kind &&
		got.Path == want.Path && got.State == want.State && got.OldIdentity == want.OldIdentity &&
		bytes.Equal(got.OldDigest, want.OldDigest) && got.NewIdentity == want.NewIdentity &&
		bytes.Equal(got.NewDigest, want.NewDigest) && got.CreatedUnixNS == want.CreatedUnixNS
}

func readGuardedFile(t *testing.T, guard *volume.Guard, name string) []byte {
	t.Helper()
	file, err := guard.OpenFile(name, os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("open guarded file %q: %v", name, err)
	}
	data, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read guarded file %q: read=%v close=%v", name, readErr, closeErr)
	}
	return data
}
