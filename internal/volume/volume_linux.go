//go:build linux

package volume

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/config"
)

const (
	lockDirectory      = "/run/lock/ncsync"
	maxMountInfoBytes  = 16 << 20
	maxDescriptorBytes = 16 << 10
	descriptorFile     = "mirror.json"
	descriptorVersion  = 1
	descriptorSchema   = 1
	descriptorPolicy   = 1
	openResolveBeneath = unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV
	statxMountAndType  = unix.STATX_MNT_ID | unix.STATX_TYPE
	privateControlMode = 0o700
	publicMirrorMode   = 0o755
	privateFileMode    = 0o600
)

type mountInfo struct {
	id     uint64
	major  uint32
	minor  uint32
	root   string
	point  string
	fstype string
	source string
}

type expectedIdentity struct {
	major  uint32
	minor  uint32
	root   string
	fstype string
	source string
}

type descriptor struct {
	Version       int    `json:"version"`
	SchemaVersion int    `json:"schema_version"`
	PolicyVersion int    `json:"policy_version"`
	MirrorID      string `json:"mirror_id"`
	SourceURL     string `json:"source_url"`
	Account       string `json:"account"`
	RemoteRoot    string `json:"remote_root"`
	MountRoot     string `json:"mount_root"`
	Filesystem    string `json:"filesystem"`
	MountSource   string `json:"mount_source"`
}

type Guard struct {
	mu         sync.Mutex
	rootFD     *os.File
	lockFD     *os.File
	rootPath   string
	expected   string
	generation config.Generation
	mount      mountInfo
	revoked    error
	files      map[*File]struct{}
}

// File is a root-confined file handle. Each operation revalidates the mounted
// volume; detected uncertainty revokes this handle and the parent guard.
type File struct {
	mu     sync.Mutex
	guard  *Guard
	file   *os.File
	name   string
	closed bool
}

// Close releases the retained root and filesystem-wide writer lock handles.
func (g *Guard) Close() error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	var errs []error
	files := make([]*File, 0, len(g.files))
	for file := range g.files {
		files = append(files, file)
		delete(g.files, file)
	}
	g.revoked = fmt.Errorf("%w: volume guard is closed", ErrIdentity)
	if g.rootFD != nil {
		root := g.rootFD
		g.rootFD = nil
		errs = append(errs, root.Close())
	}
	if g.lockFD != nil {
		lock := g.lockFD
		g.lockFD = nil
		errs = append(errs, lock.Close())
	}
	g.mu.Unlock()
	for _, file := range files {
		file.mu.Lock()
		if !file.closed {
			file.closed = true
			errs = append(errs, file.file.Close())
		}
		file.mu.Unlock()
	}
	return errors.Join(errs...)
}

func checkVolume(generation config.Generation) error {
	rootFD, mounted, err := openVerifiedRoot(generation)
	if err != nil {
		return err
	}
	guard := &Guard{rootFD: rootFD, rootPath: generation.Volume().Root, expected: generation.Volume().Identity, generation: generation, mount: mounted}
	err = guard.checkDescriptor(generation)
	return errors.Join(err, guard.Close())
}

func enrollVolume(generation config.Generation) error {
	return enrollWithLockDirectory(generation, lockDirectory)
}

// Open proves the current mount, descriptor and exclusive filesystem lock
// before returning the mutation capability used by later runtime components.
func Open(generation config.Generation) (*Guard, error) {
	return openWithLockDirectory(generation, lockDirectory)
}

func openWithLockDirectory(generation config.Generation, directory string) (*Guard, error) {
	rootFD, mounted, err := openVerifiedRoot(generation)
	if err != nil {
		return nil, err
	}
	guard := &Guard{rootFD: rootFD, rootPath: generation.Volume().Root, expected: generation.Volume().Identity, generation: generation, mount: mounted}
	guard.lockFD, err = acquireVolumeLock(directory, mounted.major, mounted.minor)
	if err != nil {
		return nil, errors.Join(err, guard.Close())
	}
	if err := guard.Revalidate(); err != nil {
		return nil, errors.Join(err, guard.Close())
	}
	if err := guard.checkDescriptor(generation); err != nil {
		return nil, errors.Join(err, guard.Close())
	}
	return guard, nil
}

func enrollWithLockDirectory(generation config.Generation, directory string) error {
	rootFD, mounted, err := openVerifiedRoot(generation)
	if err != nil {
		return err
	}
	guard := &Guard{rootFD: rootFD, rootPath: generation.Volume().Root, expected: generation.Volume().Identity, generation: generation, mount: mounted}
	guard.lockFD, err = acquireVolumeLock(directory, mounted.major, mounted.minor)
	if err != nil {
		return errors.Join(err, guard.Close())
	}
	if err := guard.Revalidate(); err != nil {
		return errors.Join(err, guard.Close())
	}
	return errors.Join(guard.enroll(generation), guard.Close())
}

func openVerifiedRoot(generation config.Generation) (*os.File, mountInfo, error) {
	volumeConfig := generation.Volume()
	root := filepath.Clean(volumeConfig.Root)
	if root == "." || root == "/" || !filepath.IsAbs(root) || strings.TrimSpace(volumeConfig.Identity) == "" {
		return nil, mountInfo{}, fmt.Errorf("%w: configured root or expected identity is invalid", ErrIdentity)
	}
	mounts, err := readMountInfo()
	if err != nil {
		return nil, mountInfo{}, fmt.Errorf("%w: Linux mount table cannot be verified: %v", ErrUnsupported, err)
	}
	mounted, err := expectedMount(mounts, root, volumeConfig.Identity)
	if err != nil {
		return nil, mountInfo{}, err
	}
	if mounted.root != "/" {
		return nil, mountInfo{}, fmt.Errorf("%w: service volume must be mounted at the filesystem root", ErrIdentity)
	}
	for _, candidate := range mounts {
		if strings.HasPrefix(candidate.point, root+string(filepath.Separator)) {
			return nil, mountInfo{}, fmt.Errorf("%w: nested mount below service-volume root", ErrIdentity)
		}
	}

	fd, err := openRootDirectory(root)
	if err != nil {
		return nil, mountInfo{}, err
	}
	if err := verifyRootStat(fd, mounted); err != nil {
		return nil, mountInfo{}, errors.Join(err, fd.Close())
	}
	return fd, mounted, nil
}

