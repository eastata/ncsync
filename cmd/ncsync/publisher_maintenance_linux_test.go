//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ncsync/internal/controller"
	"ncsync/internal/publisher"
	"ncsync/internal/state"
)

func TestPublisherMaintenanceRecovery(t *testing.T) {
	fixture := newPublisherRecoveryFixture(t, 1)
	conflictPath := filepath.Join(fixture.root, "mirror", filepath.FromSlash(publisherFixturePath))
	writePublisherMaintenanceConflict(t, conflictPath)

	original, err := openEngine(context.Background(), fixture.generation)
	if err != nil {
		t.Fatalf("open production engine for real maintenance recovery: %v", err)
	}
	if err := latchPublisherMaintenanceRecovery(original); !errors.Is(err, publisher.ErrBlocked) {
		closeErr := original.close()
		t.Fatalf("real publisher directory operation error = %v; want ErrBlocked (close: %v)", err, closeErr)
	}

	// Keep the real reclaimer and its guarded storage, while making compaction
	// fail immediately if the recovery gate is not honored.
	tripwire := &engine{reclaimer: original.reclaimer, monitor: original.monitor}
	_, maintenanceErr := tripwire.runMaintenanceBatch(context.Background())
	if !errors.Is(maintenanceErr, publisher.ErrBlocked) || !isServeStorageFailure(maintenanceErr) {
		closeErr := original.close()
		t.Fatalf("real maintenance batch error = %v; want publisher recovery (close: %v)", maintenanceErr, closeErr)
	}
	if original.repository == nil {
		closeErr := original.close()
		t.Fatalf("compaction tripwire changed the original engine repository (close: %v)", closeErr)
	}
	if err := original.close(); err != nil {
		t.Fatalf("checked close of blocked maintenance engine: %v", err)
	}

	healthy, err := openEngine(context.Background(), fixture.generation)
	if err != nil {
		t.Fatalf("open fresh same-root production engine for healthy maintenance control: %v", err)
	}
	_, err = healthy.runMaintenanceBatch(context.Background())
	canceledCtx, cancelHealthy := context.WithCancel(context.Background())
	cancelHealthy()
	var recoverySignaled bool
	healthy.runMaintenanceLoop(canceledCtx, func(error) {
		recoverySignaled = true
	})
	if recoverySignaled {
		closeErr := healthy.close()
		t.Fatalf("cancellation-only maintenance signaled storage recovery (close: %v)", closeErr)
	}
	closeErr := healthy.close()
	if err != nil || closeErr != nil {
		t.Fatalf("healthy real maintenance batch error=%v checked close=%v", err, closeErr)
	}

	ctx, cancel := context.WithCancel(context.Background())
	run := &publisherRecoveryRun{done: make(chan struct{})}
	firstOpened := make(chan *publisherMaintenanceSession, 1)
	replacementBoundary := make(chan struct{}, 1)
	var first *publisherMaintenanceSession
	var openCalls int
	var releaseOnce sync.Once
	releaseServe := make(chan struct{})
	propfindStarted := make(chan struct{}, 1)
	propfindCanceled := make(chan struct{}, 1)
	fixture.setBarrier(func(barrierCtx context.Context, event string) {
		if event != "propfind:/remote.php/dav/files/fixture/" {
			return
		}
		select {
		case propfindStarted <- struct{}{}:
		default:
		}
		<-barrierCtx.Done()
		select {
		case propfindCanceled <- struct{}{}:
		default:
		}
	})

	go func() {
		run.result, run.err = runContinuousSessions(ctx, func(openCtx context.Context) (continuousSession, error) {
			openCalls++
			switch openCalls {
			case 1:
				actual, err := openEngine(openCtx, fixture.generation)
				if err != nil {
					return nil, fmt.Errorf("open production serve engine: %w", err)
				}
				if err := latchPublisherMaintenanceRecovery(actual); !errors.Is(err, publisher.ErrBlocked) {
					return nil, errors.Join(fmt.Errorf("latch real publisher recovery: %w", err), actual.close())
				}
				first = &publisherMaintenanceSession{
					fixture: fixture, engine: actual, release: releaseServe,
					serveReturned: make(chan error, 1),
				}
				firstOpened <- first
				return first, nil
			case 2:
				fixture.addEvent("replacement-open-call")
				first.mu.Lock()
				closed, firstCloseErr := first.closed, first.closeErr
				first.mu.Unlock()
				if !closed || firstCloseErr != nil {
					return nil, fmt.Errorf("replacement open before successful checked close: closed=%v err=%v", closed, firstCloseErr)
				}
				replacementBoundary <- struct{}{}
				<-openCtx.Done()
				return nil, openCtx.Err()
			default:
				return nil, fmt.Errorf("unexpected production engine open %d", openCalls)
			}
		}, time.Second, controller.MaximumProbeInterval)
		close(run.done)
	}()

	t.Cleanup(func() {
		cancel()
		releaseOnce.Do(func() { close(releaseServe) })
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
		defer cleanupCancel()
		_, runErr, completed := run.wait(cleanupCtx)
		if !completed {
			t.Error("maintenance recovery serve/session did not join during cleanup")
		} else if runErr != nil {
			t.Errorf("maintenance recovery run returned during cleanup: %v", runErr)
		}
	})

	var session *publisherMaintenanceSession
	select {
	case session = <-firstOpened:
	case <-run.done:
		t.Fatalf("serve ended before opening production engine: result=%+v err=%v", run.result, run.err)
	case <-time.After(publisherFixtureWaitLimit):
		t.Fatal("timed out waiting for production serve engine")
	}
	var serveErr error
	select {
	case serveErr = <-session.serveReturned:
	case <-run.done:
		t.Fatalf("serve session ended before captured callback result: result=%+v err=%v", run.result, run.err)
	case <-time.After(publisherFixtureWaitLimit):
		t.Fatal("timed out waiting for production engine.serve callback")
	}
	if !errors.Is(serveErr, publisher.ErrBlocked) {
		t.Fatalf("actual production serve callback error = %v; want publisher.ErrBlocked", serveErr)
	}
	select {
	case <-session.engine.listener.Done():
	case <-time.After(publisherFixtureWaitLimit):
		t.Fatal("push listener remained active after recovery callback returned")
	}
	snapshot := session.engine.status.Snapshot()
	if snapshot.Readiness != "unavailable" || snapshot.Progress != "waiting" || snapshot.RetryReason != "storage" {
		t.Fatalf("status after maintenance recovery callback = readiness:%q progress:%q reason:%q; want unavailable/waiting/storage",
			snapshot.Readiness, snapshot.Progress, snapshot.RetryReason)
	}
	select {
	case <-propfindStarted:
		select {
		case <-propfindCanceled:
		case <-time.After(publisherFixtureWaitLimit):
			t.Fatal("admitted PROPFIND was not canceled with the recovery session")
		}
	default:
		// The initial reconciliation request is allowed not to be admitted.
	}

	releaseOnce.Do(func() { close(releaseServe) })
	select {
	case <-replacementBoundary:
	case <-run.done:
		t.Fatalf("continuous sessions ended before replacement-open boundary: result=%+v err=%v", run.result, run.err)
	case <-time.After(publisherFixtureWaitLimit):
		t.Fatal("timed out waiting for the production replacement-open boundary")
	}
	session.mu.Lock()
	closed, closeErr := session.closed, session.closeErr
	session.mu.Unlock()
	if !closed || closeErr != nil {
		t.Fatalf("first production engine close at replacement boundary: closed=%v err=%v", closed, closeErr)
	}
	cancel()
	waitCtx, waitCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
	result, runErr, completed := run.wait(waitCtx)
	waitCancel()
	if !completed {
		t.Fatal("continuous sessions did not return after intentional cancellation before replacement engine open")
	}
	if runErr != nil || result.ExitCode != 130 {
		t.Fatalf("intentional cancellation before replacement engine open result=%+v err=%v", result, runErr)
	}
	if got := eventIndex(fixture.eventSnapshot(), "serve-joined"); got < 0 {
		t.Fatal("production serve/session workers were not joined before engine close")
	}
	events := fixture.eventSnapshot()
	if closeIndex, openIndex := eventIndex(events, "engine-closed"), eventIndex(events, "replacement-open-call"); closeIndex < 0 || openIndex <= closeIndex {
		t.Fatalf("maintenance recovery lifecycle events = %v; want checked close before replacement-open callback", events)
	}
}

