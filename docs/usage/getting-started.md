---
layout: default
title: Getting started
permalink: /usage/getting-started/
---

# Getting started

This recommended guide is part of the published ncsync documentation site:
[ncsync.eastata.com](https://ncsync.eastata.com). It enrolls one Linux ARM64
ncsync mirror and runs its first synchronization. It assumes Docker is installed
and its local daemon is available. Run commands on the Linux ARM64 host unless a
step says otherwise.

ncsync copies files **from Nextcloud to a local mirror**; it does not upload
local changes. A mirror is not a historical or immutable backup. Remote
deletions are disabled by default.

## 1. Prepare the account and storage

Choose the Nextcloud account and, optionally, a folder relative to that
account's files. In Nextcloud, the account user creates an app password in the
account's security settings; do not use the account's regular password. You
will enter the app password privately in step 3.

Choose a **new, dedicated, persistent host directory** for ncsync, here
`/srv/ncsync-allocation`. It must be on storage that will remain mounted and
available across restarts. It must not overlap any other writable allocation,
and no other process or service may write into it. Do not point ncsync at a
general-purpose directory or an ancestor/descendant of another writable tree.
The service's same-root lock prevents two ncsync writers using the same root;
it cannot detect every alias or overlapping mount.

The host allocation will be mounted inside the container at `/data`. Thus
`/srv/ncsync-allocation` on the host and `/data` in the container are two names
for the same allocation. ncsync creates a published `mirror/`, private
`control/` state, and a permanent lock file there. Do not modify, remove, or
share `control/`; it is not a backup or user content. Give readers access to
`mirror/` only, preferably read-only. The storage identity is a logical
directory boundary, not proof of physical backing; host-side mount or backing
changes can affect what is actually stored.

Provision an empty allocation on the host for the image's service UID/GID
`1000:1000`. Ensure the intended persistent storage is mounted and
`/srv/ncsync-allocation` does not already exist. The `mkdir` below fails rather
than changing ownership or permissions if that path already exists:

```bash
sudo mkdir -m 0700 -- /srv/ncsync-allocation &&
  sudo chown 1000:1000 -- /srv/ncsync-allocation
```

The runtime keeps a logical reserve of 1 GiB and 16 inodes for recovery. This
is not a filesystem quota and does not reserve physical space or protect
against other host writers.

## 2. Pull the production image

Use the official production image reference:

```bash
docker pull ghcr.io/eastata/ncsync:latest
```

Production targets Linux ARM64. The `latest` tag is mutable, and a cached image
may not be current. Pulling retrieves the tag for Docker's selected platform; it
does not update or replace an already-running container. Recreate the container
under its supervisor to run a newly pulled image. The image runs as UID/GID
`1000:1000` and contains no shell; do not try to run `sh` inside it.

## 3. Create private configuration and enter the app password

The example uses these host paths:

* Configuration: `/etc/ncsync/ncsync.json`
* App-password file: `/etc/ncsync/nextcloud-app-password`

The container will see the password file at
`/run/secrets/nextcloud-app-password`; the JSON refers to that **container**
path. Replace `https://cloud.example.com/nextcloud`, `your-login`, and
`SomeSmallFolder` below with your actual HTTPS Nextcloud base URL, account
name, and optional folder path relative to the account's files. Use `""` for
the root of the account instead of `SomeSmallFolder` if you do not want to
limit synchronization to a subfolder. Do not put the password in this JSON.

First create the configuration directory only if it is absent. Run on the
host:

```bash
sudo mkdir -m 0755 -- /etc/ncsync
```

`mkdir` fails rather than changing an existing directory, file, or symlink. If
it fails because `/etc/ncsync` already exists, do not replace it or change its
permissions. Inspect the path:

```bash
sudo stat -c '%F %u:%g %a %n' /etc/ncsync
sudo ls -ld -- /etc/ncsync
```

Continue only if `stat` reports a real `directory` owned by `0:0` (root), and
its permissions do not allow group or other users to write to it. For example,
`755` and `700` meet that rule; `775` and `777` do not. `ls -ld` shows a
symlink with `->`; if the path is a symlink, has unexpected ownership or
permissions, or either inspection command fails, stop and ask the system
administrator to identify it. Do not follow, replace, or "fix" an unfamiliar
path. This check does not change the directory's existing owner or permissions.

The file commands below create new private files owned by service UID `1000`
and refuse to overwrite existing destinations. If either file already exists
or a command fails, stop and inspect it before proceeding; preserve existing
configuration and secrets rather than deleting or changing their permissions.
Run on the host:

```bash
sudo bash -c 'umask 077; set -o noclobber; cat > /etc/ncsync/ncsync.json &&
  chown 1000:1000 /etc/ncsync/ncsync.json &&
  chmod 0600 /etc/ncsync/ncsync.json' <<'JSON'
{
  "schema_version": 2,
  "source": {
    "url": "https://cloud.example.com/nextcloud",
    "account": "your-login",
    "root": "SomeSmallFolder",
    "secret_file": "/run/secrets/nextcloud-app-password"
  },
  "storage": {
    "root": "/data"
  }
}
JSON
```

Create the secret file as a private, regular `0600` file readable by the
container's service UID `1000`. The command prompts without echoing the
password; type or paste it only at that prompt. It creates the file only if it
does not already exist. The password is not a command argument and is not
placed in shell history. Do not enable shell tracing or redirect the prompt:

```bash
sudo bash -c '
  set -e
  read -r -s -p "Nextcloud app password: " password
  printf "\n"
  umask 077
  set -o noclobber
  printf "%s\n" "$password" > /etc/ncsync/nextcloud-app-password
  chown 1000:1000 /etc/ncsync/nextcloud-app-password
  chmod 0600 /etc/ncsync/nextcloud-app-password
  unset password
'
```

Confirm both files have the expected numeric owner and private mode:

```bash
sudo stat -c '%u:%g %a %n' /etc/ncsync/ncsync.json /etc/ncsync/nextcloud-app-password
```

Expect `1000:1000 600` for each file. The configuration and secret are host
files; both must exist before they are bind-mounted. If a permission check
fails, stop and investigate before proceeding. Do not change permissions on an
existing file or make the secret world-readable to work around an error.

## 4. Check configuration and enroll the allocation

Every Docker command below is run on the host. Each bind mount maps an existing
host source path (`src`) to a container path (`dst`); configuration and secret
are mounted read-only. First validate the JSON and required settings:

```bash
docker run --rm --read-only --user 1000:1000 \
  --mount type=bind,src=/srv/ncsync-allocation,dst=/data,readonly \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  ghcr.io/eastata/ncsync:latest check --config /etc/ncsync/ncsync.json
```

Expected result: exit status `0` and `configuration valid`. This checks
configuration only; it does not contact Nextcloud or change the allocation.
For a configuration error, verify the HTTPS URL, account, absolute
container-side secret path, and JSON syntax. Docker also requires each bind
source to exist. If a runtime command cannot read the app-password file,
recheck that it is a regular file owned by UID 1000 with mode `0600`.

Enroll once, using the same storage and configuration mounts that the service
will use:

```bash
docker run --rm --read-only --user 1000:1000 --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --mount type=bind,src=/srv/ncsync-allocation,dst=/data \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  ghcr.io/eastata/ncsync:latest enroll --config /etc/ncsync/ncsync.json
```

Expected result: exit status `0`; ncsync reports that it enrolled the volume
and bound `mirror/` and private `control/` to this source and storage root.
Enrollment establishes the source identity and initializes an empty allocation.
If this is not a new empty allocation, or enrollment reports an identity or
permission problem, stop and investigate the selected path, mount, ownership,
and existing contents. Do not delete files, reset state, or enroll over an
existing mirror to make the command succeed.

Now run the read-only readiness check with the same mounts:

```bash
docker run --rm --read-only --user 1000:1000 \
  --mount type=bind,src=/srv/ncsync-allocation,dst=/data \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  ghcr.io/eastata/ncsync:latest check --readiness --config /etc/ncsync/ncsync.json
```

On a valid enrollment this command **intentionally exits `3`**, with a message
that volume identity and enrollment were verified. This is not a failed
configuration check: readiness checks storage identity and enrollment only;
it does not test the remote credentials, network access, or repository
recovery. Do not chain this command with `&&` as though status `3` meant
success.

## 5. Run the first synchronization

Use `sync-once` to exercise the remote connection and repository, with the
same bindings:

```bash
docker run --rm --read-only --user 1000:1000 --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --mount type=bind,src=/srv/ncsync-allocation,dst=/data \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  ghcr.io/eastata/ncsync:latest sync-once --config /etc/ncsync/ncsync.json
```

Exit `0` means currently due work is clear and there are no deletion
confirmations waiting on policy. Exit `3` means durable work or a blocked
condition remains; read the command's explanation and investigate before
assuming synchronization is complete. The command advances bounded work and
does not wait for every audit to finish. If it reports an authentication,
certificate, network, or storage error, check the HTTPS URL, account, secret
file, host connectivity, mount, and permissions. Never include the password
when sharing diagnostics.

## 6. Keep the mirror synchronized

To keep synchronizing, run the same image and bindings continuously with
`serve` instead of `sync-once`. The `-d` option returns a container ID while
the service continues in the background. Do not start a second writer against
this allocation:

```bash
docker run -d --name ncsync --user 1000:1000 --read-only \
  --cap-drop=ALL --security-opt=no-new-privileges \
  --log-driver=local --log-opt max-size=10m --log-opt max-file=3 \
  --mount type=bind,src=/srv/ncsync-allocation,dst=/data \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  ghcr.io/eastata/ncsync:latest serve --config /etc/ncsync/ncsync.json
```

While it is running, inspect status by invoking the executable directly (the
image has no shell), and view its container logs:

```bash
docker exec ncsync /ncsync status --config /etc/ncsync/ncsync.json
docker logs --follow ncsync
```

`serve` stays running, polls continuously, and retries recoverable work. A
successful `status` command prints JSON and exits `0`; it reports bounded local
progress, not a point-in-time snapshot or proof of a historical backup. The
logs command follows output until you press Ctrl-C; this stops following logs,
not the service. Docker's `local` log driver rotates at 10 MiB and keeps at most
three log files for this container.

**This detached `docker run -d` example is not supervised:** it does not arrange
restart after a host reboot or recover a stopped container. Do not mistake it
for a production service manager. A long-running deployment needs a host
supervisor configured for graceful stop/restart and bounded log retention. See
[deployment and storage safety]({{ '/usage/deployment/' | relative_url }})
for deployment and storage considerations, its static supervision recipe,
reader access, stopped-service status, and safe credential rotation. The
deployment recipe and static checks do not establish that a particular host
boot or systemd configuration has been tested.
If replacing a bind-mounted secret while the service is running, the container
may still refer to the old file inode. Check the host's mount strategy and
restart the service safely so it opens the replacement; do not assume an atomic
host-side replacement is visible to a running container.

For all settings, see [configuration and resources]({{
'/usage/configuration/' | relative_url }}); for command behavior and product
limitations, see the [Usage overview]({{ '/usage/' | relative_url }}).
