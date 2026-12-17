package state

import (
	"context"
	"database/sql"
	"testing"
)

func newAuditProgressRepository(t *testing.T) *Repository {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for _, statement := range []string{
		`CREATE TABLE audit_progress (kind INTEGER PRIMARY KEY CHECK(kind IN (1,2)), cursor TEXT NOT NULL, cursor_valid INTEGER NOT NULL CHECK(cursor_valid IN (0,1)), cycle_started_ns INTEGER NOT NULL, cycle_seen INTEGER NOT NULL CHECK(cycle_seen>=0), cycle_missed INTEGER NOT NULL CHECK(cycle_missed>=0), last_complete_ns INTEGER NOT NULL, last_missed INTEGER NOT NULL CHECK(last_missed>=0))`,
		`INSERT INTO audit_progress VALUES(1,'',0,0,0,0,0,0),(2,'',0,0,0,0,0,0)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			t.Fatalf("create audit progress fixture: %v", err)
		}
	}
	t.Cleanup(func() { _ = db.Close() })
	return &Repository{db: db, storage: &indexVFS{}}
}

func TestResolveAuditMissesCompletesThePassAsOfWhenItFinished(t *testing.T) {
	ctx := context.Background()
	repo := newAuditProgressRepository(t)
	const finished = 1_000
	advance := func(cursor string, seen, missed int64, done bool, now int64) {
		t.Helper()
		if err := repo.AdvanceAuditProgress(ctx, AuditRemote, cursor, seen, missed, done, now); err != nil {
			t.Fatal(err)
		}
	}
	progress := func() AuditProgress {
		t.Helper()
		value, err := repo.GetAuditProgress(ctx, AuditRemote)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	advance("a", 1, 0, false, 500)
	if err := repo.ResolveAuditMisses(ctx, AuditRemote, 500, 0); err == nil {
		t.Fatal("resolved misses in the middle of a pass")
	}
	advance("b", 2, 2, false, 600)
	advance("", 0, 0, true, finished)

	for name, call := range map[string]func() error{
		"another pass":       func() error { return repo.ResolveAuditMisses(ctx, AuditRemote, finished+1, 1) },
		"nothing resolved":   func() error { return repo.ResolveAuditMisses(ctx, AuditRemote, finished, 2) },
		"more than missed":   func() error { return repo.ResolveAuditMisses(ctx, AuditRemote, finished, 3) },
		"negative remaining": func() error { return repo.ResolveAuditMisses(ctx, AuditRemote, finished, -1) },
		"other kind":         func() error { return repo.ResolveAuditMisses(ctx, AuditLocal, finished, 1) },
		"unknown kind":       func() error { return repo.ResolveAuditMisses(ctx, 9, finished, 1) },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got := progress(); got.LastMissed != 2 || got.LastComplete != 0 {
		t.Fatalf("rejected calls changed progress: %+v", got)
	}

	if err := repo.ResolveAuditMisses(ctx, AuditRemote, finished, 1); err != nil {
		t.Fatal(err)
	}
	if got := progress(); got.LastMissed != 1 || got.LastComplete != 0 || got.CycleStarted != finished {
		t.Fatalf("partial resolution: %+v", got)
	}
	if err := repo.ResolveAuditMisses(ctx, AuditRemote, finished, 0); err != nil {
		t.Fatal(err)
	}
	if got := progress(); got.LastMissed != 0 || got.LastComplete != finished {
		t.Fatalf("full resolution must date the pass when it finished: %+v", got)
	}
	if got, err := repo.GetAuditProgress(ctx, AuditLocal); err != nil || got.LastMissed != 0 || got.LastComplete != 0 {
		t.Fatalf("local progress changed: %+v %v", got, err)
	}
}
