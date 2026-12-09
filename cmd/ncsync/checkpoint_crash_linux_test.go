//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/dav"
	"ncsync/internal/publisher"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/transfer"
	"ncsync/internal/volume"
)

const checkpointCrashETag = `"checkpoint-crash-v1"`

const (
	checkpointCrashChildEnv     = "NCSYNC_CHECKPOINT_CRASH_CHILD"
	checkpointCrashConfigEnv    = "NCSYNC_CHECKPOINT_CRASH_CONFIG"
	checkpointCrashSourceEnv    = "NCSYNC_CHECKPOINT_CRASH_SOURCE"
	checkpointCrashSignalEnv    = "NCSYNC_CHECKPOINT_CRASH_SIGNAL"
	checkpointCrashKnownEnv     = "NCSYNC_CHECKPOINT_CRASH_KNOWN"
	checkpointCrashETagEnv      = "NCSYNC_CHECKPOINT_CRASH_ETAG"
	checkpointCrashValidatorEnv = "NCSYNC_CHECKPOINT_CRASH_VALIDATOR"
	checkpointCrashSizeEnv      = "NCSYNC_CHECKPOINT_CRASH_SIZE"
	checkpointCrashStopAtEnv    = "NCSYNC_CHECKPOINT_CRASH_STOP_AT"
	checkpointCrashStopModeEnv  = "NCSYNC_CHECKPOINT_CRASH_STOP_MODE"
	checkpointCrashTailEnv      = "NCSYNC_CHECKPOINT_CRASH_TAIL"
)

type checkpointCrashCase struct {
	name                    string
	originalSizeKnown       bool
	responseContentLength   bool
	responseETag            string
	originalValidator       string
	stopAt                  int64
	tailBytes               int64
	stopBeforePublish       bool
	expectedRestartedOffset int64
}

func TestCheckpointCrashFixture(t *testing.T) {
	if os.Getenv(checkpointCrashChildEnv) == "1" {
		runCheckpointCrashChild(t)
		return
	}
	for _, c := range []checkpointCrashCase{
		{
			name:              "unknown-size-with-response-length-crash-reopen",
			originalSizeKnown: false, responseContentLength: true,
			responseETag: checkpointCrashETag, originalValidator: checkpointCrashETag,
			stopAt: 8 << 20,
		},
		{
			name:              "known-strong-matching-response-crash-reopen",
			originalSizeKnown: true, responseContentLength: true,
			responseETag: checkpointCrashETag, originalValidator: checkpointCrashETag,
			stopAt: 8 << 20, expectedRestartedOffset: 8 << 20,
		},
	} {
		t.Run(c.name, func(t *testing.T) { runCheckpointCrashCase(t, c) })
	}
}

func TestCheckpointCrashReopen(t *testing.T) {
	const size = int64(10<<20 + 257)
	for _, c := range []checkpointCrashCase{
		{
			name:              "unknown-size-without-response-length-discards-tail-checkpoint",
			originalSizeKnown: false, responseContentLength: false,
			responseETag: checkpointCrashETag, originalValidator: checkpointCrashETag,
			stopAt: 8 << 20, tailBytes: 256 << 10,
			expectedRestartedOffset: 0,
		},
		{
			name:              "known-size-missing-response-etag-discards-checkpoint",
			originalSizeKnown: true, responseContentLength: true,
			originalValidator: checkpointCrashETag, stopAt: 8 << 20,
			expectedRestartedOffset: 0,
		},
		{
			name:              "known-strong-matching-response-resumes-verified-prefix",
			originalSizeKnown: true, responseContentLength: true,
			responseETag: checkpointCrashETag, originalValidator: checkpointCrashETag, stopAt: 8 << 20,
			expectedRestartedOffset: 8 << 20,
		},
		{
			name:              "ineligible-complete-checkpoint-crash-before-publish",
			originalSizeKnown: false, responseContentLength: false,
			responseETag: checkpointCrashETag, originalValidator: checkpointCrashETag,
			stopBeforePublish:       true,
			expectedRestartedOffset: 0,
		},
		{
			name:              "legacy-marker-adversary-compatibility",
			originalSizeKnown: true, responseContentLength: true,
			responseETag: checkpointCrashETag, originalValidator: checkpointCrashETag,
		},
		{
			name:              "eligible-zero-offset-compatibility",
			originalSizeKnown: true, responseContentLength: true,
			responseETag: checkpointCrashETag, originalValidator: checkpointCrashETag,
		},
		{
			name:              "eligible-complete-offset-compatibility",
			originalSizeKnown: true, responseContentLength: true,
			responseETag: checkpointCrashETag, originalValidator: checkpointCrashETag,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			switch c.name {
			case "legacy-marker-adversary-compatibility":
				runCheckpointCrashCompatibility(t, "legacy")
			case "eligible-zero-offset-compatibility":
				runCheckpointCrashCompatibility(t, "zero")
			case "eligible-complete-offset-compatibility":
				runCheckpointCrashCompatibility(t, "complete")
			default:
				runCheckpointCrashCase(t, c)
			}
		})
	}
}

