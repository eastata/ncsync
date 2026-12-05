//go:build linux && integration

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/publisher"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestDirectoryRuntimeRecoveryReplaysPendingIntentAfterPermissionRestorationIntegration(t *testing.T) {
	generation, root := prepareDirectoryReplayRecovery(t)
	mirrorParent := filepath.Join(root, "mirror", "blocked")
	if err := os.Mkdir(mirrorParent, 0o700); err != nil {
		t.Fatalf("create mirror subdirectory: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(mirrorParent, 0o700)
	})

	const path = "blocked/recovery-pending"
	payload := []byte("durable staged bytes survive replay failure")
	digest := sha256.Sum256(payload)
	var opens int
	var result, err = runContinuousSessions(context.Background(), func(ctx context.Context) (continuousSession, error) {
		opens++
		switch opens {
		case 1:
			instance, err := openEngine(ctx, generation)
			if err != nil {
				return nil, err
			}
			return &recoveryEngineSession{
				instance: instance,
				serveFn: func(serveCtx context.Context) (commandResult, error) {
					artifact, err := instance.stager.Create(serveCtx, staging.Owner{
						Path: path, SourceIdentity: "runtime-replay-test", Validator: "version-1",
					}, int64(len(payload)))
					if err != nil {
						return commandResult{}, err
					}
					if _, err := artifact.Write(serveCtx, payload); err != nil {
						_ = artifact.Close()
						return commandResult{}, err
					}
					if err := artifact.SyncCheckpoint(serveCtx, digest[:]); err != nil {
						_ = artifact.Close()
						return commandResult{}, err
					}
					if err := artifact.Close(); err != nil {
						return commandResult{}, err
					}
					if err := os.Chmod(mirrorParent, 0o500); err != nil {
						return commandResult{}, err
					}
					entry := state.Entry{
						Path: path, Kind: state.EntryFile, RemoteID: "remote-replay-test",
						Validator: "version-1", RemoteSize: int64(len(payload)),
						RemoteSizeKnown: true, Owned: true, Digest: digest[:],
					}
					publishErr := instance.publisher.PublishFile(serveCtx, entry, artifact.Ref())
					if !errors.Is(publishErr, syscall.EACCES) {
						return commandResult{}, fmt.Errorf("publication error = %v, want EACCES while installing its durable intent", publishErr)
					}
					pending, err := instance.repository.IntentsPage(serveCtx, 2, state.IntentCursor{}, 8)
					if err != nil || len(pending) != 1 || pending[0].Path != path {
						return commandResult{}, errors.Join(errors.New("failed publication did not preserve exactly one retired intent"), err)
					}
					return commandResult{}, storageRecoveryError(publishErr)
				},
			}, nil
		case 2:
			if _, err := os.Stat(mirrorParent); err != nil {
				return nil, err
			}
			instance, err := openEngine(ctx, generation)
			if instance != nil {
				_ = instance.close()
				return nil, errors.New("replacement engine escaped after replay EACCES")
			}
			if !errors.Is(err, syscall.EACCES) {
				return nil, errors.Join(errors.New("replacement replay did not fail with EACCES"), err)
			}
			replayErr := err
			guard, err := volume.Open(generation)
			if err != nil {
				return nil, fmt.Errorf("reopen directory after failed replacement replay: %w", err)
			}
			repository, err := state.OpenRepository(guard, 0, state.Options{})
			if err != nil {
				_ = guard.Close()
				return nil, fmt.Errorf("open repository after failed replacement replay: %w", err)
			}
			pending, pendingErr := repository.IntentsPage(ctx, 2, state.IntentCursor{}, 8)
			closeErr := errors.Join(repository.Close(), guard.Close())
			if err := errors.Join(pendingErr, closeErr); err != nil {
				return nil, fmt.Errorf("inspect intent after failed replacement replay: %w", err)
			}
			if len(pending) != 1 || pending[0].Path != path {
				return nil, errors.New("failed replacement replay did not preserve its durable intent")
			}
			return nil, replayErr
		case 3:
			if err := os.Chmod(mirrorParent, 0o700); err != nil {
				return nil, err
			}
			instance, err := openEngine(ctx, generation)
			if err != nil {
				t.Fatalf("open replacement engine after restoring mirror permissions: %v", err)
			}
			return &recoveryEngineSession{
				instance: instance,
				serveFn: func(serveCtx context.Context) (commandResult, error) {
					for status := 1; status <= 3; status++ {
						intents, err := instance.repository.IntentsPage(serveCtx, status, state.IntentCursor{}, 8)
						if err != nil {
							return commandResult{}, err
						}
						if len(intents) != 0 {
							return commandResult{}, errors.New("replacement replay left a durable publication intent")
						}
					}
					opened, err := instance.guard.OpenFile("mirror/"+path, os.O_RDONLY, 0)
					if err != nil {
						return commandResult{}, err
					}
					got, readErr := io.ReadAll(opened)
					closeErr := opened.Close()
					if err := errors.Join(readErr, closeErr); err != nil {
						return commandResult{}, err
					}
					if string(got) != string(payload) {
						return commandResult{}, errors.New("replacement replay published unexpected bytes")
					}
					return commandResult{Message: "pending intent replayed after permission restoration"}, nil
				},
			}, nil
		default:
			return nil, errors.New("unexpected storage session open attempt")
		}
	}, time.Millisecond, 2*time.Millisecond)
	if err != nil {
		t.Fatalf("recover runtime after pending-intent replay failure: %v", err)
	}
	if opens != 3 || result.Message != "pending intent replayed after permission restoration" {
		t.Fatalf("result=%+v opens=%d", result, opens)
	}
}

