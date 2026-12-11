//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"ncsync/internal/audit"
	"ncsync/internal/state"
)

func TestAuditOverlapRemoval(t *testing.T) {
	const path = "owned.bin"
	initial := []byte("initial owned audit bytes")
	mismatchingRemote := bytes.Repeat([]byte{'x'}, len(initial))

	fixture := newAuditOverlapLinuxFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), auditOverlapDeadline)
	defer cancel()

	const policyGeneration = 19
	if err := fixture.repo.ConfigureAbsencePolicy(ctx, false, policyGeneration); err != nil {
		t.Fatalf("disable absence policy while preparing owned file: %v", err)
	}
	initialEntry, err := fixture.publish(ctx, state.Entry{
		Path: path, Kind: state.EntryFile, RemoteID: "audit-overlap-removal",
		Validator: `"audit-overlap-removal-v1"`,
	}, initial)
	if err != nil {
		t.Fatalf("publish initial owned audit file: %v", err)
	}
	if stored, found, err := fixture.repo.GetEntry(ctx, path); err != nil || !found ||
		!stored.Owned || !bytes.Equal(stored.Digest, initialEntry.Digest) ||
		!bytes.Equal(readAuditOverlapGuardedFile(t, fixture.guard, path), initial) {
		t.Fatalf("initial durable owned file = (%+v, found=%v, err=%v)", stored, found, err)
	}

	now := time.Now().Add(-time.Minute)
	rootEntry := func(observed time.Time) state.Entry {
		return state.Entry{
			Path: "", Kind: state.EntryDirectory, RemoteID: "audit-overlap-root",
			Validator: `"audit-overlap-root-v1"`, ModifiedUnixNano: now.UnixNano(),
			ObservedUnixNano: observed.UnixNano(),
		}
	}
	commitRootListing := func(at time.Time) state.Scan {
		t.Helper()
		scan, err := fixture.repo.StartScan(ctx, "", at.UnixNano())
		if err != nil {
			t.Fatalf("start complete root listing: %v", err)
		}
		released := false
		defer func() {
			if !released {
				fixture.repo.ReleaseScan(scan)
			}
		}()
		if err := fixture.repo.PutScanObservations(ctx, []state.ScanObservation{
			{ScanID: scan.ID, Entry: rootEntry(at)},
		}); err != nil {
			t.Fatalf("stage complete root listing: %v", err)
		}
		completed := at.Add(time.Second)
		if err := fixture.repo.CommitDirectoryScan(ctx, scan.ID, completed.UnixNano(), completed.UnixNano()); err != nil {
			t.Fatalf("commit complete root listing: %v", err)
		}
		fixture.repo.ReleaseScan(scan)
		released = true
		return scan
	}
	completeStableRootCheck := func(baseline state.Scan, at time.Time) {
		t.Helper()
		check, err := fixture.repo.StartScan(ctx, "", at.UnixNano())
		if err != nil {
			t.Fatalf("start fresh root coverage check: %v", err)
		}
		defer fixture.repo.ReleaseScan(check)
		if err := fixture.repo.PutScanObservations(ctx, []state.ScanObservation{
			{ScanID: check.ID, Entry: rootEntry(at)},
		}); err != nil {
			t.Fatalf("stage fresh root coverage check: %v", err)
		}
		completed := at.Add(time.Second)
		changed, err := fixture.repo.CompleteDirectoryCheck(
			ctx, check.ID, baseline.ID, completed.UnixNano(), completed.UnixNano())
		if err != nil || changed {
			t.Fatalf("complete stable root coverage check: changed=%v err=%v", changed, err)
		}
	}

	// Establish a known completed root baseline without recording absence.
	baseline := commitRootListing(now)
	completeStableRootCheck(baseline, now.Add(2*time.Second))
	if err := fixture.repo.ConfigureAbsencePolicy(ctx, true, policyGeneration); err != nil {
		t.Fatalf("enable absence policy for real scan evidence: %v", err)
	}

	// Put the durable remote cursor after the root so this batch selects the
	// owned file and retain an earlier completed-coverage timestamp.
	if err := fixture.repo.AdvanceAuditProgress(ctx, state.AuditRemote, "", 0, 0, true, now.Add(4*time.Second).UnixNano()); err != nil {
		t.Fatalf("seed completed remote audit baseline: %v", err)
	}
	if err := fixture.repo.AdvanceAuditProgress(ctx, state.AuditRemote, "", 0, 0, false, now.Add(5*time.Second).UnixNano()); err != nil {
		t.Fatalf("seed remote audit cursor after root: %v", err)
	}
	progressSeed, err := fixture.repo.GetAuditProgress(ctx, state.AuditRemote)
	if err != nil {
		t.Fatalf("read seeded remote audit progress: %v", err)
	}
	if !progressSeed.CursorValid || progressSeed.Cursor != "" ||
		progressSeed.CycleStarted == 0 || progressSeed.CycleSeen != 0 ||
		progressSeed.CycleMissed != 0 || progressSeed.LastComplete == 0 {
		t.Fatalf("seeded remote audit progress = %+v, want a valid cursor after root and prior coverage", progressSeed)
	}

	remote := newAuditOverlapRemote(path, mismatchingRemote)
	auditor, err := audit.New(fixture.repo, audit.GuardedLocalFiles{Guard: fixture.guard}, remote,
		audit.Options{
			Admission: fixture.admission, BatchSize: 1,
			Now: func() time.Time { return now.Add(time.Hour) },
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
	joined := false
	t.Cleanup(func() {
		remote.release()
		if joined {
			return
		}
		timer := time.NewTimer(auditOverlapDeadline)
		defer timer.Stop()
		select {
		case <-runDone:
			joined = true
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
	gate.Pause()

	for cycle := 0; cycle < 2; cycle++ {
		at := now.Add(time.Duration(10+cycle*10) * time.Second)
		listing := commitRootListing(at)
		completeStableRootCheck(listing, at.Add(2*time.Second))
	}
	candidate, found, err := fixture.repo.GetAbsenceCandidate(ctx, path)
	if err != nil || !found || candidate.Observations < 2 ||
		candidate.PolicyGeneration != policyGeneration {
		t.Fatalf("durable repeated-absence candidate = (%+v, found=%v, err=%v), want >=2 observations for current policy",
			candidate, found, err)
	}
	if err := fixture.publisher.DeleteOwned(ctx, path); err != nil {
		t.Fatalf("delete repeatedly absent owned file through publisher: %v", err)
	}
	if entry, found, err := fixture.repo.GetEntry(ctx, path); err != nil || found {
		t.Fatalf("entry after owned deletion = (%+v, found=%v, err=%v), want absent", entry, found, err)
	}
	if candidate, found, err := fixture.repo.GetAbsenceCandidate(ctx, path); err != nil || found {
		t.Fatalf("absence candidate after owned deletion = (%+v, found=%v, err=%v), want consumed", candidate, found, err)
	}
	if file, err := (audit.GuardedLocalFiles{Guard: fixture.guard}).OpenMirrorFile(path); err == nil {
		closeErr := file.Close()
		t.Fatalf("guarded mirror file after owned deletion still opens (close=%v)", closeErr)
	} else if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("guarded mirror file after owned deletion: %v, want not-exist", err)
	}

	// Capture durable state after deletion and before releasing the stale audit.
	progressBeforeRelease, err := fixture.repo.GetAuditProgress(ctx, state.AuditRemote)
	if err != nil {
		t.Fatalf("read audit progress after deletion: %v", err)
	}
	if progressBeforeRelease != progressSeed {
		t.Fatalf("audit progress changed before releasing stale audit: got %+v, seed %+v",
			progressBeforeRelease, progressSeed)
	}
	repairBeforeRelease, err := fixture.repo.HasAuditRepair(ctx, path)
	if err != nil || repairBeforeRelease {
		t.Fatalf("audit repair after deletion, before release = (%v, %v), want false", repairBeforeRelease, err)
	}
	parentWorkBeforeRelease, parentWorkFoundBeforeRelease, err := fixture.repo.GetWork(ctx, "")
	if err != nil {
		t.Fatalf("read parent work baseline after deletion: %v", err)
	}

	remote.release()
	select {
	case <-runDone:
		joined = true
	case <-ctx.Done():
		t.Fatalf("timed out joining remote audit: %v", ctx.Err())
	}
	select {
	case <-remote.body.closed:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for remote audit body close: %v", ctx.Err())
	}
	if run.err == nil || !strings.Contains(run.err.Error(),
		"audit repair no longer refers to an owned accessible file") {
		t.Fatalf("stale mismatching audit error = %v, want owned-accessible-file repair rejection", run.err)
	}
	if run.result.Kind != state.AuditRemote || run.result.Examined != 0 ||
		run.result.Missed != 0 || run.result.RepairsQueued != 0 || run.result.CycleComplete {
		t.Fatalf("stale audit result = %+v, want no item advancement or repair", run.result)
	}

	progressAfter, err := fixture.repo.GetAuditProgress(ctx, state.AuditRemote)
	if err != nil {
		t.Fatalf("read remote audit progress after stale audit: %v", err)
	}
	if progressAfter != progressBeforeRelease {
		t.Fatalf("stale audit changed cursor or coverage: before release %+v, after %+v",
			progressBeforeRelease, progressAfter)
	}
	repairAfter, err := fixture.repo.HasAuditRepair(ctx, path)
	if err != nil || repairAfter != repairBeforeRelease {
		t.Fatalf("audit repair after stale audit = (%v, %v), baseline (%v, nil)",
			repairAfter, err, repairBeforeRelease)
	}
	parentWorkAfter, parentWorkFoundAfter, err := fixture.repo.GetWork(ctx, "")
	if err != nil || parentWorkFoundAfter != parentWorkFoundBeforeRelease ||
		parentWorkFoundAfter && parentWorkAfter != parentWorkBeforeRelease {
		t.Fatalf("parent work after stale audit = (%+v, found=%v, err=%v), baseline (%+v, found=%v)",
			parentWorkAfter, parentWorkFoundAfter, err, parentWorkBeforeRelease, parentWorkFoundBeforeRelease)
	}
	if entry, found, err := fixture.repo.GetEntry(ctx, path); err != nil || found {
		t.Fatalf("entry after stale audit = (%+v, found=%v, err=%v), want absent", entry, found, err)
	}
	if file, err := (audit.GuardedLocalFiles{Guard: fixture.guard}).OpenMirrorFile(path); err == nil {
		closeErr := file.Close()
		t.Fatalf("guarded mirror file after stale audit still opens (close=%v)", closeErr)
	} else if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("guarded mirror file after stale audit: %v, want not-exist", err)
	}
}
