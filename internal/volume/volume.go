// Package volume proves the configured service volume before enrollment or
// persistent-state access. Platform implementations fail closed when they
// cannot provide the required mount and relative-access guarantees.
package volume

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"path/filepath"

	"ncsync/internal/config"
)

var (
	ErrIdentity        = errors.New("volume identity could not be verified")
	ErrNotEnrolled     = errors.New("volume is not enrolled")
	ErrUnsupported     = errors.New("volume guard is unsupported on this platform")
	ErrUnsupportedMode = errors.New("storage mode is not supported by runtime operations")
	ErrLocked          = errors.New("volume is already held by another writer")
)

// MirrorDescriptor is the already-enrolled, independently validated source and
// stable volume binding. It excludes credentials and transient Linux mount IDs.
type MirrorDescriptor struct {
	Version       int
	SchemaVersion int
	PolicyVersion int
	Mode          config.StorageMode
	MirrorID      string
	SourceURL     string
	Account       string
	RemoteRoot    string
	MountRoot     string
	Filesystem    string
	MountSource   string
}

// Capacity is an advisory snapshot from the verified service volume. Quotas,
// concurrent host writers and filesystem reservation policies can make it
// inaccurate; callers must still handle write-time ENOSPC and quota errors.
type Capacity struct {
	AvailableBytes  int64
	AvailableInodes int64
}

// ObjectID identifies one opened filesystem object for journal replay. It is
// meaningful only within the independently verified volume identity.
type ObjectID struct {
	Device uint64
	Inode  uint64
}

// DirectoryEntry is one name returned by a guarded bounded directory read.
// Cookie can be persisted and supplied to the next page on Linux filesystems.
type DirectoryEntry struct {
	Name   string
	Cookie int64
}

// Check verifies the configured storage and durable enrollment descriptor
// without creating artifacts or modifying persistent data. Directory mode
// opens the existing permanent lock and never creates it.
func Check(generation config.Generation) error {
	if generation.Storage().Mode == config.StorageModeDirectory {
		return checkDirectoryVolume(generation)
	}
	if err := requireDedicatedMode(generation); err != nil {
		return err
	}
	return checkVolume(generation)
}

// Enroll explicitly binds an empty mirror/control namespace to the configured
// remote source and selected storage identity.
func Enroll(generation config.Generation) error {
	if generation.Storage().Mode == config.StorageModeDirectory {
		return enrollDirectoryStorage(generation)
	}
	if err := requireDedicatedMode(generation); err != nil {
		return err
	}
	return enrollVolume(generation)
}

func requireDedicatedMode(generation config.Generation) error {
	if generation.Storage().Mode != config.StorageModeDedicated {
		return fmt.Errorf("%w: operation requires dedicated storage mode", ErrUnsupportedMode)
	}
	return nil
}

// StatusSocketPath returns the bounded local status endpoint associated with
// this configured service volume. It contains no source URL, account or secret.
func StatusSocketPath(generation config.Generation) (string, error) {
	if err := requireDedicatedMode(generation); err != nil {
		return "", err
	}
	volume := generation.Volume()
	if volume.Root == "" || volume.Identity == "" {
		return "", fmt.Errorf("status endpoint requires a configured volume identity")
	}
	key := sha256.Sum256([]byte(filepath.Clean(volume.Root) + "\x00" + volume.Identity))
	return filepath.Join("/run/lock/ncsync", "status-"+hex.EncodeToString(key[:16])+".sock"), nil
}

// ListenDirectoryStatusEndpoint binds a private status socket beneath the
// already-validated control directory. The returned cleanup closes the listener
// and removes only the socket created by this call.
func ListenDirectoryStatusEndpoint(guard *Guard) (net.Listener, func() error, error) {
	return listenDirectoryStatusEndpoint(guard)
}

// DialDirectoryStatusEndpoint connects to the configured directory's private
// status socket without acquiring its writer lock or creating persistent state.
func DialDirectoryStatusEndpoint(ctx context.Context, generation config.Generation) (net.Conn, error) {
	return dialDirectoryStatusEndpoint(ctx, generation)
}

// ListenStatusSocket creates a protected filesystem-path endpoint under a
// process-serialized owner-only umask.
func ListenStatusSocket(path string) (net.Listener, error) {
	return listenStatusSocket(path)
}
