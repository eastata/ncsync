package reconcile

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"ncsync/internal/publisher"
	"ncsync/internal/state"
)

func TestIncompleteErrorIsStillErrIncomplete(t *testing.T) {
	var set blockerSet
	set.add(Blocker{Kind: BlockLocalContent, Path: "d", Causes: []Cause{{Path: "d/x"}}})
	err := set.result()
	for name, wrapped := range map[string]error{
		"bare":    err,
		"joined":  errors.Join(errors.New("other failure"), err),
		"wrapped": fmt.Errorf("pass: %w", err),
	} {
		if !errors.Is(wrapped, ErrIncomplete) {
			t.Errorf("%s: errors.Is(err, ErrIncomplete) = false", name)
		}
		if blocked, ok := Blocked(wrapped); !ok || blocked.Primary() != BlockLocalContent {
			t.Errorf("%s: Blocked = %+v, %v", name, blocked, ok)
		}
	}
	if _, ok := Blocked(ErrIncomplete); ok {
		t.Error("the bare sentinel carries no blockers")
	}
}

// The first record of a long-lived failure must carry the causes within the
// logger's limits, whatever the paths look like.
func TestBlockerTextIsBounded(t *testing.T) {
	var set blockerSet
	for blocker := 0; blocker < 30; blocker++ {
		var causes []Cause
		for cause := 0; cause < 40; cause++ {
			causes = append(causes, Cause{Path: fmt.Sprintf("%02d/%02d-%s", blocker, cause, strings.Repeat("é", 150)), Note: "download, failed 3 times"})
		}
		set.add(Blocker{Kind: BlockLocalContent, Path: strings.Repeat("d/", 100), Causes: causes})
	}
	err := set.result()
	if len(err.Blockers) != maxBlockers || err.Omitted != 22 {
		t.Fatalf("kept %d blockers and omitted %d, want %d and 22", len(err.Blockers), err.Omitted, maxBlockers)
	}
	for _, blocker := range err.Blockers {
		if len(blocker.Causes) != maxCauses || blocker.Extra != 24 {
			t.Fatalf("kept %d causes with %d more, want %d and 24", len(blocker.Causes), blocker.Extra, maxCauses)
		}
	}
	text := err.Error()
	if len(text) > 2048 || !utf8.ValidString(text) {
		t.Fatalf("Error is %d bytes, valid=%v; it must fit one log message", len(text), utf8.ValidString(text))
	}
	if !strings.Contains(text, `"00/00-`) || !strings.Contains(text, "and 27 more") {
		t.Fatalf("Error lost its first cause or the count of the rest: %q", text)
	}
	if details := err.Details(); !utf8.ValidString(details) || !strings.Contains(details, `"07/15-`) {
		t.Fatalf("Details did not reach the bounded end of the list: %d bytes", len(details))
	}
}

func TestPathsAreQuotedAndShortenedOnCharacterBoundaries(t *testing.T) {
	if got := displayPath("a\nb\"c", 96); got != `"a\nb\"c"` {
		t.Errorf("control characters were not escaped: %s", got)
	}
	got := displayPath(strings.Repeat("é", 100), 9)
	if !utf8.ValidString(got) || got != `"éééé…"` {
		t.Errorf("shortened path = %s", got)
	}
	if got := displayPath("", 96); got != "the mirror root" {
		t.Errorf("root path = %s", got)
	}
}

func TestPrimaryKindIsKeptEvenWhenItsBlockerIsOmitted(t *testing.T) {
	var set blockerSet
	for i := 0; i < maxBlockers; i++ {
		set.add(Blocker{Kind: BlockExcluded, Causes: []Cause{{Path: fmt.Sprintf("e%d", i)}}})
	}
	if set.result().Primary() != BlockExcluded {
		t.Fatal("excluded scopes alone should report their own kind")
	}
	set.add(Blocker{Kind: BlockWork, Causes: []Cause{{Path: "w"}}})
	if got := set.result().Primary(); got != BlockWork {
		t.Fatalf("Primary = %q, want retrying work to outrank excluded scopes", got)
	}
	set.add(Blocker{Kind: BlockLocalContent, Path: "d", Causes: []Cause{{Path: "d/x"}}})
	if got := set.result().Primary(); got != BlockLocalContent {
		t.Fatalf("Primary = %q, want local content to outrank everything, though it was omitted from the list", got)
	}
}

