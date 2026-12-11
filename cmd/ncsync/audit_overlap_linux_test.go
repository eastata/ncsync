//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"ncsync/internal/audit"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

type auditOverlapReplacementRun struct {
	fixture          *auditOverlapLinuxFixture
	repository       *state.Repository
	guard            *volume.Guard
	path             string
	initialEntry     state.Entry
	replacementEntry state.Entry
	replacementBytes []byte
	entryAfter       state.Entry
	progressBefore   state.AuditProgress
	progressAfter    state.AuditProgress
	workBefore       state.Work
	workBeforeFound  bool
	workAfter        state.Work
	batch            audit.BatchResult
	repairBefore     bool
	repairAfter      bool
}

func TestAuditOverlapReplacement(t *testing.T) {
	result := runAuditOverlapReplacement(t)
	if result.batch.Kind != state.AuditRemote || result.batch.Examined != 1 ||
		result.batch.Missed != 1 || result.batch.RepairsQueued != 1 || result.batch.CycleComplete {
		t.Fatalf("overlapping audit result = %+v, want one missed repair and incomplete cycle", result.batch)
	}
	if !result.entryAfter.Owned || result.entryAfter.RemoteID != result.replacementEntry.RemoteID ||
		result.entryAfter.Validator != result.replacementEntry.Validator ||
		result.entryAfter.RemoteSize != result.replacementEntry.RemoteSize ||
		!bytes.Equal(result.entryAfter.Digest, result.replacementEntry.Digest) {
		t.Fatalf("durable entry after stale audit = %+v, want replacement owner %+v",
			result.entryAfter, result.replacementEntry)
	}
	if got := readAuditOverlapGuardedFile(t, result.guard, result.path); !bytes.Equal(got, result.replacementBytes) {
		t.Fatalf("guarded mirror after stale audit = %q, want replacement bytes %q", got, result.replacementBytes)
	}
	if result.repairBefore || !result.repairAfter {
		t.Fatalf("audit repair transition = (%v, %v), want (false, true)", result.repairBefore, result.repairAfter)
	}
	if result.workAfter.State != state.WorkDirectoryScan {
		t.Fatalf("root work after audit repair = %+v, want fresh parent directory scan", result.workAfter)
	}
	if !result.workBeforeFound || result.workBefore.State != state.WorkDirectoryCheck ||
		result.workAfter.State == result.workBefore.State {
		t.Fatalf("parent work transition = (%+v, found=%v) -> (%+v), want directory check upgraded to fresh scan",
			result.workBefore, result.workBeforeFound, result.workAfter)
	}
	if !result.progressAfter.CursorValid || result.progressAfter.Cursor != result.path ||
		result.progressAfter.CycleSeen != result.progressBefore.CycleSeen+1 ||
		result.progressAfter.CycleMissed != result.progressBefore.CycleMissed+1 ||
		result.progressAfter.LastComplete != result.progressBefore.LastComplete ||
		result.progressAfter.LastMissed != result.progressBefore.LastMissed {
		t.Fatalf("remote audit progress after one missed selection = %+v, baseline %+v",
			result.progressAfter, result.progressBefore)
	}
	if result.progressAfter.CycleStarted == 0 || result.progressAfter.CycleSeen != 1 ||
		result.progressAfter.CycleMissed != 1 {
		t.Fatalf("remote audit cycle after overlapping selection = %+v, want one seen/missed item", result.progressAfter)
	}
}

