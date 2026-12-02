package config

import (
	"strings"
	"testing"
	"time"
)

var configEnv = []string{
	"NC_URL", "NC_USER", "NC_APP_PASSWORD", "NC_REMOTE_PATH", "NC_DEST",
	"NC_STATE", "NC_POLL", "NC_PUSH", "NC_RECONCILE", "NC_IDLE_TIMEOUT",
	"NC_DOWNLOADS", "NC_LISTERS", "NC_MEMLIMIT_MB", "NC_ONCE", "NC_DELETE",
	"NC_SKIP_E2EE", "NC_VERIFY", "NC_INSECURE_TLS", "NC_LOG_LEVEL",
	"NC_RESUME", "NC_RESUME_MIN_BYTES",
}

func TestLoadResumeSettings(t *testing.T) {
	tests := []struct {
		name              string
		resume, threshold string
		wantResume        bool
		wantThreshold     int64
		wantError         bool
	}{
		{name: "defaults", wantResume: true, wantThreshold: 64 << 20},
		{name: "explicit false", resume: "false", wantResume: false, wantThreshold: 64 << 20},
		{name: "zero threshold", threshold: "0", wantResume: true},
		{name: "above four gib", threshold: "5368709120", wantResume: true, wantThreshold: 5368709120},
		{name: "negative", threshold: "-1", wantResume: true, wantError: true},
		{name: "malformed", threshold: "1MiB", wantResume: true, wantError: true},
		{name: "overflow", threshold: "9223372036854775808", wantResume: true, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cleanConfigEnv(t)
			if tt.resume != "" {
				t.Setenv("NC_RESUME", tt.resume)
			}
			if tt.threshold != "" {
				t.Setenv("NC_RESUME_MIN_BYTES", tt.threshold)
			}
			cfg, err := Load()
			if (err != nil) != tt.wantError {
				t.Fatalf("Load() error = %v, wantError %t", err, tt.wantError)
			}
			if cfg.Resume != tt.wantResume || cfg.ResumeMinBytes != tt.wantThreshold {
				t.Errorf("Resume settings = %t/%d, want %t/%d", cfg.Resume, cfg.ResumeMinBytes, tt.wantResume, tt.wantThreshold)
			}
		})
	}
}

func cleanConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range configEnv {
		t.Setenv(key, "")
	}
	t.Setenv("NC_URL", "https://cloud.example.com/nextcloud")
	t.Setenv("NC_USER", "alice")
	t.Setenv("NC_APP_PASSWORD", "secret-app-password")
}

func TestLoadPushSettings(t *testing.T) {
	tests := []struct {
		name      string
		push      string
		reconcile string
		wantPush  PushMode
		wantRec   time.Duration
		wantError bool
	}{
		{name: "defaults", wantPush: PushModeAuto},
		{name: "push auto", push: "auto", wantPush: PushModeAuto},
		{name: "push off", push: "off", wantPush: PushModeOff},
		{name: "push required", push: "required", wantPush: PushModeRequired},
		{name: "invalid push", push: "sometimes", wantPush: PushModeAuto, wantError: true},
		{name: "reconcile zero", reconcile: "0", wantPush: PushModeAuto},
		{name: "reconcile zero duration", reconcile: "0s", wantPush: PushModeAuto},
		{name: "reconcile positive", reconcile: "30m", wantPush: PushModeAuto, wantRec: 30 * time.Minute},
		{name: "reconcile negative", reconcile: "-1s", wantPush: PushModeAuto, wantError: true},
		{name: "reconcile invalid", reconcile: "later", wantPush: PushModeAuto, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cleanConfigEnv(t)
			if tt.push != "" {
				t.Setenv("NC_PUSH", tt.push)
			}
			if tt.reconcile != "" {
				t.Setenv("NC_RECONCILE", tt.reconcile)
			}

			cfg, err := Load()
			if (err != nil) != tt.wantError {
				t.Fatalf("Load() error = %v, wantError %t", err, tt.wantError)
			}
			if cfg.PushMode != tt.wantPush {
				t.Errorf("PushMode = %q, want %q", cfg.PushMode, tt.wantPush)
			}
			if cfg.Reconcile != tt.wantRec {
				t.Errorf("Reconcile = %s, want %s", cfg.Reconcile, tt.wantRec)
			}
			if cfg.Poll != time.Minute {
				t.Errorf("default Poll = %s, want 1m", cfg.Poll)
			}
		})
	}
}

func TestLoadPollRemainsPositiveAndConfigurable(t *testing.T) {
	tests := []struct {
		name      string
		poll      string
		want      time.Duration
		wantError bool
	}{
		{name: "default", want: time.Minute},
		{name: "custom", poll: "15s", want: 15 * time.Second},
		{name: "zero", poll: "0s", want: time.Minute, wantError: true},
		{name: "negative", poll: "-1s", want: time.Minute, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cleanConfigEnv(t)
			if tt.poll != "" {
				t.Setenv("NC_POLL", tt.poll)
			}
			cfg, err := Load()
			if (err != nil) != tt.wantError {
				t.Fatalf("Load() error = %v, wantError %t", err, tt.wantError)
			}
			if cfg.Poll != tt.want {
				t.Errorf("Poll = %s, want %s", cfg.Poll, tt.want)
			}
		})
	}
}

func TestConfigStringIncludesPushSettingsWithoutPassword(t *testing.T) {
	cleanConfigEnv(t)
	t.Setenv("NC_URL", "https://url-user:url-password@cloud.example.com/nextcloud?token=query-secret")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.String()
	if !strings.Contains(got, "push=auto") || !strings.Contains(got, "reconcile=0s") || !strings.Contains(got, "resume=true") {
		t.Errorf("String() = %q, missing push settings", got)
	}
	if strings.Contains(got, "secret-app-password") || strings.Contains(got, "url-password") || strings.Contains(got, "query-secret") {
		t.Errorf("String() leaked app password: %q", got)
	}
}
