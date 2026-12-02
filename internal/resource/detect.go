package resource

import "runtime"

// Detect reports process-visible allocation limits supported by this platform.
func Detect() Host {
	host := Host{CPUs: float64(runtime.NumCPU())}
	detectPlatform(&host)
	return host
}
