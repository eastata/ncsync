package main

import (
	"context"
	"errors"
	"time"

	"ncsync/internal/reconcile"
)

const (
	reconciliationNanosPerSecond int64 = 1_000_000_000
	maxUnixNanoSecond                  = int64(^uint64(0)>>1) / reconciliationNanosPerSecond
	maxUnixNanoRemainder               = int64(^uint64(0)>>1) % reconciliationNanosPerSecond
	minUnixNanoSecond                  = -maxUnixNanoSecond - 1
	minUnixNanoRemainder               = reconciliationNanosPerSecond - maxUnixNanoRemainder - 1
)

type reconciliationSuccessRecorder interface {
	RecordReconciliationSuccess(context.Context, int64) (bool, error)
}

var errReconciliationRecorderSessionFailed = errors.New("reconciliation success recorder session failed")

// serveReconciliationSuccessRecorder fences status evidence while a durable
// completion write has an uncertain outcome. A failed write invalidates this
// store for the rest of its storage session.
type serveReconciliationSuccessRecorder struct {
	recorder reconciliationSuccessRecorder
	status   *runtimeStatusStore
}

func (r serveReconciliationSuccessRecorder) RecordReconciliationSuccess(ctx context.Context, timestamp int64) (bool, error) {
	if r.status != nil && !r.status.beginReconciliationRecord() {
		return false, storageRecoveryError(errReconciliationRecorderSessionFailed)
	}
	recorded, err := r.recorder.RecordReconciliationSuccess(ctx, timestamp)
	if err != nil {
		if r.status != nil {
			r.status.failReconciliationRecord()
		}
		return false, storageRecoveryError(err)
	}
	if r.status != nil {
		r.status.finishReconciliationRecord()
	}
	return recorded, nil
}

func (r serveReconciliationSuccessRecorder) invalidateStorageReadiness() {
	if r.status != nil {
		r.status.invalidateRecovery(time.Now())
	}
}

// runReconciliationSuccessPass records a successful pass only after the pass
// returns cleanly and its context is still active. The repository owns the
// atomic blocker check and durable commit.
func runReconciliationSuccessPass(
	ctx context.Context,
	pass func(context.Context) error,
	recorder reconciliationSuccessRecorder,
	now func() time.Time,
) error {
	if ctx == nil || pass == nil || recorder == nil || now == nil {
		return errors.New("reconciliation success pass requires context, pass, recorder, and clock")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := pass(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	completedNS, ok := reconciliationUnixNano(now())
	if !ok || completedNS <= 0 {
		return errors.New("reconciliation completion clock is outside the positive Unix nanosecond range")
	}
	recorded, err := recorder.RecordReconciliationSuccess(ctx, completedNS)
	if err != nil {
		return err
	}
	if !recorded {
		return reconcile.ErrIncomplete
	}
	// A successful return means the durable commit happened. Cancellation
	// after that point must not invalidate the historical completion.
	return nil
}

// runServeReconciliationPass is the serve callback seam. Keep the durable
// completion write between the working and post-pass status snapshots.
func runServeReconciliationPass(
	ctx context.Context,
	pass func(context.Context) error,
	recorder reconciliationSuccessRecorder,
	now func() time.Time,
	updateStatus func(context.Context, string, string, string),
) error {
	if updateStatus == nil {
		return errors.New("serve reconciliation pass requires a status updater")
	}
	updateStatus(ctx, "working", "ready", "none")
	err := runReconciliationSuccessPass(ctx, pass, recorder, now)
	if isServeStorageFailure(err) {
		if invalidator, ok := recorder.(interface{ invalidateStorageReadiness() }); ok {
			invalidator.invalidateStorageReadiness()
		}
	}
	updateStatus(context.WithoutCancel(ctx), "idle", "ready", runtimeErrorClass(err))
	return err
}

// reconciliationUnixNano validates the time.Time domain before calling
// UnixNano, whose result is undefined outside the representable int64 range.
func reconciliationUnixNano(value time.Time) (int64, bool) {
	seconds, nanos := value.Unix(), int64(value.Nanosecond())
	if seconds > maxUnixNanoSecond ||
		(seconds == maxUnixNanoSecond && nanos > maxUnixNanoRemainder) ||
		seconds < minUnixNanoSecond ||
		(seconds == minUnixNanoSecond && nanos < minUnixNanoRemainder) {
		return 0, false
	}
	return value.UnixNano(), true
}

// reconciliationSuccessAgeSeconds returns a nullable whole-second age. Future
// or malformed clocks are unknown; positive fractional seconds round upward.
func reconciliationSuccessAgeSeconds(timestampNS int64, known bool, responseTime time.Time) *int64 {
	if !known || timestampNS <= 0 {
		return nil
	}
	nowNS, ok := reconciliationUnixNano(responseTime)
	if !ok || nowNS <= 0 || nowNS < timestampNS {
		return nil
	}

	delta := nowNS - timestampNS
	seconds := delta / reconciliationNanosPerSecond
	if delta%reconciliationNanosPerSecond != 0 {
		seconds++
	}
	return &seconds
}
