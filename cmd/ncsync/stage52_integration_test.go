//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/config"
	"ncsync/internal/diagnostics"
	"ncsync/internal/maintenance"
	"ncsync/internal/staging"
	"ncsync/internal/state"
)

func TestStage52ReclamationAgainstNextcloud(t *testing.T) {
	baseURL := os.Getenv("NCSYNC_STAGE52_URL")
	account := os.Getenv("NCSYNC_STAGE52_USER")
	password := os.Getenv("NCSYNC_STAGE52_PASSWORD")
	if baseURL == "" || account == "" || password == "" {
		t.Skip("set the disposable stage-5.2 integration environment")
	}
	const volumeRoot = "/service-volume"
	identity := mountedVolumeIdentity(t, volumeRoot)
	secretPath := filepath.Join(t.TempDir(), "app-password")
	if err := os.WriteFile(secretPath, []byte(password), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	data, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source":         map[string]any{"url": baseURL, "account": account, "root": "fixtures", "secret_file": secretPath},
		"storage":        map[string]any{"mode": "dedicated", "root": volumeRoot, "mount_identity": identity},
		"policy":         map[string]any{"delete_remote": false},
		"resources":      map[string]any{"memory_budget": "256MiB", "worker_limit": 2, "http_request_limit": 4, "tcp_connection_limit": 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, output := invokeCLI(t, "enroll", configPath); code != 0 {
		t.Fatalf("enroll isolated reclamation volume: code=%d output=%q", code, output)
	}
	requestDAV(t, baseURL, account, password, "MKCOL", "/fixtures", nil, nil, 201)
	requestDAV(t, baseURL, account, password, "PUT", "/fixtures/retained.txt", strings.NewReader("complete mirror content"), nil, 201, 204)
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := openEngine(context.Background(), generation)
	if err != nil {
		t.Fatalf("open isolated reclamation engine: %v", err)
	}
	defer func() {
		if err := engine.close(); err != nil {
			t.Error(err)
		}
	}()
	if err := engine.reconciler.Run(context.Background()); err != nil {
		t.Fatalf("initial mirror synchronization: %v", err)
	}
	if _, err := engine.runMaintenanceBatch(context.Background()); err != nil {
		t.Fatalf("runtime reclamation and incremental compaction batch: %v", err)
	}
	maintenanceStatus := engine.monitor.Snapshot(time.Now()).Workers[5]
	if maintenanceStatus.Name != diagnostics.WorkerMaintenance || maintenanceStatus.State != diagnostics.WorkerStopped {
		t.Fatalf("completed runtime maintenance was not visible in watchdog status: %+v", maintenanceStatus)
	}
	requestDAV(t, baseURL, account, password, "DELETE", "/fixtures/retained.txt", nil, nil, 200, 204)

	var activeRef string
	active, err := engine.stager.Create(context.Background(), staging.Owner{Path: "active-transfer", SourceIdentity: "integration-source"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	activeRef = active.Ref()
	cutoff := time.Now().Add(-8 * 24 * time.Hour)
	setStagingTime(t, engine, activeRef, cutoff)
	orphanRef := "control/staging/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	createPrivateStagingFile(t, engine, orphanRef, []byte("orphan"), cutoff)
	unknownRef := "control/staging/future-format"
	createPrivateStagingFile(t, engine, unknownRef, []byte("preserve"), cutoff)
	abandoned, err := engine.stager.Create(context.Background(), staging.Owner{Path: "abandoned-transfer", SourceIdentity: "integration-source"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	abandonedRef := abandoned.Ref()
	if err := abandoned.Close(); err != nil {
		t.Fatal(err)
	}

	capacity, err := engine.guard.Capacity()
	if err != nil || capacity.AvailableBytes < 2 || capacity.AvailableInodes < 2 {
		t.Fatalf("read isolated volume reserve capacity: %+v err=%v", capacity, err)
	}
	reserve, err := staging.NewManager(engine.guard, engine.repository, engine.admission, staging.Policy{
		RecoveryBytes: capacity.AvailableBytes - 1, RecoveryInodes: capacity.AvailableInodes - 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reserve.Create(context.Background(), staging.Owner{Path: "reserve-probe", SourceIdentity: "integration-source"}, 2); !errors.Is(err, staging.ErrCapacity) {
		t.Fatalf("mounted-volume recovery reserve was not enforced: %v", err)
	}

	started := time.Now().Add(-9 * 24 * time.Hour).UnixNano()
	scan, err := engine.repository.StartScan(context.Background(), "abandoned", started)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.repository.PutScanObservation(context.Background(), state.ScanObservation{
		ScanID: scan.ID, Entry: state.Entry{Path: "abandoned/child", Kind: state.EntryFile, RemoteID: "provisional"},
	}); err != nil {
		t.Fatal(err)
	}
	testReclaimer, err := maintenance.New(engine.guard, engine.repository, engine.stager, engine.publisher, time.Now().Add(time.Minute).UnixNano())
	if err != nil {
		t.Fatal(err)
	}
	for page := 0; page < 8; page++ {
		done, err := testReclaimer.RunBatch(context.Background())
		if err != nil {
			t.Fatalf("run bounded reclamation page %d: %v", page, err)
		}
		if done {
			break
		}
		if page == 7 {
			t.Fatal("reclamation cursors did not complete a cycle")
		}
	}
	if _, err := os.Stat(filepath.Join(volumeRoot, filepath.FromSlash(orphanRef))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("aged unreferenced staging artifact remains: %v", err)
	}
	for _, ref := range []string{activeRef, unknownRef} {
		if _, err := os.Stat(filepath.Join(volumeRoot, filepath.FromSlash(ref))); err != nil {
			t.Fatalf("active or unknown staging data %q was not preserved: %v", ref, err)
		}
	}
	if _, err := os.Stat(filepath.Join(volumeRoot, filepath.FromSlash(abandonedRef))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("aged abandoned checkpoint artifact remains: %v", err)
	}
	if _, found, err := engine.repository.GetCheckpoint(context.Background(), "abandoned-transfer"); err != nil || found {
		t.Fatalf("abandoned checkpoint owner remains: found=%t err=%v", found, err)
	}
	if err := active.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := testReclaimer.RunBatch(context.Background()); err != nil {
		t.Fatalf("revisit closed active checkpoint on next cursor cycle: %v", err)
	}
	if _, err := os.Stat(filepath.Join(volumeRoot, filepath.FromSlash(activeRef))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("inactive aged checkpoint was not eventually reclaimed: %v", err)
	}
	if _, found, err := engine.repository.GetScan(context.Background(), scan.ID); err != nil || found {
		t.Fatalf("abandoned provisional scan remains: found=%t err=%v", found, err)
	}
	assertMirrorFile(t, filepath.Join(volumeRoot, "mirror/retained.txt"), "complete mirror content")
}

func createPrivateStagingFile(t *testing.T, engine *engine, ref string, contents []byte, modified time.Time) {
	t.Helper()
	file, err := engine.guard.OpenFile(ref, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	n, writeErr := file.Write(contents)
	if writeErr == nil && n != len(contents) {
		writeErr = errors.New("short write to staging integration fixture")
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if writeErr == nil {
		writeErr = file.Chtimes(modified, modified)
	}
	if err := errors.Join(writeErr, file.Close(), engine.guard.SyncDirectory("control/staging")); err != nil {
		t.Fatal(err)
	}
}

func setStagingTime(t *testing.T, engine *engine, ref string, modified time.Time) {
	t.Helper()
	file, err := engine.guard.OpenFile(ref, unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(file.Chtimes(modified, modified), file.Close()); err != nil {
		t.Fatal(err)
	}
}
