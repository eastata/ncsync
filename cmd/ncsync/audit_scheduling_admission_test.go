package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/resource"
)

type auditSchedulingAcquireResult struct {
	release func()
	err     error
}

func TestAuditSchedulingAdmission(t *testing.T) {
	t.Run("body completion", func(t *testing.T) {
		testAuditSchedulingAdmission(t, false)
	})
	t.Run("parent cancellation", func(t *testing.T) {
		testAuditSchedulingAdmission(t, true)
	})
}

func testAuditSchedulingAdmission(t *testing.T, cancelParent bool) {
	t.Helper()

	plan, err := resource.Derive(
		resource.Requested{HTTPRequestLimit: 1},
		resource.Host{CPUs: 1, DescriptorLimit: 64},
	)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Requests != 1 {
		t.Fatalf("effective request slots = %d, want 1", plan.Requests)
	}
	admission := resource.NewAdmission(plan)

	bodyRelease := make(chan struct{})
	handlerStarted := make(chan struct{})
	handlerCanceled := make(chan struct{})
	handlerDone := make(chan struct{})
	var startedOnce, canceledOnce sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		defer close(handlerDone)
		if request.Method != http.MethodGet {
			http.Error(w, "expected GET", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Length", "1")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		startedOnce.Do(func() { close(handlerStarted) })
		select {
		case <-bodyRelease:
			_, _ = io.WriteString(w, "x")
		case <-request.Context().Done():
			canceledOnce.Do(func() { close(handlerCanceled) })
		}
	}))

	client, err := dav.New(dav.Options{
		BaseURL: server.URL, User: "fixture", Conns: 1, Admission: admission,
	})
	if err != nil {
		server.Close()
		t.Fatalf("create DAV client: %v", err)
	}

	parent, cancel := context.WithCancel(context.Background())
	acquireCtx, cancelAcquire := context.WithTimeout(context.Background(), auditSchedulingDeadline)
	acquired := make(chan auditSchedulingAcquireResult, 1)
	acquireDone := make(chan struct{})
	var response *dav.AuditResponse
	t.Cleanup(func() {
		cancel()
		cancelAcquire()
		if response != nil {
			_ = response.Body.Close()
		}
		select {
		case <-acquireDone:
		case <-time.After(auditSchedulingDeadline):
			t.Error("timed out joining foreground request acquisition")
		}
		select {
		case result := <-acquired:
			if result.release != nil {
				result.release()
			}
		default:
		}
		client.CloseIdleConnections()
		server.Close()
	})

	response, err = client.OpenAudit(parent, "/held-audit")
	if err != nil {
		t.Fatalf("open audit GET: %v", err)
	}
	awaitAuditAdmissionSignal(t, handlerStarted, "remote GET handler start")

	attemptStarted := make(chan struct{})
	go func() {
		defer close(acquireDone)
		close(attemptStarted)
		release, err := admission.AcquireDataRequest(acquireCtx)
		acquired <- auditSchedulingAcquireResult{release: release, err: err}
	}()
	awaitAuditAdmissionSignal(t, attemptStarted, "foreground acquisition start")
	assertAuditAdmissionBlocked(t, acquired, "held audit body")

	if cancelParent {
		cancel()
		awaitAuditAdmissionSignal(t, handlerCanceled, "remote request cancellation")
		assertAuditAdmissionBlocked(t, acquired, "canceled audit before body close")
	} else {
		close(bodyRelease)
		body, readErr := io.ReadAll(response.Body)
		if readErr != nil {
			t.Fatalf("read completed audit body: %v", readErr)
		}
		if string(body) != "x" {
			t.Fatalf("audit body = %q, want %q", body, "x")
		}
		awaitAuditAdmissionSignal(t, handlerDone, "remote GET handler completion")
	}

	if err := response.Body.Close(); err != nil {
		t.Fatalf("close audit response body: %v", err)
	}
	response = nil
	awaitAuditAdmissionPermit(t, acquired)

	// The foreground request's release must leave the one shared permit usable.
	release, err := admission.AcquireDataRequest(acquireCtx)
	if err != nil {
		t.Fatalf("acquire request slot after audit completion: %v", err)
	}
	release()
}

func assertAuditAdmissionBlocked(t *testing.T, acquired <-chan auditSchedulingAcquireResult, phase string) {
	t.Helper()
	timer := time.NewTimer(50 * time.Millisecond)
	defer timer.Stop()
	select {
	case result := <-acquired:
		if result.release != nil {
			result.release()
		}
		t.Fatalf("foreground request acquired the only slot during %s (err=%v)", phase, result.err)
	case <-timer.C:
	}
}

func awaitAuditAdmissionPermit(t *testing.T, acquired <-chan auditSchedulingAcquireResult) {
	t.Helper()
	timer := time.NewTimer(auditSchedulingDeadline)
	defer timer.Stop()
	select {
	case result := <-acquired:
		if result.err != nil {
			t.Fatalf("acquire foreground request slot after audit completion: %v", result.err)
		}
		if result.release == nil {
			t.Fatal("foreground request acquired slot without a release function")
		}
		result.release()
	case <-timer.C:
		t.Fatal("timed out waiting for foreground request slot after audit completion")
	}
}

func awaitAuditAdmissionSignal(t *testing.T, signal <-chan struct{}, description string) {
	t.Helper()
	timer := time.NewTimer(auditSchedulingDeadline)
	defer timer.Stop()
	select {
	case <-signal:
	case <-timer.C:
		t.Fatalf("timed out waiting for %s", description)
	}
}
