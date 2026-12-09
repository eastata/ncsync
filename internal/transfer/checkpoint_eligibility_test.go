package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"ncsync/internal/dav"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
)

func TestCheckpointSourceIdentity(t *testing.T) {
	base := strings.Repeat("0123456789abcdef", sha256.Size/8)
	eligible := checkpointSourceIdentity(base, true)
	ineligible := checkpointSourceIdentity(base, false)

	const (
		wantEligible   = "87ea85f55a6736ab725f4ea9e415190b1dd36e330e434158db577b7def0e383e"
		wantIneligible = "fece2cc747d89384ca4d0e923a73fecc17b7163dee24fd25aeb364e9e256f99b"
	)
	if eligible != wantEligible {
		t.Fatalf("eligible checkpoint identity = %q, want %q", eligible, wantEligible)
	}
	if ineligible != wantIneligible {
		t.Fatalf("ineligible checkpoint identity = %q, want %q", ineligible, wantIneligible)
	}

	baseIdentity, err := sourceIdentity(state.Identity{
		MirrorID: "mirror-fixture", SourceURL: "https://cloud.example.test",
		Account: "alice", RemoteRoot: "/files/alice",
	}, "https://cloud.example.test/dav/root")
	if err != nil {
		t.Fatal(err)
	}
	legacy := baseIdentity
	eligible = checkpointSourceIdentity(baseIdentity, true)
	ineligible = checkpointSourceIdentity(baseIdentity, false)
	if legacy == eligible || legacy == ineligible || eligible == ineligible {
		t.Fatalf("source identity domains are not distinct: legacy=%q eligible=%q ineligible=%q", legacy, eligible, ineligible)
	}
	for name, identity := range map[string]string{
		"legacy": legacy, "eligible": eligible, "ineligible": ineligible,
	} {
		if len(identity) != sha256.Size*2 || identity != strings.ToLower(identity) {
			t.Errorf("%s identity is not 64-character lowercase hex: %q", name, identity)
		}
		if _, err := hex.DecodeString(identity); err != nil {
			t.Errorf("%s identity is not hex: %q", name, identity)
		}
	}

	original := state.Identity{
		MirrorID: "mirror-fixture", SourceURL: "https://cloud.example.test",
		Account: "alice", RemoteRoot: "/files/alice",
	}
	originalBase, err := sourceIdentity(original, "https://cloud.example.test/dav/root")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		identity state.Identity
		davRoot  string
	}{
		{"MirrorID", state.Identity{MirrorID: "mirror-other", SourceURL: original.SourceURL, Account: original.Account, RemoteRoot: original.RemoteRoot}, "https://cloud.example.test/dav/root"},
		{"SourceURL", state.Identity{MirrorID: original.MirrorID, SourceURL: "https://other.example.test", Account: original.Account, RemoteRoot: original.RemoteRoot}, "https://cloud.example.test/dav/root"},
		{"Account", state.Identity{MirrorID: original.MirrorID, SourceURL: original.SourceURL, Account: "bob", RemoteRoot: original.RemoteRoot}, "https://cloud.example.test/dav/root"},
		{"RemoteRoot", state.Identity{MirrorID: original.MirrorID, SourceURL: original.SourceURL, Account: original.Account, RemoteRoot: "/files/other"}, "https://cloud.example.test/dav/root"},
		{"DAVRoot", original, "https://cloud.example.test/dav/other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changedBase, err := sourceIdentity(tc.identity, tc.davRoot)
			if err != nil {
				t.Fatal(err)
			}
			if changedBase == originalBase {
				t.Fatalf("changing %s did not change the base source identity", tc.name)
			}
			for _, eligible := range []bool{false, true} {
				if got, want := checkpointSourceIdentity(changedBase, eligible), checkpointSourceIdentity(originalBase, eligible); got == want {
					t.Errorf("changing %s did not change eligible=%t checkpoint identity", tc.name, eligible)
				}
			}
		})
	}

	// Validators are deliberately absent from checkpointSourceIdentity's input:
	// none can supply a base digest or select either derivation domain.
	maximumLengthValidator := `"` + strings.Repeat("a", 4094) + `"`
	if len(maximumLengthValidator) != 4096 {
		t.Fatalf("maximum-length validator has %d bytes, want 4096 including quotes", len(maximumLengthValidator))
	}
	laterStrongETag := `"later-revision"`
	laterETagDigest := sha256.Sum256([]byte(laterStrongETag))
	rejectedMarker := "!ncsync-resume:sha256:" + hex.EncodeToString(laterETagDigest[:])
	markerHash := strings.TrimPrefix(rejectedMarker, "!ncsync-resume:sha256:")
	decodedMarkerHash, err := hex.DecodeString(markerHash)
	if err != nil || len(decodedMarkerHash) != sha256.Size || hex.EncodeToString(decodedMarkerHash) != markerHash ||
		!strings.HasPrefix(rejectedMarker, "!ncsync-resume:sha256:") || !equalDigest(decodedMarkerHash, laterETagDigest[:]) {
		t.Fatalf("rejected marker %q is not the lowercase SHA-256 marker for %q", rejectedMarker, laterStrongETag)
	}
	validators := []struct {
		name  string
		value string
	}{
		{"empty", ""},
		{"weak", `W/"weak-tag"`},
		{"maximum-length", maximumLengthValidator},
		{"rejected-marker-shaped", rejectedMarker},
	}
	for _, tc := range validators {
		t.Run("validator/"+tc.name, func(t *testing.T) {
			// The base is recalculated only from enrollment and DAV-root fields;
			// this untrusted observation value is not an input to either helper.
			gotBase, err := sourceIdentity(original, "https://cloud.example.test/dav/root")
			if err != nil {
				t.Fatal(err)
			}
			if gotBase != originalBase {
				t.Fatalf("validator %q changed the locally computed base: %q", tc.value, gotBase)
			}
			for _, eligible := range []bool{false, true} {
				want := checkpointSourceIdentity(originalBase, eligible)
				if got := checkpointSourceIdentity(gotBase, eligible); got != want {
					t.Fatalf("validator %q selected/overrode eligible=%t identity: got %q, want %q", tc.value, eligible, got, want)
				}
				if want == tc.value {
					t.Fatalf("validator %q aliases the locally derived eligible=%t identity", tc.value, eligible)
				}
			}
		})
	}
}

