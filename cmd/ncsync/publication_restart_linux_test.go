//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"testing"

	"ncsync/internal/config"
	"ncsync/internal/publisher"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestPublicationOwnershipRestart(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		state int
	}{
		{name: "prepared", state: 1},
		{name: "installed-before-completion", state: 2},
		{name: "completed-before-cleanup", state: 3},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx := context.Background()
			generation, _ := storageFixture(t)
			storage, err := openPublicationRestartStorage(t, generation, true)
			if err != nil {
				t.Fatalf("open initial publication storage: %v", err)
			}
			t.Cleanup(func() {
				if err := storage.close(); err != nil {
					t.Errorf("close publication restart storage: %v", err)
				}
			})

			entry, payload := restartPublicationEntry("restart-" + scenario.name + ".bin")
			intent := seedPreparedPublication(t, storage.guard, storage.repo, storage.stager, entry, payload)
			checkpoint, found, err := storage.repo.GetCheckpoint(ctx, entry.Path)
			if err != nil || !found {
				t.Fatalf("read prepared checkpoint: checkpoint=%+v found=%v err=%v", checkpoint, found, err)
			}
			assertRestartCheckpoint(t, checkpoint, entry, payload)
			if err := storage.repo.PutWork(ctx, state.Work{
				Path: entry.Path, Kind: int(state.EntryFile), State: state.WorkContent,
			}); err != nil {
				t.Fatalf("seed unresolved target work: %v", err)
			}
			unknownPath := "mirror/unknown-" + scenario.name + ".bin"
			unknownBytes := []byte("unrelated mirror data must survive replay")
			writeGuardedFile(t, storage.guard, unknownPath, unknownBytes)

			switch scenario.state {
			case 2, 3:
				if err := storage.repo.AdvanceIntent(ctx, intent, 1, 2); err != nil {
					t.Fatalf("advance intent to installed-before-completion: %v", err)
				}
				if err := storage.guard.Rename(checkpoint.ArtifactRef, "mirror/"+entry.Path); err != nil {
					t.Fatalf("install staged file before completion: %v", err)
				}
				if err := storage.guard.SyncDirectory("mirror"); err != nil {
					t.Fatalf("sync installed mirror namespace: %v", err)
				}
				if err := storage.guard.SyncDirectory("control/staging"); err != nil {
					t.Fatalf("sync consumed staging namespace: %v", err)
				}
				intent.State = 2
			}
			if scenario.state == 3 {
				if err := storage.repo.CompleteIntent(ctx, intent, &entry, checkpoint.ArtifactRef); err != nil {
					t.Fatalf("complete installed intent before close: %v", err)
				}
				intent.State = 3
				if got, found, err := storage.repo.GetCheckpoint(ctx, entry.Path); err != nil || found {
					t.Fatalf("checkpoint after completion=%+v found=%v err=%v; want consumed", got, found, err)
				}
				if work, found, err := storage.repo.GetWork(ctx, entry.Path); err != nil || found {
					t.Fatalf("work after completion=%+v found=%v err=%v; want resolved", work, found, err)
				}
			}
			assertRestartIntentAndCheckpoint(t, storage.repo, intent, checkpoint, scenario.state)
			assertRestartTargetIsComplete(t, storage.guard, entry, payload)
			assertRestartUnknownData(t, storage.guard, unknownPath, unknownBytes)

			if err := storage.close(); err != nil {
				t.Fatalf("close seeded publication storage: %v", err)
			}
			storage, err = openPublicationRestartStorage(t, generation, false)
			if err != nil {
				t.Fatalf("reopen publication storage: %v", err)
			}
			pub, err := publisher.New(storage.guard, storage.repo)
			if err != nil {
				t.Fatalf("create publisher after reopen: %v", err)
			}
			for replay := 1; replay <= 2; replay++ {
				if err := pub.Replay(ctx); err != nil {
					t.Fatalf("replay %d: %v", replay, err)
				}
				assertRestartConverged(t, storage.repo, storage.guard, entry, payload, unknownPath, unknownBytes)
			}
		})
	}

	t.Run("publish-with-live-staging-handle", func(t *testing.T) {
		ctx := context.Background()
		generation, _ := storageFixture(t)
		storage, err := openPublicationRestartStorage(t, generation, true)
		if err != nil {
			t.Fatalf("open live-handle publication storage: %v", err)
		}
		t.Cleanup(func() {
			if err := storage.close(); err != nil {
				t.Errorf("close live-handle publication storage: %v", err)
			}
		})
		pub, err := publisher.New(storage.guard, storage.repo)
		if err != nil {
			t.Fatal(err)
		}
		if err := pub.Replay(ctx); err != nil {
			t.Fatalf("initial publisher replay: %v", err)
		}

		entry, payload := restartPublicationEntry("live-handle.bin")
		unknownPath := "mirror/unknown-live-handle.bin"
		unknownBytes := []byte("unrelated mirror data must survive publication")
		writeGuardedFile(t, storage.guard, unknownPath, unknownBytes)
		artifact, err := storage.stager.Create(ctx, staging.Owner{
			Path: entry.Path, SourceIdentity: "live-handle-source", Validator: entry.Validator,
		}, int64(len(payload)))
		if err != nil {
			t.Fatalf("create live staging artifact: %v", err)
		}
		if n, writeErr := artifact.Write(ctx, payload); writeErr != nil || n != len(payload) {
			closeErr := artifact.Close()
			t.Fatalf("write live staging artifact: n=%d err=%v close=%v", n, writeErr, closeErr)
		}
		if err := artifact.SyncCheckpoint(ctx, entry.Digest); err != nil {
			closeErr := artifact.Close()
			t.Fatalf("sync live staging checkpoint: %v (close: %v)", err, closeErr)
		}
		if err := storage.repo.PutWork(ctx, state.Work{
			Path: entry.Path, Kind: int(state.EntryFile), State: state.WorkContent,
		}); err != nil {
			closeErr := artifact.Close()
			t.Fatalf("seed live-handle target work: %v (close: %v)", err, closeErr)
		}
		ref := artifact.Ref()
		publishErr := pub.PublishFile(ctx, entry, ref)
		closeErr := artifact.Close()
		if publishErr != nil || closeErr != nil {
			t.Fatalf("publish with open staging handle: publish=%v checked artifact close=%v",
				publishErr, closeErr)
		}
		assertRestartConverged(t, storage.repo, storage.guard, entry, payload, unknownPath, unknownBytes)
	})
}

