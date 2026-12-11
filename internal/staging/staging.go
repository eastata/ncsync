// Package staging owns opaque private replacement artifacts and their durable
// checkpoint references. It never mutates the remote mirror namespace.
package staging

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/resource"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

const (
	stagingDirectory = "control/staging"
	stagingPrefix    = stagingDirectory + "/"
	artifactIDBytes  = 16
)

var (
	ErrCapacity = errors.New("insufficient reserved service-volume capacity")
	ErrArtifact = errors.New("staging artifact is not owned by this checkpoint")
)

type file interface {
	ReadAt([]byte, int64) (int, error)
	Seek(int64, int) (int64, error)
	Write([]byte) (int, error)
	Truncate(int64) error
	Sync() error
	Stat() (os.FileInfo, error)
	Close() error
}

type directory interface {
	ReadDirPage(int64, int) ([]volume.DirectoryEntry, int64, bool, error)
	Close() error
}

type storage interface {
	EnsurePrivateDirectory(string) error
	OpenPrivateDirectory(string) (directory, error)
	Capacity() (volume.Capacity, error)
	OpenFile(string, int, os.FileMode) (file, error)
	Remove(string) error
	SyncDirectory(string) error
}

type checkpointStore interface {
	CreateCheckpoint(context.Context, state.Checkpoint) error
	UpdateCheckpoint(context.Context, state.Checkpoint) error
	GetCheckpoint(context.Context, string) (state.Checkpoint, bool, error)
	DeleteCheckpoint(context.Context, string, string) error
	HasCheckpointArtifact(context.Context, string) (bool, error)
	ReclaimableCheckpointsPage(context.Context, int64, state.CheckpointReclaimCursor, int) ([]state.Checkpoint, state.CheckpointReclaimCursor, bool, error)
	DeleteAbandonedCheckpoint(context.Context, state.Checkpoint, int64) (bool, error)
}

type guardedStorage struct{ guard *volume.Guard }

func (s guardedStorage) EnsurePrivateDirectory(name string) error {
	return s.guard.EnsurePrivateDirectory(name)
}

func (s guardedStorage) OpenPrivateDirectory(name string) (directory, error) {
	return s.guard.OpenPrivateDirectory(name)
}

func (s guardedStorage) Capacity() (volume.Capacity, error) { return s.guard.Capacity() }

func (s guardedStorage) OpenFile(name string, flags int, mode os.FileMode) (file, error) {
	return s.guard.OpenFile(name, flags, mode)
}

func (s guardedStorage) Remove(name string) error { return s.guard.Remove(name) }

func (s guardedStorage) SyncDirectory(name string) error { return s.guard.SyncDirectory(name) }

// Policy reserves capacity for index growth and recovery before
// replacement bytes or staging inodes are admitted. Values are explicit because
// the proposed 1-GiB/16-inode index floor still requires target-device validation.
type Policy struct {
	RecoveryBytes  int64
	RecoveryInodes int64
}

// Owner binds a private artifact to a remote path and its source-version
// evidence. The remote path is stored only in the repository, never in the name.
type Owner struct {
	Path           string
	SourceIdentity string
	Validator      string
}

// Manager serializes aggregate capacity decisions and uses the checkpoint table
// as the durable ownership index. Unreferenced files are never removed here.
type Manager struct {
	mu              sync.Mutex
	artifactMu      sync.Mutex
	storage         storage
	checkpoints     checkpointStore
	admission       *resource.Admission
	policy          Policy
	reservedBytes   int64
	reservedInodes  int64
	activeArtifacts map[string]int
}

// NewManager validates/creates the private staging namespace under a retained
// storage guard for the validated directory root. The guard and repository
// remain owned by the caller.
func NewManager(guard *volume.Guard, repository *state.Repository, admission *resource.Admission, policy Policy) (*Manager, error) {
	if guard == nil || repository == nil || admission == nil {
		return nil, errors.New("staging requires a validated storage guard, repository and shared admission")
	}
	return newManager(guardedStorage{guard: guard}, repository, admission, policy)
}

func newManager(storage storage, checkpoints checkpointStore, admission *resource.Admission, policy Policy) (*Manager, error) {
	if storage == nil || checkpoints == nil || admission == nil {
		return nil, errors.New("staging requires storage, checkpoint ownership and shared admission")
	}
	if policy.RecoveryBytes < 1 || policy.RecoveryInodes < 1 {
		return nil, errors.New("staging requires positive recovery byte and inode reserves")
	}
	if err := storage.EnsurePrivateDirectory(stagingDirectory); err != nil {
		return nil, fmt.Errorf("prepare private staging namespace: %w", err)
	}
	return &Manager{storage: storage, checkpoints: checkpoints, admission: admission, policy: policy, activeArtifacts: make(map[string]int)}, nil
}

