# Vocabulary

Terms used in the [requirements](requirements.md) and
[current architecture](architecture.md). Consult those pages and the source for
the actual contracts and limitations.

## Source and discovery

| Term | Meaning |
| --- | --- |
| One-way mirror | Server → local replication; local changes are never uploaded. Remote deletion or corruption can propagate, so historical recovery needs an independent versioned backup. |
| Source / source root | The selected Nextcloud server and account / the selected remote folder. |
| WebDAV / DAV | Nextcloud's HTTP file protocol. `PROPFIND` lists metadata and GET reads content. |
| Href | A resource reference in a DAV response, validated against the selected origin, root and expected depth. |
| ETag | A server-provided change validator, not a content checksum. It cannot replace full enumeration or hide unresolved work. |
| Strong ETag / range | A non-weak HTTP validator binding a transfer to a source version / a byte-offset request. Resume also requires validated response framing and a verified checkpoint. |
| Server checksum / local digest | Provider metadata used to verify downloaded content / a digest retained from validated local bytes. Neither proves historical correctness of authoritative source data. |
| Reduced content assurance | The weaker verification available when reliable version or checksum metadata is missing; size and mtime do not prove content identity. Distinct from storage assurance. |
| OCS / Client Push | Nextcloud's capabilities API / optional WebSocket notifications. Push hints accelerate discovery but are not an ordered durable change journal. |
| Reconciliation | Comparing source observations, local owned data and policy to schedule and resolve persistent bounded work. |
| Poll / full enumeration | A periodic incremental check / a resumable traversal that bypasses directory-etag pruning. Neither is a remote point-in-time snapshot. |
| Scan generation / observation | A discovery attempt / the metadata gathered during it. Partial observations are distinct from committed listing and absence evidence. |
| Complete listing / absence evidence | A validated, fully consumed listing / evidence that an entry was absent from that scope. Errors and exclusions do not prove deletion; even a valid listing cannot prove a server is semantically correct. |
| Work index / due queue | Disk-backed indexed pending work, queried in bounded batches with scheduling and item cooldowns. |
| Coverage / freshness | The completeness of observed or verified scope, including failures and exclusions / the age of successful required work. An idle process or healthy socket does not mean the mirror is current. |
| E2EE / exclusion | Encrypted or otherwise inaccessible content is retained where already mirrored and reported as incomplete; ncsync does not decrypt it. |

## Storage and recovery

| Term | Meaning |
| --- | --- |
| Allocated tree / storage root | Existing persistent directory allocated to one service writer, containing published `mirror/` and private `control/`. Dedicated mode requires a verified filesystem-root mount; directory mode also permits a subdirectory in a persistent allocation. |
| Service volume | The dedicated filesystem when mount-specific; use allocated tree for mode-neutral storage. |
| Dedicated / directory mode | Implemented Linux contracts: independently verified filesystem-root mount and filesystem-wide cooperative exclusion / logical directory identity and private same-root advisory exclusion. Directory mode has lower environmental assurance. |
| Mirror / control | Published content namespace / private directory holding descriptor, index, staging and recovery artifacts, both inside the allocated tree. |
| Enrollment / mirror descriptor | Explicit source/storage binding / durable record including random mirror ID. Target identity is mode-tagged, with mount fields only for dedicated. A descriptor does not attest to physical backing or detect cloning. |
| Mount identity | Independently supplied token for the intended mounted filesystem, retained for dedicated mode; not a directory-mode field or physical-device attestation. |
| Storage session / guard | Target lifecycle owner of validated root handles, writer exclusion, enrolled identity and assurance / the existing confined-operation boundary in `internal/volume`. Revoked sessions are closed and replaced, never re-enabled. |
| Writer exclusion / single writer | Cooperative advisory locking, filesystem-wide for dedicated and permanent private `.ncsync.lock` for directory mode / deployment premise that only ncsync writes its allocated tree. Readers are permitted. |
| Overlap | Same or ancestor/descendant writable allocations, including aliases. Directory mode catches same-root aliases but does not promise every hidden overlap; non-overlap remains an operator precondition. |
| Storage assurance | Target bounded status distinguishing `dedicated_mount_verified` from `directory_identity_only`, independent of readiness, freshness and source content assurance. Directory cannot detect indistinguishable clones or hidden backing changes. |
| Ownership | Evidence authorizing ncsync to mutate an entry or artifact under its enrolled identity. A matching filename or remote ETag alone is insufficient. |
| Confinement / no-follow | Access relative to verified directory handles without following symlinks out of the owned namespace. |
| State repository / work index | The transactional on-disk metadata and indexed work queries, with bounded caching. |
| Staging / checkpoint | Private prepared bytes / the verified durable offset and prefix evidence for a resumable transfer. |
| Publisher / intent | The sole owner of mirror mutations / a durable record describing a filesystem transition for replay. |
| Atomic visibility / durability barrier | Visibility of an ordinary file rename as old or new / ordered data and directory syncs needed for crash persistence. Neither implies an atomic tree snapshot. |
| Absence candidate / deletion hold | Persisted missing-entry evidence / a waiting period before owned removal. Bulk-loss holds extend confirmation for large disappearances. |
| Retirement / reclamation | Moving an owned old object into private recovery space / bounded removal when recovery no longer needs it. Retirement is not historical backup. |
| Replay / rebuild / migration | Recovery of unfinished intents / reconstruction of untrusted index metadata under verified identity / a restartable schema transition. |
| Local scrub / remote byte audit | Independent rotating checks of local bytes against stored digests / unconditional source reads that can detect changes hidden by unchanged metadata. |
| Persistent cursor | Durable progress through bounded audit or maintenance work, allowing continuation after restart. |

## Runtime and resources

| Term | Meaning |
| --- | --- |
| Controller / dependency retry | The owner of runtime scheduling, cancellation and recovery / bounded shared backoff for a failed dependency. |
| Waiting / blocked | A recoverable dependency delay / an unsafe identity, unsupported configuration or condition requiring external correction. |
| Admission / reservation | Permission to start bounded work / service accounting for workers, replacement bytes/inodes and recovery headroom, not exclusive physical space or a quota guarantee on shared storage. |
| Memory budget / Go soft limit / hard limit | A service planning envelope / runtime GC pressure target / a supervisor-enforced allocation boundary. The Go limit is not an RSS cap. |
| Aggregate bandwidth cap / audit sub-limit | Optional application-byte rate limit shared across network work / an additional audit ceiling within that shared budget. Protocol and retransmission overhead need host shaping for a strict on-wire limit. |
| Status / watchdog | Bounded diagnostics describing progress and coverage / progress-aware detection of stale work. External waits must be distinguished from internal stalls. |
| CAP envelope | The design target of a 4 TiB live mirror, 200,000 small files plus directories and large files up to 4 GiB, at 256 MiB and one logical CPU without swap. It is not a full-scale measured result. |
| KiB / MiB / GiB / TiB | Binary byte units: powers of 1024, distinct from marketed decimal disk capacities. |
| Development/integration stack | Isolated Docker Compose Nextcloud environment with disposable fixtures and fault checks, not production deployment packaging. |
| Maintenance-free | Automatic safe recovery when a transient cause clears, with truthful status for unresolved conditions; not a guarantee of historical recovery or repair while the host or process is stopped. |
