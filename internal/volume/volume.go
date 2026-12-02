// Package volume proves the configured service volume before enrollment or
// persistent-state access. Platform implementations fail closed when they
// cannot provide the required mount and relative-access guarantees.
package volume

import (
	"errors"

	"ncsync/internal/config"
)

var (
	ErrIdentity    = errors.New("volume identity could not be verified")
	ErrNotEnrolled = errors.New("volume is not enrolled")
	ErrUnsupported = errors.New("volume guard is unsupported on this platform")
	ErrLocked      = errors.New("volume is already held by another writer")
)

// MirrorDescriptor is the already-enrolled, independently validated source and
// stable volume binding. It excludes credentials and transient Linux mount IDs.
type MirrorDescriptor struct {
	Version       int
	SchemaVersion int
	PolicyVersion int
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

// Check verifies the mounted volume and its durable enrollment descriptor. It
// does not create directories, acquire a writer lock, or modify the volume.
func Check(generation config.Generation) error {
	return checkVolume(generation)
}

// Enroll explicitly binds an empty mirror/control namespace to the configured
// remote source and independently provisioned expected volume identity.
func Enroll(generation config.Generation) error {
	return enrollVolume(generation)
}