// Create reserves aggregate bytes and one inode before durably recording the
// ownership reference and creating a fixed-length opaque private file.
func (m *Manager) Create(ctx context.Context, owner Owner, expectedBytes int64) (*Artifact, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if owner.Path == "" || owner.SourceIdentity == "" || len(owner.SourceIdentity) > 4096 || len(owner.Validator) > 4096 {
		return nil, errors.New("staging owner path or source identity is invalid")
	}
	if expectedBytes < 0 {
		return nil, errors.New("staged object size must be nonnegative")
	}
	reservation, err := m.reserve(ctx, expectedBytes, 1)
	if err != nil {
		return nil, fmt.Errorf("reserve staging capacity for owner %q extent [0,%d): %w", owner.Path, expectedBytes, err)
	}
	m.artifactMu.Lock()
	defer m.artifactMu.Unlock()
	for attempt := 0; attempt < 4; attempt++ {
		name, err := newArtifactName()
		if err != nil {
			reservation.Close()
			return nil, fmt.Errorf("generate opaque staging name: %w", err)
		}
		checkpoint := state.Checkpoint{
			Path: owner.Path, SourceIdentity: owner.SourceIdentity, Validator: owner.Validator,
			ArtifactRef: name,
		}
		if err := m.checkpoints.CreateCheckpoint(ctx, checkpoint); err != nil {
			reservation.Close()
			return nil, fmt.Errorf("record staging artifact ownership: %w", err)
		}
		if err := ctx.Err(); err != nil {
			deleteErr := m.checkpoints.DeleteCheckpoint(context.WithoutCancel(ctx), owner.Path, name)
			reservation.Close()
			return nil, errors.Join(err, deleteErr)
		}
		opened, err := m.storage.OpenFile(name, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) || errors.Is(err, unix.EEXIST) {
			if deleteErr := m.checkpoints.DeleteCheckpoint(ctx, owner.Path, name); deleteErr != nil {
				reservation.Close()
				return nil, errors.Join(fmt.Errorf("opaque staging name collision: %w", err), deleteErr)
			}
			continue
		}
		if err != nil {
			deleteErr := m.checkpoints.DeleteCheckpoint(context.WithoutCancel(ctx), owner.Path, name)
			reservation.Close()
			return nil, errors.Join(fmt.Errorf("create staging artifact for owner %q extent [0,%d): %w", owner.Path, expectedBytes, err), deleteErr)
		}
		artifact := &Artifact{manager: m, owner: owner, name: name, file: opened, reservation: reservation, reservedThrough: expectedBytes, writable: true}
		reservation.consumeInode()
		if err := m.storage.SyncDirectory(stagingDirectory); err != nil {
			return nil, errors.Join(fmt.Errorf("sync private staging namespace: %w", err), artifact.Close())
		}
		m.activateArtifactLocked(name)
		artifact.active = true
		return artifact, nil
	}
	reservation.Close()
	return nil, errors.New("could not allocate a unique opaque staging name")
}

func (m *Manager) activateArtifactLocked(name string) {
	m.activeArtifacts[name]++
}

func (m *Manager) releaseArtifact(name string) {
	m.artifactMu.Lock()
	m.releaseArtifactLocked(name)
	m.artifactMu.Unlock()
}

func (m *Manager) releaseArtifactLocked(name string) {
	if count := m.activeArtifacts[name]; count > 1 {
		m.activeArtifacts[name] = count - 1
	} else {
		delete(m.activeArtifacts, name)
	}
}

func newArtifactName() (string, error) {
	var id [artifactIDBytes]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return stagingPrefix + hex.EncodeToString(id[:]), nil
}

func validArtifactName(name string) bool {
	if len(name) != len(stagingPrefix)+artifactIDBytes*2 || !strings.HasPrefix(name, stagingPrefix) {
		return false
	}
	var decoded [artifactIDBytes]byte
	_, err := hex.Decode(decoded[:], []byte(name[len(stagingPrefix):]))
	return err == nil && hex.EncodeToString(decoded[:]) == name[len(stagingPrefix):]
}

