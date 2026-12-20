package state

import (
	"context"
	"testing"
	"time"
)

// nestedAbsenceFlow drives a real repository through the same sequence the
// reconciler uses: a complete depth-one listing, then a depth-zero post-child
// check against that listing. It uses no hand-built candidate rows, so these
// tests exercise recordAbsenceEvidence exactly as production reaches it.
type nestedAbsenceFlow struct {
	t     *testing.T
	repo  *Repository
	ctx   context.Context
	epoch time.Time
}

const nestedAbsencePolicyGeneration = 7

func newNestedAbsenceFlow(t *testing.T) *nestedAbsenceFlow {
	t.Helper()
	repo, _ := openReconciliationSuccessRepo(t)
	t.Cleanup(func() {
		if err := repo.Close(); err != nil {
			t.Errorf("close nested absence repository: %v", err)
		}
	})
	return &nestedAbsenceFlow{t: t, repo: repo, ctx: context.Background(), epoch: time.Unix(1_700_000_000, 0)}
}

// at returns a deterministic wall time the given number of minutes after the
// start of the scenario.
func (f *nestedAbsenceFlow) at(minutes int) time.Time {
	return f.epoch.Add(time.Duration(minutes) * time.Minute)
}

func (f *nestedAbsenceFlow) dir(path, remoteID string) Entry {
	return Entry{Path: path, Kind: EntryDirectory, RemoteID: remoteID, Validator: `"` + remoteID + `"`, ModifiedUnixNano: f.epoch.UnixNano()}
}

func (f *nestedAbsenceFlow) file(path string) Entry {
	return Entry{Path: path, Kind: EntryFile, RemoteID: "id-" + path, Validator: `"v-` + path + `"`, RemoteSize: 1, RemoteSizeKnown: true, ModifiedUnixNano: f.epoch.UnixNano()}
}

// listing commits a complete depth-one listing of self's directory.
func (f *nestedAbsenceFlow) listing(at time.Time, self Entry, children ...Entry) Scan {
	f.t.Helper()
	scan, err := f.repo.StartScan(f.ctx, self.Path, at.UnixNano())
	if err != nil {
		f.t.Fatalf("start listing of %q: %v", self.Path, err)
	}
	defer f.repo.ReleaseScan(scan)
	observations := make([]ScanObservation, 0, len(children)+1)
	for _, entry := range append([]Entry{self}, children...) {
		entry.ObservedUnixNano = at.UnixNano()
		observations = append(observations, ScanObservation{ScanID: scan.ID, Entry: entry})
	}
	if err := f.repo.PutScanObservations(f.ctx, observations); err != nil {
		f.t.Fatalf("stage listing of %q: %v", self.Path, err)
	}
	completed := at.Add(time.Second).UnixNano()
	if err := f.repo.CommitDirectoryScan(f.ctx, scan.ID, completed, completed); err != nil {
		f.t.Fatalf("commit listing of %q: %v", self.Path, err)
	}
	return scan
}

// check runs the depth-zero post-child check for baseline. It requires the
// check to be stable and to leave no pending coverage work, which is the only
// branch that records absence evidence.
func (f *nestedAbsenceFlow) check(at time.Time, baseline Scan, self Entry) {
	f.t.Helper()
	check, err := f.repo.StartScan(f.ctx, self.Path, at.UnixNano())
	if err != nil {
		f.t.Fatalf("start check of %q: %v", self.Path, err)
	}
	defer f.repo.ReleaseScan(check)
	self.ObservedUnixNano = at.UnixNano()
	if err := f.repo.PutScanObservations(f.ctx, []ScanObservation{{ScanID: check.ID, Entry: self}}); err != nil {
		f.t.Fatalf("stage check of %q: %v", self.Path, err)
	}
	completed := at.Add(time.Second).UnixNano()
	changed, err := f.repo.CompleteDirectoryCheck(f.ctx, check.ID, baseline.ID, completed, completed)
	if err != nil || changed {
		f.t.Fatalf("complete check of %q: changed=%v err=%v, want a stable check", self.Path, changed, err)
	}
	if work, found, err := f.repo.GetWork(f.ctx, self.Path); err != nil || found {
		f.t.Fatalf("check of %q left pending work %+v (found=%v, err=%v), so it did not record absence evidence", self.Path, work, found, err)
	}
}

// cycle is a listing followed by its stable check, one minute apart in the
// scenario's steady state.
func (f *nestedAbsenceFlow) cycle(minute int, self Entry, children ...Entry) {
	f.t.Helper()
	f.check(f.at(minute).Add(2*time.Second), f.listing(f.at(minute), self, children...), self)
}

