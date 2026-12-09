package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ncsync/internal/state"
)

func TestReconciliationSuccessOnce(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)

	t.Run("records before independent audits and audit errors do not erase success", func(t *testing.T) {
		repository := &oneShotTestRepository{recordAllowed: true}
		var events []string
		repository.events = &events
		auditFailure := errors.New("audit batch failed")
		result, err := runOneShot(
			context.Background(),
			func(context.Context) (bool, error) {
				events = append(events, "maintenance")
				return true, nil
			},
			func(context.Context) error {
				events = append(events, "reconcile")
				return nil
			},
			repository,
			func(_ context.Context, kind int) error {
				if kind == state.AuditLocal {
					events = append(events, "local audit")
					return auditFailure
				}
				events = append(events, "remote audit")
				return nil
			},
			func() time.Time { return now },
		)
		if err != nil {
			t.Fatalf("runOneShot returned error: %v", err)
		}
		if got, want := strings.Join(events, ","), "maintenance,reconcile,record,local audit,remote audit"; got != want {
			t.Fatalf("operation order=%q, want %q", got, want)
		}
		if repository.recordCalls != 1 || repository.timestamp != now.UnixNano() {
			t.Fatalf("record calls=%d timestamp=%d", repository.recordCalls, repository.timestamp)
		}
		if result.ExitCode != 3 || !strings.Contains(result.Message, "failure_class=") {
			t.Fatalf("audit-only failure result=%+v", result)
		}
	})

	t.Run("clean one-shot succeeds with one reconciliation record", func(t *testing.T) {
		repository := &oneShotTestRepository{recordAllowed: true}
		audits := 0
		result, err := runOneShot(
			context.Background(),
			func(context.Context) (bool, error) { return true, nil },
			func(context.Context) error { return nil },
			repository,
			func(context.Context, int) error { audits++; return nil },
			func() time.Time { return now },
		)
		if err != nil || result.ExitCode != 0 || repository.recordCalls != 1 ||
			repository.timestamp != now.UnixNano() || audits != 2 {
			t.Fatalf("result=%+v err=%v record calls=%d timestamp=%d audit batches=%d",
				result, err, repository.recordCalls, repository.timestamp, audits)
		}
	})

	t.Run("failed reconciliation never records but audit batches still run", func(t *testing.T) {
		repository := &oneShotTestRepository{recordAllowed: true}
		audits := 0
		passFailure := errors.New("reconciliation failed")
		result, err := runOneShot(
			context.Background(),
			func(context.Context) (bool, error) { return true, nil },
			func(context.Context) error { return passFailure },
			repository,
			func(context.Context, int) error { audits++; return nil },
			func() time.Time { return now },
		)
		if err != nil || result.ExitCode != 3 || repository.recordCalls != 0 || audits != 2 {
			t.Fatalf("result=%+v err=%v record calls=%d audit batches=%d", result, err, repository.recordCalls, audits)
		}
		if !strings.Contains(result.Message, "failure_class=") {
			t.Fatalf("reconciliation failure classification missing: %q", result.Message)
		}
	})

	t.Run("canceled reconciliation neither records nor starts audits", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		repository := &oneShotTestRepository{recordAllowed: true}
		audits := 0
		result, err := runOneShot(
			ctx,
			func(context.Context) (bool, error) { return true, nil },
			func(context.Context) error {
				cancel()
				return nil
			},
			repository,
			func(context.Context, int) error { audits++; return nil },
			func() time.Time { return now },
		)
		if err != nil || result.ExitCode != 130 || repository.recordCalls != 0 || audits != 0 {
			t.Fatalf("result=%+v err=%v record calls=%d audit batches=%d", result, err, repository.recordCalls, audits)
		}
	})

	t.Run("cancellation during audits preserves recorded success and skips final status", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		repository := &oneShotTestRepository{recordAllowed: true}
		audits := 0
		result, err := runOneShot(
			ctx,
			func(context.Context) (bool, error) { return true, nil },
			func(context.Context) error { return nil },
			repository,
			func(context.Context, int) error {
				audits++
				if audits == 1 {
					cancel()
				}
				return nil
			},
			func() time.Time { return now },
		)
		if err != nil || result.ExitCode != 130 || repository.recordCalls != 1 ||
			repository.timestamp != now.UnixNano() || audits != 2 || repository.statusQueries != 0 {
			t.Fatalf("result=%+v err=%v record calls=%d timestamp=%d audit batches=%d status queries=%d",
				result, err, repository.recordCalls, repository.timestamp, audits, repository.statusQueries)
		}
	})

	t.Run("repository blocker with audit failure stays incomplete and reports failure", func(t *testing.T) {
		repository := &oneShotTestRepository{timestamp: 77}
		audits := 0
		auditFailure := errors.New("audit failed while reconciliation was blocked")
		result, err := runOneShot(
			context.Background(),
			func(context.Context) (bool, error) { return true, nil },
			func(context.Context) error { return nil },
			repository,
			func(context.Context, int) error {
				audits++
				if audits == 2 {
					return auditFailure
				}
				return nil
			},
			func() time.Time { return now },
		)
		if err != nil || result.ExitCode != 3 || repository.recordCalls != 1 || repository.timestamp != 77 || audits != 2 {
			t.Fatalf("result=%+v err=%v record calls=%d timestamp=%d audit batches=%d", result, err, repository.recordCalls, repository.timestamp, audits)
		}
		if !strings.Contains(result.Message, "failure_class=") {
			t.Fatalf("joined audit failure was hidden by reconciliation blocker: %q", result.Message)
		}
	})

	t.Run("repair enqueued by a later audit remains final work", func(t *testing.T) {
		repository := &oneShotTestRepository{recordAllowed: true}
		result, err := runOneShot(
			context.Background(),
			func(context.Context) (bool, error) { return true, nil },
			func(context.Context) error { return nil },
			repository,
			func(_ context.Context, kind int) error {
				if kind == state.AuditLocal {
					repository.hasWork = true
				}
				return nil
			},
			func() time.Time { return now },
		)
		if err != nil || result.ExitCode != 3 || repository.recordCalls != 1 || repository.timestamp != now.UnixNano() {
			t.Fatalf("result=%+v err=%v record calls=%d timestamp=%d", result, err, repository.recordCalls, repository.timestamp)
		}
		if !strings.Contains(result.Message, "unresolved durable work remains") {
			t.Fatalf("later audit repair did not keep one-shot incomplete: %q", result.Message)
		}
	})

	t.Run("recording failure surfaces after completed reconciliation work", func(t *testing.T) {
		storageFailure := errors.New("success timestamp persistence failed")
		repository := &oneShotTestRepository{recordErr: storageFailure}
		mirrorWorkCompleted := false
		result, err := runOneShot(
			context.Background(),
			func(context.Context) (bool, error) { return true, nil },
			func(context.Context) error {
				mirrorWorkCompleted = true
				return nil
			},
			repository,
			func(context.Context, int) error { return nil },
			func() time.Time { return now },
		)
		if err != nil || result.ExitCode != 3 || !mirrorWorkCompleted || repository.recordCalls != 1 {
			t.Fatalf("result=%+v err=%v completed mirror work=%v record calls=%d", result, err, mirrorWorkCompleted, repository.recordCalls)
		}
		if !strings.Contains(result.Message, "failure_class=") {
			t.Fatalf("persistence error classification missing: %q", result.Message)
		}
	})
}