func runCheckpointCrashCompatibility(t *testing.T, mode string) {
	t.Helper()
	const size = int64(10<<20 + 257)
	const legacyOffset = int64(1 << 20)
	ctx := context.Background()
	source := newCheckpointCrashSource(t, size, true, checkpointCrashETag)
	generation, root := storageFixture(t)

	var guard *volume.Guard
	var repository *state.Repository
	closeStorage := func() error {
		var closeErr error
		if repository != nil {
			current := repository
			repository = nil
			closeErr = errors.Join(closeErr, current.Close())
		}
		if guard != nil {
			current := guard
			guard = nil
			closeErr = errors.Join(closeErr, current.Close())
		}
		return closeErr
	}
	t.Cleanup(func() {
		if err := closeStorage(); err != nil {
			t.Errorf("checked compatibility storage cleanup: %v", err)
		}
	})

	var err error
	guard, err = volume.Open(generation)
	if err != nil {
		t.Fatalf("open compatibility volume: %v", err)
	}
	repository, err = state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatalf("create compatibility repository: %v", err)
	}
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatalf("derive compatibility resources: %v", err)
	}
	admission := resource.NewAdmission(plan)
	manager, err := staging.NewManager(guard, repository, admission,
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatalf("create compatibility staging manager: %v", err)
	}
	published, err := publisher.New(guard, repository)
	if err != nil {
		t.Fatalf("create compatibility publisher: %v", err)
	}
	if err := published.Replay(ctx); err != nil {
		t.Fatalf("replay compatibility publisher: %v", err)
	}

	entry := state.Entry{
		Path: "payload.bin", Kind: state.EntryFile, RemoteID: "checkpoint-crash-payload",
		Validator: checkpointCrashETag, RemoteSize: size, RemoteSizeKnown: true,
	}
	oldBytes := []byte("old published compatibility fixture")
	oldDigest := sha256.Sum256(oldBytes)
	oldOwner := staging.Owner{
		Path: entry.Path, SourceIdentity: "checkpoint-crash-compatibility-old",
		Validator: `"compatibility-old-v1"`,
	}
	oldRef := createLargeFileTestArtifact(t, ctx, manager, oldOwner, oldBytes, oldDigest[:])
	oldEntry := state.Entry{
		Path: entry.Path, Kind: state.EntryFile, RemoteID: "checkpoint-crash-old",
		Validator: oldOwner.Validator, RemoteSize: int64(len(oldBytes)),
		RemoteSizeKnown: true, Owned: true, Digest: oldDigest[:],
	}
	if err := published.PublishFile(ctx, oldEntry, oldRef); err != nil {
		t.Fatalf("publish old compatibility fixture: %v", err)
	}
	if err := repository.PutWork(ctx, state.Work{
		Path: entry.Path, Kind: int(state.EntryFile), State: state.WorkContent,
	}); err != nil {
		t.Fatalf("persist compatibility content work: %v", err)
	}
	publishedPath := filepath.Join(root, "mirror", filepath.FromSlash(entry.Path))

	identityClient, err := dav.New(dav.Options{BaseURL: source.URL, User: "fixture"})
	if err != nil {
		t.Fatalf("create DAV client for compatibility identity: %v", err)
	}
	davRoot := identityClient.RootIdentity()
	identityClient.CloseIdleConnections()
	baseIdentity := checkpointCrashLegacySourceIdentity(t, repository.Identity(), davRoot)
	ownerIdentity, validator := checkpointCrashSourceIdentity(t, repository.Identity(), davRoot, true), entry.Validator
	offset := int64(0)
	var prefix []byte
	switch mode {
	case "legacy":
		etagDigest := sha256.Sum256([]byte(entry.Validator))
		validator = "!ncsync-resume:sha256:" + hex.EncodeToString(etagDigest[:])
		ownerIdentity = baseIdentity
		offset = legacyOffset
		prefix = bytes.Repeat([]byte{0xa7}, int(offset))
	case "zero":
		offset = 0
	case "complete":
		offset = size
		prefix = largeStreamBytes(0, size)
	default:
		t.Fatalf("unknown compatibility checkpoint mode %q", mode)
	}

	checkpointOwner := staging.Owner{
		Path: entry.Path, SourceIdentity: ownerIdentity, Validator: validator,
	}
	artifact, err := manager.Create(ctx, checkpointOwner, size)
	if err != nil {
		t.Fatalf("create real compatibility checkpoint artifact: %v", err)
	}
	if len(prefix) > 0 {
		n, writeErr := artifact.Write(ctx, prefix)
		if writeErr != nil || n != len(prefix) {
			closeErr := artifact.Close()
			t.Fatalf("write real compatibility prefix: n=%d want=%d err=%v; close err=%v",
				n, len(prefix), writeErr, closeErr)
		}
	}
	prefixDigest := sha256.Sum256(prefix)
	if err := artifact.SyncCheckpoint(ctx, prefixDigest[:]); err != nil {
		closeErr := artifact.Close()
		t.Fatalf("commit real compatibility checkpoint: %v; close err=%v", err, closeErr)
	}
	artifactRef := artifact.Ref()
	if err := artifact.Close(); err != nil {
		t.Fatalf("checked compatibility artifact close: %v", err)
	}
	if checkpoint, found, err := repository.GetCheckpoint(ctx, entry.Path); err != nil ||
		!found || checkpoint.Offset != offset || checkpoint.SourceIdentity != ownerIdentity ||
		checkpoint.Validator != validator || checkpoint.ArtifactRef != artifactRef ||
		!bytes.Equal(checkpoint.Digest, prefixDigest[:]) {
		t.Fatalf("committed compatibility checkpoint = %+v found=%v err=%v", checkpoint, found, err)
	}
	if actual, err := os.ReadFile(publishedPath); err != nil || !bytes.Equal(actual, oldBytes) {
		t.Fatalf("old publication before compatibility reopen = %q err=%v", actual, err)
	}
	if work, found, err := repository.GetWork(ctx, entry.Path); err != nil || !found || work.State != state.WorkContent {
		t.Fatalf("old work before compatibility reopen = %+v found=%v err=%v", work, found, err)
	}

	if err := closeStorage(); err != nil {
		t.Fatalf("checked close before compatibility reopen: %v", err)
	}
	guard, err = volume.Open(generation)
	if err != nil {
		t.Fatalf("reopen compatibility volume: %v", err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatalf("reopen compatibility repository: %v", err)
	}
	checkpoint, found, err := repository.GetCheckpoint(ctx, entry.Path)
	if err != nil || !found || checkpoint.Offset != offset || checkpoint.Validator != validator ||
		checkpoint.SourceIdentity != ownerIdentity || !bytes.Equal(checkpoint.Digest, prefixDigest[:]) {
		t.Fatalf("reopened compatibility checkpoint = %+v found=%v err=%v", checkpoint, found, err)
	}
	actualPrefix, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(checkpoint.ArtifactRef)))
	actualPrefixDigest := sha256.Sum256(actualPrefix)
	if err != nil || !bytes.Equal(actualPrefix, prefix) ||
		!bytes.Equal(actualPrefixDigest[:], checkpoint.Digest) {
		t.Fatalf("reopened compatibility artifact bytes=%d digest=%x err=%v; want %d actual staged bytes",
			len(actualPrefix), actualPrefixDigest, err, len(prefix))
	}
	if actual, err := os.ReadFile(publishedPath); err != nil || !bytes.Equal(actual, oldBytes) {
		t.Fatalf("old publication after compatibility reopen = %q err=%v", actual, err)
	}
	if work, found, err := repository.GetWork(ctx, entry.Path); err != nil || !found || work.State != state.WorkContent {
		t.Fatalf("old work after compatibility reopen = %+v found=%v err=%v", work, found, err)
	}

	plan, err = resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatalf("derive reopened compatibility resources: %v", err)
	}
	admission = resource.NewAdmission(plan)
	client, err := dav.New(dav.Options{BaseURL: source.URL, User: "fixture", Conns: 1, Admission: admission})
	if err != nil {
		t.Fatalf("create reopened compatibility DAV client: %v", err)
	}
	defer client.CloseIdleConnections()
	manager, err = staging.NewManager(guard, repository, admission,
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatalf("create reopened compatibility staging manager: %v", err)
	}
	published, err = publisher.New(guard, repository)
	if err != nil {
		t.Fatalf("create reopened compatibility publisher: %v", err)
	}
	if err := published.Replay(ctx); err != nil {
		t.Fatalf("replay reopened compatibility publisher: %v", err)
	}
	stager := &checkpointCrashObservedStager{
		delegate:  transfer.ManagerAdapter{Manager: manager},
		onDiscard: source.markDiscarded,
	}
	checkingPublisher := &checkpointCrashCheckingPublisher{
		delegate: published,
		beforePublish: func() error {
			actual, readErr := os.ReadFile(publishedPath)
			if readErr != nil || !bytes.Equal(actual, oldBytes) {
				return fmt.Errorf("old publication before successful replacement = %q err=%v", actual, readErr)
			}
			work, found, workErr := repository.GetWork(ctx, entry.Path)
			if workErr != nil || !found || work.State != state.WorkContent {
				return fmt.Errorf("old work before successful replacement = %+v found=%v err=%v", work, found, workErr)
			}
			return nil
		},
	}
	transferer, err := transfer.New(client, repository, stager, checkingPublisher,
		transfer.Options{Admission: admission})
	if err != nil {
		t.Fatalf("create compatibility transferer: %v", err)
	}
	if err := transferer.Process(ctx, entry); err != nil {
		t.Fatalf("restart compatibility transfer: %v", err)
	}
	requests := source.Requests()
	if len(requests) != 1 || requests[0].offset != 0 || requests[0].rangeHeader != "" ||
		!requests[0].discardedBeforeRequest || stager.discards != 1 {
		t.Fatalf("compatibility restart requests=%+v discards=%d; want discard before one full GET", requests, stager.discards)
	}
	want := largeStreamBytes(0, size)
	actual, err := os.ReadFile(publishedPath)
	if err != nil || !bytes.Equal(actual, want) {
		t.Fatalf("compatibility publication length=%d err=%v; want actual new stream length %d", len(actual), err, size)
	}
	if mode == "legacy" && bytes.HasPrefix(actual, prefix) {
		t.Fatal("legacy old prefix was mixed into the new publication")
	}
	if _, found, err := repository.GetCheckpoint(ctx, entry.Path); err != nil || found {
		t.Fatalf("checkpoint after compatibility publication found=%v err=%v", found, err)
	}
	if _, found, err := repository.GetWork(ctx, entry.Path); err != nil || found {
		t.Fatalf("work after compatibility publication found=%v err=%v", found, err)
	}
}