type publicationRestartStorage struct {
	guard  *volume.Guard
	repo   *state.Repository
	stager *staging.Manager
}

func openPublicationRestartStorage(t *testing.T, generation config.Generation, create bool) (*publicationRestartStorage, error) {
	t.Helper()
	guard, err := volume.Open(generation)
	if err != nil {
		return nil, err
	}
	var repo *state.Repository
	if create {
		repo, err = state.CreateRepository(guard, 0, state.Options{})
	} else {
		repo, err = state.OpenRepository(guard, 0, state.Options{})
	}
	if err != nil {
		return nil, errors.Join(err, guard.Close())
	}
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		return nil, errors.Join(err, repo.Close(), guard.Close())
	}
	stager, err := staging.NewManager(guard, repo, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		return nil, errors.Join(err, repo.Close(), guard.Close())
	}
	return &publicationRestartStorage{guard: guard, repo: repo, stager: stager}, nil
}

func (s *publicationRestartStorage) close() error {
	if s == nil {
		return nil
	}
	var closeErr error
	if s.repo != nil {
		err := s.repo.Close()
		closeErr = errors.Join(closeErr, err)
		if err == nil {
			s.repo = nil
		}
	}
	if s.guard != nil {
		err := s.guard.Close()
		closeErr = errors.Join(closeErr, err)
		if err == nil {
			s.guard = nil
		}
	}
	return closeErr
}

func restartPublicationEntry(path string) (state.Entry, []byte) {
	payload := []byte("complete restart publication payload")
	digest := sha256.Sum256(payload)
	return state.Entry{
		Path: path, Kind: state.EntryFile, RemoteID: "restart-remote:" + path,
		Validator: `"restart-v1"`, RemoteSize: int64(len(payload)), RemoteSizeKnown: true,
		ModifiedUnixNano: 1700000201, ObservedUnixNano: 1700000202,
		Owned: true, Digest: append([]byte(nil), digest[:]...),
	}, payload
}

func assertRestartCheckpoint(t *testing.T, got state.Checkpoint, entry state.Entry, payload []byte) {
	t.Helper()
	digest := sha256.Sum256(payload)
	if got.Path != entry.Path || got.SourceIdentity == "" || got.Validator != entry.Validator ||
		got.Offset != int64(len(payload)) || got.ArtifactRef == "" || !bytes.Equal(got.Digest, digest[:]) {
		t.Fatalf("checkpoint does not match prepared publication: %+v", got)
	}
}