func openRootDirectory(root string) (*os.File, error) {
	how := &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	}
	fd, err := unix.Openat2(unix.AT_FDCWD, root, how)
	if err != nil {
		if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.E2BIG) {
			return nil, fmt.Errorf("%w: Linux openat2 is required", ErrUnsupported)
		}
		return nil, fmt.Errorf("%w: cannot open configured mount root", ErrIdentity)
	}
	return os.NewFile(uintptr(fd), "ncsync-volume-root"), nil
}

func readMountInfo() ([]mountInfo, error) {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil, fmt.Errorf("open /proc/self/mountinfo: %w", err)
	}
	data, readErr := io.ReadAll(io.LimitReader(f, maxMountInfoBytes+1))
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, err
	}
	if len(data) > maxMountInfoBytes {
		return nil, errors.New("mount table exceeds the supported size")
	}
	var mounts []mountInfo
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		mounted, err := parseMountInfoLine(line)
		if err != nil {
			return nil, errors.New("mount table contains an invalid entry")
		}
		mounts = append(mounts, mounted)
	}
	return mounts, nil
}

func parseMountInfoLine(line string) (mountInfo, error) {
	fields := strings.Fields(line)
	separator := -1
	for i := 6; i < len(fields); i++ {
		if fields[i] == "-" {
			separator = i
			break
		}
	}
	if len(fields) < 10 || separator < 6 || separator+3 >= len(fields) {
		return mountInfo{}, errors.New("invalid mountinfo field count")
	}
	id, err := strconv.ParseUint(fields[0], 10, 64)
	if err != nil {
		return mountInfo{}, err
	}
	device := strings.Split(fields[2], ":")
	if len(device) != 2 {
		return mountInfo{}, errors.New("invalid mount device")
	}
	major, err := strconv.ParseUint(device[0], 10, 32)
	if err != nil {
		return mountInfo{}, err
	}
	minor, err := strconv.ParseUint(device[1], 10, 32)
	if err != nil {
		return mountInfo{}, err
	}
	root, err := unescapeMountField(fields[3])
	if err != nil {
		return mountInfo{}, err
	}
	point, err := unescapeMountField(fields[4])
	if err != nil {
		return mountInfo{}, err
	}
	source, err := unescapeMountField(fields[separator+2])
	if err != nil {
		return mountInfo{}, err
	}
	return mountInfo{
		id:     id,
		major:  uint32(major),
		minor:  uint32(minor),
		root:   root,
		point:  point,
		fstype: fields[separator+1],
		source: source,
	}, nil
}

func unescapeMountField(value string) (string, error) {
	var decoded strings.Builder
	decoded.Grow(len(value))
	for i := 0; i < len(value); i++ {
		if value[i] != '\\' {
			decoded.WriteByte(value[i])
			continue
		}
		if i+3 >= len(value) {
			return "", errors.New("truncated mountinfo escape")
		}
		var b byte
		for _, digit := range value[i+1 : i+4] {
			if digit < '0' || digit > '7' {
				return "", errors.New("invalid mountinfo escape")
			}
			b = b*8 + byte(digit-'0')
		}
		decoded.WriteByte(b)
		i += 3
	}
	return decoded.String(), nil
}

func expectedMount(mounts []mountInfo, root, expectedSource string) (mountInfo, error) {
	identity, err := parseExpectedIdentity(expectedSource)
	if err != nil {
		return mountInfo{}, fmt.Errorf("%w: expected mount identity is invalid", ErrIdentity)
	}
	var match mountInfo
	count := 0
	for _, mounted := range mounts {
		if mounted.point == root {
			match = mounted
			count++
		}
	}
	if count != 1 {
		return mountInfo{}, fmt.Errorf("%w: configured path is not one unambiguous mount point", ErrIdentity)
	}
	if match.major != identity.major || match.minor != identity.minor || match.root != identity.root || match.fstype != identity.fstype || match.source != identity.source {
		return mountInfo{}, fmt.Errorf("%w: mounted device, root, filesystem, or source differs from the independently provisioned identity", ErrIdentity)
	}
	return match, nil
}

// MountIdentity encodes a /proc/self/mountinfo line for an independently
// verified supervisor identity. Mount IDs are intentionally excluded because
// they change when the same filesystem is remounted.
func MountIdentity(mountInfoLine string) (string, error) {
	mounted, err := parseMountInfoLine(mountInfoLine)
	if err != nil {
		return "", fmt.Errorf("parse mount identity input: %w", err)
	}
	return formatExpectedIdentity(expectedIdentity{major: mounted.major, minor: mounted.minor, root: mounted.root, fstype: mounted.fstype, source: mounted.source}), nil
}

func formatExpectedIdentity(identity expectedIdentity) string {
	encode := base64.RawURLEncoding.EncodeToString
	return fmt.Sprintf("linux-mount-v1:%d:%d:%s:%s:%s", identity.major, identity.minor, encode([]byte(identity.root)), encode([]byte(identity.fstype)), encode([]byte(identity.source)))
}

func parseExpectedIdentity(value string) (expectedIdentity, error) {
	if len(value) > 16<<10 {
		return expectedIdentity{}, errors.New("mount identity exceeds the supported size")
	}
	fields := strings.SplitN(value, ":", 6)
	if len(fields) != 6 || fields[0] != "linux-mount-v1" {
		return expectedIdentity{}, errors.New("unsupported mount identity format")
	}
	major, err := strconv.ParseUint(fields[1], 10, 32)
	if err != nil {
		return expectedIdentity{}, err
	}
	minor, err := strconv.ParseUint(fields[2], 10, 32)
	if err != nil {
		return expectedIdentity{}, err
	}
	decode := base64.RawURLEncoding.DecodeString
	root, err := decode(fields[3])
	if err != nil {
		return expectedIdentity{}, err
	}
	fstype, err := decode(fields[4])
	if err != nil || len(fstype) == 0 || bytes.IndexByte(fstype, 0) >= 0 {
		return expectedIdentity{}, errors.New("mount identity has no filesystem type")
	}
	source, err := decode(fields[5])
	if err != nil || len(source) == 0 || bytes.IndexByte(source, 0) >= 0 || len(root) == 0 || root[0] != '/' || bytes.IndexByte(root, 0) >= 0 {
		return expectedIdentity{}, errors.New("mount identity has no source")
	}
	return expectedIdentity{major: uint32(major), minor: uint32(minor), root: string(root), fstype: string(fstype), source: string(source)}, nil
}

