package state

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/volume"
)

const (
	modeTaggedIdentitySchemaVersion = 8
	repositorySchemaVersion         = modeTaggedIdentitySchemaVersion
	minimumSchemaVersion            = 1
	repositoryApplicationID         = 0x4e435359 // "NCSY"
	defaultCacheKiB                 = 4096
	maxPageSize                     = 256
)

// Reconciliation work states are indexed independently so a caller can rotate
// fairly between incremental discovery, full enumeration, post-child checks and
// content work.
const (
	WorkDirectoryScan = iota + 1
	WorkDirectoryCheck
	WorkContent
	WorkFullScan
	WorkExcluded
)

// Identity is copied from the independently validated enrollment descriptor.
// It deliberately contains no credential or DAV-client state.
type Identity struct {
	Mode             config.StorageMode
	MirrorID         string
	SourceURL        string
	Account          string
	RemoteRoot       string
	MountRoot        string
	Filesystem       string
	MountSource      string
	PolicyVersion    int64
	PolicyGeneration int64
}

// Options controls the SQLite page-cache target. It is a per-connection soft
// target, not a bound on SQLite's total or process memory.
type Options struct {
	CacheKiB int
}

const maxCacheKiB = int64(1<<31 - 1)

// Repository stores bounded, transactional mirror metadata. It does not own
// the volume guard; the caller must keep that guard open for this repository's
// entire lifetime.
type Repository struct {
	mu       sync.Mutex
	db       *sql.DB
	fs       *registeredVFS
	storage  *indexVFS
	access   storageAccess
	identity Identity
	options  Options
	name     string
	closed   bool
}

// Entry is a remote observation and optional local ownership proof. Digest is
// empty when bytes have not been independently verified.
type Entry struct {
	Path             string
	Kind             EntryKind
	RemoteID         string
	Validator        string
	RemoteSize       int64
	RemoteSizeKnown  bool
	RemoteChecksum   string
	Encrypted        bool
	ModifiedUnixNano int64
	ObservedUnixNano int64
	Owned            bool
	Digest           []byte
}

type EntryKind int

const (
	EntryFile EntryKind = iota + 1
	EntryDirectory
)

// Scan records a provisional enumeration. A scan is not authoritative for
// absence until CompleteScan commits its completion marker.
type Scan struct {
	ID         int64
	Prefix     string
	Generation int64
	Cursor     string
	StartedNS  int64
	Completed  bool
}

type ScanObservation struct {
	ScanID int64
	Entry  Entry
}

type Work struct {
	Path       string
	Kind       int
	State      int
	DueNS      int64
	Priority   int
	Generation int64
	Attempts   int64
}

// AuditProgress is the durable keyset cursor and truthful coverage summary for
// one independent content-verification pass.
type AuditProgress struct {
	Kind         int
	Cursor       string
	CursorValid  bool
	CycleStarted int64
	CycleSeen    int64
	CycleMissed  int64
	LastComplete int64
	LastMissed   int64
}

const (
	AuditLocal  = 1
	AuditRemote = 2
)

type AbsenceCandidate struct {
	Path             string
	ScanID           int64
	FirstSeenNS      int64
	LastSeenNS       int64
	Observations     int64
	PolicyGeneration int64
	BulkHold         bool
	DeleteAfterNS    int64
}

type Checkpoint struct {
	Path           string
	SourceIdentity string
	Validator      string
	Offset         int64
	Digest         []byte
	ArtifactRef    string
	ProgressUnixNS int64
}

// CheckpointReclaimCursor is an exclusive path cursor for fair bounded cleanup.
type CheckpointReclaimCursor struct {
	AfterPath string
	Valid     bool
}

type Intent struct {
	ID            string
	Version       int
	Kind          int
	Path          string
	State         int
	OldIdentity   string
	OldDigest     []byte
	NewIdentity   string
	NewDigest     []byte
	CreatedUnixNS int64
}

type storageFile interface {
	ReadAt([]byte, int64) (int, error)
	WriteAt([]byte, int64) (int, error)
	Truncate(int64) error
	Sync() error
	Stat() (fs.FileInfo, error)
	Close() error
}

type storageAccess interface {
	openFile(string, int, fs.FileMode) (storageFile, error)
	remove(string) error
	rename(string, string) error
	syncDirectory(string) error
	capacity() (volume.Capacity, error)
	revalidate() error
}

type guardedStorage struct{ guard *volume.Guard }

func (s guardedStorage) openFile(name string, flags int, mode fs.FileMode) (storageFile, error) {
	return s.guard.OpenFile(name, flags, mode)
}

func (s guardedStorage) remove(name string) error { return s.guard.Remove(name) }

func (s guardedStorage) rename(oldName, newName string) error {
	return s.guard.Rename(oldName, newName)
}

func (s guardedStorage) syncDirectory(name string) error { return s.guard.SyncDirectory(name) }

func (s guardedStorage) capacity() (volume.Capacity, error) { return s.guard.Capacity() }

func (s guardedStorage) revalidate() error { return s.guard.Revalidate() }

// OpenRepository opens the repository only after the caller has obtained and
// retained the verified filesystem-wide volume guard. Identity is read back
// from that guard's canonical enrollment descriptor.
func OpenRepository(guard *volume.Guard, policyGeneration int64, options Options) (*Repository, error) {
	if guard == nil {
		return nil, errors.New("state repository requires a verified volume guard")
	}
	if err := guard.Revalidate(); err != nil {
		return nil, fmt.Errorf("revalidate volume before opening state repository: %w", err)
	}
	descriptor, err := guard.EnrolledMirror()
	if err != nil {
		return nil, fmt.Errorf("read verified mirror identity before opening state repository: %w", err)
	}
	identity := identityFromEnrolledMirror(descriptor, policyGeneration)
	return openExistingRepository(guardedStorage{guard: guard}, identity, options)
}

// OpenInspectionRepository opens an existing index without migration,
// maintenance recovery, initialization, or writable SQLite handles. The caller
// must hold the storage guard for the complete inspection lifetime.
func OpenInspectionRepository(guard *volume.Guard, policyGeneration int64, options Options) (*Repository, error) {
	if guard == nil {
		return nil, errors.New("state inspection requires a verified volume guard")
	}
	if err := guard.Revalidate(); err != nil {
		return nil, fmt.Errorf("revalidate volume before state inspection: %w", err)
	}
	descriptor, err := guard.EnrolledMirror()
	if err != nil {
		return nil, fmt.Errorf("read verified mirror identity before state inspection: %w", err)
	}
	storage := guardedStorage{guard: guard}
	_, maintenanceExists, err := readMaintenance(storage)
	if err != nil {
		return nil, fmt.Errorf("inspect pending state maintenance: %w", err)
	}
	if maintenanceExists {
		return nil, errors.New("offline status unavailable while state recovery is pending")
	}
	for _, name := range []string{activeTempFile, maintenanceTemp} {
		_, exists, err := readControlFile(storage, name, 1024)
		if err != nil {
			return nil, fmt.Errorf("inspect pending state control publication: %w", err)
		}
		if exists {
			return nil, errors.New("offline status unavailable while a state control publication is pending")
		}
	}
	name, err := activeGeneration(storage)
	if err != nil {
		return nil, err
	}
	if err := rejectInspectionRecoveryArtifacts(storage, name); err != nil {
		return nil, err
	}
	exists, err := generationExists(storage, name)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, errors.New("state index is missing; offline status will not initialize or rebuild it")
	}
	info, err := generationInfo(storage, name)
	if err != nil {
		return nil, err
	}
	if info.Size() == 0 {
		return nil, errors.New("state index is empty or truncated; offline status will not rebuild it")
	}
	identity := identityFromEnrolledMirror(descriptor, policyGeneration)
	return openInspectionRepositoryAt(storage, identity, options, name)
}

func rejectInspectionRecoveryArtifacts(storage storageAccess, name string) error {
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		path := "control/" + name + suffix
		file, err := storage.openFile(path, os.O_RDONLY, 0)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect SQLite recovery artifact %q: %w", path, err)
		}
		closeErr := file.Close()
		if closeErr != nil {
			return fmt.Errorf("close SQLite recovery artifact %q: %w", path, closeErr)
		}
		return fmt.Errorf("offline status unavailable while SQLite recovery artifact %q is present", path)
	}
	return nil
}

// CreateRepository initializes a first empty index after explicit volume
// enrollment. It refuses any pre-existing generation or maintenance artifact;
// later missing/corrupt indexes require RebuildRepository instead.
func CreateRepository(guard *volume.Guard, policyGeneration int64, options Options) (*Repository, error) {
	if guard == nil {
		return nil, errors.New("state repository requires a verified volume guard")
	}
	if err := guard.Revalidate(); err != nil {
		return nil, fmt.Errorf("revalidate volume before creating state repository: %w", err)
	}
	descriptor, err := guard.EnrolledMirror()
	if err != nil {
		return nil, fmt.Errorf("read verified mirror identity before creating state repository: %w", err)
	}
	identity := identityFromEnrolledMirror(descriptor, policyGeneration)
	storage := guardedStorage{guard: guard}
	if err := ensureNoStateArtifacts(storage); err != nil {
		return nil, err
	}
	return openRepositoryAt(storage, identity, options, legacyGeneration)
}

// identityFromEnrolledMirror copies the binding from the guard-verified
// descriptor. Policy generation is supplied by the policy owner.
func identityFromEnrolledMirror(descriptor volume.MirrorDescriptor, policyGeneration int64) Identity {
	return Identity{
		Mode: descriptor.Mode, MirrorID: descriptor.MirrorID, SourceURL: descriptor.SourceURL, Account: descriptor.Account,
		RemoteRoot: descriptor.RemoteRoot, MountRoot: descriptor.MountRoot, Filesystem: descriptor.Filesystem,
		MountSource: descriptor.MountSource, PolicyVersion: int64(descriptor.PolicyVersion),
		PolicyGeneration: policyGeneration,
	}
}

func openRepository(storage storageAccess, identity Identity, options Options) (_ *Repository, retErr error) {
	return openRepositoryMode(storage, identity, options, true)
}

func openExistingRepository(storage storageAccess, identity Identity, options Options) (*Repository, error) {
	return openRepositoryMode(storage, identity, options, false)
}

func openRepositoryMode(storage storageAccess, identity Identity, options Options, allowInitialCreate bool) (_ *Repository, retErr error) {
	if storage == nil {
		return nil, errors.New("state repository requires guarded storage")
	}
	if err := validateIdentity(identity); err != nil {
		return nil, err
	}
	if options.CacheKiB == 0 {
		options.CacheKiB = defaultCacheKiB
	}
	if options.CacheKiB < 1 || int64(options.CacheKiB) > maxCacheKiB {
		return nil, errors.New("SQLite cache target must be between 1 KiB and the supported integer limit")
	}
	if err := storage.revalidate(); err != nil {
		return nil, fmt.Errorf("revalidate volume before state access: %w", err)
	}
	if err := prepareMaintenance(storage, identity); err != nil {
		return nil, fmt.Errorf("recover interrupted state maintenance: %w", err)
	}
	name, err := activeGeneration(storage)
	if err != nil {
		return nil, err
	}
	if name != legacyGeneration {
		exists, err := generationExists(storage, name)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("active state generation %q is missing; refusing to initialize an empty replacement", name)
		}
	} else if !allowInitialCreate {
		exists, err := generationExists(storage, name)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, errors.New("state index is missing; refusing empty initialization, rebuild it from complete source observations")
		}
		info, err := generationInfo(storage, name)
		if err != nil {
			return nil, err
		}
		if info.Size() == 0 {
			return nil, errors.New("state index is empty or truncated; preserve it and rebuild from complete source observations")
		}
	}
	repository, err := openRepositoryAt(storage, identity, options, name)
	if err != nil {
		return nil, err
	}
	if err := finishPublishedMaintenance(repository); err != nil {
		return nil, errors.Join(err, repository.Close())
	}
	return repository, nil
}

func openRepositoryAt(storage storageAccess, identity Identity, options Options, name string) (_ *Repository, retErr error) {
	if err := validateIdentity(identity); err != nil {
		return nil, err
	}
	if !validGenerationName(name) {
		return nil, errors.New("state repository generation name is invalid")
	}
	if options.CacheKiB == 0 {
		options.CacheKiB = defaultCacheKiB
	}
	if options.CacheKiB < 1 || int64(options.CacheKiB) > maxCacheKiB {
		return nil, errors.New("SQLite cache target must be between 1 KiB and the supported integer limit")
	}
	if err := storage.revalidate(); err != nil {
		return nil, fmt.Errorf("revalidate volume before state access: %w", err)
	}
	indexVFS := newIndexVFS(storage)
	registered, err := registerIndexVFS(indexVFS)
	if err != nil {
		return nil, fmt.Errorf("register confined SQLite VFS: %w", err)
	}
	db, err := openSQLite(registered.name, "ncsync-"+name, options.CacheKiB, indexVFS, false)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open SQLite state repository: %w", err), registered.Close(), indexVFS.drainErrors())
	}
	repository := &Repository{db: db, fs: registered, storage: indexVFS, access: storage, identity: identity, options: options, name: name}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, repository.Close())
		}
	}()
	if err := repository.initialize(context.Background(), identity, options.CacheKiB); err != nil {
		return nil, err
	}
	return repository, nil
}

func openInspectionRepositoryAt(storage storageAccess, identity Identity, options Options, name string) (_ *Repository, retErr error) {
	if err := validateIdentity(identity); err != nil {
		return nil, err
	}
	if !validGenerationName(name) {
		return nil, errors.New("state repository generation name is invalid")
	}
	if options.CacheKiB == 0 {
		options.CacheKiB = defaultCacheKiB
	}
	if options.CacheKiB < 1 || int64(options.CacheKiB) > maxCacheKiB {
		return nil, errors.New("SQLite cache target must be between 1 KiB and the supported integer limit")
	}
	if err := storage.revalidate(); err != nil {
		return nil, fmt.Errorf("revalidate volume before state inspection: %w", err)
	}
	indexVFS := newIndexVFS(storage)
	indexVFS.readOnly = true
	registered, err := registerIndexVFS(indexVFS)
	if err != nil {
		return nil, fmt.Errorf("register read-only confined SQLite VFS: %w", err)
	}
	db, err := openSQLite(registered.name, "ncsync-"+name, options.CacheKiB, indexVFS, true)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open read-only SQLite state repository: %w", err), registered.Close(), indexVFS.drainErrors())
	}
	repository := &Repository{db: db, fs: registered, storage: indexVFS, access: storage, identity: identity, options: options, name: name}
	if err := validateInspectionRepository(context.Background(), repository, identity); err != nil {
		return nil, errors.Join(err, repository.Close())
	}
	return repository, nil
}

