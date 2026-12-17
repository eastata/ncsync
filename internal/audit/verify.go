package audit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/diagnostics"
	"ncsync/internal/resource"
	"ncsync/internal/state"
)

// maxRemembered bounds the paths kept for targeted retries, per audit kind.
const maxRemembered = 256

// finding is the outcome of reading one file.
type finding struct {
	mismatch bool   // the bytes differ from the recorded digest
	missed   bool   // the bytes could not be verified
	gone     bool   // the local file does not exist
	reason   string // operator-facing cause; empty when the file verified
}

func (f finding) failed() bool { return f.mismatch || f.missed }

// check verifies one owned file. A failure counts, and queues a repair, only
// when the mirror changing underneath the audit does not explain it.
func (a *Auditor) check(ctx context.Context, kind int, entry state.Entry, nowNS int64) (failed, repair bool, retErr error) {
	found := finding{missed: true, reason: "entry is encrypted or has no recorded digest"}
	if !entry.Encrypted && len(entry.Digest) == sha256.Size {
		releaseMemory, err := a.admission.Acquire(ctx, resource.Memory, bufferBytes)
		if err != nil {
			return false, false, fmt.Errorf("admit content audit buffer: %w", err)
		}
		found, err = a.inspect(ctx, kind, entry)
		releaseMemory()
		if err != nil {
			return false, false, err
		}
		if err := ctx.Err(); err != nil {
			return false, false, err
		}
	}
	if !found.failed() {
		return false, false, nil
	}
	superseded, err := a.superseded(ctx, kind, entry, found)
	if err != nil {
		return false, false, err
	}
	if superseded != "" {
		a.report(ctx, kind, "skipped", entry.Path, superseded)
		return false, false, nil
	}
	if found.mismatch {
		if err := a.repository.QueueAuditRepair(ctx, entry.Path, nowNS); err != nil {
			return false, false, fmt.Errorf("queue normal validated repair for %q: %w", entry.Path, err)
		}
	}
	a.report(ctx, kind, "could not verify", entry.Path, found.reason)
	return true, found.mismatch, nil
}

// superseded explains why a failed check says nothing about integrity: the file
// was changed or removed after the audit read its index entry. New content is
// verified by the validated download that delivers it. An empty result means
// the failure stands, including when the server cannot confirm a change.
func (a *Auditor) superseded(ctx context.Context, kind int, checked state.Entry, found finding) (string, error) {
	current, exists, err := a.repository.GetEntry(ctx, checked.Path)
	if err != nil {
		return "", fmt.Errorf("re-read audited entry: %w", err)
	}
	if !exists || !current.Owned || current.Kind != state.EntryFile {
		return "removed from the mirror index", nil
	}
	if !bytes.Equal(current.Digest, checked.Digest) || (kind == state.AuditRemote && current.Validator != checked.Validator) {
		return "updated while being checked", nil
	}
	_, deleting, err := a.repository.GetAbsenceCandidate(ctx, checked.Path)
	if err != nil {
		return "", fmt.Errorf("read pending removal of audited entry: %w", err)
	}
	if kind == state.AuditLocal {
		// Server changes do not touch local bytes: only a removal explains this.
		if deleting && found.gone {
			return "removal in progress", nil
		}
		return "", nil
	}
	if deleting {
		return "deleted on the server, removal pending", nil
	}

	var seen *dav.Entry
	err = a.remote.ListTo(ctx, checked.Path, 0, func(entry dav.Entry) error {
		seen = &entry
		return nil
	})
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	var status *dav.StatusError
	if errors.As(err, &status) && status.Code == http.StatusNotFound {
		// If the sync root is also unavailable, this is a broken server or
		// route rather than a deletion, and nothing has been confirmed.
		if a.remote.ListTo(ctx, "", 0, func(dav.Entry) error { return nil }) != nil {
			return "", ctx.Err()
		}
		return "no longer on the server", nil
	}
	if err != nil || seen == nil {
		return "", nil
	}
	validator := seen.HTTPETag
	if validator == "" {
		validator = seen.ETag
	}
	if seen.IsDir || validator != current.Validator {
		return "changed on the server", nil
	}
	repairing, err := a.repository.HasAuditRepair(ctx, checked.Path)
	if err != nil {
		return "", fmt.Errorf("read pending repair of audited entry: %w", err)
	}
	if repairing {
		return "", nil
	}
	work, pending, err := a.repository.GetWork(ctx, checked.Path)
	if err != nil {
		return "", fmt.Errorf("read pending work of audited entry: %w", err)
	}
	if pending && work.Kind == state.WorkContent {
		return "download pending", nil
	}
	return "", nil
}

