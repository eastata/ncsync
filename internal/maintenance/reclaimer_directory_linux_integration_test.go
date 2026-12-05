//go:build linux && integration

package maintenance

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/config"
	"ncsync/internal/publisher"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration(t *testing.T) {
	switch os.Getenv("NCSYNC_DIRECTORY_FIXTURE_ROLE") {
	case "worker":
		testDirectoryStagingAndOwnedMaintenanceFixture(t)
		return
	case "capacity-consumer":
		t.Fatal("capacity consumer helper must be run by the root supervisor")
	}
	if os.Geteuid() != 0 {
		t.Skip("distinct-user capacity fixture requires the privileged Linux test supervisor")
	}

	// The supervisor exists only to launch two unprivileged identities and
	// coordinate the capacity-consumption point. All directory-session work is
	// performed by the worker as UID/GID 10000:10000.
	testBinary, cleanupBinary, err := publicTestBinary()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupBinary()
	worker := exec.Command(testBinary, "-test.run=^TestDirectoryStagingAndOwnedMaintenanceUseProductionGuardNonRootIntegration$")
	worker.Env = environmentWith("NCSYNC_DIRECTORY_FIXTURE_ROLE", "worker")
	worker.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{
		Uid: 10000, Gid: 10000, Groups: []uint32{10000},
	}}
	stdout, err := worker.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := worker.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	worker.Stderr = os.Stderr
	if err := worker.Start(); err != nil {
		t.Fatalf("start non-root directory fixture: %v", err)
	}
	scanner := bufio.NewScanner(stdout)
	consumerPath := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "NCSYNC_CAPACITY_CONSUMER_PATH=") {
			consumerPath = strings.TrimPrefix(line, "NCSYNC_CAPACITY_CONSUMER_PATH=")
			continue
		}
		if line != "NCSYNC_CAPACITY_CONSUMER_REQUEST" {
			continue
		}
		if consumerPath == "" {
			t.Error("worker requested capacity consumption without a target path")
			fmt.Fprintln(stdin, "failed")
			continue
		}
		consumer := exec.Command(testBinary, "-test.run=^TestDirectoryCapacityConsumerHelper$")
		consumer.Env = environmentWith(
			"NCSYNC_DIRECTORY_FIXTURE_ROLE", "capacity-consumer",
			"NCSYNC_CAPACITY_CONSUMER_PATH", consumerPath,
		)
		consumer.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{
			Uid: 10001, Gid: 10000, Groups: []uint32{10000},
		}}
		output, err := consumer.CombinedOutput()
		if err != nil {
			t.Errorf("run capacity consumer as UID/GID 10001:10000: %v: %s", err, strings.TrimSpace(string(output)))
			fmt.Fprintln(stdin, "failed")
			continue
		}
		if _, err := fmt.Fprintln(stdin, "ok"); err != nil {
			t.Errorf("resume non-root directory fixture after capacity consumption: %v", err)
		}
	}
	scanErr := scanner.Err()
	waitErr := worker.Wait()
	if scanErr != nil || waitErr != nil {
		t.Fatalf("non-root directory fixture failed: scan=%v worker=%v", scanErr, waitErr)
	}
}

func publicTestBinary() (string, func(), error) {
	directory, err := os.MkdirTemp("", "ncsync-directory-test-")
	if err != nil {
		return "", nil, fmt.Errorf("create accessible test binary directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(directory) }
	if err := os.Chmod(directory, 0o755); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("make test binary directory accessible: %w", err)
	}
	source, err := os.Executable()
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("locate current test binary: %w", err)
	}
	input, err := os.Open(source)
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("open current test binary: %w", err)
	}
	targetPath := filepath.Join(directory, "maintenance.test")
	target, err := os.OpenFile(targetPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		_ = input.Close()
		cleanup()
		return "", nil, fmt.Errorf("create accessible test binary: %w", err)
	}
	_, copyErr := io.Copy(target, input)
	err = errors.Join(copyErr, input.Close(), target.Close())
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("copy test binary for unprivileged fixture: %w", err)
	}
	if err := os.Chmod(targetPath, 0o755); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("make test binary executable: %w", err)
	}
	return targetPath, cleanup, nil
}

func environmentWith(updates ...string) []string {
	updated := make(map[string]string, len(updates)/2)
	for i := 0; i+1 < len(updates); i += 2 {
		updated[updates[i]] = updates[i+1]
	}
	env := make([]string, 0, len(os.Environ())+len(updated))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, replace := updated[key]; !replace {
			env = append(env, entry)
		}
	}
	for key, value := range updated {
		env = append(env, key+"="+value)
	}
	return env
}

