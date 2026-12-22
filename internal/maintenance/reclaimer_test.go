package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"ncsync/internal/state"
)

type reclaimTestStorage struct{ root string }

func (s reclaimTestStorage) OpenFile(path string, flags int, mode os.FileMode) (file, error) {
	return os.OpenFile(filepath.Join(s.root, filepath.FromSlash(path)), flags, mode)
}
func (s reclaimTestStorage) Rename(oldPath, newPath string) error {
	return os.Rename(filepath.Join(s.root, filepath.FromSlash(oldPath)), filepath.Join(s.root, filepath.FromSlash(newPath)))
}
func (s reclaimTestStorage) Remove(path string) error {
	return os.Remove(filepath.Join(s.root, filepath.FromSlash(path)))
}
func (s reclaimTestStorage) SyncDirectory(path string) error {
	dir, err := os.Open(filepath.Join(s.root, filepath.FromSlash(path)))
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

type reclaimTestCalls struct {
	stageCutoffs      []time.Time
	checkpointCutoffs []int64
	publisherCutoffs  []int64
	scanCutoffs       []int64
}

type reclaimTestStage struct{ calls *reclaimTestCalls }

func (s reclaimTestStage) ReclaimOrphans(_ context.Context, cursor int64, cutoff time.Time, _ int, _, _ int64) (int64, bool, int64, int64, error) {
	s.calls.stageCutoffs = append(s.calls.stageCutoffs, cutoff)
	return cursor, true, 0, 0, nil
}
func (s reclaimTestStage) ReclaimAbandonedCheckpoints(_ context.Context, cursor state.CheckpointReclaimCursor, cutoff int64, _ int, _, _ int64) (state.CheckpointReclaimCursor, bool, int64, int64, error) {
	s.calls.checkpointCutoffs = append(s.calls.checkpointCutoffs, cutoff)
	return cursor, true, 0, 0, nil
}

type reclaimTestPublisher struct{ calls *reclaimTestCalls }

func (p reclaimTestPublisher) ReclaimPublished(_ context.Context, cursor state.IntentCursor, cutoff int64, _ int, _, _ int64) (state.IntentCursor, bool, error) {
	p.calls.publisherCutoffs = append(p.calls.publisherCutoffs, cutoff)
	return cursor, true, nil
}

type reclaimTestRepository struct{ calls *reclaimTestCalls }

func (r reclaimTestRepository) ReclaimAbandonedScanPage(_ context.Context, cutoff int64, cursor state.ScanReclaimCursor, _ int) (state.ScanReclaimCursor, bool, error) {
	r.calls.scanCutoffs = append(r.calls.scanCutoffs, cutoff)
	return cursor, true, nil
}

func (r reclaimTestRepository) ReclaimSupersededScans(context.Context, int, int) (int, bool, error) {
	return 0, true, nil
}

func newReclaimTestHarness(t *testing.T, start time.Time, age time.Duration) (*Reclaimer, *reclaimTestCalls, *time.Time, *time.Duration) {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "control"), 0o700); err != nil {
		t.Fatal(err)
	}
	wall, elapsed := start, time.Duration(0)
	calls := &reclaimTestCalls{}
	storage := reclaimTestStorage{root: root}
	reclaimer, err := newReclaimer(
		storage, reclaimTestRepository{calls}, reclaimTestStage{calls}, reclaimTestPublisher{calls},
		age, func() time.Time { return wall }, func() time.Duration { return elapsed },
	)
	if err != nil {
		t.Fatal(err)
	}
	return reclaimer, calls, &wall, &elapsed
}

func assertSharedCutoff(t *testing.T, calls *reclaimTestCalls, expected int64) {
	t.Helper()
	if len(calls.stageCutoffs) != 1 || len(calls.checkpointCutoffs) != 1 ||
		len(calls.publisherCutoffs) != 1 || len(calls.scanCutoffs) != 1 {
		t.Fatalf("expected all four reclamation calls once: %+v", calls)
	}
	if got := calls.stageCutoffs[0].UnixNano(); got != expected {
		t.Fatalf("orphan cutoff = %d, want %d", got, expected)
	}
	for name, got := range map[string]int64{
		"checkpoint": calls.checkpointCutoffs[0],
		"publisher":  calls.publisherCutoffs[0],
		"scan":       calls.scanCutoffs[0],
	} {
		if got != expected {
			t.Errorf("%s cutoff = %d, want shared cutoff %d", name, got, expected)
		}
	}
}

