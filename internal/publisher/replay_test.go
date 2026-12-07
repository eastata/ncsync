package publisher

import (
	"context"
	"errors"
	"testing"

	"ncsync/internal/state"
)

type replayRepository struct {
	repository
	err error
}

func (r *replayRepository) IntentsPage(context.Context, int, state.IntentCursor, int) ([]state.Intent, error) {
	return nil, r.err
}

func TestPublicationBlockedUntilReplaySucceeds(t *testing.T) {
	failure := errors.New("repository unavailable")
	repo := &replayRepository{err: failure}
	publisher := &Publisher{repo: repo}
	entry := state.Entry{Path: "file", Kind: state.EntryFile}
	if err := publisher.PublishFile(context.Background(), entry, ""); !errors.Is(err, ErrNeedsReplay) {
		t.Fatalf("publication before replay: %v", err)
	}
	if err := publisher.Replay(context.Background()); !errors.Is(err, failure) {
		t.Fatalf("replay failure = %v", err)
	}
	if err := publisher.PublishFile(context.Background(), entry, ""); !errors.Is(err, ErrBlocked) {
		t.Fatalf("publication after failed replay: %v", err)
	}
	repo.err = nil
	if err := publisher.Replay(context.Background()); err != nil {
		t.Fatalf("replay after recovery: %v", err)
	}
	if err := publisher.checkReady(); err != nil {
		t.Fatalf("publisher remains blocked after replay: %v", err)
	}
}
