//go:build !linux

package volume

import (
	"context"
	"net"
	"os"
	"time"

	"ncsync/internal/config"
)

type Guard struct{}

type File struct{}

func Open(config.Generation) (*Guard, error) {
	return nil, ErrUnsupported
}

func (*Guard) Close() error { return ErrUnsupported }

func listenDirectoryStatusEndpoint(*Guard) (net.Listener, func() error, error) {
	return nil, nil, ErrUnsupported
}

func dialDirectoryStatusEndpoint(context.Context, config.Generation) (net.Conn, error) {
	return nil, ErrUnsupported
}

func listenStatusSocket(path string) (net.Listener, error) {
	return net.Listen("unix", path)
}

func (*Guard) Revalidate() error { return ErrUnsupported }

func (*Guard) EnrolledMirror() (MirrorDescriptor, error) { return MirrorDescriptor{}, ErrUnsupported }

func (*Guard) Capacity() (Capacity, error) { return Capacity{}, ErrUnsupported }

func (*Guard) EnsurePrivateDirectory(string) error { return ErrUnsupported }

func (*Guard) OpenPrivateDirectory(string) (*File, error) { return nil, ErrUnsupported }

func (*Guard) OpenFile(string, int, os.FileMode) (*File, error) {
	return nil, ErrUnsupported
}

func (*Guard) OpenRetiredObject(string) (*File, error) { return nil, ErrUnsupported }

func (*File) Read([]byte) (int, error) { return 0, ErrUnsupported }

func (*File) Write([]byte) (int, error) { return 0, ErrUnsupported }

func (*File) ReadAt([]byte, int64) (int, error) { return 0, ErrUnsupported }

func (*File) WriteAt([]byte, int64) (int, error) { return 0, ErrUnsupported }

func (*File) Seek(int64, int) (int64, error) { return 0, ErrUnsupported }

func (*File) Sync() error { return ErrUnsupported }

func (*File) Truncate(int64) error { return ErrUnsupported }

func (*File) Stat() (os.FileInfo, error) { return nil, ErrUnsupported }

func (*File) Identity() (ObjectID, error) { return ObjectID{}, ErrUnsupported }

func (*File) Chmod(os.FileMode) error { return ErrUnsupported }

func (*File) Chtimes(time.Time, time.Time) error { return ErrUnsupported }

func (*File) ReadDir(int) ([]os.DirEntry, error) { return nil, ErrUnsupported }

func (*File) ReadDirPage(int64, int) ([]DirectoryEntry, int64, bool, error) {
	return nil, 0, false, ErrUnsupported
}

func (*File) Name() string { return "" }

func (*File) Close() error { return ErrUnsupported }

func (*Guard) Mkdir(string, os.FileMode) error { return ErrUnsupported }

func (*Guard) Rename(string, string) error { return ErrUnsupported }

func (*Guard) Remove(string) error { return ErrUnsupported }

func (*Guard) RemoveDirectory(string) error { return ErrUnsupported }

func (*Guard) SyncDirectory(string) error { return ErrUnsupported }

func checkVolume(config.Generation) error {
	return ErrUnsupported
}

func checkDirectoryVolume(config.Generation) error {
	return ErrUnsupported
}

func RunDirectoryLockProbeHelper(string) error {
	return ErrUnsupported
}

func enrollVolume(config.Generation) error {
	return ErrUnsupported
}

func enrollDirectoryStorage(config.Generation) error {
	return ErrUnsupported
}
