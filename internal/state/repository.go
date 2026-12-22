package state

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"

	"ncsync/internal/volume"
)

const (
	repositorySchemaVersion = 10
	legacySchemaVersion     = 9
	repositoryApplicationID = 0x4e435359 // "NCSY"
	defaultCacheKiB         = 4096
	maxPageSize             = 256
	maxSupersededScans      = 4096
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
	MirrorID         string
	SourceURL        string
	Account          string
	RemoteRoot       string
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
	mu          sync.Mutex
	scanMu      sync.Mutex
	activeScans map[int64]int64
	db          *sql.DB
	fs          *registeredVFS
	storage     *indexVFS
	identity    Identity
	closed      bool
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
	syncDirectory(string) error
	revalidate() error
}

type guardedStorage struct{ guard *volume.Guard }

func (s guardedStorage) openFile(name string, flags int, mode fs.FileMode) (storageFile, error) {
	return s.guard.OpenFile(name, flags, mode)
}

func (s guardedStorage) remove(name string) error { return s.guard.Remove(name) }

func (s guardedStorage) syncDirectory(name string) error { return s.guard.SyncDirectory(name) }

func (s guardedStorage) revalidate() error { return s.guard.Revalidate() }

// OpenRepository opens the repository only after the caller has obtained and
// retained the verified storage guard. Identity is read back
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
	storage := guardedStorage{guard: guard}
	if err := checkExistingIndex(storage); err != nil {
		return nil, err
	}
	return openRepository(storage, identity, options, false)
}

// OpenInspectionRepository opens an existing index without journal recovery,
// initialization, or writable SQLite handles. The caller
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
	if err := rejectInspectionRecoveryArtifacts(storage); err != nil {
		return nil, err
	}
	if err := checkExistingIndex(storage); err != nil {
		return nil, err
	}
	identity := identityFromEnrolledMirror(descriptor, policyGeneration)
	return openRepository(storage, identity, options, true)
}

func rejectInspectionRecoveryArtifacts(storage storageAccess) error {
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		path := "control/index.sqlite" + suffix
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
// enrollment. It refuses any pre-existing control artifacts;
// later missing/corrupt indexes require operator intervention.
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
	directory, err := guard.OpenPrivateDirectory("control")
	if err != nil {
		return nil, fmt.Errorf("inspect control directory before first-index initialization: %w", err)
	}
	entries, readErr := directory.ReadDir(2)
	if errors.Is(readErr, io.EOF) {
		readErr = nil
	}
	if err := errors.Join(readErr, directory.Close()); err != nil {
		return nil, fmt.Errorf("inspect control directory before first-index initialization: %w", err)
	}
	if len(entries) != 1 || entries[0].Name() != "mirror.json" {
		return nil, errors.New("control directory contains unexpected artifacts; refusing first-index initialization")
	}
	if err := storage.revalidate(); err != nil {
		return nil, err
	}
	return openRepository(storage, identity, options, false)
}

// identityFromEnrolledMirror copies the binding from the guard-verified
// descriptor. Policy generation is supplied by the policy owner.
func identityFromEnrolledMirror(descriptor volume.MirrorDescriptor, policyGeneration int64) Identity {
	return Identity{
		MirrorID: descriptor.MirrorID, SourceURL: descriptor.SourceURL, Account: descriptor.Account,
		RemoteRoot: descriptor.RemoteRoot, PolicyVersion: int64(descriptor.PolicyVersion),
		PolicyGeneration: policyGeneration,
	}
}

func checkExistingIndex(storage storageAccess) error {
	file, err := storage.openFile("control/index.sqlite", os.O_RDONLY, 0)
	if err != nil {
		return fmt.Errorf("open existing state index; refusing to initialize a replacement: %w", err)
	}
	info, statErr := file.Stat()
	closeErr := file.Close()
	if err := errors.Join(statErr, closeErr); err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() == 0 {
		return errors.New("state index is not a non-empty private regular file; preserve it for investigation")
	}
	return nil
}

