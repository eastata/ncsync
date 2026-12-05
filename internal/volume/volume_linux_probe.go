//go:build linux

package volume

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

var socketProbeUmask sync.Mutex

// probeDirectoryCapabilities exercises the mutating filesystem operations
// required by directory mode. It removes only the exact artifacts it created,
// and leaves evidence in place whenever an operation fails.
func probeDirectoryCapabilities(rootPath string, controlFD int) (retErr error) {
	return probeDirectoryCapabilitiesWithHook(rootPath, controlFD, nil)
}

// probeDirectoryCapabilitiesWithHook exposes durable probe boundaries to tests
// so a simulated interruption can verify that enrollment preserves evidence.
func probeDirectoryCapabilitiesWithHook(
	rootPath string,
	controlFD int,
	afterScratchDirectory func() error,
) (retErr error) {
	if err := probeDirectoryLockConflict(rootPath); err != nil {
		return err
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fmt.Errorf("create directory capability probe name: %w", err)
	}
	name := ".probe-" + base64.RawURLEncoding.EncodeToString(nonce[:])
	if err := unix.Mkdirat(controlFD, name, 0o700); err != nil {
		return fmt.Errorf("create private capability probe directory: %w", err)
	}
	if err := unix.Fsync(controlFD); err != nil {
		return fmt.Errorf("sync control directory after probe creation: %w", err)
	}
	if afterScratchDirectory != nil {
		if err := afterScratchDirectory(); err != nil {
			return fmt.Errorf("probe interrupted after durable scratch-directory creation: %w", err)
		}
	}
	scratchFD, err := unix.Openat2(controlFD, name, &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Resolve: openResolveBeneath,
	})
	if err != nil {
		return fmt.Errorf("open private capability probe directory: %w", err)
	}
	scratch := os.NewFile(uintptr(scratchFD), name)
	defer func() {
		if scratch != nil {
			retErr = errors.Join(retErr, scratch.Close())
		}
	}()
	if err := verifyOwnedDirectory(scratch, true); err != nil {
		return err
	}

	var payload [48]byte
	if _, err := rand.Read(payload[:]); err != nil {
		return fmt.Errorf("create capability probe data: %w", err)
	}
	fileFD, err := unix.Openat2(scratchFD, "before", &unix.OpenHow{
		Flags: uint64(unix.O_CREAT | unix.O_EXCL | unix.O_RDWR | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Mode:  0o600,
	})
	if err != nil {
		return fmt.Errorf("create private capability probe file: %w", err)
	}
	file := os.NewFile(uintptr(fileFD), "before")
	if err := unix.Fchmod(fileFD, privateFileMode); err != nil {
		return errors.Join(fmt.Errorf("set capability probe file permissions: %w", err), file.Close())
	}
	if err := verifyPrivateRegularFile(fileFD); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := unix.Fsync(scratchFD); err != nil {
		return errors.Join(fmt.Errorf("sync probe directory after file creation: %w", err), file.Close())
	}
	writeErr := pwriteExact(fileFD, payload[:], 0)
	if writeErr == nil {
		writeErr = pwriteExact(fileFD, []byte("offset-check"), 97)
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if writeErr != nil {
		return fmt.Errorf("write and sync capability probe data: %w", errors.Join(writeErr, file.Close()))
	}
	var first [48]byte
	n, readErr := unix.Pread(fileFD, first[:], 0)
	var tail [12]byte
	tailN, tailErr := unix.Pread(fileFD, tail[:], 97)
	if readErr != nil || tailErr != nil || n != len(first) || tailN != len(tail) ||
		!bytes.Equal(first[:], payload[:]) || string(tail[:]) != "offset-check" {
		return fmt.Errorf("verify random-access capability probe: %w", errors.Join(readErr, tailErr, file.Close()))
	}
	fileIdentity, idErr := identityFromFD(fileFD)
	closeErr := file.Close()
	if err := errors.Join(idErr, closeErr); err != nil {
		return fmt.Errorf("close capability probe file: %w", err)
	}
	if err := unix.Renameat2(scratchFD, "before", scratchFD, "after", unix.RENAME_NOREPLACE); err != nil {
		return fmt.Errorf("atomically rename capability probe file: %w", err)
	}
	if err := unix.Fsync(scratchFD); err != nil {
		return fmt.Errorf("sync capability probe directory after rename: %w", err)
	}
	renamedFD, err := unix.Openat2(scratchFD, "after", &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Resolve: openResolveBeneath,
	})
	if err != nil {
		return fmt.Errorf("reopen renamed capability probe file: %w", err)
	}
	var renamed [48]byte
	n, readErr = unix.Pread(renamedFD, renamed[:], 0)
	renamedIdentity, idErr := identityFromFD(renamedFD)
	closeErr = unix.Close(renamedFD)
	if err := errors.Join(readErr, idErr, closeErr); err != nil {
		return fmt.Errorf("verify renamed capability probe file: %w", err)
	}
	if n != len(renamed) || !bytes.Equal(renamed[:], payload[:]) || renamedIdentity != fileIdentity {
		return errors.New("renamed capability probe file changed bytes or object identity")
	}
	if err := unix.Unlinkat(scratchFD, "after", 0); err != nil {
		return fmt.Errorf("remove capability probe file: %w", err)
	}
	if err := unix.Fsync(scratchFD); err != nil {
		return fmt.Errorf("sync capability probe directory after file removal: %w", err)
	}
	if err := scratch.Close(); err != nil {
		return fmt.Errorf("close capability probe directory: %w", err)
	}
	scratch = nil
	if err := unix.Unlinkat(controlFD, name, unix.AT_REMOVEDIR); err != nil {
		return fmt.Errorf("remove capability probe directory: %w", err)
	}
	if err := unix.Fsync(controlFD); err != nil {
		return fmt.Errorf("sync control directory after probe cleanup: %w", err)
	}
	if err := probePrivateSocket(controlFD); err != nil {
		return err
	}
	return nil
}

