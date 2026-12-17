package main

import (
	"context"
	"sort"
	"testing"
	"time"

	"ncsync/internal/audit"
	"ncsync/internal/dav"
	"ncsync/internal/resource"
	"ncsync/internal/state"
)

func TestAuditBatchBudget(t *testing.T) {
	tests := []struct {
		workers int64
		want    int
	}{
		{workers: -1, want: 1},
		{workers: 0, want: 1},
		{workers: 1, want: 2},
		{workers: 2, want: 4},
		{workers: 4, want: 8},
		{workers: 7, want: 14},
		{workers: 8, want: 16},
		{workers: 100, want: 16},
	}
	for _, test := range tests {
		if got := auditBatchBudget(test.workers); got != test.want {
			t.Errorf("auditBatchBudget(%d) = %d, want %d", test.workers, got, test.want)
		}
		if got := auditBatchBudget(test.workers); got < 1 || got > 16 {
			t.Errorf("auditBatchBudget(%d) = %d, outside [1,16]", test.workers, got)
		}
	}
}

func TestAuditLoopBudget(t *testing.T) {
	t.Run("successive single entries share one tick", func(t *testing.T) {
		instance, repository := newAuditLoopTestEngine(t, []string{"a", "b", "c"}, 8, nil)
		runAuditLoopTestTick(instance)
		if got := repository.advanced; !equalAuditPaths(got, []string{"a", "b", "c"}) {
			t.Fatalf("examined entries = %v, want [a b c]", got)
		}
		if repository.progressCalls != 4 || repository.completed != 1 {
			t.Fatalf("batches=%d completed cycles=%d, want 4 batches and one completion",
				repository.progressCalls, repository.completed)
		}
	})

	t.Run("budget exhaustion bounds one tick", func(t *testing.T) {
		instance, repository := newAuditLoopTestEngine(t, []string{"a", "b", "c", "d"}, 2, nil)
		runAuditLoopTestTick(instance)
		if got := repository.advanced; !equalAuditPaths(got, []string{"a", "b"}) {
			t.Fatalf("examined entries = %v, want only [a b]", got)
		}
		if repository.progressCalls != 2 || repository.completed != 0 {
			t.Fatalf("batches=%d completed cycles=%d, want two bounded batches",
				repository.progressCalls, repository.completed)
		}
	})

	t.Run("pause denies admission between entries", func(t *testing.T) {
		var gate *auditGate
		instance, repository := newAuditLoopTestEngine(t, []string{"a", "b", "c"}, 8,
			func() { gate.Pause() })
		gate = instance.auditGate
		runAuditLoopTestTick(instance)
		if got := repository.advanced; !equalAuditPaths(got, []string{"a"}) {
			t.Fatalf("examined entries after pause = %v, want [a]", got)
		}
		if repository.progressCalls != 1 {
			t.Fatalf("batches after pause = %d, want 1", repository.progressCalls)
		}
	})

	t.Run("zero result stops the current tick", func(t *testing.T) {
		instance, repository := newAuditLoopTestEngine(t, nil, 8, nil)
		runAuditLoopTestTick(instance)
		if repository.progressCalls != 1 || repository.completed != 1 {
			t.Fatalf("batches=%d completed cycles=%d, want one empty completion batch",
				repository.progressCalls, repository.completed)
		}
	})

	t.Run("cycle completion stops the current tick", func(t *testing.T) {
		instance, repository := newAuditLoopTestEngine(t, []string{"a"}, 8, nil)
		runAuditLoopTestTick(instance)
		if !equalAuditPaths(repository.advanced, []string{"a"}) ||
			repository.progressCalls != 2 || repository.completed != 1 {
			t.Fatalf("paths=%v batches=%d completed cycles=%d, want [a], 2, 1",
				repository.advanced, repository.progressCalls, repository.completed)
		}
	})

	t.Run("closed tick channel terminates", func(t *testing.T) {
		instance, repository := newAuditLoopTestEngine(t, []string{"a"}, 8, nil)
		ticks := make(chan time.Time)
		close(ticks)
		instance.runAuditLoopWithTicks(context.Background(), state.AuditLocal, func(error) {}, ticks)
		if repository.progressCalls != 0 {
			t.Fatalf("closed tick channel started %d audit batches", repository.progressCalls)
		}
	})
}

func runAuditLoopTestTick(instance *engine) {
	ticks := make(chan time.Time, 1)
	ticks <- time.Now()
	close(ticks)
	instance.auditGate.Resume()
	instance.runAuditLoopWithTicks(context.Background(), state.AuditLocal, func(error) {}, ticks)
}

func newAuditLoopTestEngine(
	t *testing.T,
	paths []string,
	budget int,
	onAdvance func(),
) (*engine, *auditLoopTestRepository) {
	t.Helper()
	entries := make([]state.Entry, 0, len(paths))
	for _, path := range paths {
		entries = append(entries, state.Entry{Path: path, Kind: state.EntryDirectory, Owned: false})
	}
	repository := &auditLoopTestRepository{
		entries: entries, progress: make(map[int]state.AuditProgress), onAdvance: onAdvance,
	}
	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	auditor, err := audit.New(repository, auditLoopTestLocalFiles{}, auditLoopTestRemote{},
		audit.Options{Admission: resource.NewAdmission(plan), BatchSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	return &engine{auditor: auditor, auditGate: newAuditGate(), auditBudget: budget}, repository
}

func equalAuditPaths(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

type auditLoopTestRepository struct {
	noPendingAuditWork
	entries       []state.Entry
	progress      map[int]state.AuditProgress
	progressCalls int
	completed     int
	advanced      []string
	onAdvance     func()
}

func (r *auditLoopTestRepository) EntriesPage(_ context.Context, after *string, limit int) ([]state.Entry, error) {
	entries := append([]state.Entry(nil), r.entries...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	page := make([]state.Entry, 0, limit)
	for _, entry := range entries {
		if after != nil && entry.Path <= *after {
			continue
		}
		page = append(page, entry)
		if len(page) == limit {
			break
		}
	}
	return page, nil
}

func (r *auditLoopTestRepository) GetAuditProgress(_ context.Context, kind int) (state.AuditProgress, error) {
	r.progressCalls++
	return r.progress[kind], nil
}

func (r *auditLoopTestRepository) AdvanceAuditProgress(
	_ context.Context, kind int, path string, seen, missed int64, complete bool, now int64,
) error {
	progress := r.progress[kind]
	if complete {
		progress.Cursor = ""
		progress.CursorValid = false
		progress.CycleStarted = now
		progress.CycleSeen = 0
		progress.CycleMissed = 0
		progress.LastComplete = now
		r.completed++
	} else {
		progress.Cursor = path
		progress.CursorValid = true
		progress.CycleStarted = now
		progress.CycleSeen += seen
		progress.CycleMissed += missed
		r.advanced = append(r.advanced, path)
	}
	r.progress[kind] = progress
	if !complete && r.onAdvance != nil {
		r.onAdvance()
	}
	return nil
}

func (r *auditLoopTestRepository) GetEntry(_ context.Context, path string) (state.Entry, bool, error) {
	entry, found := findAuditEntry(r.entries, path)
	return entry, found, nil
}

func (*auditLoopTestRepository) QueueAuditRepair(context.Context, string, int64) error { return nil }

type auditLoopTestLocalFiles struct{}

func (auditLoopTestLocalFiles) OpenMirrorFile(string) (audit.LocalFile, error) { return nil, nil }

type auditLoopTestRemote struct{ auditFollowUp }

func (auditLoopTestRemote) OpenAudit(context.Context, string) (*dav.AuditResponse, error) {
	return nil, nil
}
