package state

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

const (
	reconciliationCrashEnv       = "NCSYNC_RECONCILIATION_CRASH_ROOT"
	reconciliationCrashExitCode  = 86
	reconciliationCrashOtherCode = 87
)

type reconciliationStorageFault int

const (
	reconciliationFaultWrite reconciliationStorageFault = iota + 1
	reconciliationFaultSync
	reconciliationFaultCommitPath
	reconciliationFaultClose
)

var errReconciliationStorageFault = errors.New("injected reconciliation storage failure")

type reconciliationFaultStorage struct {
	reconciliationTestStorage
	mu      sync.Mutex
	fault   reconciliationStorageFault
	trigger int
}

type reconciliationBarrierEvent int

const (
	reconciliationBarrierWrite reconciliationBarrierEvent = iota + 1
	reconciliationBarrierSync
	reconciliationBarrierDelete
)

type reconciliationIOBarrier struct {
	mu      sync.Mutex
	target  string
	event   reconciliationBarrierEvent
	armed   bool
	fired   bool
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func newReconciliationIOBarrier() *reconciliationIOBarrier {
	return &reconciliationIOBarrier{}
}

func (b *reconciliationIOBarrier) arm(target string, event reconciliationBarrierEvent) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.target = target
	b.event = event
	b.armed = true
	b.fired = false
	b.entered = make(chan struct{})
	b.release = make(chan struct{})
}

func (b *reconciliationIOBarrier) pause(label string, event reconciliationBarrierEvent) {
	b.mu.Lock()
	if !b.armed || b.fired || label != b.target || event != b.event {
		b.mu.Unlock()
		return
	}
	b.fired = true
	b.mu.Unlock()
	close(b.entered)
	<-b.release
}

func (b *reconciliationIOBarrier) open() {
	b.once.Do(func() { close(b.release) })
}

type reconciliationBarrierStorage struct {
	reconciliationTestStorage
	label   string
	barrier *reconciliationIOBarrier
}

func (s *reconciliationBarrierStorage) openFile(name string, flags int, mode fs.FileMode) (storageFile, error) {
	file, err := s.reconciliationTestStorage.openFile(name, flags, mode)
	if err != nil {
		return nil, err
	}
	return &reconciliationBarrierFile{storageFile: file, storage: s, name: name}, nil
}

func (s *reconciliationBarrierStorage) remove(name string) error {
	if name == "control/index.sqlite-journal" {
		s.barrier.pause(s.label, reconciliationBarrierDelete)
	}
	return s.reconciliationTestStorage.remove(name)
}

type reconciliationBarrierFile struct {
	storageFile
	storage *reconciliationBarrierStorage
	name    string
}

func (f *reconciliationBarrierFile) WriteAt(data []byte, offset int64) (int, error) {
	n, err := f.storageFile.WriteAt(data, offset)
	if f.name == "control/index.sqlite-journal" {
		f.storage.barrier.pause(f.storage.label, reconciliationBarrierWrite)
	}
	return n, err
}

func (f *reconciliationBarrierFile) Sync() error {
	if f.name == "control/index.sqlite-journal" {
		f.storage.barrier.pause(f.storage.label, reconciliationBarrierSync)
	}
	return f.storageFile.Sync()
}

func (s *reconciliationFaultStorage) fail(fault reconciliationStorageFault) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fault != fault || s.trigger != 0 {
		return false
	}
	s.trigger++
	return true
}

func (s *reconciliationFaultStorage) fired() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.trigger != 0
}

func (s *reconciliationFaultStorage) openFile(name string, flags int, mode fs.FileMode) (storageFile, error) {
	file, err := s.reconciliationTestStorage.openFile(name, flags, mode)
	if err != nil {
		return nil, err
	}
	return &reconciliationFaultFile{storageFile: file, storage: s, name: name}, nil
}

func (s *reconciliationFaultStorage) remove(name string) error {
	if name == "control/index.sqlite-journal" && s.fail(reconciliationFaultCommitPath) {
		return errReconciliationStorageFault
	}
	return s.reconciliationTestStorage.remove(name)
}

type reconciliationCrashStorage struct{ reconciliationTestStorage }

