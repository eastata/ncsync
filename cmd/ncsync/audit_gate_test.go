package main

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

func TestAuditGate(t *testing.T) {
	const (
		localAudit = iota
		remoteAudit
	)

	gate := newAuditGate()
	if _, finish, admitted := gate.Begin(context.Background(), localAudit); admitted {
		finish()
		t.Fatal("new gate admitted work while initially paused")
	}

	gate.Resume()
	parent, cancelParent := context.WithCancel(context.Background())
	defer cancelParent()

	localCtx, finishLocal, admitted := gate.Begin(parent, localAudit)
	if !admitted {
		t.Fatal("resumed gate refused local work")
	}
	remoteCtx, finishRemote, admitted := gate.Begin(parent, remoteAudit)
	if !admitted {
		finishLocal()
		t.Fatal("local reservation blocked independent remote work")
	}
	if _, finish, admitted := gate.Begin(parent, localAudit); admitted {
		finish()
		finishLocal()
		finishRemote()
		t.Fatal("gate admitted overlapping local work")
	}

	gate.Pause()
	gate.Pause()
	for name, ctx := range map[string]context.Context{"local": localCtx, "remote": remoteCtx} {
		if err := ctx.Err(); err != nil {
			t.Fatalf("%s context canceled by Pause: %v", name, err)
		}
	}
	for _, kind := range []int{localAudit, remoteAudit} {
		if _, finish, admitted := gate.Begin(parent, kind); admitted {
			finish()
			finishLocal()
			finishRemote()
			t.Fatalf("Pause admitted kind %d", kind)
		}
	}

	gate.Resume()
	if _, finish, admitted := gate.Begin(parent, localAudit); admitted {
		finish()
		finishLocal()
		finishRemote()
		t.Fatal("Resume admitted local work before its reservation finished")
	}
	finishLocal()
	finishLocal()
	if err := localCtx.Err(); err != context.Canceled {
		t.Fatalf("finished local context error = %v, want context.Canceled", err)
	}
	replacementCtx, finishReplacement, admitted := gate.Begin(parent, localAudit)
	if !admitted {
		finishRemote()
		t.Fatal("local reservation remained held after finish")
	}
	// Calling an already-used finish callback must not release a newer reservation.
	finishLocal()
	if _, finish, admitted := gate.Begin(parent, localAudit); admitted {
		finish()
		finishReplacement()
		finishRemote()
		t.Fatal("repeated finish released the replacement reservation")
	}
	finishReplacement()
	finishRemote()
	if err := replacementCtx.Err(); err != context.Canceled {
		t.Fatalf("replacement context error after finish = %v, want context.Canceled", err)
	}
	if _, finish, admitted := gate.Begin(parent, localAudit); !admitted {
		finishRemote()
		t.Fatal("finish did not release local reservation")
	} else {
		finish()
	}

	parentCtx, finishParent, admitted := gate.Begin(parent, remoteAudit)
	if !admitted {
		t.Fatal("finish did not release remote reservation")
	}
	cancelParent()
	if err := parentCtx.Err(); err != context.Canceled {
		finishParent()
		t.Fatalf("parent cancellation did not cancel admitted context: %v", err)
	}
	finishParent()

	// Exercise admission, finish, and pause/resume concurrently. The atomic
	// counters assert that admitted work of one kind never overlaps itself.
	gate.Resume()
	var active [2]atomic.Int32
	var workers sync.WaitGroup
	start := make(chan struct{})
	for kind := 0; kind < 2; kind++ {
		for worker := 0; worker < 8; worker++ {
			workers.Add(1)
			go func(kind int) {
				defer workers.Done()
				<-start
				for i := 0; i < 500; i++ {
					ctx, finish, admitted := gate.Begin(context.Background(), kind)
					if !admitted {
						runtime.Gosched()
						continue
					}
					if !active[kind].CompareAndSwap(0, 1) {
						t.Errorf("overlapping admission for kind %d", kind)
						finish()
						continue
					}
					runtime.Gosched()
					if err := ctx.Err(); err != nil {
						t.Errorf("admitted context canceled before finish: %v", err)
					}
					active[kind].Store(0)
					finish()
				}
			}(kind)
		}
	}
	for worker := 0; worker < 4; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			for i := 0; i < 500; i++ {
				gate.Pause()
				gate.Resume()
				runtime.Gosched()
			}
		}()
	}
	close(start)
	workers.Wait()
}
