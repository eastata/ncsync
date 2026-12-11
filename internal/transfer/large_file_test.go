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
	"syscall"
	"testing"

	"ncsync/internal/dav"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
)

func TestTransferLargeFileBounds(t *testing.T) {
	const twoTo32 = int64(1 << 32)
	boundaries := []int64{twoTo32 - 1, twoTo32, twoTo32 + 1, 41690460664, maxInt64 - 1, maxInt64}
	for _, position := range boundaries {
		t.Run(fmt.Sprint(position), func(t *testing.T) {
			size, err := transferReadSize(transferBufferBytes, position, 0, false)
			if err != nil {
				t.Fatal(err)
			}
			remaining := maxInt64 - position
			want := transferBufferBytes
			if remaining < int64(want) {
				want = int(remaining) + 1
			}
			if size != want || size <= 0 || size > transferBufferBytes {
				t.Fatalf("unknown-size read request = %d, want bounded %d", size, want)
			}
			if _, err := checkedTransferPosition(position, size, 0, false); (position >= maxInt64-1) != (err != nil) {
				t.Fatalf("advancing position %d by %d returned err %v", position, size, err)
			}
			if due := checkpointDue(position, 0); due != (position >= checkpointBytes) {
				t.Fatalf("checkpoint due at %d = %t", position, due)
			}
			if knownSize, err := transferReadSize(transferBufferBytes, position, position, true); err != nil || knownSize != 1 {
				t.Fatalf("known terminal probe at %d = %d, err %v; want one byte", position, knownSize, err)
			}
			if _, err := checkedTransferPosition(position, 0, position, true); err != nil {
				t.Fatalf("zero-byte known position check at %d failed: %v", position, err)
			}
			if _, err := checkedTransferPosition(position, 1, position, true); err == nil {
				t.Fatalf("known overrun at boundary %d was accepted", position)
			}
		})
	}

	if got, err := transferReadSize(transferBufferBytes, maxInt64-1, maxInt64, true); err != nil || got != 2 {
		t.Fatalf("known MaxInt64 boundary request = %d, err %v; want 2", got, err)
	}
	if got, err := transferReadSize(transferBufferBytes, maxInt64, maxInt64, true); err != nil || got != 1 {
		t.Fatalf("known MaxInt64 terminal probe = %d, err %v; want 1", got, err)
	}
	if _, err := checkedTransferPosition(maxInt64-1, 2, maxInt64, true); err == nil {
		t.Fatal("known response overrun at MaxInt64 was accepted")
	}
	if _, err := checkedTransferPosition(maxInt64, 1, 0, false); err == nil {
		t.Fatal("unknown response overflow at MaxInt64 was accepted")
	}
	if !checkpointDue(checkpointBytes, 0) || !checkpointDue(2*checkpointBytes, checkpointBytes) ||
		checkpointDue(2*checkpointBytes-1, checkpointBytes) ||
		!checkpointDue(maxInt64, maxInt64-checkpointBytes) ||
		checkpointDue(maxInt64, maxInt64-checkpointBytes+1) {
		t.Fatal("checkpoint interval is not based on a safe position difference")
	}

	for _, tc := range []struct {
		name string
		call func() error
	}{
		{name: "read size rejects negative position", call: func() error {
			_, err := transferReadSize(transferBufferBytes, -1, 0, false)
			return err
		}},
		{name: "read size rejects negative known limit", call: func() error {
			_, err := transferReadSize(transferBufferBytes, 0, -1, true)
			return err
		}},
		{name: "read size rejects position above limit", call: func() error {
			_, err := transferReadSize(transferBufferBytes, 2, 1, true)
			return err
		}},
		{name: "read size rejects zero buffer", call: func() error {
			_, err := transferReadSize(0, 0, 0, false)
			return err
		}},
		{name: "read size rejects negative buffer", call: func() error {
			_, err := transferReadSize(-1, 0, 0, false)
			return err
		}},
		{name: "position rejects negative position", call: func() error {
			_, err := checkedTransferPosition(-1, 0, 0, false)
			return err
		}},
		{name: "position rejects negative count", call: func() error {
			_, err := checkedTransferPosition(0, -1, 0, false)
			return err
		}},
		{name: "position rejects negative known limit", call: func() error {
			_, err := checkedTransferPosition(0, 0, -1, true)
			return err
		}},
		{name: "position rejects position above limit", call: func() error {
			_, err := checkedTransferPosition(2, 0, 1, true)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); err == nil {
				t.Fatal("invalid arithmetic input was accepted")
			}
		})
	}

	t.Run("negative listed size rejected before GET or staging", func(t *testing.T) {
		plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1})
		if err != nil {
			t.Fatal(err)
		}
		admission := resource.NewAdmission(plan)
		client := &streamClient{admission: admission, response: &dav.DownloadResponse{
			StatusCode: http.StatusOK, Body: &observedBody{reader: bytes.NewReader(nil)},
		}}
		stager, publisher := &streamStager{}, &streamPublisher{}
		transferer, err := New(client, streamRepo{}, stager, publisher, Options{Admission: admission})
		if err != nil {
			t.Fatal(err)
		}
		entry := state.Entry{Path: "negative", Kind: state.EntryFile, RemoteSize: -1, RemoteSizeKnown: true}
		if err := transferer.Process(context.Background(), entry); err == nil {
			t.Fatal("negative listed size was accepted")
		}
		if client.calls != 0 || stager.creates != 0 || publisher.calls != 0 {
			t.Fatalf("negative size reached GET/create/publish: gets=%d creates=%d publishes=%d",
				client.calls, stager.creates, publisher.calls)
		}
	})

	for _, tc := range []struct {
		name        string
		entry       state.Entry
		contentSize int64
	}{
		{
			name:        "large listed size",
			entry:       state.Entry{Path: "listed", Kind: state.EntryFile, RemoteSize: twoTo32 + 1, RemoteSizeKnown: true},
			contentSize: twoTo32 + 1,
		},
		{
			name:        "large response header",
			entry:       state.Entry{Path: "header", Kind: state.EntryFile},
			contentSize: twoTo32 + 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &observedBody{reader: bytes.NewReader(nil)}
			response := &dav.DownloadResponse{
				StatusCode: http.StatusOK, ContentLength: tc.contentSize, Body: body,
			}
			transferer, stager, publisher := newStreamTransferer(t, response)
			err := transferer.Process(context.Background(), tc.entry)
			if err == nil || stager.creates != 1 || body.reads == 0 || publisher.calls != 0 {
				t.Fatalf("Process err=%v creates=%d reads=%d publishes=%d", err, stager.creates, body.reads, publisher.calls)
			}
			if tc.entry.RemoteSizeKnown && stager.size != tc.entry.RemoteSize {
				t.Fatalf("staging reservation = %d, want large listed size %d", stager.size, tc.entry.RemoteSize)
			}
		})
	}
}

