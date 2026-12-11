package publisher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/state"
	"ncsync/internal/volume"
)

type reclaimTestFile struct {
	*os.File
}

func (f reclaimTestFile) Identity() (volume.ObjectID, error) {
	info, err := f.Stat()
	if err != nil {
		return volume.ObjectID{}, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return volume.ObjectID{}, errors.New("test file has no syscall identity")
	}
	return volume.ObjectID{Device: uint64(stat.Dev), Inode: stat.Ino}, nil
}

func (f reclaimTestFile) Chtimes(atime, mtime time.Time) error {
	return os.Chtimes(f.Name(), atime, mtime)
}

type reclaimTestStorage struct {
	root string
}

type reclaimSizedFileInfo struct {
	os.FileInfo
	size int64
}

func (i reclaimSizedFileInfo) Size() int64 { return i.size }

type reclaimSizedFile struct {
	file
	size int64
}

func (f reclaimSizedFile) Stat() (os.FileInfo, error) {
	info, err := f.file.Stat()
	if err != nil {
		return nil, err
	}
	return reclaimSizedFileInfo{FileInfo: info, size: f.size}, nil
}

type reclaimSizedStorage struct {
	reclaimTestStorage
	sizes     map[string]int64
	removeErr error
	syncErr   error
	events    *[]string
}

func (s reclaimSizedStorage) record(event string) {
	if s.events != nil {
		*s.events = append(*s.events, event)
	}
}

func (s reclaimSizedStorage) OpenRetiredObject(name string) (file, error) {
	opened, err := s.reclaimTestStorage.OpenRetiredObject(name)
	if err != nil {
		return nil, err
	}
	size, synthetic := s.sizes[name]
	if !synthetic {
		return opened, nil
	}
	return reclaimSizedFile{file: opened, size: size}, nil
}

func (s reclaimSizedStorage) Remove(name string) error {
	s.record("remove:" + name)
	if s.removeErr != nil {
		return s.removeErr
	}
	return s.reclaimTestStorage.Remove(name)
}

func (s reclaimSizedStorage) RemoveDirectory(name string) error {
	s.record("remove-directory:" + name)
	if s.removeErr != nil {
		return s.removeErr
	}
	return s.reclaimTestStorage.RemoveDirectory(name)
}

func (s reclaimSizedStorage) SyncDirectory(name string) error {
	s.record("sync:" + name)
	if s.syncErr != nil {
		return s.syncErr
	}
	return s.reclaimTestStorage.SyncDirectory(name)
}

func (s reclaimTestStorage) path(name string) string {
	return filepath.Join(s.root, filepath.FromSlash(name))
}

func (s reclaimTestStorage) EnsurePrivateDirectory(name string) error {
	return os.MkdirAll(s.path(name), 0o700)
}

func (s reclaimTestStorage) OpenFile(name string, flags int, mode os.FileMode) (file, error) {
	opened, err := os.OpenFile(s.path(name), flags, mode)
	if err != nil {
		return nil, err
	}
	return reclaimTestFile{File: opened}, nil
}

func (s reclaimTestStorage) OpenRetiredObject(name string) (file, error) {
	opened, err := os.Open(s.path(name))
	if err != nil {
		return nil, err
	}
	return reclaimTestFile{File: opened}, nil
}

func (s reclaimTestStorage) Mkdir(name string, mode os.FileMode) error {
	return os.Mkdir(s.path(name), mode)
}

func (s reclaimTestStorage) Rename(oldName, newName string) error {
	return os.Rename(s.path(oldName), s.path(newName))
}

func (s reclaimTestStorage) Remove(name string) error {
	return os.Remove(s.path(name))
}

func (s reclaimTestStorage) RemoveDirectory(name string) error {
	return os.Remove(s.path(name))
}

func (s reclaimTestStorage) SyncDirectory(string) error { return nil }

type reclaimIntentPageCall struct {
	status int
	cursor state.IntentCursor
	limit  int
}

type reclaimTestRepository struct {
	intents map[string]state.Intent
	calls   []reclaimIntentPageCall
	events  *[]string
}

func (*reclaimTestRepository) GetEntry(context.Context, string) (state.Entry, bool, error) {
	return state.Entry{}, false, nil
}

