package publisher

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ncsync/internal/state"
)

type recoveryStorage struct {
	reclaimTestStorage
	failDir           string
	failAt            int
	syncs             map[string]int
	syncErr           error
	failAlways        bool
	events            *[]string
	renameFrom        string
	renameTo          string
	renameErr         error
	stagedCloseTraced bool
}

type recoveryObservedFile struct {
	file
	events     *[]string
	name       string
	traceClose bool
}

func (f recoveryObservedFile) Sync() error {
	if f.events != nil {
		*f.events = append(*f.events, "sync-file:"+f.name)
	}
	return f.file.Sync()
}

func (f recoveryObservedFile) Close() error {
	err := f.file.Close()
	if f.traceClose && f.events != nil {
		*f.events = append(*f.events, "close-file:"+f.name)
	}
	return err
}

func (s *recoveryStorage) record(event string) {
	if s.events != nil {
		*s.events = append(*s.events, event)
	}
}

func (s *recoveryStorage) OpenFile(name string, flags int, mode os.FileMode) (file, error) {
	opened, err := s.reclaimTestStorage.OpenFile(name, flags, mode)
	if err != nil {
		return nil, err
	}
	traceClose := s.events != nil && strings.HasPrefix(name, "control/staging/") && !s.stagedCloseTraced
	if traceClose {
		s.stagedCloseTraced = true
	}
	return recoveryObservedFile{file: opened, events: s.events, name: name, traceClose: traceClose}, nil
}

func (s *recoveryStorage) Rename(oldName, newName string) error {
	event := "rename:" + oldName + "->" + newName
	if s.events != nil {
		switch {
		case oldName == "mirror/file" && strings.HasSuffix(newName, ".old"):
			event = "rename:mirror/file->retired-old"
		case strings.HasPrefix(oldName, retiredDirectory+"/") && strings.HasSuffix(oldName, ".old") && newName == "mirror/file":
			event = "rename:retired-old->mirror/file"
		case strings.HasPrefix(oldName, retiredDirectory+"/") && strings.HasSuffix(oldName, ".new") && newName == "mirror/file":
			event = "rename:retired-new->mirror/file"
		}
		*s.events = append(*s.events, event)
	}
	if s.renameErr != nil && oldName == s.renameFrom && newName == s.renameTo {
		return s.renameErr
	}
	return s.reclaimTestStorage.Rename(oldName, newName)
}

func (s *recoveryStorage) Remove(name string) error {
	event := "remove:" + name
	if strings.HasPrefix(name, retiredDirectory+"/") && strings.HasSuffix(name, ".old") {
		event = "remove:retired-old"
	}
	s.record(event)
	return s.reclaimTestStorage.Remove(name)
}

func (s *recoveryStorage) RemoveDirectory(name string) error {
	event := "remove-dir:" + name
	if strings.HasPrefix(name, retiredDirectory+"/") {
		event = "remove-dir:retired"
	}
	s.record(event)
	return s.reclaimTestStorage.RemoveDirectory(name)
}

func (s *recoveryStorage) SyncDirectory(name string) error {
	if s.syncs == nil {
		s.syncs = make(map[string]int)
	}
	s.syncs[name]++
	event := "sync-dir:" + name
	if strings.HasPrefix(name, retiredDirectory+"/") && strings.HasSuffix(name, ".new") {
		event = "sync-dir:retired-new"
	}
	s.record(event)
	if name == s.failDir && s.syncErr != nil && (s.failAlways || s.syncs[name] == s.failAt) {
		return s.syncErr
	}
	return s.reclaimTestStorage.SyncDirectory(name)
}

type recoveryRepository struct {
	*reclaimTestRepository
	events               *[]string
	checkpoint           state.Checkpoint
	checkpointExists     bool
	entry                state.Entry
	entryExists          bool
	completeCalls        int
	completedCheckpoint  string
	createErr            error
	advanceErr           error
	completeErr          error
	completeBeforeEffect bool
}

