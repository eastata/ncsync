// Package reconcile implements the disk-backed replacement reconciliation loop.
package reconcile

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/diagnostics"
	"ncsync/internal/publisher"
	"ncsync/internal/resource"
	"ncsync/internal/state"
)

const (
	observationBatchSize = 128
	defaultWorkers       = 4
	maximumCooldown      = 5 * time.Minute
)

var ErrIncomplete = errors.New("reconciliation has unresolved work")

// Repository is the small persistence boundary used by the reconciler.
type Repository interface {
	StartScan(context.Context, string, int64) (state.Scan, error)
	ReleaseScan(state.Scan)
	PutScanObservations(context.Context, []state.ScanObservation) error
	CommitDirectoryScan(context.Context, int64, int64, int64) error
	CommitFullDirectoryScan(context.Context, int64, int64, int64) error
	CompleteDirectoryCheck(context.Context, int64, int64, int64, int64) (bool, error)
	GetScan(context.Context, int64) (state.Scan, bool, error)
	GetEntry(context.Context, string) (state.Entry, bool, error)
	GetWork(context.Context, string) (state.Work, bool, error)
	PutWork(context.Context, state.Work) error
	DueWork(context.Context, int, int64, state.WorkCursor, int) ([]state.Work, error)
	DeferWhileDescendants(context.Context, string, int, int64) (bool, error)
	HasWork(context.Context) (bool, error)
	ResolveWork(context.Context, string, int) error
	RetryWork(context.Context, string, int, int64) error
	DeferWork(context.Context, string, int, int64) error
	HasWorkState(context.Context, int) (bool, error)
	BlockingWork(context.Context, string) (state.Work, bool, error)
	PendingWorkSample(context.Context, int) (state.WorkSample, error)
	ExcludeWork(context.Context, string, int) error
	ConfigureAbsencePolicy(context.Context, bool, int64) error
	ResetAbsenceAges(context.Context, int64) error
	InvalidateAbsenceScope(context.Context, string) error
	AbsenceCandidatesPage(context.Context, *string, int) ([]state.AbsenceCandidate, error)
	GetAbsenceCandidate(context.Context, string) (state.AbsenceCandidate, bool, error)
	AbsenceCounts(context.Context) (int64, int64, error)
}

type Lister interface {
	ListTo(context.Context, string, int, func(dav.Entry) error) error
}

// ProcessFile performs a validated transfer and publication for one observation.
type ProcessFile func(context.Context, state.Entry) error

type Deleter interface {
	DeleteOwned(context.Context, string) error
}

type DirectoryPublisher interface {
	EnsureDirectory(context.Context, state.Entry) error
}

type Options struct {
	Workers          int
	Monitor          *diagnostics.Monitor
	Now              func() time.Time
	MonotonicNow     func() time.Duration
	DeleteRemote     bool
	PolicyGeneration int64
	Publisher        Deleter
	Directories      DirectoryPublisher
	Excluded         func(string) bool
}

type Reconciler struct {
	repository       Repository
	lister           Lister
	process          ProcessFile
	workers          int
	monitor          *diagnostics.Monitor
	now              func() time.Time
	monotonic        func() time.Duration
	deleteRemote     bool
	policyGeneration int64
	publisher        Deleter
	directories      DirectoryPublisher
	excluded         func(string) bool
	absenceSession   bool
	sessionWallNS    int64
	sessionMono      time.Duration
	lastWallNS       int64
	lastMono         time.Duration
	runMu            sync.Mutex
}

