//go:build linux && integration

package publisher_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/audit"
	"ncsync/internal/config"
	"ncsync/internal/dav"
	"ncsync/internal/maintenance"
	"ncsync/internal/publisher"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

// This opt-in fixture exercises the complete dedicated-mode stage-3 path on a
// disposable Linux mount. Run it with NCSYNC_TEST_DEDICATED_ROOT pointing at an
// empty dedicated mount and a private /run/lock/ncsync directory.
func TestDedicatedStageThreePipelineIntegration(t *testing.T) {
	root := os.Getenv("NCSYNC_TEST_DEDICATED_ROOT")
	if root == "" {
		t.Skip("set NCSYNC_TEST_DEDICATED_ROOT to a disposable dedicated mount")
	}
	root = filepath.Clean(root)
	if root == "/" || !filepath.IsAbs(root) {
		t.Fatalf("dedicated fixture root must be a non-root absolute path: %q", root)
	}
	mountLine, err := mountInfoLineFor(root)
	if err != nil {
		t.Fatal(err)
	}
	mountIdentity, err := volume.MountIdentity(mountLine)
	if err != nil {
		t.Fatalf("derive fixture mount identity: %v", err)
	}
	generation := dedicatedPipelineGeneration(t, root, mountIdentity)
	if err := volume.Enroll(generation); err != nil {
		t.Fatalf("enroll disposable dedicated mount: %v", err)
	}
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatalf("open enrolled dedicated mount: %v", err)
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
		t.Fatalf("create dedicated repository: %v", err)
	}
	plan, err := resource.Derive(resource.Requested{}, resource.Host{
		CPUs: 1, HardMemoryBytes: 256 << 20, DescriptorLimit: 128,
	})
	if err != nil {
		t.Fatalf("derive disposable pipeline resource plan: %v", err)
	}
	admission := resource.NewAdmission(plan)
	manager, err := staging.NewManager(guard, repository, admission, staging.Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	if err != nil {
		t.Fatalf("create dedicated staging manager: %v", err)
	}
	published, err := publisher.New(guard, repository)
	if err != nil {
		t.Fatalf("create dedicated publisher: %v", err)
	}
	if err := published.Replay(ctx); err != nil {
		t.Fatalf("initial dedicated publisher replay: %v", err)
	}
	content := []byte("dedicated guarded publication")
	stageRef, err := makeDedicatedStage(ctx, manager, "pipeline.bin", content)
	if err != nil {
		t.Fatalf("stage dedicated content: %v", err)
	}
	digest := sha256.Sum256(content)
	entry := state.Entry{Path: "pipeline.bin", Kind: state.EntryFile, RemoteID: "remote-pipeline",
		Validator: "version-1", RemoteSize: int64(len(content)), RemoteSizeKnown: true, Owned: true, Digest: digest[:]}
	if err := published.PublishFile(ctx, entry, stageRef); err != nil {
		t.Fatalf("publish dedicated content: %v", err)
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
		t.Fatalf("reopen dedicated volume session: %v", err)
	}
	repository, err = state.OpenRepository(guard, 1, state.Options{})
	if err != nil {
		t.Fatalf("reopen dedicated repository: %v", err)
	}
	recoveredManager, err := staging.NewManager(guard, repository, admission, staging.Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	if err != nil {
		t.Fatalf("reopen dedicated staging manager: %v", err)
	}
	recoveredPublisher, err := publisher.New(guard, repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := recoveredPublisher.Replay(ctx); err != nil {
		t.Fatalf("dedicated replay after session restart: %v", err)
	}
	if err := verifyDedicatedFile(ctx, guard, repository, content); err != nil {
		t.Fatalf("verify dedicated replay: %v", err)
	}

	// Corrupt equal-length local bytes so the independent local digest audit must
	// queue the ordinary repair marker through the same guarded repository.
	file, err := guard.OpenFile("mirror/pipeline.bin", unix.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	damaged := bytes.Repeat([]byte{'x'}, len(content))
	n, writeErr := file.Write(damaged)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		t.Fatal(err)
	}
	if n != len(damaged) {
		t.Fatalf("corrupt fixture wrote %d of %d bytes", n, len(damaged))
	}
	auditor, err := audit.New(repository, audit.GuardedLocalFiles{Guard: guard}, unusedDedicatedAuditRemote{},
		audit.Options{Admission: admission, BatchSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	result, err := auditor.RunBatch(ctx, state.AuditLocal)
	if err != nil {
		t.Fatalf("run dedicated local audit: %v", err)
	}
	if result.Examined != 1 || result.Missed != 1 || result.RepairsQueued != 1 {
		t.Fatalf("dedicated local audit result = %+v", result)
	}
	queued, err := repository.HasAuditRepair(ctx, "pipeline.bin")
	if err != nil || !queued {
		t.Fatalf("dedicated repair evidence = %v, %v", queued, err)
	}

	// Make one exact, unreferenced staging artifact old and prove bounded
	// maintenance reclaims it without unguarded mirror access.
	orphanRef, err := makeDedicatedStage(ctx, recoveredManager, "orphan.bin", []byte("stale"))
	if err != nil {
		t.Fatalf("create cleanup fixture: %v", err)
	}
	orphanFile, err := guard.OpenFile(orphanRef, unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	timeErr := orphanFile.Chtimes(oldTime, oldTime)
	closeErr = orphanFile.Close()
	if err := errors.Join(timeErr, closeErr); err != nil {
		t.Fatalf("age cleanup fixture: %v", err)
	}
	if err := repository.DeleteCheckpoint(ctx, "orphan.bin", orphanRef); err != nil {
		t.Fatalf("remove orphan checkpoint ownership: %v", err)
	}
	cutoff := time.Now().Add(-time.Hour).UnixNano()
	reclaimer, err := maintenance.New(guard, repository, recoveredManager, recoveredPublisher, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	done := false
	for page := 0; page < 8 && !done; page++ {
		done, err = reclaimer.RunBatch(ctx)
		if err != nil {
			t.Fatalf("dedicated bounded cleanup page %d: %v", page, err)
		}
	}
	if !done {
		t.Fatal("dedicated bounded cleanup did not finish within fixture pages")
	}
	if _, err := guard.OpenFile(orphanRef, unix.O_RDONLY, 0); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("aged unreferenced staging artifact open error = %v, want not-exist", err)
	}
}

func mountInfoLineFor(root string) (string, error) {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 4 && fields[4] == root {
			return line, nil
		}
	}
	return "", errors.New("configured dedicated fixture root is not an exact mount point")
}

func dedicatedPipelineGeneration(t *testing.T, root, mountIdentity string) config.Generation {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ncsync.json")
	data, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source": map[string]any{"url": "https://cloud.example.test", "account": "dedicated-pipeline",
			"root": "Documents", "secret_file": "/run/secrets/nc"},
		"storage": map[string]any{"mode": "dedicated", "root": root, "mount_identity": mountIdentity},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	generation, err := config.LoadGeneration(path)
	if err != nil {
		t.Fatal(err)
	}
	return generation
}

func makeDedicatedStage(ctx context.Context, manager *staging.Manager, path string, content []byte) (string, error) {
	artifact, err := manager.Create(ctx, staging.Owner{Path: path, SourceIdentity: "dedicated-source", Validator: "version-1"}, int64(len(content)))
	if err != nil {
		return "", err
	}
	n, writeErr := artifact.Write(ctx, content)
	digest := sha256.Sum256(content)
	syncErr := artifact.SyncCheckpoint(ctx, digest[:])
	closeErr := artifact.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return "", err
	}
	if n != len(content) {
		return "", io.ErrShortWrite
	}
	return artifact.Ref(), nil
}

func verifyDedicatedFile(ctx context.Context, guard *volume.Guard, repository *state.Repository, want []byte) error {
	file, err := guard.OpenFile("mirror/pipeline.bin", unix.O_RDONLY, 0)
	if err != nil {
		return err
	}
	got, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return errors.New("reopened dedicated file bytes differ from published content")
	}
	entry, found, err := repository.GetEntry(ctx, "pipeline.bin")
	if err != nil {
		return err
	}
	if !found || !entry.Owned || entry.Kind != state.EntryFile {
		return errors.New("reopened dedicated file is not owned in repository state")
	}
	return nil
}

type unusedDedicatedAuditRemote struct{}

func (unusedDedicatedAuditRemote) OpenAudit(context.Context, string) (*dav.AuditResponse, error) {
	return nil, errors.New("remote audit must not run during local audit")
}
