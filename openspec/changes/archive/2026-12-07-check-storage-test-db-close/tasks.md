# Tasks

## Implementation

- [x] T01: Check SQLite close errors in the Linux storage test helper
  Scope: `cmd/ncsync/storage_linux_test.go`
  Acceptance: `linuxScanObservationCount` reports any `db.Close` error, including when its query fails, while preserving its existing query/count behavior; `make lint` no longer reports the ignored close error.
  Category: linux-storage
  Environment: linux
  Validation: `go test -race ./cmd/ncsync`

## Final validation

- `go vet ./...`
- `make lint`
- `make workflow-test`
- `go test -race ./...`

## Linux validation

- `go test -race ./cmd/ncsync`
- `go test -race ./...`
