// Package maintenance contains bounded cleanup work that is independent of
// mirror discovery and content verification.
package maintenance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sync"
	"time"

	"ncsync/internal/publisher"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

const (
	reclaimProgressFile = "control/reclaim-progress.json"
	reclaimProgressTemp = "control/reclaim-progress.tmp"
	reclaimVersion      = 1
	reclaimPageSize     = 64
	maxProgressBytes    = 32 << 10
	stagingByteTarget   = int64(4 << 30)
	stagingMaxInodes    = int64(64)
	retiredMaxIntents   = 64
	// Each batch removes far more scan history than a minute of polling adds,
	// so the index stays proportional to the mirror and a backlog drains.
	supersededScanLimit = 512
	supersededRowTarget = 8192
)

type file interface {
	ReadAt([]byte, int64) (int, error)
	Write([]byte) (int, error)
	Sync() error
	Stat() (os.FileInfo, error)
	Close() error
}

type storage interface {
	OpenFile(string, int, os.FileMode) (file, error)
	Rename(string, string) error
	Remove(string) error
	SyncDirectory(string) error
}

type guardedStorage struct{ guard *volume.Guard }

func (s guardedStorage) OpenFile(path string, flags int, mode os.FileMode) (file, error) {
	return s.guard.OpenFile(path, flags, mode)
}
func (s guardedStorage) Rename(oldPath, newPath string) error {
	return s.guard.Rename(oldPath, newPath)
}
func (s guardedStorage) Remove(path string) error { return s.guard.Remove(path) }
func (s guardedStorage) SyncDirectory(path string) error {
	return s.guard.SyncDirectory(path)
}

type repository interface {
	ReclaimAbandonedScanPage(context.Context, int64, state.ScanReclaimCursor, int) (state.ScanReclaimCursor, bool, error)
	ReclaimSupersededScans(context.Context, int, int) (int, bool, error)
}

type stagingReclaimer interface {
	ReclaimOrphans(context.Context, int64, time.Time, int, int64, int64) (int64, bool, int64, int64, error)
	ReclaimAbandonedCheckpoints(context.Context, state.CheckpointReclaimCursor, int64, int, int64, int64) (state.CheckpointReclaimCursor, bool, int64, int64, error)
}

type publisherReclaimer interface {
	ReclaimPublished(context.Context, state.IntentCursor, int64, int, int64, int64) (state.IntentCursor, bool, error)
}

type progress struct {
	Version       int                           `json:"version"`
	Scans         state.ScanReclaimCursor       `json:"scans"`
	StagingOffset int64                         `json:"staging_offset"`
	Checkpoints   state.CheckpointReclaimCursor `json:"checkpoints"`
	Retired       state.IntentCursor            `json:"retired"`
}

// Reclaimer removes bounded pages of aged, abandoned artifacts. Each batch
// computes its cutoff from elapsed monotonic time, bounded by the current wall
// clock, so newly created artifacts can age into eligibility while running.
type Reclaimer struct {
	mu           sync.Mutex
	storage      storage
	repo         repository
	staging      stagingReclaimer
	publisher    publisherReclaimer
	age          time.Duration
	startWall    time.Time
	startElapsed time.Duration
	maxElapsed   time.Duration
	wallNow      func() time.Time
	elapsedNow   func() time.Duration
}

func New(guard *volume.Guard, repo *state.Repository, stage *staging.Manager, published *publisher.Publisher, age time.Duration) (*Reclaimer, error) {
	if guard == nil || repo == nil || stage == nil || published == nil || age < 0 {
		return nil, errors.New("maintenance reclaimer requires a guarded volume, repository, staging manager, publisher and valid age")
	}
	startWall := time.Now()
	return newReclaimerAt(guardedStorage{guard: guard}, repo, stage, published, age, startWall, 0,
		time.Now, func() time.Duration { return time.Since(startWall) })
}