func runCheckpointCrashCase(t *testing.T, c checkpointCrashCase) {
	t.Helper()
	const size = int64(10<<20 + 257)
	if (!c.stopBeforePublish && (c.stopAt <= 0 || c.stopAt >= size)) ||
		(c.stopBeforePublish && c.stopAt != 0) {
		t.Fatalf("invalid checkpoint crash stop offset %d for source size %d", c.stopAt, size)
	}
	ctx := context.Background()
	originalValidator := c.originalValidator
	if originalValidator == "" {
		originalValidator = c.responseETag
	}
	source := newCheckpointCrashSource(t, size, c.responseContentLength, c.responseETag)

	generation, root := storageFixture(t)
	configPath := checkpointCrashConfig(t, generation, root)
	var guard *volume.Guard
	var repository *state.Repository
	closeParentStorage := func() error {
		var closeErr error
		if repository != nil {
			current := repository
			repository = nil
			closeErr = errors.Join(closeErr, current.Close())
		}
		if guard != nil {
			current := guard
			guard = nil
			closeErr = errors.Join(closeErr, current.Close())
		}
		return closeErr
	}
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatalf("open guarded storage for fixture setup: %v", err)
	}
	t.Cleanup(func() {
		if err := closeParentStorage(); err != nil {
			t.Errorf("checked parent storage cleanup: %v", err)
		}
	})
	repository, err = state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatalf("create fixture repository: %v", err)
	}
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatalf("derive crash-fixture resources: %v", err)
	}
	admission := resource.NewAdmission(plan)
	manager, err := staging.NewManager(guard, repository, admission,
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatalf("create fixture staging manager: %v", err)
	}
	published, err := publisher.New(guard, repository)
	if err != nil {
		t.Fatalf("create fixture publisher: %v", err)
	}
	if err := published.Replay(ctx); err != nil {
		t.Fatalf("replay fixture publisher: %v", err)
	}

	entry := checkpointCrashEntry(c, size)
	entry.Validator = originalValidator
	oldBytes := []byte("old published checkpoint-crash fixture bytes")
	oldDigest := sha256.Sum256(oldBytes)
	oldOwner := staging.Owner{
		Path: entry.Path, SourceIdentity: "checkpoint-crash-old-source",
		Validator: `"old-checkpoint-crash-v1"`,
	}
	oldRef := createLargeFileTestArtifact(t, ctx, manager, oldOwner, oldBytes, oldDigest[:])
	oldEntry := state.Entry{
		Path: entry.Path, Kind: state.EntryFile, RemoteID: "checkpoint-crash-old",
		Validator: oldOwner.Validator, RemoteSize: int64(len(oldBytes)),
		RemoteSizeKnown: true, Owned: true, Digest: oldDigest[:],
	}
	if err := published.PublishFile(ctx, oldEntry, oldRef); err != nil {
		t.Fatalf("publish old fixture bytes: %v", err)
	}
	scan, err := repository.StartScan(ctx, "", time.Now().UnixNano())
	if err != nil {
		t.Fatalf("start fixture observation scan: %v", err)
	}
	if err := repository.PutScanObservations(ctx, []state.ScanObservation{
		{ScanID: scan.ID, Entry: state.Entry{Kind: state.EntryDirectory}},
		{ScanID: scan.ID, Entry: entry},
	}); err != nil {
		repository.ReleaseScan(scan)
		t.Fatalf("record fixture transfer observation: %v", err)
	}
	if err := repository.CommitDirectoryScan(ctx, scan.ID, time.Now().UnixNano(), time.Now().UnixNano()); err != nil {
		repository.ReleaseScan(scan)
		t.Fatalf("commit fixture transfer observation: %v", err)
	}
	repository.ReleaseScan(scan)
	if err := repository.PutWork(ctx, state.Work{
		Path: entry.Path, Kind: int(state.EntryFile), State: state.WorkContent,
	}); err != nil {
		t.Fatalf("persist fixture content work: %v", err)
	}
	publishedPath := filepath.Join(root, "mirror", filepath.FromSlash(entry.Path))
	if actual, err := os.ReadFile(publishedPath); err != nil || !bytes.Equal(actual, oldBytes) {
		t.Fatalf("old fixture publication = %q, err=%v", actual, err)
	}
	if work, found, err := repository.GetWork(ctx, entry.Path); err != nil || !found || work.State != state.WorkContent {
		t.Fatalf("fixture content work = %+v found=%v err=%v", work, found, err)
	}
	if err := closeParentStorage(); err != nil {
		t.Fatalf("close fixture guard before crash child: %v", err)
	}

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("create child checkpoint signal pipe: %v", err)
	}
	t.Cleanup(func() {
		if writer != nil {
			if err := writer.Close(); err != nil {
				t.Errorf("close parent checkpoint signal writer: %v", err)
			}
		}
		if reader != nil {
			if err := reader.Close(); err != nil {
				t.Errorf("close parent checkpoint signal reader: %v", err)
			}
		}
	})
	child := exec.Command(os.Args[0], "-test.run=^TestCheckpointCrashFixture$", "-test.count=1")
	child.ExtraFiles = []*os.File{writer}
	childStopAt := c.stopAt
	if c.stopBeforePublish {
		// Keep the periodic artifact wrapper behind the completed object; the
		// only barrier for this case is the publisher's pre-invocation signal.
		childStopAt = size + 1
	}
	child.Env = []string{
		checkpointCrashChildEnv + "=1",
		checkpointCrashConfigEnv + "=" + configPath,
		checkpointCrashSourceEnv + "=" + source.URL,
		checkpointCrashSignalEnv + "=3",
		checkpointCrashKnownEnv + "=" + strconv.FormatBool(c.originalSizeKnown),
		checkpointCrashETagEnv + "=" + c.responseETag,
		checkpointCrashValidatorEnv + "=" + originalValidator,
		checkpointCrashSizeEnv + "=" + strconv.FormatInt(size, 10),
		checkpointCrashStopAtEnv + "=" + strconv.FormatInt(childStopAt, 10),
		checkpointCrashStopModeEnv + "=" + map[bool]string{true: "publish", false: "checkpoint"}[c.stopBeforePublish],
		checkpointCrashTailEnv + "=" + strconv.FormatInt(c.tailBytes, 10),
	}
	var childOutput bytes.Buffer
	child.Stdout, child.Stderr = &childOutput, &childOutput
	if err := child.Start(); err != nil {
		t.Fatalf("start checkpoint crash child: %v", err)
	}
	writerCloseErr := writer.Close()
	writer = nil
	if writerCloseErr != nil {
		if killErr := child.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			t.Errorf("kill child after signal-writer close failure: %v", killErr)
		}
		if waitErr := child.Wait(); waitErr != nil {
			t.Errorf("wait after signal-writer close failure: %v", waitErr)
		}
		t.Fatalf("close parent copy of child signal writer: %v", writerCloseErr)
	}
	childFinished := false
	t.Cleanup(func() {
		if !childFinished && child.Process != nil {
			if err := child.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("kill leftover checkpoint crash child: %v", err)
			}
			if err := child.Wait(); err != nil {
				t.Errorf("wait for leftover checkpoint crash child: %v", err)
			}
		}
	})
	signalResult := make(chan struct {
		value byte
		err   error
	}, 1)
	go func() {
		var signal [1]byte
		_, readErr := io.ReadFull(reader, signal[:])
		signalResult <- struct {
			value byte
			err   error
		}{signal[0], readErr}
	}()
	var signalByte byte
	select {
	case result := <-signalResult:
		if result.err != nil {
			if err := child.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("kill child after signal-pipe failure: %v", err)
			}
			waitErr := child.Wait()
			childFinished = true
			t.Fatalf("read successful checkpoint barrier from child: %v (wait=%v); child output: %s",
				result.err, waitErr, childOutput.String())
		}
		signalByte = result.value
	case <-time.After(45 * time.Second):
		if err := child.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill child after checkpoint barrier timeout: %v", err)
		}
		waitErr := child.Wait()
		childFinished = true
		t.Fatalf("child did not reach checkpoint barrier (wait=%v); output: %s", waitErr, childOutput.String())
	}

	wantSignal := byte('C')
	if c.stopBeforePublish {
		wantSignal = 'P'
	}
	// C follows the production artifact's successful periodic SyncCheckpoint;
	// P is emitted by the test publisher after the final sync and before the
	// real publisher is invoked.
	if signalByte != wantSignal {
		if err := child.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill child after unexpected barrier signal: %v", err)
		}
		waitErr := child.Wait()
		childFinished = true
		t.Fatalf("child barrier signal = %q, want %q (wait=%v); output: %s",
			signalByte, wantSignal, waitErr, childOutput.String())
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatalf("kill checkpoint-barrier child: %v", err)
	}
	waitErr := child.Wait()
	childFinished = true
	var exitErr *exec.ExitError
	waitStatus, isWaitStatus := syscall.WaitStatus(0), false
	if errors.As(waitErr, &exitErr) {
		waitStatus, isWaitStatus = exitErr.Sys().(syscall.WaitStatus)
	}
	if !isWaitStatus || !waitStatus.Signaled() || waitStatus.Signal() != syscall.SIGKILL {
		t.Fatalf("wait after real child kill = %v, want SIGKILL exit; child output: %s", waitErr, childOutput.String())
	}

	gotRequests := source.Requests()
	if len(gotRequests) != 1 || gotRequests[0].rangeHeader != "" || gotRequests[0].offset != 0 {
		t.Fatalf("initial child GETs = %+v, want one full request from zero", gotRequests)
	}

	guard, err = volume.Open(generation)
	if err != nil {
		t.Fatalf("reopen guarded storage after child crash: %v", err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatalf("reopen repository after child crash: %v", err)
	}

	checkpoint, found, err := repository.GetCheckpoint(ctx, entry.Path)
	if err != nil || !found {
		t.Fatalf("checkpoint after child crash = %+v found=%v err=%v", checkpoint, found, err)
	}
	identityClient, err := dav.New(dav.Options{BaseURL: source.URL, User: "fixture"})
	if err != nil {
		t.Fatalf("create DAV client for checkpoint identity assertion: %v", err)
	}
	expectedIdentity := checkpointCrashSourceIdentity(t, repository.Identity(), identityClient.RootIdentity(),
		c.originalSizeKnown && c.responseETag == entry.Validator)
	identityClient.CloseIdleConnections()
	wantOffset := c.stopAt
	if c.stopBeforePublish {
		wantOffset = size
	}
	if checkpoint.Path != entry.Path || checkpoint.SourceIdentity != expectedIdentity ||
		checkpoint.Validator != entry.Validator || checkpoint.Offset < wantOffset ||
		checkpoint.Offset <= 0 || (!c.stopBeforePublish && checkpoint.Offset >= size) ||
		(c.stopBeforePublish && checkpoint.Offset != size) {
		t.Fatalf("crash checkpoint identity/validator/offset = %+v; want identity %q, validator %q and interior offset %d",
			checkpoint, expectedIdentity, entry.Validator, wantOffset)
	}
	restartOffset := int64(0)
	if c.expectedRestartedOffset > 0 {
		restartOffset = checkpoint.Offset
	}
	wantPrefixDigest := sha256.Sum256(largeStreamBytes(0, checkpoint.Offset))
	if !bytes.Equal(checkpoint.Digest, wantPrefixDigest[:]) {
		t.Fatalf("crash checkpoint prefix digest = %x; want %x", checkpoint.Digest, wantPrefixDigest)
	}
	prefixPath := filepath.Join(root, filepath.FromSlash(checkpoint.ArtifactRef))
	prefixInfo, err := os.Lstat(prefixPath)
	wantArtifactSize := checkpoint.Offset + c.tailBytes
	if err != nil || !prefixInfo.Mode().IsRegular() ||
		prefixInfo.Size() < wantArtifactSize ||
		(c.tailBytes > 0 && prefixInfo.Size() >= wantArtifactSize+(256<<10)) {
		t.Fatalf("durable checkpoint artifact stat = (%v, %v), want regular file of %d bytes",
			prefixInfo, err, wantArtifactSize)
	}
	prefixFile, err := os.Open(prefixPath)
	if err != nil {
		t.Fatalf("open durable checkpoint prefix: %v", err)
	}
	actualPrefixDigest, prefixBytes, hashErr := hashLargeStream(io.LimitReader(prefixFile, checkpoint.Offset))
	closeErr := prefixFile.Close()
	if hashErr != nil || closeErr != nil || prefixBytes != checkpoint.Offset ||
		!bytes.Equal(actualPrefixDigest, wantPrefixDigest[:]) {
		t.Fatalf("durable checkpoint prefix bytes=%d digest=%x read err=%v close err=%v",
			prefixBytes, actualPrefixDigest, hashErr, closeErr)
	}
	if actual, err := os.ReadFile(publishedPath); err != nil || !bytes.Equal(actual, oldBytes) {
		t.Fatalf("old publication after crash = %q, err=%v", actual, err)
	}
	if work, found, err := repository.GetWork(ctx, entry.Path); err != nil || !found || work.State != state.WorkContent {
		t.Fatalf("durable work after crash = %+v found=%v err=%v", work, found, err)
	}
	if c.stopBeforePublish && checkpoint.Offset != size {
		t.Fatalf("pre-publication barrier checkpoint offset=%d, want complete offset %d", checkpoint.Offset, size)
	}

	plan, err = resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatalf("derive restart transfer resources: %v", err)
	}
	admission = resource.NewAdmission(plan)
	client, err := dav.New(dav.Options{BaseURL: source.URL, User: "fixture", Conns: 1, Admission: admission})
	if err != nil {
		t.Fatalf("create restart DAV client: %v", err)
	}
	manager, err = staging.NewManager(guard, repository, admission,
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		client.CloseIdleConnections()
		t.Fatalf("create restart staging manager: %v", err)
	}
	published, err = publisher.New(guard, repository)
	if err != nil {
		client.CloseIdleConnections()
		t.Fatalf("create restart publisher: %v", err)
	}
	if err := published.Replay(ctx); err != nil {
		client.CloseIdleConnections()
		t.Fatalf("replay restart publisher: %v", err)
	}
	source.setRestartResponse(true, checkpointCrashETag)
	restartStager := &checkpointCrashObservedStager{
		delegate:  transfer.ManagerAdapter{Manager: manager},
		onDiscard: func() { source.markDiscarded() },
	}
	transferer, err := transfer.New(client, repository, restartStager, published, transfer.Options{Admission: admission})
	if err != nil {
		client.CloseIdleConnections()
		t.Fatalf("create restart transferer: %v", err)
	}
	restartEntry := entry
	restartEntry.RemoteSize = size
	restartEntry.RemoteSizeKnown = true
	if err := transferer.Process(ctx, restartEntry); err != nil {
		client.CloseIdleConnections()
		t.Fatalf("retry transfer after guarded reopen: %v", err)
	}
	client.CloseIdleConnections()

	gotRequests = source.Requests()
	if len(gotRequests) != 2 || gotRequests[1].offset != restartOffset {
		t.Fatalf("GETs after crash/retry = %+v; restart offset want %d", gotRequests, restartOffset)
	}
	if restartOffset == 0 {
		if gotRequests[1].rangeHeader != "" || !gotRequests[1].discardedBeforeRequest {
			t.Fatalf("ineligible checkpoint retry request = %+v; want discard before full GET", gotRequests[1])
		}
	} else if gotRequests[1].rangeHeader != fmt.Sprintf("bytes=%d-", restartOffset) ||
		gotRequests[1].ifMatch != entry.Validator || gotRequests[1].ifRange != entry.Validator {
		t.Fatalf("eligible checkpoint retry request = %+v; want exact range bytes=%d- and matching If-Match/If-Range",
			gotRequests[1], restartOffset)
	}
	if restartStager.discards != boolCount(restartOffset == 0) {
		t.Fatalf("restart checkpoint discard calls = %d, want %d", restartStager.discards, boolCount(restartOffset == 0))
	}

	actual, err := os.ReadFile(publishedPath)
	want := largeStreamBytes(0, size)
	if err != nil || !bytes.Equal(actual, want) {
		t.Fatalf("reopened-and-retried published bytes length=%d err=%v; want %d generated bytes",
			len(actual), err, size)
	}
	stored, found, err := repository.GetEntry(ctx, entry.Path)
	if err != nil || !found || !stored.Owned || stored.RemoteSize != size ||
		!stored.RemoteSizeKnown || !bytes.Equal(stored.Digest, sha256Bytes(want)) {
		t.Fatalf("published retry entry = %+v found=%v err=%v", stored, found, err)
	}
	if _, found, err := repository.GetCheckpoint(ctx, entry.Path); err != nil || found {
		t.Fatalf("checkpoint after successful retry: found=%v err=%v", found, err)
	}
	if _, found, err := repository.GetWork(ctx, entry.Path); err != nil || found {
		t.Fatalf("work after successful retry: found=%v err=%v", found, err)
	}

	if err := closeParentStorage(); err != nil {
		t.Fatalf("checked parent storage close after crash/retry: %v", err)
	}
}

