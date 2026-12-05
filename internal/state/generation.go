package state

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/volume"
)

const (
	legacyGeneration     = "index.sqlite"
	v2Generation         = "index-v2.sqlite"
	v3Generation         = "index-v3.sqlite"
	v4Generation         = "index-v4.sqlite"
	v5Generation         = "index-v5.sqlite"
	v6Generation         = "index-v6.sqlite"
	v7Generation         = "index-v7.sqlite"
	v8Generation         = "index-v8.sqlite"
	rebuildGeneration    = "index-rebuild.sqlite"
	rebuildAlternate     = "index-rebuild-next.sqlite"
	activeFile           = "control/index.active"
	activeTempFile       = "control/index.active.tmp"
	maintenanceFile      = "control/index-maintenance.json"
	maintenanceTemp      = "control/index-maintenance.tmp"
	minimumReserveBytes  = int64(1 << 30)
	minimumReserveInodes = int64(16)
	maxGenerationBytes   = int64(256 << 20)
)

type activeRecord struct {
	Version    int    `json:"version"`
	Generation string `json:"generation"`
}

type maintenanceRecord struct {
	Version   int    `json:"version"`
	Operation string `json:"operation"`
	From      string `json:"from"`
	To        string `json:"to"`
	MirrorID  string `json:"mirror_id"`
}

// ObservationPage is a bounded, source-derived page for rebuilding an index.
// The caller returns complete=true only after the full validated source scan has
// ended. Pages must be strictly lexicographically ordered across calls.
type ObservationPage func(ctx context.Context, after *string, limit int) (entries []Entry, complete bool, err error)

// CompactionResult reports one bounded incremental-vacuum batch.
type CompactionResult struct {
	PagesBefore int64
	PagesAfter  int64
	PagesFreed  int64
}

func sqliteDatabaseNames() []string {
	return []string{sqliteDatabaseName, "ncsync-index-v2.sqlite", "ncsync-index-v3.sqlite", "ncsync-index-v4.sqlite", "ncsync-index-v5.sqlite", "ncsync-index-v6.sqlite", "ncsync-index-v7.sqlite", "ncsync-index-v8.sqlite", "ncsync-index-rebuild.sqlite", "ncsync-index-rebuild-next.sqlite"}
}

func validSQLiteName(name string) bool {
	for _, candidate := range sqliteDatabaseNames() {
		if name == candidate {
			return true
		}
	}
	return false
}

func validGenerationName(name string) bool {
	return name == legacyGeneration || name == v2Generation || name == v3Generation || name == v4Generation || name == v5Generation || name == v6Generation || name == v7Generation || name == v8Generation || name == rebuildGeneration || name == rebuildAlternate
}

func activeGeneration(storage storageAccess) (string, error) {
	data, exists, err := readControlFile(storage, activeFile, 512)
	if err != nil {
		return "", fmt.Errorf("read active state generation: %w", err)
	}
	if !exists {
		return legacyGeneration, nil
	}
	var record activeRecord
	if err := decodeStrict(data, &record); err != nil || record.Version != 1 || !validGenerationName(record.Generation) || record.Generation == legacyGeneration {
		return "", errors.Join(errors.New("active state generation pointer is invalid; refusing to guess"), err)
	}
	return record.Generation, nil
}

func readMaintenance(storage storageAccess) (maintenanceRecord, bool, error) {
	data, exists, err := readControlFile(storage, maintenanceFile, 1024)
	if err != nil || !exists {
		return maintenanceRecord{}, exists, err
	}
	var record maintenanceRecord
	if err := decodeStrict(data, &record); err != nil {
		return maintenanceRecord{}, true, errors.Join(errors.New("state maintenance record is invalid"), err)
	}
	if record.Version != 1 || (record.Operation != "migration" && record.Operation != "rebuild") || !validGenerationName(record.From) || !validGenerationName(record.To) || record.From == record.To || record.MirrorID == "" {
		return maintenanceRecord{}, true, errors.New("state maintenance record has unsupported identity or generation fields")
	}
	return record, true, nil
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("trailing data in state control record")
	}
	return nil
}

func readControlFile(storage storageAccess, name string, limit int64) ([]byte, bool, error) {
	file, err := storage.openFile(name, os.O_RDONLY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	info, statErr := file.Stat()
	if statErr != nil {
		return nil, true, errors.Join(statErr, file.Close())
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() < 0 || info.Size() > limit {
		return nil, true, errors.Join(errors.New("state control file is not a bounded private regular file"), file.Close())
	}
	data := make([]byte, info.Size())
	n, readErr := file.ReadAt(data, 0)
	closeErr := file.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return nil, true, errors.Join(readErr, closeErr)
	}
	if int64(n) != info.Size() {
		return nil, true, errors.Join(io.ErrUnexpectedEOF, closeErr)
	}
	return data, true, closeErr
}

func writeControlFile(storage storageAccess, path, temp string, data []byte) error {
	file, err := storage.openFile(temp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create state control temporary: %w", err)
	}
	if info, statErr := file.Stat(); statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return errors.Join(errors.New("state control temporary is not private regular storage"), statErr, file.Close())
	}
	n, writeErr := file.WriteAt(data, 0)
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	syncErr := error(nil)
	if writeErr == nil {
		syncErr = file.Sync()
	}
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return fmt.Errorf("write and sync state control temporary: %w", err)
	}
	if err := storage.rename(temp, path); err != nil {
		return fmt.Errorf("publish state control file: %w", err)
	}
	if err := storage.syncDirectory("control"); err != nil {
		return fmt.Errorf("sync state control directory: %w", err)
	}
	return storage.revalidate()
}

func writeMaintenance(storage storageAccess, record maintenanceRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return writeControlFile(storage, maintenanceFile, maintenanceTemp, append(data, '\n'))
}

func writeActiveGeneration(storage storageAccess, name string) error {
	if !validGenerationName(name) || name == legacyGeneration {
		return errors.New("cannot publish unsupported state generation")
	}
	data, err := json.Marshal(activeRecord{Version: 1, Generation: name})
	if err != nil {
		return err
	}
	return writeControlFile(storage, activeFile, activeTempFile, append(data, '\n'))
}

