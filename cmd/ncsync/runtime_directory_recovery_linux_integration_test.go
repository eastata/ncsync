//go:build linux && integration

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/controller"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

type recoveryEngineSession struct {
	instance     *engine
	serveFn      func(context.Context) (commandResult, error)
	beforeClose  func() error
	onClose      func()
	onCloseError func(error)
}

func (s *recoveryEngineSession) serve(ctx context.Context) (commandResult, error) {
	return s.serveFn(ctx)
}

func (s *recoveryEngineSession) close() error {
	var beforeCloseErr error
	if s.beforeClose != nil {
		beforeCloseErr = s.beforeClose()
	}
	err := errors.Join(beforeCloseErr, s.instance.close())
	if s.onClose != nil {
		s.onClose()
	}
	if s.onCloseError != nil {
		s.onCloseError(err)
	}
	return err
}

func TestDirectoryRuntimeRecoveryAfterSQLiteCloseFailureIntegration(t *testing.T) {
	root := filepath.Join(t.TempDir(), "failed-close-storage")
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
			"url": "https://cloud.example.test", "account": "failed-close-test",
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

	readyMarker := filepath.Join(t.TempDir(), "transaction-ready")
	releaseMarker := filepath.Join(t.TempDir(), "release-close")
	closeMarker := filepath.Join(t.TempDir(), "session-close")
	cmd, output, wait := startDirectoryFailedCloseChild(t, "failed-close", configPath, readyMarker, releaseMarker, closeMarker)
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			<-wait
		}
	})
	waitForChildMarker(t, readyMarker, output, wait)
	journalPath := filepath.Join(root, "control", "index.sqlite-journal")
	if info, err := os.Stat(journalPath); err != nil || info.Size() == 0 {
		t.Fatalf("active SQLite transaction journal = %v, err=%v; child=%s", info, err, output.String())
	}

	movedRoot := root + ".original"
	if err := os.Rename(root, movedRoot); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(releaseMarker, []byte("release"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForChildMarker(t, closeMarker, output, wait)
	closeResult := waitForFile(t, closeMarker)
	if !strings.Contains(closeResult, "opens=1") ||
		!strings.Contains(closeResult, "SQLite query=disk I/O error") ||
		!strings.Contains(closeResult, "engine close=volume identity could not be verified") {
		t.Fatalf("expected actual SQLite close failure without replacement, got %q; child=%s", closeResult, output.String())
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("replacement tree mutated while its identity was rejected: entries=%v err=%v", entries, err)
	}
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(movedRoot, root); err != nil {
		t.Fatal(err)
	}
	if err := waitForChild(t, wait); err == nil {
		t.Fatalf("service process exited successfully after uncertain SQLite close: %s", output.String())
	} else {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
			t.Fatalf("service process exit = %v, want runtime failure exit 3; output=%s", err, output.String())
		}
	}

	fresh, freshOutput, freshWait := startDirectoryFailedCloseChild(t, "fresh-replay", configPath, "", "", "")
	if err := waitForChild(t, freshWait); err != nil {
		t.Fatalf("fresh-process durable replay failed: %v; output=%s", err, freshOutput.String())
	}
	if fresh.ProcessState == nil || !fresh.ProcessState.Success() {
		t.Fatalf("fresh recovery process did not exit successfully: %v", fresh.ProcessState)
	}
}

