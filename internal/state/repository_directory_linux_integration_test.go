//go:build linux && integration

package state

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"ncsync/internal/config"
	"ncsync/internal/volume"
)

func TestDirectoryRepositoryUsesProductionGuardNonRootIntegration(t *testing.T) {
	root := filepath.Join(t.TempDir(), "allocated")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	configuration := filepath.Join(t.TempDir(), "ncsync.json")
	configData, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source":         map[string]any{"url": "https://cloud.example.test", "account": "directory-integration-account", "root": "Documents", "secret_file": "/run/secrets/nc"},
		"storage":        map[string]any{"mode": "directory", "root": root},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configuration, configData, 0o600); err != nil {
		t.Fatal(err)
	}
	generation, err := config.LoadGeneration(configuration)
	if err != nil {
		t.Fatal(err)
	}
	if err := volume.EnrollDirectoryForRepositoryTest(generation); err != nil {
		t.Fatalf("enroll disposable directory root: %v", err)
	}
	guard, err := volume.OpenDirectorySessionForRepositoryTest(generation)
	if err != nil {
		t.Fatalf("open enrolled directory session: %v", err)
	}
	t.Cleanup(func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	})

	ctx := context.Background()
	repository, err := CreateRepository(guard, 1, Options{})
	if err != nil {
		t.Fatalf("create directory repository through production guard: %v", err)
	}
	if err := repository.PutEntry(ctx, Entry{Path: "before-rebuild", Kind: EntryFile, RemoteID: "original"}); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	repository, err = OpenRepository(guard, 1, Options{})
	if err != nil {
		t.Fatalf("reopen directory repository through production guard: %v", err)
	}
	if entry, found, err := repository.GetEntry(ctx, "before-rebuild"); err != nil || !found || entry.RemoteID != "original" {
		t.Fatalf("reopened directory repository record = %+v found=%v err=%v", entry, found, err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	if err := RebuildRepository(ctx, guard, 1, func(context.Context, *string, int) ([]Entry, bool, error) {
		return []Entry{{Path: "after-rebuild", Kind: EntryFile, RemoteID: "rebuilt"}}, true, nil
	}, Options{}); err != nil {
		t.Fatalf("rebuild directory repository through production guard: %v", err)
	}
	repository, err = OpenRepository(guard, 1, Options{})
	if err != nil {
		t.Fatalf("reopen rebuilt directory repository: %v", err)
	}
	if entry, found, err := repository.GetEntry(ctx, "after-rebuild"); err != nil || !found || entry.RemoteID != "rebuilt" {
		t.Fatalf("rebuilt directory repository record = %+v found=%v err=%v", entry, found, err)
	}
	if _, found, err := repository.GetEntry(ctx, "before-rebuild"); err != nil || found {
		t.Fatalf("rebuild retained old directory repository record: found=%v err=%v", found, err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
}