// ReclaimOrphans inspects one bounded rotating page of the private staging
// namespace. It removes only aged canonical artifacts that have no durable
// checkpoint reference. The caller persists nextCursor after the namespace
// barrier; a crash before that point safely repeats the page.
func (m *Manager) ReclaimOrphans(ctx context.Context, cursor int64, cutoff time.Time, maxEntries int, maxBytes int64, maxInodes int64) (nextCursor int64, done bool, removedBytes, removedInodes int64, retErr error) {
	if cursor < 0 || maxEntries < 1 || maxEntries > 256 || maxBytes < 1 || maxInodes < 1 || cutoff.IsZero() {
		return 0, false, 0, 0, errors.New("staging reclamation cursor, age or budget is invalid")
	}
	if err := ctx.Err(); err != nil {
		return 0, false, 0, 0, err
	}
	m.artifactMu.Lock()
	defer m.artifactMu.Unlock()
	directory, err := m.storage.OpenPrivateDirectory(stagingDirectory)
	if err != nil {
		return 0, false, 0, 0, fmt.Errorf("open private staging namespace for reclamation: %w", err)
	}
	entries, position, done, readErr := directory.ReadDirPage(cursor, maxEntries)
	closeErr := directory.Close()
	if readErr != nil {
		return 0, false, 0, 0, errors.Join(fmt.Errorf("read private staging page: %w", readErr), closeErr)
	}
	if closeErr != nil {
		return 0, false, 0, 0, closeErr
	}
	if done {
		return 0, true, 0, 0, nil
	}
	processed := false
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return position, false, removedBytes, removedInodes, err
		}
		ref := stagingPrefix + entry.Name
		if !validArtifactName(ref) {
			continue
		}
		if m.activeArtifacts[ref] > 0 {
			continue
		}
		opened, err := m.storage.OpenFile(ref, unix.O_RDONLY, 0)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ELOOP) || errors.Is(err, fs.ErrPermission) {
			continue
		}
		if err != nil {
			return position, false, removedBytes, removedInodes, fmt.Errorf("inspect aged staging candidate: %w", err)
		}
		info, statErr := opened.Stat()
		closeErr := opened.Close()
		if statErr != nil || closeErr != nil {
			return position, false, removedBytes, removedInodes, errors.Join(fmt.Errorf("stat aged staging candidate: %w", statErr), closeErr)
		}
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || !info.ModTime().Before(cutoff) || info.Size() < 0 {
			continue
		}
		if removedInodes >= maxInodes {
			continue
		}
		overTarget := info.Size() > maxBytes-removedBytes
		if overTarget && processed {
			continue
		}
		referenced, err := m.checkpoints.HasCheckpointArtifact(ctx, ref)
		if err != nil {
			return position, false, removedBytes, removedInodes, fmt.Errorf("verify staging ownership before reclamation: %w", err)
		}
		if referenced {
			continue
		}
		if err := m.storage.Remove(ref); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return position, false, removedBytes, removedInodes, fmt.Errorf("remove aged unreferenced staging artifact: %w", err)
		}
		removedBytes += info.Size()
		removedInodes++
		processed = true
		if overTarget {
			break
		}
	}
	if removedInodes > 0 {
		if err := m.storage.SyncDirectory(stagingDirectory); err != nil {
			return cursor, false, removedBytes, removedInodes, fmt.Errorf("sync reclaimed staging namespace: %w", err)
		}
	}
	return position, false, removedBytes, removedInodes, nil
}

// ReclaimAbandonedCheckpoints removes aged, inactive checkpoint ownership and
// its exact staging object. The checkpoint transaction is removed before the
// unlink, so a crash can leave only an unowned orphan for the age-based sweeper.
func (m *Manager) ReclaimAbandonedCheckpoints(ctx context.Context, cursor state.CheckpointReclaimCursor, cutoffNS int64, maxEntries int, maxBytes int64, maxInodes int64) (next state.CheckpointReclaimCursor, done bool, removedBytes, removedInodes int64, retErr error) {
	if cutoffNS < 0 || maxEntries < 1 || maxEntries > 256 || maxBytes < 1 || maxInodes < 1 || cursor.Valid && (cursor.AfterPath == "" || len(cursor.AfterPath) > 4096) || !cursor.Valid && cursor.AfterPath != "" {
		return state.CheckpointReclaimCursor{}, false, 0, 0, errors.New("checkpoint reclamation cursor, age or budget is invalid")
	}
	if err := ctx.Err(); err != nil {
		return state.CheckpointReclaimCursor{}, false, 0, 0, err
	}
	m.artifactMu.Lock()
	defer m.artifactMu.Unlock()
	checkpoints, next, done, err := m.checkpoints.ReclaimableCheckpointsPage(ctx, cutoffNS, cursor, maxEntries)
	if err != nil {
		return state.CheckpointReclaimCursor{}, false, 0, 0, fmt.Errorf("read aged checkpoint page: %w", err)
	}
	processed := false
	for _, checkpoint := range checkpoints {
		if err := ctx.Err(); err != nil {
			return cursor, false, removedBytes, removedInodes, err
		}
		if m.activeArtifacts[checkpoint.ArtifactRef] > 0 || !validArtifactName(checkpoint.ArtifactRef) {
			continue
		}
		opened, err := m.storage.OpenFile(checkpoint.ArtifactRef, unix.O_RDONLY, 0)
		missing := errors.Is(err, fs.ErrNotExist)
		if err != nil && !missing {
			if errors.Is(err, unix.ELOOP) || errors.Is(err, fs.ErrPermission) {
				continue
			}
			return cursor, false, removedBytes, removedInodes, fmt.Errorf("inspect aged checkpoint artifact: %w", err)
		}
		var size int64
		if !missing {
			info, statErr := opened.Stat()
			closeErr := opened.Close()
			if statErr != nil || closeErr != nil {
				return cursor, false, removedBytes, removedInodes, errors.Join(fmt.Errorf("stat aged checkpoint artifact: %w", statErr), closeErr)
			}
			if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || info.Size() < 0 {
				continue
			}
			size = info.Size()
			if removedInodes >= maxInodes {
				continue
			}
			if size > maxBytes-removedBytes && processed {
				continue
			}
		}
		overTarget := !missing && size > maxBytes-removedBytes
		deleted, err := m.checkpoints.DeleteAbandonedCheckpoint(ctx, checkpoint, cutoffNS)
		if err != nil {
			return cursor, false, removedBytes, removedInodes, fmt.Errorf("clear abandoned checkpoint owner: %w", err)
		}
		if !deleted {
			continue
		}
		processed = true
		if !missing {
			if err := m.storage.Remove(checkpoint.ArtifactRef); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return cursor, false, removedBytes, removedInodes, fmt.Errorf("remove abandoned checkpoint artifact: %w", err)
			}
			if err := m.storage.SyncDirectory(stagingDirectory); err != nil {
				return cursor, false, removedBytes, removedInodes, fmt.Errorf("sync abandoned checkpoint reclamation: %w", err)
			}
			removedBytes += size
			removedInodes++
			if overTarget {
				break
			}
		}
	}
	return next, done, removedBytes, removedInodes, nil
}