func newReclaimer(storage storage, repo repository, stage stagingReclaimer, published publisherReclaimer, age time.Duration, wallNow func() time.Time, elapsedNow func() time.Duration) (*Reclaimer, error) {
	if storage == nil || repo == nil || stage == nil || published == nil || age < 0 || wallNow == nil || elapsedNow == nil {
		return nil, errors.New("maintenance reclaimer requires storage, repository, staging manager, publisher and valid age and clock")
	}
	return newReclaimerAt(storage, repo, stage, published, age, wallNow(), elapsedNow(), wallNow, elapsedNow)
}

func newReclaimerAt(storage storage, repo repository, stage stagingReclaimer, published publisherReclaimer, age time.Duration, startWall time.Time, startElapsed time.Duration, wallNow func() time.Time, elapsedNow func() time.Duration) (*Reclaimer, error) {
	if storage == nil || repo == nil || stage == nil || published == nil || age < 0 || wallNow == nil || elapsedNow == nil {
		return nil, errors.New("maintenance reclaimer requires storage, repository, staging manager, publisher and valid age and clock")
	}
	return &Reclaimer{
		storage: storage, repo: repo, staging: stage, publisher: published, age: age,
		startWall: startWall, startElapsed: startElapsed, wallNow: wallNow, elapsedNow: elapsedNow,
	}, nil
}

func (r *Reclaimer) cutoff() int64 {
	elapsed := r.elapsedNow()
	if elapsed <= r.startElapsed {
		elapsed = 0
	} else {
		elapsed -= r.startElapsed
	}
	if elapsed < r.maxElapsed {
		elapsed = r.maxElapsed
	} else {
		r.maxElapsed = elapsed
	}
	// Strip monotonic readings before comparing: eligibility must honor wall
	// clock corrections while elapsed progression remains independently bounded.
	elapsedWall := r.startWall.Round(0).Add(elapsed)
	currentWall := r.wallNow().Round(0)
	if currentWall.After(elapsedWall) {
		currentWall = elapsedWall
	}
	cutoff := currentWall.Add(-r.age)
	epoch := time.Unix(0, 0)
	if cutoff.Before(epoch) {
		return 0
	}
	return cutoff.UnixNano()
}

// RunBatch advances one bounded page in each maintenance class. Filesystem cursor
// publication follows the corresponding durable changes; a crash repeats work.
func (r *Reclaimer) RunBatch(ctx context.Context) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	current, err := r.readProgress()
	if err != nil {
		return false, err
	}
	cutoffNS := r.cutoff()
	stageOffset, stageDone, _, _, err := r.staging.ReclaimOrphans(ctx, current.StagingOffset, time.Unix(0, cutoffNS), reclaimPageSize, stagingByteTarget, stagingMaxInodes)
	if err != nil {
		return false, fmt.Errorf("reclaim aged unreferenced staging artifacts: %w", err)
	}
	if stageDone {
		current.StagingOffset = 0
	} else {
		current.StagingOffset = stageOffset
	}
	checkpoints, checkpointsDone, _, _, err := r.staging.ReclaimAbandonedCheckpoints(ctx, current.Checkpoints, cutoffNS, reclaimPageSize, stagingByteTarget, stagingMaxInodes)
	if err != nil {
		return false, fmt.Errorf("reclaim abandoned staging checkpoints: %w", err)
	}
	if checkpointsDone {
		current.Checkpoints = state.CheckpointReclaimCursor{}
	} else {
		current.Checkpoints = checkpoints
	}
	retired, retiredDone, err := r.publisher.ReclaimPublished(ctx, current.Retired, cutoffNS, retiredMaxIntents, stagingByteTarget, stagingMaxInodes)
	if err != nil {
		return false, fmt.Errorf("reclaim completed retirement artifacts: %w", err)
	}
	if retiredDone {
		current.Retired = state.IntentCursor{}
	} else {
		current.Retired = retired
	}
	next, scansDone, err := r.repo.ReclaimAbandonedScanPage(ctx, cutoffNS, current.Scans, reclaimPageSize)
	if err != nil {
		return false, err
	}
	if !scansDone {
		current.Scans = next
	} else {
		current.Scans = state.ScanReclaimCursor{}
	}
	if err := r.writeProgress(current); err != nil {
		return false, fmt.Errorf("persist abandoned-scan reclamation cursor: %w", err)
	}
	// Superseded history needs no cursor: whatever is still superseded is
	// selected again by the next batch.
	_, historyDone, err := r.repo.ReclaimSupersededScans(ctx, supersededScanLimit, supersededRowTarget)
	if err != nil {
		return false, fmt.Errorf("reclaim superseded scan history: %w", err)
	}
	return stageDone && checkpointsDone && retiredDone && scansDone && historyDone, nil
}

