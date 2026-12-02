package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/controller"
	"ncsync/internal/push"
)

type syncHintSource interface {
	Hints() <-chan struct{}
	StatusChanges() <-chan bool
	InitialResult() <-chan error
	Ready() bool
}

type schedulerOptions struct {
	Run                func(context.Context) error
	Listener           syncHintSource
	PushMode           config.PushMode
	Poll               time.Duration
	Reconcile          time.Duration
	Once               bool
	Logger             *slog.Logger
	RefreshCredentials func(context.Context) (changed bool, err error)
	Probe              func(context.Context) error
	RecreateTransports func()
	StateChanged       func(controller.State, error, time.Duration)
	RetryMin           time.Duration
	RetryMax           time.Duration
	Jitter             func(time.Duration) time.Duration
	ProbeInterval      time.Duration
	ProbeTimeout       time.Duration
	StopAdmission      func()
}

// runScheduler runs every sync pass serially. Listener notifications are
// capacity-one hints; the syncer remains responsible for deciding what changed.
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
	if opts.PushMode == "" {
		opts.PushMode = config.PushModeAuto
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
	var stopAdmissionOnce sync.Once
	stopAdmissionDone := make(chan struct{})
	stopAdmission := func() {
		stopAdmissionOnce.Do(func() {
			if opts.StopAdmission != nil {
				opts.StopAdmission()
			}
			close(stopAdmissionDone)
		})
	}
	stopAfterCancel := context.AfterFunc(ctx, stopAdmission)
	defer func() {
		if !stopAfterCancel() || ctx.Err() != nil {
			stopAdmission()
		}
		if ctx.Err() != nil {
			<-stopAdmissionDone
		}
	}()

	if opts.Once {
		opts.Logger.Info("push listener bypassed for one-shot sync")
		opts.Listener = nil
		opts.PushMode = config.PushModeOff
	} else if opts.PushMode == config.PushModeOff {
		opts.Listener = nil
		opts.Logger.Info("push disabled; polling")
	} else {
		opts.Logger.Info("push mode active", "mode", opts.PushMode)
		if opts.PushMode == config.PushModeRequired {
			if opts.Listener == nil {
				return errors.New("required push listener is unavailable")
			}
		}
	}

	hints := (<-chan struct{})(nil)
	statuses := (<-chan bool)(nil)
	initialResult := (<-chan error)(nil)
	if opts.Listener != nil {
		hints = opts.Listener.Hints()
		statuses = opts.Listener.StatusChanges()
		if opts.PushMode != config.PushModeRequired {
			initialResult = opts.Listener.InitialResult()
		}
	}

	ready := func() bool { return opts.Listener != nil && opts.Listener.Ready() }
	lastReady := ready()
	fallback := opts.PushMode == config.PushModeAuto && opts.Listener != nil && !lastReady
	if fallback {
		opts.Logger.Info("push fallback polling enabled", "reason", "listener not ready")
	}
	updateStatus := func() bool {
		current := ready()
		changed := current != lastReady
		if changed {
			lastReady = current
			if current {
				opts.Logger.Info("push listener ready")
			} else {
				opts.Logger.Info("push listener disconnected")
			}
		}
		wantFallback := opts.PushMode == config.PushModeAuto && opts.Listener != nil && !current
		if wantFallback != fallback {
			fallback = wantFallback
			if fallback {
				opts.Logger.Info("push fallback polling enabled", "reason", "listener unavailable")
			} else {
				opts.Logger.Info("push fallback polling disabled")
			}
		}
		return changed
	}

	var timer *time.Timer
	var timerC <-chan time.Time
	timerKind := ""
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
		timerKind = ""
	}
	armTimer := func(delay time.Duration, kind string) {
		stopTimer()
		if delay > 0 {
			timer = time.NewTimer(delay)
			timerC = timer.C
			timerKind = kind
		}
	}
	defer stopTimer()

	failedPass := false
	blocked := false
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
		blocked = blocked || outcome == controller.OutcomeFatal
		switch {
		case blocked:
			setState(controller.StateBlocked, err, retryDelay)
		case outcome == controller.OutcomeItem:
			setState(controller.StateIdle, err, opts.Poll)
		default:
			setState(controller.StateRecovering, err, retryDelay)
		}
		opts.Logger.Warn("runtime work failed; retry scheduled", "class", outcomeName(outcome), "retry_in", retryDelay)
		armProbeTimer()
	}
	runPass := func() (bool, error) {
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
			stopAdmission()
			return true, nil
		}
		err := probeDependencies()
		if err == nil && opts.PushMode == config.PushModeRequired && !ready() {
			setState(controller.StateWaiting, nil, opts.Poll)
			return false, nil
		}
		if err == nil {
			setState(controller.StateSyncing, nil, 0)
			err = opts.Run(ctx)
		}
		if ctx.Err() != nil {
			stopAdmission()
			return true, nil
		}
		if opts.Once {
			return true, err
		}
		if err != nil {
			recordFailure(err)
		} else {
			if failedPass {
				opts.Logger.Info("sync pass recovered")
			}
			failedPass = false
			blocked = false
			retryDelay = 0
			policy.Reset()
			setState(controller.StateIdle, nil, 0)
			armProbeTimer()
		}
		return false, nil
	}

	armNext := func() {
		if failedPass {
			armTimer(retryDelay, "retry")
			if !blocked {
				setState(controller.StateWaiting, nil, retryDelay)
			}
			return
		}
		isReady := ready()
		delay := time.Duration(0)
		kind := ""
		switch {
		case opts.PushMode == config.PushModeOff:
			delay, kind = opts.Poll, "poll"
		case opts.PushMode == config.PushModeAuto && !isReady:
			delay, kind = opts.Poll, "poll"
		case opts.PushMode == config.PushModeRequired && !isReady:
			delay, kind = opts.Poll, "required-probe"
			if delay > opts.ProbeInterval {
				delay = opts.ProbeInterval
			}
		case isReady && opts.Reconcile > 0:
			delay, kind = opts.Reconcile, "reconcile"
		default:
			armTimer(0, "")
			return
		}
		armTimer(delay, kind)
		setState(controller.StateWaiting, nil, delay)
	}

	stop, err := runPass()
	if stop {
		return err
	}
	armNext()
	for {
		hintEvents := hints
		if failedPass {
			// Keep hints queued until the delayed retry; events must not turn a
			// persistent sync error into an immediate retry loop.
			hintEvents = nil
		}
		select {
		case <-ctx.Done():
			stopAdmission()
			return nil
		case _, ok := <-hintEvents:
			if hintEvents == nil || !ok {
				if !ok {
					hints = nil
				}
				continue
			}
			stop, err = runPass()
			if stop {
				return err
			}
			armNext()
		case _, ok := <-statuses:
			if !ok {
				statuses = nil
				continue
			}
			if updateStatus() && !failedPass {
				armNext()
			}
		case err, ok := <-initialResult:
			initialResult = nil
			if ok && err != nil {
				opts.Logger.Info("push initial setup failed", "class", pushFailureClass(err))
			}
		case <-probeC:
			probeTimer = nil
			probeC = nil
			probeErr := probeDependencies()
			if ctx.Err() != nil {
				stopAdmission()
				return nil
			}
			if probeErr != nil {
				recordFailure(probeErr)
				armNext()
			} else {
				armProbeTimer()
			}
		case <-timerC:
			timer = nil
			timerC = nil
			dueKind := timerKind
			timerKind = ""
			// A readiness change can race a timer select. Recheck the source of
			// truth before allowing an obsolete fallback/reconciliation tick.
			updateStatus()
			if dueKind == "retry" || dueKind == "poll" &&
				(opts.PushMode == config.PushModeOff || opts.PushMode == config.PushModeAuto && !ready()) ||
				dueKind == "required-probe" ||
				dueKind == "reconcile" && ready() && opts.Reconcile > 0 {
				stop, err = runPass()
				if stop {
					return err
				}
			}
			armNext()
		}
	}
}

func pushFailureClass(err error) string {
	switch {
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

func outcomeName(outcome controller.Outcome) string {
	switch outcome {
	case controller.OutcomeCanceled:
		return "canceled"
	case controller.OutcomeItem:
		return "item"
	case controller.OutcomeFatal:
		return "fatal"
	default:
		return "dependency"
	}
}