func New(repository Repository, lister Lister, process ProcessFile, options Options) (*Reconciler, error) {
	if repository == nil || lister == nil {
		return nil, errors.New("reconciler requires a repository and DAV lister")
	}
	if options.Workers == 0 {
		options.Workers = defaultWorkers
	}
	if options.Workers < 1 || options.Workers > resource.MaxWorkers {
		return nil, fmt.Errorf("reconciliation worker count must be between 1 and %d", resource.MaxWorkers)
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.PolicyGeneration < 0 {
		return nil, errors.New("reconciliation policy generation must not be negative")
	}
	monotonic := options.MonotonicNow
	if monotonic == nil {
		origin := time.Now()
		monotonic = func() time.Duration { return time.Since(origin) }
	}
	return &Reconciler{
		repository: repository, lister: lister, process: process, workers: options.Workers,
		monitor: options.Monitor,
		now:     options.Now, monotonic: monotonic, deleteRemote: options.DeleteRemote,
		policyGeneration: options.PolicyGeneration, publisher: options.Publisher,
		directories: options.Directories,
		excluded:    options.Excluded,
	}, nil
}

type workResult struct {
	work state.Work
	err  error
}

// Run seeds root discovery when the durable queue is empty, then drains only
// currently due work. A future cooldown remains persisted and makes the result
// incomplete instead of sleeping in a one-shot invocation.
func (r *Reconciler) Run(ctx context.Context) error {
	r.runMu.Lock()
	defer r.runMu.Unlock()
	if err := r.repository.ConfigureAbsencePolicy(ctx, r.deleteRemote, r.policyGeneration); err != nil {
		return fmt.Errorf("configure persisted absence policy: %w", err)
	}
	if !r.absenceSession {
		r.sessionWallNS = r.now().UnixNano()
		r.sessionMono = r.monotonic()
		r.lastWallNS = r.sessionWallNS
		r.lastMono = r.sessionMono
		if r.deleteRemote {
			if err := r.repository.ResetAbsenceAges(ctx, r.sessionWallNS); err != nil {
				return fmt.Errorf("invalidate age-based absence proof for this process session: %w", err)
			}
			if err := r.ScheduleFullScan(ctx); err != nil {
				return fmt.Errorf("schedule fresh absence validation after startup: %w", err)
			}
		}
		r.absenceSession = true
	}
	if r.deleteRemote {
		if err := r.handleClockDiscontinuity(ctx); err != nil {
			return err
		}
		if err := r.scheduleExpiryConfirmation(ctx); err != nil {
			return err
		}
	}

	_, rootWork, err := r.repository.GetWork(ctx, "")
	if err != nil {
		return fmt.Errorf("inspect root reconciliation work: %w", err)
	}
	if !rootWork {
		if err := r.repository.PutWork(ctx, state.Work{Path: "", Kind: int(state.EntryDirectory), State: state.WorkDirectoryScan, DueNS: r.now().UnixNano()}); err != nil {
			return fmt.Errorf("schedule root reconciliation: %w", err)
		}
	}

	passCtx, cancelPass := context.WithCancelCause(ctx)
	defer cancelPass(nil)
	var dispatchMu sync.Mutex
	var recoveryMu sync.Mutex
	var recoveryCause error
	signalRecovery := func(err error) {
		if !errors.Is(err, publisher.ErrBlocked) && !errors.Is(err, publisher.ErrNeedsReplay) {
			return
		}
		dispatchMu.Lock()
		defer dispatchMu.Unlock()
		recoveryMu.Lock()
		if recoveryCause == nil {
			recoveryCause = err
		}
		recoveryMu.Unlock()
		cancelPass(err)
	}
	getRecoveryCause := func() error {
		recoveryMu.Lock()
		defer recoveryMu.Unlock()
		return recoveryCause
	}

	jobs := make(chan state.Work, r.workers)
	results := make(chan workResult, r.workers)
	var workers sync.WaitGroup
	workers.Add(r.workers)
	for range r.workers {
		go func() {
			defer workers.Done()
			for work := range jobs {
				dispatchMu.Lock()
				if passCtx.Err() != nil {
					cause := context.Cause(passCtx)
					dispatchMu.Unlock()
					results <- workResult{work: work, err: cause}
					continue
				}
				dispatchMu.Unlock()
				results <- workResult{work: work, err: r.handle(passCtx, work, signalRecovery)}
			}
		}()
	}

	inFlight := make(map[string]struct{}, r.workers)
	var failureCount int
	var firstFailure error
	recoveryFailures := make([]error, 0, r.workers)
	recordFailure := func(err error) {
		if err == nil {
			return
		}
		failureCount++
		if firstFailure == nil {
			firstFailure = err
		}
		if len(recoveryFailures) < r.workers &&
			(errors.Is(err, publisher.ErrBlocked) || errors.Is(err, publisher.ErrNeedsReplay)) {
			recoveryFailures = append(recoveryFailures, err)
		}
	}
	active := 0
	classCursor := 0
	classes := [...]int{state.WorkDirectoryScan, state.WorkContent, state.WorkDirectoryCheck, state.WorkFullScan}
	var queryFailure error
	for passCtx.Err() == nil {
		if active < r.workers {
			work, found, queryErr := r.nextDue(passCtx, classes[:], &classCursor, inFlight)
			if queryErr != nil {
				queryFailure = fmt.Errorf("query due reconciliation work: %w", queryErr)
				break
			}
			if passCtx.Err() != nil {
				break
			}
			if found {
				dispatchMu.Lock()
				if passCtx.Err() != nil {
					dispatchMu.Unlock()
					break
				}
				inFlight[work.Path] = struct{}{}
				active++
				jobs <- work
				dispatchMu.Unlock()
				continue
			}
		}
		if active == 0 {
			break
		}
		select {
		case <-passCtx.Done():
		case result := <-results:
			delete(inFlight, result.work.Path)
			active--
			if result.err != nil {
				recordFailure(fmt.Errorf("work %q: %w", result.work.Path, result.err))
			}
			continue
		}
		break
	}
	close(jobs)
	workers.Wait()
	for range active {
		result := <-results
		if result.err != nil {
			recordFailure(fmt.Errorf("work %q: %w", result.work.Path, result.err))
		}
	}
	if cause := getRecoveryCause(); cause != nil {
		return errors.Join(cause, errors.Join(recoveryFailures...), summarizeFailures(failureCount, firstFailure), queryFailure)
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(err, summarizeFailures(failureCount, firstFailure), queryFailure)
	}
	if queryFailure != nil {
		return errors.Join(queryFailure, summarizeFailures(failureCount, firstFailure))
	}
	hasWork, err := r.repository.HasWork(ctx)
	if err != nil {
		recordFailure(fmt.Errorf("check reconciliation completion: %w", err))
	}
	// Confirmed deletions are decided per candidate against the work that can
	// affect that candidate, so unrelated unresolved work, such as an encrypted
	// scope that is never processed, cannot keep a removed file forever.
	deleteErr := r.applyConfirmedDeletions(ctx)
	if deleteErr != nil && !errors.Is(deleteErr, ErrIncomplete) {
		return errors.Join(summarizeFailures(failureCount, firstFailure), deleteErr)
	}
	if hasWork || deleteErr != nil {
		return errors.Join(r.incompleteError(ctx, deleteErr, hasWork), summarizeFailures(failureCount, firstFailure))
	}
	return summarizeFailures(failureCount, firstFailure)
}

// incompleteError explains an incomplete pass: the removals that were held
// back, then the saved work that remains. Describing the work is best effort;
// without it the result is still ErrIncomplete.
func (r *Reconciler) incompleteError(ctx context.Context, deleteErr error, hasWork bool) error {
	var set blockerSet
	if held, ok := Blocked(deleteErr); ok {
		set.err = *held
	}
	if hasWork {
		if sample, err := r.repository.PendingWorkSample(ctx, 2*maxMessageCauses); err == nil {
			addWorkBlockers(&set, sample)
		}
	}
	if result := set.result(); result != nil {
		return result
	}
	return &IncompleteError{}
}

// addWorkBlockers names saved work that keeps the pass from finishing.
func addWorkBlockers(set *blockerSet, sample state.WorkSample) {
	var retrying, excluded []Cause
	for _, work := range sample.Items {
		if work.State == state.WorkExcluded {
			excluded = append(excluded, Cause{Path: work.Path})
			continue
		}
		retrying = append(retrying, Cause{Path: work.Path, Note: workNote(work)})
	}
	if extra := sample.Total - sample.Excluded - int64(len(retrying)); len(retrying) > 0 {
		set.add(Blocker{Kind: BlockWork, Causes: retrying, Extra: int(max(extra, 0))})
	}
	if extra := sample.Excluded - int64(len(excluded)); len(excluded) > 0 {
		set.add(Blocker{Kind: BlockExcluded, Causes: excluded, Extra: int(max(extra, 0))})
	}
}

// workNote is fixed wording for one saved work item.
func workNote(work state.Work) string {
	note := "work"
	switch work.State {
	case state.WorkContent:
		note = "download"
	case state.WorkDirectoryScan:
		note = "directory scan"
	case state.WorkDirectoryCheck:
		note = "directory check"
	case state.WorkFullScan:
		note = "full scan"
	case state.WorkExcluded:
		note = "excluded scope"
	}
	switch {
	case work.Attempts == 1:
		note += ", failed once"
	case work.Attempts > 1:
		note += fmt.Sprintf(", failed %d times", work.Attempts)
	}
	return note
}

func summarizeFailures(count int, first error) error {
	if count == 0 {
		return nil
	}
	if count == 1 {
		return first
	}
	return fmt.Errorf("%d reconciliation work outcomes failed; first: %w", count, first)
}

func (r *Reconciler) nextDue(ctx context.Context, classes []int, cursor *int, inFlight map[string]struct{}) (state.Work, bool, error) {
	nowNS := r.now().UnixNano()
	for range len(classes) {
		workState := classes[*cursor%len(classes)]
		*cursor = (*cursor + 1) % len(classes)
		batch, err := r.repository.DueWork(ctx, workState, nowNS, state.WorkCursor{}, r.workers+1)
		if err != nil {
			return state.Work{}, false, err
		}
		for _, work := range batch {
			if _, busy := inFlight[work.Path]; !busy {
				return work, true, nil
			}
		}
	}
	return state.Work{}, false, nil
}

func (r *Reconciler) handle(ctx context.Context, work state.Work, reportRecovery func(error)) error {
	if r.monitor != nil {
		worker := diagnostics.WorkerScanner
		if work.State == state.WorkContent {
			worker = diagnostics.WorkerTransfer
		}
		var finish func()
		ctx, finish = r.monitor.Begin(ctx, worker)
		defer finish()
	}
	if work.Path != "" {
		if scope := r.excludedAncestor(work.Path); scope != "" {
			if err := r.repository.InvalidateAbsenceScope(ctx, scope); err != nil {
				return fmt.Errorf("invalidate deletion evidence for excluded scope: %w", err)
			}
			return r.repository.DeferWork(ctx, work.Path, work.State, r.now().Add(maximumCooldown).UnixNano())
		}
	}
	var err error
	switch work.State {
	case state.WorkDirectoryScan, state.WorkFullScan:
		err = r.scanDirectory(ctx, work)
	case state.WorkDirectoryCheck:
		err = r.checkDirectory(ctx, work)
	case state.WorkContent:
		err = r.processFile(ctx, work)
	default:
		err = fmt.Errorf("unknown reconciliation work state %d", work.State)
	}
	if err == nil {
		diagnostics.MarkProgress(ctx)
		return nil
	}
	recoveryErr := errors.Is(err, publisher.ErrBlocked) || errors.Is(err, publisher.ErrNeedsReplay)
	if recoveryErr {
		reportRecovery(err)
	} else if ctx.Err() != nil && (errors.Is(context.Cause(ctx), publisher.ErrBlocked) || errors.Is(context.Cause(ctx), publisher.ErrNeedsReplay)) {
		// The pass has already been stopped for publisher recovery. A sibling
		// canceled by that signal must not persist ordinary retry bookkeeping.
		return err
	}
	retryCtx := ctx
	cancelRetry := func() {}
	if recoveryErr {
		retryCtx, cancelRetry = context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	}
	defer cancelRetry()
	deferErr := r.repository.RetryWork(retryCtx, work.Path, work.State, r.now().Add(cooldown(work.Attempts)).UnixNano())
	return errors.Join(err, deferErr)
}

func (r *Reconciler) scanDirectory(ctx context.Context, work state.Work) error {
	if work.Path != "" && r.directories != nil {
		entry, found, err := r.repository.GetEntry(ctx, work.Path)
		if err != nil {
			return fmt.Errorf("load directory observation before publication: %w", err)
		}
		if !found || entry.Kind != state.EntryDirectory {
			return errors.New("directory work has no current directory observation")
		}
		endWait := diagnostics.Waiting(ctx)
		publishErr := r.directories.EnsureDirectory(ctx, entry)
		endWait()
		if publishErr != nil {
			return fmt.Errorf("publish observed directory: %w", publishErr)
		}
		diagnostics.MarkProgress(ctx)
	}
	scan, err := r.repository.StartScan(ctx, work.Path, r.now().UnixNano())
	if err != nil {
		return fmt.Errorf("start directory scan: %w", err)
	}
	defer r.repository.ReleaseScan(scan)
	if err := r.listIntoScan(ctx, scan, 1); err != nil {
		return errors.Join(err, r.repository.InvalidateAbsenceScope(ctx, work.Path))
	}
	commit := r.repository.CommitDirectoryScan
	if work.State == state.WorkFullScan {
		commit = r.repository.CommitFullDirectoryScan
	}
	if err := commit(ctx, scan.ID, r.now().UnixNano(), r.now().UnixNano()); err != nil {
		return fmt.Errorf("commit completed directory scan: %w", err)
	}
	diagnostics.MarkProgress(ctx)
	return nil
}

// ScheduleFullScan durably requests an etag-bypassing enumeration from the
// remote root. Run processes and resumes this work alongside incremental
// discoveries using the same bounded workers and item retry policy.
func (r *Reconciler) ScheduleFullScan(ctx context.Context) error {
	hasPendingFullScan, err := r.repository.HasWorkState(ctx, state.WorkFullScan)
	if err != nil {
		return fmt.Errorf("inspect pending full-enumeration work: %w", err)
	}
	if hasPendingFullScan {
		return nil
	}
	return r.repository.PutWork(ctx, state.Work{Path: "", Kind: int(state.EntryDirectory), State: state.WorkFullScan, DueNS: r.now().UnixNano()})
}

func (r *Reconciler) checkDirectory(ctx context.Context, work state.Work) error {
	baseline, ok, err := r.repository.GetScan(ctx, work.Generation)
	if err != nil {
		return err
	}
	if !ok || !baseline.Completed || baseline.Prefix != work.Path {
		return errors.New("directory work refers to a missing or mismatched completed scan")
	}
	check, err := r.repository.StartScan(ctx, work.Path, r.now().UnixNano())
	if err != nil {
		return fmt.Errorf("start post-child directory check: %w", err)
	}
	defer r.repository.ReleaseScan(check)
	if err := r.listIntoScan(ctx, check, 0); err != nil {
		return errors.Join(err, r.repository.InvalidateAbsenceScope(ctx, work.Path))
	}
	changed, err := r.repository.CompleteDirectoryCheck(ctx, check.ID, baseline.ID, r.now().UnixNano(), r.now().UnixNano())
	if err != nil {
		return fmt.Errorf("commit post-child directory check: %w", err)
	}
	if changed {
		if err := r.repository.InvalidateAbsenceScope(ctx, work.Path); err != nil {
			return fmt.Errorf("invalidate absence evidence for changing directory: %w", err)
		}
		return r.repository.DeferWork(ctx, work.Path, state.WorkDirectoryScan, r.now().Add(cooldown(work.Attempts)).UnixNano())
	}
	return nil
}

func (r *Reconciler) scheduleExpiryConfirmation(ctx context.Context) error {
	before := (*string)(nil)
	for {
		candidates, err := r.repository.AbsenceCandidatesPage(ctx, before, observationBatchSize)
		if err != nil {
			return fmt.Errorf("inspect absence candidates for expiry confirmation: %w", err)
		}
		if len(candidates) == 0 {
			return nil
		}
		for _, candidate := range candidates {
			if !r.elapsedFor(candidate, candidateGrace(candidate)) {
				continue
			}
			if r.now().UnixNano() < candidate.DeleteAfterNS {
				continue
			}
			scan, found, err := r.repository.GetScan(ctx, candidate.ScanID)
			if err != nil {
				return fmt.Errorf("verify latest absence observation: %w", err)
			}
			if !found || !scan.Completed {
				return r.ScheduleFullScan(ctx)
			}
			// A file in an unchanged subfolder has been listed only once, so
			// too few observations also call for a confirming listing.
			if scan.StartedNS >= candidate.DeleteAfterNS && candidate.Observations >= 2 {
				continue
			}
			// Bulk loss needs the whole tree. Otherwise the directory whose
			// listing showed the absence is enough.
			if candidate.BulkHold {
				return r.ScheduleFullScan(ctx)
			}
			if err := r.scheduleConfirmingListing(ctx, scan.Prefix); err != nil {
				return fmt.Errorf("schedule confirming listing of %q: %w", scan.Prefix, err)
			}
		}
		last := candidates[len(candidates)-1].Path
		before = &last
		if len(candidates) < observationBatchSize {
			return nil
		}
	}
}

// scheduleConfirmingListing queues one directory to be listed again. Work that
// is already pending for it, including a retry cooldown, is left as it is.
func (r *Reconciler) scheduleConfirmingListing(ctx context.Context, directory string) error {
	_, pending, err := r.repository.GetWork(ctx, directory)
	if err != nil || pending {
		return err
	}
	return r.repository.PutWork(ctx, state.Work{Path: directory, Kind: int(state.EntryDirectory), State: state.WorkDirectoryScan, DueNS: r.now().UnixNano()})
}

func candidateGrace(candidate state.AbsenceCandidate) time.Duration {
	if candidate.BulkHold {
		return state.BulkAbsenceGrace
	}
	return state.NormalAbsenceGrace
}

func (r *Reconciler) elapsedFor(candidate state.AbsenceCandidate, required time.Duration) bool {
	wallOffset := candidate.FirstSeenNS - r.sessionWallNS
	if wallOffset < 0 {
		return false
	}
	monotonicOffset := r.monotonic() - r.sessionMono
	if monotonicOffset < time.Duration(wallOffset) {
		return false
	}
	return monotonicOffset-time.Duration(wallOffset) >= required
}

func (r *Reconciler) handleClockDiscontinuity(ctx context.Context) error {
	nowWall := r.now().UnixNano()
	nowMono := r.monotonic()
	wallDelta := time.Duration(nowWall - r.lastWallNS)
	monoDelta := nowMono - r.lastMono
	drift := wallDelta - monoDelta
	if drift > 2*time.Minute || drift < -2*time.Minute || monoDelta < 0 {
		if err := r.repository.ResetAbsenceAges(ctx, nowWall); err != nil {
			return fmt.Errorf("reset absence evidence after a clock discontinuity: %w", err)
		}
		r.sessionWallNS = nowWall
		r.sessionMono = nowMono
		if err := r.ScheduleFullScan(ctx); err != nil {
			return fmt.Errorf("schedule fresh absence scan after a clock discontinuity: %w", err)
		}
	}
	r.lastWallNS = nowWall
	r.lastMono = nowMono
	return nil
}

// applyConfirmedDeletions removes owned paths whose absence has been confirmed:
// repeated independent observations, the hold, and a fresh enumeration that
// started after the hold. Each removal is decided on its own. Only unresolved
// work that can change what that candidate's observations mean holds it back,
// never unrelated work elsewhere, and a directory the publisher refuses to
// remove because it still holds content is skipped so the remaining candidates
// are not starved. Held-back removals make the result ErrIncomplete.
func (r *Reconciler) applyConfirmedDeletions(ctx context.Context) error {
	if !r.deleteRemote {
		return nil
	}
	// held records any confirmed removal that was not applied: inside an
	// excluded scope, behind unresolved coverage, or refused by the publisher.
	var held blockerSet
	before := (*string)(nil)
	for {
		candidates, err := r.repository.AbsenceCandidatesPage(ctx, before, observationBatchSize)
		if err != nil {
			return fmt.Errorf("query confirmed absence candidates: %w", err)
		}
		if len(candidates) == 0 {
			return heldResult(&held)
		}
		for _, candidate := range candidates {
			if scope := r.excludedAncestor(candidate.Path); scope != "" {
				if err := r.repository.InvalidateAbsenceScope(ctx, scope); err != nil {
					return fmt.Errorf("invalidate absence evidence for excluded path %q: %w", scope, err)
				}
				entry, found, err := r.repository.GetEntry(ctx, scope)
				if err != nil {
					return fmt.Errorf("load excluded entry coverage: %w", err)
				}
				if !found {
					entry, found, err = r.repository.GetEntry(ctx, candidate.Path)
					if err != nil {
						return fmt.Errorf("load excluded candidate coverage: %w", err)
					}
				}
				workPath := candidate.Path
				workKind := int(state.EntryFile)
				workState := state.WorkContent
				if found {
					workPath, workKind = entry.Path, int(entry.Kind)
					if entry.Kind == state.EntryDirectory {
						workState = state.WorkDirectoryScan
					}
				}
				if err := r.repository.PutWork(ctx, state.Work{Path: workPath, Kind: workKind, State: workState, DueNS: r.now().Add(maximumCooldown).UnixNano()}); err != nil {
					return fmt.Errorf("retain incomplete coverage for excluded path %q: %w", scope, err)
				}
				held.add(Blocker{Kind: BlockExcluded, Path: candidate.Path, Causes: []Cause{{Path: scope}}})
				continue
			}
			if !r.elapsedFor(candidate, candidateGrace(candidate)) || candidate.Observations < 2 || candidate.LastSeenNS-candidate.FirstSeenNS < int64(10*time.Minute) || r.now().UnixNano() < candidate.DeleteAfterNS {
				continue
			}
			scan, found, err := r.repository.GetScan(ctx, candidate.ScanID)
			if err != nil {
				return fmt.Errorf("load latest complete observation for %q: %w", candidate.Path, err)
			}
			if !found || !scan.Completed || scan.StartedNS < candidate.DeleteAfterNS {
				continue
			}
			entry, found, err := r.repository.GetEntry(ctx, candidate.Path)
			if err != nil {
				return fmt.Errorf("verify owned entry before confirmed deletion: %w", err)
			}
			if !found || !entry.Owned {
				continue
			}
			if r.publisher == nil {
				continue
			}
			blocking, blocked, err := r.repository.BlockingWork(ctx, candidate.Path)
			if err != nil {
				return fmt.Errorf("check unresolved coverage for %q: %w", candidate.Path, err)
			}
			if blocked {
				held.add(Blocker{Kind: BlockWork, Path: candidate.Path, Causes: []Cause{{Path: blocking.Path, Note: workNote(blocking)}}})
				continue
			}
			endWait := diagnostics.Waiting(ctx)
			deleteErr := r.publisher.DeleteOwned(ctx, candidate.Path)
			endWait()
			if errors.Is(deleteErr, publisher.ErrNotEmpty) {
				// The directory still holds content that is not yet retired or
				// is not ours to remove. Other candidates must not be starved.
				addNotEmptyBlockers(&held, candidate.Path, deleteErr)
				continue
			}
			if deleteErr != nil {
				return fmt.Errorf("publish confirmed removal of %q: %w", candidate.Path, deleteErr)
			}
			diagnostics.MarkProgress(ctx)
		}
		last := candidates[len(candidates)-1].Path
		before = &last
		if len(candidates) < observationBatchSize {
			return heldResult(&held)
		}
	}
}

// heldResult is nil when every confirmed removal was applied or is not yet due.
func heldResult(held *blockerSet) error {
	if result := held.result(); result != nil {
		return result
	}
	return nil
}

// addNotEmptyBlockers records why a directory could not be removed: content
// that ncsync did not publish needs an operator, content it did publish is
// still waiting for its own removal.
func addNotEmptyBlockers(held *blockerSet, directory string, refusal error) {
	var detail *publisher.NotEmptyError
	if !errors.As(refusal, &detail) || (len(detail.Unpublished) == 0 && len(detail.Published) == 0) {
		// The refusal without detail still means unknown content: name the folder.
		held.add(Blocker{Kind: BlockLocalContent, Path: directory, Causes: []Cause{{Path: directory, Note: "folder is not empty"}}})
		return
	}
	extra := 0
	if detail.More {
		extra = 1
	}
	if len(detail.Unpublished) > 0 {
		held.add(Blocker{Kind: BlockLocalContent, Path: directory, Causes: pathCauses(detail.Unpublished, ""), Extra: extra})
	}
	if len(detail.Published) > 0 {
		held.add(Blocker{Kind: BlockWork, Path: directory, Causes: pathCauses(detail.Published, "waits for its own removal"), Extra: extra})
	}
}

func pathCauses(paths []string, note string) []Cause {
	causes := make([]Cause, 0, len(paths))
	for _, path := range paths {
		causes = append(causes, Cause{Path: path, Note: note})
	}
	return causes
}

func (r *Reconciler) excludedAncestor(path string) string {
	if r.excluded == nil {
		return ""
	}
	if r.excluded(path) {
		return path
	}
	for slash := strings.IndexByte(path, '/'); slash >= 0; {
		ancestor := path[:slash]
		if ancestor != "" && r.excluded(ancestor) {
			return ancestor
		}
		relative := path[slash+1:]
		next := strings.IndexByte(relative, '/')
		if next < 0 {
			break
		}
		slash += next + 1
	}
	return ""
}

func (r *Reconciler) processFile(ctx context.Context, work state.Work) error {
	if r.process == nil {
		return errors.New("file outcome is not configured; transfer implementation belongs to step 4.3")
	}
	entry, found, err := r.repository.GetEntry(ctx, work.Path)
	if err != nil {
		return fmt.Errorf("load file observation: %w", err)
	}
	if !found || entry.Kind != state.EntryFile {
		return errors.New("content work has no current file observation")
	}
	if entry.Encrypted {
		return r.repository.ExcludeWork(ctx, work.Path, work.State)
	}
	if err := r.process(ctx, entry); err != nil {
		return fmt.Errorf("fixture-fed file outcome: %w", err)
	}
	if err := r.repository.ResolveWork(ctx, work.Path, work.State); err != nil {
		return err
	}
	diagnostics.MarkProgress(ctx)
	return nil
}

func (r *Reconciler) listIntoScan(ctx context.Context, scan state.Scan, depth int) error {
	batch := make([]state.ScanObservation, 0, observationBatchSize)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		endWait := diagnostics.Waiting(ctx)
		if err := r.repository.PutScanObservations(ctx, batch); err != nil {
			endWait()
			return err
		}
		endWait()
		diagnostics.MarkProgress(ctx)
		batch = make([]state.ScanObservation, 0, observationBatchSize)
		return nil
	}
	err := r.lister.ListTo(ctx, scan.Prefix, depth, func(remote dav.Entry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		kind := state.EntryFile
		if remote.IsDir {
			kind = state.EntryDirectory
		}
		remoteSizeKnown := remote.Size >= 0
		remoteSize := remote.Size
		if !remoteSizeKnown {
			remoteSize = 0
		}
		var modifiedNS int64
		if remote.MTime > 0 {
			modifiedNS = time.Unix(remote.MTime, 0).UnixNano()
		}
		validator := remote.HTTPETag
		if validator == "" {
			validator = remote.ETag
		}
		batch = append(batch, state.ScanObservation{ScanID: scan.ID, Entry: state.Entry{
			Path: remote.Path, Kind: kind, RemoteID: remote.FileID, Validator: validator,
			RemoteSize: remoteSize, RemoteSizeKnown: remoteSizeKnown, RemoteChecksum: remote.Checksum,
			Encrypted: remote.Encrypted, ModifiedUnixNano: modifiedNS, ObservedUnixNano: r.now().UnixNano(),
		}})
		if len(batch) >= observationBatchSize {
			return flush()
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("list %q: %w", scan.Prefix, err)
	}
	if err := flush(); err != nil {
		return fmt.Errorf("persist provisional listing observations: %w", err)
	}
	return nil
}

func cooldown(attempts int64) time.Duration {
	if attempts < 0 {
		attempts = 0
	}
	if attempts > 8 {
		return maximumCooldown
	}
	delay := time.Second << attempts
	if delay > maximumCooldown {
		return maximumCooldown
	}
	return delay
}
