//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/controller"
	"ncsync/internal/publisher"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestPublisherReplayRetryProduction(t *testing.T) {
	fixture := newPublisherRecoveryFixture(t, 1)
	payload := append([]byte(nil), publisherFixturePayload...)
	digest := sha256.Sum256(payload)
	modified, err := http.ParseTime(publisherFixtureModified)
	if err != nil {
		t.Fatalf("parse fixture modification time: %v", err)
	}
	entry := state.Entry{
		Path: publisherFixturePath, Kind: state.EntryFile, Validator: publisherFixtureETag,
		RemoteSize: int64(len(payload)), RemoteSizeKnown: true, Digest: digest[:],
		ModifiedUnixNano: modified.UnixNano(), ObservedUnixNano: time.Now().UnixNano(),
	}

	guard, err := volume.Open(fixture.generation)
	if err != nil {
		t.Fatalf("open volume to prepare replay intent: %v", err)
	}
	repo, err := state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		if closeErr := guard.Close(); closeErr != nil {
			t.Errorf("close guard after repository creation failure: %v", closeErr)
		}
		t.Fatalf("create repository to prepare replay intent: %v", err)
	}
	t.Cleanup(func() {
		if repo != nil {
			if err := repo.Close(); err != nil {
				t.Errorf("cleanup prepared replay repository: %v", err)
			}
		}
		if guard != nil {
			if err := guard.Close(); err != nil {
				t.Errorf("cleanup prepared replay guard: %v", err)
			}
		}
	})
	plan, err := resource.Derive(fixture.generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatalf("derive staging resources: %v", err)
	}
	stager, err := staging.NewManager(guard, repo, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatalf("create staging manager for prepared replay intent: %v", err)
	}
	intent := seedPreparedPublication(t, guard, repo, stager, entry, payload)
	checkpoint, found, err := repo.GetCheckpoint(context.Background(), publisherFixturePath)
	if err != nil || !found {
		t.Fatalf("read prepared publication checkpoint: checkpoint=%+v found=%v err=%v", checkpoint, found, err)
	}
	if checkpoint.SourceIdentity == "" || checkpoint.Path != publisherFixturePath ||
		checkpoint.Validator != publisherFixtureETag || checkpoint.Offset != int64(len(payload)) ||
		checkpoint.ArtifactRef == "" || !bytes.Equal(checkpoint.Digest, digest[:]) {
		t.Fatalf("prepared checkpoint does not retain payload ownership: %+v", checkpoint)
	}
	staged, err := readGuardedPublisherFile(guard, checkpoint.ArtifactRef, int64(len(payload))+1)
	if err != nil || !bytes.Equal(staged, payload) {
		t.Fatalf("read complete prepared staged bytes: bytes=%q err=%v", staged, err)
	}

	conflictPath := filepath.Join(fixture.root, "mirror", filepath.FromSlash(publisherFixturePath))
	conflictBytes := []byte("test-owned unowned-destination replay conflict")
	conflictInfo, err := createPublisherReplayConflict(guard, conflictPath, conflictBytes)
	if err != nil {
		t.Fatalf("create test-owned replay conflict: %v", err)
	}
	if bytes.Equal(conflictBytes, payload) {
		t.Fatal("test-owned replay conflict must differ from the prepared payload")
	}
	closeSeedErr := errors.Join(repo.Close(), guard.Close())
	if closeSeedErr != nil {
		t.Fatalf("checked close of prepared-intent repository and guard: %v", closeSeedErr)
	}
	repo, guard = nil, nil

	ctx, cancel := context.WithCancel(context.Background())
	run := &publisherRecoveryRun{done: make(chan struct{})}
	failedOpenObserved := make(chan struct{}, 2)
	replacementOpened := make(chan *publisherRecoverySession, 1)
	var opens int
	go func() {
		run.result, run.err = runContinuousSessions(ctx, func(openCtx context.Context) (continuousSession, error) {
			opens++
			switch opens {
			case 1, 2:
				actual, openErr := openEngine(openCtx, fixture.generation)
				if actual != nil {
					return nil, errors.Join(fmt.Errorf("failed replay open %d unexpectedly returned an engine", opens), actual.close())
				}
				if openErr == nil || !errors.Is(openErr, publisher.ErrBlocked) ||
					!strings.Contains(openErr.Error(), "unowned or unexpected destination blocks prepared file installation") ||
					errors.Is(openErr, errFailedEngineOpenClose) {
					return nil, fmt.Errorf("failed replay open %d error=%v; want blocked unowned-install conflict without failed-open close error", opens, openErr)
				}
				if err := inspectFailedPublisherReplay(fixture, intent, checkpoint, payload, digest, conflictPath, conflictBytes, conflictInfo); err != nil {
					return nil, fmt.Errorf("inspect durable state after failed replay open %d: %w", opens, err)
				}
				if got := fixture.payloadGETCount(publisherFixturePath); got != 0 {
					return nil, fmt.Errorf("payload GET count after failed replay open %d = %d, want zero", opens, got)
				}
				failedOpenObserved <- struct{}{}
				return nil, openErr
			case 3:
				if err := inspectFailedPublisherReplay(fixture, intent, checkpoint, payload, digest, conflictPath, conflictBytes, conflictInfo); err != nil {
					return nil, fmt.Errorf("inspect prepared intent at third open boundary: %w", err)
				}
				if err := removeOwnedPublisherReplayConflict(fixture.generation, conflictPath, conflictBytes, conflictInfo); err != nil {
					return nil, fmt.Errorf("remove only the owned replay conflict after failed opens: %w", err)
				}
				actual, openErr := openEngine(openCtx, fixture.generation)
				if openErr != nil {
					return nil, fmt.Errorf("open production engine after removing owned replay conflict: %w", openErr)
				}
				failOpenedEngine := func(cause error) (continuousSession, error) {
					return nil, errors.Join(cause, actual.close())
				}
				if got := fixture.payloadGETCount(publisherFixturePath); got != 0 {
					return failOpenedEngine(fmt.Errorf("payload GET count after successful startup replay = %d, want zero", got))
				}
				if err := assertPublisherReplayConverged(openCtx, actual, payload, digest, entry); err != nil {
					return failOpenedEngine(fmt.Errorf("verify successful startup replay: %w", err))
				}
				if err := actual.reconciler.Run(openCtx); err != nil {
					return failOpenedEngine(fmt.Errorf("run actual replacement reconciler before serving: %w", err))
				}
				if work, found, err := actual.repository.GetWork(openCtx, publisherFixturePath); err != nil || found {
					return failOpenedEngine(fmt.Errorf("replacement reconciliation target work = %+v found=%v err=%v; want resolved", work, found, err))
				}
				if got := fixture.payloadGETCount(publisherFixturePath); got != 0 {
					return failOpenedEngine(fmt.Errorf("payload GET count after unchanged replacement reconciliation = %d, want zero", got))
				}
				probe, probeErr := volume.Open(fixture.generation)
				if probeErr == nil {
					probeErr = errors.Join(errors.New("volume.Open succeeded while replacement engine owned the writer lock"), probe.Close())
				} else if !errors.Is(probeErr, volume.ErrLocked) {
					probeErr = fmt.Errorf("volume.Open while replacement owns lock = %w, want ErrLocked", probeErr)
				} else {
					probeErr = nil
				}
				if probeErr != nil {
					return failOpenedEngine(probeErr)
				}
				session := &publisherRecoverySession{fixture: fixture, engine: actual}
				replacementOpened <- session
				return session, nil
			default:
				return nil, fmt.Errorf("unexpected production engine open %d", opens)
			}
		}, time.Second, controller.MaximumProbeInterval)
		close(run.done)
	}()

	joined := false
	t.Cleanup(func() {
		cancel()
		if joined {
			return
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
		defer cleanupCancel()
		_, runErr, completed := run.wait(cleanupCtx)
		if !completed {
			t.Error("continuous replay retry owner did not join during cleanup")
		} else if runErr != nil {
			t.Errorf("continuous replay retry owner returned during cleanup: %v", runErr)
		}
	})

	for failed := 1; failed <= 2; failed++ {
		select {
		case <-failedOpenObserved:
		case <-run.done:
			t.Fatalf("continuous owner ended before failed replay %d was inspected: result=%+v err=%v", failed, run.result, run.err)
		case <-time.After(publisherFixtureWaitLimit):
			t.Fatalf("timed out waiting for failed replay %d inspection", failed)
		}
		if got := fixture.payloadGETCount(publisherFixturePath); got != 0 {
			t.Fatalf("payload GET count after failed replay %d = %d, want zero", failed, got)
		}
	}

	var replacement *publisherRecoverySession
	select {
	case replacement = <-replacementOpened:
	case <-run.done:
		t.Fatalf("continuous owner ended before successful replacement open: result=%+v err=%v", run.result, run.err)
	case <-time.After(publisherFixtureWaitLimit):
		t.Fatal("timed out waiting for successful replacement open")
	}
	cancel()
	waitCtx, waitCancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
	result, runErr, completed := run.wait(waitCtx)
	waitCancel()
	if !completed {
		t.Fatal("continuous replay retry owner did not return after intentional cancellation")
	}
	joined = true
	if runErr != nil || result.ExitCode != 130 {
		t.Fatalf("intentional cancellation result=%+v err=%v; want exit 130", result, runErr)
	}
	if closeErr := replacement.actualCloseError(); closeErr != nil {
		t.Fatalf("checked close of replacement engine: %v", closeErr)
	}
	replacement.mu.Lock()
	closed := replacement.closed
	replacement.mu.Unlock()
	if !closed {
		t.Fatal("replacement engine was not checked-closed after cancellation")
	}
}

