//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ncsync/internal/audit"
	"ncsync/internal/config"
	"ncsync/internal/state"
)

func TestStage51IndependentAuditsAgainstNextcloud(t *testing.T) {
	baseURL := os.Getenv("NCSYNC_STAGE51_URL")
	account := os.Getenv("NCSYNC_STAGE51_USER")
	password := os.Getenv("NCSYNC_STAGE51_PASSWORD")
	if baseURL == "" || account == "" || password == "" {
		t.Skip("set the disposable stage-5.1 integration environment")
	}
	const volumeRoot = "/service-volume"
	identity := mountedVolumeIdentity(t, volumeRoot)
	secretPath := filepath.Join(t.TempDir(), "app-password")
	if err := os.WriteFile(secretPath, []byte(password), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	data, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source":         map[string]any{"url": baseURL, "account": account, "root": "fixtures", "secret_file": secretPath},
		"storage":        map[string]any{"mode": "dedicated", "root": volumeRoot, "mount_identity": identity},
		"policy":         map[string]any{"delete_remote": true},
		"resources":      map[string]any{"memory_budget": "256MiB", "worker_limit": 2, "http_request_limit": 4, "tcp_connection_limit": 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, output := invokeCLI(t, "enroll", configPath); code != 0 {
		t.Fatalf("enroll isolated audit volume: code=%d output=%q", code, output)
	}
	requestDAV(t, baseURL, account, password, "MKCOL", "/fixtures", nil, nil, http.StatusCreated)
	oldRemote, newRemote := "remote-version-one", "remote-version-two"
	if len(oldRemote) != len(newRemote) {
		t.Fatal("audit fixture remote versions must have equal length")
	}
	requestDAV(t, baseURL, account, password, "PUT", "/fixtures/audit-remote.txt", strings.NewReader(oldRemote), nil, http.StatusCreated)
	requestDAV(t, baseURL, account, password, "PUT", "/fixtures/audit-local.txt", strings.NewReader("verified-local-content"), nil, http.StatusCreated)
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := openEngine(context.Background(), generation)
	if err != nil {
		t.Fatalf("open isolated audit engine: %v", err)
	}
	defer func() {
		if err := engine.close(); err != nil {
			t.Error(err)
		}
	}()
	if err := engine.reconciler.Run(context.Background()); err != nil {
		t.Fatalf("initial validated mirror sync: %v", err)
	}
	remoteBefore, found, err := engine.repository.GetEntry(context.Background(), "audit-remote.txt")
	if err != nil || !found || !remoteBefore.Owned {
		t.Fatalf("initial remote audit observation: entry=%+v found=%t err=%v", remoteBefore, found, err)
	}
	requestDAV(t, baseURL, account, password, "PUT", "/fixtures/audit-remote.txt", strings.NewReader(newRemote), nil, http.StatusNoContent, http.StatusCreated)
	remoteStillUnchanged, found, err := engine.repository.GetEntry(context.Background(), "audit-remote.txt")
	if err != nil || !found || remoteStillUnchanged.Validator != remoteBefore.Validator || remoteStillUnchanged.ModifiedUnixNano != remoteBefore.ModifiedUnixNano || remoteStillUnchanged.RemoteSize != remoteBefore.RemoteSize || !bytes.Equal(remoteStillUnchanged.Digest, remoteBefore.Digest) {
		t.Fatalf("remote byte test unexpectedly refreshed stored metadata: before=%+v after=%+v found=%t err=%v", remoteBefore, remoteStillUnchanged, found, err)
	}
	remoteAuditor, err := audit.New(engine.repository, audit.GuardedLocalFiles{Guard: engine.guard}, engine.client,
		audit.Options{Admission: engine.admission, BatchSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.repository.AdvanceAuditProgress(context.Background(), state.AuditRemote, "audit-local.txt", 0, 0, false, time.Now().UnixNano()); err != nil {
		t.Fatal(err)
	}
	remoteResult, err := remoteAuditor.RunBatch(context.Background(), state.AuditRemote)
	if err != nil || remoteResult.RepairsQueued != 1 {
		t.Fatalf("unconditional remote byte audit: result=%+v err=%v", remoteResult, err)
	}
	if err := os.WriteFile(secretPath, []byte("invalid-integration-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := engine.reconciler.Run(context.Background()); err == nil {
		t.Fatal("repair unexpectedly succeeded while the source credentials were invalid")
	}
	assertMirrorFile(t, filepath.Join(volumeRoot, "mirror/audit-remote.txt"), oldRemote)
	if pending, err := engine.repository.HasAuditRepair(context.Background(), "audit-remote.txt"); err != nil || !pending {
		t.Fatalf("failed repair lost its durable audit authorization: pending=%t err=%v", pending, err)
	}
	if err := os.WriteFile(secretPath, []byte(password), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second) // Allow the persisted per-item retry cooldown to expire.
	if err := engine.reconciler.Run(context.Background()); err != nil {
		t.Fatalf("validated remote drift repair: %v", err)
	}
	assertMirrorFile(t, filepath.Join(volumeRoot, "mirror/audit-remote.txt"), newRemote)

	localPath := filepath.Join(volumeRoot, "mirror/audit-local.txt")
	info, err := os.Stat(localPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(localPath, []byte("damaged--local-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(localPath, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := engine.repository.AdvanceAuditProgress(context.Background(), state.AuditLocal, "audit", 0, 0, false, time.Now().UnixNano()); err != nil {
		t.Fatal(err)
	}
	localAuditor, err := audit.New(engine.repository, audit.GuardedLocalFiles{Guard: engine.guard}, engine.client,
		audit.Options{Admission: engine.admission, BatchSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	localResult, err := localAuditor.RunBatch(context.Background(), state.AuditLocal)
	if err != nil || localResult.RepairsQueued != 1 {
		t.Fatalf("same-size/mtime local scrub: result=%+v err=%v", localResult, err)
	}
	if err := engine.reconciler.Run(context.Background()); err != nil {
		t.Fatalf("validated local corruption repair: %v", err)
	}
	assertMirrorFile(t, localPath, "verified-local-content")

	snapshot, err := engine.statusSnapshot(context.Background(), "idle", "ready", "none")
	if err != nil || snapshot.LocalScrubCoverage == "pending" || snapshot.RemoteByteAuditCoverage == "pending" {
		t.Fatalf("independent audit status did not record cursor progress: snapshot=%+v err=%v", snapshot, err)
	}
}
