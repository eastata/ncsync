package state

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"ncsync/internal/volume"
)

const (
	indexGeneration      = "index.sqlite"
	rebuildGeneration    = "index-rebuild.sqlite"
	rebuildAlternate     = "index-rebuild-next.sqlite"
	activeFile           = "control/index.active"
	activeTempFile       = "control/index.active.tmp"
	maintenanceFile      = "control/index-maintenance.json"
	maintenanceTemp      = "control/index-maintenance.tmp"
	minimumReserveBytes  = int64(1 << 30)
	minimumReserveInodes = int64(16)
	maxGenerationBytes   = int64(256 << 20)
)

type activeRecord struct {
	Version    int    `json:"version"`
	Generation string `json:"generation"`
}

type maintenanceRecord struct {
	Version  int    `json:"version"`
	From     string `json:"from"`
	To       string `json:"to"`
	MirrorID string `json:"mirror_id"`
}

// ObservationPage is a bounded, source-derived page for rebuilding an index.
// The caller returns complete=true only after the full validated source scan has
// ended. Pages must be strictly lexicographically ordered across calls.
type ObservationPage func(ctx context.Context, after *string, limit int) (entries []Entry, complete bool, err error)

// CompactionResult reports one bounded incremental-vacuum batch.
type CompactionResult struct {
	PagesBefore int64
	PagesAfter  int64
	PagesFreed  int64
}

func sqliteDatabaseNames() []string {
	return []string{sqliteDatabaseName, "ncsync-index-rebuild.sqlite", "ncsync-index-rebuild-next.sqlite"}
}

func validSQLiteName(name string) bool {
	for _, candidate := range sqliteDatabaseNames() {
		if name == candidate {
			return true
		}
	}
	return false
}

func validGenerationName(name string) bool {
	return name == indexGeneration || name == rebuildGeneration || name == rebuildAlternate
}

func activeGeneration(storage storageAccess) (string, error) {
	data, exists, err := readControlFile(storage, activeFile, 512)
	if err != nil {
		return "", fmt.Errorf("read active state generation: %w", err)
	}
	if !exists {
		return indexGeneration, nil
	}
	var record activeRecord
	if err := decodeStrict(data, &record); err != nil || record.Version != 1 || !validGenerationName(record.Generation) || record.Generation == indexGeneration {
		return "", errors.Join(errors.New("active state generation pointer is invalid; refusing to guess"), err)
	}
	return record.Generation, nil
}

func readMaintenance(storage storageAccess) (maintenanceRecord, bool, error) {
	data, exists, err := readControlFile(storage, maintenanceFile, 1024)
	if err != nil || !exists {
		return maintenanceRecord{}, exists, err
	}
	var record maintenanceRecord
	if err := decodeStrict(data, &record); err != nil {
		return maintenanceRecord{}, true, errors.Join(errors.New("state maintenance record is invalid"), err)
	}
	if record.Version != 1 || !validGenerationName(record.From) || !validGenerationName(record.To) || record.From == record.To || record.MirrorID == "" {
		return maintenanceRecord{}, true, errors.New("state maintenance record has unsupported identity or generation fields")
	}
	return record, true, nil
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("trailing data in state control record")
	}
	return nil
}

func readControlFile(storage storageAccess, name string, limit int64) ([]byte, bool, error) {
	file, err := storage.openFile(name, os.O_RDONLY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	info, statErr := file.Stat()
	if statErr != nil {
		return nil, true, errors.Join(statErr, file.Close())
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() < 0 || info.Size() > limit {
		return nil, true, errors.Join(errors.New("state control file is not a bounded private regular file"), file.Close())
	}
	data := make([]byte, info.Size())
	n, readErr := file.ReadAt(data, 0)
	closeErr := file.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return nil, true, errors.Join(readErr, closeErr)
	}
	if int64(n) != info.Size() {
		return nil, true, errors.Join(io.ErrUnexpectedEOF, closeErr)
	}
	return data, true, closeErr
}

func writeControlFile(storage storageAccess, path, temp string, data []byte) error {
	file, err := storage.openFile(temp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create state control temporary: %w", err)
	}
	if info, statErr := file.Stat(); statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return errors.Join(errors.New("state control temporary is not private regular storage"), statErr, file.Close())
	}
	n, writeErr := file.WriteAt(data, 0)
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	syncErr := error(nil)
	if writeErr == nil {
		syncErr = file.Sync()
	}
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return fmt.Errorf("write and sync state control temporary: %w", err)
	}
	if err := storage.rename(temp, path); err != nil {
		return fmt.Errorf("publish state control file: %w", err)
	}
	if err := storage.syncDirectory("control"); err != nil {
		return fmt.Errorf("sync state control directory: %w", err)
	}
	return storage.revalidate()
}

