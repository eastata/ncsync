package publisher

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestPublishFileDurablyReplacesOwnedContent(t *testing.T) {
	p, storage, repo := testPublisher(t)
	ctx := context.Background()
	old := []byte("complete old version")
	storage.putFile("mirror/item", old, 0o644)
	repo.entries["item"] = ownedFile("item", old)
	entry, stage := stageFile(storage, repo, "item", []byte("verified replacement"), 1_700_000_000_000_000_123)
	repo.work[entry.Path] = true

	if err := p.PublishFile(ctx, entry, stage); err != nil {
		t.Fatal(err)
	}
	if got := storage.fileBytes("mirror/item"); !bytes.Equal(got, []byte("verified replacement")) {
		t.Fatalf("published content = %q", got)
	}
	if got := storage.nodes["mirror/item"].mode.Perm(); got != 0o644 {
		t.Fatalf("published file mode = %o", got)
	}
	if got := storage.nodes["mirror/item"].modTime.UnixNano(); got != entry.ModifiedUnixNano {
		t.Fatalf("published mtime = %d, want %d", got, entry.ModifiedUnixNano)
	}
	if !repo.entries["item"].Owned || !bytes.Equal(repo.entries["item"].Digest, entry.Digest) {
		t.Fatalf("repository ownership was not completed: %+v", repo.entries["item"])
	}
	if repo.checkpoints["item"].ArtifactRef != "" || len(repo.intents) != 0 || repo.work["item"] {
		t.Fatalf("completion left checkpoint/intent/work: checkpoints=%v intents=%v work=%v", repo.checkpoints, repo.intents, repo.work)
	}
	if _, ok := storage.nodes["control/staging/0123456789abcdef0123456789abcdef"]; ok {
		t.Fatal("published artifact remains in private staging")
	}
}

func TestAuditEvidenceAllowsJournaledRepairOfDamagedOwnedFile(t *testing.T) {
	p, storage, repo := testPublisher(t)
	ctx := context.Background()
	old := []byte("same-size-corruption")
	storage.putFile("mirror/item", old, 0o644)
	repo.entries["item"] = ownedFile("item", []byte("previous valid content"))
	repo.auditRepairs["item"] = true
	entry, stage := stageFile(storage, repo, "item", []byte("verified replacement"), 1_700_000_000_000_000_123)

	if err := p.PublishFile(ctx, entry, stage); err != nil {
		t.Fatalf("publish verified replacement after independent mismatch: %v", err)
	}
	if got := storage.fileBytes("mirror/item"); !bytes.Equal(got, []byte("verified replacement")) {
		t.Fatalf("repaired file content=%q", got)
	}
	if repo.auditRepairs["item"] {
		t.Fatal("successful journaled publication retained resolved audit evidence")
	}
}

func TestPublisherRequiresInitialReplayBeforeMutation(t *testing.T) {
	storage := newFakeStorage()
	repo := newFakeRepository()
	p, err := newPublisher(storage, repo)
	if err != nil {
		t.Fatal(err)
	}
	entry, stage := stageFile(storage, repo, "item", []byte("content"), 0)
	if err := p.PublishFile(context.Background(), entry, stage); !errors.Is(err, ErrNeedsReplay) {
		t.Fatalf("publication before recovery error = %v", err)
	}
	if storage.nodes["mirror/item"] != nil || len(repo.intents) != 0 {
		t.Fatal("initial-replay gate allowed a mutation")
	}
	if err := p.Replay(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := p.PublishFile(context.Background(), entry, stage); err != nil {
		t.Fatal(err)
	}
}

func TestPublisherReplaySupportsVersionOneFileIntent(t *testing.T) {
	p, storage, repo := testPublisher(t)
	entry, stage := stageFile(storage, repo, "legacy", []byte("legacy staged content"), 0)
	intent, err := p.newIntent(entry.Path, intentFile, state.Entry{}, false, stage,
		entry.ModifiedUnixNano, entry.RemoteSize, entry.Digest)
	if err != nil {
		t.Fatal(err)
	}
	intent.Version = legacyVersion
	intent.NewIdentity, err = encodeIdentity(newIdentity{Kind: state.EntryFile, Ref: stage,
		ModifiedUnixNS: entry.ModifiedUnixNano, Size: entry.RemoteSize})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateIntent(context.Background(), intent); err != nil {
		t.Fatal(err)
	}
	if err := p.Replay(context.Background()); err != nil {
		t.Fatalf("replay legacy v1 file intent: %v", err)
	}
	if !bytes.Equal(storage.fileBytes("mirror/legacy"), []byte("legacy staged content")) || len(repo.intents) != 0 || !repo.entries["legacy"].Owned {
		t.Fatalf("legacy v1 intent did not replay: file=%q entry=%+v intents=%+v", storage.fileBytes("mirror/legacy"), repo.entries["legacy"], repo.intents)
	}
}

func TestIndependentReclamationDeletesOnlyAgedCompletedIntentArtifacts(t *testing.T) {
	p, storage, repo := testPublisher(t)
	ctx := context.Background()
	completedPath := "control/retired/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.old"
	completedBytes := []byte("retired complete bytes")
	storage.putFile(completedPath, completedBytes, 0o600)
	completed := retiredDeletionIntent("completed-old", completedPath, completedBytes, statePublished, 10)
	repo.intents[completed.ID] = completed

	pendingPath := "control/retired/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.old"
	pendingBytes := []byte("recovery evidence")
	storage.putFile(pendingPath, pendingBytes, 0o600)
	pending := retiredDeletionIntent("pending-old", pendingPath, pendingBytes, stateRetired, 10)
	repo.intents[pending.ID] = pending
	next, done, err := p.ReclaimPublished(ctx, state.IntentCursor{}, 20, 8, 1024, 8)
	if err != nil || !done || !next.Valid || next.ID != completed.ID {
		t.Fatalf("ReclaimPublished() = (%+v, %v, %v)", next, done, err)
	}
	if _, exists := storage.nodes[completedPath]; exists {
		t.Fatal("completed retired object remains after reclamation")
	}
	if _, exists := storage.nodes[pendingPath]; !exists {
		t.Fatal("unfinished retirement recovery evidence was reclaimed")
	}
	if _, exists := repo.intents[pending.ID]; !exists {
		t.Fatal("unfinished publication intent was removed")
	}
}

func TestIndependentReclamationReplaysAfterUnlinkBeforeIntentDelete(t *testing.T) {
	p, storage, repo := testPublisher(t)
	ctx := context.Background()
	path := "control/retired/cccccccccccccccccccccccccccccccc.old"
	data := []byte("retired complete bytes")
	storage.putFile(path, data, 0o600)
	intent := retiredDeletionIntent("crash-after-unlink", path, data, statePublished, 10)
	repo.intents[intent.ID] = intent
	repo.commitDurable()
	repo.fail = "delete-intent"
	if _, _, err := p.ReclaimPublished(ctx, state.IntentCursor{}, 20, 8, 1024, 8); err == nil {
		t.Fatal("injected intent delete failure was hidden")
	}
	if _, exists := storage.nodes[path]; exists {
		t.Fatal("retired object was not unlinked before the injected commit failure")
	}
	if _, exists := repo.intents[intent.ID]; !exists {
		t.Fatal("replay evidence was dropped after unlink")
	}
	if err := p.Replay(ctx); err != nil {
		t.Fatalf("replay after unlink-before-intent-delete crash: %v", err)
	}
	if _, exists := repo.intents[intent.ID]; exists {
		t.Fatal("replay did not resolve the completed intent")
	}
}

func retiredDeletionIntent(id, path string, data []byte, status int, created int64) state.Intent {
	digest := sha256.Sum256(data)
	identity, err := encodeIdentity(objectIdentity{
		Kind: state.EntryFile, Ref: path, AbsenceScanID: 1, FirstSeenNS: 1,
		LastSeenNS: 2, Observations: 2, PolicyGeneration: 1,
	})
	if err != nil {
		panic(err)
	}
	return state.Intent{ID: id, Version: intentVersion, Kind: intentDelete, Path: "retired/path", State: status,
		OldIdentity: identity, OldDigest: digest[:], CreatedUnixNS: created}
}

func TestReplayFinishesPublicationAfterBarrierAndStateFailures(t *testing.T) {
	cases := []struct {
		name string
		fail string
		nth  int
	}{
		{name: "rename", fail: "rename", nth: 1},
		{name: "destination directory sync", fail: "sync:mirror", nth: 1},
		{name: "staging directory sync after move", fail: "sync:control/staging", nth: 2},
		{name: "metadata mode", fail: "file-chmod", nth: 1},
		{name: "metadata time", fail: "file-chtimes", nth: 2},
		{name: "published file sync", fail: "file-sync", nth: 2},
		{name: "retirement-state transaction", fail: "advance", nth: 1},
		{name: "completion transaction", fail: "complete", nth: 1},
		{name: "intent removal transaction", fail: "delete-intent", nth: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, storage, repo := testPublisher(t)
			ctx := context.Background()
			entry, stage := stageFile(storage, repo, "item", []byte("new data"), 1_700_000_000_000_000_123)
			if tc.fail == "complete" || tc.fail == "delete-intent" || tc.fail == "advance" {
				repo.fail = tc.fail
			} else {
				storage.failAt[tc.fail] = tc.nth
			}
			if err := p.PublishFile(ctx, entry, stage); err == nil {
				t.Fatalf("injected %s failure was not returned", tc.name)
			}
			if !errors.Is(p.checkReady(), ErrBlocked) {
				t.Fatal("unsafe publisher did not pause after a failed barrier")
			}
			delete(storage.failAt, tc.fail)
			repo.fail = ""
			if err := p.Replay(ctx); err != nil {
				t.Fatalf("replay after %s failure: %v", tc.name, err)
			}
			if !bytes.Equal(storage.fileBytes("mirror/item"), []byte("new data")) {
				t.Fatalf("replay failed to publish content: %q", storage.fileBytes("mirror/item"))
			}
			if len(repo.intents) != 0 || repo.checkpoints["item"].ArtifactRef != "" {
				t.Fatalf("replay left durable work: intents=%v checkpoints=%v", repo.intents, repo.checkpoints)
			}
			if err := p.Replay(ctx); err != nil {
				t.Fatalf("second replay was not idempotent: %v", err)
			}
		})
	}
}

