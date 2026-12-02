# Target hardware and deployment constraints

Research checked 2026-12-01. Specifications are hardware ceilings, not resources
available exclusively to ncsync. Test actual OS versions, filesystem semantics,
power supplies and deployment packaging on each device before claiming support.

| Target | CPU / image architecture | Memory and shared workload | Storage and I/O | Container support and limitations |
| --- | --- | --- | --- | --- |
| Raspberry Pi 5, Raspberry Pi OS | BCM2712, four 64-bit Cortex-A76 cores at 2.4 GHz; `linux/arm64`, or `linux/arm/v7` on a compatible 32-bit OS. | RAM varies by model; 4 and 8 GB were launch options. Budget for the OS and other services; continuous heavy CPU may require active cooling. | microSD; two USB 3.0 ports at 5 Gbit/s; PCIe 2.0 ×1 for NVMe via a suitable M.2 adapter; gigabit Ethernet. USB power budget is shared: 600 mA by default with a 5 V/3 A supply, 1.6 A when a suitable 5 V/5 A supply is detected. Check SSD power and cooling. | Docker Engine and Compose can be installed on a compatible Raspberry Pi OS; select packages and image architecture for the installed OS. Docker's Debian instructions note derivative distributions may need the Debian release codename. Use persistent SSD mounts, not container writable layers. [Pi launch specifications and power](https://www.raspberrypi.com/news/introducing-raspberry-pi-5/); [Docker Debian install](https://docs.docker.com/engine/install/debian/). |
| MikroTik hAP be³ Media, RouterOS v7 | IPQ-5322, four ARM64 cores, up to 1.5 GHz; `linux/arm64`. | 2 GB RAM shared with routing, Wi-Fi, OS and containers; avoid starving network services. | 512 MB NAND; microSD, USB-C plus two USB-A ports, five 2.5 GbE ports. Product specification lists USB 3.0 Type-A and 1.5 A maximum USB current, but does not clearly specify the USB-C port's data speed or separate power budget; verify SSD compatibility and power on hardware. Place image extraction, container root, mirror and state on external storage. | RouterOS has its own Linux container implementation for compatible images, not Docker Engine/Compose. Install the `container` package and enable device mode with physical confirmation. Configure veth, DNS, routing/NAT, environment, persistent mounts, start-on-boot and failure restart interval explicitly. Image extraction needs disk and memory. `memory-high` throttles; `memory-max` is a hard boundary subject to swap configuration. Capabilities vary by RouterOS version. Product page labels the device “Coming soon”; verify actual availability and release behavior. [Product](https://mikrotik.com/product/hap_be3_media); [RouterOS containers](https://manual.mikrotik.com/docs/containers/); [container settings](https://help.mikrotik.com/docs/spaces/ROS/pages/84901929/Container). |
| Home Assistant Green, Home Assistant OS | Rockchip RK3566, four 64-bit Cortex-A55 cores at 1.8 GHz; Home Assistant `aarch64` corresponds to `linux/arm64`. | 4 GB LPDDR4X shared with Home Assistant, Supervisor and other apps. Avoid interfering with automation. | 32 GB eMMC; two USB 2.0 Type-A ports, 5 V/2 A combined, gigabit Ethernet. USB 2.0 limits SSD throughput; microSD is for recovery. Verify SSD power and filesystem support. | Supervisor-managed apps are container images plus app metadata/options and declared folder mappings; they are not a Compose deployment. A Home Assistant app package is not currently present in this repository. Local disks may be added as media/share storage and mapped into apps; verify write access and mount visibility. Alternatively move the HA data disk to an external drive: the target is erased and must exceed the boot disk's capacity. [Green specifications](https://www.home-assistant.io/green/); [app configuration](https://contributors.home-assistant.io/apps/reference/configuration/); [local and external disks](https://www.home-assistant.io/common-tasks/os/#local-disk-storage). |

## Design implications

### Required service allocation and workload

All target profiles must be evaluated against the
[CAP requirements](requirements.md#cap--supported-workload-and-minimum-allocation):
up to 4 TiB of live content, 200,000 small files across folders plus large files up
to 4 GiB, using a minimum allocation of **256 MiB and one logical CPU core**.
Binary units deliberately cover the requested TB/GB/MB sizes conservatively.
This allocation is for ncsync, not the entire host. No swap, spare host cores or
unused host RAM may be assumed to satisfy the baseline. Default automatic
parallelism may use available cores, but must respect the service's actual
allocation rather than assume all physical device resources are available.

The proposed default is a **1 GiB** total memory budget and **unlimited network
bandwidth**, with optional restrictions. The minimum-resource profile must work
when explicitly set to **256 MiB**. Both use a smaller derived Go soft limit.
CPU/worker/request/connection options default to automatic allocation-aware
operation, with no fixed application-imposed CPU/parallelism cap; explicit options
can restrict them. Automatic work admission stays bounded by available resources.
See the
[resource profile](production-architecture.md#minimum-resource-profile-and-performance-evaluation)
for shared limits, bandwidth defaults and measurement gates. Runtime-managed OS
threads can exceed the number of executing Go threads; they must not grow with
the number of files. Enforce CPU/memory allocation through the actual supervisor
and test container-charged memory, including charged file cache, on the device.
Budgets above 1 GiB must permit demand-driven growth of bounded caches/work
batches where beneficial, with automatic concurrency adapting to available
resources while respecting any explicit CPU or connection restrictions.

Provision storage larger than live content plus working/recovery overhead. A
4 TiB dataset is larger than a marketed 4 TB drive. The maximum-file requirement
also rules out FAT32 for full-envelope support: its maximum file is 4 GiB minus
one byte. These are production acceptance targets, not current support claims.

### Platform implications

- Publish or test multi-architecture images, preferably cross-compiled on the
  build host. Do not assume x86, a shell, root privileges, Docker CLI, Compose,
  systemd, or a writable container root at runtime.
- A destination and its temporary replacement must support same-filesystem atomic
  rename; persistent state needs supported locking and reliable write/sync
  semantics. Check the actual filesystem and mount behavior rather than assuming
  all USB filesystems or container platforms provide identical guarantees.
- External SSD availability, mount ordering, power and permissions are part of
  correctness. Retrying into an unmounted path must not fill internal storage or
  make stale state look current. Home Assistant's managed local disks report an
  error for an absent disk and may take up to 15 minutes to remount after
  reconnecting; test behavior through the app's actual mappings.
- Plan for the old complete file and its replacement, state and checkpoints,
  filesystem metadata/inodes and container image extraction. Filesystem limits
  such as FAT32's file-size ceiling and differing ownership/mtime behavior may
  make a filesystem unsuitable; validate the target rather than silently assuming
  support.
- Use bounded concurrency and measured resource budgets; avoid assuming a fixed
  amount of free RAM or that a soft Go memory limit enforces an RSS limit. Test
  low-bandwidth links, small files, large trees, USB 2.0 throughput, thermal
  throttling and contention with host workloads.
