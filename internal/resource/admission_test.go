package resource

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDeriveUsesAllocationAndProfiles(t *testing.T) {
	minimum, err := Derive(Requested{MemoryBudgetBytes: 256 << 20}, Host{CPUs: 1, DescriptorLimit: 128})
	if err != nil {
		t.Fatal(err)
	}
	if minimum.MemoryBudgetBytes != 256<<20 || minimum.Workers != 3 || minimum.Requests != 3 || minimum.DataRequests != 2 || minimum.Sockets != 4 || !minimum.PushEnabled {
		t.Fatalf("minimum allocation plan = %#v", minimum)
	}
	if minimum.GoMemoryLimitBytes != 80<<20 || minimum.CacheTargetBytes != 4<<20 {
		t.Fatalf("minimum memory profile = %#v", minimum)
	}

	large, err := Derive(Requested{MemoryBudgetBytes: 2 << 30}, Host{CPUs: 8, DescriptorLimit: 1024})
	if err != nil {
		t.Fatal(err)
	}
	if large.Workers <= minimum.Workers || large.MemoryBudgetBytes != 2<<30 {
		t.Fatalf("larger allocation did not scale bounded work: minimum=%#v large=%#v", minimum, large)
	}
}

func TestDeriveClampsExplicitCeilingsAndDisablesPushAtOneSocket(t *testing.T) {
	plan, err := Derive(Requested{
		MemoryBudgetBytes: 1 << 30, CPULimit: 0.5, WorkerLimit: 2,
		HTTPRequestLimit: 4, TCPConnectionLimit: 1, NetworkBytesPerSecond: 4096,
	}, Host{CPUs: 8, HardMemoryBytes: 512 << 20, DescriptorLimit: 40})
	if err != nil {
		t.Fatal(err)
	}
	if plan.MemoryBudgetBytes != 512<<20 || plan.CPUs != 0.5 || plan.Workers != 2 || plan.Requests != 1 || plan.Sockets != 1 || plan.PushEnabled || plan.NetworkBytesPerSecond != 4096 {
		t.Fatalf("clamped plan = %#v", plan)
	}
	if _, err := Derive(Requested{MemoryBudgetBytes: 1 << 30}, Host{CPUs: 2, HardMemoryBytes: 255 << 20}); err == nil {
		t.Fatal("accepted hard memory allocation below minimum profile")
	}
	if _, err := Derive(Requested{MemoryBudgetBytes: 1 << 30, WorkerLimit: -1}, Host{CPUs: 1}); err == nil {
		t.Fatal("accepted negative worker ceiling")
	}
	if _, err := Derive(Requested{MemoryBudgetBytes: 1 << 30, GoMemoryLimitBytes: 96 << 20}, Host{CPUs: 1, HardMemoryBytes: 256 << 20}); err == nil {
		t.Fatal("accepted Go soft limit above the host-clamped profile")
	}
}

func TestAdmissionCancellationReleaseAndOneSocketPushDisable(t *testing.T) {
	plan, err := Derive(Requested{MemoryBudgetBytes: 256 << 20, TCPConnectionLimit: 1}, Host{CPUs: 1, DescriptorLimit: 128})
	if err != nil {
		t.Fatal(err)
	}
	if plan.PushEnabled || plan.Requests != 1 {
		t.Fatalf("one socket plan = %#v", plan)
	}
	a := NewAdmission(plan)
	first, err := a.AcquireDataRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := a.AcquireRequest(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("control request while only slot held = %v", err)
	}
	first()
	second, err := a.AcquireRequest(context.Background())
	if err != nil {
		t.Fatalf("request slot not released: %v", err)
	}
	second()
}

func TestAdmissionControlRequestSlotIsReserved(t *testing.T) {
	plan, err := Derive(Requested{MemoryBudgetBytes: 1 << 30}, Host{CPUs: 4, DescriptorLimit: 256})
	if err != nil {
		t.Fatal(err)
	}
	a := NewAdmission(plan)
	var releases []func()
	for range plan.DataRequests {
		release, acquireErr := a.AcquireDataRequest(context.Background())
		if acquireErr != nil {
			t.Fatal(acquireErr)
		}
		releases = append(releases, release)
	}
	control, err := a.AcquireRequest(context.Background())
	if err != nil {
		t.Fatalf("data requests consumed reserved control slot: %v", err)
	}
	control()
	for _, release := range releases {
		release()
	}
}

