//go:build linux && integration

package audit

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
	"ncsync/internal/config"
	"ncsync/internal/dav"
	"ncsync/internal/resource"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestDirectoryLocalAuditUsesGuardAndQueuesRepairIntegration(t *testing.T) {
	root := filepath.Join(t.TempDir(), "allocated")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	generation := directoryAuditGeneration(t, root)
	if err := volume.EnrollDirectoryForRepositoryTest(generation); err != nil {
		t.Fatalf("enroll disposable directory root: %v", err)
	}
	guard, err := volume.OpenDirectorySessionForRepositoryTest(generation)
	if err != nil {
		t.Fatalf("open enrolled directory session: %v", err)
	}
	defer func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	}()
	ctx := context.Background()
	repository, err := state.CreateRepository(guard, 1, state.Options{})
	if err != nil {
		t.Fatalf("create directory repository: %v", err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()

	good := []byte("expected complete bytes")
	damaged := []byte("unexpected complete bytes")
	digest := sha256.Sum256(good)
	if err := repository.PutEntry(ctx, state.Entry{Path: "owned.bin", Kind: state.EntryFile,
		RemoteID: "remote-owned", Validator: "version-1", RemoteSize: int64(len(good)),
		RemoteSizeKnown: true, Owned: true, Digest: digest[:]}); err != nil {
		t.Fatalf("record owned audit target: %v", err)
	}
	opened, err := guard.OpenFile("mirror/owned.bin", unix.O_CREAT|unix.O_EXCL|unix.O_RDWR, 0o644)
	if err != nil {
		t.Fatalf("create damaged mirror file through guard: %v", err)
	}
	_, writeErr := opened.Write(damaged)
	syncErr := opened.Sync()
	closeErr := opened.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		t.Fatal(err)
	}
	if err := guard.SyncDirectory("mirror"); err != nil {
		t.Fatal(err)
	}

	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1, HardMemoryBytes: 256 << 20, DescriptorLimit: 128})
	if err != nil {
		t.Fatal(err)
	}
	auditor, err := New(repository, GuardedLocalFiles{Guard: guard}, unusedAuditRemote{},
		Options{Admission: resource.NewAdmission(plan), BatchSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	result, err := auditor.RunBatch(ctx, state.AuditLocal)
	if err != nil {
		t.Fatalf("run local audit through directory guard: %v", err)
	}
	if result.Examined != 1 || result.Missed != 1 || result.RepairsQueued != 1 {
		t.Fatalf("directory local audit result = %+v", result)
	}
	queued, err := repository.HasAuditRepair(ctx, "owned.bin")
	if err != nil || !queued {
		t.Fatalf("directory local audit repair marker = %v, %v", queued, err)
	}
}

type unusedAuditRemote struct{}

func (unusedAuditRemote) OpenAudit(context.Context, string) (*dav.AuditResponse, error) {
	return nil, errors.New("remote audit must not be called by a local audit")
}

func directoryAuditGeneration(t *testing.T, root string) config.Generation {
	t.Helper()
	configuration := filepath.Join(t.TempDir(), "ncsync.json")
	data, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source":         map[string]any{"url": "https://cloud.example.test", "account": "directory-audit-account", "root": "Documents", "secret_file": "/run/secrets/nc"},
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