func TestReclaimerCutoffAdvancesToArtifactAgeThreshold(t *testing.T) {
	start := time.Unix(2_000_000_000, 0)
	age := time.Hour
	reclaimer, calls, wall, elapsed := newReclaimTestHarness(t, start, age)
	created := start.Add(10 * time.Second)

	*elapsed = age + 9*time.Second
	*wall = start.Add(*elapsed)
	if _, err := reclaimer.RunBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	beforeThreshold := start.Add(9 * time.Second).UnixNano()
	assertSharedCutoff(t, calls, beforeThreshold)
	if !time.Unix(0, beforeThreshold).Before(created) {
		t.Fatal("artifact became eligible before reaching its age threshold")
	}

	*elapsed = age + 10*time.Second
	*wall = start.Add(*elapsed)
	if _, err := reclaimer.RunBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	atThreshold := start.Add(10 * time.Second).UnixNano()
	if got := calls.stageCutoffs[1].UnixNano(); got != atThreshold {
		t.Fatalf("second batch cutoff = %d, want %d", got, atThreshold)
	}
	for name, values := range map[string][]int64{
		"checkpoint": calls.checkpointCutoffs,
		"publisher":  calls.publisherCutoffs,
		"scan":       calls.scanCutoffs,
	} {
		if got := values[1]; got != atThreshold {
			t.Errorf("second batch %s cutoff = %d, want %d", name, got, atThreshold)
		}
	}
	if time.Unix(0, atThreshold).Before(created) {
		t.Fatal("artifact did not become eligible at the age threshold")
	}
}

func TestReclaimerCutoffClampsWallAndElapsedClockJumps(t *testing.T) {
	start := time.Unix(2_000_000_000, 0)
	age := time.Hour
	reclaimer, calls, wall, elapsed := newReclaimTestHarness(t, start, age)

	*elapsed = 10 * time.Minute
	*wall = start.Add(24 * time.Hour)
	if _, err := reclaimer.RunBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	forwardBound := start.Add(10*time.Minute - age).UnixNano()
	assertSharedCutoff(t, calls, forwardBound)

	*elapsed = 20 * time.Minute
	*wall = start.Add(-24 * time.Hour)
	if _, err := reclaimer.RunBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	backwardWallBound := start.Add(-24*time.Hour - age).UnixNano()
	if got := calls.scanCutoffs[1]; got != backwardWallBound {
		t.Fatalf("backward wall jump cutoff = %d, want %d", got, backwardWallBound)
	}

	*elapsed = 5 * time.Minute
	*wall = start.Add(24 * time.Hour)
	if _, err := reclaimer.RunBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := calls.scanCutoffs[2], start.Add(20*time.Minute-age).UnixNano(); got != want {
		t.Fatalf("backward elapsed jump cutoff = %d, want nondecreasing elapsed bound %d", got, want)
	}
}

func TestReclaimerCutoffClampsToUnixEpoch(t *testing.T) {
	start := time.Unix(120, 0)
	reclaimer, calls, _, _ := newReclaimTestHarness(t, start, 7*24*time.Hour)
	if _, err := reclaimer.RunBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertSharedCutoff(t, calls, 0)
}

