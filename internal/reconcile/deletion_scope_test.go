package reconcile

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"ncsync/internal/publisher"
	"ncsync/internal/state"
)

// deletionScopeRepository serves mature, freshly confirmed candidates so the
// tests exercise only the decision of what may be deleted now.
type deletionScopeRepository struct {
	Repository
	candidates []state.AbsenceCandidate
	blocking   map[string]bool
	queried    []string
}

func (r *deletionScopeRepository) AbsenceCandidatesPage(_ context.Context, before *string, limit int) ([]state.AbsenceCandidate, error) {
	var page []state.AbsenceCandidate
	for _, candidate := range r.candidates {
		if before == nil || candidate.Path < *before {
			page = append(page, candidate)
		}
	}
	sort.Slice(page, func(i, j int) bool { return page[i].Path > page[j].Path })
	if len(page) > limit {
		page = page[:limit]
	}
	return page, nil
}

func (r *deletionScopeRepository) GetScan(context.Context, int64) (state.Scan, bool, error) {
	return state.Scan{ID: 1, Completed: true, StartedNS: time.Unix(1_800_000_000, 0).Add(100 * time.Hour).UnixNano()}, true, nil
}

func (r *deletionScopeRepository) GetEntry(_ context.Context, path string) (state.Entry, bool, error) {
	return state.Entry{Path: path, Kind: state.EntryFile, Owned: true}, true, nil
}

func (r *deletionScopeRepository) BlockingWork(_ context.Context, path string) (state.Work, bool, error) {
	r.queried = append(r.queried, path)
	return state.Work{Path: path + "/pending", State: state.WorkDirectoryScan, Attempts: 2}, r.blocking[path], nil
}

func (r *deletionScopeRepository) InvalidateAbsenceScope(context.Context, string) error { return nil }

func (r *deletionScopeRepository) PutWork(context.Context, state.Work) error { return nil }

func (r *deletionScopeRepository) PendingWorkSample(context.Context, int) (state.WorkSample, error) {
	return state.WorkSample{}, nil
}

type recordingDeleter struct {
	deleted []string
	refuse  map[string]error
}

func (d *recordingDeleter) DeleteOwned(_ context.Context, path string) error {
	if err := d.refuse[path]; err != nil {
		return err
	}
	d.deleted = append(d.deleted, path)
	return nil
}

func newDeletionScopeReconciler(t *testing.T, repo *deletionScopeRepository, deleter Deleter) *Reconciler {
	t.Helper()
	start := time.Unix(1_800_000_000, 0)
	clock := start.Add(100 * time.Hour)
	reconciler, err := New(repo, workerTestLister{}, nil, Options{
		Workers: 1, DeleteRemote: true, Publisher: deleter,
		Now: func() time.Time { return clock }, MonotonicNow: func() time.Duration { return 100 * time.Hour },
	})
	if err != nil {
		t.Fatalf("create reconciler: %v", err)
	}
	reconciler.sessionWallNS = start.UnixNano()
	reconciler.sessionMono = 0
	return reconciler
}

func matureCandidate(path string) state.AbsenceCandidate {
	first := time.Unix(1_800_000_000, 0).Add(time.Minute).UnixNano()
	return state.AbsenceCandidate{
		Path: path, ScanID: 1, FirstSeenNS: first, LastSeenNS: first + int64(time.Hour), Observations: 3,
		DeleteAfterNS: first + int64(24*time.Hour),
	}
}

// Work that cannot affect a candidate, such as an encrypted scope elsewhere,
// must not keep it; work that can affect it, such as an unresolved ancestor
// listing, must hold it back and leave the reconciliation reported incomplete.
func TestConfirmedDeletionIsScopedToTheCandidate(t *testing.T) {
	repo := &deletionScopeRepository{
		candidates: []state.AbsenceCandidate{matureCandidate("free/gone"), matureCandidate("held/gone")},
		blocking:   map[string]bool{"held/gone": true},
	}
	deleter := &recordingDeleter{}
	err := newDeletionScopeReconciler(t, repo, deleter).applyConfirmedDeletions(context.Background())
	if !errors.Is(err, ErrIncomplete) {
		t.Fatalf("applyConfirmedDeletions error = %v, want ErrIncomplete while one confirmed removal is held back", err)
	}
	if len(deleter.deleted) != 1 || deleter.deleted[0] != "free/gone" {
		t.Fatalf("deleted %v, want only the candidate with no unresolved coverage", deleter.deleted)
	}
}

// A confirmed removal that the publisher refuses because the directory still
// holds content must not stop other confirmed removals, even ones that sort
// after it, and must not be treated as a failure of the pass.
func TestRefusedDirectoryDoesNotStarveOtherDeletions(t *testing.T) {
	repo := &deletionScopeRepository{candidates: []state.AbsenceCandidate{
		matureCandidate("a-gone"), matureCandidate("d"), matureCandidate("d/x"), matureCandidate("z-gone"),
	}}
	deleter := &recordingDeleter{refuse: map[string]error{"d": publisher.ErrNotEmpty}}
	err := newDeletionScopeReconciler(t, repo, deleter).applyConfirmedDeletions(context.Background())
	if !errors.Is(err, ErrIncomplete) {
		t.Fatalf("applyConfirmedDeletions error = %v, want ErrIncomplete for the refused directory", err)
	}
	want := []string{"z-gone", "d/x", "a-gone"}
	if len(deleter.deleted) != len(want) {
		t.Fatalf("deleted %v, want %v", deleter.deleted, want)
	}
	for i := range want {
		if deleter.deleted[i] != want[i] {
			t.Fatalf("deleted %v, want %v (descendants before their directory)", deleter.deleted, want)
		}
	}
}

// Any other publisher failure is still a real failure that stops the step.
func TestOtherPublisherFailuresStillStopDeletion(t *testing.T) {
	boom := errors.New("storage failure")
	repo := &deletionScopeRepository{candidates: []state.AbsenceCandidate{matureCandidate("a"), matureCandidate("b")}}
	deleter := &recordingDeleter{refuse: map[string]error{"b": boom}}
	err := newDeletionScopeReconciler(t, repo, deleter).applyConfirmedDeletions(context.Background())
	if !errors.Is(err, boom) || errors.Is(err, ErrIncomplete) {
		t.Fatalf("applyConfirmedDeletions error = %v, want the storage failure", err)
	}
}