func TestPublisherTypeChangesAndOwnedDeletion(t *testing.T) {
	t.Run("file to directory to file", func(t *testing.T) {
		p, storage, repo := testPublisher(t)
		ctx := context.Background()
		old := []byte("old file")
		storage.putFile("mirror/node", old, 0o644)
		repo.entries["node"] = ownedFile("node", old)
		// The remote observation already reports the new directory type while
		// durable local ownership still proves the old object is a file.
		repo.entries["node"] = state.Entry{Path: "node", Kind: state.EntryDirectory, Owned: true, Digest: append([]byte(nil), repo.entries["node"].Digest...)}
		if err := p.EnsureDirectory(ctx, state.Entry{Path: "node", Kind: state.EntryDirectory, Owned: true}); err != nil {
			t.Fatal(err)
		}
		if node := storage.nodes["mirror/node"]; node == nil || !node.dir {
			t.Fatal("file was not replaced by a directory")
		}
		entry, stage := stageFile(storage, repo, "node", []byte("new file"), 0)
		if err := p.PublishFile(ctx, entry, stage); err != nil {
			t.Fatal(err)
		}
		if got := storage.fileBytes("mirror/node"); !bytes.Equal(got, []byte("new file")) {
			t.Fatalf("directory was not replaced by a file: %q", got)
		}
	})

	t.Run("directory deletion refuses descendants", func(t *testing.T) {
		p, storage, repo := testPublisher(t)
		ctx := context.Background()
		storage.putDir("mirror/tree", 0o755)
		storage.putFile("mirror/tree/user-data", []byte("keep"), 0o644)
		repo.entries["tree"] = state.Entry{Path: "tree", Kind: state.EntryDirectory, Owned: true}
		repo.candidates["tree"] = confirmedAbsence("tree")
		if err := p.DeleteOwned(ctx, "tree"); err == nil {
			t.Fatal("nonempty owned directory was deleted")
		}
		if !bytes.Equal(storage.fileBytes("mirror/tree/user-data"), []byte("keep")) || len(repo.intents) != 0 {
			t.Fatal("blocked directory deletion changed data or created an intent")
		}
	})

	t.Run("owned file deletion", func(t *testing.T) {
		p, storage, repo := testPublisher(t)
		ctx := context.Background()
		old := []byte("owned data")
		storage.putFile("mirror/remove", old, 0o644)
		repo.entries["remove"] = ownedFile("remove", old)
		repo.candidates["remove"] = confirmedAbsence("remove")
		if err := p.DeleteOwned(ctx, "remove"); err != nil {
			t.Fatal(err)
		}
		if _, exists := storage.nodes["mirror/remove"]; exists {
			t.Fatal("owned file remains after deletion")
		}
		if _, exists := repo.entries["remove"]; exists || len(repo.intents) != 0 {
			t.Fatalf("delete completion remains in repository: entries=%v intents=%v", repo.entries, repo.intents)
		}
	})

	t.Run("directory retirement unlink is replayable", func(t *testing.T) {
		p, storage, repo := testPublisher(t)
		storage.putDir("mirror/empty", 0o755)
		repo.entries["empty"] = state.Entry{Path: "empty", Kind: state.EntryDirectory, Owned: true}
		entry, stage := stageFile(storage, repo, "empty", []byte("file replacement"), 0)
		// As above, reconciliation may commit the new remote type before the
		// publisher retires the locally owned old object.
		repo.entries["empty"] = state.Entry{Path: "empty", Kind: state.EntryFile, Owned: true}
		storage.failAt["remove-directory"] = 1
		if err := p.PublishFile(context.Background(), entry, stage); err == nil {
			t.Fatal("retired-directory removal failure was ignored")
		}
		delete(storage.failAt, "remove-directory")
		if err := p.Replay(context.Background()); err != nil {
			t.Fatalf("replay after retired-directory removal failure: %v", err)
		}
		if got := storage.fileBytes("mirror/empty"); !bytes.Equal(got, []byte("file replacement")) || len(repo.intents) != 0 {
			t.Fatalf("directory-to-file replay failed: data=%q intents=%v", got, repo.intents)
		}
	})
}

