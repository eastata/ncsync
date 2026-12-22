package state

import (
	"context"
	"errors"
	"fmt"
)

// CompactionResult reports one bounded incremental-vacuum batch.
type CompactionResult struct {
	PagesBefore int64
	PagesAfter  int64
	PagesFreed  int64
}

// Compact reclaims at most maxPages SQLite pages using incremental auto-vacuum.
// It is restartable between batches and never creates a second whole-index copy.
func (r *Repository) Compact(ctx context.Context, maxPages int) (CompactionResult, error) {
	if err := r.ensureOpen(); err != nil {
		return CompactionResult{}, err
	}
	if maxPages < 1 || maxPages > 4096 {
		return CompactionResult{}, errors.New("incremental compaction batch must be between 1 and 4096 pages")
	}
	var mode int
	if err := r.db.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&mode); err != nil {
		return CompactionResult{}, errors.Join(fmt.Errorf("read SQLite reclamation mode: %w", err), r.storage.drainErrors())
	}
	if mode != 2 {
		return CompactionResult{}, errors.New("state index is not configured for incremental page reclamation")
	}
	var result CompactionResult
	if err := r.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&result.PagesBefore); err != nil {
		return result, errors.Join(err, r.storage.drainErrors())
	}
	if err := r.incrementalVacuum(ctx, maxPages); err != nil {
		return result, errors.Join(fmt.Errorf("reclaim bounded SQLite pages: %w", err), r.storage.drainErrors())
	}
	if err := r.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&result.PagesAfter); err != nil {
		return result, errors.Join(err, r.storage.drainErrors())
	}
	result.PagesFreed = max(0, result.PagesBefore-result.PagesAfter)
	return result, r.storage.drainErrors()
}

// incrementalVacuum steps the pragma to completion. SQLite frees one page per
// step, so executing it without reading every row would free only one.
func (r *Repository) incrementalVacuum(ctx context.Context, maxPages int) error {
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf("PRAGMA incremental_vacuum(%d)", maxPages))
	if err != nil {
		return err
	}
	for rows.Next() {
	}
	return errors.Join(rows.Err(), rows.Close())
}

func (r *Repository) ensureOpen() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errors.New("state repository is closed")
	}
	return nil
}
