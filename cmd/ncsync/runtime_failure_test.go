package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/controller"
	"ncsync/internal/dav"
	"ncsync/internal/diagnostics"
	"ncsync/internal/staging"
	"ncsync/internal/volume"
)

func TestRuntimeFailureDetail(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		advice  string
		session bool
		recover bool
		generic bool
		remote  bool
	}{
		{name: "wrapped EFBIG", err: fmt.Errorf("local write: %w", syscall.EFBIG),
			advice: "the filesystem or service process rejected the operation; check filesystem support and service process limits"},
		{name: "capacity", err: fmt.Errorf("reservation: %w", staging.ErrCapacity), advice: "local storage capacity"},
		{name: "ENOSPC", err: fmt.Errorf("write: %w", syscall.ENOSPC), advice: "local storage capacity", session: true, recover: true},
		{name: "EDQUOT", err: fmt.Errorf("write: %w", syscall.EDQUOT), advice: "local storage quota", session: true, recover: true},
		{name: "permission", err: fmt.Errorf("open: %w", syscall.EACCES), advice: "local storage access permissions", session: true, recover: true},
		{name: "EIO", err: fmt.Errorf("read: %w", syscall.EIO), advice: "local storage I/O", session: true, recover: true},
		{name: "remote request EIO", err: outerError(&dav.RequestError{Method: "GET", Path: "/remote", Cause: syscall.EIO}), generic: true, remote: true},
		{name: "remote request EACCES", err: outerError(&dav.RequestError{Method: "GET", Path: "/remote", Cause: syscall.EACCES}), generic: true, remote: true},
		{name: "remote request EFBIG", err: outerError(&dav.RequestError{Method: "GET", Path: "/remote", Cause: syscall.EFBIG}), generic: true, remote: true},
		{name: "remote operation EIO", err: outerError(&dav.RemoteError{Method: "GET", Path: "/remote", Operation: "download", Cause: syscall.EIO}), generic: true, remote: true},
		{name: "remote operation EACCES", err: outerError(&dav.RemoteError{Method: "GET", Path: "/remote", Operation: "download", Cause: syscall.EACCES}), generic: true, remote: true},
		{name: "remote operation EFBIG", err: outerError(&dav.RemoteError{Method: "GET", Path: "/remote", Operation: "download", Cause: syscall.EFBIG}), generic: true, remote: true},
		{name: "remote status", err: outerError(&dav.StatusError{Method: "GET", Path: "/remote", Code: 503, Status: "503 Service Unavailable"}), generic: true, remote: true},
		{name: "remote recovery marker", err: &dav.RemoteError{Method: "GET", Path: "/remote", Operation: "download", Cause: errStorageSessionRecovery}, generic: true, remote: true},
		{name: "unknown", err: errors.New("unclassified failure"), generic: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			detail := runtimeFailureDetail(test.err)
			if len(detail) > maxRuntimeFailureDetailBytes {
				t.Fatalf("combined detail exceeds bound: %d", len(detail))
			}
			if test.advice != "" && !strings.Contains(detail, test.advice) {
				t.Fatalf("detail %q does not contain local advice %q", detail, test.advice)
			}
			if test.generic && !strings.Contains(detail, "verify server reachability, dependency health, and service logs") {
				t.Fatalf("remote or unknown cause received local advice: %q", detail)
			}
			if test.remote {
				assertNoLocalDiagnosticAdvice(t, detail)
			}
			if got := isStorageSessionFailure(test.err); got != test.session {
				t.Fatalf("storage-session classification = %t, want %t", got, test.session)
			}
			if got := isServeStorageFailure(test.err); got != test.recover {
				t.Fatalf("serve recovery classification = %t, want %t", got, test.recover)
			}
			if test.name == "wrapped EFBIG" && !strings.HasPrefix(detail, test.advice+";") {
				t.Fatalf("EFBIG advice is incomplete or claims a particular limit: %q", detail)
			}
		})
	}

	for _, kind := range []string{"request", "operation"} {
		for _, remoteFirst := range []bool{false, true} {
			remote := makeRemoteFailure(kind, syscall.EIO)
			local := fmt.Errorf("local device: %w", syscall.EIO)
			nestedRemote := errors.Join(errors.New("remote branch"), errors.Join(remote, errors.New("remote sibling")))
			nestedLocal := errors.Join(errors.New("local branch"), local)
			var joined error
			if remoteFirst {
				joined = errors.Join(nestedRemote, nestedLocal)
			} else {
				joined = errors.Join(nestedLocal, nestedRemote)
			}
			joined = fmt.Errorf("combined operation: %w", errors.Join(errors.New("outer sibling"), joined))
			detail := runtimeFailureDetail(joined)
			if !strings.Contains(detail, "local storage I/O") ||
				!isStorageSessionFailure(joined) || !isServeStorageFailure(joined) {
				t.Fatalf("local failure was not selected for %s join (remote first %t): %q", kind, remoteFirst, detail)
			}
			if !errors.Is(joined, syscall.EIO) {
				t.Fatal("branch-aware matching changed errors.Is visibility")
			}
			switch remote := remote.(type) {
			case *dav.RequestError:
				var got *dav.RequestError
				if !errors.As(joined, &got) || got != remote {
					t.Fatalf("branch-aware matching changed RequestError visibility: %v", joined)
				}
			case *dav.RemoteError:
				var got *dav.RemoteError
				if !errors.As(joined, &got) || got != remote {
					t.Fatalf("branch-aware matching changed RemoteError visibility: %v", joined)
				}
			}
		}
	}
	for _, remoteFirst := range []bool{false, true} {
		remote := makeRemoteFailure("operation", syscall.EACCES)
		local := fmt.Errorf("local device: %w", syscall.EIO)
		var joined error
		if remoteFirst {
			joined = errors.Join(remote, errors.Join(errors.New("local branch"), local))
		} else {
			joined = errors.Join(errors.Join(errors.New("local branch"), local), remote)
		}
		if !strings.Contains(runtimeFailureDetail(joined), "local storage I/O") ||
			!isStorageSessionFailure(joined) || !isServeStorageFailure(joined) {
			t.Fatalf("distinct local failure was not selected (remote first %t): %q", remoteFirst, runtimeFailureDetail(joined))
		}
		if !errors.Is(joined, syscall.EIO) || !errors.Is(joined, syscall.EACCES) {
			t.Fatal("mixed matching changed errors.Is visibility")
		}
		var got *dav.RemoteError
		if !errors.As(joined, &got) || got != remote {
			t.Fatal("mixed matching changed RemoteError visibility")
		}
	}

	marker := storageRecoveryError(errors.New("retry session"))
	if isStorageSessionFailure(marker) || !isServeStorageFailure(marker) {
		t.Fatal("explicit local recovery marker behavior changed")
	}
	remoteMarkerJoin := errors.Join(
		&dav.RequestError{Method: "GET", Path: "/remote", Cause: errStorageSessionRecovery},
		errors.New("unrelated"),
	)
	if isServeStorageFailure(remoteMarkerJoin) {
		t.Fatal("remote-only recovery marker triggered local recovery")
	}
	if !errors.Is(remoteMarkerJoin, errStorageSessionRecovery) {
		t.Fatal("remote boundary pruning changed errors.Is visibility")
	}

	for _, local := range []error{volume.ErrIdentity, volume.ErrLocked} {
		if !isStorageSessionFailure(fmt.Errorf("wrapped: %w", local)) {
			t.Fatalf("existing volume session cause %v was not retained", local)
		}
	}
	if isStorageSessionFailure(fmt.Errorf("wrapped: %w", syscall.EFBIG)) ||
		isStorageSessionFailure(staging.ErrCapacity) {
		t.Fatal("ordinary retry causes were marked as storage-session failures")
	}
}