func verifyRootStat(rootFD *os.File, mounted mountInfo) error {
	var stat unix.Statx_t
	if err := unix.Statx(int(rootFD.Fd()), "", unix.AT_EMPTY_PATH|unix.AT_STATX_SYNC_AS_STAT, statxMountAndType, &stat); err != nil {
		if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) {
			return fmt.Errorf("%w: statx mount identity is required", ErrUnsupported)
		}
		return fmt.Errorf("%w: cannot verify opened mount root", ErrIdentity)
	}
	if stat.Mask&unix.STATX_MNT_ID == 0 {
		return fmt.Errorf("%w: statx mount ID is required", ErrUnsupported)
	}
	if uint64(stat.Mnt_id) != mounted.id || stat.Dev_major != mounted.major || stat.Dev_minor != mounted.minor || stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		return fmt.Errorf("%w: opened root handle differs from the mount table", ErrIdentity)
	}
	return nil
}

func (g *Guard) Revalidate() error {
	if g == nil {
		return fmt.Errorf("%w: volume guard is closed", ErrIdentity)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.revalidateLocked()
}

// Capacity reports available bytes and inodes on the verified volume. The
// values are advisory and are not a substitute for handling allocation errors.
func (g *Guard) Capacity() (Capacity, error) {
	if g == nil {
		return Capacity{}, fmt.Errorf("%w: volume guard is closed", ErrIdentity)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.lockFD == nil {
		return Capacity{}, ErrLocked
	}
	if err := g.revalidateLocked(); err != nil {
		return Capacity{}, err
	}
	var stat unix.Statfs_t
	if err := unix.Fstatfs(int(g.rootFD.Fd()), &stat); err != nil {
		return Capacity{}, fmt.Errorf("inspect verified volume capacity: %w", g.revokeOnAccessError(err))
	}
	if stat.Bsize <= 0 {
		return Capacity{}, errors.New("verified volume reported an invalid filesystem block size")
	}
	blockSize := uint64(stat.Bsize)
	availableBlocks := stat.Bavail
	bytes := int64(^uint64(0) >> 1)
	if blockSize == 0 || availableBlocks <= uint64(bytes)/blockSize {
		bytes = int64(availableBlocks * blockSize)
	}
	inodes := int64(^uint64(0) >> 1)
	if stat.Ffree <= uint64(inodes) {
		inodes = int64(stat.Ffree)
	}
	return Capacity{AvailableBytes: bytes, AvailableInodes: inodes}, nil
}

// EnsurePrivateDirectory creates a directory below control/ if needed, checks
// its ownership and mode without following links, and syncs its parent.
func (g *Guard) EnsurePrivateDirectory(name string) error {
	if !strings.HasPrefix(name, "control/") || strings.Count(name, "/") < 1 {
		return errors.New("private directory must be below control/")
	}
	if err := validateRelativePath(name); err != nil {
		return err
	}
	if err := g.Mkdir(name, privateControlMode); err != nil && !errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("create private directory: %w", err)
	}
	directory, err := g.OpenPrivateDirectory(name)
	if err != nil {
		return err
	}
	closeErr := directory.Close()
	parent := filepath.Dir(name)
	return errors.Join(closeErr, g.SyncDirectory(parent))
}

// OpenPrivateDirectory opens a service-owned 0700 directory below control/.
func (g *Guard) OpenPrivateDirectory(name string) (*File, error) {
	if !strings.HasPrefix(name, "control/") {
		return nil, errors.New("private directory must be below control/")
	}
	if err := validateRelativePath(name); err != nil {
		return nil, err
	}
	unlock, err := g.beginMutation()
	if err != nil {
		return nil, err
	}
	defer unlock()
	fd, err := unix.Openat2(int(g.rootFD.Fd()), name, &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: openResolveBeneath,
	})
	if err != nil {
		return nil, fmt.Errorf("open private directory: %w", g.revokeOnAccessError(err))
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return nil, errors.Join(fmt.Errorf("inspect private directory: %w", err), unix.Close(fd))
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != uint32(os.Geteuid()) || stat.Mode&0o7777 != 0o700 {
		return nil, errors.Join(fmt.Errorf("%w: private directories must be service-owned with mode 0700", ErrIdentity), unix.Close(fd))
	}
	if err := g.revalidateLocked(); err != nil {
		return nil, errors.Join(err, unix.Close(fd))
	}
	if g.files == nil {
		g.files = make(map[*File]struct{})
	}
	file := &File{guard: g, file: os.NewFile(uintptr(fd), name), name: name}
	g.files[file] = struct{}{}
	return file, nil
}

func (g *Guard) revalidateLocked() error {
	if g.revoked != nil {
		return g.revoked
	}
	if g.rootFD == nil {
		g.revoked = fmt.Errorf("%w: volume guard is closed", ErrIdentity)
		return g.revoked
	}
	failed := func(err error) error {
		g.revoked = err
		return err
	}
	mounts, err := readMountInfo()
	if err != nil {
		return failed(fmt.Errorf("revalidate mount table: %w", err))
	}
	mounted, err := expectedMount(mounts, g.rootPath, g.expected)
	if err != nil {
		return failed(err)
	}
	for _, candidate := range mounts {
		if strings.HasPrefix(candidate.point, g.rootPath+string(filepath.Separator)) {
			return failed(fmt.Errorf("%w: nested mount appeared below service-volume root", ErrIdentity))
		}
	}
	if mounted != g.mount {
		return failed(fmt.Errorf("%w: mount identity changed; fresh enrollment/runtime handles are required", ErrIdentity))
	}
	fresh, err := openRootDirectory(g.rootPath)
	if err != nil {
		return failed(err)
	}
	if err := errors.Join(verifyRootStat(fresh, mounted), fresh.Close()); err != nil {
		return failed(err)
	}
	return nil
}

func (g *Guard) revalidateHandleLocked() error {
	if g.revoked != nil {
		return g.revoked
	}
	if g.rootFD == nil {
		g.revoked = fmt.Errorf("%w: volume guard is closed", ErrIdentity)
		return g.revoked
	}
	fresh, err := openRootDirectory(g.rootPath)
	if err != nil {
		g.revoked = err
		return err
	}
	if err := errors.Join(verifyRootStat(fresh, g.mount), fresh.Close()); err != nil {
		g.revoked = err
		return err
	}
	return nil
}

// EnrolledMirror rereads and verifies the canonical enrollment descriptor under
// the live volume guard so state can bind itself to the same mirror identity.
func (g *Guard) EnrolledMirror() (MirrorDescriptor, error) {
	if err := g.Revalidate(); err != nil {
		return MirrorDescriptor{}, err
	}
	controlFD, err := g.openDirectory("control")
	if err != nil {
		return MirrorDescriptor{}, fmt.Errorf("open enrolled mirror control directory: %w", err)
	}
	if err := verifyOwnedDirectory(controlFD, true); err != nil {
		return MirrorDescriptor{}, errors.Join(err, controlFD.Close())
	}
	stored, readErr := readDescriptor(controlFD)
	closeErr := controlFD.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return MirrorDescriptor{}, fmt.Errorf("read enrolled mirror descriptor: %w", err)
	}
	if !descriptorMatches(stored, g.generation, g.mount) {
		return MirrorDescriptor{}, fmt.Errorf("%w: mirror descriptor changed or differs from the verified enrollment", ErrIdentity)
	}
	if err := g.Revalidate(); err != nil {
		return MirrorDescriptor{}, err
	}
	return MirrorDescriptor{
		Version: stored.Version, SchemaVersion: stored.SchemaVersion, PolicyVersion: stored.PolicyVersion,
		MirrorID: stored.MirrorID, SourceURL: stored.SourceURL, Account: stored.Account,
		RemoteRoot: stored.RemoteRoot, MountRoot: stored.MountRoot, Filesystem: stored.Filesystem,
		MountSource: stored.MountSource,
	}, nil
}

