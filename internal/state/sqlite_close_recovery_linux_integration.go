//go:build linux && integration

package state

import (
	"context"
	"errors"
	"fmt"
)

// StartSQLiteCloseFailureProbe holds a real rollback-journal transaction open
// until the returned function is called. It is only compiled into Linux
// integration tests, where the caller revokes the guarded root before rollback.
func StartSQLiteCloseFailureProbe(ctx context.Context, repository *Repository) (func() error, error) {
	tx, err := repository.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin SQLite close-failure probe: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts) VALUES(?,1,1,1,0,0,0)`,
		"failed-close-probe"); err != nil {
		return nil, fmt.Errorf("write SQLite close-failure probe: %w", errors.Join(err, tx.Rollback()))
	}
	return tx.Rollback, nil
}

// ReadRevokedSQLiteCloseProbe forces an SQLite read through the guarded VFS
// after the test replaces the root. It deliberately bypasses Repository methods
// so the VFS error remains available for Repository.Close to report.
func ReadRevokedSQLiteCloseProbe(ctx context.Context, repository *Repository) error {
	var count int
	return repository.db.QueryRowContext(ctx, `SELECT count(*) FROM work`).Scan(&count)
}
