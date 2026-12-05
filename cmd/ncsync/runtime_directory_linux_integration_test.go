//go:build linux && integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ncsync/internal/config"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestDirectoryStatusLiveAndOfflineInspectionIntegration(t *testing.T) {
	root := filepath.Join(t.TempDir(), strings.Repeat("long-root-component-", 8))
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	generation, configPath := directoryStatusTestGeneration(t, root)
	if err := volume.EnrollDirectoryForRepositoryTest(generation); err != nil {
		t.Fatalf("enroll isolated directory root: %v", err)
	}
	guard, err := volume.OpenDirectorySessionForRepositoryTest(generation)
	if err != nil {
		t.Fatalf("open validated directory session: %v", err)
	}
	repository, err := state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		_ = guard.Close()
		t.Fatalf("create isolated test state index: %v", err)
	}
	if err := repository.PutWork(context.Background(), state.Work{
		Path: "status/work", Kind: int(state.EntryFile), State: state.WorkContent, DueNS: 1,
	}); err != nil {
		_ = repository.Close()
		_ = guard.Close()
		t.Fatal(err)
	}
	if err := repository.PutIntent(context.Background(), state.Intent{
		ID: "status-intent-1", Version: 1, Kind: 2, Path: "status/work", State: 1,
		OldIdentity: "old-object", NewIdentity: "new-object", CreatedUnixNS: 1,
	}); err != nil {
		_ = repository.Close()
		_ = guard.Close()
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		_ = guard.Close()
		t.Fatal(err)
	}

	store := &runtimeStatusStore{}
	store.Replace(statusSnapshot{
		StorageMode: string(config.StorageModeDirectory), StorageAssurance: "directory_identity_only",
		Readiness: "ready", Progress: "idle",
	})
	stop, err := startStatusEndpoint(generation, guard, store)
	if err != nil {
		_ = guard.Close()
		t.Fatalf("start FD-anchored status endpoint: %v", err)
	}
	live, err := queryStatusEndpoint(context.Background(), generation)
	if err != nil || live.Readiness != "ready" || live.StorageMode != string(config.StorageModeDirectory) ||
		live.StorageAssurance != "directory_identity_only" {
		_ = stop()
		_ = guard.Close()
		t.Fatalf("query live status while writer lock is held: %+v err=%v", live, err)
	}
	process := exec.Command(os.Args[0], "-test.run=^TestDirectoryStatusChildProcess$")
	process.Env = append(os.Environ(), "NCSYNC_TEST_DIRECTORY_STATUS_CONFIG="+configPath)
	processOutput, err := process.CombinedOutput()
	if err != nil {
		_ = stop()
		_ = guard.Close()
		t.Fatalf("second process live status query: %v: %s", err, processOutput)
	}
	if strings.Contains(string(processOutput), "cloud.example.test") || strings.Contains(string(processOutput), "status-test") {
		_ = stop()
		_ = guard.Close()
		t.Fatalf("status output disclosed source identity: %s", processOutput)
	}
	socketPath := filepath.Join(root, "control", "status.sock")
	hiddenSocket := socketPath + ".hidden"
	if err := os.Rename(socketPath, hiddenSocket); err != nil {
		_ = stop()
		_ = guard.Close()
		t.Fatal(err)
	}
	if err := os.WriteFile(socketPath, []byte("not a socket"), 0o600); err != nil {
		_ = os.Rename(hiddenSocket, socketPath)
		_ = stop()
		_ = guard.Close()
		t.Fatal(err)
	}
	if _, err := readRuntimeStatus(context.Background(), generation); !errors.Is(err, volume.ErrLocked) {
		_ = os.Remove(socketPath)
		_ = os.Rename(hiddenSocket, socketPath)
		_ = stop()
		_ = guard.Close()
		t.Fatalf("unreachable live endpoint while writer lock is held = %v, want ErrLocked", err)
	}
	if err := os.Remove(socketPath); err != nil {
		_ = os.Rename(hiddenSocket, socketPath)
		_ = stop()
		_ = guard.Close()
		t.Fatal(err)
	}
	if err := os.Rename(hiddenSocket, socketPath); err != nil {
		_ = stop()
		_ = guard.Close()
		t.Fatal(err)
	}
	movedRoot := root + ".moved"
	if err := os.Rename(root, movedRoot); err != nil {
		_ = stop()
		_ = guard.Close()
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		_ = os.Rename(movedRoot, root)
		_ = stop()
		_ = guard.Close()
		t.Fatal(err)
	}
	if _, err := queryStatusEndpoint(context.Background(), generation); err == nil {
		_ = os.Remove(root)
		_ = os.Rename(movedRoot, root)
		_ = stop()
		_ = guard.Close()
		t.Fatal("status followed a replacement root instead of the enrolled control directory")
	}
	if _, err := readRuntimeStatus(context.Background(), generation); err == nil {
		_ = os.Remove(root)
		_ = os.Rename(movedRoot, root)
		_ = stop()
		_ = guard.Close()
		t.Fatal("status accepted a replacement storage root")
	}
	if err := os.Remove(root); err != nil {
		_ = os.Rename(movedRoot, root)
		_ = stop()
		_ = guard.Close()
		t.Fatal(err)
	}
	if err := os.Rename(movedRoot, root); err != nil {
		_ = stop()
		_ = guard.Close()
		t.Fatal(err)
	}
	if _, err := volume.Open(generation); !errors.Is(err, volume.ErrLocked) {
		_ = stop()
		_ = guard.Close()
		t.Fatalf("second guarded session while service lock is held = %v, want ErrLocked", err)
	}
	if err := stop(); err != nil {
		_ = guard.Close()
		t.Fatalf("stop FD-anchored status endpoint: %v", err)
	}
	if _, err := readRuntimeStatus(context.Background(), generation); !errors.Is(err, volume.ErrLocked) {
		_ = guard.Close()
		t.Fatalf("unreachable endpoint with held writer lock = %v, want ErrLocked without offline open", err)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}

	before := snapshotDirectoryControl(t, root)
	result, err := readRuntimeStatus(context.Background(), generation)
	if err != nil {
		t.Fatalf("offline read-only status: %v", err)
	}
	var offline statusSnapshot
	if err := json.Unmarshal([]byte(result.Message), &offline); err != nil {
		t.Fatalf("decode offline status: %v", err)
	}
	if offline.Progress != "not_running" || !offline.UnresolvedDurableWork ||
		offline.StorageMode != string(config.StorageModeDirectory) || offline.StorageAssurance != "directory_identity_only" {
		t.Fatalf("offline status lost persisted work: %+v", offline)
	}
	if after := snapshotDirectoryControl(t, root); !equalStringMaps(before, after) {
		t.Fatalf("offline inspection changed or created control artifacts: before=%v after=%v", before, after)
	}
}

