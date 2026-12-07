---
layout: default
title: Developer getting started
permalink: /developer/
---

# Developer getting started

Welcome! Start by cloning the repository and installing the Go version pinned
by `.go-version` and `go.mod` (currently **Go 1.27.4**). The Makefile checks the
pin before its Go targets. From the repository root, a useful first pass is:

```sh
go version
make check-toolchain
go test -race ./...
make workflow-test
```

The Go tests need no Docker stack. Their platform coverage differs: on Linux,
`go test -race ./...` also runs the Linux guarded-storage tests; on macOS those
tests are excluded, not passed. See the [test guide]({{ '/developer/testing/' |
relative_url }}) for the categories, prerequisites, and limits of each check.

Before making a change, read the [repository and architecture guide]({{
'/developer/architecture/' | relative_url }}), then follow the
[contribution workflow]({{ '/developer/contributing/' | relative_url }}).
The permanent [engineering specification](https://github.com/eastata/ncsync/blob/main/openspec/specs/engineering/spec.md)
and [workflow specification](https://github.com/eastata/ncsync/blob/main/openspec/specs/workflow/spec.md)
are the authoritative references for project-wide development and workflow
rules; this guide is an orientation, not a replacement for them.

## Build and preview this site

The documentation check requires Docker and the prebuilt
`jekyll/jekyll:4.4.1` image pinned as
`jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4`.
It uses the image's bundled Jekyll and HTML Proofer; it does not install gems.
From the repository root run `scripts/check-docs.sh` for offline build and link
checks.

The site toolchain runs inside the pinned Docker image; do not install Ruby,
Bundler, Node, or npm on the host. The checker requires a local Docker daemon
and the image to have been provisioned already. Image acquisition may need
network access; once present, the check runs offline. For a preview, set `OUT`
to a disposable writable host directory (for example, a fresh temporary
directory), mount the documentation source read-only, and keep generated files
in `OUT`. Provision the exact image when needed with:

```sh
docker pull jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4
```

Then start the preview:

```sh
OUT=$(mktemp -d)
docker run --rm --publish 4000:4000 \
  --mount type=bind,src="$PWD/docs",dst=/srv/jekyll,readonly \
  --mount type=bind,src="$OUT",dst=/tmp/site \
  --entrypoint /bin/sh \
  jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4 \
  -ec 'jekyll build --safe --config /srv/jekyll/_config.yml \
          --source /srv/jekyll --destination /tmp/site --baseurl "" &&
       jekyll serve --safe --config /srv/jekyll/_config.yml \
          --host 0.0.0.0 --port 4000 --source /srv/jekyll \
          --destination /tmp/site --baseurl ""'
```

Open `http://localhost:4000/` while the container is running. For a site served
under a path such as `/ncsync-test`, set `--baseurl /ncsync-test` in both Jekyll
commands and open `http://localhost:4000/ncsync-test/`; use an empty base URL
for a site at `/`, as above. Remove the temporary output directory after
stopping the preview. Do not publish it or put private repository material in
the site.
