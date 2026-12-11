package main

import (
	"reflect"
	"syscall"
	"unicode/utf8"

	"ncsync/internal/dav"
	"ncsync/internal/diagnostics"
	"ncsync/internal/publisher"
	"ncsync/internal/staging"
	"ncsync/internal/volume"
)

const (
	maxRuntimeFailureDetailBytes = 768
	maxFailureTreeNodes          = 4096
)

type localFailureMatches struct {
	session         bool
	recovery        bool
	publisher       bool
	failedOpenClose bool
	identity        bool
	capacity        bool
	fileTooLarge    bool
	quota           bool
	permission      bool
	io              bool
}

// matchLocalFailures walks each error branch independently. Remote DAV wrappers
// mark provenance, so their causes must not be reinterpreted as local failures.
func matchLocalFailures(err error) localFailureMatches {
	var matches localFailureMatches
	if err == nil {
		return matches
	}
	pending := []error{err}
	visited := 0
	for len(pending) > 0 && visited < maxFailureTreeNodes {
		last := len(pending) - 1
		current := pending[last]
		pending = pending[:last]
		if current == nil {
			continue
		}
		visited++
		if isRemoteFailureBoundary(current) {
			continue
		}

		switch {
		case sameError(current, errStorageSessionRecovery):
			matches.recovery = true
		case sameError(current, errFailedEngineOpenClose):
			matches.failedOpenClose = true
		case sameError(current, publisher.ErrBlocked), sameError(current, publisher.ErrNeedsReplay):
			matches.recovery = true
			matches.publisher = true
		case sameError(current, volume.ErrIdentity), sameError(current, volume.ErrLocked):
			matches.identity = true
			matches.session = true
		case sameError(current, staging.ErrCapacity):
			matches.capacity = true
		case isErrno(current, syscall.EFBIG):
			matches.fileTooLarge = true
		case isErrno(current, syscall.ENOSPC):
			matches.capacity = true
			matches.session = true
		case isErrno(current, syscall.EDQUOT):
			matches.quota = true
			matches.session = true
		case isErrno(current, syscall.EACCES), isErrno(current, syscall.EPERM):
			matches.permission = true
			matches.session = true
		case isErrno(current, syscall.EIO):
			matches.io = true
			matches.session = true
		case isErrno(current, syscall.EROFS), isErrno(current, syscall.ENODEV),
			isErrno(current, syscall.ENOTCONN), isErrno(current, syscall.ESTALE),
			isErrno(current, syscall.ENOENT):
			matches.session = true
		}

		if joined, ok := current.(interface{ Unwrap() []error }); ok {
			children := joined.Unwrap()
			remaining := maxFailureTreeNodes - visited - len(pending)
			if remaining > 0 {
				if len(children) > remaining {
					children = children[:remaining]
				}
				pending = append(pending, children...)
			}
			continue
		}
		if wrapped, ok := current.(interface{ Unwrap() error }); ok {
			pending = append(pending, wrapped.Unwrap())
		}
	}
	return matches
}

func isRemoteFailureBoundary(err error) bool {
	switch err.(type) {
	case *dav.RequestError, *dav.StatusError, *dav.RemoteError:
		return true
	default:
		return false
	}
}

func sameError(left, right error) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	typeOf := reflect.TypeOf(left)
	return typeOf == reflect.TypeOf(right) && typeOf.Comparable() && left == right
}

func isErrno(err error, target syscall.Errno) bool {
	value, ok := err.(syscall.Errno)
	return ok && value == target
}

// runtimeFailureDetail pairs finite local advice with redacted bounded context.
func runtimeFailureDetail(err error) string {
	matches := matchLocalFailures(err)
	if matches.publisher {
		return "publisher recovery required; durable publication will be replayed"
	}
	advice := "verify server reachability, dependency health, and service logs"
	switch {
	case matches.identity:
		advice = "verify the configured storage root and writer exclusion"
	case matches.fileTooLarge:
		advice = "the filesystem or service process rejected the operation; check filesystem support and service process limits"
	case matches.capacity:
		advice = "verify available local storage capacity"
	case matches.quota:
		advice = "verify the local storage quota"
	case matches.permission:
		advice = "verify local storage access permissions"
	case matches.io:
		advice = "verify local storage I/O and mount availability"
	}
	detail := diagnostics.SafeDetail(errorString(err))
	result := advice
	if detail != "" {
		result += "; " + detail
	}
	return truncateFailureDetail(result)
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func truncateFailureDetail(value string) string {
	if len(value) <= maxRuntimeFailureDetailBytes {
		return value
	}
	value = value[:maxRuntimeFailureDetailBytes]
	for !isValidUTF8(value) {
		value = value[:len(value)-1]
	}
	return value
}

func isValidUTF8(value string) bool {
	return utf8.ValidString(value)
}