func writeMaintenance(storage storageAccess, record maintenanceRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return writeControlFile(storage, maintenanceFile, maintenanceTemp, append(data, '\n'))
}

func writeActiveGeneration(storage storageAccess, name string) error {
	if !validGenerationName(name) || name == indexGeneration {
		return errors.New("cannot publish unsupported state generation")
	}
	data, err := json.Marshal(activeRecord{Version: 1, Generation: name})
	if err != nil {
		return err
	}
	return writeControlFile(storage, activeFile, activeTempFile, append(data, '\n'))
}

func removeControlFile(storage storageAccess, name string) error {
	file, err := storage.openFile(name, os.O_RDONLY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	info, statErr := file.Stat()
	closeErr := file.Close()
	if err := errors.Join(statErr, closeErr); err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("refusing to remove a non-private state control artifact")
	}
	if err := storage.remove(name); err != nil {
		return err
	}
	return storage.syncDirectory("control")
}

func removeGeneration(storage storageAccess, name string) error {
	base := strings.TrimPrefix(name, "index")
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		if err := removeControlFile(storage, "control/index"+base+suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove inactive state generation artifact: %w", err)
		}
	}
	return nil
}

func generationExists(storage storageAccess, name string) (bool, error) {
	path := "control/" + name
	file, err := storage.openFile(path, os.O_RDONLY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	info, statErr := file.Stat()
	closeErr := file.Close()
	if err := errors.Join(statErr, closeErr); err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return false, errors.New("state generation is not a private regular file")
	}
	return true, nil
}

func generationInfo(storage storageAccess, name string) (fs.FileInfo, error) {
	if !validGenerationName(name) {
		return nil, errors.New("state generation name is invalid")
	}
	file, err := storage.openFile("control/"+name, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	info, statErr := file.Stat()
	closeErr := file.Close()
	if err := errors.Join(statErr, closeErr); err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("state generation is not a private regular file")
	}
	return info, nil
}

func prepareMaintenance(storage storageAccess, identity Identity) error {
	record, exists, err := readMaintenance(storage)
	if err != nil || !exists {
		return err
	}
	if record.MirrorID != identity.MirrorID {
		return errors.New("state maintenance marker belongs to a different mirror identity")
	}
	active, err := activeGeneration(storage)
	if err != nil {
		return err
	}
	switch active {
	case record.From:
		// A candidate may be discarded only while the source generation is
		// still independently usable. If it is missing, corrupt or incompatible,
		// preserve both names and require the explicit source-rebuild path.
		exists, err := generationExists(storage, record.From)
		if err != nil {
			return err
		}
		if !exists {
			return errors.New("interrupted maintenance source is missing; preserving candidate and blocking automatic initialization")
		}
		source, err := openRepositoryAt(storage, identity, Options{}, record.From)
		if err != nil {
			return fmt.Errorf("interrupted maintenance source is not usable; preserving candidate: %w", err)
		}
		validationErr := quickCheck(source.db)
		closeErr := source.Close()
		if err := errors.Join(validationErr, closeErr); err != nil {
			return fmt.Errorf("interrupted maintenance source failed validation; preserving candidate: %w", err)
		}
		// No pointer switch happened and a usable source remains. The named
		// target is owned by the durable maintenance intent and can be discarded.
		if err := removeGeneration(storage, record.To); err != nil {
			return err
		}
		return removeControlFile(storage, maintenanceFile)
	case record.To:
		// The process may have died after pointer rename but before the parent
		// directory barrier. Make the observed choice durable before proceeding.
		if err := storage.revalidate(); err != nil {
			return err
		}
		return storage.syncDirectory("control")
	default:
		return errors.New("active generation contradicts the durable maintenance record")
	}
}