// report logs at info level: the logger collapses repeated warnings, which
// would hide every path after the first.
func (a *Auditor) report(ctx context.Context, kind int, verdict, path, reason string) {
	name := "local scrub"
	if kind == state.AuditRemote {
		name = "remote byte audit"
	}
	a.logger.LogAttrs(ctx, slog.LevelInfo, fmt.Sprintf("%s %s %q: %s", name, verdict, path, reason),
		slog.String("component", "worker"))
}

// passDue decides whether to read the whole mirror again. While every unverified
// item of the last pass is remembered, only those are retried until the target
// age expires.
func (a *Auditor) passDue(kind int, progress state.AuditProgress, now time.Time) bool {
	skewed := progress.CycleStarted > now.UnixNano() || progress.LastComplete > now.UnixNano()
	if !skewed && a.remembersAll(kind, progress.LastMissed) && now.Before(time.Unix(0, progress.CycleStarted).Add(a.targetAge)) {
		return false
	}
	return auditDue(progress, now, a.targetAge, a.retryDelay)
}

// retryUnverified reads again only what the last finished pass could not verify.
func (a *Auditor) retryUnverified(ctx context.Context, kind int, progress state.AuditProgress, now time.Time) (BatchResult, error) {
	result := BatchResult{Kind: kind}
	if !a.remembersAll(kind, progress.LastMissed) {
		return result, nil
	}
	remaining := progress.LastMissed
	for _, path := range a.dueRetries(kind, now) {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		entry, exists, err := a.repository.GetEntry(ctx, path)
		if err != nil {
			return result, fmt.Errorf("read unverified audit entry: %w", err)
		}
		var failed, repair bool
		if exists && entry.Owned && entry.Kind == state.EntryFile {
			failed, repair, err = a.check(ctx, kind, entry, now.UnixNano())
			if err != nil {
				return result, err
			}
		}
		if failed {
			a.remember(kind, path)
			result.Missed++
		} else {
			remaining--
			if err := a.repository.ResolveAuditMisses(ctx, kind, progress.CycleStarted, remaining); err != nil {
				return result, fmt.Errorf("commit verified audit retry: %w", err)
			}
			a.forget(kind, path)
		}
		if repair {
			result.RepairsQueued++
		}
		result.Examined++
		if a.monitor != nil {
			diagnostics.MarkProgress(ctx)
		}
	}
	return result, nil
}

// The remembered paths live only in memory. Durable state holds their count, so
// after a restart or an overflow the counts differ and the whole pass repeats.
func (a *Auditor) remember(kind int, path string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, known := a.unverified[kind][path]; known || len(a.unverified[kind]) < maxRemembered {
		a.unverified[kind][path] = a.now().Add(a.retryDelay)
	}
}

func (a *Auditor) forget(kind int, path string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.unverified[kind], path)
}

func (a *Auditor) forgetAll(kind int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	clear(a.unverified[kind])
}

func (a *Auditor) remembersAll(kind int, count int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return count > 0 && int64(len(a.unverified[kind])) == count
}

func (a *Auditor) dueRetries(kind int, now time.Time) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var due []string
	for path, notBefore := range a.unverified[kind] {
		if !now.Before(notBefore) {
			due = append(due, path)
		}
	}
	slices.Sort(due)
	return due[:min(len(due), a.batchSize)]
}