func (s reconciliationCrashStorage) remove(name string) error {
	if name == "control/index.sqlite-journal" {
		info, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(name)))
		if err != nil || info.Size() == 0 {
			os.Exit(reconciliationCrashOtherCode)
		}
		os.Exit(reconciliationCrashExitCode)
	}
	return s.reconciliationTestStorage.remove(name)
}

type reconciliationFaultFile struct {
	storageFile
	storage *reconciliationFaultStorage
	name    string
}

func (f *reconciliationFaultFile) WriteAt(data []byte, offset int64) (int, error) {
	if f.name == "control/index.sqlite-journal" && f.storage.fail(reconciliationFaultWrite) {
		return 0, errReconciliationStorageFault
	}
	return f.storageFile.WriteAt(data, offset)
}

func (f *reconciliationFaultFile) Sync() error {
	if f.name == "control/index.sqlite-journal" && f.storage.fail(reconciliationFaultSync) {
		return errReconciliationStorageFault
	}
	return f.storageFile.Sync()
}

func (f *reconciliationFaultFile) Close() error {
	err := f.storageFile.Close()
	if f.name == "control/index.sqlite-journal" && f.storage.fail(reconciliationFaultClose) {
		return errors.Join(err, errReconciliationStorageFault)
	}
	return err
}