func TestPublisherPreservesUnknownDestinationAndStagedBytes(t *testing.T) {
	p, storage, repo := testPublisher(t)
	entry, stage := stageFile(storage, repo, "unowned", []byte("replacement"), 0)
	storage.putFile("mirror/unowned", []byte("user data"), 0o644)
	if err := p.PublishFile(context.Background(), entry, stage); err == nil {
		t.Fatal("publisher overwrote unowned destination data")
	}
	if got := storage.fileBytes("mirror/unowned"); string(got) != "user data" {
		t.Fatalf("unowned destination changed: %q", got)
	}
	if got := storage.fileBytes(stage); string(got) != "replacement" {
		t.Fatalf("staged replacement was destroyed: %q", got)
	}
	if len(repo.intents) != 0 {
		t.Fatal("publisher journaled an unowned destination change")
	}
}

func TestPublishFileRebuildRecoveryRequiresContentEquality(t *testing.T) {
	t.Run("matching local bytes are journaled and adopted", func(t *testing.T) {
		p, storage, repo := testPublisher(t)
		ctx := context.Background()
		content := []byte("same independently validated bytes")
		storage.putFile("mirror/rebuilt", content, 0o600)
		localIdentity := storage.nodes["mirror/rebuilt"].id
		repo.entries["rebuilt"] = state.Entry{Path: "rebuilt", Kind: state.EntryFile, RemoteID: "rebuilt-remote",
			Validator: "rebuilt-validator", RemoteSize: int64(len(content)), Owned: false}
		entry, stage := stageFile(storage, repo, "rebuilt", content, 1_700_000_000_000_000_123)

		if err := p.PublishFile(ctx, entry, stage); err != nil {
			t.Fatalf("publish matching rebuilt file: %v", err)
		}
		if !bytes.Equal(storage.fileBytes("mirror/rebuilt"), content) || storage.nodes["mirror/rebuilt"].id != localIdentity || !repo.entries["rebuilt"].Owned || !equal(repo.entries["rebuilt"].Digest, entry.Digest) {
			t.Fatalf("matching file was not adopted from verified publication: file=%q entry=%+v", storage.fileBytes("mirror/rebuilt"), repo.entries["rebuilt"])
		}
		if len(repo.intents) != 0 || repo.checkpoints["rebuilt"].ArtifactRef != "" {
			t.Fatalf("matching publication left recovery state: intents=%v checkpoint=%+v", repo.intents, repo.checkpoints["rebuilt"])
		}
	})

	t.Run("conflicting local bytes remain untouched", func(t *testing.T) {
		p, storage, repo := testPublisher(t)
		local := []byte("unknown user data")
		storage.putFile("mirror/rebuilt", local, 0o600)
		repo.entries["rebuilt"] = state.Entry{Path: "rebuilt", Kind: state.EntryFile, Owned: false}
		entry, stage := stageFile(storage, repo, "rebuilt", []byte("different validated content"), 0)

		if err := p.PublishFile(context.Background(), entry, stage); err == nil {
			t.Fatal("conflicting unowned file was accepted")
		}
		if !bytes.Equal(storage.fileBytes("mirror/rebuilt"), local) || !bytes.Equal(storage.fileBytes(stage), []byte("different validated content")) {
			t.Fatal("conflicting local data or its recovery artifact changed")
		}
		if repo.entries["rebuilt"].Owned || len(repo.intents) != 0 {
			t.Fatal("conflict gained ownership or a publication intent")
		}
	})
}

func TestEnsureDirectoryTraversesUnownedRebuiltNestedDirectories(t *testing.T) {
	p, storage, repo := testPublisher(t)
	ctx := context.Background()
	storage.putDir("mirror/rebuilt", 0o755)
	storage.putDir("mirror/rebuilt/nested", 0o755)
	storage.putFile("mirror/rebuilt/nested/user-data", []byte("preserve"), 0o600)
	repo.entries["rebuilt"] = state.Entry{Path: "rebuilt", Kind: state.EntryDirectory, Owned: false}
	repo.entries["rebuilt/nested"] = state.Entry{Path: "rebuilt/nested", Kind: state.EntryDirectory, Owned: false}

	for _, path := range []string{"rebuilt", "rebuilt/nested"} {
		if err := p.EnsureDirectory(ctx, repo.entries[path]); err != nil {
			t.Fatalf("traverse existing unowned directory %q: %v", path, err)
		}
		if repo.entries[path].Owned {
			t.Fatalf("existing directory %q was claimed without a publisher-created identity", path)
		}
	}
	repo.entries["rebuilt/nested/created"] = state.Entry{Path: "rebuilt/nested/created", Kind: state.EntryDirectory, RemoteID: "remote-directory", Validator: "directory-version"}
	if err := p.EnsureDirectory(ctx, repo.entries["rebuilt/nested/created"]); err != nil {
		t.Fatalf("journal-create missing unowned nested directory: %v", err)
	}
	if created := repo.entries["rebuilt/nested/created"]; !created.Owned || created.RemoteID != "remote-directory" || created.Validator != "directory-version" {
		t.Fatalf("new nested directory did not complete with observed metadata and publisher ownership: %+v", created)
	}
	entry, stage := stageFile(storage, repo, "rebuilt/nested/synced", []byte("new validated child"), 0)
	if err := p.PublishFile(ctx, entry, stage); err != nil {
		t.Fatalf("publish below rebuilt directories: %v", err)
	}
	if got := storage.fileBytes("mirror/rebuilt/nested/user-data"); string(got) != "preserve" {
		t.Fatalf("unknown sibling changed: %q", got)
	}
	if got := storage.fileBytes("mirror/rebuilt/nested/synced"); string(got) != "new validated child" {
		t.Fatalf("nested publication = %q", got)
	}
}

