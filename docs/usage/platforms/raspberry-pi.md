---
layout: default
title: Check host memory-limit support
permalink: /usage/platforms/raspberry-pi/
section: run
---

# Check host memory-limit support

Use this page if Docker reports that memory limits are unavailable, including
on a Raspberry Pi. It is a diagnostic note, not a Pi installation or
compatibility guarantee.

Run these **read-only checks on the Linux Docker host**:

<pre><code class="language-sh">docker info
docker inspect --format 'Memory=&#123;&#123;.HostConfig.Memory&#125;&#125; MemorySwap=&#123;&#123;.HostConfig.MemorySwap&#125;&#125;' ncsync
cat /proc/cmdline
findmnt -t cgroup,cgroup2</code></pre>

Use the actual container name if different. If the container is stopped or
absent, `docker inspect` may not provide the running-service information you need.

- In `docker info`, distinguish a **memory-controller warning** from a
  **swap-limit warning**.
- `docker inspect` shows requested limits, not proof that the kernel enforces
  them. The application's `memory_budget` is also not a kernel limit.
- `/proc/cmdline` shows active boot arguments. A conflicting argument such as
  `cgroup_disable=memory` needs OS-specific investigation.
- The active cgroup hierarchy determines where effective limits are exposed.
  On cgroup v2, inspect the service's `memory.max` and applicable non-root
  ancestors, plus controller enablement through the parent hierarchy.
  Root-level limit files are not expected. cgroup v1 uses different files.

If you are not familiar with the host's cgroup setup, stop here and ask the OS
administrator to verify enforcement using the
[Docker resource-limit guidance](https://docs.docker.com/engine/containers/resource_constraints/)
and [cgroup v2 documentation](https://docs.kernel.org/admin-guide/cgroup-v2.html).
Do not guess a cgroup path, switch cgroup versions, or run out-of-memory tests.

## Before changing boot settings

Identify the actual OS and boot configuration first.
[Raspberry Pi OS documentation](https://www.raspberrypi.com/documentation/computers/configuration.html#kernel-command-line)
describes `/boot/firmware/cmdline.txt`, but older/custom systems can differ.
Do not assume that adding `cgroup_enable=memory cgroup_memory=1` fixes every
kernel or overrides conflicting settings.

Follow the vendor's instructions, retain unrelated boot parameters, and plan
for downtime. Encrypted storage may need someone present to unlock it after a
reboot. Then repeat the checks and confirm effective limits at the service's
cgroup and relevant ancestors—not just Docker's requested values.

If enforcement remains unclear, get OS-specific help before continuing the
deployment. Do not remove resource limits to work around the warning.

Return to [Troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}).
