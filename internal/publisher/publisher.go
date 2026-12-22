// Package publisher is the sole owner of mirror-namespace mutations. Every
// externally visible change is preceded by a durable repository intent and is
// replayed before another mutation is admitted.
package publisher

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

const (
	retiredDirectory = "control/retired"
	intentVersion    = 2
	intentFile       = 1
	intentDirectory  = 2
	intentDelete     = 3
	statePrepared    = 1
	stateRetired     = 2
	statePublished   = 3
	intentPageSize   = 64
	copyBufferSize   = 256 << 10
)

var (
	ErrNeedsReplay = errors.New("publisher requires initial journal replay before mutation")
	ErrBlocked     = errors.New("publisher is paused until journal replay succeeds")
	// ErrNotEmpty reports that deleting or replacing a directory was refused
	// because it still holds descendants. The refusal precedes every journal
	// write and filesystem change, so nothing is uncertain: it neither pauses
	// the publisher nor requires replay, and the caller may simply try again
	// once the descendants have been retired.
	ErrNotEmpty = errors.New("directory still holds descendants")
)

// maxNotEmptyChildren bounds how many local children a refusal names.
const maxNotEmptyChildren = 16

// NotEmptyError is the detailed form of ErrNotEmpty. It names what keeps a
// directory from being removed or replaced, as mirror-relative paths, so the
// operator can act on it. Details are best effort; the refusal stands without
// them.
type NotEmptyError struct {
	Path string
	// Unpublished lists children present locally that ncsync does not own: the
	// mirror is read-only, so something else wrote them and only an operator
	// can resolve it.
	Unpublished []string
	// Published lists children ncsync published that await their own removal.
	Published []string
	// More reports that the directory holds further children than are listed.
	More    bool
	message string
}

// Error names the first few local children that ncsync did not publish, so any
// log of the refusal carries the paths.
func (e *NotEmptyError) Error() string {
	if len(e.Unpublished) == 0 {
		return e.message
	}
	shown := e.Unpublished[:min(len(e.Unpublished), 3)]
	names := make([]string, 0, len(shown))
	for _, name := range shown {
		if len(name) > 120 {
			name = strings.ToValidUTF8(name[:120], "") + "…"
		}
		names = append(names, strconv.Quote(name))
	}
	text := e.message + ": local content not published by ncsync: " + strings.Join(names, ", ")
	if rest := len(e.Unpublished) - len(shown); rest > 0 {
		text += fmt.Sprintf(" and %d more", rest)
	} else if e.More {
		text += " and more"
	}
	return text
}
func (*NotEmptyError) Is(target error) bool { return target == ErrNotEmpty }

// notEmpty builds the refusal for dir, naming up to maxNotEmptyChildren of its
// local children and whether ncsync owns each.
func (p *Publisher) notEmpty(ctx context.Context, dir, message string) error {
	refusal := &NotEmptyError{Path: dir, message: message}
	names, more, err := p.directoryChildren(ctx, mirrorPath(dir), maxNotEmptyChildren)
	if err != nil {
		return refusal
	}
	sort.Strings(names)
	for _, name := range names {
		child := dir + "/" + name
		entry, found, err := p.repo.GetEntry(ctx, child)
		if err == nil && found && entry.Owned {
			refusal.Published = append(refusal.Published, child)
		} else {
			refusal.Unpublished = append(refusal.Unpublished, child)
		}
	}
	refusal.More = more
	return refusal
}

type file interface {
	Read([]byte) (int, error)
	Sync() error
	Stat() (os.FileInfo, error)
	Identity() (volume.ObjectID, error)
	ReadDir(int) ([]os.DirEntry, error)
	Chmod(os.FileMode) error
	Chtimes(time.Time, time.Time) error
	Close() error
}

type storage interface {
	EnsurePrivateDirectory(string) error
	OpenFile(string, int, os.FileMode) (file, error)
	OpenRetiredObject(string) (file, error)
	Mkdir(string, os.FileMode) error
	Rename(string, string) error
	Remove(string) error
	RemoveDirectory(string) error
	SyncDirectory(string) error
}

type repository interface {
	GetEntry(context.Context, string) (state.Entry, bool, error)
	HasAuditRepair(context.Context, string) (bool, error)
	GetCheckpoint(context.Context, string) (state.Checkpoint, bool, error)
	GetAbsenceCandidate(context.Context, string) (state.AbsenceCandidate, bool, error)
	CreateIntent(context.Context, state.Intent) error
	CreateDeletionIntent(context.Context, state.Intent, state.AbsenceCandidate) error
	AdvanceIntent(context.Context, state.Intent, int, int) error
	CompleteIntent(context.Context, state.Intent, *state.Entry, string) error
	DeleteIntent(context.Context, string) error
	IntentsPage(context.Context, int, state.IntentCursor, int) ([]state.Intent, error)
}

type guardedStorage struct{ guard *volume.Guard }

func (s guardedStorage) EnsurePrivateDirectory(name string) error {
	return s.guard.EnsurePrivateDirectory(name)
}
func (s guardedStorage) OpenFile(name string, flags int, mode os.FileMode) (file, error) {
	return s.guard.OpenFile(name, flags, mode)
}
func (s guardedStorage) OpenRetiredObject(name string) (file, error) {
	return s.guard.OpenRetiredObject(name)
}
func (s guardedStorage) Mkdir(name string, mode os.FileMode) error {
	return s.guard.Mkdir(name, mode)
}
func (s guardedStorage) Rename(oldName, newName string) error {
	return s.guard.Rename(oldName, newName)
}
func (s guardedStorage) Remove(name string) error { return s.guard.Remove(name) }
func (s guardedStorage) RemoveDirectory(name string) error {
	return s.guard.RemoveDirectory(name)
}
func (s guardedStorage) SyncDirectory(name string) error {
	return s.guard.SyncDirectory(name)
}

type Publisher struct {
	mu       sync.Mutex
	storage  storage
	repo     repository
	blocked  error
	replayed bool
}

func New(guard *volume.Guard, repo *state.Repository) (*Publisher, error) {
	if guard == nil || repo == nil {
		return nil, errors.New("publisher requires a verified volume guard and repository")
	}
	return newPublisher(guardedStorage{guard: guard}, repo)
}

func newPublisher(storage storage, repo repository) (*Publisher, error) {
	if storage == nil || repo == nil {
		return nil, errors.New("publisher requires guarded storage and a repository")
	}
	if err := storage.EnsurePrivateDirectory(retiredDirectory); err != nil {
		return nil, fmt.Errorf("prepare private retirement namespace: %w", err)
	}
	return &Publisher{storage: storage, repo: repo}, nil
}

