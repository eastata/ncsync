package state

import (
	"testing"
	"time"
)

func (f *nestedAbsenceFlow) putWork(path string, kind EntryKind, workState int) {
	f.t.Helper()
	if err := f.repo.PutWork(f.ctx, Work{Path: path, Kind: int(kind), State: workState, DueNS: f.at(0).UnixNano()}); err != nil {
		f.t.Fatalf("put %d work for %q: %v", workState, path, err)
	}
}

func (f *nestedAbsenceFlow) wantWork(path string, want bool, workState int, context string) {
	f.t.Helper()
	work, found, err := f.repo.GetWork(f.ctx, path)
	if err != nil {
		f.t.Fatalf("read work for %q: %v", path, err)
	}
	if found != want || (found && work.State != workState) {
		f.t.Fatalf("%s: work for %q = (%+v, found=%v), want found=%v state=%d", context, path, work, found, want, workState)
	}
}

// A complete listing is authoritative for which children exist. Work for a
// path that the listing no longer contains can never succeed, and would be
// retried forever while keeping every ancestor's coverage check pending.
func TestListingDiscardsWorkForPathsItNoLongerContains(t *testing.T) {
	seed := func(f *nestedAbsenceFlow) {
		f.putWork("dir/x", EntryFile, WorkContent)
		f.putWork("dir/deep", EntryDirectory, WorkExcluded)
		f.putWork("dir/deep/leaf", EntryFile, WorkExcluded)
		f.putWork("dir/sub", EntryDirectory, WorkDirectoryScan)
		f.putWork("dir/sub/inner", EntryDirectory, WorkDirectoryCheck)
		f.putWork("top", EntryFile, WorkContent)
	}
	vanished := []string{"dir/x", "dir/deep", "dir/deep/leaf", "dir/sub", "dir/sub/inner"}

	t.Run("the directory is gone", func(t *testing.T) {
		f := newNestedAbsenceFlow(t)
		root, _ := f.publishedMirror()
		seed(f)
		f.listing(f.at(10), root, f.file("top"))
		for _, path := range vanished {
			f.wantWork(path, false, 0, "after a complete listing without dir")
		}
		f.wantWork("top", true, WorkContent, "work for a path that is still listed")
	})

	t.Run("the directory became a file", func(t *testing.T) {
		f := newNestedAbsenceFlow(t)
		root, _ := f.publishedMirror()
		seed(f)
		f.listing(f.at(10), root, f.file("dir"), f.file("top"))
		for _, path := range vanished {
			f.wantWork(path, false, 0, "after dir became a file")
		}
		f.wantWork("dir", true, WorkContent, "the replacing file is scheduled for transfer")
	})

	t.Run("the directory is still a directory", func(t *testing.T) {
		f := newNestedAbsenceFlow(t)
		root, dir := f.publishedMirror()
		seed(f)
		f.listing(f.at(10), root, dir, f.file("top"))
		for path, workState := range map[string]int{
			"dir/x": WorkContent, "dir/deep": WorkExcluded, "dir/deep/leaf": WorkExcluded,
			"dir/sub": WorkDirectoryScan, "dir/sub/inner": WorkDirectoryCheck,
		} {
			f.wantWork(path, true, workState, "work beneath a directory that is still listed")
		}
	})
}

// A file has no descendants. When a directory is replaced by a file, every
// owned path the old directory held is absent from the server even though the
// parent's listing still contains the name.
func TestFileReplacingDirectoryMakesItsDescendantsAbsent(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	root, dir := f.publishedMirror()

	f.cycle(10, root, f.file("dir"), f.file("top"))
	f.wantCandidate("dir/x", 1, "after the root lists a file where the directory was")
	f.wantNoCandidate("dir", "the replacing file is present, not absent")
	f.wantNoCandidate("top", "an unchanged file is not a candidate")

	f.cycle(11, root, f.file("dir"), f.file("top"))
	f.wantCandidate("dir/x", 2, "after a second independent listing")

	// If the directory comes back before anything is removed, its own listing
	// and check run before the parent's, as in the real pipeline, and the
	// evidence that came only from the parent's listing is gone with it.
	rootListing := f.listing(f.at(12), root, dir, f.file("top"))
	f.wantWork("dir", true, WorkDirectoryScan, "a returning directory is scanned again")
	dirListing := f.listing(f.at(12).Add(5*time.Second), dir, f.file("dir/x"))
	f.check(f.at(12).Add(7*time.Second), dirListing, dir)
	f.check(f.at(12).Add(9*time.Second), rootListing, root)
	f.wantNoCandidate("dir/x", "after the directory returned holding the file again")
}