func writePublisherMaintenanceConflict(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create publisher conflict parent: %v", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatalf("create test-owned unowned publication conflict: %v", err)
	}
	data := []byte("test-owned unowned-destination conflict")
	n, writeErr := file.Write(data)
	if writeErr == nil && n != len(data) {
		writeErr = fmt.Errorf("short write: wrote %d/%d bytes", n, len(data))
	}
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		t.Fatalf("durably create test-owned unowned publication conflict: %v", err)
	}
}

func latchPublisherMaintenanceRecovery(instance *engine) error {
	return instance.publisher.EnsureDirectory(context.Background(), state.Entry{
		Path: publisherFixturePath, Kind: state.EntryDirectory, Owned: true,
	})
}

type publisherMaintenanceSession struct {
	fixture       *publisherRecoveryFixture
	engine        *engine
	release       <-chan struct{}
	serveReturned chan error

	mu       sync.Mutex
	closed   bool
	closeErr error
}

func (s *publisherMaintenanceSession) serve(ctx context.Context) (commandResult, error) {
	result, err := s.engine.serve(ctx)
	s.fixture.addEvent("serve-joined")
	s.serveReturned <- err
	select {
	case <-s.release:
	case <-ctx.Done():
	}
	return result, err
}

func (s *publisherMaintenanceSession) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.closeErr
	}
	s.closed = true
	s.closeErr = s.engine.close()
	s.fixture.addEvent("engine-closed")
	return s.closeErr
}
