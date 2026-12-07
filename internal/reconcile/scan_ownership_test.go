package reconcile

import (
	"context"
	"errors"
	"testing"

	"ncsync/internal/dav"
	"ncsync/internal/state"
)

var (
	errScanListing = errors.New("listing failed")
	errScanCommit  = errors.New("scan commit failed")
)

type scanOwnershipRepository struct {
	Repository
	scan            state.Scan
	baseline        state.Scan
	starts          int
	releases        int
	commits         int
	active          bool
	releaseMismatch bool
	commitErr       error
	checkErr        error
}

func (r *scanOwnershipRepository) StartScan(_ context.Context, prefix string, startedNS int64) (state.Scan, error) {
	r.starts++
	r.active = true
	r.scan = state.Scan{ID: int64(r.starts), Prefix: prefix, Generation: 7, StartedNS: startedNS}
	return r.scan, nil
}

func (r *scanOwnershipRepository) ReleaseScan(scan state.Scan) {
	r.releases++
	if !r.active || scan.ID != r.scan.ID || scan.Generation != r.scan.Generation {
		r.releaseMismatch = true
		return
	}
	r.active = false
}

func (r *scanOwnershipRepository) PutScanObservations(context.Context, []state.ScanObservation) error {
	return nil
}

func (r *scanOwnershipRepository) CommitDirectoryScan(context.Context, int64, int64, int64) error {
	r.commits++
	return r.commitErr
}

func (r *scanOwnershipRepository) CommitFullDirectoryScan(context.Context, int64, int64, int64) error {
	r.commits++
	return r.commitErr
}

func (r *scanOwnershipRepository) CompleteDirectoryCheck(context.Context, int64, int64, int64, int64) (bool, error) {
	r.commits++
	return false, r.checkErr
}

func (r *scanOwnershipRepository) GetScan(context.Context, int64) (state.Scan, bool, error) {
	return r.baseline, true, nil
}

func (*scanOwnershipRepository) InvalidateAbsenceScope(context.Context, string) error {
	return nil
}

type scanOwnershipLister struct {
	list  func(context.Context) error
	calls int
}

func (l *scanOwnershipLister) ListTo(ctx context.Context, _ string, _ int, _ func(dav.Entry) error) error {
	l.calls++
	return l.list(ctx)
}

func TestDirectoryScansReleaseOwnershipOnEveryOutcome(t *testing.T) {
	tests := []struct {
		name    string
		check   bool
		outcome string
		wantErr error
	}{
		{name: "scan success"},
		{name: "scan listing failure", outcome: "listing failure", wantErr: errScanListing},
		{name: "scan listing canceled", outcome: "listing canceled", wantErr: context.Canceled},
		{name: "scan commit failure", outcome: "commit failure", wantErr: errScanCommit},
		{name: "scan commit canceled", outcome: "commit canceled", wantErr: context.Canceled},
		{name: "check success", check: true},
		{name: "check listing failure", check: true, outcome: "listing failure", wantErr: errScanListing},
		{name: "check listing canceled", check: true, outcome: "listing canceled", wantErr: context.Canceled},
		{name: "check commit failure", check: true, outcome: "commit failure", wantErr: errScanCommit},
		{name: "check commit canceled", check: true, outcome: "commit canceled", wantErr: context.Canceled},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			repository := &scanOwnershipRepository{
				baseline: state.Scan{ID: 42, Prefix: "dir", Generation: 6, Completed: true},
			}
			lister := scanOwnershipLister{list: func(context.Context) error { return nil }}
			switch test.outcome {
			case "listing failure":
				lister.list = func(context.Context) error { return errScanListing }
			case "listing canceled":
				cancel()
				lister.list = func(ctx context.Context) error { return ctx.Err() }
			case "commit failure":
				repository.commitErr = errScanCommit
				repository.checkErr = errScanCommit
			case "commit canceled":
				cancel()
				lister.list = func(context.Context) error { return nil }
				repository.commitErr = context.Canceled
				repository.checkErr = context.Canceled
			}

			reconciler, err := New(repository, &lister, nil, Options{Workers: 1})
			if err != nil {
				t.Fatal(err)
			}
			work := state.Work{Path: "dir", State: state.WorkDirectoryScan, Generation: repository.baseline.ID}
			if test.check {
				work.State = state.WorkDirectoryCheck
			}
			if test.check {
				err = reconciler.checkDirectory(ctx, work)
			} else {
				err = reconciler.scanDirectory(ctx, work)
			}

			if test.wantErr == nil && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if test.wantErr != nil && !errors.Is(err, test.wantErr) {
				t.Fatalf("error = %v, want errors.Is(_, %v)", err, test.wantErr)
			}
			wantCommits := 1
			if test.outcome == "listing failure" || test.outcome == "listing canceled" {
				wantCommits = 0
			}
			if repository.starts != 1 || repository.releases != 1 || repository.active || repository.releaseMismatch ||
				lister.calls != 1 || repository.commits != wantCommits {
				t.Fatalf("scan outcome: starts=%d releases=%d active=%v mismatch=%v listings=%d commits=%d, want commits=%d",
					repository.starts, repository.releases, repository.active, repository.releaseMismatch,
					lister.calls, repository.commits, wantCommits)
			}
		})
	}
}
