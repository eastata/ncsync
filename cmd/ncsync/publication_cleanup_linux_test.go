//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/publisher"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

const (
	publicationCleanupChildEnv   = "NCSYNC_PUBLICATION_CLEANUP_CHILD"
	publicationCleanupConfigEnv  = "NCSYNC_PUBLICATION_CLEANUP_CONFIG"
	publicationCleanupPathEnv    = "NCSYNC_PUBLICATION_CLEANUP_PATH"
	publicationCleanupRefEnv     = "NCSYNC_PUBLICATION_CLEANUP_REF"
	publicationCleanupMarkerEnv  = "NCSYNC_PUBLICATION_CLEANUP_MARKER"
	publicationCleanupExitCode   = 73
	publicationCleanupTargetPath = "cleanup-target.bin"
)

var publicationCleanupTargetBytes = []byte("durable staged bytes after checkpoint release")

func TestPublicationCleanupInterruption(t *testing.T) {
	if os.Getenv(publicationCleanupChildEnv) == "1" {
		runPublicationCleanupChild(t)
		return
	}

	ctx := context.Background()
	configPath, generation, root := publicationCleanupStorageFixture(t)
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatalf("open fixture volume: %v", err)
	}
	repo, err := state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		closeErr := guard.Close()
		t.Fatalf("create fixture repository: %v (close guard: %v)", err, closeErr)
	}
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatalf("derive staging resources: %v", errors.Join(err, repo.Close(), guard.Close()))
	}
	stager, err := staging.NewManager(guard, repo, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatalf("create staging manager: %v", errors.Join(err, repo.Close(), guard.Close()))
	}

	publishedBytes := []byte("owned published mirror control")
	publishedDigest := sha256.Sum256(publishedBytes)
	publishedEntry := state.Entry{
		Path: "published-control.txt", Kind: state.EntryFile, RemoteID: "cleanup-control",
		Validator: `"cleanup-v1"`, RemoteSize: int64(len(publishedBytes)),
		RemoteSizeKnown: true, ModifiedUnixNano: 1700000001,
		ObservedUnixNano: 1700000002, Owned: true, Digest: publishedDigest[:],
	}
	publishedRef := stagePublicationPayload(t, &publicationOwnershipFixture{
		generation: generation, root: root, guard: guard, repo: repo, stager: stager,
	}, publishedEntry, publishedBytes)
	pub, err := publisher.New(guard, repo)
	if err != nil {
		t.Fatalf("create fixture publisher: %v", errors.Join(err, repo.Close(), guard.Close()))
	}
	if err := pub.Replay(ctx); err != nil {
		t.Fatalf("replay fixture publisher: %v", errors.Join(err, repo.Close(), guard.Close()))
	}
	if err := pub.PublishFile(ctx, publishedEntry, publishedRef); err != nil {
		t.Fatalf("publish mirror control: %v", errors.Join(err, repo.Close(), guard.Close()))
	}
	unknownPath := "mirror/unknown-control.bin"
	unknownBytes := []byte("unknown mirror bytes remain untouched")
	writeGuardedFile(t, guard, unknownPath, unknownBytes)

	targetDigest := sha256.Sum256(publicationCleanupTargetBytes)
	targetArtifact, err := stager.Create(ctx, staging.Owner{
		Path: publicationCleanupTargetPath, SourceIdentity: "cleanup-source",
		Validator: `"cleanup-target-v1"`,
	}, int64(len(publicationCleanupTargetBytes)))
	if err != nil {
		t.Fatalf("create target checkpoint: %v", errors.Join(err, repo.Close(), guard.Close()))
	}
	if n, writeErr := targetArtifact.Write(ctx, publicationCleanupTargetBytes); writeErr != nil ||
		n != len(publicationCleanupTargetBytes) {
		closeErr := targetArtifact.Close()
		t.Fatalf("write target checkpoint: n=%d err=%v close=%v", n, writeErr, closeErr)
	}
	if err := targetArtifact.SyncCheckpoint(ctx, targetDigest[:]); err != nil {
		closeErr := targetArtifact.Close()
		t.Fatalf("sync target checkpoint: %v (close: %v)", err, closeErr)
	}
	targetRef := targetArtifact.Ref()
	if err := targetArtifact.Close(); err != nil {
		t.Fatalf("close target checkpoint artifact: %v", err)
	}
	agePublicationCleanupArtifact(t, guard, targetRef)

	markerDir := t.TempDir()
	markerPath := filepath.Join(markerDir, "checkpoint-released")
	if err := errors.Join(repo.Close(), guard.Close()); err != nil {
		t.Fatalf("close parent storage before child: %v", err)
	}

	childCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(childCtx, os.Args[0],
		"-test.run=^TestPublicationCleanupInterruption$", "-test.count=1")
	cmd.Env = append(os.Environ(),
		publicationCleanupChildEnv+"=1",
		publicationCleanupConfigEnv+"="+configPath,
		publicationCleanupPathEnv+"="+publicationCleanupTargetPath,
		publicationCleanupRefEnv+"="+targetRef,
		publicationCleanupMarkerEnv+"="+markerPath)
	output, childErr := cmd.CombinedOutput()
	if childCtx.Err() != nil {
		t.Fatalf("cleanup child timed out: %v; output=%s", childCtx.Err(), output)
	}
	var exitErr *exec.ExitError
	if !errors.As(childErr, &exitErr) || exitErr.ExitCode() != publicationCleanupExitCode {
		t.Fatalf("cleanup child error=%v; want dedicated exit %d; output=%s",
			childErr, publicationCleanupExitCode, output)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil {
		t.Fatalf("read synced child boundary marker: %v; child output=%s", err, output)
	}
	if string(marker) != "checkpoint-released-before-unlink\n" {
		t.Fatalf("child boundary marker = %q", marker)
	}

	guard, err = volume.Open(generation)
	if err != nil {
		t.Fatalf("reopen fixture volume after child exit: %v", err)
	}
	repo, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		closeErr := guard.Close()
		t.Fatalf("reopen fixture repository: %v (close guard: %v)", err, closeErr)
	}
	defer func() {
		if repo != nil {
			if err := repo.Close(); err != nil {
				t.Errorf("close reopened fixture repository: %v", err)
			}
		}
		if guard != nil {
			if err := guard.Close(); err != nil {
				t.Errorf("close reopened fixture volume: %v", err)
			}
		}
	}()

	if checkpoint, found, err := repo.GetCheckpoint(ctx, publicationCleanupTargetPath); err != nil || found {
		t.Fatalf("checkpoint after child boundary: %+v found=%v err=%v; want absent", checkpoint, found, err)
	}
	if got := readGuardedFile(t, guard, targetRef); !bytes.Equal(got, publicationCleanupTargetBytes) {
		t.Fatalf("released checkpoint stage bytes changed before reclaim: got=%q want=%q",
			got, publicationCleanupTargetBytes)
	}
	if got := readGuardedFile(t, guard, "mirror/"+publishedEntry.Path); !bytes.Equal(got, publishedBytes) {
		t.Fatalf("published control bytes changed: got=%q want=%q", got, publishedBytes)
	}
	if got := readGuardedFile(t, guard, unknownPath); !bytes.Equal(got, unknownBytes) {
		t.Fatalf("unknown mirror bytes changed: got=%q want=%q", got, unknownBytes)
	}

	stager, err = staging.NewManager(guard, repo, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatalf("reopen staging manager: %v", err)
	}
	stageFile, err := guard.OpenFile(targetRef, os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("open released stage for reclaim cutoff: %v", err)
	}
	stageInfo, statErr := stageFile.Stat()
	closeErr := stageFile.Close()
	if statErr != nil || closeErr != nil {
		t.Fatalf("inspect released stage before reclaim: stat=%v close=%v", statErr, closeErr)
	}
	cutoff := stageInfo.ModTime().Add(time.Second)
	if !stageInfo.ModTime().Before(cutoff) {
		t.Fatalf("reclaim cutoff %v does not follow inode mtime %v", cutoff, stageInfo.ModTime())
	}

	var cursor int64
	var removedBytes, removedInodes int64
	done := false
	for page := 0; page < 4; page++ {
		next, pageDone, bytesRemoved, inodesRemoved, err := stager.ReclaimOrphans(
			ctx, cursor, cutoff, 256, 1<<20, 16)
		if err != nil {
			t.Fatalf("reclaim released orphan page %d: %v", page+1, err)
		}
		removedBytes += bytesRemoved
		removedInodes += inodesRemoved
		if pageDone {
			done = true
			break
		}
		cursor = next
	}
	if !done {
		t.Fatal("bounded orphan reclamation did not finish within four pages")
	}
	if removedBytes != int64(len(publicationCleanupTargetBytes)) || removedInodes != 1 {
		t.Fatalf("orphan reclamation removed bytes/inodes (%d,%d), want (%d,1)",
			removedBytes, removedInodes, len(publicationCleanupTargetBytes))
	}
	remaining, err := guard.OpenFile(targetRef, os.O_RDONLY, 0)
	if err == nil {
		closeErr := remaining.Close()
		t.Fatalf("released target orphan still exists after reclamation (close: %v)", closeErr)
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("open released target orphan after reclamation: %v", err)
	}
	if got := readGuardedFile(t, guard, "mirror/"+publishedEntry.Path); !bytes.Equal(got, publishedBytes) {
		t.Fatalf("published control bytes changed during reclaim: got=%q want=%q", got, publishedBytes)
	}
	if got := readGuardedFile(t, guard, unknownPath); !bytes.Equal(got, unknownBytes) {
		t.Fatalf("unknown mirror bytes changed during reclaim: got=%q want=%q", got, unknownBytes)
	}
}

