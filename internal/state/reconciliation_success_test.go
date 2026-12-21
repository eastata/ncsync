package state

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"
)

func openReconciliationSuccessRepo(t *testing.T) (*Repository, string) {
	t.Helper()
	root := reconciliationTestRoot(t)
	repository, err := openRepository(reconciliationTestStorage{root: root}, reconciliationTestIdentity(), Options{}, false)
	if err != nil {
		t.Fatal(err)
	}
	return repository, root
}

func TestReconciliationSuccessStore(t *testing.T) {
	t.Run("unknown and known values persist", func(t *testing.T) {
		repository, root := openReconciliationSuccessRepo(t)
		if value, known, err := repository.LastReconciliationSuccess(context.Background()); err != nil || known || value != 0 {
			t.Fatalf("initial last success = %d/%v/%v, want unknown", value, known, err)
		}
		recorded, err := repository.RecordReconciliationSuccess(context.Background(), 123456789)
		if err != nil || !recorded {
			t.Fatalf("record success = %v/%v, want true", recorded, err)
		}
		value, known, err := repository.LastReconciliationSuccess(context.Background())
		if err != nil || !known || value != 123456789 {
			t.Fatalf("last success = %d/%v/%v, want 123456789", value, known, err)
		}
		if err := repository.Close(); err != nil {
			t.Fatal(err)
		}
		reopened, err := openRepository(reconciliationTestStorage{root: root}, reconciliationTestIdentity(), Options{}, false)
		if err != nil {
			t.Fatalf("reopen successful repository: %v", err)
		}
		defer func() {
			if err := reopened.Close(); err != nil {
				t.Errorf("close reopened repository: %v", err)
			}
		}()
		value, known, err = reopened.LastReconciliationSuccess(context.Background())
		if err != nil || !known || value != 123456789 {
			t.Fatalf("reopened last success = %d/%v/%v, want 123456789", value, known, err)
		}
	})

	t.Run("v9 has unknown history without writes", func(t *testing.T) {
		root := reconciliationTestRoot(t)
		makeReconciliationV9(t, root, false)
		repository, err := openRepository(reconciliationTestStorage{root: root}, reconciliationTestIdentity(), Options{}, true)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := repository.Close(); err != nil {
				t.Errorf("close v9 inspection repository: %v", err)
			}
		}()
		before := reconciliationFixtureBytes(t, root)
		value, known, err := repository.LastReconciliationSuccess(context.Background())
		if err != nil || known || value != 0 {
			t.Fatalf("v9 last success = %d/%v/%v, want unknown", value, known, err)
		}
		after := reconciliationFixtureBytes(t, root)
		if len(before) != len(after) {
			t.Fatal("reading v9 success history changed repository artifacts")
		}
		for name, data := range before {
			if string(data) != string(after[name]) {
				t.Fatalf("reading v9 success history changed %s", name)
			}
		}
	})

	t.Run("malformed singleton values fail", func(t *testing.T) {
		tests := []struct {
			name      string
			statement string
		}{
			{"missing row", `DELETE FROM reconciliation_success`},
			{"extra row", `DROP TABLE reconciliation_success; CREATE TABLE reconciliation_success(singleton INTEGER,last_success_ns INTEGER); INSERT INTO reconciliation_success VALUES(1,NULL),(2,NULL)`},
			{"wrong singleton", `DROP TABLE reconciliation_success; CREATE TABLE reconciliation_success(singleton INTEGER,last_success_ns INTEGER); INSERT INTO reconciliation_success VALUES(2,NULL)`},
			{"text singleton", `DROP TABLE reconciliation_success; CREATE TABLE reconciliation_success(singleton,last_success_ns); INSERT INTO reconciliation_success VALUES('1',NULL)`},
			{"zero", `PRAGMA ignore_check_constraints=ON; UPDATE reconciliation_success SET last_success_ns=0`},
			{"negative", `PRAGMA ignore_check_constraints=ON; UPDATE reconciliation_success SET last_success_ns=-1`},
			{"text", `PRAGMA ignore_check_constraints=ON; UPDATE reconciliation_success SET last_success_ns='invalid'`},
			{"real", `PRAGMA ignore_check_constraints=ON; UPDATE reconciliation_success SET last_success_ns=1.5`},
			{"blob", `PRAGMA ignore_check_constraints=ON; UPDATE reconciliation_success SET last_success_ns=x'01'`},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				repository, _ := openReconciliationSuccessRepo(t)
				if _, err := repository.db.Exec(test.statement); err != nil {
					_ = repository.Close()
					t.Fatal(err)
				}
				if _, err := repository.db.Exec(`INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts) VALUES('pending',1,1,0,0,0,0)`); err != nil {
					_ = repository.Close()
					t.Fatal(err)
				}
				recorded, recordErr := repository.RecordReconciliationSuccess(context.Background(), 555)
				if recorded || recordErr == nil {
					_ = repository.Close()
					t.Fatalf("record with malformed history and blockers = %v/%v, want error", recorded, recordErr)
				}
				_, _, err := repository.LastReconciliationSuccess(context.Background())
				if err == nil {
					t.Fatal("malformed reconciliation success singleton was accepted")
				}
				if err := repository.Close(); err != nil {
					t.Fatal(err)
				}
			})
		}
	})

	t.Run("canceled context does not record", func(t *testing.T) {
		repository, _ := openReconciliationSuccessRepo(t)
		defer func() {
			if err := repository.Close(); err != nil {
				t.Errorf("close canceled-context repository: %v", err)
			}
		}()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		recorded, err := repository.RecordReconciliationSuccess(ctx, 123)
		if recorded || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled record = %v/%v, want false/context canceled", recorded, err)
		}
		value, known, err := repository.LastReconciliationSuccess(context.Background())
		if err != nil || known || value != 0 {
			t.Fatalf("canceled call changed timestamp = %d/%v/%v", value, known, err)
		}
	})

	t.Run("cancellation during update rolls back before commit", func(t *testing.T) {
		root := reconciliationTestRoot(t)
		barrier := newReconciliationIOBarrier()
		storage := &reconciliationBarrierStorage{
			reconciliationTestStorage: reconciliationTestStorage{root: root},
			label:                     "repository",
			barrier:                   barrier,
		}
		repository, err := openRepository(storage, reconciliationTestIdentity(), Options{}, false)
		if err != nil {
			t.Fatal(err)
		}
		repositoryClosed := false
		t.Cleanup(func() {
			barrier.open()
			if !repositoryClosed {
				if err := repository.Close(); err != nil {
					t.Errorf("close canceled-context repository: %v", err)
				}
			}
		})
		recorded, err := repository.RecordReconciliationSuccess(context.Background(), 77)
		if err != nil || !recorded {
			t.Fatalf("seed prior success = %v/%v", recorded, err)
		}
		barrier.arm("repository", reconciliationBarrierWrite)

		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		result := make(chan struct {
			recorded bool
			err      error
		}, 1)
		resultReceived := false
		go func() {
			recorded, err := repository.RecordReconciliationSuccess(ctx, 123)
			result <- struct {
				recorded bool
				err      error
			}{recorded: recorded, err: err}
		}()
		t.Cleanup(func() {
			cancel()
			barrier.open()
			if !resultReceived {
				select {
				case <-result:
				case <-time.After(10 * time.Second):
					t.Error("timed out joining canceled reconciliation record")
				}
			}
		})
		// The journal-write barrier is reached only after the success update
		// has started in its transaction, establishing the cancellation point.
		waitForReconciliationBarrier(t, barrier)
		cancel()
		barrier.open()
		outcome := receiveReconciliationResult(t, result)
		resultReceived = true
		if outcome.recorded || !errors.Is(outcome.err, context.Canceled) {
			t.Fatalf("canceled in-flight record = %v/%v, want false/context canceled", outcome.recorded, outcome.err)
		}
		value, known, err := repository.LastReconciliationSuccess(context.Background())
		if err != nil || !known || value != 77 {
			t.Fatalf("canceled update changed timestamp before close = %d/%v/%v, want 77", value, known, err)
		}
		if err := repository.Close(); err != nil {
			t.Fatal(err)
		}
		repositoryClosed = true
		reopened, err := openRepository(reconciliationTestStorage{root: root}, reconciliationTestIdentity(), Options{}, false)
		if err != nil {
			t.Fatalf("reopen after canceled update: %v", err)
		}
		defer func() {
			if err := reopened.Close(); err != nil {
				t.Errorf("close repository after canceled update: %v", err)
			}
		}()
		value, known, err = reopened.LastReconciliationSuccess(context.Background())
		if err != nil || !known || value != 77 {
			t.Fatalf("canceled update changed durable timestamp = %d/%v/%v, want 77", value, known, err)
		}
	})

	t.Run("all durable blockers and published intent exception", func(t *testing.T) {
		tests := []struct {
			name    string
			setup   string
			blocked bool
		}{
			{"empty", "", false},
			{"work", `INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts) VALUES('now',1,1,0,0,0,0)`, true},
			{"future work", `INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts) VALUES('future',1,1,9223372036854775807,0,0,0)`, true},
			{"excluded work", `INSERT INTO work(path,kind,state,due_ns,priority,generation,attempts) VALUES('excluded',1,5,9223372036854775807,0,0,0)`, true},
			{"absence candidate bulk hold", `INSERT INTO absence_candidates(path,scan_id,first_seen_ns,last_seen_ns,observations,policy_generation,bulk_hold,delete_after_ns) VALUES('held',1,1,2,1,7,1,3)`, false},
			{"audit repair", `INSERT INTO audit_repairs(path,detected_ns) VALUES('repair',1)`, true},
			{"intent prepared", `INSERT INTO intents(id,version,kind,path,state,old_identity,old_digest,new_identity,new_digest,created_ns) VALUES('one',1,1,'one',1,'',X'','',X'',1)`, true},
			{"intent installed", `INSERT INTO intents(id,version,kind,path,state,old_identity,old_digest,new_identity,new_digest,created_ns) VALUES('two',1,1,'two',2,'',X'','',X'',1)`, true},
			{"intent published", `INSERT INTO intents(id,version,kind,path,state,old_identity,old_digest,new_identity,new_digest,created_ns) VALUES('three',1,1,'three',3,'',X'','',X'',1)`, false},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				repository, _ := openReconciliationSuccessRepo(t)
				defer func() {
					if err := repository.Close(); err != nil {
						t.Errorf("close blocker test repository: %v", err)
					}
				}()
				if test.setup != "" {
					if _, err := repository.db.Exec(test.setup); err != nil {
						t.Fatal(err)
					}
				}
				recorded, err := repository.RecordReconciliationSuccess(context.Background(), 7654321)
				if err != nil || recorded == test.blocked {
					t.Fatalf("record with %s = %v/%v, blocked=%v", test.name, recorded, err, test.blocked)
				}
				value, known, err := repository.LastReconciliationSuccess(context.Background())
				wantKnown := !test.blocked
				if err != nil || known != wantKnown || wantKnown && value != 7654321 || !wantKnown && value != 0 {
					t.Fatalf("success after %s = %d/%v/%v, want known=%v", test.name, value, known, err, wantKnown)
				}
			})
		}
	})

	t.Run("invalid timestamps rejected", func(t *testing.T) {
		repository, _ := openReconciliationSuccessRepo(t)
		defer func() {
			if err := repository.Close(); err != nil {
				t.Errorf("close timestamp validation repository: %v", err)
			}
		}()
		for _, timestamp := range []int64{0, -1} {
			recorded, err := repository.RecordReconciliationSuccess(context.Background(), timestamp)
			if recorded || err == nil {
				t.Fatalf("record invalid timestamp %d = %v/%v", timestamp, recorded, err)
			}
		}
	})
}