func TestReclaimerRunBatchHonorsCancellationBeforeMaintenance(t *testing.T) {
	reclaimer, calls, _, _ := newReclaimTestHarness(t, time.Unix(2_000_000_000, 0), time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := reclaimer.RunBatch(ctx); err != context.Canceled {
		t.Fatalf("RunBatch error = %v, want context.Canceled", err)
	}
	if len(calls.stageCutoffs)+len(calls.checkpointCutoffs)+len(calls.publisherCutoffs)+len(calls.scanCutoffs) != 0 {
		t.Fatalf("maintenance calls occurred after cancellation: %+v", calls)
	}
}

type reclaimPageObservation struct {
	cutoff int64
	limit  int
	bytes  int64
	inodes int64
}

type orphanPageObservation struct {
	reclaimPageObservation
	cursor int64
}

type checkpointPageObservation struct {
	reclaimPageObservation
	cursor state.CheckpointReclaimCursor
}

type retiredPageObservation struct {
	reclaimPageObservation
	cursor state.IntentCursor
}

type scanPageObservation struct {
	reclaimPageObservation
	cursor state.ScanReclaimCursor
}

type orphanPageResult struct {
	next int64
	done bool
	err  error
}

type checkpointPageResult struct {
	next state.CheckpointReclaimCursor
	done bool
	err  error
}

type retiredPageResult struct {
	next state.IntentCursor
	done bool
	err  error
}

type scanPageResult struct {
	next state.ScanReclaimCursor
	done bool
	err  error
}

type reclaimPages struct {
	orphans     []orphanPageResult
	checkpoints []checkpointPageResult
	retired     []retiredPageResult
	scans       []scanPageResult

	orphanCalls     []orphanPageObservation
	checkpointCalls []checkpointPageObservation
	retiredCalls    []retiredPageObservation
	scanCalls       []scanPageObservation
}

func pageResult[T any](results []T, call int) T {
	if call >= len(results) {
		panic("reclamation fake has no scripted result for call")
	}
	return results[call]
}

func (p *reclaimPages) ReclaimOrphans(_ context.Context, cursor int64, cutoff time.Time, limit int, bytes, inodes int64) (int64, bool, int64, int64, error) {
	p.orphanCalls = append(p.orphanCalls, orphanPageObservation{
		reclaimPageObservation{cutoff.UnixNano(), limit, bytes, inodes}, cursor,
	})
	result := pageResult(p.orphans, len(p.orphanCalls)-1)
	return result.next, result.done, 0, 0, result.err
}

func (p *reclaimPages) ReclaimAbandonedCheckpoints(_ context.Context, cursor state.CheckpointReclaimCursor, cutoff int64, limit int, bytes, inodes int64) (state.CheckpointReclaimCursor, bool, int64, int64, error) {
	p.checkpointCalls = append(p.checkpointCalls, checkpointPageObservation{
		reclaimPageObservation{cutoff, limit, bytes, inodes}, cursor,
	})
	result := pageResult(p.checkpoints, len(p.checkpointCalls)-1)
	return result.next, result.done, 0, 0, result.err
}

func (p *reclaimPages) ReclaimPublished(_ context.Context, cursor state.IntentCursor, cutoff int64, limit int, bytes, inodes int64) (state.IntentCursor, bool, error) {
	p.retiredCalls = append(p.retiredCalls, retiredPageObservation{
		reclaimPageObservation{cutoff, limit, bytes, inodes}, cursor,
	})
	result := pageResult(p.retired, len(p.retiredCalls)-1)
	return result.next, result.done, result.err
}

func (p *reclaimPages) ReclaimSupersededScans(context.Context, int, int) (int, bool, error) {
	return 0, true, nil
}

func (p *reclaimPages) ReclaimAbandonedScanPage(_ context.Context, cutoff int64, cursor state.ScanReclaimCursor, limit int) (state.ScanReclaimCursor, bool, error) {
	p.scanCalls = append(p.scanCalls, scanPageObservation{
		reclaimPageObservation{cutoff, limit, 0, 0}, cursor,
	})
	result := pageResult(p.scans, len(p.scanCalls)-1)
	return result.next, result.done, result.err
}

func (p *reclaimPages) reclaimer(t *testing.T, storage storage, wall *time.Time, elapsed *time.Duration) *Reclaimer {
	t.Helper()
	r, err := newReclaimer(storage, p, p, p, 0,
		func() time.Time { return *wall }, func() time.Duration { return *elapsed })
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func seedReclaimProgress(t *testing.T, root string, value progress) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(reclaimProgressFile)), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func readReclaimProgressFile(t *testing.T, root string) progress {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(reclaimProgressFile)))
	if err != nil {
		t.Fatal(err)
	}
	var value progress
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func containsJSONVersionOneKeys(data []byte) bool {
	text := string(data)
	for _, key := range []string{
		`"version":`, `"scans":`, `"staging_offset":`, `"checkpoints":`, `"retired":`,
	} {
		if !strings.Contains(text, key) {
			return false
		}
	}
	return true
}