func TestTransferStreamIntegrity(t *testing.T) {
	for _, tc := range []struct {
		name        string
		entry       state.Entry
		contentLen  int64
		body        string
		etag        string
		wantSuccess bool
	}{
		{name: "known exact", entry: state.Entry{RemoteSize: 5, RemoteSizeKnown: true}, contentLen: 5, body: "hello", etag: `"v1"`, wantSuccess: true},
		{name: "header exact", entry: state.Entry{}, contentLen: 5, body: "hello", etag: `"v1"`, wantSuccess: true},
		{name: "unknown exact", entry: state.Entry{}, contentLen: -1, body: "hello", etag: `"v1"`, wantSuccess: true},
		{name: "known short", entry: state.Entry{RemoteSize: 6, RemoteSizeKnown: true}, contentLen: 6, body: "hello", etag: `"v1"`},
		{name: "header overlong", entry: state.Entry{}, contentLen: 4, body: "hello", etag: `"v1"`},
		{name: "known overlong", entry: state.Entry{RemoteSize: 4, RemoteSizeKnown: true}, contentLen: -1, body: "hello", etag: `"v1"`},
		{name: "checksum mismatch", entry: state.Entry{RemoteSize: 5, RemoteSizeKnown: true, RemoteChecksum: "SHA256:" + hex.EncodeToString(make([]byte, sha256.Size))}, contentLen: 5, body: "hello", etag: `"v1"`},
		{name: "etag mismatch", entry: state.Entry{RemoteSize: 5, RemoteSizeKnown: true, Validator: `"v1"`}, contentLen: 5, body: "hello", etag: `"other"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.entry.Path = tc.name
			tc.entry.Kind = state.EntryFile
			response := &dav.DownloadResponse{
				StatusCode: http.StatusOK, ETag: tc.etag, ContentLength: tc.contentLen,
				Body: &observedBody{reader: bytes.NewBufferString(tc.body)},
			}
			transferer, _, publisher := newStreamTransferer(t, response)
			err := transferer.Process(context.Background(), tc.entry)
			if (err == nil) != tc.wantSuccess {
				t.Fatalf("Process error = %v, success=%t", err, tc.wantSuccess)
			}
			if tc.wantSuccess && publisher.calls != 1 {
				t.Fatalf("successful body published %d times", publisher.calls)
			}
			if !tc.wantSuccess && publisher.calls != 0 {
				t.Fatalf("invalid body was published %d times", publisher.calls)
			}
		})
	}

	t.Run("cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		body := &cancelAfterReadBody{reader: bytes.NewBufferString("hello"), cancel: cancel}
		response := &dav.DownloadResponse{StatusCode: http.StatusOK, ETag: `W/"weak"`, ContentLength: -1, Body: body}
		transferer, stager, publisher := newStreamTransferer(t, response)
		entry := state.Entry{Path: "cancel", Kind: state.EntryFile, Validator: `W/"weak"`}
		if err := transferer.Process(ctx, entry); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled transfer error = %v", err)
		}
		if publisher.calls != 0 || stager.discards != 1 {
			t.Fatalf("canceled transfer publishes=%d discards=%d", publisher.calls, stager.discards)
		}
	})

	t.Run("range rejection", func(t *testing.T) {
		store := newEligibilityStore()
		admission := eligibilityAdmission(t)
		body := &failingBody{reader: bytes.NewBufferString("llo")}
		response := eligibilityResponse(http.StatusPartialContent, `"v1"`, 3, body)
		response.ContentRange = &dav.ContentRange{Start: 1, End: 4, Total: 5}
		client := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{response}}
		stager := &eligibilityStager{store: store}
		publisher := &eligibilityPublisher{store: store}
		transferer := eligibilityTransferer(t, store, client, stager, publisher)
		store.artifacts["seed"] = []byte("he")
		store.checks["range"] = state.Checkpoint{
			Path: "range", SourceIdentity: checkpointSourceIdentity(transferer.sourceID, true),
			Validator: `"v1"`, Offset: 2, ArtifactRef: "seed",
		}
		entry := state.Entry{Path: "range", Kind: state.EntryFile, Validator: `"v1"`, RemoteSize: 5, RemoteSizeKnown: true}
		if err := transferer.Process(context.Background(), entry); err == nil {
			t.Fatal("invalid range response was accepted")
		}
		if stager.resumes != 1 || stager.discards != 1 || publisher.calls != 0 ||
			len(client.requests) != 1 || client.requests[0].Offset != 2 || !body.closed {
			t.Fatalf("range rejection resumes=%d discards=%d publishes=%d requests=%+v body-closed=%t",
				stager.resumes, stager.discards, publisher.calls, client.requests, body.closed)
		}
	})

	t.Run("ignored range restarts from zero", func(t *testing.T) {
		store := newEligibilityStore()
		admission := eligibilityAdmission(t)
		ignoredBody := &failingBody{reader: bytes.NewBufferString("OLDNEW")}
		freshBody := &failingBody{reader: bytes.NewBufferString("NEWNEW")}
		client := &eligibilityClient{admission: admission, store: store, responses: []*dav.DownloadResponse{
			eligibilityResponse(http.StatusOK, `"v1"`, 6, ignoredBody),
			eligibilityResponse(http.StatusOK, `"v1"`, 6, freshBody),
		}}
		stager := &eligibilityStager{store: store}
		publisher := &eligibilityPublisher{store: store}
		transferer := eligibilityTransferer(t, store, client, stager, publisher)
		store.artifacts["seed"] = []byte("OLD")
		store.checks["restart"] = state.Checkpoint{
			Path: "restart", SourceIdentity: checkpointSourceIdentity(transferer.sourceID, true),
			Validator: `"v1"`, Offset: 3, ArtifactRef: "seed",
		}
		entry := state.Entry{Path: "restart", Kind: state.EntryFile, Validator: `"v1"`, RemoteSize: 6, RemoteSizeKnown: true}
		if err := transferer.Process(context.Background(), entry); err != nil {
			t.Fatal(err)
		}
		if len(client.requests) != 2 || client.requests[0].Offset != 3 || client.requests[1].Offset != 0 ||
			stager.discards != 1 || stager.creates != 1 || publisher.calls != 1 ||
			!bytes.Equal(publisher.data, []byte("NEWNEW")) || !ignoredBody.closed || !freshBody.closed {
			t.Fatalf("ignored range requests=%+v discards=%d creates=%d publishes=%d data=%q bodies-closed=%t/%t",
				client.requests, stager.discards, stager.creates, publisher.calls, publisher.data, ignoredBody.closed, freshBody.closed)
		}
	})

	for _, tc := range []struct {
		name        string
		writeErr    error
		syncErr     error
		closeErr    error
		responseErr error
	}{
		{name: "write failure", writeErr: errors.New("write failed")},
		{name: "sync failure", syncErr: errors.New("sync failed")},
		{name: "artifact close failure", closeErr: errors.New("artifact close failed")},
		{name: "response close failure", responseErr: errors.New("response close failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &observedBody{reader: bytes.NewBufferString("hello"), closeErr: tc.responseErr}
			response := &dav.DownloadResponse{StatusCode: http.StatusOK, ETag: `"v1"`, ContentLength: 5, Body: body}
			transferer, stager, publisher := newStreamTransferer(t, response)
			stager.writeErr = tc.writeErr
			stager.syncErr = tc.syncErr
			stager.closeErr = tc.closeErr
			entry := state.Entry{Path: tc.name, Kind: state.EntryFile, Validator: `"v1"`, RemoteSize: 5, RemoteSizeKnown: true}
			err := transferer.Process(context.Background(), entry)
			if err == nil {
				t.Fatal("injected failure was ignored")
			}
			for _, wantErr := range []error{tc.writeErr, tc.syncErr, tc.closeErr, tc.responseErr} {
				if wantErr != nil && !errors.Is(err, wantErr) {
					t.Errorf("Process error %v does not preserve injected failure %v", err, wantErr)
				}
			}
			if tc.closeErr != nil {
				wantDigest := sha256.Sum256([]byte("hello"))
				if publisher.calls != 1 || publisher.entry.RemoteSize != 5 ||
					!bytes.Equal(publisher.entry.Digest, wantDigest[:]) {
					t.Errorf("artifact close failure published %d times with entry size=%d digest=%x; want one complete verified hello entry",
						publisher.calls, publisher.entry.RemoteSize, publisher.entry.Digest)
				}
				if stager.discards != 0 {
					t.Errorf("published artifact was discarded %d times after close failure", stager.discards)
				}
			} else if publisher.calls != 0 {
				t.Errorf("prepublication failure published %d times", publisher.calls)
			}
			if !body.closed {
				t.Fatalf("failure published=%d response-closed=%t", publisher.calls, body.closed)
			}
			if stager.artifact.closeCalls != 1 {
				t.Errorf("artifact close calls = %d, want exactly once", stager.artifact.closeCalls)
			}
			if tc.syncErr != nil && stager.artifact.syncCalls != 1 {
				t.Fatalf("failed checkpoint was retried %d times", stager.artifact.syncCalls)
			}
		})
	}
}

func TestTransferPeriodicCheckpoints(t *testing.T) {
	total := int64(2*checkpointBytes + 137)
	for _, tc := range []struct {
		name      string
		known     bool
		validator string
		etag      string
	}{
		{name: "unknown weak", validator: `W/"original"`},
		{name: "known strong", known: true, validator: `"original"`, etag: `"original"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &observedBody{reader: &generatedReader{remaining: total, value: 0x5a}}
			contentLength := int64(-1)
			entrySize := int64(0)
			if tc.known {
				contentLength, entrySize = total, total
			}
			response := &dav.DownloadResponse{
				StatusCode: http.StatusOK, ETag: tc.etag, ContentLength: contentLength, Body: body,
			}
			transferer, stager, publisher := newStreamTransferer(t, response)
			entry := state.Entry{
				Path: tc.name, Kind: state.EntryFile, Validator: tc.validator,
				RemoteSize: entrySize, RemoteSizeKnown: tc.known,
			}
			if err := transferer.Process(context.Background(), entry); err != nil {
				t.Fatal(err)
			}
			artifact := stager.artifact
			if got, want := len(artifact.checkpoints), 3; got != want {
				t.Fatalf("checkpoint barrier count = %d, want %d", got, want)
			}
			wantOffsets := []int64{checkpointBytes, 2 * checkpointBytes, total}
			wantSource := checkpointSourceIdentity(transferer.sourceID, tc.known)
			wantDigest := sha256.New()
			_, _ = io.Copy(wantDigest, &generatedReader{remaining: total, value: 0x5a})
			for i, checkpoint := range artifact.checkpoints {
				if checkpoint.offset != wantOffsets[i] || checkpoint.owner.SourceIdentity != wantSource ||
					checkpoint.owner.Validator != tc.validator {
					t.Errorf("barrier %d = %+v, want offset=%d source=%q validator=%q",
						i, checkpoint, wantOffsets[i], wantSource, tc.validator)
				}
				prefixDigest := sha256.New()
				_, _ = io.Copy(prefixDigest, &generatedReader{remaining: checkpoint.offset, value: 0x5a})
				if !bytes.Equal(checkpoint.digest, prefixDigest.Sum(nil)) {
					t.Errorf("barrier %d digest does not match its exact durable prefix", i)
				}
			}
			if stager.size != entrySize || publisher.calls != 1 || publisher.entry.Validator != tc.validator ||
				!bytes.Equal(publisher.entry.Digest, wantDigest.Sum(nil)) {
				t.Fatalf("staging size=%d publisher calls=%d validator=%q", stager.size, publisher.calls, publisher.entry.Validator)
			}
		})
	}

	t.Run("interrupted ineligible stream is discarded", func(t *testing.T) {
		readErr := errors.New("injected stream interruption")
		body := &observedBody{reader: &generatedErrorReader{
			generatedReader: generatedReader{remaining: checkpointBytes + 100, value: 0x5a},
			err:             readErr,
		}}
		response := &dav.DownloadResponse{StatusCode: http.StatusOK, ContentLength: -1, Body: body}
		transferer, stager, publisher := newStreamTransferer(t, response)
		entry := state.Entry{Path: "interrupted", Kind: state.EntryFile, Validator: `W/"original"`}
		if err := transferer.Process(context.Background(), entry); !errors.Is(err, readErr) {
			t.Fatalf("interrupted stream error = %v", err)
		}
		if len(stager.artifact.checkpoints) != 1 || stager.artifact.checkpoints[0].offset != checkpointBytes ||
			stager.artifact.checkpoints[0].owner.SourceIdentity != checkpointSourceIdentity(transferer.sourceID, false) ||
			stager.artifact.checkpoints[0].owner.Validator != entry.Validator ||
			stager.discards != 1 || publisher.calls != 0 {
			t.Fatalf("interrupted checkpoint=%+v discards=%d publications=%d",
				stager.artifact.checkpoints, stager.discards, publisher.calls)
		}
	})

	t.Run("periodic sync failure stops the stream without committing", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			known     bool
			validator string
			etag      string
		}{
			{name: "eligible strong", known: true, validator: `"original"`, etag: `"original"`},
			{name: "ineligible weak", validator: `W/"original"`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				syncErr := errors.New("injected first periodic sync failure")
				total := int64(2*checkpointBytes + 17)
				body := &observedBody{reader: &generatedReader{remaining: total, value: 0x5a}}
				contentLength, remoteSize := int64(-1), int64(0)
				if tc.known {
					contentLength, remoteSize = total, total
				}
				response := &dav.DownloadResponse{
					StatusCode: http.StatusOK, ETag: tc.etag, ContentLength: contentLength, Body: body,
				}
				transferer, stager, publisher := newStreamTransferer(t, response)
				stager.syncErr = syncErr
				stager.failSyncAt = 1
				entry := state.Entry{
					Path: tc.name, Kind: state.EntryFile, Validator: tc.validator,
					RemoteSize: remoteSize, RemoteSizeKnown: tc.known,
				}
				err := transferer.Process(context.Background(), entry)
				if !errors.Is(err, syncErr) {
					t.Fatalf("Process error = %v, want injected sync failure", err)
				}
				artifact := stager.artifact
				wantReads := int(checkpointBytes / transferBufferBytes)
				if artifact.syncCalls != 1 || len(artifact.syncAttempts) != 1 ||
					artifact.syncAttempts[0].offset != checkpointBytes || len(artifact.checkpoints) != 0 ||
					artifact.writeCalls != wantReads || artifact.written != checkpointBytes ||
					body.reads != wantReads || publisher.calls != 0 || artifact.closeCalls != 1 {
					t.Fatalf("failed barrier attempts=%d attempt-snapshots=%+v commits=%+v writes=%d/%d body-reads=%d publishes=%d closes=%d",
						artifact.syncCalls, artifact.syncAttempts, artifact.checkpoints,
						artifact.writeCalls, artifact.written, body.reads, publisher.calls, artifact.closeCalls)
				}
				if tc.known {
					if stager.discards != 0 {
						t.Fatalf("eligible artifact discarded %d times after failed barrier", stager.discards)
					}
				} else if stager.discards != 1 {
					t.Fatalf("ineligible artifact discard count = %d, want 1", stager.discards)
				}
			})
		}
	})
}

