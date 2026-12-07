# Proposal

## Why

The latest ARM64 CI run fails lint because a Linux storage regression-test helper ignores the error returned by `db.Close`. Check the close result so the test handles database cleanup failures and the repository lint gate passes.

## What Changes

- Check and report the error when the helper closes its read-only SQLite database.
- Keep this limited to test cleanup; no runtime behavior, interfaces, or dependencies change.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

None. This is a test-only cleanup correction with no spec-level behavior change.

## Impact

- `cmd/ncsync/storage_linux_test.go`: close-error handling in `linuxScanObservationCount`.
- Validation: pinned lint and Linux storage regression tests.
