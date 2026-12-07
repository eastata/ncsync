package state

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
)

func newScanRepository(t *testing.T) (*Repository, context.Context) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE scans (
		id INTEGER PRIMARY KEY, prefix TEXT NOT NULL, generation INTEGER NOT NULL,
		state INTEGER NOT NULL, started_ns INTEGER NOT NULL, completed_ns INTEGER NOT NULL
	)`); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE scan_observations (scan_id INTEGER NOT NULL, path TEXT NOT NULL, PRIMARY KEY(scan_id,path))`); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	return &Repository{db: db, storage: &indexVFS{}}, context.Background()
}

func closeScanRepository(t *testing.T, repository *Repository) {
	t.Helper()
	if err := repository.db.Close(); err != nil {
		t.Fatal(err)
	}
}

func addScanObservation(t *testing.T, repository *Repository, scanID int64, path string) {
	t.Helper()
	if _, err := repository.db.Exec(`INSERT INTO scan_observations(scan_id,path) VALUES(?,?)`, scanID, path); err != nil {
		t.Fatal(err)
	}
}

func observationCount(t *testing.T, repository *Repository, scanID int64) int {
	t.Helper()
	var count int
	if err := repository.db.QueryRow(`SELECT count(*) FROM scan_observations WHERE scan_id=?`, scanID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func scanRecordCount(t *testing.T, repository *Repository, scanID int64) int {
	t.Helper()
	var count int
	if err := repository.db.QueryRow(`SELECT count(*) FROM scans WHERE id=?`, scanID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func hasScanObservation(t *testing.T, repository *Repository, scanID int64, path string) bool {
	t.Helper()
	var count int
	if err := repository.db.QueryRow(`SELECT count(*) FROM scan_observations WHERE scan_id=? AND path=?`, scanID, path).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count == 1
}

func TestStartScanRejectsConcurrentLiveRestartAndGenerationChecksRelease(t *testing.T) {
	repository, ctx := newScanRepository(t)
	defer closeScanRepository(t, repository)

	const starters = 2
	var wg sync.WaitGroup
	wg.Add(starters)
	started := make(chan Scan, starters)
	errs := make(chan error, starters)
	for range starters {
		go func() {
			defer wg.Done()
			scan, err := repository.StartScan(ctx, "dir", 10)
			if err != nil {
				errs <- err
				return
			}
			started <- scan
		}()
	}
	wg.Wait()
	close(started)
	close(errs)
	var live Scan
	startCount := 0
	for scan := range started {
		live = scan
		startCount++
	}
	if startCount != 1 {
		t.Fatalf("successful concurrent starts = %d, want exactly one", startCount)
	}
	if err := <-errs; err == nil {
		t.Fatal("concurrent duplicate start unexpectedly succeeded")
	}
	addScanObservation(t, repository, live.ID, "retained")
	if _, err := repository.StartScan(ctx, "dir", 11); err == nil {
		t.Fatal("restart of a live incomplete scan unexpectedly succeeded")
	}
	if got := observationCount(t, repository, live.ID); got != 1 {
		t.Fatalf("live scan observations after rejected restart = %d, want 1", got)
	}

	stale := live
	stale.Generation++
	repository.ReleaseScan(stale)
	if _, err := repository.StartScan(ctx, "dir", 12); err == nil {
		t.Fatal("stale release relinquished the live generation")
	}
	repository.ReleaseScan(live)
	restarted, err := repository.StartScan(ctx, "dir", 13)
	if err != nil {
		t.Fatalf("restart after release: %v", err)
	}
	if restarted.ID != live.ID || restarted.Generation <= live.Generation {
		t.Fatalf("restarted scan = %#v, prior = %#v", restarted, live)
	}
	if got := observationCount(t, repository, live.ID); got != 0 {
		t.Fatalf("restarted scan retained provisional observations: %d", got)
	}
	repository.ReleaseScan(live)
	if _, err := repository.StartScan(ctx, "dir", 14); err == nil {
		t.Fatal("stale release cleared the restarted generation")
	}
	repository.ReleaseScan(restarted)
}

func TestReclaimPersistedCursorSkipsLiveRestartAndReclaimsAfterWrap(t *testing.T) {
	repository, ctx := newScanRepository(t)
	defer closeScanRepository(t, repository)

	first, err := repository.StartScan(ctx, "first", 1)
	if err != nil {
		t.Fatal(err)
	}
	repository.ReleaseScan(first)
	live, err := repository.StartScan(ctx, "live", 2)
	if err != nil {
		t.Fatal(err)
	}
	last, err := repository.StartScan(ctx, "last", 3)
	if err != nil {
		t.Fatal(err)
	}
	repository.ReleaseScan(last)

	addScanObservation(t, repository, first.ID, "a")
	addScanObservation(t, repository, first.ID, "b")
	addScanObservation(t, repository, live.ID, "active-a")
	addScanObservation(t, repository, live.ID, "active-b")
	addScanObservation(t, repository, last.ID, "c")
	repository.ReleaseScan(live)

	cursor, done, err := repository.ReclaimAbandonedScanPage(ctx, 100, ScanReclaimCursor{}, 1)
	if err != nil || done {
		t.Fatalf("first bounded reclaim page: cursor=%#v done=%v err=%v", cursor, done, err)
	}
	if cursor.ScanID != first.ID || cursor.AfterPath != "a" || !cursor.PathValid {
		t.Fatalf("first bounded reclaim cursor = %#v, want scan %d after path a", cursor, first.ID)
	}
	if got := observationCount(t, repository, first.ID); got != 1 {
		t.Fatalf("first scan observations after bounded page = %d, want 1", got)
	}

	// Resume the first scan, then advance to a persisted cursor inside the
	// released live scan before restarting that same durable scan ID.
	cursor, done, err = repository.ReclaimAbandonedScanPage(ctx, 100, cursor, 1)
	if err != nil || done {
		t.Fatalf("resume first scan: cursor=%#v done=%v err=%v", cursor, done, err)
	}
	if cursor.AfterID != first.ID || cursor.ScanID != 0 {
		t.Fatalf("cursor after first scan = %#v, want exclusive ID %d", cursor, first.ID)
	}
	cursor, done, err = repository.ReclaimAbandonedScanPage(ctx, 100, cursor, 1)
	if err != nil || done {
		t.Fatalf("select live scan before restart: cursor=%#v done=%v err=%v", cursor, done, err)
	}
	if cursor.ScanID != live.ID || cursor.AfterPath != "active-a" || !cursor.PathValid {
		t.Fatalf("persisted in-scan cursor = %#v, want live scan %d after active-a", cursor, live.ID)
	}
	if got := observationCount(t, repository, live.ID); got != 1 {
		t.Fatalf("live scan observations after cursor page = %d, want 1", got)
	}

	restarted, err := repository.StartScan(ctx, "live", 4)
	if err != nil {
		t.Fatalf("restart after releasing prior owner: %v", err)
	}
	if restarted.ID != live.ID || restarted.Generation <= live.Generation {
		t.Fatalf("restarted scan = %#v, prior = %#v", restarted, live)
	}
	if got := observationCount(t, repository, live.ID); got != 0 {
		t.Fatalf("restarted scan retained provisional observations: %d", got)
	}
	addScanObservation(t, repository, restarted.ID, "fresh-a")
	addScanObservation(t, repository, restarted.ID, "fresh-b")

	// The persisted cursor still names this scan. Reclamation must recheck
	// in-memory ownership even though it is resuming within the scan.
	cursor, done, err = repository.ReclaimAbandonedScanPage(ctx, 100, cursor, 1)
	if err != nil || done {
		t.Fatalf("skip persisted cursor for live scan: cursor=%#v done=%v err=%v", cursor, done, err)
	}
	if cursor.AfterID != restarted.ID || cursor.ScanID != 0 {
		t.Fatalf("persisted live scan was not skipped with exclusive ID cursor: %#v", cursor)
	}
	if got := observationCount(t, repository, restarted.ID); got != 2 {
		t.Fatalf("active scan observations after persisted-cursor skip = %d, want 2", got)
	}
	for _, path := range []string{"fresh-a", "fresh-b"} {
		if !hasScanObservation(t, repository, restarted.ID, path) {
			t.Errorf("active scan observation %q was not intact after persisted-cursor skip", path)
		}
	}

	cursor, done, err = repository.ReclaimAbandonedScanPage(ctx, 100, cursor, 1)
	if err != nil || done {
		t.Fatalf("reclaim after active scan: cursor=%#v done=%v err=%v", cursor, done, err)
	}
	if cursor.AfterID != last.ID {
		t.Fatalf("cursor after last scan = %#v, want AfterID %d", cursor, last.ID)
	}
	_, done, err = repository.ReclaimAbandonedScanPage(ctx, 100, cursor, 1)
	if err != nil || !done {
		t.Fatalf("end-of-pass result: done=%v err=%v, want done", done, err)
	}

	// Release and wrap to the beginning. The previously skipped scan is now
	// abandoned and must be reclaimed, not hidden by the exclusive skip cursor.
	repository.ReleaseScan(restarted)
	wrapped, done, err := repository.ReclaimAbandonedScanPage(ctx, 100, ScanReclaimCursor{}, 1)
	if err != nil || done {
		t.Fatalf("wrapped pass: cursor=%#v done=%v err=%v", wrapped, done, err)
	}
	if wrapped.ScanID != restarted.ID || wrapped.AfterPath != "fresh-a" || !wrapped.PathValid {
		t.Fatalf("wrapped pass did not reclaim the released scan: cursor=%#v", wrapped)
	}
	if got := observationCount(t, repository, restarted.ID); got != 1 {
		t.Fatalf("wrapped pass observations remaining = %d, want 1", got)
	}
	wrapped, done, err = repository.ReclaimAbandonedScanPage(ctx, 100, wrapped, 1)
	if err != nil || done || wrapped.AfterID != restarted.ID || wrapped.ScanID != 0 {
		t.Fatalf("finish wrapped reclamation: cursor=%#v done=%v err=%v", wrapped, done, err)
	}
	if got := observationCount(t, repository, restarted.ID); got != 0 {
		t.Fatalf("observations after wrapped reclamation = %d, want 0", got)
	}
	if got := scanRecordCount(t, repository, restarted.ID); got != 0 {
		t.Fatalf("reclaimed scan records = %d, want 0", got)
	}
}

func TestSameScanStartAndReclaimSerializeOwnership(t *testing.T) {
	repository, ctx := newScanRepository(t)
	defer closeScanRepository(t, repository)

	original, err := repository.StartScan(ctx, "same", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"a", "b", "c"} {
		addScanObservation(t, repository, original.ID, path)
	}
	repository.ReleaseScan(original)

	cursor, done, err := repository.ReclaimAbandonedScanPage(ctx, 100, ScanReclaimCursor{}, 1)
	if err != nil || done || cursor.ScanID != original.ID || cursor.AfterPath != "a" {
		t.Fatalf("seed persisted reclaim cursor: cursor=%#v done=%v err=%v", cursor, done, err)
	}

	type startResult struct {
		scan Scan
		err  error
	}
	type reclaimResult struct {
		cursor ScanReclaimCursor
		err    error
	}
	ready := make(chan struct{}, 2)
	begin := make(chan struct{})
	started := make(chan startResult, 1)
	reclaimed := make(chan reclaimResult, 1)
	go func() {
		ready <- struct{}{}
		<-begin
		scan, err := repository.StartScan(ctx, "same", 2)
		started <- startResult{scan: scan, err: err}
	}()
	go func() {
		ready <- struct{}{}
		<-begin
		next, _, err := repository.ReclaimAbandonedScanPage(ctx, 100, cursor, 1)
		reclaimed <- reclaimResult{cursor: next, err: err}
	}()
	<-ready
	<-ready
	close(begin)

	start := <-started
	if start.err != nil {
		t.Fatalf("same-scan start racing reclaim: %v", start.err)
	}
	reclaim := <-reclaimed
	if reclaim.err != nil {
		t.Fatalf("same-scan reclaim racing start: %v", reclaim.err)
	}
	skippedLiveScan := reclaim.cursor.AfterID == original.ID && reclaim.cursor.ScanID == 0 &&
		reclaim.cursor.AfterPath == "" && !reclaim.cursor.PathValid
	reclaimedPage := reclaim.cursor.ScanID == original.ID && reclaim.cursor.AfterPath == "b" && reclaim.cursor.PathValid
	if !skippedLiveScan && !reclaimedPage {
		t.Fatalf("serialized reclaim result = %#v, want either live-scan skip or next in-scan cursor", reclaim.cursor)
	}
	if start.scan.ID != original.ID || start.scan.Generation <= original.Generation {
		t.Fatalf("same-scan restart = %#v, original = %#v", start.scan, original)
	}
	addScanObservation(t, repository, start.scan.ID, "owned-after-start")
	// Use an in-scan cursor regardless of which serialized operation won the
	// race; the registered generation must be protected on every resume.
	next, done, err := repository.ReclaimAbandonedScanPage(ctx, 100, ScanReclaimCursor{
		ScanID: start.scan.ID, AfterPath: "a", PathValid: true,
	}, 1)
	if err != nil || done || next.AfterID != start.scan.ID || next.ScanID != 0 {
		t.Fatalf("reclaim of concurrently restarted live scan: cursor=%#v done=%v err=%v", next, done, err)
	}
	if got := observationCount(t, repository, start.scan.ID); got != 1 {
		t.Fatalf("live scan observations after serialized start/reclaim = %d, want 1", got)
	}
	repository.ReleaseScan(start.scan)
}

func TestReclaimCursorValidation(t *testing.T) {
	repository, ctx := newScanRepository(t)
	defer closeScanRepository(t, repository)

	_, _, err := repository.ReclaimAbandonedScanPage(ctx, 1, ScanReclaimCursor{ScanID: 2, AfterID: 2}, 1)
	if err == nil || errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("invalid cursor error = %v, want cursor validation error", err)
	}
}