// runAuditOverlapReplacement performs and joins a real guarded audit/replacement
// overlap, leaving its storage live for follow-up Linux ownership regressions.
func runAuditOverlapReplacement(t *testing.T) auditOverlapReplacementRun {
	t.Helper()
	const path = "owned.bin"
	initial := []byte("initial owned audit bytes")
	mismatchingRemote := bytes.Repeat([]byte{'x'}, len(initial))
	replacement := []byte("replacement bytes are now durable")

	fixture := newAuditOverlapLinuxFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), auditOverlapDeadline)
	defer cancel()
	result := auditOverlapReplacementRun{
		fixture: fixture, repository: fixture.repo, guard: fixture.guard,
		path: path, replacementBytes: append([]byte(nil), replacement...),
	}
	initialEntry, err := fixture.publish(ctx, state.Entry{
		Path: path, Kind: state.EntryFile, RemoteID: "audit-overlap-initial",
		Validator: `"audit-overlap-initial-v1"`,
	}, initial)
	if err != nil {
		t.Fatalf("publish initial owned audit file: %v", err)
	}
	result.initialEntry = initialEntry

	now := time.Now()
	if err := fixture.repo.AdvanceAuditProgress(ctx, state.AuditRemote, "", 0, 0, true, now.UnixNano()); err != nil {
		t.Fatalf("seed completed remote audit baseline: %v", err)
	}
	if err := fixture.repo.AdvanceAuditProgress(ctx, state.AuditRemote, "", 0, 0, false, now.Add(time.Nanosecond).UnixNano()); err != nil {
		t.Fatalf("seed remote audit cursor after root: %v", err)
	}
	progressBefore, err := fixture.repo.GetAuditProgress(ctx, state.AuditRemote)
	if err != nil {
		t.Fatalf("read remote audit baseline: %v", err)
	}
	if !progressBefore.CursorValid || progressBefore.Cursor != "" || progressBefore.LastComplete == 0 ||
		progressBefore.CycleSeen != 0 || progressBefore.CycleMissed != 0 {
		t.Fatalf("remote audit baseline = %+v, want completed prior cycle and cursor just after root", progressBefore)
	}
	result.progressBefore = progressBefore

	entryBefore, found, err := fixture.repo.GetEntry(ctx, path)
	if err != nil || !found || !entryBefore.Owned ||
		!bytes.Equal(entryBefore.Digest, initialEntry.Digest) ||
		!bytes.Equal(readAuditOverlapGuardedFile(t, fixture.guard, path), initial) {
		t.Fatalf("initial durable file = (%+v, found=%v, err=%v)", entryBefore, found, err)
	}
	repairBefore, err := fixture.repo.HasAuditRepair(ctx, path)
	if err != nil || repairBefore {
		t.Fatalf("initial audit repair = (%v, %v), want false", repairBefore, err)
	}

	remote := newAuditOverlapRemote(path, mismatchingRemote)
	auditor, err := audit.New(fixture.repo, audit.GuardedLocalFiles{Guard: fixture.guard}, remote,
		audit.Options{
			Admission: fixture.admission, BatchSize: 1,
			Now: func() time.Time { return now.Add(2 * time.Second) },
		})
	if err != nil {
		t.Fatalf("create guarded audit-overlap auditor: %v", err)
	}
	gate := newAuditGate()
	gate.Resume()
	auditCtx, finish, admitted := gate.Begin(ctx, state.AuditRemote)
	if !admitted {
		t.Fatal("remote audit was not admitted by an open gate")
	}
	type runResult struct {
		result audit.BatchResult
		err    error
	}
	runDone := make(chan struct{})
	var run runResult
	go func() {
		defer close(runDone)
		defer finish()
		run.result, run.err = auditor.RunBatch(auditCtx, state.AuditRemote)
	}()
	t.Cleanup(func() {
		remote.release()
		timer := time.NewTimer(auditOverlapDeadline)
		defer timer.Stop()
		select {
		case <-runDone:
		case <-timer.C:
			t.Errorf("timed out joining remote audit during cleanup")
		}
	})

	select {
	case got := <-remote.opened:
		if got != path {
			t.Fatalf("selected remote audit path = %q, want %q", got, path)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for remote audit selection: %v", ctx.Err())
	}
	awaitAuditOverlapSignal(t, remote.body.entered, "remote body read")

	// A committed remote scan invalidates the selected entry's old owner
	// metadata, but leaves its locally published digest and bytes intact. The
	// real publisher then adopts that current remote owner using staged bytes.
	gate.Pause()
	scanNow := now.Add(time.Second)
	scan, err := fixture.repo.StartScan(ctx, "", scanNow.UnixNano())
	if err != nil {
		t.Fatalf("start replacement ownership scan: %v", err)
	}
	scanReleased := false
	defer func() {
		if !scanReleased {
			fixture.repo.ReleaseScan(scan)
		}
	}()
	replacementObservation := state.Entry{
		Path: path, Kind: state.EntryFile, RemoteID: "audit-overlap-replacement",
		Validator:  `"audit-overlap-replacement-v2"`,
		RemoteSize: int64(len(replacement)), RemoteSizeKnown: true,
		ModifiedUnixNano: scanNow.UnixNano(), ObservedUnixNano: scanNow.UnixNano(),
	}
	if err := fixture.repo.PutScanObservations(ctx, []state.ScanObservation{
		{ScanID: scan.ID, Entry: state.Entry{Kind: state.EntryDirectory}},
		{ScanID: scan.ID, Entry: replacementObservation},
	}); err != nil {
		t.Fatalf("stage replacement ownership observations: %v", err)
	}
	if err := fixture.repo.CommitDirectoryScan(ctx, scan.ID, scanNow.UnixNano(), scanNow.UnixNano()); err != nil {
		t.Fatalf("commit replacement ownership scan: %v", err)
	}
	fixture.repo.ReleaseScan(scan)
	scanReleased = true

	replacementEntry, err := fixture.publish(ctx, replacementObservation, replacement)
	if err != nil {
		t.Fatalf("publish replacement while selected audit read is held: %v", err)
	}
	result.replacementEntry = replacementEntry
	repairDuringRead, err := fixture.repo.HasAuditRepair(ctx, path)
	if err != nil || repairDuringRead {
		t.Fatalf("audit repair before mismatching read release = (%v, %v), want false", repairDuringRead, err)
	}
	workBefore, workBeforeFound, err := fixture.repo.GetWork(ctx, "")
	if err != nil {
		t.Fatalf("read parent work after replacement publication: %v", err)
	}
	if !workBeforeFound || workBefore.State != state.WorkDirectoryCheck {
		t.Fatalf("parent work after ownership scan = (%+v, found=%v), want post-child directory check",
			workBefore, workBeforeFound)
	}
	result.workBefore, result.workBeforeFound = workBefore, workBeforeFound
	result.repairBefore = repairBefore

	remote.release()
	select {
	case <-runDone:
	case <-ctx.Done():
		t.Fatalf("timed out joining remote audit: %v", ctx.Err())
	}
	if run.err != nil {
		t.Fatalf("run overlapping remote audit: %v", run.err)
	}
	select {
	case <-remote.body.closed:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for remote audit body close: %v", ctx.Err())
	}
	result.batch = run.result

	entryAfter, found, err := fixture.repo.GetEntry(ctx, path)
	if err != nil || !found {
		t.Fatalf("read durable entry after stale audit: entry=%+v found=%v err=%v", entryAfter, found, err)
	}
	result.entryAfter = entryAfter
	if got := readAuditOverlapGuardedFile(t, fixture.guard, path); !bytes.Equal(got, replacement) {
		t.Fatalf("guarded mirror after stale audit = %q, want replacement bytes %q", got, replacement)
	}
	repairAfter, err := fixture.repo.HasAuditRepair(ctx, path)
	if err != nil {
		t.Fatalf("read audit repair after overlapping audit: %v", err)
	}
	result.repairAfter = repairAfter
	workAfter, workFoundAfter, err := fixture.repo.GetWork(ctx, "")
	if err != nil || !workFoundAfter {
		t.Fatalf("read parent work after audit repair: work=%+v found=%v err=%v", workAfter, workFoundAfter, err)
	}
	result.workAfter = workAfter
	progressAfter, err := fixture.repo.GetAuditProgress(ctx, state.AuditRemote)
	if err != nil {
		t.Fatalf("read remote audit progress after overlap: %v", err)
	}
	result.progressAfter = progressAfter
	if got := sha256.Sum256(mismatchingRemote); bytes.Equal(got[:], initialEntry.Digest) {
		t.Fatal("fixture mismatching remote body unexpectedly matches selected initial digest")
	}
	return result
}