func probeDirectoryLockConflict(rootPath string) error {
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate lock-probe helper process: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var command *exec.Cmd
	if strings.HasSuffix(filepath.Base(executable), ".test") {
		command = exec.CommandContext(ctx, executable, "-test.run=^TestDirectoryLockProbeHelper$")
		command.Env = append(os.Environ(), "NCSYNC_DIRECTORY_LOCK_PROBE_ROOT="+rootPath)
	} else {
		command = exec.CommandContext(ctx, executable, "__ncsync-lock-probe", rootPath)
		command.Env = os.Environ()
	}
	if _, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("directory lock did not exclude a separate process: %w", err)
	}
	return nil
}

// RunDirectoryLockProbeHelper is the private subprocess entry point used by
// the enrollment capability probe. It succeeds only when another process holds
// the permanent lock and this process is denied nonblocking acquisition.
func RunDirectoryLockProbeHelper(rootPath string) error {
	root, err := openDirectoryRoot(rootPath)
	if err != nil {
		return err
	}
	defer root.Close()
	lock, err := openDirectoryLock(int(root.Fd()), false)
	if errors.Is(err, ErrLocked) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.Join(errors.New("separate process acquired the held directory lock"), lock.Close())
}

func probePrivateSocket(controlFD int) (retErr error) {
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fmt.Errorf("create private socket probe name: %w", err)
	}
	name := ".socket-probe-" + base64.RawURLEncoding.EncodeToString(nonce[:])
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("create capability probe socket: %w", err)
	}
	defer func() {
		if fd >= 0 {
			retErr = errors.Join(retErr, unix.Close(fd))
		}
	}()
	address := fmt.Sprintf("/proc/self/fd/%d/%s", controlFD, name)
	socketProbeUmask.Lock()
	oldMask := unix.Umask(0o077)
	bindErr := unix.Bind(fd, &unix.SockaddrUnix{Name: address})
	unix.Umask(oldMask)
	socketProbeUmask.Unlock()
	if bindErr != nil {
		return fmt.Errorf("bind private FD-anchored capability probe socket: %w", bindErr)
	}
	if err := unix.Fsync(controlFD); err != nil {
		return fmt.Errorf("sync control directory after socket probe creation: %w", err)
	}
	var created unix.Stat_t
	if err := unix.Fstatat(controlFD, name, &created, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("inspect private capability probe socket: %w", err)
	}
	if created.Mode&unix.S_IFMT != unix.S_IFSOCK || created.Uid != uint32(os.Geteuid()) ||
		created.Nlink != 1 || created.Mode&0o700 != 0o700 || created.Mode&0o077 != 0 {
		return fmt.Errorf("%w: capability probe socket is not owner-only", ErrIdentity)
	}
	if err := unix.Close(fd); err != nil {
		fd = -1
		return fmt.Errorf("close capability probe socket: %w", err)
	}
	fd = -1
	var current unix.Stat_t
	if err := unix.Fstatat(controlFD, name, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("recheck capability probe socket before cleanup: %w", err)
	}
	if current.Mode&unix.S_IFMT != unix.S_IFSOCK || current.Uid != uint32(os.Geteuid()) ||
		current.Dev != created.Dev || current.Ino != created.Ino {
		return fmt.Errorf("%w: capability probe socket changed before cleanup", ErrIdentity)
	}
	if err := unix.Unlinkat(controlFD, name, 0); err != nil {
		return fmt.Errorf("remove capability probe socket: %w", err)
	}
	if err := unix.Fsync(controlFD); err != nil {
		return fmt.Errorf("sync control directory after socket probe cleanup: %w", err)
	}
	return nil
}

func pwriteExact(fd int, data []byte, offset int64) error {
	for len(data) > 0 {
		n, err := unix.Pwrite(fd, data, offset)
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("short write: %w", unix.EIO)
		}
		data = data[n:]
		offset += int64(n)
	}
	return nil
}