func reconciliationFaultRoot(t *testing.T) string {
	t.Helper()
	root := reconciliationTestRoot(t)
	makeReconciliationV9(t, root, true)
	db := openFixtureDB(t, root)
	if _, err := db.Exec(`INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts) VALUES('pending.txt',1,3,123,7,9,2)`); err != nil {
		_ = db.Close()
		t.Fatalf("seed pending work in schema 9 fixture: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestReconciliationUpgradeRecovery(t *testing.T) {
	if root := os.Getenv(reconciliationCrashEnv); root != "" {
		_, err := openRepository(reconciliationCrashStorage{reconciliationTestStorage{root: root}}, reconciliationTestIdentity(), Options{}, false)
		t.Fatalf("upgrade returned instead of interrupting at journal removal: %v", err)
	}

	tests := []struct {
		name  string
		fault reconciliationStorageFault
	}{
		{name: "journal write", fault: reconciliationFaultWrite},
		{name: "journal sync", fault: reconciliationFaultSync},
		{name: "commit path", fault: reconciliationFaultCommitPath},
		{name: "journal close", fault: reconciliationFaultClose},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := reconciliationFaultRoot(t)
			storage := &reconciliationFaultStorage{
				reconciliationTestStorage: reconciliationTestStorage{root: root},
				fault:                     test.fault,
			}
			repository, openErr := openRepository(storage, reconciliationTestIdentity(), Options{}, false)
			var closeErr error
			if repository != nil {
				closeErr = repository.Close()
			}
			if !storage.fired() {
				t.Fatalf("%s fault was not reached (open=%v, close=%v)", test.name, openErr, closeErr)
			}
			if !errors.Is(openErr, errReconciliationStorageFault) && !errors.Is(closeErr, errReconciliationStorageFault) {
				t.Fatalf("%s fault was not visible (open=%v, close=%v)", test.name, openErr, closeErr)
			}

			// When no rollback journal remains, inspect the durable state through
			// the production read-only VFS before writable open can upgrade v9.
			// A present journal is left untouched for SQLite's real recovery path.
			journalPath := filepath.Join(root, "control", "index.sqlite-journal")
			_, journalErr := os.Stat(journalPath)
			if errors.Is(journalErr, os.ErrNotExist) {
				inspected, err := openRepository(reconciliationTestStorage{root: root}, reconciliationTestIdentity(), Options{}, true)
				if err != nil {
					t.Fatalf("inspect post-fault repository before retry: %v", err)
				}
				var inspectedVersion int
				if err := inspected.db.QueryRow(`PRAGMA user_version`).Scan(&inspectedVersion); err != nil {
					_ = inspected.Close()
					t.Fatal(err)
				}
				if inspectedVersion != legacySchemaVersion && inspectedVersion != repositorySchemaVersion {
					_ = inspected.Close()
					t.Fatalf("post-fault schema version %d is neither valid 9 nor complete 10", inspectedVersion)
				}
				if err := inspected.Close(); err != nil {
					t.Fatalf("close post-fault inspection: %v", err)
				}
			} else if journalErr != nil {
				t.Fatalf("inspect rollback journal presence: %v", journalErr)
			}

			// Reopen through SQLite's confined production VFS, allowing SQLite's
			// rollback-journal recovery and the real upgrade path to run.
			recovered, err := openRepository(reconciliationTestStorage{root: root}, reconciliationTestIdentity(), Options{}, false)
			if err != nil {
				t.Fatalf("recover and reopen schema 9 repository: %v", err)
			}
			defer func() {
				if err := recovered.Close(); err != nil {
					t.Errorf("close recovered repository: %v", err)
				}
			}()

			var version int
			if err := recovered.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
				t.Fatal(err)
			}
			if version != legacySchemaVersion && version != repositorySchemaVersion {
				t.Fatalf("recovered schema version %d is neither valid 9 nor complete 10", version)
			}
			connection, err := recovered.db.Conn(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			schemaErr := checkSchema(context.Background(), connection, version)
			if err := errors.Join(schemaErr, connection.Close()); err != nil {
				t.Fatalf("recovered schema %d is mixed or invalid: %v", version, err)
			}
			var identity Identity
			if err := recovered.db.QueryRow(`SELECT mirror_id,source_url,account,remote_root,policy_version,policy_generation FROM repository_identity WHERE singleton=1`).Scan(
				&identity.MirrorID, &identity.SourceURL, &identity.Account, &identity.RemoteRoot, &identity.PolicyVersion, &identity.PolicyGeneration); err != nil {
				t.Fatal(err)
			}
			if identity != reconciliationTestIdentity() {
				t.Fatalf("recovered identity = %+v", identity)
			}
			var path string
			var kind, state, priority int
			var due, generation, attempts int64
			if err := recovered.db.QueryRow(`SELECT path,kind,state,due_ns,priority,generation,attempts FROM work WHERE path='pending.txt'`).Scan(
				&path, &kind, &state, &due, &priority, &generation, &attempts); err != nil {
				t.Fatalf("read preserved pending work: %v", err)
			}
			if path != "pending.txt" || kind != 1 || state != 3 || due != 123 || priority != 7 || generation != 9 || attempts != 2 {
				t.Fatalf("pending work changed during recovery: %q/%d/%d/%d/%d/%d/%d", path, kind, state, due, priority, generation, attempts)
			}
		})
	}

	t.Run("interrupted hot journal rolls back before upgrade", func(t *testing.T) {
		root := reconciliationFaultRoot(t)
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, executable, "-test.run=^TestReconciliationUpgradeRecovery$")
		command.Env = append(os.Environ(), reconciliationCrashEnv+"="+root)
		output, childErr := command.CombinedOutput()
		var exitErr *exec.ExitError
		if !errors.As(childErr, &exitErr) || exitErr.ExitCode() != reconciliationCrashExitCode {
			t.Fatalf("upgrade child did not interrupt at retained journal removal (err=%v, output=%s)", childErr, output)
		}
		if ctx.Err() != nil {
			t.Fatalf("upgrade child exceeded interruption timeout: %v", ctx.Err())
		}

		journalPath := filepath.Join(root, "control", "index.sqlite-journal")
		journalInfo, err := os.Stat(journalPath)
		if err != nil {
			t.Fatalf("interrupted child did not retain rollback journal: %v", err)
		}
		if !journalInfo.Mode().IsRegular() || journalInfo.Size() == 0 {
			t.Fatalf("interrupted child retained invalid rollback journal: mode=%v size=%d", journalInfo.Mode(), journalInfo.Size())
		}

		inspectInterruptedV9ThroughVFS(t, root)

		recovered, err := openRepository(reconciliationTestStorage{root: root}, reconciliationTestIdentity(), Options{}, false)
		if err != nil {
			t.Fatalf("upgrade recovered schema 9 repository: %v", err)
		}
		defer func() {
			if err := recovered.Close(); err != nil {
				t.Errorf("close upgraded interrupted repository: %v", err)
			}
		}()
		var version int
		if err := recovered.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
			t.Fatal(err)
		}
		if version != repositorySchemaVersion {
			t.Fatalf("normal reopen left schema at %d, want complete %d", version, repositorySchemaVersion)
		}
		assertReconciliationUpgradeIdentityAndWork(t, recovered)
	})
}