type eligibilityStore struct {
	mu        sync.Mutex
	identity  state.Identity
	checks    map[string]state.Checkpoint
	artifacts map[string][]byte
	next      int
	events    []string
}

func newEligibilityStore() *eligibilityStore {
	return &eligibilityStore{
		identity:  state.Identity{MirrorID: "eligibility-fixture", SourceURL: "https://example.test"},
		checks:    make(map[string]state.Checkpoint),
		artifacts: make(map[string][]byte),
	}
}

func (s *eligibilityStore) Identity() state.Identity { return s.identity }

func (s *eligibilityStore) GetCheckpoint(_ context.Context, path string) (state.Checkpoint, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	checkpoint, ok := s.checks[path]
	return checkpoint, ok, nil
}

func (s *eligibilityStore) event(value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, value)
}

func (s *eligibilityStore) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.events...)
}

type eligibilityStager struct {
	store       *eligibilityStore
	createErr   error
	creates     int
	resumes     int
	discards    int
	createOwner staging.Owner
}

func (s *eligibilityStager) Create(_ context.Context, owner staging.Owner, _ int64) (Artifact, error) {
	s.creates++
	s.store.event("create")
	s.createOwner = owner
	if s.createErr != nil {
		return nil, s.createErr
	}
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	s.store.next++
	ref := fmt.Sprintf("eligibility-%d", s.store.next)
	s.store.artifacts[ref] = nil
	s.store.checks[owner.Path] = state.Checkpoint{
		Path: owner.Path, SourceIdentity: owner.SourceIdentity, Validator: owner.Validator, ArtifactRef: ref,
	}
	return &eligibilityArtifact{store: s.store, path: owner.Path, ref: ref}, nil
}

