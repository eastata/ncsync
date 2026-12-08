---
layout: default
title: Home
permalink: /
---

# ncsync

ncsync copies a selected part of a Nextcloud account to local storage as a
**one-way mirror**. It does not upload local changes to Nextcloud. Its intended
use is a maintained local copy for constrained devices and low-bandwidth links.

**A mirror is not a backup.** Changes or corruption at the source can affect the
mirror, and it does not preserve historical versions. Keep an independent,
versioned backup if you need historical recovery.
{: .callout-warning }

Begin with the [Usage overview]({{ '/usage/' | relative_url }}) and its
[getting-started guide]({{ '/usage/getting-started/' | relative_url }}). People
working on the project can use the [Developer guides]({{ '/developer/' |
relative_url }}). Linux ARM64 is the production target; particular devices,
storage media and resource envelopes are not thereby validated.