func runCheckpointCrashChild(t *testing.T) {
	t.Helper()
	configPath := os.Getenv(checkpointCrashConfigEnv)
	sourceURL := os.Getenv(checkpointCrashSourceEnv)
	if configPath == "" || sourceURL == "" || os.Getenv(checkpointCrashSignalEnv) != "3" {
		t.Fatal("checkpoint crash child configuration is incomplete")
	}
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatalf("load crash child storage generation: %v", err)
	}
	size, err := strconv.ParseInt(os.Getenv(checkpointCrashSizeEnv), 10, 64)
	if err != nil || size <= 0 {
		t.Fatalf("invalid crash child source size: %q", os.Getenv(checkpointCrashSizeEnv))
	}
	stopAt, err := strconv.ParseInt(os.Getenv(checkpointCrashStopAtEnv), 10, 64)
	if err != nil || (stopAt <= 0 && os.Getenv(checkpointCrashStopModeEnv) != "publish") {
		t.Fatalf("invalid crash child stop offset: %q", os.Getenv(checkpointCrashStopAtEnv))
	}
	tailBytes, err := strconv.ParseInt(os.Getenv(checkpointCrashTailEnv), 10, 64)
	if err != nil || tailBytes < 0 {
		t.Fatalf("invalid crash child tail size: %q", os.Getenv(checkpointCrashTailEnv))
	}
	known, err := strconv.ParseBool(os.Getenv(checkpointCrashKnownEnv))
	if err != nil {
		t.Fatalf("invalid crash child original-known setting: %v", err)
	}

	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatalf("open child guarded storage: %v", err)
	}
	repository, err := state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		_ = guard.Close()
		t.Fatalf("open child repository: %v", err)
	}
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		_ = repository.Close()
		_ = guard.Close()
		t.Fatalf("derive child transfer resources: %v", err)
	}
	admission := resource.NewAdmission(plan)
	client, err := dav.New(dav.Options{BaseURL: sourceURL, User: "fixture", Conns: 1, Admission: admission})
	if err != nil {
		_ = repository.Close()
		_ = guard.Close()
		t.Fatalf("create child DAV client: %v", err)
	}
	manager, err := staging.NewManager(guard, repository, admission,
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		client.CloseIdleConnections()
		_ = repository.Close()
		_ = guard.Close()
		t.Fatalf("create child staging manager: %v", err)
	}
	published, err := publisher.New(guard, repository)
	if err != nil {
		client.CloseIdleConnections()
		_ = repository.Close()
		_ = guard.Close()
		t.Fatalf("create child publisher: %v", err)
	}
	if err := published.Replay(context.Background()); err != nil {
		client.CloseIdleConnections()
		_ = repository.Close()
		_ = guard.Close()
		t.Fatalf("replay child publisher: %v", err)
	}

	signalFD, err := strconv.Atoi(os.Getenv(checkpointCrashSignalEnv))
	if err != nil || signalFD < 3 {
		t.Fatalf("invalid child signal descriptor: %q", os.Getenv(checkpointCrashSignalEnv))
	}
	signal := os.NewFile(uintptr(signalFD), "checkpoint-crash-signal")
	if signal == nil {
		t.Fatalf("open child signal descriptor %d", signalFD)
	}
	entry := state.Entry{
		Path: "payload.bin", Kind: state.EntryFile, RemoteID: "checkpoint-crash-payload",
		Validator: os.Getenv(checkpointCrashValidatorEnv), RemoteSizeKnown: known,
		ObservedUnixNano: time.Now().UnixNano(),
	}
	if known {
		entry.RemoteSize = size
	}
	if entry.Validator == "" {
		t.Fatal("crash child original validator is empty")
	}
	checkpointStager := &checkpointCrashBarrierStager{
		delegate: transfer.ManagerAdapter{Manager: manager}, signal: signal, stopAt: stopAt,
		tailBytes: tailBytes,
	}
	var crashPublisher transfer.Publisher = published
	if os.Getenv(checkpointCrashStopModeEnv) == "publish" {
		crashPublisher = &checkpointCrashBarrierPublisher{delegate: published, signal: signal}
	}
	transferer, err := transfer.New(client, repository, checkpointStager, crashPublisher,
		transfer.Options{Admission: admission})
	if err != nil {
		t.Fatalf("create child transferer: %v", err)
	}
	if err := transferer.Process(context.Background(), entry); err != nil {
		t.Fatalf("child production transfer before crash barrier: %v", err)
	}
	t.Fatal("child transfer completed without reaching its configured crash barrier")
}

