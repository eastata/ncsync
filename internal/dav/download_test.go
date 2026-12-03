package dav

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestStrongETag(t *testing.T) {
	for _, tt := range []struct {
		value string
		ok    bool
	}{
		{`"abc"`, true}, {`""`, true}, {`W/"abc"`, false}, {`abc`, false},
		{`"a b"`, false}, {`"a\"b"`, false}, {`"a", "b"`, false}, {`*`, false}, {"\"a\n\"", false},
	} {
		_, ok := StrongETag(tt.value)
		if ok != tt.ok {
			t.Errorf("StrongETag(%q) ok=%t, want %t", tt.value, ok, tt.ok)
		}
	}
}

func TestOpenDownloadHeadersAndMetadata(t *testing.T) {
	var gotRange, gotIfRange, gotIfMatch, gotEncoding string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRange, gotIfRange = r.Header.Get("Range"), r.Header.Get("If-Range")
		gotIfMatch, gotEncoding = r.Header.Get("If-Match"), r.Header.Get("Accept-Encoding")
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Range", "bytes 3-5/6")
		w.Header().Set("Content-Length", "3")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, "def")
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL, User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.OpenDownload(context.Background(), "x", DownloadOptions{Offset: 3, ETag: `"v1"`})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Body.Close(); err != nil {
			t.Error(err)
		}
	})
	if gotRange != "bytes=3-" || gotIfRange != `"v1"` || gotIfMatch != `"v1"` || gotEncoding != "identity" {
		t.Fatalf("headers Range=%q If-Range=%q If-Match=%q Accept-Encoding=%q", gotRange, gotIfRange, gotIfMatch, gotEncoding)
	}
	if r.StatusCode != http.StatusPartialContent || r.ETag != `"v1"` || r.ContentLength != 3 || r.ContentRange == nil || r.ContentRange.Start != 3 || r.ContentRange.End != 5 || r.ContentRange.Total != 6 {
		t.Fatalf("unexpected response metadata: %+v", r)
	}
}

func TestOpenAuditIsUnconditionalAndIdentityEncoded(t *testing.T) {
	var method, gotRange, gotIfRange, gotIfMatch, gotEncoding string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		gotRange, gotIfRange, gotIfMatch = r.Header.Get("Range"), r.Header.Get("If-Range"), r.Header.Get("If-Match")
		gotEncoding = r.Header.Get("Accept-Encoding")
		w.Header().Set("ETag", `"unchanged-metadata"`)
		_, _ = io.WriteString(w, "audited bytes")
	}))
	defer srv.Close()
	client, err := New(Options{BaseURL: srv.URL, User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.OpenAudit(context.Background(), "content.bin")
	if err != nil {
		t.Fatal(err)
	}
	body, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read/close audit response: read=%v close=%v", readErr, closeErr)
	}
	if method != http.MethodGet || gotRange != "" || gotIfRange != "" || gotIfMatch != "" || gotEncoding != "identity" || string(body) != "audited bytes" {
		t.Fatalf("audit request method=%q Range=%q If-Range=%q If-Match=%q Accept-Encoding=%q body=%q", method, gotRange, gotIfRange, gotIfMatch, gotEncoding, body)
	}
}

func TestOpenDownloadReturnsPreconditionStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusPreconditionFailed) }))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL, User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.OpenDownload(context.Background(), "x", DownloadOptions{ETag: `"v1"`})
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("status = %d", r.StatusCode)
	}
	_ = r.Body.Close()
}

func TestOpenDownloadKeepsUnsatisfiedRangeStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Range", "bytes */123")
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL, User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.OpenDownload(context.Background(), "x", DownloadOptions{Offset: 10, ETag: `"v1"`})
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("status = %d", r.StatusCode)
	}
	_ = r.Body.Close()
}