func TestDirectoryCapacityConsumerHelper(t *testing.T) {
	if os.Getenv("NCSYNC_DIRECTORY_FIXTURE_ROLE") != "capacity-consumer" {
		return
	}
	if os.Geteuid() != 10001 || os.Getegid() != 10000 {
		t.Fatalf("capacity consumer identity = %d:%d, want 10001:10000", os.Geteuid(), os.Getegid())
	}
	path := os.Getenv("NCSYNC_CAPACITY_CONSUMER_PATH")
	if path == "" {
		t.Fatal("capacity consumer path is empty")
	}
	consumer, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		t.Fatalf("create shared-capacity consumer as separate user: %v", err)
	}
	_, writeErr := consumer.Write(bytes.Repeat([]byte{0xa5}, 4<<20))
	chmodErr := consumer.Chmod(0o640)
	closeErr := consumer.Close()
	if err := errors.Join(writeErr, chmodErr, closeErr); err != nil {
		t.Fatalf("write shared-capacity consumer: %v", err)
	}
}

func testDirectoryStagingAndOwnedMaintenanceFixture(t *testing.T) {
	if os.Geteuid() != 10000 || os.Getegid() != 10000 {
		t.Fatalf("directory fixture identity = %d:%d, want 10000:10000", os.Geteuid(), os.Getegid())
	}
	fixtureDir := t.TempDir()
	if err := os.Chmod(fixtureDir, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(fixtureDir), 0o770); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(fixtureDir, "allocated")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	// A shared sticky directory models an allocated root writable by the service
	// and a distinct filesystem user without letting that user unlink
	// service-owned siblings.
	if err := os.Chmod(root, 0o1770); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(root, "operator-owned")
	if err := os.WriteFile(sibling, []byte("leave untouched"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sibling, 0o640); err != nil {
		t.Fatal(err)
	}
	configuration := filepath.Join(t.TempDir(), "ncsync.json")
	configData, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source":         map[string]any{"url": "https://cloud.example.test", "account": "directory-maintenance-account", "root": "Documents", "secret_file": "/run/secrets/nc"},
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
	repository, err := state.CreateRepository(guard, 1, state.Options{})
	if err != nil {
		t.Fatalf("create directory repository through production guard: %v", err)
	}
	t.Cleanup(func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	})
	plan := resource.Plan{StagingBytes: 1 << 20, StagingInodes: 16}
	manager, err := staging.NewManager(guard, repository, resource.NewAdmission(plan), staging.Policy{RecoveryBytes: 1, RecoveryInodes: 1})
	if err != nil {
		t.Fatalf("create directory staging manager through production guard: %v", err)
	}

	// A permission-level read-only staging namespace must fail without leaving
	// durable ownership behind; after access is restored the same owner can retry.
	stagingDir := filepath.Join(root, "control", "staging")
	if err := os.Chmod(stagingDir, 0o500); err != nil {
		t.Fatal(err)
	}
	readOnlyOwner := staging.Owner{Path: "read-only-retry", SourceIdentity: "directory-source"}
	if _, err := manager.Create(ctx, readOnlyOwner, 1); !errors.Is(err, unix.EACCES) {
		t.Fatalf("staging create with read-only namespace = %v, want EACCES", err)
	}
	if err := os.Chmod(stagingDir, 0o700); err != nil {
		t.Fatal(err)
	}
	restored, err := manager.Create(ctx, readOnlyOwner, 1)
	if err != nil {
		t.Fatalf("retry staging after restoring namespace access: %v", err)
	}
	if _, err := restored.Write(ctx, []byte("r")); err != nil {
		t.Fatalf("write after restoring namespace access: %v", err)
	}
	if err := restored.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatalf("checkpoint after restoring namespace access: %v", err)
	}
	if err := restored.Discard(ctx); err != nil {
		t.Fatal(err)
	}

	// Capacity is a shared advisory snapshot: admit a stage, let a distinct
	// filesystem user write to the same allocated root, then perform the
	// already-admitted staging write through the production guard.
	capacityBefore, err := guard.Capacity()
	if err != nil {
		t.Fatalf("read directory capacity before shared use: %v", err)
	}
	sharedCapacity, err := manager.Create(ctx, staging.Owner{Path: "shared-capacity", SourceIdentity: "directory-source"}, 4<<10)
	if err != nil {
		t.Fatalf("admit staging before shared capacity use: %v", err)
	}
	consumerPath := filepath.Join(root, "operator-capacity-consumer")
	consumerBytes := bytes.Repeat([]byte{0xa5}, 4<<20)
	requestCapacityConsumer(t, consumerPath)
	capacityAfter, err := guard.Capacity()
	if err != nil {
		t.Fatalf("read directory capacity after shared use: %v", err)
	}
	if capacityAfter.AvailableBytes >= capacityBefore.AvailableBytes {
		t.Fatalf("unrelated write did not consume shared capacity: before=%d after=%d", capacityBefore.AvailableBytes, capacityAfter.AvailableBytes)
	}
	consumerInfo, err := os.Stat(consumerPath)
	if err != nil {
		t.Fatalf("stat separate-user capacity consumer: %v", err)
	}
	if stat, ok := consumerInfo.Sys().(*syscall.Stat_t); !ok || stat.Uid != 10001 || stat.Gid != 10000 {
		t.Fatalf("capacity consumer owner = %#v, want UID/GID 10001:10000", consumerInfo.Sys())
	}
	if n, err := sharedCapacity.Write(ctx, bytes.Repeat([]byte("s"), 4<<10)); n != 4<<10 || err != nil {
		t.Fatalf("admitted staging write after shared capacity use = (%d, %v)", n, err)
	}
	if err := sharedCapacity.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatalf("checkpoint staging write after shared capacity use: %v", err)
	}
	if err := sharedCapacity.Discard(ctx); err != nil {
		t.Fatal(err)
	}

	old, err := manager.Create(ctx, staging.Owner{Path: "old-replacement", SourceIdentity: "directory-source"}, 3)
	if err != nil {
		t.Fatalf("reserve staging capacity on directory root: %v", err)
	}
	if _, err := old.Write(ctx, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := old.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatal(err)
	}
	oldRef := old.Ref()
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	cutoffNS := time.Now().UnixNano()

	active, err := manager.Create(ctx, staging.Owner{Path: "active-replacement", SourceIdentity: "directory-source"}, 4)
	if err != nil {
		t.Fatalf("create active staging artifact: %v", err)
	}
	if _, err := active.Write(ctx, []byte("live")); err != nil {
		t.Fatal(err)
	}
	if err := active.SyncCheckpoint(ctx, nil); err != nil {
		t.Fatal(err)
	}
	activeRef := active.Ref()
	if err := active.Close(); err != nil {
		t.Fatal(err)
	}

	oldPath := filepath.Join(root, filepath.FromSlash(oldRef))
	oldTime := time.Unix(0, cutoffNS).Add(-time.Hour)
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	unknown := filepath.Join(root, "control", "staging", "future-format")
	if err := os.WriteFile(unknown, []byte("preserve unknown artifact"), 0o600); err != nil {
		t.Fatal(err)
	}

	published, err := publisher.New(guard, repository)
	if err != nil {
		t.Fatalf("create publisher for owned maintenance: %v", err)
	}
	if err := published.Replay(ctx); err != nil {
		t.Fatalf("complete required initial publisher replay: %v", err)
	}
	reclaimer, err := New(guard, repository, manager, published, cutoffNS)
	if err != nil {
		t.Fatal(err)
	}
	done := false
	for page := 0; page < 8 && !done; page++ {
		done, err = reclaimer.RunBatch(ctx)
		if err != nil {
			t.Fatalf("directory maintenance page %d: %v", page, err)
		}
	}
	if !done {
		t.Fatal("directory maintenance did not finish within its bounded fixture pages")
	}
	if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("aged owned staging artifact remains after bounded cleanup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(activeRef))); err != nil {
		t.Fatalf("active staging artifact was removed: %v", err)
	}
	if got, err := os.ReadFile(unknown); err != nil || string(got) != "preserve unknown artifact" {
		t.Fatalf("unknown staging artifact changed: %q err=%v", got, err)
	}
	if got, err := os.ReadFile(sibling); err != nil || string(got) != "leave untouched" {
		t.Fatalf("operator-owned sibling changed: %q err=%v", got, err)
	}
	if got, err := os.ReadFile(consumerPath); err != nil || !bytes.Equal(got, consumerBytes) {
		t.Fatalf("shared-capacity consumer file changed: bytes=%d err=%v", len(got), err)
	}
	for _, path := range []string{sibling, consumerPath} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat unrelated sibling %q: %v", path, err)
		}
		if info.Mode().Perm() != 0o640 {
			t.Fatalf("unrelated sibling mode changed at %q: mode=%#o err=%v", path, info.Mode().Perm(), err)
		}
	}
	if _, found, err := repository.GetCheckpoint(ctx, "old-replacement"); err != nil || found {
		t.Fatalf("aged checkpoint ownership remains: found=%t err=%v", found, err)
	}
	if _, found, err := repository.GetCheckpoint(ctx, "active-replacement"); err != nil || !found {
		t.Fatalf("active checkpoint ownership was removed: found=%t err=%v", found, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".ncsync.lock")); err != nil {
		t.Fatalf("permanent directory writer lock was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "control", "mirror.json")); err != nil {
		t.Fatalf("enrollment descriptor was removed: %v", err)
	}
}

func requestCapacityConsumer(t *testing.T, path string) {
	t.Helper()
	fmt.Fprintf(os.Stdout, "NCSYNC_CAPACITY_CONSUMER_PATH=%s\n", path)
	fmt.Fprintln(os.Stdout, "NCSYNC_CAPACITY_CONSUMER_REQUEST")
	response, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		t.Fatalf("wait for separate-user capacity consumer: %v", err)
	}
	if strings.TrimSpace(response) != "ok" {
		t.Fatalf("separate-user capacity consumer failed: %s", strings.TrimSpace(response))
	}
}
