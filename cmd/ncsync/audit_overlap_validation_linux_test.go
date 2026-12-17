//go:build linux

package main

import (
	"bytes"
	"context"
	"testing"
	"time"

	"ncsync/internal/state"
)

func TestAuditOverlapFreshListing(t *testing.T) {
	result := runAuditOverlapReplacement(t)
	ctx, cancel := context.WithTimeout(context.Background(), auditOverlapDeadline)
	defer cancel()

	if result.batch.Kind != state.AuditRemote || result.batch.Examined != 1 ||
		result.batch.Missed != 0 || result.batch.RepairsQueued != 0 || result.batch.CycleComplete {
		t.Fatalf("overlapping audit result = %+v, want the replaced file set aside: no miss, no repair", result.batch)
	}
	// The audit re-checks an entry before queueing a repair, but a replacement can
	// still land between that check and the queueing. Queue the repair directly to
	// keep covering what a fresh listing does with a marker for a replaced owner.
	if err := result.repository.QueueAuditRepair(ctx, result.path, time.Now().UnixNano()); err != nil {
		t.Fatalf("queue repair for replaced owner: %v", err)
	}
	if hasRepair, err := result.repository.HasAuditRepair(ctx, result.path); err != nil || !hasRepair {
		t.Fatalf("repair marker after completed audit = (%v, %v), want retained", hasRepair, err)
	}
	parentWork, found, err := result.repository.GetWork(ctx, "")
	if err != nil || !found || parentWork.State != state.WorkDirectoryScan {
		t.Fatalf("parent work after completed audit = (%+v, found=%v, err=%v), want fresh directory scan",
			parentWork, found, err)
	}
	targetWork, found, err := result.repository.GetWork(ctx, result.path)
	if err != nil || found {
		t.Fatalf("target work after completed audit = (%+v, found=%v, err=%v), want no content work",
			targetWork, found, err)
	}

	rootEntry, rootFound, err := result.repository.GetEntry(ctx, "")
	if err != nil || !rootFound || rootEntry.Kind != state.EntryDirectory {
		t.Fatalf("current durable root = (%+v, found=%v, err=%v), want directory",
			rootEntry, rootFound, err)
	}
	currentEntry, currentFound, err := result.repository.GetEntry(ctx, result.path)
	if err != nil || !currentFound || currentEntry.Path != result.path ||
		currentEntry.Kind != state.EntryFile || !currentEntry.Owned ||
		currentEntry.RemoteID != result.replacementEntry.RemoteID ||
		currentEntry.Validator != result.replacementEntry.Validator ||
		currentEntry.RemoteSize != result.replacementEntry.RemoteSize ||
		currentEntry.RemoteSizeKnown != result.replacementEntry.RemoteSizeKnown ||
		currentEntry.RemoteChecksum != result.replacementEntry.RemoteChecksum ||
		currentEntry.Encrypted != result.replacementEntry.Encrypted ||
		currentEntry.ModifiedUnixNano != result.replacementEntry.ModifiedUnixNano ||
		!bytes.Equal(currentEntry.Digest, result.replacementEntry.Digest) {
		t.Fatalf("current durable replacement entry = (%+v, found=%v, err=%v), want owned replacement %+v",
			currentEntry, currentFound, err, result.replacementEntry)
	}

	listingAt := time.Now()
	scan, err := result.repository.StartScan(ctx, "", listingAt.UnixNano())
	if err != nil {
		t.Fatalf("start fresh parent listing: %v", err)
	}
	scanReleased := false
	defer func() {
		if !scanReleased {
			result.repository.ReleaseScan(scan)
		}
	}()

	rootObservation := rootEntry
	rootObservation.ObservedUnixNano = listingAt.UnixNano()
	targetObservation := currentEntry
	targetObservation.ObservedUnixNano = listingAt.UnixNano()
	if err := result.repository.PutScanObservations(ctx, []state.ScanObservation{
		{ScanID: scan.ID, Entry: rootObservation},
		{ScanID: scan.ID, Entry: targetObservation},
	}); err != nil {
		t.Fatalf("stage fresh parent listing observations: %v", err)
	}
	targetWork, found, err = result.repository.GetWork(ctx, result.path)
	if err != nil || found {
		t.Fatalf("target work during provisional parent listing = (%+v, found=%v, err=%v), want none",
			targetWork, found, err)
	}
	if hasRepair, err := result.repository.HasAuditRepair(ctx, result.path); err != nil || !hasRepair {
		t.Fatalf("repair marker during provisional parent listing = (%v, %v), want retained",
			hasRepair, err)
	}

	completedAt := time.Now().UnixNano()
	if err := result.repository.CommitDirectoryScan(ctx, scan.ID, completedAt, completedAt); err != nil {
		t.Fatalf("commit fresh parent listing: %v", err)
	}
	result.repository.ReleaseScan(scan)
	scanReleased = true

	targetWork, found, err = result.repository.GetWork(ctx, result.path)
	if err != nil || !found || targetWork.State != state.WorkContent {
		t.Fatalf("target work after committed fresh listing = (%+v, found=%v, err=%v), want content work",
			targetWork, found, err)
	}
	if hasRepair, err := result.repository.HasAuditRepair(ctx, result.path); err != nil || !hasRepair {
		t.Fatalf("repair marker after committed fresh listing = (%v, %v), want retained",
			hasRepair, err)
	}
	storedEntry, found, err := result.repository.GetEntry(ctx, result.path)
	if err != nil || !found || storedEntry.Path != currentEntry.Path ||
		storedEntry.Kind != currentEntry.Kind || !storedEntry.Owned ||
		storedEntry.RemoteID != currentEntry.RemoteID ||
		storedEntry.Validator != currentEntry.Validator ||
		storedEntry.RemoteSize != currentEntry.RemoteSize ||
		storedEntry.RemoteSizeKnown != currentEntry.RemoteSizeKnown ||
		storedEntry.RemoteChecksum != currentEntry.RemoteChecksum ||
		storedEntry.Encrypted != currentEntry.Encrypted ||
		storedEntry.ModifiedUnixNano != currentEntry.ModifiedUnixNano ||
		!bytes.Equal(storedEntry.Digest, currentEntry.Digest) {
		t.Fatalf("durable replacement after committed listing = (%+v, found=%v, err=%v), want unchanged owner %+v",
			storedEntry, found, err, currentEntry)
	}
	if got := readAuditOverlapGuardedFile(t, result.guard, result.path); !bytes.Equal(got, result.replacementBytes) {
		t.Fatalf("guarded mirror after committed listing = %q, want replacement bytes %q",
			got, result.replacementBytes)
	}
}