type checkpointCrashSource struct {
	URL           string
	size          int64
	contentLength bool
	etag          string
	server        *httptest.Server
	mu            sync.Mutex
	requests      []checkpointCrashRequest
	discarded     bool
}

type checkpointCrashRequest struct {
	offset                 int64
	rangeHeader            string
	ifMatch                string
	ifRange                string
	discardedBeforeRequest bool
}

func newCheckpointCrashSource(t *testing.T, size int64, contentLength bool, etag string) *checkpointCrashSource {
	t.Helper()
	source := &checkpointCrashSource{size: size, contentLength: contentLength, etag: etag}
	source.server = httptest.NewServer(http.HandlerFunc(source.serveHTTP))
	source.URL = source.server.URL
	t.Cleanup(source.server.Close)
	return source
}

func (s *checkpointCrashSource) serveHTTP(w http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	size, contentLength, etag := s.size, s.contentLength, s.etag
	s.mu.Unlock()
	offset := int64(0)
	rangeHeader := request.Header.Get("Range")
	if rangeHeader != "" {
		const prefix = "bytes="
		if !strings.HasPrefix(rangeHeader, prefix) || !strings.HasSuffix(rangeHeader, "-") {
			http.Error(w, "unsupported range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		parsed, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(rangeHeader, prefix), "-"), 10, 64)
		if err != nil || parsed < 0 || parsed >= size {
			http.Error(w, "unsupported range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		offset = parsed
	}
	s.mu.Lock()
	s.requests = append(s.requests, checkpointCrashRequest{
		offset: offset, rangeHeader: rangeHeader, ifMatch: request.Header.Get("If-Match"),
		ifRange:                request.Header.Get("If-Range"),
		discardedBeforeRequest: s.discarded,
	})
	s.mu.Unlock()

	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", "application/octet-stream")
	if contentLength {
		w.Header().Set("Content-Length", strconv.FormatInt(size-offset, 10))
	}
	if rangeHeader != "" {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, size-1, size))
		w.WriteHeader(http.StatusPartialContent)
	}
	_, _ = io.Copy(w, &checkpointCrashReader{offset: offset, remaining: size - offset})
}

func (s *checkpointCrashSource) Requests() []checkpointCrashRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]checkpointCrashRequest(nil), s.requests...)
}

