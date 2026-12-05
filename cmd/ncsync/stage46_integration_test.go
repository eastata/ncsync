//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/config"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

func TestStage46PrimaryCutoverAgainstNextcloud(t *testing.T) {
	baseURL := os.Getenv("NCSYNC_STAGE46_URL")
	account := os.Getenv("NCSYNC_STAGE46_USER")
	password := os.Getenv("NCSYNC_STAGE46_PASSWORD")
	if baseURL == "" || account == "" || password == "" {
		t.Skip("set the disposable stage-4.6 integration environment")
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
		t.Fatalf("enroll isolated volume: code=%d output=%q", code, output)
	}
	requestDAV(t, baseURL, account, password, "MKCOL", "/fixtures", nil, nil, http.StatusCreated)
	requestDAV(t, baseURL, account, password, "PUT", "/fixtures/initial.txt", strings.NewReader("first version"), nil, http.StatusCreated)
	requestDAV(t, baseURL, account, password, "PUT", "/fixtures/shape", strings.NewReader("old file"), nil, http.StatusCreated)

	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := openEngine(context.Background(), generation)
	if err != nil {
		t.Fatalf("open isolated candidate engine: %v", err)
	}
	candidateResult, candidateErr := candidate.syncOnce(context.Background())
	closeErr := candidate.close()
	if candidateErr != nil || candidateResult.ExitCode != 0 || closeErr != nil {
		t.Fatalf("candidate initial sync: result=%+v run=%v close=%v", candidateResult, candidateErr, closeErr)
	}
	assertMirrorFile(t, filepath.Join(volumeRoot, "mirror/initial.txt"), "first version")
	assertMirrorFile(t, filepath.Join(volumeRoot, "mirror/shape"), "old file")

	requestDAV(t, baseURL, account, password, "PUT", "/fixtures/initial.txt", strings.NewReader("updated version"), nil, http.StatusNoContent, http.StatusCreated)
	if code, output := invokeCLI(t, "sync-once", configPath); code != 0 {
		t.Fatalf("primary update sync: code=%d output=%q", code, output)
	}
	assertMirrorFile(t, filepath.Join(volumeRoot, "mirror/initial.txt"), "updated version")

	requestDAV(t, baseURL, account, password, "DELETE", "/fixtures/shape", nil, nil, http.StatusNoContent)
	requestDAV(t, baseURL, account, password, "MKCOL", "/fixtures/shape", nil, nil, http.StatusCreated)
	requestDAV(t, baseURL, account, password, "PUT", "/fixtures/shape/child.txt", strings.NewReader("nested content"), nil, http.StatusCreated)
	if code, output := invokeCLI(t, "sync-once", configPath); code != 0 {
		debugEngine, openErr := openEngine(context.Background(), generation)
		if openErr != nil {
			t.Fatalf("primary file-to-directory sync: code=%d output=%q reopen=%v", code, output, openErr)
		}
		runErr := debugEngine.reconciler.Run(context.Background())
		var pending []state.Work
		for workState := state.WorkDirectoryScan; workState <= state.WorkExcluded; workState++ {
			items, _ := debugEngine.repository.DueWork(context.Background(), workState, time.Now().Add(time.Minute).UnixNano(), state.WorkCursor{}, 64)
			pending = append(pending, items...)
		}
		_ = debugEngine.close()
		t.Fatalf("primary file-to-directory sync: code=%d output=%q direct-error=%v pending=%+v", code, output, runErr, pending)
	}
	assertMirrorFile(t, filepath.Join(volumeRoot, "mirror/shape/child.txt"), "nested content")
	if info, err := os.Stat(filepath.Join(volumeRoot, "mirror/shape")); err != nil || !info.IsDir() {
		t.Fatalf("published type change is not a directory: info=%v err=%v", info, err)
	}

	requestDAV(t, baseURL, account, password, "MOVE", "/fixtures/initial.txt", nil,
		http.Header{"Destination": []string{baseURL + "/remote.php/dav/files/" + account + "/fixtures/renamed.txt"}, "Overwrite": []string{"F"}}, http.StatusCreated, http.StatusNoContent)
	if code, output := invokeCLI(t, "sync-once", configPath); code != 3 || !strings.Contains(output, "deletion confirmation") {
		t.Fatalf("primary rename/deletion hold result: code=%d output=%q", code, output)
	}
	assertMirrorFile(t, filepath.Join(volumeRoot, "mirror/renamed.txt"), "updated version")
	assertMirrorFile(t, filepath.Join(volumeRoot, "mirror/initial.txt"), "updated version")
	resumeLargeFileThroughPrimaryCLI(t, configPath, volumeRoot, baseURL, account, password)

	requestDAV(t, baseURL, account, password, "DELETE", "/fixtures/renamed.txt", nil, nil, http.StatusNoContent)
	requestDAV(t, baseURL, account, password, "DELETE", "/fixtures/shape/child.txt", nil, nil, http.StatusNoContent)
	if code, output := invokeCLI(t, "sync-once", configPath); code != 3 || !strings.Contains(output, "deletion confirmation") {
		t.Fatalf("primary empty-listing hold result: code=%d output=%q", code, output)
	}
	if code, output := invokeCLI(t, "sync-once", configPath); code != 3 || !strings.Contains(output, "deletion confirmation") {
		t.Fatalf("restart recovery and future deletion-hold result: code=%d output=%q", code, output)
	}
	assertMirrorFile(t, filepath.Join(volumeRoot, "mirror/renamed.txt"), "updated version")
	assertMirrorFile(t, filepath.Join(volumeRoot, "mirror/shape/child.txt"), "nested content")
	if code, output := invokeCLI(t, "status", configPath); code != 0 || !strings.Contains(output, `"local_scrub_coverage"`) || !strings.Contains(output, `"remote_byte_audit_coverage"`) {
		t.Fatalf("primary status result: code=%d output=%q", code, output)
	}
}

