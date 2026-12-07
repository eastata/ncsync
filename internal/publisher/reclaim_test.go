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
