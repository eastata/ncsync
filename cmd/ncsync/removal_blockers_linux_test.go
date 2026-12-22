//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ncsync/internal/controller"
	"ncsync/internal/dav"
	"ncsync/internal/diagnostics"
	"ncsync/internal/publisher"
	"ncsync/internal/reconcile"
	"ncsync/internal/state"
)

// These tests drive the real scheduler, status mapping and bounded log handler
// against a real mirror, so what they assert is what an operator would see.

type failableRemote struct {
	*nestedRemovalRemote
	mu      sync.Mutex
	failing map[string]error
}

func (r *failableRemote) fail(name string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failing == nil {
		r.failing = map[string]error{}
	}
	if err == nil {
		delete(r.failing, name)
		return
	}
	r.failing[name] = err
}

func (r *failableRemote) ListTo(ctx context.Context, name string, depth int, fn func(dav.Entry) error) error {
	r.mu.Lock()
	err := r.failing[name]
	r.mu.Unlock()
	if err != nil {
		return err
	}
	return r.nestedRemovalRemote.ListTo(ctx, name, depth, fn)
}

// putEncryptedDir adds a folder the server marks end-to-end encrypted, which
// ncsync cannot mirror.
func (r *failableRemote) putEncryptedDir(name string) {
	r.nestedRemovalRemote.mu.Lock()
	defer r.nestedRemovalRemote.mu.Unlock()
	r.putDirLocked(name)
	entry := r.entries[name]
	entry.Encrypted = true
	r.entries[name] = entry
}

type statusReading struct{ progress, readiness, retryReason, blockedReason string }

func (s statusReading) healthy() bool {
	return s.readiness == "ready" && s.retryReason == "none" && s.blockedReason == "none"
}

type logRecord struct {
	Level   string            `json:"level"`
	Event   string            `json:"event"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields"`
}

type scenarioRun struct {
	readings []statusReading
	logs     []logRecord
}

func (r scenarioRun) records(level, event string) []logRecord {
	var found []logRecord
	for _, record := range r.logs {
		if record.Level == level && record.Event == event {
			found = append(found, record)
		}
	}
	return found
}

type removalScenario struct {
	t      *testing.T
	fx     *auditOverlapLinuxFixture
	remote *failableRemote
	clock  *nestedRemovalClock
	rec    *reconcile.Reconciler
	// downloadFails names files whose download fails.
	downloadFails map[string]bool
}

// newRemovalScenario mirrors dir/file, dir/other and keep. A normal mirror has
// enough other files that removing a folder is not suspected bulk loss.
func newRemovalScenario(t *testing.T, tiny bool) *removalScenario {
	t.Helper()
	fx := newAuditOverlapLinuxFixture(t)
	ctx := context.Background()
	remote := &failableRemote{nestedRemovalRemote: newNestedRemovalRemote(1_700_000_000)}
	remote.putDir("dir")
	names := []string{"keep", "dir/file", "dir/other"}
	if !tiny {
		for i := 0; i < 40; i++ {
			names = append(names, fmt.Sprintf("filler%02d", i))
		}
	}
	if err := fx.publisher.EnsureDirectory(ctx, remote.published("dir")); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		remote.putFile(name, 4)
		if _, err := fx.publish(ctx, remote.published(name), bytes.Repeat([]byte{'n'}, 4)); err != nil {
			t.Fatal(err)
		}
	}
	clock := &nestedRemovalClock{wall: time.Unix(1_800_000_000, 0), mono: time.Hour}
	s := &removalScenario{t: t, fx: fx, remote: remote, clock: clock, downloadFails: map[string]bool{}}
	rec, err := reconcile.New(fx.repo, remote, func(_ context.Context, entry state.Entry) error {
		if s.downloadFails[entry.Path] {
			return errors.New("download refused by the server")
		}
		return nil
	}, reconcile.Options{
		Workers: 1, Now: clock.Now, MonotonicNow: clock.Monotonic, DeleteRemote: true, PolicyGeneration: 23,
		Publisher: fx.publisher, Directories: fx.publisher,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.rec = rec
	if err := s.pass(ctx); err != nil {
		t.Fatalf("initial pass: %v", err)
	}
	return s
}

// pass runs one reconciliation pass the way serve does. A coverage check that
// is deferred by a second is retried, as the next poll would.
func (s *removalScenario) pass(ctx context.Context) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		err = runReconciliationSuccessPass(ctx, s.rec.Run, s.fx.repo, s.clock.Now)
		if err == nil || !errors.Is(err, reconcile.ErrIncomplete) {
			return err
		}
		if blocked, ok := reconcile.Blocked(err); ok && len(blocked.Blockers) > 0 {
			return err
		}
		s.clock.Advance(2 * time.Second)
	}
	return err
}

