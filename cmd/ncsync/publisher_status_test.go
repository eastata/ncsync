package main

import (
	"context"
	"errors"
	"sync"
	"syscall"
	"testing"
	"time"
)

type publisherFenceRecorder struct {
	entered chan struct{}
	release chan struct{}
}

func (r *publisherFenceRecorder) RecordReconciliationSuccess(context.Context, int64) (bool, error) {
	close(r.entered)
	<-r.release
	return true, nil
}

func TestPublisherRecoveryStatusFence(t *testing.T) {
	const historicalSuccess = int64(1_700_000_000_000_000_000)
	candidate := statusSnapshot{
		Readiness: "ready", Progress: "idle", RetryReason: "none",
		ReconciliationCoverage: "current", ContentAuditCoverage: "current",
		ReconciliationSuccessNS:    historicalSuccess + reconciliationNanosPerSecond,
		ReconciliationSuccessKnown: true,
	}
	assertUnavailable := func(stage string, status *runtimeStatusStore) {
		t.Helper()
		got := status.Snapshot()
		if got.Readiness != "unavailable" || got.Progress != "waiting" ||
			got.RetryReason != "storage" || got.BlockedReason != actionableBlockedReason("storage") ||
			got.ReconciliationCoverage != "incomplete" || got.ContentAuditCoverage != "incomplete" ||
			got.ReconciliationSuccessKnown || got.ReconciliationSuccessNS != 0 ||
			got.SyncUnconfirmedSeconds != nil {
			t.Fatalf("%s: recovery invalidation did not fence status: %+v", stage, got)
		}
	}
	assertUnavailableConcurrently := func(stage string, status *runtimeStatusStore) {
		t.Helper()
		const readers = 8
		results := make(chan statusSnapshot, readers)
		var workers sync.WaitGroup
		workers.Add(readers)
		for i := 0; i < readers; i++ {
			go func() {
				defer workers.Done()
				results <- status.Snapshot()
			}()
		}
		workers.Wait()
		close(results)
		for got := range results {
			if got.Readiness != "unavailable" || got.Progress != "waiting" ||
				got.ReconciliationCoverage != "incomplete" || got.ContentAuditCoverage != "incomplete" ||
				got.ReconciliationSuccessKnown || got.ReconciliationSuccessNS != 0 ||
				got.SyncUnconfirmedSeconds != nil {
				t.Fatalf("%s: concurrent snapshot escaped recovery fence: %+v", stage, got)
			}
		}
	}
	await := func(label string, ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for %s", label)
		}
	}

	// A durable read can finish after invalidation; its ready candidate must not
	// resurrect this session's status.
	status := &runtimeStatusStore{snapshot: statusSnapshot{
		Readiness: "ready", Progress: "idle", RetryReason: "none",
		ReconciliationCoverage: "current", ContentAuditCoverage: "current",
		ReconciliationSuccessNS: historicalSuccess, ReconciliationSuccessKnown: true,
	}}
	instance := &engine{status: status}
	queryFinished, releaseReplace := make(chan struct{}), make(chan struct{})
	refreshDone := make(chan error, 1)
	go func() {
		refreshDone <- instance.refreshRuntimeStatus(context.Background(), "idle", "ready", "none",
			func(context.Context, string, string, string) (statusSnapshot, error) {
				close(queryFinished)
				<-releaseReplace
				return candidate, nil
			})
	}()
	await("delayed status query", queryFinished)
	instance.invalidateStorageReadiness()
	assertUnavailable("immediately after engine invalidation", status)
	assertUnavailableConcurrently("while delayed Replace is held", status)
	close(releaseReplace)
	if err := <-refreshDone; err != nil {
		t.Fatalf("delayed reliable refresh returned %v", err)
	}
	assertUnavailable("after delayed Replace", status)
	assertUnavailableConcurrently("after delayed Replace", status)

	// Invalidation racing a durable recorder completion remains terminal even
	// after the recorder finishes and the post-pass callback is held.
	recordingStatus := &runtimeStatusStore{snapshot: candidate}
	instance.status = recordingStatus
	recorder := &publisherFenceRecorder{entered: make(chan struct{}), release: make(chan struct{})}
	postPassQueryFinished, releasePostPassReplace := make(chan struct{}), make(chan struct{})
	postPassRefreshDone := make(chan error, 1)
	recordingCtx, cancelRecording := context.WithCancel(context.Background())
	passDone := make(chan error, 1)
	go func() {
		passDone <- runServeReconciliationPass(recordingCtx,
			func(context.Context) error { return nil },
			serveReconciliationSuccessRecorder{recorder: recorder, status: recordingStatus},
			func() time.Time { return time.Unix(1_700_000_002, 0) },
			func(ctx context.Context, progress, readiness, reason string) {
				if progress == "idle" {
					postPassRefreshDone <- instance.refreshRuntimeStatus(ctx, progress, readiness, reason,
						func(context.Context, string, string, string) (statusSnapshot, error) {
							close(postPassQueryFinished)
							<-releasePostPassReplace
							return candidate, nil
						})
				}
			})
	}()
	await("recorder begin", recorder.entered)
	instance.invalidateStorageReadiness()
	assertUnavailable("while recorder completion is held", recordingStatus)
	cancelRecording()
	close(recorder.release)
	await("post-pass status query", postPassQueryFinished)
	assertUnavailable("while post-pass Replace is held", recordingStatus)
	assertUnavailableConcurrently("during delayed post-pass Replace", recordingStatus)
	close(releasePostPassReplace)
	if err := <-postPassRefreshDone; err != nil {
		t.Fatalf("post-pass ready refresh returned %v", err)
	}
	assertUnavailable("after delayed post-pass Replace", recordingStatus)
	if err := <-passDone; err != nil {
		t.Fatalf("successful recorder pass returned %v", err)
	}
	assertUnavailable("after recorder finish", recordingStatus)

	// A storage-recovery pass with no maintenance callback must latch before
	// its own cancellation-insensitive post-pass status publication.
	recoveryStatus := &runtimeStatusStore{snapshot: candidate}
	instance.status = recoveryStatus
	passEntered, releasePass := make(chan struct{}), make(chan struct{})
	recoveryPostPassQueryFinished, releaseRecoveryPostPassReplace := make(chan struct{}), make(chan struct{})
	recoveryPostPassRefreshDone := make(chan error, 1)
	recoveryCtx, cancelRecovery := context.WithCancel(context.Background())
	recoveryDone := make(chan error, 1)
	go func() {
		recoveryDone <- runServeReconciliationPass(recoveryCtx,
			func(context.Context) error {
				close(passEntered)
				<-releasePass
				return storageRecoveryError(syscall.EIO)
			},
			serveReconciliationSuccessRecorder{recorder: &fixedServeRecorder{recorded: true}, status: recoveryStatus},
			time.Now,
			func(ctx context.Context, progress, readiness, reason string) {
				if progress == "idle" {
					recoveryPostPassRefreshDone <- instance.refreshRuntimeStatus(ctx, progress, readiness, reason,
						func(context.Context, string, string, string) (statusSnapshot, error) {
							close(recoveryPostPassQueryFinished)
							<-releaseRecoveryPostPassReplace
							return candidate, nil
						})
				}
			})
	}()
	await("recovery pass start", passEntered)
	cancelRecovery()
	close(releasePass)
	await("recovery post-pass status query", recoveryPostPassQueryFinished)
	assertUnavailable("while recovery post-pass Replace is held", recoveryStatus)
	assertUnavailableConcurrently("during delayed recovery post-pass Replace", recoveryStatus)
	close(releaseRecoveryPostPassReplace)
	if err := <-recoveryPostPassRefreshDone; err != nil {
		t.Fatalf("recovery post-pass ready refresh returned %v", err)
	}
	assertUnavailable("after delayed recovery post-pass Replace", recoveryStatus)
	if err := <-recoveryDone; !errors.Is(err, errStorageSessionRecovery) || !errors.Is(err, syscall.EIO) {
		t.Fatalf("recovery pass returned %v, want storage recovery preserving EIO", err)
	}
	assertUnavailable("after recovery pass", recoveryStatus)

	// The fence belongs to a storage session, while a transient read error
	// remains replaceable and a fresh store accepts reliable evidence.
	freshStatus := &runtimeStatusStore{}
	freshStatus.Replace(candidate)
	if got := freshStatus.Snapshot(); got.Readiness != "ready" ||
		!got.ReconciliationSuccessKnown || got.ReconciliationSuccessNS != candidate.ReconciliationSuccessNS {
		t.Fatalf("fresh store rejected reliable evidence: %+v", got)
	}
	assertUnavailable("old store remains fenced", status)
	instance.status = freshStatus
	readErr := errors.New("transient status read failure")
	if err := instance.refreshRuntimeStatus(context.Background(), "idle", "ready", "none",
		func(context.Context, string, string, string) (statusSnapshot, error) {
			return statusSnapshot{}, readErr
		}); !errors.Is(err, readErr) {
		t.Fatalf("transient refresh returned %v, want original read error", err)
	}
	if got := freshStatus.Snapshot(); got.Readiness != "unavailable" {
		t.Fatalf("transient read error did not mark status unavailable: %+v", got)
	}
	if err := instance.refreshRuntimeStatus(context.Background(), "idle", "ready", "none",
		func(context.Context, string, string, string) (statusSnapshot, error) {
			return candidate, nil
		}); err != nil {
		t.Fatalf("reliable same-store refresh returned %v", err)
	}
	if got := freshStatus.Snapshot(); got.Readiness != "ready" ||
		!got.ReconciliationSuccessKnown || got.ReconciliationSuccessNS != candidate.ReconciliationSuccessNS {
		t.Fatalf("reliable same-store refresh did not recover: %+v", got)
	}
}
