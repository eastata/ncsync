package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type reconciliationSuccessQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readReconciliationSuccess(ctx context.Context, queryer reconciliationSuccessQueryer) (int64, bool, error) {
	rows, err := queryer.QueryContext(ctx, `SELECT singleton,last_success_ns FROM reconciliation_success LIMIT 2`)
	if err != nil {
		return 0, false, fmt.Errorf("query reconciliation success singleton: %w", err)
	}
	var singleton, timestamp any
	if !rows.Next() {
		err = errors.Join(errors.New("reconciliation success singleton is missing"), rows.Err())
		return 0, false, errors.Join(err, rows.Close())
	}
	if err := rows.Scan(&singleton, &timestamp); err != nil {
		return 0, false, errors.Join(fmt.Errorf("read reconciliation success singleton: %w", err), rows.Close())
	}
	if rows.Next() {
		return 0, false, errors.Join(errors.New("reconciliation success singleton has extra rows"), rows.Close())
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, false, fmt.Errorf("finish reading reconciliation success singleton: %w", err)
	}
	key, ok := singleton.(int64)
	if !ok || key != 1 {
		return 0, false, errors.New("reconciliation success singleton key is malformed")
	}
	if timestamp == nil {
		return 0, false, nil
	}
	value, ok := timestamp.(int64)
	if !ok || value <= 0 {
		return 0, false, errors.New("reconciliation success timestamp is malformed")
	}
	return value, true, nil
}

// LastReconciliationSuccess returns the last durably completed reconciliation
// timestamp. A schema 9 repository has no such history and reports unknown.
func (r *Repository) LastReconciliationSuccess(ctx context.Context) (int64, bool, error) {
	var version int
	if err := r.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return 0, false, errors.Join(fmt.Errorf("read reconciliation schema version: %w", err), r.storage.drainErrors())
	}
	if version == legacySchemaVersion {
		return 0, false, r.storage.drainErrors()
	}
	if version != repositorySchemaVersion {
		return 0, false, errors.Join(fmt.Errorf("read reconciliation success for unsupported schema %d", version), r.storage.drainErrors())
	}

	value, known, err := readReconciliationSuccess(ctx, r.db)
	return value, known, errors.Join(err, r.storage.drainErrors())
}

// RecordReconciliationSuccess records completion only when all persisted
// reconciliation blockers are absent in the same transaction as the update.
// A deletion still inside its hold is policy, not unfinished work, so absence
// candidates do not block. A removal that is due but cannot be applied makes
// the pass itself return an error, so it is never recorded.
func (r *Repository) RecordReconciliationSuccess(ctx context.Context, completedNS int64) (bool, error) {
	if completedNS <= 0 {
		return false, errors.New("reconciliation success timestamp must be positive")
	}
	recorded := false
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		if _, _, err := readReconciliationSuccess(ctx, tx); err != nil {
			return fmt.Errorf("validate reconciliation success history before recording: %w", err)
		}
		blockers := []struct {
			name  string
			query string
		}{
			{"work", `SELECT EXISTS(SELECT 1 FROM work)`},
			{"audit repairs", `SELECT EXISTS(SELECT 1 FROM audit_repairs)`},
			{"unpublished intents", `SELECT EXISTS(SELECT 1 FROM intents WHERE state<>3)`},
		}
		blocked := false
		for _, blocker := range blockers {
			var exists int
			if err := tx.QueryRowContext(ctx, blocker.query).Scan(&exists); err != nil {
				return fmt.Errorf("check reconciliation %s blocker: %w", blocker.name, err)
			}
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("check reconciliation completion context: %w", err)
			}
			blocked = blocked || exists != 0
		}
		if blocked {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("check reconciliation completion context before update: %w", err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE reconciliation_success SET last_success_ns=? WHERE singleton=1`, completedNS)
		if err != nil {
			return fmt.Errorf("record reconciliation success timestamp: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("reconciliation success singleton is missing or duplicated"), err)
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("check reconciliation completion context before commit: %w", err)
		}
		recorded = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return recorded, nil
}
