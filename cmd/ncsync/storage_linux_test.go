//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/maintenance"
	"ncsync/internal/publisher"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestDirectoryLockProbeHelper(t *testing.T) {
	root := os.Getenv("NCSYNC_DIRECTORY_LOCK_PROBE_ROOT")
	if root == "" {
		t.Skip("subprocess helper")
	}
	if err := volume.RunDirectoryLockProbeHelper(root); err != nil {
		t.Fatal(err)
	}
}

func storageFixture(t *testing.T) (config.Generation, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "allocation")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source": map[string]string{
			"url": "https://cloud.example.test", "account": "fixture",
			"secret_file": filepath.Join(root, "secret"),
		},
		"storage": map[string]string{"root": root},
	})
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
	generation, err := config.LoadGeneration(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := volume.Enroll(generation); err != nil {
		t.Fatal(err)
	}
	return generation, root
}

func TestStoragePublicationAndRestart(t *testing.T) {
	ctx := context.Background()
	generation, root := storageFixture(t)
	descriptor, err := os.ReadFile(filepath.Join(root, "control/mirror.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(descriptor, []byte(`"mode"`)) {
		t.Fatal("enrollment still stores a storage mode")
	}
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	})
	if other, err := volume.Open(generation); !errors.Is(err, volume.ErrLocked) {
		if other != nil {
			_ = other.Close()
		}
		t.Fatalf("second writer: %v", err)
	}
	repository, err := state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	})
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := staging.NewManager(guard, repository, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("verified bytes survive storage restart")
	digest := sha256.Sum256(payload)
	entry := state.Entry{Path: "file.txt", Kind: state.EntryFile, RemoteID: "remote-file",
		Validator: `"version-1"`, RemoteSize: int64(len(payload)), RemoteSizeKnown: true, Owned: true, Digest: digest[:]}
	scan, err := repository.StartScan(ctx, "", time.Now().UnixNano())
	if err != nil {
		t.Fatal(err)
	}
	defer repository.ReleaseScan(scan)
	if err := repository.PutScanObservations(ctx, []state.ScanObservation{
		{ScanID: scan.ID, Entry: state.Entry{Kind: state.EntryDirectory}},
		{ScanID: scan.ID, Entry: entry},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repository.CommitDirectoryScan(ctx, scan.ID, time.Now().UnixNano(), time.Now().UnixNano()); err != nil {
		t.Fatal(err)
	}
	if stored, found, err := repository.GetScan(ctx, scan.ID); err != nil || !found || !stored.Completed {
		t.Fatalf("completed scan: %+v found=%v err=%v", stored, found, err)
	}
	artifact, err := manager.Create(ctx, staging.Owner{
		Path: entry.Path, SourceIdentity: "fixture-source", Validator: entry.Validator,
	}, entry.RemoteSize)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := artifact.Write(ctx, payload); err != nil {
		t.Fatal(err)
	}
	if err := artifact.SyncCheckpoint(ctx, digest[:]); err != nil {
		t.Fatal(err)
	}
	ref := artifact.Ref()
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	guard, err = volume.Open(generation)
	if err != nil {
		t.Fatal(err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, found, err := repository.GetCheckpoint(ctx, entry.Path)
	if err != nil || !found || checkpoint.ArtifactRef != ref ||
		checkpoint.Offset != entry.RemoteSize || !bytes.Equal(checkpoint.Digest, digest[:]) {
		t.Fatalf("checkpoint lost across restart: %+v found=%v err=%v", checkpoint, found, err)
	}
	manager, err = staging.NewManager(guard, repository, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatal(err)
	}
	owner := staging.Owner{Path: entry.Path, SourceIdentity: "fixture-source", Validator: entry.Validator}
	wrongOwner := owner
	wrongOwner.SourceIdentity = "different-source"
	if artifact, err := manager.ResumeOwned(ctx, wrongOwner, entry.RemoteSize); !errors.Is(err, staging.ErrArtifact) {
		if artifact != nil {
			_ = artifact.Close()
		}
		t.Fatalf("checkpoint accepted another source: %v", err)
	}
	resumed, err := manager.ResumeOwned(ctx, owner, entry.RemoteSize)
	if err != nil {
		t.Fatal(err)
	}
	prefix := make([]byte, len(payload))
	if n, err := resumed.Read(prefix); err != nil || n != len(payload) || !bytes.Equal(prefix, payload) {
		t.Fatalf("resumed checkpoint: %q, n=%d, err=%v", prefix, n, err)
	}
	if err := resumed.Close(); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(root, ref)
	tampered := append([]byte(nil), payload...)
	tampered[0] ^= 0xff
	if err := os.WriteFile(artifactPath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if artifact, err := manager.ResumeOwned(ctx, owner, entry.RemoteSize); !errors.Is(err, staging.ErrArtifact) {
		if artifact != nil {
			_ = artifact.Close()
		}
		t.Fatalf("tampered checkpoint accepted: %v", err)
	}
	if err := os.WriteFile(artifactPath, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	publish, err := publisher.New(guard, repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := publish.Replay(ctx); err != nil {
		t.Fatal(err)
	}
	if err := publish.PublishFile(ctx, entry, ref); err != nil {
		t.Fatal(err)
	}
	if err := repository.ResolveWork(ctx, entry.Path, state.WorkContent); err != nil {
		t.Fatal(err)
	}
	for _, changed := range []bool{false, true} {
		observation := entry
		if changed {
			observation.Validator = `"version-2"`
		}
		scan, err := repository.StartScan(ctx, "", time.Now().UnixNano())
		if err != nil {
			t.Fatal(err)
		}
		defer repository.ReleaseScan(scan)
		if err := repository.PutScanObservations(ctx, []state.ScanObservation{
			{ScanID: scan.ID, Entry: state.Entry{Kind: state.EntryDirectory}},
			{ScanID: scan.ID, Entry: observation},
		}); err != nil {
			t.Fatal(err)
		}
		if err := repository.CommitDirectoryScan(ctx, scan.ID, time.Now().UnixNano(), time.Now().UnixNano()); err != nil {
			t.Fatal(err)
		}
		work, found, err := repository.GetWork(ctx, entry.Path)
		if err != nil || found != changed || found && work.State != state.WorkContent {
			t.Fatalf("changed=%v: work=%+v found=%v err=%v", changed, work, found, err)
		}
	}
	if _, err := repository.Compact(ctx, 32); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	guard, err = volume.Open(generation)
	if err != nil {
		t.Fatal(err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	publish, err = publisher.New(guard, repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := publish.Replay(ctx); err != nil {
		t.Fatal(err)
	}
	stored, found, err := repository.GetEntry(ctx, entry.Path)
	if err != nil || !found || !stored.Owned || !bytes.Equal(stored.Digest, digest[:]) {
		t.Fatalf("ownership after restart: found=%v entry=%+v err=%v", found, stored, err)
	}
	actual, err := os.ReadFile(filepath.Join(root, "mirror", entry.Path))
	if err != nil || !bytes.Equal(actual, payload) {
		t.Fatalf("published bytes: %q, %v", actual, err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	beforeInspection, err := os.ReadFile(filepath.Join(root, "control/index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := readRuntimeStatus(ctx, generation)
	// The guard is still held: offline status must not bypass writer exclusion.
	if err == nil {
		t.Fatalf("offline status bypassed writer lock: %+v", snapshot)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	snapshot, err = readRuntimeStatus(ctx, generation)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains([]byte(snapshot.Message), []byte("storage_mode")) ||
		bytes.Contains([]byte(snapshot.Message), []byte("storage_assurance")) {
		t.Fatal("status still reports storage-mode selection")
	}
	afterInspection, err := os.ReadFile(filepath.Join(root, "control/index.sqlite"))
	if err != nil || !bytes.Equal(beforeInspection, afterInspection) {
		t.Fatal("offline status modified the index")
	}
}

func TestStorageRejectsLostStateAndRootReplacement(t *testing.T) {
	generation, root := storageFixture(t)
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	}()
	repository, err := state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(root, "control/index.sqlite")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(index, index+".evidence"); err != nil {
		t.Fatal(err)
	}
	if _, err := state.OpenRepository(guard, 0, state.Options{}); err == nil {
		t.Fatal("missing state was initialized")
	}
	if _, err := state.CreateRepository(guard, 0, state.Options{}); err == nil {
		t.Fatal("existing state evidence was ignored")
	}
	if err := os.WriteFile(index, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := state.OpenRepository(guard, 0, state.Options{}); err == nil {
		t.Fatal("empty state was initialized")
	}
	after, err := os.ReadFile(index + ".evidence")
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("state evidence changed")
	}
	if err := os.Rename(root, root+".disconnected"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := guard.Revalidate(); !errors.Is(err, volume.ErrIdentity) {
		t.Fatalf("replaced root accepted: %v", err)
	}
	if err := guard.Mkdir("mirror/unsafe", 0o755); !errors.Is(err, volume.ErrIdentity) {
		t.Fatalf("revoked guard admitted a mutation: %v", err)
	}
}

func TestStorageCapacityFailurePreservesWorkAndMirror(t *testing.T) {
	ctx := context.Background()
	generation, root := storageFixture(t)
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	}()
	repository, err := state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	path := filepath.Join(root, "mirror/file.txt")
	if err := os.WriteFile(path, []byte("existing content"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := state.Work{Path: "file.txt", Kind: int(state.EntryFile), State: state.WorkContent}
	if err := repository.PutWork(ctx, work); err != nil {
		t.Fatal(err)
	}
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	admission := resource.NewAdmission(plan)
	manager, err := staging.NewManager(guard, repository, admission, staging.Policy{RecoveryBytes: math.MaxInt64, RecoveryInodes: 16})
	if err != nil {
		t.Fatal(err)
	}
	owner := staging.Owner{Path: work.Path, SourceIdentity: "fixture-source", Validator: `"v1"`}
	if artifact, err := manager.Create(ctx, owner, 10); !errors.Is(err, staging.ErrCapacity) {
		if artifact != nil {
			_ = artifact.Close()
		}
		t.Fatalf("capacity admission = %v", err)
	}
	if actual, err := os.ReadFile(path); err != nil || string(actual) != "existing content" {
		t.Fatalf("mirror changed after capacity failure: %q, %v", actual, err)
	}
	if _, found, err := repository.GetWork(ctx, work.Path); err != nil || !found {
		t.Fatalf("work lost after capacity failure: found=%v err=%v", found, err)
	}
	manager, err = staging.NewManager(guard, repository, admission, staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatal(err)
	}
	artifact, err := manager.Create(ctx, owner, 10)
	if err != nil {
		t.Fatalf("staging did not recover when headroom returned: %v", err)
	}
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStorageLiveStatus(t *testing.T) {
	generation, _ := storageFixture(t)
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	}()
	status := &runtimeStatusStore{snapshot: statusSnapshot{Readiness: "ready", Progress: "idle"}}
	stop, err := startStatusEndpoint(guard, status)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	}()
	snapshot, err := queryStatusEndpoint(context.Background(), generation)
	if err != nil || snapshot.Readiness != "ready" || snapshot.Progress != "idle" {
		t.Fatalf("live status: %+v err=%v", snapshot, err)
	}
}

func TestStorageReclaimsReleasedLiveScanAfterWrapAndResume(t *testing.T) {
	ctx := context.Background()
	generation, root := storageFixture(t)
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatal(err)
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
	repository, err = state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := staging.NewManager(guard, repository, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatal(err)
	}
	published, err := publisher.New(guard, repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := published.Replay(ctx); err != nil {
		t.Fatal(err)
	}

	oldStarted := time.Now().Add(-abandonedScanAge - time.Hour).UnixNano()
	live, err := repository.StartScan(ctx, "live", oldStarted)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutScanObservations(ctx, []state.ScanObservation{
		{ScanID: live.ID, Entry: state.Entry{Path: "live-a", Kind: state.EntryFile, RemoteID: "live-a"}},
		{ScanID: live.ID, Entry: state.Entry{Path: "live-b", Kind: state.EntryFile, RemoteID: "live-b"}},
	}); err != nil {
		t.Fatal(err)
	}

	partial, err := repository.StartScan(ctx, "partial", oldStarted)
	if err != nil {
		t.Fatal(err)
	}
	partialObservations := make([]state.ScanObservation, 66)
	for i := range partialObservations {
		path := fmt.Sprintf("partial-%03d", i)
		partialObservations[i] = state.ScanObservation{ScanID: partial.ID,
			Entry: state.Entry{Path: path, Kind: state.EntryFile, RemoteID: path}}
	}
	for start := 0; start < len(partialObservations); start += 64 {
		end := start + 64
		if end > len(partialObservations) {
			end = len(partialObservations)
		}
		if err := repository.PutScanObservations(ctx, partialObservations[start:end]); err != nil {
			t.Fatal(err)
		}
	}
	repository.ReleaseScan(partial)

	completed, err := repository.StartScan(ctx, "", oldStarted)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutScanObservations(ctx, []state.ScanObservation{
		{ScanID: completed.ID, Entry: state.Entry{Kind: state.EntryDirectory}},
		{ScanID: completed.ID, Entry: state.Entry{Path: "completed.txt", Kind: state.EntryFile, RemoteID: "completed-evidence"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repository.CommitDirectoryScan(ctx, completed.ID, time.Now().UnixNano(), time.Now().UnixNano()); err != nil {
		t.Fatal(err)
	}
	repository.ReleaseScan(completed)

	// Start from a persisted v1 cursor inside the active scan. Reclaimer must
	// skip its durable ID without touching its provisional observations.
	v1Progress := fmt.Sprintf(
		"{\"version\":1,\"scans\":{\"AfterID\":0,\"ScanID\":%d,\"AfterPath\":\"live-a\",\"PathValid\":true},\"staging_offset\":0,\"checkpoints\":{\"AfterPath\":\"\",\"Valid\":false},\"retired\":{\"CreatedUnixNS\":0,\"ID\":\"\",\"Valid\":false}}\n",
		live.ID)
	if err := os.WriteFile(filepath.Join(root, "control/reclaim-progress.json"), []byte(v1Progress), 0o600); err != nil {
		t.Fatal(err)
	}
	reclaimer, err := maintenance.New(guard, repository, manager, published, abandonedScanAge)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := reclaimer.RunBatch(ctx); err != nil || done {
		t.Fatalf("skip active scan batch = (%v, %v), want (false, nil)", done, err)
	}
	cursor := readLinuxReclaimScanCursor(t, root)
	if cursor.AfterID != live.ID || cursor.ScanID != 0 {
		t.Fatalf("active scan cursor = %+v, want exclusive ID %d", cursor, live.ID)
	}
	if got := linuxScanObservationCount(t, root, live.ID); got != 2 {
		t.Fatalf("active scan observations after reclaimer skip = %d, want 2", got)
	}

	repository.ReleaseScan(live)
	if done, err := reclaimer.RunBatch(ctx); err != nil || done {
		t.Fatalf("begin partial scan reclaim = (%v, %v), want (false, nil)", done, err)
	}
	cursor = readLinuxReclaimScanCursor(t, root)
	if cursor.ScanID != partial.ID || !cursor.PathValid || cursor.AfterPath != "partial-063" {
		t.Fatalf("partial scan cursor = %+v, want scan %d after partial-063", cursor, partial.ID)
	}
	if got := linuxScanObservationCount(t, root, partial.ID); got != 2 {
		t.Fatalf("partial scan observations before reopen = %d, want 2", got)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	repository = nil
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	guard = nil

	guard, err = volume.Open(generation)
	if err != nil {
		t.Fatal(err)
	}
	repository, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	manager, err = staging.NewManager(guard, repository, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatal(err)
	}
	published, err = publisher.New(guard, repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := published.Replay(ctx); err != nil {
		t.Fatal(err)
	}
	reclaimer, err = maintenance.New(guard, repository, manager, published, abandonedScanAge)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := reclaimer.RunBatch(ctx); err != nil || done {
		t.Fatalf("resume partial scan after reopen = (%v, %v), want (false, nil)", done, err)
	}
	if got := linuxScanObservationCount(t, root, partial.ID); got != 0 {
		t.Fatalf("partial scan observations after resume = %d, want 0", got)
	}
	if _, found, err := repository.GetScan(ctx, partial.ID); err != nil || found {
		t.Fatalf("partially reclaimed scan record remains: found=%v err=%v", found, err)
	}
	if done, err := reclaimer.RunBatch(ctx); err != nil || !done {
		t.Fatalf("finish cursor pass after reopen = (%v, %v), want (true, nil)", done, err)
	}
	if cursor := readLinuxReclaimScanCursor(t, root); cursor != (state.ScanReclaimCursor{}) {
		t.Fatalf("completed pass cursor = %+v, want empty cursor", cursor)
	}

	// The next pass wraps to the beginning. The formerly live scan is now
	// abandoned and must be removed; completed scan evidence remains protected.
	if done, err := reclaimer.RunBatch(ctx); err != nil || done {
		t.Fatalf("wrapped reclaim of released scan = (%v, %v), want (false, nil)", done, err)
	}
	if got := linuxScanObservationCount(t, root, live.ID); got != 0 {
		t.Fatalf("released live scan observations after wrap = %d, want 0", got)
	}
	if _, found, err := repository.GetScan(ctx, live.ID); err != nil || found {
		t.Fatalf("released live scan record after wrap: found=%v err=%v", found, err)
	}
	stored, found, err := repository.GetScan(ctx, completed.ID)
	if err != nil || !found || !stored.Completed {
		t.Fatalf("completed scan evidence after reclamation: %+v found=%v err=%v", stored, found, err)
	}
	entry, found, err := repository.GetEntry(ctx, "completed.txt")
	if err != nil || !found || entry.RemoteID != "completed-evidence" {
		t.Fatalf("completed entry evidence after reclamation: %+v found=%v err=%v", entry, found, err)
	}
	if got := linuxScanObservationCount(t, root, completed.ID); got != 2 {
		t.Fatalf("completed scan observations after reclamation = %d, want 2", got)
	}
}

func TestStorageReclaimsReleasedAgedCheckpointsAndOrphans(t *testing.T) {
	ctx := context.Background()
	generation, root := storageFixture(t)
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	}()
	repository, err := state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := staging.NewManager(guard, repository, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatal(err)
	}

	checkpointArtifact, err := manager.Create(ctx, staging.Owner{
		Path: "checkpoint.bin", SourceIdentity: "fixture-source", Validator: `"checkpoint-v1"`,
	}, 8)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := checkpointArtifact.Write(ctx, []byte("checkpoint")); err != nil {
		t.Fatal(err)
	}
	if err := checkpointArtifact.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatal(err)
	}
	checkpointRef := checkpointArtifact.Ref()

	orphanArtifact, err := manager.Create(ctx, staging.Owner{
		Path: "orphan.bin", SourceIdentity: "fixture-source", Validator: `"orphan-v1"`,
	}, 6)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orphanArtifact.Write(ctx, []byte("orphan")); err != nil {
		t.Fatal(err)
	}
	if err := orphanArtifact.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatal(err)
	}
	orphanRef := orphanArtifact.Ref()
	if err := repository.DeleteCheckpoint(ctx, "orphan.bin", orphanRef); err != nil {
		t.Fatal(err)
	}

	old := time.Now().Add(-abandonedScanAge - time.Hour)
	for _, ref := range []string{checkpointRef, orphanRef} {
		if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(ref)), old, old); err != nil {
			t.Fatal(err)
		}
	}
	ageLinuxCheckpoint(t, root, "checkpoint.bin", old.UnixNano())
	unknown := filepath.Join(root, "control/staging/unknown.tmp")
	if err := os.WriteFile(unknown, []byte("preserve unknown"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(unknown, old, old); err != nil {
		t.Fatal(err)
	}

	published, err := publisher.New(guard, repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := published.Replay(ctx); err != nil {
		t.Fatal(err)
	}
	reclaimer, err := maintenance.New(guard, repository, manager, published, abandonedScanAge)
	if err != nil {
		t.Fatal(err)
	}

	// Both canonical artifacts are old enough, but open manager handles keep
	// checkpoint ownership and orphan bytes protected until release.
	if _, err := reclaimer.RunBatch(ctx); err != nil {
		t.Fatalf("reclaim while artifacts are held: %v", err)
	}
	if checkpoint, found, err := repository.GetCheckpoint(ctx, "checkpoint.bin"); err != nil || !found || checkpoint.ArtifactRef != checkpointRef {
		t.Fatalf("held checkpoint ownership: %+v found=%v err=%v", checkpoint, found, err)
	}
	for _, ref := range []string{checkpointRef, orphanRef} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(ref))); err != nil {
			t.Errorf("held artifact %q was removed: %v", ref, err)
		}
	}

	if err := checkpointArtifact.Close(); err != nil {
		t.Fatal(err)
	}
	if err := orphanArtifact.Close(); err != nil {
		t.Fatal(err)
	}
	// The orphan directory cursor may already be at the end of its current
	// pass. Continue through its wrap so the newly released artifact is revisited.
	for batch := 0; batch < 3; batch++ {
		if _, err := reclaimer.RunBatch(ctx); err != nil {
			t.Fatalf("reclaim after artifact release, batch %d: %v", batch+1, err)
		}
	}
	if _, found, err := repository.GetCheckpoint(ctx, "checkpoint.bin"); err != nil || found {
		t.Fatalf("released aged checkpoint remains: found=%v err=%v", found, err)
	}
	for _, ref := range []string{checkpointRef, orphanRef} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(ref))); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("released aged artifact %q still exists or stat failed unexpectedly: %v", ref, err)
		}
	}
	if data, err := os.ReadFile(unknown); err != nil || string(data) != "preserve unknown" {
		t.Fatalf("unknown staging file was not preserved: data=%q err=%v", data, err)
	}
}

func ageLinuxCheckpoint(t *testing.T, root, path string, progressNS int64) {
	t.Helper()
	indexURL := (&url.URL{Scheme: "file", Path: filepath.Join(root, "control/index.sqlite")}).String() + "?mode=rw"
	db, err := sql.Open("sqlite", indexURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	result, err := db.Exec(`UPDATE checkpoints SET last_progress_ns=? WHERE path=?`, progressNS, path)
	if err != nil {
		t.Fatal(err)
	}
	if affected, err := result.RowsAffected(); err != nil || affected != 1 {
		t.Fatalf("aging checkpoint rows affected = %d, err=%v; want 1", affected, err)
	}
}

func readLinuxReclaimScanCursor(t *testing.T, root string) state.ScanReclaimCursor {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "control/reclaim-progress.json"))
	if err != nil {
		t.Fatal(err)
	}
	var progress struct {
		Version int                     `json:"version"`
		Scans   state.ScanReclaimCursor `json:"scans"`
	}
	if err := json.Unmarshal(data, &progress); err != nil {
		t.Fatal(err)
	}
	if progress.Version != 1 {
		t.Fatalf("reclamation progress version = %d, want persisted v1", progress.Version)
	}
	return progress.Scans
}

func linuxScanObservationCount(t *testing.T, root string, scanID int64) int {
	t.Helper()
	name := (&url.URL{Scheme: "file", Path: filepath.Join(root, "control/index.sqlite")}).String() + "?mode=ro"
	db, err := sql.Open("sqlite", name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close read-only index database: %v", err)
		}
	}()
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM scan_observations WHERE scan_id=?`, scanID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
