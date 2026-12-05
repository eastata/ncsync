//go:build linux

package volume

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// TestStep12DirectoryPrimitives is explicitly opt-in and is run by
// scripts/step12-primitives.sh inside disposable, non-root Docker fixtures.
func TestStep12DirectoryPrimitives(t *testing.T) {
	root := os.Getenv("NCSYNC_STEP12_ROOT")
	if root == "" {
		t.Skip("run scripts/step12-primitives.sh to authorize disposable directory fixture writes")
	}
	if os.Geteuid() == 0 {
		t.Fatal("primitive fixture must run as a non-root UID")
	}
	alias := os.Getenv("NCSYNC_STEP12_ALIAS")
	distinct := os.Getenv("NCSYNC_STEP12_DISTINCT")
	phase := os.Getenv("NCSYNC_STEP12_PHASE")
	allowHostShareLimits := os.Getenv("NCSYNC_STEP12_HOST_SHARE_LIMITS") == "1"
	if alias == "" || distinct == "" || (phase != "create" && phase != "reopen") {
		t.Fatal("alias, distinct-root and create/reopen fixture settings are required")
	}

	rootFD := step12OpenDirectory(t, root)
	defer step12Close(t, rootFD)
	var rootStat unix.Stat_t
	if err := unix.Fstat(rootFD, &rootStat); err != nil {
		t.Fatal(err)
	}
	t.Logf("fixture root=%s uid=%d gid=%d mode=%#o euid=%d egid=%d", root, rootStat.Uid, rootStat.Gid, rootStat.Mode&0o7777, os.Geteuid(), os.Getegid())
	if rootStat.Mode&unix.S_IFMT != unix.S_IFDIR {
		t.Fatal("fixture root is not a directory")
	}
	t.Logf("runtime=%s/%s Go=%s", runtime.GOOS, runtime.GOARCH, runtime.Version())
	var fsStat unix.Statfs_t
	if err := unix.Fstatfs(rootFD, &fsStat); err != nil {
		t.Fatalf("fstatfs on allocated root: %v", err)
	}
	if err := unix.Mkdirat(rootFD, "mirror", 0o755); err != nil && !errorsIsExist(err) {
		t.Fatalf("create public mirror directory: %v", err)
	}
	if err := unix.Fsync(rootFD); err != nil {
		t.Fatalf("sync allocated root after mirror creation: %v", err)
	}
	mirrorFD := step12OpenDirectoryAt(t, rootFD, "mirror")
	step12CheckModeOwner(t, mirrorFD, os.Geteuid(), 0o755, "mirror directory")
	step12Close(t, mirrorFD)

	controlFD := step12OpenDirectoryAt(t, rootFD, "control")
	defer step12Close(t, controlFD)
	step12CheckModeOwner(t, controlFD, os.Geteuid(), 0o700, "control directory")
	if err := unix.Fsync(controlFD); err != nil {
		t.Fatalf("sync private control directory: %v", err)
	}

	aliasFD := step12OpenDirectory(t, alias)
	defer step12Close(t, aliasFD)
	var aliasStat unix.Stat_t
	if err := unix.Fstat(aliasFD, &aliasStat); err != nil {
		t.Fatal(err)
	}
	if rootStat.Dev != aliasStat.Dev || rootStat.Ino != aliasStat.Ino {
		t.Fatalf("alias resolves to a different root object: root=(%d,%d), alias=(%d,%d)", rootStat.Dev, rootStat.Ino, aliasStat.Dev, aliasStat.Ino)
	}

	step12CheckRelativeResolution(t, rootFD)
	step12CheckNestedMountBoundary(t, rootFD)
	step12CheckFileAndDirectoryOperations(t, controlFD)
	step12CheckLocking(t, rootFD, aliasFD, distinct)
	step12CheckPersistentObjectID(t, rootFD, controlFD, phase)
	step12CheckFDSocket(t, controlFD, "status.sock", allowHostShareLimits)
	step12CheckLongRootSocket(t, rootFD, allowHostShareLimits)
}

