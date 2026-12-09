// Package audit performs independent bounded local and remote content checks.
package audit

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/dav"
	"ncsync/internal/diagnostics"
	"ncsync/internal/resource"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

const (
	bufferBytes      = 256 << 10
	defaultTarget    = 30 * 24 * time.Hour
	failedRetryDelay = time.Hour
	maximumBatch     = 32
)

// Repository is the durable bounded state surface needed by independent audits.
type Repository interface {
	EntriesPage(context.Context, *string, int) ([]state.Entry, error)
	GetAuditProgress(context.Context, int) (state.AuditProgress, error)
	AdvanceAuditProgress(context.Context, int, string, int64, int64, bool, int64) error
	QueueAuditRepair(context.Context, string, int64) error
}

// LocalFile is opened through the verified volume boundary.
type LocalFile interface {
	io.Reader
	Stat() (os.FileInfo, error)
	Close() error
}

type LocalFiles interface {
	OpenMirrorFile(string) (LocalFile, error)
}

type Remote interface {
	OpenAudit(context.Context, string) (*dav.AuditResponse, error)
}

type Options struct {
	Admission  *resource.Admission
	Monitor    *diagnostics.Monitor
	BatchSize  int
	Now        func() time.Time
	TargetAge  time.Duration
	RetryDelay time.Duration
}

type Auditor struct {
	repository Repository
	local      LocalFiles
	remote     Remote
	admission  *resource.Admission
	monitor    *diagnostics.Monitor
	batchSize  int
	now        func() time.Time
	targetAge  time.Duration
	retryDelay time.Duration
}

type BatchResult struct {
	Kind          int
	Examined      int
	Missed        int
	RepairsQueued int
	CycleComplete bool
}