func TestMatchingRebuiltFilePublicationReplaysAfterFailureAndRestart(t *testing.T) {
	cases := []struct {
		name      string
		failAt    string
		nth       int
		persisted bool
	}{
		{name: "destination sync before stage removal", failAt: "sync:mirror", nth: 1},
		{name: "staging sync after stage removal", failAt: "sync:control/staging", nth: 2, persisted: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, storage, repo := testPublisher(t)
			ctx := context.Background()
			content := []byte("rebuilt bytes independently match source")
			storage.putFile("mirror/rebuilt", content, 0o600)
			localIdentity := storage.nodes["mirror/rebuilt"].id
			storage.commitDurable()
			repo.entries["rebuilt"] = state.Entry{Path: "rebuilt", Kind: state.EntryFile, Owned: false}
			repo.commitDurable()
			entry, stage := stageFile(storage, repo, "rebuilt", content, 0)
			storage.failAt[tc.failAt] = tc.nth
			storage.persistFailedSync = tc.persisted
			if err := p.PublishFile(ctx, entry, stage); err == nil {
				t.Fatal("injected adoption sync failure was ignored")
			}
			if len(repo.intents) != 1 {
				t.Fatalf("failed publication did not preserve its intent: %+v", repo.intents)
			}

			storage.crash()
			repo.crash()
			restarted, err := newPublisher(storage, repo)
			if err != nil {
				t.Fatal(err)
			}
			if err := restarted.Replay(ctx); err != nil {
				t.Fatalf("replay rebuilt matching file after restart: %v", err)
			}
			if !bytes.Equal(storage.fileBytes("mirror/rebuilt"), content) || storage.nodes["mirror/rebuilt"].id != localIdentity || !repo.entries["rebuilt"].Owned || len(repo.intents) != 0 {
				t.Fatalf("restart did not complete matching adoption: file=%q entry=%+v intents=%+v", storage.fileBytes("mirror/rebuilt"), repo.entries["rebuilt"], repo.intents)
			}
		})
	}
}

func TestPublisherRepairsMissingOwnedFileFromVerifiedStage(t *testing.T) {
	p, storage, repo := testPublisher(t)
	repo.entries["repair"] = ownedFile("repair", []byte("missing local copy"))
	entry, stage := stageFile(storage, repo, "repair", []byte("repaired content"), 0)
	if err := p.PublishFile(context.Background(), entry, stage); err != nil {
		t.Fatal(err)
	}
	if got := storage.fileBytes("mirror/repair"); !bytes.Equal(got, []byte("repaired content")) {
		t.Fatalf("repaired file content = %q", got)
	}
	if !repo.entries["repair"].Owned || len(repo.intents) != 0 {
		t.Fatal("file repair did not complete owned state")
	}
}

func TestPublisherCreatesNestedDirectoriesInParentOrder(t *testing.T) {
	p, storage, repo := testPublisher(t)
	ctx := context.Background()
	for _, path := range []string{"nested", "nested/child"} {
		if err := p.EnsureDirectory(ctx, state.Entry{Path: path, Kind: state.EntryDirectory, Owned: true}); err != nil {
			t.Fatalf("create %q: %v", path, err)
		}
	}
	entry, stage := stageFile(storage, repo, "nested/child/file", []byte("nested content"), 0)
	if err := p.PublishFile(ctx, entry, stage); err != nil {
		t.Fatal(err)
	}
	if got := storage.fileBytes("mirror/nested/child/file"); !bytes.Equal(got, []byte("nested content")) {
		t.Fatalf("nested publication content = %q", got)
	}
}

func TestPublisherReadOnlyMutationFailureRetainsOldAndNewContent(t *testing.T) {
	p, storage, repo := testPublisher(t)
	old := []byte("old complete data")
	storage.putFile("mirror/item", old, 0o644)
	repo.entries["item"] = ownedFile("item", old)
	entry, stage := stageFile(storage, repo, "item", []byte("replacement"), 0)
	storage.failAt["rename"] = 1
	storage.failures["rename"] = syscall.EROFS
	if err := p.PublishFile(context.Background(), entry, stage); !errors.Is(err, syscall.EROFS) {
		t.Fatalf("read-only publication error = %v", err)
	}
	if !bytes.Equal(storage.fileBytes("mirror/item"), old) || !bytes.Equal(storage.fileBytes(stage), []byte("replacement")) {
		t.Fatal("read-only failure lost old or prepared content")
	}
	delete(storage.failAt, "rename")
	delete(storage.failures, "rename")
	if err := p.Replay(context.Background()); err != nil {
		t.Fatalf("replay after read-only fault: %v", err)
	}
	if !bytes.Equal(storage.fileBytes("mirror/item"), []byte("replacement")) {
		t.Fatal("replay did not complete after read-only fault")
	}
}

func TestDeletionReplayDoesNotCompleteWithoutVerifiedRetirement(t *testing.T) {
	p, storage, repo := testPublisher(t)
	old := []byte("last complete copy")
	storage.putFile("mirror/remove", old, 0o644)
	repo.entries["remove"] = ownedFile("remove", old)
	repo.candidates["remove"] = confirmedAbsence("remove")
	repo.fail = "complete"
	if err := p.DeleteOwned(context.Background(), "remove"); err == nil {
		t.Fatal("injected completion transaction failure was ignored")
	}
	if len(repo.intents) != 1 || repo.entries["remove"].Owned == false {
		t.Fatal("failed state transaction was treated as successful deletion")
	}
	for name := range storage.nodes {
		if strings.HasPrefix(name, retiredDirectory+"/") && strings.HasSuffix(name, ".old") {
			delete(storage.nodes, name)
		}
	}
	if err := p.Replay(context.Background()); err == nil {
		t.Fatal("replay completed deletion without the expected retired object")
	}
	if _, exists := repo.entries["remove"]; !exists || len(repo.intents) != 1 {
		t.Fatal("missing retirement evidence was discarded")
	}
}

