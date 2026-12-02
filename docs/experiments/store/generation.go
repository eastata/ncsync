package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"time"
)

const generationBatch = 128

type syntheticEntry struct {
	id, parent, kind, size, generation, due, flags, mtime int64
	name, etag, digest, remoteID                          string
}

func sourceEntry(i, small int) syntheticEntry {
	e := syntheticEntry{
		id:         int64(i + 1),
		parent:     int64(1 + i%20000),
		kind:       1,
		size:       int64(4096 + i%8192),
		name:       fmt.Sprintf("item-%08d-%s", i, strings.Repeat("x", 24+(i%48))),
		etag:       fmt.Sprintf("etag-%016x", i),
		digest:     fmt.Sprintf("%064x", i),
		generation: int64(i % 3),
		due:        int64(i % 10000),
		flags:      int64(i % 8),
		mtime:      int64(1700000000 + i),
		remoteID:   fmt.Sprintf("remote-%016x", i),
	}
	if i < 20000 {
		e.kind, e.size, e.parent = 0, 0, int64((i+3)/4)
	} else if i >= 20000+small {
		e.size = 4 << 30
	}
	return e
}

func releaseGenerationCache(path string, syncWrites bool) {
	flags := os.O_RDONLY
	if syncWrites {
		flags = os.O_RDWR
	}
	f, err := os.OpenFile(path, flags, 0)
	must(err)
	if syncWrites {
		must(f.Sync())
	}
	must(dropFileCache(f))
	must(f.Close())
}

func insertSyntheticEntries(db *sql.DB, path string, total, small int) {
	for base := 0; base < total; base += generationBatch {
		tx, err := db.Begin()
		must(err)
		stmt, err := tx.Prepare(`INSERT INTO entries VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`)
		must(err)
		for i := base; i < base+generationBatch && i < total; i++ {
			e := sourceEntry(i, small)
			_, err = stmt.Exec(e.id, e.parent, e.name, e.kind, e.size, e.etag, e.digest, e.generation, e.due, e.flags, e.mtime, e.remoteID, e.remoteID)
			must(err)
		}
		must(stmt.Close())
		must(tx.Commit())
		releaseGenerationCache(path, true)
	}
}

func generationPragmas(db *sql.DB, cacheMiB int) {
	db.SetMaxOpenConns(1)
	exec(db, "PRAGMA journal_mode=DELETE")
	exec(db, "PRAGMA synchronous=FULL")
	exec(db, fmt.Sprintf("PRAGMA cache_size=-%d", cacheMiB*1024))
	exec(db, "PRAGMA mmap_size=0")
	exec(db, "PRAGMA temp_store=FILE")
	exec(db, "PRAGMA auto_vacuum=INCREMENTAL")
	exec(db, "PRAGMA max_page_count=65536")
	var pageSize int
	must(db.QueryRow("PRAGMA page_size").Scan(&pageSize))
	if pageSize != 4096 {
		log.Fatalf("unexpected generation page size %d", pageSize)
	}
}

func createGenerationTables(db *sql.DB, version int) {
	entry := `CREATE TABLE entries(id INTEGER PRIMARY KEY,parent INTEGER NOT NULL,name TEXT NOT NULL,kind INTEGER NOT NULL,size INTEGER NOT NULL,etag TEXT NOT NULL,digest TEXT NOT NULL,generation INTEGER NOT NULL,due INTEGER NOT NULL,flags INTEGER NOT NULL,mtime INTEGER NOT NULL,remote_id TEXT NOT NULL`
	if version >= 2 {
		entry += `,source_id TEXT NOT NULL`
	}
	entry += `)`
	exec(db, entry)
	exec(db, `CREATE TABLE observations(id INTEGER PRIMARY KEY,generation INTEGER NOT NULL,parent INTEGER NOT NULL,etag TEXT NOT NULL,size INTEGER NOT NULL,remote_id TEXT NOT NULL)`)
	exec(db, `CREATE TABLE work(id INTEGER PRIMARY KEY,class INTEGER NOT NULL,due INTEGER NOT NULL,generation INTEGER NOT NULL)`)
	exec(db, `CREATE TABLE candidates(id INTEGER PRIMARY KEY,first_seen INTEGER NOT NULL,generation INTEGER NOT NULL)`)
	exec(db, `CREATE TABLE intents(id INTEGER PRIMARY KEY,version INTEGER NOT NULL,payload TEXT NOT NULL)`)
	exec(db, `CREATE TABLE checkpoints(id INTEGER PRIMARY KEY,offset INTEGER NOT NULL,digest TEXT NOT NULL)`)
	exec(db, `CREATE TABLE schema_meta(version INTEGER NOT NULL)`)
	_, err := db.Exec(`INSERT INTO schema_meta(version) VALUES(?)`, version)
	must(err)
}