func (r *recoveryRepository) record(event string) {
	if r.events != nil {
		*r.events = append(*r.events, event)
	}
}

func (r *recoveryRepository) GetCheckpoint(context.Context, string) (state.Checkpoint, bool, error) {
	return r.checkpoint, r.checkpointExists, nil
}

func (r *recoveryRepository) GetEntry(context.Context, string) (state.Entry, bool, error) {
	return r.entry, r.entryExists, nil
}

func (r *recoveryRepository) CreateIntent(_ context.Context, intent state.Intent) error {
	r.record("create-intent")
	if r.createErr != nil {
		return r.createErr
	}
	r.intents[intent.ID] = intent
	return nil
}

func (r *recoveryRepository) AdvanceIntent(_ context.Context, intent state.Intent, _, next int) error {
	r.record("advance-intent")
	intent.State = next
	r.intents[intent.ID] = intent
	return r.advanceErr
}

func (r *recoveryRepository) CompleteIntent(_ context.Context, intent state.Intent, entry *state.Entry, checkpointRef string) error {
	r.record("complete-attempt")
	if r.completeErr != nil && r.completeBeforeEffect {
		return r.completeErr
	}
	r.completeCalls++
	r.completedCheckpoint = checkpointRef
	if entry != nil {
		r.entry = *entry
		r.entryExists = true
	}
	r.checkpointExists = false
	intent.State = statePublished
	r.intents[intent.ID] = intent
	r.record("complete-effect")
	return r.completeErr
}

func (r *recoveryRepository) DeleteIntent(_ context.Context, id string) error {
	r.record("delete-intent")
	if _, found := r.intents[id]; !found {
		return errors.New("test intent does not exist")
	}
	delete(r.intents, id)
	return nil
}