func finishPublishedMaintenance(repository *Repository) error {
	record, exists, err := readMaintenance(repository.access)
	if err != nil || !exists {
		return err
	}
	if record.MirrorID != repository.identity.MirrorID || record.To != repository.name {
		return errors.New("published generation contradicts the maintenance record")
	}
	if err := quickCheck(repository.db); err != nil {
		return fmt.Errorf("validate published SQLite generation: %w", err)
	}
	return removeControlFile(repository.access, maintenanceFile)
}

func checkGenerationReserve(storage storageAccess) error {
	capacity, err := storage.capacity()
	if err != nil {
		return fmt.Errorf("inspect verified volume maintenance reserve: %w", err)
	}
	if capacity.AvailableBytes < minimumReserveBytes || capacity.AvailableInodes < minimumReserveInodes {
		return fmt.Errorf("state generation maintenance needs at least %d free bytes and %d free inodes; available %d bytes and %d inodes", minimumReserveBytes, minimumReserveInodes, capacity.AvailableBytes, capacity.AvailableInodes)
	}
	return nil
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
		return CompactionResult{}, errors.New("state generation is not configured for incremental page reclamation")
	}
	var result CompactionResult
	if err := r.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&result.PagesBefore); err != nil {
		return result, errors.Join(err, r.storage.drainErrors())
	}
	if _, err := r.db.ExecContext(ctx, fmt.Sprintf("PRAGMA incremental_vacuum(%d)", maxPages)); err != nil {
		return result, errors.Join(fmt.Errorf("reclaim bounded SQLite pages: %w", err), r.storage.drainErrors())
	}
	if err := r.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&result.PagesAfter); err != nil {
		return result, errors.Join(err, r.storage.drainErrors())
	}
	result.PagesFreed = result.PagesBefore - result.PagesAfter
	if result.PagesFreed < 0 {
		result.PagesFreed = 0
	}
	return result, r.storage.drainErrors()
}

// RebuildRepository constructs a clean index from complete bounded source
// observations under the independently verified descriptor. The caller must
// quiesce and close other repository handles for this mirror. Rebuilt rows never
// inherit ownership, digests, absence candidates, checkpoints, work completion,
// or publication intents; mirror and control artifacts are not reclaimed.
func RebuildRepository(ctx context.Context, guard *volume.Guard, policyGeneration int64, source ObservationPage, options Options) (retErr error) {
	if guard == nil || source == nil {
		return errors.New("state rebuild requires a verified volume and bounded observation source")
	}
	if err := guard.Revalidate(); err != nil {
		return fmt.Errorf("revalidate volume before state rebuild: %w", err)
	}
	descriptor, err := guard.EnrolledMirror()
	if err != nil {
		return fmt.Errorf("read verified mirror identity before state rebuild: %w", err)
	}
	identity := identityFromEnrolledMirror(descriptor, policyGeneration)
	if err := validateIdentity(identity); err != nil {
		return err
	}
	storage := guardedStorage{guard: guard}
	return rebuildRepository(ctx, storage, identity, source, options)
}

