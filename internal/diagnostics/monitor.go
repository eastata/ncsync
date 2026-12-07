package diagnostics

import (
	"context"
	"sync"
	"time"
)

type activityKey struct{}

type activity struct {
	monitor   *Monitor
	name      WorkerName
	waitDepth int
	finished  bool
}

type workerActivity struct {
	active       int
	waiting      int
	lastProgress time.Time
}

// Monitor maps bounded worker activities onto watchdog signals. WaitingExternal
// is used only while a caller is blocked on a known external or admitted resource
// operation; it never refreshes the last useful-progress timestamp.
type Monitor struct {
	mu      sync.Mutex
	signals []WorkerSignal
	now     func() time.Time
	workers map[WorkerName]*workerActivity
}

func NewMonitor() *Monitor {
	return &Monitor{signals: initialWorkers(), now: time.Now, workers: make(map[WorkerName]*workerActivity)}
}

// Begin marks one bounded worker activity as running and returns a context that
// carries its signal plus an idempotent completion function.
func (m *Monitor) Begin(ctx context.Context, name WorkerName) (context.Context, func()) {
	if m == nil || !validWorkerName(name) {
		return ctx, func() {}
	}
	m.mu.Lock()
	worker := m.workers[name]
	if worker == nil {
		worker = &workerActivity{}
		m.workers[name] = worker
	}
	worker.active++
	worker.lastProgress = m.now()
	m.publishLocked(name, worker)
	m.mu.Unlock()

	current := &activity{monitor: m, name: name}
	var once sync.Once
	finish := func() {
		once.Do(func() {
			m.mu.Lock()
			current.finished = true
			if current.waitDepth > 0 {
				worker.waiting--
				current.waitDepth = 0
			}
			worker.active--
			m.publishLocked(name, worker)
			m.mu.Unlock()
		})
	}
	return context.WithValue(ctx, activityKey{}, current), finish
}

// Progress records a useful checkpoint for the current worker. It does not
// manufacture heartbeats while the activity is waiting or idle.
func MarkProgress(ctx context.Context) {
	current, ok := ctx.Value(activityKey{}).(*activity)
	if !ok || current == nil || current.monitor == nil {
		return
	}
	m := current.monitor
	m.mu.Lock()
	if !current.finished {
		worker := m.workers[current.name]
		worker.lastProgress = m.now()
		m.publishLocked(current.name, worker)
	}
	m.mu.Unlock()
}

// Waiting marks a known blocked operation as external. The returned function
// must be called when the operation returns; nested waits on one activity are
// coalesced so an inner limiter wait cannot hide an active body read.
func Waiting(ctx context.Context) func() {
	current, ok := ctx.Value(activityKey{}).(*activity)
	if !ok || current == nil || current.monitor == nil {
		return func() {}
	}
	m := current.monitor
	m.mu.Lock()
	if current.finished {
		m.mu.Unlock()
		return func() {}
	}
	worker := m.workers[current.name]
	if current.waitDepth == 0 {
		worker.waiting++
	}
	current.waitDepth++
	m.publishLocked(current.name, worker)
	m.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			if !current.finished && current.waitDepth > 0 {
				current.waitDepth--
				if current.waitDepth == 0 {
					worker.waiting--
				}
				m.publishLocked(current.name, worker)
			}
			m.mu.Unlock()
		})
	}
}

// Set publishes an explicit controller phase. In particular, scheduler idle,
// retry backoff and dependency probes are external waits, not stalled work.
func (m *Monitor) Set(name WorkerName, state WorkerState) {
	if m == nil || !validWorkerName(name) || !validWorkerState(state) {
		return
	}
	m.mu.Lock()
	m.setWorkerLocked(name, state, m.now())
	m.mu.Unlock()
}

// Snapshot copies local signals; only running workers without useful progress
// for two minutes are reported stalled.
func (m *Monitor) Snapshot(now time.Time) []WorkerSignal {
	if m == nil {
		return initialWorkers()
	}
	m.mu.Lock()
	result := append([]WorkerSignal(nil), m.signals...)
	m.mu.Unlock()
	for i := range result {
		worker := &result[i]
		if worker.State == WorkerRunning && !worker.LastProgress.IsZero() && now.Sub(worker.LastProgress) > 2*time.Minute {
			worker.State = WorkerStalled
		}
	}
	return result
}

func (m *Monitor) setWorkerLocked(name WorkerName, state WorkerState, lastProgress time.Time) {
	for i := range m.signals {
		if m.signals[i].Name == name {
			m.signals[i] = WorkerSignal{Name: name, State: state, LastProgress: lastProgress}
			return
		}
	}
}

func (m *Monitor) publishLocked(name WorkerName, worker *workerActivity) {
	state := WorkerStopped
	if worker.active > 0 {
		if worker.waiting >= worker.active {
			state = WorkerWaitingExternal
		} else {
			state = WorkerRunning
		}
	}
	m.setWorkerLocked(name, state, worker.lastProgress)
}