func validateInspectionRepository(ctx context.Context, repository *Repository, identity Identity) (retErr error) {
	connection, err := repository.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire read-only SQLite inspection connection: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, connection.Close(), repository.storage.drainErrors()) }()
	var applicationID, schemaVersion int
	if err := connection.QueryRowContext(ctx, "PRAGMA application_id").Scan(&applicationID); err != nil {
		return fmt.Errorf("read inspected SQLite application ID: %w", err)
	}
	if err := connection.QueryRowContext(ctx, "PRAGMA user_version").Scan(&schemaVersion); err != nil {
		return fmt.Errorf("read inspected SQLite schema version: %w", err)
	}
	if schemaVersion < minimumSchemaVersion || schemaVersion > repositorySchemaVersion {
		return fmt.Errorf("inspected state repository schema %d is unsupported", schemaVersion)
	}
	if applicationID != repositoryApplicationID {
		return fmt.Errorf("inspected SQLite application ID %#x does not identify an ncsync repository", applicationID)
	}
	if err := checkIdentity(ctx, connection, identity, schemaVersion); err != nil {
		return err
	}
	if err := checkSchema(ctx, connection, schemaVersion); err != nil {
		return err
	}
	return nil
}

func validateIdentity(identity Identity) error {
	for label, value := range map[string]string{
		"mirror ID": identity.MirrorID, "source URL": identity.SourceURL,
		"account": identity.Account, "remote root": identity.RemoteRoot,
	} {
		if value == "" || len(value) > 16*1024 || strings.IndexByte(value, 0) >= 0 {
			return fmt.Errorf("state repository %s is empty or exceeds its supported size", label)
		}
	}
	switch identity.Mode {
	case config.StorageModeDedicated:
		for label, value := range map[string]string{
			"mount root": identity.MountRoot, "filesystem": identity.Filesystem, "mount source": identity.MountSource,
		} {
			if value == "" || len(value) > 16*1024 || strings.IndexByte(value, 0) >= 0 {
				return fmt.Errorf("state repository %s is empty or exceeds its supported size", label)
			}
		}
	case config.StorageModeDirectory:
		if identity.MountRoot != "" || identity.Filesystem != "" || identity.MountSource != "" {
			return errors.New("directory state identity must not contain dedicated mount binding")
		}
	default:
		return errors.New("state repository storage mode is invalid")
	}
	mirrorID, err := base64.RawURLEncoding.DecodeString(identity.MirrorID)
	if err != nil || len(mirrorID) != 16 || base64.RawURLEncoding.EncodeToString(mirrorID) != identity.MirrorID {
		return errors.New("state repository mirror ID must be a canonical 128-bit URL-safe identity")
	}
	if identity.PolicyVersion < 1 || identity.PolicyGeneration < 0 {
		return errors.New("state repository policy version or generation is invalid")
	}
	return nil
}

func (r *Repository) initialize(ctx context.Context, identity Identity, cacheKiB int) (retErr error) {
	connection, err := r.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire SQLite initialization connection: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, connection.Close(), r.storage.drainErrors()) }()

	var applicationID, schemaVersion int
	if err := connection.QueryRowContext(ctx, "PRAGMA application_id").Scan(&applicationID); err != nil {
		return fmt.Errorf("read SQLite application ID: %w", err)
	}
	if err := connection.QueryRowContext(ctx, "PRAGMA user_version").Scan(&schemaVersion); err != nil {
		return fmt.Errorf("read SQLite schema version: %w", err)
	}
	if schemaVersion > repositorySchemaVersion {
		return fmt.Errorf("state repository schema %d is newer than supported schema %d", schemaVersion, repositorySchemaVersion)
	}
	if schemaVersion != 0 && schemaVersion < minimumSchemaVersion {
		return fmt.Errorf("unsupported state repository schema %d", schemaVersion)
	}
	if applicationID != 0 && applicationID != repositoryApplicationID {
		return fmt.Errorf("SQLite application ID %#x does not identify an ncsync repository", applicationID)
	}
	var schemaObjectCount int
	if err := connection.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE name NOT LIKE 'sqlite_%'`).Scan(&schemaObjectCount); err != nil {
		return fmt.Errorf("inspect SQLite repository schema: %w", err)
	}
	if schemaVersion == 0 {
		if applicationID != 0 || schemaObjectCount != 0 {
			return errors.New("unversioned non-empty SQLite state is not rewritten")
		}
		if err := execOne(ctx, connection, "PRAGMA auto_vacuum=INCREMENTAL", "enable incremental SQLite page reclamation"); err != nil {
			return err
		}
		if err := createSchema(ctx, connection, identity); err != nil {
			return err
		}
	} else {
		if applicationID != repositoryApplicationID {
			return errors.New("state repository application ID is missing or invalid")
		}
		if err := checkIdentity(ctx, connection, identity, schemaVersion); err != nil {
			return err
		}
		if err := checkSchema(ctx, connection, schemaVersion); err != nil {
			return err
		}
	}

	if err := execOne(ctx, connection, "PRAGMA journal_mode=DELETE", "set SQLite rollback journal mode"); err != nil {
		return err
	}
	var journalMode string
	if err := connection.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil || !strings.EqualFold(journalMode, "delete") {
		return errors.Join(errors.New("SQLite rollback journal mode is not DELETE"), err)
	}
	if err := execOne(ctx, connection, "PRAGMA synchronous=FULL", "set SQLite full durability"); err != nil {
		return err
	}
	var synchronous int
	if err := connection.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous); err != nil || synchronous != 2 {
		return errors.Join(errors.New("SQLite synchronous mode is not FULL"), err)
	}
	if err := execOne(ctx, connection, "PRAGMA mmap_size=0", "disable SQLite memory mapping"); err != nil {
		return err
	}
	if err := execOne(ctx, connection, fmt.Sprintf("PRAGMA cache_size=-%d", cacheKiB), "set SQLite page-cache target"); err != nil {
		return err
	}
	return nil
}

func createSchema(ctx context.Context, connection *sql.Conn, identity Identity) error {
	tx, err := connection.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin state schema transaction: %w", err)
	}
	statements := []string{
		`CREATE TABLE repository_identity (singleton INTEGER PRIMARY KEY CHECK(singleton=1), storage_mode TEXT NOT NULL CHECK(storage_mode IN ('dedicated','directory')), mirror_id TEXT NOT NULL, source_url TEXT NOT NULL, account TEXT NOT NULL, remote_root TEXT NOT NULL, mount_root TEXT NOT NULL, filesystem TEXT NOT NULL, mount_source TEXT NOT NULL, policy_version INTEGER NOT NULL, policy_generation INTEGER NOT NULL)`,
		`CREATE TABLE entries (path TEXT PRIMARY KEY, kind INTEGER NOT NULL CHECK(kind IN (1,2)), remote_id TEXT NOT NULL, validator TEXT NOT NULL, remote_size INTEGER NOT NULL CHECK(remote_size>=0), remote_size_known INTEGER NOT NULL CHECK(remote_size_known IN (0,1)), remote_checksum TEXT NOT NULL, encrypted INTEGER NOT NULL CHECK(encrypted IN (0,1)), modified_ns INTEGER NOT NULL, observed_ns INTEGER NOT NULL, owned INTEGER NOT NULL CHECK(owned IN (0,1)), digest BLOB NOT NULL CHECK(length(digest) IN (0,32))) WITHOUT ROWID`,
		`CREATE TABLE scans (id INTEGER PRIMARY KEY, prefix TEXT NOT NULL, generation INTEGER NOT NULL, state INTEGER NOT NULL CHECK(state IN (0,1)), cursor TEXT NOT NULL, started_ns INTEGER NOT NULL, completed_ns INTEGER NOT NULL)`,
		`CREATE INDEX scans_prefix_generation ON scans(prefix,generation,id)`,
		`CREATE TABLE scan_observations (scan_id INTEGER NOT NULL, path TEXT NOT NULL, kind INTEGER NOT NULL CHECK(kind IN (1,2)), remote_id TEXT NOT NULL, validator TEXT NOT NULL, remote_size INTEGER NOT NULL CHECK(remote_size>=0), remote_size_known INTEGER NOT NULL CHECK(remote_size_known IN (0,1)), remote_checksum TEXT NOT NULL, encrypted INTEGER NOT NULL CHECK(encrypted IN (0,1)), modified_ns INTEGER NOT NULL, observed_ns INTEGER NOT NULL, PRIMARY KEY(scan_id,path)) WITHOUT ROWID`,
		`CREATE INDEX scan_observations_path ON scan_observations(scan_id,path)`,
		`CREATE TABLE work (path TEXT PRIMARY KEY, kind INTEGER NOT NULL, state INTEGER NOT NULL, due_ns INTEGER NOT NULL, priority INTEGER NOT NULL, generation INTEGER NOT NULL, attempts INTEGER NOT NULL CHECK(attempts>=0)) WITHOUT ROWID`,
		`CREATE INDEX work_due_state ON work(state,due_ns,priority,path)`,
		`CREATE TABLE absence_candidates (path TEXT PRIMARY KEY, scan_id INTEGER NOT NULL, first_seen_ns INTEGER NOT NULL, last_seen_ns INTEGER NOT NULL, observations INTEGER NOT NULL CHECK(observations>=0), policy_generation INTEGER NOT NULL, bulk_hold INTEGER NOT NULL DEFAULT 0 CHECK(bulk_hold IN (0,1)), delete_after_ns INTEGER NOT NULL DEFAULT 0) WITHOUT ROWID`,
		`CREATE INDEX absence_scan ON absence_candidates(scan_id,path)`,
		`CREATE TABLE absence_policy (singleton INTEGER PRIMARY KEY CHECK(singleton=1), enabled INTEGER NOT NULL CHECK(enabled IN (0,1)), generation INTEGER NOT NULL CHECK(generation>=0))`,
		`CREATE TABLE checkpoints (path TEXT PRIMARY KEY, source_identity TEXT NOT NULL, validator TEXT NOT NULL, byte_offset INTEGER NOT NULL CHECK(byte_offset>=0), digest BLOB NOT NULL CHECK(length(digest) IN (0,32)), artifact_ref TEXT NOT NULL, last_progress_ns INTEGER NOT NULL CHECK(last_progress_ns>=0)) WITHOUT ROWID`,
		`CREATE TABLE intents (id TEXT PRIMARY KEY, version INTEGER NOT NULL, kind INTEGER NOT NULL, path TEXT NOT NULL, state INTEGER NOT NULL, old_identity TEXT NOT NULL, old_digest BLOB NOT NULL CHECK(length(old_digest) IN (0,32)), new_identity TEXT NOT NULL, new_digest BLOB NOT NULL CHECK(length(new_digest) IN (0,32)), created_ns INTEGER NOT NULL) WITHOUT ROWID`,
		`CREATE INDEX intents_state_created ON intents(state,created_ns,id)`,
		`CREATE TABLE audit_progress (kind INTEGER PRIMARY KEY CHECK(kind IN (1,2)), cursor TEXT NOT NULL, cursor_valid INTEGER NOT NULL CHECK(cursor_valid IN (0,1)), cycle_started_ns INTEGER NOT NULL, cycle_seen INTEGER NOT NULL CHECK(cycle_seen>=0), cycle_missed INTEGER NOT NULL CHECK(cycle_missed>=0), last_complete_ns INTEGER NOT NULL, last_missed INTEGER NOT NULL CHECK(last_missed>=0))`,
		`INSERT INTO audit_progress(kind,cursor,cursor_valid,cycle_started_ns,cycle_seen,cycle_missed,last_complete_ns,last_missed) VALUES(1,'',0,0,0,0,0,0),(2,'',0,0,0,0,0,0)`,
		`CREATE TABLE audit_repairs (path TEXT PRIMARY KEY, detected_ns INTEGER NOT NULL CHECK(detected_ns>=0)) WITHOUT ROWID`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return errors.Join(fmt.Errorf("create state schema: %w", err), tx.Rollback())
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO repository_identity(singleton,storage_mode,mirror_id,source_url,account,remote_root,mount_root,filesystem,mount_source,policy_version,policy_generation) VALUES(1,?,?,?,?,?,?,?,?,?,?)`,
		identity.Mode, identity.MirrorID, identity.SourceURL, identity.Account, identity.RemoteRoot, identity.MountRoot, identity.Filesystem, identity.MountSource, identity.PolicyVersion, identity.PolicyGeneration); err != nil {
		return errors.Join(fmt.Errorf("store repository identity: %w", err), tx.Rollback())
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO absence_policy(singleton,enabled,generation) VALUES(1,0,?)`, identity.PolicyGeneration); err != nil {
		return errors.Join(fmt.Errorf("initialize absence policy: %w", err), tx.Rollback())
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id=%d", repositoryApplicationID)); err != nil {
		return errors.Join(fmt.Errorf("set SQLite application ID: %w", err), tx.Rollback())
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version=%d", repositorySchemaVersion)); err != nil {
		return errors.Join(fmt.Errorf("set SQLite schema version: %w", err), tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit state schema transaction: %w", err)
	}
	return nil
}

func checkIdentity(ctx context.Context, connection *sql.Conn, expected Identity, schema int) error {
	var actual Identity
	query := `SELECT mirror_id,source_url,account,remote_root,mount_root,filesystem,mount_source,policy_version,policy_generation FROM repository_identity WHERE singleton=1`
	var err error
	if schema >= modeTaggedIdentitySchemaVersion {
		query = `SELECT storage_mode,mirror_id,source_url,account,remote_root,mount_root,filesystem,mount_source,policy_version,policy_generation FROM repository_identity WHERE singleton=1`
		err = connection.QueryRowContext(ctx, query).Scan(
			&actual.Mode, &actual.MirrorID, &actual.SourceURL, &actual.Account, &actual.RemoteRoot, &actual.MountRoot, &actual.Filesystem, &actual.MountSource, &actual.PolicyVersion, &actual.PolicyGeneration)
	} else {
		err = connection.QueryRowContext(ctx, query).Scan(
			&actual.MirrorID, &actual.SourceURL, &actual.Account, &actual.RemoteRoot, &actual.MountRoot, &actual.Filesystem, &actual.MountSource, &actual.PolicyVersion, &actual.PolicyGeneration)
		actual.Mode = config.StorageModeDedicated
	}
	if err != nil {
		return fmt.Errorf("read persisted state identity: %w", err)
	}
	if schema < modeTaggedIdentitySchemaVersion && expected.Mode != config.StorageModeDedicated {
		return errors.New("state repository predates mode-tagged identity; directory mode cannot use a legacy index")
	}
	if actual.Mode != expected.Mode || actual.MirrorID != expected.MirrorID || actual.SourceURL != expected.SourceURL || actual.Account != expected.Account || actual.RemoteRoot != expected.RemoteRoot || actual.MountRoot != expected.MountRoot || actual.Filesystem != expected.Filesystem || actual.MountSource != expected.MountSource || actual.PolicyVersion != expected.PolicyVersion {
		return errors.New("state repository mode, mirror, source, account, root, volume, or policy identity differs")
	}
	return nil
}

func checkSchema(ctx context.Context, connection *sql.Conn, version int) error {
	var tableCount, indexCount int
	tableQuery := `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('repository_identity','entries','scans','scan_observations','work','absence_candidates','checkpoints','intents')`
	wantTables := 8
	if version >= 4 {
		tableQuery = `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('repository_identity','entries','scans','scan_observations','work','absence_candidates','absence_policy','checkpoints','intents')`
		wantTables = 9
	}
	if version >= 6 {
		tableQuery = `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('repository_identity','entries','scans','scan_observations','work','absence_candidates','absence_policy','checkpoints','intents','audit_progress','audit_repairs')`
		wantTables = 11
	}
	if version >= 7 {
		if _, err := connection.ExecContext(ctx, `SELECT last_progress_ns FROM checkpoints LIMIT 0`); err != nil {
			return fmt.Errorf("verify durable checkpoint progress timestamp: %w", err)
		}
	}
	if version >= modeTaggedIdentitySchemaVersion {
		if _, err := connection.ExecContext(ctx, `SELECT storage_mode FROM repository_identity LIMIT 0`); err != nil {
			return fmt.Errorf("verify mode-tagged repository identity: %w", err)
		}
	}
	if err := connection.QueryRowContext(ctx, tableQuery).Scan(&tableCount); err != nil {
		return fmt.Errorf("verify state repository tables: %w", err)
	}
	if err := connection.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type='index' AND name IN ('scans_prefix_generation','scan_observations_path','work_due_state','absence_scan','intents_state_created')`).Scan(&indexCount); err != nil {
		return fmt.Errorf("verify state repository indexes: %w", err)
	}
	if tableCount != wantTables || indexCount != 5 {
		return errors.New("state repository schema is incomplete")
	}
	query := `SELECT path,kind,remote_id,validator,remote_size,modified_ns,observed_ns,owned,digest FROM entries LIMIT 0`
	if version >= 3 {
		query = `SELECT path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,modified_ns,observed_ns,owned,digest FROM entries LIMIT 0`
	}
	if version >= 5 {
		query = `SELECT path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,owned,digest FROM entries LIMIT 0`
	}
	if version >= 6 {
		if _, err := connection.ExecContext(ctx, `SELECT kind,cursor,cursor_valid,cycle_started_ns,cycle_seen,cycle_missed,last_complete_ns,last_missed FROM audit_progress LIMIT 0`); err != nil {
			return fmt.Errorf("verify durable audit progress table: %w", err)
		}
		if _, err := connection.ExecContext(ctx, `SELECT path,detected_ns FROM audit_repairs LIMIT 0`); err != nil {
			return fmt.Errorf("verify pending audit repairs table: %w", err)
		}
	}
	if _, err := connection.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("verify state entry columns: %w", err)
	}
	if version >= 4 {
		if _, err := connection.ExecContext(ctx, `SELECT bulk_hold,delete_after_ns FROM absence_candidates LIMIT 0`); err != nil {
			return fmt.Errorf("verify absence candidate hold columns: %w", err)
		}
		if _, err := connection.ExecContext(ctx, `SELECT enabled,generation FROM absence_policy LIMIT 0`); err != nil {
			return fmt.Errorf("verify absence policy table: %w", err)
		}
	}
	if version >= 5 {
		if _, err := connection.ExecContext(ctx, `SELECT encrypted FROM entries LIMIT 0`); err != nil {
			return fmt.Errorf("verify encrypted-entry metadata: %w", err)
		}
		if _, err := connection.ExecContext(ctx, `SELECT encrypted FROM scan_observations LIMIT 0`); err != nil {
			return fmt.Errorf("verify encrypted-scan metadata: %w", err)
		}
	}
	return nil
}