func TestDirectoryOfflineStatusDoesNotEnrollOrRepairStateIntegration(t *testing.T) {
	root := filepath.Join(t.TempDir(), "not-enrolled")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	generation, _ := directoryStatusTestGeneration(t, root)
	if _, err := readRuntimeStatus(context.Background(), generation); err == nil {
		t.Fatal("offline status accepted an unenrolled root")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("offline status created enrollment artifacts: entries=%v err=%v", entries, err)
	}

	root = filepath.Join(t.TempDir(), "enrolled-without-index")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	generation, _ = directoryStatusTestGeneration(t, root)
	if err := volume.EnrollDirectoryForRepositoryTest(generation); err != nil {
		t.Fatal(err)
	}
	before := snapshotDirectoryControl(t, root)
	if _, err := readRuntimeStatus(context.Background(), generation); err == nil {
		t.Fatal("offline status accepted a missing state index")
	}
	if after := snapshotDirectoryControl(t, root); !equalStringMaps(before, after) {
		t.Fatalf("offline status created the missing state index: before=%v after=%v", before, after)
	}

	guard, err := volume.OpenDirectorySessionForRepositoryTest(generation)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		_ = guard.Close()
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		_ = guard.Close()
		t.Fatal(err)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(root, "control", "index.sqlite")
	if err := os.Chmod(indexPath, 0o644); err != nil {
		t.Fatal(err)
	}
	before = snapshotDirectoryControl(t, root)
	if _, err := readRuntimeStatus(context.Background(), generation); err == nil {
		t.Fatal("offline status accepted a non-private index")
	}
	if after := snapshotDirectoryControl(t, root); !equalStringMaps(before, after) {
		t.Fatalf("offline status repaired index permissions: before=%v after=%v", before, after)
	}
	if err := os.Chmod(indexPath, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(indexPath, []byte("damaged-index-preserved"), 0o600); err != nil {
		t.Fatal(err)
	}
	before = snapshotDirectoryControl(t, root)
	if _, err := readRuntimeStatus(context.Background(), generation); err == nil {
		t.Fatal("offline status accepted a corrupt state index")
	}
	if after := snapshotDirectoryControl(t, root); !equalStringMaps(before, after) {
		t.Fatalf("offline status changed corrupt state artifacts: before=%v after=%v", before, after)
	}
}

func TestDirectoryStatusChildProcess(t *testing.T) {
	configPath := os.Getenv("NCSYNC_TEST_DIRECTORY_STATUS_CONFIG")
	if configPath == "" {
		return
	}
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	result, err := readRuntimeStatus(context.Background(), generation)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot statusSnapshot
	if err := json.Unmarshal([]byte(result.Message), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Readiness != "ready" || snapshot.StorageMode != string(config.StorageModeDirectory) ||
		snapshot.StorageAssurance != "directory_identity_only" {
		t.Fatalf("child process read unexpected live status: %+v", snapshot)
	}
}

func directoryStatusTestGeneration(t *testing.T, root string) (config.Generation, string) {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	document := `{
		"schema_version":2,
		"source":{"url":"https://cloud.example.test","account":"status-test","root":"Documents","secret_file":"/run/secrets/not-read"},
		"storage":{"mode":"directory","root":` + quotedJSON(t, root) + `}
	}`
	if err := os.WriteFile(configPath, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	return generation, configPath
}

func quotedJSON(t *testing.T, value string) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func snapshotDirectoryControl(t *testing.T, root string) map[string]string {
	t.Helper()
	directory := filepath.Join(root, "control")
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := make(map[string]string, len(entries))
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		content := ""
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			content = string(data)
		}
		snapshot[entry.Name()] = info.Mode().String() + "\x00" + content
	}
	return snapshot
}

func equalStringMaps(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}