// File transfers and excluded scopes never change what a directory's own
// listing proves, so they must not keep its coverage check pending; an
// unresolved directory observation still must.
func TestDirectoryCheckWaitsOnlyForDirectoryObservations(t *testing.T) {
	t.Run("transfers and excluded scopes below do not hold it back", func(t *testing.T) {
		f := newNestedAbsenceFlow(t)
		root, dir := f.publishedMirror()
		f.cycle(10, root, dir)
		encrypted := f.dir("dir/enc", "enc-1")
		encrypted.Encrypted = true
		f.cycle(11, dir, f.file("dir/pending"), encrypted)
		f.wantWork("dir/pending", true, WorkContent, "the new file is queued for transfer")
		f.wantWork("dir/enc", true, WorkExcluded, "the encrypted scope is retained as incomplete coverage")
		f.wantCandidate("dir/x", 1, "the check completed despite a transfer and an excluded scope below it")
		f.cycle(12, root, dir)
		f.wantCandidate("dir/x", 1, "the root check completed too")
	})

	t.Run("an unresolved directory scan below holds it back", func(t *testing.T) {
		f := newNestedAbsenceFlow(t)
		root, dir := f.publishedMirror()
		f.cycle(10, root, dir)
		listing := f.listing(f.at(11), dir, f.dir("dir/sub", "sub-1"))
		f.wantWork("dir/sub", true, WorkDirectoryScan, "a new subdirectory needs scanning")

		check, err := f.repo.StartScan(f.ctx, "dir", f.at(11).Add(2*time.Second).UnixNano())
		if err != nil {
			t.Fatalf("start check: %v", err)
		}
		defer f.repo.ReleaseScan(check)
		self := dir
		self.ObservedUnixNano = f.at(11).Add(2 * time.Second).UnixNano()
		if err := f.repo.PutScanObservations(f.ctx, []ScanObservation{{ScanID: check.ID, Entry: self}}); err != nil {
			t.Fatalf("stage check: %v", err)
		}
		completed := f.at(11).Add(3 * time.Second).UnixNano()
		changed, err := f.repo.CompleteDirectoryCheck(f.ctx, check.ID, listing.ID, completed, completed)
		if err != nil || changed {
			t.Fatalf("complete check: changed=%v err=%v", changed, err)
		}
		f.wantWork("dir", true, WorkDirectoryCheck, "coverage check retained for the unresolved subdirectory")
		f.wantNoCandidate("dir/x", "no evidence is recorded while coverage below is unresolved")
	})
}

func TestHasBlockingWork(t *testing.T) {
	type seeded struct {
		path  string
		kind  EntryKind
		state int
	}
	tests := []struct {
		name      string
		candidate string
		work      []seeded
		want      bool
	}{
		{"nothing pending", "a/b/c", nil, false},
		{"directory scan at an ancestor", "a/b/c", []seeded{{"a", EntryDirectory, WorkDirectoryScan}}, true},
		{"coverage check at the root", "a/b/c", []seeded{{"", EntryDirectory, WorkDirectoryCheck}}, true},
		{"full scan at the parent", "a/b/c", []seeded{{"a/b", EntryDirectory, WorkFullScan}}, true},
		{"excluded scope at an ancestor", "a/b/c", []seeded{{"a/b", EntryDirectory, WorkExcluded}}, true},
		{"file transfer at an ancestor path is not coverage", "a/b/c", []seeded{{"a", EntryFile, WorkContent}}, false},
		{"any work at the candidate itself", "a/b/c", []seeded{{"a/b/c", EntryFile, WorkContent}}, true},
		{"any work beneath the candidate", "a/b/c", []seeded{{"a/b/c/d", EntryFile, WorkContent}}, true},
		{"excluded scope elsewhere", "a/b/c", []seeded{{"z", EntryDirectory, WorkExcluded}}, false},
		{"scan in a sibling directory", "a/b/c", []seeded{{"a/x", EntryDirectory, WorkDirectoryScan}}, false},
		{"scan in an unrelated tree", "a/b/c", []seeded{{"q/r", EntryDirectory, WorkFullScan}}, false},
		{"a name that merely shares a prefix is not beneath the candidate", "a/b", []seeded{{"a/b2", EntryFile, WorkContent}, {"a/bc/d", EntryFile, WorkContent}}, false},
		{"top-level candidate blocked by the root", "x", []seeded{{"", EntryDirectory, WorkDirectoryScan}}, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f := newNestedAbsenceFlow(t)
			for _, item := range test.work {
				f.putWork(item.path, item.kind, item.state)
			}
			got, err := f.repo.HasBlockingWork(f.ctx, test.candidate)
			if err != nil || got != test.want {
				t.Fatalf("HasBlockingWork(%q) = (%v, %v), want %v", test.candidate, got, err, test.want)
			}
		})
	}
}
