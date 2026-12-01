# ncsync

One-way (server → local) Nextcloud mirror, built for many small files, low
bandwidth and Raspberry Pi class hardware. Uses Go plus the pure-Go Gorilla
WebSocket package for Nextcloud Client Push; builds without CGO.

## How it works

Nextcloud changes the etag of every parent directory when any file changes.

1. Each pass starts with **one** `PROPFIND Depth:0` on the root. Same etag as last
   time → nothing to do, pass ends.
2. Otherwise it walks down, listing (`Depth:1`) **only directories whose etag
   changed**, in parallel, and downloads only changed files (bounded worker pool,
   HTTP/2 keep-alive, gzip for XML).
3. A directory's etag is stored **only after everything below it succeeded**, so
   failures and crashes are retried automatically on the next pass.
4. Downloads are verified (size and SHA256/SHA1/MD5 when the server has one),
   get the server mtime, then are renamed into place. Small and non-resumable
   downloads use disposable `.<name>.~<hex>` files. Eligible large files use
   desktop-client-ignored sibling payload/manifest files and resume from a
   durable byte checkpoint after a failed pass, shutdown, or restart.

Large-file checkpoints are written every 64 MiB, with a payload fsync and an
atomic manifest update. This trades additional disk I/O for retaining verified
progress; a crash can lose the uncheckpointed window, which is downloaded again.
Resume requires a known size and a strong HTTP ETag. When those are unavailable,
or when the server ignores Range, ncsync safely falls back to a full download.
Only complete, size- and checksum-validated files replace the destination.

## Run locally

Install the Go version pinned by `.go-version` (for example, with goenv):

```bash
goenv install
```

```bash
export NC_URL=https://cloud.example.com
export NC_USER=your-login
export NC_APP_PASSWORD=xxxxx-xxxxx-xxxxx-xxxxx-xxxxx   # Settings > Security
export NC_DEST=$PWD/data NC_STATE=$PWD/state/ncsync.state
export NC_ONCE=true NC_LOG_LEVEL=debug NC_REMOTE_PATH=SomeSmallFolder

go run ./cmd/ncsync          # first pass
go run ./cmd/ncsync          # second pass: should log "no changes"
```

Tip: start with `NC_REMOTE_PATH` pointing at a small folder. `NC_ONCE=true`
performs one normal sync pass and skips push setup.

## Run in Docker (Raspberry Pi)

```bash
cp .env.example .env && nano .env
mkdir -p data state && sudo chown 1000:1000 data state
docker compose up -d --build
docker compose logs -f
```

Cross-build on a PC for a Pi: `docker buildx build --platform linux/arm64 -t ncsync .`
(`linux/arm/v7` for 32-bit OS).

## Client Push prerequisites