// OpenFile opens a path relative to the retained mount root. It rejects
// symlinks and mount crossings and never retries through a pathname fallback.
func (g *Guard) OpenFile(name string, flags int, mode os.FileMode) (*File, error) {
	if err := validateRelativePath(name); err != nil {
		return nil, err
	}
	unlock, err := g.beginMutation()
	if err != nil {
		return nil, err
	}
	defer unlock()
	how := &unix.OpenHow{
		Flags:   uint64(flags | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Resolve: openResolveBeneath,
	}
	if flags&unix.O_CREAT != 0 || flags&unix.O_TMPFILE == unix.O_TMPFILE {
		how.Mode = uint64(mode.Perm())
	}
	fd, err := unix.Openat2(int(g.rootFD.Fd()), name, how)
	if err != nil {
		if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.E2BIG) {
			g.revoked = fmt.Errorf("%w: Linux openat2 relative access is required", ErrUnsupported)
			return nil, g.revoked
		}
		return nil, fmt.Errorf("open confined volume path: %w", g.revokeOnAccessError(err))
	}
	if strings.HasPrefix(name, "control/") {
		var stat unix.Stat_t
		if err := unix.Fstat(fd, &stat); err != nil {
			return nil, errors.Join(fmt.Errorf("inspect private control file: %w", err), unix.Close(fd))
		}
		if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 || stat.Mode&0o077 != 0 {
			return nil, errors.Join(fmt.Errorf("%w: control files must be private service-owned regular files without hard links", ErrIdentity), unix.Close(fd))
		}
	}
	if err := g.revalidateLocked(); err != nil {
		return nil, errors.Join(err, unix.Close(fd))
	}
	if g.files == nil {
		g.files = make(map[*File]struct{})
	}
	file := &File{guard: g, file: os.NewFile(uintptr(fd), name), name: name}
	g.files[file] = struct{}{}
	return file, nil
}

// OpenRetiredObject opens one publisher-owned object below control/retired.
// Retired objects retain their mirror metadata, so unlike ordinary private
// control files they need not have mode 0600. Their opaque name, service owner,
// no-follow resolution and intent reference provide the ownership boundary.
func (g *Guard) OpenRetiredObject(name string) (*File, error) {
	if !strings.HasPrefix(name, "control/retired/") || strings.Count(name, "/") != 2 {
		return nil, errors.New("retired object must be one child of control/retired")
	}
	if err := validateRelativePath(name); err != nil {
		return nil, err
	}
	unlock, err := g.beginMutation()
	if err != nil {
		return nil, err
	}
	defer unlock()
	fd, err := unix.Openat2(int(g.rootFD.Fd()), name, &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Resolve: openResolveBeneath,
	})
	if err != nil {
		return nil, fmt.Errorf("open publisher-retired object: %w", g.revokeOnAccessError(err))
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return nil, errors.Join(fmt.Errorf("inspect publisher-retired object: %w", err), unix.Close(fd))
	}
	kind := stat.Mode & unix.S_IFMT
	if stat.Uid != uint32(os.Geteuid()) || (kind != unix.S_IFREG && kind != unix.S_IFDIR) || (kind == unix.S_IFREG && stat.Nlink != 1) {
		return nil, errors.Join(fmt.Errorf("%w: retired object is not a singly linked service-owned file or directory", ErrIdentity), unix.Close(fd))
	}
	if err := g.revalidateLocked(); err != nil {
		return nil, errors.Join(err, unix.Close(fd))
	}
	if g.files == nil {
		g.files = make(map[*File]struct{})
	}
	file := &File{guard: g, file: os.NewFile(uintptr(fd), name), name: name}
	g.files[file] = struct{}{}
	return file, nil
}

func (f *File) Read(buffer []byte) (int, error) {
	var n int
	err := f.withFile(func(file *os.File) error {
		var err error
		n, err = file.Read(buffer)
		return err
	})
	return n, err
}

