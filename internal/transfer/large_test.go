package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
)

// This opt-in test exercises actual 4-GiB HTTP I/O, durable-prefix restart,
// whole-object checksum and replacement without allocating a payload-sized buffer.
func TestRealFourGiBTransferResumeAndReplacement(t *testing.T) {
	if os.Getenv("NCSYNC_LARGE_TRANSFER") != "1" {
		t.Skip("set NCSYNC_LARGE_TRANSFER=1 to run the disk/network 4-GiB fixture")
	}
	const size int64 = 4 << 30
	const interruptedAt int64 = 2 << 30
	block := make([]byte, transferBufferBytes)
	for index := range block {
		block[index] = byte((index*31 + 17) % 251)
	}
	expectedHash := sha256.New()
	for written := int64(0); written < size; written += int64(len(block)) {
		_, _ = expectedHash.Write(block)
	}
	checksum := hex.EncodeToString(expectedHash.Sum(nil))
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("ETag", `"four-gib-v1"`)
		if requests == 1 {
			w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
			writePattern(t, w, block, interruptedAt)
			return // declared body is intentionally interrupted at the 2-GiB checkpoint
		}
		if got := r.Header.Get("Range"); got != fmt.Sprintf("bytes=%d-", interruptedAt) {
			t.Errorf("resume Range = %q", got)
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", interruptedAt, size-1, size))
		w.Header().Set("Content-Length", strconv.FormatInt(size-interruptedAt, 10))
		w.WriteHeader(http.StatusPartialContent)
		writePatternOffset(t, w, block, interruptedAt, size)
	}))
	defer server.Close()

	root := t.TempDir()
	repo := &testRepository{checkpoints: make(map[string]state.Checkpoint), identity: state.Identity{
		MirrorID: "mirror-four-gib", SourceURL: "https://cloud.invalid", Account: "large-fixture", RemoteRoot: "root",
	}}
	oldContent := []byte("previous complete object")
	if err := os.WriteFile(filepath.Join(root, "published.bin"), oldContent, 0o600); err != nil {
		t.Fatal(err)
	}
	stager, err := newDiskStager(root, repo)
	if err != nil {
		t.Fatal(err)
	}
	publisher := &diskPublisher{root: root, stager: stager, repo: repo}
	newSession := func() *Transferer {
		admission := resource.NewAdmission(resource.Plan{Workers: 1, MemoryReservations: 1 << 20, StagingBytes: 4 << 30,
			StagingInodes: 2, Requests: 1, DataRequests: 1, Sockets: 1, Descriptors: 64, Queue: 2})
		client, err := dav.New(dav.Options{BaseURL: server.URL, User: "large-fixture", Password: "fixture", IdleTimeout: 30 * time.Second, Admission: admission})
		if err != nil {
			t.Fatal(err)
		}
		transferer, err := New(client, repo, stager, publisher, Options{Admission: admission})
		if err != nil {
			t.Fatal(err)
		}
		return transferer
	}
	entry := state.Entry{Path: "large-4gib.bin", Kind: state.EntryFile, Validator: `"four-gib-v1"`,
		RemoteSize: size, RemoteSizeKnown: true, RemoteChecksum: "SHA256:" + checksum}
	if err := newSession().Process(context.Background(), entry); err == nil {
		t.Fatal("intentionally truncated 4-GiB response unexpectedly completed")
	}
	checkpoint, found, err := repo.GetCheckpoint(context.Background(), entry.Path)
	if err != nil || !found || checkpoint.Offset != interruptedAt {
		t.Fatalf("durable restart point = %+v, found=%v, err=%v", checkpoint, found, err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "published.bin")); err != nil || !bytes.Equal(got, oldContent) {
		t.Fatalf("interrupted transfer changed prior destination: %q err=%v", got, err)
	}
	// Reopen staging and the transfer/publisher owner to model a process restart.
	stager, err = newDiskStager(root, repo)
	if err != nil {
		t.Fatal(err)
	}
	publisher = &diskPublisher{root: root, stager: stager, repo: repo}
	if err := newSession().Process(context.Background(), entry); err != nil {
		t.Fatal(err)
	}
	if requests != 2 || publisher.size != size || publisher.checksum != checksum {
		t.Fatalf("transfer requests=%d published size=%d checksum=%s", requests, publisher.size, publisher.checksum)
	}
	if info, err := os.Stat(filepath.Join(root, "published.bin")); err != nil || info.Size() != size {
		t.Fatalf("replacement file stat=%v err=%v", info, err)
	}
	if _, found, err := repo.GetCheckpoint(context.Background(), entry.Path); err != nil || found {
		t.Fatalf("published checkpoint remains: found=%v err=%v", found, err)
	}
}

func writePattern(t *testing.T, writer io.Writer, pattern []byte, length int64) {
	t.Helper()
	writePatternOffset(t, writer, pattern, 0, length)
}

func writePatternOffset(t *testing.T, writer io.Writer, pattern []byte, offset, end int64) {
	t.Helper()
	for offset < end {
		count := int64(len(pattern))
		if remaining := end - offset; remaining < count {
			count = remaining
		}
		n, err := writer.Write(pattern[:int(count)])
		if err != nil || n != int(count) {
			t.Errorf("write generated response: n=%d err=%v", n, err)
			return
		}
		offset += int64(n)
	}
}

