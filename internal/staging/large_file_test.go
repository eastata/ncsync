package staging

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/resource"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

type largeFileStorage struct {
	files       map[string]*largeVirtualFile
	capacity    volume.Capacity
	capacityErr error
	openErr     error
}

func (s *largeFileStorage) EnsurePrivateDirectory(string) error { return nil }
func (s *largeFileStorage) OpenPrivateDirectory(string) (directory, error) {
	return nil, errors.New("unused")
}
func (s *largeFileStorage) Capacity() (volume.Capacity, error) { return s.capacity, s.capacityErr }
func (s *largeFileStorage) OpenFile(name string, flags int, _ os.FileMode) (file, error) {
	if s.openErr != nil {
		return nil, s.openErr
	}
	current := s.files[name]
	if current == nil {
		if flags&unix.O_CREAT == 0 {
			return nil, os.ErrNotExist
		}
		current = &largeVirtualFile{partial: -1}
		s.files[name] = current
	} else if flags&unix.O_EXCL != 0 {
		return nil, os.ErrExist
	}
	return current, nil
}
func (*largeFileStorage) Remove(string) error        { return nil }
func (*largeFileStorage) SyncDirectory(string) error { return nil }

type largeVirtualFile struct {
	size         int64
	position     int64
	prefix       []byte
	fail         map[string]error
	partial      int
	shortReadNil bool
	tailOverride bool
	tailOffset   int64
	tailByte     byte
	readCalls    int
	writeCalls   int
}

func (f *largeVirtualFile) ReadAt(dst []byte, offset int64) (int, error) {
	f.readCalls++
	if err := f.fail["read"]; err != nil {
		return 0, err
	}
	if offset < 0 || offset >= f.size {
		return 0, io.EOF
	}
	n := len(dst)
	if int64(n) > f.size-offset {
		n = int(f.size - offset)
	}
	for i := 0; i < n; i++ {
		at := offset + int64(i)
		if at < int64(len(f.prefix)) {
			dst[i] = f.prefix[at]
		} else {
			dst[i] = 0
		}
		if f.tailOverride && at == f.tailOffset {
			dst[i] = f.tailByte
		}
	}
	if n != len(dst) {
		if f.shortReadNil {
			return n, nil
		}
		return n, io.EOF
	}
	return n, nil
}
func (f *largeVirtualFile) Seek(offset int64, whence int) (int64, error) {
	if err := f.fail["seek"]; err != nil {
		return 0, err
	}
	switch whence {
	case io.SeekStart:
		f.position = offset
	case io.SeekCurrent:
		f.position += offset
	case io.SeekEnd:
		f.position = f.size + offset
	default:
		return 0, os.ErrInvalid
	}
	return f.position, nil
}
func (f *largeVirtualFile) Write(payload []byte) (int, error) {
	f.writeCalls++
	n := len(payload)
	if f.partial >= 0 && f.partial < n {
		n = f.partial
	}
	end := f.position + int64(n)
	if f.position >= 0 && f.position <= int64(len(f.prefix)) && end <= int64(len(f.prefix))+int64(n) {
		start := int(f.position)
		if end > int64(len(f.prefix)) {
			f.prefix = append(f.prefix, make([]byte, int(end)-len(f.prefix))...)
		}
		copy(f.prefix[start:int(end)], payload[:n])
	}
	f.position = end
	if end > f.size {
		f.size = end
	}
	return n, f.fail["write"]
}
func (f *largeVirtualFile) Truncate(size int64) error {
	if err := f.fail["truncate"]; err != nil {
		return err
	}
	f.size = size
	if size < int64(len(f.prefix)) {
		f.prefix = f.prefix[:int(size)]
	}
	return nil
}
func (f *largeVirtualFile) Sync() error { return f.fail["sync"] }
func (f *largeVirtualFile) Stat() (os.FileInfo, error) {
	if err := f.fail["stat"]; err != nil {
		return nil, err
	}
	return largeVirtualInfo{size: f.size}, nil
}
func (f *largeVirtualFile) Close() error { return f.fail["close"] }

type largeVirtualInfo struct{ size int64 }