func (m *Manager) reserve(ctx context.Context, bytes, inodes int64) (*reservation, error) {
	if bytes < 0 || inodes < 0 || bytes == 0 && inodes == 0 {
		return nil, errors.New("staging reservation must be positive")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r := &reservation{manager: m}
	if inodes > 0 {
		release, err := m.admission.Acquire(ctx, resource.StagingInode, inodes)
		if err != nil {
			r.release()
			return nil, fmt.Errorf("reserve aggregate staging inodes: %w", err)
		}
		r.inodePermit = release
	}
	if err := ctx.Err(); err != nil {
		r.release()
		return nil, err
	}
	if err := m.addCapacityContext(ctx, bytes, inodes); err != nil {
		r.release()
		return nil, err
	}
	r.remainingBytes, r.remainingInodes = bytes, inodes
	if err := ctx.Err(); err != nil {
		r.release()
		return nil, err
	}
	return r, nil
}

func (m *Manager) addCapacity(bytes, inodes int64) error {
	return m.addCapacityContext(context.Background(), bytes, inodes)
}

func (m *Manager) addCapacityContext(ctx context.Context, bytes, inodes int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if bytes < 0 || inodes < 0 || m.reservedBytes < 0 || m.reservedInodes < 0 ||
		m.reservedBytes > math.MaxInt64-bytes || m.reservedInodes > math.MaxInt64-inodes {
		return ErrCapacity
	}
	capacity, err := m.storage.Capacity()
	if err != nil {
		return fmt.Errorf("read verified volume capacity: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if capacity.AvailableBytes < m.policy.RecoveryBytes || m.reservedBytes > capacity.AvailableBytes-m.policy.RecoveryBytes || bytes > capacity.AvailableBytes-m.policy.RecoveryBytes-m.reservedBytes {
		return ErrCapacity
	}
	if capacity.AvailableInodes < m.policy.RecoveryInodes || m.reservedInodes > capacity.AvailableInodes-m.policy.RecoveryInodes || inodes > capacity.AvailableInodes-m.policy.RecoveryInodes-m.reservedInodes {
		return ErrCapacity
	}
	m.reservedBytes += bytes
	m.reservedInodes += inodes
	return nil
}

type reservation struct {
	manager         *Manager
	mu              sync.Mutex
	remainingBytes  int64
	remainingInodes int64
	inodePermit     func()
	closed          bool
}

func (r *reservation) grow(ctx context.Context, bytes int64) error {
	if bytes <= 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return os.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.remainingBytes > math.MaxInt64-bytes {
		return ErrCapacity
	}
	if err := r.manager.addCapacityContext(ctx, bytes, 0); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		r.manager.releaseCapacity(bytes, 0)
		return err
	}
	r.remainingBytes += bytes
	return nil
}

func (r *reservation) consumeBytes(bytes int64) {
	if bytes <= 0 {
		return
	}
	r.mu.Lock()
	consumed := min(bytes, r.remainingBytes)
	r.remainingBytes -= consumed
	r.mu.Unlock()
	r.manager.releaseCapacity(consumed, 0)
}

func (r *reservation) consumeInode() {
	r.mu.Lock()
	consumed := r.remainingInodes
	r.remainingInodes = 0
	release := r.inodePermit
	r.inodePermit = nil
	r.mu.Unlock()
	r.manager.releaseCapacity(0, consumed)
	if release != nil {
		release()
	}
}

func (r *reservation) Close() { r.release() }

func (r *reservation) release() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	bytes, inodes := r.remainingBytes, r.remainingInodes
	r.remainingBytes, r.remainingInodes = 0, 0
	inodePermit := r.inodePermit
	r.inodePermit = nil
	r.mu.Unlock()
	r.manager.releaseCapacity(bytes, inodes)
	if inodePermit != nil {
		inodePermit()
	}
}

