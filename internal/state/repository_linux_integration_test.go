//go:build linux

package state

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ncsync/internal/config"
	"ncsync/internal/volume"
)

func TestRepositoryUsesVerifiedVolumeAndRejectsSymlinkedDatabaseIntegration(t *testing.T) {
	if os.Getenv("NCSYNC_TEST_DISPOSABLE") != "1" {
		t.Skip("set NCSYNC_TEST_DISPOSABLE=1 to authorize repository writes on the disposable test volume")
	}
	root := filepath.Clean(os.Getenv("NCSYNC_TEST_VOLUME_ROOT"))
	if root == "." || root == "/" || !filepath.IsAbs(root) {
		t.Fatal("NCSYNC_TEST_VOLUME_ROOT must name the disposable mounted filesystem root")
	}
	mountIdentity := integrationMountIdentity(t, root)
	configuration := filepath.Join(t.TempDir(), "ncsync.json")
	configData, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source":         map[string]any{"url": "https://cloud.example.test", "account": "integration-account", "root": "Documents", "secret_file": "/run/secrets/nc"},
		"storage":        map[string]any{"mode": "dedicated", "root": root, "mount_identity": mountIdentity},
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
	if err := volume.Enroll(generation); err != nil {
		t.Fatalf("enroll disposable test volume: %v", err)
	}
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatalf("open verified test volume: %v", err)
	}
	t.Cleanup(func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := OpenRepository(guard, 1, Options{}); err == nil {
		t.Fatal("missing index was silently initialized by OpenRepository")
	}
	if _, err := os.Stat(filepath.Join(root, "control", "index.sqlite")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only open created a missing state index: %v", err)
	}
	repository, err := CreateRepository(guard, 1, Options{})
	if err != nil {
		t.Fatalf("open SQLite repository through verified volume VFS: %v", err)
	}
	if err := repository.PutEntry(context.Background(), Entry{Path: "database-check", Kind: EntryFile, RemoteSize: 1 << 40}); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(context.Background(), "PRAGMA auto_vacuum=NONE"); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(context.Background(), "VACUUM"); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(context.Background(), "PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	if err := repository.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate through verified volume VFS: %v", err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	if err := RebuildRepository(context.Background(), guard, 1, func(context.Context, *string, int) ([]Entry, bool, error) {
		return []Entry{{Path: "rebuilt-observation", Kind: EntryFile, RemoteID: "stable-source-id"}}, true, nil
	}, Options{}); err != nil {
		t.Fatalf("rebuild through verified volume VFS: %v", err)
	}
	active, err := activeGeneration(guardedStorage{guard: guard})
	if err != nil {
		t.Fatal(err)
	}
	repository, err = OpenRepository(guard, 1, Options{})
	if err != nil {
		t.Fatalf("reopen source-rebuilt repository: %v", err)
	}
	if entry, found, err := repository.GetEntry(context.Background(), "rebuilt-observation"); err != nil || !found || entry.Owned || entry.RemoteID != "stable-source-id" {
		t.Fatalf("verified-volume rebuild record = %+v found=%v err=%v", entry, found, err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	index := filepath.Join(root, "control", active)
	if err := os.Chmod(index, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenRepository(guard, 1, Options{}); err == nil {
		t.Fatal("repository accepted a group/world-readable control database")
	}
	if err := os.Chmod(index, 0o600); err != nil {
		t.Fatal(err)
	}
	saved := index + ".saved"
	outside := filepath.Join(t.TempDir(), "sentinel")
	if err := os.WriteFile(outside, []byte("leave unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(index, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, index); err != nil {
		if restoreErr := os.Rename(saved, index); restoreErr != nil {
			t.Errorf("restore repository database after symlink setup failure: %v", restoreErr)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Remove(index)
		if err := os.Rename(saved, index); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Errorf("restore repository database: %v", err)
		}
	})
	if _, err := OpenRepository(guard, 1, Options{}); err == nil {
		t.Fatal("repository followed a symlink in its protected control directory")
	}
	contents, err := os.ReadFile(outside)
	if err != nil || string(contents) != "leave unchanged" {
		t.Fatalf("outside sentinel changed through SQLite VFS: contents=%q err=%v", contents, err)
	}
}

func integrationMountIdentity(t *testing.T, root string) string {
	t.Helper()
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 5 && fields[4] == root {
			identity, err := volume.MountIdentity(line)
			if err != nil {
				t.Fatal(err)
			}
			return identity
		}
	}
	t.Fatalf("test root %q is not an exact mount point in /proc/self/mountinfo", root)
	return ""
}
