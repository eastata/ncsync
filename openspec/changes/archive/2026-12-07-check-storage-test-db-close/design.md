# Design

## Context

See proposal.md. `linuxScanObservationCount` in `cmd/ncsync/storage_linux_test.go` opens a read-only SQLite handle for storage regression assertions. Its deferred close currently discards the error. The helper reports failures through `testing.T` and must still close the handle if a query assertion fails.

## Goals / Non-Goals

**Goals:**
- Make a database-close failure fail the test and satisfy the pinned errcheck lint.
- Preserve the helper's existing query and count behavior.

**Non-Goals:**
- Change runtime database ownership or `Repository.Close`.
- Add storage behavior, dependencies, or user-facing documentation.

## Decisions

- Keep cleanup local to the helper and report a failed `db.Close` through the test (`t.Errorf`) from deferred cleanup. This checks close errors on both normal return and query-failure paths. Returning the close error through a new helper signature would require changing every call site without improving the test result.
- Use the focused Linux storage regression command to exercise this Linux-only test file; use the repository-pinned `make lint` gate to verify the reported CI failure is resolved.

## Risks / Trade-offs

- A close failure may be reported alongside an earlier test failure → deferred cleanup still runs and adds the close failure to the test output.

## Migration Plan

Not applicable; this changes test cleanup only.