func resumeLargeFileThroughPrimaryCLI(t *testing.T, configPath, volumeRoot, baseURL, account, password string) {
	t.Helper()
	proxyAPI := os.Getenv("NCSYNC_STAGE46_PROXY_API")
	if proxyAPI == "" {
		t.Fatal("stage-4.6 proxy API is not configured")
	}
	payload := bytes.Repeat([]byte("ncsync-stage46-resumable-payload-"), 1<<20)
	requestDAV(t, baseURL, account, password, "PUT", "/fixtures/resume.bin", bytes.NewReader(payload), nil, http.StatusCreated)
	setBandwidthToxic(t, proxyAPI, true)
	binary := filepath.Join(t.TempDir(), "ncsync")
	build := exec.Command("go", "build", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build primary ncsync subprocess: %v: %s", err, output)
	}
	process := exec.Command(binary, "sync-once", "--config", configPath)
	var processOutput bytes.Buffer
	process.Stdout = &processOutput
	process.Stderr = &processOutput
	if err := process.Start(); err != nil {
		setBandwidthToxic(t, proxyAPI, false)
		t.Fatal(err)
	}
	defer func() {
		if process.ProcessState == nil {
			_ = process.Process.Signal(syscall.SIGTERM)
			_ = process.Wait()
		}
	}()
	stagingPath := filepath.Join(volumeRoot, "control/staging")
	checkpointReached := false
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		entries, err := os.ReadDir(stagingPath)
		if err == nil {
			for _, entry := range entries {
				info, statErr := entry.Info()
				if statErr == nil && info.Size() >= 8<<20 {
					checkpointReached = true
					break
				}
			}
		}
		if checkpointReached {
			break
		}
		if process.ProcessState != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	setBandwidthToxic(t, proxyAPI, false)
	if !checkpointReached {
		_ = process.Process.Kill()
		_ = process.Wait()
		t.Fatalf("large transfer did not reach its durable checkpoint; output=%q", processOutput.String())
	}
	time.Sleep(250 * time.Millisecond)
	if err := process.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("interrupt checkpointed transfer: %v", err)
	}
	if err := process.Wait(); err == nil {
		t.Fatal("interrupted one-shot unexpectedly exited successfully")
	} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 130 {
		t.Fatalf("interrupted one-shot exit = %v; output=%q", err, processOutput.String())
	}
	if code, output := invokeCLI(t, "sync-once", configPath); code != 3 || !strings.Contains(output, "deletion confirmation") {
		t.Fatalf("restart/resume sync result: code=%d output=%q", code, output)
	}
	actual, err := os.ReadFile(filepath.Join(volumeRoot, "mirror/resume.bin"))
	want := sha256.Sum256(payload)
	got := sha256.Sum256(actual)
	if err != nil || len(actual) != len(payload) || got != want {
		t.Fatalf("resumed large object differs: size=%d err=%v", len(actual), err)
	}
}

func setBandwidthToxic(t *testing.T, proxyAPI string, enabled bool) {
	t.Helper()
	method := http.MethodPost
	endpoint := strings.TrimRight(proxyAPI, "/") + "/proxies/ncsync-cloud-tls/toxics"
	var body io.Reader
	if enabled {
		body = strings.NewReader(`{"name":"stage46-transfer-rate","type":"bandwidth","stream":"downstream","attributes":{"rate":1024}}`)
	} else {
		method = http.MethodDelete
		endpoint += "/stage46-transfer-rate"
	}
	request, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		t.Fatal(err)
	}
	if enabled {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("configure isolated transfer bandwidth toxic: %v", err)
	}
	_, readErr := io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil || enabled && response.StatusCode != http.StatusOK || !enabled && response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNoContent && response.StatusCode != http.StatusNotFound {
		t.Fatalf("configure transfer bandwidth toxic: HTTP %d read=%v close=%v", response.StatusCode, readErr, closeErr)
	}
}

func mountedVolumeIdentity(t *testing.T, root string) string {
	t.Helper()
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 5 && fields[4] == root {
			identity, err := volume.MountIdentity(line)
			if err != nil {
				t.Fatal(err)
			}
			return identity
		}
	}
	t.Fatalf("test volume root %q is not a mount point", root)
	return ""
}

func invokeCLI(t *testing.T, command, configPath string) (int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{command, "--config", configPath}, &stdout, &stderr)
	return code, stdout.String() + stderr.String()
}

func requestDAV(t *testing.T, baseURL, account, password, method, remotePath string, body io.Reader, headers http.Header, accepted ...int) {
	t.Helper()
	request, err := http.NewRequest(method, strings.TrimRight(baseURL, "/")+"/remote.php/dav/files/"+account+remotePath, body)
	if err != nil {
		t.Fatal(err)
	}
	request.SetBasicAuth(account, password)
	for key, values := range headers {
		for _, value := range values {
			request.Header.Add(key, value)
		}
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("DAV %s %s request failed: %v", method, remotePath, err)
	}
	_, readErr := io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("DAV %s %s response close/read: %v", method, remotePath, errors.Join(readErr, closeErr))
	}
	for _, code := range accepted {
		if response.StatusCode == code {
			return
		}
	}
	t.Fatalf("DAV %s %s returned HTTP %d; expected one of %v", method, remotePath, response.StatusCode, accepted)
}

func assertMirrorFile(t *testing.T, path, expected string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != expected {
		t.Fatalf("mirror file %s = %q, err=%v; want %q", path, data, err, expected)
	}
}