func createGenerationIndexes(db *sql.DB, path string) {
	for _, q := range []string{
		`CREATE UNIQUE INDEX names ON entries(parent,name)`,
		`CREATE INDEX entry_work ON entries(flags,due,id)`,
		`CREATE INDEX entry_generation ON entries(generation,id)`,
		`CREATE INDEX observations_parent ON observations(generation,parent,id)`,
		`CREATE INDEX work_due ON work(class,due,id)`,
	} {
		exec(db, q)
		releaseGenerationCache(path, true)
	}
}

func createGenerationDB(path string, version, cacheMiB int) *sql.DB {
	db, err := sql.Open("sqlite", path)
	must(err)
	generationPragmas(db, cacheMiB)
	createGenerationTables(db, version)
	return db
}

func copyEntries(src, dst *sql.DB, sourcePath, targetPath string, sourceVersion, targetVersion int) {
	selectColumns := `id,parent,name,kind,size,etag,digest,generation,due,flags,mtime,remote_id`
	if sourceVersion >= 2 {
		selectColumns += `,source_id`
	}
	insertColumns := `id,parent,name,kind,size,etag,digest,generation,due,flags,mtime,remote_id`
	placeholders := `?,?,?,?,?,?,?,?,?,?,?,?`
	if targetVersion >= 2 {
		insertColumns += `,source_id`
		placeholders += `,?`
	}
	for last := int64(0); ; {
		rows, err := src.Query(`SELECT `+selectColumns+` FROM entries WHERE id>? ORDER BY id LIMIT ?`, last, generationBatch)
		must(err)
		var page [][]any
		for rows.Next() {
			count := 12
			if sourceVersion >= 2 {
				count++
			}
			values := make([]any, count)
			pointers := make([]any, count)
			for i := range values {
				pointers[i] = &values[i]
			}
			must(rows.Scan(pointers...))
			last = values[0].(int64)
			if targetVersion >= 2 && sourceVersion == 1 {
				values = append(values, values[11])
			}
			page = append(page, values)
		}
		must(rows.Err())
		must(rows.Close())
		if len(page) == 0 {
			return
		}
		tx, err := dst.Begin()
		must(err)
		stmt, err := tx.Prepare(`INSERT INTO entries(` + insertColumns + `) VALUES(` + placeholders + `)`)
		must(err)
		for _, values := range page {
			_, err = stmt.Exec(values...)
			must(err)
		}
		must(stmt.Close())
		must(tx.Commit())
		releaseGenerationCache(sourcePath, false)
		releaseGenerationCache(targetPath, true)
	}
}

func copyTable(src, dst *sql.DB, sourcePath, targetPath, table, columns string) {
	for last := int64(0); ; {
		rows, err := src.Query(`SELECT `+columns+` FROM `+table+` WHERE id>? ORDER BY id LIMIT ?`, last, generationBatch)
		must(err)
		var page [][]any
		for rows.Next() {
			cols, err := rows.Columns()
			must(err)
			values := make([]any, len(cols))
			pointers := make([]any, len(cols))
			for i := range values {
				pointers[i] = &values[i]
			}
			must(rows.Scan(pointers...))
			last = values[0].(int64)
			page = append(page, values)
		}
		must(rows.Err())
		must(rows.Close())
		if len(page) == 0 {
			return
		}
		marks := strings.TrimSuffix(strings.Repeat("?,", len(strings.Split(columns, ","))), ",")
		tx, err := dst.Begin()
		must(err)
		stmt, err := tx.Prepare(`INSERT INTO ` + table + `(` + columns + `) VALUES(` + marks + `)`)
		must(err)
		for _, values := range page {
			_, err = stmt.Exec(values...)
			must(err)
		}
		must(stmt.Close())
		must(tx.Commit())
		releaseGenerationCache(sourcePath, false)
		releaseGenerationCache(targetPath, true)
	}
}

func copyGeneration(src, dst *sql.DB, sourcePath, targetPath string, sourceVersion, targetVersion int) {
	copyEntries(src, dst, sourcePath, targetPath, sourceVersion, targetVersion)
	for _, table := range []struct{ name, columns string }{
		{"observations", "id,generation,parent,etag,size,remote_id"},
		{"work", "id,class,due,generation"},
		{"candidates", "id,first_seen,generation"},
		{"intents", "id,version,payload"},
		{"checkpoints", "id,offset,digest"},
	} {
		copyTable(src, dst, sourcePath, targetPath, table.name, table.columns)
	}
	createGenerationIndexes(dst, targetPath)
}

