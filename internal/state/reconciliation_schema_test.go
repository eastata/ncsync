package state

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type reconciliationTestStorage struct{ root string }

func (s reconciliationTestStorage) openFile(name string, flags int, mode os.FileMode) (storageFile, error) {
	return os.OpenFile(filepath.Join(s.root, filepath.FromSlash(name)), flags, mode)
}

func (s reconciliationTestStorage) remove(name string) error {
	return os.Remove(filepath.Join(s.root, filepath.FromSlash(name)))
}

func (s reconciliationTestStorage) syncDirectory(name string) error {
	directory, err := os.Open(filepath.Join(s.root, filepath.FromSlash(name)))
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}

func (s reconciliationTestStorage) revalidate() error { return nil }

func reconciliationTestIdentity() Identity {
	return Identity{
		MirrorID:         "AAAAAAAAAAAAAAAAAAAAAA",
		SourceURL:        "https://cloud.example.test",
		Account:          "account",
		RemoteRoot:       "/remote",
		PolicyVersion:    1,
		PolicyGeneration: 7,
	}
}

func reconciliationTestRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "control"), 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

// Frozen schema 9 writer output, independent of the schema 10 creation and
// validation definitions. Do not generate legacy fixtures with createSchema.
const reconciliationLegacyDDL = `
CREATE TABLE repository_identity (singleton INTEGER PRIMARY KEY CHECK(singleton=1), mirror_id TEXT NOT NULL, source_url TEXT NOT NULL, account TEXT NOT NULL, remote_root TEXT NOT NULL, policy_version INTEGER NOT NULL, policy_generation INTEGER NOT NULL);
CREATE TABLE entries (path TEXT PRIMARY KEY, kind INTEGER NOT NULL CHECK(kind IN (1,2)), remote_id TEXT NOT NULL, validator TEXT NOT NULL, remote_size INTEGER NOT NULL CHECK(remote_size>=0), remote_size_known INTEGER NOT NULL CHECK(remote_size_known IN (0,1)), remote_checksum TEXT NOT NULL, encrypted INTEGER NOT NULL CHECK(encrypted IN (0,1)), modified_ns INTEGER NOT NULL, observed_ns INTEGER NOT NULL, owned INTEGER NOT NULL CHECK(owned IN (0,1)), digest BLOB NOT NULL CHECK(length(digest) IN (0,32))) WITHOUT ROWID;
CREATE TABLE scans (id INTEGER PRIMARY KEY, prefix TEXT NOT NULL, generation INTEGER NOT NULL, state INTEGER NOT NULL CHECK(state IN (0,1)), started_ns INTEGER NOT NULL, completed_ns INTEGER NOT NULL);
CREATE TABLE scan_observations (scan_id INTEGER NOT NULL, path TEXT NOT NULL, kind INTEGER NOT NULL CHECK(kind IN (1,2)), remote_id TEXT NOT NULL, validator TEXT NOT NULL, remote_size INTEGER NOT NULL CHECK(remote_size>=0), remote_size_known INTEGER NOT NULL CHECK(remote_size_known IN (0,1)), remote_checksum TEXT NOT NULL, encrypted INTEGER NOT NULL CHECK(encrypted IN (0,1)), modified_ns INTEGER NOT NULL, observed_ns INTEGER NOT NULL, PRIMARY KEY(scan_id,path)) WITHOUT ROWID;
CREATE TABLE work (path TEXT PRIMARY KEY, kind INTEGER NOT NULL, state INTEGER NOT NULL, due_ns INTEGER NOT NULL, priority INTEGER NOT NULL, generation INTEGER NOT NULL, attempts INTEGER NOT NULL CHECK(attempts>=0)) WITHOUT ROWID;
CREATE TABLE absence_candidates (path TEXT PRIMARY KEY, scan_id INTEGER NOT NULL, first_seen_ns INTEGER NOT NULL, last_seen_ns INTEGER NOT NULL, observations INTEGER NOT NULL CHECK(observations>=0), policy_generation INTEGER NOT NULL, bulk_hold INTEGER NOT NULL DEFAULT 0 CHECK(bulk_hold IN (0,1)), delete_after_ns INTEGER NOT NULL DEFAULT 0) WITHOUT ROWID;
CREATE TABLE absence_policy (singleton INTEGER PRIMARY KEY CHECK(singleton=1), enabled INTEGER NOT NULL CHECK(enabled IN (0,1)), generation INTEGER NOT NULL CHECK(generation>=0));
CREATE TABLE checkpoints (path TEXT PRIMARY KEY, source_identity TEXT NOT NULL, validator TEXT NOT NULL, byte_offset INTEGER NOT NULL CHECK(byte_offset>=0), digest BLOB NOT NULL CHECK(length(digest) IN (0,32)), artifact_ref TEXT NOT NULL, last_progress_ns INTEGER NOT NULL CHECK(last_progress_ns>=0)) WITHOUT ROWID;
CREATE TABLE intents (id TEXT PRIMARY KEY, version INTEGER NOT NULL, kind INTEGER NOT NULL, path TEXT NOT NULL, state INTEGER NOT NULL, old_identity TEXT NOT NULL, old_digest BLOB NOT NULL CHECK(length(old_digest) IN (0,32)), new_identity TEXT NOT NULL, new_digest BLOB NOT NULL CHECK(length(new_digest) IN (0,32)), created_ns INTEGER NOT NULL) WITHOUT ROWID;
CREATE TABLE audit_progress (kind INTEGER PRIMARY KEY CHECK(kind IN (1,2)), cursor TEXT NOT NULL, cursor_valid INTEGER NOT NULL CHECK(cursor_valid IN (0,1)), cycle_started_ns INTEGER NOT NULL, cycle_seen INTEGER NOT NULL CHECK(cycle_seen>=0), cycle_missed INTEGER NOT NULL CHECK(cycle_missed>=0), last_complete_ns INTEGER NOT NULL, last_missed INTEGER NOT NULL CHECK(last_missed>=0));
CREATE TABLE audit_repairs (path TEXT PRIMARY KEY, detected_ns INTEGER NOT NULL CHECK(detected_ns>=0)) WITHOUT ROWID;
CREATE INDEX scans_prefix_generation ON scans(prefix,generation,id);
CREATE INDEX scan_observations_path ON scan_observations(scan_id,path);
CREATE INDEX work_due_state ON work(state,due_ns,priority,path);
CREATE INDEX absence_scan ON absence_candidates(scan_id,path);
CREATE INDEX intents_state_created ON intents(state,created_ns,id);
INSERT INTO repository_identity VALUES(1,'AAAAAAAAAAAAAAAAAAAAAA','https://cloud.example.test','account','/remote',1,7);
INSERT INTO absence_policy VALUES(1,0,7);
INSERT INTO audit_progress VALUES(1,'',0,0,0,0,0,0),(2,'',0,0,0,0,0,0);
PRAGMA application_id=0x4e435359;
PRAGMA user_version=9;
`

