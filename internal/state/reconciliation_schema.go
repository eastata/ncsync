package state

// These are the exact definitions persisted by the schema 9 writer. Compatibility
// is deliberately limited to that format, not arbitrary SQLite schemas with
// matching column names. Comparing the complete definitions also checks types,
// keys, nullability, defaults, CHECKs, collations, WITHOUT ROWID and index
// uniqueness, ordering, ownership and predicates before any upgrade writes.
type repositorySchemaObject struct {
	name, table, definition string
}

var legacySchemaObjects = []repositorySchemaObject{
	{"repository_identity", "repository_identity", `CREATE TABLE repository_identity (singleton INTEGER PRIMARY KEY CHECK(singleton=1), mirror_id TEXT NOT NULL, source_url TEXT NOT NULL, account TEXT NOT NULL, remote_root TEXT NOT NULL, policy_version INTEGER NOT NULL, policy_generation INTEGER NOT NULL)`},
	{"entries", "entries", `CREATE TABLE entries (path TEXT PRIMARY KEY, kind INTEGER NOT NULL CHECK(kind IN (1,2)), remote_id TEXT NOT NULL, validator TEXT NOT NULL, remote_size INTEGER NOT NULL CHECK(remote_size>=0), remote_size_known INTEGER NOT NULL CHECK(remote_size_known IN (0,1)), remote_checksum TEXT NOT NULL, encrypted INTEGER NOT NULL CHECK(encrypted IN (0,1)), modified_ns INTEGER NOT NULL, observed_ns INTEGER NOT NULL, owned INTEGER NOT NULL CHECK(owned IN (0,1)), digest BLOB NOT NULL CHECK(length(digest) IN (0,32))) WITHOUT ROWID`},
	{"scans", "scans", `CREATE TABLE scans (id INTEGER PRIMARY KEY, prefix TEXT NOT NULL, generation INTEGER NOT NULL, state INTEGER NOT NULL CHECK(state IN (0,1)), started_ns INTEGER NOT NULL, completed_ns INTEGER NOT NULL)`},
	{"scans_prefix_generation", "scans", `CREATE INDEX scans_prefix_generation ON scans(prefix,generation,id)`},
	{"scan_observations", "scan_observations", `CREATE TABLE scan_observations (scan_id INTEGER NOT NULL, path TEXT NOT NULL, kind INTEGER NOT NULL CHECK(kind IN (1,2)), remote_id TEXT NOT NULL, validator TEXT NOT NULL, remote_size INTEGER NOT NULL CHECK(remote_size>=0), remote_size_known INTEGER NOT NULL CHECK(remote_size_known IN (0,1)), remote_checksum TEXT NOT NULL, encrypted INTEGER NOT NULL CHECK(encrypted IN (0,1)), modified_ns INTEGER NOT NULL, observed_ns INTEGER NOT NULL, PRIMARY KEY(scan_id,path)) WITHOUT ROWID`},
	{"scan_observations_path", "scan_observations", `CREATE INDEX scan_observations_path ON scan_observations(scan_id,path)`},
	{"work", "work", `CREATE TABLE work (path TEXT PRIMARY KEY, kind INTEGER NOT NULL, state INTEGER NOT NULL, due_ns INTEGER NOT NULL, priority INTEGER NOT NULL, generation INTEGER NOT NULL, attempts INTEGER NOT NULL CHECK(attempts>=0)) WITHOUT ROWID`},
	{"work_due_state", "work", `CREATE INDEX work_due_state ON work(state,due_ns,priority,path)`},
	{"absence_candidates", "absence_candidates", `CREATE TABLE absence_candidates (path TEXT PRIMARY KEY, scan_id INTEGER NOT NULL, first_seen_ns INTEGER NOT NULL, last_seen_ns INTEGER NOT NULL, observations INTEGER NOT NULL CHECK(observations>=0), policy_generation INTEGER NOT NULL, bulk_hold INTEGER NOT NULL DEFAULT 0 CHECK(bulk_hold IN (0,1)), delete_after_ns INTEGER NOT NULL DEFAULT 0) WITHOUT ROWID`},
	{"absence_scan", "absence_candidates", `CREATE INDEX absence_scan ON absence_candidates(scan_id,path)`},
	{"absence_policy", "absence_policy", `CREATE TABLE absence_policy (singleton INTEGER PRIMARY KEY CHECK(singleton=1), enabled INTEGER NOT NULL CHECK(enabled IN (0,1)), generation INTEGER NOT NULL CHECK(generation>=0))`},
	{"checkpoints", "checkpoints", `CREATE TABLE checkpoints (path TEXT PRIMARY KEY, source_identity TEXT NOT NULL, validator TEXT NOT NULL, byte_offset INTEGER NOT NULL CHECK(byte_offset>=0), digest BLOB NOT NULL CHECK(length(digest) IN (0,32)), artifact_ref TEXT NOT NULL, last_progress_ns INTEGER NOT NULL CHECK(last_progress_ns>=0)) WITHOUT ROWID`},
	{"intents", "intents", `CREATE TABLE intents (id TEXT PRIMARY KEY, version INTEGER NOT NULL, kind INTEGER NOT NULL, path TEXT NOT NULL, state INTEGER NOT NULL, old_identity TEXT NOT NULL, old_digest BLOB NOT NULL CHECK(length(old_digest) IN (0,32)), new_identity TEXT NOT NULL, new_digest BLOB NOT NULL CHECK(length(new_digest) IN (0,32)), created_ns INTEGER NOT NULL) WITHOUT ROWID`},
	{"intents_state_created", "intents", `CREATE INDEX intents_state_created ON intents(state,created_ns,id)`},
	{"audit_progress", "audit_progress", `CREATE TABLE audit_progress (kind INTEGER PRIMARY KEY CHECK(kind IN (1,2)), cursor TEXT NOT NULL, cursor_valid INTEGER NOT NULL CHECK(cursor_valid IN (0,1)), cycle_started_ns INTEGER NOT NULL, cycle_seen INTEGER NOT NULL CHECK(cycle_seen>=0), cycle_missed INTEGER NOT NULL CHECK(cycle_missed>=0), last_complete_ns INTEGER NOT NULL, last_missed INTEGER NOT NULL CHECK(last_missed>=0))`},
	{"audit_repairs", "audit_repairs", `CREATE TABLE audit_repairs (path TEXT PRIMARY KEY, detected_ns INTEGER NOT NULL CHECK(detected_ns>=0)) WITHOUT ROWID`},
}

const reconciliationSuccessDDL = `CREATE TABLE reconciliation_success (singleton INTEGER PRIMARY KEY CHECK(singleton=1), last_success_ns INTEGER CHECK(last_success_ns IS NULL OR (typeof(last_success_ns)='integer' AND last_success_ns>0)))`

func schemaObjects(version int) []repositorySchemaObject {
	objects := append([]repositorySchemaObject(nil), legacySchemaObjects...)
	if version == repositorySchemaVersion {
		objects = append(objects, repositorySchemaObject{"reconciliation_success", "reconciliation_success", reconciliationSuccessDDL})
	}
	return objects
}