func removeControlFile(storage storageAccess, name string) error {
	file, err := storage.openFile(name, os.O_RDONLY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	info, statErr := file.Stat()
	closeErr := file.Close()
	if err := errors.Join(statErr, closeErr); err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("refusing to remove a non-private state control artifact")
	}
	if err := storage.remove(name); err != nil {
		return err
	}
	return storage.syncDirectory("control")
}

func removeGeneration(storage storageAccess, name string) error {
	base := strings.TrimPrefix(name, "index")
	if name == legacyGeneration {
		base = ".sqlite"
	}
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		if err := removeControlFile(storage, "control/index"+base+suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove inactive state generation artifact: %w", err)
		}
	}
	return nil
}

func generationExists(storage storageAccess, name string) (bool, error) {
	path := "control/" + name
	file, err := storage.openFile(path, os.O_RDONLY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	info, statErr := file.Stat()
	closeErr := file.Close()
	if err := errors.Join(statErr, closeErr); err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return false, errors.New("state generation is not a private regular file")
	}
	return true, nil
}

func generationInfo(storage storageAccess, name string) (fs.FileInfo, error) {
	if !validGenerationName(name) {
		return nil, errors.New("state generation name is invalid")
	}
	file, err := storage.openFile("control/"+name, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	info, statErr := file.Stat()
	closeErr := file.Close()
	if err := errors.Join(statErr, closeErr); err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("state generation is not a private regular file")
	}
	return info, nil
}

func ensureNoStateArtifacts(storage storageAccess) error {
	for _, name := range []string{activeFile, activeTempFile, maintenanceFile, maintenanceTemp} {
		_, exists, err := readControlFile(storage, name, 1024)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("state artifact %q already exists; refusing first-index initialization", name)
		}
	}
	for _, name := range []string{legacyGeneration, v2Generation, v3Generation, v4Generation, v5Generation, v6Generation, v7Generation, v8Generation, rebuildGeneration, rebuildAlternate} {
		base := "control/" + name
		for _, artifact := range []string{base, base + "-journal", base + "-wal", base + "-shm"} {
			file, err := storage.openFile(artifact, os.O_RDONLY, 0)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if err := file.Close(); err != nil {
				return err
			}
			return fmt.Errorf("state artifact %q already exists; refusing first-index initialization", artifact)
		}
	}
	return nil
}

func prepareMaintenance(storage storageAccess, identity Identity) error {
	record, exists, err := readMaintenance(storage)
	if err != nil || !exists {
		return err
	}
	if record.MirrorID != identity.MirrorID {
		return errors.New("state maintenance marker belongs to a different mirror identity")
	}
	active, err := activeGeneration(storage)
	if err != nil {
		return err
	}
	switch active {
	case record.From:
		// A candidate may be discarded only while the source generation is
		// still independently usable. If it is missing, corrupt or incompatible,
		// preserve both names and require the explicit source-rebuild path.
		exists, err := generationExists(storage, record.From)
		if err != nil {
			return err
		}
		if !exists {
			return errors.New("interrupted maintenance source is missing; preserving candidate and blocking automatic initialization")
		}
		source, err := openRepositoryAt(storage, identity, Options{}, record.From)
		if err != nil {
			return fmt.Errorf("interrupted maintenance source is not usable; preserving candidate: %w", err)
		}
		validationErr := quickCheck(source.db)
		closeErr := source.Close()
		if err := errors.Join(validationErr, closeErr); err != nil {
			return fmt.Errorf("interrupted maintenance source failed validation; preserving candidate: %w", err)
		}
		// No pointer switch happened and a usable source remains. The named
		// target is owned by the durable maintenance intent and can be discarded.
		if err := removeGeneration(storage, record.To); err != nil {
			return err
		}
		return removeControlFile(storage, maintenanceFile)
	case record.To:
		// The process may have died after pointer rename but before the parent
		// directory barrier. Make the observed choice durable before proceeding.
		if err := storage.revalidate(); err != nil {
			return err
		}
		return storage.syncDirectory("control")
	default:
		return errors.New("active generation contradicts the durable maintenance record")
	}
}

func finishPublishedMaintenance(repository *Repository) error {
	record, exists, err := readMaintenance(repository.access)
	if err != nil || !exists {
		return err
	}
	if record.MirrorID != repository.identity.MirrorID || record.To != repository.name {
		return errors.New("published generation contradicts the maintenance record")
	}
	if err := quickCheck(repository.db); err != nil {
		return fmt.Errorf("validate published SQLite generation: %w", err)
	}
	if record.Operation == "migration" {
		if err := removeGeneration(repository.access, record.From); err != nil {
			return err
		}
	}
	return removeControlFile(repository.access, maintenanceFile)
}

func checkGenerationReserve(storage storageAccess) error {
	capacity, err := storage.capacity()
	if err != nil {
		return fmt.Errorf("inspect verified volume maintenance reserve: %w", err)
	}
	if capacity.AvailableBytes < minimumReserveBytes || capacity.AvailableInodes < minimumReserveInodes {
		return fmt.Errorf("state generation maintenance needs at least %d free bytes and %d free inodes; available %d bytes and %d inodes", minimumReserveBytes, minimumReserveInodes, capacity.AvailableBytes, capacity.AvailableInodes)
	}
	return nil
}

