package state

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"ncsync/internal/dav"
)

func TestPersistenceAndTornTail(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.state")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []dav.Entry{
		{Path: "", IsDir: true, ETag: "r"},
		{Path: "a", IsDir: true, ETag: "1"},
		{Path: "a/f", ETag: "2", Size: 3},
		{Path: "a/g", ETag: "3"},
		{Path: "b", ETag: "4"},
	} {
		if err := s.Put(e); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(s.Children("a")); got != 2 {
		t.Fatalf("children(a)=%d", got)
	}
	if err := s.DeleteTree("a"); err != nil {
		t.Fatal(err)
	}
	if s.Len() != 2 {
		t.Fatalf("len=%d want 2", s.Len())
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen the persisted store before appending a simulated torn write.
	s2, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	// simulate a torn write: valid-looking JSON without trailing newline
	if err := s2.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := f.WriteString(`{"r":{"p":"torn","e":"x","s":0}}`)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("append torn tail: write=%v close=%v", writeErr, closeErr)
	}

	s3, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s3.Get("torn"); !ok {
		t.Fatal("complete JSON tail should still be loaded")
	}
	if err := s3.Put(dav.Entry{Path: "after", ETag: "y", Size: 1}); err != nil {
		t.Fatal(err)
	}
	if err := s3.Close(); err != nil {
		t.Fatal(err)
	}

	s4, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s4.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, k := range []string{"", "b", "torn", "after"} {
		if _, ok := s4.Get(k); !ok {
			t.Fatalf("missing %q after reopen", k)
		}
	}
	if _, ok := s4.Get("a/f"); ok {
		t.Fatal("deleted record resurrected")
	}
}

func TestLock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.state")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := Open(p); err == nil {
		t.Fatal("second Open must fail while the first holds the lock")
	}
}

func TestCloseReportsErrorsAndReleasesLock(t *testing.T) {
	for _, target := range []string{"state", "lock"} {
		t.Run(target, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "s.state")
			s, err := Open(p)
			if err != nil {
				t.Fatal(err)
			}
			// Force a close error without a filesystem wrapper or production test hook.
			f := s.f
			if target == "lock" {
				f = s.lockF
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("Close() = %v, want closed-file error", err)
			}
			reopened, err := Open(p)
			if err != nil {
				t.Fatalf("lock not released after failed Close: %v", err)
			}
			if err := reopened.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
