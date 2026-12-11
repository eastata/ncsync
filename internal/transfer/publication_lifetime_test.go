package transfer

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"ncsync/internal/dav"
	"ncsync/internal/staging"
	"ncsync/internal/state"
)

type publicationLifetimeArtifact struct {
	store      *eligibilityStore
	closeErr   error
	closeCalls int
	closed     bool
}

func (a *publicationLifetimeArtifact) Ref() string { return "publication-lifetime" }

func (a *publicationLifetimeArtifact) Write(_ context.Context, data []byte) (int, error) {
	a.store.mu.Lock()
	a.store.artifacts[a.Ref()] = append(a.store.artifacts[a.Ref()], data...)
	a.store.mu.Unlock()
	return len(data), nil
}

func (*publicationLifetimeArtifact) Read([]byte) (int, error) { return 0, io.EOF }

func (a *publicationLifetimeArtifact) SyncCheckpoint(context.Context, []byte) error {
	a.store.event("sync")
	return nil
}

func (a *publicationLifetimeArtifact) Close() error {
	a.closeCalls++
	a.closed = true
	a.store.event("artifact-close")
	return a.closeErr
}

type publicationLifetimeStager struct {
	store    *eligibilityStore
	artifact *publicationLifetimeArtifact
	discards int
}

func (s *publicationLifetimeStager) Create(context.Context, staging.Owner, int64) (Artifact, error) {
	s.store.event("create")
	return s.artifact, nil
}

func (*publicationLifetimeStager) ResumeOwned(context.Context, staging.Owner, int64) (Artifact, error) {
	return nil, staging.ErrArtifact
}

func (s *publicationLifetimeStager) DiscardOwned(context.Context, string) error {
	s.discards++
	return nil
}

type publicationLifetimeBody struct {
	reader io.Reader
	store  *eligibilityStore
}

func (b *publicationLifetimeBody) Read(p []byte) (int, error) { return b.reader.Read(p) }

func (b *publicationLifetimeBody) Close() error {
	b.store.event("response-close")
	return nil
}

type publicationLifetimePublisher struct {
	store    *eligibilityStore
	artifact *publicationLifetimeArtifact
	err      error
	cancel   context.CancelFunc
	active   bool
}

func (p *publicationLifetimePublisher) PublishFile(ctx context.Context, _ state.Entry, _ string) error {
	p.store.event("publish")
	p.active = p.artifact.closeCalls == 0 && !p.artifact.closed
	if p.cancel != nil {
		p.cancel()
	}
	if p.err != nil {
		return p.err
	}
	return ctx.Err()
}

func TestTransferPublicationLifetime(t *testing.T) {
	publishErr := errors.New("publication failed")
	closeErr := errors.New("artifact close failed")
	for _, tc := range []struct {
		name         string
		publishErr   error
		closeErr     error
		cancelInCall bool
		wantPublish  error
		wantClose    error
	}{
		{name: "success"},
		{name: "successful publication and close error", closeErr: closeErr, wantClose: closeErr},
		{name: "publication and close errors", publishErr: publishErr, closeErr: closeErr, wantPublish: publishErr, wantClose: closeErr},
		{name: "cancellation and close error", closeErr: closeErr, cancelInCall: true, wantPublish: context.Canceled, wantClose: closeErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newEligibilityStore()
			admission := eligibilityAdmission(t)
			artifact := &publicationLifetimeArtifact{store: store, closeErr: tc.closeErr}
			stager := &publicationLifetimeStager{store: store, artifact: artifact}
			body := &publicationLifetimeBody{reader: strings.NewReader("hello"), store: store}
			client := &eligibilityClient{
				admission: admission,
				store:     store,
				responses: []*dav.DownloadResponse{eligibilityResponse(200, `"v1"`, 5, body)},
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			publisher := &publicationLifetimePublisher{store: store, artifact: artifact, err: tc.publishErr}
			if tc.cancelInCall {
				publisher.cancel = cancel
			}
			transferer, err := New(client, store, stager, publisher, Options{Admission: admission})
			if err != nil {
				t.Fatal(err)
			}
			err = transferer.Process(ctx, state.Entry{
				Path: "file", Kind: state.EntryFile, Validator: `"v1"`, RemoteSize: 5, RemoteSizeKnown: true,
			})
			if publisher.active != true {
				t.Errorf("artifact was not active throughout PublishFile")
			}
			if artifact.closeCalls != 1 || !artifact.closed {
				t.Errorf("artifact close calls=%d closed=%t, want exactly once", artifact.closeCalls, artifact.closed)
			}
			if stager.discards != 0 {
				t.Errorf("artifact discarded %d times after publication", stager.discards)
			}
			if tc.wantPublish == nil && tc.wantClose == nil {
				if err != nil {
					t.Fatalf("Process error = %v, want success", err)
				}
			} else {
				for _, wantErr := range []error{tc.wantPublish, tc.wantClose} {
					if wantErr != nil && !errors.Is(err, wantErr) {
						t.Errorf("Process error = %v, does not preserve expected cause %v", err, wantErr)
					}
				}
			}

			events := store.snapshot()
			positions := map[string]int{}
			for i, event := range events {
				if _, exists := positions[event]; !exists {
					positions[event] = i
				}
			}
			for _, event := range []string{"sync", "response-close", "publish", "artifact-close"} {
				if _, exists := positions[event]; !exists {
					t.Errorf("event %q missing from trace %v", event, events)
				}
			}
			if positions["sync"] >= positions["response-close"] ||
				positions["response-close"] >= positions["publish"] ||
				positions["publish"] >= positions["artifact-close"] {
				t.Errorf("sync/body close/publication/artifact close order is wrong: %v", events)
			}
			counts := map[string]int{}
			for _, event := range events {
				counts[event]++
			}
			if counts["response-close"] != 1 || counts["artifact-close"] != 1 || counts["publish"] != 1 {
				t.Errorf("response close/publication/artifact close counts are wrong: %v", events)
			}
		})
	}
}
