package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"ncsync/internal/publisher"
	"ncsync/internal/reconcile"
	"ncsync/internal/volume"
)

func blockedBy(kinds ...reconcile.BlockKind) error {
	err := &reconcile.IncompleteError{}
	for _, kind := range kinds {
		err.Blockers = append(err.Blockers, reconcile.Blocker{Kind: kind, Path: "dir", Causes: []reconcile.Cause{{Path: "dir/x"}}})
	}
	return err
}

const (
	genericHint = "verify_server_reachability_storage_capacity_and_service_logs"
	localHint   = "remove_local_content_not_published_by_ncsync"
	scopeHint   = "review_encrypted_or_inaccessible_scope_that_is_not_mirrored"
)

func TestBlockedReasonsAreSpecificAndFinite(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	replacement := fmt.Errorf("work %q: %w", "dir", &publisher.NotEmptyError{Path: "dir", Unpublished: []string{"dir/mine"}})
	for name, test := range map[string]struct {
		err         error
		wantReason  string
		wantBlocked string
	}{
		"success":                     {nil, "none", "none"},
		"plain unresolved work":       {reconcile.ErrIncomplete, "dependency_or_internal", genericHint},
		"local content":               {blockedBy(reconcile.BlockLocalContent), "unpublished_local_content", localHint},
		"retrying work":               {blockedBy(reconcile.BlockWork), "dependency_or_internal", genericHint},
		"excluded scope alone":        {blockedBy(reconcile.BlockExcluded), "excluded_scope", scopeHint},
		"excluded scope and work":     {blockedBy(reconcile.BlockExcluded, reconcile.BlockWork), "dependency_or_internal", genericHint},
		"local content outranks work": {blockedBy(reconcile.BlockWork, reconcile.BlockLocalContent), "unpublished_local_content", localHint},
		"joined with an item failure": {errors.Join(blockedBy(reconcile.BlockLocalContent), errors.New("download failed")), "unpublished_local_content", localHint},
		"file replacement blocked":    {replacement, "unpublished_local_content", localHint},
		"owned content still pending": {&publisher.NotEmptyError{Path: "dir", Published: []string{"dir/x"}}, "dependency_or_internal", genericHint},
		"storage identity outranks":   {errors.Join(blockedBy(reconcile.BlockLocalContent), volume.ErrIdentity), "storage_identity", "verify_storage_root_enrollment_and_writer_exclusion"},
		"shutdown outranks":           {errors.Join(blockedBy(reconcile.BlockLocalContent), canceled.Err()), "canceled", "service_is_stopping"},
	} {
		t.Run(name, func(t *testing.T) {
			reason := runtimeErrorClass(test.err)
			if reason != test.wantReason || actionableBlockedReason(reason) != test.wantBlocked {
				t.Fatalf("reason=%q blocked=%q, want %q and %q", reason, actionableBlockedReason(reason), test.wantReason, test.wantBlocked)
			}
		})
	}
}

// Status carries no paths; the log detail carries them.
func TestFailureDetailCarriesAdviceAndPaths(t *testing.T) {
	local := &reconcile.IncompleteError{Blockers: []reconcile.Blocker{{
		Kind: reconcile.BlockLocalContent, Path: "dir", Causes: []reconcile.Cause{{Path: "dir/mine.txt"}},
	}}}
	detail := runtimeFailureDetail(local)
	for _, want := range []string{"remove or move the local files that ncsync did not publish", `"dir/mine.txt"`} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail lacks %q: %s", want, detail)
		}
	}
	if strings.Contains(detail, "server reachability") {
		t.Errorf("local content blamed on the server: %s", detail)
	}
	scope := &reconcile.IncompleteError{Blockers: []reconcile.Blocker{{
		Kind: reconcile.BlockExcluded, Causes: []reconcile.Cause{{Path: "enc"}},
	}}}
	if detail := runtimeFailureDetail(scope); !strings.Contains(detail, "not mirrored") || !strings.Contains(detail, `"enc"`) {
		t.Errorf("excluded scope detail = %s", detail)
	}
	for _, status := range []string{actionableBlockedReason("unpublished_local_content"), actionableBlockedReason("excluded_scope")} {
		if strings.Contains(status, "/") || strings.Contains(status, "mine") || strings.Contains(status, "enc") && !strings.Contains(status, "encrypted") {
			t.Errorf("status hint %q looks path-specific", status)
		}
	}
}

func TestFailedBeyondIncomplete(t *testing.T) {
	blocked := blockedBy(reconcile.BlockWork)
	for name, test := range map[string]struct {
		err  error
		want bool
	}{
		"nil":                         {nil, false},
		"sentinel":                    {reconcile.ErrIncomplete, false},
		"blockers":                    {blocked, false},
		"joined blockers":             {errors.Join(blocked), false},
		"wrapped sentinel":            {fmt.Errorf("pass: %w", reconcile.ErrIncomplete), false},
		"blockers and a real failure": {errors.Join(blocked, errors.New("boom")), true},
		"a real failure":              {errors.New("boom"), true},
	} {
		if got := failedBeyondIncomplete(test.err); got != test.want {
			t.Errorf("%s: failedBeyondIncomplete = %v, want %v", name, got, test.want)
		}
	}
}

// sync-once reports what blocks it without calling that a failed operation.
func TestOneShotNamesBlockersWithoutCallingThemFailures(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	blocked := &reconcile.IncompleteError{Blockers: []reconcile.Blocker{{
		Kind: reconcile.BlockLocalContent, Path: "dir", Causes: []reconcile.Cause{{Path: "dir/mine.txt"}},
	}}}
	repository := &oneShotTestRepository{recordAllowed: true}
	result, err := runOneShot(
		context.Background(),
		func(context.Context) (bool, error) { return true, nil },
		func(context.Context) error { return blocked },
		repository,
		func(context.Context, int) error { return nil },
		func() time.Time { return now },
	)
	if err != nil || result.ExitCode != 3 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	for _, want := range []string{"failure_class=unpublished_local_content", `"dir/mine.txt"`} {
		if !strings.Contains(result.Message, want) {
			t.Errorf("message lacks %q: %s", want, result.Message)
		}
	}
	if strings.Contains(result.Message, "operations failed") {
		t.Errorf("a held-back removal was reported as a failed operation: %s", result.Message)
	}
}
