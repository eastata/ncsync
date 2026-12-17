//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ncsync/internal/state"
)

func changingMirrorFile(name, payload string) publisherFixtureFile {
	return publisherFixtureFile{
		path: name, payload: []byte(payload), etag: `"etag-` + name + `"`, modified: publisherFixtureModified,
	}
}

// openChangingMirror syncs four files into a real volume with deletion enabled,
// leaving both audits partway through their first pass.
func openChangingMirror(t *testing.T) (*publisherRecoveryFixture, *engine, context.Context) {
	t.Helper()
	t.Setenv("NC_DELETE_REMOTE", "true")
	fixture := newPublisherRecoveryFixtureWithFiles(t, 1, []publisherFixtureFile{
		changingMirrorFile("a.txt", "alpha"), changingMirrorFile("b.txt", "bravo"),
		changingMirrorFile("c.txt", "charl"), changingMirrorFile("d.txt", "delta"),
	})
	ctx, cancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
	t.Cleanup(cancel)
	opened, err := openEngine(ctx, fixture.generation)
	if err != nil {
		t.Fatalf("open production engine: %v", err)
	}
	t.Cleanup(func() {
		if err := opened.close(); err != nil {
			t.Errorf("close production engine: %v", err)
		}
	})
	if result, err := opened.syncOnce(ctx); err != nil || result.ExitCode != 0 {
		t.Fatalf("initial production syncOnce = %+v, %v", result, err)
	}
	progress, err := opened.repository.GetAuditProgress(ctx, state.AuditRemote)
	if err != nil || !progress.CursorValid || progress.CycleSeen != 2 {
		t.Fatalf("remote audit progress = %+v, %v; want a first pass paused after two entries", progress, err)
	}
	return fixture, opened, ctx
}

func finishRemotePass(t *testing.T, ctx context.Context, opened *engine) state.AuditProgress {
	t.Helper()
	for range 20 {
		result, err := opened.auditor.RunBatch(ctx, state.AuditRemote)
		if err != nil {
			t.Fatalf("production remote audit batch: %v", err)
		}
		if result.CycleComplete {
			progress, err := opened.repository.GetAuditProgress(ctx, state.AuditRemote)
			if err != nil {
				t.Fatal(err)
			}
			return progress
		}
	}
	t.Fatal("remote audit pass did not finish")
	return state.AuditProgress{}
}

// A file deleted and a file edited on the server mid-pass are normal. They must
// neither fail the pass nor be reported as byte drift needing repair.
func TestRemoteAuditPassCompletesWhileTheServerChanges(t *testing.T) {
	fixture, opened, ctx := openChangingMirror(t)
	fixture.files = []publisherFixtureFile{
		fixture.files[0], // b.txt deleted
		changingMirrorFile("c.txt", "charlie, edited"),
		fixture.files[3],
	}
	fixture.files[1].etag = `"etag-c.txt-v2"`

	progress := finishRemotePass(t, ctx, opened)

	if progress.LastMissed != 0 || progress.LastComplete == 0 {
		t.Fatalf("remote audit progress = %+v; want a pass that completed with nothing unverified", progress)
	}
	for _, path := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
		if repairing, err := opened.repository.HasAuditRepair(ctx, path); err != nil || repairing {
			t.Fatalf("audit repair queued for %q (err %v); an ordinary change is not drift", path, err)
		}
	}
}

// Bytes that changed with no ETag change are exactly what the byte audit is for.
func TestRemoteAuditStillReportsSilentDrift(t *testing.T) {
	fixture, opened, ctx := openChangingMirror(t)
	fixture.files[3].payload = []byte("dxlta") // same length: only the digest differs

	progress := finishRemotePass(t, ctx, opened)

	if progress.LastMissed != 1 || progress.LastComplete != 0 {
		t.Fatalf("remote audit progress = %+v; want exactly the drifted file unverified", progress)
	}
	if repairing, err := opened.repository.HasAuditRepair(ctx, "d.txt"); err != nil || !repairing {
		t.Fatalf("drifted file has no queued repair (err %v)", err)
	}
	if mirror, err := os.ReadFile(filepath.Join(fixture.root, "mirror", "d.txt")); err != nil || string(mirror) != "delta" {
		t.Fatalf("audit must not touch the mirror itself: %q %v", mirror, err)
	}
}
