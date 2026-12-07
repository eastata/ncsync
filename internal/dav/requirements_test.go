package dav

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