func (r *Reclaimer) readProgress() (progress, error) {
	opened, err := r.storage.OpenFile(reclaimProgressFile, os.O_RDONLY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return progress{Version: reclaimVersion}, nil
	}
	if err != nil {
		return progress{}, fmt.Errorf("open maintenance reclamation cursor: %w", err)
	}
	info, statErr := opened.Stat()
	if statErr != nil {
		return progress{}, errors.Join(fmt.Errorf("inspect maintenance reclamation cursor: %w", statErr), opened.Close())
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() < 0 || info.Size() > maxProgressBytes {
		return progress{}, errors.Join(errors.New("maintenance reclamation cursor is not a bounded private regular file"), opened.Close())
	}
	data := make([]byte, info.Size())
	n, readErr := opened.ReadAt(data, 0)
	closeErr := opened.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return progress{}, errors.Join(fmt.Errorf("read maintenance reclamation cursor: %w", readErr), closeErr)
	}
	if int64(n) != info.Size() {
		return progress{}, errors.Join(errors.New("maintenance reclamation cursor was truncated"), closeErr)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var value progress
	if err := decoder.Decode(&value); err != nil {
		return progress{}, errors.Join(fmt.Errorf("decode maintenance reclamation cursor: %w", err), closeErr)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return progress{}, errors.Join(errors.New("maintenance reclamation cursor has trailing data"), err, closeErr)
	}
	if value.Version != reclaimVersion || value.StagingOffset < 0 || value.Retired.CreatedUnixNS < 0 || len(value.Retired.ID) > 128 ||
		!value.Retired.Valid && (value.Retired.CreatedUnixNS != 0 || value.Retired.ID != "") ||
		value.Checkpoints.Valid && (value.Checkpoints.AfterPath == "" || len(value.Checkpoints.AfterPath) > 4096) || !value.Checkpoints.Valid && value.Checkpoints.AfterPath != "" ||
		value.Scans.AfterID < 0 || value.Scans.ScanID < 0 || value.Scans.ScanID != 0 && value.Scans.ScanID <= value.Scans.AfterID ||
		!value.Scans.PathValid && value.Scans.AfterPath != "" || len(value.Scans.AfterPath) > 4096 {
		return progress{}, errors.Join(errors.New("maintenance reclamation cursor has unsupported fields"), closeErr)
	}
	return value, closeErr
}

func (r *Reclaimer) writeProgress(value progress) error {
	if value.Version != reclaimVersion {
		return errors.New("maintenance reclamation cursor version is invalid")
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode maintenance reclamation cursor: %w", err)
	}
	data = append(data, '\n')
	opened, err := r.storage.OpenFile(reclaimProgressTemp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create maintenance reclamation cursor temporary: %w", err)
	}
	info, statErr := opened.Stat()
	if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return errors.Join(errors.New("maintenance cursor temporary is not private regular storage"), statErr, opened.Close())
	}
	n, writeErr := opened.Write(data)
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	var syncErr error
	if writeErr == nil {
		syncErr = opened.Sync()
	}
	closeErr := opened.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return fmt.Errorf("write and sync maintenance reclamation cursor: %w", err)
	}
	if err := r.storage.Rename(reclaimProgressTemp, reclaimProgressFile); err != nil {
		return fmt.Errorf("publish maintenance reclamation cursor: %w", err)
	}
	if err := r.storage.SyncDirectory("control"); err != nil {
		return fmt.Errorf("sync maintenance reclamation cursor directory: %w", err)
	}
	return nil
}
