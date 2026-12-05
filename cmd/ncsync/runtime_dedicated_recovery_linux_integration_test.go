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

func TestDedicatedRuntimeRecoveryReopensActualEngineIntegration(t *testing.T) {
	const volumeRoot = "/service-volume"
	identity := mountedVolumeIdentity(t, volumeRoot)
	secretPath := filepath.Join(t.TempDir(), "app-password")
	if err := os.WriteFile(secretPath, []byte("isolated-test-password"), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	document, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source": map[string]any{
			"url": "https://cloud.example.test", "account": "dedicated-recovery-test",
			"root": "Documents", "secret_file": secretPath,
		},
		"storage": map[string]any{
			"mode": "dedicated", "root": volumeRoot, "mount_identity": identity,
		},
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
	if err := volume.Enroll(generation); err != nil {
		t.Fatalf("enroll disposable dedicated volume: %v", err)
	}

	var opens int
	var previousClosed bool
	result, err := runContinuousSessions(context.Background(), func(ctx context.Context) (continuousSession, error) {
		opens++
		if opens == 2 && !previousClosed {
			t.Fatal("replacement engine opened before the previous dedicated session closed")
		}
		instance, err := openEngine(ctx, generation)
		if err != nil {
			return nil, err
		}
		if _, err := volume.Open(generation); !errors.Is(err, volume.ErrLocked) {
			_ = instance.close()
			t.Fatalf("second writer while dedicated engine is active = %v, want ErrLocked", err)
		}
		if opens == 1 {
			return &recoveryEngineSession{
				instance: instance,
				onClose:  func() { previousClosed = true },
				serveFn: func(context.Context) (commandResult, error) {
					return commandResult{}, storageRecoveryError(syscall.EIO)
				},
			}, nil
		}
		if opens != 2 {
			_ = instance.close()
			t.Fatalf("unexpected dedicated engine open attempt %d", opens)
		}
		return &recoveryEngineSession{
			instance: instance,
			serveFn: func(context.Context) (commandResult, error) {
				return commandResult{Message: "dedicated engine recovered"}, nil
			},
		}, nil
	}, time.Millisecond, 2*time.Millisecond)
	if err != nil {
		t.Fatalf("run dedicated runtime recovery: %v", err)
	}
	if result.Message != "dedicated engine recovered" || opens != 2 || !previousClosed {
		t.Fatalf("result=%+v opens=%d previousClosed=%t", result, opens, previousClosed)
	}
}

func TestDedicatedRuntimeShutdownCancelsBlockedReplacementReplayIntegration(t *testing.T) {
	const volumeRoot = "/service-volume-shutdown"
	identity := mountedVolumeIdentity(t, volumeRoot)
	secretPath := filepath.Join(t.TempDir(), "app-password")
	if err := os.WriteFile(secretPath, []byte("isolated-test-password"), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	document, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source": map[string]any{
			"url": "https://cloud.example.test", "account": "dedicated-replay-shutdown-test",
			"root": "Documents", "secret_file": secretPath,
		},
		"storage": map[string]any{
			"mode": "dedicated", "root": volumeRoot, "mount_identity": identity,
		},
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
	if err := volume.Enroll(generation); err != nil {
		t.Fatalf("enroll disposable dedicated volume: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	replayStarted := make(chan struct{})
	type recoveryResult struct {
		result commandResult
		err    error
	}
	resultCh := make(chan recoveryResult, 1)
	var opens int
	var replayCalls atomic.Int32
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
					serveFn: func(context.Context) (commandResult, error) {
						return commandResult{}, storageRecoveryError(syscall.EIO)
					},
				}, nil
			}
			if opens != 2 {
				return nil, errors.New("unexpected dedicated engine open attempt")
			}
			return openEngineWithReplay(openCtx, generation, func(replayCtx context.Context, current *publisher.Publisher) error {
				replayCalls.Add(1)
				close(replayStarted)
				<-replayCtx.Done()
				return current.Replay(replayCtx)
			})
		}, time.Millisecond, 2*time.Millisecond)
		resultCh <- recoveryResult{result: result, err: err}
	}()

	select {
	case <-replayStarted:
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("dedicated replacement engine did not reach publisher replay")
	}
	cancel()
	select {
	case result := <-resultCh:
		if result.err != nil {
			t.Fatalf("dedicated supervisor returned error after shutdown: %v", result.err)
		}
		if result.result.ExitCode != 130 {
			t.Fatalf("shutdown result = %+v, want exit code 130", result.result)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("dedicated session supervisor did not stop after canceling blocked replay")
	}
	if opens != 2 || replayCalls.Load() != 1 {
		t.Fatalf("opened %d engines and invoked replay %d times, want 2 engines and one replay", opens, replayCalls.Load())
	}
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatalf("open dedicated guard after canceled replacement replay: %v", err)
	}
	if err := guard.Close(); err != nil {
		t.Fatalf("close dedicated guard after canceled replacement replay: %v", err)
	}
}

