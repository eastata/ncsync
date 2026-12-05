//go:build linux

package volume

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"ncsync/internal/config"
)

type staticRootPolicy struct{ err error }

func (p staticRootPolicy) revalidateRoot(*Guard) error { return p.err }

func TestGuardValiditySeparatesValidatedSessionFromWriterExclusion(t *testing.T) {
	root, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })

	guard := &Guard{rootFD: root, policy: staticRootPolicy{}, writerExclusionHeld: true}
	if err := guard.validateSessionLocked(false); !errors.Is(err, ErrIdentity) {
		t.Fatalf("unvalidated session error = %v, want ErrIdentity", err)
	}

	guard = &Guard{rootFD: root, policy: staticRootPolicy{}, sessionValidated: true}
	if err := guard.validateSessionLocked(true); !errors.Is(err, ErrLocked) {
		t.Fatalf("missing writer exclusion error = %v, want ErrLocked", err)
	}

	guard.writerExclusionHeld = true
	if err := guard.validateSessionLocked(true); !errors.Is(err, ErrLocked) {
		t.Fatalf("writer flag without lock handle error = %v, want ErrLocked", err)
	}

	lock, err := os.CreateTemp(t.TempDir(), "writer-lock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	guard.lockFD = lock
	if err := guard.validateSessionLocked(true); err != nil {
		t.Fatalf("validated session with held writer exclusion: %v", err)
	}
}

func TestParseMountInfoEscapedFields(t *testing.T) {
	line := `41 24 8:17 /sub\040tree /srv/nc\040volume rw,nosuid shared:3 - ext4 /dev/disk/by-id/test\040disk rw`
	mounted, err := parseMountInfoLine(line)
	if err != nil {
		t.Fatal(err)
	}
	if mounted.id != 41 || mounted.major != 8 || mounted.minor != 17 || mounted.root != "/sub tree" || mounted.point != "/srv/nc volume" || mounted.fstype != "ext4" || mounted.source != "/dev/disk/by-id/test disk" {
		t.Fatalf("parsed mount = %#v", mounted)
	}
}

func TestExpectedMountRequiresExactUniqueMountpointAndSource(t *testing.T) {
	mounts := []mountInfo{
		{id: 1, major: 8, minor: 1, root: "/", point: "/srv/ncsync", fstype: "ext4", source: "/dev/disk/by-uuid/expected"},
		{id: 2, major: 0, minor: 54, root: "/", point: "/srv/ncsync/cache", fstype: "tmpfs", source: "tmpfs"},
	}
	identity := identityForMount(mounts[0])
	wrongIdentity := identityForMount(mountInfo{major: 8, minor: 1, root: "/", fstype: "ext4", source: "/dev/disk/by-uuid/wrong"})
	if _, err := expectedMount(mounts, "/srv/ncsync", wrongIdentity); !errors.Is(err, ErrIdentity) {
		t.Fatalf("wrong mount source error = %v", err)
	}
	if _, err := expectedMount(mounts, "/srv/missing", identity); !errors.Is(err, ErrIdentity) {
		t.Fatalf("absent mount error = %v", err)
	}
	mounts = append(mounts, mounts[0])
	if _, err := expectedMount(mounts, "/srv/ncsync", identity); !errors.Is(err, ErrIdentity) {
		t.Fatalf("ambiguous mount error = %v", err)
	}
	aliases := []mountInfo{
		{id: 3, major: 8, minor: 1, root: "/", point: "/srv/ncsync", fstype: "ext4", source: "/dev/disk/by-uuid/expected"},
		{id: 4, major: 8, minor: 1, root: "/", point: "/srv/alias", fstype: "ext4", source: "/dev/disk/by-uuid/expected"},
	}
	aliasIdentity := identityForMount(aliases[0])
	if _, err := expectedMount(aliases, "/srv/ncsync", aliasIdentity); err != nil {
		t.Fatalf("same-filesystem bind alias identity rejected: %v", err)
	}
	aliases[1].minor++
	if _, err := expectedMount(aliases, "/srv/ncsync", aliasIdentity); err != nil {
		t.Fatalf("unrelated same-source mount affected the provisioned identity: %v", err)
	}
	aliases[0].minor++
	if _, err := expectedMount(aliases, "/srv/ncsync", aliasIdentity); !errors.Is(err, ErrIdentity) {
		t.Fatalf("different device at configured mountpoint error = %v", err)
	}
}