func New(repository Repository, local LocalFiles, remote Remote, options Options) (*Auditor, error) {
	if repository == nil || local == nil || remote == nil || options.Admission == nil {
		return nil, errors.New("content auditor requires durable state, guarded local files, DAV and shared admission")
	}
	if options.BatchSize == 0 {
		options.BatchSize = 8
	}
	if options.BatchSize < 1 || options.BatchSize > maximumBatch {
		return nil, fmt.Errorf("content-audit batch size must be between 1 and %d", maximumBatch)
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.TargetAge <= 0 {
		options.TargetAge = defaultTarget
	}
	if options.RetryDelay <= 0 {
		options.RetryDelay = failedRetryDelay
	}
	return &Auditor{repository: repository, local: local, remote: remote, admission: options.Admission,
		monitor: options.Monitor, batchSize: options.BatchSize, now: options.Now, targetAge: options.TargetAge, retryDelay: options.RetryDelay}, nil
}

// RunBatch advances at most one bounded page. Local and remote cursors are
// independent; each item holds the same worker, memory and network admission as
// ordinary transfers. Item failures are recorded while later paths continue.
func (a *Auditor) RunBatch(ctx context.Context, kind int) (BatchResult, error) {
	if kind != state.AuditLocal && kind != state.AuditRemote {
		return BatchResult{}, errors.New("content audit kind is invalid")
	}
	if a.monitor != nil {
		var finish func()
		ctx, finish = a.monitor.Begin(ctx, diagnostics.WorkerAuditor)
		defer finish()
	}
	result := BatchResult{Kind: kind}
	progress, err := a.repository.GetAuditProgress(ctx, kind)
	if err != nil {
		return result, err
	}
	now := a.now()
	nowNS := now.UnixNano()
	if !progress.CursorValid && !auditDue(progress, now, a.targetAge, a.retryDelay) {
		return result, nil
	}
	var after *string
	if progress.CursorValid {
		cursor := progress.Cursor
		after = &cursor
	}
	entries, err := a.repository.EntriesPage(ctx, after, a.batchSize)
	if err != nil {
		return result, fmt.Errorf("read bounded audit entry page: %w", err)
	}
	if len(entries) == 0 {
		if err := a.repository.AdvanceAuditProgress(ctx, kind, "", 0, 0, true, nowNS); err != nil {
			return result, fmt.Errorf("commit completed audit coverage: %w", err)
		}
		result.CycleComplete = true
		return result, nil
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if !entry.Owned || entry.Kind != state.EntryFile {
			if err := a.advanceItem(ctx, kind, entry.Path, false); err != nil {
				return result, err
			}
			result.Examined++
			if a.monitor != nil {
				diagnostics.MarkProgress(ctx)
			}
			continue
		}
		if entry.Encrypted || len(entry.Digest) != sha256.Size {
			if err := a.advanceItem(ctx, kind, entry.Path, true); err != nil {
				return result, err
			}
			result.Missed++
			result.Examined++
			if a.monitor != nil {
				diagnostics.MarkProgress(ctx)
			}
			continue
		}
		releaseMemory, err := a.admission.Acquire(ctx, resource.Memory, bufferBytes)
		if err != nil {
			return result, fmt.Errorf("admit content audit buffer: %w", err)
		}
		mismatch, itemMissed, inspectErr := a.inspect(ctx, kind, entry)
		releaseMemory()
		if inspectErr != nil {
			return result, inspectErr
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if mismatch {
			if err := a.repository.QueueAuditRepair(ctx, entry.Path, nowNS); err != nil {
				return result, fmt.Errorf("queue normal validated repair for %q: %w", entry.Path, err)
			}
		}
		if err := a.advanceItem(ctx, kind, entry.Path, itemMissed || mismatch); err != nil {
			return result, err
		}
		result.Examined++
		if itemMissed || mismatch {
			result.Missed++
		}
		if mismatch {
			result.RepairsQueued++
		}
		if a.monitor != nil {
			diagnostics.MarkProgress(ctx)
		}
	}
	return result, nil
}

func (a *Auditor) advanceItem(ctx context.Context, kind int, path string, missed bool) error {
	var missedCount int64
	if missed {
		missedCount = 1
	}
	if err := a.repository.AdvanceAuditProgress(ctx, kind, path, 1, missedCount, false, a.now().UnixNano()); err != nil {
		return fmt.Errorf("persist audit cursor after %q: %w", path, err)
	}
	return nil
}

func auditDue(progress state.AuditProgress, now time.Time, target, retry time.Duration) bool {
	if progress.CycleStarted > now.UnixNano() || progress.LastComplete > now.UnixNano() {
		return true
	}
	if progress.CycleStarted > 0 && progress.LastMissed > 0 && now.Before(time.Unix(0, progress.CycleStarted).Add(retry)) {
		return false
	}
	if progress.LastComplete == 0 {
		return true
	}
	return !now.Before(time.Unix(0, progress.LastComplete).Add(target))
}

func (a *Auditor) inspect(ctx context.Context, kind int, entry state.Entry) (mismatch, missed bool, retErr error) {
	if kind == state.AuditLocal {
		return a.inspectLocal(ctx, entry)
	}
	return a.inspectRemote(ctx, entry)
}

func (a *Auditor) inspectLocal(ctx context.Context, entry state.Entry) (mismatch, missed bool, retErr error) {
	releaseDescriptor, err := a.admission.Acquire(ctx, resource.Descriptor, 1)
	if err != nil {
		return false, false, fmt.Errorf("admit local scrub descriptor: %w", err)
	}
	file, err := a.local.OpenMirrorFile(entry.Path)
	if err != nil {
		releaseDescriptor()
		if errors.Is(err, fs.ErrNotExist) {
			return true, false, nil
		}
		return false, true, nil
	}
	defer func() {
		if err := file.Close(); err != nil {
			missed = true
		}
		releaseDescriptor()
	}()
	before, err := file.Stat()
	if err != nil || !before.Mode().IsRegular() || before.Size() < 0 {
		return false, true, nil
	}
	digest, size, err := hashReader(ctx, file, a.admission)
	if err != nil {
		if ctx.Err() != nil {
			return false, false, ctx.Err()
		}
		return false, true, nil
	}
	if ctx.Err() != nil {
		return false, false, ctx.Err()
	}
	after, err := file.Stat()
	if err != nil || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || size != before.Size() {
		return false, true, nil
	}
	return subtle.ConstantTimeCompare(digest, entry.Digest) != 1, false, nil
}

func (a *Auditor) inspectRemote(ctx context.Context, entry state.Entry) (bool, bool, error) {
	response, err := a.remote.OpenAudit(ctx, entry.Path)
	if err != nil {
		if ctx.Err() != nil {
			return false, false, ctx.Err()
		}
		return false, true, nil
	}
	if response == nil || response.Body == nil || response.StatusCode != 200 {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return false, true, nil
	}
	digest, size, readErr := hashReader(ctx, response.Body, a.admission)
	closeErr := response.Body.Close()
	if ctx.Err() != nil {
		return false, false, ctx.Err()
	}
	if readErr != nil || closeErr != nil || (response.ContentLength >= 0 && size != response.ContentLength) {
		return false, true, nil
	}
	if entry.RemoteSizeKnown && size != entry.RemoteSize {
		return true, true, nil
	}
	return subtle.ConstantTimeCompare(digest, entry.Digest) != 1, false, nil
}

func hashReader(ctx context.Context, reader io.Reader, admission *resource.Admission) ([]byte, int64, error) {
	hasher := sha256.New()
	buffer := make([]byte, bufferBytes)
	var size int64
	emptyReads := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, size, err
		}
		endWait := diagnostics.Waiting(ctx)
		n, readErr := reader.Read(buffer)
		endWait()
		if n < 0 || n > len(buffer) {
			return nil, size, fmt.Errorf("content reader returned invalid byte count %d", n)
		}
		if n > 0 {
			emptyReads = 0
			nextSize, err := addHashCount(size, int64(n))
			if err != nil {
				return nil, size, err
			}
			releaseWorker, err := admission.Acquire(ctx, resource.Worker, 1)
			if err != nil {
				return nil, size, fmt.Errorf("admit content-audit digest work: %w", err)
			}
			_, _ = hasher.Write(buffer[:n])
			releaseWorker()
			size = nextSize
			diagnostics.MarkProgress(ctx)
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return nil, size, readErr
		}
		if n == 0 {
			emptyReads++
			if emptyReads >= 100 {
				return nil, size, io.ErrNoProgress
			}
		}
	}
	return hasher.Sum(nil), size, nil
}

func addHashCount(size, amount int64) (int64, error) {
	if size < 0 {
		return 0, errors.New("content audit byte count is negative")
	}
	if amount < 0 || amount > int64(^uint64(0)>>1)-size {
		return size, errors.New("content audit byte count overflows int64")
	}
	return size + amount, nil
}

// GuardedLocalFiles opens only beneath the enrolled mirror through volume's
// no-follow, root-confined file API.
type volumeFileOpener interface {
	OpenFile(string, int, os.FileMode) (*volume.File, error)
}

type GuardedLocalFiles struct{ Guard volumeFileOpener }

func (files GuardedLocalFiles) OpenMirrorFile(path string) (LocalFile, error) {
	if files.Guard == nil || path == "" {
		return nil, errors.New("invalid guarded mirror audit path")
	}
	return files.Guard.OpenFile("mirror/"+path, unix.O_RDONLY, 0)
}
