//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"syscall"
	"testing"

	"ncsync/internal/audit"
	"ncsync/internal/publisher"
	"ncsync/internal/state"
)

var largeFileStream = flag.Bool("large-file-stream", false, "run the opt-in real >4 GiB large-file stream test")

// TestLargeFileRealStream requires Linux, at least 8 GiB of free scratch space,
// and a 900-second execution budget. Run it with:
//
// go test -race ./cmd/ncsync -run '^TestLargeFileRealStream$' -count=1 -v -timeout=14m -args -large-file-stream
//
// This exercises the in-process fixture and is not target-device or Nextcloud
// certification. Without the explicit flag, the skip is not large-file evidence.
func TestLargeFileRealStream(t *testing.T) {
	if !*largeFileStream {
		t.Skip("requires explicit -large-file-stream opt-in; skipped run is not large-file evidence")
	}
	verifyLargeStream(t, (1<<32)+1)
}

func TestLargeFileStreamHarness(t *testing.T) {
	verifyLargeStream(t, 1<<20)
}

func verifyLargeStream(t *testing.T, size int64) {
	t.Helper()

	result := runLargeStreamTransfer(t, size)
	if result.source == nil || result.guard == nil || result.repository == nil ||
		result.client == nil || result.admission == nil {
		t.Fatal("transfer result omitted a live borrowed handle")
	}

	published, err := publisher.New(result.guard, result.repository)
	if err != nil {
		t.Fatalf("create production publisher for checked replay: %v", err)
	}
	if err := published.Replay(context.Background()); err != nil {
		t.Fatalf("replay production publisher: %v", err)
	}

	sourceDigest, sourceBytes, err := hashLargeStream(result.source.Reader(0))
	if err != nil {
		t.Fatalf("hash independent fresh source reader: %v", err)
	}
	publishedDigest, publishedBytes, publishedFileSize, err := hashPublishedLargeStream(result.publishedPath)
	if err != nil {
		t.Fatalf("hash published file: %v", err)
	}
	if sourceBytes != size || publishedBytes != size || publishedFileSize != size {
		t.Fatalf("streamed byte counts source=%d published=%d file-size=%d; want exactly %d",
			sourceBytes, publishedBytes, publishedFileSize, size)
	}
	if !bytes.Equal(sourceDigest, publishedDigest) {
		t.Fatalf("independent source and published SHA-256 differ: source=%x published=%x",
			sourceDigest, publishedDigest)
	}
	if !bytes.Equal(result.entry.Digest, publishedDigest) {
		t.Fatalf("durable entry SHA-256=%x; independently read published SHA-256=%x",
			result.entry.Digest, publishedDigest)
	}

	offsets := result.source.Requests()
	prefix := min(int64(64<<10), size/2)
	if len(offsets) != 2 || offsets[0] != 0 || offsets[1] != prefix {
		t.Fatalf("transfer GET offsets=%v; want initial 0 and restart range %d", offsets, prefix)
	}

	auditor, err := audit.New(result.repository, audit.GuardedLocalFiles{Guard: result.guard},
		result.client, audit.Options{Admission: result.admission, BatchSize: 1})
	if err != nil {
		t.Fatalf("create production content auditor: %v", err)
	}
	ctx := context.Background()
	const expectedEntries = 2 // the seeded root directory and payload.bin
	for _, kind := range []int{state.AuditLocal, state.AuditRemote} {
		examined, complete := 0, false
		for batches := 0; batches <= expectedEntries; batches++ {
			batch, err := auditor.RunBatch(ctx, kind)
			if err != nil {
				t.Fatalf("run production audit kind %d batch %d: %v", kind, batches+1, err)
			}
			if batch.Kind != kind || batch.Missed != 0 || batch.RepairsQueued != 0 {
				t.Fatalf("production audit kind %d returned %+v; want no misses or repairs", kind, batch)
			}
			examined += batch.Examined
			if examined > expectedEntries {
				t.Fatalf("production audit kind %d examined %d entries; want exactly %d",
					kind, examined, expectedEntries)
			}
			if batch.CycleComplete {
				complete = true
				break
			}
		}
		if !complete || examined != expectedEntries {
			t.Fatalf("production audit kind %d completion=%v examined=%d; want completion after %d entries",
				kind, complete, examined, expectedEntries)
		}
		progress, err := result.repository.GetAuditProgress(ctx, kind)
		if err != nil {
			t.Fatalf("read durable audit progress kind %d: %v", kind, err)
		}
		if progress.LastComplete <= 0 || progress.LastMissed != 0 ||
			progress.CycleMissed != 0 || progress.CursorValid {
			t.Fatalf("durable audit progress kind %d = %+v; want completed clean cycle", kind, progress)
		}
	}

	offsets = result.source.Requests()
	if len(offsets) != 3 || offsets[0] != 0 || offsets[1] != prefix || offsets[2] != 0 {
		t.Fatalf("transfer and remote-audit GET offsets=%v; want [0 %d 0]", offsets, prefix)
	}
	plan := result.admission.Plan()
	if plan.Workers != 1 || plan.Requests != 1 || plan.DataRequests != 1 {
		t.Fatalf("transfer admission plan workers=%d requests=%d data_requests=%d; want one each",
			plan.Workers, plan.Requests, plan.DataRequests)
	}
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		t.Fatalf("read Linux peak RSS observation: %v", err)
	}
	t.Logf("large stream bytes=%d source_bytes=%d published_bytes=%d source_sha256=%s published_sha256=%s durable_sha256=%s",
		size, sourceBytes, publishedBytes, hex.EncodeToString(sourceDigest),
		hex.EncodeToString(publishedDigest), hex.EncodeToString(result.entry.Digest))
	t.Logf("request offsets=%v (restart range=%d; remote audit starts at zero); plan workers=%d requests=%d data_requests=%d",
		offsets, prefix, plan.Workers, plan.Requests, plan.DataRequests)
	t.Logf("bounded-memory observation: Linux peak RSS=%d KiB, Go heap alloc=%d bytes, Go heap sys=%d bytes; includes in-process fixture, tests and race-detector overhead and is not an isolated transfer measurement",
		usage.Maxrss, memory.HeapAlloc, memory.HeapSys)
}

func hashLargeStream(reader io.Reader) ([]byte, int64, error) {
	hasher := sha256.New()
	buffer := make([]byte, 256<<10)
	count, err := io.CopyBuffer(hasher, reader, buffer)
	if err != nil {
		return nil, count, err
	}
	return hasher.Sum(nil), count, nil
}

func hashPublishedLargeStream(path string) ([]byte, int64, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, 0, err
	}
	info, statErr := file.Stat()
	if statErr != nil {
		closeErr := file.Close()
		return nil, 0, 0, fmt.Errorf("stat published file: %w", errors.Join(statErr, closeErr))
	}
	if !info.Mode().IsRegular() {
		closeErr := file.Close()
		return nil, 0, 0, fmt.Errorf("published path is not a regular file (close error: %v)", closeErr)
	}
	digest, count, hashErr := hashLargeStream(file)
	closeErr := file.Close()
	if hashErr != nil || closeErr != nil {
		return nil, count, info.Size(), fmt.Errorf("stream published file: %w", errors.Join(hashErr, closeErr))
	}
	return digest, count, info.Size(), nil
}