func buildFromSourceFixture(path string, total, small, cacheMiB int) {
	db := createGenerationDB(path, 2, cacheMiB)
	insertSyntheticEntries(db, path, total, small)
	for base := 0; base < total; base += generationBatch {
		limit := base + generationBatch
		tx, err := db.Begin()
		must(err)
		for _, q := range []string{
			`INSERT INTO observations SELECT id,generation,parent,etag,size,remote_id FROM entries WHERE id>? AND id<=?`,
			`INSERT INTO work SELECT id,flags,due,generation FROM entries WHERE id>? AND id<=? AND id%10=0`,
			`INSERT INTO candidates SELECT id,mtime,generation FROM entries WHERE id>? AND id<=? AND id%40=0`,
		} {
			_, err = tx.Exec(q, base, limit)
			must(err)
		}
		must(tx.Commit())
		releaseGenerationCache(path, true)
	}
	createGenerationIndexes(db, path)
	must(db.Close())
	syncFileAndDirectory(path)
}

func generationFingerprint(db *sql.DB, path string, version int) string {
	h := sha256.New()
	enc := json.NewEncoder(h)
	entryColumns := `id,parent,name,kind,size,etag,digest,generation,due,flags,mtime,remote_id`
	if version >= 2 {
		entryColumns += `,source_id`
	}
	tables := []struct{ name, columns string }{
		{"entries", entryColumns},
		{"observations", "id,generation,parent,etag,size,remote_id"},
		{"work", "id,class,due,generation"},
		{"candidates", "id,first_seen,generation"},
		{"intents", "id,version,payload"},
		{"checkpoints", "id,offset,digest"},
	}
	for _, table := range tables {
		must(enc.Encode(table.name))
		rows, err := db.Query(`SELECT ` + table.columns + ` FROM ` + table.name + ` ORDER BY id`)
		must(err)
		cols, err := rows.Columns()
		must(err)
		values, pointers := make([]any, len(cols)), make([]any, len(cols))
		for i := range values {
			pointers[i] = &values[i]
		}
		for rows.Next() {
			must(rows.Scan(pointers...))
			must(enc.Encode(values))
		}
		must(rows.Err())
		must(rows.Close())
		releaseGenerationCache(path, false)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func verifyGeneration(path string, version, cacheMiB int) string {
	db, err := sql.Open("sqlite", path)
	must(err)
	generationPragmas(db, cacheMiB)
	var found int
	must(db.QueryRow(`SELECT version FROM schema_meta`).Scan(&found))
	if found != version {
		log.Fatalf("schema version %d in %s, want %d", found, path, version)
	}
	var check string
	must(db.QueryRow(`PRAGMA quick_check`).Scan(&check))
	if check != "ok" {
		log.Fatalf("quick_check %s: %s", path, check)
	}
	releaseGenerationCache(path, false)
	if version >= 2 {
		var mismatched int
		must(db.QueryRow(`SELECT count(*) FROM entries WHERE source_id<>remote_id`).Scan(&mismatched))
		if mismatched != 0 {
			log.Fatalf("source identity mismatch in %s: %d", path, mismatched)
		}
		releaseGenerationCache(path, false)
	}
	fingerprint := generationFingerprint(db, path, version)
	must(db.Close())
	return fingerprint
}

func fingerprintGeneration(path string, version, cacheMiB int) string {
	db, err := sql.Open("sqlite", path)
	must(err)
	generationPragmas(db, cacheMiB)
	fingerprint := generationFingerprint(db, path, version)
	must(db.Close())
	return fingerprint
}

func syncFileAndDirectory(path string) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	must(err)
	must(f.Sync())
	must(f.Close())
	syncDirectory(filepath.Dir(path))
}

func syncDirectory(path string) {
	dir, err := os.Open(path)
	must(err)
	must(dir.Sync())
	must(dir.Close())
}

func writeGenerationPointer(dir, name string, syncParent bool) {
	if filepath.Base(name) != name || (name != "experiment.db" && name != "migration.db" && name != "rebuilt.db") {
		log.Fatalf("invalid generation name %q", name)
	}
	tmp := filepath.Join(dir, "active-generation.tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	must(err)
	_, err = f.WriteString(name + "\n")
	must(err)
	must(f.Sync())
	must(f.Close())
	must(os.Rename(tmp, filepath.Join(dir, "active-generation")))
	if syncParent {
		d, err := os.Open(dir)
		must(err)
		must(d.Sync())
		must(d.Close())
	}
}

func activeGeneration(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "active-generation"))
	must(err)
	name := strings.TrimSpace(string(data))
	if filepath.Base(name) != name || (name != "experiment.db" && name != "migration.db" && name != "rebuilt.db") {
		log.Fatalf("invalid active generation pointer %q", name)
	}
	return name
}

func crashChild(dir, name, phase string) {
	switch phase {
	case "before-publish":
		os.Exit(71)
	case "after-rename":
		writeGenerationPointer(dir, name, false)
		os.Exit(72) // Abrupt process exit before syncing the parent directory.
	default:
		log.Fatalf("unknown crash phase %q", phase)
	}
}

