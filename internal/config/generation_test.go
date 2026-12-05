package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validConfig = `{
  "schema_version": 2,
  "source": {
    "url": "https://cloud.example.test/nextcloud",
    "account": "alice",
    "root": "Documents",
    "secret_file": "/run/secrets/nextcloud"
  },
  "storage": {"mode": "dedicated", "root": "/srv/ncsync", "mount_identity": "uuid:expected-volume"},
  "policy": {"delete_remote": true},
  "resources": {"memory_budget": "256MiB"}
}`

func writeGenerationConfig(t *testing.T, contents string) string {
	t.Helper()
	root := t.TempDir()
	contents = strings.ReplaceAll(contents, "/srv/ncsync", root)
	name := filepath.Join(t.TempDir(), "ncsync.json")
	if err := os.WriteFile(name, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestLoadGenerationPrecedenceAndImmutableSnapshot(t *testing.T) {
	configPath := writeGenerationConfig(t, validConfig)
	generation, err := loadGeneration(configPath, []string{
		"NC_URL=https://override.example.test",
		"NC_STORAGE_ROOT=" + t.TempDir(),
		"NC_DELETE_REMOTE=false",
		"NC_MEMORY_BUDGET=2GiB",
		"NC_GO_MEMORY_LIMIT=1GiB",
	})
	if err != nil {
		t.Fatal(err)
	}
	source := generation.Source()
	if source.URL != "https://override.example.test" || source.Account != "alice" || source.Root != "Documents" {
		t.Fatalf("source = %#v", source)
	}
	storage := generation.Storage()
	if storage.Mode != StorageModeDedicated || storage.Root == "/srv/ncsync" || storage.MountIdentity != "uuid:expected-volume" {
		t.Fatalf("storage settings = %#v", storage)
	}
	if generation.Policy().DeleteRemote {
		t.Fatal("explicit environment override did not replace file policy")
	}
	profile := generation.Memory()
	if profile.BudgetBytes != 2<<30 || profile.GoMemoryLimitBytes != 1<<30 || profile.SQLiteCacheTargetBytes != 32<<20 {
		t.Fatalf("2 GiB profile = %#v", profile)
	}
	source.URL = "https://mutated.example.test"
	if got := generation.Source().URL; got != "https://override.example.test" {
		t.Fatalf("mutating returned source changed generation: %q", got)
	}
}

func TestLoadGenerationValidatesCrossFieldMemoryBudget(t *testing.T) {
	contents := strings.Replace(validConfig, `"memory_budget": "256MiB"`, `"memory_budget": "256MiB", "go_memory_limit": "96MiB"`, 1)
	_, err := loadGeneration(writeGenerationConfig(t, contents), nil)
	if err == nil || !strings.Contains(err.Error(), "exceeds the derived limit") {
		t.Fatalf("over-budget Go limit error = %v", err)
	}

	generation, err := loadGeneration(writeGenerationConfig(t, validConfig), []string{"NC_GO_MEMORY_LIMIT=64MiB"})
	if err != nil {
		t.Fatal(err)
	}
	if got := generation.Memory().GoMemoryLimitBytes; got != 64<<20 {
		t.Fatalf("lower explicit Go limit = %d, want %d", got, 64<<20)
	}
	if got := generation.ResourceRequest().GoMemoryLimitBytes; got != 64<<20 {
		t.Fatalf("explicit Go limit was not passed to the runtime planner: %d", got)
	}
}

func TestLoadGenerationProfiles(t *testing.T) {
	for _, test := range []struct {
		budget, goLimit, cache int64
	}{
		{budget: 256 << 20, goLimit: 80 << 20, cache: 4 << 20},
		{budget: 1 << 30, goLimit: 768 << 20, cache: 16 << 20},
		{budget: 2 << 30, goLimit: 1536 << 20, cache: 32 << 20},
	} {
		profile := deriveMemoryProfile(test.budget)
		if profile.BudgetBytes != test.budget || profile.GoMemoryLimitBytes != test.goLimit || profile.SQLiteCacheTargetBytes != test.cache {
			t.Errorf("profile for %d bytes = %#v", test.budget, profile)
		}
	}
}

func TestLoadGenerationDefaultsToOneGiBProfile(t *testing.T) {
	contents := strings.Replace(validConfig, ",\n  \"resources\": {\"memory_budget\": \"256MiB\"}", "", 1)
	generation, err := loadGeneration(writeGenerationConfig(t, contents), nil)
	if err != nil {
		t.Fatal(err)
	}
	profile := generation.Memory()
	if profile.BudgetBytes != 1<<30 || profile.GoMemoryLimitBytes != 768<<20 || profile.SQLiteCacheTargetBytes != 16<<20 {
		t.Fatalf("default profile = %#v", profile)
	}
}

func TestLoadGenerationResourceCeilingsAndNetworkRate(t *testing.T) {
	config := strings.Replace(validConfig,
		`"resources": {"memory_budget": "256MiB"}`,
		`"resources": {"memory_budget": "256MiB", "cpu_limit": 2.5, "worker_limit": 3, "http_request_limit": 4, "tcp_connection_limit": 5, "network_bandwidth": "10MiB/s", "audit_bandwidth": "2MiB/s"}`,
		1,
	)
	generation, err := loadGeneration(writeGenerationConfig(t, config), []string{
		"NC_CPU_LIMIT=1.25",
		"NC_WORKER_LIMIT=2",
	})
	if err != nil {
		t.Fatal(err)
	}
	settings := generation.Resources()
	if settings.CPULimit != 1.25 || settings.WorkerLimit != 2 || settings.HTTPRequestLimit != 4 || settings.TCPConnectionLimit != 5 || settings.NetworkBytesPerSecond != 10<<20 || settings.AuditBytesPerSecond != 2<<20 {
		t.Fatalf("resource settings = %#v", settings)
	}
	request := generation.ResourceRequest()
	if request.MemoryBudgetBytes != 256<<20 || request.CPULimit != settings.CPULimit || request.WorkerLimit != settings.WorkerLimit || request.HTTPRequestLimit != settings.HTTPRequestLimit || request.TCPConnectionLimit != settings.TCPConnectionLimit || request.AuditBytesPerSecond != settings.AuditBytesPerSecond {
		t.Fatalf("runtime resource request = %#v", request)
	}
	if got := generation.Resources().NetworkBytesPerSecond; got != 10<<20 {
		t.Fatalf("file network rate = %d", got)
	}
	unlimited, err := loadGeneration(writeGenerationConfig(t, config), []string{"NC_NETWORK_BANDWIDTH=unlimited", "NC_AUDIT_BANDWIDTH=unlimited"})
	if err != nil {
		t.Fatal(err)
	}
	if got := unlimited.Resources().NetworkBytesPerSecond; got != 0 {
		t.Fatalf("explicit unlimited network rate = %d", got)
	}
	if got := unlimited.Resources().AuditBytesPerSecond; got != 0 {
		t.Fatalf("explicit unlimited audit rate = %d", got)
	}
}

func TestLoadGenerationRejectsInvalidConfigurations(t *testing.T) {
	tests := []struct {
		name      string
		contents  string
		environ   []string
		wantError string
	}{
		{name: "missing schema version", contents: `{"source":{}}`, wantError: "requires schema_version"},
		{name: "unknown field", contents: strings.Replace(validConfig, `"account"`, `"unknown"`, 1), wantError: "unknown field"},
		{name: "case variant field", contents: strings.Replace(validConfig, `"url"`, `"URL"`, 1), wantError: "unknown field"},
		{name: "duplicate key", contents: strings.Replace(validConfig, `"account": "alice",`, `"account": "alice", "account": "mallory",`, 1), wantError: "duplicate key"},
		{name: "nested duplicate key", contents: strings.Replace(validConfig, `"root": "Documents",`, `"root": "Documents", "root": "Other",`, 1), wantError: "duplicate key"},
		{name: "unsupported legacy schema", contents: strings.Replace(validConfig, `"schema_version": 2`, `"schema_version": 1`, 1), wantError: "unsupported configuration schema_version"},
		{name: "legacy volume key", contents: strings.Replace(validConfig, `"storage"`, `"volume"`, 1), wantError: "legacy volume field is unsupported"},
		{name: "missing storage mode", contents: strings.Replace(validConfig, `"mode": "dedicated", `, "", 1), wantError: "storage.mode is required"},
		{name: "unsupported storage mode", contents: strings.Replace(validConfig, `"mode": "dedicated"`, `"mode": "automatic"`, 1), wantError: "storage.mode is required"},
		{name: "directory rejects mount identity", contents: strings.Replace(validConfig, `"mode": "dedicated"`, `"mode": "directory"`, 1), wantError: "mount_identity is not valid"},
		{name: "dedicated requires mount identity", contents: strings.Replace(validConfig, `, "mount_identity": "uuid:expected-volume"`, "", 1), wantError: "mount_identity is required"},
		{name: "relative storage root", contents: strings.Replace(validConfig, `"root": "/srv/ncsync"`, `"root": "relative"`, 1), wantError: "storage.root must"},
		{name: "filesystem root rejected", contents: strings.Replace(validConfig, `"root": "/srv/ncsync"`, `"root": "/"`, 1), wantError: "storage.root must"},
		{name: "missing storage root", contents: strings.Replace(validConfig, `"root": "/srv/ncsync"`, `"root": "/path/that/does/not/exist"`, 1), wantError: "storage.root must"},
		{name: "null field", contents: strings.Replace(validConfig, `"delete_remote": true`, `"delete_remote": null`, 1), wantError: "cannot be null"},
		{name: "http source", contents: strings.Replace(validConfig, "https://", "http://", 1), wantError: "must be an https URL"},
		{name: "userinfo source", contents: strings.Replace(validConfig, "https://cloud.example.test", "https://alice:secret@cloud.example.test", 1), wantError: "userinfo"},
		{name: "query secret source", contents: strings.Replace(validConfig, "https://cloud.example.test/nextcloud", "https://cloud.example.test/nextcloud?token=never-print-this", 1), wantError: "query"},
		{name: "password field", contents: strings.Replace(validConfig, `"secret_file": "/run/secrets/nextcloud"`, `"secret_file": "/run/secrets/nextcloud", "password": "never-print-this"`, 1), wantError: "unknown field"},
		{name: "root traversal", contents: strings.Replace(validConfig, `"root": "Documents"`, `"root": "../outside"`, 1), wantError: "relative path"},
		{name: "below minimum", contents: strings.Replace(validConfig, "256MiB", "255MiB", 1), wantError: "at least"},
		{name: "go limit above derived budget", contents: validConfig, environ: []string{"NC_GO_MEMORY_LIMIT=96MiB"}, wantError: "exceeds the derived limit"},
		{name: "unknown override", contents: validConfig, environ: []string{"NC_FUTURE_OPTION=true"}, wantError: "unknown environment override NC_FUTURE_OPTION"},
		{name: "legacy volume environment", contents: validConfig, environ: []string{"NC_VOLUME_ROOT=/srv/ncsync"}, wantError: "unknown environment override NC_VOLUME_ROOT"},
		{name: "invalid storage mode environment", contents: validConfig, environ: []string{"NC_STORAGE_MODE=automatic"}, wantError: "NC_STORAGE_MODE must be dedicated or directory"},
		{name: "empty override", contents: validConfig, environ: []string{"NC_ACCOUNT="}, wantError: "NC_ACCOUNT cannot be empty"},
		{name: "duplicate override", contents: validConfig, environ: []string{"NC_ACCOUNT=alice", "NC_ACCOUNT=bob"}, wantError: "NC_ACCOUNT is specified more than once"},
		{name: "legacy password", contents: validConfig, environ: []string{"NC_APP_PASSWORD=never-print-this"}, wantError: "NC_APP_PASSWORD is unsupported"},
		{name: "legacy once", contents: validConfig, environ: []string{"NC_ONCE=true"}, wantError: "NC_ONCE is unsupported"},
		{name: "malformed budget", contents: validConfig, environ: []string{"NC_MEMORY_BUDGET=1MiB"}, wantError: "at least"},
		{name: "bad units", contents: validConfig, environ: []string{"NC_MEMORY_BUDGET=one-gib"}, wantError: "NC_MEMORY_BUDGET must"},
		{name: "zero worker ceiling", contents: strings.Replace(validConfig, `"memory_budget": "256MiB"`, `"memory_budget": "256MiB", "worker_limit": 0`, 1), wantError: "worker_limit must be positive"},
		{name: "invalid cpu ceiling", contents: strings.Replace(validConfig, `"memory_budget": "256MiB"`, `"memory_budget": "256MiB", "cpu_limit": -1`, 1), wantError: "cpu_limit must be a finite positive"},
		{name: "invalid network rate", contents: strings.Replace(validConfig, `"memory_budget": "256MiB"`, `"memory_budget": "256MiB", "network_bandwidth": "fast"`, 1), wantError: "configuration has invalid JSON syntax"},
		{name: "zero worker override", contents: validConfig, environ: []string{"NC_WORKER_LIMIT=0"}, wantError: "NC_WORKER_LIMIT must be a positive"},
		{name: "invalid network override", contents: validConfig, environ: []string{"NC_NETWORK_BANDWIDTH=fast"}, wantError: "NC_NETWORK_BANDWIDTH must"},
		{name: "invalid audit override", contents: validConfig, environ: []string{"NC_AUDIT_BANDWIDTH=fast"}, wantError: "NC_AUDIT_BANDWIDTH must"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := loadGeneration(writeGenerationConfig(t, test.contents), test.environ)
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("loadGeneration() error = %v, want substring %q", err, test.wantError)
			}
			if strings.Contains(err.Error(), "never-print-this") || strings.Contains(err.Error(), "secret@") {
				t.Fatalf("error disclosed secret or URL userinfo: %v", err)
			}
		})
	}
}