func TestReclaimerReadsVersionOneCursorsAndPassesBoundedPages(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "control"), 0o700); err != nil {
		t.Fatal(err)
	}
	initial := progress{
		Version: 1, StagingOffset: 17,
		Checkpoints: state.CheckpointReclaimCursor{AfterPath: "checkpoint/old", Valid: true},
		Retired:     state.IntentCursor{CreatedUnixNS: 123, ID: "retired-old", Valid: true},
		Scans:       state.ScanReclaimCursor{AfterID: 10, ScanID: 12, AfterPath: "scan/old", PathValid: true},
	}
	versionOneFixture := []byte(`{"version":1,"scans":{"AfterID":10,"ScanID":12,"AfterPath":"scan/old","PathValid":true},"staging_offset":17,"checkpoints":{"AfterPath":"checkpoint/old","Valid":true},"retired":{"CreatedUnixNS":123,"ID":"retired-old","Valid":true}}` + "\n")
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(reclaimProgressFile)), versionOneFixture, 0o600); err != nil {
		t.Fatal(err)
	}
	next := progress{
		Version: 1, StagingOffset: 29,
		Checkpoints: state.CheckpointReclaimCursor{AfterPath: "checkpoint/next", Valid: true},
		Retired:     state.IntentCursor{CreatedUnixNS: 456, ID: "retired-next", Valid: true},
		Scans:       state.ScanReclaimCursor{AfterID: 10, ScanID: 12, AfterPath: "scan/next", PathValid: true},
	}
	pages := &reclaimPages{
		orphans:     []orphanPageResult{{next: next.StagingOffset}},
		checkpoints: []checkpointPageResult{{next: next.Checkpoints}},
		retired:     []retiredPageResult{{next: next.Retired}},
		scans:       []scanPageResult{{next: next.Scans}},
	}
	wall, elapsed := time.Unix(2_000_000_000, 0), time.Duration(0)
	reclaimer := pages.reclaimer(t, reclaimTestStorage{root: root}, &wall, &elapsed)
	if done, err := reclaimer.RunBatch(context.Background()); err != nil || done {
		t.Fatalf("RunBatch() = (%v, %v), want (false, nil)", done, err)
	}

	for name, got := range map[string]int{
		"orphans": len(pages.orphanCalls), "checkpoints": len(pages.checkpointCalls),
		"retired": len(pages.retiredCalls), "scans": len(pages.scanCalls),
	} {
		if got != 1 {
			t.Errorf("%s calls = %d, want 1", name, got)
		}
	}
	cutoff := wall.UnixNano()
	if got := pages.orphanCalls[0]; got.cursor != initial.StagingOffset || got.cutoff != cutoff ||
		got.limit != reclaimPageSize || got.bytes != stagingByteTarget || got.inodes != stagingMaxInodes {
		t.Errorf("orphan page = %+v, want cursor %d, cutoff %d and bounded arguments", got, initial.StagingOffset, cutoff)
	}
	if got := pages.checkpointCalls[0]; got.cursor != initial.Checkpoints || got.cutoff != cutoff ||
		got.limit != reclaimPageSize || got.bytes != stagingByteTarget || got.inodes != stagingMaxInodes {
		t.Errorf("checkpoint page = %+v, want cursor %+v, cutoff %d and bounded arguments", got, initial.Checkpoints, cutoff)
	}
	if got := pages.retiredCalls[0]; got.cursor != initial.Retired || got.cutoff != cutoff ||
		got.limit != retiredMaxIntents || got.bytes != stagingByteTarget || got.inodes != stagingMaxInodes {
		t.Errorf("retired page = %+v, want cursor %+v, cutoff %d and bounded arguments", got, initial.Retired, cutoff)
	}
	if got := pages.scanCalls[0]; got.cursor != initial.Scans || got.cutoff != cutoff || got.limit != reclaimPageSize {
		t.Errorf("scan page = %+v, want cursor %+v, cutoff %d and limit %d", got, initial.Scans, cutoff, reclaimPageSize)
	}
	if got := readReclaimProgressFile(t, root); !reflect.DeepEqual(got, next) {
		t.Errorf("persisted version-1 progress = %+v, want %+v", got, next)
	}
	written, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(reclaimProgressFile)))
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(written) || !containsJSONVersionOneKeys(written) {
		t.Errorf("persisted progress no longer uses the version-1 JSON fields: %s", written)
	}
}