// Migrate upgrades older schemas by building and validating each candidate beside
// the active file. The active pointer changes only after a candidate and its
// namespace have been synced; callers must quiesce repository operations.
func (r *Repository) Migrate(ctx context.Context) error {
	if err := r.ensureOpen(); err != nil {
		return err
	}
	if err := prepareMaintenance(r.access, r.identity); err != nil {
		return fmt.Errorf("recover interrupted migration before retry: %w", err)
	}
	version, err := schemaVersion(ctx, r.db)
	if err != nil {
		return err
	}
	if version == repositorySchemaVersion {
		return nil
	}
	if version == 2 {
		if err := r.migrateV2ToV3(ctx); err != nil {
			return err
		}
		return r.Migrate(ctx)
	}
	if version == 3 {
		if err := r.migrateV3ToV4(ctx); err != nil {
			return err
		}
		return r.Migrate(ctx)
	}
	if version == 4 {
		if err := r.migrateV4ToV5(ctx); err != nil {
			return err
		}
		return r.Migrate(ctx)
	}
	if version == 5 {
		if err := r.migrateV5ToV6(ctx); err != nil {
			return err
		}
		return r.Migrate(ctx)
	}
	if version == 6 {
		if err := r.migrateV6ToV7(ctx); err != nil {
			return err
		}
		return r.Migrate(ctx)
	}
	if version == 7 {
		if err := r.migrateV7ToV8(ctx); err != nil {
			return err
		}
		return r.Migrate(ctx)
	}
	if version != 1 || r.name != legacyGeneration {
		return fmt.Errorf("no supported migration from state schema %d generation %q", version, r.name)
	}
	if err := checkGenerationReserve(r.access); err != nil {
		return err
	}
	exists, err := generationExists(r.access, v2Generation)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("unowned v2 generation artifact exists; preserving it and blocking migration")
	}
	record := maintenanceRecord{Version: 1, Operation: "migration", From: r.name, To: v2Generation, MirrorID: r.identity.MirrorID}
	if err := writeMaintenance(r.access, record); err != nil {
		return err
	}

	if err := r.access.revalidate(); err != nil {
		return err
	}
	statement := "VACUUM INTO 'ncsync-index-v2.sqlite'"
	if _, err := r.db.ExecContext(ctx, statement); err != nil {
		return fmt.Errorf("copy schema v1 into a private migration generation: %w", errors.Join(err, r.storage.drainErrors()))
	}
	candidate, err := openRepositoryAt(r.access, r.identity, r.options, v2Generation)
	if err != nil {
		return fmt.Errorf("open migration candidate: %w", err)
	}
	var migrationErr error
	if _, err := candidate.db.ExecContext(ctx, "PRAGMA auto_vacuum=INCREMENTAL"); err != nil {
		migrationErr = fmt.Errorf("enable incremental page reclamation in candidate: %w", err)
	}
	if migrationErr == nil {
		if _, err := candidate.db.ExecContext(ctx, "VACUUM"); err != nil {
			migrationErr = fmt.Errorf("compact migrated generation: %w", err)
		}
	}
	if migrationErr == nil {
		if _, err := candidate.db.ExecContext(ctx, "PRAGMA user_version=2"); err != nil {
			migrationErr = fmt.Errorf("mark migrated state schema version: %w", err)
		}
	}
	if migrationErr == nil {
		version, err := schemaVersion(ctx, candidate.db)
		if err != nil || version != 2 {
			migrationErr = errors.Join(fmt.Errorf("migration candidate schema version is %d; want 2", version), err)
		}
	}
	if migrationErr == nil {
		if err := checkGenerationSize(candidate.db); err != nil {
			migrationErr = fmt.Errorf("migrated generation exceeds its configured envelope: %w", err)
		}
	}
	if migrationErr == nil {
		if err := quickCheck(candidate.db); err != nil {
			migrationErr = fmt.Errorf("check migrated generation: %w", err)
		}
	}
	if closeErr := candidate.Close(); closeErr != nil {
		migrationErr = errors.Join(migrationErr, closeErr)
	}
	if migrationErr != nil {
		return migrationErr
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if err := r.access.syncDirectory("control"); err != nil {
		return fmt.Errorf("sync migrated generation namespace: %w", err)
	}
	if err := writeActiveGeneration(r.access, v2Generation); err != nil {
		active, activeErr := activeGeneration(r.access)
		if active == v2Generation || activeErr != nil {
			return errors.Join(err, r.Close())
		}
		return err
	}
	if err := r.reopenActive(v2Generation); err != nil {
		return err
	}
	return r.Migrate(ctx)
}

// migrateV2ToV3 adds source size-certainty and checksum metadata in a private
// side-by-side generation. Existing zero-size observations are conservatively
// marked unknown because schema v2 did not distinguish missing length from an
// actual empty file.
func (r *Repository) migrateV2ToV3(ctx context.Context) error {
	if err := checkGenerationReserve(r.access); err != nil {
		return err
	}
	exists, err := generationExists(r.access, v3Generation)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("unowned v3 generation artifact exists; preserving it and blocking migration")
	}
	record := maintenanceRecord{Version: 1, Operation: "migration", From: r.name, To: v3Generation, MirrorID: r.identity.MirrorID}
	if err := writeMaintenance(r.access, record); err != nil {
		return err
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, "VACUUM INTO 'ncsync-index-v3.sqlite'"); err != nil {
		return fmt.Errorf("copy schema v2 into a private transfer-metadata generation: %w", errors.Join(err, r.storage.drainErrors()))
	}
	candidate, err := openRepositoryAt(r.access, r.identity, r.options, v3Generation)
	if err != nil {
		return fmt.Errorf("open transfer-metadata migration candidate: %w", err)
	}
	var migrationErr error
	statements := make([]string, 0, 7)
	for _, column := range []struct{ table, name, ddl string }{
		{"entries", "remote_size_known", `ALTER TABLE entries ADD COLUMN remote_size_known INTEGER NOT NULL DEFAULT 1 CHECK(remote_size_known IN (0,1))`},
		{"entries", "remote_checksum", `ALTER TABLE entries ADD COLUMN remote_checksum TEXT NOT NULL DEFAULT ''`},
		{"scan_observations", "remote_size_known", `ALTER TABLE scan_observations ADD COLUMN remote_size_known INTEGER NOT NULL DEFAULT 1 CHECK(remote_size_known IN (0,1))`},
		{"scan_observations", "remote_checksum", `ALTER TABLE scan_observations ADD COLUMN remote_checksum TEXT NOT NULL DEFAULT ''`},
	} {
		exists, err := hasColumn(ctx, candidate.db, column.table, column.name)
		if err != nil {
			migrationErr = err
			break
		}
		if !exists {
			statements = append(statements, column.ddl)
		}
	}
	if migrationErr == nil {
		statements = append(statements, `UPDATE entries SET remote_size_known=0 WHERE remote_size=0`,
			`UPDATE scan_observations SET remote_size_known=0 WHERE remote_size=0`, "PRAGMA user_version=3")
	}
	for _, statement := range statements {
		if _, err := candidate.db.ExecContext(ctx, statement); err != nil {
			migrationErr = fmt.Errorf("upgrade transfer metadata schema: %w", errors.Join(err, candidate.storage.drainErrors()))
			break
		}
	}
	if migrationErr == nil {
		version, err := schemaVersion(ctx, candidate.db)
		if err != nil || version != 3 {
			migrationErr = errors.Join(fmt.Errorf("migration candidate schema version is %d; want 3", version), err)
		}
	}
	if migrationErr == nil {
		if _, err := candidate.db.ExecContext(ctx, `SELECT path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,modified_ns,observed_ns,owned,digest FROM entries LIMIT 0`); err != nil {
			migrationErr = fmt.Errorf("verify migrated transfer metadata columns: %w", errors.Join(err, candidate.storage.drainErrors()))
		}
	}
	if migrationErr == nil {
		if err := checkGenerationSize(candidate.db); err != nil {
			migrationErr = fmt.Errorf("transfer-metadata generation exceeds its configured envelope: %w", err)
		}
	}
	if migrationErr == nil {
		if err := quickCheck(candidate.db); err != nil {
			migrationErr = fmt.Errorf("check transfer-metadata generation: %w", err)
		}
	}
	if closeErr := candidate.Close(); closeErr != nil {
		migrationErr = errors.Join(migrationErr, closeErr)
	}
	if migrationErr != nil {
		return migrationErr
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if err := r.access.syncDirectory("control"); err != nil {
		return fmt.Errorf("sync transfer-metadata generation namespace: %w", err)
	}
	if err := writeActiveGeneration(r.access, v3Generation); err != nil {
		active, activeErr := activeGeneration(r.access)
		if active == v3Generation || activeErr != nil {
			return errors.Join(err, r.Close())
		}
		return err
	}
	return r.reopenActive(v3Generation)
}