func TestOpenDownloadLargeInt64Offset(t *testing.T) {
	for _, offset := range []int64{2 << 30, 4 << 30, 5 << 30} {
		t.Run(strconv.FormatInt(offset, 10), func(t *testing.T) {
			var got string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.Header.Get("Range")
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			}))
			defer srv.Close()
			c, err := New(Options{BaseURL: srv.URL, User: "u", Password: "p"})
			if err != nil {
				t.Fatal(err)
			}
			r, err := c.OpenDownload(context.Background(), "large", DownloadOptions{Offset: offset, ETag: `"v1"`})
			if err != nil {
				t.Fatal(err)
			}
			_ = r.Body.Close()
			want := "bytes=" + strconv.FormatInt(offset, 10) + "-"
			if got != want {
				t.Fatalf("Range = %q, want %q", got, want)
			}
		})
	}
}

func TestOpenDownloadRejectsMalformedMetadata(t *testing.T) {
	for _, header := range []struct{ name, value string }{
		{"Content-Range", "bytes 1-2/*"}, {"Content-Range", "bytes 1-2/3, bytes 4-5/6"},
		{"Content-Range", "bytes 1-2/9223372036854775808"}, {"Content-Encoding", "gzip"},
	} {
		t.Run(header.name+"/"+header.value, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set(header.name, header.value)
				w.WriteHeader(http.StatusPartialContent)
			}))
			defer srv.Close()
			c, err := New(Options{BaseURL: srv.URL, User: "u", Password: "p"})
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.OpenDownload(context.Background(), "x", DownloadOptions{Offset: 1, ETag: `"v1"`})
			if err == nil {
				t.Fatal("expected metadata validation error")
			}
		})
	}
}

func TestListPreservesRawETagAndKeepsNormalizedValue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">`+
			`<d:response><d:href>/remote.php/dav/files/u/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`+
			`<d:response><d:href>/remote.php/dav/files/u/strong</d:href><d:propstat><d:prop><d:getetag>"abc-123"</d:getetag><d:resourcetype/></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`+
			`<d:response><d:href>/remote.php/dav/files/u/weak</d:href><d:propstat><d:prop><d:getetag>W/"weak-tag"</d:getetag><d:resourcetype/></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`+
			`<d:response><d:href>/remote.php/dav/files/u/missing</d:href><d:propstat><d:prop><d:resourcetype/></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`+
			`</d:multistatus>`)
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL, User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := c.List(context.Background(), "", 1)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Entry{}
	for _, e := range entries {
		got[e.Path] = e
	}
	if got["strong"].ETag != "abc-123" || got["strong"].HTTPETag != `"abc-123"` {
		t.Fatalf("strong entry = %+v", got["strong"])
	}
	if got["weak"].ETag != "weak-tag" || got["weak"].HTTPETag != `W/"weak-tag"` {
		t.Fatalf("weak entry = %+v", got["weak"])
	}
	if got["missing"].ETag != "" || got["missing"].HTTPETag != "" {
		t.Fatalf("missing entry = %+v", got["missing"])
	}
}

func TestRootIdentityOmitsCredentialsAndQuery(t *testing.T) {
	c, err := New(Options{BaseURL: "https://url-user:url-password@example.com/nextcloud", User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	identity := c.RootIdentity()
	if strings.Contains(identity, "url-user") || strings.Contains(identity, "url-password") || strings.Contains(identity, "secret") {
		t.Fatalf("RootIdentity leaked credentials: %q", identity)
	}
}

func TestBaseQueryRemainsOnRequestsButNotInRootIdentity(t *testing.T) {
	var gotPath, gotToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotToken = r.URL.Path, r.URL.Query().Get("token")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL + "/nextcloud/?token=private", User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.OpenDownload(context.Background(), "file", DownloadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	if gotPath != "/nextcloud/remote.php/dav/files/alice/file" || gotToken != "private" {
		t.Fatalf("request path/query = %q/%q", gotPath, gotToken)
	}
	if strings.Contains(c.RootIdentity(), "private") || strings.Contains(c.RootIdentity(), "token") {
		t.Fatalf("root identity contains query: %q", c.RootIdentity())
	}
}