type diskStager struct {
	root string
	repo *testRepository
	next int
}

func newDiskStager(root string, repo *testRepository) (*diskStager, error) {
	directory := filepath.Join(root, "staging")
	if err := os.Mkdir(directory, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	return &diskStager{root: directory, repo: repo}, nil
}

func (s *diskStager) Create(_ context.Context, owner staging.Owner, _ int64) (Artifact, error) {
	s.next++
	ref := fmt.Sprintf("control/staging/%032x", s.next)
	file, err := os.OpenFile(filepath.Join(s.root, filepath.Base(ref)), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	checkpoint := state.Checkpoint{Path: owner.Path, SourceIdentity: owner.SourceIdentity, Validator: owner.Validator, ArtifactRef: ref}
	if err := s.repo.createCheckpoint(checkpoint); err != nil {
		return nil, errors.Join(err, file.Close(), os.Remove(filepath.Join(s.root, filepath.Base(ref))))
	}
	return &diskArtifact{file: file, checkpoint: checkpoint, repo: s.repo}, nil
}

func (s *diskStager) ResumeOwned(_ context.Context, owner staging.Owner, expectedSize int64) (Artifact, error) {
	checkpoint, exists, err := s.repo.GetCheckpoint(context.Background(), owner.Path)
	if err != nil || !exists || checkpoint.SourceIdentity != owner.SourceIdentity || checkpoint.Validator != owner.Validator || checkpoint.Offset < 0 || checkpoint.Offset > expectedSize {
		return nil, errors.Join(staging.ErrArtifact, err)
	}
	file, err := os.OpenFile(filepath.Join(s.root, filepath.Base(checkpoint.ArtifactRef)), os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || info.Size() < checkpoint.Offset {
		return nil, errors.Join(staging.ErrArtifact, err, file.Close())
	}
	hash := sha256.New()
	if _, err := io.CopyN(hash, file, checkpoint.Offset); err != nil {
		return nil, errors.Join(staging.ErrArtifact, err, file.Close())
	}
	if checkpoint.Offset > 0 && !bytes.Equal(hash.Sum(nil), checkpoint.Digest) {
		return nil, errors.Join(staging.ErrArtifact, file.Close())
	}
	if err := file.Truncate(checkpoint.Offset); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	if _, err := file.Seek(checkpoint.Offset, io.SeekStart); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return &diskArtifact{file: file, checkpoint: checkpoint, writeOffset: checkpoint.Offset, repo: s.repo}, nil
}

func (s *diskStager) DiscardOwned(_ context.Context, path string) error {
	checkpoint, exists, err := s.repo.GetCheckpoint(context.Background(), path)
	if err != nil || !exists {
		return errors.Join(err, os.ErrNotExist)
	}
	if err := os.Remove(filepath.Join(s.root, filepath.Base(checkpoint.ArtifactRef))); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return s.repo.deleteCheckpoint(path, checkpoint.ArtifactRef)
}

type diskArtifact struct {
	file        *os.File
	checkpoint  state.Checkpoint
	repo        *testRepository
	writeOffset int64
	readOffset  int64
}

func (a *diskArtifact) Ref() string { return a.checkpoint.ArtifactRef }

func (a *diskArtifact) Write(ctx context.Context, data []byte) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	n, err := a.file.Write(data)
	a.writeOffset += int64(n)
	return n, err
}

func (a *diskArtifact) Read(data []byte) (int, error) {
	n, err := a.file.ReadAt(data, a.readOffset)
	a.readOffset += int64(n)
	return n, err
}

func (a *diskArtifact) SyncCheckpoint(ctx context.Context, digest []byte) error {
	if err := a.file.Sync(); err != nil {
		return err
	}
	info, err := a.file.Stat()
	if err != nil || info.Size() != a.writeOffset {
		return errors.Join(errors.New("staged size differs from write offset"), err)
	}
	a.checkpoint.Offset = a.writeOffset
	a.checkpoint.Digest = append([]byte(nil), digest...)
	return a.repo.setCheckpoint(a.checkpoint)
}

func (a *diskArtifact) Close() error { return a.file.Close() }

type diskPublisher struct {
	root     string
	stager   *diskStager
	repo     *testRepository
	size     int64
	checksum string
}

func (p *diskPublisher) PublishFile(_ context.Context, entry state.Entry, ref string) error {
	file, err := os.Open(filepath.Join(p.stager.root, filepath.Base(ref)))
	if err != nil {
		return err
	}
	hash := sha256.New()
	info, statErr := file.Stat()
	_, copyErr := io.CopyBuffer(hash, file, make([]byte, transferBufferBytes))
	closeErr := file.Close()
	if err := errors.Join(statErr, copyErr, closeErr); err != nil {
		return err
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if info.Size() != entry.RemoteSize || actual != hex.EncodeToString(entry.Digest) {
		return errors.New("publisher rejected wrong 4-GiB staged bytes")
	}
	destination := filepath.Join(p.root, "published.bin")
	if err := os.Rename(filepath.Join(p.stager.root, filepath.Base(ref)), destination); err != nil {
		return err
	}
	p.size, p.checksum = info.Size(), actual
	return p.repo.deleteCheckpoint(entry.Path, ref)
}