func (m *Manager) releaseCapacity(bytes, inodes int64) {
	m.mu.Lock()
	m.reservedBytes -= bytes
	m.reservedInodes -= inodes
	m.mu.Unlock()
}

// Artifact is a private staged file. Close releases only transient reservations;
// the durable checkpoint and bytes remain until Discard or publisher ownership.
type Artifact struct {
	mu                 sync.Mutex
	manager            *Manager
	owner              Owner
	name               string
	file               file
	reservation        *reservation
	reservedThrough    int64
	offset             int64
	checkpointedOffset int64
	readOffset         int64
	writable           bool
	closed             bool
	active             bool
}

func (a *Artifact) Ref() string { return a.name }

// Write reserves any estimate overrun before writing and uses checked 64-bit
// extent accounting.
func (a *Artifact) Write(ctx context.Context, payload []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if a.closed || a.file == nil {
		return 0, os.ErrClosed
	}
	if !a.writable {
		return 0, errors.New("reopened staging artifact is read-only")
	}
	if a.offset < 0 || int64(len(payload)) > math.MaxInt64-a.offset {
		return 0, fmt.Errorf("write staging artifact for owner %q extent [%d,+%d): staged write extent overflows int64", a.owner.Path, a.offset, len(payload))
	}
	wanted := a.offset + int64(len(payload))
	if wanted > a.reservedThrough {
		if a.reservation == nil {
			return 0, fmt.Errorf("reserve staging artifact for owner %q extent [%d,%d): %w", a.owner.Path, a.offset, wanted, ErrCapacity)
		}
		if err := a.reservation.grow(ctx, wanted-a.reservedThrough); err != nil {
			return 0, fmt.Errorf("reserve staging artifact for owner %q extent [%d,%d): %w", a.owner.Path, a.reservedThrough, wanted, err)
		}
		a.reservedThrough = wanted
	}
	n, err := a.file.Write(payload)
	if n < 0 || n > len(payload) {
		return 0, fmt.Errorf("write staging artifact for owner %q extent [%d,%d): invalid write count %d", a.owner.Path, a.offset, wanted, n)
	}
	if n > 0 {
		a.offset += int64(n)
	}
	if err != nil {
		return n, fmt.Errorf("write staging artifact for owner %q extent [%d,%d): %w", a.owner.Path, wanted-int64(len(payload)), wanted, err)
	}
	if n != len(payload) {
		return n, fmt.Errorf("write staging artifact for owner %q extent [%d,%d): %w", a.owner.Path, wanted-int64(len(payload)), wanted, io.ErrShortWrite)
	}
	return n, nil
}

// SyncCheckpoint makes payload bytes durable before committing their bounded
// checkpoint reference. A failed database update leaves the prior checkpoint.
func (a *Artifact) SyncCheckpoint(ctx context.Context, digest []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.file == nil {
		return os.ErrClosed
	}
	if !a.writable {
		return errors.New("reopened staging artifact is read-only")
	}
	if len(digest) != 0 && len(digest) != 32 {
		return errors.New("staging checkpoint digest must be empty or SHA-256")
	}
	if err := a.file.Sync(); err != nil {
		return fmt.Errorf("sync staging artifact for owner %q extent [0,%d): %w", a.owner.Path, a.offset, err)
	}
	info, err := a.file.Stat()
	if err != nil {
		return fmt.Errorf("stat staging artifact for owner %q extent [0,%d): %w", a.owner.Path, a.offset, err)
	}
	if info.Size() != a.offset {
		return fmt.Errorf("stat staging artifact for owner %q extent [0,%d): staged payload size %d differs from sequential write offset", a.owner.Path, a.offset, info.Size())
	}
	checkpoint := state.Checkpoint{Path: a.owner.Path, SourceIdentity: a.owner.SourceIdentity,
		Validator: a.owner.Validator, Offset: a.offset, Digest: append([]byte(nil), digest...), ArtifactRef: a.name}
	a.manager.artifactMu.Lock()
	defer a.manager.artifactMu.Unlock()
	if err := a.manager.checkpoints.UpdateCheckpoint(ctx, checkpoint); err != nil {
		return fmt.Errorf("commit checkpoint for staging artifact owner %q extent [0,%d): %w", a.owner.Path, a.offset, err)
	}
	if a.reservation != nil {
		a.reservation.consumeBytes(a.offset - a.checkpointedOffset)
	}
	a.checkpointedOffset = a.offset
	return nil
}

