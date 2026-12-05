//go:build linux

package volume

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
	"ncsync/internal/config"
)

const directoryLockName = ".ncsync.lock"

type directoryRootPolicy struct{}

// openDirectorySessionForEnrollment is the only directory-session entry point
// allowed to create the permanent root lock.
func openDirectorySessionForEnrollment(generation config.Generation) (*Guard, error) {
	return openDirectorySession(generation, true)
}

// enrollDirectoryStorage provides the explicit directory-mode enrollment path.
func enrollDirectoryStorage(generation config.Generation) error {
	guard, err := openDirectorySessionForEnrollment(generation)
	if err != nil {
		return err
	}
	return errors.Join(guard.enroll(generation), guard.Close())
}

// openDirectorySessionExisting opens a runtime/offline directory session and
// refuses to create a missing lock or any other root-level artifact.
func openDirectorySessionExisting(generation config.Generation) (*Guard, error) {
	return openDirectorySession(generation, false)
}

func openDirectorySession(generation config.Generation, createLock bool) (*Guard, error) {
	storage := generation.Storage()
	if storage.Mode != config.StorageModeDirectory {
		return nil, fmt.Errorf("%w: directory session requires directory storage mode", ErrUnsupportedMode)
	}
	rootPath := filepath.Clean(storage.Root)
	if rootPath == "." || rootPath == string(filepath.Separator) || !filepath.IsAbs(rootPath) {
		return nil, fmt.Errorf("%w: configured directory root is invalid", ErrIdentity)
	}
	rootFD, err := openDirectoryRoot(rootPath)
	if err != nil {
		return nil, err
	}
	rootIdentity, err := identityFromFD(int(rootFD.Fd()))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("inspect configured directory root: %w", err), rootFD.Close())
	}
	guard := &Guard{
		rootFD:           rootFD,
		rootPath:         rootPath,
		rootIdentity:     rootIdentity,
		generation:       generation,
		policy:           directoryRootPolicy{},
		sessionValidated: true,
	}
	guard.lockFD, err = openDirectoryLock(int(rootFD.Fd()), createLock)
	if err != nil {
		return nil, errors.Join(err, guard.Close())
	}
	guard.lockIdentity, err = identityFromFD(int(guard.lockFD.Fd()))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("inspect directory writer lock: %w", err), guard.Close())
	}
	guard.writerExclusionHeld = true
	if err := guard.Revalidate(); err != nil {
		return nil, errors.Join(err, guard.Close())
	}
	return guard, nil
}

func openDirectoryRoot(root string) (*os.File, error) {
	fd, err := unix.Openat2(unix.AT_FDCWD, root, &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.E2BIG) {
			return nil, fmt.Errorf("%w: Linux openat2 is required for directory roots", ErrUnsupported)
		}
		return nil, fmt.Errorf("%w: cannot open configured directory root without following links", ErrIdentity)
	}
	file := os.NewFile(uintptr(fd), root)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return nil, errors.Join(fmt.Errorf("inspect configured directory root: %w", err), file.Close())
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		return nil, errors.Join(fmt.Errorf("%w: configured directory root is not a directory", ErrIdentity), file.Close())
	}
	return file, nil
}

func openDirectoryLock(rootFD int, create bool) (*os.File, error) {
	flags := uint64(unix.O_RDWR | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK)
	open := func(flags uint64) (int, error) {
		mode := uint64(0)
		if flags&unix.O_CREAT != 0 {
			mode = 0o600
		}
		return unix.Openat2(rootFD, directoryLockName, &unix.OpenHow{
			Flags:   flags,
			Mode:    mode,
			Resolve: openResolveBeneath,
		})
	}
	fd, err := -1, error(nil)
	if create {
		fd, err = open(flags | unix.O_CREAT | unix.O_EXCL)
		if errors.Is(err, unix.EEXIST) {
			fd, err = open(flags)
		}
	} else {
		fd, err = open(flags)
	}
	if err != nil {
		if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.E2BIG) {
			return nil, fmt.Errorf("%w: Linux openat2 is required for the directory lock", ErrUnsupported)
		}
		if errors.Is(err, unix.ENOENT) {
			return nil, fmt.Errorf("%w: permanent directory lock is missing", ErrIdentity)
		}
		return nil, fmt.Errorf("open permanent directory writer lock: %w", err)
	}
	lock := os.NewFile(uintptr(fd), directoryLockName)
	if err := validateDirectoryLockFD(fd); err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, errors.Join(ErrLocked, lock.Close())
		}
		return nil, errors.Join(fmt.Errorf("lock allocated directory: %w", err), lock.Close())
	}
	if err := validateDirectoryLockEntry(rootFD, fd, ObjectID{}); err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	return lock, nil
}

func validateDirectoryLockFD(fd int) error {
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return fmt.Errorf("inspect permanent directory lock: %w", err)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 || stat.Mode&0o777 != 0o600 {
		return fmt.Errorf("%w: permanent directory lock must be a service-owned regular 0600 file with one link", ErrIdentity)
	}
	return nil
}

func validateDirectoryLockEntry(rootFD, lockFD int, expected ObjectID) error {
	if err := validateDirectoryLockFD(lockFD); err != nil {
		return err
	}
	opened, err := identityFromFD(lockFD)
	if err != nil {
		return fmt.Errorf("inspect opened directory lock identity: %w", err)
	}
	if expected != (ObjectID{}) && opened != expected {
		return fmt.Errorf("%w: permanent directory lock handle changed", ErrIdentity)
	}
	var entry unix.Stat_t
	if err := unix.Fstatat(rootFD, directoryLockName, &entry, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("%w: permanent directory lock path is unavailable", ErrIdentity)
	}
	if entry.Mode&unix.S_IFMT != unix.S_IFREG || entry.Uid != uint32(os.Geteuid()) || entry.Nlink != 1 || entry.Mode&0o777 != 0o600 {
		return fmt.Errorf("%w: permanent directory lock path is not a private service-owned regular file", ErrIdentity)
	}
	if opened != (ObjectID{Device: uint64(entry.Dev), Inode: entry.Ino}) {
		return fmt.Errorf("%w: permanent directory lock path no longer names its held handle", ErrIdentity)
	}
	return nil
}

func identityFromFD(fd int) (ObjectID, error) {
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return ObjectID{}, err
	}
	return ObjectID{Device: uint64(stat.Dev), Inode: stat.Ino}, nil
}

func (directoryRootPolicy) revalidateRoot(g *Guard) error {
	fresh, err := openDirectoryRoot(g.rootPath)
	if err != nil {
		return err
	}
	freshIdentity, statErr := identityFromFD(int(fresh.Fd()))
	closeErr := fresh.Close()
	if err := errors.Join(statErr, closeErr); err != nil {
		return fmt.Errorf("revalidate configured directory root: %w", err)
	}
	if freshIdentity != g.rootIdentity {
		return fmt.Errorf("%w: configured directory root was replaced; a fresh session is required", ErrIdentity)
	}
	if g.rootFD == nil || g.lockFD == nil {
		return fmt.Errorf("%w: directory session handles are closed", ErrIdentity)
	}
	if err := validateDirectoryLockEntry(int(g.rootFD.Fd()), int(g.lockFD.Fd()), g.lockIdentity); err != nil {
		return err
	}
	return nil
}
