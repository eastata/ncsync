package reconcile

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/state"
)

func TestPersistentWorkSurvivesFailureAndRestartWhileStableItemsProgress(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryRepository()
	remote := newMemoryDAV()
	remote.putDir("a")
	remote.putFile("a/broken", "one")
	remote.putFile("stable.txt", "one")
	now := time.Unix(100, 0)
	var fail atomic.Bool
	fail.Store(true)
	var stableCalls atomic.Int64
	process := func(_ context.Context, entry state.Entry) error {
		if entry.Path == "a/broken" && fail.Load() {
			return errors.New("injected fixture outcome")
		}
		if entry.Path == "stable.txt" {
			stableCalls.Add(1)
		}
		return nil
	}
	first, err := New(repository, remote, process, Options{Workers: 3, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Run(ctx); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("first run error = %v, want unresolved work", err)
	}
	if stableCalls.Load() != 1 {
		t.Fatalf("stable file processed %d times while sibling failed", stableCalls.Load())
	}
	if !repository.hasWork("a/broken", state.WorkContent) {
		t.Fatal("failed content work was not persisted")
	}
	if !repository.hasWork("", state.WorkDirectoryCheck) {
		t.Fatal("root did not retain its post-child coverage check")
	}

	// A new reconciler instance uses the same durable work/repository state.
	fail.Store(false)
	now = now.Add(5 * time.Second)
	restarted, err := New(repository, remote, process, Options{Workers: 2, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.Run(ctx); err != nil {
		t.Fatalf("restarted reconciliation: %v", err)
	}
	if repository.hasAnyWork() {
		t.Fatalf("work remained after repair: %+v", repository.workSnapshot())
	}
	if stableCalls.Load() != 1 {
		t.Fatalf("stable file was unnecessarily retried: %d calls", stableCalls.Load())
	}
}

func TestUnownedUnchangedNestedObservationsResumeContentWork(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryRepository()
	remote := newMemoryDAV()
	remote.putDir("nested")
	remote.putFile("nested/rebuilt.bin", "same")
	remote.mu.Lock()
	root := remote.nodes[""]
	directory := remote.nodes["nested"]
	file := remote.nodes["nested/rebuilt.bin"]
	remote.mu.Unlock()
	repository.entries[""] = state.Entry{Path: "", Kind: state.EntryDirectory, RemoteID: root.FileID, Validator: root.HTTPETag}
	repository.entries["nested"] = state.Entry{Path: "nested", Kind: state.EntryDirectory, RemoteID: directory.FileID, Validator: directory.HTTPETag}
	repository.entries["nested/rebuilt.bin"] = state.Entry{Path: "nested/rebuilt.bin", Kind: state.EntryFile, RemoteID: file.FileID, Validator: file.HTTPETag, RemoteSize: file.Size, RemoteSizeKnown: true}

	var processed []state.Entry
	process := func(_ context.Context, entry state.Entry) error {
		processed = append(processed, entry)
		return nil
	}
	reconciler, err := New(repository, remote, process, Options{Workers: 2, Now: func() time.Time { return time.Unix(500, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("reconcile unowned rebuilt observations: %v; work=%+v", err, repository.workSnapshot())
	}
	if len(processed) != 1 || processed[0].Path != "nested/rebuilt.bin" {
		t.Fatalf("content recovery work=%+v, want one nested unchanged file", processed)
	}
	if processed[0].RemoteID != file.FileID || processed[0].Validator != file.HTTPETag || processed[0].RemoteSize != file.Size {
		t.Fatalf("recovery used changed source metadata: got=%+v remote=%+v", processed[0], file)
	}
	if repository.hasAnyWork() {
		t.Fatalf("recovery left durable work: %+v", repository.workSnapshot())
	}
}

func TestPostChildCheckDetectsChangingParentAndRescans(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryRepository()
	remote := newMemoryDAV()
	remote.putFile("changing.txt", "version-1")
	now := time.Unix(200, 0)
	var processed atomic.Int64
	process := func(_ context.Context, entry state.Entry) error {
		if entry.Path == "changing.txt" && processed.Add(1) == 1 {
			remote.putFile("changing.txt", "version-2")
		}
		return nil
	}
	reconciler, err := New(repository, remote, process, Options{Workers: 2, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 5; attempt++ {
		err = reconciler.Run(ctx)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrIncomplete) {
			t.Fatalf("run %d: %v", attempt, err)
		}
		now = now.Add(10 * time.Second)
	}
	if err != nil {
		t.Fatalf("reconciliation did not settle: %v", err)
	}
	if processed.Load() < 2 {
		t.Fatalf("changed child was processed %d times; parent change was hidden", processed.Load())
	}
	if repository.hasAnyWork() {
		t.Fatalf("stable post-check left work: %+v", repository.workSnapshot())
	}
}

func TestAccessLossKeepsDirectoryWorkAndUnrelatedFilesProgress(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryRepository()
	remote := newMemoryDAV()
	remote.putDir("private")
	remote.putFile("private/one.txt", "one")
	remote.putFile("available.txt", "ok")
	remote.setListFailure("private", errors.New("injected access loss"))
	now := time.Unix(300, 0)
	var available atomic.Int64
	reconciler, err := New(repository, remote, func(_ context.Context, entry state.Entry) error {
		if entry.Path == "available.txt" {
			available.Add(1)
		}
		return nil
	}, Options{Workers: 3, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("access-loss run = %v, want incomplete", err)
	}
	if available.Load() != 1 {
		t.Fatalf("unrelated file did not progress: calls=%d", available.Load())
	}
	if !repository.hasWork("private", state.WorkDirectoryScan) {
		t.Fatal("inaccessible directory work was lost")
	}
	remote.setListFailure("private", nil)
	now = now.Add(10 * time.Second)
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("recovery after access returns: %v", err)
	}
	if repository.hasAnyWork() {
		t.Fatalf("recovery left work: %+v", repository.workSnapshot())
	}
}

func TestExcludedEncryptedScopeRetainsOwnedDataAndIncompleteCoverage(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryRepository()
	repository.entries["encrypted/keep.txt"] = state.Entry{Path: "encrypted/keep.txt", Kind: state.EntryFile, Owned: true}
	remote := newMemoryDAV()
	remote.putDir("encrypted")
	remote.putFile("encrypted/keep.txt", "remote")
	now := time.Unix(350, 0)
	reconciler, err := New(repository, remote, nil, Options{
		Workers: 2, Now: func() time.Time { return now }, DeleteRemote: true,
		Excluded: func(path string) bool { return path == "encrypted" || strings.HasPrefix(path, "encrypted/") },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("excluded subtree coverage = %v, want explicit incomplete result", err)
	}
	if entry, found, err := repository.GetEntry(ctx, "encrypted/keep.txt"); err != nil || !found || !entry.Owned {
		t.Fatalf("excluded owned object was not retained: %+v found=%v err=%v", entry, found, err)
	}
	if _, found, err := repository.GetAbsenceCandidate(ctx, "encrypted/keep.txt"); err != nil || found {
		t.Fatalf("excluded subtree gained deletion evidence: found=%v err=%v", found, err)
	}
	if !repository.hasWork("encrypted", state.WorkFullScan) {
		t.Fatalf("excluded scope was reported complete without durable unresolved work: %+v", repository.workSnapshot())
	}
}

func TestEncryptedObservationIsPersistedAsExcludedWorkThenReconsidered(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryRepository()
	repository.entries["secret.txt"] = state.Entry{Path: "secret.txt", Kind: state.EntryFile, Owned: true, Digest: []byte("prior")}
	remote := newMemoryDAV()
	remote.putFile("secret.txt", "encrypted bytes")
	remote.mu.Lock()
	entry := remote.nodes["secret.txt"]
	entry.Encrypted = true
	remote.nodes["secret.txt"] = entry
	remote.mu.Unlock()
	var processed atomic.Int64
	now := time.Unix(375, 0)
	reconciler, err := New(repository, remote, func(context.Context, state.Entry) error {
		processed.Add(1)
		return nil
	}, Options{Workers: 2, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("encrypted scan result = %v, want incomplete coverage", err)
	}
	if !repository.hasWork("secret.txt", state.WorkExcluded) || processed.Load() != 0 {
		t.Fatalf("encrypted content was not safely excluded: work=%+v processed=%d", repository.workSnapshot(), processed.Load())
	}
	if entry, found, _ := repository.GetEntry(ctx, "secret.txt"); !found || !entry.Owned || !entry.Encrypted {
		t.Fatalf("encrypted observation lost existing owned data or marker: %+v found=%v", entry, found)
	}
	remote.mu.Lock()
	entry = remote.nodes["secret.txt"]
	entry.Encrypted = false
	remote.version++
	entry.HTTPETag = fmt.Sprintf(`"v%d"`, remote.version)
	remote.nodes["secret.txt"] = entry
	remote.bumpLocked("")
	remote.mu.Unlock()
	var runErr error
	for attempt := 0; attempt < 4; attempt++ {
		now = now.Add(2 * time.Second)
		runErr = reconciler.Run(ctx)
		if runErr == nil {
			break
		}
		if !errors.Is(runErr, ErrIncomplete) {
			t.Fatalf("reconsider accessible file after encryption clears: %v", runErr)
		}
	}
	if runErr != nil {
		t.Fatalf("reconsider accessible file after encryption clears: %v; work=%+v entries=%+v", runErr, repository.workSnapshot(), repository.entries)
	}
	if processed.Load() != 1 || repository.hasAnyWork() {
		t.Fatalf("accessible file did not resume normally: processed=%d work=%+v", processed.Load(), repository.workSnapshot())
	}
}

func TestAbsentExcludedOwnedPathIsRetainedWithIncompleteCoverage(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryRepository()
	repository.policyEnabled = true
	repository.policyGeneration = 3
	repository.entries["private/missing.txt"] = state.Entry{Path: "private/missing.txt", Kind: state.EntryFile, Owned: true}
	remote := newMemoryDAV()
	now := time.Unix(360, 0)
	deleter := &memoryDeleter{repository: repository}
	reconciler, err := New(repository, remote, nil, Options{
		Now: func() time.Time { return now }, MonotonicNow: func() time.Duration { return 0 },
		DeleteRemote: true, PolicyGeneration: 3, Publisher: deleter,
		Excluded: func(path string) bool { return path == "private" || strings.HasPrefix(path, "private/") },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("absent excluded path coverage = %v, want incomplete", err)
	}
	if entry, found, err := repository.GetEntry(ctx, "private/missing.txt"); err != nil || !found || !entry.Owned {
		t.Fatalf("excluded absent path was removed: entry=%+v found=%v err=%v", entry, found, err)
	}
	if _, found, err := repository.GetAbsenceCandidate(ctx, "private/missing.txt"); err != nil || found {
		t.Fatalf("excluded path retained removal evidence: found=%v err=%v", found, err)
	}
	if !repository.hasWork("private/missing.txt", state.WorkContent) || len(deleter.deleted) != 0 {
		t.Fatalf("excluded path lacked durable incomplete work or reached publisher: work=%+v deleted=%v", repository.workSnapshot(), deleter.deleted)
	}
}

func TestWideAndDeepTreeUsesFixedWorkerConcurrency(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryRepository()
	remote := newMemoryDAV()
	for i := range 1200 {
		remote.putFile(fmt.Sprintf("wide/%05d", i), "x")
	}
	path := "deep"
	for i := range 48 {
		path += fmt.Sprintf("/d%02d", i)
		remote.putDir(path)
	}
	remote.putFile(path+"/leaf", "x")
	now := time.Unix(400, 0)
	var active, maximum, completed atomic.Int64
	process := func(context.Context, state.Entry) error {
		current := active.Add(1)
		for previous := maximum.Load(); current > previous && !maximum.CompareAndSwap(previous, current); previous = maximum.Load() {
		}
		time.Sleep(time.Microsecond)
		active.Add(-1)
		completed.Add(1)
		return nil
	}
	const workers = 3
	reconciler, err := New(repository, remote, process, Options{Workers: workers, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("wide/deep reconciliation: %v; work=%+v", err, repository.workSnapshot())
	}
	if maximum.Load() > workers || completed.Load() != 1201 {
		t.Fatalf("worker bound/progress: max-active=%d completed=%d workers=%d", maximum.Load(), completed.Load(), workers)
	}
	if repository.hasAnyWork() {
		t.Fatalf("wide/deep tree left work: %d items", len(repository.workSnapshot()))
	}
}

func TestFullEnumerationBypassesUnchangedEtagsAndResumesQueuedDirectories(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryRepository()
	remote := newMemoryDAV()
	remote.putDir("folder")
	remote.putFile("folder/old.txt", "old")
	now := time.Unix(450, 0)
	var discovered atomic.Int64
	process := func(_ context.Context, entry state.Entry) error {
		if entry.Path == "folder/new.txt" {
			discovered.Add(1)
		}
		return nil
	}
	first, err := New(repository, remote, process, Options{Workers: 2, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Run(ctx); err != nil {
		t.Fatalf("initial reconciliation: %v", err)
	}
	// The fixture has no directory publisher, so mark the already-present local
	// directory as owned to model the completed setup that the production
	// publisher normally provides.
	repository.mu.Lock()
	ownedFolder := repository.entries["folder"]
	ownedFolder.Owned = true
	repository.entries["folder"] = ownedFolder
	repository.mu.Unlock()
	initialFolderListings := remote.listCount("folder")

	// Simulate a server that adds an object but leaves both directory validators
	// unchanged. Incremental polling only sees the root and cannot reach the file.
	remote.mu.Lock()
	remote.version++
	remote.nodes["folder/new.txt"] = dav.Entry{Path: "folder/new.txt", HTTPETag: `"new-file"`, Size: 3}
	remote.mu.Unlock()
	if err := first.Run(ctx); err != nil {
		t.Fatalf("incremental poll: %v", err)
	}
	if discovered.Load() != 0 || remote.listCount("folder") != initialFolderListings {
		t.Fatal("incremental polling unexpectedly bypassed the unchanged directory validator")
	}

	// A forced enumeration queues every directory. Fail one listing after the
	// root has committed, then recreate the reconciler to prove queued work resumes.
	remote.setListFailure("folder", errors.New("injected temporary listing failure"))
	if err := first.ScheduleFullScan(ctx); err != nil {
		t.Fatalf("schedule full enumeration: %v", err)
	}
	if err := first.Run(ctx); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("interrupted full enumeration error = %v, want unresolved work", err)
	}
	if !repository.hasWork("folder", state.WorkFullScan) {
		t.Fatalf("failed nested full enumeration was not persisted: %+v", repository.workSnapshot())
	}
	remote.setListFailure("folder", nil)
	now = now.Add(10 * time.Second)
	restarted, err := New(repository, remote, process, Options{Workers: 2, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.Run(ctx); err != nil {
		t.Fatalf("resume full enumeration after restart: %v", err)
	}
	if discovered.Load() != 1 {
		t.Fatalf("full enumeration discovered new unchanged-etag descendant %d times, want 1", discovered.Load())
	}
}

func TestConfirmedAbsenceSurvivesRestartAndUsesPublisherAfterGrace(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryRepository()
	remote := newMemoryDAV()
	for i := range 10 {
		remote.putFile(fmt.Sprintf("file-%02d", i), "owned")
	}
	now := time.Unix(10_000, 0)
	var elapsed time.Duration
	deleter := &memoryDeleter{repository: repository}
	process := func(_ context.Context, entry state.Entry) error {
		repository.mu.Lock()
		defer repository.mu.Unlock()
		owned := repository.entries[entry.Path]
		owned.Owned = true
		owned.Digest = []byte(strings.Repeat("d", 32))
		repository.entries[entry.Path] = owned
		return nil
	}
	newReconciler := func() *Reconciler {
		reconciler, err := New(repository, remote, process, Options{
			Workers: 3, Now: func() time.Time { return now }, MonotonicNow: func() time.Duration { return elapsed },
			DeleteRemote: true, PolicyGeneration: 7, Publisher: deleter,
		})
		if err != nil {
			t.Fatal(err)
		}
		return reconciler
	}
	reconciler := newReconciler()
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("initial owned scan: %v", err)
	}
	remote.removeFile("file-00")
	if err := reconciler.ScheduleFullScan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("first absence observation: %v", err)
	}
	candidate, found, err := repository.GetAbsenceCandidate(ctx, "file-00")
	if err != nil || !found || candidate.Observations != 1 || candidate.BulkHold {
		t.Fatalf("first absence candidate = %+v, found=%v, err=%v", candidate, found, err)
	}
	if len(deleter.deleted) != 0 {
		t.Fatal("single absence observation deleted an owned file")
	}

	// Confirm the second observation after the minimum separation. The candidate
	// remains on the normal 24-hour policy because only 1/10 owned paths are gone.
	now = now.Add(10 * time.Minute)
	elapsed += 10 * time.Minute
	if err := reconciler.ScheduleFullScan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("second absence observation: %v", err)
	}
	candidate, found, err = repository.GetAbsenceCandidate(ctx, "file-00")
	if err != nil || !found || candidate.Observations != 2 || candidate.BulkHold || candidate.DeleteAfterNS != time.Unix(10_000, 0).Add(24*time.Hour).UnixNano() {
		t.Fatalf("confirmed candidate = %+v, found=%v, err=%v", candidate, found, err)
	}

	// A large wall-clock jump alone cannot mature the persisted hold; elapsed
	// process-monotonic time remains authoritative for the 24-hour grace.
	now = now.Add(72 * time.Hour)
	elapsed += time.Second
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("run after forward wall-clock jump: %v", err)
	}
	if len(deleter.deleted) != 0 {
		t.Fatal("forward wall-clock jump prematurely removed an owned file")
	}

	// A backward jump followed by a complete observation restarts confirmation.
	now = time.Unix(10_000, 0).Add(5 * time.Minute)
	elapsed += time.Second
	if err := reconciler.ScheduleFullScan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("run after backward wall-clock jump: %v", err)
	}
	candidate, found, err = repository.GetAbsenceCandidate(ctx, "file-00")
	if err != nil || !found || candidate.Observations != 1 {
		t.Fatalf("backward jump did not reset evidence: %+v, found=%v, err=%v", candidate, found, err)
	}
	if len(deleter.deleted) != 0 {
		t.Fatal("backward wall-clock jump removed an owned file")
	}

	// Restart at a would-be expiry boundary. The new session forces a full scan
	// and resets elapsed-time evidence, so deletion cannot happen on startup.
	now = time.Unix(10_000, 0).Add(24 * time.Hour)
	elapsed = 0
	restarted := newReconciler()
	if err := restarted.Run(ctx); err != nil {
		t.Fatalf("restart absence reconciliation: %v", err)
	}
	candidate, found, err = repository.GetAbsenceCandidate(ctx, "file-00")
	if err != nil || !found || candidate.Observations != 1 || len(deleter.deleted) != 0 {
		t.Fatalf("restart did not demand fresh confirmation: %+v, found=%v, deleted=%v, err=%v", candidate, found, deleter.deleted, err)
	}

	// A fresh independent observation and a full grace in this process lead to
	// automatic publisher-mediated deletion, with no approval step.
	now = now.Add(10 * time.Minute)
	elapsed += 10 * time.Minute
	if err := restarted.ScheduleFullScan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Run(ctx); err != nil {
		t.Fatalf("post-restart second absence observation: %v", err)
	}
	now = now.Add(24 * time.Hour)
	elapsed += 24 * time.Hour
	if err := restarted.Run(ctx); err != nil {
		t.Fatalf("mature absence hold: %v", err)
	}
	if len(deleter.deleted) != 1 || deleter.deleted[0] != "file-00" {
		t.Fatalf("publisher removals = %v, want [file-00]", deleter.deleted)
	}
	if _, found, err := repository.GetEntry(ctx, "file-00"); err != nil || found {
		t.Fatalf("deleted entry remains in repository: found=%v err=%v", found, err)
	}
}

func TestBulkEmptyRootUsesSeventyTwoHourHoldAndDeletesDescendantsFirst(t *testing.T) {
	ctx := context.Background()
	repository := newMemoryRepository()
	for _, entry := range []state.Entry{
		{Path: "a", Kind: state.EntryDirectory, Owned: true},
		{Path: "a/file", Kind: state.EntryFile, Owned: true},
		{Path: "b", Kind: state.EntryFile, Owned: true},
		{Path: "local-only", Kind: state.EntryFile, Owned: false},
	} {
		repository.entries[entry.Path] = entry
	}
	remote := newMemoryDAV()
	now := time.Unix(40_000, 0)
	var elapsed time.Duration
	deleter := &memoryDeleter{repository: repository}
	reconciler, err := New(repository, remote, nil, Options{
		Now: func() time.Time { return now }, MonotonicNow: func() time.Duration { return elapsed },
		DeleteRemote: true, PolicyGeneration: 2, Publisher: deleter,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("initial empty-root observation: %v", err)
	}
	for _, path := range []string{"a", "a/file", "b"} {
		candidate, found, err := repository.GetAbsenceCandidate(ctx, path)
		if err != nil || !found || !candidate.BulkHold || candidate.DeleteAfterNS != now.Add(72*time.Hour).UnixNano() {
			t.Fatalf("bulk candidate %q = %+v found=%v err=%v", path, candidate, found, err)
		}
	}
	now = now.Add(24 * time.Hour)
	elapsed += 24 * time.Hour
	if err := reconciler.Run(ctx); err != nil {
		t.Fatalf("run during bulk hold: %v", err)
	}
	if len(deleter.deleted) != 0 {
		t.Fatalf("bulk hold removed entries at 24 hours: %v", deleter.deleted)
	}
	now = now.Add(48 * time.Hour)
	elapsed += 48 * time.Hour
	// A restart exactly at the bulk deadline cannot reuse persisted elapsed age.
	restarted, err := New(repository, remote, nil, Options{
		Now: func() time.Time { return now }, MonotonicNow: func() time.Duration { return elapsed },
		DeleteRemote: true, PolicyGeneration: 2, Publisher: deleter,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.Run(ctx); err != nil {
		t.Fatalf("restart at bulk deadline: %v", err)
	}
	if len(deleter.deleted) != 0 {
		t.Fatalf("restart at bulk deadline deleted entries: %v", deleter.deleted)
	}
	candidate, found, err := repository.GetAbsenceCandidate(ctx, "a/file")
	if err != nil || !found || candidate.Observations != 1 || !candidate.BulkHold || candidate.DeleteAfterNS != now.Add(72*time.Hour).UnixNano() {
		t.Fatalf("bulk restart did not start fresh evidence: %+v found=%v err=%v", candidate, found, err)
	}
	now = now.Add(10 * time.Minute)
	elapsed += 10 * time.Minute
	if err := restarted.ScheduleFullScan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Run(ctx); err != nil {
		t.Fatalf("second post-restart bulk observation: %v", err)
	}
	now = now.Add(72 * time.Hour)
	elapsed += 72 * time.Hour
	if err := restarted.Run(ctx); err != nil {
		t.Fatalf("expire restarted bulk hold with fresh enumeration: %v", err)
	}
	deleted := strings.Join(deleter.deleted, ",")
	if !strings.HasSuffix(deleted, ",a") || strings.Index(deleted, "a/file") > strings.LastIndex(deleted, ",a") {
		t.Fatalf("bulk removals were not descendant-first: %q", deleted)
	}
	if entry, found, err := repository.GetEntry(ctx, "local-only"); err != nil || !found || entry.Owned {
		t.Fatalf("unowned local-only data was removed: entry=%+v found=%v err=%v", entry, found, err)
	}
}

type memoryRepository struct {
	mu               sync.Mutex
	nextID           int64
	scans            map[int64]state.Scan
	observed         map[int64]map[string]state.Entry
	entries          map[string]state.Entry
	work             map[string]state.Work
	candidates       map[string]state.AbsenceCandidate
	policyEnabled    bool
	policyGeneration int64
}

func newMemoryRepository() *memoryRepository {
	return &memoryRepository{scans: map[int64]state.Scan{}, observed: map[int64]map[string]state.Entry{}, entries: map[string]state.Entry{}, work: map[string]state.Work{}, candidates: map[string]state.AbsenceCandidate{}}
}

func (m *memoryRepository) StartScan(_ context.Context, prefix string, started int64) (state.Scan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, scan := range m.scans {
		if scan.Prefix == prefix && !scan.Completed {
			delete(m.scans, id)
			delete(m.observed, id)
		}
	}
	m.nextID++
	scan := state.Scan{ID: m.nextID, Prefix: prefix, Generation: m.nextID, StartedNS: started}
	m.scans[scan.ID] = scan
	m.observed[scan.ID] = map[string]state.Entry{}
	return scan, nil
}

func (m *memoryRepository) PutScanObservations(_ context.Context, observations []state.ScanObservation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, observation := range observations {
		if _, ok := m.scans[observation.ScanID]; !ok {
			return errors.New("scan missing")
		}
		m.observed[observation.ScanID][observation.Entry.Path] = observation.Entry
	}
	return nil
}

func (m *memoryRepository) CommitDirectoryScan(_ context.Context, id, completed, now int64) error {
	return m.commitDirectoryScan(id, completed, now, false)
}

func (m *memoryRepository) CommitFullDirectoryScan(_ context.Context, id, completed, now int64) error {
	return m.commitDirectoryScan(id, completed, now, true)
}

func (m *memoryRepository) commitDirectoryScan(id, completed, now int64, full bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	scan := m.scans[id]
	observations := m.observed[id]
	self, ok := observations[scan.Prefix]
	if !ok || self.Kind != state.EntryDirectory {
		return errors.New("missing directory self observation")
	}
	for path, entry := range observations {
		if path == scan.Prefix {
			continue
		}
		old, exists := m.entries[path]
		if entry.Encrypted || !exists || !old.Owned || !sameObservation(old, entry) || full && entry.Kind == state.EntryDirectory {
			workState := state.WorkContent
			if entry.Encrypted {
				workState = state.WorkExcluded
			} else if entry.Kind == state.EntryDirectory {
				workState = state.WorkDirectoryScan
				if full {
					workState = state.WorkFullScan
				}
			}
			m.work[path] = state.Work{Path: path, Kind: int(entry.Kind), State: workState, DueNS: now, Generation: id}
		}
		if exists && old.Owned {
			entry.Owned = true
			entry.Digest = append([]byte(nil), old.Digest...)
		}
		m.entries[path] = entry
	}
	if old, exists := m.entries[scan.Prefix]; exists && old.Owned {
		self.Owned = true
		self.Digest = append([]byte(nil), old.Digest...)
	}
	m.entries[scan.Prefix] = self
	scan.Completed = true
	m.scans[id] = scan
	m.work[scan.Prefix] = state.Work{Path: scan.Prefix, Kind: int(state.EntryDirectory), State: state.WorkDirectoryCheck, DueNS: now, Generation: id}
	_ = completed
	return nil
}

func (m *memoryRepository) CompleteDirectoryCheck(_ context.Context, id, baselineID, completed, now int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	scan := m.scans[id]
	baseline := m.scans[baselineID]
	current, ok := m.observed[id][scan.Prefix]
	prior, hadPrior := m.observed[baselineID][scan.Prefix]
	if !ok || !hadPrior || baseline.Prefix != scan.Prefix {
		return false, errors.New("missing check observation")
	}
	changed := !sameObservation(current, prior)
	m.entries[scan.Prefix] = current
	scan.Completed = true
	m.scans[id] = scan
	if changed {
		m.work[scan.Prefix] = state.Work{Path: scan.Prefix, Kind: int(state.EntryDirectory), State: state.WorkDirectoryScan, DueNS: now, Generation: id}
	} else if m.hasDescendantWorkLocked(scan.Prefix) {
		work := m.work[scan.Prefix]
		work.DueNS = now + int64(time.Second)
		m.work[scan.Prefix] = work
	} else {
		delete(m.work, scan.Prefix)
		m.wakeAncestorsLocked(scan.Prefix)
		m.recordCandidatesLocked(baselineID, baseline.Prefix, completed)
	}
	return changed, nil
}

func (m *memoryRepository) hasDescendantWorkLocked(prefix string) bool {
	for path := range m.work {
		if path == prefix {
			continue
		}
		if prefix == "" || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func (m *memoryRepository) recordCandidatesLocked(scanID int64, prefix string, observed int64) {
	if !m.policyEnabled {
		return
	}
	listed := m.observed[scanID]
	for path, entry := range m.entries {
		if path == prefix || !entry.Owned || prefix != "" && !strings.HasPrefix(path, prefix+"/") {
			continue
		}
		relative := strings.TrimPrefix(path, prefix)
		relative = strings.TrimPrefix(relative, "/")
		child := relative
		if slash := strings.IndexByte(relative, '/'); slash >= 0 {
			child = relative[:slash]
		}
		childPath := child
		if prefix != "" {
			childPath = prefix + "/" + child
		}
		if present, exists := listed[childPath]; exists {
			delete(m.candidates, path)
			if present.Kind == state.EntryDirectory {
				for candidatePath := range m.candidates {
					if strings.HasPrefix(candidatePath, childPath+"/") {
						delete(m.candidates, candidatePath)
					}
				}
			}
			continue
		}
		candidate, exists := m.candidates[path]
		if !exists || candidate.PolicyGeneration != m.policyGeneration {
			candidate = state.AbsenceCandidate{Path: path, FirstSeenNS: observed, LastSeenNS: observed, Observations: 1, PolicyGeneration: m.policyGeneration, DeleteAfterNS: observed + int64(24*time.Hour)}
		} else if candidate.ScanID != scanID {
			if observed < candidate.LastSeenNS {
				candidate.FirstSeenNS = observed
				candidate.LastSeenNS = observed
				candidate.Observations = 1
				candidate.BulkHold = false
				candidate.DeleteAfterNS = observed + int64(24*time.Hour)
			} else {
				candidate.LastSeenNS = observed
				candidate.Observations++
			}
		}
		candidate.ScanID = scanID
		m.candidates[path] = candidate
	}
	owned := int64(0)
	for _, entry := range m.entries {
		if entry.Owned {
			owned++
		}
	}
	if len(m.candidates) > 100 || owned > 0 && int64(len(m.candidates))*10 > owned || prefix == "" && owned > 0 && len(listed) == 1 {
		for path, candidate := range m.candidates {
			if !candidate.BulkHold {
				candidate.DeleteAfterNS = observed + int64(72*time.Hour)
				candidate.BulkHold = true
			}
			m.candidates[path] = candidate
		}
	}
}

func (m *memoryRepository) ConfigureAbsencePolicy(_ context.Context, enabled bool, generation int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !enabled || enabled != m.policyEnabled || generation != m.policyGeneration {
		m.candidates = map[string]state.AbsenceCandidate{}
	}
	m.policyEnabled = enabled
	m.policyGeneration = generation
	return nil
}

func (m *memoryRepository) ResetAbsenceAges(_ context.Context, now int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for path, candidate := range m.candidates {
		candidate.FirstSeenNS = now
		candidate.LastSeenNS = now
		candidate.Observations = 0
		candidate.BulkHold = false
		candidate.DeleteAfterNS = now + int64(24*time.Hour)
		m.candidates[path] = candidate
	}
	return nil
}

func (m *memoryRepository) InvalidateAbsenceScope(_ context.Context, prefix string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for path := range m.candidates {
		if prefix == "" || path == prefix || strings.HasPrefix(path, prefix+"/") {
			delete(m.candidates, path)
		}
	}
	return nil
}

func (m *memoryRepository) AbsenceCandidatesPage(_ context.Context, before *string, limit int) ([]state.AbsenceCandidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	paths := make([]string, 0, len(m.candidates))
	for path := range m.candidates {
		if before == nil || path < *before {
			paths = append(paths, path)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	if len(paths) > limit {
		paths = paths[:limit]
	}
	result := make([]state.AbsenceCandidate, 0, len(paths))
	for _, path := range paths {
		result = append(result, m.candidates[path])
	}
	return result, nil
}

func (m *memoryRepository) GetAbsenceCandidate(_ context.Context, path string) (state.AbsenceCandidate, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	candidate, found := m.candidates[path]
	return candidate, found, nil
}

func (m *memoryRepository) AbsenceCounts(_ context.Context) (int64, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var owned int64
	for _, entry := range m.entries {
		if entry.Owned {
			owned++
		}
	}
	return int64(len(m.candidates)), owned, nil
}

func sameObservation(a, b state.Entry) bool {
	return a.Kind == b.Kind && a.RemoteID == b.RemoteID && a.Validator == b.Validator && a.RemoteSize == b.RemoteSize && a.Encrypted == b.Encrypted && a.ModifiedUnixNano == b.ModifiedUnixNano
}

func (m *memoryRepository) GetScan(_ context.Context, id int64) (state.Scan, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	scan, ok := m.scans[id]
	return scan, ok, nil
}

func (m *memoryRepository) GetEntry(_ context.Context, path string) (state.Entry, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.entries[path]
	return entry, ok, nil
}

func (m *memoryRepository) GetWork(_ context.Context, path string) (state.Work, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	work, ok := m.work[path]
	return work, ok, nil
}

func (m *memoryRepository) PutWork(_ context.Context, work state.Work) error {
	m.mu.Lock()
	m.work[work.Path] = work
	m.mu.Unlock()
	return nil
}

func (m *memoryRepository) DueWork(_ context.Context, workState int, now int64, _ state.WorkCursor, limit int) ([]state.Work, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var due []state.Work
	for _, work := range m.work {
		if work.State == workState && work.DueNS <= now {
			due = append(due, work)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		if due[i].DueNS == due[j].DueNS {
			return due[i].Path < due[j].Path
		}
		return due[i].DueNS < due[j].DueNS
	})
	if len(due) > limit {
		due = due[:limit]
	}
	return due, nil
}

func (m *memoryRepository) HasWorkBelow(_ context.Context, prefix string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for path := range m.work {
		if path != prefix && (prefix == "" && path != "" || prefix != "" && strings.HasPrefix(path, prefix+"/")) {
			return true, nil
		}
	}
	return false, nil
}

func (m *memoryRepository) DeferWhileDescendants(_ context.Context, prefix string, workState int, due int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	dirty := false
	for path := range m.work {
		if path != prefix && (prefix == "" && path != "" || prefix != "" && strings.HasPrefix(path, prefix+"/")) {
			dirty = true
			break
		}
	}
	if dirty {
		work, ok := m.work[prefix]
		if !ok || work.State != workState {
			return false, errors.New("work unavailable")
		}
		work.DueNS = due
		m.work[prefix] = work
	}
	return dirty, nil
}

func (m *memoryRepository) HasWork(context.Context) (bool, error) { return m.hasAnyWork(), nil }

func (m *memoryRepository) HasWorkState(_ context.Context, workState int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, work := range m.work {
		if work.State == workState {
			return true, nil
		}
	}
	return false, nil
}

func (m *memoryRepository) hasAnyWork() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.work) != 0
}

func (m *memoryRepository) hasWork(path string, workState int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	work, ok := m.work[path]
	return ok && work.State == workState
}

func (m *memoryRepository) workSnapshot() []state.Work {
	m.mu.Lock()
	defer m.mu.Unlock()
	work := make([]state.Work, 0, len(m.work))
	for _, item := range m.work {
		work = append(work, item)
	}
	return work
}

func (m *memoryRepository) ResolveWork(_ context.Context, path string, workState int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	work, ok := m.work[path]
	if !ok || work.State != workState {
		return errors.New("work unavailable")
	}
	delete(m.work, path)
	if workState == state.WorkContent {
		entry := m.entries[path]
		entry.Owned = true
		m.entries[path] = entry
	}
	m.wakeAncestorsLocked(path)
	return nil
}

func (m *memoryRepository) ExcludeWork(_ context.Context, path string, workState int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	work, ok := m.work[path]
	if !ok || work.State != workState {
		return nil
	}
	work.State = state.WorkExcluded
	work.DueNS = 0
	m.work[path] = work
	return nil
}

func (m *memoryRepository) wakeAncestorsLocked(path string) {
	for {
		if slash := strings.LastIndexByte(path, '/'); slash >= 0 {
			path = path[:slash]
		} else if path != "" {
			path = ""
		} else {
			return
		}
		work, ok := m.work[path]
		if ok && work.State == state.WorkDirectoryCheck {
			work.DueNS = 0
			m.work[path] = work
		}
	}
}

func (m *memoryRepository) RetryWork(_ context.Context, path string, workState int, due int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	work, ok := m.work[path]
	if !ok || work.State != workState {
		return errors.New("work unavailable")
	}
	work.DueNS = due
	work.Attempts++
	m.work[path] = work
	return nil
}

func (m *memoryRepository) DeferWork(_ context.Context, path string, workState int, due int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	work, ok := m.work[path]
	if !ok || work.State != workState {
		return errors.New("work unavailable")
	}
	work.DueNS = due
	m.work[path] = work
	return nil
}

type memoryDAV struct {
	mu       sync.Mutex
	nodes    map[string]dav.Entry
	failures map[string]error
	listings map[string]int
	version  int
}

func newMemoryDAV() *memoryDAV {
	return &memoryDAV{nodes: map[string]dav.Entry{"": {Path: "", IsDir: true, HTTPETag: `"root-0"`, Size: 0}}, failures: map[string]error{}, listings: map[string]int{}}
}

func (m *memoryDAV) putDir(path string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureDirLocked(path)
	m.bumpLocked(path)
}

func (m *memoryDAV) putFile(path, body string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	parent := parentPath(path)
	m.ensureDirLocked(parent)
	m.version++
	m.nodes[path] = dav.Entry{Path: path, HTTPETag: fmt.Sprintf(`"v%d"`, m.version), Size: int64(len(body))}
	m.bumpLocked(parent)
}

func (m *memoryDAV) removeFile(path string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.nodes, path)
	m.bumpLocked(parentPath(path))
}

func (m *memoryDAV) ensureDirLocked(path string) {
	if _, exists := m.nodes[path]; exists || path == "" {
		return
	}
	parent := parentPath(path)
	m.ensureDirLocked(parent)
	m.version++
	m.nodes[path] = dav.Entry{Path: path, IsDir: true, HTTPETag: fmt.Sprintf(`"v%d"`, m.version), Size: 0}
	if parent != "" {
		m.bumpLocked(parent)
	}
}

func (m *memoryDAV) bumpLocked(path string) {
	for {
		entry := m.nodes[path]
		m.version++
		entry.HTTPETag = fmt.Sprintf(`"v%d"`, m.version)
		m.nodes[path] = entry
		if path == "" {
			return
		}
		path = parentPath(path)
	}
}

func (m *memoryDAV) setListFailure(path string, err error) {
	m.mu.Lock()
	if err == nil {
		delete(m.failures, path)
	} else {
		m.failures[path] = err
	}
	m.mu.Unlock()
}

type memoryDeleter struct {
	repository *memoryRepository
	deleted    []string
}

func (d *memoryDeleter) DeleteOwned(_ context.Context, path string) error {
	d.repository.mu.Lock()
	defer d.repository.mu.Unlock()
	candidate, found := d.repository.candidates[path]
	entry, owned := d.repository.entries[path]
	if !found || candidate.Observations < 2 || !owned || !entry.Owned {
		return errors.New("deletion lacks durable ownership or repeated absence")
	}
	if entry.Kind == state.EntryDirectory {
		for child := range d.repository.entries {
			if strings.HasPrefix(child, path+"/") {
				return errors.New("directory still has a descendant")
			}
		}
	}
	delete(d.repository.entries, path)
	delete(d.repository.candidates, path)
	d.deleted = append(d.deleted, path)
	return nil
}

func (m *memoryDAV) listCount(path string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listings[path]
}

func (m *memoryDAV) ListTo(ctx context.Context, path string, depth int, visit func(dav.Entry) error) error {
	m.mu.Lock()
	m.listings[path]++
	if err := m.failures[path]; err != nil {
		m.mu.Unlock()
		return err
	}
	self, ok := m.nodes[path]
	if !ok {
		m.mu.Unlock()
		return errors.New("remote path missing")
	}
	entries := []dav.Entry{self}
	if depth == 1 {
		for childPath, entry := range m.nodes {
			if childPath != path && parentPath(childPath) == path {
				entries = append(entries, entry)
			}
		}
	}
	m.mu.Unlock()
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := visit(entry); err != nil {
			return err
		}
	}
	return nil
}

func parentPath(path string) string {
	if slash := strings.LastIndexByte(path, '/'); slash >= 0 {
		return path[:slash]
	}
	return ""
}
