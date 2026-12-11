package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"ncsync/internal/audit"
	"ncsync/internal/resource"
	"ncsync/internal/state"
)

func TestAuditSchedulingFailure(t *testing.T) {
	t.Run("parent cancellation closes active remote body without advancing", func(t *testing.T) {
		fixture := newAuditSchedulingFixture(t)
		remote := newAuditSchedulingControlledRemote(map[string][]byte{
			"/a-first":  []byte("first matching local audit body"),
			"/b-second": []byte("second matching local audit body"),
		})
		startAuditSchedulingRemoteLoop(t, fixture, fixture.repository, remote, func(error) {})
		defer func() {
			remote.releaseAll()
			fixture.close()
		}()

		fixture.engine.auditGate.Resume()
		fixture.tick(t)
		body := remote.awaitOpen(t, "/a-first")
		awaitAuditSchedulingSignal(t, body.entered, "/a-first", "active first remote body read")

		fixture.cancel()
		if !errors.Is(body.contextErr(), context.Canceled) {
			t.Fatalf("active remote audit context error = %v, want context.Canceled", body.contextErr())
		}
		// The controlled body models an in-flight read and needs an explicit
		// release before the auditor can observe cancellation and close it.
		body.releaseRead()
		awaitAuditSchedulingSignal(t, body.closed, "/a-first", "canceled remote body close")
		awaitAuditSchedulingLoopDone(t, fixture.done)

		snapshot := auditSchedulingRemoteSnapshot(fixture.repository)
		if len(snapshot.advances) != 0 || snapshot.progress.CursorValid {
			t.Fatalf("remote progress after parent cancellation = %+v, advances %+v; want no item advance",
				snapshot.progress, snapshot.advances)
		}
	})

	t.Run("classified repository error reaches callback once and terminates", func(t *testing.T) {
		fixture := newAuditSchedulingFixture(t)
		remote := newAuditSchedulingControlledRemote(map[string][]byte{
			"/a-first":  []byte("first matching local audit body"),
			"/b-second": []byte("second matching local audit body"),
		})
		injected := storageRecoveryError(errors.New("audit progress storage failed"))
		repository := auditSchedulingFailureRepository{
			auditSchedulingRepository: fixture.repository,
			progressErr:               injected,
		}
		callbacks := make(chan error, 2)
		startAuditSchedulingRemoteLoop(t, fixture, repository, remote, func(err error) {
			callbacks <- err
		})
		defer func() {
			remote.releaseAll()
			fixture.close()
		}()

		fixture.engine.auditGate.Resume()
		fixture.tick(t)
		awaitAuditSchedulingLoopDone(t, fixture.done)

		select {
		case got := <-callbacks:
			if got != injected {
				t.Fatalf("storage failure callback error = %v, want exact injected error %v", got, injected)
			}
		case <-time.After(auditSchedulingDeadline):
			t.Fatal("timed out waiting for classified storage failure callback")
		}
		select {
		case got := <-callbacks:
			t.Fatalf("storage failure callback invoked more than once: %v", got)
		default:
		}
		if got := remote.openSnapshot(); len(got) != 0 {
			t.Fatalf("remote bodies opened before repository failure = %v, want none", got)
		}
	})
}

func startAuditSchedulingRemoteLoop(
	t *testing.T,
	fixture *auditSchedulingFixture,
	repository audit.Repository,
	remote audit.Remote,
	storageFailure func(error),
) {
	t.Helper()

	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	fixture.engine.auditor, err = audit.New(repository, fixture.local, remote,
		audit.Options{Admission: resource.NewAdmission(plan), BatchSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	fixture.started = true
	go func() {
		defer close(fixture.done)
		fixture.engine.runAuditLoopWithTicks(fixture.ctx, state.AuditRemote, storageFailure, fixture.ticks)
	}()
}

func awaitAuditSchedulingLoopDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	timer := time.NewTimer(auditSchedulingDeadline)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		t.Fatal("timed out joining remote audit loop")
	}
}

type auditSchedulingFailureRepository struct {
	*auditSchedulingRepository
	progressErr error
}

func (r auditSchedulingFailureRepository) GetAuditProgress(context.Context, int) (state.AuditProgress, error) {
	return state.AuditProgress{}, r.progressErr
}
