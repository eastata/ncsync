---
layout: default
title: Raspberry Pi
permalink: /usage/platforms/raspberry-pi/
---

# Raspberry Pi

This is a focused diagnostic notice, not a setup recipe or a compatibility
claim. Linux ARM64 is the production target, but these docs do **not** validate
any particular Raspberry Pi or any Raspberry Pi OS/kernel/filesystem
combination. Resource-limit behavior depends on the active kernel, boot
configuration, cgroup hierarchy, and container runtime.

## Docker reports missing memory-limit support

Docker's memory warning means the daemon may not be able to enforce a
container's requested limit. Diagnose the running system before considering a
configuration change. The checks below are read-only; run host commands on the
Linux Docker host. Substitute the service's actual container name if it is not
`ncsync`.

### 1. Compare requested settings with Docker's warnings

<pre><code>docker info
docker inspect --format 'Memory=&#123;&#123;.HostConfig.Memory&#125;&#125; MemorySwap=&#123;&#123;.HostConfig.MemorySwap&#125;&#125;' ncsync</code></pre>

In `docker info`, note warnings for memory and swap separately. A warning about
swap is not the same as a warning about the memory controller. `HostConfig`
reports what Docker was asked to configure, not proof that the kernel is
enforcing it.

The application's `NC_MEMORY_BUDGET` is a planning ceiling for application
work; it is not the container's hard memory limit. Conversely, a Docker
`Memory` value is only a requested container limit until the host's active
cgroup hierarchy confirms enforcement. Review the deployment configuration
without changing it while diagnosing.

### 2. Check active kernel arguments and identify the boot source

```sh
cat /proc/cmdline
findmnt
```

`/proc/cmdline` shows arguments active in the currently running kernel. Look
for `cgroup_disable=memory` and other cgroup-related or conflicting arguments;
the relevant setting may be injected by a bootloader, firmware, image tooling,
or configuration management rather than the file you expect. `findmnt` helps
identify mounted boot filesystems. Identify the actual boot configuration used
by this OS and boot method before editing anything.

Current Raspberry Pi OS documentation identifies
`/boot/firmware/cmdline.txt` as its kernel command-line file, but older and
custom systems differ. Do not assume that path is active on your system. If
you cannot identify the active boot source or explain conflicting arguments,
stop and follow the documentation for that exact OS and boot method.

### 3. Identify cgroup version and inspect the service's hierarchy

<pre><code>findmnt -t cgroup,cgroup2
pid=$(docker inspect --format '&#123;&#123;.State.Pid&#125;&#125;' ncsync)
cat "/proc/$pid/cgroup"
</code></pre>

Use the mount type and the service process's cgroup membership together to
identify the hierarchy and the service cgroup. In a cgroup v2 mount, inspect
`cgroup.controllers` at the hierarchy root to see which controllers are
available to enable. Availability is not enablement: controllers start disabled
by default. To verify that `memory` is enabled down to the service, read
`cgroup.subtree_control` at **each parent** from the cgroup2 mount root through
the service cgroup's immediate parent. Each of those files must list `memory`;
an intermediate parent that does not list it does not enable the controller for
its children. These files are read-only diagnostics here; do not write to them.

Then inspect `memory.max` in the service cgroup and each non-root ancestor
between it and the mount root; an ancestor can impose a tighter limit. The
cgroup v2 root is exempt from resource control, so it is expected not to have
`memory.max` or `memory.swap.max`; their absence at the mount root does not mean
that enforcement is unavailable. Check the interface files and values in the
service cgroup and applicable non-root ancestors. If `memory.max` is missing
there, or the controller path cannot be verified, this inspection has not
established enforcement. A `max` value means that cgroup has no limit of its
own; it does not rule out a finite limit at another level. If present, also
inspect `memory.swap.max` at the service cgroup and each non-root ancestor
(and, if useful, `memory.current` and `memory.swap.current`). Memory and swap
are distinct limits; report what the hierarchy actually exposes rather than
inferring swap support from a memory limit.

