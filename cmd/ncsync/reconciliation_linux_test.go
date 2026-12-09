//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/dav"
	"ncsync/internal/publisher"
	"ncsync/internal/reconcile"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestReconciliationSuccessStorage(t *testing.T) {
	ctx := context.Background()
	fixture := createReconciliationLinuxStorageFixture(t)
	guard, err := volume.Open(fixture.generation)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		_ = guard.Close()
		t.Fatal(err)
	}
	storageOpen := true
	t.Cleanup(func() {
		if storageOpen {
			if err := errors.Join(repository.Close(), guard.Close()); err != nil {
				t.Errorf("close reconciliation storage during cleanup: %v", err)
			}
		}
	})
	closeStorage := func() {
		t.Helper()
		if err := errors.Join(repository.Close(), guard.Close()); err != nil {
			t.Fatal(err)
		}
		storageOpen = false
	}

	var serverMode atomic.Int32
	var includeRepair atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		switch serverMode.Load() {
		case 1:
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:">`)
		default:
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns">`)
			if strings.HasSuffix(request.URL.Path, "/repair.txt") {
				writeReconciliationLinuxRepairResponse(w)
			} else {
				writeReconciliationLinuxRootResponse(w)
				if request.Header.Get("Depth") == "1" && includeRepair.Load() {
					writeReconciliationLinuxRepairResponse(w)
				}
			}
			_, _ = fmt.Fprint(w, `</d:multistatus>`)
		}
	}))
	t.Cleanup(server.Close)
	client, err := dav.New(dav.Options{BaseURL: server.URL, User: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)
	if err := repository.ResolveWork(ctx, "pending.txt", state.WorkContent); err != nil {
		t.Fatal(err)
	}

	completedAt := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	now := completedAt
	reconciler, err := reconcile.New(repository, client, nil, reconcile.Options{
		Workers: 1, Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	run := func(runCtx context.Context) error {
		return runReconciliationSuccessPass(runCtx, reconciler.Run, repository, func() time.Time { return now })
	}
	if err := run(ctx); err != nil {
		t.Fatalf("initial guarded DAV pass: %v", err)
	}
	wantTimestamp := completedAt.UnixNano()
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)

	// A real close/open boundary must retain the committed history. Offline
	// status is read while no writer holds the generation guard.
	closeStorage()
	status, err := readRuntimeStatus(ctx, fixture.generation)
	if err != nil {
		t.Fatal(err)
	}
	var statusFields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(status.Message), &statusFields); err != nil {
		t.Fatal(err)
	}
	ageJSON, agePresent := statusFields["sync_unconfirmed_seconds"]
	if !agePresent || strings.TrimSpace(string(ageJSON)) == "null" {
		t.Fatalf("offline status age = %s (present=%v), want a non-null numeric value", ageJSON, agePresent)
	}
	var offlineAge int64
	if err := json.Unmarshal(ageJSON, &offlineAge); err != nil {
		t.Fatalf("decode offline status age %s as integer seconds: %v", ageJSON, err)
	}
	if offlineAge < 2*60*60 {
		t.Fatalf("offline age=%d seconds, want stopped interval of at least two hours", offlineAge)
	}
	if age := reconciliationSuccessAgeSeconds(wantTimestamp, true, completedAt.Add(48*time.Hour)); age == nil || *age != 48*60*60 {
		t.Fatalf("fixed-clock stopped age = %v, want exactly 48 hours", age)
	}

	guard, err = volume.Open(fixture.generation)
	if err != nil {
		t.Fatal(err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		_ = guard.Close()
		t.Fatal(err)
	}
	storageOpen = true
	reconciler, err = reconcile.New(repository, client, nil, reconcile.Options{
		Workers: 1, Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	run = func(runCtx context.Context) error {
		return runReconciliationSuccessPass(runCtx, reconciler.Run, repository, func() time.Time { return now })
	}
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)

	// Retain a valid, prepared directory publication and its staged directory.
	// The public replay path must complete this operation before success can
	// refresh, rather than deleting the durable blocker to fake a clean pass.
	replayer, err := publisher.New(guard, repository)
	if err != nil {
		t.Fatal(err)
	}
	const stagedDir = "control/retired/00000000000000000000000000000001.new"
	if err := guard.Mkdir(stagedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(fixture.root, filepath.FromSlash(stagedDir)))
	if err != nil {
		t.Fatal(err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("fixture filesystem did not expose Linux directory identity")
	}
	newIdentity, err := json.Marshal(struct {
		Kind   state.EntryKind `json:"kind"`
		Ref    string          `json:"ref,omitempty"`
		Device uint64          `json:"device,omitempty"`
		Inode  uint64          `json:"inode,omitempty"`
	}{Kind: state.EntryDirectory, Ref: stagedDir, Device: uint64(stat.Dev), Inode: stat.Ino})
	if err != nil {
		t.Fatal(err)
	}
	now = completedAt.Add(time.Second)
	if err := repository.CreateIntent(ctx, state.Intent{
		ID: "reconciliation-replay-fixture", Version: 2, Kind: 2,
		Path: "replayed-directory", State: 1, NewIdentity: string(newIdentity),
		CreatedUnixNS: now.UnixNano(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx); !errors.Is(err, reconcile.ErrIncomplete) {
		t.Fatalf("prepared-intent pass = %v, want incomplete", err)
	}
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)
	if err := replayer.Replay(ctx); err != nil {
		t.Fatalf("replay prepared directory intent: %v", err)
	}
	replayedDirectory, err := os.Stat(filepath.Join(fixture.root, "mirror/replayed-directory"))
	if err != nil || !replayedDirectory.IsDir() {
		t.Fatalf("replayed directory stat = (%v, %v), want existing directory", replayedDirectory, err)
	}
	now = completedAt.Add(2 * time.Second)
	if err := run(ctx); err != nil {
		t.Fatalf("pass after prepared-intent replay: %v", err)
	}
	wantTimestamp = now.UnixNano()
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)

	// Seed actual publisher-owned file state, then exercise the durable repair
	// blocker. A normal publication resolves the repair; no database rows are
	// removed by test-only manipulation.
	if err := publishReconciliationLinuxFixtureFile(ctx, fixture.generation, guard, repository, "repair.txt"); err != nil {
		t.Fatal(err)
	}
	if err := repository.QueueAuditRepair(ctx, "repair.txt", now.UnixNano()); err != nil {
		t.Fatal(err)
	}
	includeRepair.Store(true)
	parentWork, parentPending, err := repository.GetWork(ctx, "")
	if err != nil || !parentPending || parentWork.State != state.WorkDirectoryScan {
		t.Fatalf("queued audit parent work = (%+v, %v, %v), want pending root scan", parentWork, parentPending, err)
	}
	blocked, err := repository.RecordReconciliationSuccess(ctx, now.Add(time.Second).UnixNano())
	if err != nil || blocked {
		t.Fatalf("record with queued repair = (%v, %v), want (false, nil)", blocked, err)
	}
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)
	now = now.Add(time.Second)
	if err := run(ctx); err == nil {
		t.Fatal("queued-repair pass unexpectedly completed without a repair transfer")
	}
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)
	if pending, err := repository.HasAuditRepair(ctx, "repair.txt"); err != nil || !pending {
		t.Fatalf("audit repair after blocked pass = (%v, %v), want (true, nil)", pending, err)
	}
	if err := publishReconciliationLinuxFixtureFile(ctx, fixture.generation, guard, repository, "repair.txt"); err != nil {
		t.Fatalf("resolve queued repair through publication: %v", err)
	}
	if pending, err := repository.HasAuditRepair(ctx, "repair.txt"); err != nil || pending {
		t.Fatalf("audit repair after resolving publication = (%v, %v), want (false, nil)", pending, err)
	}
	now = now.Add(time.Second)
	if err := run(ctx); err != nil {
		t.Fatalf("pass after repair publication: %v", err)
	}
	wantTimestamp = now.UnixNano()
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)

	mirrorBefore := readReconciliationLinuxMirror(t, fixture.root)
	publishedBefore, err := os.ReadFile(filepath.Join(fixture.root, "mirror/repair.txt"))
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	serverMode.Store(1)
	if err := run(ctx); err == nil {
		t.Fatal("malformed DAV response unexpectedly qualified as a successful pass")
	}
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)
	if !bytes.Equal(mirrorBefore, readReconciliationLinuxMirror(t, fixture.root)) {
		t.Fatal("failed pass changed pre-existing mirror bytes")
	}
	assertReconciliationLinuxFile(t, fixture.root, "repair.txt", publishedBefore)

	closeStorage()
	guard, err = volume.Open(fixture.generation)
	if err != nil {
		t.Fatal(err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		_ = guard.Close()
		t.Fatal(err)
	}
	storageOpen = true
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)
	if !bytes.Equal(mirrorBefore, readReconciliationLinuxMirror(t, fixture.root)) {
		t.Fatal("final close/reopen changed pre-existing mirror bytes")
	}
	assertReconciliationLinuxFile(t, fixture.root, "repair.txt", publishedBefore)
	closeStorage()
}

