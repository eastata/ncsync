package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ScanReclaimCursor resumes bounded removal of one abandoned provisional scan.
// Completed scans and their absence evidence are never eligible.
type ScanReclaimCursor struct {
	AfterID   int64
	ScanID    int64
	AfterPath string
	PathValid bool
}

// ReclaimAbandonedScanPage removes at most limit provisional observations from
// scans started no later than cutoffNS. The caller persists the returned cursor
// only after this transaction commits. Repeating a page after a crash is safe.
// A scan is removed only after its provisional observations are gone.
func (r *Repository) ReclaimAbandonedScanPage(ctx context.Context, cutoffNS int64, cursor ScanReclaimCursor, limit int) (next ScanReclaimCursor, done bool, retErr error) {
	if cutoffNS < 0 || cursor.AfterID < 0 || cursor.ScanID < 0 || cursor.ScanID != 0 && cursor.ScanID <= cursor.AfterID ||
		!cursor.PathValid && cursor.AfterPath != "" || len(cursor.AfterPath) > 4096 {
		return ScanReclaimCursor{}, false, errors.New("abandoned-scan reclamation cursor or cutoff is invalid")
	}
	if limit < 1 || limit > maxPageSize {
		return ScanReclaimCursor{}, false, fmt.Errorf("abandoned-scan page must contain between 1 and %d observations", maxPageSize)
	}
	r.scanMu.Lock()
	defer r.scanMu.Unlock()
	if err := r.ensureOpen(); err != nil {
		return ScanReclaimCursor{}, false, err
	}
	var result ScanReclaimCursor
	completed := false
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		scanID := cursor.ScanID
		if scanID == 0 {
			err := tx.QueryRowContext(ctx, `SELECT id FROM scans WHERE id>? AND state=0 AND started_ns<=? ORDER BY id LIMIT 1`, cursor.AfterID, cutoffNS).Scan(&scanID)
			if errors.Is(err, sql.ErrNoRows) {
				result = ScanReclaimCursor{}
				completed = true
				return nil
			}
			if err != nil {
				return fmt.Errorf("select abandoned provisional scan: %w", err)
			}
			if _, active := r.activeScans[scanID]; active {
				result = ScanReclaimCursor{AfterID: scanID}
				return nil
			}
			cursor.AfterPath = ""
			cursor.PathValid = false
		} else if _, active := r.activeScans[scanID]; active {
			result = ScanReclaimCursor{AfterID: scanID}
			return nil
		}

		var startedNS int64
		err := tx.QueryRowContext(ctx, `SELECT started_ns FROM scans WHERE id=? AND state=0`, scanID).Scan(&startedNS)
		if errors.Is(err, sql.ErrNoRows) || err == nil && startedNS > cutoffNS {
			result = ScanReclaimCursor{AfterID: scanID}
			return nil
		}
		if err != nil {
			return fmt.Errorf("revalidate abandoned provisional scan: %w", err)
		}

		query := `SELECT path FROM scan_observations WHERE scan_id=? ORDER BY path LIMIT ?`
		args := []any{scanID, limit + 1}
		if cursor.PathValid {
			query = `SELECT path FROM scan_observations WHERE scan_id=? AND path>? ORDER BY path LIMIT ?`
			args = []any{scanID, cursor.AfterPath, limit + 1}
		}
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("read abandoned scan observation page: %w", err)
		}
		paths := make([]string, 0, limit+1)
		for rows.Next() {
			var path string
			if err := rows.Scan(&path); err != nil {
				return errors.Join(fmt.Errorf("scan abandoned observation path: %w", err), rows.Close())
			}
			paths = append(paths, path)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return fmt.Errorf("finish abandoned scan observation page: %w", err)
		}
		if len(paths) > limit {
			paths = paths[:limit]
		}
		for _, path := range paths {
			if _, err := tx.ExecContext(ctx, `DELETE FROM scan_observations WHERE scan_id=? AND path=?`, scanID, path); err != nil {
				return fmt.Errorf("remove abandoned provisional observation: %w", err)
			}
		}

		lastPath := cursor.AfterPath
		pathValid := cursor.PathValid
		if len(paths) > 0 {
			lastPath = paths[len(paths)-1]
			pathValid = true
		}
		var remaining int
		if pathValid {
			err = tx.QueryRowContext(ctx, `SELECT 1 FROM scan_observations WHERE scan_id=? AND path>? LIMIT 1`, scanID, lastPath).Scan(&remaining)
		} else {
			err = tx.QueryRowContext(ctx, `SELECT 1 FROM scan_observations WHERE scan_id=? LIMIT 1`, scanID).Scan(&remaining)
		}
		if err == nil {
			result = ScanReclaimCursor{AfterID: cursor.AfterID, ScanID: scanID, AfterPath: lastPath, PathValid: pathValid}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check remaining abandoned observations: %w", err)
		}

		// If rows appeared before the keyset cursor while the page was being
		// processed, wrap this scan once rather than leaving them orphaned.
		var anyRemaining int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM scan_observations WHERE scan_id=? LIMIT 1`, scanID).Scan(&anyRemaining); err == nil {
			result = ScanReclaimCursor{AfterID: cursor.AfterID, ScanID: scanID}
			return nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("verify abandoned scan is empty: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM scans WHERE id=? AND state=0 AND started_ns<=?`, scanID, cutoffNS); err != nil {
			return fmt.Errorf("remove abandoned provisional scan record: %w", err)
		}
		result = ScanReclaimCursor{AfterID: scanID}
		return nil
	})
	if err != nil {
		return ScanReclaimCursor{}, false, err
	}
	return result, completed, nil
}