// Identity returns the immutable enrollment identity bound to this repository.
func (r *Repository) Identity() Identity { return r.identity }

// SchemaVersion reports the validated on-disk repository schema without
// changing generations or running migrations.
func (r *Repository) SchemaVersion(ctx context.Context) (int, error) {
	version, err := schemaVersion(ctx, r.db)
	if err != nil {
		return 0, errors.Join(fmt.Errorf("read state schema version: %w", err), r.storage.drainErrors())
	}
	return version, r.storage.drainErrors()
}

// PolicyGeneration reports the last generation persisted with the mirror's
// current identity. A changed generation is left for reconciliation owners to
// invalidate transactionally; it does not make the source/volume identity wrong.
func (r *Repository) PolicyGeneration(ctx context.Context) (int64, error) {
	var generation int64
	err := r.db.QueryRowContext(ctx, `SELECT policy_generation FROM repository_identity WHERE singleton=1`).Scan(&generation)
	if err != nil {
		return 0, errors.Join(fmt.Errorf("read persisted policy generation: %w", err), r.storage.drainErrors())
	}
	return generation, r.storage.drainErrors()
}

// ConfigureAbsencePolicy invalidates all prior deletion evidence when deletion
// is toggled or the effective policy generation changes. Disabled policy always
// cancels candidates, so re-enabling starts with fresh observations.
func (r *Repository) ConfigureAbsencePolicy(ctx context.Context, enabled bool, generation int64) error {
	if generation < 0 {
		return errors.New("absence policy generation is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		var oldEnabled int
		var oldGeneration int64
		if err := tx.QueryRowContext(ctx, `SELECT enabled,generation FROM absence_policy WHERE singleton=1`).Scan(&oldEnabled, &oldGeneration); err != nil {
			return fmt.Errorf("read persisted absence policy: %w", err)
		}
		if !enabled || oldEnabled != boolToInt(enabled) || oldGeneration != generation {
			if _, err := tx.ExecContext(ctx, `DELETE FROM absence_candidates`); err != nil {
				return fmt.Errorf("invalidate candidates after absence policy change: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE absence_policy SET enabled=?,generation=? WHERE singleton=1`, boolToInt(enabled), generation); err != nil {
			return fmt.Errorf("persist effective absence policy: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE repository_identity SET policy_generation=? WHERE singleton=1`, generation); err != nil {
			return fmt.Errorf("persist repository policy generation: %w", err)
		}
		return nil
	})
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// ResetAbsenceAges conservatively invalidates elapsed-time proof at process
// startup. Complete scans must establish new evidence in this process before a
// persisted candidate can mature.
func (r *Repository) ResetAbsenceAges(ctx context.Context, nowNS int64) error {
	if nowNS < 0 {
		return errors.New("absence session start time is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE absence_candidates SET first_seen_ns=?,last_seen_ns=?,observations=0,bulk_hold=0,delete_after_ns=?`, nowNS, nowNS, addDurationSaturated(nowNS, normalAbsenceGrace))
		if err != nil {
			return fmt.Errorf("reset absence confirmation ages for a new process session: %w", err)
		}
		return nil
	})
}

func execOne(ctx context.Context, connection *sql.Conn, statement, action string) error {
	if _, err := connection.ExecContext(ctx, statement); err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	return nil
}

func (r *Repository) withTx(ctx context.Context, operation func(*sql.Tx) error) (retErr error) {
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return errors.New("state repository is closed")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return errors.Join(fmt.Errorf("begin state transaction: %w", err), r.storage.drainErrors())
	}
	if err := operation(tx); err != nil {
		return errors.Join(err, tx.Rollback(), r.storage.drainErrors())
	}
	if err := tx.Commit(); err != nil {
		return errors.Join(fmt.Errorf("commit state transaction: %w", err), r.storage.drainErrors())
	}
	return r.storage.drainErrors()
}

// PutEntry transactionally stores one validated observation/ownership record.
func (r *Repository) PutEntry(ctx context.Context, entry Entry) error {
	return r.PutEntries(ctx, []Entry{entry})
}

// PutEntries writes one bounded batch in a single transaction. Batches above
// 256 rows are rejected instead of retaining caller-sized work in the store.
func (r *Repository) PutEntries(ctx context.Context, entries []Entry) error {
	if len(entries) == 0 || len(entries) > maxPageSize {
		return fmt.Errorf("state batch must contain between 1 and %d records", maxPageSize)
	}
	for _, entry := range entries {
		if err := validateEntry(entry); err != nil {
			return err
		}
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		for _, entry := range entries {
			owned := 0
			if entry.Owned {
				owned = 1
			}
			known := remoteSizeKnownInt(entry)
			digest := nonNilBytes(entry.Digest)
			_, err := tx.ExecContext(ctx, `INSERT INTO entries(path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,owned,digest) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(path) DO UPDATE SET kind=excluded.kind,remote_id=excluded.remote_id,validator=excluded.validator,remote_size=excluded.remote_size,remote_size_known=excluded.remote_size_known,remote_checksum=excluded.remote_checksum,encrypted=excluded.encrypted,modified_ns=excluded.modified_ns,observed_ns=excluded.observed_ns,owned=excluded.owned,digest=excluded.digest`,
				entry.Path, entry.Kind, entry.RemoteID, entry.Validator, entry.RemoteSize, known, entry.RemoteChecksum, boolToInt(entry.Encrypted), entry.ModifiedUnixNano, entry.ObservedUnixNano, owned, digest)
			if err != nil {
				return fmt.Errorf("store entry observation: %w", err)
			}
		}
		return nil
	})
}

func remoteSizeKnownInt(entry Entry) int {
	if entry.RemoteSizeKnown || entry.RemoteSize > 0 {
		return 1
	}
	return 0
}

func nonNilBytes(value []byte) []byte {
	if value == nil {
		return []byte{}
	}
	return value
}

func validateEntry(entry Entry) error {
	if err := validatePath(entry.Path); err != nil {
		return err
	}
	if entry.Kind != EntryFile && entry.Kind != EntryDirectory {
		return errors.New("entry kind is invalid")
	}
	if entry.RemoteSize < 0 || (len(entry.Digest) != 0 && len(entry.Digest) != 32) {
		return errors.New("entry size or digest is invalid")
	}
	if len(entry.RemoteID) > 4096 || len(entry.Validator) > 4096 || len(entry.RemoteChecksum) > 4096 {
		return errors.New("entry identity or validator exceeds the supported size")
	}
	return nil
}

func validatePath(path string) error {
	if len(path) > 4096 || strings.IndexByte(path, 0) >= 0 || strings.HasPrefix(path, "/") {
		return errors.New("repository path is absolute or exceeds the supported size")
	}
	if path == "" {
		return nil
	}
	for _, component := range strings.Split(path, "/") {
		if component == "" || component == "." || component == ".." {
			return errors.New("repository path contains an invalid component")
		}
	}
	return nil
}

// GetEntry reads one record without building a process-wide index.
func (r *Repository) GetEntry(ctx context.Context, path string) (Entry, bool, error) {
	if err := validatePath(path); err != nil {
		return Entry{}, false, err
	}
	var entry Entry
	var owned int
	var known int
	var encrypted int
	err := r.db.QueryRowContext(ctx, `SELECT path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,owned,digest FROM entries WHERE path=?`, path).Scan(
		&entry.Path, &entry.Kind, &entry.RemoteID, &entry.Validator, &entry.RemoteSize, &known, &entry.RemoteChecksum, &encrypted, &entry.ModifiedUnixNano, &entry.ObservedUnixNano, &owned, &entry.Digest)
	if errors.Is(err, sql.ErrNoRows) {
		return Entry{}, false, r.storage.drainErrors()
	}
	if err != nil {
		return Entry{}, false, errors.Join(fmt.Errorf("read entry: %w", err), r.storage.drainErrors())
	}
	entry.Owned = owned != 0
	entry.RemoteSizeKnown = known != 0
	entry.Encrypted = encrypted != 0
	return entry, true, r.storage.drainErrors()
}

// EntriesPage returns a bounded lexicographic page. A nil cursor starts at the
// first key (including the root entry); a non-nil cursor is exclusive.
func (r *Repository) EntriesPage(ctx context.Context, after *string, limit int) ([]Entry, error) {
	var rows *sql.Rows
	var err error
	if after == nil {
		rows, err = r.db.QueryContext(ctx, `SELECT path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,owned,digest FROM entries ORDER BY path LIMIT ?`, boundedPageSize(limit))
	} else {
		if err := validatePath(*after); err != nil {
			return nil, err
		}
		rows, err = r.db.QueryContext(ctx, `SELECT path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,owned,digest FROM entries WHERE path>? ORDER BY path LIMIT ?`, *after, boundedPageSize(limit))
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("query entry page: %w", err), r.storage.drainErrors())
	}
	limit = boundedPageSize(limit)
	entries := make([]Entry, 0, limit)
	for rows.Next() {
		var entry Entry
		var owned int
		var known int
		var encrypted int
		if err := rows.Scan(&entry.Path, &entry.Kind, &entry.RemoteID, &entry.Validator, &entry.RemoteSize, &known, &entry.RemoteChecksum, &encrypted, &entry.ModifiedUnixNano, &entry.ObservedUnixNano, &owned, &entry.Digest); err != nil {
			return nil, errors.Join(fmt.Errorf("scan entry page: %w", err), rows.Close(), r.storage.drainErrors())
		}
		entry.Owned = owned != 0
		entry.RemoteSizeKnown = known != 0
		entry.Encrypted = encrypted != 0
		entries = append(entries, entry)
	}
	return entries, errors.Join(rows.Err(), rows.Close(), r.storage.drainErrors())
}

// GetAuditProgress returns the persistent cursor and latest cycle evidence for
// an independent local or remote content audit.
func (r *Repository) GetAuditProgress(ctx context.Context, kind int) (AuditProgress, error) {
	if kind != AuditLocal && kind != AuditRemote {
		return AuditProgress{}, errors.New("content audit kind is invalid")
	}
	var progress AuditProgress
	var cursorValid int
	err := r.db.QueryRowContext(ctx, `SELECT kind,cursor,cursor_valid,cycle_started_ns,cycle_seen,cycle_missed,last_complete_ns,last_missed FROM audit_progress WHERE kind=?`, kind).Scan(
		&progress.Kind, &progress.Cursor, &cursorValid, &progress.CycleStarted, &progress.CycleSeen, &progress.CycleMissed, &progress.LastComplete, &progress.LastMissed)
	if err != nil {
		return AuditProgress{}, errors.Join(fmt.Errorf("read durable content-audit progress: %w", err), r.storage.drainErrors())
	}
	progress.CursorValid = cursorValid != 0
	return progress, r.storage.drainErrors()
}

// AdvanceAuditProgress commits a bounded audit batch and its keyset cursor in
// one transaction. An incomplete cycle never advances last_complete_ns.
func (r *Repository) AdvanceAuditProgress(ctx context.Context, kind int, cursor string, seen, missed int64, cycleDone bool, nowNS int64) error {
	if kind != AuditLocal && kind != AuditRemote || seen < 0 || missed < 0 || missed > seen || nowNS < 0 {
		return errors.New("content audit progress is invalid")
	}
	if !cycleDone {
		if err := validatePath(cursor); err != nil {
			return err
		}
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		var oldMissed int64
		if err := tx.QueryRowContext(ctx, `SELECT cycle_missed FROM audit_progress WHERE kind=?`, kind).Scan(&oldMissed); err != nil {
			return fmt.Errorf("read audit cycle failures: %w", err)
		}
		cycleMissed := oldMissed + missed
		if cycleDone {
			lastComplete := int64(0)
			if cycleMissed == 0 {
				lastComplete = nowNS
			}
			result, err := tx.ExecContext(ctx, `UPDATE audit_progress SET cursor='',cursor_valid=0,cycle_started_ns=?,cycle_seen=0,cycle_missed=0,last_complete_ns=CASE WHEN ?>0 THEN ? ELSE last_complete_ns END,last_missed=? WHERE kind=?`, nowNS, lastComplete, lastComplete, cycleMissed, kind)
			if err != nil {
				return fmt.Errorf("finish durable content-audit cycle: %w", err)
			}
			if count, err := result.RowsAffected(); err != nil || count != 1 {
				return errors.Join(errors.New("content-audit progress row is missing"), err)
			}
			return nil
		}
		result, err := tx.ExecContext(ctx, `UPDATE audit_progress SET cursor=?,cursor_valid=1,cycle_started_ns=CASE WHEN cycle_started_ns=0 THEN ? ELSE cycle_started_ns END,cycle_seen=cycle_seen+?,cycle_missed=cycle_missed+? WHERE kind=?`, cursor, nowNS, seen, missed, kind)
		if err != nil {
			return fmt.Errorf("advance durable content-audit cursor: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("content-audit progress row is missing"), err)
		}
		return nil
	})
}

// QueueAuditRepair leaves transfer ownership, source validation, staging and
// publication to the normal content-work path.
func (r *Repository) QueueAuditRepair(ctx context.Context, path string, dueNS int64) error {
	if err := validatePath(path); err != nil {
		return err
	}
	if path == "" || dueNS < 0 {
		return errors.New("audit repair path or deadline is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO audit_repairs(path,detected_ns) SELECT path,? FROM entries WHERE path=? AND kind=? AND owned=1 AND encrypted=0 ON CONFLICT(path) DO UPDATE SET detected_ns=MIN(audit_repairs.detected_ns,excluded.detected_ns)`, dueNS, path, EntryFile)
		if err != nil {
			return fmt.Errorf("retain independent audit repair request: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count == 0 {
			return errors.Join(errors.New("audit repair no longer refers to an owned accessible file"), err)
		}
		parent := ""
		if slash := strings.LastIndexByte(path, '/'); slash >= 0 {
			parent = path[:slash]
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts) VALUES(?,?,?,?,1,0,0) ON CONFLICT(path) DO UPDATE SET kind=excluded.kind,state=excluded.state,due_ns=MIN(work.due_ns,excluded.due_ns),priority=MAX(work.priority,excluded.priority),attempts=0`, parent, EntryDirectory, WorkDirectoryScan, dueNS); err != nil {
			return fmt.Errorf("schedule fresh parent validation for audited repair: %w", err)
		}
		return nil
	})
}

// HasAuditRepair reports whether independent byte verification authorized a
// normal publication to replace a locally mismatched owned file.
func (r *Repository) HasAuditRepair(ctx context.Context, path string) (bool, error) {
	if err := validatePath(path); err != nil {
		return false, err
	}
	var exists int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM audit_repairs WHERE path=?`, path).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, r.storage.drainErrors()
	}
	if err != nil {
		return false, errors.Join(fmt.Errorf("read independent audit repair evidence: %w", err), r.storage.drainErrors())
	}
	return true, r.storage.drainErrors()
}

func boundedPageSize(limit int) int {
	if limit <= 0 || limit > maxPageSize {
		return maxPageSize
	}
	return limit
}

func (r *Repository) BeginScan(ctx context.Context, scan Scan) error {
	if err := validatePath(scan.Prefix); err != nil {
		return err
	}
	if scan.ID < 1 || scan.Generation < 1 || scan.StartedNS < 0 || len(scan.Cursor) > 4096 {
		return errors.New("scan generation or cursor is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO scans(id,prefix,generation,state,cursor,started_ns,completed_ns) VALUES(?,?,?,0,?,?,0)`, scan.ID, scan.Prefix, scan.Generation, scan.Cursor, scan.StartedNS)
		if err != nil {
			return fmt.Errorf("begin provisional scan: %w", err)
		}
		return nil
	})
}

// StartScan allocates a durable scan ID and monotonically increasing generation
// for prefix. A prior incomplete scan for that prefix is restarted in place
// after its provisional observations are discarded; it never represented
// complete coverage, and repeated failures do not grow the scans table.
func (r *Repository) StartScan(ctx context.Context, prefix string, startedNS int64) (Scan, error) {
	if err := validatePath(prefix); err != nil {
		return Scan{}, err
	}
	if startedNS < 0 {
		return Scan{}, errors.New("scan start time is invalid")
	}
	var scan Scan
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(generation),0)+1 FROM scans`).Scan(&scan.Generation); err != nil {
			return fmt.Errorf("allocate scan generation: %w", err)
		}
		scan.Prefix = prefix
		scan.StartedNS = startedNS
		var openID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM scans WHERE prefix=? AND state=0 ORDER BY id DESC LIMIT 1`, prefix).Scan(&openID)
		if err == nil {
			scan.ID = openID
			if _, err := tx.ExecContext(ctx, `DELETE FROM scan_observations WHERE scan_id=?`, scan.ID); err != nil {
				return fmt.Errorf("discard prior provisional scan observations: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE scans SET generation=?,cursor='',started_ns=?,completed_ns=0 WHERE id=? AND state=0`, scan.Generation, scan.StartedNS, scan.ID); err != nil {
				return fmt.Errorf("restart incomplete scan generation: %w", err)
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find incomplete scan generation: %w", err)
		}
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0)+1 FROM scans`).Scan(&scan.ID); err != nil {
			return fmt.Errorf("allocate scan ID: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO scans(id,prefix,generation,state,cursor,started_ns,completed_ns) VALUES(?,?,?,0,'',?,0)`, scan.ID, scan.Prefix, scan.Generation, scan.StartedNS); err != nil {
			return fmt.Errorf("begin durable scan generation: %w", err)
		}
		return nil
	})
	return scan, err
}

