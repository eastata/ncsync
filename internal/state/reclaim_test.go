package state

import (
	"context"
	"testing"
)

func TestReclaimAbandonedScanObservationsResumesAndPreservesCompletedScans(t *testing.T) {
	ctx := context.Background()
	storage := newTestStorage(t)
	repository, err := openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, scan := range []Scan{
		{ID: 1, Prefix: "abandoned", Generation: 1, StartedNS: 10},
		{ID: 2, Prefix: "complete", Generation: 2, StartedNS: 10},
	} {
		if err := repository.BeginScan(ctx, scan); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"", "a", "b", "c", "d"} {
			if err := repository.PutScanObservation(ctx, ScanObservation{ScanID: scan.ID, Entry: Entry{Path: path, Kind: EntryFile}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := repository.CompleteScan(ctx, 2, 20); err != nil {
		t.Fatal(err)
	}

	cursor := ScanReclaimCursor{}
	cursor, done, err := repository.ReclaimAbandonedScanPage(ctx, 10, cursor, 2)
	if err != nil || done || cursor.ScanID != 1 || !cursor.PathValid || cursor.AfterPath != "a" {
		t.Fatalf("first reclaim page = (%+v, %v, %v)", cursor, done, err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	repository, err = openRepository(storage, testIdentity(), Options{})
	if err != nil {
		t.Fatalf("reopen after persisted-cursor boundary: %v", err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()

	for pages := 0; pages < 8; pages++ {
		cursor, done, err = repository.ReclaimAbandonedScanPage(ctx, 10, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		if done {
			break
		}
		if pages == 7 {
			t.Fatal("reclamation did not finish within the bounded page count")
		}
	}
	if scan, found, err := repository.GetScan(ctx, 1); err != nil || found {
		t.Fatalf("abandoned scan remains: scan=%+v found=%v err=%v", scan, found, err)
	}
	if scan, found, err := repository.GetScan(ctx, 2); err != nil || !found || !scan.Completed {
		t.Fatalf("completed scan was changed: scan=%+v found=%v err=%v", scan, found, err)
	}
	observations, err := repository.ScanObservationsPage(ctx, 2, nil, 10)
	if err != nil || len(observations) != 5 {
		t.Fatalf("completed scan observations = %d, err=%v", len(observations), err)
	}
}

func TestReclaimAbandonedScanDoesNotTouchNewOrCompletedScans(t *testing.T) {
	ctx := context.Background()
	repository, err := openRepository(newTestStorage(t), testIdentity(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, scan := range []Scan{
		{ID: 1, Prefix: "new", Generation: 1, StartedNS: 101},
		{ID: 2, Prefix: "finished", Generation: 2, StartedNS: 1},
	} {
		if err := repository.BeginScan(ctx, scan); err != nil {
			t.Fatal(err)
		}
		if err := repository.PutScanObservation(ctx, ScanObservation{ScanID: scan.ID, Entry: Entry{Path: scan.Prefix, Kind: EntryDirectory}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repository.CompleteScan(ctx, 2, 2); err != nil {
		t.Fatal(err)
	}
	if _, done, err := repository.ReclaimAbandonedScanPage(ctx, 100, ScanReclaimCursor{}, 1); err != nil || !done {
		t.Fatalf("reclaim with no eligible incomplete scans = done %v, err %v", done, err)
	}
	for _, id := range []int64{1, 2} {
		if _, found, err := repository.GetScan(ctx, id); err != nil || !found {
			t.Fatalf("scan %d was removed: found=%v err=%v", id, found, err)
		}
	}
}