func TestPublisherRequiresRepeatedAbsenceBeforeOwnedDeletion(t *testing.T) {
	p, storage, repo := testPublisher(t)
	old := []byte("owned data")
	storage.putFile("mirror/remove", old, 0o644)
	repo.entries["remove"] = ownedFile("remove", old)
	if err := p.DeleteOwned(context.Background(), "remove"); err == nil {
		t.Fatal("publisher deleted without a durable absence candidate")
	}
	repo.candidates["remove"] = state.AbsenceCandidate{Path: "remove", ScanID: 7, FirstSeenNS: 10, LastSeenNS: 20, Observations: 1, PolicyGeneration: 3}
	// The previous failed request pauses mutation until replay verifies the
	// repository is clear; replay has no intent and safely clears that pause.
	if err := p.Replay(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := p.DeleteOwned(context.Background(), "remove"); err == nil {
		t.Fatal("single-observation candidate authorized deletion")
	}
	if _, ok := storage.nodes["mirror/remove"]; !ok || len(repo.intents) != 0 {
		t.Fatal("unconfirmed deletion changed the mirror or created an intent")
	}
}

func TestPublisherDirectoryReplayUsesPreparedIdentityAndPreservesRacingChildren(t *testing.T) {
	t.Run("unexpected replacement directory blocks replay", func(t *testing.T) {
		p, storage, repo := testPublisher(t)
		storage.failAt["sync:mirror"] = 1
		entry := state.Entry{Path: "new-directory", Kind: state.EntryDirectory, Owned: true}
		if err := p.EnsureDirectory(context.Background(), entry); err == nil {
			t.Fatal("directory sync failure was ignored")
		}
		// Simulate an external replacement after the prepared directory moved.
		storage.putDir("mirror/new-directory", 0o755)
		if err := p.Replay(context.Background()); err == nil {
			t.Fatal("replay accepted a different directory identity")
		}
		if len(repo.intents) != 1 || repo.entries["new-directory"].Owned {
			t.Fatal("unverified directory was completed")
		}
	})

	t.Run("racing unknown child is restored", func(t *testing.T) {
		p, storage, repo := testPublisher(t)
		storage.putDir("mirror/scope", 0o755)
		repo.entries["scope"] = state.Entry{Path: "scope", Kind: state.EntryDirectory, Owned: true}
		entry, stage := stageFile(storage, repo, "scope", []byte("new file"), 0)
		storage.addChildOnRetire = true
		if err := p.PublishFile(context.Background(), entry, stage); err == nil {
			t.Fatal("racing unknown child did not block type replacement")
		}
		if child := storage.fileBytes("mirror/scope/host-child"); !bytes.Equal(child, []byte("preserve")) {
			t.Fatalf("unknown child was not restored with its directory: %q", child)
		}
		if got := storage.nodes["mirror/scope"]; got == nil || !got.dir {
			t.Fatal("original directory scope was not restored")
		}
		if got := storage.fileBytes(stage); !bytes.Equal(got, []byte("new file")) {
			t.Fatalf("blocked replacement consumed the staged file: %q", got)
		}
	})
}

func TestCrashReplayDropsUnsyncedNamespaceChanges(t *testing.T) {
	cases := []struct {
		name      string
		operation func(*Publisher, *fakeStorage, *fakeRepository) error
		failAt    int
		reordered bool
		path      string
		wantFile  []byte
		wantDir   bool
	}{
		{
			name: "rename persisted before failed directory barrier",
			operation: func(p *Publisher, storage *fakeStorage, repo *fakeRepository) error {
				entry, stage := stageFile(storage, repo, "reordered", []byte("reordered durable content"), 0)
				return p.PublishFile(context.Background(), entry, stage)
			},
			failAt: 1, reordered: true, path: "reordered", wantFile: []byte("reordered durable content"),
		},
		{
			name: "new file rename before parent sync",
			operation: func(p *Publisher, storage *fakeStorage, repo *fakeRepository) error {
				entry, stage := stageFile(storage, repo, "new", []byte("new durable content"), 0)
				return p.PublishFile(context.Background(), entry, stage)
			},
			failAt: 1, path: "new", wantFile: []byte("new durable content"),
		},
		{
			name: "file replacement rename before parent sync",
			operation: func(p *Publisher, storage *fakeStorage, repo *fakeRepository) error {
				old := []byte("old complete content")
				storage.putFile("mirror/item", old, 0o644)
				repo.entries["item"] = ownedFile("item", old)
				storage.commitDurable()
				repo.commitDurable()
				entry, stage := stageFile(storage, repo, "item", []byte("replacement content"), 0)
				return p.PublishFile(context.Background(), entry, stage)
			},
			failAt: 1, path: "item", wantFile: []byte("replacement content"),
		},
		{
			name: "type change before destination sync",
			operation: func(p *Publisher, storage *fakeStorage, repo *fakeRepository) error {
				old := []byte("old file")
				storage.putFile("mirror/scope", old, 0o644)
				repo.entries["scope"] = ownedFile("scope", old)
				storage.commitDurable()
				repo.commitDurable()
				return p.EnsureDirectory(context.Background(), state.Entry{Path: "scope", Kind: state.EntryDirectory, Owned: true})
			},
			failAt: 2, path: "scope", wantDir: true,
		},
		{
			name: "new directory before parent sync",
			operation: func(p *Publisher, _ *fakeStorage, _ *fakeRepository) error {
				return p.EnsureDirectory(context.Background(), state.Entry{Path: "new-directory", Kind: state.EntryDirectory, Owned: true})
			},
			failAt: 1, path: "new-directory", wantDir: true,
		},
		{
			name: "directory to file before destination sync",
			operation: func(p *Publisher, storage *fakeStorage, repo *fakeRepository) error {
				storage.putDir("mirror/scope", 0o755)
				repo.entries["scope"] = state.Entry{Path: "scope", Kind: state.EntryDirectory, Owned: true}
				storage.commitDurable()
				repo.commitDurable()
				entry, stage := stageFile(storage, repo, "scope", []byte("file after directory"), 0)
				return p.PublishFile(context.Background(), entry, stage)
			},
			failAt: 2, path: "scope", wantFile: []byte("file after directory"),
		},
		{
			name: "deletion retirement reclamation",
			operation: func(p *Publisher, storage *fakeStorage, repo *fakeRepository) error {
				old := []byte("owned content")
				storage.putFile("mirror/remove", old, 0o644)
				repo.entries["remove"] = ownedFile("remove", old)
				repo.candidates["remove"] = confirmedAbsence("remove")
				storage.commitDurable()
				repo.commitDurable()
				return p.DeleteOwned(context.Background(), "remove")
			},
			failAt: 2, path: "remove",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, storage, repo := testPublisher(t)
			storage.persistFailedSync = tc.reordered
			storage.failAt["sync:mirror"] = tc.failAt
			if tc.name == "deletion retirement reclamation" {
				delete(storage.failAt, "sync:mirror")
				storage.failAt["sync:control/retired"] = tc.failAt
			}
			if err := tc.operation(p, storage, repo); err == nil {
				t.Fatal("injected crash-boundary sync failure was ignored")
			}
			storage.crash()
			repo.crash()
			restarted, err := newPublisher(storage, repo)
			if err != nil {
				t.Fatal(err)
			}
			storage.failAt = make(map[string]int)
			storage.counts = make(map[string]int)
			if err := restarted.Replay(context.Background()); err != nil {
				t.Fatalf("replay after simulated loss of unsynced namespace state: %v", err)
			}
			if tc.wantDir {
				if node := storage.nodes[mirrorPath(tc.path)]; node == nil || !node.dir {
					t.Fatalf("replay did not complete directory type change: %+v", node)
				}
			} else if len(tc.wantFile) > 0 && !bytes.Equal(storage.fileBytes(mirrorPath(tc.path)), tc.wantFile) {
				t.Fatalf("replay content = %q, want %q", storage.fileBytes(mirrorPath(tc.path)), tc.wantFile)
			} else if len(tc.wantFile) == 0 {
				if _, exists := storage.nodes[mirrorPath(tc.path)]; exists {
					t.Fatal("replay restored a deleted destination")
				}
			}
			if len(repo.intents) != 0 {
				t.Fatalf("replay left unresolved intents: %+v", repo.intents)
			}
		})
	}
}

