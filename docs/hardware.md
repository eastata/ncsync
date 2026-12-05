# Target hardware and deployment constraints

The current delivery scope is limited to the following hosts. Both use
`linux/arm64` Docker images; other architectures and platform packages are out of
scope. Hardware specifications are ceilings, not resources exclusively available
to ncsync.

| Host | Role | Storage and runtime |
| --- | --- | --- |
| Mac M4 Pro, Apple Silicon | Development, builds and isolated integration | Docker Desktop, Linux arm64 containers; no substitute for Pi device evidence. |
| Raspberry Pi 5, 64-bit Raspberry Pi OS | Intended production target | Docker Engine and mounted NVMe; reported kernel `6.18.60+rpt-rpi-2712`, Debian `1:6.18.60-1+rpt1 (2026-11-03)`, aarch64. A systemd unit manages Docker container start/stop. |

The Pi 5 has four Cortex-A76 cores, PCIe 2.0 ×1 for NVMe and gigabit Ethernet.
Allow for the OS, other workloads, power and cooling; never assume all host memory
or cores belong to ncsync. See [Pi specifications](https://www.raspberrypi.com/news/introducing-raspberry-pi-5/).

## Resource and storage targets

The [CAP requirements](requirements.md#cap--supported-workload-and-minimum-allocation)
describe a 4 TiB mixed mirror, 200,000 small files and files up to 4 GiB at
256 MiB/one logical CPU without swap as design targets, not measured full-scale
support. Bounded workloads provide only limited evidence. The default
memory budget is 1 GiB and network bandwidth is unlimited; optional settings
restrict resource use. A Go soft memory limit is not a container hard limit;
include charged file cache and runtime overhead in measurements.

Provision space for live data plus replacements, partials, state, recovery,
filesystem overhead and image extraction. A marketed 4 TB disk is smaller than
4 TiB and a disk matching live bytes lacks working headroom. FAT32 cannot hold
an exactly 4 GiB file. Document filesystem-specific observations and limitations
without claiming untested filesystems or full-scale performance.

## Deployment and testing

The container must not depend on a shell, root, a writable container root or a
Docker CLI at runtime. Same-filesystem rename, checked file/directory sync,
advisory exclusion, private permissions, non-root access and usable replay object
identities are required in both target [storage modes](requirements.md#sto--explicit-storage-modes-and-assurance):

- **Dedicated:** an independently verified filesystem-root mount, dedicated
  allocation and filesystem-wide cooperative exclusion through a host-shared
  protected lock directory. The supervisor owns mount provisioning/availability.
- **Directory:** an existing persistent writable allocated tree, including a
  subdirectory inside a volume or bind mount. Runtime requires no device control,
  privileged operations, mount token or host lock mount; a private same-root
  advisory lock still excludes duplicate service writers. Host provisioning may
  grant access without service ownership of the root/parents. The host owns
  persistence, mount availability, non-overlap and reader traversal permissions.
  Shared byte/inode headroom is advisory; unrelated users or quotas can consume it.

The initial directory target is local POSIX Linux-backed storage, not NFS/SMB,
FUSE, arbitrary filesystems or native macOS execution. Docker Desktop host shares
need separate observed evidence; API probe success is not physical flush proof.
Readers should receive only a read-only mapping of published `mirror/`, without
private `control/`. Only ncsync writes its allocated tree.

These storage modes are implemented for Linux runtime use. The
[current architecture](architecture.md) and [requirements](requirements.md)
describe their distinct assurance contracts. Directory mode does not establish
physical backing identity, exclusive free capacity or hidden-overlap detection.

Pi filesystem, physical-failure, boot, systemd and long-run behavior are
unverified; Mac/Linux fixtures do not establish device behavior.
