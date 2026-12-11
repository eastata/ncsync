//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ncsync/internal/controller"
	"ncsync/internal/publisher"
	"ncsync/internal/state"
)

type publisherRecoveryServeCapture struct {
	session     *publisherRecoverySession
	serveResult chan<- error
}

func (s *publisherRecoveryServeCapture) serve(ctx context.Context) (commandResult, error) {
	result, err := s.session.serve(ctx)
	s.serveResult <- err
	return result, err
}

func (s *publisherRecoveryServeCapture) close() error {
	return s.session.close()
}

func TestPublisherRecoveryProduction(t *testing.T) {
	fixture := newPublisherRecoveryFixture(t, 1)
	conflictPath := filepath.Join(fixture.root, "mirror", filepath.FromSlash(publisherFixturePath))
	conflictBytes := []byte("test-owned unowned-destination conflict")
	conflict, err := os.OpenFile(conflictPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatalf("create test-owned publication conflict: %v", err)
	}
	n, writeErr := conflict.Write(conflictBytes)
	if writeErr == nil && n != len(conflictBytes) {
		writeErr = fmt.Errorf("short write: wrote %d/%d bytes", n, len(conflictBytes))
	}
	conflictInfo, statErr := conflict.Stat()
	syncErr := conflict.Sync()
	closeErr := conflict.Close()
	if err := errors.Join(writeErr, statErr, syncErr, closeErr); err != nil {
		t.Fatalf("durably create test-owned publication conflict: %v", err)
	}
	if bytes.Equal(conflictBytes, publisherFixturePayload) {
		t.Fatal("publication conflict must differ from the remote payload")
	}

	ctx, cancel := context.WithCancel(context.Background())
	run := &publisherRecoveryRun{done: make(chan struct{})}
	opened := make(chan *publisherRecoverySession, 2)
	conflictRemoved := make(chan struct{})
	replacementOpenBoundary := make(chan struct{}, 1)
	firstServeResult := make(chan error, 1)
	var first *publisherRecoverySession
	var opens int
	go func() {
		run.result, run.err = runContinuousSessions(ctx, func(openCtx context.Context) (continuousSession, error) {
			opens++
			openNumber := opens
			if openNumber == 2 {
				// Keep the production retry cooldown intact; do not open the
				// replacement until the test has observed the old checked close
				// and removed only its own conflicting file.
				replacementOpenBoundary <- struct{}{}
				select {
				case <-conflictRemoved:
				case <-openCtx.Done():
					return nil, openCtx.Err()
				}
				fixture.addEvent("replacement-open-call")
				first.mu.Lock()
				closed := first.closed
				firstCloseErr := first.closeErr
				first.mu.Unlock()
				if !closed || firstCloseErr != nil {
					return nil, fmt.Errorf("replacement open before successful first checked close: closed=%v err=%v",
						closed, firstCloseErr)
				}
				if _, err := os.Lstat(conflictPath); !os.IsNotExist(err) {
					return nil, fmt.Errorf("replacement open while publication conflict remains: %v", err)
				}
			} else if openNumber != 1 {
				return nil, fmt.Errorf("unexpected production session open %d", openNumber)
			} else {
				fixture.addEvent("first-open-call")
			}

			actual, err := openEngine(openCtx, fixture.generation)
			if err != nil {
				return nil, fmt.Errorf("open production engine session %d: %w", openNumber, err)
			}
			plan := actual.admission.Plan()
			if plan.Workers != 1 || plan.Requests != 1 || plan.DataRequests != 1 ||
				plan.Sockets != 2 || plan.Descriptors < 32 {
				closeErr := actual.close()
				return nil, fmt.Errorf("effective workers=1 plan = %+v; want workers=1 requests=1 data_requests=1 sockets=2 descriptors>=32 (close: %v)",
					plan, closeErr)
			}
			failOpenedEngine := func(cause error) (continuousSession, error) {
				return nil, errors.Join(cause, actual.close())
			}

			session := &publisherRecoverySession{fixture: fixture, engine: actual}
			if openNumber == 1 {
				first = session
				fixture.addEvent("first-engine-opened")
			} else {
				fixture.addEvent("replacement-engine-opened")
				if got := fixture.payloadGETCount(publisherFixturePath); got != 1 {
					return failOpenedEngine(fmt.Errorf("payload GET count at replacement open = %d, want exactly the first session's one GET", got))
				}
				if err := assertNoPublisherRecoveryIntents(openCtx, session); err != nil {
					return failOpenedEngine(fmt.Errorf("pre-intent conflict left publication intents: %w", err))
				}
				work, found, err := actual.repository.GetWork(openCtx, publisherFixturePath)
				if err != nil {
					return failOpenedEngine(fmt.Errorf("read retained durable work before test acceleration: %w", err))
				}
				if !found || work.State != state.WorkContent {
					return failOpenedEngine(fmt.Errorf("retained work = %+v found=%v; want pending content work", work, found))
				}
				// Test-only scheduling acceleration: replace the retained row's
				// retry deadline with due-now work so this regression tests
				// publication recovery without waiting for production backoff.
				if err := actual.repository.PutWork(openCtx, state.Work{
					Path: publisherFixturePath, Kind: int(state.EntryFile),
					State: state.WorkContent, DueNS: time.Now().UnixNano(),
				}); err != nil {
					return failOpenedEngine(fmt.Errorf("accelerate retained content work for this test only: %w", err))
				}
			}
			opened <- session
			if openNumber == 1 {
				return &publisherRecoveryServeCapture{
					session: session, serveResult: firstServeResult,
				}, nil
			}
			return session, nil
		}, time.Second, controller.MaximumProbeInterval)
		close(run.done)
	}()

	joined := false
	t.Cleanup(func() {
		cancel()
		if !joined {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
			defer cleanupCancel()
			_, runErr, completed := run.wait(cleanupCtx)
			if !completed {
				t.Error("production recovery sessions did not join during cleanup")
			} else if runErr != nil {
				t.Errorf("production recovery run returned during cleanup: %v", runErr)
			}
		}
	})

	firstSession := waitForPublisherRecoverySession(t, opened, run, "first production session")
	if firstSession != first {
		t.Fatal("first opened session does not match the production owner")
	}
	awaitPublisherFixtureSignal(t, fixture.getNotify, publisherFixturePath, "first session payload GET")
	awaitPublisherFixtureSignal(t, fixture.getDone, publisherFixturePath, "first session payload handler completion")
	if got := fixture.payloadGETCount(publisherFixturePath); got != 1 {
		t.Fatalf("blocked session payload GET count = %d, want exactly one initial GET and no repeat", got)
	}
	if got, err := os.ReadFile(conflictPath); err != nil || !bytes.Equal(got, conflictBytes) {
		t.Fatalf("test-owned conflict changed before old session close: bytes=%q err=%v", got, err)
	}

	waitForPublisherRecoveryEvent(t, fixture, "engine-closed")
	if err := firstSession.actualCloseError(); err != nil {
		t.Fatalf("checked close of blocked production session: %v", err)
	}
	firstSession.mu.Lock()
	firstClosed := firstSession.closed
	firstSession.mu.Unlock()
	if !firstClosed {
		t.Fatal("blocked production session was not checked-closed before replacement")
	}
	awaitPublisherFixtureSignal(t, replacementOpenBoundary, struct{}{}, "replacement-open boundary")
	firstServeErr, captured := <-firstServeResult
	if !captured || !errors.Is(firstServeErr, publisher.ErrBlocked) {
		t.Fatalf("first production serve error = %v (captured=%v); want publisher.ErrBlocked at replacement-open boundary",
			firstServeErr, captured)
	}
	if got, err := os.ReadFile(conflictPath); err != nil || !bytes.Equal(got, conflictBytes) {
		t.Fatalf("test-owned conflict changed while the old owner was blocked: bytes=%q err=%v", got, err)
	}
	currentInfo, err := os.Lstat(conflictPath)
	if err != nil {
		t.Fatalf("stat test-owned conflict after old owner close: %v", err)
	}
	if !os.SameFile(conflictInfo, currentInfo) {
		t.Fatal("publication conflict path no longer names the test-owned file; refusing to remove it")
	}
	if err := os.Remove(conflictPath); err != nil {
		t.Fatalf("remove test-owned publication conflict after old owner close: %v", err)
	}
	close(conflictRemoved)

	replacement := waitForPublisherRecoverySession(t, opened, run, "replacement production session")
	work, found, content, err := waitForPublisherFixtureCompletion(t, replacement, publisherFixturePath)
	if err != nil || found {
		t.Fatalf("replacement durable work = %+v found=%v err=%v", work, found, err)
	}
	if !bytes.Equal(content, publisherFixturePayload) {
		t.Fatalf("durable mirror bytes = %q; want %q", content, publisherFixturePayload)
	}
	if got := fixture.payloadGETCount(publisherFixturePath); got < 1 || got > 2 {
		t.Fatalf("payload GETs across sessions = %d; want one initial GET and at most one pre-intent redownload after reopen", got)
	}
	if got := fixture.payloadGETCount(publisherFixturePath) - 1; got > 1 {
		t.Fatalf("replacement session payload GET count = %d, want at most one", got)
	}
	if err := assertNoPublisherRecoveryIntents(context.Background(), replacement); err != nil {
		t.Fatalf("resolved publication retained an intent: %v", err)
	}
	if work, found, err := replacement.engine.repository.GetWork(context.Background(), publisherFixturePath); err != nil || found {
		t.Fatalf("durable work after successful publication = %+v found=%v err=%v", work, found, err)
	}

	cancel()
	waitCtx, waitCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
	_, runErr, completed := run.wait(waitCtx)
	waitCancel()
	if !completed {
		t.Fatal("production recovery sessions did not return after intentional cancellation")
	}
	joined = true
	if runErr != nil || run.result.ExitCode != 130 {
		t.Fatalf("intentional cancellation result=%+v err=%v", run.result, runErr)
	}
	if closeErr := replacement.actualCloseError(); closeErr != nil {
		t.Fatalf("checked close of replacement production session: %v", closeErr)
	}
	replacement.mu.Lock()
	replacementClosed := replacement.closed
	replacement.mu.Unlock()
	if !replacementClosed {
		t.Fatal("replacement production session was not checked-closed after cancellation")
	}

	events := fixture.eventSnapshot()
	if closeIndex, openIndex := eventIndex(events, "engine-closed"), eventIndex(events, "replacement-open-call"); closeIndex < 0 || openIndex <= closeIndex {
		t.Fatalf("production recovery event order = %v; want checked old close before replacement open", events)
	}
	if serveIndex, closeIndex := eventIndex(events, "serve-joined"), eventIndex(events, "engine-closed"); serveIndex < 0 || closeIndex <= serveIndex {
		t.Fatalf("first serve/close lifecycle events = %v; want serve joined before checked close", events)
	}
}