func (f *File) Write(buffer []byte) (int, error) {
	var n int
	err := f.withFile(func(file *os.File) error {
		var err error
		n, err = file.Write(buffer)
		return err
	})
	return n, err
}

func (f *File) ReadAt(buffer []byte, offset int64) (int, error) {
	var n int
	err := f.withFile(func(file *os.File) error {
		var err error
		n, err = file.ReadAt(buffer, offset)
		return err
	})
	return n, err
}

func (f *File) WriteAt(buffer []byte, offset int64) (int, error) {
	var n int
	err := f.withFile(func(file *os.File) error {
		var err error
		n, err = file.WriteAt(buffer, offset)
		return err
	})
	return n, err
}

func (f *File) Seek(offset int64, whence int) (int64, error) {
	var position int64
	err := f.withFile(func(file *os.File) error {
		var err error
		position, err = file.Seek(offset, whence)
		return err
	})
	return position, err
}

func (f *File) Sync() error {
	return f.withFile(func(file *os.File) error { return file.Sync() })
}

func (f *File) Truncate(size int64) error {
	return f.withFile(func(file *os.File) error { return file.Truncate(size) })
}

func (f *File) Stat() (os.FileInfo, error) {
	var info os.FileInfo
	err := f.withFile(func(file *os.File) error {
		var err error
		info, err = file.Stat()
		return err
	})
	return info, err
}

func (f *File) Identity() (ObjectID, error) {
	var identity ObjectID
	err := f.withFile(func(file *os.File) error {
		var stat unix.Stat_t
		if err := unix.Fstat(int(file.Fd()), &stat); err != nil {
			return err
		}
		identity = ObjectID{Device: uint64(stat.Dev), Inode: stat.Ino}
		return nil
	})
	if err != nil {
		return ObjectID{}, fmt.Errorf("inspect guarded filesystem object identity: %w", err)
	}
	return identity, nil
}

func (f *File) Chmod(mode os.FileMode) error {
	return f.withFile(func(file *os.File) error { return file.Chmod(mode) })
}

func (f *File) Chtimes(atime, mtime time.Time) error {
	return f.withFile(func(file *os.File) error {
		times := []unix.Timeval{unix.NsecToTimeval(atime.UnixNano()), unix.NsecToTimeval(mtime.UnixNano())}
		return unix.Futimes(int(file.Fd()), times)
	})
}

func (f *File) ReadDir(n int) ([]os.DirEntry, error) {
	var entries []os.DirEntry
	err := f.withFile(func(file *os.File) error {
		var err error
		entries, err = file.ReadDir(n)
		return err
	})
	return entries, err
}

// ReadDirPage reads a bounded number of entries and returns the kernel directory
// cookie after the final returned name. Reopening the directory and seeking to
// this cookie avoids retaining an unbounded os.File readdir buffer.
func (f *File) ReadDirPage(cursor int64, limit int) (entries []DirectoryEntry, next int64, done bool, retErr error) {
	if cursor < 0 || limit < 1 || limit > 256 {
		return nil, cursor, false, errors.New("guarded directory cursor or page size is invalid")
	}
	err := f.withFile(func(file *os.File) error {
		if _, err := unix.Seek(int(file.Fd()), cursor, io.SeekStart); err != nil {
			return err
		}
		buffer := make([]byte, 32<<10)
		n, err := unix.Getdents(int(file.Fd()), buffer)
		if err != nil {
			return err
		}
		if n == 0 {
			done = true
			return nil
		}
		for offset := 0; offset < n && len(entries) < limit; {
			const headerSize = 19
			if n-offset < headerSize {
				return errors.New("filesystem returned a truncated directory entry")
			}
			record := buffer[offset:n]
			recordSize := int(binary.NativeEndian.Uint16(record[16:18]))
			if recordSize < headerSize || recordSize > len(record) {
				return errors.New("filesystem returned an invalid directory record length")
			}
			nameBytes := record[headerSize:recordSize]
			for index, value := range nameBytes {
				if value == 0 {
					nameBytes = nameBytes[:index]
					break
				}
			}
			cookie := int64(binary.NativeEndian.Uint64(record[8:16]))
			if cookie < 0 {
				return errors.New("filesystem returned a negative directory cookie")
			}
			entries = append(entries, DirectoryEntry{Name: string(nameBytes), Cookie: cookie})
			next = cookie
			offset += recordSize
		}
		return nil
	})
	if err != nil {
		return nil, cursor, false, fmt.Errorf("read guarded directory page: %w", err)
	}
	if len(entries) == 0 && !done {
		return nil, cursor, false, errors.New("guarded directory read made no progress")
	}
	return entries, next, done, nil
}

func (f *File) Name() string {
	if f == nil {
		return ""
	}
	return f.name
}