func inspectInterruptedV9ThroughVFS(t *testing.T, root string) {
	t.Helper()
	storage := reconciliationTestStorage{root: root}
	confined := &indexVFS{storage: storage}
	registered, err := registerIndexVFS(confined)
	if err != nil {
		t.Fatalf("register confined VFS for interrupted recovery: %v", err)
	}
	db, err := openSQLite(registered.name, defaultCacheKiB, confined, false)
	if err != nil {
		t.Fatalf("open interrupted database through confined VFS: %v", err)
	}
	defer func() {
		if err := errors.Join(db.Close(), confined.drainErrors(), registered.Close(), confined.drainErrors()); err != nil {
			t.Errorf("close confined recovery inspection: %v", err)
		}
	}()

	connection, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("acquire interrupted recovery inspection connection: %v", err)
	}
	var version int
	if err := connection.QueryRowContext(context.Background(), `PRAGMA user_version`).Scan(&version); err != nil {
		_ = connection.Close()
		t.Fatalf("read recovered schema version before upgrade: %v", err)
	}
	if version != legacySchemaVersion {
		_ = connection.Close()
		t.Fatalf("hot-journal recovery produced schema %d before upgrade, want valid 9", version)
	}
	if err := checkSchema(context.Background(), connection, legacySchemaVersion); err != nil {
		_ = connection.Close()
		t.Fatalf("hot-journal recovery left mixed schema: %v", err)
	}
	if err := checkIdentity(context.Background(), connection, reconciliationTestIdentity()); err != nil {
		_ = connection.Close()
		t.Fatalf("hot-journal recovery changed repository identity: %v", err)
	}
	assertPendingWorkOnConnection(t, connection)
	if err := connection.Close(); err != nil {
		t.Fatalf("close recovered schema 9 inspection connection: %v", err)
	}
	if err := confined.drainErrors(); err != nil {
		t.Fatalf("confined VFS reported recovery I/O error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "control", "index.sqlite-journal")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("SQLite did not consume recovered hot journal (stat err=%v)", err)
	}
}

func assertReconciliationUpgradeIdentityAndWork(t *testing.T, repository *Repository) {
	t.Helper()
	var identity Identity
	if err := repository.db.QueryRow(`SELECT mirror_id,source_url,account,remote_root,policy_version,policy_generation FROM repository_identity WHERE singleton=1`).Scan(
		&identity.MirrorID, &identity.SourceURL, &identity.Account, &identity.RemoteRoot, &identity.PolicyVersion, &identity.PolicyGeneration); err != nil {
		t.Fatal(err)
	}
	if identity != reconciliationTestIdentity() {
		t.Fatalf("recovered identity = %+v", identity)
	}
	assertPendingWork(t, repository.db)
}

func assertPendingWork(t *testing.T, db *sql.DB) {
	t.Helper()
	var path string
	var kind, state, priority int
	var due, generation, attempts int64
	if err := db.QueryRow(`SELECT path,kind,state,due_ns,priority,generation,attempts FROM work WHERE path='pending.txt'`).Scan(
		&path, &kind, &state, &due, &priority, &generation, &attempts); err != nil {
		t.Fatalf("read preserved pending work: %v", err)
	}
	if path != "pending.txt" || kind != 1 || state != 3 || due != 123 || priority != 7 || generation != 9 || attempts != 2 {
		t.Fatalf("pending work changed during recovery: %q/%d/%d/%d/%d/%d/%d", path, kind, state, due, priority, generation, attempts)
	}
}

func assertPendingWorkOnConnection(t *testing.T, connection *sql.Conn) {
	t.Helper()
	var path string
	var kind, state, priority int
	var due, generation, attempts int64
	if err := connection.QueryRowContext(context.Background(), `SELECT path,kind,state,due_ns,priority,generation,attempts FROM work WHERE path='pending.txt'`).Scan(
		&path, &kind, &state, &due, &priority, &generation, &attempts); err != nil {
		t.Fatalf("read pending work after real journal recovery: %v", err)
	}
	if path != "pending.txt" || kind != 1 || state != 3 || due != 123 || priority != 7 || generation != 9 || attempts != 2 {
		t.Fatalf("pending work changed in recovered schema 9: %q/%d/%d/%d/%d/%d/%d", path, kind, state, due, priority, generation, attempts)
	}
}

var _ storageAccess = (*reconciliationFaultStorage)(nil)
var _ storageAccess = reconciliationCrashStorage{}
var _ storageFile = (*reconciliationFaultFile)(nil)
