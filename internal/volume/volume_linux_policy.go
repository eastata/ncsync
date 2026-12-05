//go:build linux

package volume

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

type mountInfo struct {
	id     uint64
	major  uint32
	minor  uint32
	root   string
	point  string
	fstype string
	source string
}

type expectedIdentity struct {
	major  uint32
	minor  uint32
	root   string
	fstype string
	source string
}

type dedicatedMountPolicy struct{}

func (dedicatedMountPolicy) revalidateRoot(g *Guard) error {
	mounts, err := readMountInfo()
	if err != nil {
		return fmt.Errorf("revalidate mount table: %w", err)
	}
	mounted, err := expectedMount(mounts, g.rootPath, g.expected)
	if err != nil {
		return err
	}
	for _, candidate := range mounts {
		if strings.HasPrefix(candidate.point, g.rootPath+string(filepath.Separator)) {
			return fmt.Errorf("%w: nested mount appeared below service-volume root", ErrIdentity)
		}
	}
	if mounted != g.mount {
		return fmt.Errorf("%w: mount identity changed; fresh enrollment/runtime handles are required", ErrIdentity)
	}
	fresh, err := openRootDirectory(g.rootPath)
	if err != nil {
		return err
	}
	if err := errors.Join(verifyRootStat(fresh, mounted), fresh.Close()); err != nil {
		return err
	}
	return nil
}
