//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"ncsync/internal/audit"
	"ncsync/internal/dav"
	"ncsync/internal/reconcile"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

const nestedRemovalDeadline = 2 * time.Minute

// nestedRemovalClock moves wall and monotonic time together, as a healthy host
// does, so the reconciler's clock-discontinuity guard stays quiet.
type nestedRemovalClock struct {
	mu   sync.Mutex
	wall time.Time
	mono time.Duration
}

func (c *nestedRemovalClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wall
}

func (c *nestedRemovalClock) Monotonic() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mono
}

func (c *nestedRemovalClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wall = c.wall.Add(d)
	c.mono += d
}

// nestedRemovalRemote is a small in-memory Nextcloud tree. Changing a path
// changes the validators of every ancestor directory, as the server's etag
// propagation does, so incremental scans notice the change.
type nestedRemovalRemote struct {
	mu      sync.Mutex
	entries map[string]dav.Entry
	etags   int
	mtime   int64
}

func newNestedRemovalRemote(mtime int64) *nestedRemovalRemote {
	remote := &nestedRemovalRemote{entries: map[string]dav.Entry{}, mtime: mtime}
	remote.putDirLocked("")
	return remote
}

func (r *nestedRemovalRemote) putDirLocked(name string) {
	r.etags++
	validator := fmt.Sprintf(`"d-%s-%d"`, name, r.etags)
	r.entries[name] = dav.Entry{Path: name, IsDir: true, ETag: validator, HTTPETag: validator, Size: -1, MTime: r.mtime, FileID: "id-dir-" + name}
}

func (r *nestedRemovalRemote) putDir(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.putDirLocked(name)
}

func (r *nestedRemovalRemote) putFile(name string, size int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	validator := `"f-` + name + `"`
	r.entries[name] = dav.Entry{Path: name, ETag: validator, HTTPETag: validator, Size: size, MTime: r.mtime, FileID: "id-file-" + name}
}

// remove deletes name and, like the server, gives every ancestor a new etag.
func (r *nestedRemovalRemote) remove(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.entries, name)
	for ancestor := name; ancestor != ""; {
		ancestor = parentOf(ancestor)
		r.putDirLocked(ancestor)
	}
}

// parentOf returns the containing directory of name; top-level names are in "".
func parentOf(name string) string {
	if slash := strings.LastIndexByte(name, '/'); slash >= 0 {
		return name[:slash]
	}
	return ""
}

// published returns the state entry a scan of name would observe, which is what
// the publisher stores, so republishing never schedules spurious content work.
func (r *nestedRemovalRemote) published(name string) state.Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	remote := r.entries[name]
	kind := state.EntryFile
	if remote.IsDir {
		kind = state.EntryDirectory
	}
	size := remote.Size
	if size < 0 {
		size = 0
	}
	return state.Entry{
		Path: remote.Path, Kind: kind, RemoteID: remote.FileID, Validator: remote.HTTPETag,
		RemoteSize: size, RemoteSizeKnown: remote.Size >= 0,
		ModifiedUnixNano: time.Unix(remote.MTime, 0).UnixNano(),
	}
}

func (r *nestedRemovalRemote) ListTo(ctx context.Context, name string, depth int, fn func(dav.Entry) error) error {
	r.mu.Lock()
	self, found := r.entries[name]
	var children []dav.Entry
	if found && depth >= 1 {
		for childPath, child := range r.entries {
			if childPath != "" && parentOf(childPath) == name {
				children = append(children, child)
			}
		}
	}
	r.mu.Unlock()
	if !found {
		return fmt.Errorf("remote %q: %w", name, fs.ErrNotExist)
	}
	sort.Slice(children, func(i, j int) bool { return children[i].Path < children[j].Path })
	if err := fn(self); err != nil {
		return err
	}
	for _, child := range children {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := fn(child); err != nil {
			return err
		}
	}
	return nil
}