func (f *File) Close() error {
	if f == nil || f.guard == nil {
		return os.ErrInvalid
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	g := f.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	if f.closed {
		return os.ErrClosed
	}
	f.closed = true
	delete(f.guard.files, f)
	return f.file.Close()
}

func (f *File) withFile(operation func(*os.File) error) error {
	if f == nil || f.guard == nil {
		return os.ErrInvalid
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return os.ErrClosed
	}
	g := f.guard
	g.mu.Lock()
	if g.revoked != nil {
		g.mu.Unlock()
		return g.revoked
	}
	if g.lockFD == nil {
		g.mu.Unlock()
		return ErrLocked
	}
	if err := g.revalidateHandleLocked(); err != nil {
		g.mu.Unlock()
		return err
	}
	g.mu.Unlock()
	err := operation(f.file)
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.revokeOnAccessError(err)
}

// Mkdir creates one directory relative to the verified root. It never follows
// links and does not claim directory durability; callers sync affected parents.
func (g *Guard) Mkdir(name string, mode os.FileMode) error {
	if err := validateRelativePath(name); err != nil {
		return err
	}
	unlock, err := g.beginMutation()
	if err != nil {
		return err
	}
	defer unlock()
	parentFD, base, err := g.openParent(name)
	if err != nil {
		return g.revokeOnAccessError(err)
	}
	makeErr := unix.Mkdirat(parentFD, base, uint32(mode.Perm()))
	return errors.Join(g.revokeOnAccessError(makeErr), unix.Close(parentFD))
}

// Rename moves one entry between confined directories on the held volume.
// Replacement and ownership policy remain the caller's responsibility.
func (g *Guard) Rename(oldName, newName string) error {
	if err := validateRelativePath(oldName); err != nil {
		return err
	}
	if err := validateRelativePath(newName); err != nil {
		return err
	}
	unlock, err := g.beginMutation()
	if err != nil {
		return err
	}
	defer unlock()
	oldParent, oldBase, err := g.openParent(oldName)
	if err != nil {
		return g.revokeOnAccessError(err)
	}
	newParent, newBase, err := g.openParent(newName)
	if err != nil {
		return errors.Join(g.revokeOnAccessError(err), unix.Close(oldParent))
	}
	renameErr := unix.Renameat(oldParent, oldBase, newParent, newBase)
	return errors.Join(g.revokeOnAccessError(renameErr), unix.Close(newParent), unix.Close(oldParent))
}

// Remove unlinks one non-directory entry relative to the verified root.
func (g *Guard) Remove(name string) error {
	return g.remove(name, 0)
}

// RemoveDirectory removes one empty directory relative to the verified root.
func (g *Guard) RemoveDirectory(name string) error {
	return g.remove(name, unix.AT_REMOVEDIR)
}

func (g *Guard) remove(name string, flags int) error {
	if err := validateRelativePath(name); err != nil {
		return err
	}
	unlock, err := g.beginMutation()
	if err != nil {
		return err
	}
	defer unlock()
	parentFD, base, err := g.openParent(name)
	if err != nil {
		return g.revokeOnAccessError(err)
	}
	removeErr := unix.Unlinkat(parentFD, base, flags)
	return errors.Join(g.revokeOnAccessError(removeErr), unix.Close(parentFD))
}

// SyncDirectory requests a durability barrier for a relative directory; the
// empty name selects the verified volume root.
func (g *Guard) SyncDirectory(name string) error {
	if name != "" {
		if err := validateRelativePath(name); err != nil {
			return err
		}
	}
	unlock, err := g.beginMutation()
	if err != nil {
		return err
	}
	defer unlock()
	var directoryFD int
	if name == "" {
		directoryFD, err = unix.Dup(int(g.rootFD.Fd()))
	} else {
		directoryFD, err = unix.Openat2(int(g.rootFD.Fd()), name, &unix.OpenHow{
			Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
			Resolve: openResolveBeneath,
		})
	}
	if err != nil {
		return g.revokeOnAccessError(err)
	}
	syncErr := unix.Fsync(directoryFD)
	return errors.Join(g.revokeOnAccessError(syncErr), unix.Close(directoryFD))
}

func (g *Guard) beginMutation() (func(), error) {
	if g == nil {
		return nil, fmt.Errorf("%w: volume guard is closed", ErrIdentity)
	}
	g.mu.Lock()
	if g.lockFD == nil {
		g.mu.Unlock()
		return nil, fmt.Errorf("%w: mutation requires the exclusive volume lock", ErrLocked)
	}
	if err := g.revalidateLocked(); err != nil {
		g.mu.Unlock()
		return nil, err
	}
	return g.mu.Unlock, nil
}

func (g *Guard) openParent(name string) (int, string, error) {
	parentName, base := filepath.Split(name)
	parentName = strings.TrimSuffix(parentName, "/")
	if parentName == "" {
		fd, err := unix.Dup(int(g.rootFD.Fd()))
		if err != nil {
			return -1, "", err
		}
		unix.CloseOnExec(fd)
		return fd, base, nil
	}
	fd, err := unix.Openat2(int(g.rootFD.Fd()), parentName, &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: openResolveBeneath,
	})
	if err != nil {
		return -1, "", err
	}
	return fd, base, nil
}

func (g *Guard) revokeOnAccessError(err error) error {
	if err == nil {
		return nil
	}
	for _, uncertain := range []error{unix.EIO, unix.ESTALE, unix.ENODEV, unix.EROFS, unix.ENOTCONN, unix.EXDEV, unix.EAGAIN} {
		if errors.Is(err, uncertain) {
			g.revoked = fmt.Errorf("%w: volume access became uncertain", ErrIdentity)
			return g.revoked
		}
	}
	return err
}

func validateRelativePath(name string) error {
	if name == "" || filepath.IsAbs(name) || strings.ContainsRune(name, '\\') || strings.ContainsRune(name, 0) {
		return errors.New("volume path must be a non-empty relative slash path")
	}
	for _, component := range strings.Split(name, "/") {
		if component == "" || component == "." || component == ".." {
			return errors.New("volume path contains an unsafe component")
		}
	}
	return nil
}

func acquireVolumeLock(directory string, major, minor uint32) (result *os.File, retErr error) {
	how := &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	}
	dirFD, err := unix.Openat2(unix.AT_FDCWD, directory, how)
	if err != nil {
		if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) {
			return nil, fmt.Errorf("%w: a protected runtime lock directory and openat2 are required", ErrUnsupported)
		}
		return nil, fmt.Errorf("%w: protected runtime lock directory is unavailable", ErrUnsupported)
	}
	defer func() { retErr = errors.Join(retErr, unix.Close(dirFD)) }()
	var dirStat unix.Stat_t
	if err := unix.Fstat(dirFD, &dirStat); err != nil || dirStat.Mode&unix.S_IFMT != unix.S_IFDIR || dirStat.Uid != uint32(os.Geteuid()) || dirStat.Mode&0o077 != 0 {
		return nil, fmt.Errorf("%w: runtime lock directory must be owned by the service and mode 0700", ErrUnsupported)
	}
	name := fmt.Sprintf("fs-%d-%d.lock", major, minor)
	fd, err := unix.Openat(dirFD, name, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, privateFileMode)
	if err != nil {
		return nil, fmt.Errorf("open filesystem-wide writer lock: %w", err)
	}
	lock := os.NewFile(uintptr(fd), name)
	var fileStat unix.Stat_t
	if err := unix.Fstat(fd, &fileStat); err != nil || fileStat.Mode&unix.S_IFMT != unix.S_IFREG || fileStat.Uid != uint32(os.Geteuid()) || fileStat.Nlink != 1 || fileStat.Mode&0o077 != 0 {
		return nil, errors.Join(fmt.Errorf("%w: runtime writer lock is not a private regular file", ErrUnsupported), lock.Close())
	}
	if err := unix.Fsync(dirFD); err != nil {
		return nil, errors.Join(fmt.Errorf("sync runtime lock directory: %w", err), lock.Close())
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, errors.Join(ErrLocked, lock.Close())
		}
		return nil, errors.Join(fmt.Errorf("lock service filesystem: %w", err), lock.Close())
	}
	return lock, nil
}