func waitForPublisherRecoverySession(
	t *testing.T,
	opened <-chan *publisherRecoverySession,
	run *publisherRecoveryRun,
	name string,
) *publisherRecoverySession {
	t.Helper()
	timer := time.NewTimer(publisherFixtureWaitLimit)
	defer timer.Stop()
	select {
	case session := <-opened:
		return session
	case <-run.done:
		t.Fatalf("production recovery run ended before %s: result=%+v err=%v", name, run.result, run.err)
	case <-timer.C:
		t.Fatalf("timed out waiting for %s", name)
	}
	return nil
}

func waitForPublisherRecoveryEvent(t *testing.T, fixture *publisherRecoveryFixture, event string) {
	t.Helper()
	timer := time.NewTimer(publisherFixtureWaitLimit)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer timer.Stop()
	defer ticker.Stop()
	for {
		if eventIndex(fixture.eventSnapshot(), event) >= 0 {
			return
		}
		select {
		case <-timer.C:
			t.Fatalf("timed out waiting for production recovery event %q; events=%v", event, fixture.eventSnapshot())
		case <-ticker.C:
		}
	}
}

func assertNoPublisherRecoveryIntents(ctx context.Context, session *publisherRecoverySession) error {
	for intentState := 1; intentState <= 3; intentState++ {
		intents, err := session.engine.repository.IntentsPage(ctx, intentState, state.IntentCursor{}, 1)
		if err != nil {
			return err
		}
		if len(intents) != 0 {
			return fmt.Errorf("intent state %d contains %+v", intentState, intents[0])
		}
	}
	return nil
}