func TestDedicatedRuntimeRecoveryReplaysPendingIntentAfterPermissionAndEROFSRestorationIntegration(t *testing.T) {
	const volumeRoot = "/service-volume-replay"
	if os.Geteuid() != 0 {
		t.Skip("read-only remount recovery fault requires an isolated root container with CAP_SYS_ADMIN")
	}
	identity := mountedVolumeIdentity(t, volumeRoot)
	// Prove this isolated mount can be toggled before creating durable test state.
	// The dedicated integration runner drops every capability except SYS_ADMIN,
	// so the later permission-fault phase still exercises ordinary DAC checks.
	if err := remountRecoveryVolume(volumeRoot, true); err != nil {
		if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
			t.Skipf("isolated volume remount requires CAP_SYS_ADMIN: %v", err)
		}
		t.Fatalf("probe read-only remount of isolated volume: %v", err)
	}
	if err := remountRecoveryVolume(volumeRoot, false); err != nil {
		t.Fatalf("restore isolated volume after remount probe: %v", err)
	}
	t.Cleanup(func() {
		if err := remountRecoveryVolume(volumeRoot, false); err != nil {
			t.Errorf("restore isolated volume mount: %v", err)
		}
	})
	secretPath := filepath.Join(t.TempDir(), "app-password")
	if err := os.WriteFile(secretPath, []byte("isolated-test-password"), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	document, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source": map[string]any{
			"url": "https://cloud.example.test", "account": "dedicated-replay-test",
			"root": "Documents", "secret_file": secretPath,
		},
		"storage": map[string]any{
			"mode": "dedicated", "root": volumeRoot, "mount_identity": identity,
		},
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
	if err := volume.Enroll(generation); err != nil {
		t.Fatalf("enroll disposable dedicated volume: %v", err)
	}

	mirrorParent := filepath.Join(volumeRoot, "mirror", "blocked")
	if err := os.Mkdir(mirrorParent, 0o700); err != nil {
		t.Fatalf("create mirror subdirectory: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(mirrorParent, 0o700)
	})

	const path = "blocked/recovery-pending"
	payload := []byte("dedicated durable staged bytes survive replay failure")
	digest := sha256.Sum256(payload)
	var opens int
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
				serveFn: func(serveCtx context.Context) (commandResult, error) {
					artifact, err := instance.stager.Create(serveCtx, staging.Owner{
						Path: path, SourceIdentity: "dedicated-runtime-replay-test", Validator: "version-1",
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
						Path: path, Kind: state.EntryFile, RemoteID: "dedicated-replay-test",
						Validator: "version-1", RemoteSize: int64(len(payload)),
						RemoteSizeKnown: true, Owned: true, Digest: digest[:],
					}
					publishErr := instance.publisher.PublishFile(serveCtx, entry, artifact.Ref())
					if !errors.Is(publishErr, syscall.EACCES) {
						return commandResult{}, errors.Join(
							errors.New("publication did not fail with EACCES while installing its durable intent"),
							publishErr,
						)
					}
					pending, err := instance.repository.IntentsPage(serveCtx, 2, state.IntentCursor{}, 8)
					if err != nil || len(pending) != 1 || pending[0].Path != path {
						return commandResult{}, errors.Join(errors.New("failed publication did not preserve exactly one intent"), err)
					}
					return commandResult{}, storageRecoveryError(publishErr)
				},
			}, nil
		case 2:
			instance, err := openEngine(ctx, generation)
			if instance != nil {
				_ = instance.close()
				return nil, errors.New("replacement engine escaped after replay EACCES")
			}
			if !errors.Is(err, syscall.EACCES) {
				return nil, errors.Join(errors.New("replacement replay did not fail with EACCES"), err)
			}
			guard, err := volume.Open(generation)
			if err != nil {
				return nil, err
			}
			repository, err := state.OpenRepository(guard, 0, state.Options{})
			if err != nil {
				_ = guard.Close()
				return nil, err
			}
			pending, pendingErr := repository.IntentsPage(ctx, 2, state.IntentCursor{}, 8)
			closeErr := errors.Join(repository.Close(), guard.Close())
			if err := errors.Join(pendingErr, closeErr); err != nil {
				return nil, fmt.Errorf("inspect durable intent after dedicated replay failure: %w", err)
			}
			if len(pending) != 1 || pending[0].Path != path {
				return nil, errors.New("dedicated replacement replay did not preserve its durable intent")
			}
			if err := os.Chmod(mirrorParent, 0o700); err != nil {
				return nil, err
			}
			// With the prior engine closed, make the disposable filesystem truly
			// read-only and attempt a fresh validated engine session. A real storage
			// open must return EROFS; after restoring the mount, the supervisor
			// retries and publisher replay resolves the preserved durable intent.
			if err := remountRecoveryVolume(volumeRoot, true); err != nil {
				return nil, fmt.Errorf("remount isolated volume read-only before replacement open: %w", err)
			}
			failedInstance, erofsErr := openEngine(ctx, generation)
			if failedInstance != nil {
				erofsErr = errors.Join(errors.New("replacement engine opened on a read-only dedicated volume"), failedInstance.close())
			}
			restoreErr := remountRecoveryVolume(volumeRoot, false)
			erofsErr = errors.Join(erofsErr, restoreErr)
			if !errors.Is(erofsErr, syscall.EROFS) {
				return nil, errors.Join(errors.New("actual dedicated storage open did not fail with EROFS on the read-only volume"), erofsErr)
			}
			guard, err = volume.Open(generation)
			if err != nil {
				return nil, fmt.Errorf("reopen dedicated volume after EROFS replay: %w", err)
			}
			repository, err = state.OpenRepository(guard, 0, state.Options{})
			if err != nil {
				_ = guard.Close()
				return nil, fmt.Errorf("open repository after EROFS replay: %w", err)
			}
			pending, pendingErr = repository.IntentsPage(ctx, 2, state.IntentCursor{}, 8)
			closeErr = errors.Join(repository.Close(), guard.Close())
			if err := errors.Join(pendingErr, closeErr); err != nil {
				return nil, fmt.Errorf("inspect durable intent after EROFS replacement-open failure: %w", err)
			}
			if len(pending) != 1 || pending[0].Path != path {
				return nil, errors.New("EROFS replacement open did not preserve its durable intent")
			}
			return nil, erofsErr
		case 3:
			instance, err := openEngine(ctx, generation)
			if err != nil {
				return nil, err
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
							return commandResult{}, errors.New("dedicated replacement replay left a publication intent")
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
						return commandResult{}, errors.New("dedicated replay published unexpected bytes")
					}
					return commandResult{Message: "dedicated pending intent replayed after permission restoration"}, nil
				},
			}, nil
		default:
			return nil, errors.New("unexpected dedicated storage session open attempt")
		}
	}, time.Millisecond, 2*time.Millisecond)
	if err != nil {
		t.Fatalf("recover dedicated runtime after pending-intent replay failure: %v", err)
	}
	if opens != 3 || result.Message != "dedicated pending intent replayed after permission restoration" {
		t.Fatalf("result=%+v opens=%d", result, opens)
	}
}

func remountRecoveryVolume(root string, readOnly bool) error {
	flags := uintptr(syscall.MS_REMOUNT)
	if readOnly {
		flags |= syscall.MS_RDONLY
	}
	return syscall.Mount("", root, "", flags, "")
}