func (g *Guard) checkDescriptor(generation config.Generation) (retErr error) {
	if err := g.Revalidate(); err != nil {
		return err
	}
	controlFD, err := g.openDirectory("control")
	if errors.Is(err, unix.ENOENT) {
		return ErrNotEnrolled
	}
	if err != nil {
		return fmt.Errorf("open private control directory: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, controlFD.Close()) }()
	if err := verifyOwnedDirectory(controlFD, true); err != nil {
		return err
	}
	mirrorFD, err := g.openDirectory("mirror")
	if errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("%w: mirror directory is missing", ErrIdentity)
	}
	if err != nil {
		return fmt.Errorf("open mirror directory: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, mirrorFD.Close()) }()
	if err := verifyOwnedDirectory(mirrorFD, false); err != nil {
		return err
	}
	d, err := readDescriptor(controlFD)
	if errors.Is(err, unix.ENOENT) {
		return ErrNotEnrolled
	}
	if err != nil {
		return err
	}
	if !descriptorMatches(d, generation, g.mount) {
		return fmt.Errorf("%w: descriptor source, account, root, or volume binding differs", ErrIdentity)
	}
	return g.Revalidate()
}

func (g *Guard) enroll(generation config.Generation) (retErr error) {
	if err := g.Revalidate(); err != nil {
		return err
	}
	controlFD, controlExists, err := g.inspectDirectory("control", true)
	if err != nil {
		return err
	}
	var mirrorFD *os.File
	defer func() {
		if controlFD != nil {
			retErr = errors.Join(retErr, controlFD.Close())
		}
		if mirrorFD != nil {
			retErr = errors.Join(retErr, mirrorFD.Close())
		}
	}()
	if controlExists {
		if existing, readErr := readDescriptor(controlFD); readErr == nil {
			if !descriptorMatches(existing, generation, g.mount) {
				return fmt.Errorf("%w: existing enrollment belongs to a different source or volume", ErrIdentity)
			}
			var mirrorExists bool
			mirrorFD, mirrorExists, err = g.inspectDirectory("mirror", false)
			if err != nil {
				return err
			}
			if !mirrorExists {
				return fmt.Errorf("%w: enrolled mirror directory is missing", ErrIdentity)
			}
			return errors.Join(unix.Fsync(int(controlFD.Fd())), g.Revalidate())
		} else if !errors.Is(readErr, unix.ENOENT) {
			return readErr
		}
		if empty, emptyErr := directoryEmpty(controlFD); emptyErr != nil {
			return fmt.Errorf("inspect control directory before enrollment: %w", emptyErr)
		} else if !empty {
			return fmt.Errorf("%w: enrollment requires an empty control directory", ErrIdentity)
		}
	}
	mirrorFD, mirrorExists, err := g.inspectDirectory("mirror", false)
	if err != nil {
		return err
	}
	if mirrorExists {
		if empty, emptyErr := directoryEmpty(mirrorFD); emptyErr != nil {
			return fmt.Errorf("inspect mirror before enrollment: %w", emptyErr)
		} else if !empty {
			return fmt.Errorf("%w: enrollment requires an empty mirror directory", ErrIdentity)
		}
	}
	if !controlExists {
		controlFD, err = g.ensureDirectory("control", privateControlMode)
		if err != nil {
			return fmt.Errorf("prepare private control directory: %w", err)
		}
	}
	if !mirrorExists {
		mirrorFD, err = g.ensureDirectory("mirror", publicMirrorMode)
		if err != nil {
			return fmt.Errorf("prepare mirror directory: %w", err)
		}
	}
	if err := verifyOwnedDirectory(mirrorFD, false); err != nil {
		return err
	}
	if err := verifyOwnedDirectory(controlFD, true); err != nil {
		return err
	}
	mirrorEmpty, err := directoryEmpty(mirrorFD)
	if err != nil {
		return fmt.Errorf("recheck mirror before enrollment: %w", err)
	}
	controlEmpty, err := directoryEmpty(controlFD)
	if err != nil {
		return fmt.Errorf("recheck control before enrollment: %w", err)
	}
	if !mirrorEmpty || !controlEmpty {
		return fmt.Errorf("%w: volume contents changed during enrollment", ErrIdentity)
	}
	if err := g.Revalidate(); err != nil {
		return err
	}
	d, err := newDescriptor(generation, g.mount)
	if err != nil {
		return err
	}
	if err := writeDescriptor(controlFD, d); err != nil {
		return err
	}
	return g.Revalidate()
}

func (g *Guard) inspectDirectory(name string, private bool) (*os.File, bool, error) {
	directory, err := g.openDirectory(name)
	if errors.Is(err, unix.ENOENT) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("open %s directory: %w", name, err)
	}
	if err := verifyOwnedDirectory(directory, private); err != nil {
		return nil, false, errors.Join(err, directory.Close())
	}
	return directory, true, nil
}

func (g *Guard) openDirectory(name string) (*os.File, error) {
	how := &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: openResolveBeneath,
	}
	fd, err := unix.Openat2(int(g.rootFD.Fd()), name, how)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

func (g *Guard) ensureDirectory(name string, mode uint32) (*os.File, error) {
	if err := g.Revalidate(); err != nil {
		return nil, err
	}
	fd, err := unix.Openat2(int(g.rootFD.Fd()), name, &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
		Resolve: openResolveBeneath,
	})
	if errors.Is(err, unix.ENOENT) {
		if err := unix.Mkdirat(int(g.rootFD.Fd()), name, mode); err != nil && !errors.Is(err, unix.EEXIST) {
			return nil, err
		}
		if err := unix.Fsync(int(g.rootFD.Fd())); err != nil {
			return nil, fmt.Errorf("sync service-volume root after directory creation: %w", err)
		}
		fd, err = unix.Openat2(int(g.rootFD.Fd()), name, &unix.OpenHow{
			Flags:   uint64(unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC),
			Resolve: openResolveBeneath,
		})
	}
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

func verifyOwnedDirectory(directory *os.File, private bool) error {
	var stat unix.Stat_t
	if err := unix.Fstat(int(directory.Fd()), &stat); err != nil {
		return fmt.Errorf("stat service directory: %w", err)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != uint32(os.Geteuid()) || stat.Mode&0o022 != 0 || stat.Mode&0o500 != 0o500 || (private && (stat.Mode&0o077 != 0 || stat.Mode&0o700 != 0o700)) {
		return fmt.Errorf("%w: service directories must be owned by the service and not writable by others", ErrIdentity)
	}
	return nil
}

func directoryEmpty(directory *os.File) (bool, error) {
	fd, err := unix.Dup(int(directory.Fd()))
	if err != nil {
		return false, err
	}
	f := os.NewFile(uintptr(fd), directory.Name())
	names, readErr := f.Readdirnames(1)
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	return len(names) == 0, nil
}

func newDescriptor(generation config.Generation, mounted mountInfo) (descriptor, error) {
	var randomID [16]byte
	if _, err := rand.Read(randomID[:]); err != nil {
		return descriptor{}, fmt.Errorf("create random mirror identity: %w", err)
	}
	source := generation.Source()
	return descriptor{
		Version:       descriptorVersion,
		SchemaVersion: descriptorSchema,
		PolicyVersion: descriptorPolicy,
		MirrorID:      base64.RawURLEncoding.EncodeToString(randomID[:]),
		SourceURL:     source.URL,
		Account:       source.Account,
		RemoteRoot:    source.Root,
		MountRoot:     mounted.root,
		Filesystem:    mounted.fstype,
		MountSource:   mounted.source,
	}, nil
}

func descriptorMatches(d descriptor, generation config.Generation, mounted mountInfo) bool {
	source := generation.Source()
	return d.Version == descriptorVersion && d.SchemaVersion == descriptorSchema && d.PolicyVersion == descriptorPolicy &&
		validMirrorID(d.MirrorID) && d.SourceURL == source.URL && d.Account == source.Account && d.RemoteRoot == source.Root &&
		d.MountRoot == mounted.root &&
		d.Filesystem == mounted.fstype && d.MountSource == mounted.source
}

func validMirrorID(value string) bool {
	id, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(id) == 16 && base64.RawURLEncoding.EncodeToString(id) == value
}

func readDescriptor(controlFD *os.File) (descriptor, error) {
	fd, err := unix.Openat2(int(controlFD.Fd()), descriptorFile, &unix.OpenHow{
		Flags:   uint64(unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Resolve: openResolveBeneath,
	})
	if err != nil {
		return descriptor{}, err
	}
	f := os.NewFile(uintptr(fd), descriptorFile)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return descriptor{}, errors.Join(fmt.Errorf("stat mirror descriptor: %w", err), f.Close())
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 || stat.Mode&0o077 != 0 || stat.Size > maxDescriptorBytes {
		return descriptor{}, errors.Join(fmt.Errorf("%w: mirror descriptor is not a private regular file", ErrIdentity), f.Close())
	}
	data, readErr := io.ReadAll(io.LimitReader(f, maxDescriptorBytes+1))
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return descriptor{}, fmt.Errorf("read mirror descriptor: %w", err)
	}
	if len(data) > maxDescriptorBytes {
		return descriptor{}, fmt.Errorf("%w: mirror descriptor exceeds the supported size", ErrIdentity)
	}
	var d descriptor
	if err := json.Unmarshal(data, &d); err != nil {
		return descriptor{}, fmt.Errorf("%w: mirror descriptor is invalid", ErrIdentity)
	}
	canonical, err := marshalDescriptor(d)
	if err != nil || !bytes.Equal(data, canonical) {
		return descriptor{}, fmt.Errorf("%w: mirror descriptor is not canonical", ErrIdentity)
	}
	return d, nil
}

func marshalDescriptor(d descriptor) ([]byte, error) {
	data, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func writeDescriptor(controlFD *os.File, d descriptor) error {
	data, err := marshalDescriptor(d)
	if err != nil {
		return fmt.Errorf("encode mirror descriptor: %w", err)
	}
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fmt.Errorf("create descriptor temporary name: %w", err)
	}
	temporary := ".mirror-" + base64.RawURLEncoding.EncodeToString(nonce[:]) + ".tmp"
	fd, err := unix.Openat2(int(controlFD.Fd()), temporary, &unix.OpenHow{
		Flags:   uint64(unix.O_WRONLY | unix.O_CREAT | unix.O_EXCL | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Mode:    privateFileMode,
		Resolve: openResolveBeneath,
	})
	if err != nil {
		return fmt.Errorf("create descriptor temporary file: %w", err)
	}
	f := os.NewFile(uintptr(fd), temporary)
	writeErr := writeAll(f, data)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return errors.Join(fmt.Errorf("write durable mirror descriptor: %w", err), unix.Unlinkat(int(controlFD.Fd()), temporary, 0))
	}
	if err := unix.Renameat2(int(controlFD.Fd()), temporary, int(controlFD.Fd()), descriptorFile, unix.RENAME_NOREPLACE); err != nil {
		return errors.Join(fmt.Errorf("publish mirror descriptor: %w", err), unix.Unlinkat(int(controlFD.Fd()), temporary, 0))
	}
	if err := unix.Fsync(int(controlFD.Fd())); err != nil {
		return fmt.Errorf("sync control directory after descriptor publication: %w", err)
	}
	return nil
}

func writeAll(file *os.File, data []byte) error {
	for len(data) > 0 {
		n, err := file.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}
