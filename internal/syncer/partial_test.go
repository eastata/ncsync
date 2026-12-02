package syncer

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ncsync/internal/config"
	"ncsync/internal/dav"
	"ncsync/internal/state"
)

func TestPartialReopenTruncatesUncommittedTailAndChecksPrefix(t *testing.T) {
	dir := t.TempDir()
	scope, err := makePartialScope("https://cloud.example/dav/root", dir, filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	e := dav.Entry{Path: "ユニコード/long-name.bin", Size: 32, HTTPETag: `"strong"`}
	p, err := makePartial(context.Background(), dir, scope, e, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if err := p.checkpoint(false); err != nil {
		t.Fatal(err)
	}
	candidate := p.candidate
	if err := p.close(); err != nil {
		t.Fatal(err)
	}
	if got := len(filepath.Base(candidate.metaPath)); got >= 255 {
		t.Fatalf("manifest basename length %d", got)
	}
	f, err := os.OpenFile(candidate.payloadPath(), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("uncommitted tail")); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openPartial(context.Background(), candidate, e, nil, "", make([]byte, 2))
	if err != nil {
		t.Fatal(err)
	}
	if reopened.written != 3 || reopened.committed != 3 {
		t.Fatalf("reopened offsets = %d/%d", reopened.written, reopened.committed)
	}
	if err := reopened.close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(candidate.payloadPath())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "abc" {
		t.Fatalf("uncommitted suffix not truncated: %q", got)
	}
	if err := os.WriteFile(candidate.payloadPath(), []byte("xbc"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openPartial(context.Background(), candidate, e, nil, "", make([]byte, 2)); err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("corrupt prefix error = %v", err)
	}
}

func TestPartialScopeSeparatesRootDestinationAndState(t *testing.T) {
	a, err := makePartialScope("https://cloud.example/dav/alice", "/tmp/data", "/tmp/state/a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := makePartialScope("https://cloud.example/dav/bob", "/tmp/data", "/tmp/state/a")
	if err != nil {
		t.Fatal(err)
	}
	c, err := makePartialScope("https://cloud.example/dav/alice", "/tmp/other", "/tmp/state/a")
	if err != nil {
		t.Fatal(err)
	}
	d, err := makePartialScope("https://cloud.example/dav/alice", "/tmp/data", "/tmp/state/b")
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []partialScope{b, c, d} {
		if a.Hash == other.Hash {
			t.Fatal("different sync scopes produced the same hash")
		}
	}
	e := dav.Entry{Path: strings.Repeat("目录/very-long-name-", 40), Size: 1, HTTPETag: `"v1"`}
	if len(filepath.Base(partialBase(a, e.Path)+"-data.~12345678")) >= 255 {
		t.Fatal("partial basename is not bounded")
	}
}

func TestCleanupPreservesUnknownFutureManifest(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state", "sync.state")
	dest := filepath.Join(dir, "data")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{URL: "https://cloud.example", User: "alice", Dest: dest, StatePath: statePath, Downloads: 1, Listers: 1, Resume: false, ResumeMinBytes: 64 << 20}
	c, err := dav.New(dav.Options{BaseURL: cfg.URL, User: cfg.User, Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	st, err := state.Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Error(err)
		}
	})
	s := New(cfg, c, st, nil)
	s.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	scope, err := makePartialScope(c.RootIdentity(), dest, statePath)
	if err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(dest, ".ncsync-r-"+scope.Hash+"-not-a-path-hash-data.~12345678")
	if err := os.WriteFile(unrelated, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	entry := dav.Entry{Path: "obsolete.bin", Size: 5, HTTPETag: `"v1"`}
	owned, err := makePartial(context.Background(), dest, scope, entry, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := owned.close(); err != nil {
		t.Fatal(err)
	}
	future, err := makePartial(context.Background(), dest, scope, dav.Entry{Path: "future.bin", Size: 5, HTTPETag: `"v1"`}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := future.close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(future.candidate.metaPath)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	raw["version"] = float64(partialVersion + 1)
	b, err = json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(future.candidate.metaPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.cleanupOwnedPartials(dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(owned.candidate.metaPath); !os.IsNotExist(err) {
		t.Fatalf("obsolete manifest remains: %v", err)
	}
	if _, err := os.Stat(future.candidate.metaPath); err != nil {
		t.Fatalf("future manifest was not preserved: %v", err)
	}
	if _, err := os.Stat(future.candidate.payloadPath()); err != nil {
		t.Fatalf("future payload was not preserved: %v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("unrelated file was removed: %v", err)
	}
}