func TestMountIdentityEncodesIndependentMountFields(t *testing.T) {
	line := `41 24 8:17 /sub\040tree /srv/nc\040volume rw,nosuid shared:3 - ext4 /dev/disk/by-id/test\040disk rw`
	identity, err := MountIdentity(line)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseExpectedIdentity(identity)
	if err != nil {
		t.Fatal(err)
	}
	if parsed != (expectedIdentity{major: 8, minor: 17, root: "/sub tree", fstype: "ext4", source: "/dev/disk/by-id/test disk"}) {
		t.Fatalf("provisioned mount identity = %#v", parsed)
	}
	remountedLine := strings.Replace(line, "41 24", "93 24", 1)
	remountedIdentity, err := MountIdentity(remountedLine)
	if err != nil || remountedIdentity != identity {
		t.Fatalf("mount ID affected persistent identity: got=%q err=%v", remountedIdentity, err)
	}
}

func TestValidateRelativePath(t *testing.T) {
	for _, unsafe := range []string{"", "/absolute", "../outside", "a/../outside", "a//b", "a/./b", "a\\b", "a\x00b"} {
		if err := validateRelativePath(unsafe); err == nil {
			t.Errorf("validateRelativePath(%q) unexpectedly succeeded", unsafe)
		}
	}
	if err := validateRelativePath("control/mirror.json"); err != nil {
		t.Fatalf("valid relative path rejected: %v", err)
	}
}

func TestOpenBeneathRejectsSymlinksAndTraversal(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "sentinel"), []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	rootFD, err := openRootDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rootFD.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, name := range []string{"../sentinel", "escape/sentinel"} {
		if _, err := openRelative(int(rootFD.Fd()), name, unix.O_RDONLY, 0); err == nil {
			t.Errorf("openRelative(%q) unexpectedly followed an unsafe path", name)
		}
	}
	data, err := os.ReadFile(filepath.Join(outside, "sentinel"))
	if err != nil || string(data) != "untouched" {
		t.Fatalf("outside sentinel changed: data=%q err=%v", data, err)
	}
}

func TestOpenBeneathDoesNotEscapeDuringSymlinkReplacementRace(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	inside := filepath.Join(root, "slot-dir")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "protected"), []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	rootFD, err := openRootDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rootFD.Close(); err != nil {
			t.Error(err)
		}
	})

	stop := make(chan struct{})
	var swap sync.WaitGroup
	swap.Add(1)
	go func() {
		defer swap.Done()
		link := filepath.Join(root, "slot")
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.Remove(link)
			_ = os.Symlink(outside, link)
			_ = os.Remove(link)
			_ = os.Symlink("slot-dir", link)
		}
	}()

	for i := 0; i < 300; i++ {
		file, err := openRelative(int(rootFD.Fd()), "slot/created", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o600)
		if err == nil {
			if closeErr := file.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
		}
	}
	close(stop)
	swap.Wait()
	data, err := os.ReadFile(filepath.Join(outside, "protected"))
	if err != nil || string(data) != "unchanged" {
		t.Fatalf("outside file changed during symlink race: data=%q err=%v", data, err)
	}
}