func (s *checkpointCrashSource) markDiscarded() {
	s.mu.Lock()
	s.discarded = true
	s.mu.Unlock()
}

func (s *checkpointCrashSource) setRestartResponse(contentLength bool, etag string) {
	s.mu.Lock()
	s.contentLength, s.etag = contentLength, etag
	s.mu.Unlock()
}

type checkpointCrashReader struct {
	offset    int64
	remaining int64
}

func (r *checkpointCrashReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > r.remaining {
		p = p[:int(r.remaining)]
	}
	for i := range p {
		position := uint64(r.offset + int64(i))
		p[i] = byte(position*29 + position/251 + 0x5a)
	}
	n := len(p)
	r.offset += int64(n)
	r.remaining -= int64(n)
	return n, nil
}

type checkpointCrashBarrierStager struct {
	delegate  transfer.ManagerAdapter
	signal    io.Writer
	stopAt    int64
	tailBytes int64
}

func (s *checkpointCrashBarrierStager) Create(ctx context.Context, owner staging.Owner, size int64) (transfer.Artifact, error) {
	artifact, err := s.delegate.Create(ctx, owner, size)
	if err != nil {
		return nil, err
	}
	return &checkpointCrashBarrierArtifact{
		Artifact: artifact, signal: s.signal, stopAt: s.stopAt, tailBytes: s.tailBytes,
	}, nil
}

