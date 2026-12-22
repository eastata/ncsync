package publisher

import (
	"errors"
	"testing"
)

// A refusal to delete or replace a directory that still holds content happens
// before any journal write or filesystem change, so nothing is uncertain. It
// must stay an ordinary, retryable refusal and must not latch the publisher,
// which the runtime treats as a recovery event that rebuilds the engine.
func TestNotEmptyRefusalDoesNotPausePublisher(t *testing.T) {
	for _, message := range []string{
		"unknown or unretired descendants block directory deletion",
		"unknown or unretired descendants block file replacement",
	} {
		publisher := &Publisher{replayed: true}
		err := error(&NotEmptyError{message: message})
		publisher.pauseOnError(&err)
		if !errors.Is(err, ErrNotEmpty) || errors.Is(err, ErrBlocked) {
			t.Fatalf("refusal %q became %v, want an ErrNotEmpty that is not ErrBlocked", message, err)
		}
		if err.Error() != message {
			t.Fatalf("refusal message = %q, want %q", err.Error(), message)
		}
		if readyErr := publisher.checkReady(); readyErr != nil {
			t.Fatalf("publisher after refusing %q is not ready: %v", message, readyErr)
		}
	}
}

// Every other mutation failure remains uncertain and still pauses the publisher.
func TestOtherMutationFailuresStillPausePublisher(t *testing.T) {
	cause := errors.New("rename failed")
	publisher := &Publisher{replayed: true}
	err := cause
	publisher.pauseOnError(&err)
	if !errors.Is(err, ErrBlocked) || !errors.Is(err, cause) {
		t.Fatalf("mutation failure became %v, want ErrBlocked wrapping the cause", err)
	}
	if readyErr := publisher.checkReady(); !errors.Is(readyErr, ErrBlocked) {
		t.Fatalf("publisher after an uncertain failure = %v, want ErrBlocked", readyErr)
	}
}