func TestReclaimerAgedArtifactsBehindCursorAreSeenAfterIndependentWrap(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "control"), 0o700); err != nil {
		t.Fatal(err)
	}
	start := time.Unix(2_000_000_000, 0)
	initial := progress{
		Version: 1, StagingOffset: 2,
		Checkpoints: state.CheckpointReclaimCursor{AfterPath: "checkpoint/start", Valid: true},
		Retired:     state.IntentCursor{CreatedUnixNS: 22, ID: "retired-start", Valid: true},
		Scans:       state.ScanReclaimCursor{AfterID: 3},
	}
	seedReclaimProgress(t, root, initial)
	stageBehind := int64(7)
	checkpointBehind := state.CheckpointReclaimCursor{AfterPath: "checkpoint/behind", Valid: true}
	retiredBehind := state.IntentCursor{CreatedUnixNS: 77, ID: "retired-behind", Valid: true}
	scanBehind := state.ScanReclaimCursor{AfterID: 8}
	checkpointLater := state.CheckpointReclaimCursor{AfterPath: "checkpoint/later", Valid: true}
	scanLater := state.ScanReclaimCursor{AfterID: 9}
	pages := &reclaimPages{
		orphans: []orphanPageResult{
			{next: stageBehind}, {done: true}, {next: 9}, {done: true},
		},
		checkpoints: []checkpointPageResult{
			{next: checkpointBehind}, {next: checkpointLater}, {done: true}, {next: state.CheckpointReclaimCursor{AfterPath: "checkpoint/again", Valid: true}},
		},
		retired: []retiredPageResult{
			{next: retiredBehind}, {done: true}, {next: state.IntentCursor{CreatedUnixNS: 88, ID: "retired-again", Valid: true}}, {done: true},
		},
		scans: []scanPageResult{
			{next: scanBehind}, {next: scanLater}, {done: true}, {next: state.ScanReclaimCursor{AfterID: 10}},
		},
	}
	wall, elapsed := start, time.Duration(0)
	storage := reclaimTestStorage{root: root}
	reclaimer := pages.reclaimer(t, storage, &wall, &elapsed)
	artifactCreated := start.Add(time.Second)
	for batch := 0; batch < 4; batch++ {
		if _, err := reclaimer.RunBatch(context.Background()); err != nil {
			t.Fatalf("RunBatch %d: %v", batch+1, err)
		}
		if batch == 0 {
			// The artifact ages into eligibility after the cursors have passed its
			// position. A fresh pass must eventually wrap to include it.
			wall = artifactCreated.Add(time.Hour)
			elapsed = time.Hour + time.Second
		}
	}
	eligible := artifactCreated.UnixNano()
	for name, got := range map[string]int64{
		"orphan": pages.orphanCalls[1].cutoff, "checkpoint": pages.checkpointCalls[1].cutoff,
		"retired": pages.retiredCalls[1].cutoff, "scan": pages.scanCalls[1].cutoff,
	} {
		if got < eligible {
			t.Errorf("second %s cutoff = %d, want artifact eligibility cutoff >= %d", name, got, eligible)
		}
	}
	for name, got := range map[string]int64{
		"orphan": pages.orphanCalls[0].cutoff, "checkpoint": pages.checkpointCalls[0].cutoff,
		"retired": pages.retiredCalls[0].cutoff, "scan": pages.scanCalls[0].cutoff,
	} {
		if got >= eligible {
			t.Errorf("first %s cutoff = %d, want before aged artifact %d", name, got, eligible)
		}
	}
	if got := pages.orphanCalls[0].cursor; got != initial.StagingOffset {
		t.Errorf("first orphan input cursor = %d, want %d", got, initial.StagingOffset)
	}
	if got := pages.checkpointCalls[0].cursor; got != initial.Checkpoints {
		t.Errorf("first checkpoint input cursor = %+v, want %+v", got, initial.Checkpoints)
	}
	if got := pages.retiredCalls[0].cursor; got != initial.Retired {
		t.Errorf("first retired input cursor = %+v, want %+v", got, initial.Retired)
	}
	if got := pages.scanCalls[0].cursor; got != initial.Scans {
		t.Errorf("first scan input cursor = %+v, want %+v", got, initial.Scans)
	}
	if got := pages.orphanCalls[1].cursor; got != stageBehind {
		t.Errorf("orphan cursor while artifact ages = %d, want %d", got, stageBehind)
	}
	if got := pages.checkpointCalls[1].cursor; got != checkpointBehind {
		t.Errorf("checkpoint cursor while artifact ages = %+v, want %+v", got, checkpointBehind)
	}
	if got := pages.retiredCalls[1].cursor; got != retiredBehind {
		t.Errorf("retired cursor while artifact ages = %+v, want %+v", got, retiredBehind)
	}
	if got := pages.scanCalls[1].cursor; got != scanBehind {
		t.Errorf("scan cursor while artifact ages = %+v, want %+v", got, scanBehind)
	}
	if got := pages.orphanCalls[2].cursor; got != 0 {
		t.Errorf("orphan cursor after wrap = %d, want 0", got)
	}
	if got := pages.checkpointCalls[2].cursor; got != checkpointLater {
		t.Errorf("checkpoint cursor before its independent wrap = %+v, want %+v", got, checkpointLater)
	}
	if got := pages.retiredCalls[2].cursor; got != (state.IntentCursor{}) {
		t.Errorf("retired cursor after its independent wrap = %+v, want zero", got)
	}
	if got := pages.scanCalls[2].cursor; got != scanLater {
		t.Errorf("scan cursor before its independent wrap = %+v, want %+v", got, scanLater)
	}
	if got := pages.checkpointCalls[3].cursor; got != (state.CheckpointReclaimCursor{}) {
		t.Errorf("checkpoint cursor after its independent wrap = %+v, want zero", got)
	}
	if got := pages.scanCalls[3].cursor; got != (state.ScanReclaimCursor{}) {
		t.Errorf("scan cursor after its independent wrap = %+v, want zero", got)
	}
}

type agingArtifactObservation struct {
	cutoff    int64
	cursor    string
	eligible  bool
	seen      bool
	reclaimed bool
}

// agingArtifactPages model one artifact in each reclamation class. Each first
// page scans past the artifact while it is young; after eligibility advances,
// the cursors must wrap before the artifact can be visited and reclaimed.
type agingArtifactPages struct {
	created int64

	orphans     []agingArtifactObservation
	checkpoints []agingArtifactObservation
	retired     []agingArtifactObservation
	scans       []agingArtifactObservation
}

func (p *agingArtifactPages) eligible(cutoff int64) bool { return cutoff >= p.created }