// supersededScansQuery selects completed scans that no longer describe current
// state. A scan is kept while it is any of the following:
//   - the latest complete listing of a directory that still has an entry;
//   - the baseline of a pending directory check, or the listing just before
//     that baseline, against which the check compares directory identity;
//   - the evidence behind a pending deletion.
//
// The row with the highest ID is kept so that scan IDs are not reused.
const supersededScansQuery = `SELECT s.id FROM scans s
	WHERE s.state=1 AND s.id<(SELECT MAX(id) FROM scans)
	AND NOT EXISTS(SELECT 1 FROM absence_candidates a WHERE a.scan_id=s.id)
	AND NOT EXISTS(SELECT 1 FROM work w WHERE w.path=s.prefix AND w.state=? AND w.generation=s.id)
	AND (
		EXISTS(SELECT 1 FROM scans n WHERE n.prefix=s.prefix AND n.state=1 AND n.generation>s.generation
			AND NOT EXISTS(SELECT 1 FROM work w JOIN scans b ON b.id=w.generation
				WHERE w.path=s.prefix AND w.state=? AND b.generation>s.generation AND b.generation<=n.generation))
		OR (s.prefix<>'' AND NOT EXISTS(SELECT 1 FROM entries e WHERE e.path=s.prefix AND e.kind=?))
	)
	ORDER BY s.id LIMIT ?`

// ReclaimSupersededScans deletes superseded completed scans, oldest first, in
// one transaction. It stops after maxScans scans, or once rowTarget
// observations are gone; a scan is always removed whole, so no partially
// deleted listing is ever visible. done reports that none were left over.
func (r *Repository) ReclaimSupersededScans(ctx context.Context, maxScans, rowTarget int) (removed int, done bool, retErr error) {
	if maxScans < 1 || maxScans > maxSupersededScans || rowTarget < 1 {
		return 0, false, fmt.Errorf("superseded-scan batch must contain between 1 and %d scans and a positive row target", maxSupersededScans)
	}
	if err := r.ensureOpen(); err != nil {
		return 0, false, err
	}
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, supersededScansQuery, WorkDirectoryCheck, WorkDirectoryCheck, EntryDirectory, maxScans)
		if err != nil {
			return fmt.Errorf("select superseded scans: %w", err)
		}
		ids := make([]int64, 0, maxScans)
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return errors.Join(fmt.Errorf("read superseded scan ID: %w", err), rows.Close())
			}
			ids = append(ids, id)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return fmt.Errorf("finish superseded scan selection: %w", err)
		}
		var observations int64
		for _, id := range ids {
			if observations >= int64(rowTarget) {
				break
			}
			result, err := tx.ExecContext(ctx, `DELETE FROM scan_observations WHERE scan_id=?`, id)
			if err != nil {
				return fmt.Errorf("remove superseded observations: %w", err)
			}
			count, err := result.RowsAffected()
			if err != nil {
				return fmt.Errorf("count removed observations: %w", err)
			}
			observations += count
			if _, err := tx.ExecContext(ctx, `DELETE FROM scans WHERE id=? AND state=1`, id); err != nil {
				return fmt.Errorf("remove superseded scan: %w", err)
			}
			removed++
		}
		done = removed == len(ids) && len(ids) < maxScans
		return nil
	})
	if err != nil {
		return 0, false, err
	}
	return removed, done, nil
}