func createPublisherReplayConflict(guard *volume.Guard, path string, data []byte) (os.FileInfo, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	n, writeErr := file.Write(data)
	if writeErr == nil && n != len(data) {
		writeErr = fmt.Errorf("short write: wrote %d/%d bytes", n, len(data))
	}
	info, statErr := file.Stat()
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, statErr, syncErr, closeErr); err != nil {
		return nil, err
	}
	if err := guard.SyncDirectory("mirror"); err != nil {
		return nil, err
	}
	return info, nil
}

func inspectFailedPublisherReplay(
	fixture *publisherRecoveryFixture,
	wantIntent state.Intent,
	wantCheckpoint state.Checkpoint,
	payload []byte,
	digest [sha256.Size]byte,
	conflictPath string,
	conflictBytes []byte,
	conflictInfo os.FileInfo,
) error {
	guard, err := volume.Open(fixture.generation)
	if err != nil {
		return fmt.Errorf("reacquire same-root writer guard after failed open: %w", err)
	}
	repo, err := state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		return errors.Join(fmt.Errorf("reopen repository after failed open: %w", err), guard.Close())
	}

	ctx := context.Background()
	var inspectErr error
	var intents []state.Intent
	for _, status := range []int{1, 2} {
		page, pageErr := repo.IntentsPage(ctx, status, state.IntentCursor{}, 2)
		if pageErr != nil {
			inspectErr = errors.Join(inspectErr, fmt.Errorf("read intent state %d: %w", status, pageErr))
			continue
		}
		intents = append(intents, page...)
	}
	if inspectErr == nil {
		if len(intents) != 1 {
			inspectErr = fmt.Errorf("unfinished publication intents = %d, want exactly one", len(intents))
		} else {
			got := intents[0]
			if (got.State != 1 && got.State != 2) || got.ID != wantIntent.ID ||
				got.Version != wantIntent.Version || got.Kind != wantIntent.Kind ||
				got.Path != wantIntent.Path || got.OldIdentity != wantIntent.OldIdentity ||
				!bytes.Equal(got.OldDigest, wantIntent.OldDigest) ||
				got.NewIdentity != wantIntent.NewIdentity ||
				!bytes.Equal(got.NewDigest, wantIntent.NewDigest) ||
				got.CreatedUnixNS != wantIntent.CreatedUnixNS {
				inspectErr = fmt.Errorf("unfinished replay intent changed: got=%+v want=%+v (state may be 1 or 2)", got, wantIntent)
			}
		}
	}
	checkpoint, found, checkpointErr := repo.GetCheckpoint(ctx, publisherFixturePath)
	if checkpointErr != nil {
		inspectErr = errors.Join(inspectErr, fmt.Errorf("read retained checkpoint: %w", checkpointErr))
	} else if !found || checkpoint.Path != wantCheckpoint.Path ||
		checkpoint.SourceIdentity != wantCheckpoint.SourceIdentity ||
		checkpoint.Validator != wantCheckpoint.Validator ||
		checkpoint.Offset != wantCheckpoint.Offset ||
		!bytes.Equal(checkpoint.Digest, wantCheckpoint.Digest) ||
		checkpoint.ArtifactRef != wantCheckpoint.ArtifactRef {
		inspectErr = errors.Join(inspectErr, fmt.Errorf("retained checkpoint changed: got=%+v found=%v want=%+v",
			checkpoint, found, wantCheckpoint))
	}
	staged, stageErr := readGuardedPublisherFile(guard, wantCheckpoint.ArtifactRef, int64(len(payload))+1)
	if stageErr != nil || !bytes.Equal(staged, payload) || !bytes.Equal(digest[:], wantCheckpoint.Digest) {
		inspectErr = errors.Join(inspectErr, fmt.Errorf("retained staged bytes=%q err=%v; want exact prepared payload", staged, stageErr))
	}
	conflict, conflictErr := readGuardedPublisherFile(guard,
		"mirror/"+filepath.ToSlash(filepath.Base(conflictPath)), int64(len(conflictBytes))+1)
	if conflictErr != nil || !bytes.Equal(conflict, conflictBytes) {
		inspectErr = errors.Join(inspectErr, fmt.Errorf("test-owned conflict bytes=%q err=%v; want unchanged conflict", conflict, conflictErr))
	}
	currentInfo, statErr := os.Lstat(conflictPath)
	if statErr != nil || !os.SameFile(conflictInfo, currentInfo) {
		inspectErr = errors.Join(inspectErr, fmt.Errorf("test-owned conflict inode changed: stat=%v same=%v", statErr,
			statErr == nil && os.SameFile(conflictInfo, currentInfo)))
	}
	closeErr := errors.Join(repo.Close(), guard.Close())
	return errors.Join(inspectErr, closeErr)
}

