---
layout: default
title: Keep a local copy of your Nextcloud files
permalink: /
section: home
toc: false
---

# Keep a local copy of your Nextcloud files

ncsync downloads a selected Nextcloud folder and keeps the local copy updated.
It runs in the background and **never uploads local changes**.

<div class="path-cards">
  <a class="path-card" href="{{ '/usage/getting-started/' | relative_url }}"><strong>Run ncsync</strong><span>Install on a Linux ARM64 device with Docker, then check your first sync.</span></a>
  <a class="path-card" href="{{ '/developer/' | relative_url }}"><strong>Build an integration</strong><span>Wrap ncsync in an app, add-on, or supervisor. Learn its lifecycle and interfaces.</span></a>
</div>

## Requirements and installation

The documented installation uses **Linux ARM64, Docker, and systemd**, with
administrator access and a terminal. You also need a Nextcloud HTTPS address,
an app password, and dedicated persistent storage.

| Where you want to run it | Start here |
| --- | --- |
| Linux ARM64 host | Follow [Install and first sync]({{ '/usage/getting-started/' | relative_url }}). |
| Raspberry Pi | Use a 64-bit Linux installation with Docker and systemd. The same guide applies if it meets the requirements; individual Pi models, OS versions, and storage setups have not been validated. |
| Home Assistant | These docs do not provide a packaged add-on or a Home Assistant OS installation procedure. Add-on authors should start with [Build an integration]({{ '/developer/' | relative_url }}). |
| Router or RouterOS | There is no router-specific installation recipe here. Check the OS, CPU architecture, container features, and persistent storage first; ARM64 alone is not enough. See the [integration requirements]({{ '/developer/' | relative_url }}#runtime-and-storage). |

Production targets Linux ARM64 only. macOS can be used for some development
tasks, not for running the production mirror on macOS-native storage.

## Before you install

- **This is a mirror, not a versioned backup.** Keep a separate backup if you
  need older versions or protection from source corruption.
- Files are downloaded into `mirror/`. Treat that folder as read-only; local
  edits are not sent back to Nextcloud.
- Removing local copies after a remote deletion is **off by default**.
- Files above **4 GiB** are eligible for transfer; there is no application
  payload ceiling at that size. Actual files remain subject to signed 64-bit
  protocol sizes, process and filesystem limits, per-file limits, available
  capacity, quotas, and permissions. This does not guarantee support on any
  particular device. Nextcloud end-to-end encrypted content is not decrypted.
- The default application memory budget is **1 GiB**, with a minimum of
  **256 MiB**. These are planning limits, not measured device requirements.
  Allow space for downloaded files, private working data, and recovery.

Read [How synchronization works]({{ '/usage/behavior/' | relative_url }}) for
deletion safeguards, content checks, and limitations.

## Already running?

[Check progress, update, or change your password]({{ '/usage/operations/' | relative_url }}),
or [find a fix by symptom]({{ '/usage/troubleshooting/' | relative_url }}).

These docs describe the current repository implementation and configuration
schema **2**, not a separate compatibility promise for every released image.
Before upgrading, check the
[release notes](https://github.com/eastata/ncsync/releases).