func TestLoadGenerationSupportsEnvironmentOnlyStorageConfiguration(t *testing.T) {
	root := t.TempDir()
	generation, err := loadGeneration("", []string{
		"NC_URL=https://cloud.example.test",
		"NC_ACCOUNT=alice",
		"NC_SECRET_FILE=/run/secrets/nextcloud",
		"NC_STORAGE_MODE=directory",
		"NC_STORAGE_ROOT=" + root,
	})
	if err != nil {
		t.Fatal(err)
	}
	storage := generation.Storage()
	if storage.Mode != StorageModeDirectory || storage.Root != root || storage.MountIdentity != "" {
		t.Fatalf("environment-only storage = %#v", storage)
	}
}

func TestLoadGenerationEnvironmentCanCompleteAndOverrideStorageSettings(t *testing.T) {
	root := t.TempDir()
	contents := strings.Replace(validConfig,
		`"storage": {"mode": "dedicated", "root": "/srv/ncsync", "mount_identity": "uuid:expected-volume"}`,
		`"storage": {"mode": "directory", "root": "/srv/ncsync"}`,
		1,
	)
	generation, err := loadGeneration(writeGenerationConfig(t, contents), []string{
		"NC_STORAGE_MODE=dedicated",
		"NC_STORAGE_ROOT=" + root,
		"NC_STORAGE_MOUNT_IDENTITY=uuid:environment-volume",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := StorageSettings{Mode: StorageModeDedicated, Root: root, MountIdentity: "uuid:environment-volume"}
	if got := generation.Storage(); got != want {
		t.Fatalf("environment storage = %#v, want %#v", got, want)
	}
}

func TestLoadGenerationRejectsNonDirectoryStorageRoot(t *testing.T) {
	rootFile := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(rootFile, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	contents := strings.Replace(validConfig, `"root": "/srv/ncsync"`, `"root": "`+rootFile+`"`, 1)
	_, err := loadGeneration(writeGenerationConfig(t, contents), nil)
	if err == nil || !strings.Contains(err.Error(), "storage.root must be an existing absolute directory") {
		t.Fatalf("non-directory storage root error = %v", err)
	}
}

func TestLoadGenerationBoundsAndValidatesConfigurationFile(t *testing.T) {
	tooLarge := strings.Repeat(" ", maxConfigBytes+1)
	_, err := loadGeneration(writeGenerationConfig(t, tooLarge), nil)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized configuration error = %v", err)
	}

	for _, contents := range []string{"[]", `{"schema_version":1} {}`} {
		_, err := loadGeneration(writeGenerationConfig(t, contents), nil)
		if err == nil {
			t.Errorf("loadGeneration(%q) unexpectedly succeeded", contents)
		}
	}
}