func (s *checkpointCrashBarrierStager) ResumeOwned(ctx context.Context, owner staging.Owner, size int64) (transfer.Artifact, error) {
	return s.delegate.ResumeOwned(ctx, owner, size)
}

func (s *checkpointCrashBarrierStager) DiscardOwned(ctx context.Context, path string) error {
	return s.delegate.DiscardOwned(ctx, path)
}

type checkpointCrashBarrierArtifact struct {
	transfer.Artifact
	signal       io.Writer
	stopAt       int64
	tailBytes    int64
	written      int64
	checkpointed int64
	signaled     bool
}

func (a *checkpointCrashBarrierArtifact) Write(ctx context.Context, data []byte) (int, error) {
	n, err := a.Artifact.Write(ctx, data)
	if n > 0 {
		a.written += int64(n)
		if !a.signaled && a.tailBytes > 0 && a.checkpointed > 0 &&
			a.written >= a.checkpointed+a.tailBytes {
			if signalErr := a.signalAndBlock('C'); signalErr != nil {
				return n, errors.Join(err, signalErr)
			}
		}
	}
	return n, err
}

func (a *checkpointCrashBarrierArtifact) SyncCheckpoint(ctx context.Context, digest []byte) error {
	if err := a.Artifact.SyncCheckpoint(ctx, digest); err != nil {
		return err
	}
	if !a.signaled && a.written >= a.stopAt {
		a.checkpointed = a.written
		if a.tailBytes == 0 {
			return a.signalAndBlock('C')
		}
	}
	return nil
}

