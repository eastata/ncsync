package staging

import (
	"context"
	"errors"
	"math"
	"os"
	"sync"
	"testing"
	"time"

	"ncsync/internal/resource"
	"ncsync/internal/volume"
)

type capacityStorage struct {
	storage
	capacity   volume.Capacity
	onCapacity func()
	calls      int
}

func (s *capacityStorage) Capacity() (volume.Capacity, error) {
	s.calls++
	if s.onCapacity != nil {
		s.onCapacity()
	}
	return s.capacity, nil
}

func TestCapacityReservationsPreserveRecoveryHeadroom(t *testing.T) {
	store := &capacityStorage{capacity: volume.Capacity{AvailableBytes: 100, AvailableInodes: 10}}
	manager := &Manager{storage: store, policy: Policy{RecoveryBytes: 20, RecoveryInodes: 2}}
	if err := manager.addCapacity(50, 5); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ bytes, inodes int64 }{{31, 0}, {0, 4}} {
		if err := manager.addCapacity(tc.bytes, tc.inodes); !errors.Is(err, ErrCapacity) {
			t.Fatalf("reservation %+v: got %v, want capacity error", tc, err)
		}
	}
	if manager.reservedBytes != 50 || manager.reservedInodes != 5 {
		t.Fatal("rejected reservation changed existing reservations")
	}
	manager.releaseCapacity(50, 5)
	if err := manager.addCapacity(80, 8); err != nil {
		t.Fatalf("reservation did not recover after capacity was released: %v", err)
	}
}