func TestPublisherNamespaceBarriers(t *testing.T) {
	for _, test := range []struct {
		name       string
		failDir    string
		failAt     int
		failAlways bool
		preIntent  bool
	}{
		{name: "before intent commit", failDir: "control/staging", failAlways: true, preIntent: true},
		{name: "after install destination barrier", failDir: "mirror", failAt: 1},
		{name: "after install completion barrier", failDir: "control/staging", failAt: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			publisher, storage, repo, entry, ref, oldPayload, newPayload, cause := newRecoveryPublisher(t, test.failDir, test.failAt, test.failAlways)
			if err := publisher.Replay(context.Background()); err != nil {
				t.Fatalf("initial replay: %v", err)
			}

			err := publisher.PublishFile(context.Background(), entry, ref)
			assertBlockedCause(t, err, cause)
			if err := publisher.checkReady(); !errors.Is(err, ErrBlocked) || !errors.Is(err, cause) {
				t.Fatalf("publisher readiness after barrier failure = %v, want ErrBlocked and original cause", err)
			}
			if err := publisher.PublishFile(context.Background(), entry, ref); !errors.Is(err, ErrBlocked) || !errors.Is(err, cause) {
				t.Fatalf("subsequent publication = %v, want ErrBlocked and first cause", err)
			}
			wantCheckpoint := state.Checkpoint{
				Path: entry.Path, Offset: entry.RemoteSize, Digest: append([]byte(nil), entry.Digest...), ArtifactRef: ref,
			}
			assertRecoveryCheckpoint(t, repo, wantCheckpoint)
			if repo.completeCalls != 0 {
				t.Fatalf("CompleteIntent calls before successful replay = %d, want 0", repo.completeCalls)
			}

			if test.preIntent {
				if len(repo.intents) != 0 {
					t.Fatalf("pre-intent failure persisted %d intents, want none", len(repo.intents))
				}
				assertRecoveryPathExists(t, storage.path(ref))
				assertRecoveryBytes(t, storage.path("mirror/file"), oldPayload)
			} else {
				if len(repo.intents) != 1 {
					t.Fatalf("post-intent failure retained %d intents, want one", len(repo.intents))
				}
				var intent state.Intent
				for _, intent = range repo.intents {
				}
				newObject, _, decodeErr := decodeNew(intent)
				if decodeErr != nil || newObject.Ref != ref {
					t.Fatalf("recovery intent stage reference = %q, decode error = %v; want %q", newObject.Ref, decodeErr, ref)
				}
				if !reflect.DeepEqual(intent.NewDigest, entry.Digest) {
					t.Fatalf("recovery intent digest = %x, want %x", intent.NewDigest, entry.Digest)
				}
				assertRecoveryPathMissing(t, storage.path(ref))
				assertRecoveryBytes(t, storage.path("mirror/file"), newPayload)
				if intent.State != stateRetired {
					t.Fatalf("intent state after installed-object barrier failure = %d, want unfinished retired state", intent.State)
				}
				assertRecoveryCheckpoint(t, repo, wantCheckpoint)
				if repo.completeCalls != 0 {
					t.Fatalf("CompleteIntent calls after barrier failure = %d, want 0", repo.completeCalls)
				}

				if !test.failAlways {
					storage.failAt = storage.syncs[storage.failDir] + 1
				}
				err := publisher.Replay(context.Background())
				assertBlockedCause(t, err, cause)
				if err := publisher.checkReady(); !errors.Is(err, ErrBlocked) || !errors.Is(err, cause) {
					t.Fatalf("publisher readiness after failed replay = %v, want latch and original cause", err)
				}
			}

			storage.syncErr = nil
			if err := publisher.Replay(context.Background()); err != nil {
				t.Fatalf("replay after namespace recovery: %v", err)
			}
			if err := publisher.checkReady(); err != nil {
				t.Fatalf("successful replay did not clear blocked state: %v", err)
			}
			if len(repo.intents) != 0 {
				t.Fatalf("successful replay retained %d intents", len(repo.intents))
			}
			if test.preIntent {
				if repo.completeCalls != 0 {
					t.Fatalf("replay without a durable intent called CompleteIntent %d times, want 0", repo.completeCalls)
				}
				assertRecoveryCheckpoint(t, repo, wantCheckpoint)
				assertRecoveryPathExists(t, storage.path(ref))
				assertRecoveryBytes(t, storage.path("mirror/file"), oldPayload)
			} else {
				if repo.completeCalls != 1 || repo.completedCheckpoint != ref {
					t.Fatalf("successful replay completion = (%d calls, checkpoint %q), want one completion consuming %q",
						repo.completeCalls, repo.completedCheckpoint, ref)
				}
				assertRecoveryCheckpointMissing(t, repo)
				assertRecoveryBytes(t, storage.path("mirror/file"), newPayload)
			}
		})
	}

	t.Run("cancellation does not clear latch", func(t *testing.T) {
		publisher, _, _, entry, ref, _, _, _ := newRecoveryPublisher(t, "", 0, false)
		if err := publisher.Replay(context.Background()); err != nil {
			t.Fatalf("initial replay: %v", err)
		}
		cancelled, cancel := context.WithCancel(context.Background())
		cancel()
		err := publisher.PublishFile(cancelled, entry, ref)
		if !errors.Is(err, ErrBlocked) || !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled publication = %v, want ErrBlocked and context cancellation", err)
		}
		if err := publisher.Replay(cancelled); !errors.Is(err, ErrBlocked) || !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled replay = %v, want ErrBlocked and context cancellation", err)
		}
		if err := publisher.checkReady(); !errors.Is(err, ErrBlocked) || !errors.Is(err, context.Canceled) {
			t.Fatalf("publisher readiness after cancelled replay = %v, want retained cancellation latch", err)
		}
		if err := publisher.Replay(context.Background()); err != nil {
			t.Fatalf("successful replay after cancellation: %v", err)
		}
		if err := publisher.checkReady(); err != nil {
			t.Fatalf("successful replay did not clear cancellation latch: %v", err)
		}
	})

	t.Run("returned operation faults preserve recovery ownership", testPublisherReturnedFaultRecovery)
	t.Run("file-to-directory retirement trace", testPublisherFileToDirectoryTrace)
}

