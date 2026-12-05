//go:build linux

package publisher

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestPublisherReplayAtFullIntentPopulationIntegration(t *testing.T) {
	if os.Getenv("NCSYNC_TEST_DISPOSABLE") != "1" {
		t.Skip("set NCSYNC_TEST_DISPOSABLE=1 to authorize writes to the disposable mounted test volume")
	}
	root := filepath.Clean(os.Getenv("NCSYNC_TEST_VOLUME_ROOT"))
	if root == "." || root == "/" || !filepath.IsAbs(root) {
		t.Fatal("NCSYNC_TEST_VOLUME_ROOT must name the disposable mounted filesystem root")
	}
	identity := publisherIntegrationMountIdentity(t, root)
	configuration := filepath.Join(t.TempDir(), "ncsync.json")
	data, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source":         map[string]any{"url": "https://cloud.example.test", "account": "integration-account", "root": "Documents", "secret_file": "/run/secrets/nc"},
		"storage":        map[string]any{"mode": "dedicated", "root": root, "mount_identity": identity},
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
	if err := volume.Enroll(generation); err != nil {
		t.Fatalf("enroll disposable replay volume: %v", err)
	}
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatalf("open verified replay volume: %v", err)
	}
	defer func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	}()
	repository, err := state.CreateRepository(guard, 1, state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	const population = 22_102
	for index := 0; index < population; index++ {
		intent := state.Intent{ID: fmt.Sprintf("replay-%06d", index), Version: 1, Kind: 3, Path: fmt.Sprintf("replay/%06d", index), State: 3, CreatedUnixNS: int64(index)}
		if err := repository.PutIntent(context.Background(), intent); err != nil {
			t.Fatalf("seed replay intent %d: %v", index, err)
		}
	}
	component, err := New(guard, repository)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := component.Replay(context.Background()); err != nil {
		t.Fatalf("replay bounded full intent population: %v", err)
	}
	elapsed := time.Since(started)
	remaining, err := repository.IntentsPage(context.Background(), 3, state.IntentCursor{}, 1)
	if err != nil || len(remaining) != 0 {
		t.Fatalf("replay left completed intents: count=%d err=%v", len(remaining), err)
	}
	peak := "unavailable"
	if data, err := os.ReadFile("/sys/fs/cgroup/memory.peak"); err == nil {
		peak = strings.TrimSpace(string(data))
	}
	events := "unavailable"
	if data, err := os.ReadFile("/sys/fs/cgroup/memory.events"); err == nil {
		events = strings.ReplaceAll(strings.TrimSpace(string(data)), "\n", ",")
	}
	t.Logf("publisher replay intents=%d elapsed=%s cgroup-memory-peak=%s cgroup-memory-events=%s", population, elapsed, peak, events)
}

func publisherIntegrationMountIdentity(t *testing.T, root string) string {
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
