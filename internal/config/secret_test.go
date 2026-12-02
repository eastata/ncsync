package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadSecretFileReloadsPrivateAtomicReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app-password")
	if err := os.WriteFile(path, []byte("first-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadSecretFile(path); err != nil || got != "first-secret" {
		t.Fatalf("first secret = %q, err=%v", got, err)
	}
	temporary := path + ".next"
	if err := os.WriteFile(temporary, []byte("rotated-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temporary, path); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadSecretFile(path); err != nil || got != "rotated-secret" {
		t.Fatalf("rotated secret = %q, err=%v", got, err)
	}
}

func TestReadSecretFileRejectsBroadPermissionsAndOversize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app-password")
	if err := os.WriteFile(path, []byte("secret-value"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSecretFile(path); err == nil || strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("broad secret-file permission error = %v", err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, maxSecretBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSecretFile(path); err == nil {
		t.Fatal("oversize secret file was accepted")
	}
}
