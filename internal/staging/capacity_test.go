package staging

import (
	"errors"
	"testing"

	"ncsync/internal/volume"
)

type capacityStorage struct {
	storage
	capacity volume.Capacity
}

func (s *capacityStorage) Capacity() (volume.Capacity, error) { return s.capacity, nil }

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