func TestPublisherPropagatesCloseAndRetirementFailures(t *testing.T) {
	t.Run("staging close", func(t *testing.T) {
		p, storage, repo := testPublisher(t)
		entry, stage := stageFile(storage, repo, "item", []byte("new"), 0)
		storage.failAt["file-close"] = 1
		if err := p.PublishFile(context.Background(), entry, stage); err == nil {
			t.Fatal("staged file close error was ignored")
		}
		if len(repo.intents) != 0 || storage.nodes["mirror/item"] != nil {
			t.Fatal("close failure changed the mirror before the intent")
		}
	})

	t.Run("retirement unlink", func(t *testing.T) {
		p, storage, repo := testPublisher(t)
		old := []byte("old directory object")
		storage.putFile("mirror/item", old, 0o644)
		repo.entries["item"] = ownedFile("item", old)
		storage.failAt["remove"] = 1
		if err := p.EnsureDirectory(context.Background(), state.Entry{Path: "item", Kind: state.EntryDirectory, Owned: true}); err == nil {
			t.Fatal("retirement unlink failure was ignored")
		}
		if storage.nodes["control/retired"] == nil {
			t.Fatal("retirement namespace disappeared")
		}
		delete(storage.failAt, "remove")
		if err := p.Replay(context.Background()); err != nil {
			t.Fatalf("replay after retirement unlink failure: %v", err)
		}
		if len(repo.intents) != 0 {
			t.Fatalf("replay left retired intent: %+v", repo.intents)
		}
	})
}

