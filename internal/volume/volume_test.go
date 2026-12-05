package volume

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"ncsync/internal/config"
)

func TestDirectoryStorageCheckAndEnrollment(t *testing.T) {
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
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}

	if err := Check(generation); err == nil {
		t.Error("Check(directory) unexpectedly accepted an unenrolled root")
	} else if runtime.GOOS == "linux" && !errors.Is(err, ErrIdentity) {
		t.Errorf("Check(directory) = %v, want ErrIdentity for missing permanent lock", err)
	} else if runtime.GOOS != "linux" && !errors.Is(err, ErrUnsupported) {
		t.Errorf("Check(directory) = %v, want ErrUnsupported on this platform", err)
	}
	if err := Enroll(generation); runtime.GOOS == "linux" {
		if err != nil {
			t.Fatalf("Enroll(directory) = %v", err)
		}
		if err := Check(generation); err != nil {
			t.Fatalf("Check(directory) after enrollment = %v", err)
		}
	} else if !errors.Is(err, ErrUnsupported) {
		t.Errorf("Enroll(directory) = %v, want ErrUnsupported on this platform", err)
	}
	if _, err := StatusSocketPath(generation); !errors.Is(err, ErrUnsupportedMode) {
		t.Errorf("StatusSocketPath(directory) = %v, want ErrUnsupportedMode", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" && len(entries) == 0 {
		t.Fatal("directory-mode enrollment did not create service artifacts")
	}
	if runtime.GOOS != "linux" && len(entries) != 0 {
		t.Fatalf("unsupported directory-mode enrollment modified the configured root: %v", entries)
	}
}
