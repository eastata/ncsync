package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ncsync/internal/config"
	"ncsync/internal/volume"
)

func TestRunCLICheckIsReadOnlyAndExplicit(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "ncsync.json")
	if err := os.WriteFile(configPath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	loader := func(path string) (config.Generation, error) {
		if path != configPath {
			t.Fatalf("config path = %q, want %q", path, configPath)
		}
		return config.Generation{}, nil
	}
	var stdout, stderr bytes.Buffer
	if code := runCLIWithLoader([]string{"check", "--config", configPath}, &stdout, &stderr, loader); code != 0 {
		t.Fatalf("check exit = %d, stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "configuration valid") || strings.Contains(stdout.String(), "ready") {
		t.Fatalf("check output = %q", stdout.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "ncsync.json" {
		t.Fatalf("check changed config directory: %v", entries)
	}
}

func TestRunCLIDirectoryModeUsesCompletedRuntimeContracts(t *testing.T) {
	root := t.TempDir()
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	contents := `{
  "schema_version": 2,
  "source": {"url":"https://cloud.example.test", "account":"alice", "root":"Documents", "secret_file":"/run/secrets/nc"},
  "storage": {"mode":"directory", "root":"` + root + `"}
}`
	if err := os.WriteFile(configPath, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	loader := func(path string) (config.Generation, error) {
		if path != configPath {
			t.Fatalf("config path = %q, want %q", path, configPath)
		}
		return config.LoadGeneration(path)
	}
	checkCalls, enrollCalls := 0, 0
	check := func(generation config.Generation) error {
		checkCalls++
		if generation.Storage().Mode != config.StorageModeDirectory {
			t.Fatalf("check mode = %q", generation.Storage().Mode)
		}
		return nil
	}
	enroll := func(generation config.Generation) error {
		enrollCalls++
		if generation.Storage().Mode != config.StorageModeDirectory {
			t.Fatalf("enroll mode = %q", generation.Storage().Mode)
		}
		return nil
	}
	var runtimeCalls []string
	runtime := func(_ context.Context, command string, _ config.Generation) (commandResult, error) {
		runtimeCalls = append(runtimeCalls, command)
		return commandResult{Message: command + " directory mode\n"}, nil
	}
	for _, test := range []struct {
		name       string
		args       []string
		wantCode   int
		wantOutput string
	}{
		{name: "read-only configuration check", args: []string{"check", "--config", configPath}, wantCode: 0, wantOutput: "configuration valid"},
		{name: "readiness check", args: []string{"check", "--readiness", "--config", configPath}, wantCode: 3, wantOutput: "storage_assurance=directory_identity_only"},
		{name: "enrollment", args: []string{"enroll", "--config", configPath}, wantCode: 0, wantOutput: "storage_assurance=directory_identity_only"},
		{name: "serve", args: []string{"serve", "--config", configPath}, wantCode: 0, wantOutput: "serve directory mode"},
		{name: "sync once", args: []string{"sync-once", "--config", configPath}, wantCode: 0, wantOutput: "sync-once directory mode"},
		{name: "status", args: []string{"status", "--config", configPath}, wantCode: 0, wantOutput: "status directory mode"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runCLIWithRuntime(test.args, &stdout, &stderr, loader, check, enroll, runtime)
			output := stdout.String() + stderr.String()
			if code != test.wantCode || !strings.Contains(output, test.wantOutput) {
				t.Fatalf("runCLI() = %d, stdout=%q stderr=%q; want %d and %q", code, stdout.String(), stderr.String(), test.wantCode, test.wantOutput)
			}
		})
	}
	if checkCalls != 1 || enrollCalls != 1 || strings.Join(runtimeCalls, ",") != "serve,sync-once,status" {
		t.Fatalf("directory dispatch: check=%d enroll=%d runtime=%v", checkCalls, enrollCalls, runtimeCalls)
	}
}

func TestRunCLICommandAndExitBehavior(t *testing.T) {
	loader := func(string) (config.Generation, error) { return config.Generation{}, nil }
	tests := []struct {
		name      string
		args      []string
		wantCode  int
		wantError string
	}{
		{name: "serve runtime failure is bounded", args: []string{"serve"}, wantCode: 3, wantError: "runtime unavailable"},
		{name: "one-shot runtime failure is bounded", args: []string{"sync-once"}, wantCode: 3, wantError: "runtime unavailable"},
		{name: "status runtime failure is bounded", args: []string{"status"}, wantCode: 3, wantError: "runtime unavailable"},
		{name: "enrollment is unavailable off Linux", args: []string{"enroll"}, wantCode: 3, wantError: "volume guard is unsupported"},
		{name: "readiness needs an enrollment", args: []string{"check", "--readiness"}, wantCode: 3, wantError: "volume is not enrolled"},
		{name: "unknown command", args: []string{"sync"}, wantCode: 2, wantError: "unknown command"},
		{name: "readiness command constraint", args: []string{"serve", "--readiness"}, wantCode: 2, wantError: "only valid with check"},
		{name: "unexpected argument", args: []string{"check", "extra"}, wantCode: 2, wantError: "unexpected argument"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runCLIWithRuntime(test.args, &stdout, &stderr, loader,
				func(config.Generation) error { return volume.ErrNotEnrolled },
				func(config.Generation) error { return volume.ErrUnsupported },
				func(context.Context, string, config.Generation) (commandResult, error) {
					return commandResult{}, volume.ErrUnsupported
				},
			)
			if code != test.wantCode || !strings.Contains(stderr.String(), test.wantError) {
				t.Fatalf("runCLI() = %d, stdout=%q stderr=%q; want %d and %q", code, stdout.String(), stderr.String(), test.wantCode, test.wantError)
			}
		})
	}
}

func TestRunCLIReportsConnectedRuntimeResult(t *testing.T) {
	loader := func(string) (config.Generation, error) { return config.Generation{}, nil }
	var stdout, stderr bytes.Buffer
	called := false
	code := runCLIWithRuntime([]string{"sync-once"}, &stdout, &stderr, loader,
		func(config.Generation) error { return nil },
		func(config.Generation) error { return nil },
		func(_ context.Context, command string, _ config.Generation) (commandResult, error) {
			called = true
			if command != "sync-once" {
				t.Fatalf("runtime command = %q", command)
			}
			return commandResult{ExitCode: 3, Message: "sync-once incomplete: deletion confirmation is held\n"}, nil
		},
	)
	if !called || code != 3 || !strings.Contains(stderr.String(), "deletion confirmation is held") || stdout.Len() != 0 {
		t.Fatalf("connected runtime result: called=%v code=%d stdout=%q stderr=%q", called, code, stdout.String(), stderr.String())
	}
}

func TestRunCLIUnexpectedOutputFailureUsesExitOne(t *testing.T) {
	loader := func(string) (config.Generation, error) { return config.Generation{}, nil }
	if code := runCLIWithLoader([]string{"check"}, failingWriter{}, &bytes.Buffer{}, loader); code != 1 {
		t.Fatalf("check output failure exit = %d, want 1", code)
	}
}

func TestRunCLIUsesGuardedVolumeOperations(t *testing.T) {
	loader := func(string) (config.Generation, error) { return config.Generation{}, nil }
	var stdout, stderr bytes.Buffer
	checkCalls := 0
	code := runCLIWithDependencies([]string{"check", "--readiness"}, &stdout, &stderr, loader,
		func(config.Generation) error {
			checkCalls++
			return nil
		},
		func(config.Generation) error { t.Fatal("readiness invoked enrollment"); return nil },
	)
	if code != 3 || checkCalls != 1 || !strings.Contains(stderr.String(), "remaining runtime readiness checks are unavailable") {
		t.Fatalf("readiness = %d, calls=%d, stdout=%q, stderr=%q", code, checkCalls, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runCLIWithDependencies([]string{"enroll"}, &stdout, &stderr, loader,
		func(config.Generation) error { t.Fatal("enroll invoked readiness"); return nil },
		func(config.Generation) error { return nil },
	)
	if code != 0 || !strings.Contains(stdout.String(), "volume enrolled") || stderr.Len() != 0 {
		t.Fatalf("enroll = %d, stdout=%q, stderr=%q", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runCLIWithDependencies([]string{"enroll"}, &stdout, &stderr, loader,
		func(config.Generation) error { return nil },
		func(config.Generation) error { return volume.ErrIdentity },
	)
	if code != 2 || !strings.Contains(stderr.String(), "volume identity could not be verified") {
		t.Fatalf("identity failure = %d, stderr=%q", code, stderr.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed output") }
