package deployment

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readREADME(t *testing.T) string {
	t.Helper()
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(readme)
}

func subsection(t *testing.T, document, start, end string) string {
	t.Helper()
	startAt := strings.Index(document, start)
	if startAt < 0 {
		t.Fatalf("README is missing section %q", start)
	}
	document = document[startAt+len(start):]
	if end == "" {
		return document
	}
	endAt := strings.Index(document, end)
	if endAt < 0 {
		t.Fatalf("README section %q is missing following section %q", start, end)
	}
	return document[:endAt]
}

func requireText(t *testing.T, text string, expected ...string) {
	t.Helper()
	for _, value := range expected {
		if !strings.Contains(text, value) {
			t.Errorf("documentation is missing %q", value)
		}
	}
}

func forbidText(t *testing.T, text string, forbidden ...string) {
	t.Helper()
	for _, value := range forbidden {
		if strings.Contains(text, value) {
			t.Errorf("documentation unexpectedly contains %q", value)
		}
	}
}

func TestHardenedSingleContainerLauncherDocumentation(t *testing.T) {
	readme := readREADME(t)
	launcher := subsection(t, readme, "### Hardened single-container launcher", "Run `serve` under a supervisor")

	requireText(t, launcher,
		"exec docker run --rm --stop-timeout=45",
		"--user 1000:1000",
		"--read-only",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"--mount type=bind,src=/srv/ncsync-allocation,dst=/data",
		"/etc/ncsync/ncsync.json,readonly",
		"/run/secrets/nextcloud-app-password,readonly",
		"--log-driver=local --log-opt max-size=10m --log-opt max-file=3",
		"ghcr.io/eastata/ncsync:latest serve --config /etc/ncsync/ncsync.json",
	)
	forbidText(t, launcher, "--privileged", "sh -c")
	requireText(t, readme,
		"one persistent service container, with no sidecars or privileged",
		"the container runs the `ncsync` binary",
		"directly and needs no runtime shell",
	)
}

func TestDocumentedProfileSettings(t *testing.T) {
	readme := readREADME(t)
	profiles := subsection(t, readme, "### Resource profiles", "## Deletion, exclusions and transfers")

	defaultProfile := subsection(t, profiles, "Default (1 GiB", "Minimal (256 MiB")
	requireText(t, defaultProfile,
		"--memory=1g --memory-swap=1g",
		"--env NC_MEMORY_BUDGET=1GiB",
		"no CPU or",
		"bandwidth ceiling",
	)
	forbidText(t, defaultProfile, "--cpus=", "NC_CPU_LIMIT", "NC_NETWORK_BANDWIDTH", "NC_AUDIT_BANDWIDTH")

	minimalProfile := subsection(t, profiles, "Minimal (256 MiB", "Max (explicit 2 GiB")
	requireText(t, minimalProfile,
		"--memory=256m --memory-swap=256m --cpus=1",
		"--env NC_MEMORY_BUDGET=256MiB",
		"--env NC_CPU_LIMIT=1",
		"--env NC_NETWORK_BANDWIDTH=1MiB/s",
		"--env NC_AUDIT_BANDWIDTH=64KiB/s",
		"The container has no",
		"extra memory headroom beyond its 256 MiB hard limit",
	)

	maxProfile := subsection(t, profiles, "Max (explicit 2 GiB", "The bandwidth values")
	requireText(t, maxProfile,
		"--memory=2g --memory-swap=2g",
		"--env NC_MEMORY_BUDGET=2GiB",
		"no CPU or",
		"bandwidth ceilings",
	)
	forbidText(t, maxProfile, "--cpus=", "NC_CPU_LIMIT", "NC_NETWORK_BANDWIDTH", "NC_AUDIT_BANDWIDTH")

	requireText(t, profiles,
		"budgets are ceilings, not reservations or",
		"measured operating envelopes",
		"Omitting `NC_MEMORY_BUDGET` always selects the 1 GiB default",
		"These static recipe checks",
		"strict",
		"wire-rate shaping also requires host-level controls",
		"do not demonstrate actual host boot or systemd behavior",
		"make no R2",
		"performance claim",
	)
}

func TestSupervisorGraceRetryAndBoundedLogGuidance(t *testing.T) {
	readme := readREADME(t)
	requireText(t, readme,
		"send SIGTERM, allow at least 30 seconds for graceful shutdown",
		"wait at least",
		"seconds before retrying a failed process",
		"SystemMaxUse",
		"MaxRetentionSec",
		"RestartSec=30s",
		"TimeoutStopSec=45s",
		"KillSignal=SIGTERM",
		"bounded reopen waits (at most five minutes between",
		"replays durable publication work before",
	)
}