func (a *checkpointCrashBarrierArtifact) signalAndBlock(value byte) error {
	if _, err := a.signal.Write([]byte{value}); err != nil {
		return fmt.Errorf("signal completed checkpoint barrier: %w", err)
	}
	a.signaled = true
	select {}
	return nil
}

type checkpointCrashBarrierPublisher struct {
	delegate transfer.Publisher
	signal   io.Writer
}

func (p *checkpointCrashBarrierPublisher) PublishFile(ctx context.Context, entry state.Entry, ref string) error {
	if _, err := p.signal.Write([]byte{'P'}); err != nil {
		return fmt.Errorf("signal pre-publication barrier: %w", err)
	}
	select {}
}

type checkpointCrashCheckingPublisher struct {
	delegate      transfer.Publisher
	beforePublish func() error
}

func (p *checkpointCrashCheckingPublisher) PublishFile(ctx context.Context, entry state.Entry, ref string) error {
	if err := p.beforePublish(); err != nil {
		return err
	}
	return p.delegate.PublishFile(ctx, entry, ref)
}

type checkpointCrashObservedStager struct {
	delegate  transfer.ManagerAdapter
	onDiscard func()
	discards  int
}

func (s *checkpointCrashObservedStager) Create(ctx context.Context, owner staging.Owner, size int64) (transfer.Artifact, error) {
	return s.delegate.Create(ctx, owner, size)
}

func (s *checkpointCrashObservedStager) ResumeOwned(ctx context.Context, owner staging.Owner, size int64) (transfer.Artifact, error) {
	return s.delegate.ResumeOwned(ctx, owner, size)
}

func (s *checkpointCrashObservedStager) DiscardOwned(ctx context.Context, path string) error {
	if err := s.delegate.DiscardOwned(ctx, path); err != nil {
		return err
	}
	s.discards++
	if s.onDiscard != nil {
		s.onDiscard()
	}
	return nil
}

func checkpointCrashEntry(c checkpointCrashCase, size int64) state.Entry {
	entry := state.Entry{
		Path: "payload.bin", Kind: state.EntryFile, RemoteID: "checkpoint-crash-payload",
		Validator: c.responseETag, ObservedUnixNano: time.Now().UnixNano(),
	}
	if c.originalSizeKnown {
		entry.RemoteSize, entry.RemoteSizeKnown = size, true
	}
	return entry
}

func checkpointCrashConfig(t *testing.T, generation config.Generation, root string) string {
	t.Helper()
	source := generation.Source()
	data, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source": map[string]string{
			"url": source.URL, "account": source.Account,
			"root": source.Root, "secret_file": source.SecretFile,
		},
		"storage": map[string]string{"root": root},
	})
	if err != nil {
		t.Fatalf("marshal explicit child configuration: %v", err)
	}
	path := filepath.Join(t.TempDir(), "checkpoint-crash-config.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write explicit child configuration: %v", err)
	}
	return path
}

func checkpointCrashSourceIdentity(t *testing.T, identity state.Identity, davRoot string, eligible bool) string {
	t.Helper()
	value := struct {
		MirrorID   string
		SourceURL  string
		Account    string
		RemoteRoot string
		DAVRoot    string
	}{identity.MirrorID, identity.SourceURL, identity.Account, identity.RemoteRoot, davRoot}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal checkpoint source identity assertion: %v", err)
	}
	sum := sha256.Sum256(data)
	domain := "ncsync/transfer/response-ineligible/v1\x00"
	if eligible {
		domain = "ncsync/transfer/response-eligible/v1\x00"
	}
	base := hex.EncodeToString(sum[:])
	derived := sha256.Sum256([]byte(domain + base))
	return fmt.Sprintf("%x", derived)
}

func checkpointCrashLegacySourceIdentity(t *testing.T, identity state.Identity, davRoot string) string {
	t.Helper()
	value := struct {
		MirrorID   string
		SourceURL  string
		Account    string
		RemoteRoot string
		DAVRoot    string
	}{identity.MirrorID, identity.SourceURL, identity.Account, identity.RemoteRoot, davRoot}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal legacy checkpoint source identity: %v", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sha256Bytes(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}

func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}
