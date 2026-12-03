package dav

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const davRootHref = "/remote.php/dav/files/alice/"

func newListingClient(t *testing.T, body string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	client, err := New(Options{BaseURL: server.URL, User: "alice", Password: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func davResponse(href, properties, status string) string {
	return `<d:response><d:href>` + href + `</d:href><d:propstat><d:prop>` + properties +
		`</d:prop><d:status>HTTP/1.1 ` + status + `</d:status></d:propstat></d:response>`
}

func davListing(responses ...string) string {
	return `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns">` +
		strings.Join(responses, "") + `</d:multistatus>`
}

func requiredDirectory() string { return `<d:resourcetype><d:collection/></d:resourcetype>` }
func requiredFile() string      { return `<d:resourcetype/>` }

func TestListToStreamsLegalHrefNamesDecodedOnce(t *testing.T) {
	body := davListing(
		davResponse(davRootHref, requiredDirectory(), "200 OK"),
		davResponse(davRootHref+"space%20name", requiredFile(), "200 OK"),
		davResponse(davRootHref+"percent%25name", requiredFile(), "200 OK"),
		davResponse(davRootHref+"caf%C3%A9", requiredFile(), "200 OK"),
		davResponse(davRootHref+"literal%252Fname", requiredFile(), "200 OK"),
		davResponse(davRootHref+"a%26b", requiredFile(), "200 OK"),
	)
	client := newListingClient(t, body)
	var got []Entry
	if err := client.ListTo(context.Background(), "", 1, func(entry Entry) error {
		got = append(got, entry)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := []string{"", "space name", "percent%name", "café", "literal%2Fname", "a&b"}
	if len(got) != len(want) {
		t.Fatalf("received %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, path := range want {
		if got[i].Path != path {
			t.Errorf("entry %d path = %q, want %q", i, got[i].Path, path)
		}
	}
	if !got[0].IsDir || got[1].IsDir || got[1].Size != -1 || got[1].ETag != "" {
		t.Fatalf("unexpected resource type or metadata gaps: %+v", got[:2])
	}
}

func TestListToRejectsIncompleteOrAmbiguousObservations(t *testing.T) {
	root := davResponse(davRootHref, requiredDirectory(), "200 OK")
	validOptionalGap := `<d:propstat><d:prop><oc:checksums/></d:prop><d:status>HTTP/1.1 404 Not Found</d:status></d:propstat>`
	tests := []struct {
		name string
		body string
	}{
		{"truncated XML", davListing(root)[:len(davListing(root))-12]},
		{"required property failed", davListing(`<d:response><d:href>` + davRootHref + `</d:href><d:propstat><d:prop><d:resourcetype/></d:prop><d:status>HTTP/1.1 403 Forbidden</d:status></d:propstat></d:response>`)},
		{"required property missing", davListing(`<d:response><d:href>` + davRootHref + `</d:href><d:propstat><d:prop/><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)},
		{"foreign origin", davListing(davResponse("https://other.example"+davRootHref, requiredDirectory(), "200 OK"))},
		{"outside root", davListing(davResponse("/remote.php/dav/files/bob/", requiredDirectory(), "200 OK"))},
		{"wrong depth", davListing(root, davResponse(davRootHref+"one/two", requiredFile(), "200 OK"))},
		{"encoded separator", davListing(root, davResponse(davRootHref+"folder%2Fchild", requiredFile(), "200 OK"))},
		{"traversal", davListing(root, davResponse(davRootHref+"%2E%2E/secret", requiredFile(), "200 OK"))},
		{"duplicate path", davListing(root, davResponse(davRootHref+"same", requiredFile(), "200 OK"), davResponse(davRootHref+"same", requiredFile(), "200 OK"))},
		{"href alias", davListing(root, davResponse(davRootHref+"file", requiredFile(), "200 OK"), davResponse(davRootHref+"%66ile", requiredFile(), "200 OK"))},
		{"case collision", davListing(root, davResponse(davRootHref+"Name", requiredFile(), "200 OK"), davResponse(davRootHref+"name", requiredFile(), "200 OK"))},
		{"unicode normalization collision", davListing(root, davResponse(davRootHref+"caf%C3%A9", requiredFile(), "200 OK"), davResponse(davRootHref+"cafe%CC%81", requiredFile(), "200 OK"))},
		{"optional property failure", davListing(root, `<d:response><d:href>`+davRootHref+`file</d:href>`+validOptionalGap+`<d:propstat><d:prop>`+requiredFile()+`</d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newListingClient(t, tt.body)
			err := client.ListTo(context.Background(), "", 1, func(Entry) error { return nil })
			if tt.name == "optional property failure" {
				if err != nil {
					t.Fatalf("optional property gap invalidated listing: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("invalid listing was accepted")
			}
		})
	}
}

func TestListToMarksCallbackWritesProvisionalUntilComplete(t *testing.T) {
	body := davListing(
		davResponse(davRootHref, requiredDirectory(), "200 OK"),
		davResponse(davRootHref+"good", requiredFile(), "200 OK"),
		`<d:response><d:href>`+davRootHref+`bad</d:href><d:propstat><d:prop>`+requiredFile()+`</d:prop><d:status>HTTP/1.1 403 Forbidden</d:status></d:propstat></d:response>`,
	)
	client := newListingClient(t, body)
	var provisional int
	err := client.ListTo(context.Background(), "", 1, func(Entry) error {
		provisional++
		return nil
	})
	if err == nil || provisional != 2 {
		t.Fatalf("ListTo error=%v, provisional observations=%d; want an error after two provisional writes", err, provisional)
	}
}

func TestListToBoundsWideAndDeepResponses(t *testing.T) {
	t.Run("wide", func(t *testing.T) {
		var body strings.Builder
		body.WriteString(`<d:multistatus xmlns:d="DAV:">`)
		body.WriteString(davResponse(davRootHref, requiredDirectory(), "200 OK"))
		for i := range maxListingEntries + 1 {
			body.WriteString(davResponse(fmt.Sprintf("%sitem-%05d", davRootHref, i), requiredFile(), "200 OK"))
		}
		body.WriteString(`</d:multistatus>`)
		client := newListingClient(t, body.String())
		var visited int
		err := client.ListTo(context.Background(), "", 1, func(Entry) error { visited++; return nil })
		if err == nil || visited > maxListingEntries {
			t.Fatalf("wide listing error=%v, visited=%d", err, visited)
		}
	})
	t.Run("deep", func(t *testing.T) {
		properties := strings.Repeat(`<x>`, maxListingXMLDepth) + strings.Repeat(`</x>`, maxListingXMLDepth) + requiredDirectory()
		client := newListingClient(t, davListing(davResponse(davRootHref, properties, "200 OK")))
		if err := client.ListTo(context.Background(), "", 1, func(Entry) error { return nil }); err == nil {
			t.Fatal("deep XML was accepted")
		}
	})
}

func TestListToBoundsFieldsAndResponseBytes(t *testing.T) {
	t.Run("field", func(t *testing.T) {
		properties := requiredDirectory() + `<d:getetag>` + strings.Repeat("x", maxListingFieldBytes+1) + `</d:getetag>`
		client := newListingClient(t, davListing(davResponse(davRootHref, properties, "200 OK")))
		if err := client.ListTo(context.Background(), "", 1, func(Entry) error { return nil }); err == nil {
			t.Fatal("oversized XML field was accepted")
		}
	})
	t.Run("response bytes", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusMultiStatus)
			chunk := []byte(strings.Repeat(" ", 64<<10))
			for written := 0; written < maxListingBytes+(64<<10); written += len(chunk) {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		}))
		defer server.Close()
		client, err := New(Options{BaseURL: server.URL, User: "alice", Password: "test"})
		if err != nil {
			t.Fatal(err)
		}
		if err := client.ListTo(context.Background(), "", 1, func(Entry) error { return nil }); err == nil {
			t.Fatal("oversized DAV response was accepted")
		}
	})
}
