# Coding standards

These are project standards for new and changed work, independent of whether
the current implementation already satisfies them.

## Go and design

- Use the Go version pinned by `.go-version` and `go.mod`. Run `gofmt` on Go
  changes and use idiomatic names, small cohesive packages and explicit ownership
  of goroutines, resources and cancellation. Prefer standard library facilities
  and minimal, maintained dependencies.
- Use `golangci-lint run ./...` as the Go linter; maintain a checked-in,
  version-compatible lint configuration and pin the linter version when adding
  automated tooling. Use `go vet ./...` as an additional check. Fix findings;
  narrowly scoped suppressions require a reason. Do not silently disable checks
  to make a change pass.
- Wrap errors with actionable context while preserving error identity; classify
  retryable, fatal and cancellation outcomes explicitly. Check write, flush,
  sync, rename and close errors whenever they affect correctness. Do not leak
  secrets through errors, structured logs, URLs, metrics, tests or fixtures.
- Make concurrent work bounded, cancellation-aware and race-free. Stream large
  payloads; cap externally supplied inputs. Document and test ownership,
  invariants, on-disk formats, durability assumptions and compatibility when
  changing persistence, deletion, filesystem operations or protocols.
- Favor safe defaults and low idle overhead. Design resource controls for small
  devices but permit measured scaling. Keep the service portable across target
  Linux platforms and independent of shell commands at runtime.

## Tests and checks

- Add focused tests for meaningful behavior and regressions with each functional
  change. Cover failure/recovery, cancellation, concurrency and crash/restart
  boundaries when relevant; test externally visible guarantees rather than
  restating implementation details. Keep tests deterministic, isolated and
  independent of real credentials or external services.
- Run `go vet ./...`, `golangci-lint run ./...` and `go test -race ./...` after
  every delivered change, including documentation. Run targeted integration or
  platform checks when the change warrants them. Report unavailable tools,
  failures and unrun checks accurately; do not silently skip them. Run focused,
  likely-to-fail checks first, and do not repeat an identical successful check
  on the same tree and environment in one session. A focused check does not
  replace a required common gate.
- Maintain a Docker Compose stack in the project **for development and
  integration testing only**, runnable on macOS with Docker Desktop. It should
  provide an isolated, reproducible Nextcloud test environment and ncsync,
  readiness checks, disposable fixtures/volumes, clear setup/teardown, and a way
  to exercise real end-to-end behavior without production secrets. Test relevant
  interruption/restart and cleanup scenarios. The development stack and smoke
  command are documented in [integration testing](integration.md).
- Test Linux images for the scoped target architecture and relevant runtime
  assumptions. macOS Docker integration is not device-specific evidence; record
  device behavior as unverified when it has not been tested.

## Documentation

- Keep the root README and examples short, accurate and focused on end-user
  setup, configuration and behavior. Do not include agent-specific workflows or
  copy real secrets into examples.
- Keep `docs/` focused on agents: use a small index and task-specific pages that
  link to the relevant files, tests and authoritative external sources. Separate
  desired requirements from current implementation, note limitations and update
  the relevant pages when behavior, architecture or standards change.