func rebuildRepository(ctx context.Context, storage storageAccess, identity Identity, source ObservationPage, options Options) (retErr error) {
	if err := storage.revalidate(); err != nil {
		return err
	}
	if err := checkGenerationReserve(storage); err != nil {
		return err
	}
	pending, hasPending, err := readMaintenance(storage)
	if err != nil {
		return err
	}
	if hasPending {
		active, err := activeGeneration(storage)
		if err != nil {
			return err
		}
		if pending.MirrorID != identity.MirrorID {
			return errors.New("pending rebuild belongs to a different mirror identity")
		}
		if active == pending.To {
			published, err := openRepositoryAt(storage, identity, options, active)
			if err != nil {
				return err
			}
			finishErr := finishPublishedMaintenance(published)
			return errors.Join(finishErr, published.Close())
		}
	}
	if !hasPending {
		if err := prepareMaintenance(storage, identity); err != nil {
			return err
		}
	}
	from, err := activeGeneration(storage)
	if err != nil {
		return err
	}
	to := rebuildGeneration
	switch from {
	case rebuildGeneration:
		to = rebuildAlternate
	case rebuildAlternate:
		to = rebuildGeneration
	}
	if hasPending && pending.To == to {
		if to == rebuildGeneration {
			to = rebuildAlternate
		} else {
			to = rebuildGeneration
		}
	}
	if options.CacheKiB == 0 {
		options.CacheKiB = defaultCacheKiB
	}
	if options.CacheKiB < 1 || int64(options.CacheKiB) > maxCacheKiB {
		return errors.New("SQLite cache target must be between 1 KiB and the supported integer limit")
	}
	record := maintenanceRecord{Version: 1, From: from, To: to, MirrorID: identity.MirrorID}
	if err := writeMaintenance(storage, record); err != nil {
		return err
	}
	// The durable marker authorizes replacement of this fixed inactive slot on
	// restart; all other names and artifacts remain untouched.
	if err := removeGeneration(storage, to); err != nil {
		return fmt.Errorf("clear journal-owned inactive rebuild slot: %w", err)
	}
	candidate, err := openRepositoryAt(storage, identity, options, to)
	if err != nil {
		return fmt.Errorf("create rebuild candidate: %w", err)
	}
	defer func() {
		if candidate != nil {
			retErr = errors.Join(retErr, candidate.Close())
		}
	}()
	var cursor *string
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		page, complete, err := source(ctx, cursor, maxPageSize)
		if err != nil {
			return fmt.Errorf("read bounded source observations for rebuild: %w", err)
		}
		if len(page) > maxPageSize || (len(page) == 0 && !complete) {
			return errors.New("source rebuild returned an invalid or unbounded observation page")
		}
		batch := make([]Entry, 0, len(page))
		for _, entry := range page {
			if entry.Owned || len(entry.Digest) != 0 {
				return errors.New("rebuild source cannot assert local ownership or content digests")
			}
			if cursor != nil && entry.Path <= *cursor {
				return errors.New("source rebuild observations are not strictly ordered")
			}
			if err := validateEntry(entry); err != nil {
				return fmt.Errorf("validate source rebuild observation: %w", err)
			}
			entry.Owned = false
			entry.Digest = nil
			batch = append(batch, entry)
			path := entry.Path
			cursor = &path
		}
		if len(batch) != 0 {
			if err := candidate.PutEntries(ctx, batch); err != nil {
				return fmt.Errorf("write bounded rebuild generation page: %w", err)
			}
			if err := checkGenerationSize(candidate.db); err != nil {
				return fmt.Errorf("rebuilt generation exceeds its configured envelope: %w", err)
			}
		}
		if complete {
			break
		}
	}
	if err := quickCheck(candidate.db); err != nil {
		return fmt.Errorf("validate rebuilt SQLite generation: %w", err)
	}
	if err := candidate.Close(); err != nil {
		candidate = nil
		return err
	}
	candidate = nil
	if err := storage.syncDirectory("control"); err != nil {
		return fmt.Errorf("sync rebuilt generation namespace: %w", err)
	}
	if err := writeActiveGeneration(storage, to); err != nil {
		return err
	}
	active, err := openRepositoryAt(storage, identity, options, to)
	if err != nil {
		return fmt.Errorf("reopen published rebuild generation: %w", err)
	}
	finishErr := finishPublishedMaintenance(active)
	return errors.Join(finishErr, active.Close())
}

func (r *Repository) ensureOpen() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errors.New("state repository is closed")
	}
	return nil
}

func checkGenerationSize(db *sql.DB) error {
	var pageCount, pageSize int64
	if err := db.QueryRow("PRAGMA page_count").Scan(&pageCount); err != nil {
		return err
	}
	if err := db.QueryRow("PRAGMA page_size").Scan(&pageSize); err != nil {
		return err
	}
	if pageCount < 0 || pageSize < 1 {
		return errors.New("SQLite generation reported invalid page dimensions")
	}
	if pageCount > maxGenerationBytes/pageSize {
		return fmt.Errorf("SQLite generation exceeds the %d-byte candidate limit", maxGenerationBytes)
	}
	return nil
}

func quickCheck(db *sql.DB) (retErr error) {
	rows, err := db.Query("PRAGMA quick_check")
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, rows.Close()) }()
	var checked int
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return err
		}
		if result != "ok" {
			return fmt.Errorf("SQLite quick_check: %s", result)
		}
		checked++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if checked != 1 {
		return fmt.Errorf("SQLite quick_check returned %d results", checked)
	}
	return nil
}
