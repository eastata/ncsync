//go:build linux

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

type publicationOwnershipFixture struct {
	generation config.Generation
	root       string
	guard      *volume.Guard
	repo       *state.Repository
	stager     *staging.Manager
}

func newPublicationOwnershipFixture(t *testing.T) *publicationOwnershipFixture {
	t.Helper()
	generation, root := storageFixture(t)
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		if closeErr := guard.Close(); closeErr != nil {
			t.Errorf("close guard after repository creation failure: %v", closeErr)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repo.Close(); err != nil {
			t.Errorf("close publication ownership repository: %v", err)
		}
		if err := guard.Close(); err != nil {
			t.Errorf("close publication ownership guard: %v", err)
		}
	})
	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	stager, err := staging.NewManager(guard, repo, resource.NewAdmission(plan),
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatal(err)
	}
	return &publicationOwnershipFixture{
		generation: generation, root: root, guard: guard, repo: repo, stager: stager,
	}
}

// seedPreparedPublication stages and closes complete bytes before persisting a
// publisher-compatible prepared intent. It deliberately does not replay it.
func seedPreparedPublication(t *testing.T, guard *volume.Guard, repo *state.Repository,
	stager *staging.Manager, entry state.Entry, payload []byte) state.Intent {
	t.Helper()
	ctx := context.Background()
	if entry.Kind != state.EntryFile || entry.Path == "" {
		t.Fatalf("prepared intent requires a file entry with path: %+v", entry)
	}
	digest := sha256.Sum256(payload)
	if entry.RemoteSize != int64(len(payload)) || !entry.RemoteSizeKnown ||
		len(entry.Digest) != len(digest) || string(entry.Digest) != string(digest[:]) {
		t.Fatalf("entry does not describe the staged payload: entry=%+v", entry)
	}

	artifact, err := stager.Create(ctx, staging.Owner{
		Path: entry.Path, SourceIdentity: "prepared-source:" + entry.Path, Validator: entry.Validator,
	}, int64(len(payload)))
	if err != nil {
		t.Fatal(err)
	}
	if n, err := artifact.Write(ctx, payload); err != nil || n != len(payload) {
		closeErr := artifact.Close()
		t.Fatalf("write prepared publication bytes: n=%d err=%v close=%v", n, err, closeErr)
	}
	if err := artifact.SyncCheckpoint(ctx, digest[:]); err != nil {
		closeErr := artifact.Close()
		t.Fatalf("sync prepared publication checkpoint: %v (close: %v)", err, closeErr)
	}
	ref := artifact.Ref()
	if err := artifact.Close(); err != nil {
		t.Fatalf("close prepared publication artifact: %v", err)
	}

	// Backdate the actual closed inode, not its durable progress timestamp.
	opened, err := guard.OpenFile(ref, os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1, 0)
	timeErr := opened.Chtimes(old, old)
	closeErr := opened.Close()
	if timeErr != nil || closeErr != nil {
		t.Fatalf("backdate staged artifact: %v", errors.Join(timeErr, closeErr))
	}

	var rawID [16]byte
	if _, err := rand.Read(rawID[:]); err != nil {
		t.Fatal(err)
	}
	id := hex.EncodeToString(rawID[:])
	newIdentity, err := json.Marshal(struct {
		Kind           state.EntryKind `json:"kind"`
		Ref            string          `json:"ref,omitempty"`
		ModifiedUnixNS int64           `json:"modified_unix_ns,omitempty"`
		Size           int64           `json:"size,omitempty"`
		RemoteID       string          `json:"remote_id,omitempty"`
		Validator      string          `json:"validator,omitempty"`
		ObservedUnixNS int64           `json:"observed_unix_ns,omitempty"`
	}{
		Kind: state.EntryFile, Ref: ref, ModifiedUnixNS: entry.ModifiedUnixNano,
		Size: entry.RemoteSize, RemoteID: entry.RemoteID, Validator: entry.Validator,
		ObservedUnixNS: entry.ObservedUnixNano,
	})
	if err != nil {
		t.Fatal(err)
	}
	intent := state.Intent{
		ID: id, Version: 2, Kind: 1, Path: entry.Path, State: 1,
		NewIdentity: string(newIdentity), NewDigest: append([]byte(nil), digest[:]...),
		CreatedUnixNS: time.Now().UnixNano(),
	}
	if err := repo.CreateIntent(ctx, intent); err != nil {
		t.Fatal(err)
	}
	return intent
}

func writeGuardedFile(t *testing.T, guard *volume.Guard, name string, data []byte) {
	t.Helper()
	file, err := guard.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	n, writeErr := file.Write(data)
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil || n != len(data) || syncErr != nil || closeErr != nil {
		t.Fatalf("write guarded fixture file %q: n=%d write=%v sync=%v close=%v",
			name, n, writeErr, syncErr, closeErr)
	}
	if err := guard.SyncDirectory(filepath.ToSlash(filepath.Dir(name))); err != nil {
		t.Fatalf("sync guarded fixture directory for %q: %v", name, err)
	}
}
