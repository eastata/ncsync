package main

import (
	"context"
	"sync"
)

// auditGate controls file-boundary admission for independent audits while
// durable reconciliation and transfers are active. Pausing prevents admission
// of another item without preempting an item that has already been admitted.
type auditGate struct {
	mu           sync.Mutex
	paused       bool
	reservations map[int]struct{}
}

func newAuditGate() *auditGate {
	return &auditGate{paused: true, reservations: make(map[int]struct{})}
}

func (g *auditGate) Pause() {
	g.mu.Lock()
	g.paused = true
	g.mu.Unlock()
}

func (g *auditGate) Resume() {
	g.mu.Lock()
	g.paused = false
	g.mu.Unlock()
}

func (g *auditGate) Begin(parent context.Context, kind int) (context.Context, func(), bool) {
	g.mu.Lock()
	if g.paused {
		g.mu.Unlock()
		return nil, func() {}, false
	}
	if _, reserved := g.reservations[kind]; reserved {
		g.mu.Unlock()
		return nil, func() {}, false
	}
	ctx, cancel := context.WithCancel(parent)
	g.reservations[kind] = struct{}{}
	g.mu.Unlock()

	var once sync.Once
	done := func() {
		once.Do(func() {
			cancel()
			g.mu.Lock()
			delete(g.reservations, kind)
			g.mu.Unlock()
		})
	}
	return ctx, done, true
}
