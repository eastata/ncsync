# Third-party notices for the Linux ARM64 binary

`modules.txt` records the reviewed module versions and their primary licenses.
The full notices are supplied in the generated bundle, not replaced by the
SPDX identifiers in that list. The bundle also includes the Go runtime, its
vendored crypto, net and text packages, Unicode data notices, and upstream
notices for embedded material including musl and SQLite. Some upstream notice
files also describe components that are not linked.

To prepare a standalone binary distribution, use Go 1.27.4 and run from the
repository root:

```sh
sh scripts/collect-licenses.sh /path/to/new-notices-directory
```

The destination must not exist. Distribute that directory alongside the
Linux ARM64 binary. Build the binary with the matching configuration:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 GOEXPERIMENT= GOFLAGS= GOWORK=off \
  go build -trimpath -ldflags="-s -w" -o ncsync ./cmd/ncsync
```

The collector fails if the toolchain or linked module versions differ from
the reviewed inventory. A new import can introduce additional notices even
within an already listed module: review licenses and embedded notices when
imports or build inputs change, not only when versions change. Review any
other build configuration separately.

The production image includes this bundle under `/licenses/ncsync` and retains
the distroless base image's own files. Base image components have separate
licenses; review the actual base image and its `/usr/share/doc/*/copyright`
and `/usr/share/common-licenses/` when distributing it. The base tag can
change; the release workflow records the selected ARM64 digest.
For the ARM64 base digest
`sha256:e6874d2522d7d12082deb06432ce49484e8ef7c12e848971ee74dfbff973db1d`
inspected on 2026-12-08, those directories contain common licenses and
copyright files for base-files, ca-certificates, media-types, netbase,
tzdata and tzdata-legacy. This inspection does not cover a different digest.
That base includes ca-certificates `20250419+deb13u1`; its Mozilla certificate
data is identified as MPL-2.0 in the base's copyright file. The corresponding
[Debian source package](https://snapshot.debian.org/package/ca-certificates/20250419%2Bdeb13u1/)
is available from Debian Snapshot. For a different base digest, identify its
actual package versions, review their terms and provide recipients with the
corresponding source where required; do not assume this source link applies.

This inventory does not cover the development-only Compose images or the
separately downloaded `notify_push` binary.