For example, the membership line `0::/system.slice/docker-….scope` identifies
a v2 path. Resolve that path against the cgroup2 mount shown by `findmnt`,
accounting for the mount's reported root, and read the files at that path and
its ancestors. Do not assume the service cgroup is directly under
`/sys/fs/cgroup`. Once you have resolved the actual service directory, read the
parent's `cgroup.subtree_control` files along the path and the service/ancestor
limit files; for example, with `service_cgroup` set to that resolved directory
and `parent_cgroup` standing for each parent in turn:

```sh
cat "$parent_cgroup/cgroup.subtree_control"
cat "$service_cgroup/memory.max"
cat "$service_cgroup/memory.swap.max" 2>/dev/null
```

Repeat the first command for every parent through the mount root, and read the
limit files at the service cgroup and each non-root ancestor, stopping before
the mount root. Missing `memory.max` and `memory.swap.max` at that root is
expected: the root cgroup is exempt from resource control. `cgroup.controllers`
in a service cgroup, if inspected, only reports controllers available for that
cgroup's children; it does not prove that memory is enabled for the service.
The swap file may not exist. These commands only read the files.

In cgroup v1, membership has controller-specific entries instead of the v2
`0::` entry. Find the cgroup mount associated with the `memory` controller,
then inspect the service cgroup's `memory.limit_in_bytes` and its ancestors;
`memory.memsw.limit_in_bytes` may be present for combined memory-and-swap
accounting. Read the v1 memory files at the service path and each ancestor;
skip `memory.memsw.limit_in_bytes` if it is absent. v1 uses different
interfaces and limits may have different representations. `/proc/cgroups`
alone is not authoritative for determining whether a v2 memory controller is
available or enabled.

If the hierarchy, service path, controller availability, or kernel support is
unclear, stop and consult OS-specific guidance rather than guessing at a path
or changing cgroup modes.

### 4. Make no generic boot change

Only consider a change after the active boot arguments, actual boot source,
kernel support, and hierarchy are understood. Follow the OS vendor's
instructions for that specific system. Preserve the command line as a single
line and retain unrelated parameters. Investigate `cgroup_disable=memory` and
possible settings injected elsewhere; do not assume adding
`cgroup_enable=memory cgroup_memory=1` universally overrides a conflict or
enables memory accounting on every kernel or cgroup v2 setup. Do not patch
device trees or switch cgroup versions blindly. When uncertain, stop and ask
the OS/device administrator.

Changing boot settings requires a reboot, which interrupts services. Encrypted
volumes may require a person to unlock them manually after reboot; ensure that
someone can do so before scheduling a change.

### 5. Verify after an operator-planned reboot

Repeat the read-only checks: inspect `/proc/cmdline`, `docker info`, the active
cgroup version and controller, and the service cgroup's limit files and
applicable ancestors (for v2, non-root ancestors only; root-level limit files
are not expected). Recheck Docker's requested `HostConfig.Memory`/`MemorySwap`.
Confirm that the effective hierarchy actually enforces the intended memory
limit; requested configuration alone is not verification. If memory or swap
limits remain unavailable or the result is ambiguous, stop and investigate
with OS-specific support. Do **not** remove resource limits to work around a
warning. Do not run production workload or out-of-memory stress tests to test
enforcement.

References: [Raspberry Pi kernel command line](
https://www.raspberrypi.com/documentation/computers/configuration.html#kernel-command-line),
[Linux kernel parameters](https://docs.kernel.org/admin-guide/kernel-parameters.html),
[cgroup v2](https://docs.kernel.org/admin-guide/cgroup-v2.html), and
[Docker container resource constraints](https://docs.docker.com/engine/containers/resource_constraints/).

Return to [Platforms and devices]({{ '/usage/platforms/' | relative_url }}) or
[general troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}).
