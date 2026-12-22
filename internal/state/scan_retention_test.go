package state

import (
	"fmt"
	"testing"
	"time"
)

func (f *nestedAbsenceFlow) reclaim() {
	f.t.Helper()
	for {
		removed, done, err := f.repo.ReclaimSupersededScans(f.ctx, 64, 1024)
		if err != nil {
			f.t.Fatalf("reclaim superseded scans: %v", err)
		}
		if done {
			return
		}
		if removed == 0 {
			f.t.Fatal("reclaim made no progress but reported more history")
		}
	}
}

func (f *nestedAbsenceFlow) count(query string, args ...any) int {
	f.t.Helper()
	var count int
	if err := f.repo.db.QueryRow(query, args...).Scan(&count); err != nil {
		f.t.Fatalf("count %q: %v", query, err)
	}
	return count
}

// Polling an unchanged mirror must not grow the index.
func TestScanHistoryStaysProportionalToTheMirror(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	root, dir := f.publishedMirror()
	for minute := 1; minute <= 50; minute++ {
		f.cycle(minute, root, dir, f.file("top"))
		f.reclaim()
		// The latest listing of the root and of dir.
		if scans, rows := f.count(`SELECT count(*) FROM scans`), f.count(`SELECT count(*) FROM scan_observations`); scans != 2 || rows != 2 {
			t.Fatalf("minute %d: %d scans and %d observations, want 2 and 2", minute, scans, rows)
		}
	}
}

// A pending check compares directory identity with the listing before its
// baseline. Without it, evidence gathered deeper inside a directory would
// survive that directory being recreated.
func TestReclaimKeepsTheIdentityAPendingCheckComparesAgainst(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	_, dir := f.publishedMirror()
	sub := f.dir("dir/sub", "sub-1")
	f.cycle(-20, sub, f.file("dir/sub/y"))
	f.resolve("dir/sub/y", WorkContent)
	listing := f.listing(f.at(-19), dir, f.file("dir/x"), sub)
	f.resolve("dir/sub", WorkDirectoryScan)
	f.check(f.at(-19).Add(2*time.Second), listing, dir)
	f.markOwned("dir/sub", "dir/sub/y")
	f.cycle(1, sub)
	f.wantCandidate("dir/sub/y", 1, "after sub's listing omitted it")

	recreated := f.dir("dir", "dir-2")
	listing = f.listing(f.at(2), recreated, f.file("dir/x"), sub)
	f.reclaim()
	f.check(f.at(2).Add(2*time.Second), listing, recreated)
	f.wantNoCandidate("dir/sub/y", "after dir was recreated")
}

// A check held back by unresolved descendants is retried every pass. Those
// attempts must not pile up.
func TestReclaimDiscardsRepeatedDeferredChecks(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	root, dir := f.publishedMirror()
	listing := f.listing(f.at(1), root, dir, f.file("top"))
	f.putWork("dir/sub", EntryDirectory, WorkDirectoryScan)
	for minute := 2; minute <= 30; minute++ {
		check, err := f.repo.StartScan(f.ctx, "", f.at(minute).UnixNano())
		if err != nil {
			t.Fatal(err)
		}
		self := root
		self.ObservedUnixNano = f.at(minute).UnixNano()
		if err := f.repo.PutScanObservations(f.ctx, []ScanObservation{{ScanID: check.ID, Entry: self}}); err != nil {
			t.Fatal(err)
		}
		now := f.at(minute).UnixNano()
		if _, err := f.repo.CompleteDirectoryCheck(f.ctx, check.ID, listing.ID, now, now); err != nil {
			t.Fatal(err)
		}
		f.repo.ReleaseScan(check)
		f.reclaim()
		// The listing before the baseline, the baseline and the last attempt.
		if scans := f.count(`SELECT count(*) FROM scans WHERE prefix=''`); scans > 3 {
			t.Fatalf("minute %d: %d root scans retained, want at most 3", minute, scans)
		}
	}
	f.resolve("dir/sub", WorkDirectoryScan)
	f.check(f.at(31), listing, root)
}