func (r *Repository) CompleteScan(ctx context.Context, id, completedNS int64) error {
	if id < 1 || completedNS < 0 {
		return errors.New("scan ID or completion time is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE scans SET state=1,completed_ns=? WHERE id=? AND state=0`, completedNS, id)
		if err != nil {
			return fmt.Errorf("complete provisional scan: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("provisional scan does not exist or is already complete"), err)
		}
		return nil
	})
}

func (r *Repository) UpdateScanProgress(ctx context.Context, id int64, cursor string) error {
	if id < 1 || len(cursor) > 4096 {
		return errors.New("scan ID or cursor is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE scans SET cursor=? WHERE id=? AND state=0`, cursor, id)
		if err != nil {
			return fmt.Errorf("update provisional scan cursor: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("provisional scan does not exist or is complete"), err)
		}
		return nil
	})
}

func (r *Repository) PutScanObservation(ctx context.Context, observation ScanObservation) error {
	if observation.ScanID < 1 {
		return errors.New("scan observation ID is invalid")
	}
	if err := validateEntry(observation.Entry); err != nil {
		return err
	}
	entry := observation.Entry
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO scan_observations(scan_id,path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns) SELECT ?,?,?,?,?,?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM scans WHERE id=? AND state=0) ON CONFLICT(scan_id,path) DO UPDATE SET kind=excluded.kind,remote_id=excluded.remote_id,validator=excluded.validator,remote_size=excluded.remote_size,remote_size_known=excluded.remote_size_known,remote_checksum=excluded.remote_checksum,encrypted=excluded.encrypted,modified_ns=excluded.modified_ns,observed_ns=excluded.observed_ns`, observation.ScanID, entry.Path, entry.Kind, entry.RemoteID, entry.Validator, entry.RemoteSize, remoteSizeKnownInt(entry), entry.RemoteChecksum, boolToInt(entry.Encrypted), entry.ModifiedUnixNano, entry.ObservedUnixNano, observation.ScanID)
		if err != nil {
			return fmt.Errorf("store provisional scan observation: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("scan observation requires an open provisional scan"), err)
		}
		return nil
	})
}

// PutScanObservations stores a bounded batch in one transaction. Observations
// remain provisional until a successful listing is finalized.
func (r *Repository) PutScanObservations(ctx context.Context, observations []ScanObservation) error {
	if len(observations) == 0 || len(observations) > maxPageSize {
		return fmt.Errorf("scan observation batch must contain between 1 and %d records", maxPageSize)
	}
	for _, observation := range observations {
		if observation.ScanID < 1 {
			return errors.New("scan observation ID is invalid")
		}
		if err := validateEntry(observation.Entry); err != nil {
			return err
		}
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		for _, observation := range observations {
			entry := observation.Entry
			result, err := tx.ExecContext(ctx, `INSERT INTO scan_observations(scan_id,path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns) SELECT ?,?,?,?,?,?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM scans WHERE id=? AND state=0) ON CONFLICT(scan_id,path) DO UPDATE SET kind=excluded.kind,remote_id=excluded.remote_id,validator=excluded.validator,remote_size=excluded.remote_size,remote_size_known=excluded.remote_size_known,remote_checksum=excluded.remote_checksum,encrypted=excluded.encrypted,modified_ns=excluded.modified_ns,observed_ns=excluded.observed_ns`, observation.ScanID, entry.Path, entry.Kind, entry.RemoteID, entry.Validator, entry.RemoteSize, remoteSizeKnownInt(entry), entry.RemoteChecksum, boolToInt(entry.Encrypted), entry.ModifiedUnixNano, entry.ObservedUnixNano, observation.ScanID)
			if err != nil {
				return fmt.Errorf("store provisional scan observation: %w", err)
			}
			if count, err := result.RowsAffected(); err != nil || count != 1 {
				return errors.Join(errors.New("scan observation requires an open provisional scan"), err)
			}
		}
		return nil
	})
}

// CommitDirectoryScan atomically commits the completed listing, stores its
// observations, schedules changed children, and leaves the directory pending
// a post-child check against this scan's self observation.
func (r *Repository) CommitDirectoryScan(ctx context.Context, id, completedNS, nowNS int64) error {
	return r.commitDirectoryScan(ctx, id, completedNS, nowNS, false)
}

// CommitFullDirectoryScan commits a complete listing and schedules every direct
// child directory for another forced enumeration, even when its metadata is
// unchanged. File content work remains limited to changed observations.
func (r *Repository) CommitFullDirectoryScan(ctx context.Context, id, completedNS, nowNS int64) error {
	return r.commitDirectoryScan(ctx, id, completedNS, nowNS, true)
}

func (r *Repository) commitDirectoryScan(ctx context.Context, id, completedNS, nowNS int64, full bool) error {
	if id < 1 || completedNS < 0 || nowNS < 0 {
		return errors.New("directory scan identity or timestamp is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		var prefix string
		var scanState int
		if err := tx.QueryRowContext(ctx, `SELECT prefix,state FROM scans WHERE id=?`, id).Scan(&prefix, &scanState); err != nil {
			return fmt.Errorf("read directory scan: %w", err)
		}
		if scanState != 0 {
			return errors.New("directory scan is not provisional")
		}
		var selfKind int
		if err := tx.QueryRowContext(ctx, `SELECT kind FROM scan_observations WHERE scan_id=? AND path=?`, id, prefix).Scan(&selfKind); err != nil {
			return fmt.Errorf("directory scan omitted its self observation: %w", err)
		}
		if selfKind != int(EntryDirectory) {
			return errors.New("directory scan self observation is not a directory")
		}
		fullFlag := 0
		if full {
			fullFlag = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts)
			SELECT o.path,o.kind,CASE WHEN o.encrypted=1 THEN ? WHEN ?=1 AND o.kind=2 THEN ? WHEN o.kind=2 THEN ? ELSE ? END,?,0,?,0
			FROM scan_observations o LEFT JOIN entries e ON e.path=o.path
			WHERE o.scan_id=? AND o.path<>? AND ((?=1 AND o.kind=2) OR e.path IS NULL OR e.owned=0 OR e.kind<>o.kind OR e.remote_id<>o.remote_id OR e.validator<>o.validator OR e.remote_size<>o.remote_size OR e.remote_size_known<>o.remote_size_known OR e.remote_checksum<>o.remote_checksum OR e.encrypted<>o.encrypted OR e.modified_ns<>o.modified_ns)
			ON CONFLICT(path) DO UPDATE SET kind=excluded.kind,state=excluded.state,due_ns=MIN(work.due_ns,excluded.due_ns),generation=excluded.generation,attempts=0`, WorkExcluded, fullFlag, WorkFullScan, WorkDirectoryScan, WorkContent, nowNS, id, id, prefix, fullFlag); err != nil {
			return fmt.Errorf("schedule changed directory-scan children: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO entries(path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,owned,digest)
			SELECT path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,0,X'' FROM scan_observations WHERE scan_id=?
			ON CONFLICT(path) DO UPDATE SET kind=excluded.kind,remote_id=excluded.remote_id,validator=excluded.validator,remote_size=excluded.remote_size,remote_size_known=excluded.remote_size_known,remote_checksum=excluded.remote_checksum,encrypted=excluded.encrypted,modified_ns=excluded.modified_ns,observed_ns=excluded.observed_ns`, id); err != nil {
			return fmt.Errorf("commit directory scan observations: %w", err)
		}
		if err := markEncryptedDescendants(ctx, tx, id, nowNS); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts)
			SELECT o.path,o.kind,?, ?,1,0,0 FROM audit_repairs a
			JOIN scan_observations o ON o.path=a.path AND o.scan_id=?
			JOIN entries e ON e.path=o.path
			WHERE e.kind=? AND e.owned=1 AND o.encrypted=0
			ON CONFLICT(path) DO UPDATE SET kind=excluded.kind,state=excluded.state,due_ns=MIN(work.due_ns,excluded.due_ns),priority=MAX(work.priority,excluded.priority),attempts=0`, WorkContent, nowNS, id, EntryFile); err != nil {
			return fmt.Errorf("schedule forced audit repair after fresh listing: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM audit_repairs
			WHERE CASE WHEN instr(path,'/')=0 THEN '' ELSE substr(path,1,instr(path,'/')-1) END=?
			AND NOT EXISTS(SELECT 1 FROM scan_observations o JOIN entries e ON e.path=o.path
				WHERE o.scan_id=? AND o.path=audit_repairs.path AND o.kind=? AND o.encrypted=0 AND e.owned=1)`, prefix, id, EntryFile); err != nil {
			return fmt.Errorf("resolve absent or excluded audit repair markers after complete parent listing: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts) VALUES(?,?,?, ?,0,?,0)
			ON CONFLICT(path) DO UPDATE SET kind=excluded.kind,state=?,due_ns=excluded.due_ns,generation=excluded.generation,attempts=0`, prefix, int(EntryDirectory), WorkDirectoryCheck, nowNS, id, WorkDirectoryCheck); err != nil {
			return fmt.Errorf("schedule directory post-child check: %w", err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE scans SET state=1,completed_ns=? WHERE id=? AND state=0`, completedNS, id)
		if err != nil {
			return fmt.Errorf("complete directory scan: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("directory scan completion raced or disappeared"), err)
		}
		return nil
	})
}

func markEncryptedDescendants(ctx context.Context, tx *sql.Tx, scanID, nowNS int64) error {
	scope := func(path string) string {
		return `EXISTS(SELECT 1 FROM scan_observations d WHERE d.scan_id=? AND d.kind=? AND d.encrypted=1 AND ` + path + `>=d.path||'/' AND ` + path + `<d.path||'0')`
	}
	if _, err := tx.ExecContext(ctx, `UPDATE entries SET encrypted=1 WHERE `+scope("entries.path"), scanID, int(EntryDirectory)); err != nil {
		return fmt.Errorf("retain encrypted descendant observations: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM absence_candidates WHERE `+scope("absence_candidates.path"), scanID, int(EntryDirectory)); err != nil {
		return fmt.Errorf("invalidate absence evidence below encrypted directories: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts)
		SELECT entries.path,entries.kind,?, ?,0,?,0 FROM entries WHERE `+scope("entries.path")+`
		ON CONFLICT(path) DO UPDATE SET kind=excluded.kind,state=excluded.state,due_ns=excluded.due_ns,generation=excluded.generation,attempts=0`, WorkExcluded, nowNS, scanID, scanID, int(EntryDirectory)); err != nil {
		return fmt.Errorf("persist encrypted descendant coverage: %w", err)
	}
	return nil
}

// HasWorkBelow checks for any unresolved descendant with an indexed range
// query; it does not load a subtree into memory.
func (r *Repository) HasWorkBelow(ctx context.Context, prefix string) (bool, error) {
	if err := validatePath(prefix); err != nil {
		return false, err
	}
	var exists int
	if prefix == "" {
		err := r.db.QueryRowContext(ctx, `SELECT 1 FROM work WHERE path<>'' LIMIT 1`).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return false, r.storage.drainErrors()
		}
		if err != nil {
			return false, errors.Join(fmt.Errorf("check unresolved descendant work: %w", err), r.storage.drainErrors())
		}
		return true, r.storage.drainErrors()
	}
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM work WHERE path>=? AND path<? LIMIT 1`, prefix+"/", prefix+"0").Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, r.storage.drainErrors()
	}
	if err != nil {
		return false, errors.Join(fmt.Errorf("check unresolved descendant work: %w", err), r.storage.drainErrors())
	}
	return true, r.storage.drainErrors()
}

// DeferWhileDescendants serializes the dirty-descendant check with the parent
// cooldown update. If descendants finish immediately afterward, ResolveWork
// wakes this parent's check in the same transaction.
func (r *Repository) DeferWhileDescendants(ctx context.Context, prefix string, workState int, dueNS int64) (bool, error) {
	if err := validatePath(prefix); err != nil {
		return false, err
	}
	if workState != WorkDirectoryCheck || dueNS < 0 {
		return false, errors.New("descendant deferral requires a valid directory-check state and deadline")
	}
	dirty := false
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		if prefix == "" {
			var exists int
			err = tx.QueryRowContext(ctx, `SELECT 1 FROM work WHERE path<>'' LIMIT 1`).Scan(&exists)
		} else {
			var exists int
			err = tx.QueryRowContext(ctx, `SELECT 1 FROM work WHERE path>=? AND path<? LIMIT 1`, prefix+"/", prefix+"0").Scan(&exists)
		}
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("check unresolved descendants before deferral: %w", err)
		}
		dirty = true
		result, err := tx.ExecContext(ctx, `UPDATE work SET due_ns=? WHERE path=? AND state=?`, dueNS, prefix, workState)
		if err != nil {
			return fmt.Errorf("defer parent coverage check: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("parent coverage work changed or disappeared"), err)
		}
		return nil
	})
	return dirty, err
}

