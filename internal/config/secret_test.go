package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadSecretFileTrimsOneLineEnding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte("  fixture secret  \r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ReadSecretFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != "  fixture secret  " {
		t.Fatalf("secret = %q", got)
	}
}

func TestReadSecretFileRejectsUnsafeAndInvalidFiles(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name string
		mode os.FileMode
		data []byte
	}{
		{name: "group readable", mode: 0o640, data: []byte("secret")},
		{name: "empty", mode: 0o600},
		{name: "newline only", mode: 0o600, data: []byte("\r\n")},
		{name: "oversized", mode: 0o600, data: []byte(strings.Repeat("x", maxSecretBytes+1))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "-"))
			if err := os.WriteFile(path, tc.data, tc.mode); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, tc.mode); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadSecretFile(path); err == nil {
				t.Fatal("ReadSecretFile succeeded for invalid secret file")
			}
		})
	}
}

func TestReadSecretFileRequiresRegularFile(t *testing.T) {
	if _, err := ReadSecretFile(t.TempDir()); err == nil {
		t.Fatal("ReadSecretFile accepted a directory")
	}
}