func TestReclaimKeepsDeletionEvidenceAndForgetsRemovedDirectories(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	root, _ := f.publishedMirror()
	f.cycle(1, root, f.file("top"))
	f.reclaim()
	evidence := f.wantCandidate("dir/x", 1, "after the root omitted dir").ScanID
	f.cycle(2, root, f.file("top"))
	f.reclaim()
	candidate := f.wantCandidate("dir/x", 2, "after a second root listing")
	if candidate.ScanID == evidence {
		t.Fatal("evidence was not refreshed by the newer listing")
	}
	if scan, found, err := f.repo.GetScan(f.ctx, candidate.ScanID); err != nil || !found || scan.Prefix != "" {
		t.Fatalf("evidence scan = %+v found=%v err=%v", scan, found, err)
	}
	if scans := f.count(`SELECT count(*) FROM scans WHERE prefix='dir'`); scans != 1 {
		t.Fatalf("%d scans of dir while its removal is pending, want 1", scans)
	}

	// What applying the confirmed removals leaves behind.
	for _, query := range []string{`DELETE FROM entries WHERE path IN ('dir','dir/x')`, `DELETE FROM absence_candidates`} {
		if _, err := f.repo.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	f.reclaim()
	if scans := f.count(`SELECT count(*) FROM scans WHERE prefix='dir'`); scans != 0 {
		t.Fatalf("%d scans of a removed directory retained", scans)
	}
}

func TestVanishedUnpublishedEntriesAreDiscarded(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	// dir existed locally before use, so only the file inside it is owned.
	root, dir := f.publishedMirrorOwning("dir/x", "top")
	// A directory that is not owned is queued again by every listing of its
	// parent; that work is resolved before the parent's check.
	rootPass := func(minute int, children ...Entry) {
		listing := f.listing(f.at(minute), root, append(children, dir)...)
		f.resolve("dir", WorkDirectoryScan)
		f.check(f.at(minute).Add(2*time.Second), listing, root)
	}
	f.cycle(1, dir, f.file("dir/x"), f.file("dir/tmp"))
	rootPass(2, f.file("top"), f.file("tmp"))
	rootPass(3, f.file("top"))
	if f.count(`SELECT count(*) FROM entries WHERE path='tmp'`) != 0 {
		t.Fatal("unpublished file that left the server is still indexed")
	}

	f.cycle(4, root, f.file("top"))
	if f.count(`SELECT count(*) FROM entries WHERE path='dir/tmp'`) != 0 {
		t.Fatal("unpublished file under a removed directory is still indexed")
	}
	if kept := f.count(`SELECT count(*) FROM entries WHERE path IN ('dir','dir/x')`); kept != 2 {
		t.Fatalf("%d of the owned file and the directory holding it are indexed, want 2", kept)
	}
	f.wantCandidate("dir/x", 1, "owned file under the removed directory")
}

func TestReclaimSupersededScansIsBounded(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	root, dir := f.publishedMirror()
	for minute := 1; minute <= 10; minute++ {
		f.cycle(minute, root, dir, f.file("top"))
	}
	if removed, done, err := f.repo.ReclaimSupersededScans(f.ctx, 3, 1<<20); err != nil || removed != 3 || done {
		t.Fatalf("scan limit: removed=%d done=%v err=%v", removed, done, err)
	}
	// A scan is removed whole even when it alone exceeds the row target.
	if removed, done, err := f.repo.ReclaimSupersededScans(f.ctx, 64, 1); err != nil || removed != 1 || done {
		t.Fatalf("row target: removed=%d done=%v err=%v", removed, done, err)
	}
	f.reclaim()
	if removed, done, err := f.repo.ReclaimSupersededScans(f.ctx, 64, 1024); err != nil || removed != 0 || !done {
		t.Fatalf("settled: removed=%d done=%v err=%v", removed, done, err)
	}
}

// Space freed by reclaiming history has to return to the filesystem at the
// requested rate, not one page per call.
func TestCompactReturnsTheRequestedPages(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	if _, err := f.repo.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<5000)
		INSERT INTO scan_observations(scan_id,path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns)
		SELECT 1,printf('%0200d',i),2,'','',0,0,'',0,0,0 FROM n`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.db.Exec(`DELETE FROM scan_observations`); err != nil {
		t.Fatal(err)
	}
	result, err := f.repo.Compact(f.ctx, 32)
	if err != nil {
		t.Fatal(err)
	}
	if result.PagesFreed != 32 {
		t.Fatalf("compaction freed %d pages, want 32 (%+v)", result.PagesFreed, result)
	}
}

// The operator is pointed at the work that has failed most, not at whichever
// row happens to sort first.
func TestBlockingWorkNamesTheMostFailedItem(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	for _, work := range []Work{
		{Path: "", Kind: int(EntryDirectory), State: WorkDirectoryCheck},
		{Path: "dir", Kind: int(EntryDirectory), State: WorkDirectoryScan, Attempts: 4},
		{Path: "dir/sub/deep", Kind: int(EntryFile), State: WorkContent, Attempts: 1},
		{Path: "elsewhere", Kind: int(EntryDirectory), State: WorkDirectoryScan, Attempts: 9},
	} {
		if err := f.repo.PutWork(f.ctx, work); err != nil {
			t.Fatal(err)
		}
	}
	got, blocked, err := f.repo.BlockingWork(f.ctx, "dir/sub")
	if err != nil || !blocked || got.Path != "dir" || got.Attempts != 4 {
		t.Fatalf("BlockingWork = %+v blocked=%v err=%v, want the scan of dir that failed four times", got, blocked, err)
	}
	if _, blocked, err := f.repo.BlockingWork(f.ctx, "unrelated/x"); err != nil || !blocked {
		// Only the root check reaches an unrelated top-level path.
		t.Fatalf("root check should still block: blocked=%v err=%v", blocked, err)
	}
	f.resolve("", WorkDirectoryCheck)
	if _, blocked, err := f.repo.BlockingWork(f.ctx, "unrelated/x"); err != nil || blocked {
		t.Fatalf("work in other folders blocked an unrelated path: blocked=%v err=%v", blocked, err)
	}
}

func TestPendingWorkSampleIsBoundedAndOrderedByUsefulness(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	for i := 0; i < 5; i++ {
		if err := f.repo.PutWork(f.ctx, Work{Path: fmt.Sprintf("fresh%d", i), Kind: int(EntryFile), State: WorkContent, DueNS: int64(i)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, work := range []Work{
		{Path: "enc", Kind: int(EntryDirectory), State: WorkExcluded, Attempts: 99},
		{Path: "failing", Kind: int(EntryFile), State: WorkContent, Attempts: 7},
	} {
		if err := f.repo.PutWork(f.ctx, work); err != nil {
			t.Fatal(err)
		}
	}
	sample, err := f.repo.PendingWorkSample(f.ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	if sample.Total != 7 || sample.Excluded != 1 || len(sample.Items) != 3 {
		t.Fatalf("sample = %+v, want 7 total, 1 excluded and 3 items", sample)
	}
	if sample.Items[0].Path != "failing" || sample.Items[1].Path != "fresh0" {
		t.Fatalf("items = %+v, want the failing one first, then by due time, excluded scopes last", sample.Items)
	}
	if _, err := f.repo.PendingWorkSample(f.ctx, 0); err == nil {
		t.Fatal("an empty sample request should be refused")
	}
}