func TestDescriptorWriteIsDurableAndCanonical(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	control := os.NewFile(uintptr(fd), root)
	d := descriptor{
		Version:       descriptorVersion,
		SchemaVersion: descriptorSchema,
		PolicyVersion: descriptorPolicy,
		Mode:          string(config.StorageModeDedicated),
		MirrorID:      "random-mirror-id",
		SourceURL:     "https://cloud.example.test",
		Account:       "alice",
		RemoteRoot:    "Documents",
		MountRoot:     "/",
		Filesystem:    "ext4",
		MountSource:   "/dev/disk/by-uuid/example",
	}
	if err := writeDescriptor(control, d); err != nil {
		_ = control.Close()
		t.Fatal(err)
	}
	got, err := readDescriptor(control)
	closeErr := control.Close()
	if err := errors.Join(err, closeErr); err != nil {
		t.Fatal(err)
	}
	if got != d {
		t.Fatalf("descriptor = %#v, want %#v", got, d)
	}
}

func TestDescriptorRejectsNonCanonicalAndDuplicateKeys(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	controlFD, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	control := os.NewFile(uintptr(controlFD), root)
	t.Cleanup(func() {
		if err := control.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := os.WriteFile(filepath.Join(root, descriptorFile), []byte(`{"version":1,"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readDescriptor(control); !errors.Is(err, ErrIdentity) {
		t.Fatalf("duplicate descriptor keys error = %v", err)
	}
}

func TestFilesystemLockSerializesAliasesByDevice(t *testing.T) {
	directory := t.TempDir()
	if err := os.Chmod(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	first, err := acquireVolumeLock(directory, 8, 17)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireVolumeLock(directory, 8, 17); !errors.Is(err, ErrLocked) {
		t.Fatalf("second same-device lock error = %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := acquireVolumeLock(directory, 8, 17)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCheckOnOrdinaryDirectoryRejectsBeforeCreatingAnything(t *testing.T) {
	root := t.TempDir()
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	contents := strings.ReplaceAll(`{
  "schema_version": 2,
  "source": {"url":"https://cloud.example.test", "account":"alice", "root":"Documents", "secret_file":"/run/secrets/nc"},
  "storage": {"mode":"dedicated", "root":"/srv/ncsync", "mount_identity":"/dev/disk/by-uuid/expected"}
}`, "/srv/ncsync", root)
	if err := os.WriteFile(configPath, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(generation); !errors.Is(err, ErrIdentity) {
		t.Fatalf("check ordinary directory error = %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed check created volume entries: %v", entries)
	}
}

func TestDescriptorBindingIncludesRemoteSourceAndMount(t *testing.T) {
	mounted := mountInfo{id: 7, major: 8, minor: 17, root: "/", point: "/srv/ncsync", fstype: "ext4", source: "/dev/disk/by-uuid/example"}
	generation := loadVolumeTestGeneration(t, "/srv/ncsync", identityForMount(mounted), "alice")
	d, err := newDescriptor(generation, mounted)
	if err != nil {
		t.Fatal(err)
	}
	if !descriptorMatches(d, generation, mounted) {
		t.Fatal("descriptor did not match its source and mount")
	}
	changedSource := loadVolumeTestGeneration(t, "/srv/ncsync", identityForMount(mounted), "mallory")
	if descriptorMatches(d, changedSource, mounted) {
		t.Fatal("descriptor accepted a different remote account")
	}
	mounted.id++
	mounted.minor++
	if !descriptorMatches(d, generation, mounted) {
		t.Fatal("stable volume descriptor rejected a remounted filesystem")
	}
	mounted.source += "-clone"
	if descriptorMatches(d, generation, mounted) {
		t.Fatal("descriptor accepted a different mount source")
	}
}

func TestMountedVolumeEnrollmentIntegration(t *testing.T) {
	if os.Getenv("NCSYNC_TEST_DISPOSABLE") != "1" {
		t.Skip("set NCSYNC_TEST_DISPOSABLE=1 to authorize writes to the disposable mounted test volume")
	}
	root := os.Getenv("NCSYNC_TEST_VOLUME_ROOT")
	if root == "" {
		t.Skip("set NCSYNC_TEST_VOLUME_ROOT to a disposable mounted filesystem")
	}
	root = filepath.Clean(root)
	mounts, err := readMountInfo()
	if err != nil {
		t.Fatal(err)
	}
	actualMount := mountAtPoint(mounts, root)
	if actualMount.point == "" {
		t.Fatal("test root is not a mount point")
	}
	identity := identityForMount(actualMount)
	if _, err := expectedMount(mounts, root, identity); err != nil {
		t.Fatal(err)
	}
	generation := loadVolumeTestGeneration(t, root, identity, "integration-account")
	wrong := actualMount
	wrong.source = "not-the-mounted-source"
	wrongIdentity := loadVolumeTestGeneration(t, root, identityForMount(wrong), "integration-account")
	if err := Enroll(wrongIdentity); !errors.Is(err, ErrIdentity) {
		t.Fatalf("wrong-identity enrollment error = %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("wrong-identity enrollment mutated volume: %v", entries)
	}
	lockDir := t.TempDir()
	if err := os.Chmod(lockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	nestedSource := t.TempDir()
	nested := filepath.Join(root, "nested-mount")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mount(nestedSource, nested, "", unix.MS_BIND, ""); err == nil {
		if _, _, err := openVerifiedRoot(generation); !errors.Is(err, ErrIdentity) {
			_ = unix.Unmount(nested, unix.MNT_DETACH)
			t.Fatalf("nested mount was not rejected: %v", err)
		}
		if err := unix.Unmount(nested, unix.MNT_DETACH); err != nil {
			t.Fatal(err)
		}
	} else {
		t.Logf("nested-mount check unavailable in this container: %v", err)
	}
	if err := os.Remove(nested); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "mirror"), 0o755); err != nil {
		t.Fatal(err)
	}
	unowned := filepath.Join(root, "mirror", "user-data")
	if err := os.WriteFile(unowned, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := enrollWithLockDirectory(generation, lockDir); !errors.Is(err, ErrIdentity) {
		t.Fatalf("nonempty mirror enrollment error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "control")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("nonempty mirror caused private control creation: %v", err)
	}
	if err := os.Remove(unowned); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "mirror")); err != nil {
		t.Fatal(err)
	}

	if err := enrollWithLockDirectory(generation, lockDir); err != nil {
		t.Fatal(err)
	}
	if err := Check(generation); err != nil {
		t.Fatalf("read-only check after enrollment: %v", err)
	}
	descriptorPath := filepath.Join(root, "control", descriptorFile)
	beforeCheck, err := os.Stat(descriptorPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(generation); err != nil {
		t.Fatalf("repeated read-only check: %v", err)
	}
	afterCheck, err := os.Stat(descriptorPath)
	if err != nil {
		t.Fatal(err)
	}
	if !beforeCheck.ModTime().Equal(afterCheck.ModTime()) || beforeCheck.Size() != afterCheck.Size() {
		t.Fatal("read-only check changed the enrollment descriptor")
	}
	differentAccount := loadVolumeTestGeneration(t, root, identity, "different-account")
	if err := Check(differentAccount); !errors.Is(err, ErrIdentity) {
		t.Fatalf("changed account check error = %v", err)
	}
	if err := enrollWithLockDirectory(differentAccount, lockDir); !errors.Is(err, ErrIdentity) {
		t.Fatalf("changed account enrollment error = %v", err)
	}
	controlEntries, err := os.ReadDir(filepath.Join(root, "control"))
	if err != nil || len(controlEntries) != 1 || controlEntries[0].Name() != descriptorFile {
		t.Fatalf("mismatched enrollment altered control directory: entries=%v err=%v", controlEntries, err)
	}
	guard, err := openWithLockDirectory(generation, lockDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := guard.Close(); err != nil {
			t.Error(err)
		}
	})
	enrolled, err := guard.EnrolledMirror()
	if err != nil || enrolled.MirrorID == "" || enrolled.Account != "integration-account" || enrolled.RemoteRoot == "" {
		t.Fatalf("read verified enrolled mirror identity: descriptor=%+v err=%v", enrolled, err)
	}
	if _, err := openWithLockDirectory(generation, lockDir); !errors.Is(err, ErrLocked) {
		t.Fatalf("overlapping writer error = %v", err)
	}
	descriptorFile, err := guard.OpenFile("control/mirror.json", unix.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("confined descriptor open: %v", err)
	}
	if err := descriptorFile.Close(); err != nil {
		t.Fatal(err)
	}
	if err := guard.EnsurePrivateDirectory("control/staging"); err != nil {
		t.Fatalf("prepare verified private staging directory: %v", err)
	}
	stagingDirectory, err := guard.OpenPrivateDirectory("control/staging")
	if err != nil {
		t.Fatalf("open verified private staging directory: %v", err)
	}
	if err := stagingDirectory.Close(); err != nil {
		t.Fatal(err)
	}
	capacity, err := guard.Capacity()
	if err != nil || capacity.AvailableBytes <= 0 || capacity.AvailableInodes <= 0 {
		t.Fatalf("verified volume capacity = (%+v, %v)", capacity, err)
	}
	if err := os.Chmod(filepath.Join(root, "control", "staging"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := guard.OpenPrivateDirectory("control/staging"); !errors.Is(err, ErrIdentity) {
		t.Fatalf("permissive private staging directory error = %v", err)
	}
	if err := os.Chmod(filepath.Join(root, "control", "staging"), 0o700); err != nil {
		t.Fatal(err)
	}
	publicControlFile := filepath.Join(root, "control", "not-private")
	if err := os.WriteFile(publicControlFile, []byte("private"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := guard.OpenFile("control/not-private", unix.O_RDONLY, 0); !errors.Is(err, ErrIdentity) {
		t.Fatalf("permissive private control file error = %v", err)
	}
	if err := os.Remove(publicControlFile); err != nil {
		t.Fatal(err)
	}
	if err := guard.Mkdir("control/guard-test", 0o700); err != nil {
		t.Fatalf("confined mkdir: %v", err)
	}
	probe, err := guard.OpenFile("control/guard-test/probe", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err != nil {
		t.Fatalf("confined create: %v", err)
	}
	if _, err := probe.Write([]byte("guarded")); err != nil {
		_ = probe.Close()
		t.Fatal(err)
	}
	if err := probe.Sync(); err != nil {
		_ = probe.Close()
		t.Fatal(err)
	}
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}
	if err := guard.SyncDirectory("control/guard-test"); err != nil {
		t.Fatalf("confined directory sync: %v", err)
	}
	if err := guard.Rename("control/guard-test/probe", "control/guard-test/published"); err != nil {
		t.Fatalf("confined rename: %v", err)
	}
	if err := guard.Remove("control/guard-test/published"); err != nil {
		t.Fatalf("confined unlink: %v", err)
	}
	if err := guard.RemoveDirectory("control/guard-test"); err != nil {
		t.Fatalf("confined rmdir: %v", err)
	}
	if err := guard.SyncDirectory("control"); err != nil {
		t.Fatalf("control directory sync: %v", err)
	}
	if err := guard.EnsurePrivateDirectory("control/retired"); err != nil {
		t.Fatalf("prepare publisher retirement namespace: %v", err)
	}
	retiredName := "control/retired/0123456789abcdef0123456789abcdef.old"
	oldFile, err := guard.OpenFile("mirror/publisher-probe", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o644)
	if err != nil {
		t.Fatalf("create publisher probe: %v", err)
	}
	if _, err := oldFile.Write([]byte("retirement")); err != nil {
		_ = oldFile.Close()
		t.Fatal(err)
	}
	if err := oldFile.Sync(); err != nil {
		_ = oldFile.Close()
		t.Fatal(err)
	}
	if err := oldFile.Close(); err != nil {
		t.Fatal(err)
	}
	if err := guard.Rename("mirror/publisher-probe", retiredName); err != nil {
		t.Fatalf("retire publisher probe: %v", err)
	}
	retired, err := guard.OpenRetiredObject(retiredName)
	if err != nil {
		t.Fatalf("open public-mode retired object: %v", err)
	}
	info, err := retired.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o644 {
		_ = retired.Close()
		t.Fatalf("retired object metadata: info=%v err=%v", info, err)
	}
	retiredID, err := retired.Identity()
	if err != nil || retiredID.Inode == 0 {
		_ = retired.Close()
		t.Fatalf("retired object identity: %+v err=%v", retiredID, err)
	}
	if err := retired.Chtimes(time.Unix(1_700_000_000, 0), time.Unix(1_700_000_000, 0)); err != nil {
		_ = retired.Close()
		t.Fatalf("set publisher metadata: %v", err)
	}
	if err := retired.Sync(); err != nil {
		_ = retired.Close()
		t.Fatal(err)
	}
	if err := retired.Close(); err != nil {
		t.Fatal(err)
	}
	if err := guard.SyncDirectory("mirror"); err != nil {
		t.Fatal(err)
	}
	if err := guard.SyncDirectory("control/retired"); err != nil {
		t.Fatal(err)
	}
	if err := guard.Remove(retiredName); err != nil {
		t.Fatal(err)
	}
	if err := guard.SyncDirectory("control/retired"); err != nil {
		t.Fatal(err)
	}
	preparedDirectory := "control/retired/0123456789abcdef0123456789abcdef.new"
	if err := guard.Mkdir(preparedDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	prepared, err := guard.OpenRetiredObject(preparedDirectory)
	if err != nil {
		t.Fatal(err)
	}
	preparedID, err := prepared.Identity()
	if closeErr := prepared.Close(); err != nil || closeErr != nil {
		t.Fatalf("inspect prepared directory: identity=%+v err=%v close=%v", preparedID, err, closeErr)
	}
	if err := guard.SyncDirectory(preparedDirectory); err != nil {
		t.Fatal(err)
	}
	if err := guard.SyncDirectory("control/retired"); err != nil {
		t.Fatal(err)
	}
	if err := guard.Rename(preparedDirectory, "mirror/publisher-directory"); err != nil {
		t.Fatal(err)
	}
	publishedDirectory, err := guard.OpenFile("mirror/publisher-directory", unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	publishedID, err := publishedDirectory.Identity()
	if closeErr := publishedDirectory.Close(); err != nil || closeErr != nil {
		t.Fatalf("inspect published directory: identity=%+v err=%v close=%v", publishedID, err, closeErr)
	}
	if publishedID != preparedID {
		t.Fatalf("directory identity changed across rename: prepared=%+v published=%+v", preparedID, publishedID)
	}
	if err := guard.SyncDirectory("mirror"); err != nil {
		t.Fatal(err)
	}
	if err := guard.SyncDirectory("control/retired"); err != nil {
		t.Fatal(err)
	}
	if err := guard.RemoveDirectory("mirror/publisher-directory"); err != nil {
		t.Fatal(err)
	}
	if err := guard.SyncDirectory("mirror"); err != nil {
		t.Fatal(err)
	}
	if _, err := guard.OpenFile("../outside", unix.O_RDONLY, 0); err == nil {
		t.Fatal("guard opened a path outside the root")
	}
	originalMount := guard.mount
	guard.mount.id++
	if _, err := guard.OpenFile("control/mirror.json", unix.O_RDONLY, 0); !errors.Is(err, ErrIdentity) {
		t.Fatalf("changed live mount error = %v", err)
	}
	guard.mount = originalMount
	if _, err := guard.OpenFile("control/mirror.json", unix.O_RDONLY, 0); !errors.Is(err, ErrIdentity) {
		t.Fatalf("revoked guard was re-enabled: %v", err)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}

	aliasParent := t.TempDir()
	alias := filepath.Join(aliasParent, "bind")
	if err := os.Mkdir(alias, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mount(root, alias, "", unix.MS_BIND, ""); err != nil {
		t.Logf("bind-alias check unavailable in this container: %v", err)
		return
	}
	defer func() { _ = unix.Unmount(alias, unix.MNT_DETACH) }()
	aliasMount := mountAtPoint(mustMountInfo(t), alias)
	aliasGeneration := loadVolumeTestGeneration(t, alias, identityForMount(aliasMount), "integration-account")
	rootGuard, err := openWithLockDirectory(generation, lockDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rootGuard.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := openWithLockDirectory(aliasGeneration, lockDir); !errors.Is(err, ErrLocked) {
		t.Fatalf("bind-alias writer error = %v", err)
	}
	t.Log("filesystem-wide lock rejected a bind-alias writer")
	heldFile, err := rootGuard.OpenFile("control/detached-probe", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Unmount(root, unix.MNT_DETACH); err != nil {
		t.Logf("detached-mount check unavailable in this container: %v", err)
		_ = heldFile.Close()
		return
	}
	if _, err := rootGuard.OpenFile("control/should-not-exist", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o600); !errors.Is(err, ErrIdentity) {
		t.Fatalf("detached mount open error = %v", err)
	}
	if _, err := heldFile.Write([]byte("must-not-write")); !errors.Is(err, ErrIdentity) {
		t.Fatalf("open file survived detached-mount revocation: %v", err)
	}
	if err := heldFile.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "control", "should-not-exist")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("detached guard wrote through the underlying path: %v", err)
	}
	if err := unix.Mount(alias, root, "", unix.MS_BIND, ""); err != nil {
		t.Fatalf("restore expected filesystem through bind mount: %v", err)
	}
	if _, err := rootGuard.OpenFile("control/should-not-exist", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o600); err == nil {
		t.Fatal("revoked guard wrote after expected volume was restored")
	}
	if err := rootGuard.Close(); err != nil {
		t.Fatal(err)
	}
	restored, err := openWithLockDirectory(generation, lockDir)
	if err != nil {
		t.Fatalf("fresh guard after restoring expected filesystem: %v", err)
	}
	if err := restored.Close(); err != nil {
		t.Fatal(err)
	}
	t.Log("detached mount revoked the old guard; a fresh guard accepted the restored filesystem")
	entries, err = os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Name() != "control" || entries[1].Name() != "mirror" {
		t.Fatalf("enrollment volume entries = %v", entries)
	}
}

func mountAtPoint(mounts []mountInfo, root string) mountInfo {
	for _, mounted := range mounts {
		if mounted.point == root {
			return mounted
		}
	}
	return mountInfo{}
}

func mustMountInfo(t *testing.T) []mountInfo {
	t.Helper()
	mounts, err := readMountInfo()
	if err != nil {
		t.Fatal(err)
	}
	return mounts
}

func identityForMount(mounted mountInfo) string {
	return formatExpectedIdentity(expectedIdentity{major: mounted.major, minor: mounted.minor, root: mounted.root, fstype: mounted.fstype, source: mounted.source})
}

func loadVolumeTestGeneration(t *testing.T, root, identity, account string) config.Generation {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	contents := strings.ReplaceAll(`{
  "schema_version": 2,
  "source": {"url":"https://cloud.example.test", "account":"alice", "root":"Documents", "secret_file":"/run/secrets/nc"},
  "storage": {"mode":"dedicated", "root":"/srv/ncsync", "mount_identity":"/dev/disk/by-uuid/example"}
}`, "/srv/ncsync", root)
	contents = strings.ReplaceAll(contents, "/dev/disk/by-uuid/example", identity)
	contents = strings.ReplaceAll(contents, `"account":"alice"`, `"account":"`+account+`"`)
	if err := os.WriteFile(configPath, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	return generation
}

func openRelative(rootFD int, name string, flags int, mode uint32) (*os.File, error) {
	fd, err := unix.Openat2(rootFD, name, &unix.OpenHow{
		Flags:   uint64(flags | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Mode:    uint64(mode),
		Resolve: openResolveBeneath,
	})
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}