func assertRestartIntentAndCheckpoint(t *testing.T, repo *state.Repository, intent state.Intent,
	checkpoint state.Checkpoint, wantState int) {
	t.Helper()
	ctx := context.Background()
	for _, status := range []int{1, 2, 3} {
		intents, err := repo.IntentsPage(ctx, status, state.IntentCursor{}, 8)
		if err != nil {
			t.Fatalf("read intent state %d: %v", status, err)
		}
		if status == wantState {
			if len(intents) != 1 || !samePreparedIntent(intents[0], intent) {
				t.Fatalf("intent state %d=%+v; want exactly %+v", status, intents, intent)
			}
		} else if len(intents) != 0 {
			t.Fatalf("unexpected intents in state %d: %+v", status, intents)
		}
	}
	got, found, err := repo.GetCheckpoint(ctx, intent.Path)
	if err != nil {
		t.Fatalf("read checkpoint before replay: %v", err)
	}
	if wantState == 3 {
		if found {
			t.Fatalf("completed checkpoint remains before replay: %+v", got)
		}
	} else if !found {
		t.Fatal("unfinished publication checkpoint was consumed before replay")
	} else if !found || got.Path != checkpoint.Path || got.ArtifactRef != checkpoint.ArtifactRef ||
		got.SourceIdentity != checkpoint.SourceIdentity || got.Validator != checkpoint.Validator ||
		got.ProgressUnixNS != checkpoint.ProgressUnixNS || got.Offset != checkpoint.Offset ||
		!bytes.Equal(got.Digest, checkpoint.Digest) {
		t.Fatalf("checkpoint changed before replay: got=%+v found=%v want=%+v", got, found, checkpoint)
	}
}

func assertRestartTargetIsComplete(t *testing.T, guard *volume.Guard, entry state.Entry, payload []byte) {
	t.Helper()
	target := "mirror/" + entry.Path
	file, err := guard.OpenFile(target, os.O_RDONLY, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		t.Fatalf("open pre-replay target %q: %v", target, err)
	}
	got, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read pre-replay target %q: read=%v close=%v", target, readErr, closeErr)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("pre-replay target is neither absent nor complete new bytes: got=%q want=%q", got, payload)
	}
}

func assertRestartConverged(t *testing.T, repo *state.Repository, guard *volume.Guard,
	wantEntry state.Entry, payload []byte, unknownPath string, unknownBytes []byte) {
	t.Helper()
	ctx := context.Background()
	content := readGuardedFile(t, guard, "mirror/"+wantEntry.Path)
	digest := sha256.Sum256(content)
	if !bytes.Equal(content, payload) || !bytes.Equal(digest[:], wantEntry.Digest) {
		t.Fatalf("published bytes=%q digest=%x; want exact payload=%q digest=%x",
			content, digest, payload, wantEntry.Digest)
	}
	gotEntry, found, err := repo.GetEntry(ctx, wantEntry.Path)
	if err != nil || !found || !gotEntry.Owned || gotEntry.Path != wantEntry.Path ||
		gotEntry.Kind != wantEntry.Kind || gotEntry.RemoteID != wantEntry.RemoteID ||
		gotEntry.Validator != wantEntry.Validator || gotEntry.RemoteSize != wantEntry.RemoteSize ||
		!gotEntry.RemoteSizeKnown || gotEntry.RemoteChecksum != wantEntry.RemoteChecksum ||
		gotEntry.Encrypted != wantEntry.Encrypted || gotEntry.ModifiedUnixNano != wantEntry.ModifiedUnixNano ||
		gotEntry.ObservedUnixNano != wantEntry.ObservedUnixNano || !bytes.Equal(gotEntry.Digest, wantEntry.Digest) {
		t.Fatalf("owned entry after replay=%+v found=%v err=%v; want exact %+v", gotEntry, found, err, wantEntry)
	}
	if checkpoint, found, err := repo.GetCheckpoint(ctx, wantEntry.Path); err != nil || found {
		t.Fatalf("checkpoint after replay=%+v found=%v err=%v; want consumed", checkpoint, found, err)
	}
	for _, status := range []int{1, 2, 3} {
		intents, err := repo.IntentsPage(ctx, status, state.IntentCursor{}, 8)
		if err != nil || len(intents) != 0 {
			t.Fatalf("intent state %d after replay=%+v err=%v; want none", status, intents, err)
		}
	}
	if work, found, err := repo.GetWork(ctx, wantEntry.Path); err != nil || found {
		t.Fatalf("work after replay=%+v found=%v err=%v; want resolved", work, found, err)
	}
	assertRestartUnknownData(t, guard, unknownPath, unknownBytes)
}

func assertRestartUnknownData(t *testing.T, guard *volume.Guard, path string, want []byte) {
	t.Helper()
	got := readGuardedFile(t, guard, path)
	if !bytes.Equal(got, want) {
		t.Fatalf("unknown mirror data %q changed: got=%q want=%q", path, got, want)
	}
}
