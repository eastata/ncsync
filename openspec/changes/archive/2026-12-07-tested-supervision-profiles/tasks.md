# Tasks

## Implementation

- [x] T01: Document and check the three supervised deployment profiles
  Scope: `README.md`, `internal/deployment/*`
  Acceptance: Provide runnable default, minimal and max settings and a complete hardened single-container recipe as specified in design; retain existing provisioning, supervisor grace, delayed retry and bounded log guidance. Explain budget ceilings and explicitly distinguish static recipe checks from real boot, systemd and R2 performance evidence. Add Docker-free tests that check the documented profile and supervisor values and hardening settings.
  Category: host-unit
  Environment: host
  Validation: `go test -race ./internal/deployment ./internal/config`

- [x] T02: Exercise profile container lifecycle with disposable Docker
  Scope: `scripts/integration.sh`, `docker-compose.yml`, `integration/*`
  Acceptance: Extend the existing isolated Compose runner to exercise each documented profile, inspect effective container security and resource settings without disclosing secrets, verify startup and fixture bytes, require clean graceful stop, restart with the same persisted enrollment/state, and recheck fixture bytes and offline status. Use bounded waits and the existing isolated cleanup; preserve the existing ordered scenarios. Do not claim to test actual systemd, host boot or performance.
  Category: compose-functional
  Environment: compose
  Validation: `scripts/integration.sh`

## Final validation

- `go vet ./...`
- `make lint`
- `make workflow-test`
- `go test -race ./...`
- `scripts/integration.sh`

## Linux validation

- `go test -race ./...`