// migrateV3ToV4 persists the delayed/bulk deletion hold fields and the current
// enable/generation state in a validated side-by-side repository generation.
func (r *Repository) migrateV3ToV4(ctx context.Context) error {
	if err := checkGenerationReserve(r.access); err != nil {
		return err
	}
	exists, err := generationExists(r.access, v4Generation)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("unowned v4 generation artifact exists; preserving it and blocking migration")
	}
	record := maintenanceRecord{Version: 1, Operation: "migration", From: r.name, To: v4Generation, MirrorID: r.identity.MirrorID}
	if err := writeMaintenance(r.access, record); err != nil {
		return err
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, "VACUUM INTO 'ncsync-index-v4.sqlite'"); err != nil {
		return fmt.Errorf("copy schema v3 into a deletion-policy generation: %w", errors.Join(err, r.storage.drainErrors()))
	}
	candidate, err := openRepositoryAt(r.access, r.identity, r.options, v4Generation)
	if err != nil {
		return fmt.Errorf("open deletion-policy migration candidate: %w", err)
	}
	var migrationErr error
	bulkColumn, err := hasColumn(ctx, candidate.db, "absence_candidates", "bulk_hold")
	if err != nil {
		migrationErr = err
	} else if !bulkColumn {
		if _, err := candidate.db.ExecContext(ctx, `ALTER TABLE absence_candidates ADD COLUMN bulk_hold INTEGER NOT NULL DEFAULT 0 CHECK(bulk_hold IN (0,1))`); err != nil {
			migrationErr = fmt.Errorf("add bulk-loss hold metadata: %w", errors.Join(err, candidate.storage.drainErrors()))
		}
	}
	if migrationErr == nil {
		deadlineColumn, err := hasColumn(ctx, candidate.db, "absence_candidates", "delete_after_ns")
		if err != nil {
			migrationErr = err
		} else if !deadlineColumn {
			if _, err := candidate.db.ExecContext(ctx, `ALTER TABLE absence_candidates ADD COLUMN delete_after_ns INTEGER NOT NULL DEFAULT 0`); err != nil {
				migrationErr = fmt.Errorf("add absence deadline metadata: %w", errors.Join(err, candidate.storage.drainErrors()))
			}
		}
	}
	if migrationErr == nil {
		var generation int64
		if err := candidate.db.QueryRowContext(ctx, `SELECT policy_generation FROM repository_identity WHERE singleton=1`).Scan(&generation); err != nil {
			migrationErr = fmt.Errorf("read migrated policy generation: %w", err)
		} else {
			var exists int
			if err := candidate.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='absence_policy'`).Scan(&exists); err != nil {
				migrationErr = fmt.Errorf("inspect absence policy table: %w", err)
			} else if exists == 0 {
				if _, err := candidate.db.ExecContext(ctx, `CREATE TABLE absence_policy (singleton INTEGER PRIMARY KEY CHECK(singleton=1), enabled INTEGER NOT NULL CHECK(enabled IN (0,1)), generation INTEGER NOT NULL CHECK(generation>=0))`); err != nil {
					migrationErr = fmt.Errorf("create persisted absence policy: %w", errors.Join(err, candidate.storage.drainErrors()))
				} else if _, err := candidate.db.ExecContext(ctx, `INSERT INTO absence_policy(singleton,enabled,generation) VALUES(1,0,?)`, generation); err != nil {
					migrationErr = fmt.Errorf("initialize migrated absence policy: %w", errors.Join(err, candidate.storage.drainErrors()))
				}
			}
		}
	}
	if migrationErr == nil {
		if _, err := candidate.db.ExecContext(ctx, `UPDATE absence_candidates SET delete_after_ns=first_seen_ns+?`, int64(24*time.Hour)); err != nil {
			migrationErr = fmt.Errorf("initialize migrated absence deadlines: %w", errors.Join(err, candidate.storage.drainErrors()))
		}
	}
	if migrationErr == nil {
		if _, err := candidate.db.ExecContext(ctx, "PRAGMA user_version=4"); err != nil {
			migrationErr = fmt.Errorf("mark deletion-policy schema version: %w", err)
		}
	}
	if migrationErr == nil {
		version, err := schemaVersion(ctx, candidate.db)
		if err != nil || version != 4 {
			migrationErr = errors.Join(fmt.Errorf("migration candidate schema version is %d; want 4", version), err)
		}
	}
	if migrationErr == nil {
		connection, err := candidate.db.Conn(ctx)
		if err != nil {
			migrationErr = err
		} else {
			migrationErr = checkSchema(ctx, connection, 4)
			migrationErr = errors.Join(migrationErr, connection.Close())
		}
	}
	if migrationErr == nil {
		if err := checkGenerationSize(candidate.db); err != nil {
			migrationErr = fmt.Errorf("deletion-policy generation exceeds its configured envelope: %w", err)
		}
	}
	if migrationErr == nil {
		if err := quickCheck(candidate.db); err != nil {
			migrationErr = fmt.Errorf("check deletion-policy generation: %w", err)
		}
	}
	if closeErr := candidate.Close(); closeErr != nil {
		migrationErr = errors.Join(migrationErr, closeErr)
	}
	if migrationErr != nil {
		return migrationErr
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if err := r.access.syncDirectory("control"); err != nil {
		return fmt.Errorf("sync deletion-policy generation namespace: %w", err)
	}
	if err := writeActiveGeneration(r.access, v4Generation); err != nil {
		active, activeErr := activeGeneration(r.access)
		if active == v4Generation || activeErr != nil {
			return errors.Join(err, r.Close())
		}
		return err
	}
	return r.reopenActive(v4Generation)
}

// migrateV4ToV5 persists Nextcloud encryption exclusions with each complete
// observation. Excluded work stays durable and prevents the affected scope from
// being reported complete until a later listing shows that it is accessible.
func (r *Repository) migrateV4ToV5(ctx context.Context) error {
	if err := checkGenerationReserve(r.access); err != nil {
		return err
	}
	exists, err := generationExists(r.access, v5Generation)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("unowned v5 generation artifact exists; preserving it and blocking migration")
	}
	record := maintenanceRecord{Version: 1, Operation: "migration", From: r.name, To: v5Generation, MirrorID: r.identity.MirrorID}
	if err := writeMaintenance(r.access, record); err != nil {
		return err
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, "VACUUM INTO 'ncsync-index-v5.sqlite'"); err != nil {
		return fmt.Errorf("copy schema v4 into an encryption-coverage generation: %w", errors.Join(err, r.storage.drainErrors()))
	}
	candidate, err := openRepositoryAt(r.access, r.identity, r.options, v5Generation)
	if err != nil {
		return fmt.Errorf("open encryption-coverage migration candidate: %w", err)
	}
	var migrationErr error
	for _, column := range []struct{ table, name string }{{"entries", "encrypted"}, {"scan_observations", "encrypted"}} {
		exists, err := hasColumn(ctx, candidate.db, column.table, column.name)
		if err != nil {
			migrationErr = err
			break
		}
		if exists {
			continue
		}
		statement := fmt.Sprintf("ALTER TABLE %s ADD COLUMN encrypted INTEGER NOT NULL DEFAULT 0 CHECK(encrypted IN (0,1))", column.table)
		if _, err := candidate.db.ExecContext(ctx, statement); err != nil {
			migrationErr = fmt.Errorf("add encrypted coverage metadata: %w", errors.Join(err, candidate.storage.drainErrors()))
			break
		}
	}
	if migrationErr == nil {
		if _, err := candidate.db.ExecContext(ctx, "PRAGMA user_version=5"); err != nil {
			migrationErr = fmt.Errorf("mark encryption-coverage schema version: %w", err)
		}
	}
	if migrationErr == nil {
		version, err := schemaVersion(ctx, candidate.db)
		if err != nil || version != 5 {
			migrationErr = errors.Join(fmt.Errorf("migration candidate schema version is %d; want 5", version), err)
		}
	}
	if migrationErr == nil {
		connection, err := candidate.db.Conn(ctx)
		if err != nil {
			migrationErr = err
		} else {
			migrationErr = checkSchema(ctx, connection, 5)
			migrationErr = errors.Join(migrationErr, connection.Close())
		}
	}
	if migrationErr == nil {
		migrationErr = checkGenerationSize(candidate.db)
	}
	if migrationErr == nil {
		migrationErr = quickCheck(candidate.db)
	}
	if closeErr := candidate.Close(); closeErr != nil {
		migrationErr = errors.Join(migrationErr, closeErr)
	}
	if migrationErr != nil {
		return migrationErr
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if err := r.access.syncDirectory("control"); err != nil {
		return fmt.Errorf("sync encryption-coverage generation namespace: %w", err)
	}
	if err := writeActiveGeneration(r.access, v5Generation); err != nil {
		active, activeErr := activeGeneration(r.access)
		if active == v5Generation || activeErr != nil {
			return errors.Join(err, r.Close())
		}
		return err
	}
	return r.reopenActive(v5Generation)
}

// migrateV5ToV6 adds independent durable local-scrub and remote-audit cursors
// in a validated side-by-side generation. Existing content ownership and
// publication evidence are copied unchanged.
func (r *Repository) migrateV5ToV6(ctx context.Context) error {
	if err := checkGenerationReserve(r.access); err != nil {
		return err
	}
	exists, err := generationExists(r.access, v6Generation)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("unowned v6 generation artifact exists; preserving it and blocking migration")
	}
	record := maintenanceRecord{Version: 1, Operation: "migration", From: r.name, To: v6Generation, MirrorID: r.identity.MirrorID}
	if err := writeMaintenance(r.access, record); err != nil {
		return err
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, "VACUUM INTO 'ncsync-index-v6.sqlite'"); err != nil {
		return fmt.Errorf("copy schema v5 into an independent-audit generation: %w", errors.Join(err, r.storage.drainErrors()))
	}
	candidate, err := openRepositoryAt(r.access, r.identity, r.options, v6Generation)
	if err != nil {
		return fmt.Errorf("open independent-audit migration candidate: %w", err)
	}
	var migrationErr error
	statements := []string{
		`CREATE TABLE IF NOT EXISTS audit_progress (kind INTEGER PRIMARY KEY CHECK(kind IN (1,2)), cursor TEXT NOT NULL, cursor_valid INTEGER NOT NULL CHECK(cursor_valid IN (0,1)), cycle_started_ns INTEGER NOT NULL, cycle_seen INTEGER NOT NULL CHECK(cycle_seen>=0), cycle_missed INTEGER NOT NULL CHECK(cycle_missed>=0), last_complete_ns INTEGER NOT NULL, last_missed INTEGER NOT NULL CHECK(last_missed>=0))`,
		`INSERT OR IGNORE INTO audit_progress(kind,cursor,cursor_valid,cycle_started_ns,cycle_seen,cycle_missed,last_complete_ns,last_missed) VALUES(1,'',0,0,0,0,0,0),(2,'',0,0,0,0,0,0)`,
		`CREATE TABLE IF NOT EXISTS audit_repairs (path TEXT PRIMARY KEY, detected_ns INTEGER NOT NULL CHECK(detected_ns>=0)) WITHOUT ROWID`,
		`PRAGMA user_version=6`,
	}
	for _, statement := range statements {
		if _, err := candidate.db.ExecContext(ctx, statement); err != nil {
			migrationErr = fmt.Errorf("add durable independent-audit state: %w", errors.Join(err, candidate.storage.drainErrors()))
			break
		}
	}
	if migrationErr == nil {
		connection, err := candidate.db.Conn(ctx)
		if err != nil {
			migrationErr = err
		} else {
			migrationErr = checkSchema(ctx, connection, 6)
			migrationErr = errors.Join(migrationErr, connection.Close())
		}
	}
	if migrationErr == nil {
		migrationErr = checkGenerationSize(candidate.db)
	}
	if migrationErr == nil {
		migrationErr = quickCheck(candidate.db)
	}
	if closeErr := candidate.Close(); closeErr != nil {
		migrationErr = errors.Join(migrationErr, closeErr)
	}
	if migrationErr != nil {
		return migrationErr
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if err := r.access.syncDirectory("control"); err != nil {
		return fmt.Errorf("sync independent-audit generation namespace: %w", err)
	}
	if err := writeActiveGeneration(r.access, v6Generation); err != nil {
		active, activeErr := activeGeneration(r.access)
		if active == v6Generation || activeErr != nil {
			return errors.Join(err, r.Close())
		}
		return err
	}
	return r.reopenActive(v6Generation)
}

// migrateV6ToV7 adds a durable last-progress age to transfer checkpoints. Old
// checkpoints receive a fresh grace period because their age cannot be proven.
func (r *Repository) migrateV6ToV7(ctx context.Context) error {
	if err := checkGenerationReserve(r.access); err != nil {
		return err
	}
	exists, err := generationExists(r.access, v7Generation)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("unowned v7 generation artifact exists; preserving it and blocking migration")
	}
	record := maintenanceRecord{Version: 1, Operation: "migration", From: r.name, To: v7Generation, MirrorID: r.identity.MirrorID}
	if err := writeMaintenance(r.access, record); err != nil {
		return err
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, "VACUUM INTO 'ncsync-index-v7.sqlite'"); err != nil {
		return fmt.Errorf("copy schema v6 into a checkpoint-reclamation generation: %w", errors.Join(err, r.storage.drainErrors()))
	}
	candidate, err := openRepositoryAt(r.access, r.identity, r.options, v7Generation)
	if err != nil {
		return fmt.Errorf("open checkpoint-reclamation migration candidate: %w", err)
	}
	var migrationErr error
	hasProgress, err := hasColumn(ctx, candidate.db, "checkpoints", "last_progress_ns")
	if err != nil {
		migrationErr = err
	} else if !hasProgress {
		if _, err := candidate.db.ExecContext(ctx, `ALTER TABLE checkpoints ADD COLUMN last_progress_ns INTEGER NOT NULL DEFAULT 0 CHECK(last_progress_ns>=0)`); err != nil {
			migrationErr = fmt.Errorf("add durable checkpoint progress timestamp: %w", errors.Join(err, candidate.storage.drainErrors()))
		}
	}
	if migrationErr == nil {
		// Use a migration-time grace period for historical checkpoints. A zero
		// timestamp is never interpreted as proof that recoverable work is old.
		if _, err := candidate.db.ExecContext(ctx, `UPDATE checkpoints SET last_progress_ns=? WHERE last_progress_ns=0`, time.Now().UnixNano()); err != nil {
			migrationErr = fmt.Errorf("initialize checkpoint reclamation grace period: %w", errors.Join(err, candidate.storage.drainErrors()))
		}
	}
	if migrationErr == nil {
		if _, err := candidate.db.ExecContext(ctx, "PRAGMA user_version=7"); err != nil {
			migrationErr = fmt.Errorf("mark checkpoint-reclamation schema version: %w", err)
		}
	}
	if migrationErr == nil {
		connection, err := candidate.db.Conn(ctx)
		if err != nil {
			migrationErr = err
		} else {
			migrationErr = checkSchema(ctx, connection, repositorySchemaVersion)
			migrationErr = errors.Join(migrationErr, connection.Close())
		}
	}
	if migrationErr == nil {
		migrationErr = checkGenerationSize(candidate.db)
	}
	if migrationErr == nil {
		migrationErr = quickCheck(candidate.db)
	}
	if closeErr := candidate.Close(); closeErr != nil {
		migrationErr = errors.Join(migrationErr, closeErr)
	}
	if migrationErr != nil {
		return migrationErr
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if err := r.access.syncDirectory("control"); err != nil {
		return fmt.Errorf("sync checkpoint-reclamation generation namespace: %w", err)
	}
	if err := writeActiveGeneration(r.access, v7Generation); err != nil {
		active, activeErr := activeGeneration(r.access)
		if active == v7Generation || activeErr != nil {
			return errors.Join(err, r.Close())
		}
		return err
	}
	return r.reopenActive(v7Generation)
}

// migrateV7ToV8 binds the previously dedicated-only repository identity to an
// explicit storage mode. Existing schema-7 indexes predate directory mode, so
// only a validated dedicated identity may inherit the mode during this upgrade.
func (r *Repository) migrateV7ToV8(ctx context.Context) error {
	if r.identity.Mode != config.StorageModeDedicated {
		return errors.New("schema-7 repository cannot be migrated as directory mode")
	}
	if err := checkGenerationReserve(r.access); err != nil {
		return err
	}
	exists, err := generationExists(r.access, v8Generation)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("unowned v8 generation artifact exists; preserving it and blocking migration")
	}
	record := maintenanceRecord{Version: 1, Operation: "migration", From: r.name, To: v8Generation, MirrorID: r.identity.MirrorID}
	if err := writeMaintenance(r.access, record); err != nil {
		return err
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, "VACUUM INTO 'ncsync-index-v8.sqlite'"); err != nil {
		return fmt.Errorf("copy schema v7 into a mode-tagged identity generation: %w", errors.Join(err, r.storage.drainErrors()))
	}
	candidate, err := openRepositoryAt(r.access, r.identity, r.options, v8Generation)
	if err != nil {
		return fmt.Errorf("open mode-tagged identity migration candidate: %w", err)
	}
	var migrationErr error
	hasMode, err := hasColumn(ctx, candidate.db, "repository_identity", "storage_mode")
	if err != nil {
		migrationErr = err
	} else if !hasMode {
		if _, err := candidate.db.ExecContext(ctx, `ALTER TABLE repository_identity ADD COLUMN storage_mode TEXT NOT NULL DEFAULT 'dedicated' CHECK(storage_mode IN ('dedicated','directory'))`); err != nil {
			migrationErr = fmt.Errorf("add mode-tagged repository identity: %w", errors.Join(err, candidate.storage.drainErrors()))
		}
	}
	if migrationErr == nil {
		var mode config.StorageMode
		if err := candidate.db.QueryRowContext(ctx, `SELECT storage_mode FROM repository_identity WHERE singleton=1`).Scan(&mode); err != nil {
			migrationErr = fmt.Errorf("read migrated repository storage mode: %w", err)
		} else if mode != config.StorageModeDedicated {
			migrationErr = errors.New("schema-7 repository identity is not dedicated; preserving the migration source")
		}
	}
	if migrationErr == nil {
		if _, err := candidate.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version=%d", modeTaggedIdentitySchemaVersion)); err != nil {
			migrationErr = fmt.Errorf("mark mode-tagged identity schema version: %w", err)
		}
	}
	if migrationErr == nil {
		connection, err := candidate.db.Conn(ctx)
		if err != nil {
			migrationErr = err
		} else {
			migrationErr = checkSchema(ctx, connection, repositorySchemaVersion)
			migrationErr = errors.Join(migrationErr, connection.Close())
		}
	}
	if migrationErr == nil {
		migrationErr = checkGenerationSize(candidate.db)
	}
	if migrationErr == nil {
		migrationErr = quickCheck(candidate.db)
	}
	if closeErr := candidate.Close(); closeErr != nil {
		migrationErr = errors.Join(migrationErr, closeErr)
	}
	if migrationErr != nil {
		return migrationErr
	}
	if err := r.access.revalidate(); err != nil {
		return err
	}
	if err := r.access.syncDirectory("control"); err != nil {
		return fmt.Errorf("sync mode-tagged identity generation namespace: %w", err)
	}
	if err := writeActiveGeneration(r.access, v8Generation); err != nil {
		active, activeErr := activeGeneration(r.access)
		if active == v8Generation || activeErr != nil {
			return errors.Join(err, r.Close())
		}
		return err
	}
	return r.reopenActive(v8Generation)
}

func hasColumn(ctx context.Context, db *sql.DB, table, column string) (found bool, retErr error) {
	if table != "entries" && table != "scan_observations" && table != "absence_candidates" && table != "checkpoints" && table != "repository_identity" {
		return false, errors.New("unsupported state table in schema migration")
	}
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return false, fmt.Errorf("inspect %s schema columns: %w", table, err)
	}
	defer func() { retErr = errors.Join(retErr, rows.Close()) }()
	for rows.Next() {
		var index, notNull, primaryKey int
		var name, dataType string
		var defaultValue any
		if err := rows.Scan(&index, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			return false, fmt.Errorf("read %s schema columns: %w", table, err)
		}
		if name == column {
			return true, rows.Err()
		}
	}
	return false, rows.Err()
}

// Compact reclaims at most maxPages SQLite pages using incremental auto-vacuum.
// It is restartable between batches and never creates a second whole-index copy.
func (r *Repository) Compact(ctx context.Context, maxPages int) (CompactionResult, error) {
	if err := r.ensureOpen(); err != nil {
		return CompactionResult{}, err
	}
	if maxPages < 1 || maxPages > 4096 {
		return CompactionResult{}, errors.New("incremental compaction batch must be between 1 and 4096 pages")
	}
	version, err := schemaVersion(ctx, r.db)
	if err != nil {
		return CompactionResult{}, err
	}
	if version != repositorySchemaVersion {
		return CompactionResult{}, fmt.Errorf("incremental compaction requires schema %d; migrate schema %d first", repositorySchemaVersion, version)
	}
	var mode int
	if err := r.db.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&mode); err != nil {
		return CompactionResult{}, errors.Join(fmt.Errorf("read SQLite reclamation mode: %w", err), r.storage.drainErrors())
	}
	if mode != 2 {
		return CompactionResult{}, errors.New("state generation is not configured for incremental page reclamation")
	}
	var result CompactionResult
	if err := r.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&result.PagesBefore); err != nil {
		return result, errors.Join(err, r.storage.drainErrors())
	}
	if _, err := r.db.ExecContext(ctx, fmt.Sprintf("PRAGMA incremental_vacuum(%d)", maxPages)); err != nil {
		return result, errors.Join(fmt.Errorf("reclaim bounded SQLite pages: %w", err), r.storage.drainErrors())
	}
	if err := r.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&result.PagesAfter); err != nil {
		return result, errors.Join(err, r.storage.drainErrors())
	}
	result.PagesFreed = result.PagesBefore - result.PagesAfter
	if result.PagesFreed < 0 {
		result.PagesFreed = 0
	}
	return result, r.storage.drainErrors()
}

// RebuildRepository constructs a clean v2 index from complete bounded source
// observations under the independently verified descriptor. The caller must
// quiesce and close other repository handles for this mirror. Rebuilt rows never
// inherit ownership, digests, absence candidates, checkpoints, work completion,
// or publication intents; mirror and control artifacts are not reclaimed.
func RebuildRepository(ctx context.Context, guard *volume.Guard, policyGeneration int64, source ObservationPage, options Options) (retErr error) {
	if guard == nil || source == nil {
		return errors.New("state rebuild requires a verified volume and bounded observation source")
	}
	if err := guard.Revalidate(); err != nil {
		return fmt.Errorf("revalidate volume before state rebuild: %w", err)
	}
	descriptor, err := guard.EnrolledMirror()
	if err != nil {
		return fmt.Errorf("read verified mirror identity before state rebuild: %w", err)
	}
	identity := identityFromEnrolledMirror(descriptor, policyGeneration)
	if err := validateIdentity(identity); err != nil {
		return err
	}
	storage := guardedStorage{guard: guard}
	return rebuildRepository(ctx, storage, identity, source, options)
}

func rebuildRepository(ctx context.Context, storage storageAccess, identity Identity, source ObservationPage, options Options) (retErr error) {
	if err := storage.revalidate(); err != nil {
		return err
	}
	if err := checkGenerationReserve(storage); err != nil {
		return err
	}
	pending, hasPending, err := readMaintenance(storage)
	if err != nil {
		return err
	}
	if hasPending {
		active, err := activeGeneration(storage)
		if err != nil {
			return err
		}
		if pending.MirrorID != identity.MirrorID {
			return errors.New("pending rebuild belongs to a different mirror identity")
		}
		if active == pending.To {
			published, err := openRepositoryAt(storage, identity, options, active)
			if err != nil {
				return err
			}
			finishErr := finishPublishedMaintenance(published)
			return errors.Join(finishErr, published.Close())
		}
	}
	if !hasPending {
		if err := prepareMaintenance(storage, identity); err != nil {
			return err
		}
	}
	from, err := activeGeneration(storage)
	if err != nil {
		return err
	}
	to := rebuildGeneration
	switch from {
	case rebuildGeneration:
		to = rebuildAlternate
	case rebuildAlternate:
		to = rebuildGeneration
	}
	if hasPending && pending.To == to {
		if to == rebuildGeneration {
			to = rebuildAlternate
		} else {
			to = rebuildGeneration
		}
	}
	if options.CacheKiB == 0 {
		options.CacheKiB = defaultCacheKiB
	}
	if options.CacheKiB < 1 || int64(options.CacheKiB) > maxCacheKiB {
		return errors.New("SQLite cache target must be between 1 KiB and the supported integer limit")
	}
	record := maintenanceRecord{Version: 1, Operation: "rebuild", From: from, To: to, MirrorID: identity.MirrorID}
	if err := writeMaintenance(storage, record); err != nil {
		return err
	}
	// The durable marker authorizes replacement of this fixed inactive slot on
	// restart; all other names and artifacts remain untouched.
	if err := removeGeneration(storage, to); err != nil {
		return fmt.Errorf("clear journal-owned inactive rebuild slot: %w", err)
	}
	candidate, err := openRepositoryAt(storage, identity, options, to)
	if err != nil {
		return fmt.Errorf("create rebuild candidate: %w", err)
	}
	defer func() {
		if candidate != nil {
			retErr = errors.Join(retErr, candidate.Close())
		}
	}()
	var cursor *string
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		page, complete, err := source(ctx, cursor, maxPageSize)
		if err != nil {
			return fmt.Errorf("read bounded source observations for rebuild: %w", err)
		}
		if len(page) > maxPageSize || (len(page) == 0 && !complete) {
			return errors.New("source rebuild returned an invalid or unbounded observation page")
		}
		batch := make([]Entry, 0, len(page))
		for _, entry := range page {
			if entry.Owned || len(entry.Digest) != 0 {
				return errors.New("rebuild source cannot assert local ownership or content digests")
			}
			if cursor != nil && entry.Path <= *cursor {
				return errors.New("source rebuild observations are not strictly ordered")
			}
			if err := validateEntry(entry); err != nil {
				return fmt.Errorf("validate source rebuild observation: %w", err)
			}
			entry.Owned = false
			entry.Digest = nil
			batch = append(batch, entry)
			path := entry.Path
			cursor = &path
		}
		if len(batch) != 0 {
			if err := candidate.PutEntries(ctx, batch); err != nil {
				return fmt.Errorf("write bounded rebuild generation page: %w", err)
			}
			if err := checkGenerationSize(candidate.db); err != nil {
				return fmt.Errorf("rebuilt generation exceeds its configured envelope: %w", err)
			}
		}
		if complete {
			break
		}
	}
	if err := quickCheck(candidate.db); err != nil {
		return fmt.Errorf("validate rebuilt SQLite generation: %w", err)
	}
	if err := candidate.Close(); err != nil {
		candidate = nil
		return err
	}
	candidate = nil
	if err := storage.syncDirectory("control"); err != nil {
		return fmt.Errorf("sync rebuilt generation namespace: %w", err)
	}
	if err := writeActiveGeneration(storage, to); err != nil {
		return err
	}
	active, err := openRepositoryAt(storage, identity, options, to)
	if err != nil {
		return fmt.Errorf("reopen published rebuild generation: %w", err)
	}
	finishErr := finishPublishedMaintenance(active)
	return errors.Join(finishErr, active.Close())
}

func (r *Repository) ensureOpen() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errors.New("state repository is closed")
	}
	return nil
}

func (r *Repository) reopenActive(name string) error {
	next, err := openRepositoryAt(r.access, r.identity, r.options, name)
	if err != nil {
		return errors.Join(fmt.Errorf("open newly published state generation: %w", err), r.Close())
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return errors.Join(errors.New("state repository closed during generation switch"), next.Close())
	}
	oldDB, oldFS := r.db, r.fs
	r.db, r.fs, r.storage, r.name = next.db, next.fs, next.storage, next.name
	next.db, next.fs = nil, nil
	next.closed = true
	r.mu.Unlock()
	closeErr := errors.Join(oldDB.Close(), oldFS.Close())
	return errors.Join(closeErr, finishPublishedMaintenance(r))
}

func schemaVersion(ctx context.Context, db *sql.DB) (int, error) {
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, err
	}
	return version, nil
}

func checkGenerationSize(db *sql.DB) error {
	var pageCount, pageSize int64
	if err := db.QueryRow("PRAGMA page_count").Scan(&pageCount); err != nil {
		return err
	}
	if err := db.QueryRow("PRAGMA page_size").Scan(&pageSize); err != nil {
		return err
	}
	if pageCount < 0 || pageSize < 1 {
		return errors.New("SQLite generation reported invalid page dimensions")
	}
	if pageCount > maxGenerationBytes/pageSize {
		return fmt.Errorf("SQLite generation exceeds the %d-byte candidate limit", maxGenerationBytes)
	}
	return nil
}

func quickCheck(db *sql.DB) (retErr error) {
	rows, err := db.Query("PRAGMA quick_check")
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, rows.Close()) }()
	var checked int
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return err
		}
		if result != "ok" {
			return fmt.Errorf("SQLite quick_check: %s", result)
		}
		checked++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if checked != 1 {
		return fmt.Errorf("SQLite quick_check returned %d results", checked)
	}
	return nil
}