func TestReconciliationSuccessRepairOrdering(t *testing.T) {
	for _, queueFirst := range []bool{true, false} {
		name := "completion before repair"
		if queueFirst {
			name = "repair before completion"
		}
		t.Run(name, func(t *testing.T) {
			root := reconciliationTestRoot(t)
			barrier := newReconciliationIOBarrier()
			storage := &reconciliationBarrierStorage{
				reconciliationTestStorage: reconciliationTestStorage{root: root},
				label:                     "repository",
				barrier:                   barrier,
			}
			repository, err := openRepository(storage, reconciliationTestIdentity(), Options{}, false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := repository.db.Exec(`INSERT INTO entries(path,kind,remote_id,validator,remote_size,remote_size_known,remote_checksum,encrypted,modified_ns,observed_ns,owned,digest) VALUES('docs/file',1,'rid','etag',1,1,'sum',0,1,1,1,zeroblob(32))`); err != nil {
				t.Fatal(err)
			}

			type operationResult struct {
				recorded bool
				err      error
			}
			queueDone := make(chan error, 1)
			recordDone := make(chan operationResult, 1)
			queueCtx, cancelQueue := context.WithCancel(context.Background())
			recordCtx, cancelRecord := context.WithCancel(context.Background())
			queueStarted, recordStarted := false, false
			queueReceived, recordReceived := false, false
			repositoryClosed := false
			barrier.arm("repository", reconciliationBarrierDelete)
			t.Cleanup(func() {
				cancelQueue()
				cancelRecord()
				barrier.open()
				if queueStarted && !queueReceived {
					select {
					case err := <-queueDone:
						if err != nil && !errors.Is(err, context.Canceled) {
							t.Errorf("queued repair failed while joining: %v", err)
						}
					case <-time.After(10 * time.Second):
						t.Error("timed out joining queued repair")
					}
				}
				if recordStarted && !recordReceived {
					select {
					case <-recordDone:
					case <-time.After(10 * time.Second):
						t.Error("timed out joining reconciliation record")
					}
				}
				if !repositoryClosed {
					if err := repository.Close(); err != nil {
						t.Errorf("close reconciliation repository: %v", err)
					}
				}
			})

			startQueue := func() {
				queueStarted = true
				go func() {
					queueDone <- repository.QueueAuditRepair(queueCtx, "docs/file", 987)
				}()
			}
			startRecord := func() {
				recordStarted = true
				go func() {
					recorded, err := repository.RecordReconciliationSuccess(recordCtx, 555)
					recordDone <- operationResult{recorded: recorded, err: err}
				}()
			}
			if queueFirst {
				startQueue()
				waitForReconciliationBarrier(t, barrier)
			} else {
				startRecord()
				waitForReconciliationBarrier(t, barrier)
			}

			stats := repository.db.Stats()
			if stats.MaxOpenConnections != 1 || stats.InUse != 1 {
				t.Fatalf("first transaction connection stats = max %d, in use %d, want 1/1", stats.MaxOpenConnections, stats.InUse)
			}
			if queueFirst {
				select {
				case err := <-queueDone:
					queueReceived = true
					t.Fatalf("repair returned before journal removal was released: %v", err)
				default:
				}
				select {
				case result := <-recordDone:
					recordReceived = true
					t.Fatalf("completion returned before journal removal was released: %+v", result)
				default:
				}
			} else {
				select {
				case result := <-recordDone:
					recordReceived = true
					t.Fatalf("completion returned before journal removal was released: %+v", result)
				default:
				}
				select {
				case err := <-queueDone:
					queueReceived = true
					t.Fatalf("repair returned before journal removal was released: %v", err)
				default:
				}
			}

			waitCount := stats.WaitCount
			if queueFirst {
				startRecord()
			} else {
				startQueue()
			}
			deadline := time.Now().Add(10 * time.Second)
			for {
				stats = repository.db.Stats()
				if stats.MaxOpenConnections != 1 || stats.InUse != 1 {
					t.Fatalf("connection stats while second operation waited = max %d, in use %d, want 1/1", stats.MaxOpenConnections, stats.InUse)
				}
				if stats.WaitCount > waitCount+1 {
					t.Fatalf("connection wait count advanced from %d to %d, want exactly one competing waiter", waitCount, stats.WaitCount)
				}
				if queueFirst {
					select {
					case err := <-queueDone:
						queueReceived = true
						t.Fatalf("repair returned while completion competed for connection: %v", err)
					default:
					}
					select {
					case result := <-recordDone:
						recordReceived = true
						t.Fatalf("completion returned before repair transaction released connection: %+v", result)
					default:
					}
				} else {
					select {
					case result := <-recordDone:
						recordReceived = true
						t.Fatalf("completion returned while repair competed for connection: %+v", result)
					default:
					}
					select {
					case err := <-queueDone:
						queueReceived = true
						t.Fatalf("repair returned before completion transaction released connection: %v", err)
					default:
					}
				}
				if stats.WaitCount == waitCount+1 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("timed out waiting for sole competing operation admission (wait count %d, want %d)", stats.WaitCount, waitCount+1)
				}
				runtime.Gosched()
			}

			barrier.open()
			queueErr := receiveReconciliationResult(t, queueDone)
			queueReceived = true
			recordResult := receiveReconciliationResult(t, recordDone)
			recordReceived = true
			if queueErr != nil {
				t.Fatalf("queue audit repair: %v", queueErr)
			}
			if recordResult.err != nil {
				t.Fatalf("record reconciliation completion: %v", recordResult.err)
			}
			if recordResult.recorded == queueFirst {
				t.Fatalf("recorded=%v with queueFirst=%v", recordResult.recorded, queueFirst)
			}

			assertResultingState := func(repository *Repository) {
				t.Helper()
				var repairs, parentWork int
				if err := repository.db.QueryRow(`SELECT count(*) FROM audit_repairs WHERE path='docs/file'`).Scan(&repairs); err != nil {
					t.Fatal(err)
				}
				if err := repository.db.QueryRow(`SELECT count(*) FROM work WHERE path='docs' AND state=?`, WorkDirectoryScan).Scan(&parentWork); err != nil {
					t.Fatal(err)
				}
				if repairs != 1 || parentWork != 1 {
					t.Fatalf("queued repair blockers = audit=%d parent work=%d, want both committed", repairs, parentWork)
				}
				value, known, err := repository.LastReconciliationSuccess(context.Background())
				wantKnown := !queueFirst
				if err != nil || known != wantKnown || wantKnown && value != 555 || !wantKnown && value != 0 {
					t.Fatalf("completion/repair state = %d/%v/%v, want known=%v", value, known, err, wantKnown)
				}
			}
			assertResultingState(repository)

			repositoryClosed = true
			if err := repository.Close(); err != nil {
				t.Fatalf("close repository before durable ordering check: %v", err)
			}
			reopened, err := openRepository(reconciliationTestStorage{root: root}, reconciliationTestIdentity(), Options{}, false)
			if err != nil {
				t.Fatalf("reopen repository after competing repair/completion: %v", err)
			}
			defer func() {
				if err := reopened.Close(); err != nil {
					t.Errorf("close reopened reconciliation repository: %v", err)
				}
			}()
			assertResultingState(reopened)
		})
	}
}