func (i largeVirtualInfo) Name() string       { return "virtual" }
func (i largeVirtualInfo) Size() int64        { return i.size }
func (i largeVirtualInfo) Mode() os.FileMode  { return os.ModePerm | 0o600 }
func (i largeVirtualInfo) ModTime() time.Time { return time.Time{} }
func (i largeVirtualInfo) IsDir() bool        { return false }
func (i largeVirtualInfo) Sys() any           { return nil }

type largeCheckpoints struct {
	items     map[string]state.Checkpoint
	updateErr error
}

func (c *largeCheckpoints) CreateCheckpoint(_ context.Context, checkpoint state.Checkpoint) error {
	c.items[checkpoint.Path] = checkpoint
	return nil
}
func (c *largeCheckpoints) UpdateCheckpoint(_ context.Context, checkpoint state.Checkpoint) error {
	if c.updateErr != nil {
		return c.updateErr
	}
	c.items[checkpoint.Path] = checkpoint
	return nil
}
func (c *largeCheckpoints) GetCheckpoint(_ context.Context, path string) (state.Checkpoint, bool, error) {
	checkpoint, ok := c.items[path]
	return checkpoint, ok, nil
}
func (*largeCheckpoints) DeleteCheckpoint(context.Context, string, string) error { return nil }
func (*largeCheckpoints) HasCheckpointArtifact(context.Context, string) (bool, error) {
	return false, nil
}
func (*largeCheckpoints) ReclaimableCheckpointsPage(context.Context, int64, state.CheckpointReclaimCursor, int) ([]state.Checkpoint, state.CheckpointReclaimCursor, bool, error) {
	return nil, state.CheckpointReclaimCursor{}, true, nil
}
func (*largeCheckpoints) DeleteAbandonedCheckpoint(context.Context, state.Checkpoint, int64) (bool, error) {
	return false, nil
}