func TestTransferRemoteErrorProvenance(t *testing.T) {
	t.Run("open error from fake client is remote", func(t *testing.T) {
		transferer, _, _ := newStreamTransferer(t, nil)
		client := transferer.client.(*streamClient)
		openErr := syscall.EACCES
		client.openErr = openErr
		err := transferer.Process(context.Background(), state.Entry{
			Path: "private/file?token=secret", Kind: state.EntryFile,
		})
		var remote *dav.RemoteError
		if !errors.As(err, &remote) || !errors.Is(err, openErr) {
			t.Fatalf("OpenDownload error = %v; want remote EACCES provenance", err)
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("remote error exposed path query: %v", err)
		}
	})

	t.Run("mixed fake open error keeps local branch separate", func(t *testing.T) {
		transferer, _, _ := newStreamTransferer(t, nil)
		client := transferer.client.(*streamClient)
		remoteCause := syscall.EIO
		localCause := errors.New("local response cleanup")
		remoteBranch := dav.WrapRemoteError("GET", "joined", "open download", remoteCause)
		mixed := errors.Join(remoteBranch, localCause)
		client.openErr = mixed
		err := transferer.Process(context.Background(), state.Entry{Path: "joined", Kind: state.EntryFile})
		if !errors.Is(err, remoteCause) || !errors.Is(err, localCause) {
			t.Fatalf("mixed OpenDownload error lost a branch: %v", err)
		}
		outer, ok := err.(interface{ Unwrap() error })
		if !ok {
			t.Fatalf("Process error lacks its operation context: %v", err)
		}
		joined, ok := outer.Unwrap().(interface{ Unwrap() []error })
		if !ok || len(joined.Unwrap()) != 2 {
			t.Fatalf("mixed OpenDownload error was wrapped as a remote parent: %T %v", outer.Unwrap(), outer.Unwrap())
		}
		if branch := errorBranch(err, localCause); branch == nil || hasRemoteMarker(branch) {
			t.Fatalf("local OpenDownload branch = %v; want unmarked local cause", branch)
		}
		if branch := errorBranch(err, remoteCause); branch == nil || !hasRemoteMarker(branch) {
			t.Fatalf("remote OpenDownload branch = %v; want retained remote marker", branch)
		}
	})

	t.Run("existing DAV boundaries remain separate from local errno", func(t *testing.T) {
		requestCause := errors.New("transport failure")
		request := &dav.RequestError{Method: "GET", Path: "request", Cause: requestCause}
		status := &dav.StatusError{Method: "GET", Path: "status", Code: http.StatusBadGateway, Status: "502 Bad Gateway"}
		for _, tc := range []struct {
			name          string
			boundary      error
			localCause    error
			request       *dav.RequestError
			status        *dav.StatusError
			remoteCause   error
			boundaryFirst bool
		}{
			{name: "request direct first", boundary: request, localCause: syscall.EIO, request: request, remoteCause: requestCause, boundaryFirst: true},
			{name: "request nested last", boundary: fmt.Errorf("request context: %w", request), localCause: syscall.EACCES, request: request, remoteCause: requestCause},
			{name: "status nested first", boundary: fmt.Errorf("status context: %w", status), localCause: syscall.EIO, status: status, boundaryFirst: true},
			{name: "status direct last", boundary: status, localCause: syscall.EACCES, status: status},
		} {
			t.Run(tc.name, func(t *testing.T) {
				transferer, _, _ := newStreamTransferer(t, nil)
				client := transferer.client.(*streamClient)
				if tc.boundaryFirst {
					client.openErr = errors.Join(tc.boundary, tc.localCause)
				} else {
					client.openErr = errors.Join(tc.localCause, tc.boundary)
				}
				err := transferer.Process(context.Background(), state.Entry{Path: "mixed-" + tc.name, Kind: state.EntryFile})
				assertMixedOpenErrorBranches(t, err, tc)
			})
		}
	})

	t.Run("remote read and close remain separate from local checkpoint and artifact close", func(t *testing.T) {
		readErr := syscall.EIO
		bodyCloseErr := syscall.EACCES
		checkpointErr := errors.New("local checkpoint failure")
		artifactCloseErr := errors.New("local artifact close failure")
		response := &dav.DownloadResponse{
			StatusCode: http.StatusOK, ETag: `"v1"`, ContentLength: -1,
			Body: &observedBody{reader: transferErrorReader{err: readErr}, closeErr: bodyCloseErr},
		}
		transferer, stager, _ := newStreamTransferer(t, response)
		stager.syncErr, stager.closeErr = checkpointErr, artifactCloseErr
		err := transferer.Process(context.Background(), state.Entry{
			Path: "joined", Kind: state.EntryFile, Validator: `"v1"`,
			RemoteSize: 1, RemoteSizeKnown: true,
		})
		for _, cause := range []error{readErr, bodyCloseErr, checkpointErr, artifactCloseErr} {
			if !errors.Is(err, cause) {
				t.Errorf("Process error %v does not retain %v", err, cause)
			}
		}
		if branch := errorBranch(err, checkpointErr); branch == nil || hasRemoteMarker(branch) {
			t.Errorf("checkpoint branch = %v; want independent local error", branch)
		}
		if branch := errorBranch(err, artifactCloseErr); branch == nil || hasRemoteMarker(branch) {
			t.Errorf("artifact close branch = %v; want independent local error", branch)
		}
		if branch := errorBranch(err, readErr); branch == nil || !hasRemoteMarker(branch) {
			t.Errorf("read branch = %v; want remote-marked EIO", branch)
		}
		if branch := errorBranch(err, bodyCloseErr); branch == nil || !hasRemoteMarker(branch) {
			t.Errorf("body close branch = %v; want remote-marked EACCES", branch)
		}
	})
}