func (s *eligibilityStager) ResumeOwned(_ context.Context, owner staging.Owner, _ int64) (Artifact, error) {
	s.resumes++
	s.store.event("resume")
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	checkpoint, ok := s.store.checks[owner.Path]
	if !ok || checkpoint.SourceIdentity != owner.SourceIdentity || checkpoint.Validator != owner.Validator {
		return nil, staging.ErrArtifact
	}
	ref := checkpoint.ArtifactRef
	return &eligibilityArtifact{
		store: s.store, path: owner.Path, ref: ref, reader: bytes.NewReader(s.store.artifacts[ref]),
	}, nil
}

func (s *eligibilityStager) DiscardOwned(_ context.Context, path string) error {
	s.discards++
	s.store.event("discard")
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	if checkpoint, ok := s.store.checks[path]; ok {
		delete(s.store.artifacts, checkpoint.ArtifactRef)
		delete(s.store.checks, path)
	}
	return nil
}

type eligibilityArtifact struct {
	store  *eligibilityStore
	path   string
	ref    string
	reader *bytes.Reader
}

func (a *eligibilityArtifact) Ref() string { return a.ref }

func (a *eligibilityArtifact) Write(_ context.Context, data []byte) (int, error) {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	a.store.artifacts[a.ref] = append(a.store.artifacts[a.ref], data...)
	return len(data), nil
}

func (a *eligibilityArtifact) Read(data []byte) (int, error) {
	if a.reader == nil {
		a.store.mu.Lock()
		prefix := append([]byte(nil), a.store.artifacts[a.ref]...)
		a.store.mu.Unlock()
		a.reader = bytes.NewReader(prefix)
	}
	return a.reader.Read(data)
}

func (a *eligibilityArtifact) SyncCheckpoint(_ context.Context, digest []byte) error {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	checkpoint := a.store.checks[a.path]
	checkpoint.Offset = int64(len(a.store.artifacts[a.ref]))
	checkpoint.Digest = append([]byte(nil), digest...)
	checkpoint.ArtifactRef = a.ref
	a.store.checks[a.path] = checkpoint
	return nil
}

func (a *eligibilityArtifact) Close() error { return nil }

type eligibilityClient struct {
	admission *resource.Admission
	store     *eligibilityStore
	responses []*dav.DownloadResponse
	requests  []dav.DownloadOptions
}

func (c *eligibilityClient) RootIdentity() string           { return "https://example.test/dav" }
func (c *eligibilityClient) Admission() *resource.Admission { return c.admission }
func (c *eligibilityClient) OpenDownload(_ context.Context, _ string, options dav.DownloadOptions) (*dav.DownloadResponse, error) {
	c.requests = append(c.requests, options)
	c.store.event(fmt.Sprintf("get:%d", options.Offset))
	if len(c.responses) == 0 {
		return nil, errors.New("no fixture response")
	}
	response := c.responses[0]
	c.responses = c.responses[1:]
	return response, nil
}

type eligibilityPublisher struct {
	store *eligibilityStore
	calls int
	err   error
	entry state.Entry
	data  []byte
}

func (p *eligibilityPublisher) PublishFile(_ context.Context, entry state.Entry, ref string) error {
	p.calls++
	p.entry = entry
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	checkpoint, exists := p.store.checks[entry.Path]
	if !exists || checkpoint.ArtifactRef != ref || checkpoint.Offset != entry.RemoteSize ||
		checkpoint.Validator != entry.Validator || !equalDigest(checkpoint.Digest, entry.Digest) {
		return fmt.Errorf("publication checkpoint does not match verified entry: checkpoint=%+v entry=%+v ref=%q", checkpoint, entry, ref)
	}
	p.data = append([]byte(nil), p.store.artifacts[ref]...)
	actual := sha256.Sum256(p.data)
	if int64(len(p.data)) != entry.RemoteSize || !equalDigest(actual[:], entry.Digest) {
		return fmt.Errorf("publication bytes do not match verified entry: size=%d want=%d", len(p.data), entry.RemoteSize)
	}
	return p.err
}

type failingBody struct {
	reader   io.Reader
	closeErr error
	closed   bool
}

