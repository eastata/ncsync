//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ncsync/internal/controller"
	"ncsync/internal/publisher"
	"ncsync/internal/state"
)

type publisherRecoveryConcurrentOutcome struct {
	result commandResult
	err    error
}

type publisherRecoveryConcurrentServe struct {
	session  *publisherRecoverySession
	returned chan struct{}
	release  chan struct{}

	mu      sync.Mutex
	outcome publisherRecoveryConcurrentOutcome
}

func (s *publisherRecoveryConcurrentServe) serve(ctx context.Context) (commandResult, error) {
	result, err := s.session.serve(ctx)
	s.mu.Lock()
	s.outcome = publisherRecoveryConcurrentOutcome{result: result, err: err}
	s.mu.Unlock()
	close(s.returned)

	select {
	case <-s.release:
	case <-ctx.Done():
	}
	return result, err
}

func (s *publisherRecoveryConcurrentServe) close() error {
	return s.session.close()
}

func (s *publisherRecoveryConcurrentServe) actualOutcome() publisherRecoveryConcurrentOutcome {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.outcome
}

func TestPublisherRecoveryConcurrent(t *testing.T) {
	files := []publisherFixtureFile{
		{path: "a-first.bin", payload: []byte("first concurrent publication"), etag: `"first-concurrent-v1"`, modified: "Wed, 21 Oct 2015 07:28:00 GMT"},
		{path: "b-second.bin", payload: []byte("second body remains blocked"), etag: `"second-concurrent-v2"`, modified: "Thu, 22 Oct 2015 08:29:00 GMT"},
		{path: "c-third.bin", payload: []byte("third worker may reach GET"), etag: `"third-concurrent-v3"`, modified: "Fri, 23 Oct 2015 09:30:00 GMT"},
		{path: "d-queued.bin", payload: []byte("durable queued work stays untouched"), etag: `"queued-concurrent-v4"`, modified: "Sat, 24 Oct 2015 10:31:00 GMT"},
	}
	fixture := newPublisherRecoveryFixtureWithFiles(t, 3, files)
	due := time.Now().Add(-time.Second).UnixNano()

	conflicts := make(map[string][]byte, 3)
	conflictPaths := make(map[string]string, 3)
	for _, file := range files[:3] {
		conflict := []byte("test-owned unequal destination for " + file.path)
		if bytes.Equal(conflict, file.payload) {
			t.Fatalf("test conflict for %q unexpectedly equals its remote payload", file.path)
		}
		path := filepath.Join(fixture.root, "mirror", filepath.FromSlash(file.path))
		writePublisherConcurrentConflict(t, path, conflict)
		conflicts[file.path] = conflict
		conflictPaths[file.path] = path
	}

	ctx, cancel := context.WithCancel(context.Background())
	run := &publisherRecoveryRun{done: make(chan struct{})}
	opened := make(chan *publisherRecoverySession, 1)
	secondOpenBoundary := make(chan struct{}, 1)
	barrierReached := make(chan string, 16)
	bodyCanceled := make(chan string, 16)
	releaseFirstBody := make(chan struct{})
	var releaseFirstOnce sync.Once
	releaseFirst := func() { releaseFirstOnce.Do(func() { close(releaseFirstBody) }) }
	releaseServeChannel := make(chan struct{})
	var releaseServeOnce sync.Once
	releaseServe := func() {
		releaseServeOnce.Do(func() { close(releaseServeChannel) })
	}
	firstBodySelected := make(chan struct{})
	var selectedMu sync.Mutex
	selectedPath := ""
	var first *publisherRecoveryConcurrentServe
	openCalls := 0
	engineOpens := 0

	go func() {
		run.result, run.err = runContinuousSessions(ctx, func(openCtx context.Context) (continuousSession, error) {
			openCalls++
			if openCalls == 2 {
				outcome := first.actualOutcome()
				if !errors.Is(outcome.err, publisher.ErrBlocked) {
					return nil, fmt.Errorf("first production serve error at second-open boundary = %v; want publisher.ErrBlocked", outcome.err)
				}
				first.session.mu.Lock()
				closed, closeErr := first.session.closed, first.session.closeErr
				first.session.mu.Unlock()
				if !closed || closeErr != nil {
					return nil, fmt.Errorf("first checked close at second-open boundary: closed=%v err=%v", closed, closeErr)
				}
				fixture.addEvent("replacement-open-attempt")
				secondOpenBoundary <- struct{}{}
				<-openCtx.Done()
				return nil, openCtx.Err()
			}
			if openCalls != 1 {
				return nil, fmt.Errorf("unexpected production session open callback %d", openCalls)
			}

			actual, err := openEngine(openCtx, fixture.generation)
			if err != nil {
				return nil, fmt.Errorf("open production engine: %w", err)
			}
			engineOpens++
			plan := actual.admission.Plan()
			if plan.Workers != 3 || plan.Requests != 3 || plan.DataRequests != 2 ||
				plan.Sockets != 4 || plan.Descriptors < 32 {
				closeErr := actual.close()
				return nil, fmt.Errorf("effective production plan = %+v; want workers=3 requests=3 data_requests=2 sockets=4 descriptors>=32 (close: %v)",
					plan, closeErr)
			}
			if err := seedPublisherConcurrentWork(openCtx, actual.repository, files, due); err != nil {
				closeErr := actual.close()
				return nil, errors.Join(fmt.Errorf("seed stable observations and due content work: %w", err), closeErr)
			}

			session := &publisherRecoverySession{fixture: fixture, engine: actual}
			first = &publisherRecoveryConcurrentServe{
				session:  session,
				returned: make(chan struct{}),
				release:  releaseServeChannel,
			}
			fixture.setBarrier(func(barrierCtx context.Context, event string) {
				if !strings.HasPrefix(event, "payload-get:") {
					return
				}
				path := strings.TrimPrefix(event, "payload-get:")
				fixture.addEvent("body-barrier:" + path)
				select {
				case barrierReached <- path:
				case <-barrierCtx.Done():
					recordPublisherConcurrentCancellation(barrierCtx, path, bodyCanceled)
					return
				}
				select {
				case <-firstBodySelected:
				case <-barrierCtx.Done():
					recordPublisherConcurrentCancellation(barrierCtx, path, bodyCanceled)
					return
				}

				selectedMu.Lock()
				isFirst := path == selectedPath
				selectedMu.Unlock()
				if isFirst {
					select {
					case <-releaseFirstBody:
					case <-barrierCtx.Done():
						recordPublisherConcurrentCancellation(barrierCtx, path, bodyCanceled)
					}
					return
				}
				<-barrierCtx.Done()
				recordPublisherConcurrentCancellation(barrierCtx, path, bodyCanceled)
			})
			opened <- session
			return first, nil
		}, time.Second, controller.MaximumProbeInterval)
		close(run.done)
	}()

	joined := false
	t.Cleanup(func() {
		cancel()
		releaseFirst()
		releaseServe()
		if !joined {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
			defer cleanupCancel()
			_, runErr, completed := run.wait(cleanupCtx)
			if !completed {
				t.Error("concurrent production recovery owner did not join during cleanup")
			} else if runErr != nil {
				t.Errorf("concurrent production recovery owner returned during cleanup: %v", runErr)
			}
		}
	})

	var session *publisherRecoverySession
	select {
	case session = <-opened:
	case <-run.done:
		t.Fatalf("production owner ended before opening the first engine: result=%+v err=%v", run.result, run.err)
	case <-time.After(publisherFixtureWaitLimit):
		t.Fatal("timed out waiting for first production engine")
	}
	if session != first.session {
		t.Fatal("first engine session differs from wrapped production session")
	}

	firstPath, siblingPath := awaitPublisherConcurrentGETBarriers(t, fixture, barrierReached)
	if firstPath == siblingPath {
		t.Fatalf("two concurrent content GET barriers used the same path %q", firstPath)
	}
	if _, ok := conflicts[firstPath]; !ok {
		t.Fatalf("first released GET path %q has no prepared unequal conflict", firstPath)
	}
	if _, ok := conflicts[siblingPath]; !ok {
		t.Fatalf("blocked sibling GET path %q has no prepared unequal conflict", siblingPath)
	}
	selectedMu.Lock()
	selectedPath = firstPath
	close(firstBodySelected)
	selectedMu.Unlock()
	releaseFirst()

	select {
	case <-first.returned:
	case <-run.done:
		t.Fatalf("production owner ended before wrapped serve joined: result=%+v err=%v", run.result, run.err)
	case <-time.After(publisherFixtureWaitLimit):
		t.Fatal("timed out waiting for the real production engine serve to join")
	}
	outcome := first.actualOutcome()
	if !errors.Is(outcome.err, publisher.ErrBlocked) {
		t.Fatalf("real production engine serve error = %v; want publisher.ErrBlocked", outcome.err)
	}

	arrivals := publisherConcurrentGETArrivals(fixture.eventSnapshot())
	if len(arrivals) < 2 || len(arrivals) > len(files)-1 {
		t.Fatalf("actual content GET arrivals = %v; want two or three dispatched candidates", arrivals)
	}
	arrivalSet := make(map[string]struct{}, len(arrivals))
	for _, path := range arrivals {
		if _, ok := conflicts[path]; !ok {
			t.Fatalf("actual GET path %q has no test-owned unequal conflict", path)
		}
		arrivalSet[path] = struct{}{}
	}
	if _, ok := arrivalSet[firstPath]; !ok {
		t.Fatalf("released first GET path %q is absent from synchronized arrivals %v", firstPath, arrivals)
	}
	if _, ok := arrivalSet[siblingPath]; !ok {
		t.Fatalf("blocked sibling GET path %q is absent from synchronized arrivals %v", siblingPath, arrivals)
	}

	canceledPaths := make(map[string]struct{}, len(arrivals)-1)
	for _, path := range arrivals {
		if path != firstPath {
			canceledPaths[path] = struct{}{}
		}
	}
	waitPublisherConcurrentSignals(t, bodyCanceled, canceledPaths, "canceled blocked GET body")
	waitPublisherConcurrentSignals(t, fixture.getDone, arrivalSet, "completed admitted GET handler")

	for path, conflictPath := range conflictPaths {
		got, err := os.ReadFile(conflictPath)
		if err != nil || !bytes.Equal(got, conflicts[path]) {
			t.Fatalf("test-owned publication conflict %q changed: bytes=%q err=%v", path, got, err)
		}
	}
	if err := assertNoPublisherRecoveryIntents(context.Background(), session); err != nil {
		t.Fatalf("pre-intent publication conflict created a durable intent: %v", err)
	}

	repositoryCtx, repositoryCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
	defer repositoryCancel()
	filesByPath := make(map[string]publisherFixtureFile, len(files))
	for _, file := range files {
		filesByPath[file.path] = file
	}
	for _, path := range arrivals {
		work, found, checkpoint, hasCheckpoint, err := inspectPublisherConcurrentWork(
			repositoryCtx, session, path,
		)
		if err != nil {
			t.Fatalf("inspect active work %q while old repository remains open: %v", path, err)
		}
		if !found || work.Path != path || work.State != state.WorkContent {
			t.Fatalf("active work %q = %+v found=%v; want retained content work", path, work, found)
		}
		if path == firstPath && !hasCheckpoint {
			t.Fatalf("released failing path %q has no complete checkpoint", path)
		}
		if !hasCheckpoint {
			continue
		}
		file := filesByPath[path]
		if checkpoint.Path != path || checkpoint.ArtifactRef == "" || checkpoint.Validator != file.etag {
			t.Fatalf("active path %q checkpoint = %+v; want matching path, artifact reference, and validator %q",
				path, checkpoint, file.etag)
		}
		ownsArtifact, err := session.engine.repository.HasCheckpointArtifact(repositoryCtx, checkpoint.ArtifactRef)
		if err != nil || !ownsArtifact {
			t.Fatalf("active path %q checkpoint artifact reference %q ownership = %v, err=%v; want owned",
				path, checkpoint.ArtifactRef, ownsArtifact, err)
		}
		if checkpoint.Offset < 0 || checkpoint.Offset > int64(len(file.payload)) {
			t.Fatalf("active path %q checkpoint offset = %d; want within [0,%d]",
				path, checkpoint.Offset, len(file.payload))
		}
		if checkpoint.Offset > 0 {
			wantDigest := sha256.Sum256(file.payload[:checkpoint.Offset])
			if !bytes.Equal(checkpoint.Digest, wantDigest[:]) {
				t.Fatalf("active path %q checkpoint digest = %x; want SHA-256 of first %d bytes %x",
					path, checkpoint.Digest, checkpoint.Offset, wantDigest)
			}
		}
		if path == firstPath {
			wantDigest := sha256.Sum256(file.payload)
			if checkpoint.Offset != int64(len(file.payload)) || !bytes.Equal(checkpoint.Digest, wantDigest[:]) {
				t.Fatalf("released failing path %q checkpoint = offset %d digest %x; want complete offset %d digest %x",
					path, checkpoint.Offset, checkpoint.Digest, len(file.payload), wantDigest)
			}
		}
	}

	queuedPath := files[len(files)-1].path
	wantQueued := state.Work{
		Path: queuedPath, Kind: int(state.EntryFile), State: state.WorkContent,
		DueNS: due, Priority: 0,
	}
	queued, found, checkpoint, hasCheckpoint, err := inspectPublisherConcurrentWork(repositoryCtx, session, queuedPath)
	if err != nil {
		t.Fatalf("inspect queued durable work while old repository remains open: %v", err)
	}
	if !found || queued != wantQueued {
		t.Fatalf("queued work after recovery signal = %+v found=%v; want unchanged %+v", queued, found, wantQueued)
	}
	if fixture.payloadGETCount(queuedPath) != 0 {
		t.Fatalf("queued work path %q received %d content GETs; want zero", queuedPath, fixture.payloadGETCount(queuedPath))
	}
	if hasCheckpoint {
		t.Fatalf("queued work path %q has checkpoint %+v; want no dispatched transfer state", queuedPath, checkpoint)
	}

	// The wrapped serve has already joined. Releasing it lets the runtime perform
	// the checked close before its second open callback; that callback then waits
	// for intentional cancellation without constructing a replacement engine.
	releaseServe()
	select {
	case <-secondOpenBoundary:
	case <-run.done:
		t.Fatalf("production owner ended before second open boundary: result=%+v err=%v", run.result, run.err)
	case <-time.After(publisherFixtureWaitLimit):
		t.Fatal("timed out waiting for the second open callback")
	}
	if firstCloseErr := first.session.actualCloseError(); firstCloseErr != nil {
		t.Fatalf("checked close of joined old production engine: %v", firstCloseErr)
	}
	first.session.mu.Lock()
	firstClosed := first.session.closed
	first.session.mu.Unlock()
	if !firstClosed {
		t.Fatal("old production engine was not checked-closed before second open callback")
	}
	cancel()
	waitCtx, waitCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
	_, runErr, completed := run.wait(waitCtx)
	waitCancel()
	if !completed {
		t.Fatal("production recovery owner did not stop after intentional cancellation")
	}
	joined = true
	if runErr != nil || run.result.ExitCode != 130 {
		t.Fatalf("intentional stop result=%+v err=%v", run.result, runErr)
	}
	if openCalls != 2 || engineOpens != 1 {
		t.Fatalf("open callbacks=%d engine opens=%d; want one initial engine and a blocked second callback only", openCalls, engineOpens)
	}
	events := fixture.eventSnapshot()
	if serveIndex, closeIndex := eventIndex(events, "serve-joined"), eventIndex(events, "engine-closed"); serveIndex < 0 || closeIndex <= serveIndex {
		t.Fatalf("production serve/close events = %v; want real serve joined before checked close", events)
	}
	if closeIndex, openIndex := eventIndex(events, "engine-closed"), eventIndex(events, "replacement-open-attempt"); closeIndex < 0 || openIndex <= closeIndex {
		t.Fatalf("old checked-close/second-open events = %v; want close before second open callback", events)
	}
}

