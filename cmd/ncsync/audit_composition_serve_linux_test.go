//go:build linux

package main

import (
	"context"
	"crypto/sha256"
	"sync"
	"testing"
	"time"

	"ncsync/internal/state"
)

func TestAuditCompositionServe(t *testing.T) {
	fixture := newAuditCompositionFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
	defer cancel()

	now := time.Now().UnixNano()
	scan, err := fixture.engine.repository.StartScan(ctx, "", now)
	if err != nil {
		t.Fatalf("start durable audit fixture scan: %v", err)
	}
	scanReleased := false
	defer func() {
		if !scanReleased {
			fixture.engine.repository.ReleaseScan(scan)
		}
	}()
	root := state.Entry{
		Kind: state.EntryDirectory, RemoteID: "audit-serve-root",
		Validator: `"audit-serve-root-v1"`, ModifiedUnixNano: now, ObservedUnixNano: now,
	}
	fileDigest := sha256.Sum256(publisherFixturePayload)
	file := state.Entry{
		Path: publisherFixturePath, Kind: state.EntryFile,
		RemoteID: "audit-serve-file", Validator: `"audit-serve-file-v1"`,
		RemoteSize: int64(len(publisherFixturePayload)), RemoteSizeKnown: true,
		ModifiedUnixNano: now, ObservedUnixNano: now, Owned: true,
		Digest: fileDigest[:],
	}
	if err := fixture.engine.repository.PutScanObservations(ctx, []state.ScanObservation{
		{ScanID: scan.ID, Entry: root},
		{ScanID: scan.ID, Entry: file},
	}); err != nil {
		t.Fatalf("stage durable root and file observations: %v", err)
	}
	if err := fixture.engine.repository.CommitDirectoryScan(ctx, scan.ID, now, now); err != nil {
		t.Fatalf("commit durable root and file observations: %v", err)
	}
	fixture.engine.repository.ReleaseScan(scan)
	scanReleased = true

	entries, err := fixture.engine.repository.EntriesPage(ctx, nil, 3)
	if err != nil {
		t.Fatalf("read durable audit fixture entries: %v", err)
	}
	if len(entries) < 2 || entries[0].Path != "" || entries[0].Kind != state.EntryDirectory ||
		entries[1].Path != publisherFixturePath || entries[1].Kind != state.EntryFile {
		t.Fatalf("durable audit fixture entries = %+v; want root and file entries", entries)
	}
	initialProgress, err := fixture.engine.repository.GetAuditProgress(ctx, state.AuditLocal)
	if err != nil {
		t.Fatalf("read initial local audit progress: %v", err)
	}
	if initialProgress.Kind != state.AuditLocal || initialProgress.CursorValid ||
		initialProgress.Cursor != "" || initialProgress.CycleStarted != 0 ||
		initialProgress.CycleSeen != 0 || initialProgress.CycleMissed != 0 ||
		initialProgress.LastComplete != 0 || initialProgress.LastMissed != 0 {
		t.Fatalf("initial local audit progress = %+v; want empty cursor and no cycle evidence", initialProgress)
	}

	originalAuditor := fixture.engine.auditor
	if originalAuditor == nil {
		t.Fatal("openEngine did not install its initial production auditor")
	}
	propfindStarted := make(chan struct{}, 1)
	releaseBarrier := make(chan struct{})
	var releaseBarrierOnce sync.Once
	releaseHeldRequest := func() {
		releaseBarrierOnce.Do(func() { close(releaseBarrier) })
	}
	fixture.setBarrier(func(requestCtx context.Context, event string) {
		if event != "propfind:/remote.php/dav/files/fixture/" {
			return
		}
		select {
		case propfindStarted <- struct{}{}:
		default:
		}
		select {
		case <-requestCtx.Done():
		case <-releaseBarrier:
		}
	})

	serveCtx, cancelServe := context.WithCancel(ctx)
	type serveOutcome struct {
		result commandResult
		err    error
	}
	serveDone := make(chan serveOutcome, 1)
	go func() {
		result, serveErr := fixture.engine.serve(serveCtx)
		serveDone <- serveOutcome{result: result, err: serveErr}
	}()
	joined := false
	t.Cleanup(func() {
		cancelServe()
		releaseHeldRequest()
		if joined {
			return
		}
		joinCtx, joinCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
		defer joinCancel()
		select {
		case <-serveDone:
			joined = true
		case <-joinCtx.Done():
			t.Errorf("timed out joining production serve before engine close: %v", joinCtx.Err())
		}
	})

	select {
	case <-propfindStarted:
	case outcome := <-serveDone:
		joined = true
		t.Fatalf("production serve returned before reconciliation PROPFIND: result=%+v err=%v",
			outcome.result, outcome.err)
	case <-ctx.Done():
		t.Fatalf("timed out waiting for production reconciliation PROPFIND: %v", ctx.Err())
	}
	cancelServe()
	releaseHeldRequest()
	var outcome serveOutcome
	select {
	case outcome = <-serveDone:
		joined = true
	case <-ctx.Done():
		t.Fatalf("timed out joining production serve: %v", ctx.Err())
	}
	if outcome.err != nil || outcome.result.ExitCode != 0 {
		t.Fatalf("canceled production serve result=%+v err=%v; want clean joined cancellation",
			outcome.result, outcome.err)
	}
	if fixture.engine.auditor == nil || fixture.engine.auditor == originalAuditor {
		t.Fatal("serve did not replace the openEngine auditor with its production auditor")
	}

	batch, err := fixture.engine.auditor.RunBatch(ctx, state.AuditLocal)
	if err != nil {
		t.Fatalf("run one local batch on the auditor installed by serve: %v", err)
	}
	if batch.Kind != state.AuditLocal || batch.Examined != 1 ||
		batch.Missed != 0 || batch.RepairsQueued != 0 || batch.CycleComplete {
		t.Fatalf("production serve auditor batch = %+v; want exactly one examined entry and an incomplete cycle", batch)
	}
	progress, err := fixture.engine.repository.GetAuditProgress(ctx, state.AuditLocal)
	if err != nil {
		t.Fatalf("read local audit progress after one production batch: %v", err)
	}
	if !progress.CursorValid || progress.Cursor != "" ||
		progress.CycleStarted == 0 || progress.CycleSeen != initialProgress.CycleSeen+1 ||
		progress.CycleMissed != initialProgress.CycleMissed ||
		progress.LastComplete != initialProgress.LastComplete ||
		progress.LastMissed != initialProgress.LastMissed {
		t.Fatalf("local audit progress after one batch = %+v; want one root advance without misses or completion (initial %+v)",
			progress, initialProgress)
	}
	afterCursor, err := fixture.engine.repository.EntriesPage(ctx, &progress.Cursor, 2)
	if err != nil {
		t.Fatalf("read durable entries beyond the advanced audit cursor: %v", err)
	}
	if len(afterCursor) != 1 || afterCursor[0].Path != publisherFixturePath {
		t.Fatalf("durable entries beyond cursor %q = %+v; want the unadvanced file entry", progress.Cursor, afterCursor)
	}
}