func assertMixedOpenErrorBranches(t *testing.T, err error, tc struct {
	name          string
	boundary      error
	localCause    error
	request       *dav.RequestError
	status        *dav.StatusError
	remoteCause   error
	boundaryFirst bool
}) {
	t.Helper()
	if !errors.Is(err, tc.localCause) {
		t.Fatalf("mixed error lost local cause %v: %v", tc.localCause, err)
	}
	if tc.remoteCause != nil && !errors.Is(err, tc.remoteCause) {
		t.Fatalf("mixed error lost remote cause %v: %v", tc.remoteCause, err)
	}
	if tc.request != nil {
		var got *dav.RequestError
		if !errors.As(err, &got) || got != tc.request {
			t.Fatalf("mixed error did not retain RequestError identity: %#v", got)
		}
	}
	if tc.status != nil {
		var got *dav.StatusError
		if !errors.As(err, &got) || got != tc.status {
			t.Fatalf("mixed error did not retain StatusError identity: %#v", got)
		}
	}
	operation, ok := err.(interface{ Unwrap() error })
	if !ok {
		t.Fatalf("Process error lacks operation context: %v", err)
	}
	joined, ok := operation.Unwrap().(interface{ Unwrap() []error })
	if !ok || len(joined.Unwrap()) != 2 {
		t.Fatalf("mixed error has no two-branch join beneath operation context: %T %v", operation.Unwrap(), operation.Unwrap())
	}
	branches := joined.Unwrap()
	boundaryIndex := 0
	if !tc.boundaryFirst {
		boundaryIndex = 1
	}
	if branches[boundaryIndex] != tc.boundary || !errors.Is(branches[1-boundaryIndex], tc.localCause) {
		t.Fatalf("mixed branch order/identity changed: %#v", branches)
	}
	if _, parent := operation.Unwrap().(*dav.RemoteError); parent {
		t.Fatalf("mixed branches acquired a RemoteError parent: %v", operation.Unwrap())
	}
	localBranch := branches[1-boundaryIndex]
	var remote *dav.RemoteError
	var request *dav.RequestError
	var status *dav.StatusError
	if errors.As(localBranch, &remote) || errors.As(localBranch, &request) || errors.As(localBranch, &status) {
		t.Fatalf("local errno branch acquired remote boundary provenance: %v", localBranch)
	}
}

