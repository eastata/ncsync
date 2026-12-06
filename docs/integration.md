# Disposable Nextcloud integration stack

The root `docker-compose.yml` is for development/integration only, not for
production data or credentials.

## Real-service gates

Requirements: Docker Desktop with Compose v2, `curl`, `openssl`, `tar`, and
outbound access for the pinned container images and notify_push archive.

The integration runner is currently unavailable; no real-service gate is
provided by this working tree.

Storage regression tests run directly on Linux with
`go test -race ./cmd/ncsync ./internal/config ./internal/diagnostics`.
They use disposable ordinary directories, without device mounts or elevated
capabilities, and cover enrollment, writer exclusion, scan commit, staged
publication/reopen/replay, read-only offline status, lost state and root
replacement. They do not contact Nextcloud or simulate a physical power loss.

The Compose configuration includes a Toxiproxy API on `127.0.0.1:18474`.