// CompleteDirectoryCheck compares a fresh depth-zero observation with the
// self observation of baselineScanID. A changed directory is rescanned; a
// stable one is complete only when its descendants have already resolved.
func (r *Repository) CompleteDirectoryCheck(ctx context.Context, scanID, baselineScanID, completedNS, nowNS int64) (bool, error) {
	if scanID < 1 || baselineScanID < 1 || completedNS < 0 || nowNS < 0 {
		return false, errors.New("directory check identity or timestamp is invalid")
	}
	changed := false
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var prefix string
		var currentState int
		if err := tx.QueryRowContext(ctx, `SELECT prefix,state FROM scans WHERE id=?`, scanID).Scan(&prefix, &currentState); err != nil {
			return fmt.Errorf("read current directory check: %w", err)
		}
		var baselinePrefix string
		var baselineState int
		if err := tx.QueryRowContext(ctx, `SELECT prefix,state FROM scans WHERE id=?`, baselineScanID).Scan(&baselinePrefix, &baselineState); err != nil {
			return fmt.Errorf("read baseline directory scan: %w", err)
		}
		if currentState != 0 || baselineState != 1 || prefix != baselinePrefix {
			return errors.New("directory check requires matching provisional and completed scans")
		}
		var currentKind, baselineKind, currentKnown, baselineKnown, currentEncrypted, baselineEncrypted int
		var currentID, currentValidator, currentChecksum, baselineID, baselineValidator, baselineChecksum string
		var currentSize, currentModified, baselineSize, baselineModified int64
		query := `SELECT kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns FROM scan_observations WHERE scan_id=? AND path=?`
		if err := tx.QueryRowContext(ctx, query, scanID, prefix).Scan(&currentKind, &currentID, &currentValidator, &currentSize, &currentKnown, &currentChecksum, &currentEncrypted, &currentModified); err != nil {
			return fmt.Errorf("read current directory self observation: %w", err)
		}
		if err := tx.QueryRowContext(ctx, query, baselineScanID, prefix).Scan(&baselineKind, &baselineID, &baselineValidator, &baselineSize, &baselineKnown, &baselineChecksum, &baselineEncrypted, &baselineModified); err != nil {
			return fmt.Errorf("read baseline directory self observation: %w", err)
		}
		if currentKind != int(EntryDirectory) {
			return errors.New("directory check self observation is not a directory")
		}
		changed = currentKind != baselineKind || currentID != baselineID || currentValidator != baselineValidator || currentSize != baselineSize || currentKnown != baselineKnown || currentChecksum != baselineChecksum || currentEncrypted != baselineEncrypted || currentModified != baselineModified
		dirtyDescendants := false
		var descendant int
		var descendantErr error
		if prefix == "" {
			descendantErr = tx.QueryRowContext(ctx, `SELECT 1 FROM work WHERE path<>'' LIMIT 1`).Scan(&descendant)
		} else {
			descendantErr = tx.QueryRowContext(ctx, `SELECT 1 FROM work WHERE path>=? AND path<? LIMIT 1`, prefix+"/", prefix+"0").Scan(&descendant)
		}
		if descendantErr == nil {
			dirtyDescendants = true
		} else if !errors.Is(descendantErr, sql.ErrNoRows) {
			return fmt.Errorf("check descendant coverage before completing directory: %w", descendantErr)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO entries(path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,owned,digest)
			SELECT path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,0,X'' FROM scan_observations WHERE scan_id=? AND path=?
			ON CONFLICT(path) DO UPDATE SET kind=excluded.kind,remote_id=excluded.remote_id,validator=excluded.validator,remote_size=excluded.remote_size,remote_size_known=excluded.remote_size_known,remote_checksum=excluded.remote_checksum,encrypted=excluded.encrypted,modified_ns=excluded.modified_ns,observed_ns=excluded.observed_ns`, scanID, prefix); err != nil {
			return fmt.Errorf("commit directory check observation: %w", err)
		}
		if changed {
			result, err := tx.ExecContext(ctx, `UPDATE work SET kind=?,state=?,due_ns=?,generation=?,attempts=0 WHERE path=? AND state=?`, int(EntryDirectory), WorkDirectoryScan, nowNS, scanID, prefix, WorkDirectoryCheck)
			if err != nil {
				return fmt.Errorf("reschedule changed directory: %w", err)
			}
			if count, err := result.RowsAffected(); err != nil || count != 1 {
				return errors.Join(errors.New("changed directory has no pending post-child work"), err)
			}
		} else if dirtyDescendants {
			if _, err := tx.ExecContext(ctx, `UPDATE work SET due_ns=? WHERE path=? AND state=?`, addDurationSaturated(nowNS, time.Second), prefix, WorkDirectoryCheck); err != nil {
				return fmt.Errorf("retain dirty directory coverage check: %w", err)
			}
		} else {
			result, err := tx.ExecContext(ctx, `DELETE FROM work WHERE path=? AND state=?`, prefix, WorkDirectoryCheck)
			if err != nil {
				return fmt.Errorf("resolve stable directory work: %w", err)
			}
			if count, err := result.RowsAffected(); err != nil || count != 1 {
				return errors.Join(errors.New("stable directory has no pending post-child work"), err)
			}
			if err := wakeAncestorChecks(ctx, tx, prefix); err != nil {
				return err
			}
			if err := recordAbsenceEvidence(ctx, tx, baselineScanID, prefix); err != nil {
				return err
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE scans SET state=1,completed_ns=? WHERE id=? AND state=0`, completedNS, scanID)
		if err != nil {
			return fmt.Errorf("complete directory check scan: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("directory check completion raced or disappeared"), err)
		}
		return nil
	})
	return changed, err
}

const (
	normalAbsenceGrace = 24 * time.Hour
	bulkAbsenceGrace   = 72 * time.Hour
)