Continuous push operation requires the Nextcloud server-side **Client Push**
app (`notify_push`) to be installed and configured, its push daemon running,
and Redis configured as required by that app. The server must advertise its
WebSocket endpoint through Nextcloud capabilities, and any reverse proxy or
ingress between ncsync and Nextcloud must support and forward WebSocket
connections. Follow the upstream
[notify_push installation and configuration instructions](https://github.com/nextcloud/notify_push#installation),
including `occ notify_push:setup` (run the command as the Nextcloud server
administrator, with the URL appropriate to your server/proxy).

The client defaults to `NC_PUSH=auto`: when push discovery or connection is
unavailable, it logs the reason and uses the normal `NC_POLL` interval until
push is healthy. `NC_PUSH=off` always uses polling. `NC_PUSH=required` fails
startup if the initial push setup cannot become ready; after a later disconnect
it reconnects without polling fallback. Once connected, the listener maintains
WebSocket heartbeat traffic, so “zero idle traffic” means no periodic DAV
polling, not no network packets. Notifications are best effort; reconnects
trigger a catch-up sync, and `NC_RECONCILE` can provide periodic safety checks
while push is healthy (for example, `NC_RECONCILE=30m`). The default `0`
disables reconciliation and periodic DAV checks while push remains healthy.

## Environment settings

Copy `.env.example` to `.env` for Docker or export the variables directly. The
first three variables are required; other settings have the following defaults.

| Variable | Default | Description |
| --- | --- | --- |
| `NC_URL` | — | Required Nextcloud base URL, including an installation path if present (for example `https://cloud.example.com/nextcloud`). |
| `NC_USER` | — | Required Nextcloud login name. |
| `NC_APP_PASSWORD` | — | Required app password (Settings → Security); do not use the account password or a TOTP code. |
| `NC_REMOTE_PATH` | empty | Remote folder under this account to mirror; empty selects the whole account. |
| `NC_DEST` | `/data` | Local mirror directory. |
| `NC_STATE` | `/state/ncsync.state` | State file path; keep it on persistent storage. |
| `NC_PUSH` | `auto` | `auto`, `off`, or `required`; see Client Push behaviour above. |
| `NC_POLL` | `60s` | Poll interval in `off` and `auto` fallback modes; also retry delay after a failed sync pass. Must be positive. |
| `NC_RECONCILE` | `0` | Optional etag sync interval while push is healthy; accepts `0` or a positive duration such as `30m`. |
| `NC_ONCE` | `false` | Run exactly one sync pass and exit; bypasses push. |
| `NC_DELETE` | `true` | Apply remote deletions to the local mirror. |
| `NC_SKIP_E2EE` | `true` | Skip end-to-end encrypted folders. |
| `NC_VERIFY` | `true` | Verify downloads against server checksums when available. |
| `NC_RESUME` | `true` | Keep and resume eligible large-file downloads across failed passes and restarts. Stale owned partials are removed lazily when their directory is next listed. |
| `NC_RESUME_MIN_BYTES` | `67108864` | Minimum known file size eligible for resume (64 MiB); accepts a nonnegative decimal int64 byte count. `0` allows every nonempty file. |
| `NC_IDLE_TIMEOUT` | `60s` | Timeout for a request with no bytes flowing; does not expire healthy push sockets. |
| `NC_DOWNLOADS` | `6` | Maximum parallel downloads (1–64). |
| `NC_LISTERS` | `4` | Maximum parallel directory listings (1–32). |
| `NC_MEMLIMIT_MB` | `256` | Go soft memory limit in MiB; `0` disables it. |
| `NC_INSECURE_TLS` | `false` | Skip TLS certificate verification (testing only). |
| `NC_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error`. |

See `.env.example` for a copyable configuration with the push settings called
out.

## Tests

```bash
go vet ./... && go test -race ./...
```

## Behaviour notes

- **Auth:** use an app password; it works with TOTP enabled.
- **End-to-end encrypted folders are skipped** (`NC_SKIP_E2EE=true`). Detection
  uses the `nc:is-encrypted` property. Verify it on your server:
  ```bash
  curl -s -u USER:APP_PW -X PROPFIND -H 'Depth: 1' \
    --data '<?xml version="1.0"?><d:propfind xmlns:d="DAV:" xmlns:nc="http://nextcloud.org/ns"><d:prop><nc:is-encrypted/></d:prop></d:propfind>' \
    https://HOST/remote.php/dav/files/USER/ | grep -i encrypted
  ```
- **Local drift:** a file deleted/modified locally is repaired only when its
  folder is re-listed (i.e. when something in that folder changes on the server).
- **Local-only files** are never uploaded. They can be removed if they are
  inside a previously mirrored directory that is deleted on the server.
- **Large-download resume:** eligible files require a known size and a strong
  HTTP ETag. Partial payloads and manifests live beside the destination file on
  the same filesystem required for atomic rename. Keep enough free space for
  both the old complete file and the replacement. Resuming rereads the committed local prefix to
  verify its SHA256 and rebuild any whole-file server-checksum state; this is
  linear disk I/O but uses bounded memory. Checkpoints fsync large-file data
  periodically. Old partials are cleaned when their containing directory is
  next listed; directories no longer traversed can retain partials until
  visited again or manually cleaned. Disabling resume removes owned partials
  lazily on the next listing of each directory.
- **Desktop-client state:** ncsync maintains its own state file and does not use
  the desktop client's `.sync_*.db` journal.
- State is held in RAM (about 150-250 bytes per entry): fine for a few hundred
  thousand files on a Pi. For millions, swap `internal/state` for SQLite/bbolt.
