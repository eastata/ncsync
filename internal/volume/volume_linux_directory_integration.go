//go:build linux && integration

package volume

import (
	"errors"

	"ncsync/internal/config"
)

// EnrollDirectoryForRepositoryTest exposes internal enrollment only to the
// Linux integration-tagged state fixture.
func EnrollDirectoryForRepositoryTest(generation config.Generation) error {
	return enrollDirectoryStorage(generation)
}

// OpenDirectorySessionForRepositoryTest exposes a descriptor-validated
// production guard only to the Linux integration-tagged state fixture.
func OpenDirectorySessionForRepositoryTest(generation config.Generation) (*Guard, error) {
	guard, err := openDirectorySessionExisting(generation)
	if err != nil {
		return nil, err
	}
	if err := guard.checkDescriptor(generation); err != nil {
		return nil, errors.Join(err, guard.Close())
	}
	return guard, nil
}