func TestDirectorySessionRecoveryRequiresOriginalEnrolledTreeIntegration(t *testing.T) {
	root := filepath.Join(t.TempDir(), "storage")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	generation, _ := directoryStatusTestGeneration(t, root)
	if err := volume.EnrollDirectoryForRepositoryTest(generation); err != nil {
		t.Fatalf("enroll isolated directory root: %v", err)
	}

	original := root + ".original"
	var opens int
	var oldSessionClosed bool
	result, err := runContinuousSessions(context.Background(), func(context.Context) (continuousSession, error) {
		opens++
		switch opens {
		case 1:
			guard, err := volume.Open(generation)
			if err != nil {
				t.Fatalf("open original validated session: %v", err)
			}
			return &fakeContinuousSession{
				serveFn: func(context.Context) (commandResult, error) {
					if err := os.Rename(root, original); err != nil {
						t.Fatalf("hide original storage root: %v", err)
					}
					if err := os.Mkdir(root, 0o700); err != nil {
						t.Fatalf("create wrong replacement tree: %v", err)
					}
					if err := guard.Revalidate(); !errors.Is(err, volume.ErrIdentity) {
						t.Fatalf("old session revalidation = %v, want identity revocation", err)
					}
					return commandResult{}, storageRecoveryError(volume.ErrIdentity)
				},
				closeFn: func() error {
					oldSessionClosed = true
					return guard.Close()
				},
			}, nil
		case 2:
			if !oldSessionClosed {
				t.Fatal("replacement probe ran before old session close")
			}
			if _, err := volume.Open(generation); !errors.Is(err, volume.ErrIdentity) {
				t.Fatalf("wrong tree reopen = %v, want identity failure", err)
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 0 {
				t.Fatalf("wrong tree was mutated during blocked reopen: entries=%v err=%v", entries, err)
			}
			if err := os.Remove(root); err != nil {
				t.Fatalf("remove empty wrong tree: %v", err)
			}
			if err := os.Rename(original, root); err != nil {
				t.Fatalf("restore original enrolled tree: %v", err)
			}
			return nil, volume.ErrIdentity
		default:
			guard, err := volume.Open(generation)
			if err != nil {
				t.Fatalf("reopen restored enrolled tree: %v", err)
			}
			return &fakeContinuousSession{
				serveFn: func(context.Context) (commandResult, error) {
					return commandResult{Message: "restored"}, nil
				},
				closeFn: guard.Close,
			}, nil
		}
	}, time.Millisecond, 2*time.Millisecond)
	if err != nil {
		t.Fatalf("run storage session recovery: %v", err)
	}
	if result.Message != "restored" || opens != 3 {
		t.Fatalf("result=%+v open attempts=%d, want restored after wrong-tree probe", result, opens)
	}
}

func TestDirectoryRuntimeRecoveryReopensActualEngineIntegration(t *testing.T) {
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
			"url": "https://cloud.example.test", "account": "runtime-recovery-test",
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

	movedRoot := root + ".original"
	statusSocket := filepath.Join(root, "control", "status.sock")
	closeMarker := filepath.Join(t.TempDir(), "session-close")
	cmd, output, wait := startDirectoryRecoveryChild(t, "serve", configPath, closeMarker)
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			<-wait
		}
	})
	waitForPath(t, statusSocket, true)
	if err := os.Rename(root, movedRoot); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	closeResult := waitForFile(t, closeMarker)
	t.Logf("revoked-session close result: %s", closeResult)
	if _, err := os.Lstat(filepath.Join(movedRoot, "control", "status.sock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("runtime status endpoint was not removed from revoked session: %v; child output=%s", err, output.String())
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("replacement tree mutated while its identity was rejected: entries=%v err=%v", entries, err)
	}
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(movedRoot, root); err != nil {
		t.Fatal(err)
	}

	if strings.HasPrefix(closeResult, "error:") {
		// A failed SQLite rollback/release is deliberately not retried in-process.
		// The service process must exit nonzero; systemd/container supervision can
		// start a fresh process only after the expected tree has returned.
		err := waitForChild(t, wait)
		if err == nil {
			t.Fatalf("service process exited successfully after uncertain close: %s", output.String())
		}
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
			t.Fatalf("service process exit = %v, want runtime failure exit 3; output=%s", err, output.String())
		}
		if !strings.Contains(closeResult, "access confined SQLite file") ||
			!strings.Contains(output.String(), "disk I/O error") {
			t.Fatalf("unexpected close failure marker %q; output=%s", closeResult, output.String())
		}
	} else {
		if closeResult != "ok" {
			t.Fatalf("unexpected session close marker %q", closeResult)
		}
		// A clean release permits the existing in-process recovery path.
		waitForPath(t, statusSocket, true)
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		if err := waitForChild(t, wait); err != nil {
			t.Fatalf("supervised clean shutdown: %v; output=%s", err, output.String())
		}
	}

	// A separate process must acquire the writer guard, open the repository and
	// complete publisher replay after restoration, proving release across restart.
	fresh, freshOutput, freshWait := startDirectoryRecoveryChild(t, "fresh", configPath, closeMarker)
	if err := waitForChild(t, freshWait); err != nil {
		t.Fatalf("fresh-process recovery failed: %v; output=%s", err, freshOutput.String())
	}
	if fresh.ProcessState == nil || !fresh.ProcessState.Success() {
		t.Fatalf("fresh recovery process did not exit successfully: %v", fresh.ProcessState)
	}
}

