package state

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"modernc.org/sqlite"
	"ncsync/internal/config"
	"ncsync/internal/volume"
)

func TestRepositoryRecordsIdentityAndWideIntegers(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	identity := testIdentity()
	repository, err := openRepository(storage, identity, Options{CacheKiB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	var journalMode string
	var storageMode string
	var synchronous, cacheSize, schemaVersion, applicationID int
	if err := repository.db.QueryRowContext(ctx, `SELECT storage_mode FROM repository_identity WHERE singleton=1`).Scan(&storageMode); err != nil {
		t.Fatal(err)
	}
	if err := repository.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatal(err)
	}
	if err := repository.db.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous); err != nil {
		t.Fatal(err)
	}
	if err := repository.db.QueryRowContext(ctx, "PRAGMA cache_size").Scan(&cacheSize); err != nil {
		t.Fatal(err)
	}
	if err := repository.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&schemaVersion); err != nil {
		t.Fatal(err)
	}
	if err := repository.db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&applicationID); err != nil {
		t.Fatal(err)
	}
	if journalMode != "delete" || storageMode != string(config.StorageModeDedicated) || synchronous != 2 || cacheSize != -4096 || schemaVersion != repositorySchemaVersion || applicationID != repositoryApplicationID || repository.db.Stats().MaxOpenConnections != 1 {
		t.Fatalf("SQLite settings: journal=%q mode=%q synchronous=%d cache=%d schema=%d app=%#x max-conns=%d", journalMode, storageMode, synchronous, cacheSize, schemaVersion, applicationID, repository.db.Stats().MaxOpenConnections)
	}
	entry := Entry{Path: "large/file", Kind: EntryFile, RemoteID: "remote-1", Validator: "etag-1", RemoteSize: 1<<50 + 17, ModifiedUnixNano: 1<<60 + 3, ObservedUnixNano: 1<<60 + 4, Owned: true, Digest: make([]byte, 32)}
	if err := repository.PutEntry(ctx, entry); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := repository.GetEntry(ctx, entry.Path); err != nil || !ok || got.RemoteSize != entry.RemoteSize || got.ModifiedUnixNano != entry.ModifiedUnixNano || !got.Owned || len(got.Digest) != 32 {
		t.Fatalf("GetEntry() = (%+v, %v, %v)", got, ok, err)
	}
	if err := repository.BeginScan(ctx, Scan{ID: 7, Prefix: "large", Generation: 1, Cursor: "large/file", StartedNS: 1 << 60}); err != nil {
		t.Fatal(err)
	}
	if err := repository.UpdateScanProgress(ctx, 7, "large/scan-cursor"); err != nil {
		t.Fatal(err)
	}
	observation := ScanObservation{ScanID: 7, Entry: Entry{Path: "large/observed", Kind: EntryFile, RemoteID: "remote-observed", Validator: "etag-observed", RemoteSize: 1 << 42}}
	if err := repository.PutScanObservation(ctx, observation); err != nil {
		t.Fatal(err)
	}
	observations, err := repository.ScanObservationsPage(ctx, 7, nil, 10)
	if err != nil || len(observations) != 1 || observations[0].Entry.RemoteSize != observation.Entry.RemoteSize {
		t.Fatalf("ScanObservationsPage() = (%+v, %v)", observations, err)
	}
	candidate := AbsenceCandidate{Path: "large/missing", ScanID: 7, FirstSeenNS: 1 << 60, LastSeenNS: 1<<60 + 1, Observations: 2, PolicyGeneration: 8}
	if err := repository.PutAbsenceCandidate(ctx, candidate); err == nil {
		t.Fatal("provisional scan must not authorize an absence candidate")
	}
	if err := repository.CompleteScan(ctx, 7, 1<<60+2); err != nil {
		t.Fatal(err)
	}
	if scan, ok, err := repository.GetScan(ctx, 7); err != nil || !ok || !scan.Completed || scan.Generation != 1 || scan.Cursor != "large/scan-cursor" {
		t.Fatalf("GetScan() = (%+v, %v, %v)", scan, ok, err)
	}
	if err := repository.PutScanObservation(ctx, observation); err == nil {
		t.Fatal("completed scan accepted a new observation")
	}
	if err := repository.PutAbsenceCandidate(ctx, candidate); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := repository.GetAbsenceCandidate(ctx, candidate.Path); err != nil || !ok || got.Observations != candidate.Observations {
		t.Fatalf("GetAbsenceCandidate() = (%+v, %v, %v)", got, ok, err)
	}
	if err := repository.PutWork(ctx, Work{Path: "large/file", Kind: 4, State: 1, DueNS: 1 << 60, Priority: 2, Generation: 9, Attempts: 1 << 40}); err != nil {
		t.Fatal(err)
	}
	due, err := repository.DueWork(ctx, 1, 1<<61, WorkCursor{}, 10)
	if err != nil || len(due) != 1 || due[0].DueNS != 1<<60 || due[0].Attempts != 1<<40 {
		t.Fatalf("DueWork() = (%+v, %v)", due, err)
	}
	checkpoint := Checkpoint{Path: "large/file", SourceIdentity: "source/account/root", Validator: "etag-1", Offset: 1 << 50, Digest: make([]byte, 32), ArtifactRef: "opaque/8-characters"}
	if err := repository.PutCheckpoint(ctx, checkpoint); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := repository.GetCheckpoint(ctx, checkpoint.Path); err != nil || !ok || got.Offset != checkpoint.Offset || got.ArtifactRef != checkpoint.ArtifactRef || got.ProgressUnixNS <= 0 {
		t.Fatalf("GetCheckpoint() = (%+v, %v, %v)", got, ok, err)
	}
	intent := Intent{ID: "intent-0001", Version: 1, Kind: 2, Path: "large/file", State: 1, OldIdentity: "old-object", OldDigest: make([]byte, 32), NewIdentity: "new-object", NewDigest: make([]byte, 32), CreatedUnixNS: 1 << 60}
	if err := repository.PutIntent(ctx, intent); err != nil {
		t.Fatal(err)
	}
	intents, err := repository.IntentsPage(ctx, intent.State, IntentCursor{}, 10)
	if err != nil || len(intents) != 1 || intents[0].ID != intent.ID || intents[0].CreatedUnixNS != intent.CreatedUnixNS {
		t.Fatalf("IntentsPage() = (%+v, %v)", intents, err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := openRepository(storage, identity, Options{})
	if err != nil {
		t.Fatalf("reopen repository: %v", err)
	}
	if generation, err := reopened.PolicyGeneration(ctx); err != nil || generation != identity.PolicyGeneration {
		t.Fatalf("persisted policy generation = %d, error = %v", generation, err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	changedPolicy := identity
	changedPolicy.PolicyGeneration++
	policyOpen, err := openRepository(storage, changedPolicy, Options{})
	if err != nil {
		t.Fatalf("policy generation change was mistaken for source identity change: %v", err)
	}
	if generation, err := policyOpen.PolicyGeneration(ctx); err != nil || generation != identity.PolicyGeneration {
		t.Fatalf("policy generation changed without an invalidation transaction: generation=%d err=%v", generation, err)
	}
	if err := policyOpen.Close(); err != nil {
		t.Fatal(err)
	}

	wrongIdentity := identity
	wrongIdentity.Account = "different-account"
	if _, err := openRepository(storage, wrongIdentity, Options{}); err == nil {
		t.Fatal("repository accepted a different source identity")
	}
	if _, err := openRepository(storage, identity, Options{}); err != nil {
		t.Fatalf("identity rejection modified the repository: %v", err)
	}
}

func TestInspectionRepositoryIsExistingOnlyAndReadOnly(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	identity := testIdentity()
	writer, err := openRepository(storage, identity, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.PutWork(ctx, Work{Path: "inspection/file", Kind: int(EntryFile), State: WorkContent, DueNS: 1}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	indexPath := filepath.Join(storage.root, "control", "index.sqlite")
	before, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	inspection, err := openInspectionRepositoryAt(storage, identity, Options{}, legacyGeneration)
	if err != nil {
		t.Fatalf("open existing repository for inspection: %v", err)
	}
	hasWork, err := inspection.HasWork(ctx)
	if err != nil || !hasWork {
		t.Fatalf("inspect durable work = %v, err=%v", hasWork, err)
	}
	if _, err := inspection.db.ExecContext(ctx, `DELETE FROM work`); err == nil {
		t.Fatal("inspection SQLite connection accepted a write")
	}
	if err := inspection.Close(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("inspection changed the state index")
	}
	entries, err := os.ReadDir(filepath.Join(storage.root, "control"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "index.sqlite" {
		t.Fatalf("inspection created or left state artifacts: %v", entries)
	}
}

func TestInspectionRejectsSQLiteRecoveryArtifactsWithoutChanges(t *testing.T) {
	storage := newTestStorage(t)
	path := filepath.Join(storage.root, "control", "index.sqlite-journal")
	want := []byte("pending-recovery")
	if err := os.WriteFile(path, want, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rejectInspectionRecoveryArtifacts(storage, legacyGeneration); err == nil {
		t.Fatal("inspection accepted a pending SQLite journal")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("inspection altered pending SQLite journal: data=%q err=%v", got, err)
	}
}

func TestDirectoryRepositoryIdentityRoundTripsWithoutMountBinding(t *testing.T) {
	ctx := context.Background()
	identity := testIdentity()
	identity.Mode = config.StorageModeDirectory
	identity.MountRoot, identity.Filesystem, identity.MountSource = "", "", ""
	descriptor := volume.MirrorDescriptor{
		Mode: identity.Mode, MirrorID: identity.MirrorID, SourceURL: identity.SourceURL,
		Account: identity.Account, RemoteRoot: identity.RemoteRoot, PolicyVersion: int(identity.PolicyVersion),
	}
	if got := identityFromEnrolledMirror(descriptor, identity.PolicyGeneration); got != identity {
		t.Fatalf("directory descriptor identity = %+v, want %+v", got, identity)
	}
	storage := newTestStorage(t)
	repository, err := openRepository(storage, identity, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var mode, mountRoot, filesystem, mountSource string
	if err := repository.db.QueryRowContext(ctx, `SELECT storage_mode,mount_root,filesystem,mount_source FROM repository_identity WHERE singleton=1`).
		Scan(&mode, &mountRoot, &filesystem, &mountSource); err != nil {
		t.Fatal(err)
	}
	if mode != string(config.StorageModeDirectory) || mountRoot != "" || filesystem != "" || mountSource != "" {
		t.Fatalf("persisted directory identity fabricated mount binding: mode=%q mount=%q filesystem=%q source=%q", mode, mountRoot, filesystem, mountSource)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openRepository(storage, identity, Options{})
	if err != nil {
		t.Fatalf("reopen directory identity: %v", err)
	}
	if got := reopened.Identity(); got != identity {
		t.Fatalf("reopened identity = %+v, want %+v", got, identity)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	if err := rebuildRepository(ctx, storage, identity, func(context.Context, *string, int) ([]Entry, bool, error) {
		return []Entry{{Path: "rebuilt", Kind: EntryFile, RemoteID: "source-object"}}, true, nil
	}, Options{}); err != nil {
		t.Fatalf("rebuild directory identity repository: %v", err)
	}
	rebuilt, err := openRepository(storage, identity, Options{})
	if err != nil {
		t.Fatalf("reopen rebuilt directory identity: %v", err)
	}
	if entry, found, err := rebuilt.GetEntry(ctx, "rebuilt"); err != nil || !found || entry.RemoteID != "source-object" {
		t.Fatalf("rebuilt directory repository entry = %+v found=%t err=%v", entry, found, err)
	}
	if err := rebuilt.Close(); err != nil {
		t.Fatal(err)
	}

	dedicated := identity
	dedicated.Mode = config.StorageModeDedicated
	dedicated.MountRoot, dedicated.Filesystem, dedicated.MountSource = "/", "ext4", "/dev/example"
	if _, err := openRepository(storage, dedicated, Options{}); err == nil {
		t.Fatal("directory repository accepted a dedicated-mode identity")
	}
	invalidDirectory := identity
	invalidDirectory.MountRoot = "/"
	if err := validateIdentity(invalidDirectory); err == nil {
		t.Fatal("directory identity accepted fabricated mount binding")
	}
}

func TestFirstIndexPreflightPreservesEnrollmentArtifactsAndRejectsPartialIndex(t *testing.T) {
	storage := newTestStorage(t)
	for path, data := range map[string]string{
		filepath.Join(storage.root, ".ncsync.lock"):            "permanent lock",
		filepath.Join(storage.root, "control", "volume.json"):  `{"mode":"directory","mirror_id":"AAAAAAAAAAAAAAAAAAAAAA"}`,
		filepath.Join(storage.root, "control", "probe-record"): "completed enrollment probe",
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := ensureNoStateArtifacts(storage); err != nil {
		t.Fatalf("valid enrollment artifacts blocked first-index preflight: %v", err)
	}

	partial := []byte("preserve partial repository evidence")
	partialPath := filepath.Join(storage.root, "control", v8Generation)
	if err := os.WriteFile(partialPath, partial, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureNoStateArtifacts(storage); err == nil {
		t.Fatal("partial state generation did not block first-index initialization")
	}
	if got, err := os.ReadFile(partialPath); err != nil || !bytes.Equal(got, partial) {
		t.Fatalf("partial state evidence changed: %q err=%v", got, err)
	}
}

func TestRepositoryAcceptsDemandScaledSQLiteCacheTarget(t *testing.T) {
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{CacheKiB: 32 * 1024})
	if err != nil {
		t.Fatalf("open repository with 32-MiB demand target: %v", err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	var cacheKiB int
	if err := repository.db.QueryRowContext(context.Background(), "PRAGMA cache_size").Scan(&cacheKiB); err != nil {
		t.Fatal(err)
	}
	if cacheKiB != -(32 * 1024) {
		t.Fatalf("SQLite cache target = %d KiB, want %d KiB", cacheKiB, -(32 * 1024))
	}
}

func TestAuditProgressCursorAndIncompleteCoverageAreDurable(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	initial, err := repository.GetAuditProgress(ctx, AuditLocal)
	if err != nil || initial.CursorValid || initial.LastComplete != 0 {
		t.Fatalf("initial audit progress = %+v, %v", initial, err)
	}
	if err := repository.AdvanceAuditProgress(ctx, AuditLocal, "folder/a", 2, 1, false, 100); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	progress, err := repository.GetAuditProgress(ctx, AuditLocal)
	if err != nil || !progress.CursorValid || progress.Cursor != "folder/a" || progress.CycleSeen != 2 || progress.CycleMissed != 1 {
		t.Fatalf("advanced audit progress = %+v, %v", progress, err)
	}
	if err := repository.AdvanceAuditProgress(ctx, AuditLocal, "", 0, 0, true, 200); err != nil {
		t.Fatal(err)
	}
	progress, err = repository.GetAuditProgress(ctx, AuditLocal)
	if err != nil || progress.CursorValid || progress.LastComplete != 0 || progress.LastMissed != 1 {
		t.Fatalf("missed audit cycle was promoted: %+v, %v", progress, err)
	}
	if err := repository.AdvanceAuditProgress(ctx, AuditLocal, "folder/a", 1, 0, false, 300); err != nil {
		t.Fatal(err)
	}
	if err := repository.AdvanceAuditProgress(ctx, AuditLocal, "", 0, 0, true, 400); err != nil {
		t.Fatal(err)
	}
	progress, err = repository.GetAuditProgress(ctx, AuditLocal)
	if err != nil || progress.LastComplete != 400 || progress.LastMissed != 0 {
		t.Fatalf("successful audit cycle was not recorded: %+v, %v", progress, err)
	}
}

func TestMigrateV5AddsIndependentAuditProgressGeneration(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{`DROP TABLE audit_progress`, `DROP TABLE audit_repairs`, `PRAGMA user_version=5`} {
		if _, err := repository.db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if repository.name != v8Generation {
		t.Fatalf("migrated generation = %q, want %q", repository.name, v8Generation)
	}
	for _, kind := range []int{AuditLocal, AuditRemote} {
		progress, err := repository.GetAuditProgress(ctx, kind)
		if err != nil || progress.Kind != kind || progress.CursorValid || progress.LastComplete != 0 {
			t.Fatalf("new audit progress kind %d = %+v, %v", kind, progress, err)
		}
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateV7PublishesModeTaggedIdentityGeneration(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE repository_identity_v7 (singleton INTEGER PRIMARY KEY CHECK(singleton=1), mirror_id TEXT NOT NULL, source_url TEXT NOT NULL, account TEXT NOT NULL, remote_root TEXT NOT NULL, mount_root TEXT NOT NULL, filesystem TEXT NOT NULL, mount_source TEXT NOT NULL, policy_version INTEGER NOT NULL, policy_generation INTEGER NOT NULL)`,
		`INSERT INTO repository_identity_v7(singleton,mirror_id,source_url,account,remote_root,mount_root,filesystem,mount_source,policy_version,policy_generation) SELECT singleton,mirror_id,source_url,account,remote_root,mount_root,filesystem,mount_source,policy_version,policy_generation FROM repository_identity`,
		`DROP TABLE repository_identity`,
		`ALTER TABLE repository_identity_v7 RENAME TO repository_identity`,
		`PRAGMA user_version=7`,
	} {
		if _, err := repository.db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if repository.name != v8Generation {
		t.Fatalf("migrated generation = %q, want %q", repository.name, v8Generation)
	}
	var mode string
	if err := repository.db.QueryRowContext(ctx, `SELECT storage_mode FROM repository_identity WHERE singleton=1`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != string(config.StorageModeDedicated) {
		t.Fatalf("migrated repository mode = %q, want dedicated", mode)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAuditRepairForcesNormalContentWorkAfterFreshParentListing(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	file := Entry{Path: "dir/unchanged.txt", Kind: EntryFile, Validator: `"same"`, RemoteSize: 4, RemoteSizeKnown: true, Owned: true, Digest: make([]byte, 32)}
	directory := Entry{Path: "dir", Kind: EntryDirectory, Validator: `"parent"`, Owned: true}
	if err := repository.PutEntries(ctx, []Entry{directory, file}); err != nil {
		t.Fatal(err)
	}
	if err := repository.QueueAuditRepair(ctx, file.Path, 100); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if pending, err := repository.HasAuditRepair(ctx, file.Path); err != nil || !pending {
		t.Fatalf("audit repair authorization did not survive restart: pending=%t err=%v", pending, err)
	}
	parentWork, found, err := repository.GetWork(ctx, "dir")
	if err != nil || !found || parentWork.State != WorkDirectoryScan {
		t.Fatalf("audit repair did not request fresh parent validation: work=%+v found=%t err=%v", parentWork, found, err)
	}
	scan, err := repository.StartScan(ctx, "dir", 101)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutScanObservations(ctx, []ScanObservation{
		{ScanID: scan.ID, Entry: directory},
		{ScanID: scan.ID, Entry: file},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repository.CommitDirectoryScan(ctx, scan.ID, 102, 102); err != nil {
		t.Fatal(err)
	}
	contentWork, found, err := repository.GetWork(ctx, file.Path)
	if err != nil || !found || contentWork.State != WorkContent {
		t.Fatalf("unchanged listing did not schedule ordinary content transfer: work=%+v found=%t err=%v", contentWork, found, err)
	}
	var pending int
	if err := repository.db.QueryRowContext(ctx, `SELECT count(*) FROM audit_repairs`).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("fresh listing did not retain repair authorization until publication: pending=%d err=%v", pending, err)
	}
}

func TestEncryptedDirectoryPersistsUncoveredDescendantsWithoutLosingOwnership(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := repository.PutEntries(ctx, []Entry{
		{Path: "vault", Kind: EntryDirectory, Owned: true},
		{Path: "vault/keep.txt", Kind: EntryFile, Owned: true, Digest: make([]byte, 32)},
	}); err != nil {
		t.Fatal(err)
	}
	scan, err := repository.StartScan(ctx, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutScanObservations(ctx, []ScanObservation{
		{ScanID: scan.ID, Entry: Entry{Path: "", Kind: EntryDirectory}},
		{ScanID: scan.ID, Entry: Entry{Path: "vault", Kind: EntryDirectory, Encrypted: true}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repository.CommitDirectoryScan(ctx, scan.ID, 11, 11); err != nil {
		t.Fatal(err)
	}
	child, found, err := repository.GetEntry(ctx, "vault/keep.txt")
	if err != nil || !found || !child.Encrypted || !child.Owned || len(child.Digest) != 32 {
		t.Fatalf("encrypted descendant state = %+v found=%v err=%v", child, found, err)
	}
	work, found, err := repository.GetWork(ctx, child.Path)
	if err != nil || !found || work.State != WorkExcluded {
		t.Fatalf("encrypted descendant work = %+v found=%v err=%v", work, found, err)
	}
	if count, err := repository.ExcludedWorkCount(ctx); err != nil || count != 2 {
		t.Fatalf("excluded work count = %d, err=%v; want directory plus descendant", count, err)
	}
}

func TestRepositoryPreservesUnknownAndKnownZeroSizesAndChecksums(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	entries := []Entry{
		{Path: "unknown-length", Kind: EntryFile, RemoteSize: 0, RemoteSizeKnown: false, RemoteChecksum: "SHA256:abc"},
		{Path: "empty-file", Kind: EntryFile, RemoteSize: 0, RemoteSizeKnown: true},
	}
	if err := repository.PutEntries(ctx, entries); err != nil {
		t.Fatal(err)
	}
	for _, want := range entries {
		got, found, err := repository.GetEntry(ctx, want.Path)
		if err != nil || !found || got.RemoteSizeKnown != want.RemoteSizeKnown || got.RemoteChecksum != want.RemoteChecksum {
			t.Fatalf("entry %q = %+v, found=%v, err=%v", want.Path, got, found, err)
		}
	}
}

func TestMigrateV2AddsTransferMetadataAndTreatsOldZeroSizesAsUnknown(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutEntries(ctx, []Entry{
		{Path: "old-empty", Kind: EntryFile, RemoteSize: 0, RemoteSizeKnown: true},
		{Path: "old-sized", Kind: EntryFile, RemoteSize: 12, RemoteSizeKnown: true},
	}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`ALTER TABLE entries DROP COLUMN remote_size_known`,
		`ALTER TABLE entries DROP COLUMN remote_checksum`,
		`ALTER TABLE scan_observations DROP COLUMN remote_size_known`,
		`ALTER TABLE scan_observations DROP COLUMN remote_checksum`,
		`PRAGMA user_version=2`,
	} {
		if _, err := repository.db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if repository.name != v8Generation {
		t.Fatalf("migrated generation = %q", repository.name)
	}
	for path, wantKnown := range map[string]bool{"old-empty": false, "old-sized": true} {
		got, found, err := repository.GetEntry(ctx, path)
		if err != nil || !found || got.RemoteSizeKnown != wantKnown {
			t.Fatalf("migrated %q = %+v, found=%v, err=%v", path, got, found, err)
		}
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRepositoryCheckpointOwnershipIsBoundedAndCompareDeleted(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()

	first := Checkpoint{Path: "files/one", SourceIdentity: "source/root", Validator: "v1", ArtifactRef: "control/staging/first"}
	second := Checkpoint{Path: "files/two", SourceIdentity: "source/root", Validator: "v2", ArtifactRef: "control/staging/second"}
	if err := repository.CreateCheckpoint(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := repository.CreateCheckpoint(ctx, first); err == nil {
		t.Fatal("CreateCheckpoint replaced an existing artifact owner")
	}
	if err := repository.CreateCheckpoint(ctx, second); err != nil {
		t.Fatal(err)
	}
	stale := first
	stale.ArtifactRef = "control/staging/replacement"
	if err := repository.UpdateCheckpoint(ctx, stale); err == nil {
		t.Fatal("UpdateCheckpoint changed evidence for a different artifact owner")
	}
	if err := repository.DeleteCheckpoint(ctx, first.Path, second.ArtifactRef); err == nil {
		t.Fatal("DeleteCheckpoint removed an artifact owned by another path")
	}
	page, err := repository.CheckpointsPage(ctx, nil, 1)
	if err != nil || len(page) != 1 || page[0].Path != first.Path {
		t.Fatalf("first CheckpointsPage() = (%+v, %v)", page, err)
	}
	cursor := page[0].Path
	page, err = repository.CheckpointsPage(ctx, &cursor, 1)
	if err != nil || len(page) != 1 || page[0].Path != second.Path {
		t.Fatalf("continued CheckpointsPage() = (%+v, %v)", page, err)
	}
	if err := repository.DeleteCheckpoint(ctx, first.Path, first.ArtifactRef); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := repository.GetCheckpoint(ctx, first.Path); err != nil || ok {
		t.Fatalf("deleted checkpoint remains: found=%v err=%v", ok, err)
	}
}

func TestCheckpointReclamationCursorAgeAndCompareDelete(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, path := range []string{"files/a", "files/b", "files/c"} {
		if err := repository.CreateCheckpoint(ctx, Checkpoint{Path: path, SourceIdentity: "source", ArtifactRef: "control/staging/" + strings.ReplaceAll(path, "/", "-")}); err != nil {
			t.Fatal(err)
		}
		if _, err := repository.db.ExecContext(ctx, `UPDATE checkpoints SET last_progress_ns=100 WHERE path=?`, path); err != nil {
			t.Fatal(err)
		}
	}
	page, cursor, done, err := repository.ReclaimableCheckpointsPage(ctx, 100, CheckpointReclaimCursor{}, 1)
	if err != nil || done || len(page) != 1 || page[0].Path != "files/a" || !cursor.Valid || cursor.AfterPath != "files/a" {
		t.Fatalf("first reclaim page = (%+v, %+v, %v, %v)", page, cursor, done, err)
	}
	checkpoint := page[0]
	if err := repository.UpdateCheckpoint(ctx, checkpoint); err != nil {
		t.Fatal(err)
	}
	if deleted, err := repository.DeleteAbandonedCheckpoint(ctx, checkpoint, 100); err != nil || deleted {
		t.Fatalf("changed checkpoint was reclaimed: deleted=%t err=%v", deleted, err)
	}
	page, cursor, done, err = repository.ReclaimableCheckpointsPage(ctx, 100, cursor, 1)
	if err != nil || done || len(page) != 1 || page[0].Path != "files/b" || cursor.AfterPath != "files/b" {
		t.Fatalf("restarted reclaim page = (%+v, %+v, %v, %v)", page, cursor, done, err)
	}
	if deleted, err := repository.DeleteAbandonedCheckpoint(ctx, page[0], 100); err != nil || !deleted {
		t.Fatalf("unchanged aged checkpoint deletion = %t, %v", deleted, err)
	}
	page, cursor, done, err = repository.ReclaimableCheckpointsPage(ctx, 100, cursor, 1)
	if err != nil || !done || len(page) != 1 || page[0].Path != "files/c" || cursor.Valid {
		t.Fatalf("final reclaim page = (%+v, %+v, %v, %v)", page, cursor, done, err)
	}
}

func TestSchemaV6MigrationGivesExistingCheckpointsGracePeriod(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := Checkpoint{Path: "resume/object", SourceIdentity: "source", ArtifactRef: "control/staging/opaque"}
	if err := repository.CreateCheckpoint(ctx, checkpoint); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(ctx, `ALTER TABLE checkpoints DROP COLUMN last_progress_ns`); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(ctx, `PRAGMA user_version=6`); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := repository.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	got, found, err := repository.GetCheckpoint(ctx, checkpoint.Path)
	if err != nil || !found || got.ProgressUnixNS < time.Now().Add(-time.Minute).UnixNano() || got.ProgressUnixNS > time.Now().Add(time.Minute).UnixNano() {
		t.Fatalf("migrated checkpoint grace timestamp = %+v found=%t err=%v", got, found, err)
	}
	if repository.name != v8Generation {
		t.Fatalf("migrated generation = %q, want %q", repository.name, v8Generation)
	}
}

func TestRepositoryCompletesPublicationAndOwnershipInOneTransaction(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()

	old := Entry{Path: "docs/file", Kind: EntryFile, RemoteID: "remote-7", Validator: "strong-v2", RemoteSize: 3, ObservedUnixNano: 99}
	if err := repository.PutEntry(ctx, old); err != nil {
		t.Fatal(err)
	}
	checkpoint := Checkpoint{Path: old.Path, SourceIdentity: "source-identity", Validator: old.Validator, Offset: 4, Digest: make([]byte, 32), ArtifactRef: "control/staging/opaque"}
	if err := repository.CreateCheckpoint(ctx, checkpoint); err != nil {
		t.Fatal(err)
	}
	if err := repository.BeginScan(ctx, Scan{ID: 12, Prefix: "docs", Generation: 4, StartedNS: 10}); err != nil {
		t.Fatal(err)
	}
	if err := repository.CompleteScan(ctx, 12, 20); err != nil {
		t.Fatal(err)
	}
	if err := repository.PutAbsenceCandidate(ctx, AbsenceCandidate{Path: old.Path, ScanID: 12, FirstSeenNS: 11, LastSeenNS: 12, Observations: 2, PolicyGeneration: 3}); err != nil {
		t.Fatal(err)
	}
	if err := repository.PutWork(ctx, Work{Path: old.Path, Kind: 1, State: 1, DueNS: 1, Generation: 3}); err != nil {
		t.Fatal(err)
	}
	intent := Intent{ID: "publication-1", Version: 1, Kind: 1, Path: old.Path, State: 2, OldIdentity: "old", OldDigest: make([]byte, 32), NewIdentity: "new", NewDigest: bytes.Repeat([]byte{8}, 32), CreatedUnixNS: 10}
	if err := repository.CreateIntent(ctx, intent); err != nil {
		t.Fatal(err)
	}
	if err := repository.DeleteIntent(ctx, intent.ID); err == nil {
		t.Fatal("incomplete publication intent was deleted")
	}
	if err := repository.AdvanceIntent(ctx, intent, 1, 2); err == nil {
		t.Fatal("intent compare-and-set accepted a stale source state")
	}

	published := Entry{Path: old.Path, Kind: EntryFile, RemoteSize: 4, ModifiedUnixNano: 101, Owned: true, Digest: bytes.Repeat([]byte{8}, 32)}
	if err := repository.CompleteIntent(ctx, intent, &published, "wrong-ref"); err == nil {
		t.Fatal("completion accepted a different staging owner")
	}
	got, ok, err := repository.GetEntry(ctx, old.Path)
	if err != nil || !ok || got.Owned || got.Validator != old.Validator {
		t.Fatalf("failed transaction partially changed entry: %+v found=%v err=%v", got, ok, err)
	}
	if err := repository.CompleteIntent(ctx, intent, &published, checkpoint.ArtifactRef); err != nil {
		t.Fatal(err)
	}
	got, ok, err = repository.GetEntry(ctx, old.Path)
	if err != nil || !ok || !got.Owned || got.Validator != old.Validator || got.RemoteID != old.RemoteID || got.ObservedUnixNano != old.ObservedUnixNano || got.RemoteSize != 4 || !bytes.Equal(got.Digest, published.Digest) {
		t.Fatalf("completed entry lost observation or ownership: %+v found=%v err=%v", got, ok, err)
	}
	if _, found, err := repository.GetCheckpoint(ctx, old.Path); err != nil || found {
		t.Fatalf("published checkpoint still exists: found=%v err=%v", found, err)
	}
	if _, found, err := repository.GetAbsenceCandidate(ctx, old.Path); err != nil || found {
		t.Fatalf("published path retained stale absence evidence: found=%v err=%v", found, err)
	}
	work, err := repository.DueWork(ctx, 1, 10, WorkCursor{}, 10)
	if err != nil || len(work) != 0 {
		t.Fatalf("published work remains: %+v err=%v", work, err)
	}
	completed, err := repository.IntentsPage(ctx, 3, IntentCursor{}, 10)
	if err != nil || len(completed) != 1 || completed[0].ID != intent.ID {
		t.Fatalf("published intent state = %+v, err=%v", completed, err)
	}
	if err := repository.DeleteIntent(ctx, intent.ID); err != nil {
		t.Fatal(err)
	}
	completed, err = repository.IntentsPage(ctx, 3, IntentCursor{}, 10)
	if err != nil || len(completed) != 0 {
		t.Fatalf("reclaimed intent remains: %+v err=%v", completed, err)
	}
}

func TestRepositoryDeletionIntentAtomicallyCapturesAbsenceEvidence(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := repository.PutEntry(ctx, Entry{Path: "gone", Kind: EntryFile, Owned: true, Digest: bytes.Repeat([]byte{1}, 32)}); err != nil {
		t.Fatal(err)
	}
	if err := repository.BeginScan(ctx, Scan{ID: 21, Prefix: "", Generation: 1, StartedNS: 100}); err != nil {
		t.Fatal(err)
	}
	if err := repository.CompleteScan(ctx, 21, 200); err != nil {
		t.Fatal(err)
	}
	candidate := AbsenceCandidate{Path: "gone", ScanID: 21, FirstSeenNS: 110, LastSeenNS: 190, Observations: 2, PolicyGeneration: 4}
	if err := repository.PutAbsenceCandidate(ctx, candidate); err != nil {
		t.Fatal(err)
	}
	intent := Intent{ID: "delete-gone", Version: 1, Kind: 3, Path: "gone", State: 1, OldIdentity: "owned", OldDigest: bytes.Repeat([]byte{1}, 32), CreatedUnixNS: 201}
	stale := candidate
	stale.Observations++
	if err := repository.CreateDeletionIntent(ctx, intent, stale); err == nil {
		t.Fatal("deletion intent accepted stale absence evidence")
	}
	intents, err := repository.IntentsPage(ctx, 1, IntentCursor{}, 10)
	if err != nil || len(intents) != 0 {
		t.Fatalf("failed compare-and-create left an intent: %+v err=%v", intents, err)
	}
	if err := repository.CreateDeletionIntent(ctx, intent, candidate); err != nil {
		t.Fatal(err)
	}
	if err := repository.CompleteIntent(ctx, intent, nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, found, err := repository.GetAbsenceCandidate(ctx, "gone"); err != nil || found {
		t.Fatalf("completed deletion retained its candidate: found=%v err=%v", found, err)
	}
	if err := repository.DeleteIntent(ctx, intent.ID); err != nil {
		t.Fatal(err)
	}
}

func TestStableCompleteListingsPersistIndependentAbsenceEvidenceAndPolicyHolds(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := repository.ConfigureAbsencePolicy(ctx, true, 5); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		path := fmt.Sprintf("file-%02d", i)
		if err := repository.PutEntry(ctx, Entry{Path: path, Kind: EntryFile, Owned: true, Digest: bytes.Repeat([]byte{byte(i + 1)}, 32)}); err != nil {
			t.Fatal(err)
		}
	}

	completeRootCheck := func(at int64) int64 {
		t.Helper()
		baseline, err := repository.StartScan(ctx, "", at)
		if err != nil {
			t.Fatal(err)
		}
		observations := []ScanObservation{{ScanID: baseline.ID, Entry: Entry{Path: "", Kind: EntryDirectory}}}
		for i := range 9 {
			path := fmt.Sprintf("file-%02d", i)
			observations = append(observations, ScanObservation{ScanID: baseline.ID, Entry: Entry{Path: path, Kind: EntryFile}})
		}
		if err := repository.PutScanObservations(ctx, observations); err != nil {
			t.Fatal(err)
		}
		if err := repository.CompleteScan(ctx, baseline.ID, at); err != nil {
			t.Fatal(err)
		}
		if err := repository.PutWork(ctx, Work{Path: "", Kind: int(EntryDirectory), State: WorkDirectoryCheck, DueNS: at, Generation: baseline.ID}); err != nil {
			t.Fatal(err)
		}
		check, err := repository.StartScan(ctx, "", at)
		if err != nil {
			t.Fatal(err)
		}
		if err := repository.PutScanObservation(ctx, ScanObservation{ScanID: check.ID, Entry: Entry{Path: "", Kind: EntryDirectory}}); err != nil {
			t.Fatal(err)
		}
		changed, err := repository.CompleteDirectoryCheck(ctx, check.ID, baseline.ID, at, at)
		if err != nil || changed {
			t.Fatalf("stable root check changed=%v err=%v", changed, err)
		}
		return baseline.ID
	}

	firstScan := completeRootCheck(1_000)
	candidate, found, err := repository.GetAbsenceCandidate(ctx, "file-09")
	if err != nil || !found || candidate.ScanID != firstScan || candidate.Observations != 1 || candidate.BulkHold {
		t.Fatalf("first stable absence = %+v found=%v err=%v", candidate, found, err)
	}
	if candidate.DeleteAfterNS != 1_000+int64(24*time.Hour) {
		t.Fatalf("normal deletion deadline = %d", candidate.DeleteAfterNS)
	}

	secondScan := completeRootCheck(1_000 + int64(11*time.Minute))
	candidate, found, err = repository.GetAbsenceCandidate(ctx, "file-09")
	if err != nil || !found || candidate.ScanID != secondScan || candidate.FirstSeenNS != 1_000 || candidate.LastSeenNS != 1_000+int64(11*time.Minute) || candidate.Observations != 2 {
		t.Fatalf("second independent absence = %+v found=%v err=%v", candidate, found, err)
	}

	for _, boundary := range []time.Duration{10 * time.Minute, 24 * time.Hour, 72 * time.Hour} {
		restartNS := int64(2_000_000) + int64(boundary)
		if err := repository.ResetAbsenceAges(ctx, restartNS); err != nil {
			t.Fatal(err)
		}
		candidate, found, err = repository.GetAbsenceCandidate(ctx, "file-09")
		if err != nil || !found || candidate.Observations != 0 || candidate.BulkHold || candidate.DeleteAfterNS != restartNS+int64(24*time.Hour) {
			t.Fatalf("restart at %s did not reset age-based evidence: %+v found=%v err=%v", boundary, candidate, found, err)
		}
	}
	if err := repository.ConfigureAbsencePolicy(ctx, false, 5); err != nil {
		t.Fatal(err)
	}
	if _, found, err := repository.GetAbsenceCandidate(ctx, "file-09"); err != nil || found {
		t.Fatalf("disabling deletion retained a candidate: found=%v err=%v", found, err)
	}
	if err := repository.ConfigureAbsencePolicy(ctx, true, 6); err != nil {
		t.Fatal(err)
	}
	if _, found, err := repository.GetAbsenceCandidate(ctx, "file-09"); err != nil || found {
		t.Fatalf("enabling changed policy reused old candidate: found=%v err=%v", found, err)
	}
}

func TestEmptyRootBulkHoldCountsDescendantsAndReappearanceInvalidatesEvidence(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := repository.ConfigureAbsencePolicy(ctx, true, 1); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []Entry{
		{Path: "a", Kind: EntryDirectory, Owned: true},
		{Path: "a/file", Kind: EntryFile, Owned: true},
		{Path: "b", Kind: EntryFile, Owned: true},
	} {
		if err := repository.PutEntry(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
	completeRoot := func(at int64, names ...Entry) {
		t.Helper()
		baseline, err := repository.StartScan(ctx, "", at)
		if err != nil {
			t.Fatal(err)
		}
		observations := []ScanObservation{{ScanID: baseline.ID, Entry: Entry{Path: "", Kind: EntryDirectory}}}
		for _, entry := range names {
			entry.ObservedUnixNano = at
			observations = append(observations, ScanObservation{ScanID: baseline.ID, Entry: entry})
		}
		if err := repository.PutScanObservations(ctx, observations); err != nil {
			t.Fatal(err)
		}
		if err := repository.CompleteScan(ctx, baseline.ID, at); err != nil {
			t.Fatal(err)
		}
		if err := repository.PutWork(ctx, Work{Path: "", Kind: int(EntryDirectory), State: WorkDirectoryCheck, DueNS: at, Generation: baseline.ID}); err != nil {
			t.Fatal(err)
		}
		check, err := repository.StartScan(ctx, "", at)
		if err != nil {
			t.Fatal(err)
		}
		if err := repository.PutScanObservation(ctx, ScanObservation{ScanID: check.ID, Entry: Entry{Path: "", Kind: EntryDirectory}}); err != nil {
			t.Fatal(err)
		}
		if changed, err := repository.CompleteDirectoryCheck(ctx, check.ID, baseline.ID, at, at); err != nil || changed {
			t.Fatalf("complete stable root check changed=%v err=%v", changed, err)
		}
	}

	completeRoot(10_000)
	if count, owned, err := repository.AbsenceCounts(ctx); err != nil || count != 3 || owned != 3 {
		t.Fatalf("empty-root candidates=%d owned=%d err=%v", count, owned, err)
	}
	for _, path := range []string{"a", "a/file", "b"} {
		candidate, found, err := repository.GetAbsenceCandidate(ctx, path)
		if err != nil || !found || !candidate.BulkHold || candidate.DeleteAfterNS != 10_000+int64(72*time.Hour) {
			t.Fatalf("empty-root candidate %q = %+v found=%v err=%v", path, candidate, found, err)
		}
	}

	// A complete listing that sees the directory again invalidates both its own
	// old absence and descendant evidence; a later child scan must reconfirm it.
	completeRoot(20_000, Entry{Path: "a", Kind: EntryDirectory})
	if _, found, err := repository.GetAbsenceCandidate(ctx, "a"); err != nil || found {
		t.Fatalf("reappeared directory retained candidate: found=%v err=%v", found, err)
	}
	if _, found, err := repository.GetAbsenceCandidate(ctx, "a/file"); err != nil || found {
		t.Fatalf("reappeared directory retained descendant candidate: found=%v err=%v", found, err)
	}
	if err := repository.InvalidateAbsenceScope(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if _, found, err := repository.GetAbsenceCandidate(ctx, "b"); err != nil || found {
		t.Fatalf("uncertain scope retained candidate: found=%v err=%v", found, err)
	}
}

func TestChangedRemoteRootIdentityInvalidatesAbsenceEvidence(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := repository.ConfigureAbsencePolicy(ctx, true, 1); err != nil {
		t.Fatal(err)
	}
	if err := repository.PutEntry(ctx, Entry{Path: "missing", Kind: EntryFile, Owned: true}); err != nil {
		t.Fatal(err)
	}
	complete := func(at int64, remoteID string) {
		t.Helper()
		baseline, err := repository.StartScan(ctx, "", at)
		if err != nil {
			t.Fatal(err)
		}
		if err := repository.PutScanObservation(ctx, ScanObservation{ScanID: baseline.ID, Entry: Entry{Path: "", Kind: EntryDirectory, RemoteID: remoteID}}); err != nil {
			t.Fatal(err)
		}
		if err := repository.CompleteScan(ctx, baseline.ID, at); err != nil {
			t.Fatal(err)
		}
		if err := repository.PutWork(ctx, Work{Path: "", Kind: int(EntryDirectory), State: WorkDirectoryCheck, DueNS: at, Generation: baseline.ID}); err != nil {
			t.Fatal(err)
		}
		check, err := repository.StartScan(ctx, "", at)
		if err != nil {
			t.Fatal(err)
		}
		if err := repository.PutScanObservation(ctx, ScanObservation{ScanID: check.ID, Entry: Entry{Path: "", Kind: EntryDirectory, RemoteID: remoteID}}); err != nil {
			t.Fatal(err)
		}
		if changed, err := repository.CompleteDirectoryCheck(ctx, check.ID, baseline.ID, at, at); err != nil || changed {
			t.Fatalf("stable root check changed=%v err=%v", changed, err)
		}
	}
	complete(10_000, "root-one")
	if _, found, err := repository.GetAbsenceCandidate(ctx, "missing"); err != nil || !found {
		t.Fatalf("initial root identity did not create absence evidence: found=%v err=%v", found, err)
	}
	complete(20_000, "root-two")
	if _, found, err := repository.GetAbsenceCandidate(ctx, "missing"); err != nil || found {
		t.Fatalf("root reuse retained old absence evidence: found=%v err=%v", found, err)
	}
}

func TestV3MigrationAddsPersistedAbsenceHoldPolicy(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`DROP TABLE absence_policy`,
		`ALTER TABLE absence_candidates DROP COLUMN delete_after_ns`,
		`ALTER TABLE absence_candidates DROP COLUMN bulk_hold`,
		`PRAGMA user_version=3`,
	} {
		if _, err := repository.db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var version, enabled int
	var generation int64
	if err := repository.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := repository.db.QueryRowContext(ctx, `SELECT enabled,generation FROM absence_policy WHERE singleton=1`).Scan(&enabled, &generation); err != nil {
		t.Fatal(err)
	}
	if version != repositorySchemaVersion || repository.name != v8Generation || enabled != 0 || generation != testIdentity().PolicyGeneration {
		t.Fatalf("migrated deletion policy: schema=%d generation=%q enabled=%d policy-generation=%d", version, repository.name, enabled, generation)
	}
	if _, err := repository.db.ExecContext(ctx, `SELECT bulk_hold,delete_after_ns FROM absence_candidates LIMIT 0`); err != nil {
		t.Fatalf("migrated candidate hold fields unavailable: %v", err)
	}
	if _, err := repository.db.ExecContext(ctx, `SELECT encrypted FROM entries LIMIT 0`); err != nil {
		t.Fatalf("migrated encrypted coverage field unavailable: %v", err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestNestedDirectoryAbsenceObservationsRemainIndependent(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := repository.ConfigureAbsencePolicy(ctx, true, 1); err != nil {
		t.Fatal(err)
	}
	if err := repository.PutEntry(ctx, Entry{Path: "folder", Kind: EntryDirectory, Owned: true}); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		if err := repository.PutEntry(ctx, Entry{Path: fmt.Sprintf("folder/file-%02d", i), Kind: EntryFile, Owned: true}); err != nil {
			t.Fatal(err)
		}
	}
	complete := func(at int64) {
		t.Helper()
		baseline, err := repository.StartScan(ctx, "folder", at)
		if err != nil {
			t.Fatal(err)
		}
		observations := []ScanObservation{{ScanID: baseline.ID, Entry: Entry{Path: "folder", Kind: EntryDirectory, RemoteID: "folder-id"}}}
		for i := range 9 {
			path := fmt.Sprintf("folder/file-%02d", i)
			observations = append(observations, ScanObservation{ScanID: baseline.ID, Entry: Entry{Path: path, Kind: EntryFile}})
		}
		if err := repository.PutScanObservations(ctx, observations); err != nil {
			t.Fatal(err)
		}
		if err := repository.CompleteScan(ctx, baseline.ID, at); err != nil {
			t.Fatal(err)
		}
		if err := repository.PutWork(ctx, Work{Path: "folder", Kind: int(EntryDirectory), State: WorkDirectoryCheck, DueNS: at, Generation: baseline.ID}); err != nil {
			t.Fatal(err)
		}
		check, err := repository.StartScan(ctx, "folder", at)
		if err != nil {
			t.Fatal(err)
		}
		if err := repository.PutScanObservation(ctx, ScanObservation{ScanID: check.ID, Entry: Entry{Path: "folder", Kind: EntryDirectory, RemoteID: "folder-id"}}); err != nil {
			t.Fatal(err)
		}
		if changed, err := repository.CompleteDirectoryCheck(ctx, check.ID, baseline.ID, at, at); err != nil || changed {
			t.Fatalf("stable nested check changed=%v err=%v", changed, err)
		}
	}
	complete(100_000)
	complete(100_000 + int64(11*time.Minute))
	candidate, found, err := repository.GetAbsenceCandidate(ctx, "folder/file-09")
	if err != nil || !found || candidate.Observations != 2 || candidate.BulkHold {
		t.Fatalf("nested absence candidate = %+v found=%v err=%v", candidate, found, err)
	}
}

func TestDirectoryScanQueuesChangedChildrenAndRequiresStablePostCheck(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	old := []Entry{
		{Path: "", Kind: EntryDirectory, Validator: "root-v1"},
		{Path: "docs", Kind: EntryDirectory, Validator: "docs-v1"},
		{Path: "old.txt", Kind: EntryFile, Validator: "file-v1", RemoteSize: 4},
	}
	if err := repository.PutEntries(ctx, old); err != nil {
		t.Fatal(err)
	}
	scan, err := repository.StartScan(ctx, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	observations := []ScanObservation{
		{ScanID: scan.ID, Entry: Entry{Path: "", Kind: EntryDirectory, Validator: "root-v2"}},
		{ScanID: scan.ID, Entry: Entry{Path: "docs", Kind: EntryDirectory, Validator: "docs-v2"}},
		{ScanID: scan.ID, Entry: Entry{Path: "old.txt", Kind: EntryFile, Validator: "file-v2", RemoteSize: 5}},
	}
	if err := repository.PutScanObservations(ctx, observations); err != nil {
		t.Fatal(err)
	}
	if err := repository.CommitDirectoryScan(ctx, scan.ID, 20, 20); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := repository.GetScan(ctx, scan.ID); err != nil || !ok || !got.Completed {
		t.Fatalf("committed scan = (%+v, %v, %v)", got, ok, err)
	}
	dirs, err := repository.DueWork(ctx, WorkDirectoryScan, 20, WorkCursor{}, 10)
	if err != nil || len(dirs) != 1 || dirs[0].Path != "docs" {
		t.Fatalf("changed directory work = (%+v, %v)", dirs, err)
	}
	files, err := repository.DueWork(ctx, WorkContent, 20, WorkCursor{}, 10)
	if err != nil || len(files) != 1 || files[0].Path != "old.txt" {
		t.Fatalf("changed content work = (%+v, %v)", files, err)
	}
	if dirty, err := repository.HasWorkBelow(ctx, ""); err != nil || !dirty {
		t.Fatalf("root descendants dirty=%v err=%v", dirty, err)
	}
	if err := repository.ResolveWork(ctx, "docs", WorkDirectoryScan); err != nil {
		t.Fatal(err)
	}
	if err := repository.ResolveWork(ctx, "old.txt", WorkContent); err != nil {
		t.Fatal(err)
	}
	check, err := repository.StartScan(ctx, "", 30)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutScanObservations(ctx, []ScanObservation{{ScanID: check.ID, Entry: observations[0].Entry}}); err != nil {
		t.Fatal(err)
	}
	changed, err := repository.CompleteDirectoryCheck(ctx, check.ID, scan.ID, 40, 40)
	if err != nil || changed {
		t.Fatalf("stable root check changed=%v err=%v", changed, err)
	}
	if has, err := repository.HasWork(ctx); err != nil || has {
		t.Fatalf("stable root retained work=%v err=%v", has, err)
	}

	changedScan, err := repository.StartScan(ctx, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutWork(ctx, Work{Path: "", Kind: int(EntryDirectory), State: WorkDirectoryCheck, DueNS: 50, Generation: check.ID}); err != nil {
		t.Fatal(err)
	}
	if err := repository.PutScanObservations(ctx, []ScanObservation{{ScanID: changedScan.ID, Entry: Entry{Path: "", Kind: EntryDirectory, Validator: "root-v3"}}}); err != nil {
		t.Fatal(err)
	}
	changed, err = repository.CompleteDirectoryCheck(ctx, changedScan.ID, check.ID, 60, 60)
	if err != nil || !changed {
		t.Fatalf("changed root check changed=%v err=%v", changed, err)
	}
	dirs, err = repository.DueWork(ctx, WorkDirectoryScan, 60, WorkCursor{}, 10)
	if err != nil || len(dirs) != 1 || dirs[0].Path != "" {
		t.Fatalf("changed root rescan work = (%+v, %v)", dirs, err)
	}
}

func TestFullDirectoryScanQueuesUnchangedChildDirectories(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	current := []Entry{
		{Path: "", Kind: EntryDirectory, Validator: "root-etag", Owned: true},
		{Path: "nested", Kind: EntryDirectory, Validator: "nested-etag", Owned: true},
		{Path: "stable.txt", Kind: EntryFile, Validator: "file-etag", RemoteSize: 4, Owned: true},
	}
	if err := repository.PutEntries(ctx, current); err != nil {
		t.Fatal(err)
	}
	scan, err := repository.StartScan(ctx, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	observations := make([]ScanObservation, 0, len(current))
	for _, entry := range current {
		observations = append(observations, ScanObservation{ScanID: scan.ID, Entry: entry})
	}
	if err := repository.PutScanObservations(ctx, observations); err != nil {
		t.Fatal(err)
	}
	if err := repository.CommitFullDirectoryScan(ctx, scan.ID, 20, 20); err != nil {
		t.Fatal(err)
	}
	fullWork, err := repository.DueWork(ctx, WorkFullScan, 20, WorkCursor{}, 10)
	if err != nil || len(fullWork) != 1 || fullWork[0].Path != "nested" {
		t.Fatalf("unchanged child full-scan work = (%+v, %v), want nested", fullWork, err)
	}
	contentWork, err := repository.DueWork(ctx, WorkContent, 20, WorkCursor{}, 10)
	if err != nil || len(contentWork) != 0 {
		t.Fatalf("unchanged file content work = (%+v, %v), want none", contentWork, err)
	}
	if err := repository.RetryWork(ctx, "nested", WorkFullScan, 30); err != nil {
		t.Fatalf("persist forced-scan cooldown: %v", err)
	}
	if has, err := repository.HasWorkState(ctx, WorkFullScan); err != nil || !has {
		t.Fatalf("cooled-down forced scan exists=%v err=%v", has, err)
	}
}

func TestFullScanWorkSurvivesRepositoryRestart(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutWork(ctx, Work{Path: "", Kind: int(EntryDirectory), State: WorkFullScan, DueNS: 20}); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	work, err := repository.DueWork(ctx, WorkFullScan, 20, WorkCursor{}, 1)
	if err != nil || len(work) != 1 || work[0].Path != "" {
		t.Fatalf("reopened full-enumeration work = (%+v, %v)", work, err)
	}
}

func TestUnresolvedWorkSurvivesRestartAndIncompleteScanIsNotCoverage(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	provisional, err := repository.StartScan(ctx, "lost-access", 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutScanObservations(ctx, []ScanObservation{{ScanID: provisional.ID, Entry: Entry{Path: "lost-access", Kind: EntryDirectory, Validator: "partial"}}}); err != nil {
		t.Fatal(err)
	}
	if err := repository.PutWork(ctx, Work{Path: "lost-access", Kind: int(EntryDirectory), State: WorkDirectoryScan, DueNS: 200, Generation: provisional.ID}); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	work, err := repository.DueWork(ctx, WorkDirectoryScan, 200, WorkCursor{}, 10)
	if err != nil || len(work) != 1 || work[0].Path != "lost-access" {
		t.Fatalf("reopened due work = (%+v, %v)", work, err)
	}
	if scan, ok, err := repository.GetScan(ctx, provisional.ID); err != nil || !ok || scan.Completed {
		t.Fatalf("incomplete scan after reopen = (%+v, %v, %v)", scan, ok, err)
	}
	resumed, err := repository.StartScan(ctx, "lost-access", 300)
	if err != nil {
		t.Fatal(err)
	}
	restarted, ok, err := repository.GetScan(ctx, provisional.ID)
	if err != nil || !ok || restarted.Completed || restarted.Generation <= provisional.Generation {
		t.Fatalf("incomplete scan restart = (%+v, %v, %v)", restarted, ok, err)
	}
	observations, err := repository.ScanObservationsPage(ctx, provisional.ID, nil, 10)
	if err != nil || len(observations) != 0 {
		t.Fatalf("discarded provisional observations = (%+v, %v)", observations, err)
	}
	if resumed.ID != provisional.ID || resumed.Generation <= provisional.Generation {
		t.Fatalf("incomplete scan was not bounded/restarted in place: before=%+v after=%+v", provisional, resumed)
	}
}

func TestRepositoryPagesAtFullMetadataPopulation(t *testing.T) {
	if testing.Short() {
		t.Skip("full population exercise")
	}
	const population = 200_000
	const workPopulation = 10_000
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for start := 0; start < population; start += maxPageSize {
		end := min(start+maxPageSize, population)
		batch := make([]Entry, 0, end-start)
		workBatch := make([]Work, 0, min(end, workPopulation)-min(start, workPopulation))
		for index := start; index < end; index++ {
			batch = append(batch, Entry{Path: fmt.Sprintf("tree/%06d", index), Kind: EntryFile, RemoteID: "remote", Validator: "v1", RemoteSize: int64(index)})
			if index < workPopulation {
				workBatch = append(workBatch, Work{Path: fmt.Sprintf("queued/%06d", index), Kind: int(EntryFile), State: WorkContent, DueNS: 10})
			}
		}
		if err := repository.PutEntries(ctx, batch); err != nil {
			t.Fatalf("insert entries %d..%d: %v", start, end, err)
		}
		if len(workBatch) > 0 {
			if err := repository.PutWorks(ctx, workBatch); err != nil {
				t.Fatalf("insert work %d..%d: %v", start, end, err)
			}
		}
	}
	page, err := repository.EntriesPage(ctx, nil, maxPageSize+100)
	if err != nil || len(page) != maxPageSize {
		t.Fatalf("first page length = %d, error = %v; want bounded %d", len(page), err, maxPageSize)
	}
	count := len(page)
	cursor := page[len(page)-1].Path
	for count < population {
		page, err = repository.EntriesPage(ctx, &cursor, maxPageSize)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 || len(page) > maxPageSize {
			t.Fatalf("page length %d while %d records remain", len(page), population-count)
		}
		count += len(page)
		cursor = page[len(page)-1].Path
	}
	if count != population {
		t.Fatalf("iterated %d entries, want %d", count, population)
	}
	workCount := 0
	var workCursor WorkCursor
	for {
		page, err := repository.DueWork(ctx, WorkContent, 10, workCursor, maxPageSize)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		workCount += len(page)
		last := page[len(page)-1]
		workCursor = WorkCursor{DueNS: last.DueNS, Path: last.Path, Valid: true}
	}
	if workCount != workPopulation {
		t.Fatalf("iterated %d queued items, want %d", workCount, workPopulation)
	}
	if dirty, err := repository.HasWorkBelow(ctx, "queued"); err != nil || !dirty {
		t.Fatalf("full-population dirty-descendant query = (%v, %v)", dirty, err)
	}
	if dirty, err := repository.HasWorkBelow(ctx, "tree"); err != nil || dirty {
		t.Fatalf("unrelated subtree query = (%v, %v)", dirty, err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	// A full-population reopen must recover identity/schema without replaying the
	// complete tree into process memory.
	reopened, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	last, ok, err := reopened.GetEntry(ctx, "tree/199999")
	if err != nil || !ok || last.RemoteSize != 199999 {
		t.Fatalf("full-population lookup = (%+v, %v, %v)", last, ok, err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRepositoryPropagatesWriteAndFileCloseErrors(t *testing.T) {
	ctx := context.Background()
	for _, target := range []string{"write", "sync", "close"} {
		t.Run(target, func(t *testing.T) {
			storage := newTestStorage(t)
			repository, err := openRepository(storage, testIdentity(), Options{})
			if err != nil {
				t.Fatal(err)
			}
			injected := errors.New("injected guarded file failure")
			storage.mu.Lock()
			switch target {
			case "write":
				storage.writeErr = injected
			case "sync":
				storage.syncErr = injected
			case "close":
				storage.closeErr = injected
			}
			storage.mu.Unlock()
			if target != "close" {
				err = repository.PutEntry(ctx, Entry{Path: "failure", Kind: EntryFile})
			} else {
				err = repository.Close()
			}
			if !errors.Is(err, injected) {
				t.Fatalf("operation error = %v, want injected close/write error", err)
			}
			if target != "close" {
				storage.mu.Lock()
				storage.writeErr = nil
				storage.syncErr = nil
				storage.closeErr = nil
				storage.mu.Unlock()
				if _, ok, getErr := repository.GetEntry(ctx, "failure"); getErr != nil || ok {
					t.Fatalf("failed transaction left a committed entry: ok=%v err=%v", ok, getErr)
				}
				if closeErr := repository.Close(); closeErr != nil {
					t.Fatal(closeErr)
				}
			}
		})
	}
}

func TestRepositoryRejectsUnsupportedSchemaWithoutRewriting(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(ctx, "PRAGMA user_version=99"); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := openRepository(storage, testIdentity(), Options{}); err == nil {
		t.Fatal("newer schema was accepted")
	}
	database, err := os.ReadFile(filepath.Join(storage.root, "control", "index.sqlite"))
	if err != nil || len(database) == 0 {
		t.Fatalf("unsupported schema file was removed or rewritten: bytes=%d err=%v", len(database), err)
	}
}

func TestRepositoryRejectsDowngradedNonemptySchemaWithoutRewriting(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutEntry(ctx, Entry{Path: "preserve/me", Kind: EntryFile, RemoteID: "remote"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(ctx, "PRAGMA user_version=0"); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(storage.root, "control", legacyGeneration))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openRepository(storage, testIdentity(), Options{}); err == nil {
		t.Fatal("downgraded nonempty schema was accepted")
	}
	after, err := os.ReadFile(filepath.Join(storage.root, "control", legacyGeneration))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("unsupported downgrade rewrote state: equal=%v err=%v", bytes.Equal(before, after), err)
	}
}

func TestRepositoryRejectsIncompleteSchema(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(ctx, `DROP INDEX work_due_state`); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := openRepository(storage, testIdentity(), Options{}); err == nil {
		t.Fatal("repository accepted a missing required index")
	}
}

func TestRepositoryMigrationPublishesValidatedGenerationAndCompacts(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := Entry{Path: "migration/kept", Kind: EntryFile, RemoteID: "remote-kept", Validator: "v7", RemoteSize: 1 << 40, Owned: true, Digest: bytes.Repeat([]byte{0x7a}, 32)}
	if err := repository.PutEntry(ctx, want); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(ctx, "PRAGMA auto_vacuum=NONE"); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(ctx, "VACUUM"); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(ctx, "PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if repository.name != v8Generation {
		t.Fatalf("active migrated generation = %q", repository.name)
	}
	var version, vacuumMode int
	if err := repository.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := repository.db.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&vacuumMode); err != nil {
		t.Fatal(err)
	}
	if version != repositorySchemaVersion || vacuumMode != 2 {
		t.Fatalf("migrated schema/reclamation mode = %d/%d", version, vacuumMode)
	}
	got, found, err := repository.GetEntry(ctx, want.Path)
	if err != nil || !found || got.RemoteID != want.RemoteID || got.RemoteSize != want.RemoteSize || !got.Owned || !bytes.Equal(got.Digest, want.Digest) {
		t.Fatalf("migration changed entry: %+v found=%v err=%v", got, found, err)
	}
	result, err := repository.Compact(ctx, 64)
	if err != nil || result.PagesAfter > result.PagesBefore || result.PagesFreed < 0 {
		t.Fatalf("bounded compaction = %+v, err=%v", result, err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	if exists, err := generationExists(storage, legacyGeneration); err != nil || exists {
		t.Fatalf("old generation cleanup exists=%v err=%v", exists, err)
	}
	if data, exists, err := readControlFile(storage, maintenanceFile, 1024); err != nil || exists {
		t.Fatalf("completed maintenance marker remains (%q, %v, %v)", data, exists, err)
	}
}

func TestInterruptedMigrationRetainsOldGenerationAndRecovers(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.db.ExecContext(ctx, "PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writeMaintenance(storage, maintenanceRecord{Version: 1, Operation: "migration", From: legacyGeneration, To: v2Generation, MirrorID: testIdentity().MirrorID}); err != nil {
		t.Fatal(err)
	}
	partial, err := os.OpenFile(filepath.Join(storage.root, "control", v2Generation), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := partial.WriteString("partial candidate"); err != nil {
		t.Fatal(err)
	}
	if err := partial.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatalf("recover to old generation: %v", err)
	}
	if reopened.name != legacyGeneration {
		t.Fatalf("recovery selected %q instead of old generation", reopened.name)
	}
	if exists, err := generationExists(storage, v2Generation); err != nil || exists {
		t.Fatalf("owned incomplete candidate exists=%v err=%v", exists, err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestInterruptedMigrationWithMissingSourcePreservesCandidate(t *testing.T) {
	storage := newTestStorage(t)
	if err := writeMaintenance(storage, maintenanceRecord{Version: 1, Operation: "migration", From: legacyGeneration, To: v2Generation, MirrorID: testIdentity().MirrorID}); err != nil {
		t.Fatal(err)
	}
	candidateBytes := []byte("candidate evidence")
	if err := os.WriteFile(filepath.Join(storage.root, "control", v2Generation), candidateBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openRepository(storage, testIdentity(), Options{}); err == nil {
		t.Fatal("missing migration source was silently initialized")
	}
	got, err := os.ReadFile(filepath.Join(storage.root, "control", v2Generation))
	if err != nil || !bytes.Equal(got, candidateBytes) {
		t.Fatalf("candidate evidence was removed: bytes=%q err=%v", got, err)
	}
}

func TestMissingPublishedGenerationDoesNotCreateEmptyIndex(t *testing.T) {
	storage := newTestStorage(t)
	if err := writeActiveGeneration(storage, rebuildGeneration); err != nil {
		t.Fatal(err)
	}
	if _, err := openRepository(storage, testIdentity(), Options{}); err == nil {
		t.Fatal("missing published generation was silently recreated")
	}
	if exists, err := generationExists(storage, rebuildGeneration); err != nil || exists {
		t.Fatalf("missing active generation was created: exists=%v err=%v", exists, err)
	}
}

func TestMigrationReserveAndFilesystemFailuresKeepOldGeneration(t *testing.T) {
	ctx := context.Background()
	for _, failure := range []string{"reserve-bytes", "reserve-inodes", "enospc-write", "readonly-sync", "pointer-rename"} {
		t.Run(failure, func(t *testing.T) {
			storage := newTestStorage(t)
			repository, err := openRepository(storage, testIdentity(), Options{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := repository.db.ExecContext(ctx, "PRAGMA user_version=1"); err != nil {
				t.Fatal(err)
			}
			if err := repository.Close(); err != nil {
				t.Fatal(err)
			}
			repository, err = openRepository(storage, testIdentity(), Options{})
			if err != nil {
				t.Fatal(err)
			}
			switch failure {
			case "reserve-bytes":
				storage.capacitySnapshot = volume.Capacity{AvailableBytes: minimumReserveBytes - 1, AvailableInodes: minimumReserveInodes}
			case "reserve-inodes":
				storage.capacitySnapshot = volume.Capacity{AvailableBytes: minimumReserveBytes, AvailableInodes: minimumReserveInodes - 1}
			case "enospc-write":
				storage.writeErrPath = "/control/index-v2.sqlite"
				storage.writeErr = syscall.ENOSPC
			case "readonly-sync":
				storage.syncErrPath = "/control/index-v2.sqlite"
				storage.syncErr = syscall.EROFS
			case "pointer-rename":
				storage.renameErrFor = activeTempFile
				storage.renameErr = errors.New("injected pointer publication failure")
			}
			if err := repository.Migrate(ctx); err == nil {
				t.Fatal("migration passed the injected failure")
			}
			if err := repository.Close(); err != nil {
				t.Fatal(err)
			}
			storage.renameErr = nil
			storage.renameErrFor = ""
			storage.writeErr = nil
			storage.writeErrPath = ""
			storage.syncErr = nil
			storage.syncErrPath = ""
			storage.capacitySnapshot = volume.Capacity{AvailableBytes: 2 << 30, AvailableInodes: 64}
			recovered, err := openRepository(storage, testIdentity(), Options{})
			if err != nil {
				t.Fatalf("open old generation after failed migration: %v", err)
			}
			if recovered.name != legacyGeneration {
				t.Fatalf("selected generation %q after failed migration", recovered.name)
			}
			if err := recovered.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRebuildDropsUnprovenOwnershipAndRequiresOrderedCompleteSource(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	identity := testIdentity()
	repository, err := openRepository(storage, identity, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutEntry(ctx, Entry{Path: "local/old", Kind: EntryFile, Owned: true, Digest: bytes.Repeat([]byte{1}, 32)}); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	page := []Entry{
		{Path: "remote/a", Kind: EntryFile, RemoteID: "id-a", Validator: "v1", RemoteSize: 3},
		{Path: "remote/b", Kind: EntryDirectory, RemoteID: "id-b", Validator: "v2"},
	}
	if err := rebuildRepository(ctx, storage, identity, func(context.Context, *string, int) ([]Entry, bool, error) {
		return page, true, nil
	}, Options{}); err != nil {
		t.Fatal(err)
	}
	rebuilt, err := openRepository(storage, identity, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := rebuilt.GetEntry(ctx, "local/old"); err != nil || found {
		t.Fatalf("rebuilt index trusted old completion: found=%v err=%v", found, err)
	}
	for _, want := range page {
		got, found, err := rebuilt.GetEntry(ctx, want.Path)
		if err != nil || !found || got.Owned || len(got.Digest) != 0 || got.RemoteID != want.RemoteID {
			t.Fatalf("rebuilt observation %+v found=%v err=%v", got, found, err)
		}
	}
	if err := rebuilt.Close(); err != nil {
		t.Fatal(err)
	}
	secondPage := []Entry{{Path: "remote/c", Kind: EntryFile, RemoteID: "id-c"}}
	if err := rebuildRepository(ctx, storage, identity, func(context.Context, *string, int) ([]Entry, bool, error) {
		return secondPage, true, nil
	}, Options{}); err != nil {
		t.Fatalf("second bounded rebuild: %v", err)
	}
	if active, err := activeGeneration(storage); err != nil || active != rebuildAlternate {
		t.Fatalf("alternating rebuild generation = %q, err=%v", active, err)
	}
	if exists, err := generationExists(storage, rebuildGeneration); err != nil || !exists {
		t.Fatalf("prior complete generation was not retained: exists=%v err=%v", exists, err)
	}

	badStorage := newTestStorage(t)
	old, err := openRepository(badStorage, identity, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	badSource := func(context.Context, *string, int) ([]Entry, bool, error) {
		return []Entry{{Path: "z", Kind: EntryFile}, {Path: "a", Kind: EntryFile}}, true, nil
	}
	if err := rebuildRepository(ctx, badStorage, identity, badSource, Options{}); err == nil {
		t.Fatal("rebuild accepted out-of-order source observations")
	}
	recovered, err := openRepository(badStorage, identity, Options{})
	if err != nil || recovered.name != legacyGeneration {
		t.Fatalf("failed rebuild did not retain old index: repository=%v err=%v", recovered, err)
	}
	if err := recovered.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRebuildPreservesCorruptSourceAndPublishesUnownedRows(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutEntry(ctx, Entry{Path: "old/owned", Kind: EntryFile, Owned: true, Digest: bytes.Repeat([]byte{0x33}, 32)}); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("truncated-corrupt-sqlite-diagnostic")
	if err := os.WriteFile(filepath.Join(storage.root, "control", legacyGeneration), corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	page := []Entry{{Path: "source/current", Kind: EntryFile, RemoteID: "stable-id", Validator: "source-v2", RemoteSize: 17, Owned: false}}
	if err := rebuildRepository(ctx, storage, testIdentity(), func(context.Context, *string, int) ([]Entry, bool, error) {
		return page, true, nil
	}, Options{}); err != nil {
		t.Fatalf("rebuild corrupted index: %v", err)
	}
	retained, err := os.ReadFile(filepath.Join(storage.root, "control", legacyGeneration))
	if err != nil || !bytes.Equal(retained, corrupt) {
		t.Fatalf("corrupt diagnostic changed: data=%q err=%v", retained, err)
	}
	rebuilt, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	entry, found, err := rebuilt.GetEntry(ctx, "source/current")
	if err != nil || !found || entry.Owned || len(entry.Digest) != 0 || entry.RemoteID != "stable-id" {
		t.Fatalf("rebuilt row = %+v found=%v err=%v", entry, found, err)
	}
	if err := rebuilt.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRebuildReopenQueuesUnchangedUnownedContentThroughNestedPaths(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	observations := []Entry{
		{Path: "", Kind: EntryDirectory, RemoteID: "root-id", Validator: "root-etag", ObservedUnixNano: 10},
		{Path: "nested", Kind: EntryDirectory, RemoteID: "nested-id", Validator: "nested-etag", ObservedUnixNano: 11},
		{Path: "nested/file.bin", Kind: EntryFile, RemoteID: "file-id", Validator: `"file-etag"`, RemoteSize: 4, RemoteSizeKnown: true, RemoteChecksum: "SHA256:source", ModifiedUnixNano: 12, ObservedUnixNano: 13},
	}
	if err := rebuildRepository(ctx, storage, testIdentity(), func(context.Context, *string, int) ([]Entry, bool, error) {
		return observations, true, nil
	}, Options{}); err != nil {
		t.Fatalf("rebuild from source observations: %v", err)
	}

	// Reopen the newly selected generation before normal reconciliation resumes.
	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatalf("reopen rebuilt repository: %v", err)
	}
	root, err := repository.StartScan(ctx, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutScanObservations(ctx, []ScanObservation{
		{ScanID: root.ID, Entry: observations[0]},
		{ScanID: root.ID, Entry: observations[1]},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repository.CommitDirectoryScan(ctx, root.ID, 21, 21); err != nil {
		t.Fatal(err)
	}
	content, err := repository.DueWork(ctx, WorkContent, 21, WorkCursor{}, 8)
	if err != nil || len(content) != 0 {
		t.Fatalf("nested file became content work before its directory was enumerated: work=%+v err=%v", content, err)
	}
	directories, err := repository.DueWork(ctx, WorkDirectoryScan, 21, WorkCursor{}, 8)
	if err != nil || len(directories) != 1 || directories[0].Path != "nested" {
		t.Fatalf("unchanged unowned nested directory work=%+v err=%v", directories, err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	// A restart must retain the directory traversal obligation and then enqueue
	// the nested file despite the exact same source metadata.
	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatalf("reopen pending nested work: %v", err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	nested, err := repository.StartScan(ctx, "nested", 22)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.PutScanObservations(ctx, []ScanObservation{
		{ScanID: nested.ID, Entry: observations[1]},
		{ScanID: nested.ID, Entry: observations[2]},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repository.CommitDirectoryScan(ctx, nested.ID, 23, 23); err != nil {
		t.Fatal(err)
	}
	content, err = repository.DueWork(ctx, WorkContent, 23, WorkCursor{}, 8)
	if err != nil || len(content) != 1 || content[0].Path != "nested/file.bin" {
		t.Fatalf("unchanged rebuilt nested file content work=%+v err=%v", content, err)
	}
	entry, found, err := repository.GetEntry(ctx, "nested/file.bin")
	if err != nil || !found || entry.Owned || len(entry.Digest) != 0 {
		t.Fatalf("rebuilt file gained unverified ownership: entry=%+v found=%v err=%v", entry, found, err)
	}
	if entry.RemoteID != observations[2].RemoteID || entry.Validator != observations[2].Validator ||
		entry.RemoteSize != observations[2].RemoteSize || !entry.RemoteSizeKnown ||
		entry.RemoteChecksum != observations[2].RemoteChecksum || entry.ModifiedUnixNano != observations[2].ModifiedUnixNano {
		t.Fatalf("reconciliation changed source metadata during recovery: got=%+v want=%+v", entry, observations[2])
	}
}

func TestIncrementalCompactionUsesBoundedRestartableBatches(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for start := 0; start < 1200; start += maxPageSize {
		end := min(start+maxPageSize, 1200)
		batch := make([]Entry, 0, end-start)
		for index := start; index < end; index++ {
			batch = append(batch, Entry{Path: fmt.Sprintf("compact/%06d", index), Kind: EntryFile, RemoteID: "remote", Validator: strings.Repeat("v", 32)})
		}
		if err := repository.PutEntries(ctx, batch); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repository.db.ExecContext(ctx, `DELETE FROM entries`); err != nil {
		t.Fatal(err)
	}
	result, err := repository.Compact(ctx, 2)
	if err != nil || result.PagesFreed > 2 || result.PagesFreed < 0 {
		t.Fatalf("first compaction batch = %+v, err=%v", result, err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatalf("restart between compaction batches: %v", err)
	}
	for range 10 {
		result, err = repository.Compact(ctx, 2)
		if err != nil {
			t.Fatal(err)
		}
		if result.PagesFreed == 0 {
			break
		}
		if result.PagesFreed > 2 {
			t.Fatalf("incremental vacuum exceeded its batch: %+v", result)
		}
	}
	if err := quickCheck(repository.db); err != nil {
		t.Fatalf("compacted generation failed quick_check: %v", err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestIncrementalCompactionSharesRepositoryWithSustainedDiscoveryWork(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{CacheKiB: 32 * 1024})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	for start := 0; start < 1024; start += maxPageSize {
		end := min(start+maxPageSize, 1024)
		entries := make([]Entry, 0, end-start)
		for index := start; index < end; index++ {
			entries = append(entries, Entry{Path: fmt.Sprintf("compact-backlog/%04d", index), Kind: EntryFile, RemoteID: "remote", Validator: "v"})
		}
		if err := repository.PutEntries(ctx, entries); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repository.db.ExecContext(ctx, `DELETE FROM entries`); err != nil {
		t.Fatal(err)
	}

	compactionDone := make(chan error, 1)
	go func() {
		for range 32 {
			result, compactErr := repository.Compact(ctx, 1)
			if compactErr != nil {
				compactionDone <- compactErr
				return
			}
			if result.PagesFreed > 1 {
				compactionDone <- fmt.Errorf("one-page compaction freed %d pages", result.PagesFreed)
				return
			}
		}
		compactionDone <- nil
	}()

	for index := range 128 {
		path := fmt.Sprintf("new/%04d", index)
		if err := repository.PutWork(ctx, Work{Path: path, Kind: int(EntryFile), State: WorkContent, DueNS: time.Now().UnixNano()}); err != nil {
			t.Fatalf("persist work during compaction at %d: %v", index, err)
		}
		page, err := repository.DueWork(ctx, int(WorkContent), time.Now().UnixNano(), WorkCursor{}, 8)
		if err != nil {
			t.Fatalf("query discovery work during compaction at %d: %v", index, err)
		}
		if len(page) == 0 {
			t.Fatalf("discovery queue stopped making progress at item %d", index)
		}
	}
	if err := <-compactionDone; err != nil {
		t.Fatalf("incremental compaction under discovery backlog: %v", err)
	}
	if hasWork, err := repository.HasWork(ctx); err != nil || !hasWork {
		t.Fatalf("compaction lost durable discovery backlog: hasWork=%v err=%v", hasWork, err)
	}
}

func TestRepositoryMaintenanceAtFullPopulation(t *testing.T) {
	if os.Getenv("NCSYNC_TEST_FULL_MAINTENANCE") != "1" {
		t.Skip("set NCSYNC_TEST_FULL_MAINTENANCE=1 for the 200,000-entry maintenance profile")
	}
	const population = 200_000
	ctx := context.Background()
	storage := newTestStorage(t)
	started := time.Now()
	repository, err := openRepository(storage, testIdentity(), Options{CacheKiB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	openTime := time.Since(started)
	for start := 0; start < population; start += maxPageSize {
		end := min(start+maxPageSize, population)
		batch := make([]Entry, 0, end-start)
		for index := start; index < end; index++ {
			batch = append(batch, fullMaintenanceEntry(index, "source-v1", true))
		}
		if err := repository.PutEntries(ctx, batch); err != nil {
			t.Fatalf("populate entries %d..%d: %v", start, end, err)
		}
	}
	const replayPopulation = 22_102
	for index := 0; index < replayPopulation; index++ {
		intent := Intent{ID: fmt.Sprintf("replay-%06d", index), Version: 1, Kind: 1, Path: fmt.Sprintf("replay/%06d", index), State: 3, CreatedUnixNS: int64(index)}
		if err := repository.PutIntent(ctx, intent); err != nil {
			t.Fatalf("populate replay intent %d: %v", index, err)
		}
	}
	iterateStart := time.Now()
	count := 0
	var cursor *string
	for {
		page, err := repository.EntriesPage(ctx, cursor, maxPageSize)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		count += len(page)
		last := page[len(page)-1].Path
		cursor = &last
	}
	iterationTime := time.Since(iterateStart)
	if count != population {
		t.Fatalf("iterated %d entries; want %d", count, population)
	}
	if _, err := repository.db.ExecContext(ctx, "PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	migrationStart := time.Now()
	if err := repository.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	migrationTime := time.Since(migrationStart)
	replayStart := time.Now()
	intentCount := 0
	intentCursor := IntentCursor{}
	for {
		intents, err := repository.IntentsPage(ctx, 3, intentCursor, maxPageSize)
		if err != nil {
			t.Fatal(err)
		}
		if len(intents) == 0 {
			break
		}
		intentCount += len(intents)
		last := intents[len(intents)-1]
		intentCursor = IntentCursor{CreatedUnixNS: last.CreatedUnixNS, ID: last.ID, Valid: true}
	}
	replayPageTime := time.Since(replayStart)
	if intentCount != replayPopulation {
		t.Fatalf("iterated %d durable replay intents; want %d", intentCount, replayPopulation)
	}
	if _, err := repository.db.ExecContext(ctx, `DELETE FROM entries WHERE path >= 'population/150000'`); err != nil {
		t.Fatal(err)
	}
	compactionStart := time.Now()
	compacted := int64(0)
	for range 128 {
		result, err := repository.Compact(ctx, 128)
		if err != nil {
			t.Fatal(err)
		}
		compacted += result.PagesFreed
		if result.PagesFreed == 0 {
			break
		}
	}
	compactionTime := time.Since(compactionStart)
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	rebuildStart := time.Now()
	if err := rebuildRepository(ctx, storage, testIdentity(), func(_ context.Context, after *string, limit int) ([]Entry, bool, error) {
		start := 0
		if after != nil {
			if _, err := fmt.Sscanf(*after, "population/%06d", &start); err != nil {
				return nil, false, err
			}
			start++
		}
		end := min(start+limit, population)
		page := make([]Entry, 0, end-start)
		for index := start; index < end; index++ {
			page = append(page, fullMaintenanceEntry(index, "source-v2", false))
		}
		return page, end == population, nil
	}, Options{CacheKiB: 4096}); err != nil {
		t.Fatal(err)
	}
	rebuildTime := time.Since(rebuildStart)
	repository, err = openRepository(storage, testIdentity(), Options{CacheKiB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	peakValue := "unavailable"
	if peak, err := os.ReadFile("/sys/fs/cgroup/memory.peak"); err == nil {
		peakValue = strings.TrimSpace(string(peak))
	}
	eventsValue := "unavailable"
	if events, err := os.ReadFile("/sys/fs/cgroup/memory.events"); err == nil {
		eventsValue = strings.ReplaceAll(strings.TrimSpace(string(events)), "\n", ",")
	}
	t.Logf("maintenance entries=%d replay-intents=%d open=%s keyset-iteration=%s migration=%s replay-intent-pages=%s incremental-compaction=%s pages-freed=%d rebuild=%s heap-alloc=%d generation-bytes=%d cgroup-memory-peak=%s cgroup-memory-events=%s", population, replayPopulation, openTime, iterationTime, migrationTime, replayPageTime, compactionTime, compacted, rebuildTime, stats.HeapAlloc, fileSize(t, filepath.Join(storage.root, "control", repository.name)), peakValue, eventsValue)
	page, err := repository.EntriesPage(ctx, nil, maxPageSize)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != maxPageSize {
		t.Fatalf("rebuilt full-population first page length=%d", len(page))
	}
	if page[0].Owned || len(page[0].Digest) != 0 {
		t.Fatalf("rebuilt row retained ownership: %+v", page[0])
	}
	if err := quickCheck(repository.db); err != nil {
		t.Fatal(err)
	}
	remainingIntents, err := repository.IntentsPage(ctx, 3, IntentCursor{}, 1)
	if err != nil || len(remainingIntents) != 0 {
		t.Fatalf("rebuilt index trusted old completion intents: count=%d err=%v", len(remainingIntents), err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRepositoryCacheSensitiveScalingAboveOneGiB(t *testing.T) {
	if os.Getenv("NCSYNC_TEST_CACHE_SCALING") != "1" {
		t.Skip("set NCSYNC_TEST_CACHE_SCALING=1 for the cache-sensitive 200,000-entry profile")
	}
	const population = 200_000
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{CacheKiB: 4 * 1024})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	paths := make([]string, population)
	for start := 0; start < population; start += maxPageSize {
		end := min(start+maxPageSize, population)
		batch := make([]Entry, 0, end-start)
		for index := start; index < end; index++ {
			entry := fullMaintenanceEntry(index, "source-v1", true)
			paths[index] = entry.Path
			batch = append(batch, entry)
		}
		if err := repository.PutEntries(ctx, batch); err != nil {
			t.Fatalf("populate cache profile entries %d..%d: %v", start, end, err)
		}
	}

	type result struct {
		misses   int
		hits     int
		cacheUse int
		elapsed  time.Duration
	}
	measure := func(cacheMiB int) result {
		t.Helper()
		if _, err := repository.db.ExecContext(ctx, fmt.Sprintf("PRAGMA cache_size=-%d", cacheMiB*1024)); err != nil {
			t.Fatalf("set %d-MiB cache target: %v", cacheMiB, err)
		}
		if _, err := repository.db.ExecContext(ctx, "PRAGMA shrink_memory"); err != nil {
			t.Fatalf("clear SQLite page cache at %d MiB: %v", cacheMiB, err)
		}
		readCounter := func(op sqlite.DBStatusOp, reset bool) int {
			t.Helper()
			connection, err := repository.db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			value := 0
			err = connection.Raw(func(raw any) error {
				status, ok := raw.(sqlite.DBStatus)
				if !ok {
					return errors.New("SQLite connection does not expose cache counters")
				}
				current, _, err := status.Status(op, reset)
				value = current
				return err
			})
			if closeErr := connection.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				t.Fatal(err)
			}
			return value
		}
		readCounter(sqlite.DBStatusCacheMiss, true)
		readCounter(sqlite.DBStatusCacheHit, true)
		started := time.Now()
		for round := range 3 {
			for offset := range population {
				// A fixed permutation touches the full primary-key working set without
				// adding random-number generation to the measured cache workload.
				index := (offset*7919 + round*104729) % population
				if _, found, err := repository.GetEntry(ctx, paths[index]); err != nil || !found {
					t.Fatalf("read cache-profile entry %d: found=%t err=%v", index, found, err)
				}
			}
		}
		elapsed := time.Since(started)
		return result{misses: readCounter(sqlite.DBStatusCacheMiss, false),
			hits: readCounter(sqlite.DBStatusCacheHit, false), cacheUse: readCounter(sqlite.DBStatusCacheUsed, false), elapsed: elapsed}
	}

	small := measure(16)
	large := measure(32)
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	cgroupPeak := "unavailable"
	if peak, err := os.ReadFile("/sys/fs/cgroup/memory.peak"); err == nil {
		cgroupPeak = strings.TrimSpace(string(peak))
	}
	cgroupEvents := "unavailable"
	if events, err := os.ReadFile("/sys/fs/cgroup/memory.events"); err == nil {
		cgroupEvents = strings.ReplaceAll(strings.TrimSpace(string(events)), "\n", ",")
	}
	t.Logf("cache-sensitive profile population=%d accesses=%d cache16_misses=%d cache16_hits=%d cache16_used=%d cache16_elapsed=%s cache32_misses=%d cache32_hits=%d cache32_used=%d cache32_elapsed=%s heap_alloc=%d goroutines=%d cgroup_memory_peak=%s cgroup_memory_events=%s", population, population*3, small.misses, small.hits, small.cacheUse, small.elapsed, large.misses, large.hits, large.cacheUse, large.elapsed, memory.HeapAlloc, runtime.NumGoroutine(), cgroupPeak, cgroupEvents)
	if large.misses >= small.misses {
		t.Fatalf("32-MiB cache did not reduce SQLite cache misses on the repeated full-index lookup workload: 16-MiB=%d 32-MiB=%d", small.misses, large.misses)
	}
	if large.cacheUse <= 16<<20 {
		t.Fatalf("32-MiB cache target was not demand-filled above 16 MiB: used=%d", large.cacheUse)
	}
}

func fullMaintenanceEntry(index int, validator string, owned bool) Entry {
	var digest []byte
	if owned {
		digest = bytes.Repeat([]byte{byte(index)}, 32)
	}
	return Entry{
		Path:             fmt.Sprintf("population/%06d-%s", index, strings.Repeat("x", 24+index%48)),
		Kind:             EntryFile,
		RemoteID:         fmt.Sprintf("remote-%016x", index),
		Validator:        validator,
		RemoteSize:       int64(4096 + index%8192),
		ModifiedUnixNano: 1<<60 + int64(index),
		ObservedUnixNano: 1<<60 + int64(index) + 1,
		Owned:            owned,
		Digest:           digest,
	}
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

type testStorage struct {
	root             string
	mu               sync.Mutex
	writeErr         error
	writeErrPath     string
	syncErr          error
	syncErrPath      string
	closeErr         error
	renameErrFor     string
	renameErr        error
	capacitySnapshot volume.Capacity
}

func newTestStorage(t *testing.T) *testStorage {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "control"), 0o700); err != nil {
		t.Fatal(err)
	}
	return &testStorage{root: root}
}

func (s *testStorage) openFile(name string, flags int, mode fs.FileMode) (storageFile, error) {
	if err := validateStoragePath(name); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(s.root, filepath.FromSlash(name)), flags, mode)
	if err != nil {
		return nil, err
	}
	return &testStorageFile{File: file, owner: s}, nil
}

func (s *testStorage) remove(name string) error {
	if err := validateStoragePath(name); err != nil {
		return err
	}
	return os.Remove(filepath.Join(s.root, filepath.FromSlash(name)))
}

func (s *testStorage) rename(oldName, newName string) error {
	if err := validateStoragePath(oldName); err != nil {
		return err
	}
	if err := validateStoragePath(newName); err != nil {
		return err
	}
	s.mu.Lock()
	if oldName == s.renameErrFor && s.renameErr != nil {
		err := s.renameErr
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	return os.Rename(filepath.Join(s.root, filepath.FromSlash(oldName)), filepath.Join(s.root, filepath.FromSlash(newName)))
}

func (s *testStorage) capacity() (volume.Capacity, error) {
	s.mu.Lock()
	capacity := s.capacitySnapshot
	s.mu.Unlock()
	if capacity.AvailableBytes != 0 || capacity.AvailableInodes != 0 {
		return capacity, nil
	}
	return volume.Capacity{AvailableBytes: 2 << 30, AvailableInodes: 64}, nil
}

func (s *testStorage) syncDirectory(name string) error {
	if name != "control" {
		return errors.New("unexpected directory sync")
	}
	directory, err := os.Open(filepath.Join(s.root, name))
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}

func (s *testStorage) revalidate() error { return nil }

func validateStoragePath(name string) error {
	if !strings.HasPrefix(name, "control/") || strings.Contains(name, "..") {
		return errors.New("test storage path escaped control directory")
	}
	return nil
}

type testStorageFile struct {
	*os.File
	owner *testStorage
}

func (f *testStorageFile) WriteAt(buffer []byte, offset int64) (int, error) {
	f.owner.mu.Lock()
	err := f.owner.writeErr
	path := f.owner.writeErrPath
	f.owner.mu.Unlock()
	if err != nil && (path == "" || strings.Contains(f.Name(), path)) {
		return 0, err
	}
	return f.File.WriteAt(buffer, offset)
}

func (f *testStorageFile) Sync() error {
	f.owner.mu.Lock()
	err := f.owner.syncErr
	path := f.owner.syncErrPath
	f.owner.mu.Unlock()
	if err != nil && (path == "" || strings.Contains(f.Name(), path)) {
		return err
	}
	return f.File.Sync()
}

func (f *testStorageFile) Close() error {
	closeErr := f.File.Close()
	f.owner.mu.Lock()
	injected := f.owner.closeErr
	f.owner.mu.Unlock()
	return errors.Join(closeErr, injected)
}

func testIdentity() Identity {
	return Identity{
		Mode:             config.StorageModeDedicated,
		MirrorID:         "AAAAAAAAAAAAAAAAAAAAAA",
		SourceURL:        "https://cloud.example/remote.php/dav",
		Account:          "account",
		RemoteRoot:       "/Documents",
		MountRoot:        "/",
		Filesystem:       "ext4",
		MountSource:      "/dev/test",
		PolicyVersion:    1,
		PolicyGeneration: 1,
	}
}