func writePublisherConcurrentConflict(t *testing.T, path string, content []byte) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatalf("create test-owned publication conflict %q: %v", path, err)
	}
	n, writeErr := file.Write(content)
	if writeErr == nil && n != len(content) {
		writeErr = fmt.Errorf("short write: wrote %d/%d bytes", n, len(content))
	}
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		t.Fatalf("durably create test-owned publication conflict %q: %v", path, err)
	}
}

func seedPublisherConcurrentWork(
	ctx context.Context,
	repository *state.Repository,
	files []publisherFixtureFile,
	due int64,
) error {
	now := time.Now().UnixNano()
	scan, err := repository.StartScan(ctx, "", now)
	if err != nil {
		return fmt.Errorf("start stable root scan: %w", err)
	}
	defer repository.ReleaseScan(scan)
	observations := []state.ScanObservation{{
		ScanID: scan.ID,
		Entry: state.Entry{
			Path: "", Kind: state.EntryDirectory, RemoteID: "concurrent-root",
			Validator: `"concurrent-root-v1"`, ObservedUnixNano: now,
		},
	}}
	for _, file := range files {
		observations = append(observations, state.ScanObservation{
			ScanID: scan.ID,
			Entry: state.Entry{
				Path: file.path, Kind: state.EntryFile, RemoteID: "id-" + file.path,
				Validator: file.etag, RemoteSize: int64(len(file.payload)), RemoteSizeKnown: true,
				ObservedUnixNano: now,
			},
		})
	}
	if err := repository.PutScanObservations(ctx, observations); err != nil {
		return fmt.Errorf("put stable root and file observations: %w", err)
	}
	if err := repository.CommitDirectoryScan(ctx, scan.ID, now, now); err != nil {
		return fmt.Errorf("commit stable root and file observations: %w", err)
	}

	work := make([]state.Work, 0, len(files)+1)
	for _, file := range files {
		work = append(work, state.Work{
			Path: file.path, Kind: int(state.EntryFile), State: state.WorkContent, DueNS: due,
		})
	}
	work = append(work, state.Work{
		Path: "", Kind: int(state.EntryDirectory), State: state.WorkDirectoryScan,
		DueNS: time.Now().Add(time.Hour).UnixNano(),
	})
	if err := repository.PutWorks(ctx, work); err != nil {
		return fmt.Errorf("put ordered durable content work and future root scan: %w", err)
	}
	return nil
}