// PublishFile publishes a checkpoint-owned, fully verified artifact, or adopts
// equal unowned destination bytes after independently hashing them. The entry's
// digest and size must agree with both the staged file and its durable checkpoint.
// Parent directories must already exist; create them with EnsureDirectory in
// parent-first order.
// Any uncertain error pauses further publication until Replay succeeds.
func (p *Publisher) PublishFile(ctx context.Context, entry state.Entry, artifactRef string) (retErr error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.checkReady(); err != nil {
		return err
	}
	defer p.pauseOnError(&retErr)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateEntry(entry, state.EntryFile); err != nil {
		return err
	}
	if err := p.verifyParent(ctx, entry.Path); err != nil {
		return err
	}
	if !validStagingRef(artifactRef) || len(entry.Digest) != sha256.Size {
		return errors.New("publication requires an opaque staged file and SHA-256 digest")
	}
	checkpoint, ok, err := p.repo.GetCheckpoint(ctx, entry.Path)
	if err != nil {
		return fmt.Errorf("verify publication checkpoint: %w", err)
	}
	if !ok || checkpoint.ArtifactRef != artifactRef || checkpoint.Offset != entry.RemoteSize || checkpoint.Validator != entry.Validator || !equal(checkpoint.Digest, entry.Digest) {
		return errors.New("publication does not match the durable staging checkpoint")
	}
	if err := p.verifyStaged(ctx, artifactRef, entry.RemoteSize, entry.Digest, entry.ModifiedUnixNano); err != nil {
		return err
	}
	old, exists, adopt, err := p.readOld(ctx, entry.Path, true, entry.Digest)
	if err != nil {
		return err
	}
	if exists && old.Kind == state.EntryDirectory {
		empty, err := p.directoryEmpty(ctx, mirrorPath(entry.Path))
		if err != nil {
			return err
		}
		if !empty {
			return p.notEmpty(ctx, entry.Path, "unknown or unretired descendants block file replacement")
		}
	}
	if adopt {
		old, exists = state.Entry{}, false
	}
	intent, err := p.newIntent(entry.Path, intentFile, old, exists, artifactRef, entry.ModifiedUnixNano, entry.RemoteSize, entry.Digest)
	if err != nil {
		return err
	}
	intent.NewIdentity, err = encodeIdentity(newIdentity{Kind: state.EntryFile, Ref: artifactRef,
		ModifiedUnixNS: entry.ModifiedUnixNano, Size: entry.RemoteSize, RemoteID: entry.RemoteID,
		Validator: entry.Validator, ObservedUnixNano: entry.ObservedUnixNano, Checksum: entry.RemoteChecksum, Adopt: adopt})
	if err != nil {
		return err
	}
	if err := p.repo.CreateIntent(ctx, intent); err != nil {
		return fmt.Errorf("commit file publication intent: %w", err)
	}
	if err := p.applyIntent(ctx, intent); err != nil {
		return fmt.Errorf("publish %q: %w", entry.Path, err)
	}
	return nil
}

// EnsureDirectory journal-creates one missing directory or performs an owned
// file-to-directory replacement. Its parent must already exist. An already
// present unowned directory is usable for traversal, but remains unowned.
func (p *Publisher) EnsureDirectory(ctx context.Context, entry state.Entry) (retErr error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.checkReady(); err != nil {
		return err
	}
	defer p.pauseOnError(&retErr)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateDirectoryObservation(entry); err != nil {
		return err
	}
	if err := p.verifyParent(ctx, entry.Path); err != nil {
		return err
	}
	stored, found, err := p.repo.GetEntry(ctx, entry.Path)
	if err != nil {
		return fmt.Errorf("read directory observation for %q: %w", entry.Path, err)
	}
	kind, _, exists, err := p.inspect(ctx, mirrorPath(entry.Path))
	if err != nil {
		return err
	}
	if exists && kind == state.EntryDirectory && found && !stored.Owned && stored.Kind == state.EntryDirectory && len(stored.Digest) == 0 {
		// A confined directory is safe as a traversal container. Its presence
		// does not establish publisher ownership or authorize deletion.
		return nil
	}
	old, exists, _, err := p.readOld(ctx, entry.Path, true, nil)
	if err != nil {
		return err
	}
	if exists && old.Kind == state.EntryDirectory {
		return nil
	}
	intent, err := p.newIntent(entry.Path, intentDirectory, old, exists, "", 0, 0, nil)
	if err != nil {
		return err
	}
	newID, err := randomID()
	if err != nil {
		return fmt.Errorf("allocate prepared directory identity: %w", err)
	}
	newObject := objectIdentity{Kind: state.EntryDirectory, Ref: retiredDirectory + "/" + newID + ".new"}
	if err := p.storage.Mkdir(newObject.Ref, 0o755); err != nil {
		return fmt.Errorf("prepare replacement directory: %w", err)
	}
	preparedID, err := p.objectID(newObject.Ref)
	if err != nil {
		return fmt.Errorf("identify prepared replacement directory: %w", err)
	}
	if err := p.storage.SyncDirectory(newObject.Ref); err != nil {
		return fmt.Errorf("sync prepared replacement directory: %w", err)
	}
	if err := p.storage.SyncDirectory(retiredDirectory); err != nil {
		return fmt.Errorf("sync prepared directory namespace: %w", err)
	}
	intent.NewIdentity, err = encodeIdentity(newIdentity{Kind: state.EntryDirectory, Ref: newObject.Ref,
		ModifiedUnixNS: entry.ModifiedUnixNano, RemoteID: entry.RemoteID, Validator: entry.Validator,
		ObservedUnixNano: entry.ObservedUnixNano, Checksum: entry.RemoteChecksum,
		Device: preparedID.Device, Inode: preparedID.Inode})
	if err != nil {
		return err
	}
	if err := p.repo.CreateIntent(ctx, intent); err != nil {
		return fmt.Errorf("commit directory publication intent: %w", err)
	}
	if err := p.applyIntent(ctx, intent); err != nil {
		return fmt.Errorf("publish directory %q: %w", entry.Path, err)
	}
	return nil
}

// DeleteOwned journals the removal of one owned file or empty directory. A
// directory with even one child is retained; deletion is never recursive.
func (p *Publisher) DeleteOwned(ctx context.Context, path string) (retErr error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.checkReady(); err != nil {
		return err
	}
	defer p.pauseOnError(&retErr)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validatePath(path); err != nil {
		return err
	}
	if err := p.verifyParent(ctx, path); err != nil {
		return err
	}
	old, exists, _, err := p.readOld(ctx, path, false, nil)
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("cannot delete a mirror object without durable ownership")
	}
	candidate, confirmed, err := p.repo.GetAbsenceCandidate(ctx, path)
	if err != nil {
		return fmt.Errorf("verify durable absence candidate: %w", err)
	}
	if !confirmed || candidate.Observations < 2 {
		return errors.New("owned deletion requires a durable repeated-absence candidate")
	}
	if old.Kind == state.EntryDirectory {
		empty, err := p.directoryEmpty(ctx, mirrorPath(path))
		if err != nil {
			return err
		}
		if !empty {
			return p.notEmpty(ctx, path, "unknown or unretired descendants block directory deletion")
		}
	}
	intent, err := p.newIntent(path, intentDelete, old, true, "", 0, 0, nil)
	if err != nil {
		return err
	}
	oldObject := objectIdentity{Kind: old.Kind, Ref: retiredDirectory + "/" + intent.ID + ".old",
		AbsenceScanID: candidate.ScanID, FirstSeenNS: candidate.FirstSeenNS, LastSeenNS: candidate.LastSeenNS,
		Observations: candidate.Observations, PolicyGeneration: candidate.PolicyGeneration}
	intent.OldIdentity, err = encodeIdentity(oldObject)
	if err != nil {
		return err
	}
	if err := p.repo.CreateDeletionIntent(ctx, intent, candidate); err != nil {
		return fmt.Errorf("commit deletion intent: %w", err)
	}
	if err := p.applyIntent(ctx, intent); err != nil {
		return fmt.Errorf("delete owned mirror object %q: %w", path, err)
	}
	return nil
}