func outerError(err error) error {
	return fmt.Errorf("outer operation: %w", errors.Join(errors.New("sibling"), err))
}

func makeRemoteFailure(kind string, cause error) error {
	switch kind {
	case "request":
		return &dav.RequestError{Method: "GET", Path: "/remote", Cause: cause}
	default:
		return &dav.RemoteError{Method: "GET", Path: "/remote", Operation: "download", Cause: cause}
	}
}

func assertNoLocalDiagnosticAdvice(t *testing.T, detail string) {
	t.Helper()
	lower := strings.ToLower(detail)
	for _, word := range []string{"local", "storage", "filesystem", "file-size", "capacity", "quota", "permission", "mount"} {
		if strings.Contains(lower, word) {
			t.Errorf("remote detail contains local diagnostic word %q: %q", word, detail)
		}
	}
}

func TestRuntimeFailureVisibility(t *testing.T) {
	t.Run("local work failures retry, retain cause, and log one bounded detail", func(t *testing.T) {
		for _, test := range []struct {
			name   string
			err    error
			advice string
		}{
			{name: "file too large", err: fmt.Errorf("write /safe/cache/large.bin offset=4096 extent=8192 password=fixture-secret: %w", syscall.EFBIG),
				advice: "filesystem or service process rejected"},
			{name: "capacity admission", err: fmt.Errorf("reserve /safe/cache/large.bin extent=8192 password=fixture-secret: %w", staging.ErrCapacity),
				advice: "verify available local storage capacity"},
		} {
			t.Run(test.name, func(t *testing.T) {
				var sink bytes.Buffer
				logger, handler := diagnostics.NewLogger(&sink, diagnostics.LogOptions{})
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				runs := 0
				var waitingErr error
				var waitingRetry time.Duration
				err := runScheduler(ctx, schedulerOptions{
					Run: func(context.Context) error {
						runs++
						if runs <= 3 {
							return test.err
						}
						return nil
					},
					Logger: logger, Poll: time.Hour, RetryMin: time.Millisecond, RetryMax: time.Millisecond,
					Jitter:         func(delay time.Duration) time.Duration { return delay },
					StorageFailure: isServeStorageFailure,
					StateChanged: func(state controller.State, stateErr error, retry time.Duration) {
						if state == controller.StateWaiting {
							waitingErr = stateErr
							waitingRetry = retry
						} else if state == controller.StateIdle && runs == 4 {
							cancel()
						}
					},
				})
				closeCtx, closeCancel := context.WithTimeout(context.Background(), time.Second)
				defer closeCancel()
				if closeErr := handler.Close(closeCtx); closeErr != nil {
					t.Fatalf("close diagnostics logger: %v", closeErr)
				}
				if err != nil || runs != 4 {
					t.Fatalf("scheduler runs=%d err=%v", runs, err)
				}
				if waitingErr == nil || !errors.Is(waitingErr, test.err) {
					t.Fatalf("waiting state lost failure cause: %v", waitingErr)
				}

				records := decodeRuntimeLogs(t, sink.Bytes())
				failures, recovered := 0, 0
				for _, record := range records {
					switch record.Event {
					case "failure":
						failures++
						if record.Component != "runtime" || record.Fields["class"] != "storage" ||
							record.Fields["retry_after"] != waitingRetry.String() {
							t.Fatalf("failure record lacks bounded storage retry fields: %+v", record)
						}
						for _, detail := range []string{test.advice, "/safe/cache/large.bin", "extent=8192"} {
							if !strings.Contains(record.Message, detail) {
								t.Errorf("failure detail %q missing %q", record.Message, detail)
							}
						}
					case "recovered":
						recovered++
					}
				}
				if failures != 1 || recovered != 1 {
					t.Fatalf("repeated failure logs=%d recovered logs=%d records=%+v", failures, recovered, records)
				}
				if strings.Contains(sink.String(), "fixture-secret") {
					t.Fatalf("diagnostics leaked a secret: %s", sink.String())
				}
				if strings.Contains(sink.String(), "runtime work failed; retry scheduled") ||
					strings.Contains(sink.String(), "runtime work is waiting for recovery") {
					t.Fatalf("duplicate generic runtime warning remains: %s", sink.String())
				}
			})
		}
	})

	t.Run("remote DAV body errors stay ordinary and have no local status advice", func(t *testing.T) {
		for _, remoteErr := range []error{
			&dav.RequestError{Method: "GET", Path: "/remote/item", Cause: fmt.Errorf("body read: %w", syscall.EIO)},
			&dav.RemoteError{Method: "GET", Path: "/remote/item", Operation: "download body", Cause: fmt.Errorf("body read: %w", syscall.EACCES)},
		} {
			var sink bytes.Buffer
			logger, handler := diagnostics.NewLogger(&sink, diagnostics.LogOptions{})
			ctx, cancel := context.WithCancel(context.Background())
			runs := 0
			var waitingErr error
			err := runScheduler(ctx, schedulerOptions{
				Run: func(context.Context) error {
					runs++
					if runs == 1 {
						return remoteErr
					}
					return nil
				},
				Logger: logger, Poll: time.Hour, RetryMin: time.Millisecond, RetryMax: time.Millisecond,
				Jitter:         func(delay time.Duration) time.Duration { return delay },
				StorageFailure: isServeStorageFailure,
				StateChanged: func(state controller.State, stateErr error, _ time.Duration) {
					if state == controller.StateWaiting {
						waitingErr = stateErr
					} else if state == controller.StateIdle && runs == 2 {
						cancel()
					}
				},
			})
			closeCtx, closeCancel := context.WithTimeout(context.Background(), time.Second)
			closeErr := handler.Close(closeCtx)
			closeCancel()
			cancel()
			if closeErr != nil || err != nil || runs != 2 || !errors.Is(waitingErr, syscall.EIO) && !errors.Is(waitingErr, syscall.EACCES) {
				t.Fatalf("remote retry runs=%d waiting=%v scheduler=%v logger=%v", runs, waitingErr, err, closeErr)
			}
			for _, record := range decodeRuntimeLogs(t, sink.Bytes()) {
				if record.Event == "failure" {
					if record.Fields["class"] == "storage" {
						t.Fatalf("remote failure received storage class: %+v", record)
					}
					assertNoLocalDiagnosticAdvice(t, record.Message)
				}
			}
			progress, readiness, reason := controllerStatus(controller.StateWaiting, remoteErr)
			status, statusErr := encodeStatus(statusSnapshot{Progress: progress, Readiness: readiness,
				RetryReason: reason, BlockedReason: actionableBlockedReason(reason)})
			if statusErr != nil {
				t.Fatal(statusErr)
			}
			if strings.Contains(status.Message, "/remote/item") || reason == "storage_io" {
				t.Fatalf("remote cause leaked into or changed finite status: %s", status.Message)
			}
		}
	})

	t.Run("DAV-wrapped volume sentinels remain remote-only across joins", func(t *testing.T) {
		for _, sentinel := range []struct {
			name string
			err  error
		}{
			{name: "identity", err: volume.ErrIdentity},
			{name: "not enrolled", err: volume.ErrNotEnrolled},
			{name: "unsupported", err: volume.ErrUnsupported},
			{name: "locked", err: volume.ErrLocked},
		} {
			t.Run(sentinel.name, func(t *testing.T) {
				remote := &dav.RequestError{Method: "GET", Path: "/remote/item",
					Cause: fmt.Errorf("remote metadata cause: %w", sentinel.err)}
				if got := runtimeErrorClass(remote); got != "dependency_or_internal" {
					t.Fatalf("remote-only volume sentinel class=%q, want dependency_or_internal", got)
				}
				var written bytes.Buffer
				if code := report(&written, 3, "%s", renderRuntimeFailure(remote)); code != 3 {
					t.Fatalf("remote CLI report exit code=%d", code)
				}
				output := written.String()
				for _, localAdvice := range []string{
					"verify the configured storage root",
					"verify storage access",
					"free capacity",
					"mount availability",
					"service-volume capacity",
				} {
					if strings.Contains(output, localAdvice) {
						t.Fatalf("remote report claims local storage advice %q: %s", localAdvice, output)
					}
				}
				progress, readiness, reason := controllerStatus(controller.StateWaiting, remote)
				status, err := encodeStatus(statusSnapshot{Progress: progress, Readiness: readiness,
					RetryReason: reason, BlockedReason: actionableBlockedReason(reason)})
				if err != nil {
					t.Fatal(err)
				}
				if reason != "dependency_or_internal" ||
					strings.Contains(status.Message, "verify_storage_root_enrollment_and_writer_exclusion") ||
					strings.Contains(status.Message, "storage_identity") {
					t.Fatalf("remote-only cause claimed local storage status: %s", status.Message)
				}

				local := fmt.Errorf("independent local volume failure: %w", sentinel.err)
				for _, remoteFirst := range []bool{false, true} {
					var joined error
					if remoteFirst {
						joined = errors.Join(remote, local)
					} else {
						joined = errors.Join(local, remote)
					}
					if got := runtimeErrorClass(joined); got != "storage_identity" {
						t.Errorf("local mixed cause class=%q, want storage_identity (remote first %t)", got, remoteFirst)
					}
					if !errors.Is(joined, sentinel.err) {
						t.Errorf("mixed matching changed errors.Is for %s (remote first %t)", sentinel.name, remoteFirst)
					}
				}
			})
		}
	})

	t.Run("independent joined local I/O still requests storage recovery", func(t *testing.T) {
		remote := &dav.RequestError{Method: "GET", Path: "/remote/item", Cause: syscall.EACCES}
		local := fmt.Errorf("local cache read: %w", syscall.EIO)
		joined := errors.Join(remote, local)
		err := runScheduler(context.Background(), schedulerOptions{
			Run:            func(context.Context) error { return joined },
			Logger:         slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
			StorageFailure: isServeStorageFailure,
		})
		if !errors.Is(err, errStorageSessionRecovery) || !errors.Is(err, syscall.EIO) {
			t.Fatalf("joined local I/O did not enter storage recovery: %v", err)
		}
	})

	t.Run("one-shot and CLI output retain safe details while status stays finite", func(t *testing.T) {
		failure := fmt.Errorf("write /safe/cache/large.bin offset=4096 extent=8192 password=fixture-secret: %w", syscall.EFBIG)
		repository := &oneShotTestRepository{recordAllowed: true}
		result, err := runOneShot(
			context.Background(),
			func(context.Context) (bool, error) { return true, nil },
			func(context.Context) error { return failure },
			repository,
			func(context.Context, int) error { return nil },
			func() time.Time { return time.Unix(1_700_000_000, 0) },
		)
		if err != nil || result.ExitCode != 3 {
			t.Fatalf("one-shot result=%+v err=%v", result, err)
		}
		for _, detail := range []string{"filesystem or service process rejected", "/safe/cache/large.bin", "extent=8192"} {
			if !strings.Contains(result.Message, detail) {
				t.Errorf("one-shot output %q missing %q", result.Message, detail)
			}
		}
		if strings.Contains(result.Message, "fixture-secret") {
			t.Fatalf("one-shot output leaked a secret: %q", result.Message)
		}

		var written bytes.Buffer
		if code := report(&written, 3, "%s", renderRuntimeFailure(failure)); code != 3 {
			t.Fatalf("CLI report exit code=%d", code)
		}
		for _, detail := range []string{"storage_io", "/safe/cache/large.bin", "extent=8192"} {
			if !strings.Contains(written.String(), detail) {
				t.Errorf("actual CLI report output %q missing %q", written.String(), detail)
			}
		}
		if strings.Contains(written.String(), "fixture-secret") {
			t.Fatalf("actual CLI report leaked a secret: %q", written.String())
		}

		for _, localFailure := range []error{failure, fmt.Errorf("reservation failed: %w", staging.ErrCapacity)} {
			progress, readiness, reason := controllerStatus(controller.StateWaiting, localFailure)
			status, statusErr := encodeStatus(statusSnapshot{Progress: progress, Readiness: readiness,
				RetryReason: reason, BlockedReason: actionableBlockedReason(reason)})
			if statusErr != nil {
				t.Fatal(statusErr)
			}
			if reason != "storage_io" || !strings.Contains(status.Message, "verify_storage_access_capacity_and_mount_state") ||
				strings.Contains(status.Message, "/safe/cache/large.bin") || strings.Contains(status.Message, "extent=8192") {
				t.Fatalf("local failure status is not finite/path-free: %s", status.Message)
			}
		}
	})
}

type runtimeLogRecord struct {
	Component string            `json:"component"`
	Event     string            `json:"event"`
	Message   string            `json:"message"`
	Fields    map[string]string `json:"fields"`
}

func decodeRuntimeLogs(t *testing.T, data []byte) []runtimeLogRecord {
	t.Helper()
	var records []runtimeLogRecord
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var record runtimeLogRecord
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatalf("decode diagnostics record %q: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}