func (b *failingBody) Read(data []byte) (int, error) { return b.reader.Read(data) }
func (b *failingBody) Close() error {
	b.closed = true
	return b.closeErr
}

func eligibilityAdmission(t *testing.T) *resource.Admission {
	t.Helper()
	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	return resource.NewAdmission(plan)
}

func eligibilityTransferer(t *testing.T, store *eligibilityStore, client *eligibilityClient, stager *eligibilityStager, publisher *eligibilityPublisher) *Transferer {
	t.Helper()
	transferer, err := New(client, store, stager, publisher, Options{Admission: client.admission})
	if err != nil {
		t.Fatal(err)
	}
	return transferer
}

func eligibilityResponse(status int, etag string, length int64, body io.ReadCloser) *dav.DownloadResponse {
	return &dav.DownloadResponse{StatusCode: status, ETag: etag, ContentLength: length, Body: body}
}

func TestTransferCheckpointEligibility(t *testing.T) {
	t.Run("durable eligible checkpoint reopens and validates range", func(t *testing.T) {
		store := newEligibilityStore()
		admission := eligibilityAdmission(t)
		firstBodyErr := errors.New("interrupted response")
		firstBody := &failingBody{reader: io.MultiReader(bytes.NewReader([]byte("he")), errorReader{firstBodyErr})}
		firstClient := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{
			eligibilityResponse(http.StatusOK, `"v1"`, 5, firstBody),
		}}
		firstStager := &eligibilityStager{store: store}
		entry := state.Entry{Path: "file", Kind: state.EntryFile, Validator: `"v1"`, RemoteSize: 5, RemoteSizeKnown: true}
		first := eligibilityTransferer(t, store, firstClient, firstStager, &eligibilityPublisher{store: store})
		if err := first.Process(context.Background(), entry); !errors.Is(err, firstBodyErr) {
			t.Fatalf("interrupted transfer error = %v, want wrapped read error", err)
		}
		checkpoint, ok, err := store.GetCheckpoint(context.Background(), entry.Path)
		if err != nil || !ok {
			t.Fatalf("checkpoint after interruption = %+v, exists=%t, err=%v", checkpoint, ok, err)
		}
		if want := checkpointSourceIdentity(first.sourceID, true); checkpoint.SourceIdentity != want ||
			checkpoint.Validator != entry.Validator || checkpoint.Offset != 2 {
			t.Fatalf("durable checkpoint = %+v, want eligible source, original validator and offset 2", checkpoint)
		}

		// A distinct client, stager and publisher simulate process reopen over the
		// same durable repository/artifact state.
		secondClient := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{
			func() *dav.DownloadResponse {
				response := eligibilityResponse(http.StatusPartialContent, `"v1"`, 3, io.NopCloser(strings.NewReader("llo")))
				response.ContentRange = &dav.ContentRange{Start: 2, End: 4, Total: 5}
				return response
			}(),
		}}
		secondStager := &eligibilityStager{store: store}
		publisher := &eligibilityPublisher{store: store}
		second := eligibilityTransferer(t, store, secondClient, secondStager, publisher)
		if err := second.Process(context.Background(), entry); err != nil {
			t.Fatal(err)
		}
		if len(secondClient.requests) != 1 || secondClient.requests[0].Offset != 2 ||
			secondStager.resumes != 1 || !bytes.Equal(publisher.data, []byte("hello")) ||
			publisher.entry.Validator != entry.Validator {
			t.Fatalf("reopen request=%+v resumes=%d published=%q entry validator=%q", secondClient.requests, secondStager.resumes, publisher.data, publisher.entry.Validator)
		}
	})

	// These fake-publisher failures model a completed SyncCheckpoint followed by
	// failed publication; they retain fixture state without simulating a crash.
	for _, tc := range []struct {
		name      string
		entry     state.Entry
		firstETag string
	}{
		{name: "unknown size then known strong", entry: state.Entry{RemoteSize: 0, RemoteSizeKnown: false}, firstETag: `"v1"`},
		{name: "known size missing response etag then known strong", entry: state.Entry{RemoteSize: 5, RemoteSizeKnown: true}, firstETag: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newEligibilityStore()
			admission := eligibilityAdmission(t)
			publishErr := errors.New("injected publisher failure")
			firstClient := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{
				eligibilityResponse(http.StatusOK, tc.firstETag, 5, io.NopCloser(strings.NewReader("OLD!!"))),
			}}
			firstStager := &eligibilityStager{store: store}
			entry := state.Entry{Path: "file", Kind: state.EntryFile, Validator: `"v1"`, RemoteSize: tc.entry.RemoteSize, RemoteSizeKnown: tc.entry.RemoteSizeKnown}
			firstPublisher := &eligibilityPublisher{store: store, err: publishErr}
			first := eligibilityTransferer(t, store, firstClient, firstStager, firstPublisher)
			if err := first.Process(context.Background(), entry); !errors.Is(err, publishErr) {
				t.Fatalf("first transfer error = %v, want injected publisher error", err)
			}
			checkpoint, exists, err := store.GetCheckpoint(context.Background(), entry.Path)
			if err != nil || !exists {
				t.Fatalf("ineligible completed transfer checkpoint = %+v exists=%t err=%v", checkpoint, exists, err)
			}
			if firstStager.createOwner.SourceIdentity != checkpointSourceIdentity(first.sourceID, false) ||
				checkpoint.SourceIdentity != checkpointSourceIdentity(first.sourceID, false) ||
				checkpoint.Offset != 5 || checkpoint.Validator != entry.Validator {
				t.Fatalf("retained ineligible checkpoint=%+v owner=%+v", checkpoint, firstStager.createOwner)
			}
			store.mu.Lock()
			store.events = nil
			store.mu.Unlock()

			nextClient := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{
				eligibilityResponse(http.StatusOK, `"v1"`, 10, io.NopCloser(strings.NewReader("NEWVERSION"))),
			}}
			nextStager := &eligibilityStager{store: store}
			publisher := &eligibilityPublisher{store: store}
			next := eligibilityTransferer(t, store, nextClient, nextStager, publisher)
			entry.RemoteSize, entry.RemoteSizeKnown = 10, true
			if err := next.Process(context.Background(), entry); err != nil {
				t.Fatal(err)
			}
			events := store.snapshot()
			if len(nextClient.requests) != 1 || nextClient.requests[0].Offset != 0 ||
				nextStager.createOwner.SourceIdentity != checkpointSourceIdentity(next.sourceID, true) ||
				nextStager.resumes != 0 || nextStager.discards != 1 ||
				!bytes.Equal(publisher.data, []byte("NEWVERSION")) || publisher.entry.Validator != `"v1"` {
				t.Fatalf("known strong retry request=%+v owner=%+v resumes=%d discards=%d bytes=%q validator=%q events=%v", nextClient.requests, nextStager.createOwner, nextStager.resumes, nextStager.discards, publisher.data, publisher.entry.Validator, events)
			}
			discardAt, getAt := -1, -1
			for i, event := range events {
				if event == "discard" && discardAt < 0 {
					discardAt = i
				}
				if strings.HasPrefix(event, "get:") {
					getAt = i
					break
				}
			}
			if discardAt < 0 || getAt < 0 || discardAt >= getAt {
				t.Fatalf("ineligible checkpoint was not discarded before GET: %v", events)
			}
		})
	}

	t.Run("ignored range discards before fresh revalidation", func(t *testing.T) {
		store := newEligibilityStore()
		admission := eligibilityAdmission(t)
		entry := state.Entry{Path: "file", Kind: state.EntryFile, Validator: `"v1"`, RemoteSize: 6, RemoteSizeKnown: true}
		seedClient := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{
			eligibilityResponse(http.StatusOK, `"v1"`, 6, &failingBody{reader: io.MultiReader(bytes.NewReader([]byte("OLD")), errorReader{io.ErrUnexpectedEOF})}),
		}}
		if err := eligibilityTransferer(t, store, seedClient, &eligibilityStager{store: store}, &eligibilityPublisher{store: store}).Process(context.Background(), entry); err == nil {
			t.Fatal("seed transfer unexpectedly completed")
		}
		store.events = nil
		ignored := eligibilityResponse(http.StatusOK, `"v1"`, 6, io.NopCloser(strings.NewReader("OLDNEW")))
		fresh := eligibilityResponse(http.StatusOK, `"v1"`, 6, io.NopCloser(strings.NewReader("NEWNEW")))
		client := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{ignored, fresh}}
		stager := &eligibilityStager{store: store}
		publisher := &eligibilityPublisher{store: store}
		if err := eligibilityTransferer(t, store, client, stager, publisher).Process(context.Background(), entry); err != nil {
			t.Fatal(err)
		}
		if len(client.requests) != 2 || client.requests[0].Offset != 3 || client.requests[1].Offset != 0 || stager.creates != 1 {
			t.Fatalf("ignored-range requests = %+v creates=%d", client.requests, stager.creates)
		}
		events := store.snapshot()
		discardAt, secondGetAt := -1, -1
		gets := 0
		for i, event := range events {
			if event == "discard" {
				discardAt = i
			}
			if strings.HasPrefix(event, "get:") {
				gets++
				if gets == 2 {
					secondGetAt = i
				}
			}
		}
		if discardAt < 0 || secondGetAt < 0 || discardAt >= secondGetAt || !bytes.Equal(publisher.data, []byte("NEWNEW")) {
			t.Fatalf("events=%v discarded-at=%d second-get-at=%d published=%q", events, discardAt, secondGetAt, publisher.data)
		}
	})

	t.Run("invalid fresh revalidation after ignored range closes both responses without create", func(t *testing.T) {
		store := newEligibilityStore()
		admission := eligibilityAdmission(t)
		entry := state.Entry{Path: "file", Kind: state.EntryFile, Validator: `"v1"`, RemoteSize: 6, RemoteSizeKnown: true}
		seedClient := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{
			eligibilityResponse(http.StatusOK, `"v1"`, 6, &failingBody{reader: io.MultiReader(bytes.NewReader([]byte("OLD")), errorReader{io.ErrUnexpectedEOF})}),
		}}
		if err := eligibilityTransferer(t, store, seedClient, &eligibilityStager{store: store}, &eligibilityPublisher{store: store}).Process(context.Background(), entry); err == nil {
			t.Fatal("seed transfer unexpectedly completed")
		}

		ignoredBody := &failingBody{reader: strings.NewReader("OLDNEW")}
		invalidFreshBody := &failingBody{reader: strings.NewReader("NEWNEW")}
		ignored := eligibilityResponse(http.StatusOK, `"v1"`, 6, ignoredBody)
		invalidFresh := eligibilityResponse(http.StatusOK, `"other"`, 6, invalidFreshBody)
		client := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{ignored, invalidFresh}}
		stager := &eligibilityStager{store: store}
		publisher := &eligibilityPublisher{store: store}
		err := eligibilityTransferer(t, store, client, stager, publisher).Process(context.Background(), entry)
		if err == nil || !ignoredBody.closed || !invalidFreshBody.closed || stager.creates != 0 ||
			publisher.calls != 0 || len(client.requests) != 2 || client.requests[0].Offset != 3 ||
			client.requests[1].Offset != 0 {
			t.Fatalf("error=%v ignored-closed=%t fresh-closed=%t creates=%d publishes=%d requests=%+v",
				err, ignoredBody.closed, invalidFreshBody.closed, stager.creates, publisher.calls, client.requests)
		}
	})

	t.Run("failed create closes validated response and preserves both errors", func(t *testing.T) {
		store := newEligibilityStore()
		admission := eligibilityAdmission(t)
		createErr, closeErr := errors.New("create failed"), errors.New("response close failed")
		body := &failingBody{reader: strings.NewReader("hello"), closeErr: closeErr}
		client := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{
			eligibilityResponse(http.StatusOK, `"v1"`, 5, body),
		}}
		stager := &eligibilityStager{store: store, createErr: createErr}
		err := eligibilityTransferer(t, store, client, stager, &eligibilityPublisher{store: store}).Process(context.Background(),
			state.Entry{Path: "file", Kind: state.EntryFile, Validator: `"v1"`, RemoteSize: 5, RemoteSizeKnown: true})
		if !errors.Is(err, createErr) || !errors.Is(err, closeErr) || !body.closed || stager.creates != 1 {
			t.Fatalf("Process error=%v body-closed=%t creates=%d", err, body.closed, stager.creates)
		}
	})

	t.Run("invalid framing closes response before any create", func(t *testing.T) {
		store := newEligibilityStore()
		admission := eligibilityAdmission(t)
		body := &failingBody{reader: strings.NewReader("hello")}
		client := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{
			eligibilityResponse(http.StatusOK, `"v1"`, 4, body),
		}}
		stager := &eligibilityStager{store: store}
		err := eligibilityTransferer(t, store, client, stager, &eligibilityPublisher{store: store}).Process(context.Background(),
			state.Entry{Path: "file", Kind: state.EntryFile, Validator: `"v1"`, RemoteSize: 5, RemoteSizeKnown: true})
		if err == nil || !body.closed || stager.creates != 0 {
			t.Fatalf("Process error=%v body-closed=%t creates=%d", err, body.closed, stager.creates)
		}
	})

	t.Run("legacy marker zero and complete checkpoints are discarded before GET", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			source    func(string) string
			offset    int64
			validator string
		}{
			{name: "legacy marker adversary", source: func(base string) string { return base }, offset: 3, validator: "!ncsync-resume:sha256:" + func() string { sum := sha256.Sum256([]byte(`"later"`)); return hex.EncodeToString(sum[:]) }()},
			{name: "ineligible identity", source: func(base string) string { return checkpointSourceIdentity(base, false) }, offset: 2, validator: `"later"`},
			{name: "zero offset", source: func(base string) string { return checkpointSourceIdentity(base, true) }, offset: 0, validator: `"later"`},
			{name: "complete offset", source: func(base string) string { return checkpointSourceIdentity(base, true) }, offset: 10, validator: `"later"`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				store := newEligibilityStore()
				admission := eligibilityAdmission(t)
				entry := state.Entry{Path: "file", Kind: state.EntryFile, Validator: `"later"`, RemoteSize: 10, RemoteSizeKnown: true}
				base, err := sourceIdentity(store.identity, "https://example.test/dav")
				if err != nil {
					t.Fatal(err)
				}
				prefix := map[string]string{
					"legacy marker adversary": "OLD",
					"ineligible identity":     "OL",
					"zero offset":             "",
					"complete offset":         "OLDVERSION",
				}[tc.name]
				store.artifacts["stale"] = []byte(prefix)
				store.checks[entry.Path] = state.Checkpoint{
					Path: entry.Path, SourceIdentity: tc.source(base), Validator: tc.validator,
					Offset: tc.offset, ArtifactRef: "stale",
				}
				client := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{
					eligibilityResponse(http.StatusOK, `"later"`, 10, io.NopCloser(strings.NewReader("NEWVERSION"))),
				}}
				stager := &eligibilityStager{store: store}
				publisher := &eligibilityPublisher{store: store}
				transferer := eligibilityTransferer(t, store, client, stager, publisher)
				if err := transferer.Process(context.Background(), entry); err != nil {
					t.Fatal(err)
				}
				events := store.snapshot()
				if len(client.requests) != 1 || client.requests[0].Offset != 0 || stager.resumes != 0 ||
					stager.discards != 1 || !bytes.Equal(publisher.data, []byte("NEWVERSION")) {
					t.Fatalf("requests=%+v resumes=%d discards=%d bytes=%q events=%v", client.requests, stager.resumes, stager.discards, publisher.data, events)
				}
				if tc.name == "legacy marker adversary" {
					if len(events) < 2 || events[0] != "discard" || events[1] != "get:0" {
						t.Fatalf("legacy adversary was not discarded before zero-offset GET: %v", events)
					}
					if bytes.Contains(publisher.data, []byte("OLD")) {
						t.Fatalf("published bytes mix stale prefix and new response: %q", publisher.data)
					}
				}
			})
		}
	})
}

type errorReader struct{ err error }

func (r errorReader) Read([]byte) (int, error) { return 0, r.err }