func waitForReconciliationBarrier(t *testing.T, barrier *reconciliationIOBarrier) {
	t.Helper()
	select {
	case <-barrier.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for confined SQLite VFS barrier")
	}
}

func receiveReconciliationResult[T any](t *testing.T, result <-chan T) T {
	t.Helper()
	select {
	case value := <-result:
		return value
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for reconciliation operation")
		var zero T
		return zero
	}
}

func TestReconciliationSuccessFailureReopen(t *testing.T) {
	repository, root := openReconciliationSuccessRepo(t)
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	storage := &reconciliationFaultStorage{
		reconciliationTestStorage: reconciliationTestStorage{root: root},
	}
	repository, err := openRepository(storage, reconciliationTestIdentity(), Options{}, false)
	if err != nil {
		t.Fatalf("open repository for commit fault: %v", err)
	}
	storage.mu.Lock()
	storage.fault = reconciliationFaultCommitPath
	storage.mu.Unlock()
	recorded, recordErr := repository.RecordReconciliationSuccess(context.Background(), 999)
	if recorded || !errors.Is(recordErr, errReconciliationStorageFault) || !storage.fired() {
		t.Fatalf("commit-path fault was not triggered with identity or claimed success: recorded=%v err=%v fired=%v", recorded, recordErr, storage.fired())
	}
	if err := repository.Close(); err != nil && !errors.Is(err, errReconciliationStorageFault) {
		t.Fatalf("close faulted repository: %v", err)
	}
	reopened, err := openRepository(reconciliationTestStorage{root: root}, reconciliationTestIdentity(), Options{}, false)
	if err != nil {
		t.Fatalf("reopen after failed commit: %v", err)
	}
	defer func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("close repository reopened after failure: %v", err)
		}
	}()
	value, known, err := reopened.LastReconciliationSuccess(context.Background())
	if err != nil || known && value != 999 || !known && value != 0 {
		t.Fatalf("repository could not safely reopen after commit-path failure: %d/%v/%v", value, known, err)
	}
}