func (p *agingArtifactPages) ReclaimOrphans(_ context.Context, cursor int64, cutoff time.Time, _ int, _, _ int64) (int64, bool, int64, int64, error) {
	observation := agingArtifactObservation{
		cutoff: cutoff.UnixNano(), cursor: fmt.Sprint(cursor), eligible: p.eligible(cutoff.UnixNano()),
	}
	if cursor < 7 {
		observation.seen = true
		observation.reclaimed = observation.eligible
	}
	p.orphans = append(p.orphans, observation)
	switch len(p.orphans) {
	case 1:
		return 9, false, 0, 0, nil
	case 2:
		return 0, true, 0, 0, nil
	default:
		return 0, true, 0, 0, nil
	}
}

func (p *agingArtifactPages) ReclaimAbandonedCheckpoints(_ context.Context, cursor state.CheckpointReclaimCursor, cutoff int64, _ int, _, _ int64) (state.CheckpointReclaimCursor, bool, int64, int64, error) {
	observation := agingArtifactObservation{
		cutoff: cutoff, cursor: cursor.AfterPath, eligible: p.eligible(cutoff),
	}
	if !cursor.Valid || cursor.AfterPath < "checkpoint/behind" {
		observation.seen = true
		observation.reclaimed = observation.eligible
	}
	p.checkpoints = append(p.checkpoints, observation)
	if len(p.checkpoints) == 1 {
		return state.CheckpointReclaimCursor{AfterPath: "checkpoint/z", Valid: true}, false, 0, 0, nil
	}
	return state.CheckpointReclaimCursor{}, true, 0, 0, nil
}

func (p *agingArtifactPages) ReclaimPublished(_ context.Context, cursor state.IntentCursor, cutoff int64, _ int, _, _ int64) (state.IntentCursor, bool, error) {
	observation := agingArtifactObservation{
		cutoff: cutoff, cursor: cursor.ID, eligible: p.eligible(cutoff),
	}
	if !cursor.Valid || cursor.CreatedUnixNS < 77 || cursor.CreatedUnixNS == 77 && cursor.ID < "retired/behind" {
		observation.seen = true
		observation.reclaimed = observation.eligible
	}
	p.retired = append(p.retired, observation)
	if len(p.retired) == 1 {
		return state.IntentCursor{CreatedUnixNS: 88, ID: "retired/z", Valid: true}, false, nil
	}
	return state.IntentCursor{}, true, nil
}

func (p *agingArtifactPages) ReclaimSupersededScans(context.Context, int, int) (int, bool, error) {
	return 0, true, nil
}

func (p *agingArtifactPages) ReclaimAbandonedScanPage(_ context.Context, cutoff int64, cursor state.ScanReclaimCursor, _ int) (state.ScanReclaimCursor, bool, error) {
	observation := agingArtifactObservation{
		cutoff: cutoff, cursor: fmt.Sprint(cursor.AfterID), eligible: p.eligible(cutoff),
	}
	if cursor.AfterID < 8 {
		observation.seen = true
		observation.reclaimed = observation.eligible
	}
	p.scans = append(p.scans, observation)
	if len(p.scans) == 1 {
		return state.ScanReclaimCursor{AfterID: 9}, false, nil
	}
	return state.ScanReclaimCursor{}, true, nil
}

func TestReclaimerEligibilityMovesBehindCursorsAndWrapReclaimsAllClasses(t *testing.T) {
	start := time.Unix(2_000_000_000, 0)
	age := time.Hour
	created := start.Add(time.Second)
	pages := &agingArtifactPages{created: created.UnixNano()}
	wall, elapsed := start, time.Duration(0)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "control"), 0o700); err != nil {
		t.Fatal(err)
	}
	reclaimer, err := newReclaimer(
		reclaimTestStorage{root: root}, pages, pages, pages, age,
		func() time.Time { return wall }, func() time.Duration { return elapsed },
	)
	if err != nil {
		t.Fatal(err)
	}

	// The initial page places each cursor beyond its artifact while the
	// artifact is still too young. Advance time only after all four cursors
	// have passed it, then let each cursor independently wrap.
	for batch := 0; batch < 3; batch++ {
		if batch == 1 {
			wall = created.Add(age)
			elapsed = age + time.Second
		}
		if _, err := reclaimer.RunBatch(context.Background()); err != nil {
			t.Fatalf("RunBatch %d: %v", batch+1, err)
		}
	}

	classes := map[string][]agingArtifactObservation{
		"staging": pages.orphans, "checkpoint": pages.checkpoints,
		"retired": pages.retired, "scan": pages.scans,
	}
	for name, observations := range classes {
		if len(observations) != 3 {
			t.Fatalf("%s observations = %d, want 3: %+v", name, len(observations), observations)
		}
		wantCursors := map[string][]string{
			"staging": {"0", "9", "0"}, "checkpoint": {"", "checkpoint/z", ""},
			"retired": {"", "retired/z", ""}, "scan": {"0", "9", "0"},
		}[name]
		for i, want := range wantCursors {
			if observations[i].cursor != want {
				t.Errorf("%s cursor at phase %d = %q, want %q", name, i+1, observations[i].cursor, want)
			}
		}
		if observations[0].eligible || !observations[0].seen || observations[0].reclaimed {
			t.Errorf("%s young artifact observation = %+v, want seen but skipped while ineligible", name, observations[0])
		}
		if !observations[1].eligible || observations[1].seen || observations[1].reclaimed {
			t.Errorf("%s artifact behind cursor after aging = %+v, want eligible but not seen/reclaimed", name, observations[1])
		}
		if observations[2].cutoff < pages.created || !observations[2].eligible ||
			!observations[2].seen || !observations[2].reclaimed {
			t.Errorf("%s after wrap = %+v, want eligible artifact visited and reclaimed", name, observations[2])
		}
	}
}