func (f *nestedAbsenceFlow) resolve(path string, workState int) {
	f.t.Helper()
	if err := f.repo.ResolveWork(f.ctx, path, workState); err != nil {
		f.t.Fatalf("resolve work for %q: %v", path, err)
	}
}

// markOwned records the durable ownership the publisher establishes once a
// path has been published into the mirror.
func (f *nestedAbsenceFlow) markOwned(paths ...string) {
	f.t.Helper()
	for _, path := range paths {
		result, err := f.repo.db.Exec(`UPDATE entries SET owned=1 WHERE path=?`, path)
		if err != nil {
			f.t.Fatalf("mark %q owned: %v", path, err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			f.t.Fatalf("mark %q owned: rows=%d err=%v, want an existing entry", path, count, err)
		}
	}
}

func (f *nestedAbsenceFlow) enableAbsence() {
	f.t.Helper()
	if err := f.repo.ConfigureAbsencePolicy(f.ctx, true, nestedAbsencePolicyGeneration); err != nil {
		f.t.Fatalf("enable absence policy: %v", err)
	}
}

func (f *nestedAbsenceFlow) candidate(path string) (AbsenceCandidate, bool) {
	f.t.Helper()
	candidate, found, err := f.repo.GetAbsenceCandidate(f.ctx, path)
	if err != nil {
		f.t.Fatalf("read absence candidate %q: %v", path, err)
	}
	return candidate, found
}

func (f *nestedAbsenceFlow) wantCandidate(path string, observations int64, when string) AbsenceCandidate {
	f.t.Helper()
	candidate, found := f.candidate(path)
	if !found {
		f.t.Fatalf("%s: no absence candidate for %q, want %d observation(s)", when, path, observations)
	}
	if candidate.Observations != observations {
		f.t.Fatalf("%s: candidate %q has %d observation(s), want %d (%+v)", when, path, candidate.Observations, observations, candidate)
	}
	return candidate
}

func (f *nestedAbsenceFlow) wantNoCandidate(path, when string) {
	f.t.Helper()
	if candidate, found := f.candidate(path); found {
		f.t.Fatalf("%s: unexpected absence candidate for %q: %+v", when, path, candidate)
	}
}

// publishedMirror builds root -> dir -> dir/x plus a top-level file, all owned
// by the mirror, with absence evidence enabled afterwards. dir is stable and
// owned, so later root listings schedule no child work for it.
func (f *nestedAbsenceFlow) publishedMirror() (root, dir Entry) {
	f.t.Helper()
	return f.publishedMirrorOwning("dir", "dir/x", "top")
}

// publishedMirrorOwning is publishedMirror with an explicit set of owned paths.
func (f *nestedAbsenceFlow) publishedMirrorOwning(owned ...string) (root, dir Entry) {
	f.t.Helper()
	root, dir = f.dir("", "root"), f.dir("dir", "dir-1")
	rootListing := f.listing(f.at(-30), root, dir, f.file("top"))
	f.resolve("top", WorkContent)
	dirListing := f.listing(f.at(-29), dir, f.file("dir/x"))
	f.resolve("dir/x", WorkContent)
	f.check(f.at(-29).Add(2*time.Second), dirListing, dir)
	f.check(f.at(-28), rootListing, root)
	f.markOwned(owned...)
	f.enableAbsence()
	return root, dir
}

// TestNestedAbsenceCandidateSurvivesParentChecks reproduces the production
// failure: a file removed from a subdirectory is first observed absent by that
// subdirectory's own complete listing. The parent's later checks list the
// unchanged subdirectory and must not discard that evidence, or a nested file
// can never accumulate the repeated observations deletion requires.
func TestNestedAbsenceCandidateSurvivesParentChecks(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	root, dir := f.publishedMirror()

	// "top" disappears from the root listing; "dir/x" disappears from dir's.
	f.cycle(10, root, dir)
	f.cycle(11, dir)
	first := f.wantCandidate("dir/x", 1, "after the subdirectory's own listing")
	f.wantCandidate("top", 1, "control: top-level file after the root listing")

	// The root is re-listed and re-checked every minute while dir is unchanged.
	for minute := 12; minute <= 14; minute++ {
		f.cycle(minute, root, dir)
		f.wantCandidate("top", int64(minute-10), "control: top-level file keeps accumulating root observations")
		surviving := f.wantCandidate("dir/x", 1, "after another root listing that still contains dir")
		if surviving != first {
			t.Fatalf("root check at minute %d changed dir/x evidence: got %+v, want %+v", minute, surviving, first)
		}
	}

	// A second, independent listing of dir is a second observation, and the
	// next root check must not discard it either.
	f.cycle(30, dir)
	second := f.wantCandidate("dir/x", 2, "after a second independent listing of dir")
	if second.FirstSeenNS != first.FirstSeenNS || second.LastSeenNS-second.FirstSeenNS < int64(10*time.Minute) {
		t.Fatalf("second observation = %+v, want the original first-seen time and at least ten minutes of separation from %+v", second, first)
	}
	f.cycle(31, root, dir)
	if after := f.wantCandidate("dir/x", 2, "after a root check following the second observation"); after != second {
		t.Fatalf("root check changed dir/x evidence: got %+v, want %+v", after, second)
	}
}

// TestNestedAbsenceEvidenceDoesNotSurviveDirectoryRecreation covers a directory
// that was deleted and recreated: the new directory has a new remote identity,
// so evidence gathered about the old one must never count toward deletion.
func TestNestedAbsenceEvidenceDoesNotSurviveDirectoryRecreation(t *testing.T) {
	t.Run("through the directory's own listing", func(t *testing.T) {
		f := newNestedAbsenceFlow(t)
		root, dir := f.publishedMirror()
		f.cycle(10, root, dir)
		f.cycle(11, dir)
		f.wantCandidate("dir/x", 1, "before recreation")

		recreated := f.dir("dir", "dir-2")
		rootListing := f.listing(f.at(12), root, recreated)
		f.check(f.at(12).Add(12*time.Second), f.listing(f.at(12).Add(10*time.Second), recreated), recreated)
		f.check(f.at(12).Add(20*time.Second), rootListing, root)
		f.wantNoCandidate("dir/x", "after the directory was recreated with a new identity")

		// Fresh evidence must start over rather than inherit the old observation.
		f.cycle(40, recreated)
		f.wantCandidate("dir/x", 1, "first listing of the recreated directory")
		f.cycle(41, root, recreated)
		f.wantCandidate("dir/x", 1, "after a root check following the recreated directory's listing")
	})

	t.Run("through the parent's check alone", func(t *testing.T) {
		f := newNestedAbsenceFlow(t)
		root, dir := f.publishedMirror()
		f.cycle(10, root, dir)
		f.cycle(11, dir)
		f.wantCandidate("dir/x", 1, "before recreation")

		// The parent's listing reports a new identity for dir. The repository
		// does not itself force dir's own check to run before the parent's, so
		// the parent must not keep evidence recorded under the old identity.
		recreated := f.dir("dir", "dir-2")
		rootListing := f.listing(f.at(12), root, recreated)
		f.resolve("dir", WorkDirectoryScan)
		f.check(f.at(12).Add(2*time.Second), rootListing, root)
		f.wantNoCandidate("dir/x", "after the parent listed dir with a new identity")
	})
}

func TestNestedAbsenceCandidateClearsWhenFileReappears(t *testing.T) {
	t.Run("nested", func(t *testing.T) {
		f := newNestedAbsenceFlow(t)
		root, dir := f.publishedMirror()
		f.cycle(10, root, dir)
		f.cycle(11, dir)
		f.wantCandidate("dir/x", 1, "before the file reappears")
		f.cycle(12, dir, f.file("dir/x"))
		f.wantNoCandidate("dir/x", "after the subdirectory lists the file again")
		f.cycle(13, root, dir)
		f.wantNoCandidate("dir/x", "after a following root check")
	})

	t.Run("top level", func(t *testing.T) {
		f := newNestedAbsenceFlow(t)
		root, dir := f.publishedMirror()
		f.cycle(10, root, dir)
		f.wantCandidate("top", 1, "before the file reappears")
		f.cycle(11, root, dir, f.file("top"))
		f.wantNoCandidate("top", "after the root lists the file again")
	})
}

// TestAbsenceEvidenceClearsWhenDirectoryReappearsInParentListing guards the
// intent of clearing descendants of a returned directory. Descendant evidence
// that existed only because the parent's listing omitted the directory says
// nothing once the directory is back, and a directory that flaps in and out of
// its parent's listing must not accumulate repeated-absence observations.
func TestAbsenceEvidenceClearsWhenDirectoryReappearsInParentListing(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	root, dir := f.publishedMirror()
	top := f.file("top")

	f.cycle(10, root, top)
	f.wantCandidate("dir", 1, "directory omitted from the root listing")
	f.wantCandidate("dir/x", 1, "descendant of the omitted directory")

	f.cycle(11, root, dir, top)
	f.wantNoCandidate("dir", "directory returned by the root listing")
	f.wantNoCandidate("dir/x", "descendant of the returned directory, evidence came only from the omission")

	f.cycle(12, root, top)
	f.wantCandidate("dir", 1, "directory omitted again after reappearing")
	f.wantCandidate("dir/x", 1, "descendant restarts at one observation after the directory reappeared")
}

// TestDeeplyNestedAbsenceCandidateSurvivesAncestorChecks repeats the nested
// scenario through two levels of unchanged ancestors.
func TestDeeplyNestedAbsenceCandidateSurvivesAncestorChecks(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	root, a, b := f.dir("", "root"), f.dir("a", "a-1"), f.dir("a/b", "b-1")
	rootListing := f.listing(f.at(-30), root, a)
	aListing := f.listing(f.at(-29), a, b)
	bListing := f.listing(f.at(-28), b, f.file("a/b/c"))
	f.resolve("a/b/c", WorkContent)
	f.check(f.at(-28).Add(2*time.Second), bListing, b)
	f.check(f.at(-29).Add(2*time.Second), aListing, a)
	f.check(f.at(-30).Add(2*time.Second), rootListing, root)
	f.markOwned("a", "a/b", "a/b/c")
	f.enableAbsence()

	f.cycle(10, b)
	first := f.wantCandidate("a/b/c", 1, "after the innermost listing")
	f.cycle(11, a, b)
	f.wantCandidate("a/b/c", 1, "after the middle directory's check")
	f.cycle(12, root, a)
	if got := f.wantCandidate("a/b/c", 1, "after the root's check"); got != first {
		t.Fatalf("ancestor checks changed a/b/c evidence: got %+v, want %+v", got, first)
	}
	f.wantNoCandidate("a/b", "a present directory is never an absence candidate")

	f.cycle(30, b)
	f.wantCandidate("a/b/c", 2, "after a second independent innermost listing")
	f.cycle(31, a, b)
	f.cycle(32, root, a)
	f.wantCandidate("a/b/c", 2, "after both ancestors check again")
}

// TestNestedAbsenceAccumulatesWhenDirectoryIsRescannedEveryPass covers a
// directory that was already present locally, so the mirror never took
// ownership of it. Every root listing then schedules a fresh scan of it, and
// its candidates must keep accumulating independent observations instead of
// being cleared a moment after each rescan records them.
func TestNestedAbsenceAccumulatesWhenDirectoryIsRescannedEveryPass(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	root, dir := f.publishedMirrorOwning("dir/x", "top")
	top := f.file("top")

	var first AbsenceCandidate
	for pass := 0; pass < 12; pass++ {
		minute := 10 + pass
		rootListing := f.listing(f.at(minute), root, dir, top)
		if work, found, err := f.repo.GetWork(f.ctx, "dir"); err != nil || !found || work.State != WorkDirectoryScan {
			t.Fatalf("pass %d: work for the unowned directory = (%+v, found=%v, err=%v), want a pending scan", pass, work, found, err)
		}
		dirListing := f.listing(f.at(minute).Add(5*time.Second), dir)
		f.check(f.at(minute).Add(7*time.Second), dirListing, dir)
		f.check(f.at(minute).Add(9*time.Second), rootListing, root)

		got := f.wantCandidate("dir/x", int64(pass+1), "after a full pass that rescanned the directory")
		if pass == 0 {
			first = got
		} else if got.FirstSeenNS != first.FirstSeenNS {
			t.Fatalf("pass %d moved the first observation: got %+v, want first seen %d", pass, got, first.FirstSeenNS)
		}
	}
	if last := f.wantCandidate("dir/x", 12, "after twelve passes"); last.LastSeenNS-last.FirstSeenNS < int64(10*time.Minute) {
		t.Fatalf("candidate %+v spans less than the ten-minute minimum after eleven minutes of passes", last)
	}
}

// TestNestedAbsenceCandidateClearsWhenDirectoryBecomesEncrypted keeps the
// encrypted-directory invariant explicit: evidence beneath a directory the
// listing now reports as encrypted is dropped when that listing commits, and
// the descendants are set aside as excluded work.
func TestNestedAbsenceCandidateClearsWhenDirectoryBecomesEncrypted(t *testing.T) {
	f := newNestedAbsenceFlow(t)
	root, dir := f.publishedMirror()
	f.cycle(10, root, dir)
	f.cycle(11, dir)
	f.wantCandidate("dir/x", 1, "before the directory becomes encrypted")

	encrypted := dir
	encrypted.Encrypted = true
	f.listing(f.at(12), root, encrypted)
	f.wantNoCandidate("dir/x", "after a listing that reports dir as encrypted")
	if work, found, err := f.repo.GetWork(f.ctx, "dir/x"); err != nil || !found || work.State != WorkExcluded {
		t.Fatalf("work for a descendant of an encrypted directory = (%+v, found=%v, err=%v), want excluded work", work, found, err)
	}
}
