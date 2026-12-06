// Package diagnostics provides bounded in-process worker monitoring and logging.
package diagnostics

import "time"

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

// WorkerSignal is only a watchdog signal. Known external waits are not stalls.
type WorkerSignal struct {
	Name         WorkerName  `json:"name"`
	State        WorkerState `json:"state"`
	LastProgress time.Time   `json:"last_progress,omitempty"`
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