func errorBranch(err, cause error) error {
	if err == nil {
		return nil
	}
	if branches, ok := err.(interface{ Unwrap() []error }); ok {
		for _, branch := range branches.Unwrap() {
			if found := errorBranch(branch, cause); found != nil {
				return found
			}
		}
		return nil
	}
	if _, ok := err.(*dav.RemoteError); ok && errors.Is(err, cause) {
		return err
	}
	if unwrapper, ok := err.(interface{ Unwrap() error }); ok {
		return errorBranch(unwrapper.Unwrap(), cause)
	}
	if errors.Is(err, cause) {
		return err
	}
	return nil
}

func hasRemoteMarker(err error) bool {
	var remote *dav.RemoteError
	return errors.As(err, &remote)
}

type streamRepo struct{}

func (streamRepo) Identity() state.Identity {
	return state.Identity{MirrorID: "stream-fixture", SourceURL: "https://example.test"}
}
func (streamRepo) GetCheckpoint(context.Context, string) (state.Checkpoint, bool, error) {
	return state.Checkpoint{}, false, nil
}

type streamClient struct {
	admission *resource.Admission
	response  *dav.DownloadResponse
	openErr   error
	calls     int
}

func (c *streamClient) RootIdentity() string           { return "https://example.test/dav" }
func (c *streamClient) Admission() *resource.Admission { return c.admission }
func (c *streamClient) OpenDownload(context.Context, string, dav.DownloadOptions) (*dav.DownloadResponse, error) {
	c.calls++
	if c.openErr != nil {
		return nil, c.openErr
	}
	return c.response, nil
}