func nestedRemovalLocalExists(t *testing.T, guard *volume.Guard, name string) bool {
	t.Helper()
	file, err := (audit.GuardedLocalFiles{Guard: guard}).OpenMirrorFile(name)
	if err == nil {
		if closeErr := file.Close(); closeErr != nil {
			t.Fatalf("close guarded mirror file %q: %v", name, closeErr)
		}
		return true
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	t.Fatalf("open guarded mirror file %q: %v", name, err)
	return false
}

// TestNestedRemoteDeletionReachesLocalDeletion takes one owned file in a
// subdirectory through the production reconciler, repository and publisher
// after it is deleted on the server: from first absence, through minute-by-
// minute root scans that list the unchanged subdirectory, across the 24-hour
// hold and the daily full scan, to the guarded local deletion. Every deletion
// safeguard is left in force; only the clock is controlled.
func TestNestedRemoteDeletionReachesLocalDeletion(t *testing.T) {
	const (
		nestedDir        = "dir"
		nestedFile       = "dir/x"
		policyGeneration = 23
		fillerCount      = 10 // enough owned files that one loss is not a bulk loss
	)
	fixture := newAuditOverlapLinuxFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), nestedRemovalDeadline)
	defer cancel()

	remote := newNestedRemovalRemote(time.Unix(1_700_000_000, 0).Unix())
	remote.putDir(nestedDir)
	remote.putFile(nestedFile, 6)
	fillers := make([]string, 0, fillerCount)
	for i := 0; i < fillerCount; i++ {
		name := fmt.Sprintf("keep-%02d", i)
		remote.putFile(name, 4)
		fillers = append(fillers, name)
	}

	if err := fixture.publisher.EnsureDirectory(ctx, remote.published(nestedDir)); err != nil {
		t.Fatalf("publish directory %q: %v", nestedDir, err)
	}
	for _, name := range append([]string{nestedFile}, fillers...) {
		entry := remote.published(name)
		if _, err := fixture.publish(ctx, entry, bytes.Repeat([]byte{'n'}, int(entry.RemoteSize))); err != nil {
			t.Fatalf("publish %q: %v", name, err)
		}
	}
	if !nestedRemovalLocalExists(t, fixture.guard, nestedFile) {
		t.Fatalf("published %q is missing locally", nestedFile)
	}
	dirEntry, found, err := fixture.repo.GetEntry(ctx, nestedDir)
	if err != nil || !found {
		t.Fatalf("published directory entry = (%+v, found=%v, err=%v)", dirEntry, found, err)
	}
	t.Logf("directory %q durable ownership after publication: owned=%v", nestedDir, dirEntry.Owned)

	clock := &nestedRemovalClock{wall: time.Unix(1_800_000_000, 0), mono: time.Hour}
	processed := 0
	reconciler, err := reconcile.New(fixture.repo, remote, func(context.Context, state.Entry) error {
		processed++
		return nil
	}, reconcile.Options{
		Workers: 1, Now: clock.Now, MonotonicNow: clock.Monotonic,
		DeleteRemote: true, PolicyGeneration: policyGeneration,
		Publisher: fixture.publisher, Directories: fixture.publisher,
	})
	if err != nil {
		t.Fatalf("create reconciler: %v", err)
	}
	// Run drains the queue; a coverage check deferred by a second is retried,
	// exactly as the poll loop's next pass would.
	run := func() {
		t.Helper()
		for attempt := 0; attempt < 10; attempt++ {
			err := reconciler.Run(ctx)
			if err == nil {
				return
			}
			if !errors.Is(err, reconcile.ErrIncomplete) {
				t.Fatalf("reconcile at +%v: %v", clock.Monotonic()-time.Hour, err)
			}
			clock.Advance(2 * time.Second)
		}
		t.Fatalf("reconciliation at +%v never settled", clock.Monotonic()-time.Hour)
	}
	candidate := func() (state.AbsenceCandidate, bool) {
		t.Helper()
		value, found, err := fixture.repo.GetAbsenceCandidate(ctx, nestedFile)
		if err != nil {
			t.Fatalf("read candidate for %q: %v", nestedFile, err)
		}
		return value, found
	}
	sessionStart := clock.Now()

	// Startup validates the mirror with a full scan; nothing is missing yet.
	run()
	if value, found := candidate(); found {
		t.Fatalf("candidate for %q before any deletion: %+v", nestedFile, value)
	}

	// The file is deleted on the server and the next scan sees the change.
	clock.Advance(time.Minute)
	remote.remove(nestedFile)
	clock.Advance(time.Minute)
	run()
	first, found := candidate()
	if !found || first.Observations < 1 {
		t.Fatalf("after the subdirectory's scan: candidate for %q = (%+v, found=%v), want the first absence observation", nestedFile, first, found)
	}

	// Root scans and their coverage checks keep running every minute. The
	// subdirectory is unchanged, so its evidence must not be discarded.
	for minute := 3; minute <= 16; minute++ {
		clock.Advance(time.Minute)
		run()
		current, found := candidate()
		if !found || current.FirstSeenNS != first.FirstSeenNS {
			t.Fatalf("at +%dm: candidate for %q = (%+v, found=%v), want the original evidence from %+v", minute, nestedFile, current, found, first)
		}
		if !nestedRemovalLocalExists(t, fixture.guard, nestedFile) {
			t.Fatalf("at +%dm: %q was deleted before its hold elapsed", minute, nestedFile)
		}
	}

	// Hourly passes through the hold. Absence is never enough on its own.
	for clock.Now().Sub(sessionStart) < 23*time.Hour {
		clock.Advance(time.Hour)
		run()
		if current, found := candidate(); !found || current.FirstSeenNS != first.FirstSeenNS {
			t.Fatalf("at +%v: candidate for %q = (%+v, found=%v), want the original evidence", clock.Now().Sub(sessionStart), nestedFile, current, found)
		}
		if !nestedRemovalLocalExists(t, fixture.guard, nestedFile) {
			t.Fatalf("at +%v: %q was deleted before its 24-hour hold elapsed", clock.Now().Sub(sessionStart), nestedFile)
		}
	}

	// The daily full scan is an independent complete listing of the
	// subdirectory. It is a further observation, but the hold has not elapsed.
	clock.Advance(sessionStart.Add(24 * time.Hour).Sub(clock.Now()))
	if err := reconciler.ScheduleFullScan(ctx); err != nil {
		t.Fatalf("schedule the daily full scan: %v", err)
	}
	run()
	daily, found := candidate()
	if !found || daily.Observations < 2 || daily.FirstSeenNS != first.FirstSeenNS {
		t.Fatalf("after the daily full scan: candidate for %q = (%+v, found=%v), want a second observation of the original evidence %+v", nestedFile, daily, found, first)
	}
	if !nestedRemovalLocalExists(t, fixture.guard, nestedFile) {
		t.Fatalf("%q was deleted before the hold measured from its first observation elapsed", nestedFile)
	}

	// Once the hold has elapsed, a full scan that started after the deadline
	// must observe the absence again; only then is the local file deleted.
	clock.Advance(3 * time.Minute)
	run()
	if value, found := candidate(); found {
		t.Fatalf("candidate for %q survived confirmed deletion: %+v", nestedFile, value)
	}
	if entry, found, err := fixture.repo.GetEntry(ctx, nestedFile); err != nil || found {
		t.Fatalf("entry for %q after confirmed deletion = (%+v, found=%v, err=%v), want removed", nestedFile, entry, found, err)
	}
	if nestedRemovalLocalExists(t, fixture.guard, nestedFile) {
		t.Fatalf("%q still exists locally after confirmed remote deletion", nestedFile)
	}

	// Nothing else was touched: the present directory and files remain.
	if entry, found, err := fixture.repo.GetEntry(ctx, nestedDir); err != nil || !found {
		t.Fatalf("directory %q after nested deletion = (%+v, found=%v, err=%v), want retained", nestedDir, entry, found, err)
	}
	if !nestedRemovalLocalExists(t, fixture.guard, nestedDir) {
		t.Fatalf("directory %q was removed with its deleted child", nestedDir)
	}
	for _, name := range fillers {
		if !nestedRemovalLocalExists(t, fixture.guard, name) {
			t.Fatalf("present file %q was removed", name)
		}
		if value, found, err := fixture.repo.GetAbsenceCandidate(ctx, name); err != nil || found {
			t.Fatalf("present file %q became an absence candidate: (%+v, found=%v, err=%v)", name, value, found, err)
		}
	}
	if processed != 0 {
		t.Fatalf("reconciler scheduled %d content transfers, want none for an unchanged mirror", processed)
	}
}