func TestDirectoryRuntimeRecoveryProcessHelper(t *testing.T) {
	mode := os.Getenv("NCSYNC_TEST_DIRECTORY_RECOVERY_MODE")
	if mode == "" {
		return
	}
	generation, err := config.LoadGeneration(os.Getenv("NCSYNC_TEST_DIRECTORY_RECOVERY_CONFIG"))
	if err != nil {
		t.Fatal(err)
	}
	switch mode {
	case "fresh":
		instance, err := openEngine(context.Background(), generation)
		if err != nil {
			t.Fatal(err)
		}
		if err := instance.close(); err != nil {
			t.Fatal(err)
		}
	case "fresh-replay":
		instance, err := openEngine(context.Background(), generation)
		if err != nil {
			t.Fatal(err)
		}
		const path = "blocked/failed-close-recovery"
		for status := 1; status <= 3; status++ {
			intents, err := instance.repository.IntentsPage(context.Background(), status, state.IntentCursor{}, 8)
			if err != nil {
				_ = instance.close()
				t.Fatal(err)
			}
			if len(intents) != 0 {
				_ = instance.close()
				t.Fatalf("fresh process left %d publication intents in status %d after replay", len(intents), status)
			}
		}
		file, err := instance.guard.OpenFile("mirror/"+path, os.O_RDONLY, 0)
		if err != nil {
			_ = instance.close()
			t.Fatal(err)
		}
		got, readErr := io.ReadAll(file)
		closeErr := file.Close()
		if err := errors.Join(readErr, closeErr); err != nil {
			_ = instance.close()
			t.Fatal(err)
		}
		if string(got) != "durable bytes replay after failed SQLite close" {
			_ = instance.close()
			t.Fatalf("fresh replay published unexpected bytes %q", got)
		}
		if err := instance.close(); err != nil {
			t.Fatal(err)
		}
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		marker := os.Getenv("NCSYNC_TEST_DIRECTORY_RECOVERY_CLOSE")
		_, err := runContinuousSessions(ctx, func(openCtx context.Context) (continuousSession, error) {
			instance, err := openEngine(openCtx, generation)
			if err != nil {
				return nil, err
			}
			return &recoveryEngineSession{
				instance: instance,
				onCloseError: func(closeErr error) {
					value := "ok"
					if closeErr != nil {
						value = "error:" + closeErr.Error()
					}
					tmp := marker + ".tmp"
					if writeErr := os.WriteFile(tmp, []byte(value), 0o600); writeErr == nil {
						_ = os.Rename(tmp, marker)
					}
				},
				serveFn: instance.serve,
			}, nil
		}, time.Second, controller.MaximumProbeInterval)
		if err != nil {
			_, _ = os.Stderr.WriteString(err.Error() + "\n")
			os.Exit(3)
		}
	case "failed-close":
		{
			root := generation.Storage().Root
			readyMarker := os.Getenv("NCSYNC_TEST_DIRECTORY_RECOVERY_READY")
			releaseMarker := os.Getenv("NCSYNC_TEST_DIRECTORY_RECOVERY_RELEASE")
			closeMarker := os.Getenv("NCSYNC_TEST_DIRECTORY_RECOVERY_CLOSE")
			const path = "blocked/failed-close-recovery"
			payload := []byte("durable bytes replay after failed SQLite close")
			digest := sha256.Sum256(payload)
			opens := 0
			var rollbackErr, sqliteQueryErr error
			_, err := runContinuousSessions(context.Background(), func(openCtx context.Context) (continuousSession, error) {
				opens++
				if opens != 1 {
					return nil, fmt.Errorf("unexpected in-process replacement open %d", opens)
				}
				instance, err := openEngine(openCtx, generation)
				if err != nil {
					return nil, err
				}
				parent := filepath.Join(root, "mirror", "blocked")
				if err := os.Mkdir(parent, 0o700); err != nil {
					_ = instance.close()
					return nil, err
				}
				artifact, err := instance.stager.Create(openCtx, staging.Owner{
					Path: path, SourceIdentity: "failed-close-recovery", Validator: "version-1",
				}, int64(len(payload)))
				if err != nil {
					_ = instance.close()
					return nil, err
				}
				if _, err := artifact.Write(openCtx, payload); err != nil {
					_ = artifact.Close()
					_ = instance.close()
					return nil, err
				}
				if err := artifact.SyncCheckpoint(openCtx, digest[:]); err != nil {
					_ = artifact.Close()
					_ = instance.close()
					return nil, err
				}
				if err := artifact.Close(); err != nil {
					_ = instance.close()
					return nil, err
				}
				if err := os.Chmod(parent, 0o500); err != nil {
					_ = instance.close()
					return nil, err
				}
				entry := state.Entry{
					Path: path, Kind: state.EntryFile, RemoteID: "failed-close-remote",
					Validator: "version-1", RemoteSize: int64(len(payload)),
					RemoteSizeKnown: true, Owned: true, Digest: digest[:],
				}
				publishErr := instance.publisher.PublishFile(openCtx, entry, artifact.Ref())
				chmodErr := os.Chmod(parent, 0o700)
				if !errors.Is(publishErr, syscall.EACCES) || chmodErr != nil {
					_ = instance.close()
					return nil, errors.Join(fmt.Errorf("create durable intent: publish error=%v, want EACCES", publishErr), chmodErr)
				}
				pending, err := instance.repository.IntentsPage(openCtx, 2, state.IntentCursor{}, 8)
				if err != nil || len(pending) != 1 || pending[0].Path != path {
					_ = instance.close()
					return nil, errors.Join(errors.New("failed publish did not preserve exactly one durable intent"), err)
				}
				rollback, err := state.StartSQLiteCloseFailureProbe(openCtx, instance.repository)
				if err != nil {
					_ = instance.close()
					return nil, err
				}
				if err := os.WriteFile(readyMarker, []byte("transaction active with rollback journal and pending intent"), 0o600); err != nil {
					_ = rollback()
					_ = instance.close()
					return nil, err
				}
				return &recoveryEngineSession{
					instance: instance,
					beforeClose: func() error {
						rollbackErr = rollback()
						sqliteQueryErr = state.ReadRevokedSQLiteCloseProbe(context.Background(), instance.repository)
						return nil
					},
					onCloseError: func(closeErr error) {
						value := fmt.Sprintf(
							"opens=%d\nrollback=%v\nSQLite query=%v\nengine close=%v\n",
							opens, rollbackErr, sqliteQueryErr, closeErr,
						)
						tmp := closeMarker + ".tmp"
						if writeErr := os.WriteFile(tmp, []byte(value), 0o600); writeErr == nil {
							_ = os.Rename(tmp, closeMarker)
						}
					},
					serveFn: func(context.Context) (commandResult, error) {
						waitForPath(t, releaseMarker, true)
						return commandResult{}, storageRecoveryError(volume.ErrIdentity)
					},
				}, nil
			}, time.Millisecond, 2*time.Millisecond)
			if err != nil {
				_, _ = os.Stderr.WriteString(err.Error() + "\n")
				os.Exit(3)
			}
			return
		}
	default:
		t.Fatalf("unknown recovery helper mode %q", mode)
	}
}

