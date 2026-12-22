package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"ncsync/internal/controller"
	"ncsync/internal/push"
	"ncsync/internal/reconcile"
)

type syncHintSource interface {
	Hints() <-chan struct{}
	StatusChanges() <-chan bool
	InitialResult() <-chan error
	Ready() bool
}

type schedulerOptions struct {
	Run                func(context.Context) error
	ScheduleFullScan   func(context.Context) error
	Listener           syncHintSource
	Poll               time.Duration
	FullScanInterval   time.Duration
	Logger             *slog.Logger
	RefreshCredentials func(context.Context) (changed bool, err error)
	Probe              func(context.Context) error
	StorageFailure     func(error) bool
	RecreateTransports func()
	StateChanged       func(controller.State, error, time.Duration)
	RetryMin           time.Duration
	RetryMax           time.Duration
	Jitter             func(time.Duration) time.Duration
	ProbeInterval      time.Duration
	ProbeTimeout       time.Duration
}

// runScheduler serializes push hints, mandatory incremental polling and full
// enumeration scheduling. Listener notifications are capacity-one hints; the
// durable reconciliation queue remains responsible for deciding what changed.
func runScheduler(ctx context.Context, opts schedulerOptions) error {
	if opts.Run == nil {
		return errors.New("scheduler requires a sync function")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Poll <= 0 {
		opts.Poll = time.Minute
	}
	if opts.FullScanInterval <= 0 {
		opts.FullScanInterval = 24 * time.Hour
	}
	if opts.RetryMin <= 0 || opts.RetryMin > controller.MaximumBackoff {
		opts.RetryMin = time.Second
	}
	if opts.RetryMax <= 0 || opts.RetryMax > controller.MaximumBackoff {
		opts.RetryMax = controller.MaximumBackoff
	}
	if opts.RetryMax < opts.RetryMin {
		opts.RetryMax = opts.RetryMin
	}
	if opts.ProbeInterval <= 0 || opts.ProbeInterval > controller.MaximumProbeInterval {
		opts.ProbeInterval = controller.MaximumProbeInterval
	}
	if opts.ProbeTimeout <= 0 || opts.ProbeTimeout > 15*time.Second {
		opts.ProbeTimeout = 15 * time.Second
	}

	setState := func(next controller.State, err error, delay time.Duration) {
		if opts.StateChanged != nil {
			opts.StateChanged(next, err, delay)
		}
	}
	setState(controller.StateStarting, nil, 0)
	policy := controller.RetryPolicy{Min: opts.RetryMin, Max: opts.RetryMax, Jitter: opts.Jitter}
	hints := (<-chan struct{})(nil)
	statuses := (<-chan bool)(nil)
	initialResult := (<-chan error)(nil)
	if opts.Listener != nil {
		hints = opts.Listener.Hints()
		statuses = opts.Listener.StatusChanges()
		initialResult = opts.Listener.InitialResult()
	}

	ready := func() bool { return opts.Listener != nil && opts.Listener.Ready() }
	lastReady := ready()
	updateStatus := func() {
		current := ready()
		if current != lastReady {
			lastReady = current
			if current {
				opts.Logger.Info("push listener ready",
					"component", "push", "event", "transition", "state", "ready")
			} else {
				opts.Logger.Info("push listener disconnected",
					"component", "push", "event", "transition", "state", "degraded")
			}
		}
	}

	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
			timerC = nil
		}
	}
	armTimer := func(delay time.Duration) {
		stopTimer()
		if delay > 0 {
			timer = time.NewTimer(delay)
			timerC = timer.C
		}
	}
	defer stopTimer()

	var pollTicker, fullScanTicker *time.Ticker
	var pollC, fullScanC <-chan time.Time
	pollTicker = time.NewTicker(opts.Poll)
	pollC = pollTicker.C
	if opts.ScheduleFullScan != nil {
		fullScanTicker = time.NewTicker(opts.FullScanInterval)
		fullScanC = fullScanTicker.C
	}
	defer func() {
		pollTicker.Stop()
		if fullScanTicker != nil {
			fullScanTicker.Stop()
		}
	}()

	failedPass := false
	lastBlockerKey := ""
	retryFullSchedule := false
	var probeTimer *time.Timer
	var probeC <-chan time.Time
	stopProbeTimer := func() {
		if probeTimer != nil {
			if !probeTimer.Stop() {
				select {
				case <-probeTimer.C:
				default:
				}
			}
			probeTimer = nil
			probeC = nil
		}
	}
	armProbeTimer := func() {
		stopProbeTimer()
		if !failedPass && (opts.Probe != nil || opts.RefreshCredentials != nil) {
			probeTimer = time.NewTimer(opts.ProbeInterval)
			probeC = probeTimer.C
		}
	}
	defer stopProbeTimer()

	var retryDelay time.Duration
	probeDependencies := func() error {
		probeCtx, cancel := context.WithTimeout(ctx, opts.ProbeTimeout)
		defer cancel()
		if opts.RefreshCredentials != nil {
			changed, err := opts.RefreshCredentials(probeCtx)
			if err != nil {
				return controller.Dependency(err)
			}
			if changed && opts.RecreateTransports != nil {
				opts.RecreateTransports()
			}
		}
		if opts.Probe != nil {
			return opts.Probe(probeCtx)
		}
		return nil
	}
	recordFailure := func(err error) {
		outcome := controller.Classify(err)
		failedPass = true
		if outcome == controller.OutcomeItem {
			retryDelay = opts.Poll
			policy.Reset()
		} else {
			retryDelay = policy.Next(controller.DelayFrom(err))
		}
		switch outcome {
		case controller.OutcomeItem:
			setState(controller.StateIdle, err, opts.Poll)
		default:
			setState(controller.StateRecovering, err, retryDelay)
		}
		logClass := "internal"
		matches := matchLocalFailures(err)
		if matches.capacity || matches.fileTooLarge || matches.quota || matches.permission || matches.io || matches.session {
			logClass = "storage"
		} else if hasUnpublishedContent(err) || incompleteBlock(err) == reconcile.BlockExcluded {
			logClass = "policy"
		}
		opts.Logger.Warn(runtimeFailureDetail(err),
			"component", "runtime", "event", "failure", "class", logClass, "retry_after", retryDelay.String())
		// A failure that stays active is logged once and then summarized, so a
		// change in what blocks the pass needs a record of its own.
		blockerKey := ""
		if blocked, ok := reconcile.Blocked(err); ok && len(blocked.Blockers) > 0 {
			blockerKey = blocked.Key()
			if blockerKey != lastBlockerKey {
				opts.Logger.Info(blocked.Details(),
					"component", "runtime", "event", "event", "class", logClass)
			}
		}
		lastBlockerKey = blockerKey
		armProbeTimer()
		armTimer(retryDelay)
		setState(controller.StateWaiting, err, retryDelay)
	}
	runPass := func(fullScan bool) (bool, error) {
		if fullScan && opts.ScheduleFullScan != nil {
			retryFullSchedule = true
		}
		// Consume only work already pending as this pass begins. A hint received
		// during Run stays queued and requests one follow-up pass.
		for hints != nil {
			select {
			case <-hints:
			default:
				goto drained
			}
		}
	drained:
		if err := ctx.Err(); err != nil {
			return true, nil
		}
		err := probeDependencies()
		if err == nil {
			setState(controller.StateSyncing, nil, 0)
			if fullScan && opts.ScheduleFullScan != nil {
				err = opts.ScheduleFullScan(ctx)
				retryFullSchedule = err != nil
			}
			if err == nil {
				err = opts.Run(ctx)
			}
		}
		if err != nil && opts.StorageFailure != nil && opts.StorageFailure(err) {
			return true, storageRecoveryError(err)
		}
		if ctx.Err() != nil {
			return true, nil
		}
		if err != nil {
			if errors.Is(err, reconcile.ErrIncomplete) {
				err = controller.Item(err)
			}
			recordFailure(err)
		} else {
			if failedPass {
				opts.Logger.Info("sync pass recovered", "component", "runtime", "event", "recovered")
			}
			failedPass = false
			lastBlockerKey = ""
			retryFullSchedule = false
			retryDelay = 0
			policy.Reset()
			setState(controller.StateIdle, nil, 0)
			armProbeTimer()
			stopTimer()
		}
		return false, nil
	}

	stop, err := runPass(false)
	if stop {
		return err
	}
	for {
		hintEvents := hints
		pollEvents := pollC
		fullScanEvents := fullScanC
		if failedPass {
			// Keep hints queued until the delayed retry; events must not turn a
			// persistent sync error into an immediate retry loop. A full-scan tick
			// is coalesced into the next controller retry instead of being lost.
			hintEvents = nil
			pollEvents = nil
		}
		select {
		case <-ctx.Done():
			return nil
		case _, ok := <-hintEvents:
			if hintEvents == nil || !ok {
				if !ok {
					hints = nil
				}
				continue
			}
			stop, err = runPass(false)
			if stop {
				return err
			}
		case <-pollEvents:
			stop, err = runPass(false)
			if stop {
				return err
			}
		case <-fullScanEvents:
			if failedPass {
				retryFullSchedule = true
				continue
			}
			stop, err = runPass(true)
			if stop {
				return err
			}
		case _, ok := <-statuses:
			if !ok {
				statuses = nil
				continue
			}
			updateStatus()
		case err, ok := <-initialResult:
			initialResult = nil
			if ok && err != nil && !errors.Is(err, context.Canceled) {
				opts.Logger.Info("push initial setup failed",
					"component", "push", "event", "failure", "class", pushFailureClass(err))
			}
		case <-probeC:
			probeTimer = nil
			probeC = nil
			probeErr := probeDependencies()
			if probeErr != nil {
				if opts.StorageFailure != nil && opts.StorageFailure(probeErr) {
					return storageRecoveryError(probeErr)
				}
				if ctx.Err() != nil {
					return nil
				}
				recordFailure(probeErr)
				continue
			}
			if ctx.Err() != nil {
				return nil
			}
			armProbeTimer()
		case <-timerC:
			timer = nil
			timerC = nil
			stop, err = runPass(retryFullSchedule)
			if stop {
				return err
			}
		}
	}
}

func pushFailureClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, push.ErrAuthentication):
		return "authentication"
	case errors.Is(err, push.ErrUnavailable):
		return "unavailable"
	case errors.Is(err, push.ErrMalformed):
		return "malformed"
	case errors.Is(err, push.ErrTransient):
		return "transient"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "other"
	}
}
