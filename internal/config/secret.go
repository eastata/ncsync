package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const maxSecretBytes = 64 << 10

// ReadSecretFile reads the current secret-file contents. Callers should invoke
// it before authentication probes and reconnects so atomic file replacement
// takes effect without changing the enrolled source identity.
func ReadSecretFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open secret file: %w", err)
	}
	info, statErr := f.Stat()
	if statErr != nil {
		return "", errors.Join(fmt.Errorf("inspect secret file: %w", statErr), f.Close())
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		_ = f.Close()
		return "", errors.New("secret file must be a private regular file")
	}
	data, readErr := io.ReadAll(io.LimitReader(f, maxSecretBytes+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil {
		return "", errors.Join(wrapSecretFileError("read secret file", readErr), wrapSecretFileError("close secret file", closeErr))
	}
	if len(data) == 0 || len(data) > maxSecretBytes {
		return "", errors.New("secret file is empty or exceeds the size limit")
	}
	secret := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if secret == "" {
		return "", errors.New("secret file is empty")
	}
	return secret, nil
}

func wrapSecretFileError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}