func TestDirectoryRuntimeRecoveryReplayBoundaryFailureClosesAndRetriesIntegration(t *testing.T) {
	generation, _ := prepareDirectoryReplayRecovery(t)
	var opens int
	var previousClosed bool
	var replayCalls atomic.Int32
	result, err := runContinuousSessions(context.Background(), func(ctx context.Context) (continuousSession, error) {
		opens++
		switch opens {
		case 1:
			instance, err := openEngine(ctx, generation)
			if err != nil {
				return nil, err
			}
			return &recoveryEngineSession{
				instance: instance,
				onClose:  func() { previousClosed = true },
				serveFn: func(context.Context) (commandResult, error) {
					return commandResult{}, storageRecoveryError(volume.ErrIdentity)
				},
			}, nil
		case 2:
			if !previousClosed {
				t.Fatal("replacement replay began before the previous engine closed")
			}
			instance, err := openEngineWithReplay(ctx, generation, func(replayCtx context.Context, current *publisher.Publisher) error {
				replayCalls.Add(1)
				if err := current.Replay(replayCtx); err != nil {
					return err
				}
				// Inject a deterministic storage failure at the replay boundary
				// after exercising the real publisher replay implementation.
				return syscall.EIO
			})
			if instance != nil {
				_ = instance.close()
				t.Fatal("engine escaped after injected replay-boundary failure")
			}
			if !errors.Is(err, syscall.EIO) {
				t.Fatalf("replacement open error = %v, want replay-boundary EIO", err)
			}
			return nil, err
		case 3:
			if !previousClosed {
				t.Fatal("replacement engine opened before the prior session closed")
			}
			instance, err := openEngine(ctx, generation)
			if err != nil {
				return nil, err
			}
			return &recoveryEngineSession{
				instance: instance,
				serveFn: func(context.Context) (commandResult, error) {
					return commandResult{Message: "replayed replacement served"}, nil
				},
			}, nil
		default:
			t.Fatalf("unexpected engine open attempt %d", opens)
			return nil, errors.New("unexpected engine open")
		}
	}, time.Millisecond, 2*time.Millisecond)
	if err != nil {
		t.Fatalf("run session recovery after replay-boundary failure: %v", err)
	}
	if result.Message != "replayed replacement served" || opens != 3 || replayCalls.Load() != 1 {
		t.Fatalf("result=%+v opens=%d replayCalls=%d", result, opens, replayCalls.Load())
	}
}

func TestDirectoryRuntimeShutdownCancelsBlockedReplacementReplayIntegration(t *testing.T) {
	generation, _ := prepareDirectoryReplayRecovery(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	replayStarted := make(chan struct{})
	resultCh := make(chan commandResult, 1)
	errCh := make(chan error, 1)
	var opens int
	var previousClosed bool
	go func() {
		result, err := runContinuousSessions(ctx, func(openCtx context.Context) (continuousSession, error) {
			opens++
			if opens == 1 {
				instance, err := openEngine(openCtx, generation)
				if err != nil {
					return nil, err
				}
				return &recoveryEngineSession{
					instance: instance,
					onClose:  func() { previousClosed = true },
					serveFn: func(context.Context) (commandResult, error) {
						return commandResult{}, storageRecoveryError(volume.ErrIdentity)
					},
				}, nil
			}
			if opens != 2 || !previousClosed {
				return nil, errors.New("replacement replay started before the old session closed")
			}
			return openEngineWithReplay(openCtx, generation, func(replayCtx context.Context, current *publisher.Publisher) error {
				close(replayStarted)
				<-replayCtx.Done()
				return current.Replay(replayCtx)
			})
		}, time.Millisecond, 2*time.Millisecond)
		resultCh <- result
		errCh <- err
	}()

	select {
	case <-replayStarted:
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("replacement engine did not reach publisher replay")
	}
	cancel()
	select {
	case result := <-resultCh:
		if result.ExitCode != 130 {
			t.Fatalf("shutdown result = %+v, want exit code 130", result)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("session supervisor did not stop after canceling blocked replay")
	}
	if err := <-errCh; err != nil {
		t.Fatalf("session supervisor returned error after shutdown: %v", err)
	}
	if opens != 2 {
		t.Fatalf("opened %d engines, want initial plus one canceled replacement", opens)
	}
	// The failed replacement must release its repository and writer guard even
	// though replay was canceled during engine construction.
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatalf("open directory guard after canceled replay: %v", err)
	}
	if err := guard.Close(); err != nil {
		t.Fatalf("close directory guard after canceled replay: %v", err)
	}
}

func prepareDirectoryReplayRecovery(t *testing.T) (config.Generation, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "runtime-storage")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(t.TempDir(), "app-password")
	if err := os.WriteFile(secretPath, []byte("isolated-test-password"), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	document, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source": map[string]any{
			"url": "https://cloud.example.test", "account": "runtime-replay-test",
			"root": "Documents", "secret_file": secretPath,
		},
		"storage": map[string]any{"mode": "directory", "root": root},
		"resources": map[string]any{
			"memory_budget": "256MiB", "worker_limit": 2,
			"http_request_limit": 4, "tcp_connection_limit": 4,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, document, 0o600); err != nil {
		t.Fatal(err)
	}
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := volume.EnrollDirectoryForRepositoryTest(generation); err != nil {
		t.Fatalf("enroll isolated directory root: %v", err)
	}
	return generation, root
}
