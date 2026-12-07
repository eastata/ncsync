package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStorageRootConfiguration(t *testing.T) {
	root := t.TempDir()
	environ := []string{
		"NC_URL=https://cloud.example.test",
		"NC_ACCOUNT=fixture",
		"NC_SECRET_FILE=" + filepath.Join(root, "secret"),
		"NC_STORAGE_ROOT=" + root,
	}
	generation, err := loadGeneration("", environ)
	if err != nil {
		t.Fatal(err)
	}
	if generation.Storage().Root != root {
		t.Fatalf("storage root = %q", generation.Storage().Root)
	}

	for _, value := range []string{"directory", "dedicated", ""} {
		if _, err := loadGeneration("", append(environ, "NC_STORAGE_MODE="+value)); err == nil {
			t.Fatalf("removed environment setting accepted: %q", value)
		}
	}

	for _, mode := range []string{"", "directory", "dedicated"} {
		storage := map[string]string{"root": root}
		if mode != "" {
			storage["mode"] = mode
		}
		data, err := json.Marshal(map[string]any{"schema_version": 2, "storage": storage})
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(name, data, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err = loadGeneration(name, environ)
		if (err == nil) != (mode == "") {
			t.Fatalf("storage mode %q: %v", mode, err)
		}
	}
}
