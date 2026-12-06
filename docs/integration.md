# Disposable Nextcloud integration stack

The root `docker-compose.yml` is for development/integration only, not for
production data or credentials.

## Real-service gates

Requirements: Docker Desktop with Compose v2, `curl`, `openssl`, `tar`, and
outbound access for the pinned container images and notify_push archive.

The integration runner is currently unavailable; no real-service gate is
provided by this working tree.

The Compose configuration includes a Toxiproxy API on `127.0.0.1:18474`.
