package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/dav"
	"ncsync/internal/push"
)

type syncHintSource interface {
	Hints() <-chan struct{}
	StatusChanges() <-chan bool
	InitialResult() <-chan error
	Ready() bool
}

type schedulerOptions struct {
	Run       func(context.Context) error
	Listener  syncHintSource
	PushMode  config.PushMode
	Poll      time.Duration
	Reconcile time.Duration
	Once      bool
	Logger    *slog.Logger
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

	if opts.Once {
		opts.Logger.Info("push listener bypassed for one-shot sync")
		opts.Listener = nil
	} else if opts.PushMode == config.PushModeOff {
		opts.Listener = nil
		opts.Logger.Info("push disabled; polling")
	} else {
		opts.Logger.Info("push mode active", "mode", opts.PushMode)
		if opts.PushMode == config.PushModeRequired {
			if opts.Listener == nil {
				return errors.New("required push listener is unavailable")
			}
			select {
			case err, ok := <-opts.Listener.InitialResult():
				if !ok && ctx.Err() == nil {
					return errors.New("required push listener stopped before setup completed")
				}
				if err != nil && ctx.Err() == nil {
					return fmt.Errorf("required push setup failed: %w", err)
				}
			case <-ctx.Done():
				return nil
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

	firstPass := true
	failedPass := false
	var runPass func() (bool, error)
	runPass = func() (bool, error) {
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
		err := opts.Run(ctx)
		if ctx.Err() != nil {
			return true, nil
		}
		if firstPass && errors.Is(err, dav.ErrAuth) {
			return true, err
		}
		if opts.Once {
			return true, err
		}
		firstPass = false
		if err != nil {
			opts.Logger.Warn("sync pass failed; retry scheduled", "err", err, "retry_in", opts.Poll)
			failedPass = true
		} else {
			if failedPass {
				opts.Logger.Info("sync pass recovered")
			}
			failedPass = false
		}
		return false, nil
	}

	armNext := func() {
		if failedPass {
			armTimer(opts.Poll, "retry")
			return
		}
		isReady := ready()
		switch {
		case opts.PushMode == config.PushModeOff:
			armTimer(opts.Poll, "poll")
		case opts.PushMode == config.PushModeAuto && !isReady:
			armTimer(opts.Poll, "poll")
		case isReady && opts.Reconcile > 0:
			armTimer(opts.Reconcile, "reconcile")
		default:
			armTimer(0, "")
		}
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
