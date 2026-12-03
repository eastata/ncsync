package main

import (
	"context"
	"sync"
)

// auditGate lets durable reconciliation and transfers preempt independent audits.
// Canceled audit batches retain their last committed item cursor and can resume
// after useful work returns to an idle or backoff phase.
type auditGate struct {
	mu      sync.Mutex
	paused  bool
	batches map[int]context.CancelFunc
}

func newAuditGate() *auditGate {
	return &auditGate{paused: true, batches: make(map[int]context.CancelFunc)}
}

func (g *auditGate) Pause() {
	g.mu.Lock()
	g.paused = true
	for _, cancel := range g.batches {
		cancel()
	}
	g.mu.Unlock()
}

func (g *auditGate) Resume() {
	g.mu.Lock()
	g.paused = false
	g.mu.Unlock()
}

func (g *auditGate) Begin(parent context.Context, kind int) (context.Context, func(), bool) {
	g.mu.Lock()
	if g.paused || g.batches[kind] != nil {
		g.mu.Unlock()
		return nil, func() {}, false
	}
	ctx, cancel := context.WithCancel(parent)
	g.batches[kind] = cancel
	g.mu.Unlock()

	var once sync.Once
	done := func() {
		once.Do(func() {
			cancel()
			g.mu.Lock()
			delete(g.batches, kind)
			g.mu.Unlock()
		})
	}
	return ctx, done, true
}