func removeOwnedPublisherReplayConflict(
	generation config.Generation,
	conflictPath string,
	conflictBytes []byte,
	conflictInfo os.FileInfo,
) error {
	guard, err := volume.Open(generation)
	if err != nil {
		return fmt.Errorf("reacquire same-root guard before removing conflict: %w", err)
	}
	file, openErr := guard.OpenFile("mirror/"+publisherFixturePath, os.O_RDONLY, 0)
	if openErr != nil {
		return errors.Join(openErr, guard.Close())
	}
	currentInfo, statErr := file.Stat()
	content, readErr := io.ReadAll(io.LimitReader(file, int64(len(conflictBytes))+1))
	closeErr := file.Close()
	if err := errors.Join(statErr, readErr, closeErr); err != nil {
		return errors.Join(fmt.Errorf("inspect test-owned replay conflict before removal: %w", err), guard.Close())
	}
	if currentInfo.Size() > int64(len(conflictBytes)) || !os.SameFile(conflictInfo, currentInfo) ||
		!bytes.Equal(content, conflictBytes) {
		return errors.Join(fmt.Errorf("refusing to remove conflict not matching test-owned inode/content: %q", content), guard.Close())
	}
	removeErr := guard.Remove("mirror/" + publisherFixturePath)
	if removeErr == nil {
		removeErr = guard.SyncDirectory("mirror")
	}
	return errors.Join(removeErr, guard.Close())
}