func runCrashChild(dir, name, phase string, wantExit int) {
	executable, err := os.Executable()
	must(err)
	cmd := osexec.Command(executable, "-crash-dir="+dir, "-crash-name="+name, "-crash-phase="+phase)
	err = cmd.Run()
	var exitErr *osexec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != wantExit {
		log.Fatalf("crash child phase %s: got %v, want exit %d", phase, err, wantExit)
	}
	fmt.Printf("process_exit phase=%s exit=%d\n", phase, wantExit)
}

func recoverGeneration(dir string, versions map[string]int, cacheMiB int) string {
	active := activeGeneration(dir)
	version, ok := versions[active]
	if !ok {
		log.Fatalf("no recovery contract for active generation %q", active)
	}
	path := filepath.Join(dir, active)
	_ = verifyGeneration(path, version, cacheMiB)
	// A process may have exited after rename but before the directory barrier.
	syncDirectory(dir)
	fmt.Printf("recovery selected=%s schema_version=%d integrity=ok\n", active, version)
	return active
}

func migrateGeneration(src *sql.DB, sourcePath, targetPath string, sourceVersion, targetVersion, cacheMiB int) {
	dst := createGenerationDB(targetPath, targetVersion, cacheMiB)
	copyGeneration(src, dst, sourcePath, targetPath, sourceVersion, targetVersion)
	must(dst.Close())
	syncFileAndDirectory(targetPath)
	oldFingerprint := generationFingerprint(src, sourcePath, sourceVersion)
	_ = verifyGeneration(targetPath, targetVersion, cacheMiB)
	newFingerprint := fingerprintGeneration(targetPath, sourceVersion, cacheMiB)
	if oldFingerprint != newFingerprint {
		log.Fatal("migration semantic fingerprint mismatch")
	}
	sourceInfo, err := os.Stat(sourcePath)
	must(err)
	targetInfo, err := os.Stat(targetPath)
	must(err)
	fmt.Printf("migration source=%s source_bytes=%d target=%s target_bytes=%d source_schema=%d target_schema=%d rows_fingerprint=%s\n", filepath.Base(sourcePath), sourceInfo.Size(), filepath.Base(targetPath), targetInfo.Size(), sourceVersion, targetVersion, newFingerprint)
}

func runGeneration(db *sql.DB, sourcePath, dir string, total, small, cacheMiB int, start time.Time) {
	migrationPath := filepath.Join(dir, "migration.db")
	rebuiltPath := filepath.Join(dir, "rebuilt.db")
	writeGenerationPointer(dir, filepath.Base(sourcePath), true)

	// Version 1 -> 2 adds a source identity column while copying every state table
	// in bounded transactions. The old generation remains readable throughout.
	migrateGeneration(db, sourcePath, migrationPath, 1, 2, cacheMiB)
	must(db.Close())
	runCrashChild(dir, "migration.db", "after-rename", 72)
	if active := recoverGeneration(dir, map[string]int{"experiment.db": 1, "migration.db": 2}, cacheMiB); active != "migration.db" {
		log.Fatalf("migration recovery selected %s", active)
	}
	if err := os.Remove(sourcePath); err != nil {
		must(err)
	}

	// Rebuild a clean version-2 index from an independent deterministic source
	// fixture; do not copy completion markers or rows from the old index.
	buildFromSourceFixture(rebuiltPath, total, small, cacheMiB)
	currentFP := verifyGeneration(migrationPath, 2, cacheMiB)
	rebuiltFP := verifyGeneration(rebuiltPath, 2, cacheMiB)
	if currentFP != rebuiltFP {
		log.Fatal("source rebuild semantic fingerprint mismatch")
	}
	info, err := os.Stat(rebuiltPath)
	must(err)
	fmt.Printf("source_rebuild file=%s bytes=%d rows_fingerprint=%s\n", filepath.Base(rebuiltPath), info.Size(), rebuiltFP)

	// A prepared generation without a pointer change is rolled back on restart.
	runCrashChild(dir, "rebuilt.db", "before-publish", 71)
	if active := recoverGeneration(dir, map[string]int{"migration.db": 2, "rebuilt.db": 2}, cacheMiB); active != "migration.db" {
		log.Fatalf("pre-publication recovery selected %s", active)
	}
	runCrashChild(dir, "rebuilt.db", "after-rename", 72)
	if active := recoverGeneration(dir, map[string]int{"migration.db": 2, "rebuilt.db": 2}, cacheMiB); active != "rebuilt.db" {
		log.Fatalf("post-publication recovery selected %s", active)
	}
	if active := activeGeneration(dir); active != "rebuilt.db" {
		log.Fatalf("unexpected final active generation %s", active)
	}
	space(dir, rebuiltPath)
	report("generation-maintenance", start)
}