func recordAbsenceEvidence(ctx context.Context, tx *sql.Tx, scanID int64, prefix string) error {
	var scanState int
	var observedNS int64
	if err := tx.QueryRowContext(ctx, `SELECT state,completed_ns FROM scans WHERE id=?`, scanID).Scan(&scanState, &observedNS); err != nil {
		return fmt.Errorf("read complete absence observation: %w", err)
	}
	if scanState != 1 {
		return errors.New("absence evidence requires a complete listing")
	}
	var enabled int
	var policyGeneration int64
	if err := tx.QueryRowContext(ctx, `SELECT enabled,generation FROM absence_policy WHERE singleton=1`).Scan(&enabled, &policyGeneration); err != nil {
		return fmt.Errorf("read absence policy for completed listing: %w", err)
	}
	if enabled == 0 {
		return nil
	}
	var priorScanID int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM scans WHERE prefix=? AND state=1 AND id<? ORDER BY id DESC LIMIT 1`, prefix, scanID).Scan(&priorScanID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("find prior complete directory identity: %w", err)
	}
	if err == nil {
		var priorRemoteID, currentRemoteID string
		if err := tx.QueryRowContext(ctx, `SELECT remote_id FROM scan_observations WHERE scan_id=? AND path=?`, priorScanID, prefix).Scan(&priorRemoteID); err != nil {
			return fmt.Errorf("read prior directory identity: %w", err)
		}
		if err := tx.QueryRowContext(ctx, `SELECT remote_id FROM scan_observations WHERE scan_id=? AND path=?`, scanID, prefix).Scan(&currentRemoteID); err != nil {
			return fmt.Errorf("read current directory identity: %w", err)
		}
		if priorRemoteID != "" && currentRemoteID != priorRemoteID {
			if prefix == "" {
				if _, err := tx.ExecContext(ctx, `DELETE FROM absence_candidates`); err != nil {
					return fmt.Errorf("invalidate all candidates after remote-root identity change: %w", err)
				}
			} else if _, err := tx.ExecContext(ctx, `DELETE FROM absence_candidates WHERE path=? OR (path>=? AND path<?)`, prefix, prefix+"/", prefix+"0"); err != nil {
				return fmt.Errorf("invalidate candidates after directory identity change: %w", err)
			}
			return nil
		}
	}

	// Any returned entry invalidates evidence for itself. A returned directory
	// invalidates descendant candidates too; child listings must establish fresh
	// evidence if some of those children are still absent.
	if _, err := tx.ExecContext(ctx, `DELETE FROM absence_candidates WHERE path IN (SELECT path FROM scan_observations WHERE scan_id=?)`, scanID); err != nil {
		return fmt.Errorf("clear reappeared absence candidates: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM absence_candidates WHERE EXISTS (
		SELECT 1 FROM scan_observations o WHERE o.scan_id=? AND o.kind=? AND o.path<>?
		AND absence_candidates.path>=o.path||'/' AND absence_candidates.path<o.path||'0')`, scanID, int(EntryDirectory), prefix); err != nil {
		return fmt.Errorf("clear descendants of reappeared directories: %w", err)
	}

	scope := `e.path<>''`
	scopeArgs := []any{}
	directPath := `CASE WHEN instr(e.path,'/')=0 THEN e.path ELSE substr(e.path,1,instr(e.path,'/')-1) END`
	if prefix != "" {
		relative := `substr(e.path,length(?) + 2)`
		scope = `e.path>=? AND e.path<?`
		scopeArgs = []any{prefix + "/", prefix + "0"}
		directPath = `CASE WHEN instr(` + relative + `,'/')=0 THEN e.path ELSE ?||'/'||substr(` + relative + `,1,instr(` + relative + `,'/')-1) END`
	}
	insert := `INSERT INTO absence_candidates(path,scan_id,first_seen_ns,last_seen_ns,observations,policy_generation,bulk_hold,delete_after_ns)
		SELECT e.path,?,?,?,1,?,0,? FROM entries e
		WHERE e.owned=1 AND ` + scope + ` AND NOT EXISTS (
		SELECT 1 FROM scan_observations o WHERE o.scan_id=? AND o.path=` + directPath + `)
		ON CONFLICT(path) DO UPDATE SET
		scan_id=excluded.scan_id,
		first_seen_ns=CASE WHEN excluded.last_seen_ns<absence_candidates.last_seen_ns THEN excluded.last_seen_ns ELSE absence_candidates.first_seen_ns END,
		last_seen_ns=excluded.last_seen_ns,
		observations=CASE WHEN excluded.last_seen_ns<absence_candidates.last_seen_ns THEN 1 WHEN excluded.scan_id<>absence_candidates.scan_id THEN absence_candidates.observations+1 ELSE absence_candidates.observations END,
		policy_generation=excluded.policy_generation,
		bulk_hold=CASE WHEN excluded.last_seen_ns<absence_candidates.last_seen_ns THEN 0 ELSE absence_candidates.bulk_hold END,
		delete_after_ns=CASE WHEN excluded.last_seen_ns<absence_candidates.last_seen_ns THEN excluded.delete_after_ns ELSE absence_candidates.delete_after_ns END`
	args := []any{scanID, observedNS, observedNS, policyGeneration, addDurationSaturated(observedNS, normalAbsenceGrace)}
	args = append(args, scopeArgs...)
	args = append(args, scanID)
	if prefix != "" {
		args = append(args, prefix, prefix, prefix, prefix)
	}
	if _, err := tx.ExecContext(ctx, insert, args...); err != nil {
		return fmt.Errorf("persist candidates from complete listing: %w", err)
	}

	var candidateCount, ownedCount, observedChildren int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM absence_candidates`).Scan(&candidateCount); err != nil {
		return fmt.Errorf("count pending absence candidates: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM entries WHERE owned=1`).Scan(&ownedCount); err != nil {
		return fmt.Errorf("count owned entries for bulk-loss check: %w", err)
	}
	if prefix == "" {
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM scan_observations WHERE scan_id=? AND path<>''`, scanID).Scan(&observedChildren); err != nil {
			return fmt.Errorf("check empty-root loss evidence: %w", err)
		}
	}
	bulk := candidateCount > 100 || (ownedCount > 0 && candidateCount*10 > ownedCount) || (prefix == "" && ownedCount > 0 && observedChildren == 0)
	if bulk {
		if _, err := tx.ExecContext(ctx, `UPDATE absence_candidates SET delete_after_ns=CASE WHEN bulk_hold=0 THEN MAX(delete_after_ns,?) ELSE delete_after_ns END,bulk_hold=1`, addDurationSaturated(observedNS, bulkAbsenceGrace)); err != nil {
			return fmt.Errorf("extend bulk-loss absence holds: %w", err)
		}
	}
	return nil
}

func addDurationSaturated(timestamp int64, duration time.Duration) int64 {
	if timestamp > int64(^uint64(0)>>1)-int64(duration) {
		return int64(^uint64(0) >> 1)
	}
	return timestamp + int64(duration)
}

// InvalidateAbsenceScope discards evidence when a complete observation cannot
// be established for a scope, such as an access failure or an excluded subtree.
func (r *Repository) InvalidateAbsenceScope(ctx context.Context, prefix string) error {
	if err := validatePath(prefix); err != nil {
		return err
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		if prefix == "" {
			if _, err := tx.ExecContext(ctx, `DELETE FROM absence_candidates`); err != nil {
				return fmt.Errorf("invalidate absence evidence after root uncertainty: %w", err)
			}
			return nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM absence_candidates WHERE path=? OR (path>=? AND path<?)`, prefix, prefix+"/", prefix+"0"); err != nil {
			return fmt.Errorf("invalidate absence evidence under uncertain scope: %w", err)
		}
		return nil
	})
}

func (r *Repository) ResolveWork(ctx context.Context, path string, state int) error {
	if err := validatePath(path); err != nil {
		return err
	}
	if state < WorkDirectoryScan || state > WorkFullScan {
		return errors.New("work state is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `DELETE FROM work WHERE path=? AND state=?`, path, state)
		if err != nil {
			return fmt.Errorf("resolve reconciliation work: %w", err)
		}
		if _, err := result.RowsAffected(); err != nil {
			return fmt.Errorf("inspect resolved reconciliation work: %w", err)
		}
		// File publication may have removed this row in the same transaction that
		// committed its durable ownership proof. A missing row is already resolved.
		return wakeAncestorChecks(ctx, tx, path)
	})
}

// ExcludeWork retains the path as unresolved coverage without retrying an
// inaccessible or encrypted outcome. A later complete listing can replace the
// state with ordinary content/directory work when the exclusion clears.
func (r *Repository) ExcludeWork(ctx context.Context, path string, state int) error {
	if err := validatePath(path); err != nil {
		return err
	}
	if state < WorkDirectoryScan || state > WorkFullScan {
		return errors.New("work state is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE work SET state=?,due_ns=0 WHERE path=? AND state=?`, WorkExcluded, path, state)
		if err != nil {
			return fmt.Errorf("retain excluded reconciliation coverage: %w", err)
		}
		return nil
	})
}

func wakeAncestorChecks(ctx context.Context, tx *sql.Tx, path string) error {
	for {
		if slash := strings.LastIndexByte(path, '/'); slash >= 0 {
			path = path[:slash]
		} else if path != "" {
			path = ""
		} else {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE work SET due_ns=0 WHERE path=? AND state=?`, path, WorkDirectoryCheck); err != nil {
			return fmt.Errorf("wake ancestor directory coverage check: %w", err)
		}
	}
}

func (r *Repository) RetryWork(ctx context.Context, path string, state int, dueNS int64) error {
	if err := validatePath(path); err != nil {
		return err
	}
	if state < WorkDirectoryScan || state > WorkFullScan || dueNS < 0 {
		return errors.New("work retry state or deadline is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE work SET due_ns=?,attempts=attempts+1 WHERE path=? AND state=?`, dueNS, path, state)
		if err != nil {
			return fmt.Errorf("persist reconciliation cooldown: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("reconciliation work changed or disappeared during retry"), err)
		}
		return nil
	})
}

// DeferWork changes only a work item's due time. It is used when a parent is
// waiting for already-persisted descendants, which is not a failed attempt.
func (r *Repository) DeferWork(ctx context.Context, path string, state int, dueNS int64) error {
	if err := validatePath(path); err != nil {
		return err
	}
	if state < WorkDirectoryScan || state > WorkFullScan || dueNS < 0 {
		return errors.New("work deferral state or deadline is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE work SET due_ns=? WHERE path=? AND state=?`, dueNS, path, state)
		if err != nil {
			return fmt.Errorf("defer reconciliation work: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("reconciliation work changed or disappeared during deferral"), err)
		}
		return nil
	})
}

func (r *Repository) HasWork(ctx context.Context) (bool, error) {
	var exists int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM work LIMIT 1`).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, r.storage.drainErrors()
	}
	if err != nil {
		return false, errors.Join(fmt.Errorf("check unresolved work: %w", err), r.storage.drainErrors())
	}
	return true, r.storage.drainErrors()
}

func (r *Repository) GetWork(ctx context.Context, path string) (Work, bool, error) {
	if err := validatePath(path); err != nil {
		return Work{}, false, err
	}
	var work Work
	err := r.db.QueryRowContext(ctx, `SELECT path,kind,state,due_ns,priority,generation,attempts FROM work WHERE path=?`, path).Scan(
		&work.Path, &work.Kind, &work.State, &work.DueNS, &work.Priority, &work.Generation, &work.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return Work{}, false, r.storage.drainErrors()
	}
	if err != nil {
		return Work{}, false, errors.Join(fmt.Errorf("read indexed work item: %w", err), r.storage.drainErrors())
	}
	return work, true, r.storage.drainErrors()
}

// HasWorkState reports whether any work of the requested kind remains, including
// work whose retry deadline has not arrived. It is used to resume durable scans
// without treating cooled-down work as complete.
func (r *Repository) HasWorkState(ctx context.Context, workState int) (bool, error) {
	if workState < WorkDirectoryScan || workState > WorkFullScan {
		return false, errors.New("work state is invalid")
	}
	var exists int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM work WHERE state=? LIMIT 1`, workState).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, r.storage.drainErrors()
	}
	if err != nil {
		return false, errors.Join(fmt.Errorf("check indexed work state: %w", err), r.storage.drainErrors())
	}
	return true, r.storage.drainErrors()
}

func (r *Repository) ScanObservationsPage(ctx context.Context, scanID int64, after *string, limit int) ([]ScanObservation, error) {
	if scanID < 1 {
		return nil, errors.New("scan observation ID is invalid")
	}
	limit = boundedPageSize(limit)
	query := `SELECT scan_id,path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns FROM scan_observations WHERE scan_id=? ORDER BY path LIMIT ?`
	arguments := []any{scanID, limit}
	if after != nil {
		if err := validatePath(*after); err != nil {
			return nil, err
		}
		query = `SELECT scan_id,path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns FROM scan_observations WHERE scan_id=? AND path>? ORDER BY path LIMIT ?`
		arguments = []any{scanID, *after, limit}
	}
	rows, err := r.db.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("query provisional scan observations: %w", err), r.storage.drainErrors())
	}
	observations := make([]ScanObservation, 0, limit)
	for rows.Next() {
		var observation ScanObservation
		var known int
		var encrypted int
		if err := rows.Scan(&observation.ScanID, &observation.Entry.Path, &observation.Entry.Kind, &observation.Entry.RemoteID, &observation.Entry.Validator, &observation.Entry.RemoteSize, &known, &observation.Entry.RemoteChecksum, &encrypted, &observation.Entry.ModifiedUnixNano, &observation.Entry.ObservedUnixNano); err != nil {
			return nil, errors.Join(fmt.Errorf("scan provisional observation page: %w", err), rows.Close(), r.storage.drainErrors())
		}
		observation.Entry.RemoteSizeKnown = known != 0
		observation.Entry.Encrypted = encrypted != 0
		observations = append(observations, observation)
	}
	return observations, errors.Join(rows.Err(), rows.Close(), r.storage.drainErrors())
}

func (r *Repository) GetScan(ctx context.Context, id int64) (Scan, bool, error) {
	if id < 1 {
		return Scan{}, false, errors.New("scan ID is invalid")
	}
	var scan Scan
	var state int
	var completedNS int64
	err := r.db.QueryRowContext(ctx, `SELECT id,prefix,generation,state,cursor,started_ns,completed_ns FROM scans WHERE id=?`, id).Scan(
		&scan.ID, &scan.Prefix, &scan.Generation, &state, &scan.Cursor, &scan.StartedNS, &completedNS)
	if errors.Is(err, sql.ErrNoRows) {
		return Scan{}, false, r.storage.drainErrors()
	}
	if err != nil {
		return Scan{}, false, errors.Join(fmt.Errorf("read scan generation: %w", err), r.storage.drainErrors())
	}
	scan.Completed = state == 1
	return scan, true, r.storage.drainErrors()
}

func (r *Repository) PutWork(ctx context.Context, work Work) error {
	return r.PutWorks(ctx, []Work{work})
}

