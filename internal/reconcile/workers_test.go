package reconcile

import (
	"testing"

	"ncsync/internal/resource"
)

// New only checks these dependencies for presence; no repository or lister
// methods are needed to validate the worker count.
type workerTestRepository struct{ Repository }
type workerTestLister struct{ Lister }

func TestNewAcceptsDerivedWorkerCount(t *testing.T) {
	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 11})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Workers != 32 {
		t.Fatalf("workers = %d, want 32", plan.Workers)
	}
	repository, lister := workerTestRepository{}, workerTestLister{}
	if _, err := New(repository, lister, nil, Options{Workers: int(plan.Workers)}); err != nil {
		t.Fatalf("reconciler rejected derived worker count: %v", err)
	}
	if _, err := New(repository, lister, nil, Options{Workers: 33}); err == nil {
		t.Fatal("reconciler accepted more than 32 workers")
	}
}
