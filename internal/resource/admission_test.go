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
