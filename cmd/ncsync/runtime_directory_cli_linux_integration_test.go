//go:build linux && integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/config"
)

func TestDirectoryCLIRuntimeCommandsIntegration(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("directory CLI cutover gate must run as a non-root service user")
	}
	root := filepath.Join(t.TempDir(), "allocated")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(t.TempDir(), "app-password")
	if err := os.WriteFile(secretPath, []byte("generated-fixture-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	document, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source": map[string]any{
			"url": "https://127.0.0.1:1", "account": "fixture", "root": "Documents",
			"secret_file": secretPath,
		},
		"storage":   map[string]any{"mode": "directory", "root": root},
		"resources": map[string]any{"memory_budget": "256MiB", "worker_limit": 1, "http_request_limit": 1, "tcp_connection_limit": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, document, 0o600); err != nil {
		t.Fatal(err)
	}
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}

	if code, output := invokeDirectoryCLI(t, configPath, "check", "--readiness"); code != 2 ||
		!strings.Contains(output, "permanent directory lock is missing") {
		t.Fatalf("unenrolled readiness must fail without implicit enrollment: code=%d output=%q", code, output)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("readiness created directory enrollment artifacts: entries=%v err=%v", entries, err)
	}
	if code, output := invokeDirectoryCLI(t, configPath, "enroll"); code != 0 ||
		!strings.Contains(output, "storage_assurance=directory_identity_only") {
		t.Fatalf("directory enroll: code=%d output=%q", code, output)
	}
	instance, err := openEngine(context.Background(), generation)
	if err != nil {
		t.Fatalf("initialize an empty enrolled directory session: %v", err)
	}
	if err := instance.close(); err != nil {
		t.Fatalf("close initial directory session: %v", err)
	}
	if code, output := invokeDirectoryCLI(t, configPath, "status"); code != 0 ||
		!strings.Contains(output, `"readiness":"ready"`) ||
		!strings.Contains(output, `"reconciliation_coverage":"current"`) ||
		!strings.Contains(output, `"storage_assurance":"directory_identity_only"`) {
		t.Fatalf("offline current status must retain reduced assurance: code=%d output=%q", code, output)
	}
	if code, output := invokeDirectoryCLI(t, configPath, "check", "--readiness"); code != 3 ||
		!strings.Contains(output, "storage_assurance=directory_identity_only") ||
		!strings.Contains(output, "remaining runtime readiness checks are unavailable") {
		t.Fatalf("partial read-only readiness: code=%d output=%q", code, output)
	}
	if code, output := invokeDirectoryCLI(t, configPath, "sync-once"); code != 3 ||
		!strings.Contains(output, "sync-once incomplete") {
		t.Fatalf("one-shot runtime: code=%d output=%q", code, output)
	}
	if code, output := invokeDirectoryCLI(t, configPath, "status"); code != 0 ||
		!strings.Contains(output, `"storage_mode":"directory"`) ||
		!strings.Contains(output, `"storage_assurance":"directory_identity_only"`) {
		t.Fatalf("offline directory status: code=%d output=%q", code, output)
	}

	server := exec.Command(os.Args[0], "-test.run=^TestDirectoryServeChildProcess$")
	server.Env = append(os.Environ(), "NCSYNC_TEST_DIRECTORY_SERVE_CONFIG="+configPath)
	serverOutput := &bytes.Buffer{}
	server.Stdout, server.Stderr = serverOutput, serverOutput
	if err := server.Start(); err != nil {
		t.Fatalf("start directory serve child: %v", err)
	}
	wait := make(chan error, 1)
	go func() { wait <- server.Wait() }()
	defer func() {
		if server.ProcessState == nil {
			_ = server.Process.Kill()
			<-wait
		}
	}()
	deadline := time.Now().Add(15 * time.Second)
	var live statusSnapshot
	statusAvailable := false
	for time.Now().Before(deadline) {
		live, err = queryStatusEndpoint(context.Background(), generation)
		if err == nil {
			statusAvailable = true
			if live.Readiness == "degraded" && live.ReconciliationCoverage == "incomplete" &&
				live.ContentAuditCoverage == "incomplete" {
				break
			}
		} else {
			statusAvailable = false
		}
		select {
		case waitErr := <-wait:
			t.Fatalf("directory serve exited before reporting dependency outage: %v: %s", waitErr, serverOutput.String())
		default:
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !statusAvailable || live.Readiness != "degraded" || live.ReconciliationCoverage != "incomplete" ||
		live.ContentAuditCoverage != "incomplete" {
		_ = server.Process.Kill()
		<-wait
		t.Fatalf("directory serve did not report degraded dependency and incomplete coverage: status=%+v queryErr=%v output=%s",
			live, err, serverOutput.String())
	}
	if live.BlockedReason != "verify_server_reachability_storage_capacity_and_service_logs" {
		_ = server.Process.Signal(syscall.SIGTERM)
		<-wait
		t.Fatalf("live outage status has non-actionable or unexpected blocked reason: %+v", live)
	}
	if live.StorageMode != string(config.StorageModeDirectory) ||
		live.StorageAssurance != "directory_identity_only" {
		_ = server.Process.Signal(syscall.SIGTERM)
		<-wait
		t.Fatalf("live status lost storage assurance: %+v", live)
	}
	if err := server.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("stop directory serve child: %v", err)
	}
	if waitErr := <-wait; waitErr != nil {
		t.Fatalf("directory serve child failed: %v: %s", waitErr, serverOutput.String())
	}
}

func TestDirectoryServeChildProcess(t *testing.T) {
	configPath := os.Getenv("NCSYNC_TEST_DIRECTORY_SERVE_CONFIG")
	if configPath == "" {
		return
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"serve", "--config", configPath}, &stdout, &stderr); code != 0 && code != 130 {
		t.Fatalf("serve child exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func invokeDirectoryCLI(t *testing.T, configPath string, args ...string) (int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args = append(args, "--config", configPath)
	code := runCLI(args, &stdout, &stderr)
	return code, stdout.String() + stderr.String()
}
