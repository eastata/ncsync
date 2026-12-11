//go:build linux

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"ncsync/internal/state"
)

func TestAuditCompositionOnce(t *testing.T) {
	fixture := newAuditCompositionFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
	defer cancel()

	if fixture.engine.auditBudget != 2 {
		t.Fatalf("production engine effective audit budget = %d, want 2 for one worker", fixture.engine.auditBudget)
	}

	before := make(map[int]state.AuditProgress, 2)
	for _, kind := range []int{state.AuditLocal, state.AuditRemote} {
		progress, err := fixture.engine.repository.GetAuditProgress(ctx, kind)
		if err != nil {
			t.Fatalf("read initial audit progress for kind %d: %v", kind, err)
		}
		if progress.Kind != kind || progress.CursorValid || progress.Cursor != "" ||
			progress.CycleStarted != 0 || progress.CycleSeen != 0 ||
			progress.CycleMissed != 0 || progress.LastComplete != 0 || progress.LastMissed != 0 {
			t.Fatalf("initial audit progress for kind %d = %+v; want empty cursor and no cycle evidence", kind, progress)
		}
		before[kind] = progress
	}

	result, err := fixture.engine.syncOnce(ctx)
	if err != nil {
		t.Fatalf("run actual production syncOnce: %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("production syncOnce exit code = %d, want 0: %+v", result.ExitCode, result)
	}

	entries, err := fixture.engine.repository.EntriesPage(ctx, nil, 3)
	if err != nil {
		t.Fatalf("read durable reconciled entry page: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("durable reconciled entry count = %d, want exactly root plus one file: %+v", len(entries), entries)
	}
	if entries[0].Path != "" || entries[0].Kind != state.EntryDirectory {
		t.Fatalf("durable root entry = %+v, want root directory", entries[0])
	}
	if entries[1].Path != publisherFixturePath || entries[1].Kind != state.EntryFile || !entries[1].Owned {
		t.Fatalf("durable file entry = %+v, want owned file %q", entries[1], publisherFixturePath)
	}

	root, found, err := fixture.engine.repository.GetEntry(ctx, "")
	if err != nil || !found || root.Kind != state.EntryDirectory {
		t.Fatalf("durable reconciled root = %+v found=%v err=%v; want directory", root, found, err)
	}
	file, found, err := fixture.engine.repository.GetEntry(ctx, publisherFixturePath)
	if err != nil || !found || file.Kind != state.EntryFile || !file.Owned {
		t.Fatalf("durable owned file = %+v found=%v err=%v; want owned file %q", file, found, err, publisherFixturePath)
	}
	mirrorPath := filepath.Join(fixture.root, "mirror", filepath.FromSlash(publisherFixturePath))
	mirrorBytes, err := os.ReadFile(mirrorPath)
	if err != nil {
		t.Fatalf("read reconciled durable mirror file %q: %v", mirrorPath, err)
	}
	if !bytes.Equal(mirrorBytes, publisherFixturePayload) {
		t.Fatalf("durable mirror bytes = %q, want %q", mirrorBytes, publisherFixturePayload)
	}

	for _, kind := range []int{state.AuditLocal, state.AuditRemote} {
		progress, err := fixture.engine.repository.GetAuditProgress(ctx, kind)
		if err != nil {
			t.Fatalf("read post-syncOnce audit progress for kind %d: %v", kind, err)
		}
		if !progress.CursorValid || progress.Cursor != publisherFixturePath ||
			progress.CycleSeen != 2 || progress.CycleMissed != 0 ||
			progress.LastMissed != 0 || progress.LastComplete != before[kind].LastComplete ||
			progress.CycleStarted == 0 {
			t.Errorf("post-syncOnce audit progress for kind %d = %+v; want valid cursor %q after exactly two entries, no misses, and no cycle completion",
				kind, progress, publisherFixturePath)
		}
	}
}