// Replay resolves every active intent in bounded pages. It must run before the
// caller admits new mirror work after opening the repository.
func (p *Publisher) Replay(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.replayed = false
	if err := ctx.Err(); err != nil {
		return p.latchReplayError(fmt.Errorf("replay publication journal: %w", err))
	}
	for _, status := range []int{statePrepared, stateRetired, statePublished} {
		cursor := state.IntentCursor{}
		for {
			if err := ctx.Err(); err != nil {
				return p.latchReplayError(fmt.Errorf("replay publication journal: %w", err))
			}
			intents, err := p.repo.IntentsPage(ctx, status, cursor, intentPageSize)
			if err != nil {
				return p.latchReplayError(fmt.Errorf("list publication recovery work: %w", err))
			}
			if len(intents) == 0 {
				break
			}
			for _, intent := range intents {
				if err := p.applyIntent(ctx, intent); err != nil {
					return p.latchReplayError(fmt.Errorf("replay publication intent %q: %w", intent.ID, err))
				}
				cursor = state.IntentCursor{CreatedUnixNS: intent.CreatedUnixNS, ID: intent.ID, Valid: true}
			}
			if len(intents) < intentPageSize {
				break
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return p.latchReplayError(fmt.Errorf("replay publication journal: %w", err))
	}
	p.blocked = nil
	p.replayed = true
	return nil
}

// ReclaimPublished removes one bounded page of retirement objects whose
// publication intents have been durably completed and have aged past cutoffNS.
// Unfinished intents are excluded and remain recovery evidence.
func (p *Publisher) ReclaimPublished(ctx context.Context, after state.IntentCursor, cutoffNS int64, maxIntents int, maxBytes, maxInodes int64) (next state.IntentCursor, done bool, retErr error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.checkReady(); err != nil {
		return after, false, err
	}
	if cutoffNS < 0 || maxIntents < 1 || maxIntents > intentPageSize || maxBytes < 1 || maxInodes < 1 {
		return after, false, errors.New("published-artifact reclamation age or budget is invalid")
	}
	intents, err := p.repo.IntentsPage(ctx, statePublished, after, maxIntents)
	if err != nil {
		return after, false, fmt.Errorf("read completed publication reclamation page: %w", err)
	}
	if len(intents) == 0 {
		return state.IntentCursor{}, true, nil
	}
	bytesUsed, inodesUsed := int64(0), int64(0)
	processed := false
	for _, intent := range intents {
		if err := ctx.Err(); err != nil {
			return after, false, err
		}
		next = state.IntentCursor{CreatedUnixNS: intent.CreatedUnixNS, ID: intent.ID, Valid: true}
		if intent.CreatedUnixNS > cutoffNS {
			continue
		}
		bytes, inodes, err := p.retiredCost(intent)
		if err != nil {
			return after, false, err
		}
		oversized := bytes > maxBytes-bytesUsed
		if oversized && processed || inodes > maxInodes-inodesUsed {
			continue
		}
		if err := p.applyIntent(ctx, intent); err != nil {
			return after, false, p.latchMutationError(fmt.Errorf("reclaim completed publication artifact: %w", err))
		}
		bytesUsed += bytes
		inodesUsed += inodes
		processed = true
		if oversized {
			break
		}
	}
	return next, len(intents) < maxIntents, nil
}

func (p *Publisher) retiredCost(intent state.Intent) (int64, int64, error) {
	old, err := decodeOld(intent)
	if err != nil {
		return 0, 0, err
	}
	var bytes, inodes int64
	if old.Kind != 0 {
		objectBytes, exists, err := p.retiredObjectSize(old.Ref)
		if err != nil {
			return 0, 0, err
		}
		if exists {
			bytes += objectBytes
			inodes++
		}
	}
	if intent.Kind == intentDirectory {
		_, metadata, err := decodeNew(intent)
		if err != nil {
			return 0, 0, err
		}
		_, exists, err := p.retiredObjectSize(metadata.Ref)
		if err != nil {
			return 0, 0, err
		}
		if exists {
			inodes++
		}
	}
	return bytes, inodes, nil
}

func (p *Publisher) retiredObjectSize(path string) (int64, bool, error) {
	opened, err := p.storage.OpenRetiredObject(path)
	if err != nil {
		if isNotExist(err) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("inspect completed retirement artifact: %w", err)
	}
	info, statErr := opened.Stat()
	closeErr := opened.Close()
	if err := errors.Join(statErr, closeErr); err != nil {
		return 0, false, fmt.Errorf("stat completed retirement artifact: %w", err)
	}
	if info.Size() < 0 {
		return 0, false, errors.New("completed retirement artifact has a negative size")
	}
	return info.Size(), true, nil
}

func (p *Publisher) checkReady() error {
	if p.blocked != nil {
		return errors.Join(ErrBlocked, p.blocked)
	}
	if !p.replayed {
		return ErrNeedsReplay
	}
	return nil
}

func (p *Publisher) pauseOnError(err *error) {
	if *err != nil && !errors.Is(*err, ErrNotEmpty) {
		*err = p.latchMutationError(*err)
	}
}

func (p *Publisher) latchMutationError(err error) error {
	if p.blocked == nil {
		p.blocked = err
	}
	return errors.Join(ErrBlocked, p.blocked)
}

func (p *Publisher) latchReplayError(err error) error {
	if p.blocked == nil {
		p.blocked = err
		return errors.Join(ErrBlocked, p.blocked)
	}
	return errors.Join(ErrBlocked, p.blocked, err)
}

type objectIdentity struct {
	Kind             state.EntryKind `json:"kind"`
	Ref              string          `json:"ref,omitempty"`
	AbsenceScanID    int64           `json:"absence_scan_id,omitempty"`
	FirstSeenNS      int64           `json:"first_seen_ns,omitempty"`
	LastSeenNS       int64           `json:"last_seen_ns,omitempty"`
	Observations     int64           `json:"observations,omitempty"`
	PolicyGeneration int64           `json:"policy_generation,omitempty"`
}

type newIdentity struct {
	Kind             state.EntryKind `json:"kind"`
	Ref              string          `json:"ref,omitempty"`
	ModifiedUnixNS   int64           `json:"modified_unix_ns,omitempty"`
	Size             int64           `json:"size,omitempty"`
	RemoteID         string          `json:"remote_id,omitempty"`
	Validator        string          `json:"validator,omitempty"`
	ObservedUnixNano int64           `json:"observed_unix_ns,omitempty"`
	Checksum         string          `json:"checksum,omitempty"`
	Adopt            bool            `json:"adopt,omitempty"` // Expected destination digest equals NewDigest; retain its bytes.
	Device           uint64          `json:"device,omitempty"`
	Inode            uint64          `json:"inode,omitempty"`
}

func (p *Publisher) newIntent(path string, kind int, old state.Entry, hasOld bool, stageRef string, modifiedNS, size int64, digest []byte) (state.Intent, error) {
	id, err := randomID()
	if err != nil {
		return state.Intent{}, fmt.Errorf("allocate publication intent identity: %w", err)
	}
	intent := state.Intent{ID: id, Version: intentVersion, Kind: kind, Path: path, State: statePrepared, CreatedUnixNS: time.Now().UnixNano()}
	if hasOld {
		retired := retiredDirectory + "/" + id + ".old"
		identity, err := encodeIdentity(objectIdentity{Kind: old.Kind, Ref: retired})
		if err != nil {
			return state.Intent{}, err
		}
		intent.OldIdentity = identity
		intent.OldDigest = append([]byte(nil), old.Digest...)
	}
	if kind == intentFile {
		identity, err := encodeIdentity(newIdentity{Kind: state.EntryFile, Ref: stageRef, ModifiedUnixNS: modifiedNS, Size: size})
		if err != nil {
			return state.Intent{}, err
		}
		intent.NewIdentity = identity
		intent.NewDigest = append([]byte(nil), digest...)
	}
	if kind == intentDelete {
		intent.NewIdentity = ""
	}
	return intent, nil
}

func (p *Publisher) readOld(ctx context.Context, path string, allowAuditedMismatch bool, adoptMatchingDigest []byte) (state.Entry, bool, bool, error) {
	entry, owned, err := p.repo.GetEntry(ctx, path)
	if err != nil {
		return state.Entry{}, false, false, fmt.Errorf("read mirror ownership for %q: %w", path, err)
	}
	name := mirrorPath(path)
	kind, digest, exists, err := p.inspect(ctx, name)
	if err != nil {
		return state.Entry{}, false, false, err
	}
	if !owned || !entry.Owned {
		if exists {
			if kind == state.EntryFile && len(adoptMatchingDigest) == sha256.Size && equal(digest, adoptMatchingDigest) && len(entry.Digest) == 0 {
				// The local file is not assumed to be owned. Its independently
				// computed digest matches the already verified staged content, so
				// the journal may authorize adoption of these exact local bytes.
				return state.Entry{}, false, true, nil
			}
			return state.Entry{}, false, false, fmt.Errorf("unowned mirror entry %q blocks publication", path)
		}
		return state.Entry{}, false, false, nil
	}
	if !exists {
		// A missing owned destination is safe to repair from a newly verified
		// artifact; absence is never inferred for destructive operations.
		return state.Entry{}, false, false, nil
	}
	ownedKind := state.EntryDirectory
	if len(entry.Digest) == sha256.Size {
		ownedKind = state.EntryFile
	} else if len(entry.Digest) != 0 {
		return state.Entry{}, false, false, fmt.Errorf("owned mirror object %q has invalid local ownership evidence", path)
	}
	if kind != ownedKind {
		return state.Entry{}, false, false, fmt.Errorf("owned mirror object %q is missing or has an unexpected type", path)
	}
	if ownedKind == state.EntryFile && !equal(digest, entry.Digest) {
		if !allowAuditedMismatch {
			return state.Entry{}, false, false, fmt.Errorf("owned mirror object %q does not match its recorded digest", path)
		}
		authorized, err := p.repo.HasAuditRepair(ctx, path)
		if err != nil {
			return state.Entry{}, false, false, fmt.Errorf("check independent audit repair evidence for %q: %w", path, err)
		}
		if !authorized {
			return state.Entry{}, false, false, fmt.Errorf("owned mirror object %q does not match its recorded digest", path)
		}
		entry.Digest = append([]byte(nil), digest...)
	}
	entry.Kind = ownedKind
	return entry, true, false, nil
}

func (p *Publisher) verifyParent(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	parent, err := p.openObject(parentPath(mirrorPath(path)))
	if err != nil {
		return fmt.Errorf("open mirror parent for %q: %w", path, err)
	}
	info, statErr := parent.Stat()
	if statErr != nil {
		return errors.Join(fmt.Errorf("inspect mirror parent for %q: %w", path, statErr), parent.Close())
	}
	if !info.IsDir() {
		return errors.Join(fmt.Errorf("mirror parent for %q is not a directory", path), parent.Close())
	}
	return parent.Close()
}

func (p *Publisher) verifyStaged(ctx context.Context, ref string, size int64, expected []byte, modifiedNS int64) error {
	if size < 0 {
		return errors.New("staged publication size is negative")
	}
	opened, err := p.storage.OpenFile(ref, unix.O_RDONLY, 0)
	if err != nil {
		return fmt.Errorf("open owned staged payload: %w", err)
	}
	info, statErr := opened.Stat()
	if statErr != nil {
		return errors.Join(fmt.Errorf("inspect staged payload: %w", statErr), opened.Close())
	}
	if !info.Mode().IsRegular() || info.Size() != size {
		return errors.Join(errors.New("staged payload type or size differs from its checkpoint"), opened.Close())
	}
	if modifiedNS > 0 {
		modified := time.Unix(0, modifiedNS)
		if err := opened.Chtimes(modified, modified); err != nil {
			return errors.Join(fmt.Errorf("set staged modification time: %w", err), opened.Close())
		}
	}
	if err := opened.Sync(); err != nil {
		return errors.Join(fmt.Errorf("sync staged payload before publication: %w", err), opened.Close())
	}
	hash := sha256.New()
	buffer := make([]byte, copyBufferSize)
	_, copyErr := io.CopyBuffer(hash, contextReader{ctx: ctx, reader: opened}, buffer)
	closeErr := opened.Close()
	if copyErr != nil {
		return errors.Join(fmt.Errorf("hash staged payload: %w", copyErr), closeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close staged payload after hashing: %w", closeErr)
	}
	if err := p.storage.SyncDirectory("control/staging"); err != nil {
		return fmt.Errorf("sync staging namespace before publication: %w", err)
	}
	if !equal(hash.Sum(nil), expected) {
		return errors.New("staged payload digest differs from its checkpoint")
	}
	return nil
}

func (p *Publisher) applyIntent(ctx context.Context, intent state.Intent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if intent.Version != intentVersion || intent.State < statePrepared || intent.State > statePublished || validatePath(intent.Path) != nil {
		return errors.New("publication intent has an unsupported version, state or path")
	}
	old, err := decodeOld(intent)
	if err != nil {
		return err
	}
	newObj, newMeta, err := decodeNew(intent)
	if err != nil {
		return err
	}
	if intent.State == statePublished {
		return p.reclaimAndForget(ctx, intent, old)
	}
	if intent.Kind == intentFile && newMeta.Adopt {
		kind, digest, exists, err := p.inspect(ctx, mirrorPath(intent.Path))
		if err != nil {
			return err
		}
		if exists {
			if kind != state.EntryFile || !equal(digest, intent.NewDigest) {
				return errors.New("adoption destination no longer matches the independently validated file digest")
			}
			return p.adoptMatchingFile(ctx, intent, newObj, newMeta)
		}
		staged, err := p.pathExists(newObj.Ref)
		if err != nil {
			return err
		}
		if !staged {
			return errors.New("adoption destination and its recovery stage are both missing")
		}
		if err := p.verifyStagedRef(ctx, newObj.Ref, intent.NewDigest); err != nil {
			return err
		}
		// The previously matching destination disappeared before adoption. The
		// still-owned validated stage can safely follow the ordinary missing-file
		// publication path; any occupied mismatching destination remains blocked.
		newMeta.Adopt = false
	}
	if intent.Kind == intentFile {
		if done, err := p.destinationMatches(ctx, mirrorPath(intent.Path), state.EntryFile, intent.NewDigest); err != nil {
			return err
		} else if done {
			staged, err := p.pathExists(newObj.Ref)
			if err != nil {
				return err
			}
			if !staged {
				if old.Kind != 0 && old.Kind != state.EntryFile {
					if err := p.validateRetirement(ctx, intent, old); err != nil {
						return err
					}
				}
				if err := p.setFileMetadata(mirrorPath(intent.Path), newMeta.ModifiedUnixNS); err != nil {
					return err
				}
				if err := p.syncFile(mirrorPath(intent.Path)); err != nil {
					return err
				}
				if err := p.storage.SyncDirectory(parentPath(mirrorPath(intent.Path))); err != nil {
					return fmt.Errorf("sync recovered destination directory: %w", err)
				}
				if err := p.storage.SyncDirectory("control/staging"); err != nil {
					return fmt.Errorf("sync recovered staging namespace: %w", err)
				}
				return p.complete(ctx, intent, newMeta, intent.NewDigest, newObj.Ref)
			}
			if err := p.verifyStagedRef(ctx, newObj.Ref, intent.NewDigest); err != nil {
				return err
			}
		}
	}
	if intent.Kind == intentDirectory {
		staged, err := p.pathExists(newObj.Ref)
		if err != nil {
			return err
		}
		if !staged {
			if exists, err := p.directoryAt(ctx, mirrorPath(intent.Path)); err != nil {
				return err
			} else if exists {
				identity, err := p.objectID(mirrorPath(intent.Path))
				if err != nil {
					return err
				}
				if identity.Device != newMeta.Device || identity.Inode != newMeta.Inode {
					return errors.New("destination directory does not match the prepared directory identity")
				}
				if old.Kind != 0 && old.Kind != state.EntryDirectory {
					if err := p.validateRetirement(ctx, intent, old); err != nil {
						return err
					}
				}
				if err := p.storage.SyncDirectory(mirrorPath(intent.Path)); err != nil {
					return fmt.Errorf("sync recovered published directory: %w", err)
				}
				if err := p.storage.SyncDirectory(parentPath(mirrorPath(intent.Path))); err != nil {
					return fmt.Errorf("sync recovered directory parent: %w", err)
				}
				if err := p.storage.SyncDirectory(retiredDirectory); err != nil {
					return fmt.Errorf("sync recovered directory preparation namespace: %w", err)
				}
				return p.complete(ctx, intent, newMeta, nil, "")
			}
		}
	}
	if intent.Kind == intentDelete && intent.State == stateRetired {
		if old.Kind == 0 {
			return errors.New("deletion intent has no owned old-object identity")
		}
		retired, err := p.inspectRetired(ctx, old.Ref, old.Kind, intent.OldDigest)
		if err != nil {
			return err
		}
		if !retired {
			return errors.New("retired deletion object is missing; preserving the incomplete intent")
		}
		if old.Kind == state.EntryDirectory {
			empty, err := p.directoryEmpty(ctx, old.Ref)
			if err != nil {
				return err
			}
			if !empty {
				return errors.New("unknown descendants in retired directory block deletion completion")
			}
		}
		if err := p.storage.SyncDirectory(parentPath(mirrorPath(intent.Path))); err != nil {
			return fmt.Errorf("sync recovered deleted destination parent: %w", err)
		}
		if err := p.storage.SyncDirectory(retiredDirectory); err != nil {
			return fmt.Errorf("sync recovered deletion retirement namespace: %w", err)
		}
		return p.complete(ctx, intent, newIdentity{}, nil, "")
	}
	if intent.State == statePrepared {
		if err := p.retireOld(ctx, intent, old, newObj.Kind); err != nil {
			return err
		}
		if err := p.repo.AdvanceIntent(ctx, intent, statePrepared, stateRetired); err != nil {
			return fmt.Errorf("commit retired publication state: %w", err)
		}
		intent.State = stateRetired
	}
	if intent.Kind == intentDelete {
		return p.complete(ctx, intent, newIdentity{}, nil, "")
	}
	if err := p.install(ctx, intent, newObj, newMeta); err != nil {
		return err
	}
	if intent.Kind == intentFile {
		if err := p.setFileMetadata(mirrorPath(intent.Path), newMeta.ModifiedUnixNS); err != nil {
			return err
		}
		if err := p.syncFile(mirrorPath(intent.Path)); err != nil {
			return err
		}
	}
	if err := p.storage.SyncDirectory(parentPath(mirrorPath(intent.Path))); err != nil {
		return fmt.Errorf("sync published destination directory: %w", err)
	}
	if intent.Kind == intentFile {
		if err := p.storage.SyncDirectory("control/staging"); err != nil {
			return fmt.Errorf("sync consumed staging namespace: %w", err)
		}
	} else if err := p.storage.SyncDirectory(retiredDirectory); err != nil {
		return fmt.Errorf("sync consumed directory preparation namespace: %w", err)
	}
	checkpointRef := ""
	if intent.Kind == intentFile {
		checkpointRef = newObj.Ref
	}
	return p.complete(ctx, intent, newMeta, intent.NewDigest, checkpointRef)
}

// adoptMatchingFile completes ownership of an unowned destination without
// replacing its equal bytes. The durable intent itself records the expected old
// identity as NewDigest; the staged source copy remains the recovery source until
// the existing destination and both namespaces have crossed sync barriers.
func (p *Publisher) adoptMatchingFile(ctx context.Context, intent state.Intent, staged objectIdentity, metadata newIdentity) error {
	stageExists, err := p.pathExists(staged.Ref)
	if err != nil {
		return err
	}
	if stageExists {
		if err := p.verifyStagedRef(ctx, staged.Ref, intent.NewDigest); err != nil {
			return err
		}
	}
	if err := p.setFileMetadata(mirrorPath(intent.Path), metadata.ModifiedUnixNS); err != nil {
		return err
	}
	if err := p.syncFile(mirrorPath(intent.Path)); err != nil {
		return err
	}
	if err := p.storage.SyncDirectory(parentPath(mirrorPath(intent.Path))); err != nil {
		return fmt.Errorf("sync adopted destination directory: %w", err)
	}
	if matches, err := p.destinationMatches(ctx, mirrorPath(intent.Path), state.EntryFile, intent.NewDigest); err != nil {
		return err
	} else if !matches {
		return errors.New("adoption destination changed before ownership completion")
	}
	if stageExists {
		if err := p.storage.Remove(staged.Ref); err != nil && !isNotExist(err) {
			return fmt.Errorf("remove redundant validated adoption stage: %w", err)
		}
	}
	if err := p.storage.SyncDirectory("control/staging"); err != nil {
		return fmt.Errorf("sync consumed adoption stage namespace: %w", err)
	}
	return p.complete(ctx, intent, metadata, intent.NewDigest, staged.Ref)
}

func (p *Publisher) retireOld(ctx context.Context, intent state.Intent, old objectIdentity, newKind state.EntryKind) error {
	if old.Kind == 0 || (intent.Kind != intentDelete && old.Kind == newKind) {
		return nil
	}
	retiredExists, err := p.inspectRetired(ctx, old.Ref, old.Kind, intent.OldDigest)
	if err != nil {
		return err
	}
	if retiredExists {
		if old.Kind == state.EntryDirectory {
			empty, err := p.directoryEmpty(ctx, old.Ref)
			if err != nil {
				return err
			}
			if !empty {
				return p.restoreUnexpectedChildren(ctx, intent.Path, old.Ref)
			}
		}
		if err := p.storage.SyncDirectory(parentPath(mirrorPath(intent.Path))); err != nil {
			return fmt.Errorf("sync recovered retired destination parent: %w", err)
		}
		if err := p.storage.SyncDirectory(retiredDirectory); err != nil {
			return fmt.Errorf("sync recovered retirement namespace: %w", err)
		}
		return nil
	}
	dest := mirrorPath(intent.Path)
	kind, digest, exists, err := p.inspect(ctx, dest)
	if err != nil {
		return err
	}
	if !exists || kind != old.Kind || (kind == state.EntryFile && !equal(digest, intent.OldDigest)) {
		return errors.New("destination no longer matches the durable old-object identity")
	}
	if kind == state.EntryDirectory {
		empty, err := p.directoryEmpty(ctx, dest)
		if err != nil {
			return err
		}
		if !empty {
			return errors.New("unknown or unretired descendants block directory replacement")
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.storage.Rename(dest, old.Ref); err != nil {
		return fmt.Errorf("retire old owned mirror object: %w", err)
	}
	if kind == state.EntryDirectory {
		empty, err := p.directoryEmpty(ctx, old.Ref)
		if err != nil {
			return err
		}
		if !empty {
			return p.restoreUnexpectedChildren(ctx, intent.Path, old.Ref)
		}
	}
	if err := p.storage.SyncDirectory(parentPath(dest)); err != nil {
		return fmt.Errorf("sync retired destination parent: %w", err)
	}
	if err := p.storage.SyncDirectory(retiredDirectory); err != nil {
		return fmt.Errorf("sync retirement namespace: %w", err)
	}
	return nil
}

func (p *Publisher) validateRetirement(ctx context.Context, intent state.Intent, old objectIdentity) error {
	retired, err := p.inspectRetired(ctx, old.Ref, old.Kind, intent.OldDigest)
	if err != nil {
		return err
	}
	if !retired {
		return errors.New("expected old object is absent from its retirement slot")
	}
	if old.Kind == state.EntryDirectory {
		empty, err := p.directoryEmpty(ctx, old.Ref)
		if err != nil {
			return err
		}
		if !empty {
			return errors.New("unknown descendants in retired directory block publication")
		}
	}
	if err := p.storage.SyncDirectory(parentPath(mirrorPath(intent.Path))); err != nil {
		return fmt.Errorf("sync recovered destination parent for retired object: %w", err)
	}
	if err := p.storage.SyncDirectory(retiredDirectory); err != nil {
		return fmt.Errorf("sync recovered retirement namespace: %w", err)
	}
	return nil
}

func (p *Publisher) restoreUnexpectedChildren(ctx context.Context, path, retired string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	destination := mirrorPath(path)
	if _, _, exists, err := p.inspect(ctx, destination); err != nil {
		return err
	} else if exists {
		return errors.New("unexpected descendants in retirement and destination is occupied; preserving both")
	}
	if err := p.storage.Rename(retired, destination); err != nil {
		return errors.Join(errors.New("unexpected descendants block destructive scope change"), fmt.Errorf("restore retired directory: %w", err))
	}
	return errors.Join(
		errors.New("unexpected descendants block destructive scope change"),
		wrapIfError(p.storage.SyncDirectory(parentPath(destination)), "sync restored mirror directory"),
		wrapIfError(p.storage.SyncDirectory(retiredDirectory), "sync restored retirement namespace"),
	)
}

func wrapIfError(err error, action string) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", action, err)
}

func (p *Publisher) install(ctx context.Context, intent state.Intent, prepared objectIdentity, metadata newIdentity) error {
	dest := mirrorPath(intent.Path)
	if intent.Kind == intentFile {
		exists, err := p.destinationMatches(ctx, dest, state.EntryFile, intent.NewDigest)
		if err != nil {
			return err
		}
		if exists {
			staged, err := p.pathExists(prepared.Ref)
			if err != nil {
				return err
			}
			if !staged {
				return nil
			}
		}
		kind, digest, present, inspectErr := p.inspect(ctx, dest)
		if inspectErr != nil {
			return inspectErr
		}
		if present {
			old, decodeErr := decodeOld(intent)
			if decodeErr != nil || old.Kind != kind || (kind == state.EntryFile && !equal(digest, intent.OldDigest)) {
				return errors.New("unowned or unexpected destination blocks prepared file installation")
			}
		}
		if err := p.verifyStagedRef(ctx, prepared.Ref, intent.NewDigest); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := p.storage.Rename(prepared.Ref, dest); err != nil {
			return fmt.Errorf("install prepared file: %w", err)
		}
		return nil
	}
	if intent.Kind == intentDirectory {
		if exists, err := p.directoryAt(ctx, dest); err != nil {
			return err
		} else if exists {
			staged, err := p.pathExists(prepared.Ref)
			if err != nil {
				return err
			}
			if !staged {
				identity, err := p.objectID(dest)
				if err != nil {
					return err
				}
				if identity.Device == metadata.Device && identity.Inode == metadata.Inode {
					return nil
				}
				return errors.New("unexpected directory identity blocks publication replay")
			}
			return errors.New("unexpected destination blocks prepared directory installation")
		}
		identity, err := p.objectID(prepared.Ref)
		if err != nil {
			return err
		}
		if identity.Device != metadata.Device || identity.Inode != metadata.Inode {
			return errors.New("prepared directory identity differs from its durable intent")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := p.storage.Rename(prepared.Ref, dest); err != nil {
			return fmt.Errorf("install prepared directory: %w", err)
		}
		return nil
	}
	return errors.New("unknown publication operation kind")
}

func (p *Publisher) complete(ctx context.Context, intent state.Intent, metadata newIdentity, digest []byte, checkpointRef string) error {
	var entry *state.Entry
	if intent.Kind != intentDelete {
		value := state.Entry{Path: intent.Path, Kind: metadata.Kind, RemoteID: metadata.RemoteID, Validator: metadata.Validator,
			RemoteSize: metadata.Size, RemoteSizeKnown: true, RemoteChecksum: metadata.Checksum,
			ModifiedUnixNano: metadata.ModifiedUnixNS, ObservedUnixNano: metadata.ObservedUnixNano,
			Owned: true, Digest: append([]byte(nil), digest...)}
		entry = &value
	}
	if intent.State != statePublished {
		if err := p.repo.CompleteIntent(ctx, intent, entry, checkpointRef); err != nil {
			return fmt.Errorf("commit published entry and resolve work: %w", err)
		}
	}
	intent.State = statePublished
	old, err := decodeOld(intent)
	if err != nil {
		return err
	}
	return p.reclaimAndForget(ctx, intent, old)
}

func (p *Publisher) reclaimAndForget(ctx context.Context, intent state.Intent, old objectIdentity) error {
	if old.Kind != 0 {
		exists, err := p.inspectRetired(ctx, old.Ref, old.Kind, intent.OldDigest)
		if err != nil {
			return err
		}
		if exists {
			if old.Kind == state.EntryDirectory {
				empty, err := p.directoryEmpty(ctx, old.Ref)
				if err != nil {
					return err
				}
				if !empty {
					return errors.New("unknown descendants appeared in retired directory; preserving it")
				}
				if err := p.storage.RemoveDirectory(old.Ref); err != nil {
					return fmt.Errorf("remove retired empty directory: %w", err)
				}
			} else if err := p.storage.Remove(old.Ref); err != nil {
				return fmt.Errorf("remove retired owned file: %w", err)
			}
		}
		if err := p.storage.SyncDirectory(retiredDirectory); err != nil {
			return fmt.Errorf("sync reclaimed retirement namespace: %w", err)
		}
	}
	_, newMeta, err := decodeNew(intent)
	if err != nil {
		return err
	}
	if intent.Kind == intentDirectory && newMeta.Ref != "" {
		prepared, err := p.pathExists(newMeta.Ref)
		if err != nil {
			return err
		}
		if prepared {
			if err := p.storage.RemoveDirectory(newMeta.Ref); err != nil {
				return fmt.Errorf("remove unused prepared directory: %w", err)
			}
		}
		if err := p.storage.SyncDirectory(retiredDirectory); err != nil {
			return fmt.Errorf("sync prepared directory reclamation: %w", err)
		}
	}
	if err := p.repo.DeleteIntent(ctx, intent.ID); err != nil {
		return fmt.Errorf("remove replayable publication intent: %w", err)
	}
	return nil
}

func (p *Publisher) inspect(ctx context.Context, path string) (state.EntryKind, []byte, bool, error) {
	opened, err := p.storage.OpenFile(path, unix.O_RDONLY, 0)
	if err != nil {
		if isNotExist(err) {
			return 0, nil, false, nil
		}
		return 0, nil, false, fmt.Errorf("inspect confined object %q: %w", path, err)
	}
	info, statErr := opened.Stat()
	if statErr != nil {
		return 0, nil, false, errors.Join(fmt.Errorf("stat confined object %q: %w", path, statErr), opened.Close())
	}
	if info.IsDir() {
		return state.EntryDirectory, nil, true, opened.Close()
	}
	if !info.Mode().IsRegular() {
		return 0, nil, false, errors.Join(fmt.Errorf("confined object %q is not a regular file or directory", path), opened.Close())
	}
	hash := sha256.New()
	_, copyErr := io.CopyBuffer(hash, contextReader{ctx: ctx, reader: opened}, make([]byte, copyBufferSize))
	closeErr := opened.Close()
	if copyErr != nil {
		return 0, nil, false, errors.Join(fmt.Errorf("hash confined object %q: %w", path, copyErr), closeErr)
	}
	if closeErr != nil {
		return 0, nil, false, fmt.Errorf("close confined object %q after hashing: %w", path, closeErr)
	}
	return state.EntryFile, hash.Sum(nil), true, nil
}

func (p *Publisher) inspectRetired(ctx context.Context, path string, expected state.EntryKind, digest []byte) (bool, error) {
	opened, err := p.storage.OpenRetiredObject(path)
	if err != nil {
		if isNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("inspect retired object %q: %w", path, err)
	}
	info, statErr := opened.Stat()
	if statErr != nil {
		return false, errors.Join(fmt.Errorf("stat retired object %q: %w", path, statErr), opened.Close())
	}
	if expected == state.EntryDirectory {
		if !info.IsDir() {
			return false, errors.Join(errors.New("retired object type differs from intent"), opened.Close())
		}
		return true, opened.Close()
	}
	if !info.Mode().IsRegular() {
		return false, errors.Join(errors.New("retired object is not a regular file"), opened.Close())
	}
	hash := sha256.New()
	_, copyErr := io.CopyBuffer(hash, contextReader{ctx: ctx, reader: opened}, make([]byte, copyBufferSize))
	closeErr := opened.Close()
	if copyErr != nil {
		return false, errors.Join(fmt.Errorf("hash retired object: %w", copyErr), closeErr)
	}
	if closeErr != nil {
		return false, fmt.Errorf("close retired object after hashing: %w", closeErr)
	}
	if !equal(hash.Sum(nil), digest) {
		return false, errors.New("retired file digest differs from its intent")
	}
	return true, nil
}

func (p *Publisher) destinationMatches(ctx context.Context, path string, kind state.EntryKind, digest []byte) (bool, error) {
	actualKind, actualDigest, exists, err := p.inspect(ctx, path)
	if err != nil || !exists {
		return false, err
	}
	if actualKind != kind {
		return false, nil
	}
	if kind == state.EntryFile && !equal(actualDigest, digest) {
		return false, nil
	}
	return true, nil
}

func (p *Publisher) directoryAt(ctx context.Context, path string) (bool, error) {
	kind, _, exists, err := p.inspect(ctx, path)
	if err != nil {
		return false, err
	}
	if exists && kind != state.EntryDirectory {
		return false, nil
	}
	return exists, nil
}

func (p *Publisher) directoryEmpty(ctx context.Context, path string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	opened, err := p.openObject(path)
	if err != nil {
		return false, fmt.Errorf("open directory %q for bounded emptiness check: %w", path, err)
	}
	info, err := opened.Stat()
	if err != nil {
		return false, errors.Join(fmt.Errorf("stat directory %q: %w", path, err), opened.Close())
	}
	if !info.IsDir() {
		return false, errors.Join(errors.New("expected directory during emptiness check"), opened.Close())
	}
	entries, readErr := opened.ReadDir(1)
	closeErr := opened.Close()
	if len(entries) > 0 {
		return false, errors.Join(nil, closeErr)
	}
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return false, errors.Join(fmt.Errorf("read directory %q: %w", path, readErr), closeErr)
	}
	return true, closeErr
}

// directoryChildren returns up to limit child names of a directory and whether
// it holds more.
func (p *Publisher) directoryChildren(ctx context.Context, path string, limit int) ([]string, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	opened, err := p.openObject(path)
	if err != nil {
		return nil, false, fmt.Errorf("open directory %q to name its children: %w", path, err)
	}
	entries, readErr := opened.ReadDir(limit + 1)
	closeErr := opened.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return nil, false, errors.Join(fmt.Errorf("read directory %q: %w", path, readErr), closeErr)
	}
	more := len(entries) > limit
	if more {
		entries = entries[:limit]
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names, more, closeErr
}

func (p *Publisher) openObject(path string) (file, error) {
	if strings.HasPrefix(path, retiredDirectory+"/") {
		return p.storage.OpenRetiredObject(path)
	}
	return p.storage.OpenFile(path, unix.O_RDONLY, 0)
}

func (p *Publisher) pathExists(path string) (bool, error) {
	opened, err := p.openObject(path)
	if err != nil {
		if isNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("inspect object existence %q: %w", path, err)
	}
	return true, opened.Close()
}

func (p *Publisher) objectID(path string) (volume.ObjectID, error) {
	opened, err := p.openObject(path)
	if err != nil {
		return volume.ObjectID{}, err
	}
	identity, identityErr := opened.Identity()
	return identity, errors.Join(identityErr, opened.Close())
}

func (p *Publisher) verifyStagedRef(ctx context.Context, ref string, digest []byte) error {
	kind, actual, exists, err := p.inspect(ctx, ref)
	if err != nil {
		return err
	}
	if !exists || kind != state.EntryFile || !equal(actual, digest) {
		return errors.New("staged artifact is missing or contradicts its publication intent")
	}
	return nil
}

func (p *Publisher) setFileMetadata(path string, modifiedNS int64) error {
	opened, err := p.storage.OpenFile(path, unix.O_RDONLY, 0)
	if err != nil {
		return fmt.Errorf("open published file for metadata: %w", err)
	}
	var metadataErr error
	if err := opened.Chmod(0o644); err != nil {
		metadataErr = fmt.Errorf("set published file mode: %w", err)
	}
	if metadataErr == nil && modifiedNS > 0 {
		modified := time.Unix(0, modifiedNS)
		if err := opened.Chtimes(modified, modified); err != nil {
			metadataErr = fmt.Errorf("set published file modification time: %w", err)
		}
	}
	return errors.Join(metadataErr, opened.Close())
}

func (p *Publisher) syncFile(path string) error {
	opened, err := p.storage.OpenFile(path, unix.O_RDONLY, 0)
	if err != nil {
		return fmt.Errorf("open published file for sync: %w", err)
	}
	return errors.Join(opened.Sync(), opened.Close())
}

func decodeOld(intent state.Intent) (objectIdentity, error) {
	if intent.OldIdentity == "" {
		if len(intent.OldDigest) != 0 {
			return objectIdentity{}, errors.New("intent has an old digest without an old object")
		}
		return objectIdentity{}, nil
	}
	var old objectIdentity
	if err := json.Unmarshal([]byte(intent.OldIdentity), &old); err != nil {
		return objectIdentity{}, fmt.Errorf("decode old-object identity: %w", err)
	}
	if !validRetiredRef(old.Ref) || !strings.HasSuffix(old.Ref, ".old") || (old.Kind != state.EntryFile && old.Kind != state.EntryDirectory) || (old.Kind == state.EntryFile && len(intent.OldDigest) != sha256.Size) {
		return objectIdentity{}, errors.New("intent old-object identity is invalid")
	}
	if intent.Kind == intentDelete && (old.AbsenceScanID < 1 || old.FirstSeenNS < 0 || old.LastSeenNS < old.FirstSeenNS || old.Observations < 2 || old.PolicyGeneration < 0) {
		return objectIdentity{}, errors.New("deletion intent lacks valid repeated-absence evidence")
	}
	return old, nil
}

func decodeNew(intent state.Intent) (objectIdentity, newIdentity, error) {
	if intent.Kind == intentDelete {
		if intent.NewIdentity != "" || len(intent.NewDigest) != 0 {
			return objectIdentity{}, newIdentity{}, errors.New("deletion intent unexpectedly has a replacement object")
		}
		return objectIdentity{}, newIdentity{}, nil
	}
	var metadata newIdentity
	if err := json.Unmarshal([]byte(intent.NewIdentity), &metadata); err != nil {
		return objectIdentity{}, newIdentity{}, fmt.Errorf("decode new-object identity: %w", err)
	}
	switch intent.Kind {
	case intentFile:
		if metadata.Kind != state.EntryFile || !validStagingRef(metadata.Ref) || metadata.Size < 0 || len(intent.NewDigest) != sha256.Size || metadata.Adopt && (intent.OldIdentity != "" || len(intent.OldDigest) != 0) {
			return objectIdentity{}, newIdentity{}, errors.New("intent staged-file identity is invalid")
		}
	case intentDirectory:
		if metadata.Kind != state.EntryDirectory || !validRetiredRef(metadata.Ref) || !strings.HasSuffix(metadata.Ref, ".new") || metadata.Inode == 0 || len(intent.NewDigest) != 0 {
			return objectIdentity{}, newIdentity{}, errors.New("intent prepared-directory identity is invalid")
		}
	default:
		return objectIdentity{}, newIdentity{}, errors.New("intent operation kind is unsupported")
	}
	return objectIdentity{Kind: metadata.Kind, Ref: metadata.Ref}, metadata, nil
}

func encodeIdentity(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode publication object identity: %w", err)
	}
	return string(encoded), nil
}

func validateEntry(entry state.Entry, expected state.EntryKind) error {
	if err := validatePath(entry.Path); err != nil {
		return err
	}
	if entry.Path == "" || entry.Kind != expected || !entry.Owned {
		return errors.New("publisher entry path, type or ownership is invalid")
	}
	if expected == state.EntryFile && (entry.RemoteSize < 0 || len(entry.Digest) != sha256.Size) {
		return errors.New("published file size or digest is invalid")
	}
	return nil
}

func validateDirectoryObservation(entry state.Entry) error {
	if err := validatePath(entry.Path); err != nil {
		return err
	}
	if entry.Path == "" || entry.Kind != state.EntryDirectory || !entry.Owned && len(entry.Digest) != 0 {
		return errors.New("directory observation path, type or unowned digest is invalid")
	}
	return nil
}

func validatePath(path string) error {
	if path == "" || len(path) > 4096 || strings.HasPrefix(path, "/") || strings.IndexByte(path, 0) >= 0 {
		return errors.New("mirror path is empty, absolute or too long")
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." {
			return errors.New("mirror path contains an invalid component")
		}
	}
	return nil
}

func mirrorPath(path string) string { return "mirror/" + path }

func parentPath(path string) string {
	index := strings.LastIndexByte(path, '/')
	if index < 0 {
		return ""
	}
	return path[:index]
}

func validStagingRef(ref string) bool {
	const prefix = "control/staging/"
	if len(ref) != len(prefix)+32 || !strings.HasPrefix(ref, prefix) {
		return false
	}
	decoded, err := hex.DecodeString(ref[len(prefix):])
	return err == nil && len(decoded) == 16 && hex.EncodeToString(decoded) == ref[len(prefix):]
}

func validRetiredRef(ref string) bool {
	const prefix = retiredDirectory + "/"
	if !strings.HasPrefix(ref, prefix) || len(ref) != len(prefix)+32+4 {
		return false
	}
	suffix := ref[len(prefix)+32:]
	if suffix != ".old" && suffix != ".new" {
		return false
	}
	decoded, err := hex.DecodeString(ref[len(prefix) : len(prefix)+32])
	return err == nil && len(decoded) == 16 && hex.EncodeToString(decoded) == ref[len(prefix):len(prefix)+32]
}

func randomID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

func equal(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var difference byte
	for index := range left {
		difference |= left[index] ^ right[index]
	}
	return difference == 0
}

func isNotExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOENT)
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}