func TestReconciliationSuccessUncertainCommit(t *testing.T) {
	root := reconciliationTestRoot(t)
	storage := &reconciliationFaultStorage{
		reconciliationTestStorage: reconciliationTestStorage{root: root},
	}
	repository, err := openRepository(storage, reconciliationTestIdentity(), Options{}, false)
	if err != nil {
		t.Fatalf("open repository for journal-close fault: %v", err)
	}
	repositoryClosed := false
	t.Cleanup(func() {
		if !repositoryClosed {
			if err := repository.Close(); err != nil {
				t.Errorf("close repository after journal-close fault: %v", err)
			}
		}
	})

	const prior = int64(111)
	const candidate = int64(222)
	recorded, err := repository.RecordReconciliationSuccess(context.Background(), prior)
	if err != nil || !recorded {
		t.Fatalf("seed prior reconciliation success = %v/%v", recorded, err)
	}
	value, known, err := repository.LastReconciliationSuccess(context.Background())
	if err != nil || !known || value != prior {
		t.Fatalf("seeded reconciliation success = %d/%v/%v, want %d", value, known, err, prior)
	}

	storage.mu.Lock()
	storage.fault = reconciliationFaultClose
	storage.mu.Unlock()
	recorded, recordErr := repository.RecordReconciliationSuccess(context.Background(), candidate)
	if recorded || !errors.Is(recordErr, errReconciliationStorageFault) || !storage.fired() {
		t.Fatalf("journal-close fault result = %v/%v, fired=%v; want false, injected error identity, and fired close site",
			recorded, recordErr, storage.fired())
	}

	value, known, err = repository.LastReconciliationSuccess(context.Background())
	if err != nil || !known || value != candidate {
		t.Fatalf("same-session reconciliation success after reported error = %d/%v/%v, want visible candidate %d",
			value, known, err, candidate)
	}

	if err := repository.Close(); err != nil {
		t.Fatalf("close repository after reported journal-close error: %v", err)
	}
	repositoryClosed = true

	recovered, err := openRepository(reconciliationTestStorage{root: root}, reconciliationTestIdentity(), Options{}, false)
	if err != nil {
		t.Fatalf("recover and reopen repository after journal-close error: %v", err)
	}
	defer func() {
		if err := recovered.Close(); err != nil {
			t.Errorf("close repository recovered after journal-close error: %v", err)
		}
	}()
	value, known, err = recovered.LastReconciliationSuccess(context.Background())
	if err != nil || !known || value != prior && value != candidate {
		t.Fatalf("recovered reconciliation success = %d/%v/%v, want valid prior %d or candidate %d",
			value, known, err, prior, candidate)
	}
	t.Logf("recovery retained reconciliation success %d", value)
}