func (*reclaimTestRepository) HasAuditRepair(context.Context, string) (bool, error) {
	return false, nil
}

func (*reclaimTestRepository) GetCheckpoint(context.Context, string) (state.Checkpoint, bool, error) {
	return state.Checkpoint{}, false, nil
}

func (*reclaimTestRepository) GetAbsenceCandidate(context.Context, string) (state.AbsenceCandidate, bool, error) {
	return state.AbsenceCandidate{}, false, nil
}

func (*reclaimTestRepository) CreateIntent(context.Context, state.Intent) error { return nil }

func (*reclaimTestRepository) CreateDeletionIntent(context.Context, state.Intent, state.AbsenceCandidate) error {
	return nil
}

func (*reclaimTestRepository) AdvanceIntent(context.Context, state.Intent, int, int) error {
	return nil
}

func (*reclaimTestRepository) CompleteIntent(context.Context, state.Intent, *state.Entry, string) error {
	return nil
}

func (r *reclaimTestRepository) DeleteIntent(_ context.Context, id string) error {
	if _, found := r.intents[id]; !found {
		return errors.New("test intent does not exist")
	}
	if r.events != nil {
		*r.events = append(*r.events, "delete-intent:"+id)
	}
	delete(r.intents, id)
	return nil
}

func (r *reclaimTestRepository) IntentsPage(_ context.Context, status int, cursor state.IntentCursor, limit int) ([]state.Intent, error) {
	r.calls = append(r.calls, reclaimIntentPageCall{status: status, cursor: cursor, limit: limit})
	intents := make([]state.Intent, 0)
	for _, intent := range r.intents {
		if intent.State != status {
			continue
		}
		if cursor.Valid && (intent.CreatedUnixNS < cursor.CreatedUnixNS ||
			intent.CreatedUnixNS == cursor.CreatedUnixNS && intent.ID <= cursor.ID) {
			continue
		}
		intents = append(intents, intent)
	}
	sort.Slice(intents, func(i, j int) bool {
		if intents[i].CreatedUnixNS != intents[j].CreatedUnixNS {
			return intents[i].CreatedUnixNS < intents[j].CreatedUnixNS
		}
		return intents[i].ID < intents[j].ID
	})
	if len(intents) > limit {
		intents = intents[:limit]
	}
	return intents, nil
}

