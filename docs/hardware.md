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
support. Stage 6 reviews short, bounded representative workloads. The default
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
Docker CLI at runtime. Mount identity, filesystem locking, same-filesystem rename,
durability, permissions, non-root access and boot ordering matter. The current
runtime requires a filesystem-root mount rather than a bind-mounted subdirectory;
see [current architecture](architecture.md). Shared-filesystem subdirectories are
the subject of a [future refactor](refactor-shared-storage.md).

Physical-device tests are waived for the current milestone because no dedicated
Pi test disk is available. The systemd recipe is reviewed but not installed or
exercised on the Pi. Stage 6 records untested Pi filesystem, physical-failure,
boot and long-run behavior rather than extrapolating from Mac/Linux fixtures.
