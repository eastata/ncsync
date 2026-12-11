package resource

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

func TestDeriveClampsLimitsToHostAndReservesControlCapacity(t *testing.T) {
	plan, err := Derive(Requested{
		MemoryBudgetBytes:     1 << 30,
		WorkerLimit:           100,
		HTTPRequestLimit:      20,
		TCPConnectionLimit:    10,
		NetworkBytesPerSecond: 1 << 20,
		AuditBytesPerSecond:   1 << 16,
	}, Host{CPUs: 8, HardMemoryBytes: 512 << 20, DescriptorLimit: 40})
	if err != nil {
		t.Fatal(err)
	}
	if plan.MemoryBudgetBytes != 512<<20 || plan.Workers < 1 || plan.Workers > 100 {
		t.Fatalf("unexpected effective memory/worker budget: %+v", plan)
	}
	if plan.Descriptors != 8 || plan.Sockets > plan.Descriptors || plan.Requests > plan.Sockets-1 {
		t.Fatalf("limits exceed descriptor/socket ceilings: %+v", plan)
	}
	if !plan.PushEnabled || plan.DataRequests != plan.Requests-1 {
		t.Fatalf("control and push capacity were not reserved: %+v", plan)
	}
	if plan.NetworkBytesPerSecond != 1<<20 || plan.AuditBytesPerSecond != 1<<16 {
		t.Fatalf("configured rates not preserved: %+v", plan)
	}
}

func TestDeriveWorkerLimits(t *testing.T) {
	tests := []struct {
		name      string
		requested Requested
		host      Host
		workers   int64
	}{
		{name: "small allocation", host: Host{CPUs: 1}, workers: 3},
		{name: "below maximum", host: Host{CPUs: 10}, workers: 30},
		{name: "at maximum", host: Host{CPUs: 10.5}, workers: 32},
		{name: "default budget and eleven CPUs", host: Host{CPUs: 11}, workers: 32},
		{name: "large allocation", requested: Requested{MemoryBudgetBytes: 4 << 30}, host: Host{CPUs: 100}, workers: 32},
		{name: "high explicit ceiling", requested: Requested{WorkerLimit: 100}, host: Host{CPUs: 100}, workers: 32},
		{name: "lower explicit ceiling", requested: Requested{WorkerLimit: 7}, host: Host{CPUs: 100}, workers: 7},
		{name: "memory constrained", requested: Requested{MemoryBudgetBytes: 256 << 20}, host: Host{CPUs: 100}, workers: 10},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := Derive(tc.requested, tc.host)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Workers != tc.workers {
				t.Fatalf("workers = %d, want %d", plan.Workers, tc.workers)
			}
			if plan.Requests > plan.Workers || plan.StagingInodes != 2*plan.Workers {
				t.Fatalf("worker-dependent limits do not match worker count: %+v", plan)
			}
		})
	}
}

func TestDeriveRejectsInvalidOrImpossibleLimits(t *testing.T) {
	tests := []struct {
		name      string
		requested Requested
		host      Host
	}{
		{name: "negative workers", requested: Requested{WorkerLimit: -1}},
		{name: "non-finite CPU", requested: Requested{CPULimit: math.Inf(1)}},
		{name: "memory below minimum", host: Host{HardMemoryBytes: 128 << 20}},
		{name: "go limit above derived cap", requested: Requested{GoMemoryLimitBytes: 900 << 20}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Derive(tc.requested, tc.host); err == nil {
				t.Fatal("Derive succeeded for invalid limits")
			}
		})
	}
}

func TestAdmissionSerializesSingleRequestAndHonorsCancellation(t *testing.T) {
	plan, err := Derive(Requested{HTTPRequestLimit: 1}, Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	admission := NewAdmission(plan)
	releaseControl, err := admission.AcquireRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := admission.AcquireDataRequest(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled acquisition error = %v", err)
	}

	releaseControl()
	releaseControl() // release is deliberately idempotent
	releaseData, err := admission.AcquireDataRequest(context.Background())
	if err != nil {
		t.Fatalf("data request did not acquire released single slot: %v", err)
	}
	releaseData()
}

func TestAdmissionControlDataContention(t *testing.T) {
	singlePlan, err := Derive(Requested{HTTPRequestLimit: 1}, Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	if singlePlan.Requests != 1 {
		t.Fatalf("single-request plan Requests = %d, want 1", singlePlan.Requests)
	}
	single := NewAdmission(singlePlan)
	releaseControl, err := single.AcquireRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := single.AcquireDataRequest(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("data request did not contend with the single control slot: %v", err)
	}
	releaseControl()
	releaseData, err := single.AcquireDataRequest(context.Background())
	if err != nil {
		t.Fatalf("data request did not reuse released shared slot: %v", err)
	}
	releaseData()

	multiplePlan, err := Derive(Requested{HTTPRequestLimit: 2}, Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	if multiplePlan.Requests != 2 || multiplePlan.DataRequests != 1 {
		t.Fatalf("multi-request plan does not reserve one control slot: %+v", multiplePlan)
	}
	multiple := NewAdmission(multiplePlan)
	releaseData, err = multiple.AcquireDataRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer releaseData()
	releaseControl, err = multiple.AcquireRequest(context.Background())
	if err != nil {
		t.Fatalf("control request contended with occupied data capacity: %v", err)
	}
	releaseControl()
}

func TestAdmissionRejectsInvalidReservations(t *testing.T) {
	plan, err := Derive(Requested{}, Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	admission := NewAdmission(plan)
	for _, tc := range []struct {
		class Class
		n     int64
	}{
		{class: Class(255), n: 1},
		{class: Worker, n: 0},
		{class: Worker, n: plan.Workers + 1},
	} {
		if _, err := admission.Acquire(context.Background(), tc.class, tc.n); err == nil {
			t.Fatalf("Acquire(%d, %d) succeeded", tc.class, tc.n)
		}
	}
}

func TestWaitNetworkReturnsOnCancellation(t *testing.T) {
	plan, err := Derive(Requested{NetworkBytesPerSecond: 1}, Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	admission := NewAdmission(plan)
	if err := admission.WaitNetwork(context.Background(), 1); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := admission.WaitNetwork(ctx, maxRateBurst); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled network wait error = %v", err)
	}
}

func TestNetworkAndAuditShareAggregateBudget(t *testing.T) {
	plan, err := Derive(Requested{NetworkBytesPerSecond: 1, AuditBytesPerSecond: 1}, Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	admission := NewAdmission(plan)
	if admission.AuditReadChunkLimit() > maxAuditRateChunk || admission.ReadChunkLimit() > maxRateBurst {
		t.Fatal("network read-ahead exceeds configured burst bounds")
	}
	if err := admission.WaitNetwork(context.Background(), maxRateBurst); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := admission.WaitAuditNetwork(ctx, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("audit bypassed exhausted aggregate budget: %v", err)
	}
}

func TestAuditSubLimitDoesNotRestrictNormalTraffic(t *testing.T) {
	plan, err := Derive(Requested{AuditBytesPerSecond: 1}, Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	admission := NewAdmission(plan)
	if err := admission.WaitAuditNetwork(context.Background(), maxRateBurst); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := admission.WaitAuditNetwork(ctx, 1); err == nil {
		t.Fatalf("audit exceeded its sub-limit: %v", err)
	}
	if err := admission.WaitNetwork(context.Background(), maxRateBurst); err != nil {
		t.Fatalf("audit sub-limit restricted normal traffic: %v", err)
	}
}
