package main

import (
	"context"
	"errors"

	"ncsync/internal/dav"
	"ncsync/internal/state"
)

// auditFollowUp answers the auditor's second look at a failed file as a server
// would for a file that is present and unchanged, so a failure stands.
type auditFollowUp struct{}

func (auditFollowUp) ListTo(_ context.Context, path string, _ int, visit func(dav.Entry) error) error {
	return visit(dav.Entry{Path: path})
}

// noPendingAuditWork reports no pending removal, download or repair.
type noPendingAuditWork struct{}

func (noPendingAuditWork) GetWork(context.Context, string) (state.Work, bool, error) {
	return state.Work{}, false, nil
}

func (noPendingAuditWork) GetAbsenceCandidate(context.Context, string) (state.AbsenceCandidate, bool, error) {
	return state.AbsenceCandidate{}, false, nil
}

func (noPendingAuditWork) HasAuditRepair(context.Context, string) (bool, error) { return false, nil }

func (noPendingAuditWork) ResolveAuditMisses(context.Context, int, int64, int64) error {
	return errors.New("audit retries are outside this fixture")
}

func findAuditEntry(entries []state.Entry, path string) (state.Entry, bool) {
	for _, entry := range entries {
		if entry.Path == path {
			return entry, true
		}
	}
	return state.Entry{}, false
}
