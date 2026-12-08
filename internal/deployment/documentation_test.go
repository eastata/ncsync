package deployment

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func readDocument(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Locate executable examples by language and purpose, not editorial headings
// or line-wrapped prose. These are static contracts, not host execution tests.
func example(t *testing.T, document, language, marker string) string {
	t.Helper()
	blocks := regexp.MustCompile("(?ms)^```"+language+"\n(.*?)^```[ \t]*$").FindAllStringSubmatch(document, -1)
	var matches []string
	for _, block := range blocks {
		if strings.Contains(block[1], marker) {
			matches = append(matches, block[1])
		}
	}
	if len(matches) != 1 {
		t.Fatalf("want one %s example containing %q, got %d", language, marker, len(matches))
	}
	return matches[0]
}

func requireText(t *testing.T, text string, expected ...string) {
	t.Helper()
	for _, value := range expected {
		if !strings.Contains(text, value) {
			t.Errorf("documentation is missing %q", value)
		}
	}
}

func TestCanonicalLauncherSecurity(t *testing.T) {
	guide := readDocument(t, "docs/usage/getting-started.md")
	launcher := example(t, guide, "sh", "exec docker run")
	requireText(t, launcher,
		"--rm", "--name ncsync", "--user 1000:1000", "--read-only",
		"--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--mount type=bind,src=/srv/ncsync-allocation,dst=/data",
		"--mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly",
		"--mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly",
		"--log-driver=local", "--log-opt max-size=10m", "--log-opt max-file=3",
		`ghcr.io/eastata/ncsync:latest "$@" --config /etc/ncsync/ncsync.json`,
	)
	for _, unsafe := range []string{"--privileged", "--user 0", "sh -c", "NC_APP_PASSWORD"} {
		if strings.Contains(launcher, unsafe) {
			t.Errorf("launcher contains unsafe runtime setting %q", unsafe)
		}
	}
	// The public guide has one recommended default. Minimal/max acceptance
	// profiles belong to the existing integration suite, not the README.
	requireText(t, launcher, "--memory=1g", "--memory-swap=1g")
	reference := readDocument(t, "docs/reference/configuration.md")
	requireText(t, reference, "`memory_budget`", "`NC_MEMORY_BUDGET`", "`1GiB`",
		"`256MiB`", "`network_bandwidth`", "`audit_bandwidth`")
}

func TestCanonicalSupervisorGraceRetryAndLogs(t *testing.T) {
	guide := readDocument(t, "docs/usage/getting-started.md")
	launcher := example(t, guide, "sh", "exec docker run")
	unit := example(t, guide, "ini", "[Service]")
	settings := make(map[string]string)
	for line := range strings.SplitSeq(unit, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			settings[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	for key, want := range map[string]string{
		"ExecStart":         "/usr/local/sbin/ncsync-container serve",
		"Restart":           "on-failure",
		"KillSignal":        "SIGTERM",
		"SuccessExitStatus": "130",
		"Requires":          "docker.service",
		"RequiresMountsFor": "/srv/ncsync-allocation",
		"WantedBy":          "multi-user.target",
	} {
		if settings[key] != want {
			t.Errorf("%s = %q; want %q", key, settings[key], want)
		}
	}
	stopOption := regexp.MustCompile(`--stop-timeout=(\d+)\b`).FindStringSubmatch(launcher)
	if len(stopOption) != 2 {
		t.Fatal("launcher must set an explicit Docker stop grace")
	}
	stopSeconds, err := strconv.Atoi(stopOption[1])
	if err != nil || stopSeconds < 30 {
		t.Fatalf("Docker stop grace must be at least 30 seconds: %q", stopOption[1])
	}
	stop, err := time.ParseDuration(settings["TimeoutStopSec"])
	if err != nil || stop < time.Duration(stopSeconds)*time.Second {
		t.Errorf("systemd stop timeout %q must allow Docker's %d-second grace", settings["TimeoutStopSec"], stopSeconds)
	}
	retry, err := time.ParseDuration(settings["RestartSec"])
	if err != nil || retry < 30*time.Second {
		t.Errorf("failed-process retry delay must be at least 30 seconds: %q", settings["RestartSec"])
	}
	requireText(t, guide, "SystemMaxUse", "MaxRetentionSec")
}

func TestSetupReusesLauncherAndKeepsLiveStatusReadOnly(t *testing.T) {
	guide := readDocument(t, "docs/usage/getting-started.md")
	for _, command := range []string{"check", "enroll", "sync-once"} {
		requireText(t, guide, "/usr/local/sbin/ncsync-container "+command)
	}
	requireText(t, guide, "docker exec ncsync /ncsync status --config /etc/ncsync/ncsync.json")
	integration := readDocument(t, "docs/developer/index.md")
	requireText(t, integration, "/usage/getting-started/", "/reference/status/",
		"/usage/reference/", "scripts/integration.sh")
}

func TestPrivateConfigurationAndPasswordProvisioning(t *testing.T) {
	guide := readDocument(t, "docs/usage/getting-started.md")
	config := example(t, guide, "bash", "<<'JSON'")
	requireText(t, config, "set -o noclobber", "chmod 0600", "chown 1000:1000")
	_, payload, ok := strings.Cut(config, "<<'JSON'\n")
	if !ok {
		t.Fatal("configuration example must supply a JSON heredoc")
	}
	payload, _, ok = strings.Cut(payload, "\nJSON")
	if !ok {
		t.Fatal("configuration heredoc is not terminated")
	}
	var settings struct {
		SchemaVersion int `json:"schema_version"`
		Source        struct {
			URL        string `json:"url"`
			Account    string `json:"account"`
			SecretFile string `json:"secret_file"`
		} `json:"source"`
		Storage struct {
			Root string `json:"root"`
		} `json:"storage"`
	}
	if err := json.Unmarshal([]byte(payload), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.SchemaVersion != 2 || settings.Storage.Root != "/data" ||
		settings.Source.SecretFile != "/run/secrets/nextcloud-app-password" ||
		settings.Source.URL != "https://cloud.example.com/nextcloud" ||
		settings.Source.Account != "your-login" {
		t.Fatal("configuration must use placeholder credentials and the launcher's container paths")
	}
	secret := example(t, guide, "bash", `read -r -s`)
	requireText(t, secret, "umask 077", "set -o noclobber", "chmod 0600",
		"chown 1000:1000", `printf "%s\n" "$password"`)
}

func TestREADMEIsPortableEntryPointNotDeploymentManual(t *testing.T) {
	readme := readDocument(t, "README.md")
	// A small editorial budget catches accidental restoration of whole guides.
	if words := len(strings.Fields(readme)); words > 200 {
		t.Errorf("README has %d words; keep it an introduction and link detailed guides", words)
	}
	if strings.Contains(readme, "```") {
		t.Error("README must link canonical guides instead of duplicating command/configuration blocks")
	}
	requireText(t, readme, "ghcr.io/eastata/ncsync", "Linux ARM64",
		"https://ncsync.eastata.com/usage/getting-started/",
		"https://ncsync.eastata.com/developer/",
		"https://github.com/eastata/ncsync/tree/main/openspec")
	requireText(t, strings.ToLower(strings.Join(strings.Fields(readme), " ")),
		"never uploaded", "mirror is not a backup")
	links := regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`).FindAllStringSubmatch(readme, -1)
	if len(links) == 0 {
		t.Fatal("README must link the public guides")
	}
	for _, link := range links {
		if !strings.HasPrefix(link[1], "https://") {
			t.Errorf("README link must also work on GHCR: %q", link[1])
		}
	}
}
