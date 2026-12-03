// Package diagnostics provides bounded in-process status and logging primitives.
// It deliberately has no dependency on remote services or durable state.
package diagnostics

import (
	"sync"
	"time"
)

type Readiness string

const (
	ReadinessUnknown  Readiness = "unknown"
	ReadinessReady    Readiness = "ready"
	ReadinessDegraded Readiness = "degraded"
	ReadinessBlocked  Readiness = "blocked"
)

type Progress string

const (
	ProgressNotRunning Progress = "not_running"
	ProgressStarting   Progress = "starting"
	ProgressWorking    Progress = "working"
	ProgressIdle       Progress = "idle"
	ProgressWaiting    Progress = "waiting"
	ProgressBlocked    Progress = "blocked"
)

type Coverage string

const (
	CoveragePending    Coverage = "pending"
	CoverageIncomplete Coverage = "incomplete"
	CoverageCurrent    Coverage = "current"
)

type Reason string

const (
	ReasonNone           Reason = "none"
	ReasonNetwork        Reason = "network"
	ReasonAuthentication Reason = "authentication"
	ReasonTLS            Reason = "tls"
	ReasonStorage        Reason = "storage"
	ReasonConfiguration  Reason = "configuration"
	ReasonPolicy         Reason = "policy"
	ReasonInternal       Reason = "internal"
	ReasonOther          Reason = "other"
)

type WorkerName string

const (
	WorkerController  WorkerName = "controller"
	WorkerScanner     WorkerName = "scanner"
	WorkerTransfer    WorkerName = "transfer"
	WorkerPublisher   WorkerName = "publisher"
	WorkerAuditor     WorkerName = "auditor"
	WorkerMaintenance WorkerName = "maintenance"
)

type WorkerState string

const (
	WorkerNotStarted      WorkerState = "not_started"
	WorkerRunning         WorkerState = "running"
	WorkerWaitingExternal WorkerState = "waiting_external"
	WorkerStopped         WorkerState = "stopped"
	WorkerStalled         WorkerState = "stalled"
)

// WorkerSignal is only a watchdog signal. Callers must set WaitingExternal while
// blocked on network, storage, or other external work; those waits are not deadlocks.
type WorkerSignal struct {
	Name         WorkerName  `json:"name"`
	State        WorkerState `json:"state"`
	LastProgress time.Time   `json:"last_progress,omitempty"`
}

// LogStats contains process-local emission and debug-capture counters.
type LogStats struct {
	EmittedBytes   uint64    `json:"emitted_bytes"`
	EmittedRecords uint64    `json:"emitted_records"`
	Suppressed     uint64    `json:"suppressed"`
	QueueDropped   uint64    `json:"queue_dropped"`
	SinkErrors     uint64    `json:"sink_errors"`
	DebugBytes     int       `json:"debug_bytes"`
	DebugExpiresAt time.Time `json:"debug_expires_at,omitempty"`
}

// Status is a bounded snapshot. String fields are finite enums rather than
// filenames, URLs, account identifiers, or arbitrary error text.
type Status struct {
	Version             int            `json:"version"`
	GeneratedAt         time.Time      `json:"generated_at"`
	Liveness            string         `json:"liveness"`
	Readiness           Readiness      `json:"readiness"`
	Progress            Progress       `json:"progress"`
	Coverage            Coverage       `json:"coverage"`
	RetryReason         Reason         `json:"retry_reason"`
	RetryAt             time.Time      `json:"retry_at,omitempty"`
	BlockedReason       Reason         `json:"blocked_reason"`
	OldestDueAt         time.Time      `json:"oldest_due_at,omitempty"`
	LastProgressAt      time.Time      `json:"last_progress_at,omitempty"`
	LastCheckpointAt    time.Time      `json:"last_checkpoint_at,omitempty"`
	LastFullEnumeration time.Time      `json:"last_full_enumeration,omitempty"`
	LastContentAudit    time.Time      `json:"last_content_audit,omitempty"`
	PendingWork         uint64         `json:"pending_work"`
	DeletionHolds       uint64         `json:"deletion_holds"`
	Exclusions          uint64         `json:"exclusions"`
	Workers             []WorkerSignal `json:"workers"`
	Logging             LogStats       `json:"logging"`
}

const maxWorkers = 6

// Store publishes local snapshots without consulting the network, filesystem,
// or state repository. Replace copies and validates input before taking its lock.
type Store struct {
	mu            sync.RWMutex
	status        Status
	watchdogAfter time.Duration
	logger        *Handler
}

func NewStore() *Store {
	return &Store{
		watchdogAfter: 2 * time.Minute,
		status: Status{
			Version:       1,
			Liveness:      "alive",
			Readiness:     ReadinessUnknown,
			Progress:      ProgressNotRunning,
			Coverage:      CoveragePending,
			RetryReason:   ReasonNone,
			BlockedReason: ReasonNone,
			Workers:       initialWorkers(),
		},
	}
}

