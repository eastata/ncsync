---
layout: default
title: Platforms and devices
permalink: /usage/platforms/
---

# Platforms and devices

Use this area to find device- and platform-specific operational notices. A
notice helps diagnose a situation; it is not a compatibility or support
certification. Guides will be added only when there is useful, evidence-based
guidance for that platform.

Linux ARM64 is the production target. These docs do **not** validate any
particular Raspberry Pi, or any Raspberry Pi operating-system, kernel,
filesystem, storage-medium, or resource-limit combination. Do not infer that a
device works reliably from its processor architecture alone.

## Raspberry Pi notices

- [Diagnose missing Docker memory-limit support]({{
  '/usage/platforms/raspberry-pi/' | relative_url }}): read-only checks for
  Docker warnings, boot arguments, and the active cgroup memory hierarchy.

For general service symptoms, see
[troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}); for safe
deployment and storage practices, see
[deployment and storage safety]({{ '/usage/deployment/' | relative_url }}).