func readGuardedPublisherFile(guard *volume.Guard, path string, limit int64) ([]byte, error) {
	file, err := guard.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, limit))
	closeErr := file.Close()
	if len(data) >= int(limit) && readErr == nil {
		readErr = errors.New("guarded file exceeds inspection limit")
	}
	return data, errors.Join(readErr, closeErr)
}

func assertPublisherReplayConverged(
	ctx context.Context,
	actual *engine,
	payload []byte,
	digest [sha256.Size]byte,
	wantEntry state.Entry,
) error {
	content, err := readGuardedPublisherFile(actual.guard, "mirror/"+publisherFixturePath, int64(len(payload))+1)
	if err != nil {
		return fmt.Errorf("read installed mirror payload: %w", err)
	}
	if !bytes.Equal(content, payload) || sha256.Sum256(content) != digest {
		return fmt.Errorf("installed mirror payload=%q digest=%x; want %q digest=%x", content, sha256.Sum256(content), payload, digest)
	}
	entry, found, err := actual.repository.GetEntry(ctx, publisherFixturePath)
	if err != nil {
		return fmt.Errorf("read replayed owned entry: %w", err)
	}
	if !found || !entry.Owned || entry.Path != wantEntry.Path || entry.Kind != state.EntryFile ||
		entry.RemoteID != "" || entry.Validator != wantEntry.Validator ||
		entry.RemoteSize != wantEntry.RemoteSize || !entry.RemoteSizeKnown ||
		entry.ModifiedUnixNano != wantEntry.ModifiedUnixNano ||
		entry.ObservedUnixNano != wantEntry.ObservedUnixNano ||
		!bytes.Equal(entry.Digest, digest[:]) {
		return fmt.Errorf("replayed owned entry=%+v found=%v; want fixture observation with owned payload digest", entry, found)
	}
	checkpoint, found, err := actual.repository.GetCheckpoint(ctx, publisherFixturePath)
	if err != nil || found {
		return fmt.Errorf("checkpoint after replay=%+v found=%v err=%v; want absent", checkpoint, found, err)
	}
	for _, status := range []int{1, 2, 3} {
		intents, err := actual.repository.IntentsPage(ctx, status, state.IntentCursor{}, 2)
		if err != nil || len(intents) != 0 {
			return fmt.Errorf("intent state %d after replay=%+v err=%v; want none", status, intents, err)
		}
	}
	work, found, err := actual.repository.GetWork(ctx, publisherFixturePath)
	if err != nil || found {
		return fmt.Errorf("target work after replay=%+v found=%v err=%v; want absent", work, found, err)
	}
	return nil
}