func startDirectoryFailedCloseChild(
	t *testing.T,
	mode, configPath, readyMarker, releaseMarker, closeMarker string,
) (*exec.Cmd, *bytes.Buffer, <-chan error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestDirectoryRuntimeRecoveryProcessHelper$")
	cmd.Env = append(os.Environ(),
		"NCSYNC_TEST_DIRECTORY_RECOVERY_MODE="+mode,
		"NCSYNC_TEST_DIRECTORY_RECOVERY_CONFIG="+configPath,
		"NCSYNC_TEST_DIRECTORY_RECOVERY_READY="+readyMarker,
		"NCSYNC_TEST_DIRECTORY_RECOVERY_RELEASE="+releaseMarker,
		"NCSYNC_TEST_DIRECTORY_RECOVERY_CLOSE="+closeMarker,
	)
	output := new(bytes.Buffer)
	cmd.Stdout = new(bytes.Buffer)
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s recovery process: %v", mode, err)
	}
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	return cmd, output, wait
}

func waitForChildMarker(t *testing.T, path string, output *bytes.Buffer, wait <-chan error) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Lstat(path); err == nil {
			return
		}
		select {
		case err := <-wait:
			t.Fatalf("recovery child exited before marker %q: %v; output=%s", path, err, output.String())
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatalf("timed out waiting for child marker %q; output=%s", path, output.String())
}

func startDirectoryRecoveryChild(t *testing.T, mode, configPath, closeMarker string) (*exec.Cmd, *bytes.Buffer, <-chan error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestDirectoryRuntimeRecoveryProcessHelper$")
	cmd.Env = append(os.Environ(),
		"NCSYNC_TEST_DIRECTORY_RECOVERY_MODE="+mode,
		"NCSYNC_TEST_DIRECTORY_RECOVERY_CONFIG="+configPath,
		"NCSYNC_TEST_DIRECTORY_RECOVERY_CLOSE="+closeMarker,
	)
	output := new(bytes.Buffer)
	cmd.Stdout = new(bytes.Buffer)
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s recovery process: %v", mode, err)
	}
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	return cmd, output, wait
}

func waitForPath(t *testing.T, path string, present bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, err := os.Lstat(path)
		if (err == nil) == present {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for path %q present=%t", path, present)
}

func waitForFile(t *testing.T, path string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil && len(data) != 0 {
			return string(data)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for marker %q", path)
	return ""
}

func waitForChild(t *testing.T, wait <-chan error) error {
	t.Helper()
	select {
	case err := <-wait:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for recovery child process")
		return nil
	}
}