func TestPublisherRecoveryRequired(t *testing.T) {
	failure := errors.New("injected recovery journal failure")
	retryFailure := errors.New("recovery retry still unavailable")
	repo := &replayRepository{err: failure}
	publisher := &Publisher{repo: repo}
	if err := publisher.checkReady(); !errors.Is(err, ErrNeedsReplay) {
		t.Fatalf("readiness before replay = %v, want ErrNeedsReplay", err)
	}
	err := publisher.Replay(context.Background())
	assertBlockedCause(t, err, failure)
	if err := publisher.checkReady(); !errors.Is(err, ErrBlocked) || !errors.Is(err, failure) {
		t.Fatalf("readiness after failed replay = %v, want ErrBlocked and original cause", err)
	}
	repo.err = retryFailure
	if err := publisher.Replay(context.Background()); !errors.Is(err, ErrBlocked) ||
		!errors.Is(err, failure) || !errors.Is(err, retryFailure) {
		t.Fatalf("failed recovery retry = %v, want ErrBlocked and both original causes", err)
	}
	repo.err = nil
	if err := publisher.Replay(context.Background()); err != nil {
		t.Fatalf("successful recovery replay: %v", err)
	}
	if err := publisher.checkReady(); err != nil {
		t.Fatalf("successful replay did not clear recovery requirement: %v", err)
	}
}