type transferErrorReader struct{ err error }

func (r transferErrorReader) Read([]byte) (int, error) { return 0, r.err }

type streamStager struct {
	artifact   *streamArtifact
	owner      staging.Owner
	size       int64
	creates    int
	discards   int
	writeErr   error
	syncErr    error
	closeErr   error
	failSyncAt int
}

func (s *streamStager) Create(_ context.Context, owner staging.Owner, size int64) (Artifact, error) {
	s.creates++
	s.owner, s.size = owner, size
	s.artifact = &streamArtifact{
		owner: owner, writeErr: s.writeErr, syncErr: s.syncErr, closeErr: s.closeErr,
		failSyncAt: s.failSyncAt,
	}
	return s.artifact, nil
}
func (s *streamStager) ResumeOwned(context.Context, staging.Owner, int64) (Artifact, error) {
	return nil, errors.New("unexpected resume")
}
func (s *streamStager) DiscardOwned(context.Context, string) error { s.discards++; return nil }

type streamCheckpoint struct {
	owner  staging.Owner
	offset int64
	digest []byte
}

type streamArtifact struct {
	owner        staging.Owner
	written      int64
	writeErr     error
	syncErr      error
	closeErr     error
	syncCalls    int
	writeCalls   int
	closeCalls   int
	failSyncAt   int
	syncAttempts []streamCheckpoint
	checkpoints  []streamCheckpoint
}