func testPublisher(t *testing.T) (*Publisher, *fakeStorage, *fakeRepository) {
	t.Helper()
	storage := newFakeStorage()
	repo := newFakeRepository()
	publisher, err := newPublisher(storage, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := publisher.Replay(context.Background()); err != nil {
		t.Fatal(err)
	}
	return publisher, storage, repo
}

func stageFile(storage *fakeStorage, repo *fakeRepository, path string, data []byte, modified int64) (state.Entry, string) {
	ref := "control/staging/0123456789abcdef0123456789abcdef"
	storage.putFile(ref, data, 0o600)
	digest := sha256.Sum256(data)
	entry := state.Entry{Path: path, Kind: state.EntryFile, RemoteID: "remote-id", Validator: "version-1", RemoteSize: int64(len(data)), ModifiedUnixNano: modified, ObservedUnixNano: 17, Owned: true, Digest: digest[:]}
	repo.checkpoints[path] = state.Checkpoint{Path: path, SourceIdentity: "source", Validator: "version-1", Offset: int64(len(data)), Digest: append([]byte(nil), digest[:]...), ArtifactRef: ref}
	storage.commitDurable()
	repo.commitDurable()
	return entry, ref
}

func ownedFile(path string, data []byte) state.Entry {
	digest := sha256.Sum256(data)
	return state.Entry{Path: path, Kind: state.EntryFile, RemoteID: "old-id", Validator: "old-version", RemoteSize: int64(len(data)), Owned: true, Digest: digest[:]}
}

func confirmedAbsence(path string) state.AbsenceCandidate {
	return state.AbsenceCandidate{Path: path, ScanID: 7, FirstSeenNS: 10, LastSeenNS: 20, Observations: 2, PolicyGeneration: 3}
}

type fakeNode struct {
	data    []byte
	dir     bool
	mode    os.FileMode
	modTime time.Time
	id      uint64
}

type fakeStorage struct {
	nodes             map[string]*fakeNode
	durableNodes      map[string]*fakeNode
	counts            map[string]int
	failAt            map[string]int
	failures          map[string]error
	nextID            uint64
	addChildOnRetire  bool
	persistFailedSync bool
}

func newFakeStorage() *fakeStorage {
	storage := &fakeStorage{nodes: make(map[string]*fakeNode), counts: make(map[string]int), failAt: make(map[string]int), failures: make(map[string]error)}
	for _, name := range []string{"mirror", "control", "control/staging"} {
		storage.putDir(name, 0o755)
	}
	storage.commitDurable()
	return storage
}

func (s *fakeStorage) fail(operation string) error {
	s.counts[operation]++
	if s.failAt[operation] == s.counts[operation] {
		if err := s.failures[operation]; err != nil {
			return err
		}
		return errors.New("injected " + operation + " failure")
	}
	return nil
}

func (s *fakeStorage) EnsurePrivateDirectory(name string) error {
	if err := s.fail("ensure-private"); err != nil {
		return err
	}
	if _, ok := s.nodes[name]; !ok {
		s.putDir(name, 0o700)
	}
	s.commitDurable()
	return nil
}

func (s *fakeStorage) OpenFile(name string, _ int, _ os.FileMode) (file, error) {
	if err := s.fail("open"); err != nil {
		return nil, err
	}
	node, ok := s.nodes[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return &fakeFile{storage: s, name: name, node: node}, nil
}

func (s *fakeStorage) OpenRetiredObject(name string) (file, error) {
	if err := s.fail("open-retired"); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(name, retiredDirectory+"/") {
		return nil, errors.New("invalid retired path")
	}
	node, ok := s.nodes[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return &fakeFile{storage: s, name: name, node: node}, nil
}

func (s *fakeStorage) Mkdir(name string, mode os.FileMode) error {
	if err := s.fail("mkdir"); err != nil {
		return err
	}
	if _, ok := s.nodes[name]; ok {
		return fs.ErrExist
	}
	if _, ok := s.nodes[parentPath(name)]; !ok {
		return fs.ErrNotExist
	}
	s.putDir(name, mode.Perm())
	return nil
}

func (s *fakeStorage) Rename(oldName, newName string) error {
	if err := s.fail("rename"); err != nil {
		return err
	}
	node, ok := s.nodes[oldName]
	if !ok {
		return fs.ErrNotExist
	}
	if _, ok := s.nodes[parentPath(newName)]; !ok {
		return fs.ErrNotExist
	}
	if existing, ok := s.nodes[newName]; ok {
		if node.dir || existing.dir {
			return errors.New("fake rename refuses directory replacement")
		}
		delete(s.nodes, newName)
	}
	var descendants []string
	if node.dir {
		for candidate := range s.nodes {
			if strings.HasPrefix(candidate, oldName+"/") {
				descendants = append(descendants, candidate)
			}
		}
	}
	delete(s.nodes, oldName)
	s.nodes[newName] = node
	for _, oldChild := range descendants {
		childNode := s.nodes[oldChild]
		delete(s.nodes, oldChild)
		s.nodes[newName+strings.TrimPrefix(oldChild, oldName)] = childNode
	}
	if s.addChildOnRetire && strings.HasPrefix(oldName, "mirror/") && strings.HasSuffix(newName, ".old") && node.dir {
		s.addChildOnRetire = false
		s.putFile(newName+"/host-child", []byte("preserve"), 0o600)
	}
	return nil
}

func (s *fakeStorage) Remove(name string) error {
	if err := s.fail("remove"); err != nil {
		return err
	}
	node, ok := s.nodes[name]
	if !ok {
		return fs.ErrNotExist
	}
	if node.dir {
		return errors.New("remove called for directory")
	}
	delete(s.nodes, name)
	return nil
}

func (s *fakeStorage) RemoveDirectory(name string) error {
	if err := s.fail("remove-directory"); err != nil {
		return err
	}
	node, ok := s.nodes[name]
	if !ok {
		return fs.ErrNotExist
	}
	if !node.dir || len(s.children(name)) != 0 {
		return errors.New("fake directory is not empty")
	}
	delete(s.nodes, name)
	return nil
}

func (s *fakeStorage) SyncDirectory(name string) error {
	if err := s.fail("sync:" + name); err != nil {
		if s.persistFailedSync {
			s.commitDurable()
		}
		return err
	}
	s.commitDurable()
	return nil
}

func (s *fakeStorage) commitDurable() {
	s.durableNodes = cloneNodes(s.nodes)
}

func (s *fakeStorage) crash() {
	s.nodes = cloneNodes(s.durableNodes)
	s.counts = make(map[string]int)
	s.failAt = make(map[string]int)
	s.failures = make(map[string]error)
}

func cloneNodes(nodes map[string]*fakeNode) map[string]*fakeNode {
	clone := make(map[string]*fakeNode, len(nodes))
	for name, node := range nodes {
		copied := *node
		copied.data = append([]byte(nil), node.data...)
		clone[name] = &copied
	}
	return clone
}

func (s *fakeStorage) putDir(name string, mode os.FileMode) {
	s.nextID++
	s.nodes[name] = &fakeNode{dir: true, mode: mode, modTime: time.Unix(1, 0), id: s.nextID}
}

func (s *fakeStorage) putFile(name string, data []byte, mode os.FileMode) {
	s.nextID++
	s.nodes[name] = &fakeNode{data: append([]byte(nil), data...), mode: mode, modTime: time.Unix(1, 0), id: s.nextID}
}

func (s *fakeStorage) fileBytes(name string) []byte {
	if node := s.nodes[name]; node != nil && !node.dir {
		return append([]byte(nil), node.data...)
	}
	return nil
}

func (s *fakeStorage) children(name string) []string {
	prefix := name + "/"
	var children []string
	for candidate := range s.nodes {
		if strings.HasPrefix(candidate, prefix) && !strings.Contains(strings.TrimPrefix(candidate, prefix), "/") {
			children = append(children, candidate)
		}
	}
	return children
}

type fakeFile struct {
	storage *fakeStorage
	name    string
	node    *fakeNode
	offset  int
	closed  bool
}

func (f *fakeFile) Read(buffer []byte) (int, error) {
	if f.closed {
		return 0, os.ErrClosed
	}
	if f.node.dir {
		return 0, errors.New("read from directory")
	}
	if f.offset >= len(f.node.data) {
		return 0, io.EOF
	}
	n := copy(buffer, f.node.data[f.offset:])
	f.offset += n
	return n, nil
}

func (f *fakeFile) Sync() error { return f.storage.fail("file-sync") }

func (f *fakeFile) Stat() (os.FileInfo, error) {
	if f.closed {
		return nil, os.ErrClosed
	}
	return fakeInfo{node: f.node, name: f.name}, nil
}

func (f *fakeFile) Identity() (volume.ObjectID, error) {
	if f.closed {
		return volume.ObjectID{}, os.ErrClosed
	}
	return volume.ObjectID{Device: 1, Inode: f.node.id}, nil
}

func (f *fakeFile) ReadDir(n int) ([]os.DirEntry, error) {
	if f.closed || !f.node.dir {
		return nil, errors.New("not an open directory")
	}
	children := f.storage.children(f.name)
	sort.Strings(children)
	if len(children) == 0 {
		return nil, io.EOF
	}
	if n > 0 && len(children) > n {
		children = children[:n]
	}
	entries := make([]os.DirEntry, 0, len(children))
	for _, name := range children {
		entries = append(entries, fakeDirEntry{info: fakeInfo{node: f.storage.nodes[name], name: name}})
	}
	return entries, nil
}

func (f *fakeFile) Chmod(mode os.FileMode) error {
	if err := f.storage.fail("file-chmod"); err != nil {
		return err
	}
	f.node.mode = mode.Perm()
	return nil
}

func (f *fakeFile) Chtimes(_, mtime time.Time) error {
	if err := f.storage.fail("file-chtimes"); err != nil {
		return err
	}
	f.node.modTime = mtime
	return nil
}

func (f *fakeFile) Close() error {
	if err := f.storage.fail("file-close"); err != nil {
		return err
	}
	f.closed = true
	return nil
}

type fakeInfo struct {
	node *fakeNode
	name string
}

func (i fakeInfo) Name() string { return i.name }
func (i fakeInfo) Size() int64  { return int64(len(i.node.data)) }
func (i fakeInfo) Mode() os.FileMode {
	if i.node.dir {
		return os.ModeDir | i.node.mode
	}
	return i.node.mode
}
func (i fakeInfo) ModTime() time.Time { return i.node.modTime }
func (i fakeInfo) IsDir() bool        { return i.node.dir }
func (i fakeInfo) Sys() any           { return nil }

type fakeDirEntry struct{ info fakeInfo }

func (e fakeDirEntry) Name() string               { return e.info.Name() }
func (e fakeDirEntry) IsDir() bool                { return e.info.IsDir() }
func (e fakeDirEntry) Type() os.FileMode          { return e.info.Mode().Type() }
func (e fakeDirEntry) Info() (os.FileInfo, error) { return e.info, nil }

type fakeRepository struct {
	entries             map[string]state.Entry
	checkpoints         map[string]state.Checkpoint
	candidates          map[string]state.AbsenceCandidate
	intents             map[string]state.Intent
	work                map[string]bool
	auditRepairs        map[string]bool
	fail                string
	durableEntries      map[string]state.Entry
	durableCheckpoints  map[string]state.Checkpoint
	durableCandidates   map[string]state.AbsenceCandidate
	durableIntents      map[string]state.Intent
	durableWork         map[string]bool
	durableAuditRepairs map[string]bool
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{entries: make(map[string]state.Entry), checkpoints: make(map[string]state.Checkpoint), candidates: make(map[string]state.AbsenceCandidate), intents: make(map[string]state.Intent), work: make(map[string]bool), auditRepairs: make(map[string]bool)}
}

func (r *fakeRepository) commitDurable() {
	r.durableEntries = cloneEntries(r.entries)
	r.durableCheckpoints = cloneCheckpoints(r.checkpoints)
	r.durableCandidates = cloneCandidates(r.candidates)
	r.durableIntents = cloneIntents(r.intents)
	r.durableWork = cloneBoolMap(r.work)
	r.durableAuditRepairs = cloneBoolMap(r.auditRepairs)
}

func (r *fakeRepository) crash() {
	r.entries = cloneEntries(r.durableEntries)
	r.checkpoints = cloneCheckpoints(r.durableCheckpoints)
	r.candidates = cloneCandidates(r.durableCandidates)
	r.intents = cloneIntents(r.durableIntents)
	r.work = cloneBoolMap(r.durableWork)
	r.auditRepairs = cloneBoolMap(r.durableAuditRepairs)
	r.fail = ""
}

func cloneEntries(values map[string]state.Entry) map[string]state.Entry {
	clone := make(map[string]state.Entry, len(values))
	for key, value := range values {
		value.Digest = append([]byte(nil), value.Digest...)
		clone[key] = value
	}
	return clone
}

func cloneCheckpoints(values map[string]state.Checkpoint) map[string]state.Checkpoint {
	clone := make(map[string]state.Checkpoint, len(values))
	for key, value := range values {
		value.Digest = append([]byte(nil), value.Digest...)
		clone[key] = value
	}
	return clone
}

func cloneCandidates(values map[string]state.AbsenceCandidate) map[string]state.AbsenceCandidate {
	clone := make(map[string]state.AbsenceCandidate, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}

func cloneIntents(values map[string]state.Intent) map[string]state.Intent {
	clone := make(map[string]state.Intent, len(values))
	for key, value := range values {
		value.OldDigest = append([]byte(nil), value.OldDigest...)
		value.NewDigest = append([]byte(nil), value.NewDigest...)
		clone[key] = value
	}
	return clone
}

func cloneBoolMap(values map[string]bool) map[string]bool {
	clone := make(map[string]bool, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}

func (r *fakeRepository) failOn(operation string) error {
	if r.fail == operation {
		r.fail = ""
		return errors.New("injected " + operation + " repository failure")
	}
	return nil
}

func (r *fakeRepository) GetEntry(_ context.Context, path string) (state.Entry, bool, error) {
	entry, ok := r.entries[path]
	return entry, ok, nil
}

func (r *fakeRepository) HasAuditRepair(_ context.Context, path string) (bool, error) {
	return r.auditRepairs[path], nil
}

func (r *fakeRepository) GetCheckpoint(_ context.Context, path string) (state.Checkpoint, bool, error) {
	checkpoint, ok := r.checkpoints[path]
	return checkpoint, ok, nil
}

func (r *fakeRepository) GetAbsenceCandidate(_ context.Context, path string) (state.AbsenceCandidate, bool, error) {
	candidate, ok := r.candidates[path]
	return candidate, ok, nil
}

func (r *fakeRepository) CreateIntent(_ context.Context, intent state.Intent) error {
	if err := r.failOn("create"); err != nil {
		return err
	}
	if _, exists := r.intents[intent.ID]; exists {
		return fs.ErrExist
	}
	r.intents[intent.ID] = intent
	r.commitDurable()
	return nil
}

func (r *fakeRepository) CreateDeletionIntent(_ context.Context, intent state.Intent, candidate state.AbsenceCandidate) error {
	if err := r.failOn("create"); err != nil {
		return err
	}
	current, ok := r.candidates[candidate.Path]
	if !ok || current != candidate || intent.Path != candidate.Path {
		return errors.New("absence candidate changed before intent insertion")
	}
	if _, exists := r.intents[intent.ID]; exists {
		return fs.ErrExist
	}
	r.intents[intent.ID] = intent
	r.commitDurable()
	return nil
}

func (r *fakeRepository) AdvanceIntent(_ context.Context, intent state.Intent, from, to int) error {
	if err := r.failOn("advance"); err != nil {
		return err
	}
	current, ok := r.intents[intent.ID]
	if !ok || current.State != from {
		return errors.New("intent state mismatch")
	}
	current.State = to
	r.intents[intent.ID] = current
	r.commitDurable()
	return nil
}

func (r *fakeRepository) CompleteIntent(_ context.Context, intent state.Intent, entry *state.Entry, checkpointRef string) error {
	if err := r.failOn("complete"); err != nil {
		return err
	}
	current, ok := r.intents[intent.ID]
	if !ok || current.State < statePrepared || current.State > statePublished {
		return errors.New("intent unavailable")
	}
	if checkpointRef != "" {
		if checkpoint, exists := r.checkpoints[intent.Path]; !exists || checkpoint.ArtifactRef != checkpointRef {
			return errors.New("checkpoint ownership mismatch")
		}
	}
	if entry == nil {
		delete(r.entries, intent.Path)
	} else {
		if prior, exists := r.entries[entry.Path]; exists {
			entry.RemoteID, entry.Validator, entry.ObservedUnixNano = prior.RemoteID, prior.Validator, prior.ObservedUnixNano
		}
		r.entries[entry.Path] = *entry
	}
	delete(r.work, intent.Path)
	delete(r.candidates, intent.Path)
	delete(r.auditRepairs, intent.Path)
	if checkpointRef != "" {
		delete(r.checkpoints, intent.Path)
	}
	current.State = statePublished
	r.intents[intent.ID] = current
	r.commitDurable()
	return nil
}

func (r *fakeRepository) DeleteIntent(_ context.Context, id string) error {
	if err := r.failOn("delete-intent"); err != nil {
		return err
	}
	intent, ok := r.intents[id]
	if !ok || intent.State != statePublished {
		return errors.New("intent is not complete")
	}
	delete(r.intents, id)
	r.commitDurable()
	return nil
}

func (r *fakeRepository) IntentsPage(_ context.Context, status int, after state.IntentCursor, limit int) ([]state.Intent, error) {
	var intents []state.Intent
	for _, intent := range r.intents {
		if intent.State == status && (!after.Valid || intent.CreatedUnixNS > after.CreatedUnixNS || (intent.CreatedUnixNS == after.CreatedUnixNS && intent.ID > after.ID)) {
			intents = append(intents, intent)
		}
	}
	sort.Slice(intents, func(i, j int) bool {
		if intents[i].CreatedUnixNS == intents[j].CreatedUnixNS {
			return intents[i].ID < intents[j].ID
		}
		return intents[i].CreatedUnixNS < intents[j].CreatedUnixNS
	})
	if len(intents) > limit {
		intents = intents[:limit]
	}
	return intents, nil
}
