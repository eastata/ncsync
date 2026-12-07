//go:build darwin

package resource

import "golang.org/x/sys/unix"

func detectPlatform(host *Host) {
	var limit unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &limit); err == nil && limit.Cur > 0 {
		host.DescriptorLimit = int64(limit.Cur)
	}
}
