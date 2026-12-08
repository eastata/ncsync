---
layout: default
title: Operation and status
permalink: /usage/operations/
---

# Operation and status

ncsync copies a selected Nextcloud folder into a local mirror; it does not
upload local edits. The mirror is not a versioned backup. Keep a separate
backup if you need older versions. For safe provisioning and the production
supervisor recipe, see [deployment and storage safety]({{ '/usage/deployment/'
| relative_url }}). This page explains routine commands and how to read their
results; [troubleshooting]({{ '/usage/troubleshooting/' | relative_url }})
covers symptom-led diagnosis.

## Choose the right command

Run commands on the host unless the example explicitly uses `docker exec`.
Examples use `ghcr.io/eastata/ncsync:latest`; substitute your host paths as
needed.

| Command | What success means |
| --- | --- |
| `ncsync check --config /etc/ncsync/ncsync.json` | Configuration is valid; exits `0`. It does not contact Nextcloud, inspect enrollment, or change data. Invalid configuration exits `2`. |
| `ncsync check --readiness --config /etc/ncsync/ncsync.json` | A read-only check verified storage identity and enrollment. **This intentionally exits `3` even on that success.** It does not check remote credentials or repository recovery. |
| `ncsync sync-once --config /etc/ncsync/ncsync.json` | Runs one bounded pass. Exits `0` only when currently due durable reconciliation work is clear and no deletion holds remain. Exits `3` for unresolved work, holds, or runtime failures. It does not wait for future hold deadlines or full audit coverage. |
| `ncsync serve --config /etc/ncsync/ncsync.json` | Runs continuous polling and work until stopped. It retains unfinished durable work and retries recoverable failures. |
| `ncsync status --config /etc/ncsync/ncsync.json` | Prints JSON status and normally exits `0`. It reads the running service's local status endpoint, or inspects saved state when the service is stopped. |

Configuration check is not a health check. Likewise, successful readiness or a
working local status socket proves neither that Nextcloud is reachable nor that
repository state can be recovered. Use status for local progress and logs plus
careful dependency checks for diagnosis.

## Read status while the service is running

The production image is distroless and contains **no shell**. Do not try
`docker exec ... sh`. Invoke the program directly:

```sh
docker exec ncsync /ncsync status --config /etc/ncsync/ncsync.json
```

This queries the service in its existing container, so it uses that container's
storage, configuration, and secret mounts; use the config path that was mounted
there. Do not point the command at a different allocation. On success it prints
one JSON object (including live progress and worker fields) and exits `0`; it
does not print a human-readable summary. Status is bounded operational evidence,
not a point-in-time snapshot.

To inspect recent logs, or follow new messages, use the host's Docker client:

```sh
docker logs --tail 100 ncsync
docker logs --follow ncsync
```

Pressing Ctrl-C stops following logs, not the service. With a systemd
deployment, inspect the host journal instead:

```sh
journalctl -u ncsync -n 100 --no-pager
journalctl -u ncsync -f
```

Logs are bounded and redacted, but do not share secret files or paste
credentials into commands or support requests. A quiet log does not prove that
all remote files or content audits are current.

## Inspect status while the service is stopped

Stop the service first and make sure **no other service writer** is using this
allocation. Run a one-off status container with the same storage, configuration,
and secret-file bindings and in-container paths as the service. For the example
deployment in this guide:

```sh
docker run --rm --user 1000:1000 --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --mount type=bind,src=/srv/ncsync-allocation,dst=/data \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  ghcr.io/eastata/ncsync:latest status --config /etc/ncsync/ncsync.json
```

Change the host paths, image, user, and config path to match your deployment;
keep the in-container paths consistent with the config. Do not run this
inspection alongside `serve`, `sync-once`, or another writer. Offline status
reads the existing guarded repository without starting synchronization. Its
`progress` is `not_running`; `readiness: ready` means the local stored state
could be inspected, not that the server or credentials were tested. If
inspection reports an identity, lock, or state error, stop and follow
[troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}).

## Understand the JSON

Read the fields together; one healthy-looking value is not an all-clear:

- `readiness` describes whether the local runtime can proceed (`ready`,
  `degraded`, `unavailable`, or `unknown`). `progress` describes its phase, such
  as `starting`, `working`, `idle`, or `waiting`; stopped inspection says
  `not_running`.
- `retry_reason` is a finite failure category. `blocked_reason` gives a bounded
  next-check hint such as `verify_secret_file_and_server_account_permissions`
  or `verify_storage_access_capacity_and_mount_state`. It does not include
  arbitrary paths or server error text. When status is blocked, use logs and
  the troubleshooting steps to narrow the cause.
- `reconciliation_coverage` is `current` only when readiness is ready and there
  is no durable work, pending absence candidate, or excluded scope. The
  `unresolved_durable_work` boolean shows whether saved reconciliation work is
  outstanding.
- `deletion_confirmations` counts **pending absence candidates**. A candidate
  is not a deleted file, approval, number of observations, or countdown; the
  number gives no deletion ETA. Do not remove files or change policy just
  because this count is nonzero.
- `excluded_scopes` counts encrypted or otherwise excluded work that is not
  covered. A nonzero count leaves reconciliation coverage incomplete; ncsync
  cannot inspect encrypted contents.
- `local_scrub_coverage` and `remote_byte_audit_coverage` are independent from
  reconciliation. A local scrub reads eligible owned mirror files against
  stored digests. A remote byte audit downloads eligible source files and
  checks those bytes against stored digests. Either may be `pending`,
  `in_progress`, `incomplete`, `stale`, or `current`. Their `*_cycle_missed`
  and `*_last_missed` counts, cycle entry counts, and last-complete timestamps
  help explain partial coverage. A successful reconciliation or `sync-once`
  does not mean either audit covered every byte.
- Live `workers` report controller, scanner, transfer, publisher, auditor, and
  maintenance phases. `waiting_external` can mean a known network, limiter, or
  storage wait rather than a stuck worker. `stalled` means useful progress has
  not been recorded for over two minutes while marked running; compare it with
  progress and logs before acting.

For the exact command contract, see the [commands and settings reference]({{
'/usage/reference/' | relative_url }}). For detailed deletion and audit
behavior, see [synchronization behavior]({{ '/usage/behavior/' | relative_url }}).