func testPublisherReturnedFaultRecovery(t *testing.T) {
	tests := []struct {
		name        string
		fault       string
		state       int
		stageKept   bool
		destination string
		checkpoint  bool
		completed   int
		traceCount  int
	}{
		{name: "create intent before effect", fault: "create", stageKept: true, destination: "directory", checkpoint: true, traceCount: 4},
		{name: "advance committed before install", fault: "advance", state: stateRetired, stageKept: true, checkpoint: true, traceCount: 8},
		{name: "install rename", fault: "rename", state: stateRetired, stageKept: true, checkpoint: true, traceCount: 9},
		{name: "completion before effect", fault: "complete-before", state: stateRetired, destination: "file", checkpoint: true, traceCount: 13},
		{name: "completion after visible atomic commit (modeled fake)", fault: "complete-after", state: statePublished, destination: "file", completed: 1, traceCount: 14},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			publisher, storage, repo, entry, ref, _, newPayload, _ := newRecoveryPublisher(t, "", 0, false)
			if err := publisher.Replay(context.Background()); err != nil {
				t.Fatalf("initial replay: %v", err)
			}
			if err := os.Remove(storage.path("mirror/file")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(storage.path("mirror/file"), 0o700); err != nil {
				t.Fatal(err)
			}
			repo.entry = state.Entry{Path: "file", Kind: state.EntryDirectory, Owned: true}
			events := []string{}
			storage.events = &events
			repo.events = &events
			cause := errors.New("injected " + test.fault + " failure")
			switch test.fault {
			case "create":
				repo.createErr = cause
			case "advance":
				repo.advanceErr = cause
			case "rename":
				storage.renameFrom, storage.renameTo, storage.renameErr = ref, "mirror/file", cause
			case "complete-before":
				repo.completeErr, repo.completeBeforeEffect = cause, true
			case "complete-after":
				repo.completeErr = cause
			}

			err := publisher.PublishFile(context.Background(), entry, ref)
			assertBlockedCause(t, err, cause)
			if err := publisher.PublishFile(context.Background(), entry, ref); !errors.Is(err, ErrBlocked) || !errors.Is(err, cause) {
				t.Fatalf("subsequent publication = %v, want ErrBlocked and first cause", err)
			}
			if err := publisher.EnsureDirectory(context.Background(), state.Entry{Path: "another", Kind: state.EntryDirectory, Owned: true}); !errors.Is(err, ErrBlocked) || !errors.Is(err, cause) {
				t.Fatalf("directory mutation after publication fault = %v, want ErrBlocked and first cause", err)
			}
			if err := publisher.DeleteOwned(context.Background(), "file"); !errors.Is(err, ErrBlocked) || !errors.Is(err, cause) {
				t.Fatalf("deletion after publication fault = %v, want ErrBlocked and first cause", err)
			}
			if _, _, err := publisher.ReclaimPublished(context.Background(), state.IntentCursor{}, 1, 1, 1, 1); !errors.Is(err, ErrBlocked) || !errors.Is(err, cause) {
				t.Fatalf("reclamation after publication fault = %v, want ErrBlocked and first cause", err)
			}
			assertRecoveryTrace(t, events, []string{
				"sync-file:" + ref,
				"close-file:" + ref,
				"sync-dir:control/staging",
				"create-intent",
				"rename:mirror/file->retired-old",
				"sync-dir:mirror",
				"sync-dir:" + retiredDirectory,
				"advance-intent",
				"rename:" + ref + "->mirror/file",
				"sync-file:mirror/file",
				"sync-dir:mirror",
				"sync-dir:control/staging",
				"complete-attempt",
				"complete-effect",
			}[:test.traceCount])
			if len(repo.intents) == 0 {
				if test.fault != "create" {
					t.Fatal("fault occurred after intent creation but no recovery intent remains")
				}
			} else {
				intent := onlyRecoveryIntent(t, repo)
				if intent.State != test.state {
					t.Fatalf("intent state = %d, want %d", intent.State, test.state)
				}
				old, decodeErr := decodeOld(intent)
				if decodeErr != nil || old.Kind != state.EntryDirectory {
					t.Fatalf("retirement identity = %+v, decode error %v; want directory", old, decodeErr)
				}
				assertRecoveryPathExists(t, storage.path(old.Ref))
				_, metadata, decodeErr := decodeNew(intent)
				if decodeErr != nil || metadata.Ref != ref || !reflect.DeepEqual(intent.NewDigest, entry.Digest) {
					t.Fatalf("recovery payload identity = (%q, %x), decode error %v", metadata.Ref, intent.NewDigest, decodeErr)
				}
			}
			if repo.checkpointExists != test.checkpoint {
				t.Fatalf("checkpoint remains = %v, want %v", repo.checkpointExists, test.checkpoint)
			}
			if repo.completeCalls != test.completed {
				t.Fatalf("completion calls before replay = %d, want %d", repo.completeCalls, test.completed)
			}
			if test.stageKept {
				assertRecoveryPathExists(t, storage.path(ref))
			} else {
				assertRecoveryPathMissing(t, storage.path(ref))
			}
			switch test.destination {
			case "directory":
				info, statErr := os.Stat(storage.path("mirror/file"))
				if statErr != nil || !info.IsDir() {
					t.Fatalf("pre-intent destination = (%v, %v), want original directory", info, statErr)
				}
			case "":
				assertRecoveryPathMissing(t, storage.path("mirror/file"))
			default:
				assertRecoveryBytes(t, storage.path("mirror/file"), newPayload)
			}

			// Replayed recovery work is idempotent; pre-effect CreateIntent has
			// no durable work to replay and retains its independently-owned stage.
			repo.createErr, repo.advanceErr, repo.completeErr = nil, nil, nil
			repo.completeBeforeEffect = false
			storage.renameErr = nil
			if err := publisher.Replay(context.Background()); err != nil {
				t.Fatalf("replay after returned fault: %v", err)
			}
			if err := publisher.Replay(context.Background()); err != nil {
				t.Fatalf("second replay after returned fault: %v", err)
			}
			wantFinalTrace := append([]string(nil), []string{
				"sync-file:" + ref,
				"close-file:" + ref,
				"sync-dir:control/staging",
				"create-intent",
				"rename:mirror/file->retired-old",
				"sync-dir:mirror",
				"sync-dir:" + retiredDirectory,
				"advance-intent",
				"rename:" + ref + "->mirror/file",
				"sync-file:mirror/file",
				"sync-dir:mirror",
				"sync-dir:control/staging",
				"complete-attempt",
				"complete-effect",
			}[:test.traceCount]...)
			switch test.fault {
			case "advance", "rename":
				wantFinalTrace = append(wantFinalTrace,
					"rename:"+ref+"->mirror/file",
					"sync-file:mirror/file", "sync-dir:mirror", "sync-dir:control/staging",
					"complete-attempt", "complete-effect", "remove-dir:retired", "sync-dir:"+retiredDirectory, "delete-intent")
			case "complete-before":
				wantFinalTrace = append(wantFinalTrace,
					"sync-dir:mirror", "sync-dir:"+retiredDirectory,
					"sync-file:mirror/file", "sync-dir:mirror", "sync-dir:control/staging",
					"complete-attempt", "complete-effect", "remove-dir:retired", "sync-dir:"+retiredDirectory, "delete-intent")
			case "complete-after":
				wantFinalTrace = append(wantFinalTrace, "remove-dir:retired", "sync-dir:"+retiredDirectory, "delete-intent")
			}
			assertRecoveryTrace(t, events, wantFinalTrace)
			if err := publisher.checkReady(); err != nil {
				t.Fatalf("successful replay did not clear latch: %v", err)
			}
			if len(repo.intents) != 0 {
				t.Fatalf("successful replay retained %d intents", len(repo.intents))
			}
			if test.fault == "create" {
				if !repo.checkpointExists {
					t.Fatal("failed pre-effect intent creation consumed its checkpoint")
				}
				assertRecoveryPathExists(t, storage.path(ref))
				info, statErr := os.Stat(storage.path("mirror/file"))
				if statErr != nil || !info.IsDir() {
					t.Fatalf("pre-effect recovery destination = (%v, %v), want untouched directory", info, statErr)
				}
			} else {
				assertRecoveryCheckpointMissing(t, repo)
				assertRecoveryBytes(t, storage.path("mirror/file"), newPayload)
				if _, err := os.Stat(storage.path(retiredDirectory)); err != nil {
					t.Fatalf("retirement namespace missing after replay: %v", err)
				}
				if repo.completeCalls != 1 {
					t.Fatalf("completion calls after replay = %d, want exactly one visible commit", repo.completeCalls)
				}
			}
		})
	}
}

