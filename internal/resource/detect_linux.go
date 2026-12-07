//go:build linux

package resource

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func detectPlatform(host *Host) {
	for _, name := range cgroupFiles("", "cpu.max") {
		if data, err := os.ReadFile(name); err == nil {
			fields := strings.Fields(string(data))
			if len(fields) == 2 && fields[0] != "max" {
				quota, quotaErr := strconv.ParseFloat(fields[0], 64)
				period, periodErr := strconv.ParseFloat(fields[1], 64)
				if quotaErr == nil && periodErr == nil && quota > 0 && period > 0 {
					applyCPUCeiling(host, quota/period)
				}
			}
		}
	}
	for _, root := range []string{"cpu", "cpu,cpuacct"} {
		for _, quotaName := range cgroupFiles(root, "cpu.cfs_quota_us") {
			periodName := filepath.Join(filepath.Dir(quotaName), "cpu.cfs_period_us")
			quotaData, quotaErr := os.ReadFile(quotaName)
			periodData, periodErr := os.ReadFile(periodName)
			if quotaErr != nil || periodErr != nil {
				continue
			}
			quota, qErr := strconv.ParseFloat(strings.TrimSpace(string(quotaData)), 64)
			period, pErr := strconv.ParseFloat(strings.TrimSpace(string(periodData)), 64)
			if qErr == nil && pErr == nil && quota > 0 && period > 0 {
				applyCPUCeiling(host, quota/period)
			}
		}
	}

	for _, name := range cgroupFiles("", "memory.max") {
		if data, err := os.ReadFile(name); err == nil {
			applyMemoryCeiling(host, strings.TrimSpace(string(data)))
		}
	}
	for _, name := range cgroupFiles("memory", "memory.limit_in_bytes") {
		if data, err := os.ReadFile(name); err == nil {
			applyMemoryCeiling(host, strings.TrimSpace(string(data)))
		}
	}
	var limit unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &limit); err == nil && limit.Cur > 0 {
		host.DescriptorLimit = int64(limit.Cur)
	}
}

func cgroupFiles(controller, filename string) []string {
	group := cgroupPath(controller)
	roots := []string{"/sys/fs/cgroup"}
	if controller != "" {
		roots = []string{filepath.Join("/sys/fs/cgroup", controller)}
	}
	if group == "" {
		group = "/"
	}
	relative := strings.TrimPrefix(filepath.Clean(group), string(filepath.Separator))
	var paths []string
	seen := make(map[string]struct{})
	for _, root := range roots {
		parent := relative
		for {
			directory := root
			if parent != "" && parent != "." {
				directory = filepath.Join(root, parent)
			}
			name := filepath.Join(directory, filename)
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				paths = append(paths, name)
			}
			if parent == "" || parent == "." {
				break
			}
			next := filepath.Dir(parent)
			if next == parent {
				break
			}
			parent = next
		}
	}
	return paths
}

func cgroupPath(controller string) string {
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "/"
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.SplitN(line, ":", 3)
		if len(fields) != 3 {
			continue
		}
		if controller == "" && fields[1] == "" {
			return fields[2]
		}
		attachedControllers := make(map[string]struct{})
		for _, attached := range strings.Split(fields[1], ",") {
			attachedControllers[attached] = struct{}{}
		}
		allFound := true
		for _, expected := range strings.Split(controller, ",") {
			if _, ok := attachedControllers[expected]; !ok {
				allFound = false
				break
			}
		}
		if allFound {
			return fields[2]
		}
	}
	return "/"
}

func applyCPUCeiling(host *Host, limit float64) {
	if limit > 0 && limit < host.CPUs {
		host.CPUs = limit
	}
}

func applyMemoryCeiling(host *Host, raw string) {
	limit, err := strconv.ParseInt(raw, 10, 64)
	if err == nil && limit > 0 && limit < 1<<60 && (host.HardMemoryBytes == 0 || limit < host.HardMemoryBytes) {
		host.HardMemoryBytes = limit
	}
}
