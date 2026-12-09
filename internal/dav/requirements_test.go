package dav

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/config"
)

func TestIncompleteListingIsNotSuccessfulObservation(t *testing.T) {
	const self = `<d:response><d:href>/remote.php/dav/files/alice/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`
	for _, tc := range []struct {
		name, body string
		wantError  bool
	}{
		{name: "complete", body: `<d:multistatus xmlns:d="DAV:">` + self + `</d:multistatus>`},
		{name: "truncated after observation", body: `<d:multistatus xmlns:d="DAV:">` + self, wantError: true},
		{name: "duplicate observation", body: `<d:multistatus xmlns:d="DAV:">` + self + self + `</d:multistatus>`, wantError: true},
		{name: "missing self", body: `<d:multistatus xmlns:d="DAV:"></d:multistatus>`, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusMultiStatus)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client, err := New(Options{BaseURL: server.URL, User: "alice"})
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			err = client.ListTo(context.Background(), "", 1, func(Entry) error { return nil })
			if (err != nil) != tc.wantError {
				t.Fatalf("ListTo error = %v", err)
			}
		})
	}
}

func TestDAVRetryAfterAndCredentialReplacement(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, password, _ := r.BasicAuth()
		if password == "old" {
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if password != "new" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client, err := New(Options{BaseURL: server.URL, User: "alice", PasswordSource: func(context.Context) (string, error) {
		return config.ReadSecretFile(secret)
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	_, err = client.do(context.Background(), http.MethodGet, "file", nil, "")
	var status *StatusError
	if !errors.As(err, &status) || status.RetryAfter() != 3*time.Second {
		t.Fatalf("retryable response = %v", err)
	}
	replacement := secret + ".new"
	if err := os.WriteFile(replacement, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, secret); err != nil {
		t.Fatal(err)
	}
	resp, err := client.do(context.Background(), http.MethodGet, "file", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDAVRemoteErrorProvenance(t *testing.T) {
	t.Run("request failure", func(t *testing.T) {
		cause := fmt.Errorf("transport URL https://alice:password@cloud.test/path?token=url-secret: %w", syscall.EIO)
		client := remoteErrorTestClient(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, cause
		}))
		_, err := client.OpenDownload(context.Background(), "private?token=path-secret", DownloadOptions{})
		assertDAVRemoteCause(t, err, syscall.EIO)
		var requestErr *url.Error
		if !errors.As(err, &requestErr) {
			t.Fatalf("request error lost its typed transport cause: %v", err)
		}
		assertDAVSecretSafe(t, err)
	})

	t.Run("response body read and close failures", func(t *testing.T) {
		readErr, closeErr := syscall.EIO, syscall.EACCES
		body := &provenanceBody{readErr: readErr, closeErr: closeErr}
		client := remoteErrorTestClient(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK, Status: "200 OK", Header: make(http.Header),
				Body: body, Request: &http.Request{},
			}, nil
		}))
		response, err := client.OpenDownload(context.Background(), "private?token=path-secret", DownloadOptions{})
		if err != nil {
			t.Fatal(err)
		}
		_, readFailure := response.Body.Read(make([]byte, 1))
		assertDAVRemoteCause(t, readFailure, readErr)
		assertDAVSecretSafe(t, readFailure)
		closeFailure := response.Body.Close()
		assertDAVRemoteCause(t, closeFailure, closeErr)
		assertDAVSecretSafe(t, closeFailure)
	})

	t.Run("nil EOF joined causes idempotence and safe rendering", func(t *testing.T) {
		if WrapRemoteError("GET", "file", "read", nil) != nil ||
			WrapRemoteError("GET", "file", "read", io.EOF) != io.EOF {
			t.Fatal("nil or exact EOF was changed")
		}
		joined := errors.Join(io.EOF, syscall.EIO)
		wrapped := WrapRemoteError("GET", "https://alice:password@cloud.test/dav/file?token=url-secret", "read body", joined)
		if !errors.Is(wrapped, io.EOF) || !errors.Is(wrapped, syscall.EIO) {
			t.Fatalf("joined cause was not preserved: %v", wrapped)
		}
		outerWrapped := fmt.Errorf("outer DAV context: %w", wrapped)
		if again := WrapRemoteError("PUT", "other", "other operation", outerWrapped); again != outerWrapped {
			t.Fatalf("remote wrapping was not idempotent: %v", again)
		}
		text := wrapped.Error()
		for _, secret := range []string{"alice", "password", "url-secret", "token"} {
			if strings.Contains(text, secret) {
				t.Fatalf("remote error exposed %q: %s", secret, text)
			}
		}
		local := errors.New("local cleanup")
		joinedRemote := errors.Join(wrapped, local)
		preserved := WrapRemoteError("GET", "file", "read", joinedRemote)
		branches, ok := preserved.(interface{ Unwrap() []error })
		if !ok || preserved != joinedRemote || len(branches.Unwrap()) != 2 {
			t.Fatalf("mixed remote/local branches were not preserved independently: %#v", preserved)
		}
		if !errors.Is(preserved, syscall.EIO) || !errors.Is(preserved, io.EOF) || !errors.Is(preserved, local) {
			t.Fatalf("mixed joined causes were lost: %v", preserved)
		}
		var branchRemote *RemoteError
		if !errors.As(branches.Unwrap()[0], &branchRemote) || errors.As(branches.Unwrap()[1], &branchRemote) {
			t.Fatalf("mixed join branches lost provenance separation: %#v", branches.Unwrap())
		}
		hostile := WrapRemoteError("alice:password@evil", "https://alice:password@evil.test/path?token=path-secret",
			"open https://alice:password@evil.test/?token=url-secret", syscall.EIO)
		assertDAVSecretSafe(t, hostile)
		if strings.Contains(hostile.Error(), "evil") || !strings.Contains(hostile.Error(), "DAV") ||
			!strings.Contains(hostile.Error(), "remote operation") {
			t.Fatalf("hostile labels were not replaced safely: %v", hostile)
		}
	})
}

func remoteErrorTestClient(t *testing.T, transport http.RoundTripper) *Client {
	t.Helper()
	client, err := New(Options{BaseURL: "http://alice:password@cloud.test?url-secret=base"})
	if err != nil {
		t.Fatal(err)
	}
	client.hc.Transport = transport
	t.Cleanup(client.CloseIdleConnections)
	return client
}

func assertDAVRemoteCause(t *testing.T, err, cause error) {
	t.Helper()
	var remote *RemoteError
	if !errors.As(err, &remote) || !errors.Is(err, cause) {
		t.Fatalf("error = %v; want RemoteError retaining %v", err, cause)
	}
}

func assertDAVSecretSafe(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected remote failure")
	}
	for _, secret := range []string{"alice", "password", "url-secret", "path-secret"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("remote error exposed %q: %v", secret, err)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type provenanceBody struct {
	readErr  error
	closeErr error
}

func (b *provenanceBody) Read([]byte) (int, error) { return 0, b.readErr }
func (b *provenanceBody) Close() error             { return b.closeErr }
