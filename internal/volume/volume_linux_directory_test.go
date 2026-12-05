//go:build linux

package volume

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
	"ncsync/internal/config"
)

func TestDirectorySessionCreationCapacityAndPermanentLock(t *testing.T) {
	root := directorySessionTestRoot(t)
	if _, err := os.Lstat(filepath.Join(root, directoryLockName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fixture lock before test: err=%v", err)
	}
	generation, _ := directorySessionTestGeneration(t, root)

	if _, err := openDirectorySessionExisting(generation); !errors.Is(err, ErrIdentity) {
		t.Fatalf("existing-only session without lock = %v, want ErrIdentity", err)
	}
	if _, err := os.Lstat(filepath.Join(root, directoryLockName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("existing-only session created a lock: err=%v", err)
	}

	guard, err := openDirectorySessionForEnrollment(generation)
	if err != nil {
		t.Fatalf("open enrollment session: %v", err)
	}
	lockPath := filepath.Join(root, directoryLockName)
	lockInfo, err := os.Lstat(lockPath)
	if err != nil {
		t.Fatalf("stat permanent lock after enrollment open: %v", err)
	}
	lockID, err := identityFromFD(int(guard.lockFD.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if lockInfo.Mode()&os.ModeType != 0 || lockInfo.Mode().Perm() != 0o600 {
		t.Fatalf("permanent lock mode=%v, want regular 0600", lockInfo.Mode())
	}
	var lockStat unix.Stat_t
	if err := unix.Fstat(int(guard.lockFD.Fd()), &lockStat); err != nil {
		t.Fatal(err)
	}
	if lockStat.Uid != uint32(os.Geteuid()) || lockStat.Nlink != 1 {
		t.Fatalf("lock owner/link count uid=%d nlink=%d; want uid=%d nlink=1", lockStat.Uid, lockStat.Nlink, os.Geteuid())
	}
	if _, err := guard.Capacity(); err != nil {
		t.Fatalf("ordinary-user capacity access: %v", err)
	}
	if err := guard.Close(); err != nil {
		t.Fatalf("close enrollment session: %v", err)
	}

	afterClose, err := os.Lstat(lockPath)
	if err != nil {
		t.Fatalf("close removed permanent lock: %v", err)
	}
	var pathStat unix.Stat_t
	if err := unix.Lstat(lockPath, &pathStat); err != nil {
		t.Fatal(err)
	}
	if lockID != (ObjectID{Device: uint64(pathStat.Dev), Inode: pathStat.Ino}) {
		t.Fatalf("permanent lock identity changed after close: before=%#v after=(%d,%d)", lockID, pathStat.Dev, pathStat.Ino)
	}
	if afterClose.Mode().Perm() != 0o600 {
		t.Fatalf("permanent lock permissions changed on close: %v", afterClose.Mode())
	}

	runtimeGuard, err := openDirectorySessionExisting(generation)
	if err != nil {
		t.Fatalf("open existing-only session after enrollment lock exists: %v", err)
	}
	if _, err := runtimeGuard.Capacity(); err != nil {
		t.Fatalf("existing-only session capacity access: %v", err)
	}
	if err := runtimeGuard.Close(); err != nil {
		t.Fatalf("close existing-only session: %v", err)
	}
	if _, err := os.Lstat(lockPath); err != nil {
		t.Fatalf("runtime close removed permanent lock: %v", err)
	}

	t.Logf("directory root access uid=%d gid=%d root=%s", os.Geteuid(), os.Getegid(), root)
}

func TestDirectoryStatusEndpointUsesPrivateFDAnchoredSocket(t *testing.T) {
	root := filepath.Join(t.TempDir(), strings.Repeat("long-root-component-", 8))
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	generation, _ := directorySessionTestGeneration(t, root)
	if err := enrollDirectoryStorage(generation); err != nil {
		t.Fatal(err)
	}
	guard, err := openDirectorySessionExisting(generation)
	if err != nil {
		t.Fatal(err)
	}
	if err := guard.checkDescriptor(generation); err != nil {
		_ = guard.Close()
		t.Fatal(err)
	}
	listener, cleanup, err := ListenDirectoryStatusEndpoint(guard)
	if err != nil {
		_ = guard.Close()
		t.Fatal(err)
	}
	controlPath := filepath.Join(root, "control")
	socketPath := filepath.Join(controlPath, statusSocketName)
	info, err := os.Lstat(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0o077 != 0 ||
		stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
		t.Fatalf("status socket is not private and service-owned: mode=%v stat=%+v", info.Mode(), stat)
	}
	connection, err := DialDirectoryStatusEndpoint(context.Background(), generation)
	if err != nil {
		t.Fatalf("dial FD-anchored status socket: %v", err)
	}
	if err := connection.Close(); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(cleanup(), guard.Close()); err != nil {
		t.Fatalf("close status endpoint/session: %v", err)
	}
	if _, err := os.Lstat(socketPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("status endpoint remains after cleanup: %v", err)
	}
	if len(listener.Addr().String()) > len("/proc/self/fd/12345678901234567890/status.sock") {
		t.Fatalf("status socket address unexpectedly scales with root: %q", listener.Addr())
	}
}

func TestDirectoryStatusEndpointPreservesForeignNameAndReplacesStaleSocket(t *testing.T) {
	root := directorySessionTestRoot(t)
	generation, _ := directorySessionTestGeneration(t, root)
	if err := enrollDirectoryStorage(generation); err != nil {
		t.Fatal(err)
	}
	guard, err := openDirectorySessionExisting(generation)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	}()
	controlPath := filepath.Join(root, "control")
	socketPath := filepath.Join(controlPath, statusSocketName)
	if err := os.WriteFile(socketPath, []byte("foreign"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ListenDirectoryStatusEndpoint(guard); !errors.Is(err, ErrIdentity) {
		t.Fatalf("foreign regular endpoint = %v, want ErrIdentity", err)
	}
	if data, err := os.ReadFile(socketPath); err != nil || string(data) != "foreign" {
		t.Fatalf("foreign endpoint was modified: data=%q err=%v", data, err)
	}
	if err := os.Remove(socketPath); err != nil {
		t.Fatal(err)
	}

	control, err := os.Open(controlPath)
	if err != nil {
		t.Fatal(err)
	}
	oldMask := unix.Umask(0o077)
	stale, err := net.Listen("unix", fmt.Sprintf("/proc/self/fd/%d/%s", control.Fd(), statusSocketName))
	unix.Umask(oldMask)
	if err != nil {
		_ = control.Close()
		t.Fatal(err)
	}
	unixListener := stale.(*net.UnixListener)
	unixListener.SetUnlinkOnClose(false)
	if err := stale.Close(); err != nil {
		_ = control.Close()
		t.Fatal(err)
	}
	if err := os.Chmod(socketPath, 0o777); err != nil {
		_ = control.Close()
		t.Fatal(err)
	}
	if _, _, err := ListenDirectoryStatusEndpoint(guard); !errors.Is(err, ErrIdentity) {
		_ = control.Close()
		t.Fatalf("non-private foreign socket = %v, want ErrIdentity", err)
	}
	if info, err := os.Lstat(socketPath); err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o777 {
		_ = control.Close()
		t.Fatalf("foreign socket was removed or repaired: info=%v err=%v", info, err)
	}
	if err := os.Chmod(socketPath, 0o700); err != nil {
		_ = control.Close()
		t.Fatal(err)
	}
	if err := control.Close(); err != nil {
		t.Fatal(err)
	}
	_, cleanup, err := ListenDirectoryStatusEndpoint(guard)
	if err != nil {
		t.Fatalf("replace owned stale endpoint: %v", err)
	}
	if err := cleanup(); err != nil {
		t.Fatalf("cleanup replaced stale endpoint: %v", err)
	}
}

func TestDirectoryEnrollmentIsModeBoundDurableAndIdempotent(t *testing.T) {
	root := filepath.Join(t.TempDir(), "allocated")
	if err := os.Mkdir(root, 0o750); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(root, "unrelated")
	if err := os.WriteFile(sibling, []byte("preserve"), 0o640); err != nil {
		t.Fatal(err)
	}
	generation, configPath := directorySessionTestGeneration(t, root)
	if err := enrollDirectoryStorage(generation); err != nil {
		t.Fatalf("directory enrollment: %v", err)
	}

	controlFD, err := unix.Open(filepath.Join(root, "control"), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	control := os.NewFile(uintptr(controlFD), "control")
	stored, readErr := readDescriptor(control)
	closeErr := control.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		t.Fatal(err)
	}
	if stored.Mode != string(config.StorageModeDirectory) || stored.MountRoot != "" ||
		stored.Filesystem != "" || stored.MountSource != "" {
		t.Fatalf("directory descriptor fabricated or omitted mode binding: %+v", stored)
	}
	for path, want := range map[string]os.FileMode{
		filepath.Join(root, "control"):                 0o700,
		filepath.Join(root, "mirror"):                  0o755,
		filepath.Join(root, "control", descriptorFile): 0o600,
		filepath.Join(root, directoryLockName):         0o600,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s permissions=%#o, want %#o", path, info.Mode().Perm(), want)
		}
	}
	if !descriptorMatches(stored, generation, mountInfo{}) {
		t.Fatal("directory descriptor did not match its source and mode")
	}
	wrongMode := stored
	wrongMode.Mode = string(config.StorageModeDedicated)
	if descriptorMatches(wrongMode, generation, mountInfo{}) {
		t.Fatal("directory descriptor was accepted under a different storage mode")
	}

	if err := Check(generation); err != nil {
		t.Fatalf("read-only directory enrollment check: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if strings.Join(names, ",") != ".ncsync.lock,control,mirror,unrelated" {
		t.Fatalf("check or enrollment left unexpected root artifacts: %v", names)
	}
	if data, err := os.ReadFile(sibling); err != nil || string(data) != "preserve" {
		t.Fatalf("unrelated sibling changed: data=%q err=%v", data, err)
	}
	controlEntries, err := os.ReadDir(filepath.Join(root, "control"))
	if err != nil {
		t.Fatal(err)
	}
	if len(controlEntries) != 1 || controlEntries[0].Name() != descriptorFile {
		t.Fatalf("successful enrollment left probe or temporary artifacts: %v", controlEntries)
	}
	if err := enrollDirectoryStorage(generation); err != nil {
		t.Fatalf("matching enrollment retry: %v", err)
	}
	reopenedFD, err := unix.Open(filepath.Join(root, "control"), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	reopened := os.NewFile(uintptr(reopenedFD), "control")
	retried, readErr := readDescriptor(reopened)
	closeErr = reopened.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		t.Fatal(err)
	}
	if retried.MirrorID != stored.MirrorID {
		t.Fatalf("idempotent enrollment changed mirror identity: before=%q after=%q", stored.MirrorID, retried.MirrorID)
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	changedPath := filepath.Join(t.TempDir(), "changed.json")
	changedData := strings.Replace(string(data), "directory-session-test", "different-account", 1)
	if err := os.WriteFile(changedPath, []byte(changedData), 0o600); err != nil {
		t.Fatal(err)
	}
	changedGeneration, err := config.LoadGeneration(changedPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := enrollDirectoryStorage(changedGeneration); !errors.Is(err, ErrIdentity) {
		t.Fatalf("changed source enrollment = %v, want ErrIdentity", err)
	}
	if err := Enroll(generation); err != nil {
		t.Fatalf("public directory enrollment = %v", err)
	}
}

func TestDirectoryEnrollmentProbeFailurePreservesEvidenceAndStops(t *testing.T) {
	root := filepath.Join(t.TempDir(), "allocated")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	generation, _ := directorySessionTestGeneration(t, root)
	guard, err := openDirectorySessionForEnrollment(generation)
	if err != nil {
		t.Fatal(err)
	}
	injected := errors.New("injected capability-probe failure")
	enrollErr := guard.enrollWithProbe(generation, func(rootPath string, controlFD int) error {
		return probeDirectoryCapabilitiesWithHook(rootPath, controlFD, func() error {
			return injected
		})
	})
	closeErr := guard.Close()
	if !errors.Is(enrollErr, injected) {
		t.Fatalf("enrollment error = %v, want injected probe failure", enrollErr)
	}
	if closeErr != nil {
		t.Fatalf("close enrollment session: %v", closeErr)
	}

	controlPath := filepath.Join(root, "control")
	entries, err := os.ReadDir(controlPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), ".probe-") {
		t.Fatalf("failed probe evidence = %v, want only preserved scratch directory", entries)
	}
	if _, err := os.Lstat(filepath.Join(controlPath, descriptorFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed probe published a descriptor: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "mirror")); err != nil {
		t.Fatalf("probe failure removed the prepared mirror namespace: %v", err)
	}
	if err := enrollDirectoryStorage(generation); !errors.Is(err, ErrIdentity) {
		t.Fatalf("retry with unexplained probe evidence = %v, want ErrIdentity", err)
	}
	entries, err = os.ReadDir(controlPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), ".probe-") {
		t.Fatalf("blocked retry changed probe evidence: %v", entries)
	}
}

func TestDirectoryCheckRejectsMissingAndCorruptEnrollmentReadOnly(t *testing.T) {
	root := filepath.Join(t.TempDir(), "allocated")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	generation, _ := directorySessionTestGeneration(t, root)
	guard, err := openDirectorySessionForEnrollment(generation)
	if err != nil {
		t.Fatal(err)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Check(generation); !errors.Is(err, ErrNotEnrolled) {
		t.Fatalf("check without control namespace = %v, want ErrNotEnrolled", err)
	}
	if err := os.Mkdir(filepath.Join(root, "control"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "mirror"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "control", descriptorFile), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Check(generation); !errors.Is(err, ErrIdentity) {
		t.Fatalf("check with corrupt descriptor = %v, want ErrIdentity", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 || entries[0].Name() != directoryLockName || entries[1].Name() != "control" || entries[2].Name() != "mirror" {
		t.Fatalf("read-only failed checks changed root namespace: %v", entries)
	}
}

func TestDirectoryEnrollmentWithUnownedRoot(t *testing.T) {
	root := os.Getenv("NCSYNC_TEST_DIRECTORY_ENROLL_ROOT")
	if root == "" {
		t.Skip("set NCSYNC_TEST_DIRECTORY_ENROLL_ROOT to an operator-owned group-access fixture")
	}
	var before unix.Stat_t
	if err := unix.Stat(root, &before); err != nil {
		t.Fatal(err)
	}
	if before.Uid == uint32(os.Geteuid()) || before.Mode&0o770 != 0o770 {
		t.Fatalf("fixture must be owned by another uid with service group access: uid=%d mode=%#o",
			before.Uid, before.Mode&0o777)
	}
	generation, _ := directorySessionTestGeneration(t, root)
	if err := enrollDirectoryStorage(generation); err != nil {
		t.Fatalf("enroll below unowned configured root: %v", err)
	}
	if err := Check(generation); err != nil {
		t.Fatalf("check enrollment below unowned configured root: %v", err)
	}
	var after unix.Stat_t
	if err := unix.Stat(root, &after); err != nil {
		t.Fatal(err)
	}
	if before.Uid != after.Uid || before.Gid != after.Gid || before.Mode != after.Mode ||
		before.Dev != after.Dev || before.Ino != after.Ino {
		t.Fatalf("enrollment changed operator-owned root metadata: before=%+v after=%+v", before, after)
	}
}

func TestDirectoryEnrollmentRetriesOnlyEmptyReservedNamespaces(t *testing.T) {
	root := filepath.Join(t.TempDir(), "allocated")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	generation, _ := directorySessionTestGeneration(t, root)
	guard, err := openDirectorySessionForEnrollment(generation)
	if err != nil {
		t.Fatal(err)
	}
	control, err := guard.ensureDirectory("control", privateControlMode)
	if err != nil {
		_ = guard.Close()
		t.Fatal(err)
	}
	if err := control.Close(); err != nil {
		_ = guard.Close()
		t.Fatal(err)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	if err := enrollDirectoryStorage(generation); err != nil {
		t.Fatalf("retry after durable empty control creation: %v", err)
	}

	root2 := filepath.Join(t.TempDir(), "allocated")
	if err := os.Mkdir(root2, 0o700); err != nil {
		t.Fatal(err)
	}
	generation2, _ := directorySessionTestGeneration(t, root2)
	control2 := filepath.Join(root2, "control")
	if err := os.Mkdir(control2, 0o700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(control2, "foreign")
	if err := os.WriteFile(sentinel, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := enrollDirectoryStorage(generation2); !errors.Is(err, ErrIdentity) {
		t.Fatalf("nonempty unenrolled control directory = %v, want ErrIdentity", err)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "untouched" {
		t.Fatalf("foreign reserved content changed: data=%q err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(root2, "mirror")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("enrollment created mirror despite foreign control content: %v", err)
	}
}

func TestDirectorySessionLockRejectsUnsafeEntries(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, root string)
	}{
		{
			name: "symlink",
			setup: func(t *testing.T, root string) {
				t.Helper()
				outside := filepath.Join(t.TempDir(), "sentinel")
				if err := os.WriteFile(outside, []byte("untouched"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, filepath.Join(root, directoryLockName)); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if data, err := os.ReadFile(outside); err != nil || string(data) != "untouched" {
						t.Errorf("symlink target changed: data=%q err=%v", data, err)
					}
				})
			},
		},
		{
			name: "hardlink",
			setup: func(t *testing.T, root string) {
				t.Helper()
				source := filepath.Join(root, "unrelated-sibling")
				if err := os.WriteFile(source, []byte("sibling"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(source, filepath.Join(root, directoryLockName)); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if data, err := os.ReadFile(source); err != nil || string(data) != "sibling" {
						t.Errorf("sibling changed: data=%q err=%v", data, err)
					}
				})
			},
		},
		{
			name: "wrong-mode",
			setup: func(t *testing.T, root string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(root, directoryLockName), []byte("not a lock"), 0o640); err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "nested", "allocated")
			if err := os.MkdirAll(root, 0o700); err != nil {
				t.Fatal(err)
			}
			test.setup(t, root)
			generation, _ := directorySessionTestGeneration(t, root)
			guard, err := openDirectorySessionForEnrollment(generation)
			if err == nil {
				_ = guard.Close()
				t.Fatal("unsafe directory lock entry was accepted")
			}
			if test.name != "symlink" && !errors.Is(err, ErrIdentity) {
				t.Fatalf("unsafe directory lock error = %v, want ErrIdentity", err)
			}
		})
	}

	if fixture := os.Getenv("NCSYNC_TEST_FOREIGN_LOCK_ROOT"); fixture != "" {
		var stat unix.Stat_t
		if err := unix.Lstat(filepath.Join(fixture, directoryLockName), &stat); err != nil {
			t.Fatalf("stat foreign-owner fixture lock: %v", err)
		}
		if stat.Uid == uint32(os.Geteuid()) || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Nlink != 1 || stat.Mode&0o777 != 0o666 {
			t.Fatalf("foreign-owner fixture metadata uid=%d mode=%#o nlink=%d", stat.Uid, stat.Mode&0o777, stat.Nlink)
		}
		generation, _ := directorySessionTestGeneration(t, fixture)
		if _, err := openDirectorySessionExisting(generation); !errors.Is(err, ErrIdentity) {
			t.Fatalf("foreign-owner lock fixture error = %v, want ErrIdentity", err)
		}
	}
}

func TestDirectorySessionRejectsForeignLockOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("foreign-owner lock metadata fixture requires root to change the fixture owner")
	}
	root := filepath.Join(t.TempDir(), "allocated")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(root, directoryLockName)
	if err := os.WriteFile(lockPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	foreignUID := uint32(10000)
	if foreignUID == uint32(os.Geteuid()) {
		foreignUID++
	}
	if err := unix.Chown(lockPath, int(foreignUID), int(foreignUID)); err != nil {
		t.Fatal(err)
	}
	generation, _ := directorySessionTestGeneration(t, root)
	if _, err := openDirectorySessionExisting(generation); !errors.Is(err, ErrIdentity) {
		t.Fatalf("foreign-owned private lock error = %v, want ErrIdentity", err)
	}
}

func TestDirectorySessionExcludesAliasesAndAllowsDistinctRoots(t *testing.T) {
	root := directorySessionTestRoot(t)
	generation, configPath := directorySessionTestGeneration(t, root)
	if alias := os.Getenv("NCSYNC_TEST_DIRECTORY_ALIAS"); alias != "" {
		_, configPath = directorySessionTestGeneration(t, alias)
	}

	held, err := openDirectorySessionForEnrollment(generation)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	// Exercise the same-root lock from an independent process. Bind-alias
	// identity and flock contention are separately exercised by the 1.2 Linux
	// primitive fixture.
	resultPath := filepath.Join(t.TempDir(), "child-result")
	child := exec.Command(os.Args[0], "-test.run=^TestDirectorySessionLockHelper$")
	child.Env = append(os.Environ(),
		"NCSYNC_DIRECTORY_SESSION_HELPER_CONFIG="+configPath,
		"NCSYNC_DIRECTORY_SESSION_HELPER_RESULT="+resultPath,
	)
	if output, err := child.CombinedOutput(); err != nil {
		t.Fatalf("cross-process directory-lock probe: %v: %s", err, output)
	}
	result, err := os.ReadFile(resultPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != "locked" {
		t.Fatalf("cross-process lock result=%q, want locked", result)
	}

	distinct := filepath.Join(t.TempDir(), "distinct")
	if err := os.Mkdir(distinct, 0o700); err != nil {
		t.Fatal(err)
	}
	distinctGeneration, _ := directorySessionTestGeneration(t, distinct)
	other, err := openDirectorySessionForEnrollment(distinctGeneration)
	if err != nil {
		t.Fatalf("distinct root on same filesystem could not acquire lock: %v", err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDirectorySessionRevokesAfterRootReplacement(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "allocated")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "outside")
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(outside, "sentinel")
	if err := os.WriteFile(sentinel, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(parent, "sibling")
	if err := os.Mkdir(sibling, 0o700); err != nil {
		t.Fatal(err)
	}
	generation, _ := directorySessionTestGeneration(t, root)
	guard, err := openDirectorySessionForEnrollment(generation)
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()

	moved := filepath.Join(parent, "moved")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := guard.Revalidate(); !errors.Is(err, ErrIdentity) {
		t.Fatalf("revalidate after root replacement = %v, want ErrIdentity", err)
	}
	if err := guard.Mkdir("must-not-appear", 0o700); !errors.Is(err, ErrIdentity) {
		t.Fatalf("mutation after root replacement = %v, want ErrIdentity", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "must-not-appear")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replacement root was modified: err=%v", err)
	}
	if _, err := os.Lstat(filepath.Join(sibling, "must-not-appear")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("sibling tree was modified: err=%v", err)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "untouched" {
		t.Fatalf("outside sentinel changed: data=%q err=%v", data, err)
	}
	if _, err := os.Lstat(filepath.Join(moved, directoryLockName)); err != nil {
		t.Fatalf("permanent lock did not remain in the original root: %v", err)
	}
}

func TestDirectorySessionRevokesAfterRootBecomesSymlink(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "allocated")
	outside := filepath.Join(parent, "outside")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(outside, "sentinel")
	if err := os.WriteFile(sentinel, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	generation, _ := directorySessionTestGeneration(t, root)
	guard, err := openDirectorySessionForEnrollment(generation)
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()

	if err := os.Rename(root, filepath.Join(parent, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, root); err != nil {
		t.Fatal(err)
	}
	if err := guard.Revalidate(); !errors.Is(err, ErrIdentity) {
		t.Fatalf("revalidate after root became symlink = %v, want ErrIdentity", err)
	}
	if err := guard.Mkdir("must-not-appear", 0o700); !errors.Is(err, ErrIdentity) {
		t.Fatalf("mutation after root became symlink = %v, want ErrIdentity", err)
	}
	if _, err := os.Lstat(filepath.Join(outside, "must-not-appear")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside target was modified: err=%v", err)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "untouched" {
		t.Fatalf("outside sentinel changed: data=%q err=%v", data, err)
	}
}

func TestDirectorySessionRevokesAfterLockPathReplacement(t *testing.T) {
	root := filepath.Join(t.TempDir(), "allocated")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "sentinel")
	if err := os.WriteFile(outside, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	generation, _ := directorySessionTestGeneration(t, root)
	guard, err := openDirectorySessionForEnrollment(generation)
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()

	lockPath := filepath.Join(root, directoryLockName)
	if err := os.Rename(lockPath, lockPath+".retained"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, lockPath); err != nil {
		t.Fatal(err)
	}
	if err := guard.Revalidate(); !errors.Is(err, ErrIdentity) {
		t.Fatalf("revalidate after lock path replacement = %v, want ErrIdentity", err)
	}
	if err := guard.Mkdir("must-not-appear", 0o700); !errors.Is(err, ErrIdentity) {
		t.Fatalf("mutation after lock path replacement = %v, want ErrIdentity", err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "untouched" {
		t.Fatalf("outside sentinel changed: data=%q err=%v", data, err)
	}
}

func TestDirectorySessionDoesNotCreateMissingRootOrFollowRootSymlink(t *testing.T) {
	parent := t.TempDir()
	configured := filepath.Join(parent, "configured")
	if err := os.Mkdir(configured, 0o700); err != nil {
		t.Fatal(err)
	}
	generation, _ := directorySessionTestGeneration(t, configured)
	if err := os.Remove(configured); err != nil {
		t.Fatal(err)
	}
	// The immutable generation records an existing root; removing it after
	// validation must not cause session opening to create it again.
	if _, err := openDirectorySessionForEnrollment(generation); err == nil {
		t.Fatal("session opened a missing outer root")
	}
	if _, err := os.Lstat(configured); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("session created missing outer parent: err=%v", err)
	}

	target := filepath.Join(parent, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "root-link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	linkGeneration, _ := directorySessionTestGeneration(t, link)
	if _, err := openDirectorySessionForEnrollment(linkGeneration); err == nil {
		t.Fatal("session followed a symlink configured root")
	}
	if _, err := os.Lstat(filepath.Join(target, directoryLockName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("symlink target received a lock: err=%v", err)
	}
}

func TestDirectorySessionLockHelper(t *testing.T) {
	configPath := os.Getenv("NCSYNC_DIRECTORY_SESSION_HELPER_CONFIG")
	resultPath := os.Getenv("NCSYNC_DIRECTORY_SESSION_HELPER_RESULT")
	if configPath == "" || resultPath == "" {
		return
	}
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := openDirectorySessionExisting(generation)
	result := "locked"
	if err == nil {
		result = "acquired"
		if closeErr := guard.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	} else if !errors.Is(err, ErrLocked) {
		t.Fatalf("child session error=%v, want ErrLocked", err)
	}
	if err := os.WriteFile(resultPath, []byte(result), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDirectoryLockProbeHelper(t *testing.T) {
	root := os.Getenv("NCSYNC_DIRECTORY_LOCK_PROBE_ROOT")
	if root == "" {
		return
	}
	if err := RunDirectoryLockProbeHelper(root); err != nil {
		t.Fatal(err)
	}
}

func directorySessionTestRoot(t *testing.T) string {
	t.Helper()
	if root := os.Getenv("NCSYNC_TEST_DIRECTORY_ROOT"); root != "" {
		return root
	}
	root := filepath.Join(t.TempDir(), "deep", "allocated")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

func directorySessionTestGeneration(t *testing.T, root string) (config.Generation, string) {
	t.Helper()
	path := directorySessionGenerationConfig(t, root)
	generation, err := config.LoadGeneration(path)
	if err != nil {
		t.Fatal(err)
	}
	return generation, path
}

func directorySessionGenerationConfig(t *testing.T, root string) string {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	data := []byte(fmt.Sprintf(`{
		"schema_version": 2,
		"source": {
			"url": "https://cloud.example.test",
			"account": "directory-session-test",
			"root": "Documents",
			"secret_file": "/run/secrets/ncsync-test"
		},
		"storage": {"mode": "directory", "root": %s},
		"resources": {"memory_budget": "256MiB"}
	}`, strconv.Quote(root)))
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return configPath
}