func (a *streamArtifact) Ref() string { return "stream-artifact" }
func (a *streamArtifact) Write(_ context.Context, data []byte) (int, error) {
	a.writeCalls++
	a.written += int64(len(data))
	return len(data), a.writeErr
}
func (*streamArtifact) Read([]byte) (int, error) { return 0, io.EOF }
func (a *streamArtifact) SyncCheckpoint(_ context.Context, digest []byte) error {
	a.syncCalls++
	checkpoint := streamCheckpoint{
		owner: a.owner, offset: a.written, digest: append([]byte(nil), digest...),
	}
	a.syncAttempts = append(a.syncAttempts, checkpoint)
	if a.syncErr != nil && (a.failSyncAt == 0 || a.syncCalls == a.failSyncAt) {
		return a.syncErr
	}
	// checkpoints represent successful fake commits only; attempts are tracked
	// separately and do not imply durable state when SyncCheckpoint fails.
	a.checkpoints = append(a.checkpoints, checkpoint)
	return nil
}
func (a *streamArtifact) Close() error {
	a.closeCalls++
	return a.closeErr
}

type streamPublisher struct {
	calls int
	entry state.Entry
}

func (p *streamPublisher) PublishFile(_ context.Context, entry state.Entry, _ string) error {
	p.calls++
	p.entry = entry
	return nil
}