// A new log record is due when the blocked paths change, not each time a
// retry counter moves.
func TestKeyTracksPathsNotCounters(t *testing.T) {
	build := func(note, path string) string {
		var set blockerSet
		set.add(Blocker{Kind: BlockWork, Path: "r", Causes: []Cause{{Path: path, Note: note}}})
		return set.result().Key()
	}
	if build("failed once", "a") != build("failed 9 times", "a") {
		t.Error("a retry counter changed the key")
	}
	if build("failed once", "a") == build("failed once", "b") {
		t.Error("a different blocked path kept the key")
	}
}

func TestDeletionPassNamesWhatHoldsEachRemovalBack(t *testing.T) {
	repo := &deletionScopeRepository{
		candidates: []state.AbsenceCandidate{
			matureCandidate("enc/f"), matureCandidate("held/f"), matureCandidate("mixed"), matureCandidate("plain"),
		},
		blocking: map[string]bool{"held/f": true},
	}
	deleter := &recordingDeleter{refuse: map[string]error{
		"mixed": &publisher.NotEmptyError{Path: "mixed", Unpublished: []string{"mixed/mine"}, Published: []string{"mixed/ours"}, More: true},
		"plain": publisher.ErrNotEmpty,
	}}
	reconciler := newDeletionScopeReconciler(t, repo, deleter)
	reconciler.excluded = func(path string) bool { return path == "enc" }

	err := reconciler.applyConfirmedDeletions(context.Background())
	blocked, ok := Blocked(err)
	if !errors.Is(err, ErrIncomplete) || !ok {
		t.Fatalf("applyConfirmedDeletions error = %v, want blockers", err)
	}
	// Candidates are visited deepest and last first.
	want := []string{
		`removal of "plain" is blocked by local content that ncsync did not publish: "plain" (folder is not empty)`,
		`removal of "mixed" is blocked by local content that ncsync did not publish: "mixed/mine" and 1 more`,
		`removal of "mixed" waits for unresolved work: "mixed/ours" (waits for its own removal) and 1 more`,
		`removal of "held/f" waits for unresolved work: "held/f/pending" (directory scan, failed 2 times)`,
		`removal of "enc/f" is inside an encrypted or inaccessible scope that ncsync does not mirror: "enc"`,
	}
	if len(blocked.Blockers) != len(want) {
		t.Fatalf("%d blockers, want %d: %s", len(blocked.Blockers), len(want), blocked.Details())
	}
	for i, blocker := range blocked.Blockers {
		if got := blocker.describe(maxCauses, maxDetailPath); got != want[i] {
			t.Errorf("blocker %d = %s\nwant %s", i, got, want[i])
		}
	}
	if blocked.Primary() != BlockLocalContent {
		t.Errorf("Primary = %q, want local content", blocked.Primary())
	}
}

func TestPendingWorkIsDescribedWithItsTotals(t *testing.T) {
	var set blockerSet
	addWorkBlockers(&set, state.WorkSample{
		Total: 30, Excluded: 4,
		Items: []state.Work{
			{Path: "a/one", State: state.WorkContent, Attempts: 5},
			{Path: "b", State: state.WorkDirectoryScan, Attempts: 1},
			{Path: "", State: state.WorkDirectoryCheck},
			{Path: "enc", State: state.WorkExcluded},
		},
	})
	err := set.result()
	want := `reconciliation has unresolved work: waiting on "a/one" (download, failed 5 times), "b" (directory scan, failed once), the mirror root (directory check) and 23 more; ` +
		`encrypted or inaccessible scope that ncsync does not mirror: "enc" and 3 more`
	if err.Error() != want {
		t.Fatalf("Error =\n%s\nwant\n%s", err.Error(), want)
	}
}

// Stale deadlines must not leak into the decision about who is blocked.
func TestNoBlockersWhenEveryRemovalIsHeldByTime(t *testing.T) {
	repo := &deletionScopeRepository{candidates: []state.AbsenceCandidate{matureCandidate("later")}}
	reconciler := newDeletionScopeReconciler(t, repo, &recordingDeleter{})
	reconciler.now = func() time.Time { return time.Unix(1_800_000_000, 0) }
	if err := reconciler.applyConfirmedDeletions(context.Background()); err != nil {
		t.Fatalf("a removal still inside its hold reported %v", err)
	}
}