// PutWorks stores a bounded batch of indexed work in one transaction.
func (r *Repository) PutWorks(ctx context.Context, workItems []Work) error {
	if len(workItems) == 0 || len(workItems) > maxPageSize {
		return fmt.Errorf("work batch must contain between 1 and %d records", maxPageSize)
	}
	for _, work := range workItems {
		if err := validatePath(work.Path); err != nil {
			return err
		}
		if work.State < 0 || work.DueNS < 0 || work.Generation < 0 || work.Attempts < 0 {
			return errors.New("work scheduling fields are invalid")
		}
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		for _, work := range workItems {
			_, err := tx.ExecContext(ctx, `INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts) VALUES(?,?,?,?,?,?,?) ON CONFLICT(path) DO UPDATE SET kind=excluded.kind,state=excluded.state,due_ns=excluded.due_ns,priority=excluded.priority,generation=excluded.generation,attempts=excluded.attempts`, work.Path, work.Kind, work.State, work.DueNS, work.Priority, work.Generation, work.Attempts)
			if err != nil {
				return fmt.Errorf("store indexed work: %w", err)
			}
		}
		return nil
	})
}

// DueWork returns a bounded index page ordered by due time then path. Cursor
// values make continuation independent of tree-sized in-memory state.
type WorkCursor struct {
	DueNS int64
	Path  string
	Valid bool
}

func (r *Repository) DueWork(ctx context.Context, state int, nowNS int64, after WorkCursor, limit int) ([]Work, error) {
	if state < 0 || nowNS < 0 || (after.Valid && (after.DueNS < 0 || len(after.Path) > 4096)) {
		return nil, errors.New("due-work cursor is invalid")
	}
	limit = boundedPageSize(limit)
	query := `SELECT path,kind,state,due_ns,priority,generation,attempts FROM work WHERE state=? AND due_ns<=? ORDER BY due_ns,path LIMIT ?`
	arguments := []any{state, nowNS, limit}
	if after.Valid {
		query = `SELECT path,kind,state,due_ns,priority,generation,attempts FROM work WHERE state=? AND due_ns<=? AND (due_ns>? OR (due_ns=? AND path>?)) ORDER BY due_ns,path LIMIT ?`
		arguments = []any{state, nowNS, after.DueNS, after.DueNS, after.Path, limit}
	}
	rows, err := r.db.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("query due work: %w", err), r.storage.drainErrors())
	}
	workItems := make([]Work, 0, limit)
	for rows.Next() {
		var work Work
		if err := rows.Scan(&work.Path, &work.Kind, &work.State, &work.DueNS, &work.Priority, &work.Generation, &work.Attempts); err != nil {
			return nil, errors.Join(fmt.Errorf("scan due work: %w", err), rows.Close(), r.storage.drainErrors())
		}
		workItems = append(workItems, work)
	}
	return workItems, errors.Join(rows.Err(), rows.Close(), r.storage.drainErrors())
}

func (r *Repository) PutAbsenceCandidate(ctx context.Context, candidate AbsenceCandidate) error {
	if err := validatePath(candidate.Path); err != nil {
		return err
	}
	if candidate.ScanID < 1 || candidate.FirstSeenNS < 0 || candidate.LastSeenNS < candidate.FirstSeenNS || candidate.Observations < 1 || candidate.PolicyGeneration < 0 {
		return errors.New("absence candidate fields are invalid")
	}
	if candidate.DeleteAfterNS == 0 {
		candidate.DeleteAfterNS = addDurationSaturated(candidate.FirstSeenNS, normalAbsenceGrace)
	}
	if candidate.DeleteAfterNS < candidate.FirstSeenNS {
		return errors.New("absence candidate deadline is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO absence_candidates(path,scan_id,first_seen_ns,last_seen_ns,observations,policy_generation,bulk_hold,delete_after_ns) SELECT ?,?,?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM scans WHERE id=? AND state=1) ON CONFLICT(path) DO UPDATE SET scan_id=excluded.scan_id,first_seen_ns=excluded.first_seen_ns,last_seen_ns=excluded.last_seen_ns,observations=excluded.observations,policy_generation=excluded.policy_generation,bulk_hold=excluded.bulk_hold,delete_after_ns=excluded.delete_after_ns`, candidate.Path, candidate.ScanID, candidate.FirstSeenNS, candidate.LastSeenNS, candidate.Observations, candidate.PolicyGeneration, boolToInt(candidate.BulkHold), candidate.DeleteAfterNS, candidate.ScanID)
		if err != nil {
			return fmt.Errorf("store absence candidate: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("absence candidate requires a completed scan"), err)
		}
		return nil
	})
}

func (r *Repository) GetAbsenceCandidate(ctx context.Context, path string) (AbsenceCandidate, bool, error) {
	if err := validatePath(path); err != nil {
		return AbsenceCandidate{}, false, err
	}
	var candidate AbsenceCandidate
	var bulk int
	err := r.db.QueryRowContext(ctx, `SELECT path,scan_id,first_seen_ns,last_seen_ns,observations,policy_generation,bulk_hold,delete_after_ns FROM absence_candidates WHERE path=?`, path).Scan(
		&candidate.Path, &candidate.ScanID, &candidate.FirstSeenNS, &candidate.LastSeenNS, &candidate.Observations, &candidate.PolicyGeneration, &bulk, &candidate.DeleteAfterNS)
	if errors.Is(err, sql.ErrNoRows) {
		return AbsenceCandidate{}, false, r.storage.drainErrors()
	}
	if err != nil {
		return AbsenceCandidate{}, false, errors.Join(fmt.Errorf("read absence candidate: %w", err), r.storage.drainErrors())
	}
	candidate.BulkHold = bulk != 0
	return candidate, true, r.storage.drainErrors()
}

// AbsenceCandidatesPage iterates persisted candidates in reverse path order so
// descendants are considered before their parent directories. The exclusive
// cursor keeps deletion walks bounded across arbitrarily wide trees.
func (r *Repository) AbsenceCandidatesPage(ctx context.Context, before *string, limit int) ([]AbsenceCandidate, error) {
	limit = boundedPageSize(limit)
	query := `SELECT path,scan_id,first_seen_ns,last_seen_ns,observations,policy_generation,bulk_hold,delete_after_ns FROM absence_candidates ORDER BY path DESC LIMIT ?`
	arguments := []any{limit}
	if before != nil {
		if err := validatePath(*before); err != nil {
			return nil, err
		}
		query = `SELECT path,scan_id,first_seen_ns,last_seen_ns,observations,policy_generation,bulk_hold,delete_after_ns FROM absence_candidates WHERE path<? ORDER BY path DESC LIMIT ?`
		arguments = []any{*before, limit}
	}
	rows, err := r.db.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("query absence candidate page: %w", err), r.storage.drainErrors())
	}
	candidates := make([]AbsenceCandidate, 0, limit)
	for rows.Next() {
		var candidate AbsenceCandidate
		var bulk int
		if err := rows.Scan(&candidate.Path, &candidate.ScanID, &candidate.FirstSeenNS, &candidate.LastSeenNS, &candidate.Observations, &candidate.PolicyGeneration, &bulk, &candidate.DeleteAfterNS); err != nil {
			return nil, errors.Join(fmt.Errorf("read absence candidate page: %w", err), rows.Close(), r.storage.drainErrors())
		}
		candidate.BulkHold = bulk != 0
		candidates = append(candidates, candidate)
	}
	return candidates, errors.Join(rows.Err(), rows.Close(), r.storage.drainErrors())
}

func (r *Repository) AbsenceCounts(ctx context.Context) (candidates, owned int64, err error) {
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM absence_candidates`).Scan(&candidates); err != nil {
		return 0, 0, errors.Join(fmt.Errorf("count absence candidates: %w", err), r.storage.drainErrors())
	}
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM entries WHERE owned=1`).Scan(&owned); err != nil {
		return 0, 0, errors.Join(fmt.Errorf("count owned entries: %w", err), r.storage.drainErrors())
	}
	return candidates, owned, r.storage.drainErrors()
}

func (r *Repository) ExcludedWorkCount(ctx context.Context) (int64, error) {
	var count int64
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM work WHERE state=?`, WorkExcluded).Scan(&count); err != nil {
		return 0, errors.Join(fmt.Errorf("count excluded reconciliation work: %w", err), r.storage.drainErrors())
	}
	return count, r.storage.drainErrors()
}

func (r *Repository) PutCheckpoint(ctx context.Context, checkpoint Checkpoint) error {
	if err := validateCheckpoint(checkpoint); err != nil {
		return err
	}
	nowNS := time.Now().UnixNano()
	return r.withTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO checkpoints(path,source_identity,validator,byte_offset,digest,artifact_ref,last_progress_ns) VALUES(?,?,?,?,?,?,?) ON CONFLICT(path) DO UPDATE SET source_identity=excluded.source_identity,validator=excluded.validator,byte_offset=excluded.byte_offset,digest=excluded.digest,artifact_ref=excluded.artifact_ref,last_progress_ns=MAX(checkpoints.last_progress_ns,excluded.last_progress_ns)`, checkpoint.Path, checkpoint.SourceIdentity, checkpoint.Validator, checkpoint.Offset, nonNilBytes(checkpoint.Digest), checkpoint.ArtifactRef, nowNS)
		if err != nil {
			return fmt.Errorf("store checkpoint reference: %w", err)
		}
		return nil
	})
}

// CreateCheckpoint adds an artifact ownership reference without replacing an
// existing path's checkpoint. The staging artifact must be created only after
// this transaction is durable.
func (r *Repository) CreateCheckpoint(ctx context.Context, checkpoint Checkpoint) error {
	if err := validateCheckpoint(checkpoint); err != nil {
		return err
	}
	nowNS := time.Now().UnixNano()
	return r.withTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO checkpoints(path,source_identity,validator,byte_offset,digest,artifact_ref,last_progress_ns) VALUES(?,?,?,?,?,?,?)`,
			checkpoint.Path, checkpoint.SourceIdentity, checkpoint.Validator, checkpoint.Offset, nonNilBytes(checkpoint.Digest), checkpoint.ArtifactRef, nowNS)
		if err != nil {
			return fmt.Errorf("create checkpoint ownership reference: %w", err)
		}
		return nil
	})
}

// UpdateCheckpoint changes checkpoint evidence only while the path still owns
// the same artifact reference.
func (r *Repository) UpdateCheckpoint(ctx context.Context, checkpoint Checkpoint) error {
	if err := validateCheckpoint(checkpoint); err != nil {
		return err
	}
	nowNS := time.Now().UnixNano()
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE checkpoints SET source_identity=?,validator=?,byte_offset=?,digest=?,last_progress_ns=MAX(last_progress_ns,?) WHERE path=? AND artifact_ref=?`,
			checkpoint.SourceIdentity, checkpoint.Validator, checkpoint.Offset, nonNilBytes(checkpoint.Digest), nowNS, checkpoint.Path, checkpoint.ArtifactRef)
		if err != nil {
			return fmt.Errorf("update checkpoint evidence: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("checkpoint no longer owns the requested artifact"), err)
		}
		return nil
	})
}

func validateCheckpoint(checkpoint Checkpoint) error {
	if err := validatePath(checkpoint.Path); err != nil {
		return err
	}
	if checkpoint.SourceIdentity == "" || len(checkpoint.SourceIdentity) > 4096 || len(checkpoint.Validator) > 4096 || checkpoint.Offset < 0 || checkpoint.ProgressUnixNS < 0 || (len(checkpoint.Digest) != 0 && len(checkpoint.Digest) != 32) || checkpoint.ArtifactRef == "" || len(checkpoint.ArtifactRef) > 4096 {
		return errors.New("checkpoint identity, offset, digest, or artifact reference is invalid")
	}
	return nil
}

