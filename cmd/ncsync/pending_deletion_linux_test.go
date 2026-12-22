//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/reconcile"
	"ncsync/internal/state"
)

// TestPendingDeletionKeepsReconciliationHealthy replays a small mirror that
// gains one file which is then deleted on the server. A pass runs every minute,
// as in serve. While the removal is held, passes must still be recorded as
// successful, and the local copy must go once the ten-minute hold has elapsed
// without waiting for the daily full scan.
func TestPendingDeletionKeepsReconciliationHealthy(t *testing.T) {
	for name, removed := range map[string]string{"root file": "new", "subfolder file": "dir/new"} {
		t.Run(name, func(t *testing.T) {
			fixture := newAuditOverlapLinuxFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), nestedRemovalDeadline)
			defer cancel()

			remote := newNestedRemovalRemote(1_700_000_000)
			remote.putDir("dir")
			remote.putFile("keep", 4)
			remote.putFile("dir/keep", 4)
			remote.putFile(removed, 4)

			if err := fixture.publisher.EnsureDirectory(ctx, remote.published("dir")); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{"keep", "dir/keep", removed} {
				if _, err := fixture.publish(ctx, remote.published(file), bytes.Repeat([]byte{'n'}, 4)); err != nil {
					t.Fatalf("publish %q: %v", file, err)
				}
			}

			clock := &nestedRemovalClock{wall: time.Unix(1_800_000_000, 0), mono: time.Hour}
			reconciler, err := reconcile.New(fixture.repo, remote, func(context.Context, state.Entry) error {
				return nil
			}, reconcile.Options{
				Workers: 1, Now: clock.Now, MonotonicNow: clock.Monotonic,
				DeleteRemote: true, PolicyGeneration: 23,
				Publisher: fixture.publisher, Directories: fixture.publisher,
			})
			if err != nil {
				t.Fatal(err)
			}
			// A coverage check deferred by a second is retried, but the pass
			// must then be recorded as successful.
			pass := func() {
				t.Helper()
				var err error
				for attempt := 0; attempt < 5; attempt++ {
					err = runReconciliationSuccessPass(ctx, reconciler.Run, fixture.repo, clock.Now)
					if err == nil {
						return
					}
					if !errors.Is(err, reconcile.ErrIncomplete) {
						break
					}
					clock.Advance(2 * time.Second)
				}
				t.Fatalf("pass at +%v was not recorded as successful: %v", clock.Monotonic()-time.Hour, err)
			}

			pass()
			clock.Advance(time.Minute)
			remote.remove(removed)
			removedAt := clock.Now()

			for nestedRemovalLocalExists(t, fixture.guard, removed) {
				if clock.Now().Sub(removedAt) > 13*time.Minute {
					t.Fatalf("%q still exists %v after its removal on the server", removed, clock.Now().Sub(removedAt))
				}
				pass()
				clock.Advance(time.Minute)
			}
			if age := clock.Now().Sub(removedAt); age < 10*time.Minute {
				t.Fatalf("%q was deleted after only %v", removed, age)
			}
			pass()
			for _, file := range []string{"keep", "dir/keep"} {
				if !nestedRemovalLocalExists(t, fixture.guard, file) {
					t.Fatalf("present file %q was removed", file)
				}
			}
		})
	}
}

type recordingLister struct {
	*nestedRemovalRemote
	listed []string
}

func (l *recordingLister) ListTo(ctx context.Context, name string, depth int, visit func(dav.Entry) error) error {
	l.listed = append(l.listed, name)
	return l.nestedRemovalRemote.ListTo(ctx, name, depth, visit)
}

// An ordinary deletion is confirmed by listing the folder it was removed from,
// not by walking the whole tree.
func TestConfirmationDoesNotListUnaffectedFolders(t *testing.T) {
	fixture := newAuditOverlapLinuxFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), nestedRemovalDeadline)
	defer cancel()

	remote := newNestedRemovalRemote(1_700_000_000)
	for _, dir := range []string{"changed", "other"} {
		remote.putDir(dir)
		if err := fixture.publisher.EnsureDirectory(ctx, remote.published(dir)); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"changed/gone", "changed/keep", "other/keep"} {
		remote.putFile(file, 4)
		if _, err := fixture.publish(ctx, remote.published(file), bytes.Repeat([]byte{'n'}, 4)); err != nil {
			t.Fatalf("publish %q: %v", file, err)
		}
	}
	clock := &nestedRemovalClock{wall: time.Unix(1_800_000_000, 0), mono: time.Hour}
	lister := &recordingLister{nestedRemovalRemote: remote}
	reconciler, err := reconcile.New(fixture.repo, lister, func(context.Context, state.Entry) error {
		return nil
	}, reconcile.Options{
		Workers: 1, Now: clock.Now, MonotonicNow: clock.Monotonic,
		DeleteRemote: true, PolicyGeneration: 23,
		Publisher: fixture.publisher, Directories: fixture.publisher,
	})
	if err != nil {
		t.Fatal(err)
	}
	pass := func() {
		t.Helper()
		if err := reconciler.Run(ctx); err != nil && !errors.Is(err, reconcile.ErrIncomplete) {
			t.Fatal(err)
		}
		clock.Advance(time.Minute)
	}

	pass() // The startup full scan lists everything.
	remote.remove("changed/gone")
	lister.listed = nil
	for i := 0; i < 15 && nestedRemovalLocalExists(t, fixture.guard, "changed/gone"); i++ {
		pass()
	}
	if nestedRemovalLocalExists(t, fixture.guard, "changed/gone") {
		t.Fatal("removed file still exists locally")
	}
	if slices.Contains(lister.listed, "other") {
		t.Fatalf("confirmation listed an unaffected folder: %q", lister.listed)
	}
}