func recordPublisherConcurrentCancellation(ctx context.Context, path string, canceled chan<- string) {
	if ctx.Err() == nil {
		return
	}
	select {
	case canceled <- path:
	default:
	}
}

func awaitPublisherConcurrentGETBarriers(
	t *testing.T,
	fixture *publisherRecoveryFixture,
	barrierReached <-chan string,
) (string, string) {
	t.Helper()
	timer := time.NewTimer(publisherFixtureWaitLimit)
	defer timer.Stop()
	reached := make(map[string]struct{}, 4)
	for {
		arrivals := publisherConcurrentGETArrivals(fixture.eventSnapshot())
		if len(arrivals) >= 2 {
			first, second := arrivals[0], arrivals[1]
			_, firstReady := reached[first]
			_, secondReady := reached[second]
			if firstReady && secondReady {
				return first, second
			}
		}
		select {
		case path := <-barrierReached:
			reached[path] = struct{}{}
		case <-timer.C:
			t.Fatalf("timed out waiting for two actual GETs at post-header barriers; events=%v",
				fixture.eventSnapshot())
		}
	}
}

func publisherConcurrentGETArrivals(events []string) []string {
	var paths []string
	for _, event := range events {
		if strings.HasPrefix(event, "payload-get:") {
			paths = append(paths, strings.TrimPrefix(event, "payload-get:"))
		}
	}
	return paths
}

