package state

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
)

func newPublicationOwnershipRepository(t *testing.T) (*Repository, context.Context) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for _, statement := range []string{
		`CREATE TABLE checkpoints (path TEXT PRIMARY KEY, source_identity TEXT NOT NULL, validator TEXT NOT NULL, byte_offset INTEGER NOT NULL, digest BLOB NOT NULL, artifact_ref TEXT NOT NULL, last_progress_ns INTEGER NOT NULL)`,
		`CREATE TABLE intents (id TEXT PRIMARY KEY, version INTEGER NOT NULL, kind INTEGER NOT NULL, path TEXT NOT NULL, state INTEGER NOT NULL, old_identity TEXT NOT NULL, old_digest BLOB NOT NULL, new_identity TEXT NOT NULL, new_digest BLOB NOT NULL, created_ns INTEGER NOT NULL)`,
		`CREATE TABLE entries (path TEXT PRIMARY KEY, kind INTEGER NOT NULL, remote_id TEXT NOT NULL, validator TEXT NOT NULL, remote_size INTEGER NOT NULL, remote_size_known INTEGER NOT NULL, remote_checksum TEXT NOT NULL, encrypted INTEGER NOT NULL, modified_ns INTEGER NOT NULL, observed_ns INTEGER NOT NULL, owned INTEGER NOT NULL, digest BLOB NOT NULL)`,
		`CREATE TABLE work (path TEXT PRIMARY KEY)`,
		`CREATE TABLE absence_candidates (path TEXT PRIMARY KEY)`,
		`CREATE TABLE audit_repairs (path TEXT PRIMARY KEY)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			t.Fatalf("create publication ownership fixture: %v", err)
		}
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close publication ownership fixture: %v", err)
		}
	})
	return &Repository{db: db, storage: &indexVFS{}}, context.Background()
}

func seedPublicationCheckpoint(t *testing.T, repository *Repository, checkpoint Checkpoint) {
	t.Helper()
	_, err := repository.db.Exec(`INSERT INTO checkpoints(path,source_identity,validator,byte_offset,digest,artifact_ref,last_progress_ns) VALUES(?,?,?,?,?,?,?)`,
		checkpoint.Path, checkpoint.SourceIdentity, checkpoint.Validator, checkpoint.Offset, nonNilBytes(checkpoint.Digest), checkpoint.ArtifactRef, checkpoint.ProgressUnixNS)
	if err != nil {
		t.Fatalf("seed checkpoint: %v", err)
	}
}

func seedPublicationIntent(t *testing.T, repository *Repository, path string, state int) {
	t.Helper()
	_, err := repository.db.Exec(`INSERT INTO intents(id,version,kind,path,state,old_identity,old_digest,new_identity,new_digest,created_ns) VALUES(?,1,1,? ,?,'',X'','',X'',0)`,
		path+"-intent", path, state)
	if err != nil {
		t.Fatalf("seed publication intent: %v", err)
	}
}

func publicationCheckpointExists(t *testing.T, repository *Repository, path, ref string) bool {
	t.Helper()
	var count int
	if err := repository.db.QueryRow(`SELECT count(*) FROM checkpoints WHERE path=? AND artifact_ref=?`, path, ref).Scan(&count); err != nil {
		t.Fatalf("inspect checkpoint: %v", err)
	}
	return count == 1
}

func publicationIntentState(t *testing.T, repository *Repository, id string) int {
	t.Helper()
	var state int
	if err := repository.db.QueryRow(`SELECT state FROM intents WHERE id=?`, id).Scan(&state); err != nil {
		t.Fatalf("inspect intent: %v", err)
	}
	return state
}

func TestPublicationCheckpointRelease(t *testing.T) {
	t.Run("every non-completed state protects both release paths", func(t *testing.T) {
		for _, state := range []int{1, 2, 0, 4, 99} {
			t.Run(fmt.Sprintf("state_%d", state), func(t *testing.T) {
				repository, ctx := newPublicationOwnershipRepository(t)
				path := "pending"
				checkpoint := Checkpoint{Path: path, SourceIdentity: "source", ArtifactRef: "artifact", ProgressUnixNS: 10}
				seedPublicationCheckpoint(t, repository, checkpoint)
				seedPublicationIntent(t, repository, path, state)

				if err := repository.DeleteCheckpoint(ctx, path, checkpoint.ArtifactRef); err == nil {
					t.Fatal("ordinary checkpoint deletion released ownership for unfinished intent")
				}
				if !publicationCheckpointExists(t, repository, path, checkpoint.ArtifactRef) {
					t.Fatal("DeleteCheckpoint removed ownership protected by unfinished intent")
				}
				deleted, err := repository.DeleteAbandonedCheckpoint(ctx, checkpoint, 10)
				if err != nil || deleted {
					t.Fatalf("abandoned checkpoint deletion = %v, %v; want skipped", deleted, err)
				}
				if !publicationCheckpointExists(t, repository, path, checkpoint.ArtifactRef) {
					t.Fatal("DeleteAbandonedCheckpoint removed ownership protected by unfinished intent")
				}
			})
		}
	})

	t.Run("completed intent permits cleanup while exact ownership remains required", func(t *testing.T) {
		repository, ctx := newPublicationOwnershipRepository(t)
		ordinary := Checkpoint{Path: "completed", SourceIdentity: "source", ArtifactRef: "done", ProgressUnixNS: 10}
		seedPublicationCheckpoint(t, repository, ordinary)
		seedPublicationIntent(t, repository, ordinary.Path, 3)
		if err := repository.DeleteCheckpoint(ctx, ordinary.Path, ordinary.ArtifactRef); err != nil {
			t.Fatalf("completed intent blocked exact checkpoint deletion: %v", err)
		}

		abandoned := Checkpoint{Path: "abandoned", SourceIdentity: "source", ArtifactRef: "new-owner", ProgressUnixNS: 11}
		seedPublicationCheckpoint(t, repository, abandoned)
		stale := abandoned
		stale.ArtifactRef = "old-owner"
		if err := repository.DeleteCheckpoint(ctx, stale.Path, stale.ArtifactRef); err == nil {
			t.Fatal("stale exact-reference owner unexpectedly deleted checkpoint")
		}
		stale = abandoned
		stale.ArtifactRef = "old-owner"
		if deleted, err := repository.DeleteAbandonedCheckpoint(ctx, stale, 20); err != nil || deleted {
			t.Fatalf("stale abandoned artifact-reference deletion = %v, %v; want skipped", deleted, err)
		}
		stale = abandoned
		stale.ProgressUnixNS--
		if deleted, err := repository.DeleteAbandonedCheckpoint(ctx, stale, 20); err != nil || deleted {
			t.Fatalf("stale abandoned progress deletion = %v, %v; want skipped", deleted, err)
		}
		if !publicationCheckpointExists(t, repository, abandoned.Path, abandoned.ArtifactRef) {
			t.Fatal("stale owner deleted a newer checkpoint")
		}
		if deleted, err := repository.DeleteAbandonedCheckpoint(ctx, abandoned, 11); err != nil || !deleted {
			t.Fatalf("exact abandoned checkpoint deletion = %v, %v; want deleted", deleted, err)
		}
	})

	t.Run("unreadable intent state is an error and not absence", func(t *testing.T) {
		repository, ctx := newPublicationOwnershipRepository(t)
		checkpoint := Checkpoint{Path: "unreadable", SourceIdentity: "source", ArtifactRef: "artifact", ProgressUnixNS: 10}
		seedPublicationCheckpoint(t, repository, checkpoint)
		if _, err := repository.db.Exec(`DROP TABLE intents`); err != nil {
			t.Fatal(err)
		}
		if err := repository.DeleteCheckpoint(ctx, checkpoint.Path, checkpoint.ArtifactRef); err == nil {
			t.Fatal("DeleteCheckpoint treated unreadable intents as absent")
		}
		if deleted, err := repository.DeleteAbandonedCheckpoint(ctx, checkpoint, 10); err == nil || deleted {
			t.Fatalf("DeleteAbandonedCheckpoint with unreadable intents = %v, %v; want error", deleted, err)
		}
		if !publicationCheckpointExists(t, repository, checkpoint.Path, checkpoint.ArtifactRef) {
			t.Fatal("failed intent-state query released checkpoint ownership")
		}
	})

	t.Run("CompleteIntent consumes only its checkpoint and completes atomically", func(t *testing.T) {
		repository, ctx := newPublicationOwnershipRepository(t)
		checkpoint := Checkpoint{Path: "published", SourceIdentity: "source", ArtifactRef: "artifact", ProgressUnixNS: 10}
		seedPublicationCheckpoint(t, repository, checkpoint)
		seedPublicationIntent(t, repository, checkpoint.Path, 2)
		intent := Intent{ID: checkpoint.Path + "-intent", Version: 1, Path: checkpoint.Path}
		if err := repository.CompleteIntent(ctx, intent, nil, checkpoint.ArtifactRef); err != nil {
			t.Fatalf("complete publication intent: %v", err)
		}
		if publicationCheckpointExists(t, repository, checkpoint.Path, checkpoint.ArtifactRef) {
			t.Fatal("CompleteIntent retained its consumed checkpoint")
		}
		if got := publicationIntentState(t, repository, intent.ID); got != 3 {
			t.Fatalf("completed intent state = %d, want 3", got)
		}

		rollbackCheckpoint := Checkpoint{Path: "invalid-state", SourceIdentity: "source", ArtifactRef: "rollback", ProgressUnixNS: 10}
		seedPublicationCheckpoint(t, repository, rollbackCheckpoint)
		seedPublicationIntent(t, repository, rollbackCheckpoint.Path, 99)
		rollbackIntent := Intent{ID: rollbackCheckpoint.Path + "-intent", Version: 1, Path: rollbackCheckpoint.Path}
		if err := repository.CompleteIntent(ctx, rollbackIntent, nil, rollbackCheckpoint.ArtifactRef); err == nil {
			t.Fatal("CompleteIntent accepted invalid intent state")
		}
		if !publicationCheckpointExists(t, repository, rollbackCheckpoint.Path, rollbackCheckpoint.ArtifactRef) {
			t.Fatal("failed CompleteIntent did not roll back checkpoint consumption")
		}
	})
}