func TestReconciliationSuccessStorageCancellation(t *testing.T) {
	ctx := context.Background()
	fixture := createReconciliationLinuxStorageFixture(t)
	guard, err := volume.Open(fixture.generation)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		if closeErr := guard.Close(); closeErr != nil {
			t.Errorf("close cancellation-test guard after repository open failure: %v", closeErr)
		}
		t.Fatal(err)
	}

	storageOpen := true
	var server *httptest.Server
	var client *dav.Client
	var passCancel context.CancelFunc
	var passDone chan struct{}
	var passErr error
	var handlers sync.WaitGroup
	var blockRequests atomic.Bool
	var activeBlockedHandlers atomic.Int32
	release := make(chan struct{})
	var releaseOnce sync.Once
	entered := make(chan struct{}, 16)
	exited := make(chan struct{}, 16)
	t.Cleanup(func() {
		if passCancel != nil {
			passCancel()
		}
		blockedHandlers := int(activeBlockedHandlers.Load())
		releaseOnce.Do(func() { close(release) })
		if passDone != nil {
			select {
			case <-passDone:
			case <-time.After(3 * time.Second):
				t.Errorf("timed out joining cancellation-test DAV pass during cleanup")
			}
		}
		if blockedHandlers > 0 {
			timer := time.NewTimer(3 * time.Second)
			defer timer.Stop()
			for i := 0; i < blockedHandlers; i++ {
				select {
				case <-exited:
				case <-timer.C:
					t.Errorf("timed out waiting for cancellation-test handler exit %d/%d during cleanup", i+1, blockedHandlers)
					i = blockedHandlers
				}
			}
		}
		handlers.Wait()
		if client != nil {
			client.CloseIdleConnections()
		}
		if server != nil {
			server.Close()
		}
		if storageOpen {
			if err := errors.Join(repository.Close(), guard.Close()); err != nil {
				t.Errorf("close cancellation-test storage during cleanup: %v", err)
			}
		}
	})

	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		handlers.Add(1)
		defer handlers.Done()
		if blockRequests.Load() {
			activeBlockedHandlers.Add(1)
			select {
			case entered <- struct{}{}:
			default:
			}
			select {
			case <-request.Context().Done():
				// Keep the handler alive until test-owned release, even after
				// the canceled client request has gone away.
				<-release
			case <-release:
			}
			activeBlockedHandlers.Add(-1)
			exited <- struct{}{}
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns">`)
		writeReconciliationLinuxRootResponse(w)
		_, _ = fmt.Fprint(w, `</d:multistatus>`)
	}))
	client, err = dav.New(dav.Options{BaseURL: server.URL, User: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.ResolveWork(ctx, "pending.txt", state.WorkContent); err != nil {
		t.Fatal(err)
	}

	completedAt := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	now := completedAt
	reconciler, err := reconcile.New(repository, client, nil, reconcile.Options{
		Workers: 1, Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	run := func(runCtx context.Context) error {
		return runReconciliationSuccessPass(runCtx, reconciler.Run, repository, func() time.Time { return now })
	}
	if err := run(ctx); err != nil {
		t.Fatalf("seed guarded DAV pass: %v", err)
	}
	wantTimestamp := completedAt.UnixNano()
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)
	mirrorBefore := readReconciliationLinuxMirror(t, fixture.root)

	now = now.Add(2 * time.Second)
	blockRequests.Store(true)
	cancelCtx, cancel := context.WithCancel(ctx)
	passCancel = cancel
	passDone = make(chan struct{})
	go func() {
		passErr = run(cancelCtx)
		close(passDone)
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for cancellation-test DAV request barrier")
	}

	cancel()
	select {
	case <-passDone:
		if !errors.Is(passErr, context.Canceled) {
			t.Fatalf("canceled DAV pass = %v, want context cancellation", passErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out joining canceled DAV pass before releasing handler")
	}
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)
	if !bytes.Equal(mirrorBefore, readReconciliationLinuxMirror(t, fixture.root)) {
		t.Fatal("canceled pass changed pre-existing mirror bytes")
	}

	blockedHandlers := int(activeBlockedHandlers.Load())
	if blockedHandlers < 1 {
		t.Fatalf("active blocked DAV handlers = %d, want at least one", blockedHandlers)
	}
	releaseOnce.Do(func() { close(release) })
	for i := 0; i < blockedHandlers; i++ {
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for cancellation-test handler exit %d/%d", i+1, blockedHandlers)
		}
	}

	handlers.Wait()
	client.CloseIdleConnections()
	server.Close()
	server = nil
	client = nil

	closeStorage := func() {
		t.Helper()
		if err := errors.Join(repository.Close(), guard.Close()); err != nil {
			storageOpen = false
			t.Fatal(err)
		}
		storageOpen = false
	}
	closeStorage()
	guard, err = volume.Open(fixture.generation)
	if err != nil {
		t.Fatal(err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		if closeErr := guard.Close(); closeErr != nil {
			t.Errorf("close cancellation-test reopened guard after repository open failure: %v", closeErr)
		}
		storageOpen = false
		t.Fatal(err)
	}
	storageOpen = true
	assertReconciliationLinuxTimestamp(t, repository, wantTimestamp)
	if !bytes.Equal(mirrorBefore, readReconciliationLinuxMirror(t, fixture.root)) {
		t.Fatal("actual close/reopen changed pre-existing mirror bytes after canceled pass")
	}
}

func assertReconciliationLinuxTimestamp(t *testing.T, repository *state.Repository, want int64) {
	t.Helper()
	timestamp, known, err := repository.LastReconciliationSuccess(context.Background())
	if err != nil || !known || timestamp != want {
		t.Fatalf("durable success=(%d, %v, %v), want (%d, true, nil)", timestamp, known, err, want)
	}
}

func writeReconciliationLinuxRootResponse(w http.ResponseWriter) {
	_, _ = fmt.Fprint(w, `<d:response><d:href>/remote.php/dav/files/fixture/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)
}

func writeReconciliationLinuxRepairResponse(w http.ResponseWriter) {
	_, _ = fmt.Fprintf(w, `<d:response><d:href>/remote.php/dav/files/fixture/repair.txt</d:href><d:propstat><d:prop><d:resourcetype/><d:getetag>"repair-fixture-v1"</d:getetag><d:getcontentlength>%d</d:getcontentlength><oc:fileid>repair-fixture</oc:fileid></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, len("durable audit repair fixture"))
}

func publishReconciliationLinuxFixtureFile(ctx context.Context, generation config.Generation, guard *volume.Guard, repository *state.Repository, path string) error {
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		return err
	}
	manager, err := staging.NewManager(guard, repository, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		return err
	}
	payload := []byte("durable audit repair fixture")
	digest := sha256.Sum256(payload)
	validator := `"repair-fixture-v1"`
	artifact, err := manager.Create(ctx, staging.Owner{Path: path, SourceIdentity: "fixture-source", Validator: validator}, int64(len(payload)))
	if err != nil {
		return err
	}
	if _, err := artifact.Write(ctx, payload); err != nil {
		return errors.Join(err, artifact.Close())
	}
	if err := artifact.SyncCheckpoint(ctx, digest[:]); err != nil {
		return errors.Join(err, artifact.Close())
	}
	ref := artifact.Ref()
	if err := artifact.Close(); err != nil {
		return err
	}
	entry := state.Entry{
		Path: path, Kind: state.EntryFile, RemoteID: "repair-fixture",
		Validator: validator, RemoteSize: int64(len(payload)), RemoteSizeKnown: true,
		Owned: true, Digest: digest[:],
	}
	publisherInstance, err := publisher.New(guard, repository)
	if err != nil {
		return err
	}
	if err := publisherInstance.Replay(ctx); err != nil {
		return err
	}
	return publisherInstance.PublishFile(ctx, entry, ref)
}

func assertReconciliationLinuxFile(t *testing.T, root, path string, want []byte) {
	t.Helper()
	actual, err := os.ReadFile(filepath.Join(root, "mirror", filepath.FromSlash(path)))
	if err != nil || !bytes.Equal(actual, want) {
		t.Fatalf("mirror file %q = %q, err=%v; want %q", path, actual, err, want)
	}
}

func TestReconciliationSuccessStorageCompatibility(t *testing.T) {
	t.Run("schema 9 inspection is read only and writable open upgrades", func(t *testing.T) {
		fixture := createReconciliationLinuxStorageFixture(t)
		setReconciliationLinuxSchema(t, fixture.root, 9, true, false)

		beforeIndex := readReconciliationLinuxIndex(t, fixture.root)
		beforeMirror := readReconciliationLinuxMirror(t, fixture.root)
		result, err := readRuntimeStatus(context.Background(), fixture.generation)
		if err != nil {
			t.Fatal(err)
		}
		assertReconciliationSuccessNull(t, result.Message)
		if after := readReconciliationLinuxIndex(t, fixture.root); !bytes.Equal(beforeIndex, after) {
			t.Fatal("offline schema 9 inspection changed index bytes")
		}
		if after := readReconciliationLinuxMirror(t, fixture.root); !bytes.Equal(beforeMirror, after) {
			t.Fatal("offline schema 9 inspection changed mirror bytes")
		}

		guard, err := volume.Open(fixture.generation)
		if err != nil {
			t.Fatal(err)
		}
		repository, err := state.OpenRepository(guard, 0, state.Options{})
		if err != nil {
			if closeErr := guard.Close(); closeErr != nil {
				t.Errorf("close guard after repository open failure: %v", closeErr)
			}
			t.Fatal(err)
		}
		if repository.Identity() != fixture.identity {
			t.Errorf("upgraded identity = %+v, want %+v", repository.Identity(), fixture.identity)
		}
		work, found, err := repository.GetWork(context.Background(), "pending.txt")
		if err != nil || !found || work.State != state.WorkContent {
			t.Errorf("pending work after upgrade = %+v, found=%v, err=%v", work, found, err)
		}
		if timestamp, known, err := repository.LastReconciliationSuccess(context.Background()); err != nil || known || timestamp != 0 {
			t.Errorf("upgraded first-use history = (%d, %v, %v), want (0, false, nil)", timestamp, known, err)
		}
		if err := repository.Close(); err != nil {
			t.Errorf("close upgraded repository: %v", err)
		}
		if err := guard.Close(); err != nil {
			t.Errorf("close upgraded guard: %v", err)
		}

		guard, err = volume.Open(fixture.generation)
		if err != nil {
			t.Fatal(err)
		}
		repository, err = state.OpenRepository(guard, 0, state.Options{})
		if err != nil {
			if closeErr := guard.Close(); closeErr != nil {
				t.Errorf("close guard after post-upgrade repository open failure: %v", closeErr)
			}
			t.Fatal(err)
		}
		if repository.Identity() != fixture.identity {
			t.Errorf("reopened upgraded identity = %+v, want %+v", repository.Identity(), fixture.identity)
		}
		work, found, err = repository.GetWork(context.Background(), "pending.txt")
		if err != nil || !found || work.State != state.WorkContent {
			t.Errorf("pending work after post-upgrade reopen = %+v, found=%v, err=%v", work, found, err)
		}
		if timestamp, known, err := repository.LastReconciliationSuccess(context.Background()); err != nil || known || timestamp != 0 {
			t.Errorf("post-upgrade reopened history = (%d, %v, %v), want (0, false, nil)", timestamp, known, err)
		}
		if err := repository.Close(); err != nil {
			t.Errorf("close post-upgrade repository: %v", err)
		}
		if err := guard.Close(); err != nil {
			t.Errorf("close post-upgrade guard: %v", err)
		}

		if version := readReconciliationLinuxSchemaVersion(t, fixture.root); version != 10 {
			t.Errorf("writable open schema version = %d, want 10", version)
		}
		if after := readReconciliationLinuxMirror(t, fixture.root); !bytes.Equal(beforeMirror, after) {
			t.Fatal("schema 9 upgrade changed mirror bytes")
		}
	})

	t.Run("fresh schema 10 history is null and repeated guarded opens work", func(t *testing.T) {
		fixture := createReconciliationLinuxStorageFixture(t)
		beforeIndex := readReconciliationLinuxIndex(t, fixture.root)
		result, err := readRuntimeStatus(context.Background(), fixture.generation)
		if err != nil {
			t.Fatal(err)
		}
		assertReconciliationSuccessNull(t, result.Message)
		if after := readReconciliationLinuxIndex(t, fixture.root); !bytes.Equal(beforeIndex, after) {
			t.Fatal("offline schema 10 inspection changed index bytes")
		}
		for open := 1; open <= 2; open++ {
			guard, err := volume.Open(fixture.generation)
			if err != nil {
				t.Fatalf("open %d guard: %v", open, err)
			}
			repository, err := state.OpenRepository(guard, 0, state.Options{})
			if err != nil {
				if closeErr := guard.Close(); closeErr != nil {
					t.Errorf("close guard after open %d failure: %v", open, closeErr)
				}
				t.Fatalf("open %d repository: %v", open, err)
			}
			if repository.Identity() != fixture.identity {
				t.Errorf("open %d identity = %+v, want %+v", open, repository.Identity(), fixture.identity)
			}
			work, found, err := repository.GetWork(context.Background(), "pending.txt")
			if err != nil || !found || work.State != state.WorkContent {
				t.Errorf("open %d pending work = %+v, found=%v, err=%v", open, work, found, err)
			}
			if timestamp, known, err := repository.LastReconciliationSuccess(context.Background()); err != nil || known || timestamp != 0 {
				t.Errorf("open %d first-use history = (%d, %v, %v), want (0, false, nil)", open, timestamp, known, err)
			}
			if err := repository.Close(); err != nil {
				t.Errorf("close open %d repository: %v", open, err)
			}
			if err := guard.Close(); err != nil {
				t.Errorf("close open %d guard: %v", open, err)
			}
		}
		if after := readReconciliationLinuxMirror(t, fixture.root); !bytes.Equal(fixture.mirror, after) {
			t.Fatal("repeated schema 10 opening changed mirror bytes")
		}
	})

	for _, test := range []struct {
		name             string
		version          int
		dropSuccessTable bool
		mismatchIdentity bool
		wantError        string
	}{
		{name: "unsupported schema", version: 77, wantError: "unsupported state repository schema 77"},
		{name: "mismatching identity", version: 9, dropSuccessTable: true, mismatchIdentity: true,
			wantError: "state repository mirror, source, account, root, or policy identity differs"},
	} {
		t.Run(test.name+" refusal preserves evidence", func(t *testing.T) {
			fixture := createReconciliationLinuxStorageFixture(t)
			setReconciliationLinuxSchema(t, fixture.root, test.version, test.dropSuccessTable, test.mismatchIdentity)
			beforeIndex := readReconciliationLinuxIndex(t, fixture.root)
			beforeMirror := readReconciliationLinuxMirror(t, fixture.root)

			guard, err := volume.Open(fixture.generation)
			if err != nil {
				t.Fatal(err)
			}
			repository, openErr := state.OpenRepository(guard, 0, state.Options{})
			if repository != nil {
				if err := repository.Close(); err != nil {
					t.Errorf("close unexpectedly returned repository: %v", err)
				}
				t.Fatal("refused repository unexpectedly opened")
			}
			if openErr == nil || !strings.Contains(openErr.Error(), test.wantError) {
				t.Fatalf("open invalid repository error = %v, want it to contain %q", openErr, test.wantError)
			}
			if err := guard.Close(); err != nil {
				t.Errorf("close refusal guard: %v", err)
			}

			if after := readReconciliationLinuxIndex(t, fixture.root); !bytes.Equal(beforeIndex, after) {
				t.Fatalf("refusal for %s changed index bytes", test.name)
			}
			if after := readReconciliationLinuxMirror(t, fixture.root); !bytes.Equal(beforeMirror, after) {
				t.Fatalf("refusal for %s changed mirror bytes", test.name)
			}
		})
	}
}

type reconciliationLinuxStorageFixture struct {
	generation config.Generation
	root       string
	identity   state.Identity
	mirror     []byte
}

func createReconciliationLinuxStorageFixture(t *testing.T) reconciliationLinuxStorageFixture {
	t.Helper()
	generation, root := storageFixture(t)
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		if closeErr := guard.Close(); closeErr != nil {
			t.Errorf("close fixture guard after repository creation failure: %v", closeErr)
		}
		t.Fatal(err)
	}
	fixture := reconciliationLinuxStorageFixture{
		generation: generation,
		root:       root,
		identity:   repository.Identity(),
		mirror:     []byte("actual guarded mirror bytes for reconciliation storage compatibility\n"),
	}
	if err := repository.PutWork(context.Background(), state.Work{
		Path: "pending.txt", Kind: int(state.EntryFile), State: state.WorkContent,
	}); err != nil {
		t.Fatal(errors.Join(fmt.Errorf("seed pending work: %w", err), repository.Close(), guard.Close()))
	}
	file, err := guard.OpenFile("mirror/pending.txt", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(errors.Join(fmt.Errorf("create guarded mirror fixture: %w", err), repository.Close(), guard.Close()))
	}
	n, writeErr := file.Write(fixture.mirror)
	if writeErr == nil && n != len(fixture.mirror) {
		writeErr = fmt.Errorf("short write: wrote %d/%d bytes", n, len(fixture.mirror))
	}
	fileErr := errors.Join(writeErr, file.Sync(), file.Close())
	if fileErr != nil {
		t.Fatal(errors.Join(fmt.Errorf("write guarded mirror fixture: %w", fileErr), repository.Close(), guard.Close()))
	}
	if err := errors.Join(repository.Close(), guard.Close()); err != nil {
		t.Fatalf("close fixture repository and guard: %v", err)
	}
	return fixture
}

func setReconciliationLinuxSchema(t *testing.T, root string, version int, dropSuccessTable, mismatchIdentity bool) {
	t.Helper()
	database, err := openReconciliationLinuxFixtureDB(root, "rw")
	if err != nil {
		t.Fatal(err)
	}
	database.SetMaxOpenConns(1)
	tx, err := database.Begin()
	if err != nil {
		if closeErr := database.Close(); closeErr != nil {
			t.Errorf("close stopped-fixture database after begin failure: %v", closeErr)
		}
		t.Fatalf("begin stopped-fixture transaction: %v", err)
	}
	abort := func(cause error) {
		t.Helper()
		t.Fatalf("%v", errors.Join(cause, tx.Rollback(), database.Close()))
	}
	if dropSuccessTable {
		if _, err := tx.Exec(`DROP TABLE reconciliation_success`); err != nil {
			abort(fmt.Errorf("drop schema 10 reconciliation history for schema 9 fixture: %w", err))
		}
	}
	if mismatchIdentity {
		if _, err := tx.Exec(`UPDATE repository_identity SET account='mismatching-fixture-account' WHERE singleton=1`); err != nil {
			abort(fmt.Errorf("change fixture identity: %w", err))
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version=%d`, version)); err != nil {
		abort(fmt.Errorf("set stopped-fixture schema version %d: %w", version, err))
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit stopped-fixture transaction: %v", errors.Join(err, database.Close()))
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close stopped-fixture database: %v", err)
	}
}

func openReconciliationLinuxFixtureDB(root, mode string) (*sql.DB, error) {
	name := (&url.URL{Scheme: "file", Path: filepath.Join(root, "control/index.sqlite")}).String() + "?mode=" + mode
	return sql.Open("sqlite", name)
}

func readReconciliationLinuxIndex(t *testing.T, root string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "control/index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readReconciliationLinuxMirror(t *testing.T, root string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "mirror/pending.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readReconciliationLinuxSchemaVersion(t *testing.T, root string) int {
	t.Helper()
	database, err := openReconciliationLinuxFixtureDB(root, "ro")
	if err != nil {
		t.Fatal(err)
	}
	database.SetMaxOpenConns(1)
	var version int
	if err := database.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		if closeErr := database.Close(); closeErr != nil {
			t.Errorf("close schema inspection database: %v", closeErr)
		}
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Errorf("close schema inspection database: %v", err)
	}
	return version
}

func assertReconciliationSuccessNull(t *testing.T, message string) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(message), &fields); err != nil {
		t.Fatalf("decode offline status: %v", err)
	}
	value, ok := fields["sync_unconfirmed_seconds"]
	if !ok || string(value) != "null" {
		t.Fatalf("offline status sync_unconfirmed_seconds=%s present=%v, want explicit null", value, ok)
	}
}