func testPublisherFileToDirectoryTrace(t *testing.T) {
	publisher, storage, repo, _, _, _, _, _ := newRecoveryPublisher(t, "", 0, false)
	if err := publisher.Replay(context.Background()); err != nil {
		t.Fatalf("initial replay: %v", err)
	}
	events := []string{}
	storage.events = &events
	repo.events = &events

	err := publisher.EnsureDirectory(context.Background(), state.Entry{
		Path: "file", Kind: state.EntryDirectory, Owned: true,
	})
	if err != nil {
		t.Fatalf("file-to-directory publication: %v", err)
	}
	assertRecoveryTrace(t, events, []string{
		"sync-dir:retired-new",
		"sync-dir:" + retiredDirectory,
		"create-intent",
		"rename:mirror/file->retired-old",
		"sync-dir:mirror",
		"sync-dir:" + retiredDirectory,
		"advance-intent",
		"rename:retired-new->mirror/file",
		"sync-dir:mirror",
		"sync-dir:" + retiredDirectory,
		"complete-attempt",
		"complete-effect",
		"remove:retired-old",
		"sync-dir:" + retiredDirectory,
		"sync-dir:" + retiredDirectory,
		"delete-intent",
	})
	info, err := os.Stat(storage.path("mirror/file"))
	if err != nil || !info.IsDir() {
		t.Fatalf("published directory = (%v, %v), want directory", info, err)
	}
	if len(repo.intents) != 0 || !repo.entryExists || repo.entry.Kind != state.EntryDirectory || !repo.entry.Owned {
		t.Fatalf("directory completion state = entry %+v (exists %v), intents %d", repo.entry, repo.entryExists, len(repo.intents))
	}
}