func waitPublisherConcurrentSignals(
	t *testing.T,
	signals <-chan string,
	expected map[string]struct{},
	name string,
) {
	t.Helper()
	if len(expected) == 0 {
		return
	}
	timer := time.NewTimer(publisherFixtureWaitLimit)
	defer timer.Stop()
	remaining := make(map[string]struct{}, len(expected))
	for path := range expected {
		remaining[path] = struct{}{}
	}
	for len(remaining) != 0 {
		select {
		case path := <-signals:
			if _, ok := remaining[path]; !ok {
				t.Fatalf("unexpected or duplicate %s signal for %q; remaining=%v", name, path, remaining)
			}
			delete(remaining, path)
		case <-timer.C:
			t.Fatalf("timed out waiting for %s paths %v", name, remaining)
		}
	}
}

func inspectPublisherConcurrentWork(
	ctx context.Context,
	session *publisherRecoverySession,
	path string,
) (state.Work, bool, state.Checkpoint, bool, error) {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.closed {
		return state.Work{}, false, state.Checkpoint{}, false, errors.New("inspect work after production engine close")
	}
	work, found, err := session.engine.repository.GetWork(ctx, path)
	if err != nil {
		return work, found, state.Checkpoint{}, false, err
	}
	checkpoint, hasCheckpoint, err := session.engine.repository.GetCheckpoint(ctx, path)
	return work, found, checkpoint, hasCheckpoint, err
}