func TestReclaimPublishedRemovesAgedCompletedArtifactsInBoundedPages(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	retiredRoot := filepath.Join(root, filepath.FromSlash(retiredDirectory))
	if err := os.MkdirAll(retiredRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	storage := reclaimTestStorage{root: root}
	repository := &reclaimTestRepository{intents: make(map[string]state.Intent)}

	var oldIDs []string
	for index, created := range []int64{10, 20, 30} {
		id := hex.EncodeToString([]byte{
			0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, byte(index + 1),
		})
		intent, payload := makeReclaimTestIntent(t, id, created, statePublished)
		repository.intents[id] = intent
		oldIDs = append(oldIDs, id)
		if err := os.WriteFile(storage.path(retiredDirectory+"/"+id+".old"), payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	youngID := hex.EncodeToString([]byte{
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4,
	})
	youngIntent, youngPayload := makeReclaimTestIntent(t, youngID, 300, statePublished)
	repository.intents[youngID] = youngIntent
	if err := os.WriteFile(storage.path(retiredDirectory+"/"+youngID+".old"), youngPayload, 0o600); err != nil {
		t.Fatal(err)
	}

	pendingID := hex.EncodeToString([]byte{
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 5,
	})
	pendingIntent, pendingPayload := makeReclaimTestIntent(t, pendingID, 5, stateRetired)
	repository.intents[pendingID] = pendingIntent
	if err := os.WriteFile(storage.path(retiredDirectory+"/"+pendingID+".old"), pendingPayload, 0o600); err != nil {
		t.Fatal(err)
	}

	published := &Publisher{storage: storage, repo: repository, replayed: true}
	cursor, done, err := published.ReclaimPublished(ctx, state.IntentCursor{}, 100, 2, 1<<20, 16)
	if err != nil || done {
		t.Fatalf("first completed-intent page = (%+v, %v, %v), want bounded unfinished page", cursor, done, err)
	}
	if cursor != (state.IntentCursor{CreatedUnixNS: 20, ID: oldIDs[1], Valid: true}) {
		t.Fatalf("first page cursor = %+v, want second completed intent", cursor)
	}
	for _, id := range oldIDs[:2] {
		assertReclaimTestObjectMissing(t, storage.path(retiredDirectory+"/"+id+".old"))
		if _, found := repository.intents[id]; found {
			t.Errorf("completed intent %q remains after first page", id)
		}
	}

	cursor, done, err = published.ReclaimPublished(ctx, cursor, 100, 2, 1<<20, 16)
	if err != nil || done {
		t.Fatalf("second completed-intent page = (%+v, %v, %v), want page ending at young intent", cursor, done, err)
	}
	if cursor != (state.IntentCursor{CreatedUnixNS: 300, ID: youngID, Valid: true}) {
		t.Fatalf("second page cursor = %+v, want young completed-intent boundary", cursor)
	}
	assertReclaimTestObjectMissing(t, storage.path(retiredDirectory+"/"+oldIDs[2]+".old"))
	if _, found := repository.intents[oldIDs[2]]; found {
		t.Errorf("aged completed intent %q remains after second page", oldIDs[2])
	}
	assertReclaimTestObjectExists(t, storage.path(retiredDirectory+"/"+youngID+".old"))
	if _, found := repository.intents[youngID]; !found {
		t.Error("young completed intent was reclaimed before cutoff")
	}
	assertReclaimTestObjectExists(t, storage.path(retiredDirectory+"/"+pendingID+".old"))
	if _, found := repository.intents[pendingID]; !found {
		t.Error("unfinished intent was reclaimed")
	}

	cursor, done, err = published.ReclaimPublished(ctx, cursor, 100, 2, 1<<20, 16)
	if err != nil || !done || cursor != (state.IntentCursor{}) {
		t.Fatalf("final bounded page = (%+v, %v, %v), want empty completed page", cursor, done, err)
	}
	if len(repository.calls) != 3 {
		t.Fatalf("completed-intent page calls = %d, want 3", len(repository.calls))
	}
	wantCursors := []state.IntentCursor{{}, {CreatedUnixNS: 20, ID: oldIDs[1], Valid: true},
		{CreatedUnixNS: 300, ID: youngID, Valid: true}}
	for index, call := range repository.calls {
		if call.status != statePublished || call.limit != 2 || call.cursor != wantCursors[index] {
			t.Errorf("page call %d = %+v, want status published, limit 2, cursor %+v", index+1, call, wantCursors[index])
		}
	}
}

func TestReclaimLargeRetirementArtifacts(t *testing.T) {
	ctx := context.Background()
	makeID := func(last byte) string {
		return hex.EncodeToString([]byte{
			0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, last,
		})
	}
	setup := func(t *testing.T, intents ...state.Intent) (reclaimTestStorage, *reclaimTestRepository) {
		t.Helper()
		root := t.TempDir()
		storage := reclaimTestStorage{root: root}
		if err := os.MkdirAll(storage.path(retiredDirectory), 0o700); err != nil {
			t.Fatal(err)
		}
		repository := &reclaimTestRepository{intents: make(map[string]state.Intent)}
		for _, intent := range intents {
			repository.intents[intent.ID] = intent
		}
		return storage, repository
	}
	writeArtifact := func(t *testing.T, storage reclaimTestStorage, intent state.Intent, payload []byte) {
		t.Helper()
		old, err := decodeOld(intent)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(storage.path(old.Ref), payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	assertPresence := func(t *testing.T, repository *reclaimTestRepository, storage reclaimTestStorage, intent state.Intent, wantIntent, wantObject bool) {
		t.Helper()
		old, err := decodeOld(intent)
		if err != nil {
			t.Fatal(err)
		}
		_, intentFound := repository.intents[intent.ID]
		_, objectErr := os.Stat(storage.path(old.Ref))
		objectFound := objectErr == nil
		if intentFound != wantIntent || objectFound != wantObject {
			t.Errorf("intent/object existence = %v/%v, want %v/%v (stat error %v)", intentFound, objectFound, wantIntent, wantObject, objectErr)
		}
	}
	assertRemaining := func(t *testing.T, repository *reclaimTestRepository, storage reclaimTestStorage, intent state.Intent, exists bool) {
		t.Helper()
		assertPresence(t, repository, storage, intent, exists, exists)
	}
	assertEvents := func(t *testing.T, events, want []string) {
		t.Helper()
		if len(events) != len(want) {
			t.Fatalf("storage/repository events = %v, want %v", events, want)
		}
		for i := range want {
			if events[i] != want[i] {
				t.Fatalf("storage/repository events = %v, want %v", events, want)
			}
		}
	}

	for _, test := range []struct {
		name string
		size int64
	}{
		{name: "above target", size: 6},
		{name: "MaxInt64", size: int64(^uint64(0) >> 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			id1, id2, id3 := makeID(1), makeID(2), makeID(3)
			first, firstPayload := makeReclaimTestIntent(t, id1, 10, statePublished)
			second, secondPayload := makeReclaimTestIntent(t, id2, 20, statePublished)
			third, thirdPayload := makeReclaimTestIntent(t, id3, 30, statePublished)
			base, repository := setup(t, first, second, third)
			writeArtifact(t, base, first, firstPayload)
			writeArtifact(t, base, second, secondPayload)
			writeArtifact(t, base, third, thirdPayload)
			firstOld, _ := decodeOld(first)
			secondOld, _ := decodeOld(second)
			thirdOld, _ := decodeOld(third)
			storage := reclaimSizedStorage{reclaimTestStorage: base, sizes: map[string]int64{
				firstOld.Ref: test.size, secondOld.Ref: test.size,
				thirdOld.Ref: 2,
			}}
			published := &Publisher{storage: storage, repo: repository, replayed: true}
			cursor, done, err := published.ReclaimPublished(ctx, state.IntentCursor{}, 100, 3, 5, 1)
			if err != nil || done {
				t.Fatalf("oversized-object batch = (%+v, %v, %v), want one-object partial page", cursor, done, err)
			}
			if cursor != (state.IntentCursor{CreatedUnixNS: first.CreatedUnixNS, ID: first.ID, Valid: true}) {
				t.Fatalf("cursor after oversized object = %+v, want first intent", cursor)
			}
			assertRemaining(t, repository, base, first, false)
			assertRemaining(t, repository, base, second, true)
			assertRemaining(t, repository, base, third, true)
		})
	}

	t.Run("inode limit", func(t *testing.T) {
		id := makeID(4)
		oldRef, newRef := retiredDirectory+"/"+id+".old", retiredDirectory+"/"+id+".new"
		oldIdentity, _ := json.Marshal(objectIdentity{Kind: state.EntryDirectory, Ref: oldRef})
		newIdentity, _ := json.Marshal(newIdentity{Kind: state.EntryDirectory, Ref: newRef, Inode: 1})
		intent := state.Intent{ID: id, Version: intentVersion, Kind: intentDirectory, Path: "directory",
			State: statePublished, OldIdentity: string(oldIdentity), NewIdentity: string(newIdentity), CreatedUnixNS: 10}
		base, repository := setup(t, intent)
		if err := os.Mkdir(base.path(oldRef), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(base.path(newRef), 0o700); err != nil {
			t.Fatal(err)
		}
		storage := reclaimSizedStorage{reclaimTestStorage: base, sizes: map[string]int64{oldRef: 6, newRef: 0}}
		published := &Publisher{storage: storage, repo: repository, replayed: true}
		cursor, done, err := published.ReclaimPublished(ctx, state.IntentCursor{}, 100, 1, 5, 1)
		if err != nil || done || cursor != (state.IntentCursor{CreatedUnixNS: intent.CreatedUnixNS, ID: intent.ID, Valid: true}) {
			t.Fatalf("over-inode-limit page = (%+v, %v, %v), want bounded page without reclaim", cursor, done, err)
		}
		if _, found := repository.intents[id]; !found {
			t.Fatal("two-inode directory intent was reclaimed under a one-inode limit")
		}
		assertReclaimTestObjectExists(t, base.path(oldRef))
		assertReclaimTestObjectExists(t, base.path(newRef))
	})

	t.Run("zero and missing objects then cursor wrap", func(t *testing.T) {
		zero := state.Intent{ID: makeID(5), Version: intentVersion, Kind: intentDelete,
			Path: "zero-cost", State: statePublished, CreatedUnixNS: 10}
		missing, _ := makeReclaimTestIntent(t, makeID(6), 20, statePublished)
		large, payload := makeReclaimTestIntent(t, makeID(7), 30, statePublished)
		base, repository := setup(t, zero, missing, large)
		writeArtifact(t, base, large, payload)
		largeOld, _ := decodeOld(large)
		storage := reclaimSizedStorage{reclaimTestStorage: base, sizes: map[string]int64{largeOld.Ref: 6}}
		published := &Publisher{storage: storage, repo: repository, replayed: true}
		cursor, done, err := published.ReclaimPublished(ctx, state.IntentCursor{}, 100, 3, 5, 2)
		if err != nil || done {
			t.Fatalf("zero/missing-object page = (%+v, %v, %v), want a full page", cursor, done, err)
		}
		if cursor != (state.IntentCursor{CreatedUnixNS: large.CreatedUnixNS, ID: large.ID, Valid: true}) {
			t.Fatalf("cursor after skipped oversized object = %+v, want large intent", cursor)
		}
		if _, found := repository.intents[zero.ID]; found {
			t.Error("zero-cost completed intent was not processed")
		}
		if _, found := repository.intents[missing.ID]; found {
			t.Error("missing-object completed intent was not processed")
		}
		assertRemaining(t, repository, base, large, true)

		// Follow the cursor returned for this partial page to its actual end
		// before the caller wraps; this confirms the skipped object was scanned.
		cursor, done, err = published.ReclaimPublished(ctx, cursor, 100, 3, 5, 2)
		if err != nil || !done || cursor != (state.IntentCursor{}) {
			t.Fatalf("post-skip cursor completion = (%+v, %v, %v), want empty completed page", cursor, done, err)
		}

		// After completing the scan, the caller wraps to the beginning; now
		// the previously skipped object is first and may use the empty batch.
		cursor, done, err = published.ReclaimPublished(ctx, state.IntentCursor{}, 100, 3, 5, 2)
		if err != nil || !done || cursor != (state.IntentCursor{CreatedUnixNS: large.CreatedUnixNS, ID: large.ID, Valid: true}) {
			t.Fatalf("wrapped oversized-object page = (%+v, %v, %v), want sole completed intent", cursor, done, err)
		}
		assertRemaining(t, repository, base, large, false)
	})

	t.Run("cancellation preserves intent and artifact", func(t *testing.T) {
		intent, payload := makeReclaimTestIntent(t, makeID(10), 10, statePublished)
		base, repository := setup(t, intent)
		writeArtifact(t, base, intent, payload)
		old, _ := decodeOld(intent)
		storage := reclaimSizedStorage{reclaimTestStorage: base, sizes: map[string]int64{old.Ref: 6}}
		published := &Publisher{storage: storage, repo: repository, replayed: true}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if _, _, err := published.ReclaimPublished(cancelled, state.IntentCursor{}, 100, 1, 5, 1); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled reclamation error = %v, want context cancellation", err)
		}
		assertRemaining(t, repository, base, intent, true)
	})

	t.Run("replay after unlink failure", func(t *testing.T) {
		intent, payload := makeReclaimTestIntent(t, makeID(8), 10, statePublished)
		base, repository := setup(t, intent)
		writeArtifact(t, base, intent, payload)
		old, _ := decodeOld(intent)
		unlinkFailure := errors.New("unlink failed")
		events := []string{}
		repository.events = &events
		storage := reclaimSizedStorage{reclaimTestStorage: base,
			sizes: map[string]int64{old.Ref: 6}, removeErr: unlinkFailure, events: &events}
		published := &Publisher{storage: storage, repo: repository, replayed: true}
		_, _, err := published.ReclaimPublished(ctx, state.IntentCursor{}, 100, 1, 5, 1)
		if !errors.Is(err, ErrBlocked) || !errors.Is(err, unlinkFailure) {
			t.Fatalf("unlink failure identity = %v, want ErrBlocked and %v", err, unlinkFailure)
		}
		assertRemaining(t, repository, base, intent, true)
		assertEvents(t, events, []string{"remove:" + old.Ref})

		if _, _, blockedErr := published.ReclaimPublished(ctx, state.IntentCursor{}, 100, 1, 5, 1); !errors.Is(blockedErr, ErrBlocked) || !errors.Is(blockedErr, unlinkFailure) {
			t.Fatalf("reclamation after latched unlink failure = %v, want ErrBlocked and original cause", blockedErr)
		}
		assertEvents(t, events, []string{"remove:" + old.Ref})

		storage.removeErr = nil
		published.storage = storage
		if err := published.Replay(ctx); err != nil {
			t.Fatalf("replay after unlink failure: %v", err)
		}
		assertRemaining(t, repository, base, intent, false)
		assertEvents(t, events, []string{
			"remove:" + old.Ref,
			"remove:" + old.Ref, "sync:" + retiredDirectory, "delete-intent:" + intent.ID,
		})
	})

	t.Run("replay after post-unlink sync failure", func(t *testing.T) {
		intent, payload := makeReclaimTestIntent(t, makeID(11), 10, statePublished)
		base, repository := setup(t, intent)
		writeArtifact(t, base, intent, payload)
		old, _ := decodeOld(intent)
		syncFailure := errors.New("directory sync failed")
		events := []string{}
		repository.events = &events
		storage := reclaimSizedStorage{reclaimTestStorage: base,
			sizes: map[string]int64{old.Ref: 6}, syncErr: syncFailure, events: &events}
		published := &Publisher{storage: storage, repo: repository, replayed: true}
		_, _, err := published.ReclaimPublished(ctx, state.IntentCursor{}, 100, 1, 5, 1)
		if !errors.Is(err, ErrBlocked) || !errors.Is(err, syncFailure) {
			t.Fatalf("initial sync failure identity = %v, want ErrBlocked and %v", err, syncFailure)
		}
		assertPresence(t, repository, base, intent, true, false)
		assertEvents(t, events, []string{"remove:" + old.Ref, "sync:" + retiredDirectory})

		if err := published.Replay(ctx); !errors.Is(err, ErrBlocked) || !errors.Is(err, syncFailure) {
			t.Fatalf("replay while directory sync fails = %v, want ErrBlocked and identity %v", err, syncFailure)
		}
		if err := published.checkReady(); !errors.Is(err, ErrBlocked) || !errors.Is(err, syncFailure) {
			t.Fatalf("publisher readiness after failed replay = %v, want retained latch and cause", err)
		}
		assertPresence(t, repository, base, intent, true, false)
		assertEvents(t, events, []string{
			"remove:" + old.Ref, "sync:" + retiredDirectory,
			"sync:" + retiredDirectory,
		})

		storage.syncErr = nil
		published.storage = storage
		if err := published.Replay(ctx); err != nil {
			t.Fatalf("replay after directory sync recovers: %v", err)
		}
		assertRemaining(t, repository, base, intent, false)
		assertEvents(t, events, []string{
			"remove:" + old.Ref, "sync:" + retiredDirectory,
			"sync:" + retiredDirectory, "sync:" + retiredDirectory,
			"delete-intent:" + intent.ID,
		})
	})

	t.Run("replay syncs missing prepared directory before forgetting", func(t *testing.T) {
		id := makeID(12)
		preparedRef := retiredDirectory + "/" + id + ".new"
		newIdentity, err := json.Marshal(newIdentity{Kind: state.EntryDirectory, Ref: preparedRef, Inode: 1})
		if err != nil {
			t.Fatal(err)
		}
		intent := state.Intent{ID: id, Version: intentVersion, Kind: intentDirectory, Path: "directory",
			State: statePublished, NewIdentity: string(newIdentity), CreatedUnixNS: 10}
		base, repository := setup(t, intent)
		if err := os.Mkdir(base.path(preparedRef), 0o700); err != nil {
			t.Fatal(err)
		}
		syncFailure := errors.New("prepared directory sync failed")
		events := []string{}
		repository.events = &events
		storage := reclaimSizedStorage{reclaimTestStorage: base, syncErr: syncFailure, events: &events}
		published := &Publisher{storage: storage, repo: repository, replayed: true}
		_, _, err = published.ReclaimPublished(ctx, state.IntentCursor{}, 100, 1, 1, 1)
		if !errors.Is(err, ErrBlocked) || !errors.Is(err, syncFailure) {
			t.Fatalf("prepared directory sync failure identity = %v, want ErrBlocked and %v", err, syncFailure)
		}
		assertReclaimTestObjectMissing(t, base.path(preparedRef))
		if _, found := repository.intents[intent.ID]; !found {
			t.Fatal("prepared-directory intent was forgotten after sync failure")
		}
		assertEvents(t, events, []string{"remove-directory:" + preparedRef, "sync:" + retiredDirectory})

		if err := published.Replay(ctx); !errors.Is(err, ErrBlocked) || !errors.Is(err, syncFailure) {
			t.Fatalf("replay while prepared directory sync fails = %v, want ErrBlocked and identity %v", err, syncFailure)
		}
		if _, found := repository.intents[intent.ID]; !found {
			t.Fatal("intent was forgotten while missing prepared directory namespace remained unsynced")
		}
		assertEvents(t, events, []string{
			"remove-directory:" + preparedRef, "sync:" + retiredDirectory,
			"sync:" + retiredDirectory,
		})

		storage.syncErr = nil
		published.storage = storage
		if err := published.Replay(ctx); err != nil {
			t.Fatalf("replay after prepared directory sync recovers: %v", err)
		}
		if _, found := repository.intents[intent.ID]; found {
			t.Fatal("prepared-directory intent remains after successful replay")
		}
		assertEvents(t, events, []string{
			"remove-directory:" + preparedRef, "sync:" + retiredDirectory,
			"sync:" + retiredDirectory, "sync:" + retiredDirectory,
			"delete-intent:" + intent.ID,
		})
	})

	t.Run("actual digest remains authoritative", func(t *testing.T) {
		intent, payload := makeReclaimTestIntent(t, makeID(9), 10, statePublished)
		base, repository := setup(t, intent)
		old, _ := decodeOld(intent)
		payload[0] ^= 0xff
		if err := os.WriteFile(base.path(old.Ref), payload, 0o600); err != nil {
			t.Fatal(err)
		}
		storage := reclaimSizedStorage{reclaimTestStorage: base, sizes: map[string]int64{old.Ref: int64(^uint64(0) >> 1)}}
		published := &Publisher{storage: storage, repo: repository, replayed: true}
		if _, _, err := published.ReclaimPublished(ctx, state.IntentCursor{}, 100, 1, 5, 1); err == nil {
			t.Fatal("retired object with an unproven digest was reclaimed")
		}
		assertRemaining(t, repository, base, intent, true)
	})
}

func makeReclaimTestIntent(t *testing.T, id string, created int64, status int) (state.Intent, []byte) {
	t.Helper()
	payload := []byte("previously published bytes " + id)
	oldDigest := sha256.Sum256(payload)
	oldIdentity, err := json.Marshal(objectIdentity{
		Kind: state.EntryFile, Ref: retiredDirectory + "/" + id + ".old",
	})
	if err != nil {
		t.Fatal(err)
	}
	newDigest := sha256.Sum256([]byte("new"))
	newIdentity, err := json.Marshal(newIdentity{
		Kind: state.EntryFile, Ref: "control/staging/" + id, Size: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	return state.Intent{
		ID: id, Version: intentVersion, Kind: intentFile, Path: "file-" + id,
		State: status, OldIdentity: string(oldIdentity), OldDigest: oldDigest[:],
		NewIdentity: string(newIdentity), NewDigest: newDigest[:], CreatedUnixNS: created,
	}, payload
}

func assertReclaimTestObjectMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("object %q remains or stat failed unexpectedly: %v", path, err)
	}
}

func assertReclaimTestObjectExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("object %q was removed or stat failed: %v", path, err)
	}
}
