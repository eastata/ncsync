package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"testing"

	"ncsync/internal/dav"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
)

type resumeRepo struct {
	checkpoint state.Checkpoint
}

func (r *resumeRepo) Identity() state.Identity { return state.Identity{MirrorID: "fixture"} }
func (r *resumeRepo) GetCheckpoint(context.Context, string) (state.Checkpoint, bool, error) {
	return r.checkpoint, true, nil
}

type resumeClient struct {
	admission *resource.Admission
	requests  []dav.DownloadOptions
	response  func(dav.DownloadOptions) *dav.DownloadResponse
}

func (c *resumeClient) RootIdentity() string           { return "https://example.test/dav" }
func (c *resumeClient) Admission() *resource.Admission { return c.admission }
func (c *resumeClient) OpenDownload(_ context.Context, _ string, options dav.DownloadOptions) (*dav.DownloadResponse, error) {
	c.requests = append(c.requests, options)
	return c.response(options), nil
}

type resumeArtifact struct {
	bytes.Buffer
	reader *bytes.Reader
}

func (a *resumeArtifact) Ref() string { return "fixture-artifact" }
func (a *resumeArtifact) Write(_ context.Context, p []byte) (int, error) {
	return a.Buffer.Write(p)
}
func (a *resumeArtifact) Read(p []byte) (int, error)                   { return a.reader.Read(p) }
func (a *resumeArtifact) SyncCheckpoint(context.Context, []byte) error { return nil }
func (a *resumeArtifact) Close() error                                 { return nil }

type resumeStager struct {
	prefix   string
	resumes  int
	creates  int
	discards int
}

func (s *resumeStager) Create(context.Context, staging.Owner, int64) (Artifact, error) {
	s.creates++
	return &resumeArtifact{reader: bytes.NewReader(nil)}, nil
}
func (s *resumeStager) ResumeOwned(context.Context, staging.Owner, int64) (Artifact, error) {
	s.resumes++
	a := &resumeArtifact{reader: bytes.NewReader([]byte(s.prefix))}
	_, _ = a.WriteString(s.prefix)
	return a, nil
}
func (s *resumeStager) DiscardOwned(context.Context, string) error { s.discards++; return nil }

type resumePublisher struct {
	calls int
	entry state.Entry
}

func (p *resumePublisher) PublishFile(_ context.Context, entry state.Entry, _ string) error {
	p.calls++
	p.entry = entry
	return nil
}

func TestResumeRequiresMatchingSourceVersionAndValidRange(t *testing.T) {
	for _, tc := range []struct {
		name, validator                    string
		wrongSource, badRange              bool
		wantResume, wantDiscard, wantError bool
	}{
		{name: "verified range", validator: `"v1"`, wantResume: true},
		{name: "weak validator restarts", validator: `W/"v1"`, wantDiscard: true},
		{name: "changed source restarts", validator: `"v1"`, wrongSource: true, wantDiscard: true},
		{name: "invalid range rejected", validator: `"v1"`, badRange: true, wantResume: true, wantDiscard: true, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1})
			if err != nil {
				t.Fatal(err)
			}
			admission := resource.NewAdmission(plan)
			client := &resumeClient{admission: admission}
			client.response = func(options dav.DownloadOptions) *dav.DownloadResponse {
				body, status := "hello", http.StatusOK
				response := &dav.DownloadResponse{ETag: `"v1"`, ContentLength: 5}
				if options.Offset > 0 {
					body, status = "llo", http.StatusPartialContent
					response.ContentLength = 3
					response.ContentRange = &dav.ContentRange{Start: 2, End: 4, Total: 5}
					if tc.badRange {
						response.ContentRange.Start = 1
					}
				}
				response.StatusCode = status
				response.Body = io.NopCloser(bytes.NewBufferString(body))
				return response
			}
			repo, stager, publisher := &resumeRepo{}, &resumeStager{prefix: "he"}, &resumePublisher{}
			transferer, err := New(client, repo, stager, publisher, Options{Admission: admission})
			if err != nil {
				t.Fatal(err)
			}
			repo.checkpoint = state.Checkpoint{Path: "file", SourceIdentity: checkpointSourceIdentity(transferer.sourceID, true), Validator: tc.validator, Offset: 2}
			if tc.wrongSource {
				repo.checkpoint.SourceIdentity = "other"
			}
			entry := state.Entry{Path: "file", Kind: state.EntryFile, Validator: tc.validator, RemoteSize: 5, RemoteSizeKnown: true}
			err = transferer.Process(context.Background(), entry)
			if (err != nil) != tc.wantError {
				t.Fatalf("Process error = %v", err)
			}
			if (stager.resumes > 0) != tc.wantResume || (stager.discards > 0) != tc.wantDiscard {
				t.Fatalf("resume=%d discard=%d", stager.resumes, stager.discards)
			}
			if tc.wantResume && (len(client.requests) != 1 || client.requests[0].Offset != 2) {
				t.Fatalf("resume requests = %+v", client.requests)
			}
			if !tc.wantResume && (len(client.requests) != 1 || client.requests[0].Offset != 0) {
				t.Fatalf("fresh requests = %+v", client.requests)
			}
			digest := sha256.Sum256([]byte("hello"))
			if !tc.wantError && (publisher.calls != 1 || !bytes.Equal(publisher.entry.Digest, digest[:])) {
				t.Fatalf("publication = %+v calls=%d", publisher.entry, publisher.calls)
			}
			if tc.wantError && publisher.calls != 0 {
				t.Fatal("invalid data was published")
			}
		})
	}
}