var errInjectedReclaimStorage = errors.New("injected reclamation storage failure")

type reclaimFaultStorage struct {
	reclaimTestStorage
	failWrite bool
	failSync  bool
}

func (s *reclaimFaultStorage) OpenFile(path string, flags int, mode os.FileMode) (file, error) {
	opened, err := s.reclaimTestStorage.OpenFile(path, flags, mode)
	if err != nil {
		return nil, err
	}
	return reclaimFaultFile{file: opened, storage: s}, nil
}

type reclaimFaultFile struct {
	file
	storage *reclaimFaultStorage
}

func (f reclaimFaultFile) Write(data []byte) (int, error) {
	if f.storage.failWrite {
		f.storage.failWrite = false
		return 0, errInjectedReclaimStorage
	}
	return f.file.Write(data)
}

func (f reclaimFaultFile) Sync() error {
	if f.storage.failSync {
		f.storage.failSync = false
		return errInjectedReclaimStorage
	}
	return f.file.Sync()
}

func assertAllPagesUsedProgress(t *testing.T, pages *reclaimPages, call int, want progress) {
	t.Helper()
	if got := pages.orphanCalls[call].cursor; got != want.StagingOffset {
		t.Errorf("orphan call %d cursor = %d, want %d", call, got, want.StagingOffset)
	}
	if got := pages.checkpointCalls[call].cursor; got != want.Checkpoints {
		t.Errorf("checkpoint call %d cursor = %+v, want %+v", call, got, want.Checkpoints)
	}
	if got := pages.retiredCalls[call].cursor; got != want.Retired {
		t.Errorf("retired call %d cursor = %+v, want %+v", call, got, want.Retired)
	}
	if got := pages.scanCalls[call].cursor; got != want.Scans {
		t.Errorf("scan call %d cursor = %+v, want %+v", call, got, want.Scans)
	}
}

func TestReclaimerPageFailureReconstructionRepeatsOnlyUnpublishedProgress(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "control"), 0o700); err != nil {
		t.Fatal(err)
	}
	initial := progress{
		Version: 1, StagingOffset: 4,
		Checkpoints: state.CheckpointReclaimCursor{AfterPath: "checkpoint/old", Valid: true},
		Retired:     state.IntentCursor{CreatedUnixNS: 20, ID: "retired-old", Valid: true},
		Scans:       state.ScanReclaimCursor{AfterID: 2},
	}
	seedReclaimProgress(t, root, initial)
	next := progress{
		Version: 1, StagingOffset: 8,
		Checkpoints: state.CheckpointReclaimCursor{AfterPath: "checkpoint/next", Valid: true},
		Retired:     state.IntentCursor{CreatedUnixNS: 30, ID: "retired-next", Valid: true},
		Scans:       state.ScanReclaimCursor{AfterID: 6},
	}
	pages := &reclaimPages{
		orphans:     []orphanPageResult{{next: next.StagingOffset}, {next: next.StagingOffset}},
		checkpoints: []checkpointPageResult{{next: next.Checkpoints}, {next: next.Checkpoints}},
		retired:     []retiredPageResult{{next: next.Retired}, {next: next.Retired}},
		scans:       []scanPageResult{{err: errors.New("injected scan page failure")}, {next: next.Scans}},
	}
	wall, elapsed := time.Unix(2_000_000_000, 0), time.Duration(0)
	storage := reclaimTestStorage{root: root}
	first := pages.reclaimer(t, storage, &wall, &elapsed)
	if _, err := first.RunBatch(context.Background()); err == nil {
		t.Fatal("RunBatch succeeded after injected page failure")
	}
	if got := readReclaimProgressFile(t, root); !reflect.DeepEqual(got, initial) {
		t.Fatalf("progress after page failure = %+v, want unchanged %+v", got, initial)
	}

	reconstructed := pages.reclaimer(t, storage, &wall, &elapsed)
	if _, err := reconstructed.RunBatch(context.Background()); err != nil {
		t.Fatalf("retry after reconstruction: %v", err)
	}
	assertAllPagesUsedProgress(t, pages, 0, initial)
	assertAllPagesUsedProgress(t, pages, 1, initial)
	if got := readReclaimProgressFile(t, root); !reflect.DeepEqual(got, next) {
		t.Errorf("progress after successful retry = %+v, want %+v", got, next)
	}
}

