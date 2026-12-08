---
layout: default
title: Contribute to ncsync
permalink: /developer/contributing/
section: develop
toc: false
---

# Contribute to ncsync

For source changes, use the
[repository](https://github.com/eastata/ncsync), its
[project instructions](https://github.com/eastata/ncsync/blob/main/AGENTS.md),
and the [Makefile](https://github.com/eastata/ncsync/blob/main/Makefile)
for current prerequisites and checks.

The [disposable integration runner](https://github.com/eastata/ncsync/blob/main/scripts/integration.sh)
tests against a temporary Nextcloud environment. It is not a persistent
development server. Use test data and credentials only.

## Documentation changes

The site is Jekyll, with sources and configuration in
[`docs/`](https://github.com/eastata/ncsync/tree/main/docs).
From a checkout, run `scripts/check-docs.sh` for offline root/subpath builds
and local link/fragment checks. It needs Docker and the preprovisioned
digest-pinned Jekyll image named in the
[checker source](https://github.com/eastata/ncsync/blob/main/scripts/check-docs.sh).
There is no need to install Ruby, Bundler, Node, or npm on the host.

The checker includes static theme contrast checks, but not browser-based
accessibility or interaction review. It does not test external links, command
examples, or device compatibility. Review those separately. For app/add-on
development instead of upstream changes, use
[Build an integration]({{ '/developer/' | relative_url }}).