func newLargeTestManager(t *testing.T) (*Manager, *largeFileStorage, *largeCheckpoints) {
	t.Helper()
	plan, err := resource.Derive(resource.Requested{WorkerLimit: 2}, resource.Host{CPUs: 2, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	store := &largeFileStorage{
		files: make(map[string]*largeVirtualFile),
		capacity: volume.Capacity{
			AvailableBytes: math.MaxInt64, AvailableInodes: math.MaxInt64,
		},
	}
	checkpoints := &largeCheckpoints{items: make(map[string]state.Checkpoint)}
	manager, err := newManager(store, checkpoints, resource.NewAdmission(plan), Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	if err != nil {
		t.Fatal(err)
	}
	return manager, store, checkpoints
}

type realSmallFileStorage struct{ root string }

func (s realSmallFileStorage) EnsurePrivateDirectory(name string) error {
	return os.MkdirAll(filepath.Join(s.root, filepath.FromSlash(name)), 0o700)
}
func (s realSmallFileStorage) OpenPrivateDirectory(string) (directory, error) {
	return nil, errors.New("unused")
}
func (s realSmallFileStorage) Capacity() (volume.Capacity, error) {
	return volume.Capacity{AvailableBytes: math.MaxInt64, AvailableInodes: math.MaxInt64}, nil
}
func (s realSmallFileStorage) OpenFile(name string, flags int, mode os.FileMode) (file, error) {
	return os.OpenFile(filepath.Join(s.root, filepath.FromSlash(name)), flags, mode)
}
func (s realSmallFileStorage) Remove(name string) error {
	return os.Remove(filepath.Join(s.root, filepath.FromSlash(name)))
}
func (s realSmallFileStorage) SyncDirectory(name string) error {
	dir, err := os.Open(filepath.Join(s.root, filepath.FromSlash(name)))
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func newRealSmallTestManager(t *testing.T) (*Manager, *largeCheckpoints) {
	t.Helper()
	plan, err := resource.Derive(resource.Requested{WorkerLimit: 2}, resource.Host{CPUs: 2, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	checkpoints := &largeCheckpoints{items: make(map[string]state.Checkpoint)}
	manager, err := newManager(realSmallFileStorage{root: t.TempDir()}, checkpoints, resource.NewAdmission(plan),
		Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	if err != nil {
		t.Fatal(err)
	}
	return manager, checkpoints
}

func TestStagingLargeFileLifecycle(t *testing.T) {
	const (
		fourGiB    = int64(1 << 32)
		fortyOneGB = int64(41_690_460_664)
	)
	for _, size := range []int64{fourGiB - 1, fourGiB, fourGiB + 1, fortyOneGB} {
		t.Run(strconv.FormatInt(size, 10), func(t *testing.T) {
			manager, _, _ := newLargeTestManager(t)
			artifact, err := manager.Create(context.Background(), Owner{Path: "/large", SourceIdentity: "source"}, size)
			if err != nil {
				t.Fatalf("Create(%d): %v", size, err)
			}
			if manager.reservedBytes != size {
				t.Fatalf("reserved bytes = %d, want %d", manager.reservedBytes, size)
			}
			if err := artifact.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}

	t.Run("MaxInt64 owned extent", func(t *testing.T) {
		manager, store, checkpoints := newLargeTestManager(t)
		name := stagingPrefix + "abcdef0123456789abcdef0123456789"
		checkpoints.items["/max"] = state.Checkpoint{Path: "/max", SourceIdentity: "src", ArtifactRef: name, Offset: math.MaxInt64}
		store.files[name] = &largeVirtualFile{size: math.MaxInt64}
		artifact, err := manager.OpenOwned(context.Background(), "/max")
		if err != nil {
			t.Fatalf("OpenOwned(MaxInt64): %v", err)
		}
		if err := artifact.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Create(context.Background(), Owner{Path: "/too-large-capacity", SourceIdentity: "src"}, math.MaxInt64); !errors.Is(err, ErrCapacity) {
			t.Fatalf("Create(MaxInt64) error = %v, want bounded-capacity failure rather than payload ceiling", err)
		}
	})

	t.Run("checked write and read extents", func(t *testing.T) {
		manager, _, _ := newLargeTestManager(t)
		virtual := &largeVirtualFile{size: math.MaxInt64 - 1, position: math.MaxInt64 - 1, partial: -1}
		reservation, err := manager.reserve(context.Background(), 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		artifact := &Artifact{manager: manager, name: stagingPrefix + "0123456789abcdef0123456789abcdef", file: virtual, reservation: reservation,
			offset: math.MaxInt64 - 1, reservedThrough: math.MaxInt64, writable: true}
		if n, err := artifact.Write(context.Background(), []byte("x")); n != 1 || err != nil {
			t.Fatalf("last valid byte write = %d, %v", n, err)
		}
		before := virtual.writeCalls
		artifact.offset = math.MaxInt64
		artifact.checkpointedOffset = math.MaxInt64
		if _, err := artifact.Write(context.Background(), []byte("x")); err == nil || !strings.Contains(err.Error(), "extent") {
			t.Fatalf("overflow write error = %v, want checked extent", err)
		}
		if virtual.writeCalls != before {
			t.Fatal("overflowing write reached filesystem")
		}
		artifact.readOffset = math.MaxInt64
		before = virtual.readCalls
		if n, err := artifact.Read(make([]byte, 1)); n != 0 || err != io.EOF {
			t.Fatalf("read at checkpoint end = %d, %v; want exact EOF", n, err)
		}
		if virtual.readCalls != before {
			t.Fatal("read at checkpoint end reached filesystem")
		}
		reservation.Close()
	})

	t.Run("real prefix checkpoint and remaining reservation", func(t *testing.T) {
		manager, store, _ := newLargeTestManager(t)
		owner := Owner{Path: "/prefix", SourceIdentity: "version", Validator: "etag"}
		artifact, err := manager.Create(context.Background(), owner, 9)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := artifact.Write(context.Background(), []byte("prefix")); n != 6 || err != nil {
			t.Fatalf("write prefix = %d, %v", n, err)
		}
		digest := sha256.Sum256([]byte("prefix"))
		if err := artifact.SyncCheckpoint(context.Background(), digest[:]); err != nil {
			t.Fatal(err)
		}
		if manager.reservedBytes != 3 {
			t.Fatalf("after prefix checkpoint reserved=%d, want remaining three bytes", manager.reservedBytes)
		}
		name := artifact.Ref()
		if err := artifact.Close(); err != nil {
			t.Fatal(err)
		}
		reopened, err := manager.ResumeOwned(context.Background(), owner, 9)
		if err != nil {
			t.Fatal(err)
		}
		if manager.reservedBytes != 3 {
			t.Fatalf("resume reserved=%d, want only three remaining bytes", manager.reservedBytes)
		}
		got := make([]byte, 6)
		if n, err := reopened.Read(got); n != 6 || err != nil || string(got) != "prefix" {
			t.Fatalf("verified prefix read = %q, %d, %v", got, n, err)
		}
		if n, err := reopened.Write(context.Background(), []byte("end")); n != 3 || err != nil {
			t.Fatalf("write suffix = %d, %v", n, err)
		}
		if err := reopened.SyncCheckpoint(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if manager.reservedBytes != 0 {
			t.Fatalf("final checkpoint left %d reserved bytes", manager.reservedBytes)
		}
		if got := string(store.files[name].prefix); got != "prefixend" {
			t.Fatalf("materialized bytes = %q", got)
		}
		if err := reopened.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("owner digest and truncated prefix are rejected", func(t *testing.T) {
		for _, mode := range []string{"owner", "digest", "short prefix"} {
			t.Run(mode, func(t *testing.T) {
				manager, store, checkpoints := newLargeTestManager(t)
				name := stagingPrefix + "44444444444444444444444444444444"
				data := []byte("abc")
				digest := sha256.Sum256(data)
				checkpoints.items["/resume"] = state.Checkpoint{
					Path: "/resume", SourceIdentity: "source", ArtifactRef: name, Offset: 3, Digest: append([]byte(nil), digest[:]...),
				}
				store.files[name] = &largeVirtualFile{size: 3, prefix: append([]byte(nil), data...), partial: -1}
				owner := Owner{Path: "/resume", SourceIdentity: "source"}
				switch mode {
				case "owner":
					owner.SourceIdentity = "different"
				case "digest":
					checkpoints.items["/resume"] = state.Checkpoint{Path: "/resume", SourceIdentity: "source", ArtifactRef: name, Offset: 3, Digest: make([]byte, sha256.Size)}
				case "short prefix":
					store.files[name].size = 2
					store.files[name].prefix = []byte("ab")
				}
				if artifact, err := manager.ResumeOwned(context.Background(), owner, 3); artifact != nil || !errors.Is(err, ErrArtifact) {
					t.Fatalf("ResumeOwned rejection = (%v, %v), want ErrArtifact", artifact, err)
				}
			})
		}
	})

	t.Run("uncheckpointed tail is truncated and only remainder reserved", func(t *testing.T) {
		manager, store, checkpoints := newLargeTestManager(t)
		name := stagingPrefix + "55555555555555555555555555555555"
		digest := sha256.Sum256([]byte("a"))
		checkpoints.items["/tail"] = state.Checkpoint{
			Path: "/tail", SourceIdentity: "src", ArtifactRef: name, Offset: 1, Digest: append([]byte(nil), digest[:]...),
		}
		virtual := &largeVirtualFile{size: 2, prefix: []byte("ab"), partial: -1}
		store.files[name] = virtual
		artifact, err := manager.ResumeOwned(context.Background(), Owner{Path: "/tail", SourceIdentity: "src"}, 3)
		if err != nil {
			t.Fatalf("ResumeOwned with uncheckpointed tail: %v", err)
		}
		if virtual.size != 1 || string(virtual.prefix) != "a" {
			t.Fatalf("tail after resume = %q, size %d; want checkpointed prefix only", virtual.prefix, virtual.size)
		}
		if manager.reservedBytes != 2 {
			t.Fatalf("resume reserved %d bytes, want only two remaining bytes", manager.reservedBytes)
		}
		if err := artifact.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("empty and final resume need no reservation", func(t *testing.T) {
		for _, offset := range []int64{0, 3} {
			manager, store, checkpoints := newLargeTestManager(t)
			name := stagingPrefix + "11111111111111111111111111111111"
			data := []byte("abc")
			digest := sha256.Sum256(data[:offset])
			checkpoints.items["/resume"] = state.Checkpoint{Path: "/resume", SourceIdentity: "src", ArtifactRef: name, Offset: offset, Digest: append([]byte(nil), digest[:]...)}
			store.files[name] = &largeVirtualFile{size: offset, prefix: append([]byte(nil), data[:offset]...), partial: -1}
			artifact, err := manager.ResumeOwned(context.Background(), Owner{Path: "/resume", SourceIdentity: "src"}, offset)
			if err != nil {
				t.Fatalf("ResumeOwned(%d): %v", offset, err)
			}
			if artifact.reservation != nil || manager.reservedBytes != 0 {
				t.Fatalf("final/empty resume created reservation: %#v bytes=%d", artifact.reservation, manager.reservedBytes)
			}
			if err := artifact.Close(); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestStagingFilesystemFailures(t *testing.T) {
	t.Run("create failures retain owner extent and cause", func(t *testing.T) {
		for _, scenario := range []struct {
			name  string
			cause error
			set   func(*largeFileStorage, error)
		}{
			{name: "capacity", cause: unix.ENOSPC, set: func(store *largeFileStorage, err error) { store.capacityErr = err }},
			{name: "open", cause: unix.EACCES, set: func(store *largeFileStorage, err error) { store.openErr = err }},
		} {
			t.Run(scenario.name, func(t *testing.T) {
				manager, store, _ := newLargeTestManager(t)
				scenario.set(store, scenario.cause)
				owner := Owner{Path: `folder/"quoted"`, SourceIdentity: "source"}
				artifact, err := manager.Create(context.Background(), owner, 42)
				if artifact != nil || !errors.Is(err, scenario.cause) ||
					!strings.Contains(err.Error(), `owner "folder/\"quoted\""`) ||
					!strings.Contains(err.Error(), "[0,42)") {
					t.Fatalf("Create failure = (%v, %v), want wrapped cause and owner extent", artifact, err)
				}
				if manager.reservedBytes != 0 {
					t.Fatalf("failed Create retained %d reserved bytes", manager.reservedBytes)
				}
			})
		}
	})

	t.Run("write causes retain context and partial count", func(t *testing.T) {
		for _, cause := range []error{unix.EFBIG, unix.ENOSPC, unix.EDQUOT, unix.EACCES, unix.EPERM, unix.EIO} {
			manager, _, _ := newLargeTestManager(t)
			artifact, err := manager.Create(context.Background(), Owner{Path: "/fault", SourceIdentity: "src"}, 4)
			if err != nil {
				t.Fatal(err)
			}
			virtual := artifact.file.(*largeVirtualFile)
			virtual.fail = map[string]error{"write": cause}
			virtual.partial = 2
			n, err := artifact.Write(context.Background(), []byte("data"))
			if n != 2 || !errors.Is(err, cause) || !strings.Contains(err.Error(), `owner "/fault"`) || !strings.Contains(err.Error(), "[0,4)") {
				t.Fatalf("partial write cause %v lost count or context: n=%d err=%v", cause, n, err)
			}
			virtual.fail = nil
			virtual.partial = 2
			if n, err := artifact.Write(context.Background(), []byte("data")); n != 2 || !errors.Is(err, io.ErrShortWrite) ||
				!strings.Contains(err.Error(), "[2,6)") {
				t.Fatalf("partial write at nonzero offset = %d, %v", n, err)
			}
			if err := artifact.Close(); err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("checkpoint barriers retain claims until both barriers pass", func(t *testing.T) {
		manager, _, checkpoints := newLargeTestManager(t)
		artifact, err := manager.Create(context.Background(), Owner{Path: "/barrier", SourceIdentity: "src"}, 4)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := artifact.Write(context.Background(), []byte("data")); err != nil {
			t.Fatal(err)
		}
		virtual := artifact.file.(*largeVirtualFile)
		virtual.fail = map[string]error{"sync": unix.EIO}
		if err := artifact.SyncCheckpoint(context.Background(), nil); !errors.Is(err, unix.EIO) || !strings.Contains(err.Error(), `owner "/barrier"`) || !strings.Contains(err.Error(), "[0,4)") {
			t.Fatalf("sync failure = %v", err)
		}
		if manager.reservedBytes != 4 {
			t.Fatalf("sync failure consumed claims: %d", manager.reservedBytes)
		}
		virtual.fail = nil
		checkpoints.updateErr = unix.ENOSPC
		if err := artifact.SyncCheckpoint(context.Background(), nil); !errors.Is(err, unix.ENOSPC) {
			t.Fatalf("DB failure = %v", err)
		}
		if manager.reservedBytes != 4 {
			t.Fatalf("DB failure consumed claims: %d", manager.reservedBytes)
		}
		if checkpoint := checkpoints.items["/barrier"]; checkpoint.Offset != 0 {
			t.Fatalf("failed barrier advanced checkpoint to %d", checkpoint.Offset)
		}
		checkpoints.updateErr = nil
		if err := artifact.SyncCheckpoint(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if manager.reservedBytes != 0 || checkpoints.items["/barrier"].Offset != 4 {
			t.Fatalf("successful barrier reservation=%d checkpoint=%d", manager.reservedBytes, checkpoints.items["/barrier"].Offset)
		}
		if err := artifact.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("truncate seek read sync close and cancellation errors", func(t *testing.T) {
		manager, store, checkpoints := newLargeTestManager(t)
		name := stagingPrefix + "22222222222222222222222222222222"
		tailDigest := sha256.Sum256([]byte("a"))
		checkpoints.items["/tail"] = state.Checkpoint{Path: "/tail", SourceIdentity: "src", ArtifactRef: name, Offset: 1, Digest: append([]byte(nil), tailDigest[:]...)}
		virtual := &largeVirtualFile{size: 2, prefix: []byte("ab"), partial: -1, fail: map[string]error{"truncate": unix.EIO}}
		store.files[name] = virtual
		if _, err := manager.ResumeOwned(context.Background(), Owner{Path: "/tail", SourceIdentity: "src"}, 3); !errors.Is(err, unix.EIO) || !strings.Contains(err.Error(), "truncate") || !strings.Contains(err.Error(), `owner "/tail"`) || !strings.Contains(err.Error(), "[1,2)") {
			t.Fatalf("truncate failure = %v", err)
		}
		virtual.fail = map[string]error{"seek": unix.EIO}
		virtual.size = 1
		virtual.prefix = []byte("a")
		if _, err := manager.ResumeOwned(context.Background(), Owner{Path: "/tail", SourceIdentity: "src"}, 3); !errors.Is(err, unix.EIO) || !strings.Contains(err.Error(), "seek") || !strings.Contains(err.Error(), `owner "/tail"`) || !strings.Contains(err.Error(), "[1,1)") {
			t.Fatalf("seek failure = %v", err)
		}
		virtual.fail = map[string]error{"sync": unix.EIO}
		virtual.size = 2
		virtual.prefix = []byte("ab")
		if _, err := manager.ResumeOwned(context.Background(), Owner{Path: "/tail", SourceIdentity: "src"}, 3); !errors.Is(err, unix.EIO) || !strings.Contains(err.Error(), "sync") || !strings.Contains(err.Error(), `owner "/tail"`) || !strings.Contains(err.Error(), "[0,1)") {
			t.Fatalf("tail sync failure = %v", err)
		}
		if checkpoint := checkpoints.items["/tail"]; checkpoint.Offset != 1 {
			t.Fatalf("failed tail sync advanced durable checkpoint to %d", checkpoint.Offset)
		}
		virtual.fail = map[string]error{"read": unix.EIO}
		virtual.size = 1
		virtual.prefix = []byte("a")
		if _, err := manager.ResumeOwned(context.Background(), Owner{Path: "/tail", SourceIdentity: "src"}, 3); !errors.Is(err, unix.EIO) || !strings.Contains(err.Error(), "read") || !strings.Contains(err.Error(), `owner "/tail"`) || !strings.Contains(err.Error(), "[0,1)") {
			t.Fatalf("prefix read failure = %v", err)
		}
		virtual.fail = nil
		artifact, err := manager.Create(context.Background(), Owner{Path: "/close", SourceIdentity: "src"}, 1)
		if err != nil {
			t.Fatal(err)
		}
		virtual = artifact.file.(*largeVirtualFile)
		virtual.fail = map[string]error{"close": unix.EIO}
		if err := artifact.Close(); !errors.Is(err, unix.EIO) || !strings.Contains(err.Error(), `owner "/close"`) || !strings.Contains(err.Error(), "close") || !strings.Contains(err.Error(), "[0,0)") {
			t.Fatalf("close failure = %v", err)
		}

		manager, store, checkpoints = newLargeTestManager(t)
		name = stagingPrefix + "33333333333333333333333333333333"
		cancelDigest := sha256.Sum256([]byte("a"))
		checkpoints.items["/cancel"] = state.Checkpoint{Path: "/cancel", SourceIdentity: "src", ArtifactRef: name, Offset: 1, Digest: append([]byte(nil), cancelDigest[:]...)}
		store.files[name] = &largeVirtualFile{size: 1, prefix: []byte("a"), partial: -1}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := manager.ResumeOwned(ctx, Owner{Path: "/cancel", SourceIdentity: "src"}, 3); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled resume = %v", err)
		}
		if manager.reservedBytes != 0 {
			t.Fatalf("canceled resume reserved bytes: %d", manager.reservedBytes)
		}
	})

	t.Run("joined EOF and read failure are not collapsed", func(t *testing.T) {
		manager, _, _ := newLargeTestManager(t)
		artifact, err := manager.Create(context.Background(), Owner{Path: "/joined-read", SourceIdentity: "src"}, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := artifact.Write(context.Background(), []byte("x")); err != nil {
			t.Fatal(err)
		}
		if err := artifact.SyncCheckpoint(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		virtual := artifact.file.(*largeVirtualFile)
		virtual.fail = map[string]error{"read": errors.Join(io.EOF, unix.EIO)}
		n, readErr := artifact.Read(make([]byte, 1))
		if n != 0 || readErr == io.EOF || !errors.Is(readErr, unix.EIO) {
			t.Fatalf("joined read failure = %d, %v; want non-sentinel error retaining EIO", n, readErr)
		}
		if err := artifact.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestStagingMaxInt64ReaderEOF(t *testing.T) {
	manager, store, checkpoints := newLargeTestManager(t)
	name := stagingPrefix + "abcdefabcdefabcdefabcdefabcdefab"
	checkpoints.items["/max-reader"] = state.Checkpoint{
		Path: "/max-reader", SourceIdentity: "src", ArtifactRef: name, Offset: math.MaxInt64,
	}
	virtual := &largeVirtualFile{
		size: math.MaxInt64, tailOverride: true, tailOffset: math.MaxInt64 - 1, tailByte: 'z',
	}
	store.files[name] = virtual
	artifact, err := manager.OpenOwned(context.Background(), "/max-reader")
	if err != nil {
		t.Fatalf("OpenOwned(MaxInt64): %v", err)
	}
	artifact.readOffset = math.MaxInt64 - 1
	buffer := make([]byte, 8)
	if n, err := artifact.Read(buffer); n != 1 || err != nil || buffer[0] != 'z' {
		t.Fatalf("last-byte read = %q, %d, %v; want z, 1, nil", buffer[:1], n, err)
	}
	if artifact.readOffset != math.MaxInt64 {
		t.Fatalf("read offset = %d, want MaxInt64", artifact.readOffset)
	}
	calls := virtual.readCalls
	for i := 0; i < 2; i++ {
		if n, err := artifact.Read(buffer); n != 0 || err != io.EOF {
			t.Fatalf("read at MaxInt64 (iteration %d) = %d, %v; want exact EOF", i, n, err)
		}
	}
	if virtual.readCalls != calls {
		t.Fatalf("EOF reads reached backing storage: calls %d -> %d", calls, virtual.readCalls)
	}
	if n, err := artifact.Read(nil); n != 0 || err != nil {
		t.Fatalf("zero-length read at EOF = %d, %v; want (0, nil)", n, err)
	}
	if virtual.readCalls != calls {
		t.Fatal("zero-length read reached backing storage")
	}
	artifact.readOffset = -1
	if n, err := artifact.Read(nil); n != 0 || err == nil {
		t.Fatalf("zero-length read with negative offset = %d, %v; want offset error", n, err)
	}
	artifact.readOffset = math.MaxInt64
	artifact.checkpointedOffset--
	artifact.offset--
	if n, err := artifact.Read(nil); n != 0 || err == nil {
		t.Fatalf("zero-length read beyond checkpoint = %d, %v; want offset error", n, err)
	}
	artifact.checkpointedOffset++
	artifact.offset++
	artifact.readOffset = math.MaxInt64
	artifact.offset--
	if n, err := artifact.Read(nil); n != 0 || err == nil || !strings.Contains(err.Error(), "checkpointed") {
		t.Fatalf("zero-length read with uncheckpointed bytes = %d, %v", n, err)
	}
	artifact.offset++
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	if n, err := artifact.Read(nil); n != 0 || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("zero-length read after close = %d, %v; want closed error", n, err)
	}
	if virtual.readCalls != calls {
		t.Fatal("invalid or zero-length reads reached backing storage")
	}

	for _, scenario := range []struct {
		name         string
		shortReadNil bool
	}{
		{name: "early EOF"},
		{name: "short read without error", shortReadNil: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			manager, store, checkpoints := newLargeTestManager(t)
			name := stagingPrefix + "0123456789abcdef0123456789abcdef"
			checkpoints.items["/truncated"] = state.Checkpoint{
				Path: "/truncated", SourceIdentity: "src", ArtifactRef: name, Offset: 4,
			}
			backing := &largeVirtualFile{size: 4}
			store.files[name] = backing
			reader, err := manager.OpenOwned(context.Background(), "/truncated")
			if err != nil {
				t.Fatal(err)
			}
			backing.size = 2
			backing.shortReadNil = scenario.shortReadNil
			if n, err := reader.Read(make([]byte, 4)); n != 2 || !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("truncated read = %d, %v; want unexpected EOF", n, err)
			}
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}

	t.Run("joined EOF and EIO", func(t *testing.T) {
		manager, store, checkpoints := newLargeTestManager(t)
		name := stagingPrefix + "11111111111111111111111111111111"
		checkpoints.items["/joined"] = state.Checkpoint{
			Path: "/joined", SourceIdentity: "src", ArtifactRef: name, Offset: 1,
		}
		backing := &largeVirtualFile{size: 1}
		store.files[name] = backing
		reader, err := manager.OpenOwned(context.Background(), "/joined")
		if err != nil {
			t.Fatal(err)
		}
		backing.fail = map[string]error{"read": errors.Join(io.EOF, unix.EIO)}
		if n, err := reader.Read(make([]byte, 1)); n != 0 || err == io.EOF || !errors.Is(err, unix.EIO) {
			t.Fatalf("joined EOF/EIO read = %d, %v; want wrapped EIO", n, err)
		}
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestStagingRealFileIOReaderContract(t *testing.T) {
	manager, _ := newRealSmallTestManager(t)
	owner := Owner{Path: "folder/file", SourceIdentity: "version"}
	artifact, err := manager.Create(context.Background(), owner, 9)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := artifact.Write(context.Background(), []byte("prefix")); n != 6 || err != nil {
		t.Fatalf("write real prefix = %d, %v", n, err)
	}
	digest := sha256.Sum256([]byte("prefix"))
	if err := artifact.SyncCheckpoint(context.Background(), digest[:]); err != nil {
		t.Fatal(err)
	}
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	resumed, err := manager.ResumeOwned(context.Background(), owner, 9)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := resumed.Write(context.Background(), []byte("end")); n != 3 || err != nil {
		t.Fatalf("write real suffix = %d, %v", n, err)
	}
	if err := resumed.SyncCheckpoint(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if err := resumed.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := manager.OpenOwned(context.Background(), owner.Path)
	if err != nil {
		t.Fatal(err)
	}
	var copied strings.Builder
	if n, err := io.Copy(&copied, reader); n != 9 || err != nil || copied.String() != "prefixend" {
		t.Fatalf("io.Copy = %q, %d, %v", copied.String(), n, err)
	}
	if n, err := reader.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Fatalf("exact EOF = %d, %v; want (0, io.EOF)", n, err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStagingRealPrefixResumeLargeExtent(t *testing.T) {
	const expected = int64(1<<32 + 1)
	manager, _ := newRealSmallTestManager(t)
	owner := Owner{Path: "large/prefix", SourceIdentity: "version"}
	artifact, err := manager.Create(context.Background(), owner, expected)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := artifact.Write(context.Background(), []byte("prefix")); n != 6 || err != nil {
		t.Fatalf("write real prefix = %d, %v", n, err)
	}
	digest := sha256.Sum256([]byte("prefix"))
	if err := artifact.SyncCheckpoint(context.Background(), digest[:]); err != nil {
		t.Fatal(err)
	}
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	resumed, err := manager.ResumeOwned(context.Background(), owner, expected)
	if err != nil {
		t.Fatal(err)
	}
	if manager.reservedBytes != expected-6 {
		t.Fatalf("large resume reserved %d, want %d remaining bytes", manager.reservedBytes, expected-6)
	}
	info, err := resumed.file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 6 {
		t.Fatalf("real file size after prefix verification = %d, want only six materialized bytes", info.Size())
	}
	if err := resumed.Close(); err != nil {
		t.Fatal(err)
	}
	if manager.reservedBytes != 0 {
		t.Fatalf("closing resumed artifact retained %d reserved bytes", manager.reservedBytes)
	}
}