func initialWorkers() []WorkerSignal {
	return []WorkerSignal{
		{Name: WorkerController, State: WorkerNotStarted},
		{Name: WorkerScanner, State: WorkerNotStarted},
		{Name: WorkerTransfer, State: WorkerNotStarted},
		{Name: WorkerPublisher, State: WorkerNotStarted},
		{Name: WorkerAuditor, State: WorkerNotStarted},
		{Name: WorkerMaintenance, State: WorkerNotStarted},
	}
}

// AttachLogger makes suppression and sink counters part of status snapshots.
func (s *Store) AttachLogger(handler *Handler) {
	s.mu.Lock()
	s.logger = handler
	s.mu.Unlock()
}

// Replace atomically publishes one finite-cardinality snapshot. Unknown enum
// values become explicit unknown/pending values rather than leaking caller text.
func (s *Store) Replace(next Status) {
	next.Version = 1
	next.Liveness = "alive"
	if !validReadiness(next.Readiness) {
		next.Readiness = ReadinessUnknown
	}
	if !validProgress(next.Progress) {
		next.Progress = ProgressBlocked
	}
	if !validCoverage(next.Coverage) {
		next.Coverage = CoveragePending
	}
	next.RetryReason = validReason(next.RetryReason)
	next.BlockedReason = validReason(next.BlockedReason)
	next.Workers = canonicalWorkers(next.Workers)
	next.Logging = LogStats{}
	s.mu.Lock()
	s.status = next
	s.mu.Unlock()
}

// SetWorker updates one fixed worker signal. A missing future worker remains
// not_started; no synthetic progress is inferred for it.
func (s *Store) SetWorker(name WorkerName, state WorkerState, lastProgress time.Time) {
	if !validWorkerName(name) || !validWorkerState(state) {
		return
	}
	s.mu.Lock()
	for i := range s.status.Workers {
		if s.status.Workers[i].Name == name {
			s.status.Workers[i] = WorkerSignal{Name: name, State: state, LastProgress: lastProgress}
			break
		}
	}
	s.mu.Unlock()
}

// Snapshot returns immediately from local memory. Only actively-running workers
// with stale heartbeats are reported stalled; explicit external waits are excluded.
func (s *Store) Snapshot(now time.Time) Status {
	s.mu.RLock()
	result := cloneStatus(s.status)
	logger := s.logger
	watchdogAfter := s.watchdogAfter
	s.mu.RUnlock()
	result.GeneratedAt = now
	for i := range result.Workers {
		worker := &result.Workers[i]
		if worker.State == WorkerRunning && !worker.LastProgress.IsZero() && now.Sub(worker.LastProgress) > watchdogAfter {
			worker.State = WorkerStalled
		}
	}
	if logger != nil {
		result.Logging = logger.Stats(now)
	}
	return result
}

func cloneStatus(value Status) Status {
	value.Workers = append([]WorkerSignal(nil), value.Workers...)
	return value
}

func canonicalWorkers(input []WorkerSignal) []WorkerSignal {
	workers := initialWorkers()
	for _, candidate := range input {
		if !validWorkerName(candidate.Name) || !validWorkerState(candidate.State) {
			continue
		}
		for i := range workers {
			if workers[i].Name == candidate.Name {
				workers[i] = candidate
				break
			}
		}
	}
	return workers[:maxWorkers]
}

func validReadiness(value Readiness) bool {
	switch value {
	case ReadinessUnknown, ReadinessReady, ReadinessDegraded, ReadinessBlocked:
		return true
	default:
		return false
	}
}

func validProgress(value Progress) bool {
	switch value {
	case ProgressNotRunning, ProgressStarting, ProgressWorking, ProgressIdle, ProgressWaiting, ProgressBlocked:
		return true
	default:
		return false
	}
}

func validCoverage(value Coverage) bool {
	switch value {
	case CoveragePending, CoverageIncomplete, CoverageCurrent:
		return true
	default:
		return false
	}
}

func validReason(value Reason) Reason {
	switch value {
	case ReasonNone, ReasonNetwork, ReasonAuthentication, ReasonTLS, ReasonStorage, ReasonConfiguration, ReasonPolicy, ReasonInternal, ReasonOther:
		return value
	default:
		return ReasonOther
	}
}

func validWorkerName(value WorkerName) bool {
	switch value {
	case WorkerController, WorkerScanner, WorkerTransfer, WorkerPublisher, WorkerAuditor, WorkerMaintenance:
		return true
	default:
		return false
	}
}

func validWorkerState(value WorkerState) bool {
	switch value {
	case WorkerNotStarted, WorkerRunning, WorkerWaitingExternal, WorkerStopped, WorkerStalled:
		return true
	default:
		return false
	}
}