// Read permits a later isolated publisher to consume the owned artifact without
// placing its basename in the mirror. It is valid only while the handle is open.
func (a *Artifact) Read(payload []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.file == nil {
		return 0, os.ErrClosed
	}
	if a.offset != a.checkpointedOffset {
		return 0, errors.New("staged bytes are not fully checkpointed")
	}
	if a.readOffset < 0 || a.readOffset > a.checkpointedOffset {
		return 0, fmt.Errorf("read staging artifact for owner %q extent [%d,+%d): read offset is outside checkpointed extent [0,%d)", a.owner.Path, a.readOffset, len(payload), a.checkpointedOffset)
	}
	if len(payload) == 0 {
		return 0, nil
	}
	if a.readOffset == a.checkpointedOffset {
		return 0, io.EOF
	}
	remaining := a.checkpointedOffset - a.readOffset
	readBuffer := payload
	if int64(len(readBuffer)) > remaining {
		readBuffer = readBuffer[:int(remaining)]
	}
	start := a.readOffset
	end := start + int64(len(readBuffer))
	n, err := a.file.ReadAt(readBuffer, start)
	if n < 0 || n > len(readBuffer) {
		return 0, fmt.Errorf("read staging artifact for owner %q extent [%d,%d): invalid read count %d", a.owner.Path, a.readOffset, end, n)
	}
	a.readOffset += int64(n)
	if err != nil {
		if err == io.EOF {
			if a.readOffset < a.checkpointedOffset {
				return n, fmt.Errorf("read staging artifact for owner %q extent [%d,%d): %w", a.owner.Path, start, end, io.ErrUnexpectedEOF)
			}
			return n, nil
		}
		return n, fmt.Errorf("read staging artifact for owner %q extent [%d,%d): %w", a.owner.Path, start, end, err)
	}
	if n != len(readBuffer) {
		return n, fmt.Errorf("read staging artifact for owner %q extent [%d,%d): %w", a.owner.Path, start, end, io.ErrUnexpectedEOF)
	}
	return n, nil
}

func (a *Artifact) Close() error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.closed = true
	var closeErr error
	if a.file != nil {
		closeErr = a.file.Close()
		if closeErr != nil {
			closeErr = fmt.Errorf("close staging artifact for owner %q extent [0,%d): %w", a.owner.Path, a.offset, closeErr)
		}
		a.file = nil
	}
	reservation := a.reservation
	a.reservation = nil
	active := a.active
	a.active = false
	a.mu.Unlock()
	if active {
		a.manager.releaseArtifact(a.name)
	}
	if reservation != nil {
		reservation.Close()
	}
	return closeErr
}

// OpenOwned reopens a checkpoint-referenced artifact after restart. It does not
// claim or remove artifacts based on a matching filename alone.
func (m *Manager) OpenOwned(ctx context.Context, path string) (*Artifact, error) {
	m.artifactMu.Lock()
	checkpoint, ok, err := m.checkpoints.GetCheckpoint(ctx, path)
	if err != nil {
		m.artifactMu.Unlock()
		return nil, fmt.Errorf("read staged artifact ownership: %w", err)
	}
	if !ok {
		m.artifactMu.Unlock()
		return nil, fs.ErrNotExist
	}
	if !validArtifactName(checkpoint.ArtifactRef) || checkpoint.Offset < 0 {
		m.artifactMu.Unlock()
		return nil, ErrArtifact
	}
	m.activateArtifactLocked(checkpoint.ArtifactRef)
	m.artifactMu.Unlock()
	fail := func(cause error, opened file) (*Artifact, error) {
		var closeErr error
		if opened != nil {
			if err := opened.Close(); err != nil {
				closeErr = fmt.Errorf("close staging artifact for owner %q extent [0,%d): %w", checkpoint.Path, checkpoint.Offset, err)
			}
		}
		m.releaseArtifact(checkpoint.ArtifactRef)
		return nil, errors.Join(cause, closeErr)
	}
	opened, err := m.storage.OpenFile(checkpoint.ArtifactRef, unix.O_RDONLY, 0)
	if err != nil {
		return fail(fmt.Errorf("open staging artifact for owner %q extent [0,%d): %w", checkpoint.Path, checkpoint.Offset, err), nil)
	}
	info, err := opened.Stat()
	if err != nil {
		return fail(fmt.Errorf("stat staging artifact for owner %q extent [0,%d): %w", checkpoint.Path, checkpoint.Offset, err), opened)
	}
	if !info.Mode().IsRegular() || info.Size() < 0 || info.Size() != checkpoint.Offset {
		return fail(fmt.Errorf("stat staging artifact for owner %q extent [0,%d): owned artifact size or type contradicts its checkpoint", checkpoint.Path, checkpoint.Offset), opened)
	}
	return &Artifact{manager: m, owner: Owner{Path: checkpoint.Path, SourceIdentity: checkpoint.SourceIdentity, Validator: checkpoint.Validator}, name: checkpoint.ArtifactRef, file: opened, offset: info.Size(), checkpointedOffset: info.Size(), reservedThrough: info.Size(), active: true}, nil
}