func (s *removalScenario) local(path string) string {
	return filepath.Join(s.fx.root, "mirror", filepath.FromSlash(path))
}

func (s *removalScenario) exists(path string) bool {
	_, err := os.Lstat(s.local(path))
	return err == nil
}

func (s *removalScenario) writeLocal(path string) {
	s.t.Helper()
	if err := os.WriteFile(s.local(path), []byte("local"), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// drive runs passes through the scheduler, one simulated minute apart, calling
// each before pass n (1-based).
func (s *removalScenario) drive(passes int, each func(pass int)) scenarioRun {
	s.t.Helper()
	var out scenarioRun
	var sink bytes.Buffer
	logger, handler := diagnostics.NewLogger(&sink, diagnostics.LogOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var current statusReading
	runs := 0
	err := runScheduler(ctx, schedulerOptions{
		Run: func(ctx context.Context) error {
			runs++
			if runs > 1 {
				out.readings = append(out.readings, current)
			}
			if runs > passes {
				cancel()
				return nil
			}
			if each != nil {
				each(runs)
			}
			s.clock.Advance(time.Minute)
			return s.pass(ctx)
		},
		StateChanged: func(next controller.State, err error, _ time.Duration) {
			// Syncing is the pass in progress; status keeps the last settled outcome.
			if next == controller.StateSyncing || next == controller.StateStarting {
				return
			}
			progress, readiness, reason := controllerStatus(next, err)
			current = statusReading{progress, readiness, reason, actionableBlockedReason(reason)}
		},
		Logger: logger,
		Poll:   time.Millisecond, RetryMin: time.Millisecond, RetryMax: time.Millisecond,
		Jitter: func(delay time.Duration) time.Duration { return delay },
	})
	if err != nil {
		s.t.Fatalf("scheduler: %v", err)
	}
	closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer closeCancel()
	if err := handler.Close(closeCtx); err != nil {
		s.t.Fatalf("flush logs: %v", err)
	}
	for _, line := range bytes.Split(bytes.TrimSpace(sink.Bytes()), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var record logRecord
		if err := json.Unmarshal(line, &record); err != nil {
			s.t.Fatalf("log line %q: %v", line, err)
		}
		out.logs = append(out.logs, record)
	}
	return out
}

func (r scenarioRun) wantAll(t *testing.T, from, to int, want statusReading) {
	t.Helper()
	for pass := from; pass <= to; pass++ {
		if got := r.readings[pass-1]; got != want {
			t.Fatalf("pass %d status = %+v, want %+v", pass, got, want)
		}
	}
}

var healthy = statusReading{"idle", "ready", "none", "none"}

func (s *removalScenario) removeFolderOnServer() {
	s.remote.remove("dir/other")
	s.remote.remove("dir")
}

// A removal inside its hold is policy, not a fault.
func TestHeldRemovalReportsNoBlocker(t *testing.T) {
	s := newRemovalScenario(t, false)
	run := s.drive(16, func(pass int) {
		if pass == 2 {
			s.remote.remove("dir/file")
		}
	})
	run.wantAll(t, 1, 16, healthy)
	if got := run.records("warn", "failure"); len(got) != 0 {
		t.Fatalf("a held removal logged failures: %+v", got)
	}
	if s.exists("dir/file") {
		t.Fatal("removed file was not deleted after its hold")
	}
}

// Suspected bulk loss lengthens the hold; it does not block anything.
func TestBulkHeldRemovalReportsNoBlocker(t *testing.T) {
	s := newRemovalScenario(t, true)
	run := s.drive(20, func(pass int) {
		if pass == 2 {
			s.remote.remove("dir/file")
			s.removeFolderOnServer()
		}
	})
	run.wantAll(t, 1, 20, healthy)
	if got := run.records("warn", "failure"); len(got) != 0 {
		t.Fatalf("a bulk hold logged failures: %+v", got)
	}
	candidate, found, err := s.fx.repo.GetAbsenceCandidate(context.Background(), "dir")
	if err != nil || !found || !candidate.BulkHold {
		t.Fatalf("dir candidate = %+v found=%v err=%v, want a bulk hold", candidate, found, err)
	}
	if !s.exists("dir") || !s.exists("dir/file") {
		t.Fatal("bulk-held content was removed early")
	}
}

// The mirror is read-only: content in it that ncsync did not publish is a
// fault that must be reported, with its paths, until it is dealt with.
func TestUnpublishedLocalContentIsReportedWithPaths(t *testing.T) {
	s := newRemovalScenario(t, false)
	s.writeLocal("dir/mine.txt")
	run := s.drive(34, func(pass int) {
		switch pass {
		case 2:
			s.remote.remove("dir/file")
		case 6:
			s.removeFolderOnServer()
		case 24:
			s.writeLocal("dir/mine2.txt")
		case 30:
			for _, name := range []string{"dir/mine.txt", "dir/mine2.txt"} {
				if err := os.Remove(s.local(name)); err != nil {
					t.Fatal(err)
				}
			}
		}
	})

	blocked := statusReading{"waiting", "degraded", "unpublished_local_content", "remove_local_content_not_published_by_ncsync"}
	run.wantAll(t, 1, 14, healthy)
	run.wantAll(t, 18, 29, blocked)

	failures := run.records("warn", "failure")
	if len(failures) != 1 {
		t.Fatalf("%d failure records while one failure stayed active, want 1: %+v", len(failures), failures)
	}
	first := failures[0]
	for _, want := range []string{"remove or move the local files that ncsync did not publish", `"dir/mine.txt"`, `removal of "dir"`} {
		if !strings.Contains(first.Message, want) {
			t.Errorf("failure record lacks %q: %s", want, first.Message)
		}
	}
	if strings.Contains(first.Message, "server reachability") || first.Fields["class"] != "policy" {
		t.Errorf("failure record points at the wrong cause: %+v", first)
	}

	// The causes changed while the failure stayed active: that needs its own record.
	var named, both bool
	for _, record := range run.records("info", "event") {
		named = named || strings.Contains(record.Message, `"dir/mine.txt"`)
		both = both || (strings.Contains(record.Message, `"dir/mine.txt"`) && strings.Contains(record.Message, `"dir/mine2.txt"`))
	}
	if !named || !both {
		t.Errorf("detail records did not name the first file then both files: %+v", run.records("info", "event"))
	}

	// Once the files are gone, the folder is removed and the service recovers.
	run.wantAll(t, 32, 34, healthy)
	if s.exists("dir") {
		t.Fatal("folder was not removed after the local content was cleared")
	}
	if len(run.records("info", "recovered")) == 0 {
		t.Error("recovery was not logged")
	}
}

// A removal whose confirming listing keeps failing names the folder that
// cannot be listed, and keeps pointing at the server.
func TestFailingConfirmationListingNamesTheFolder(t *testing.T) {
	s := newRemovalScenario(t, false)
	run := s.drive(40, func(pass int) {
		switch pass {
		case 2:
			s.remote.remove("dir/file")
		case 8:
			s.remote.fail("dir", errors.New("server error 500"))
		case 18:
			s.remote.fail("dir", nil)
		}
	})
	var named bool
	for _, record := range run.records("warn", "failure") {
		named = named || (strings.Contains(record.Message, `waiting on "dir" (directory scan, failed`) &&
			strings.Contains(record.Message, "server error 500"))
	}
	if !named {
		t.Fatalf("no failure record names the folder that cannot be listed: %+v", run.logs)
	}
	last := run.readings[len(run.readings)-1]
	if !last.healthy() || s.exists("dir/file") {
		t.Fatalf("did not recover once the server listed dir again: %+v, file exists %v", last, s.exists("dir/file"))
	}
	var generic bool
	for _, reading := range run.readings {
		generic = generic || (reading.retryReason == "dependency_or_internal" &&
			reading.blockedReason == "verify_server_reachability_storage_capacity_and_service_logs")
	}
	if !generic {
		t.Error("a removal waiting on failing server work should keep the server-reachability hint")
	}
}

func TestExcludedScopeIsNamedAndNotBlamedOnTheServer(t *testing.T) {
	s := newRemovalScenario(t, false)
	s.remote.putEncryptedDir("enc")
	run := s.drive(4, nil)
	run.wantAll(t, 1, 4, statusReading{"waiting", "degraded", "excluded_scope", "review_encrypted_or_inaccessible_scope_that_is_not_mirrored"})
	failures := run.records("warn", "failure")
	if len(failures) != 1 || !strings.Contains(failures[0].Message, `scope that ncsync does not mirror: "enc"`) ||
		strings.Contains(failures[0].Message, "server reachability") {
		t.Fatalf("failure record = %+v", failures)
	}
}

func TestUnresolvedWorkNamesItsPaths(t *testing.T) {
	s := newRemovalScenario(t, false)
	s.remote.putDir("a")
	s.remote.putFile("a/b.bin", 4)
	s.downloadFails["a/b.bin"] = true
	run := s.drive(5, nil)
	run.wantAll(t, 1, 3, statusReading{"waiting", "degraded", "dependency_or_internal", "verify_server_reachability_storage_capacity_and_service_logs"})
	failures := run.records("warn", "failure")
	if len(failures) != 1 || !strings.Contains(failures[0].Message, `"a/b.bin" (download, failed`) ||
		!strings.Contains(failures[0].Message, "download refused by the server") {
		t.Fatalf("failure record = %+v", failures)
	}
}

// The refusal names what is in the way and whether ncsync owns it.
func TestNotEmptyRefusalNamesWhatBlocks(t *testing.T) {
	s := newRemovalScenario(t, false)
	ctx := context.Background()
	s.writeLocal("dir/zz-mine.txt")
	for i := 0; i < 20; i++ {
		s.writeLocal(fmt.Sprintf("dir/extra%02d", i))
	}
	// Make dir deletable as far as the index goes, so only its content stops it.
	s.remote.remove("dir/file")
	s.remote.remove("dir/other")
	s.remote.remove("dir")
	for minute := 0; minute < 30; minute++ {
		s.clock.Advance(time.Minute)
		if err := s.pass(ctx); err != nil {
			if blocked, ok := reconcile.Blocked(err); ok && blocked.Primary() == reconcile.BlockLocalContent {
				var causes []reconcile.Cause
				for _, blocker := range blocked.Blockers {
					if blocker.Kind == reconcile.BlockLocalContent {
						causes = append(causes, blocker.Causes...)
						if blocker.Extra == 0 {
							t.Errorf("a directory with 21 foreign children reported no more: %+v", blocker)
						}
					}
				}
				if len(causes) != 16 {
					t.Fatalf("named %d children, want the bounded 16: %+v", len(causes), causes)
				}
				if len(blocked.Error()) > 700 {
					t.Fatalf("error text is %d bytes; it must stay short enough for the log detail", len(blocked.Error()))
				}
				return
			}
		}
	}
	t.Fatal("the folder was never reported as blocked by local content")
}

// The real publisher tells content it published from content it did not.
func TestPublisherRefusalSeparatesOwnedFromForeignChildren(t *testing.T) {
	s := newRemovalScenario(t, false)
	ctx := context.Background()
	s.writeLocal("dir/mine.txt")
	// dir is gone from the server and seen missing twice, so the publisher will
	// consider it, while the hold keeps its files in place.
	s.remote.remove("dir/file")
	s.removeFolderOnServer()
	for pass := 0; pass < 2; pass++ {
		s.clock.Advance(time.Minute)
		if err := s.pass(ctx); err != nil {
			t.Fatalf("pass %d: %v", pass, err)
		}
	}
	err := s.fx.publisher.DeleteOwned(ctx, "dir")
	var refusal *publisher.NotEmptyError
	if !errors.As(err, &refusal) || !errors.Is(err, publisher.ErrNotEmpty) {
		t.Fatalf("DeleteOwned(dir) = %v, want a detailed ErrNotEmpty", err)
	}
	if got := strings.Join(refusal.Unpublished, ","); got != "dir/mine.txt" {
		t.Errorf("unpublished = %q, want only the file ncsync did not write", got)
	}
	if got := strings.Join(refusal.Published, ","); got != "dir/file,dir/other" {
		t.Errorf("published = %q, want the files ncsync wrote", got)
	}
	if !strings.Contains(err.Error(), `"dir/mine.txt"`) || strings.Contains(err.Error(), `"dir/file"`) {
		t.Errorf("error text should name only what an operator must act on: %v", err)
	}
}
