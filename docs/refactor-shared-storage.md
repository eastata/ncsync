# Future milestone — Shared-filesystem storage

After completing the current refactoring, plan a separate refactor to support an
ncsync directory on a filesystem shared with other services. The motivating setup
is an LVM filesystem mounted at `/data`, with only `/data/ncsync/` allocated to
ncsync and mapped into its Docker container.

The current runtime requires a filesystem-root mount and rejects bind-mounted
subdirectories; this milestone has not been designed or implemented. Future
planning must assess mount/source identity, confinement, enrollment, writer
locking, Docker mount visibility, shared free space and compatibility, and make
any protection tradeoffs explicit before implementation. Preserve other services'
data and use the user's manual-testing and remote-host boundaries.