func TestStep12LockHelper(t *testing.T) {
	resultPath := os.Getenv("NCSYNC_STEP12_LOCK_RESULT")
	if resultPath == "" {
		return
	}
	rootPath := os.Getenv("NCSYNC_STEP12_ALIAS")
	rootFD, err := unix.Openat2(unix.AT_FDCWD, rootPath, &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		t.Fatalf("child process open lock alias: %v", err)
	}
	defer step12Close(t, rootFD)
	lockFD, err := unix.Openat2(rootFD, ".ncsync.lock", &unix.OpenHow{
		Flags:   uint64(unix.O_RDWR | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV,
	})
	if err != nil {
		t.Fatalf("child process open existing root lock: %v", err)
	}
	defer step12Close(t, lockFD)
	result := "acquired"
	if err := unix.Flock(lockFD, unix.LOCK_EX|unix.LOCK_NB); errorsIsAny(err, unix.EWOULDBLOCK, unix.EAGAIN) {
		result = "blocked"
	} else if err != nil {
		t.Fatalf("child process try root lock: %v", err)
	}
	if err := os.WriteFile(resultPath, []byte(result), 0o600); err != nil {
		t.Fatalf("write child lock result: %v", err)
	}
}

func step12CheckRelativeResolution(t *testing.T, rootFD int) {
	t.Helper()
	if err := unix.Symlinkat("/etc/passwd", rootFD, "step12-escape"); err != nil && !errorsIsExist(err) {
		t.Fatalf("create symlink sentinel: %v", err)
	}
	_, err := unix.Openat2(rootFD, "step12-escape", &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV,
	})
	if err == nil {
		t.Fatal("relative no-follow open unexpectedly accepted a symlink")
	}
	if !errorsIsAny(err, unix.ELOOP, unix.EXDEV) {
		t.Fatalf("no-follow symlink rejection returned unexpected error: %v", err)
	}
}

func step12CheckNestedMountBoundary(t *testing.T, rootFD int) {
	t.Helper()
	_, err := unix.Openat2(rootFD, "control/nested-mount/fixture", &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV,
	})
	if !errorsIs(err, unix.EXDEV) {
		t.Fatalf("relative open crossing a nested mount = %v, want EXDEV", err)
	}
}

func step12CheckFileAndDirectoryOperations(t *testing.T, controlFD int) {
	t.Helper()
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	scratchName := ".step12-probe-" + hex.EncodeToString(nonce[:])
	if err := unix.Mkdirat(controlFD, scratchName, 0o700); err != nil {
		t.Fatalf("create private capability-probe directory: %v", err)
	}
	if err := unix.Fsync(controlFD); err != nil {
		t.Fatalf("sync control after probe directory creation: %v", err)
	}
	scratchFD := step12OpenDirectoryAt(t, controlFD, scratchName)
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		t.Fatal(err)
	}
	fileFD, err := unix.Openat2(scratchFD, "before", &unix.OpenHow{
		Flags: uint64(unix.O_CREAT | unix.O_EXCL | unix.O_RDWR | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Mode:  0o600,
	})
	if err != nil {
		step12Close(t, scratchFD)
		t.Fatalf("create private capability-probe file: %v", err)
	}
	first := append([]byte("verified"), data[:]...)
	if n, err := unix.Pwrite(fileFD, first, 0); err != nil || n != len(first) {
		step12Close(t, fileFD)
		step12Close(t, scratchFD)
		t.Fatalf("random-access file write: wrote %d/%d, error %v", n, len(first), err)
	}
	if n, err := unix.Pwrite(fileFD, []byte("tail"), 64); err != nil || n != 4 {
		step12Close(t, fileFD)
		step12Close(t, scratchFD)
		t.Fatalf("random-access offset write: wrote %d/4, error %v", n, err)
	}
	if err := unix.Fsync(fileFD); err != nil {
		step12Close(t, fileFD)
		step12Close(t, scratchFD)
		t.Fatalf("sync capability-probe file: %v", err)
	}
	var readback = make([]byte, len(first))
	if n, err := unix.Pread(fileFD, readback, 0); err != nil || n != len(readback) || !bytes.Equal(readback, first) {
		step12Close(t, fileFD)
		step12Close(t, scratchFD)
		t.Fatalf("random-access file readback: read %d/%d, error %v", n, len(readback), err)
	}
	var tail [4]byte
	if n, err := unix.Pread(fileFD, tail[:], 64); err != nil || n != len(tail) || string(tail[:]) != "tail" {
		step12Close(t, fileFD)
		step12Close(t, scratchFD)
		t.Fatalf("random-access offset readback: read %d/%d, error %v, bytes=%q", n, len(tail), err, tail)
	}
	if err := unix.Close(fileFD); err != nil {
		step12Close(t, scratchFD)
		t.Fatalf("close capability-probe file: %v", err)
	}
	if err := unix.Renameat2(scratchFD, "before", scratchFD, "after", unix.RENAME_NOREPLACE); err != nil {
		step12Close(t, scratchFD)
		t.Fatalf("same-filesystem atomic rename: %v", err)
	}
	if err := unix.Fsync(scratchFD); err != nil {
		step12Close(t, scratchFD)
		t.Fatalf("sync capability-probe directory after rename: %v", err)
	}
	if err := unix.Fstatat(scratchFD, "before", &unix.Stat_t{}, unix.AT_SYMLINK_NOFOLLOW); !errorsIs(err, unix.ENOENT) {
		step12Close(t, scratchFD)
		t.Fatalf("old name after atomic rename = %v, want ENOENT", err)
	}
	fileFD, err = unix.Openat2(scratchFD, "after", &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV,
	})
	if err != nil {
		step12Close(t, scratchFD)
		t.Fatalf("open renamed capability-probe file: %v", err)
	}
	var renamed = make([]byte, len(first))
	if n, err := unix.Pread(fileFD, renamed, 0); err != nil || n != len(renamed) || !bytes.Equal(renamed, first) {
		step12Close(t, fileFD)
		step12Close(t, scratchFD)
		t.Fatalf("renamed file contents: read %d/%d, error %v", n, len(renamed), err)
	}
	if err := unix.Close(fileFD); err != nil {
		step12Close(t, scratchFD)
		t.Fatalf("close renamed capability-probe file: %v", err)
	}
	if err := unix.Unlinkat(scratchFD, "after", 0); err != nil {
		step12Close(t, scratchFD)
		t.Fatalf("remove capability-probe file: %v", err)
	}
	if err := unix.Fsync(scratchFD); err != nil {
		step12Close(t, scratchFD)
		t.Fatalf("sync capability-probe directory after cleanup: %v", err)
	}
	if err := unix.Close(scratchFD); err != nil {
		t.Fatalf("close capability-probe directory: %v", err)
	}
	if err := unix.Unlinkat(controlFD, scratchName, unix.AT_REMOVEDIR); err != nil {
		t.Fatalf("remove capability-probe directory: %v", err)
	}
	if err := unix.Fsync(controlFD); err != nil {
		t.Fatalf("sync private control directory after probe cleanup: %v", err)
	}
}