// DeleteCheckpoint removes a reference only if it still owns artifactRef.
// This compare-and-delete prevents stale cleanup from dropping a newer owner.
func (r *Repository) DeleteCheckpoint(ctx context.Context, path, artifactRef string) error {
	if err := validatePath(path); err != nil {
		return err
	}
	if artifactRef == "" || len(artifactRef) > 4096 {
		return errors.New("checkpoint artifact reference is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE path=? AND artifact_ref=?`, path, artifactRef)
		if err != nil {
			return fmt.Errorf("delete checkpoint ownership reference: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("checkpoint no longer owns the requested artifact"), err)
		}
		return nil
	})
}

func (r *Repository) GetCheckpoint(ctx context.Context, path string) (Checkpoint, bool, error) {
	if err := validatePath(path); err != nil {
		return Checkpoint{}, false, err
	}
	var checkpoint Checkpoint
	err := r.db.QueryRowContext(ctx, `SELECT path,source_identity,validator,byte_offset,digest,artifact_ref,last_progress_ns FROM checkpoints WHERE path=?`, path).Scan(
		&checkpoint.Path, &checkpoint.SourceIdentity, &checkpoint.Validator, &checkpoint.Offset, &checkpoint.Digest, &checkpoint.ArtifactRef, &checkpoint.ProgressUnixNS)
	if errors.Is(err, sql.ErrNoRows) {
		return Checkpoint{}, false, r.storage.drainErrors()
	}
	if err != nil {
		return Checkpoint{}, false, errors.Join(fmt.Errorf("read checkpoint reference: %w", err), r.storage.drainErrors())
	}
	return checkpoint, true, r.storage.drainErrors()
}

// HasCheckpointArtifact reports whether a staging inode is still durably owned
// by any transfer checkpoint. It is used to revalidate ownership immediately
// before orphan reclamation.
func (r *Repository) HasCheckpointArtifact(ctx context.Context, artifactRef string) (bool, error) {
	if artifactRef == "" || len(artifactRef) > 4096 {
		return false, errors.New("checkpoint artifact reference is invalid")
	}
	var exists int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM checkpoints WHERE artifact_ref=? LIMIT 1`, artifactRef).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, r.storage.drainErrors()
	}
	if err != nil {
		return false, errors.Join(fmt.Errorf("check durable staging artifact ownership: %w", err), r.storage.drainErrors())
	}
	return true, r.storage.drainErrors()
}

// CheckpointsPage returns bounded checkpoint/artifact ownership references in
// path order. The exclusive cursor supports restartable orphan inspection.
func (r *Repository) CheckpointsPage(ctx context.Context, after *string, limit int) ([]Checkpoint, error) {
	limit = boundedPageSize(limit)
	query := `SELECT path,source_identity,validator,byte_offset,digest,artifact_ref,last_progress_ns FROM checkpoints ORDER BY path LIMIT ?`
	arguments := []any{limit}
	if after != nil {
		if err := validatePath(*after); err != nil {
			return nil, err
		}
		query = `SELECT path,source_identity,validator,byte_offset,digest,artifact_ref,last_progress_ns FROM checkpoints WHERE path>? ORDER BY path LIMIT ?`
		arguments = []any{*after, limit}
	}
	rows, err := r.db.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("query checkpoint page: %w", err), r.storage.drainErrors())
	}
	checkpoints := make([]Checkpoint, 0, limit)
	for rows.Next() {
		var checkpoint Checkpoint
		if err := rows.Scan(&checkpoint.Path, &checkpoint.SourceIdentity, &checkpoint.Validator, &checkpoint.Offset, &checkpoint.Digest, &checkpoint.ArtifactRef, &checkpoint.ProgressUnixNS); err != nil {
			return nil, errors.Join(fmt.Errorf("scan checkpoint page: %w", err), rows.Close(), r.storage.drainErrors())
		}
		checkpoints = append(checkpoints, checkpoint)
	}
	return checkpoints, errors.Join(rows.Err(), rows.Close(), r.storage.drainErrors())
}

// ReclaimableCheckpointsPage returns a bounded, path-ordered page whose durable
// progress timestamp is no newer than cutoffNS. The returned cursor can be
// persisted only after each corresponding reclamation decision is durable.
func (r *Repository) ReclaimableCheckpointsPage(ctx context.Context, cutoffNS int64, cursor CheckpointReclaimCursor, limit int) ([]Checkpoint, CheckpointReclaimCursor, bool, error) {
	if cutoffNS < 0 || cursor.Valid && validatePath(cursor.AfterPath) != nil || !cursor.Valid && cursor.AfterPath != "" {
		return nil, CheckpointReclaimCursor{}, false, errors.New("checkpoint reclamation cutoff or cursor is invalid")
	}
	if limit < 1 || limit > maxPageSize {
		return nil, CheckpointReclaimCursor{}, false, fmt.Errorf("checkpoint reclamation page must contain between 1 and %d records", maxPageSize)
	}
	query := `SELECT path,source_identity,validator,byte_offset,digest,artifact_ref,last_progress_ns FROM checkpoints WHERE last_progress_ns<=? ORDER BY path LIMIT ?`
	arguments := []any{cutoffNS, limit + 1}
	if cursor.Valid {
		query = `SELECT path,source_identity,validator,byte_offset,digest,artifact_ref,last_progress_ns FROM checkpoints WHERE last_progress_ns<=? AND path>? ORDER BY path LIMIT ?`
		arguments = []any{cutoffNS, cursor.AfterPath, limit + 1}
	}
	rows, err := r.db.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, CheckpointReclaimCursor{}, false, errors.Join(fmt.Errorf("query abandoned checkpoint page: %w", err), r.storage.drainErrors())
	}
	checkpoints := make([]Checkpoint, 0, limit+1)
	for rows.Next() {
		var checkpoint Checkpoint
		if err := rows.Scan(&checkpoint.Path, &checkpoint.SourceIdentity, &checkpoint.Validator, &checkpoint.Offset, &checkpoint.Digest, &checkpoint.ArtifactRef, &checkpoint.ProgressUnixNS); err != nil {
			return nil, CheckpointReclaimCursor{}, false, errors.Join(fmt.Errorf("scan abandoned checkpoint page: %w", err), rows.Close(), r.storage.drainErrors())
		}
		checkpoints = append(checkpoints, checkpoint)
	}
	if err := errors.Join(rows.Err(), rows.Close(), r.storage.drainErrors()); err != nil {
		return nil, CheckpointReclaimCursor{}, false, err
	}
	done := len(checkpoints) <= limit
	if !done {
		checkpoints = checkpoints[:limit]
	}
	next := CheckpointReclaimCursor{}
	if !done && len(checkpoints) > 0 {
		next = CheckpointReclaimCursor{AfterPath: checkpoints[len(checkpoints)-1].Path, Valid: true}
	}
	return checkpoints, next, done, nil
}

// DeleteAbandonedCheckpoint removes only the exact owner record observed by a
// maintenance page, and only if its durable progress has not changed since the
// page was read.
func (r *Repository) DeleteAbandonedCheckpoint(ctx context.Context, checkpoint Checkpoint, cutoffNS int64) (bool, error) {
	if err := validateCheckpoint(checkpoint); err != nil {
		return false, err
	}
	if cutoffNS < 0 || checkpoint.ProgressUnixNS > cutoffNS {
		return false, errors.New("abandoned checkpoint cutoff is invalid")
	}
	var deleted bool
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE path=? AND artifact_ref=? AND last_progress_ns=? AND last_progress_ns<=?`,
			checkpoint.Path, checkpoint.ArtifactRef, checkpoint.ProgressUnixNS, cutoffNS)
		if err != nil {
			return fmt.Errorf("remove abandoned checkpoint ownership: %w", err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("verify abandoned checkpoint removal: %w", err)
		}
		deleted = count == 1
		return nil
	})
	return deleted, err
}

func (r *Repository) PutIntent(ctx context.Context, intent Intent) error {
	return r.CreateIntent(ctx, intent)
}

// CreateIntent durably inserts a new intent without replacing an existing
// operation. The publisher calls it only after staged bytes and their namespace
// have crossed their sync barriers.
func (r *Repository) CreateIntent(ctx context.Context, intent Intent) error {
	if err := validateIntent(intent); err != nil {
		return err
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO intents(id,version,kind,path,state,old_identity,old_digest,new_identity,new_digest,created_ns) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			intent.ID, intent.Version, intent.Kind, intent.Path, intent.State, intent.OldIdentity, nonNilBytes(intent.OldDigest), intent.NewIdentity, nonNilBytes(intent.NewDigest), intent.CreatedUnixNS)
		if err != nil {
			return fmt.Errorf("create durable publication intent: %w", err)
		}
		return nil
	})
}

// CreateDeletionIntent commits the intent only while the exact durable absence
// candidate that authorized it still exists. The intent embeds that evidence so
// replay does not depend on a later candidate-table update.
func (r *Repository) CreateDeletionIntent(ctx context.Context, intent Intent, candidate AbsenceCandidate) error {
	if err := validateIntent(intent); err != nil {
		return err
	}
	if intent.Path != candidate.Path || candidate.ScanID < 1 || candidate.FirstSeenNS < 0 || candidate.LastSeenNS < candidate.FirstSeenNS || candidate.Observations < 2 || candidate.PolicyGeneration < 0 {
		return errors.New("deletion intent requires matching repeated-absence evidence")
	}
	if candidate.DeleteAfterNS == 0 {
		candidate.DeleteAfterNS = addDurationSaturated(candidate.FirstSeenNS, normalAbsenceGrace)
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO intents(id,version,kind,path,state,old_identity,old_digest,new_identity,new_digest,created_ns) SELECT ?,?,?,?,?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM absence_candidates WHERE path=? AND scan_id=? AND first_seen_ns=? AND last_seen_ns=? AND observations=? AND policy_generation=? AND bulk_hold=? AND delete_after_ns=?)`,
			intent.ID, intent.Version, intent.Kind, intent.Path, intent.State, intent.OldIdentity, nonNilBytes(intent.OldDigest), intent.NewIdentity, nonNilBytes(intent.NewDigest), intent.CreatedUnixNS,
			candidate.Path, candidate.ScanID, candidate.FirstSeenNS, candidate.LastSeenNS, candidate.Observations, candidate.PolicyGeneration, boolToInt(candidate.BulkHold), candidate.DeleteAfterNS)
		if err != nil {
			return fmt.Errorf("create durable deletion intent: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("absence candidate changed before deletion intent commit"), err)
		}
		return nil
	})
}

func validateIntent(intent Intent) error {
	if intent.ID == "" || len(intent.ID) > 128 || intent.Version < 1 || intent.Kind < 1 || intent.State < 0 || intent.CreatedUnixNS < 0 {
		return errors.New("intent identity, version, state, or timestamp is invalid")
	}
	if err := validatePath(intent.Path); err != nil {
		return err
	}
	if (len(intent.OldDigest) != 0 && len(intent.OldDigest) != 32) || (len(intent.NewDigest) != 0 && len(intent.NewDigest) != 32) || len(intent.OldIdentity) > 4096 || len(intent.NewIdentity) > 4096 {
		return errors.New("intent identity or digest exceeds the supported representation")
	}
	return nil
}

// AdvanceIntent compare-and-sets a durable protocol state. It never changes the
// immutable operation identity or expected object digests.
func (r *Repository) AdvanceIntent(ctx context.Context, intent Intent, from, to int) error {
	if from < 1 || to <= from {
		return errors.New("publication intent state transition is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE intents SET state=? WHERE id=? AND path=? AND version=? AND state=?`, to, intent.ID, intent.Path, intent.Version, from)
		if err != nil {
			return fmt.Errorf("advance publication intent: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("publication intent state changed or disappeared"), err)
		}
		return nil
	})
}

// CompleteIntent transactionally updates or removes the owned entry, resolves
// its work record and records that namespace publication is durable. Retirement
// reclamation and intent removal happen only after this transaction.
func (r *Repository) CompleteIntent(ctx context.Context, intent Intent, entry *Entry, checkpointRef string) error {
	if entry != nil {
		if entry.Path != intent.Path {
			return errors.New("completed entry path differs from publication intent")
		}
		if err := validateEntry(*entry); err != nil {
			return err
		}
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		if entry == nil {
			if _, err := tx.ExecContext(ctx, `DELETE FROM entries WHERE path=?`, intent.Path); err != nil {
				return fmt.Errorf("remove deleted mirror entry: %w", err)
			}
		} else {
			owned := 0
			if entry.Owned {
				owned = 1
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO entries(path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,owned,digest) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(path) DO UPDATE SET remote_size=excluded.remote_size,remote_size_known=excluded.remote_size_known,remote_checksum=excluded.remote_checksum,encrypted=excluded.encrypted,modified_ns=excluded.modified_ns,owned=excluded.owned,digest=excluded.digest`,
				entry.Path, entry.Kind, entry.RemoteID, entry.Validator, entry.RemoteSize, remoteSizeKnownInt(*entry), entry.RemoteChecksum, boolToInt(entry.Encrypted), entry.ModifiedUnixNano, entry.ObservedUnixNano, owned, nonNilBytes(entry.Digest)); err != nil {
				return fmt.Errorf("commit published mirror entry: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM work WHERE path=?`, intent.Path); err != nil {
			return fmt.Errorf("resolve published mirror work: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM absence_candidates WHERE path=?`, intent.Path); err != nil {
			return fmt.Errorf("resolve published absence candidate: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM audit_repairs WHERE path=?`, intent.Path); err != nil {
			return fmt.Errorf("resolve independent audit repair evidence: %w", err)
		}
		if checkpointRef != "" {
			result, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE path=? AND artifact_ref=?`, intent.Path, checkpointRef)
			if err != nil {
				return fmt.Errorf("clear published staging ownership: %w", err)
			}
			if count, err := result.RowsAffected(); err != nil || count != 1 {
				return errors.Join(errors.New("published checkpoint ownership changed or disappeared"), err)
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE intents SET state=3 WHERE id=? AND path=? AND version=? AND state IN (1,2,3)`, intent.ID, intent.Path, intent.Version)
		if err != nil {
			return fmt.Errorf("record durable publication completion: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("publication intent is missing or invalid at completion"), err)
		}
		return nil
	})
}

// DeleteIntent removes a published intent only after its retired object has
// been reclaimed and that containing namespace has been synced.
func (r *Repository) DeleteIntent(ctx context.Context, id string) error {
	if id == "" || len(id) > 128 {
		return errors.New("publication intent ID is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `DELETE FROM intents WHERE id=? AND state=3`, id)
		if err != nil {
			return fmt.Errorf("remove completed publication intent: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("publication intent is not durably complete"), err)
		}
		return nil
	})
}

type IntentCursor struct {
	CreatedUnixNS int64
	ID            string
	Valid         bool
}

func (r *Repository) IntentsPage(ctx context.Context, state int, after IntentCursor, limit int) ([]Intent, error) {
	if state < 0 || (after.Valid && (after.CreatedUnixNS < 0 || len(after.ID) > 128)) {
		return nil, errors.New("intent cursor is invalid")
	}
	limit = boundedPageSize(limit)
	query := `SELECT id,version,kind,path,state,old_identity,old_digest,new_identity,new_digest,created_ns FROM intents WHERE state=? ORDER BY created_ns,id LIMIT ?`
	arguments := []any{state, limit}
	if after.Valid {
		query = `SELECT id,version,kind,path,state,old_identity,old_digest,new_identity,new_digest,created_ns FROM intents WHERE state=? AND (created_ns>? OR (created_ns=? AND id>?)) ORDER BY created_ns,id LIMIT ?`
		arguments = []any{state, after.CreatedUnixNS, after.CreatedUnixNS, after.ID, limit}
	}
	rows, err := r.db.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("query publication intent page: %w", err), r.storage.drainErrors())
	}
	intents := make([]Intent, 0, limit)
	for rows.Next() {
		var intent Intent
		if err := rows.Scan(&intent.ID, &intent.Version, &intent.Kind, &intent.Path, &intent.State, &intent.OldIdentity, &intent.OldDigest, &intent.NewIdentity, &intent.NewDigest, &intent.CreatedUnixNS); err != nil {
			return nil, errors.Join(fmt.Errorf("scan publication intent page: %w", err), rows.Close(), r.storage.drainErrors())
		}
		intents = append(intents, intent)
	}
	return intents, errors.Join(rows.Err(), rows.Close(), r.storage.drainErrors())
}

// Close closes SQLite and its VFS registration and returns database, file,
// SQLite close, and guarded-file close errors. It does not close the volume
// guard, which remains owned by the caller.
func (r *Repository) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	r.mu.Unlock()
	return errors.Join(r.db.Close(), r.storage.drainErrors(), r.fs.Close(), r.storage.drainErrors())
}