// ResumeOwned opens only the artifact named by the matching durable owner. It
// verifies the checkpointed prefix before removing any uncheckpointed tail and
// reserves only the remaining known transfer bytes.
func (m *Manager) ResumeOwned(ctx context.Context, owner Owner, expectedSize int64) (*Artifact, error) {
	if expectedSize < 0 {
		return nil, ErrArtifact
	}
	m.artifactMu.Lock()
	checkpoint, ok, err := m.checkpoints.GetCheckpoint(ctx, owner.Path)
	if err != nil {
		m.artifactMu.Unlock()
		return nil, fmt.Errorf("read resumable staging ownership: %w", err)
	}
	if !ok {
		m.artifactMu.Unlock()
		return nil, fs.ErrNotExist
	}
	if checkpoint.Path != owner.Path || checkpoint.SourceIdentity != owner.SourceIdentity || checkpoint.Validator != owner.Validator ||
		!validArtifactName(checkpoint.ArtifactRef) || checkpoint.Offset < 0 || checkpoint.Offset > expectedSize {
		m.artifactMu.Unlock()
		return nil, ErrArtifact
	}
	m.activateArtifactLocked(checkpoint.ArtifactRef)
	m.artifactMu.Unlock()
	opened, err := m.storage.OpenFile(checkpoint.ArtifactRef, unix.O_RDWR, 0)
	if err != nil {
		m.releaseArtifact(checkpoint.ArtifactRef)
		return nil, fmt.Errorf("open staging artifact for owner %q extent [0,%d): %w", owner.Path, checkpoint.Offset, err)
	}
	fail := func(err error) (*Artifact, error) {
		var closeErr error
		if cause := opened.Close(); cause != nil {
			closeErr = fmt.Errorf("close staging artifact for owner %q extent [0,%d): %w", owner.Path, checkpoint.Offset, cause)
		}
		m.releaseArtifact(checkpoint.ArtifactRef)
		return nil, errors.Join(err, closeErr)
	}
	info, err := opened.Stat()
	if err != nil {
		return fail(fmt.Errorf("stat staging artifact for owner %q extent [0,%d): %w", owner.Path, checkpoint.Offset, err))
	}
	if !info.Mode().IsRegular() || info.Size() < checkpoint.Offset || info.Size() < 0 {
		return fail(ErrArtifact)
	}
	if checkpoint.Offset == 0 {
		emptyDigest := sha256.Sum256(nil)
		if len(checkpoint.Digest) != 0 && !equalDigest(checkpoint.Digest, emptyDigest[:]) {
			return fail(ErrArtifact)
		}
	} else if len(checkpoint.Digest) != sha256.Size {
		return fail(ErrArtifact)
	}
	hash := sha256.New()
	buffer := make([]byte, 256<<10)
	var offset int64
	for offset < checkpoint.Offset {
		if err := ctx.Err(); err != nil {
			return fail(fmt.Errorf("verify staging artifact for owner %q extent [%d,%d): %w", owner.Path, offset, checkpoint.Offset, err))
		}
		want := int64(len(buffer))
		if left := checkpoint.Offset - offset; left < want {
			want = left
		}
		start := offset
		end := start + want
		n, readErr := opened.ReadAt(buffer[:int(want)], offset)
		if n > 0 {
			_, _ = hash.Write(buffer[:n])
			offset += int64(n)
		}
		if readErr != nil || n == 0 {
			return fail(fmt.Errorf("read staging artifact for owner %q extent [%d,%d): %w", owner.Path, start, end, errors.Join(ErrArtifact, readErr, io.ErrUnexpectedEOF)))
		}
	}
	if checkpoint.Offset > 0 && !equalDigest(checkpoint.Digest, hash.Sum(nil)) {
		return fail(ErrArtifact)
	}
	if info.Size() != checkpoint.Offset {
		if err := opened.Truncate(checkpoint.Offset); err != nil {
			return fail(fmt.Errorf("truncate staging artifact tail for owner %q extent [%d,%d): %w", owner.Path, checkpoint.Offset, info.Size(), err))
		}
		if err := opened.Sync(); err != nil {
			return fail(fmt.Errorf("sync truncated staging artifact for owner %q extent [0,%d): %w", owner.Path, checkpoint.Offset, err))
		}
	}
	if _, err := opened.Seek(checkpoint.Offset, io.SeekStart); err != nil {
		return fail(fmt.Errorf("seek staging artifact for owner %q extent [%d,%d): %w", owner.Path, checkpoint.Offset, checkpoint.Offset, err))
	}
	var reservation *reservation
	if remaining := expectedSize - checkpoint.Offset; remaining > 0 {
		reservation, err = m.reserve(ctx, remaining, 0)
		if err != nil {
			return fail(fmt.Errorf("reserve resumed transfer capacity for owner %q extent [%d,%d): %w", owner.Path, checkpoint.Offset, expectedSize, err))
		}
	}
	return &Artifact{manager: m, owner: owner, name: checkpoint.ArtifactRef, file: opened,
		reservation: reservation, reservedThrough: expectedSize, offset: checkpoint.Offset,
		checkpointedOffset: checkpoint.Offset, writable: checkpoint.Offset < expectedSize, active: true}, nil
}