func TestReclaimerDoesNotPublishProgressAfterStagingSyncFailure(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "control"), 0o700); err != nil {
		t.Fatal(err)
	}
	initial := progress{
		Version: 1, StagingOffset: 17,
		Checkpoints: state.CheckpointReclaimCursor{AfterPath: "checkpoint/before", Valid: true},
		Retired:     state.IntentCursor{CreatedUnixNS: 30, ID: "retired-before", Valid: true},
		Scans:       state.ScanReclaimCursor{AfterID: 6},
	}
	seedReclaimProgress(t, root, initial)
	syncFailure := errors.New("injected staging directory sync failure")
	pages := &reclaimPages{
		orphans: []orphanPageResult{{err: syncFailure}},
	}
	wall, elapsed := time.Unix(2_000_000_000, 0), time.Duration(0)
	reclaimer := pages.reclaimer(t, reclaimTestStorage{root: root}, &wall, &elapsed)
	if _, err := reclaimer.RunBatch(context.Background()); !errors.Is(err, syncFailure) {
		t.Fatalf("RunBatch error = %v, want staging sync failure", err)
	}
	if got := readReclaimProgressFile(t, root); !reflect.DeepEqual(got, initial) {
		t.Fatalf("progress after staging sync failure = %+v, want unchanged %+v", got, initial)
	}
	if len(pages.checkpointCalls)+len(pages.retiredCalls)+len(pages.scanCalls) != 0 {
		t.Fatalf("later maintenance classes ran after staging sync failure: checkpoints=%v retired=%v scans=%v",
			pages.checkpointCalls, pages.retiredCalls, pages.scanCalls)
	}
}

func TestReclaimerCursorWriteAndSyncFailuresReconstructAndRetry(t *testing.T) {
	initial := progress{
		Version: 1, StagingOffset: 12,
		Checkpoints: state.CheckpointReclaimCursor{AfterPath: "checkpoint/before", Valid: true},
		Retired:     state.IntentCursor{CreatedUnixNS: 40, ID: "retired-before", Valid: true},
		Scans:       state.ScanReclaimCursor{AfterID: 5},
	}
	next := progress{
		Version: 1, StagingOffset: 13,
		Checkpoints: state.CheckpointReclaimCursor{AfterPath: "checkpoint/after", Valid: true},
		Retired:     state.IntentCursor{CreatedUnixNS: 50, ID: "retired-after", Valid: true},
		Scans:       state.ScanReclaimCursor{AfterID: 7},
	}
	for _, failure := range []string{"cursor write", "cursor sync"} {
		t.Run(failure, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, "control"), 0o700); err != nil {
				t.Fatal(err)
			}
			seedReclaimProgress(t, root, initial)
			pages := &reclaimPages{
				orphans:     []orphanPageResult{{next: next.StagingOffset}, {next: next.StagingOffset}},
				checkpoints: []checkpointPageResult{{next: next.Checkpoints}, {next: next.Checkpoints}},
				retired:     []retiredPageResult{{next: next.Retired}, {next: next.Retired}},
				scans:       []scanPageResult{{next: next.Scans}, {next: next.Scans}},
			}
			faults := &reclaimFaultStorage{reclaimTestStorage: reclaimTestStorage{root: root}}
			if failure == "cursor write" {
				faults.failWrite = true
			} else {
				faults.failSync = true
			}
			wall, elapsed := time.Unix(2_000_000_000, 0), time.Duration(0)
			first := pages.reclaimer(t, faults, &wall, &elapsed)
			if _, err := first.RunBatch(context.Background()); !errors.Is(err, errInjectedReclaimStorage) {
				t.Fatalf("RunBatch error = %v, want injected %s failure", err, failure)
			}
			if got := readReclaimProgressFile(t, root); !reflect.DeepEqual(got, initial) {
				t.Fatalf("progress after %s failure = %+v, want unchanged %+v", failure, got, initial)
			}

			reconstructed := pages.reclaimer(t, faults, &wall, &elapsed)
			if _, err := reconstructed.RunBatch(context.Background()); err != nil {
				t.Fatalf("retry after reconstruction: %v", err)
			}
			assertAllPagesUsedProgress(t, pages, 0, initial)
			assertAllPagesUsedProgress(t, pages, 1, initial)
			if got := readReclaimProgressFile(t, root); !reflect.DeepEqual(got, next) {
				t.Errorf("progress after successful retry = %+v, want %+v", got, next)
			}
		})
	}
}