func openRepository(storage storageAccess, identity Identity, options Options, readOnly bool) (*Repository, error) {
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
	indexVFS := &indexVFS{storage: storage, readOnly: readOnly}
	registered, err := registerIndexVFS(indexVFS)
	if err != nil {
		return nil, fmt.Errorf("register confined SQLite VFS: %w", err)
	}
	db, err := openSQLite(registered.name, options.CacheKiB, indexVFS, readOnly)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open SQLite state repository: %w", err), registered.Close(), indexVFS.drainErrors())
	}
	repository := &Repository{db: db, fs: registered, storage: indexVFS, identity: identity}
	if readOnly {
		err = validateInspectionRepository(context.Background(), repository, identity)
	} else {
		err = repository.initialize(context.Background(), identity, options.CacheKiB)
	}
	if err != nil {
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
	if schemaVersion != repositorySchemaVersion && schemaVersion != legacySchemaVersion {
		return fmt.Errorf("inspected state repository schema %d is unsupported", schemaVersion)
	}
	if applicationID != repositoryApplicationID {
		return fmt.Errorf("inspected SQLite application ID %#x does not identify an ncsync repository", applicationID)
	}
	if err := checkIdentity(ctx, connection, identity); err != nil {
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
		if value == "" && label != "remote root" || len(value) > 16*1024 || strings.IndexByte(value, 0) >= 0 {
			return fmt.Errorf("state repository %s is empty or exceeds its supported size", label)
		}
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
	if schemaVersion != 0 && schemaVersion != repositorySchemaVersion && schemaVersion != legacySchemaVersion {
		return fmt.Errorf("unsupported state repository schema %d (expected %d or %d)", schemaVersion, legacySchemaVersion, repositorySchemaVersion)
	}
	if applicationID != 0 && applicationID != repositoryApplicationID {
		return fmt.Errorf("SQLite application ID %#x does not identify an ncsync repository", applicationID)
	}
	var schemaObjectCount int
	if err := connection.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*'`).Scan(&schemaObjectCount); err != nil {
		return fmt.Errorf("inspect SQLite repository schema: %w", err)
	}
	if schemaVersion == 0 {
		if applicationID != 0 || schemaObjectCount != 0 {
			return errors.New("unversioned non-empty SQLite state is not rewritten")
		}
	} else {
		if applicationID != repositoryApplicationID {
			return errors.New("state repository application ID is missing or invalid")
		}
		if err := checkIdentity(ctx, connection, identity); err != nil {
			return err
		}
		if err := checkSchema(ctx, connection, schemaVersion); err != nil {
			return err
		}
	}

	// Establish rollback journaling and full synchronization only after refusing
	// invalid identities and schemas, and before any schema creation or upgrade.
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
	switch schemaVersion {
	case 0:
		if err := execOne(ctx, connection, "PRAGMA auto_vacuum=INCREMENTAL", "enable incremental SQLite page reclamation"); err != nil {
			return err
		}
		if err := createSchema(ctx, connection, identity); err != nil {
			return err
		}
	case legacySchemaVersion:
		if err := upgradeSchema9To10(ctx, connection); err != nil {
			return err
		}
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
	for _, object := range schemaObjects(repositorySchemaVersion) {
		if _, err := tx.ExecContext(ctx, object.definition); err != nil {
			return errors.Join(fmt.Errorf("create state schema: %w", err), tx.Rollback())
		}
	}
	for _, statement := range []string{
		`INSERT INTO audit_progress(kind,cursor,cursor_valid,cycle_started_ns,cycle_seen,cycle_missed,last_complete_ns,last_missed) VALUES(1,'',0,0,0,0,0,0),(2,'',0,0,0,0,0,0)`,
		`INSERT INTO reconciliation_success(singleton,last_success_ns) VALUES(1,NULL)`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return errors.Join(fmt.Errorf("create state schema: %w", err), tx.Rollback())
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO repository_identity(singleton,mirror_id,source_url,account,remote_root,policy_version,policy_generation) VALUES(1,?,?,?,?,?,?)`,
		identity.MirrorID, identity.SourceURL, identity.Account, identity.RemoteRoot, identity.PolicyVersion, identity.PolicyGeneration); err != nil {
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
	if err := checkSchema(ctx, tx, repositorySchemaVersion); err != nil {
		return errors.Join(fmt.Errorf("validate newly created state schema: %w", err), tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit state schema transaction: %w", err)
	}
	return nil
}

func checkIdentity(ctx context.Context, connection *sql.Conn, expected Identity) error {
	var actual Identity
	err := connection.QueryRowContext(ctx, `SELECT mirror_id,source_url,account,remote_root,policy_version,policy_generation FROM repository_identity WHERE singleton=1`).Scan(
		&actual.MirrorID, &actual.SourceURL, &actual.Account, &actual.RemoteRoot, &actual.PolicyVersion, &actual.PolicyGeneration)
	if err != nil {
		return fmt.Errorf("read persisted state identity: %w", err)
	}
	if actual.MirrorID != expected.MirrorID || actual.SourceURL != expected.SourceURL || actual.Account != expected.Account || actual.RemoteRoot != expected.RemoteRoot || actual.PolicyVersion != expected.PolicyVersion {
		return errors.New("state repository mirror, source, account, root, or policy identity differs")
	}
	return nil
}

type schemaQueryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func checkSchema(ctx context.Context, connection schemaQueryer, version int) error {
	if version != repositorySchemaVersion && version != legacySchemaVersion {
		return fmt.Errorf("cannot validate unsupported repository schema %d", version)
	}
	expected := make(map[string]repositorySchemaObject)
	for _, object := range schemaObjects(version) {
		expected[object.name] = object
	}
	rows, err := connection.QueryContext(ctx, `SELECT type,name,tbl_name,sql FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*'`)
	if err != nil {
		return fmt.Errorf("inspect state repository definitions: %w", err)
	}
	for rows.Next() {
		var kind, name, table, definition string
		if err := rows.Scan(&kind, &name, &table, &definition); err != nil {
			return errors.Join(fmt.Errorf("read state repository definition: %w", err), rows.Close())
		}
		object, ok := expected[name]
		expectedKind := "table"
		if object.name != object.table {
			expectedKind = "index"
		}
		if !ok || kind != expectedKind || table != object.table || definition != object.definition {
			return errors.Join(fmt.Errorf("state repository object %s has an unsupported definition", name), rows.Close())
		}
		delete(expected, name)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("finish inspecting state repository definitions: %w", err)
	}
	if len(expected) != 0 {
		return errors.New("state repository schema has missing objects")
	}
	if version == repositorySchemaVersion {
		if _, err := connection.ExecContext(ctx, `SELECT singleton,last_success_ns FROM reconciliation_success LIMIT 0`); err != nil {
			return fmt.Errorf("verify reconciliation success table: %w", err)
		}
		var count int
		if err := connection.QueryRowContext(ctx, `SELECT count(*) FROM reconciliation_success`).Scan(&count); err != nil {
			return fmt.Errorf("verify reconciliation success row: %w", err)
		}
		if count != 1 {
			return errors.New("reconciliation success singleton is missing or duplicated")
		}
		var singleton int
		var timestamp any
		if err := connection.QueryRowContext(ctx, `SELECT singleton,last_success_ns FROM reconciliation_success`).Scan(&singleton, &timestamp); err != nil {
			return fmt.Errorf("read reconciliation success singleton: %w", err)
		}
		if singleton != 1 {
			return errors.New("reconciliation success singleton is invalid")
		}
		if timestamp != nil {
			value, ok := timestamp.(int64)
			if !ok || value <= 0 {
				return errors.New("reconciliation success timestamp is malformed")
			}
		}
	}
	return nil
}

func upgradeSchema9To10(ctx context.Context, connection *sql.Conn) error {
	tx, err := connection.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin state schema 9-to-10 upgrade: %w", err)
	}
	if _, err := tx.ExecContext(ctx, reconciliationSuccessDDL); err != nil {
		return errors.Join(fmt.Errorf("add reconciliation success table: %w", err), tx.Rollback())
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO reconciliation_success(singleton,last_success_ns) VALUES(1,NULL)`); err != nil {
		return errors.Join(fmt.Errorf("initialize reconciliation success singleton: %w", err), tx.Rollback())
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version=%d", repositorySchemaVersion)); err != nil {
		return errors.Join(fmt.Errorf("advance SQLite schema version: %w", err), tx.Rollback())
	}
	if err := checkSchema(ctx, tx, repositorySchemaVersion); err != nil {
		return errors.Join(fmt.Errorf("validate upgraded state schema before commit: %w", err), tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit state schema 9-to-10 upgrade: %w", err)
	}
	return nil
}

// Identity returns the immutable enrollment identity bound to this repository.
func (r *Repository) Identity() Identity { return r.identity }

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
		_, err := tx.ExecContext(ctx, `UPDATE absence_candidates SET first_seen_ns=?,last_seen_ns=?,observations=0,bulk_hold=0,delete_after_ns=?`, nowNS, nowNS, addDurationSaturated(nowNS, NormalAbsenceGrace))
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

// ResolveAuditMisses records that retries have verified items which the last
// finished pass could not. When none remain, that pass counts as complete as of
// the time it finished, not the time of the retry.
func (r *Repository) ResolveAuditMisses(ctx context.Context, kind int, passFinishedNS, remaining int64) error {
	if kind != AuditLocal && kind != AuditRemote || passFinishedNS <= 0 || remaining < 0 {
		return errors.New("content audit resolution is invalid")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE audit_progress SET last_missed=?,last_complete_ns=CASE WHEN ?=0 THEN cycle_started_ns ELSE last_complete_ns END WHERE kind=? AND cursor_valid=0 AND cycle_started_ns=? AND last_missed>?`, remaining, remaining, kind, passFinishedNS, remaining)
		if err != nil {
			return fmt.Errorf("resolve content-audit misses: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("content-audit pass changed before its misses were resolved"), err)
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

// StartScan allocates a durable scan ID and monotonically increasing generation
// for prefix. A prior incomplete scan for that prefix is restarted in place
// only after its previous owner has released it. It never represented complete
// coverage, and repeated failures do not grow the scans table.
func (r *Repository) StartScan(ctx context.Context, prefix string, startedNS int64) (Scan, error) {
	if err := validatePath(prefix); err != nil {
		return Scan{}, err
	}
	if startedNS < 0 {
		return Scan{}, errors.New("scan start time is invalid")
	}
	r.scanMu.Lock()
	defer r.scanMu.Unlock()
	if r.activeScans == nil {
		r.activeScans = make(map[int64]int64)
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
			if _, active := r.activeScans[scan.ID]; active {
				return errors.New("cannot restart an incomplete scan that is still owned")
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM scan_observations WHERE scan_id=?`, scan.ID); err != nil {
				return fmt.Errorf("discard prior provisional scan observations: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE scans SET generation=?,started_ns=?,completed_ns=0 WHERE id=? AND state=0`, scan.Generation, scan.StartedNS, scan.ID); err != nil {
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
		if _, err := tx.ExecContext(ctx, `INSERT INTO scans(id,prefix,generation,state,started_ns,completed_ns) VALUES(?,?,?,0,?,0)`, scan.ID, scan.Prefix, scan.Generation, scan.StartedNS); err != nil {
			return fmt.Errorf("begin durable scan generation: %w", err)
		}
		return nil
	})
	if err == nil {
		r.activeScans[scan.ID] = scan.Generation
	}
	return scan, err
}

// ReleaseScan relinquishes in-memory ownership only when scan still identifies
// the generation registered by StartScan. A stale release cannot release a
// newer generation that reused the same durable scan ID.
func (r *Repository) ReleaseScan(scan Scan) {
	r.scanMu.Lock()
	defer r.scanMu.Unlock()
	if generation, ok := r.activeScans[scan.ID]; ok && generation == scan.Generation {
		delete(r.activeScans, scan.ID)
	}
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
		// A complete listing is authoritative for which direct children exist.
		// Work for a path that is no longer there, or that sits beneath a
		// child that is no longer a directory, can never succeed and would
		// otherwise be retried forever while keeping every ancestor's coverage
		// check pending. Evidence of the absence is recorded separately.
		scope, scopeArgs, direct, directArgs := childScopeSQL("work.path", prefix)
		pruneArgs := append(append(append(scopeArgs, id), directArgs...), int(EntryDirectory))
		if _, err := tx.ExecContext(ctx, `DELETE FROM work WHERE `+scope+` AND NOT EXISTS (
			SELECT 1 FROM scan_observations o WHERE o.scan_id=? AND o.path=`+direct+` AND (o.path=work.path OR o.kind=?))`, pruneArgs...); err != nil {
			return fmt.Errorf("discard work for paths absent from the complete listing: %w", err)
		}
		// An entry that was never published describes nothing once it is gone
		// from the server. Owned entries, and the directories holding them,
		// stay until their removal has been confirmed and applied.
		scope, scopeArgs, direct, directArgs = childScopeSQL("entries.path", prefix)
		pruneArgs = append(append(append(scopeArgs, id), directArgs...), int(EntryDirectory))
		if _, err := tx.ExecContext(ctx, `DELETE FROM entries WHERE `+scope+` AND owned=0 AND NOT EXISTS (
			SELECT 1 FROM scan_observations o WHERE o.scan_id=? AND o.path=`+direct+` AND (o.path=entries.path OR o.kind=?))
			AND NOT EXISTS (SELECT 1 FROM entries d WHERE d.owned=1 AND d.path>=entries.path||'/' AND d.path<entries.path||'0')`, pruneArgs...); err != nil {
			return fmt.Errorf("discard unpublished entries absent from the complete listing: %w", err)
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
		// Only unresolved directory observations make this check premature.
		// File transfers and permanently excluded scopes never change what this
		// directory's own listing proves, so they must not hold it back.
		dirtyDescendants := false
		var descendant int
		var descendantErr error
		if prefix == "" {
			descendantErr = tx.QueryRowContext(ctx, `SELECT 1 FROM work WHERE path<>'' AND state IN (?,?,?) LIMIT 1`, WorkDirectoryScan, WorkDirectoryCheck, WorkFullScan).Scan(&descendant)
		} else {
			descendantErr = tx.QueryRowContext(ctx, `SELECT 1 FROM work WHERE path>=? AND path<? AND state IN (?,?,?) LIMIT 1`, prefix+"/", prefix+"0", WorkDirectoryScan, WorkDirectoryCheck, WorkFullScan).Scan(&descendant)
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

// Deletion holds, measured from the first complete observation of an absence.
const (
	NormalAbsenceGrace = 10 * time.Minute
	BulkAbsenceGrace   = 72 * time.Hour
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
	err := tx.QueryRowContext(ctx, `SELECT id FROM scans WHERE prefix=? AND state=1 AND generation<(SELECT generation FROM scans WHERE id=?) ORDER BY generation DESC LIMIT 1`, prefix, scanID).Scan(&priorScanID)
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
	// invalidates descendant candidates too, so child listings must establish
	// fresh evidence if some of those children are still absent, with one
	// exception: evidence produced by a listing of that directory (or of one
	// beneath it) stays while the directory's identity is still the one its own
	// latest complete scan recorded. That evidence is the directory's own
	// complete observation, which this parent listing cannot contradict: a
	// content change alters the etag and re-lists it, and changed directories,
	// listing errors and excluded scopes invalidate their own evidence. Evidence
	// created while an ancestor's listing omitted the directory, or under another
	// identity (a recreated directory), is cleared. Compare against the
	// directory's own scans, not entries, which this listing already overwrote.
	if _, err := tx.ExecContext(ctx, `DELETE FROM absence_candidates WHERE path IN (SELECT path FROM scan_observations WHERE scan_id=?)`, scanID); err != nil {
		return fmt.Errorf("clear reappeared absence candidates: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM absence_candidates WHERE EXISTS (
		SELECT 1 FROM scan_observations o WHERE o.scan_id=? AND o.kind=? AND o.path<>?
		AND absence_candidates.path>=o.path||'/' AND absence_candidates.path<o.path||'0'
		AND NOT (
			EXISTS (SELECT 1 FROM scans s WHERE s.id=absence_candidates.scan_id
				AND (s.prefix=o.path OR (s.prefix>=o.path||'/' AND s.prefix<o.path||'0')))
			AND o.remote_id IS (SELECT so.remote_id FROM scans d JOIN scan_observations so ON so.scan_id=d.id AND so.path=o.path
				WHERE d.prefix=o.path AND d.state=1 ORDER BY d.generation DESC LIMIT 1)))`, scanID, int(EntryDirectory), prefix); err != nil {
		return fmt.Errorf("clear descendants of reappeared directories: %w", err)
	}

	scope, scopeArgs, directPath, directArgs := childScopeSQL("e.path", prefix)
	// A path beneath prefix is absent when the direct child of prefix that
	// contains it is missing, or is present but is not a directory: a file has
	// no descendants, so a directory replaced by a file leaves everything the
	// old directory held without remote counterpart.
	insert := `INSERT INTO absence_candidates(path,scan_id,first_seen_ns,last_seen_ns,observations,policy_generation,bulk_hold,delete_after_ns)
		SELECT e.path,?,?,?,1,?,0,? FROM entries e
		WHERE e.owned=1 AND ` + scope + ` AND NOT EXISTS (
		SELECT 1 FROM scan_observations o WHERE o.scan_id=? AND o.path=` + directPath + ` AND (o.path=e.path OR o.kind=?))
		ON CONFLICT(path) DO UPDATE SET
		scan_id=excluded.scan_id,
		first_seen_ns=CASE WHEN excluded.last_seen_ns<absence_candidates.last_seen_ns THEN excluded.last_seen_ns ELSE absence_candidates.first_seen_ns END,
		last_seen_ns=excluded.last_seen_ns,
		observations=CASE WHEN excluded.last_seen_ns<absence_candidates.last_seen_ns THEN 1 WHEN excluded.scan_id<>absence_candidates.scan_id THEN absence_candidates.observations+1 ELSE absence_candidates.observations END,
		policy_generation=excluded.policy_generation,
		bulk_hold=CASE WHEN excluded.last_seen_ns<absence_candidates.last_seen_ns THEN 0 ELSE absence_candidates.bulk_hold END,
		delete_after_ns=CASE WHEN excluded.last_seen_ns<absence_candidates.last_seen_ns THEN excluded.delete_after_ns ELSE absence_candidates.delete_after_ns END`
	args := []any{scanID, observedNS, observedNS, policyGeneration, addDurationSaturated(observedNS, NormalAbsenceGrace)}
	args = append(args, scopeArgs...)
	args = append(args, scanID)
	args = append(args, directArgs...)
	args = append(args, int(EntryDirectory))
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
	bulk := candidateCount > 100 || (candidateCount > 1 && candidateCount*10 > ownedCount) || (prefix == "" && ownedCount > 0 && observedChildren == 0)
	if bulk {
		if _, err := tx.ExecContext(ctx, `UPDATE absence_candidates SET delete_after_ns=CASE WHEN bulk_hold=0 THEN MAX(delete_after_ns,?) ELSE delete_after_ns END,bulk_hold=1`, addDurationSaturated(observedNS, BulkAbsenceGrace)); err != nil {
			return fmt.Errorf("extend bulk-loss absence holds: %w", err)
		}
	}
	return nil
}

// childScopeSQL returns SQL restricting column to the strict descendants of
// prefix, and an expression naming the direct child of prefix that contains
// each such path, with the positional arguments each fragment needs.
func childScopeSQL(column, prefix string) (scope string, scopeArgs []any, direct string, directArgs []any) {
	if prefix == "" {
		return column + `<>''`, nil,
			`CASE WHEN instr(` + column + `,'/')=0 THEN ` + column + ` ELSE substr(` + column + `,1,instr(` + column + `,'/')-1) END`, nil
	}
	relative := `substr(` + column + `,length(?) + 2)`
	return column + `>=? AND ` + column + `<?`, []any{prefix + "/", prefix + "0"},
		`CASE WHEN instr(` + relative + `,'/')=0 THEN ` + column + ` ELSE ?||'/'||substr(` + relative + `,1,instr(` + relative + `,'/')-1) END`,
		[]any{prefix, prefix, prefix, prefix}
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

// HasBlockingWork reports whether unresolved work could still change what a
// complete observation of path means: any work at or beneath path, or a
// directory scan, check, full scan or excluded scope at one of its ancestors,
// the root included. File transfers elsewhere, and work in unrelated
// directories, never block a decision about path.
func (r *Repository) HasBlockingWork(ctx context.Context, path string) (bool, error) {
	_, blocked, err := r.BlockingWork(ctx, path)
	return blocked, err
}

// BlockingWork returns the work that HasBlockingWork reports, preferring the
// item that has failed most often so the operator is pointed at the real cause.
func (r *Repository) BlockingWork(ctx context.Context, path string) (Work, bool, error) {
	if err := validatePath(path); err != nil {
		return Work{}, false, err
	}
	ancestors := []any{}
	for current := path; current != ""; {
		if slash := strings.LastIndexByte(current, '/'); slash >= 0 {
			current = current[:slash]
		} else {
			current = ""
		}
		ancestors = append(ancestors, current)
	}
	query := `SELECT path,kind,state,due_ns,priority,generation,attempts FROM work WHERE path=? OR (path>=? AND path<?)`
	args := []any{path, path + "/", path + "0"}
	if len(ancestors) > 0 {
		query += ` OR (state<>? AND path IN (?` + strings.Repeat(",?", len(ancestors)-1) + `))`
		args = append(append(args, WorkContent), ancestors...)
	}
	var work Work
	err := r.db.QueryRowContext(ctx, query+` ORDER BY attempts DESC, path LIMIT 1`, args...).Scan(
		&work.Path, &work.Kind, &work.State, &work.DueNS, &work.Priority, &work.Generation, &work.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return Work{}, false, r.storage.drainErrors()
	}
	if err != nil {
		return Work{}, false, errors.Join(fmt.Errorf("check blocking work for %q: %w", path, err), r.storage.drainErrors())
	}
	return work, true, r.storage.drainErrors()
}

// WorkSample is a bounded description of the saved work queue.
type WorkSample struct {
	Items    []Work // the most informative items: failing ones before excluded scopes
	Total    int64
	Excluded int64
}

// PendingWorkSample returns at most limit saved work items, those that have
// failed most often first and excluded scopes last, with the queue totals.
func (r *Repository) PendingWorkSample(ctx context.Context, limit int) (WorkSample, error) {
	if limit < 1 || limit > maxPageSize {
		return WorkSample{}, fmt.Errorf("work sample must contain between 1 and %d items", maxPageSize)
	}
	var sample WorkSample
	if err := r.db.QueryRowContext(ctx, `SELECT count(*),COALESCE(SUM(state=?),0) FROM work`, WorkExcluded).Scan(&sample.Total, &sample.Excluded); err != nil {
		return WorkSample{}, errors.Join(fmt.Errorf("count saved work: %w", err), r.storage.drainErrors())
	}
	rows, err := r.db.QueryContext(ctx, `SELECT path,kind,state,due_ns,priority,generation,attempts FROM work ORDER BY state=?, attempts DESC, due_ns, path LIMIT ?`, WorkExcluded, limit)
	if err != nil {
		return WorkSample{}, errors.Join(fmt.Errorf("sample saved work: %w", err), r.storage.drainErrors())
	}
	for rows.Next() {
		var work Work
		if err := rows.Scan(&work.Path, &work.Kind, &work.State, &work.DueNS, &work.Priority, &work.Generation, &work.Attempts); err != nil {
			return WorkSample{}, errors.Join(fmt.Errorf("read saved work sample: %w", err), rows.Close(), r.storage.drainErrors())
		}
		sample.Items = append(sample.Items, work)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return WorkSample{}, errors.Join(fmt.Errorf("finish saved work sample: %w", err), r.storage.drainErrors())
	}
	return sample, r.storage.drainErrors()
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

func (r *Repository) GetScan(ctx context.Context, id int64) (Scan, bool, error) {
	if id < 1 {
		return Scan{}, false, errors.New("scan ID is invalid")
	}
	var scan Scan
	var state int
	var completedNS int64
	err := r.db.QueryRowContext(ctx, `SELECT id,prefix,generation,state,started_ns,completed_ns FROM scans WHERE id=?`, id).Scan(
		&scan.ID, &scan.Prefix, &scan.Generation, &state, &scan.StartedNS, &completedNS)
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
		result, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE path=? AND artifact_ref=? AND `+checkpointReleasePredicate(), path, artifactRef, path)
		if err != nil {
			return fmt.Errorf("delete checkpoint ownership reference: %w", err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return errors.Join(errors.New("checkpoint no longer owns the requested artifact"), err)
		}
		return nil
	})
}

// checkpointReleasePredicate keeps ordinary checkpoint cleanup from
// relinquishing ownership while publication replay still needs the staging
// artifact. Any state other than completed (3), including unknown states, is
// conservatively unfinished.
func checkpointReleasePredicate() string {
	return `NOT EXISTS(SELECT 1 FROM intents WHERE intents.path=? AND intents.state<>3)`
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
		result, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE path=? AND artifact_ref=? AND last_progress_ns=? AND last_progress_ns<=? AND `+checkpointReleasePredicate(),
			checkpoint.Path, checkpoint.ArtifactRef, checkpoint.ProgressUnixNS, cutoffNS, checkpoint.Path)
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
		candidate.DeleteAfterNS = addDurationSaturated(candidate.FirstSeenNS, NormalAbsenceGrace)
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