// DiscardOwned removes exactly the artifact referenced by the current durable
// checkpoint, including a corrupt or mismatched payload, without following it.
func (m *Manager) DiscardOwned(ctx context.Context, path string) error {
	m.artifactMu.Lock()
	defer m.artifactMu.Unlock()
	checkpoint, ok, err := m.checkpoints.GetCheckpoint(ctx, path)
	if err != nil {
		return fmt.Errorf("read staging owner before discard: %w", err)
	}
	if !ok {
		return fs.ErrNotExist
	}
	if checkpoint.Path != path || !validArtifactName(checkpoint.ArtifactRef) {
		return ErrArtifact
	}
	if m.activeArtifacts[checkpoint.ArtifactRef] > 0 {
		return ErrArtifact
	}
	if err := m.checkpoints.DeleteCheckpoint(ctx, path, checkpoint.ArtifactRef); err != nil {
		return fmt.Errorf("clear discarded staging checkpoint: %w", err)
	}
	if err := m.storage.Remove(checkpoint.ArtifactRef); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove checkpoint-owned staging artifact: %w", err)
	}
	if err := m.storage.SyncDirectory(stagingDirectory); err != nil {
		return fmt.Errorf("sync discarded staging artifact: %w", err)
	}
	return nil
}

func equalDigest(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var different byte
	for index := range left {
		different |= left[index] ^ right[index]
	}
	return different == 0
}

// Discard removes only the artifact named by the current durable owner record.
// It releases that reference before unlink so failures leave a reclaimable orphan.
func (a *Artifact) Discard(ctx context.Context) error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return os.ErrClosed
	}
	a.manager.artifactMu.Lock()
	defer a.manager.artifactMu.Unlock()
	checkpoint, ok, err := a.manager.checkpoints.GetCheckpoint(ctx, a.owner.Path)
	if err != nil {
		a.mu.Unlock()
		return fmt.Errorf("verify staging ownership before discard: %w", err)
	}
	if !ok || checkpoint.Path != a.owner.Path || checkpoint.ArtifactRef != a.name || !validArtifactName(checkpoint.ArtifactRef) {
		a.mu.Unlock()
		return ErrArtifact
	}
	activeCount := a.manager.activeArtifacts[a.name]
	if a.active && activeCount != 1 || !a.active && activeCount != 0 {
		a.mu.Unlock()
		return ErrArtifact
	}
	var closeErr error
	if a.file != nil {
		closeErr = a.file.Close()
		a.file = nil
	}
	a.closed = true
	reservation := a.reservation
	a.reservation = nil
	if a.active {
		a.manager.releaseArtifactLocked(a.name)
		a.active = false
	}
	a.mu.Unlock()
	if reservation != nil {
		reservation.Close()
	}
	if closeErr != nil {
		return fmt.Errorf("close staged artifact before discard: %w", closeErr)
	}
	if err := a.manager.checkpoints.DeleteCheckpoint(ctx, a.owner.Path, a.name); err != nil {
		return fmt.Errorf("clear staged artifact ownership before removal: %w", err)
	}
	if err := a.manager.storage.Remove(a.name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove owned staging artifact: %w", err)
	}
	if err := a.manager.storage.SyncDirectory(stagingDirectory); err != nil {
		return fmt.Errorf("sync private staging removal: %w", err)
	}
	return nil
}

// ForgetPublished clears the staging reference after the sole publisher has
// durably moved this artifact out of staging and synced the affected namespace.
// It intentionally does not rename or remove any file itself.
func (a *Artifact) ForgetPublished(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.manager.artifactMu.Lock()
	defer a.manager.artifactMu.Unlock()
	if a.closed {
		return os.ErrClosed
	}
	checkpoint, ok, err := a.manager.checkpoints.GetCheckpoint(ctx, a.owner.Path)
	if err != nil {
		return fmt.Errorf("verify published staging ownership: %w", err)
	}
	if !ok || checkpoint.ArtifactRef != a.name || !validArtifactName(checkpoint.ArtifactRef) {
		return ErrArtifact
	}
	if a.file != nil {
		if err := a.file.Close(); err != nil {
			return fmt.Errorf("close published staging handle: %w", err)
		}
		a.file = nil
	}
	if a.reservation != nil {
		a.reservation.Close()
		a.reservation = nil
	}
	if err := a.manager.checkpoints.DeleteCheckpoint(ctx, a.owner.Path, a.name); err != nil {
		return fmt.Errorf("clear published staging reference: %w", err)
	}
	if a.active {
		a.manager.releaseArtifactLocked(a.name)
		a.active = false
	}
	a.closed = true
	return nil
}
