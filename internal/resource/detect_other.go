//go:build !linux && !darwin

package resource

func detectPlatform(*Host) {}