func TestTrackedDialRetainsAndReleasesSocketAndDescriptor(t *testing.T) {
	plan, err := Derive(Requested{MemoryBudgetBytes: 256 << 20, TCPConnectionLimit: 1}, Host{CPUs: 1, DescriptorLimit: 128})
	if err != nil {
		t.Fatal(err)
	}
	a := NewAdmission(plan)
	left, right := net.Pipe()
	defer func() { _ = right.Close() }()
	dial := a.TrackDialContext(func(context.Context, string, string) (net.Conn, error) { return left, nil })
	conn, err := dial(context.Background(), "tcp", "example.test:443")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := a.Acquire(ctx, Socket, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("socket permit released before connection close: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	release, err := a.Acquire(context.Background(), Socket, 1)
	if err != nil {
		t.Fatalf("socket permit was not released: %v", err)
	}
	release()
}

func TestTrackedDialReleasesReservationsOnDialFailure(t *testing.T) {
	plan, err := Derive(Requested{MemoryBudgetBytes: 256 << 20, TCPConnectionLimit: 1}, Host{CPUs: 1, DescriptorLimit: 128})
	if err != nil {
		t.Fatal(err)
	}
	a := NewAdmission(plan)
	dial := a.TrackDialContext(func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("dial failed")
	})
	if _, err := dial(context.Background(), "tcp", "example.test:443"); err == nil {
		t.Fatal("failed dial unexpectedly succeeded")
	}
	socket, err := a.Acquire(context.Background(), Socket, 1)
	if err != nil {
		t.Fatalf("socket permit leaked after failed dial: %v", err)
	}
	descriptor, err := a.Acquire(context.Background(), Descriptor, 1)
	if err != nil {
		t.Fatalf("descriptor permit leaked after failed dial: %v", err)
	}
	descriptor()
	socket()
}

func TestConcurrentDialRaceCandidatesShareSocketAdmission(t *testing.T) {
	plan, err := Derive(Requested{MemoryBudgetBytes: 256 << 20, TCPConnectionLimit: 1}, Host{CPUs: 1, DescriptorLimit: 128})
	if err != nil {
		t.Fatal(err)
	}
	a := NewAdmission(plan)
	entered := make(chan struct{}, 2)
	allowDial := make(chan struct{})
	var allowOnce sync.Once
	allow := func() { allowOnce.Do(func() { close(allowDial) }) }
	defer allow()
	var active, maximum atomic.Int32
	dial := a.TrackDialContext(func(context.Context, string, string) (net.Conn, error) {
		current := active.Add(1)
		for old := maximum.Load(); current > old && !maximum.CompareAndSwap(old, current); old = maximum.Load() {
		}
		entered <- struct{}{}
		<-allowDial
		active.Add(-1)
		client, peer := net.Pipe()
		_ = peer.Close()
		return client, nil
	})
	type result struct {
		conn net.Conn
		err  error
	}
	results := make(chan result, 2)
	go func() {
		conn, dialErr := dial(context.Background(), "tcp", "first:443")
		results <- result{conn: conn, err: dialErr}
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first connection attempt did not enter dialer")
	}
	go func() {
		conn, dialErr := dial(context.Background(), "tcp", "second:443")
		results <- result{conn: conn, err: dialErr}
	}()
	select {
	case <-entered:
		t.Fatal("second raced dial bypassed socket admission")
	case <-time.After(20 * time.Millisecond):
	}
	allow()
	first := <-results
	if first.err != nil {
		t.Fatal(first.err)
	}
	select {
	case <-entered:
		t.Fatal("second dial started while the first socket remained open")
	case <-time.After(20 * time.Millisecond):
	}
	if err := first.conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("second dial did not proceed after the first socket closed")
	}
	second := <-results
	if second.err != nil {
		t.Fatal(second.err)
	}
	if err := second.conn.Close(); err != nil {
		t.Fatal(err)
	}
	if maximum.Load() != 1 {
		t.Fatalf("simultaneous dialers=%d, want 1", maximum.Load())
	}
}

func TestReservationsAreBoundedAndReleaseOnceUnderConcurrency(t *testing.T) {
	plan, err := Derive(Requested{MemoryBudgetBytes: 256 << 20}, Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	a := NewAdmission(plan)
	if _, err := a.Acquire(context.Background(), Memory, plan.MemoryReservations+1); err == nil {
		t.Fatal("accepted reservation larger than the configured memory ceiling")
	}
	release, err := a.Acquire(context.Background(), Memory, plan.MemoryReservations)
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			release()
		}()
	}
	group.Wait()
	available, err := a.Acquire(context.Background(), Memory, plan.MemoryReservations)
	if err != nil {
		t.Fatalf("concurrent release lost or duplicated permits: %v", err)
	}
	available()
}

func TestNetworkLimiterWaitIsCancelableAndMeasured(t *testing.T) {
	plan, err := Derive(Requested{MemoryBudgetBytes: 256 << 20, NetworkBytesPerSecond: 1}, Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	a := NewAdmission(plan)
	if err := a.WaitNetwork(context.Background(), maxRateBurst); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.WaitNetwork(ctx, 1) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled rate wait error = %v", err)
	}
	if a.Throttled() < 10*time.Millisecond {
		t.Fatalf("throttled duration = %s", a.Throttled())
	}
}

func TestAuditRateIsOptionalSubLimitWithinAggregate(t *testing.T) {
	aggregatePlan, err := Derive(Requested{
		MemoryBudgetBytes: 256 << 20, NetworkBytesPerSecond: 100,
		AuditBytesPerSecond: 1 << 20,
	}, Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	aggregate := NewAdmission(aggregatePlan)
	if err := aggregate.WaitNetwork(context.Background(), maxRateBurst); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := aggregate.WaitAuditNetwork(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed < 5*time.Millisecond {
		t.Fatalf("audit traffic bypassed aggregate cap: wait=%s", elapsed)
	}

	auditPlan, err := Derive(Requested{
		MemoryBudgetBytes: 256 << 20, NetworkBytesPerSecond: 1 << 20,
		AuditBytesPerSecond: 100,
	}, Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	audit := NewAdmission(auditPlan)
	if err := audit.WaitAuditNetwork(context.Background(), maxRateBurst); err != nil {
		t.Fatal(err)
	}
	started = time.Now()
	if err := audit.WaitAuditNetwork(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed < 5*time.Millisecond {
		t.Fatalf("audit-specific cap was not applied: wait=%s", elapsed)
	}
}