func runPublicationCleanupChild(t *testing.T) {
	configPath := os.Getenv(publicationCleanupConfigEnv)
	targetPath := os.Getenv(publicationCleanupPathEnv)
	targetRef := os.Getenv(publicationCleanupRefEnv)
	markerPath := os.Getenv(publicationCleanupMarkerEnv)
	if configPath == "" || targetPath != publicationCleanupTargetPath || targetRef == "" || markerPath == "" {
		t.Fatalf("incomplete private child configuration")
	}
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatalf("load child storage config: %v", err)
	}
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatalf("open child volume: %v", err)
	}
	var repo *state.Repository
	defer func() {
		if repo != nil {
			if err := repo.Close(); err != nil {
				t.Errorf("close child repository after failure: %v", err)
			}
		}
		if guard != nil {
			if err := guard.Close(); err != nil {
				t.Errorf("close child volume after failure: %v", err)
			}
		}
	}()
	repo, err = state.OpenRepository(guard, 0, state.Options{})
	if err != nil {
		t.Fatalf("open child repository: %v", err)
	}
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	stager, err := staging.NewManager(guard, repo, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatal(err)
	}
	artifact, err := stager.OpenOwned(context.Background(), targetPath)
	if err != nil {
		t.Fatalf("open exact owned target checkpoint: %v", err)
	}
	if artifact.Ref() != targetRef {
		closeErr := artifact.Close()
		t.Fatalf("owned target ref=%q, want %q (close: %v)", artifact.Ref(), targetRef, closeErr)
	}
	got := make([]byte, len(publicationCleanupTargetBytes))
	n, readErr := artifact.Read(got)
	artifactCloseErr := artifact.Close()
	if readErr != nil || n != len(got) || !bytes.Equal(got, publicationCleanupTargetBytes) || artifactCloseErr != nil {
		t.Fatalf("read and checked-close target artifact: n=%d read=%v close=%v bytes=%q",
			n, readErr, artifactCloseErr, got)
	}
	if err := repo.DeleteCheckpoint(context.Background(), targetPath, targetRef); err != nil {
		t.Fatalf("durably release exact unprotected checkpoint: %v", err)
	}
	if checkpoint, found, err := repo.GetCheckpoint(context.Background(), targetPath); err != nil || found {
		t.Fatalf("verify released checkpoint: %+v found=%v err=%v", checkpoint, found, err)
	}
	stageFile, err := guard.OpenFile(targetRef, os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("open stage bytes after checkpoint release: %v", err)
	}
	stageBytes, readErr := io.ReadAll(stageFile)
	stageCloseErr := stageFile.Close()
	if readErr != nil || stageCloseErr != nil || !bytes.Equal(stageBytes, publicationCleanupTargetBytes) {
		t.Fatalf("verify stage remains after checkpoint release: read=%v close=%v bytes=%q",
			readErr, stageCloseErr, stageBytes)
	}

	marker, err := os.OpenFile(markerPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatalf("create checkpoint-release boundary marker: %v", err)
	}
	data := []byte("checkpoint-released-before-unlink\n")
	n, writeErr := marker.Write(data)
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	syncErr := marker.Sync()
	markerCloseErr := marker.Close()
	if err := errors.Join(writeErr, syncErr, markerCloseErr); err != nil {
		t.Fatalf("sync and close checkpoint-release boundary marker: %v", err)
	}
	dir, err := os.Open(filepath.Dir(markerPath))
	if err != nil {
		t.Fatalf("open marker directory for sync: %v", err)
	}
	dirSyncErr := dir.Sync()
	dirCloseErr := dir.Close()
	if err := errors.Join(dirSyncErr, dirCloseErr); err != nil {
		t.Fatalf("sync and close marker directory: %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("checked-close child repository before exit: %v", err)
	}
	repo = nil
	if err := guard.Close(); err != nil {
		t.Fatalf("checked-close child volume before exit: %v", err)
	}
	guard = nil
	os.Exit(publicationCleanupExitCode)
}

func publicationCleanupStorageFixture(t *testing.T) (string, config.Generation, string) {
	t.Helper()
	parent := t.TempDir()
	root := filepath.Join(parent, "allocation")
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
	configPath := filepath.Join(parent, "config.json")
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := volume.Enroll(generation); err != nil {
		t.Fatal(err)
	}
	return configPath, generation, root
}

func agePublicationCleanupArtifact(t *testing.T, guard *volume.Guard, ref string) {
	t.Helper()
	artifact, err := guard.OpenFile(ref, os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("open target artifact for backdating: %v", err)
	}
	old := time.Unix(1, 0)
	timeErr := artifact.Chtimes(old, old)
	closeErr := artifact.Close()
	if timeErr != nil || closeErr != nil {
		t.Fatalf("backdate closed target artifact: %v", errors.Join(timeErr, closeErr))
	}
}