func step12CheckLocking(t *testing.T, rootFD, aliasFD int, distinct string) {
	t.Helper()
	lockFD := step12OpenLock(t, rootFD)
	defer step12Close(t, lockFD)
	if err := unix.Flock(lockFD, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatalf("acquire allocated-root advisory lock: %v", err)
	}
	aliasLockFD := step12OpenLock(t, aliasFD)
	defer step12Close(t, aliasLockFD)
	var primaryStat, aliasStat unix.Stat_t
	if err := unix.Fstat(lockFD, &primaryStat); err != nil {
		t.Fatal(err)
	}
	if err := unix.Fstat(aliasLockFD, &aliasStat); err != nil {
		t.Fatal(err)
	}
	if primaryStat.Dev != aliasStat.Dev || primaryStat.Ino != aliasStat.Ino {
		t.Fatalf("alias lock is a different inode: primary=(%d,%d), alias=(%d,%d)", primaryStat.Dev, primaryStat.Ino, aliasStat.Dev, aliasStat.Ino)
	}
	aliasLockErr := unix.Flock(aliasLockFD, unix.LOCK_EX|unix.LOCK_NB)
	if !errorsIsAny(aliasLockErr, unix.EWOULDBLOCK, unix.EAGAIN) {
		if aliasLockErr != nil {
			t.Fatalf("same-root alias lock contention = %v, want EWOULDBLOCK", aliasLockErr)
		}
		t.Log("same-process independent alias opens both acquired flock; separate-process contention below is the service-exclusion requirement")
	}
	resultFile, err := os.CreateTemp("", "ncsync-step12-lock-result-")
	if err != nil {
		t.Fatal(err)
	}
	resultPath := resultFile.Name()
	if err := resultFile.Close(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Remove(resultPath); err != nil && !errorsIs(err, os.ErrNotExist) {
			t.Errorf("remove child lock result: %v", err)
		}
	}()
	child := exec.Command(os.Args[0], "-test.run=^TestStep12LockHelper$")
	child.Env = append(os.Environ(), "NCSYNC_STEP12_LOCK_RESULT="+resultPath)
	if output, err := child.CombinedOutput(); err != nil {
		t.Fatalf("cross-process lock probe failed: %v: %s", err, output)
	}
	childResult, err := os.ReadFile(resultPath)
	if err != nil {
		t.Fatalf("read cross-process lock result: %v", err)
	}
	if string(childResult) != "blocked" {
		t.Fatalf("cross-process alias lock result=%q, want blocked", childResult)
	}
	t.Log("separate process was blocked by the held root-local alias lock")

	distinctFD := step12OpenDirectory(t, distinct)
	defer step12Close(t, distinctFD)
	distinctLockFD := step12OpenLock(t, distinctFD)
	defer step12Close(t, distinctLockFD)
	if err := unix.Flock(distinctLockFD, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatalf("independent root on same filesystem could not lock concurrently: %v", err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(lockFD, &stat); err != nil {
		t.Fatal(err)
	}
	if stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Mode&0o777 != 0o600 {
		t.Fatalf("root lock metadata uid=%d nlink=%d mode=%#o", stat.Uid, stat.Nlink, stat.Mode&0o7777)
	}
	t.Logf("root lock alias inode=(%d,%d), independent-root lock acquired concurrently", stat.Dev, stat.Ino)
}

func step12OpenLock(t *testing.T, rootFD int) int {
	t.Helper()
	fd, err := unix.Openat2(rootFD, ".ncsync.lock", &unix.OpenHow{
		Flags: uint64(unix.O_CREAT | unix.O_RDWR | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Mode:  0o600,
	})
	if err != nil {
		t.Fatalf("open permanent root-local lock: %v", err)
	}
	return fd
}

func step12CheckPersistentObjectID(t *testing.T, rootFD, controlFD int, phase string) {
	t.Helper()
	mirrorFD, err := unix.Openat2(rootFD, "mirror", &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV,
	})
	if err != nil {
		t.Fatalf("open public mirror directory: %v", err)
	}
	defer step12Close(t, mirrorFD)
	markerFD, err := unix.Openat2(mirrorFD, ".step12-object", &unix.OpenHow{
		Flags: uint64(unix.O_CREAT | unix.O_EXCL | unix.O_RDWR | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Mode:  0o644,
	})
	if phase == "reopen" && errorsIs(err, unix.EEXIST) {
		markerFD, err = unix.Openat2(mirrorFD, ".step12-object", &unix.OpenHow{
			Flags:   uint64(unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW),
			Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV,
		})
	}
	if err != nil {
		t.Fatalf("open persistent object marker: %v", err)
	}
	if phase == "create" {
		if _, err := unix.Write(markerFD, []byte("persistent-object\n")); err != nil {
			step12Close(t, markerFD)
			t.Fatal(err)
		}
		if err := unix.Fsync(markerFD); err != nil {
			step12Close(t, markerFD)
			t.Fatalf("sync persistent object marker: %v", err)
		}
	}
	var identity unix.Stat_t
	if err := unix.Fstat(markerFD, &identity); err != nil {
		step12Close(t, markerFD)
		t.Fatal(err)
	}
	content := make([]byte, len("persistent-object\n"))
	if n, err := unix.Pread(markerFD, content, 0); err != nil || n != len(content) || string(content) != "persistent-object\n" {
		step12Close(t, markerFD)
		t.Fatalf("persistent object content: read=%d error=%v bytes=%q", n, err, content)
	}
	if err := unix.Close(markerFD); err != nil {
		t.Fatalf("close persistent object marker: %v", err)
	}
	objectID := fmt.Sprintf("%d:%d", identity.Dev, identity.Ino)
	referenceFD, err := unix.Openat2(controlFD, ".step12-object-id", &unix.OpenHow{
		Flags: uint64(unix.O_CREAT | unix.O_EXCL | unix.O_RDWR | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Mode:  0o600,
	})
	if phase == "reopen" && errorsIs(err, unix.EEXIST) {
		referenceFD, err = unix.Openat2(controlFD, ".step12-object-id", &unix.OpenHow{
			Flags:   uint64(unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW),
			Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV,
		})
	}
	if err != nil {
		t.Fatalf("open persistent object-ID record: %v", err)
	}
	if phase == "create" {
		if _, err := unix.Write(referenceFD, []byte(objectID)); err != nil {
			step12Close(t, referenceFD)
			t.Fatal(err)
		}
		if err := unix.Fsync(referenceFD); err != nil {
			step12Close(t, referenceFD)
			t.Fatalf("sync persistent object-ID record: %v", err)
		}
	}
	previous := make([]byte, 64)
	n, readErr := unix.Pread(referenceFD, previous, 0)
	if err := unix.Close(referenceFD); err != nil {
		t.Fatalf("close object-ID record: %v", err)
	}
	if readErr != nil {
		t.Fatalf("read persistent object-ID record: %v", readErr)
	}
	stable := strings.TrimSpace(string(previous[:n])) == objectID
	if phase == "create" {
		stable = true
	}
	t.Logf("STEP12_OBJECT_ID phase=%s device=%d inode=%d stable_across_container=%t", phase, identity.Dev, identity.Ino, stable)
	if phase == "reopen" && !stable {
		t.Log("device/inode identity changed across container recreation; do not persist this ObjectID as directory-mode replay proof")
	}
}

func step12CheckFDSocket(t *testing.T, directoryFD int, name string, allowGap bool) {
	t.Helper()
	address := fmt.Sprintf("/proc/self/fd/%d/%s", directoryFD, name)
	if len(address) >= 108 {
		t.Fatalf("FD-anchored socket path length %d exceeds sockaddr_un limit", len(address))
	}
	step12SocketRoundTrip(t, directoryFD, name, address, allowGap)
	if err := unix.Unlinkat(directoryFD, name, 0); err != nil {
		t.Fatalf("remove closed stale socket through directory FD: %v", err)
	}
	if err := unix.Fsync(directoryFD); err != nil {
		t.Fatalf("sync endpoint directory after stale socket cleanup: %v", err)
	}
	step12SocketRoundTrip(t, directoryFD, name, address, allowGap)
	if err := unix.Unlinkat(directoryFD, name, 0); err != nil {
		t.Fatalf("remove replacement socket through directory FD: %v", err)
	}
	if err := unix.Fsync(directoryFD); err != nil {
		t.Fatalf("sync endpoint directory after socket cleanup: %v", err)
	}
	t.Logf("FD-anchored endpoint path=%q length=%d; bind/dial, stale unlinkat and rebind succeeded", address, len(address))
}

func step12SocketRoundTrip(t *testing.T, directoryFD int, name, address string, allowGap bool) {
	t.Helper()
	listener, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("create Unix listener: %v", err)
	}
	oldMask := unix.Umask(0o077)
	bindErr := unix.Bind(listener, &unix.SockaddrUnix{Name: address})
	unix.Umask(oldMask)
	if bindErr != nil {
		step12Close(t, listener)
		t.Fatalf("bind FD-anchored Unix listener: %v", bindErr)
	}
	if err := unix.Fchmodat(directoryFD, name, 0o600, 0); err != nil {
		t.Logf("socket chmod-to-0600 unavailable; checking the owner-only mode created under umask 0077: %v", err)
	}
	var socketStat unix.Stat_t
	if err := unix.Fstatat(directoryFD, name, &socketStat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		step12Close(t, listener)
		t.Fatalf("inspect bound endpoint: %v", err)
	}
	if socketStat.Mode&unix.S_IFMT != unix.S_IFSOCK || socketStat.Uid != uint32(os.Geteuid()) || socketStat.Nlink != 1 {
		step12Close(t, listener)
		t.Fatalf("endpoint metadata type=%#o uid=%d nlink=%d", socketStat.Mode&unix.S_IFMT, socketStat.Uid, socketStat.Nlink)
	}
	if socketStat.Mode&0o777 != 0o600 {
		if socketStat.Mode&0o077 != 0 {
			if !allowGap {
				step12Close(t, listener)
				t.Fatalf("private endpoint mode=%#o exposes group/other access", socketStat.Mode&0o777)
			}
			t.Logf("UNSUPPORTED HOST-SHARE SEMANTIC: bound pathname socket mode=%#o exposes group/other access", socketStat.Mode&0o777)
		} else {
			t.Logf("owner-only endpoint mode=%#o is private", socketStat.Mode&0o777)
		}
	}
	if err := unix.Listen(listener, 1); err != nil {
		step12Close(t, listener)
		t.Fatalf("listen on private endpoint: %v", err)
	}
	client, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		step12Close(t, listener)
		t.Fatal(err)
	}
	if err := unix.Connect(client, &unix.SockaddrUnix{Name: address}); err != nil {
		step12Close(t, client)
		step12Close(t, listener)
		t.Fatalf("dial FD-anchored Unix endpoint: %v", err)
	}
	accepted, _, err := unix.Accept4(listener, unix.SOCK_CLOEXEC)
	if err != nil {
		step12Close(t, client)
		step12Close(t, listener)
		t.Fatalf("accept FD-anchored Unix connection: %v", err)
	}
	if _, err := unix.Write(client, []byte("x")); err != nil {
		step12Close(t, accepted)
		step12Close(t, client)
		step12Close(t, listener)
		t.Fatalf("write through Unix endpoint: %v", err)
	}
	var value [1]byte
	if n, err := unix.Read(accepted, value[:]); err != nil || n != 1 || value[0] != 'x' {
		step12Close(t, accepted)
		step12Close(t, client)
		step12Close(t, listener)
		t.Fatalf("read through Unix endpoint: n=%d value=%q error=%v", n, value, err)
	}
	for _, fd := range []int{accepted, client, listener} {
		if err := unix.Close(fd); err != nil {
			t.Errorf("close Unix endpoint descriptor: %v", err)
		}
	}
	if err := unix.Fstatat(directoryFD, name, &socketStat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		t.Fatalf("closed listener did not leave the expected stale socket path: %v", err)
	}
}

func step12CheckLongRootSocket(t *testing.T, baseFD int, allowGap bool) {
	t.Helper()
	parts := []string{"long-root"}
	for index := 0; index < 5; index++ {
		parts = append(parts, fmt.Sprintf("segment-%02d-%s", index, strings.Repeat("x", 24)))
	}
	for index := 1; index <= len(parts); index++ {
		name := filepath.Join(parts[:index]...)
		if err := unix.Mkdirat(baseFD, name, 0o700); err != nil && !errorsIsExist(err) {
			t.Fatalf("create long-root component %q: %v", name, err)
		}
	}
	longRelative := filepath.Join(parts...)
	if len(longRelative) < 108 {
		t.Fatalf("long-root relative path length=%d, expected >108", len(longRelative))
	}
	longFD, err := unix.Openat2(baseFD, longRelative, &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV,
	})
	if err != nil {
		t.Fatalf("open long root relative to the pinned directory: %v", err)
	}
	defer step12Close(t, longFD)
	if err := unix.Mkdirat(longFD, "control", 0o700); err != nil && !errorsIsExist(err) {
		t.Fatalf("create long-root control directory: %v", err)
	}
	controlFD := step12OpenDirectoryAt(t, longFD, "control")
	defer step12Close(t, controlFD)
	step12CheckFDSocket(t, controlFD, "long.sock", allowGap)
	t.Logf("long-root path length=%d; endpoint remained short via directory FD", len(filepath.Join("/", longRelative, "control")))
}

func step12OpenDirectory(t *testing.T, path string) int {
	t.Helper()
	fd, err := unix.Openat2(unix.AT_FDCWD, path, &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		t.Fatalf("open fixture directory %q: %v", path, err)
	}
	return fd
}

func step12OpenDirectoryAt(t *testing.T, parentFD int, name string) int {
	t.Helper()
	fd, err := unix.Openat2(parentFD, name, &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV,
	})
	if err != nil {
		t.Fatalf("open fixture directory %q: %v", name, err)
	}
	return fd
}

func step12CheckModeOwner(t *testing.T, fd int, owner int, mode uint32, label string) {
	t.Helper()
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		t.Fatal(err)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != uint32(owner) || stat.Mode&0o7777 != mode {
		t.Fatalf("%s metadata uid=%d mode=%#o; want uid=%d mode=%#o", label, stat.Uid, stat.Mode&0o7777, owner, mode)
	}
}

func step12Close(t *testing.T, fd int) {
	t.Helper()
	if err := unix.Close(fd); err != nil {
		t.Errorf("close fixture descriptor: %v", err)
	}
}

func errorsIs(err, target error) bool { return errors.Is(err, target) }

func errorsIsAny(err error, targets ...error) bool {
	for _, target := range targets {
		if errorsIs(err, target) {
			return true
		}
	}
	return false
}

func errorsIsExist(err error) bool { return errorsIs(err, unix.EEXIST) }
