# Goal and requirements

## Product goal

ncsync is a one-way Nextcloud **server → local** mirror service for replication
and backup use, optimized for many small files, constrained bandwidth and small
always-on devices. It never uploads local changes. Remote deletion may be
reflected locally according to configuration. A mirror is not a versioned or
immutable backup: remote deletion or corruption can propagate, so historical
recovery requires an independent backup mechanism.