func onlyRecoveryIntent(t *testing.T, repo *recoveryRepository) state.Intent {
	t.Helper()
	if len(repo.intents) != 1 {
		t.Fatalf("recovery intent count = %d, want one", len(repo.intents))
	}
	for _, intent := range repo.intents {
		return intent
	}
	panic("unreachable")
}

func assertRecoveryTrace(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("publication operation trace = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("publication operation trace = %v, want %v", got, want)
		}
	}
}

func newRecoveryPublisher(t *testing.T, failDir string, failAt int, failAlways bool) (*Publisher, *recoveryStorage, *recoveryRepository, state.Entry, string, []byte, []byte, error) {
	t.Helper()
	root := t.TempDir()
	base := reclaimTestStorage{root: root}
	for _, path := range []string{"control/staging", "mirror"} {
		if err := os.MkdirAll(base.path(path), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	storage := &recoveryStorage{
		reclaimTestStorage: base,
		failDir:            failDir,
		failAt:             failAt,
		syncErr:            errors.New("injected namespace sync failure"),
		failAlways:         failAlways,
	}
	repo := &recoveryRepository{reclaimTestRepository: &reclaimTestRepository{intents: make(map[string]state.Intent)}}
	oldPayload := []byte("previous complete destination bytes")
	oldDigest := sha256.Sum256(oldPayload)
	if err := os.WriteFile(base.path("mirror/file"), oldPayload, 0o600); err != nil {
		t.Fatal(err)
	}
	repo.entry = state.Entry{Path: "file", Kind: state.EntryFile, RemoteSize: int64(len(oldPayload)), Owned: true, Digest: oldDigest[:]}
	repo.entryExists = true
	newPayload := []byte("verified staged publication")
	digest := sha256.Sum256(newPayload)
	ref := "control/staging/00000000000000000000000000000001"
	if err := os.WriteFile(base.path(ref), newPayload, 0o600); err != nil {
		t.Fatal(err)
	}
	entry := state.Entry{Path: "file", Kind: state.EntryFile, RemoteSize: int64(len(newPayload)), Owned: true, Digest: digest[:]}
	repo.checkpoint = state.Checkpoint{
		Path: entry.Path, Offset: entry.RemoteSize, Digest: digest[:], ArtifactRef: ref,
	}
	repo.checkpointExists = true
	publisher, err := newPublisher(storage, repo)
	if err != nil {
		t.Fatal(err)
	}
	return publisher, storage, repo, entry, ref, oldPayload, newPayload, storage.syncErr
}

func assertBlockedCause(t *testing.T, err, cause error) {
	t.Helper()
	if !errors.Is(err, ErrBlocked) || !errors.Is(err, cause) {
		t.Fatalf("error = %v, want ErrBlocked and original cause %v", err, cause)
	}
}

func assertRecoveryPathExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected recovery artifact %q to remain: %v", path, err)
	}
}

func assertRecoveryPathMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(filepath.Clean(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected recovery artifact %q to be consumed, stat error = %v", path, err)
	}
}

func assertRecoveryBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read expected complete object %q: %v", path, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("object %q bytes = %q, want complete bytes %q", path, got, want)
	}
}

func assertRecoveryCheckpoint(t *testing.T, repo *recoveryRepository, want state.Checkpoint) {
	t.Helper()
	if !repo.checkpointExists || !reflect.DeepEqual(repo.checkpoint, want) {
		t.Fatalf("checkpoint = (%+v, exists %v), want (%+v, exists true)", repo.checkpoint, repo.checkpointExists, want)
	}
}

func assertRecoveryCheckpointMissing(t *testing.T, repo *recoveryRepository) {
	t.Helper()
	if repo.checkpointExists {
		t.Fatalf("checkpoint remains after successful completion: %+v", repo.checkpoint)
	}
}
