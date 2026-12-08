---
layout: default
title: Usage overview
permalink: /usage/
---

# Usage overview

ncsync maintains a local, one-way copy of selected Nextcloud content. It never
sends local mirror changes back to Nextcloud. Remote deletion is disabled by
default; if enabled, removal follows a confirmation policy.

> **This mirror is not a backup.** It is not versioned or immutable, so remote
> deletion or corruption may propagate. Arrange a separate historical backup
> when recovery of earlier versions matters.
{: .callout-warning }

Provisioning is explicit and requires an existing persistent storage allocation,
configuration and a private Nextcloud app password. Follow the
[getting-started guide]({{ '/usage/getting-started/' | relative_url }}) for a
recommended setup path, then use the linked guides for configuration,
supervision, operation and troubleshooting.

## Operator journey

1. [Getting started]({{ '/usage/getting-started/' | relative_url }}): prerequisites
   and the recommended setup path.
2. [Configuration and resources]({{ '/usage/configuration/' | relative_url }}):
   settings, credentials and limits.
3. [Deployment and storage safety]({{ '/usage/deployment/' | relative_url }}):
   persistent storage and supervised operation.
4. [Synchronization behavior]({{ '/usage/behavior/' | relative_url }}),
   [operation and status]({{ '/usage/operations/' | relative_url }}) and
   [troubleshooting]({{ '/usage/troubleshooting/' | relative_url }}).
5. Browse [platforms and devices]({{ '/usage/platforms/' | relative_url }}) or
   the [commands and settings reference]({{ '/usage/reference/' | relative_url }}).
