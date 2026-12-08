---
layout: default
title: Install and first sync
permalink: /usage/getting-started/
section: run
---

# Install and first sync

This guide sets up one service that starts automatically with your device.
You need a **Linux ARM64 host with Docker and systemd**, administrator access,
and a terminal. See [installation options]({{ '/' | relative_url }}#requirements-and-installation)
if you use Home Assistant or a router.

Run every command below **in a terminal on the Linux device**, not inside a
container. Docker must already be installed and its local daemon running.
Commands that use Docker need permission to access that daemon.

> **Use new paths and a dedicated storage folder.** If an example destination
> already exists, inspect it before continuing. Do not overwrite an existing
> configuration, change unfamiliar permissions, or enroll an existing mirror.
{: .callout-warning }

## 1. Prepare Nextcloud and storage

In Nextcloud, open your account's security settings and create an **app
password**. Do not use your normal login password.

Choose a small folder for the first sync. You will need:

- The server address, such as `https://cloud.example.com/nextcloud`—not a
  sharing link or a WebDAV file URL.
- Your account login.
- The folder path relative to your account's files, such as `Photos/Family`.

Make sure your intended persistent disk is mounted. Create a new, empty folder
for ncsync; this example uses `/srv/ncsync-allocation`:

```bash
sudo mkdir -m 0700 -- /srv/ncsync-allocation &&
  sudo chown 1000:1000 -- /srv/ncsync-allocation
```

The image runs as numeric user/group `1000:1000`. That account must be able to
write here. No other service should write into this folder or an overlapping
storage tree. If `mkdir` fails, stop and inspect the path rather than changing
ownership of an existing folder.

Allow space for your files and temporary downloads. ncsync also keeps a logical
recovery allowance of 1 GiB and 16 inodes; this does not reserve physical disk
space.

## 2. Create configuration and a private password file

Create the configuration directory:

```bash
sudo mkdir -m 0755 -- /etc/ncsync
```

If it exists, use the following read-only checks. Continue only if it is a real
directory owned by `0:0`, not a symlink, and not writable by group or others
(`755` or `700`, for example; not `775` or `777`). Otherwise, ask the person
responsible for the device to check it.

```bash
sudo stat -c '%F %u:%g %a %n' /etc/ncsync
sudo ls -ld -- /etc/ncsync
```

Create the configuration below, replacing the URL, login, and folder.
Use `"root": ""` to download the whole account. The commands refuse to
overwrite existing files; if one fails, preserve the existing file and inspect
the problem.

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

Enter the app password **only at the hidden prompt** below. It will not appear
in shell history. Do not enable shell tracing or redirect the prompt.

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

Check ownership and permissions without displaying the password:

```bash
sudo stat -c '%u:%g %a %n' /etc/ncsync/ncsync.json /etc/ncsync/nextcloud-app-password
```

Expect `1000:1000 600` for both. Do not make the password world-readable to fix
an access error.

The host folder `/srv/ncsync-allocation` will appear as `/data` inside the
container. Likewise, the password appears at `/run/secrets/nextcloud-app-password`.
The JSON uses these **container paths**, not the host paths.

## 3. Install the container launcher

Pull the production image:

```bash
docker pull ghcr.io/eastata/ncsync:latest
```

The image contains the program, not a shell. The following host script keeps
mounts and security settings consistent across setup and service commands.

Save this as a **new file**, `/usr/local/sbin/ncsync-container`, using your
preferred administrator editor. If that path exists, inspect it rather than
overwriting it.

```sh
#!/bin/sh
set -eu
exec docker run --rm --name ncsync --stop-timeout=45 \
  --user 1000:1000 --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --memory=1g --memory-swap=1g \
  --mount type=bind,src=/srv/ncsync-allocation,dst=/data \
  --mount type=bind,src=/etc/ncsync/ncsync.json,dst=/etc/ncsync/ncsync.json,readonly \
  --mount type=bind,src=/etc/ncsync/nextcloud-app-password,dst=/run/secrets/nextcloud-app-password,readonly \
  --log-driver=local --log-opt max-size=10m --log-opt max-file=3 \
  ghcr.io/eastata/ncsync:latest "$@" --config /etc/ncsync/ncsync.json
```

Then make this new script executable:

```bash
sudo chmod 0755 /usr/local/sbin/ncsync-container
```

This recipe uses a 1 GiB container memory limit with no swap. It is not a
measured capacity recommendation for your device. For a different budget, see
[memory and bandwidth settings]({{ '/reference/configuration/' | relative_url }}#resources).
If Docker warns that memory limits are unavailable, resolve the
[host memory-limit problem]({{ '/usage/platforms/raspberry-pi/' | relative_url }})
before continuing.

All launcher commands use the container name `ncsync`. Run them one at a time;
do not run a second writer or a second copy of this installation.

## 4. Validate, enroll, and copy files

Check your configuration:

```bash
sudo /usr/local/sbin/ncsync-container check
```

Expect exit `0` and a message starting with `configuration valid`. This checks
settings, not the server connection.

Enroll the **new, empty** storage folder once:

```bash
sudo /usr/local/sbin/ncsync-container enroll
```

Expect exit `0` and `volume enrolled`. This binds the storage to your source
and creates `mirror/`, private `control/`, and `.ncsync.lock`. An identity,
permission, or nonempty-folder error is a reason to stop—not to delete state.

Run the first sync:

```bash
sudo /usr/local/sbin/ncsync-container sync-once
```

This tests the actual Nextcloud connection and copies files. Exit `0` means
currently due synchronization work is clear. Exit `3` means work remains or a
problem needs attention; read the explanation and use
[troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}).
Neither result proves a complete content audit.

Your files are now under `/srv/ncsync-allocation/mirror`. For example, if you
selected `Photos/Family`, that folder's contents appear directly in `mirror/`.
Treat downloaded files as read-only. Do not edit private `control/` state.

## 5. Start automatically

Save this as a **new** `/etc/systemd/system/ncsync.service`. Stop and inspect
any existing unit with that name before making changes.

```ini
[Unit]
Description=ncsync Nextcloud mirror
After=docker.service
Requires=docker.service
RequiresMountsFor=/srv/ncsync-allocation
StartLimitIntervalSec=0

[Service]
Type=simple
ExecStart=/usr/local/sbin/ncsync-container serve
Restart=on-failure
RestartSec=30s
TimeoutStopSec=60s
KillSignal=SIGTERM
SuccessExitStatus=130

[Install]
WantedBy=multi-user.target
```

Enable and start the service:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now ncsync
sudo systemctl status ncsync --no-pager
```

Expect `active (running)`. This confirms the process is running, not that every
file is current. Now check progress:

```bash
sudo docker exec ncsync /ncsync status --config /etc/ncsync/ncsync.json
sudo journalctl -u ncsync -n 50 --no-pager
```

Look for `readiness: "ready"` and, once due work finishes,
`reconciliation_coverage: "current"`. The response is JSON; see
[Check progress]({{ '/usage/operations/' | relative_url }}#check-progress)
for a short explanation.

Docker logs are rotated by the launcher. Also set appropriate host journal
limits through journald's `SystemMaxUse` and `MaxRetentionSec`; those are
host-wide settings, not configured by this unit.

For an external disk, configure its persistent mount in the OS first.
`RequiresMountsFor` orders startup after mounts known to systemd; it cannot
verify the physical disk behind a directory.

This is a manual deployment recipe, not certification that boot, storage, or
systemd behavior has been tested on your device. Check the service after the
next planned reboot, with the intended disk mounted.

**Next:** [Use downloaded files, update, or change a password]({{ '/usage/operations/' | relative_url }}).
