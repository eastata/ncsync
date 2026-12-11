package main

import (
	"testing"
	"time"

	"ncsync/internal/state"
)

func TestAuditSchedulingLocal(t *testing.T) {
	fixture := newAuditSchedulingFixture(t)
	fixture.start()
	fixture.engine.auditGate.Resume()
	fixture.tick(t)

	awaitAuditSchedulingSignal(t, fixture.local.opened, "/a-first", "first file open")
	awaitAuditSchedulingSignal(t, fixture.local.entered, "/a-first", "first file read")

	for transition := 0; transition < 3; transition++ {
		fixture.engine.auditGate.Pause()
		fixture.engine.auditGate.Resume()
		select {
		case path := <-fixture.local.closed:
			t.Fatalf("local read closed during pause/resume transition %d: %s", transition+1, path)
		default:
		}
	}
	if got := fixture.local.openSnapshot(); len(got) != 1 || got[0] != "/a-first" {
		t.Fatalf("opens across three pause/resume transitions = %v, want only [/a-first]", got)
	}

	fixture.engine.auditGate.Pause()
	fixture.local.release("/a-first")
	awaitAuditSchedulingAdvance(t, fixture.repository.advanced, "/a-first")
	awaitAuditSchedulingSignal(t, fixture.local.closed, "/a-first", "first file close")

	snapshot := fixture.repository.snapshot()
	if len(snapshot.advances) != 1 || snapshot.advances[0].kind != state.AuditLocal ||
		snapshot.advances[0].path != "/a-first" || snapshot.advances[0].seen != 1 ||
		snapshot.advances[0].missed != 0 || snapshot.advances[0].complete {
		t.Fatalf("cursor advances = %+v, want exactly one successful advance for /a-first", snapshot.advances)
	}
	if !snapshot.progress.CursorValid || snapshot.progress.Cursor != "/a-first" {
		t.Fatalf("local progress = %+v, want cursor /a-first", snapshot.progress)
	}
	if len(snapshot.repairs) != 0 {
		t.Fatalf("repairs = %v, want none for matching local content", snapshot.repairs)
	}
	if got := fixture.local.openSnapshot(); len(got) != 1 || got[0] != "/a-first" {
		t.Fatalf("opens before resuming for a later tick = %v, want only [/a-first]", got)
	}
	select {
	case path := <-fixture.local.opened:
		t.Fatalf("opened next file while gate paused: %s", path)
	default:
	}

	fixture.engine.auditGate.Resume()
	fixture.tick(t)
	awaitAuditSchedulingSignal(t, fixture.local.opened, "/b-second", "second file open after later tick")
	awaitAuditSchedulingSignal(t, fixture.local.entered, "/b-second", "second file read")

	fixture.close()
	final := fixture.repository.snapshot()
	if len(final.advances) != 1 {
		t.Fatalf("cursor advances after canceling second read = %+v, want only the first completed item", final.advances)
	}
	if final.progress.Cursor != "/a-first" || !final.progress.CursorValid {
		t.Fatalf("progress after canceling second read = %+v, want cursor /a-first", final.progress)
	}
}

func awaitAuditSchedulingSignal(t *testing.T, signals <-chan string, want, what string) {
	t.Helper()
	timer := time.NewTimer(auditSchedulingDeadline)
	defer timer.Stop()
	select {
	case got := <-signals:
		if got != want {
			t.Fatalf("%s path = %q, want %q", what, got, want)
		}
	case <-timer.C:
		t.Fatalf("timed out waiting for %s", what)
	}
}

func awaitAuditSchedulingAdvance(
	t *testing.T, advances <-chan auditSchedulingAdvance, wantPath string,
) {
	t.Helper()
	timer := time.NewTimer(auditSchedulingDeadline)
	defer timer.Stop()
	select {
	case advance := <-advances:
		if advance.path != wantPath {
			t.Fatalf("advanced path = %q, want %q", advance.path, wantPath)
		}
	case <-timer.C:
		t.Fatalf("timed out waiting for cursor advancement of %s", wantPath)
	}
}