func openReconciliationFixture(t *testing.T, root string, replacements ...string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(root, "control", "index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	ddl := strings.NewReplacer(replacements...).Replace(reconciliationLegacyDDL)
	if _, err := db.Exec(ddl); err != nil {
		_ = db.Close()
		t.Fatalf("create legacy schema fixture: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "control", "index.sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	return openFixtureDB(t, root)
}

func openFixtureDB(t *testing.T, root string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(root, "control", "index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	return db
}

func makeReconciliationV9(t *testing.T, root string, records bool, replacements ...string) {
	t.Helper()
	db := openReconciliationFixture(t, root, replacements...)
	if records {
		statements := []string{
			`INSERT INTO entries(path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,owned,digest) VALUES('saved.txt',1,'rid','etag',12,1,'sum',0,23,24,1,zeroblob(32))`,
			`INSERT INTO scans(id,prefix,generation,state,started_ns,completed_ns) VALUES(4,'docs',8,1,30,31)`,
			`INSERT INTO checkpoints(path,source_identity,validator,byte_offset,digest,artifact_ref,last_progress_ns) VALUES('saved.txt','source','etag',12,zeroblob(32),'artifact',32)`,
			`INSERT INTO audit_repairs(path,detected_ns) VALUES('saved.txt',33)`,
		}
		for _, statement := range statements {
			if _, err := db.Exec(statement); err != nil {
				_ = db.Close()
				t.Fatalf("add legacy representative record: %v", err)
			}
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func reconciliationFixtureBytes(t *testing.T, root string) map[string][]byte {
	t.Helper()
	directory := filepath.Join(root, "control")
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string][]byte, len(entries))
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = data
	}
	return files
}

func assertReconciliationRefusedUnchanged(t *testing.T, root string, identity Identity) {
	t.Helper()
	before := reconciliationFixtureBytes(t, root)
	for _, readOnly := range []bool{true, false} {
		repository, err := openRepository(reconciliationTestStorage{root: root}, identity, Options{}, readOnly)
		if err == nil {
			closeErr := repository.Close()
			t.Fatalf("invalid repository opened (readOnly=%v, close=%v)", readOnly, closeErr)
		}
		after := reconciliationFixtureBytes(t, root)
		if len(before) != len(after) {
			t.Fatalf("refusal changed repository artifacts (readOnly=%v)", readOnly)
		}
		for name, data := range before {
			if !bytes.Equal(data, after[name]) {
				t.Fatalf("refusal modified %s (readOnly=%v)", name, readOnly)
			}
		}
	}
}

func TestReconciliationSchema(t *testing.T) {
	identity := reconciliationTestIdentity()

	t.Run("fresh open and reopen creates singleton", func(t *testing.T) {
		root := reconciliationTestRoot(t)
		storage := reconciliationTestStorage{root: root}
		repository, err := openRepository(storage, identity, Options{}, false)
		if err != nil {
			t.Fatalf("open fresh repository: %v", err)
		}
		var version int
		var singleton int
		var lastSuccess any
		if err := repository.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
			t.Fatal(err)
		}
		if err := repository.db.QueryRow(`SELECT singleton,last_success_ns FROM reconciliation_success`).Scan(&singleton, &lastSuccess); err != nil {
			t.Fatal(err)
		}
		if version != repositorySchemaVersion || singleton != 1 || lastSuccess != nil {
			t.Fatalf("fresh schema version/singleton/timestamp = %d/%d/%v", version, singleton, lastSuccess)
		}
		var journalMode string
		var synchronous int
		if err := repository.db.QueryRow(`PRAGMA journal_mode`).Scan(&journalMode); err != nil {
			t.Fatal(err)
		}
		if err := repository.db.QueryRow(`PRAGMA synchronous`).Scan(&synchronous); err != nil {
			t.Fatal(err)
		}
		if journalMode != "delete" || synchronous != 2 {
			t.Fatalf("durability mode = %s/%d, want delete/2", journalMode, synchronous)
		}
		if err := repository.Close(); err != nil {
			t.Fatal(err)
		}
		repository, err = openRepository(storage, identity, Options{}, false)
		if err != nil {
			t.Fatalf("reopen fresh repository: %v", err)
		}
		if err := repository.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("valid v9 is inspectable without changing bytes", func(t *testing.T) {
		root := reconciliationTestRoot(t)
		makeReconciliationV9(t, root, true)
		indexPath := filepath.Join(root, "control", "index.sqlite")
		before, err := os.ReadFile(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		repository, err := openRepository(reconciliationTestStorage{root: root}, identity, Options{}, true)
		if err != nil {
			t.Fatalf("inspect schema 9 repository: %v", err)
		}
		if err := repository.Close(); err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(before) != string(after) {
			t.Fatal("read-only schema 9 inspection changed database bytes")
		}
	})

	t.Run("v9 upgrade preserves records and is repeatable", func(t *testing.T) {
		root := reconciliationTestRoot(t)
		makeReconciliationV9(t, root, true)
		storage := reconciliationTestStorage{root: root}
		repository, err := openRepository(storage, identity, Options{}, false)
		if err != nil {
			t.Fatalf("upgrade schema 9 repository: %v", err)
		}
		var version int
		var entryCount, scanCount, checkpointCount, repairCount int
		var lastSuccess any
		if err := repository.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
			t.Fatal(err)
		}
		if err := repository.db.QueryRow(`SELECT last_success_ns FROM reconciliation_success WHERE singleton=1`).Scan(&lastSuccess); err != nil {
			t.Fatal(err)
		}
		if lastSuccess != nil {
			t.Fatalf("upgrade invented success history: %v", lastSuccess)
		}
		for query, target := range map[string]*int{
			`SELECT count(*) FROM entries WHERE path='saved.txt' AND remote_id='rid' AND digest=zeroblob(32)`: &entryCount,
			`SELECT count(*) FROM scans WHERE id=4 AND prefix='docs'`:                                         &scanCount,
			`SELECT count(*) FROM checkpoints WHERE path='saved.txt' AND artifact_ref='artifact'`:             &checkpointCount,
			`SELECT count(*) FROM audit_repairs WHERE path='saved.txt'`:                                       &repairCount,
		} {
			if err := repository.db.QueryRow(query).Scan(target); err != nil {
				t.Fatal(err)
			}
		}
		if version != repositorySchemaVersion || entryCount != 1 || scanCount != 1 || checkpointCount != 1 || repairCount != 1 {
			t.Fatalf("post-upgrade state version=%d records=%d/%d/%d/%d", version, entryCount, scanCount, checkpointCount, repairCount)
		}
		if err := repository.Close(); err != nil {
			t.Fatal(err)
		}
		repository, err = openRepository(storage, identity, Options{}, false)
		if err != nil {
			t.Fatalf("reopen upgraded repository: %v", err)
		}
		if err := repository.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("invalid binding and schema are refused unchanged", func(t *testing.T) {
		tests := []struct {
			name     string
			mutate   func(*sql.DB) error
			identity Identity
		}{
			{name: "application id", mutate: func(db *sql.DB) error {
				_, err := db.Exec(`PRAGMA application_id=1234`)
				return err
			}, identity: identity},
			{name: "unsupported version", mutate: func(db *sql.DB) error {
				_, err := db.Exec(`PRAGMA user_version=8`)
				return err
			}, identity: identity},
			{name: "identity", mutate: func(db *sql.DB) error { return nil }, identity: Identity{
				MirrorID: "AAAAAAAAAAAAAAAAAAAAAA", SourceURL: "https://other.example.test",
				Account: "account", RemoteRoot: "/remote", PolicyVersion: 1, PolicyGeneration: 7,
			}},
			{name: "missing legacy index", mutate: func(db *sql.DB) error {
				_, err := db.Exec(`DROP INDEX scans_prefix_generation`)
				return err
			}, identity: identity},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				root := reconciliationTestRoot(t)
				makeReconciliationV9(t, root, true)
				db := openFixtureDB(t, root)
				if err := test.mutate(db); err != nil {
					_ = db.Close()
					t.Fatal(err)
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
				assertReconciliationRefusedUnchanged(t, root, test.identity)
			})
		}
	})

	t.Run("unversioned user objects are refused unchanged", func(t *testing.T) {
		root := reconciliationTestRoot(t)
		db := openFixtureDB(t, root)
		if _, err := db.Exec(`CREATE TABLE sqliteXextra(value TEXT)`); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(root, "control", "index.sqlite"), 0o600); err != nil {
			t.Fatal(err)
		}

		before := reconciliationFixtureBytes(t, root)
		storage := reconciliationTestStorage{root: root}
		for _, readOnly := range []bool{true, false} {
			repository, err := openRepository(storage, identity, Options{}, readOnly)
			if err == nil {
				closeErr := repository.Close()
				t.Fatalf("unversioned database opened (readOnly=%v, close=%v)", readOnly, closeErr)
			}
			if !readOnly && !strings.Contains(err.Error(), "unversioned non-empty SQLite state is not rewritten") {
				t.Fatalf("unversioned database refusal (readOnly=%v): %v", readOnly, err)
			}
			after := reconciliationFixtureBytes(t, root)
			if len(before) != len(after) {
				t.Fatalf("refusal changed repository artifacts (readOnly=%v)", readOnly)
			}
			for name, data := range before {
				if !bytes.Equal(data, after[name]) {
					t.Fatalf("refusal modified %s (readOnly=%v)", name, readOnly)
				}
			}
		}
	})

	t.Run("same column names are not sufficient legacy shape", func(t *testing.T) {
		tests := []struct{ name, old, replacement string }{
			{"declared type", "remote_id TEXT NOT NULL", "remote_id BLOB NOT NULL"},
			{"nullability", "prefix TEXT NOT NULL", "prefix TEXT"},
			{"primary key", "id INTEGER PRIMARY KEY, prefix", "id INTEGER, prefix"},
			{"composite key order", "PRIMARY KEY(scan_id,path)", "PRIMARY KEY(path,scan_id)"},
			{"default", "bulk_hold INTEGER NOT NULL DEFAULT 0", "bulk_hold INTEGER NOT NULL DEFAULT 1"},
			{"check constraint", " CHECK(kind IN (1,2))", ""},
			{"rowid storage", " WITHOUT ROWID", ""},
			{"generated column", "remote_checksum TEXT NOT NULL, encrypted", "remote_checksum TEXT NOT NULL, extra TEXT GENERATED ALWAYS AS ('x') VIRTUAL, encrypted"},
			{"partial index", "ON scans(prefix,generation,id)", "ON scans(prefix,generation,id) WHERE state=1"},
			{"index owner", "ON scan_observations(scan_id,path)", "ON absence_candidates(scan_id,path)"},
			{"unique index", "CREATE INDEX scans_prefix_generation", "CREATE UNIQUE INDEX scans_prefix_generation"},
			{"index direction", "ON scans(prefix,generation,id)", "ON scans(prefix DESC,generation,id)"},
			{"index collation", "ON scans(prefix,generation,id)", "ON scans(prefix COLLATE NOCASE,generation,id)"},
			{"unexpected trigger", "PRAGMA user_version=9;", "PRAGMA user_version=9; CREATE TRIGGER extra AFTER INSERT ON scans BEGIN DELETE FROM work; END;"},
			{"unexpected table", "PRAGMA user_version=9;", "PRAGMA user_version=9; CREATE TABLE sqliteXextra(value);"},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				if !strings.Contains(reconciliationLegacyDDL, test.old) {
					t.Fatal("fixture mutation matched nothing")
				}
				root := reconciliationTestRoot(t)
				makeReconciliationV9(t, root, true, test.old, test.replacement)
				assertReconciliationRefusedUnchanged(t, root, identity)
			})
		}
	})

	t.Run("malformed reconciliation singleton refused unchanged", func(t *testing.T) {
		tests := []struct{ name, statement string }{
			{"missing table", `DROP TABLE reconciliation_success`},
			{"malformed table", `DROP TABLE reconciliation_success; CREATE TABLE reconciliation_success(singleton INTEGER, last_success_ns INTEGER); INSERT INTO reconciliation_success VALUES(1,NULL)`},
			{"missing", `DELETE FROM reconciliation_success`},
			{"extra", `INSERT INTO reconciliation_success VALUES(2,NULL)`},
			{"wrong singleton", `UPDATE reconciliation_success SET singleton=2`},
			{"zero", `UPDATE reconciliation_success SET last_success_ns=0`},
			{"negative", `UPDATE reconciliation_success SET last_success_ns=-1`},
			{"text", `UPDATE reconciliation_success SET last_success_ns='invalid'`},
			{"real", `UPDATE reconciliation_success SET last_success_ns=1.5`},
			{"blob", `UPDATE reconciliation_success SET last_success_ns=x'01'`},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				root := reconciliationTestRoot(t)
				repository, err := openRepository(reconciliationTestStorage{root: root}, identity, Options{}, false)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := repository.db.Exec(`PRAGMA ignore_check_constraints=ON; ` + test.statement); err != nil {
					_ = repository.Close()
					t.Fatal(err)
				}
				if err := repository.Close(); err != nil {
					t.Fatal(err)
				}
				assertReconciliationRefusedUnchanged(t, root, identity)
			})
		}
	})

	t.Run("known reconciliation singleton reopens for inspection and writes", func(t *testing.T) {
		root := reconciliationTestRoot(t)
		storage := reconciliationTestStorage{root: root}
		repository, err := openRepository(storage, identity, Options{}, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repository.db.Exec(`UPDATE reconciliation_success SET last_success_ns=123456789`); err != nil {
			_ = repository.Close()
			t.Fatal(err)
		}
		if err := repository.Close(); err != nil {
			t.Fatal(err)
		}
		for _, readOnly := range []bool{true, false} {
			repository, err := openRepository(storage, identity, Options{}, readOnly)
			if err != nil {
				t.Fatal(err)
			}
			var timestamp int64
			if err := repository.db.QueryRow(`SELECT last_success_ns FROM reconciliation_success`).Scan(&timestamp); err != nil {
				_ = repository.Close()
				t.Fatal(err)
			}
			if err := repository.Close(); err != nil {
				t.Fatal(err)
			}
			if timestamp != 123456789 {
				t.Fatalf("persisted timestamp changed to %d", timestamp)
			}
		}
	})
}
