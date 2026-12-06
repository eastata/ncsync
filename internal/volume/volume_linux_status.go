//go:build linux

package volume

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/config"
)

const statusSocketName = "status.sock"

var statusUmaskMu sync.Mutex

// ListenDirectoryStatusEndpoint binds a private FD-anchored control socket.
// Cleanup removes only the socket created by this call.
func ListenDirectoryStatusEndpoint(guard *Guard) (net.Listener, func() error, error) {
	if guard == nil {
		return nil, nil, fmt.Errorf("%w: status endpoint requires an open directory guard", ErrIdentity)
	}
	guard.mu.Lock()
	if err := guard.revalidateLocked(); err != nil {
		guard.mu.Unlock()
		return nil, nil, err
	}
	control, err := guard.openDirectory("control")
	if err == nil {
		err = verifyOwnedDirectory(control, true)
	}
	if err == nil {
		err = guard.revalidateLocked()
	}
	guard.mu.Unlock()
	if err != nil {
		if control != nil {
			err = errors.Join(err, control.Close())
		}
		return nil, nil, fmt.Errorf("open validated status control directory: %w", err)
	}

	controlFD := int(control.Fd())
	address := fmt.Sprintf("/proc/self/fd/%d/%s", controlFD, statusSocketName)
	if err := removeStaleStatusSocket(controlFD, address); err != nil {
		return nil, nil, errors.Join(err, control.Close())
	}

	socketFD, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("create directory status socket: %w", err), control.Close())
	}
	socketFile := os.NewFile(uintptr(socketFD), statusSocketName)
	statusUmaskMu.Lock()
	oldMask := unix.Umask(0o077)
	bindErr := unix.Bind(socketFD, &unix.SockaddrUnix{Name: address})
	unix.Umask(oldMask)
	statusUmaskMu.Unlock()
	if bindErr != nil {
		return nil, nil, errors.Join(fmt.Errorf("bind directory status socket: %w", bindErr), socketFile.Close(), control.Close())
	}
	if err := verifyStatusSocket(controlFD, statusSocketName); err != nil {
		return nil, nil, errors.Join(err, socketFile.Close(), unlinkStatusSocket(controlFD, statusSocketName), control.Close())
	}
	if err := unix.Listen(socketFD, 16); err != nil {
		return nil, nil, errors.Join(fmt.Errorf("listen on directory status socket: %w", err), socketFile.Close(), unlinkStatusSocket(controlFD, statusSocketName), control.Close())
	}
	listener, err := net.FileListener(socketFile)
	closeSocketErr := socketFile.Close()
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("wrap directory status socket: %w", err), closeSocketErr, unlinkStatusSocket(controlFD, statusSocketName), control.Close())
	}
	if closeSocketErr != nil {
		return nil, nil, errors.Join(closeSocketErr, listener.Close(), unlinkStatusSocket(controlFD, statusSocketName), control.Close())
	}
	if unixListener, ok := listener.(*net.UnixListener); ok {
		unixListener.SetUnlinkOnClose(false)
	}
	var bound unix.Stat_t
	if err := unix.Fstatat(controlFD, statusSocketName, &bound, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return nil, nil, errors.Join(fmt.Errorf("record directory status socket identity: %w", err), listener.Close(), control.Close())
	}
	cleanup := func() error {
		closeErr := listener.Close()
		if errors.Is(closeErr, net.ErrClosed) {
			closeErr = nil
		}
		removeErr := unlinkStatusSocketIfIdentity(controlFD, statusSocketName, bound)
		return errors.Join(closeErr, removeErr, control.Close())
	}
	return listener, cleanup, nil
}

func removeStaleStatusSocket(controlFD int, address string) error {
	var existing unix.Stat_t
	if err := unix.Fstatat(controlFD, statusSocketName, &existing, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return fmt.Errorf("inspect existing directory status endpoint: %w", err)
	}
	if !validStatusSocketStat(&existing) {
		return fmt.Errorf("%w: status endpoint name is not a private service-owned socket", ErrIdentity)
	}
	connection, dialErr := net.DialTimeout("unix", address, 200*time.Millisecond)
	if dialErr == nil {
		_ = connection.Close()
		return errors.New("directory status endpoint is already active")
	}
	return unlinkStatusSocketIfIdentity(controlFD, statusSocketName, existing)
}

func verifyStatusSocket(controlFD int, name string) error {
	var stat unix.Stat_t
	if err := unix.Fstatat(controlFD, name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("inspect created directory status socket: %w", err)
	}
	if !validStatusSocketStat(&stat) {
		return fmt.Errorf("%w: created status socket is not private and service-owned", ErrIdentity)
	}
	return nil
}

func validStatusSocketStat(stat *unix.Stat_t) bool {
	return stat.Mode&unix.S_IFMT == unix.S_IFSOCK &&
		stat.Uid == uint32(os.Geteuid()) && stat.Nlink == 1 && stat.Mode&0o077 == 0
}

func unlinkStatusSocket(controlFD int, name string) error {
	var stat unix.Stat_t
	if err := unix.Fstatat(controlFD, name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return err
	}
	return unlinkStatusSocketIfIdentity(controlFD, name, stat)
}

func unlinkStatusSocketIfIdentity(controlFD int, name string, expected unix.Stat_t) error {
	var current unix.Stat_t
	if err := unix.Fstatat(controlFD, name, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return fmt.Errorf("reinspect directory status socket before unlink: %w", err)
	}
	if !validStatusSocketStat(&current) || current.Dev != expected.Dev || current.Ino != expected.Ino {
		return fmt.Errorf("%w: directory status socket changed before cleanup", ErrIdentity)
	}
	if err := unix.Unlinkat(controlFD, name, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("remove directory status socket: %w", err)
	}
	return nil
}

// DialDirectoryStatusEndpoint connects without acquiring the writer lock or
// creating persistent state.
func DialDirectoryStatusEndpoint(ctx context.Context, generation config.Generation) (connection net.Conn, retErr error) {
	storage := generation.Storage()
	root, err := openDirectoryRoot(storage.Root)
	if err != nil {
		return nil, err
	}
	defer func() {
		retErr = errors.Join(retErr, root.Close())
		if retErr != nil && connection != nil {
			retErr = errors.Join(retErr, connection.Close())
			connection = nil
		}
	}()
	controlFD, err := unix.Openat2(int(root.Fd()), "control", &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: openResolveBeneath,
	})
	if err != nil {
		return nil, fmt.Errorf("open directory status control namespace: %w", err)
	}
	control := os.NewFile(uintptr(controlFD), "control")
	defer func() { retErr = errors.Join(retErr, control.Close()) }()
	if err := verifyOwnedDirectory(control, true); err != nil {
		return nil, err
	}
	descriptor, err := readDescriptor(control)
	if err != nil {
		return nil, fmt.Errorf("verify directory status enrollment: %w", err)
	}
	if !descriptorMatches(descriptor, generation) {
		return nil, fmt.Errorf("%w: directory status enrollment differs from configuration", ErrIdentity)
	}
	if err := verifyStatusSocket(controlFD, statusSocketName); err != nil {
		return nil, err
	}
	address := fmt.Sprintf("/proc/self/fd/%d/%s", controlFD, statusSocketName)
	connection, err = (&net.Dialer{Timeout: 500 * time.Millisecond}).DialContext(ctx, "unix", address)
	if err != nil {
		return nil, fmt.Errorf("dial directory status endpoint: %w", err)
	}
	return connection, nil
}