func TestCapacityReservationsCancellation(t *testing.T) {
	plan, err := resource.Derive(resource.Requested{WorkerLimit: 1}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	admission := resource.NewAdmission(plan)

	t.Run("pre-canceled byte-only reservation does not sample capacity", func(t *testing.T) {
		store := &capacityStorage{capacity: volume.Capacity{AvailableBytes: 100, AvailableInodes: 8}}
		manager := &Manager{
			storage: store, admission: admission,
			policy: Policy{RecoveryBytes: 1, RecoveryInodes: 1},
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := manager.reserve(ctx, 10, 0)
		if err != context.Canceled {
			t.Fatalf("reserve error = %v, want context.Canceled identity", err)
		}
		if store.calls != 0 || manager.reservedBytes != 0 || manager.reservedInodes != 0 {
			t.Fatalf("canceled reservation sampled or mutated capacity: calls=%d bytes=%d inodes=%d", store.calls, manager.reservedBytes, manager.reservedInodes)
		}
	})

	for _, tc := range []struct {
		name   string
		inodes int64
	}{
		{name: "byte-only", inodes: 0},
		{name: "with inode permit", inodes: 1},
	} {
		t.Run("canceled during capacity sample: "+tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			store := &capacityStorage{
				capacity:   volume.Capacity{AvailableBytes: 100, AvailableInodes: 8},
				onCapacity: cancel,
			}
			manager := &Manager{
				storage: store, admission: admission,
				policy: Policy{RecoveryBytes: 1, RecoveryInodes: 1},
			}
			_, err := manager.reserve(ctx, 10, tc.inodes)
			if err != context.Canceled {
				t.Fatalf("reserve error = %v, want context.Canceled identity", err)
			}
			if store.calls != 1 || manager.reservedBytes != 0 || manager.reservedInodes != 0 {
				t.Fatalf("canceled reservation mutated capacity: calls=%d bytes=%d inodes=%d", store.calls, manager.reservedBytes, manager.reservedInodes)
			}
			cancel()

			checkCtx, checkCancel := context.WithTimeout(context.Background(), time.Second)
			defer checkCancel()
			release, err := admission.Acquire(checkCtx, resource.StagingInode, 2)
			if err != nil {
				t.Fatalf("canceled reservation leaked inode permits: %v", err)
			}
			release()
		})
	}
}

func TestCapacityReservationsLargeStreams(t *testing.T) {
	const (
		largeStreamBytes = int64(41_690_460_664)
		growths          = 4096
	)
	plan, err := resource.Derive(resource.Requested{WorkerLimit: 1}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Workers != 1 {
		t.Fatalf("workers = %d, want one worker", plan.Workers)
	}
	admission := resource.NewAdmission(plan)

	t.Run("large eligibility, bounded growth bookkeeping and release", func(t *testing.T) {
		const recoveryBytes = int64(1)
		store := &capacityStorage{capacity: volume.Capacity{
			AvailableBytes:  largeStreamBytes + growths + 1 + recoveryBytes,
			AvailableInodes: 8,
		}}
		manager := &Manager{
			storage: store, admission: admission,
			policy: Policy{RecoveryBytes: recoveryBytes, RecoveryInodes: 1},
		}
		reservation, err := manager.reserve(context.Background(), largeStreamBytes, 1)
		if err != nil {
			t.Fatalf("one worker could not reserve %d bytes: %v", largeStreamBytes, err)
		}
		for i := 0; i < growths; i++ {
			if err := reservation.grow(context.Background(), 1); err != nil {
				t.Fatalf("grow %d: %v", i, err)
			}
		}
		wantBytes := largeStreamBytes + growths
		if reservation.remainingBytes != wantBytes || manager.reservedBytes != wantBytes {
			t.Fatalf("after grows reservation=%d manager=%d, want %d", reservation.remainingBytes, manager.reservedBytes, wantBytes)
		}
		var allocationProbeErr error
		allocations := testing.AllocsPerRun(1000, func() {
			if err := reservation.grow(context.Background(), 1); err != nil {
				allocationProbeErr = err
				return
			}
			reservation.consumeBytes(1)
		})
		if allocationProbeErr != nil {
			t.Fatalf("allocation probe growth: %v", allocationProbeErr)
		}
		if allocations != 0 {
			t.Fatalf("successful grow/consume allocated %.2f objects per write", allocations)
		}
		if reservation.remainingBytes != wantBytes || manager.reservedBytes != wantBytes {
			t.Fatal("constant-size bookkeeping probe changed the reservation total")
		}

		extra, err := manager.reserve(context.Background(), 1, 0)
		if err != nil {
			t.Fatalf("reserve remaining aggregate capacity: %v", err)
		}
		if _, err := manager.reserve(context.Background(), 1, 0); !errors.Is(err, ErrCapacity) {
			t.Fatalf("aggregate exhaustion error = %v, want ErrCapacity", err)
		}
		extra.Close()
		reservation.Close()
		if manager.reservedBytes != 0 || manager.reservedInodes != 0 {
			t.Fatalf("close left reservations bytes=%d inodes=%d", manager.reservedBytes, manager.reservedInodes)
		}
		released, err := manager.reserve(context.Background(), wantBytes+1, 1)
		if err != nil {
			t.Fatalf("aggregate capacity was not reusable after close: %v", err)
		}
		released.Close()
	})

	t.Run("checked totals and failed growth", func(t *testing.T) {
		store := &capacityStorage{capacity: volume.Capacity{
			AvailableBytes:  math.MaxInt64,
			AvailableInodes: math.MaxInt64,
		}}
		manager := &Manager{
			storage: store, admission: admission,
			policy:        Policy{RecoveryBytes: 1, RecoveryInodes: 1},
			reservedBytes: math.MaxInt64 - 1, reservedInodes: math.MaxInt64 - 1,
		}
		if err := manager.addCapacity(2, 0); !errors.Is(err, ErrCapacity) {
			t.Fatalf("overflowing byte total error = %v, want ErrCapacity", err)
		}
		if err := manager.addCapacity(0, 2); !errors.Is(err, ErrCapacity) {
			t.Fatalf("overflowing inode total error = %v, want ErrCapacity", err)
		}
		if manager.reservedBytes != math.MaxInt64-1 || manager.reservedInodes != math.MaxInt64-1 {
			t.Fatal("overflowing totals mutated capacity accounting")
		}

		store.capacity = volume.Capacity{AvailableBytes: 10, AvailableInodes: 8}
		manager.reservedBytes, manager.reservedInodes = 0, 0
		reservation, err := manager.reserve(context.Background(), 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := reservation.grow(context.Background(), 10); !errors.Is(err, ErrCapacity) {
			t.Fatalf("failed growth error = %v, want ErrCapacity", err)
		}
		canceled, cancel := context.WithCancel(context.Background())
		cancel()
		if err := reservation.grow(canceled, 1); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled growth error = %v, want context.Canceled", err)
		}
		if reservation.remainingBytes != 1 || manager.reservedBytes != 1 {
			t.Fatal("failed or canceled growth mutated accounting")
		}
		reservation.Close()
	})

	t.Run("grow and close release exactly once", func(t *testing.T) {
		store := &capacityStorage{capacity: volume.Capacity{AvailableBytes: 1 << 20, AvailableInodes: 100}}
		manager := &Manager{
			storage: store, admission: admission,
			policy: Policy{RecoveryBytes: 1, RecoveryInodes: 1},
		}
		for i := 0; i < 100; i++ {
			reservation, err := manager.reserve(context.Background(), 1, 1)
			if err != nil {
				t.Fatalf("reserve iteration %d: %v", i, err)
			}
			start := make(chan struct{})
			growResult := make(chan error, 1)
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				growResult <- reservation.grow(context.Background(), 1)
			}()
			go func() {
				defer wg.Done()
				<-start
				reservation.Close()
			}()
			close(start)
			wg.Wait()
			if err := <-growResult; err != nil && !errors.Is(err, os.ErrClosed) {
				t.Fatalf("grow iteration %d: %v", i, err)
			}
			reservation.Close()
			if manager.reservedBytes != 0 || manager.reservedInodes != 0 {
				t.Fatalf("iteration %d leaked capacity bytes=%d inodes=%d", i, manager.reservedBytes, manager.reservedInodes)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		release, err := admission.Acquire(ctx, resource.StagingInode, 2)
		if err != nil {
			t.Fatalf("inode permits were not released exactly once: %v", err)
		}
		release()
	})
}
