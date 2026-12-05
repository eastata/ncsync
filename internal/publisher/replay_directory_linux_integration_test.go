//go:build linux && integration

package publisher

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
	"ncsync/internal/config"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestDirectoryPublisherReplayAfterFreshSessionIntegration(t *testing.T) {
	for _, kind := range []string{"file", "directory"} {
		t.Run(kind, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "allocated")
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			generation := directoryPublisherGeneration(t, root)
			if err := volume.EnrollDirectoryForRepositoryTest(generation); err != nil {
				t.Fatalf("enroll disposable directory root: %v", err)
			}
			guard, err := volume.OpenDirectorySessionForRepositoryTest(generation)
			if err != nil {
				t.Fatalf("open enrolled directory session: %v", err)
			}
			var repository *state.Repository
			t.Cleanup(func() {
				if repository != nil {
					if err := repository.Close(); err != nil {
						t.Error(err)
					}
				}
				if guard != nil {
					if err := guard.Close(); err != nil {
						t.Error(err)
					}
				}
			})
			ctx := context.Background()
			repository, err = state.CreateRepository(guard, 1, state.Options{})
			if err != nil {
				t.Fatalf("create repository through directory guard: %v", err)
			}

			storage := &failDirectorySyncStorage{storage: guardedStorage{guard: guard}}
			publisher, err := newPublisher(storage, repository)
			if err != nil {
				t.Fatal(err)
			}
			if err := publisher.Replay(ctx); err != nil {
				t.Fatalf("initial replay: %v", err)
			}

			switch kind {
			case "file":
				data := []byte("verified directory-mode publication")
				stageRef, err := prepareDirectoryPublication(ctx, guard, repository, "published", data)
				if err != nil {
					t.Fatal(err)
				}
				digest := sha256.Sum256(data)
				entry := state.Entry{Path: "published", Kind: state.EntryFile, RemoteID: "remote-file",
					Validator: "version-1", RemoteSize: int64(len(data)), RemoteSizeKnown: true,
					Owned: true, Digest: digest[:]}
				if err := publisher.PublishFile(ctx, entry, stageRef); !errors.Is(err, errInjectedDirectorySync) {
					t.Fatalf("publication boundary error = %v, want injected parent sync failure", err)
				}
			case "directory":
				entry := state.Entry{Path: "published-directory", Kind: state.EntryDirectory, RemoteID: "remote-dir", Validator: "version-1", Owned: true}
				if err := publisher.EnsureDirectory(ctx, entry); !errors.Is(err, errInjectedDirectorySync) {
					t.Fatalf("directory boundary error = %v, want injected parent sync failure", err)
				}
			}

			pending, err := repository.IntentsPage(ctx, stateRetired, state.IntentCursor{}, 8)
			if err != nil || len(pending) != 1 {
				t.Fatalf("durable retired intent before fresh session = %d, %v", len(pending), err)
			}
			if err := repository.Close(); err != nil {
				t.Fatal(err)
			}
			repository = nil
			if err := guard.Close(); err != nil {
				t.Fatal(err)
			}
			guard = nil

			// Reopen both the validated directory session and repository as a new
			// runtime would after container/process recreation.
			guard, err = volume.OpenDirectorySessionForRepositoryTest(generation)
			if err != nil {
				t.Fatalf("reopen directory session: %v", err)
			}
			repository, err = state.OpenRepository(guard, 1, state.Options{})
			if err != nil {
				t.Fatalf("reopen directory repository: %v", err)
			}
			recovered, err := New(guard, repository)
			if err != nil {
				t.Fatal(err)
			}
			if err := recovered.Replay(ctx); err != nil {
				t.Fatalf("replay pending directory-mode %s intent: %v", kind, err)
			}
			remaining, err := repository.IntentsPage(ctx, stateRetired, state.IntentCursor{}, 8)
			if err != nil || len(remaining) != 0 {
				t.Fatalf("replay retained retired intents: %d, %v", len(remaining), err)
			}

			switch kind {
			case "file":
				opened, err := guard.OpenFile("mirror/published", unix.O_RDONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				got, readErr := io.ReadAll(opened)
				closeErr := opened.Close()
				if err := errors.Join(readErr, closeErr); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, []byte("verified directory-mode publication")) {
					t.Fatalf("replayed file bytes = %q", got)
				}
			case "directory":
				entry, found, err := repository.GetEntry(ctx, "published-directory")
				if err != nil || !found || !entry.Owned || entry.Kind != state.EntryDirectory {
					t.Fatalf("replayed directory ownership = %+v found=%v err=%v", entry, found, err)
				}
				opened, err := guard.OpenFile("mirror/published-directory", unix.O_RDONLY|unix.O_DIRECTORY, 0)
				if err != nil {
					t.Fatalf("replayed prepared directory is unavailable: %v", err)
				}
				if err := opened.Close(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestDirectoryPublisherRestartBoundaryMatrixIntegration(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(context.Context, *volume.Guard, *state.Repository) error
		run     func(context.Context, *Publisher, *volume.Guard, *state.Repository) error
		verify  func(context.Context, *volume.Guard, *state.Repository) error
	}{
		{
			name: "new file",
			run: func(ctx context.Context, publisher *Publisher, guard *volume.Guard, repository *state.Repository) error {
				return publishDirectoryTestFile(ctx, publisher, guard, repository, "item", []byte("published file"))
			},
			verify: verifyDirectoryTestFile("item", []byte("published file")),
		},
		{
			name: "new empty directory",
			run: func(ctx context.Context, publisher *Publisher, _ *volume.Guard, _ *state.Repository) error {
				return publisher.EnsureDirectory(ctx, state.Entry{Path: "item", Kind: state.EntryDirectory,
					RemoteID: "remote-item", Validator: "version-1"})
			},
			verify: verifyDirectoryTestDirectory("item"),
		},
		{
			name: "file to empty directory",
			prepare: func(ctx context.Context, guard *volume.Guard, repository *state.Repository) error {
				if err := seedDirectoryTestFile(ctx, guard, repository, "item", []byte("old file")); err != nil {
					return err
				}
				old, found, err := repository.GetEntry(ctx, "item")
				if err != nil || !found {
					return errors.Join(errors.New("read seeded file ownership"), err)
				}
				old.Kind = state.EntryDirectory
				old.RemoteID = "remote-item"
				old.Validator = "version-2"
				return repository.PutEntry(ctx, old)
			},
			run: func(ctx context.Context, publisher *Publisher, _ *volume.Guard, _ *state.Repository) error {
				return publisher.EnsureDirectory(ctx, state.Entry{Path: "item", Kind: state.EntryDirectory,
					RemoteID: "remote-item", Validator: "version-2"})
			},
			verify: verifyDirectoryTestDirectory("item"),
		},
		{
			name: "empty directory to file",
			prepare: func(ctx context.Context, guard *volume.Guard, repository *state.Repository) error {
				if err := seedDirectoryTestDirectory(ctx, guard, repository, "item"); err != nil {
					return err
				}
				return repository.PutEntry(ctx, state.Entry{Path: "item", Kind: state.EntryFile,
					RemoteID: "remote-item", Validator: "version-1", Owned: true})
			},
			run: func(ctx context.Context, publisher *Publisher, guard *volume.Guard, repository *state.Repository) error {
				return publishDirectoryTestFile(ctx, publisher, guard, repository, "item", []byte("replacement file"))
			},
			verify: verifyDirectoryTestFile("item", []byte("replacement file")),
		},
		{
			name: "owned file deletion",
			prepare: func(ctx context.Context, guard *volume.Guard, repository *state.Repository) error {
				if err := seedDirectoryTestFile(ctx, guard, repository, "item", []byte("owned file")); err != nil {
					return err
				}
				return seedDirectoryTestAbsence(ctx, repository, "item")
			},
			run: func(ctx context.Context, publisher *Publisher, _ *volume.Guard, _ *state.Repository) error {
				return publisher.DeleteOwned(ctx, "item")
			},
			verify: verifyDirectoryTestDeleted("item"),
		},
		{
			name: "owned empty-directory deletion",
			prepare: func(ctx context.Context, guard *volume.Guard, repository *state.Repository) error {
				if err := seedDirectoryTestDirectory(ctx, guard, repository, "item"); err != nil {
					return err
				}
				return seedDirectoryTestAbsence(ctx, repository, "item")
			},
			run: func(ctx context.Context, publisher *Publisher, _ *volume.Guard, _ *state.Repository) error {
				return publisher.DeleteOwned(ctx, "item")
			},
			verify: verifyDirectoryTestDeleted("item"),
		},
	}
	boundaries := []string{"after durable journal preparation", "after namespace rename before parent sync", "before repository completion"}
	for _, tc := range cases {
		for _, boundary := range boundaries {
			t.Run(tc.name+"/"+boundary, func(t *testing.T) {
				root := filepath.Join(t.TempDir(), "allocated")
				if err := os.Mkdir(root, 0o700); err != nil {
					t.Fatal(err)
				}
				generation := directoryPublisherGeneration(t, root)
				if err := volume.EnrollDirectoryForRepositoryTest(generation); err != nil {
					t.Fatalf("enroll disposable directory root: %v", err)
				}
				guard, err := volume.OpenDirectorySessionForRepositoryTest(generation)
				if err != nil {
					t.Fatalf("open enrolled directory session: %v", err)
				}
				var repositoryDB *state.Repository
				t.Cleanup(func() {
					if repositoryDB != nil {
						if err := repositoryDB.Close(); err != nil {
							t.Error(err)
						}
					}
					if guard != nil {
						if err := guard.Close(); err != nil {
							t.Error(err)
						}
					}
				})
				ctx := context.Background()
				repositoryDB, err = state.CreateRepository(guard, 1, state.Options{})
				if err != nil {
					t.Fatalf("create directory repository: %v", err)
				}
				if tc.prepare != nil {
					if err := tc.prepare(ctx, guard, repositoryDB); err != nil {
						t.Fatalf("prepare %s: %v", tc.name, err)
					}
				}

				var storage storage = guardedStorage{guard: guard}
				var repo repository = repositoryDB
				switch boundary {
				case "after durable journal preparation":
					repo = failAfterIntentRepository{repository: repo, err: errInjectedDirectorySync}
				case "after namespace rename before parent sync":
					storage = &failDirectorySyncStorage{storage: storage}
				case "before repository completion":
					repo = failBeforeCompleteRepository{repository: repo, err: errInjectedDirectorySync}
				}
				publisher, err := newPublisher(storage, repo)
				if err != nil {
					t.Fatalf("create directory publisher: %v", err)
				}
				if err := publisher.Replay(ctx); err != nil {
					t.Fatalf("initial replay: %v", err)
				}
				if err := tc.run(ctx, publisher, guard, repositoryDB); !errors.Is(err, errInjectedDirectorySync) {
					t.Fatalf("injected %s boundary error = %v", boundary, err)
				}

				if err := repositoryDB.Close(); err != nil {
					t.Fatalf("close repository at restart boundary: %v", err)
				}
				repositoryDB = nil
				if err := guard.Close(); err != nil {
					t.Fatalf("close guard at restart boundary: %v", err)
				}
				guard = nil

				guard, err = volume.OpenDirectorySessionForRepositoryTest(generation)
				if err != nil {
					t.Fatalf("reopen directory session: %v", err)
				}
				repositoryDB, err = state.OpenRepository(guard, 1, state.Options{})
				if err != nil {
					t.Fatalf("reopen directory repository: %v", err)
				}
				recovered, err := New(guard, repositoryDB)
				if err != nil {
					t.Fatal(err)
				}
				if err := recovered.Replay(ctx); err != nil {
					t.Fatalf("replay after %s: %v", boundary, err)
				}
				if err := tc.verify(ctx, guard, repositoryDB); err != nil {
					t.Fatalf("verify recovered %s: %v", tc.name, err)
				}
			})
		}
	}
}

func publishDirectoryTestFile(ctx context.Context, publisher *Publisher, guard *volume.Guard, repository *state.Repository, path string, data []byte) error {
	stageRef, err := prepareDirectoryPublication(ctx, guard, repository, path, data)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	entry := state.Entry{Path: path, Kind: state.EntryFile, RemoteID: "remote-item", Validator: "version-1",
		RemoteSize: int64(len(data)), RemoteSizeKnown: true, Owned: true, Digest: digest[:]}
	return publisher.PublishFile(ctx, entry, stageRef)
}

func seedDirectoryTestFile(ctx context.Context, guard *volume.Guard, repository *state.Repository, path string, data []byte) error {
	opened, err := guard.OpenFile("mirror/"+path, unix.O_CREAT|unix.O_EXCL|unix.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := opened.Write(data)
	syncErr := opened.Sync()
	closeErr := opened.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	if err := guard.SyncDirectory("mirror"); err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	return repository.PutEntry(ctx, state.Entry{Path: path, Kind: state.EntryFile, RemoteID: "old-item",
		Validator: "old-version", RemoteSize: int64(len(data)), RemoteSizeKnown: true, Owned: true, Digest: digest[:]})
}

func seedDirectoryTestDirectory(ctx context.Context, guard *volume.Guard, repository *state.Repository, path string) error {
	if err := guard.Mkdir("mirror/"+path, 0o755); err != nil {
		return err
	}
	if err := guard.SyncDirectory("mirror"); err != nil {
		return err
	}
	return repository.PutEntry(ctx, state.Entry{Path: path, Kind: state.EntryDirectory, RemoteID: "old-item",
		Validator: "old-version", Owned: true})
}

func seedDirectoryTestAbsence(ctx context.Context, repository *state.Repository, path string) error {
	scan, err := repository.StartScan(ctx, "", 10)
	if err != nil {
		return err
	}
	if err := repository.CompleteScan(ctx, scan.ID, 11); err != nil {
		return err
	}
	return repository.PutAbsenceCandidate(ctx, state.AbsenceCandidate{Path: path, ScanID: scan.ID,
		FirstSeenNS: 1, LastSeenNS: 2, Observations: 2, PolicyGeneration: 1})
}

func verifyDirectoryTestFile(path string, want []byte) func(context.Context, *volume.Guard, *state.Repository) error {
	return func(ctx context.Context, guard *volume.Guard, repository *state.Repository) error {
		opened, err := guard.OpenFile("mirror/"+path, unix.O_RDONLY, 0)
		if err != nil {
			return err
		}
		got, readErr := io.ReadAll(opened)
		closeErr := opened.Close()
		if err := errors.Join(readErr, closeErr); err != nil {
			return err
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("file bytes = %q, want %q", got, want)
		}
		entry, found, err := repository.GetEntry(ctx, path)
		if err != nil {
			return err
		}
		if !found || !entry.Owned || entry.Kind != state.EntryFile {
			return fmt.Errorf("file repository entry = %+v found=%v", entry, found)
		}
		return nil
	}
}

func verifyDirectoryTestDirectory(path string) func(context.Context, *volume.Guard, *state.Repository) error {
	return func(ctx context.Context, guard *volume.Guard, repository *state.Repository) error {
		opened, err := guard.OpenFile("mirror/"+path, unix.O_RDONLY|unix.O_DIRECTORY, 0)
		if err != nil {
			return err
		}
		closeErr := opened.Close()
		entry, found, getErr := repository.GetEntry(ctx, path)
		if err := errors.Join(closeErr, getErr); err != nil {
			return err
		}
		if !found || !entry.Owned || entry.Kind != state.EntryDirectory || len(entry.Digest) != 0 {
			return fmt.Errorf("directory repository entry = %+v found=%v", entry, found)
		}
		return nil
	}
}

func verifyDirectoryTestDeleted(path string) func(context.Context, *volume.Guard, *state.Repository) error {
	return func(ctx context.Context, guard *volume.Guard, repository *state.Repository) error {
		if _, err := guard.OpenFile("mirror/"+path, unix.O_RDONLY, 0); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("deleted object open error = %v, want not-exist", err)
		}
		_, found, err := repository.GetEntry(ctx, path)
		if err != nil {
			return err
		}
		if found {
			return errors.New("deleted object remains in repository")
		}
		return nil
	}
}

func TestDirectoryPublisherReplayAcrossContainerRecreationIntegration(t *testing.T) {
	root := os.Getenv("NCSYNC_TEST_DIRECTORY_PUBLISHER_ROOT")
	phase := os.Getenv("NCSYNC_TEST_DIRECTORY_PUBLISHER_PHASE")
	if root == "" || phase == "" {
		t.Skip("set NCSYNC_TEST_DIRECTORY_PUBLISHER_ROOT and _PHASE to run the persistent-volume fixture")
	}
	if root == "/" || !filepath.IsAbs(root) || (phase != "prepare" && phase != "replay" && phase != "reader") {
		t.Fatal("directory publisher integration root or phase is invalid")
	}
	if phase == "reader" {
		data, err := os.ReadFile(filepath.Join(root, "mirror", "reader-visible"))
		if err != nil {
			t.Fatalf("read completed published bytes as read-only reader: %v", err)
		}
		if !bytes.Equal(data, []byte("complete published bytes for reader")) {
			t.Fatalf("read-only reader saw incomplete or unexpected bytes: %q", data)
		}
		info, err := os.Stat(filepath.Join(root, "mirror", "reader-visible"))
		if err != nil || info.Mode().Perm() != 0o644 {
			t.Fatalf("published reader mode = %v, %v", info, err)
		}
		if _, err := os.ReadFile(filepath.Join(root, "control", "mirror.json")); err == nil || !os.IsPermission(err) {
			t.Fatalf("read-only reader control access error = %v, want permission denied", err)
		}
		return
	}
	generation := directoryPublisherGeneration(t, root)
	if phase == "prepare" {
		if err := volume.EnrollDirectoryForRepositoryTest(generation); err != nil {
			t.Fatalf("enroll persistent directory root: %v", err)
		}
	}
	guard, err := volume.OpenDirectorySessionForRepositoryTest(generation)
	if err != nil {
		t.Fatalf("open persistent directory session: %v", err)
	}
	defer func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	}()
	ctx := context.Background()

	if phase == "prepare" {
		repository, err := state.CreateRepository(guard, 1, state.Options{})
		if err != nil {
			t.Fatalf("create persistent directory repository: %v", err)
		}
		publisher, err := newPublisher(&failDirectorySyncStorage{storage: guardedStorage{guard: guard}}, repository)
		if err != nil {
			_ = repository.Close()
			t.Fatal(err)
		}
		if err := publisher.Replay(ctx); err != nil {
			_ = repository.Close()
			t.Fatal(err)
		}
		entry := state.Entry{Path: "container-replay-directory", Kind: state.EntryDirectory,
			RemoteID: "remote-dir", Validator: "version-1", Owned: true}
		if err := publisher.EnsureDirectory(ctx, entry); !errors.Is(err, errInjectedDirectorySync) {
			_ = repository.Close()
			t.Fatalf("prepare replay boundary error = %v, want injected parent sync failure", err)
		}
		if err := repository.Close(); err != nil {
			t.Fatal(err)
		}
		return
	}

	repository, err := state.OpenRepository(guard, 1, state.Options{})
	if err != nil {
		t.Fatalf("open persistent directory repository in recreated container: %v", err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	publisher, err := New(guard, repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := publisher.Replay(ctx); err != nil {
		t.Fatalf("replay prepared directory after container recreation: %v", err)
	}
	entry, found, err := repository.GetEntry(ctx, "container-replay-directory")
	if err != nil || !found || !entry.Owned || entry.Kind != state.EntryDirectory {
		t.Fatalf("recreated-container directory ownership = %+v found=%v err=%v", entry, found, err)
	}
	opened, err := guard.OpenFile("mirror/container-replay-directory", unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		t.Fatalf("replayed directory is unavailable in recreated container: %v", err)
	}
	if err := opened.Close(); err != nil {
		t.Fatal(err)
	}
	readerData := []byte("complete published bytes for reader")
	stageRef, err := prepareDirectoryPublication(ctx, guard, repository, "reader-visible", readerData)
	if err != nil {
		t.Fatalf("stage reader-visible directory-mode file: %v", err)
	}
	digest := sha256.Sum256(readerData)
	readerEntry := state.Entry{Path: "reader-visible", Kind: state.EntryFile, RemoteID: "remote-reader",
		Validator: "version-1", RemoteSize: int64(len(readerData)), RemoteSizeKnown: true,
		Owned: true, Digest: digest[:]}
	if err := publisher.PublishFile(ctx, readerEntry, stageRef); err != nil {
		t.Fatalf("publish complete reader-visible file: %v", err)
	}
}

var errInjectedDirectorySync = errors.New("injected directory publication sync boundary")

type failAfterIntentRepository struct {
	repository
	err error
}

func (r failAfterIntentRepository) CreateIntent(ctx context.Context, intent state.Intent) error {
	if err := r.repository.CreateIntent(ctx, intent); err != nil {
		return err
	}
	return r.err
}

func (r failAfterIntentRepository) CreateDeletionIntent(ctx context.Context, intent state.Intent, candidate state.AbsenceCandidate) error {
	if err := r.repository.CreateDeletionIntent(ctx, intent, candidate); err != nil {
		return err
	}
	return r.err
}

type failBeforeCompleteRepository struct {
	repository
	err error
}

func (r failBeforeCompleteRepository) CompleteIntent(context.Context, state.Intent, *state.Entry, string) error {
	return r.err
}

type failDirectorySyncStorage struct {
	storage
	failed bool
}

func (s *failDirectorySyncStorage) SyncDirectory(name string) error {
	if name == "mirror" && !s.failed {
		s.failed = true
		return errInjectedDirectorySync
	}
	return s.storage.SyncDirectory(name)
}

func prepareDirectoryPublication(ctx context.Context, guard *volume.Guard, repository *state.Repository, path string, data []byte) (string, error) {
	admission := resource.NewAdmission(resource.Plan{StagingBytes: 1 << 20, StagingInodes: 16})
	manager, err := staging.NewManager(guard, repository, admission, staging.Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	if err != nil {
		return "", err
	}
	artifact, err := manager.Create(ctx, staging.Owner{Path: path, SourceIdentity: "directory-source", Validator: "version-1"}, int64(len(data)))
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	n, err := artifact.Write(ctx, data)
	if err != nil {
		return "", errors.Join(err, artifact.Close())
	}
	if n != len(data) {
		return "", errors.Join(io.ErrShortWrite, artifact.Close())
	}
	if err := artifact.SyncCheckpoint(ctx, digest[:]); err != nil {
		return "", errors.Join(err, artifact.Close())
	}
	ref := artifact.Ref()
	if err := artifact.Close(); err != nil {
		return "", err
	}
	return ref, nil
}

func directoryPublisherGeneration(t *testing.T, root string) config.Generation {
	t.Helper()
	configuration := filepath.Join(t.TempDir(), "ncsync.json")
	data, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source":         map[string]any{"url": "https://cloud.example.test", "account": "directory-publisher-account", "root": "Documents", "secret_file": "/run/secrets/nc"},
		"storage":        map[string]any{"mode": "directory", "root": root},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configuration, data, 0o600); err != nil {
		t.Fatal(err)
	}
	generation, err := config.LoadGeneration(configuration)
	if err != nil {
		t.Fatal(err)
	}
	return generation
}