type observedBody struct {
	reader   io.Reader
	closeErr error
	reads    int
	closed   bool
}

func (b *observedBody) Read(data []byte) (int, error) {
	b.reads++
	return b.reader.Read(data)
}
func (b *observedBody) Close() error {
	b.closed = true
	return b.closeErr
}

type cancelAfterReadBody struct {
	reader io.Reader
	cancel context.CancelFunc
}

func (b *cancelAfterReadBody) Read(data []byte) (int, error) {
	n, err := b.reader.Read(data)
	if n > 0 {
		b.cancel()
	}
	return n, err
}
func (*cancelAfterReadBody) Close() error { return nil }

type generatedReader struct {
	remaining int64
	value     byte
}

type generatedErrorReader struct {
	generatedReader
	err    error
	failed bool
}

func (r *generatedErrorReader) Read(data []byte) (int, error) {
	if r.remaining > 0 {
		return r.generatedReader.Read(data)
	}
	if !r.failed {
		r.failed = true
		return 0, r.err
	}
	return 0, io.EOF
}

func (r *generatedReader) Read(data []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := len(data)
	if int64(n) > r.remaining {
		n = int(r.remaining)
	}
	for i := 0; i < n; i++ {
		data[i] = r.value
	}
	r.remaining -= int64(n)
	return n, nil
}

func newStreamTransferer(t *testing.T, response *dav.DownloadResponse) (*Transferer, *streamStager, *streamPublisher) {
	t.Helper()
	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1})
	if err != nil {
		t.Fatal(err)
	}
	admission := resource.NewAdmission(plan)
	client := &streamClient{admission: admission, response: response}
	stager, publisher := &streamStager{}, &streamPublisher{}
	transferer, err := New(client, streamRepo{}, stager, publisher, Options{Admission: admission})
	if err != nil {
		t.Fatal(err)
	}
	return transferer, stager, publisher
}