type oneShotTestRepository struct {
	recordAllowed bool
	recordErr     error
	recordCalls   int
	timestamp     int64
	hasWork       bool
	statusQueries int
	events        *[]string
}

func (r *oneShotTestRepository) RecordReconciliationSuccess(ctx context.Context, timestamp int64) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	r.recordCalls++
	if r.events != nil {
		*r.events = append(*r.events, "record")
	}
	if r.recordErr != nil {
		return false, r.recordErr
	}
	if !r.recordAllowed {
		return false, nil
	}
	r.timestamp = timestamp
	return true, nil
}

func (r *oneShotTestRepository) HasWork(ctx context.Context) (bool, error) {
	r.statusQueries++
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return r.hasWork, nil
}

func (r *oneShotTestRepository) AbsenceCounts(ctx context.Context) (int64, int64, error) {
	r.statusQueries++
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	return 0, 0, nil
}

func (r *oneShotTestRepository) ExcludedWorkCount(ctx context.Context) (int64, error) {
	r.statusQueries++
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return 0, nil
}

func (r *oneShotTestRepository) GetAuditProgress(ctx context.Context, _ int) (state.AuditProgress, error) {
	r.statusQueries++
	if err := ctx.Err(); err != nil {
		return state.AuditProgress{}, err
	}
	return state.AuditProgress{}, nil
}
