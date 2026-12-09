//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/publisher"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/transfer"
	"ncsync/internal/volume"
)

type largeStreamResult struct {
	source        *largeStreamSource
	entry         state.Entry
	guard         *volume.Guard
	repository    *state.Repository
	client        *dav.Client
	admission     *resource.Admission
	publishedPath string
}

func runLargeStreamTransfer(t *testing.T, size int64) *largeStreamResult {
	t.Helper()
	if size < 2 {
		t.Fatalf("large-stream transfer size %d is too small for an interrupted prefix", size)
		return nil
	}
	ctx := context.Background()
	source := newLargeStreamSource(t, size)
	generation, root := storageFixture(t)
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatalf("open guarded storage: %v", err)
	}

	var repository *state.Repository
	var client *dav.Client
	var closeStorage = func() error {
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
		if client != nil {
			client.CloseIdleConnections()
			client = nil
		}
		if err := closeStorage(); err != nil {
			t.Errorf("close guarded transfer storage: %v", err)
		}
	})

	repository, err = state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatalf("create state repository: %v", err)
	}
	plan, err := resource.Derive(resource.Requested{
		WorkerLimit: 1, HTTPRequestLimit: 1, TCPConnectionLimit: 1,
	}, resource.Host{CPUs: 1})
	if err != nil {
		t.Fatalf("derive one-worker transfer resources: %v", err)
	}
	admission := resource.NewAdmission(plan)
	client, err = dav.New(dav.Options{
		BaseURL: source.URL, User: "fixture", Conns: 1, Admission: admission,
	})
	if err != nil {
		t.Fatalf("create production DAV client: %v", err)
	}
	if client.Admission() != admission {
		t.Fatal("DAV client does not share transfer admission")
	}
	policy := staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16}
	newManager := func() *staging.Manager {
		t.Helper()
		manager, err := staging.NewManager(guard, repository, admission, policy)
		if err != nil {
			t.Fatalf("create guarded staging manager: %v", err)
		}
		return manager
	}
	newPublisher := func() *publisher.Publisher {
		t.Helper()
		published, err := publisher.New(guard, repository)
		if err != nil {
			t.Fatalf("create production publisher: %v", err)
		}
		if err := published.Replay(ctx); err != nil {
			t.Fatalf("replay production publisher: %v", err)
		}
		return published
	}
	newTransferer := func(manager *staging.Manager, published *publisher.Publisher) *transfer.Transferer {
		t.Helper()
		transferer, err := transfer.New(client, repository, transfer.ManagerAdapter{Manager: manager},
			published, transfer.Options{Admission: admission})
		if err != nil {
			t.Fatalf("create production transferer: %v", err)
		}
		return transferer
	}

	entry := state.Entry{
		Path: "payload.bin", Kind: state.EntryFile, RemoteID: "large-stream-payload",
		Validator: largeStreamETag, RemoteSize: size, RemoteSizeKnown: true,
		ObservedUnixNano: time.Now().UnixNano(),
	}
	scan, err := repository.StartScan(ctx, "", time.Now().UnixNano())
	if err != nil {
		t.Fatalf("start direct observation scan: %v", err)
	}
	if err := repository.PutScanObservations(ctx, []state.ScanObservation{
		{ScanID: scan.ID, Entry: state.Entry{Kind: state.EntryDirectory}},
		{ScanID: scan.ID, Entry: entry},
	}); err != nil {
		repository.ReleaseScan(scan)
		t.Fatalf("seed real file observation: %v", err)
	}
	if err := repository.CommitDirectoryScan(ctx, scan.ID, time.Now().UnixNano(), time.Now().UnixNano()); err != nil {
		repository.ReleaseScan(scan)
		t.Fatalf("commit direct file observation: %v", err)
	}
	repository.ReleaseScan(scan)
	work, found, err := repository.GetWork(ctx, entry.Path)
	if err != nil || !found || work.State != state.WorkContent {
		t.Fatalf("direct observation content work = %+v found=%v err=%v", work, found, err)
	}

	prefix := min(int64(64<<10), size/2)
	wantPrefix := largeStreamBytes(0, prefix)
	wantDigest := sha256.Sum256(wantPrefix)
	source.InterruptOnce(prefix)
	manager := newManager()
	published := newPublisher()
	if err := newTransferer(manager, published).Process(ctx, entry); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("interrupted production transfer error = %v, want unexpected EOF", err)
	}
	checkpoint, found, err := repository.GetCheckpoint(ctx, entry.Path)
	if err != nil || !found || checkpoint.Offset != prefix ||
		checkpoint.Validator != largeStreamETag || !bytes.Equal(checkpoint.Digest, wantDigest[:]) {
		t.Fatalf("durable interrupted checkpoint = %+v found=%v err=%v", checkpoint, found, err)
	}
	if offsets := source.Requests(); len(offsets) != 1 || offsets[0] != 0 {
		t.Fatalf("initial DAV request offsets = %v, want [0]", offsets)
	}
	publishedPath := filepath.Join(root, "mirror", filepath.FromSlash(entry.Path))
	if _, err := os.Stat(publishedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial transfer became visible before resume: stat err=%v", err)
	}
	work, found, err = repository.GetWork(ctx, entry.Path)
	if err != nil || !found || work.State != state.WorkContent {
		t.Fatalf("work after interrupted transfer = %+v found=%v err=%v", work, found, err)
	}

	if err := closeStorage(); err != nil {
		t.Fatalf("checked close before guarded restart: %v", err)
	}
	guard, err = volume.Open(generation)
	if err != nil {
		t.Fatalf("reopen guarded storage: %v", err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatalf("reopen state repository: %v", err)
	}
	checkpoint, found, err = repository.GetCheckpoint(ctx, entry.Path)
	if err != nil || !found || checkpoint.Offset != prefix ||
		checkpoint.Validator != largeStreamETag || !bytes.Equal(checkpoint.Digest, wantDigest[:]) {
		t.Fatalf("checkpoint after guarded restart = %+v found=%v err=%v", checkpoint, found, err)
	}
	manager = newManager()
	published = newPublisher()
	if err := newTransferer(manager, published).Process(ctx, entry); err != nil {
		t.Fatalf("resume verified production transfer: %v", err)
	}
	if offsets := source.Requests(); len(offsets) != 2 || offsets[0] != 0 || offsets[1] != prefix {
		t.Fatalf("DAV request offsets after resume = %v, want [0 %d]", offsets, prefix)
	}

	publishedInfo, err := os.Lstat(publishedPath)
	if err != nil {
		t.Fatalf("stat published file: %v", err)
	}
	if !publishedInfo.Mode().IsRegular() || publishedInfo.Size() != size {
		t.Fatalf("published file mode=%v size=%d; want regular file of size %d",
			publishedInfo.Mode(), publishedInfo.Size(), size)
	}
	stored, found, err := repository.GetEntry(ctx, entry.Path)
	if err != nil || !found || !stored.Owned || stored.RemoteSize != size || !stored.RemoteSizeKnown {
		t.Fatalf("published repository entry = %+v found=%v err=%v", stored, found, err)
	}
	if _, found, err := repository.GetCheckpoint(ctx, entry.Path); err != nil || found {
		t.Fatalf("checkpoint after publication: found=%v err=%v", found, err)
	}
	if _, found, err := repository.GetWork(ctx, entry.Path); err != nil || found {
		t.Fatalf("work after publication: found=%v err=%v", found, err)
	}

	return &largeStreamResult{
		source: source, entry: stored, guard: guard, repository: repository,
		client: client, admission: admission, publishedPath: publishedPath,
	}
}

func TestLargeStreamTransfer(t *testing.T) {
	const size = int64(1 << 20)
	result := runLargeStreamTransfer(t, size)
	if result.source == nil || result.guard == nil || result.repository == nil ||
		result.client == nil || result.admission == nil {
		t.Fatal("transfer result omitted a live borrowed handle")
	}
	actual, err := os.ReadFile(result.publishedPath)
	want := largeStreamBytes(0, size)
	if err != nil || !bytes.Equal(actual, want) {
		t.Fatalf("published bytes length=%d err=%v; want %d deterministic bytes", len(actual), err, size)
	}
	if !result.entry.Owned || result.entry.RemoteSize != size || !result.entry.RemoteSizeKnown {
		t.Fatalf("returned published entry = %+v", result.entry)
	}
	offsets := result.source.Requests()
	if len(offsets) != 2 || offsets[0] != 0 || offsets[1] != min(int64(64<<10), size/2) {
		t.Fatalf("recorded request offsets = %v", offsets)
	}
}
