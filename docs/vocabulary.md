# Vocabulary

Terms used in the [current architecture](architecture.md),
[production proposal](production-architecture.md) and
[refactoring plan](refactoring-plan.md). **PoC** means current implementation;
**target** means planned production behavior, not an implemented guarantee.

## Source and protocol

| Term | Meaning |
| --- | --- |
| One-way mirror | Server → local replication; local changes are never uploaded. Selected remote deletion/corruption can propagate. Historical recovery requires an independent versioned backup. |
| Source / remote | Selected Nextcloud server, account and server-side root, authoritative for mirrored content. |
| Sync root / source root | Selected remote folder; `""` denotes its root in relative internal paths. Target identity pins available stable IDs as well as the path; a moved/reused path is not silently adopted. |
| WebDAV / DAV | Nextcloud's HTTP file protocol. `PROPFIND Depth:0` requests the item; `Depth:1` also requests direct children. GET reads content. |
| Href | Resource reference in a DAV response. Target validation checks origin, selected root and expected depth, decodes once and rejects ambiguous aliases. |
| ETag | Server-provided change validator, not a content checksum. PoC directory etags prune traversal; target etags are hints that cannot suppress unresolved work or full enumeration. |
| Strong HTTP ETag / version validator | Quoted, non-weak HTTP validator used to bind a transfer/resume to a source version. A normalized DAV etag, size or mtime is not automatically a strong validator. |
| Conditional GET / range | GET with a version precondition / byte-offset request. Resume must validate response status, validator, range, encoding and body bounds before using bytes. |
| Server checksum / local digest | Provider metadata used to verify downloaded content / digest retained from validated local bytes. Neither proves historical correctness of authoritative source data. |
| Reduced assurance | Explicit target verification status when reliable version/checksum metadata is unavailable. It does not mean that size and mtime prove content identity. |
| OCS | Nextcloud Open Collaboration Services API, used here for capabilities/Client Push discovery rather than file-content transfer. |
| Client Push / `notify_push` | Optional Nextcloud WebSocket notification service. Messages are best-effort coalesced hints to check for changes, not a durable ordered change journal. |
| E2EE / exclusion | Nextcloud end-to-end encrypted content / content outside the configured verification scope. The replacement retains prior local bytes with durable incomplete coverage until a complete observation shows access has returned. No decryption is implied. |

## Discovery, policy and progress

| Term | Meaning |
| --- | --- |
| Sync pass | PoC's serialized etag-pruned traversal attempt. A pass result does not establish target freshness or crash durability. |
| Reconciliation | Comparing source observations, local owned data and policy to schedule/resolve work. Target reconciliation is persistent bounded work, not one recursive all-or-nothing pass. |
| Poll / incremental check | Periodic change discovery, often accelerated by directory etags. PoC polling depends on push mode/readiness; target continuous service keeps checks enabled independently of push. |
| Full enumeration | Target resumable listing of the selected tree that bypasses etag pruning. Separate from content verification and not a remote point-in-time snapshot. |
| Scan generation / observation | Target identity for one bounded discovery attempt / metadata gathered during it. Partial observations are provisional and separate from committed absence evidence. |
| Complete listing / absence evidence | A validated, fully consumed listing / its evidence that an entry was not present in that scope. Errors, limits, access loss and exclusions do not establish absence; even a valid listing cannot prove a SaaS server is semantically correct. |
| Dirty descendant / unresolved work | Target durable record that a subtree/item still needs work. An unchanged parent etag must not hide it. |
| Work index / due queue | Target disk-backed indexed pending work, queried in bounded batches with fair scheduling and item cooldowns rather than one goroutine/timer per entry. |
| Configuration / policy generation | Target validated immutable settings version / version of decisions affecting ownership, verification, exclusions or deletion. Relevant changes invalidate previous evidence/work. Secrets may refresh without changing source identity. |
| Absence candidate / deletion hold | Target persisted missing-entry evidence / waiting period before owned removal. Repeated complete observations and longer bulk-loss confirmation reduce accidental loss without requiring human approval. |
| Bulk loss | Target suspected large disappearance, counting affected descendants, including a populated root becoming empty. Thresholds and extended hold are policy, not proof of a provider incident. |
| Coverage / freshness | Scope successfully observed or verified, including failures/exclusions / age and completeness of the required work. An idle process or healthy socket does not mean the mirror is current. |
| Local drift / local-only data | Local divergence from mirrored content / local data without proven ncsync ownership. PoC recursive deletion can remove local-only descendants; target unknown data blocks destructive scope changes. |
| Local scrub | Target bounded rotating read of local bytes against stored digests, independent of remote etag changes. Repairs use the normal validated publication path. |
| Remote byte audit | Target periodic unconditional source-content read to detect changes hidden by unchanged metadata. Distinct from listing/checksum-metadata checks and subject to explicit shared bandwidth budgets. |
| Persistent cursor | Target durable position for fair rotating scans/audits/cleanup, so restart does not always begin with the first paths. |

## Storage, ownership and durability

| Term | Meaning |
| --- | --- |
| Destination / mirror tree | Local content namespace receiving remote data; consumers should see only a read-only mapping. Target layout calls it `mirror/`. |
| Service volume / control directory | Target verified persistent filesystem containing sibling `mirror/` and private `control/`; control holds descriptor, index, staging and recovery artifacts outside the remote namespace. |
| Enrollment / mirror descriptor | Target explicit binding to verified source/root and volume / independent durable record of that binding, including a random mirror ID. Not a password record or automatic adoption of any empty directory. |
| Expected volume identity / volume guard | Independently supplied deployment proof of the intended mounted storage / target boundary validating identity, continuity, capabilities, locks and handles before state open or mutation. A sentinel alone does not prove a first mount is present. |
| Confinement / no-follow operations | Access relative to verified directory handles without following symlinks out of the owned namespace. Path string validation alone does not establish this boundary. |
| Destination lock / overlap | Target exclusive writer lock independent of state pathname / same or ancestor-descendant writable mirror scopes, including filesystem aliases. PoC locks only the configured state file. |
| Ownership | Target evidence authorizing ncsync to mutate an entry/artifact under the enrolled identity. A matching filename, old etag or PoC state record alone is not production ownership proof. |
| State repository / transactional index | Persistent metadata and indexed queries. PoC uses whole-tree RAM maps plus a buffered JSON-lines append log; target uses bounded-cache embedded transactions. Neither is Nextcloud desktop-client state. |
| Operation journal / intent | Target durable record describing an intended filesystem transition and expected old/new objects, used for idempotent replay. Distinct from the PoC metadata append log and from diagnostic logs. |
| Commit / completion | PoC records processed metadata, initially buffered. Target transactionally resolves work only after required content/namespace durability barriers; database commit alone cannot atomically commit a filesystem rename. |
| Staging / partial / checkpoint | Prepared private bytes / incomplete resumable payload / verified durable offset and prefix evidence. PoC payload/manifests are siblings of content and path-scoped; target uses opaque private names bound to enrolled mirror and source version. |
| Publisher / publication | Target sole owner of mirror mutations / installation of validated prepared content with journal and durability barriers. PoC publication is principally rename followed by buffered state recording. |
| Atomic visibility / durability barrier | Readers see either old or new ordinary file after atomic rename / successful ordered data and directory syncs needed for crash persistence. Atomic rename alone does not establish power-loss durability or an atomic tree snapshot. |
| Retirement / reclamation | Target journaled move of an owned old object into private recovery space / bounded removal once recovery no longer needs it. Retirement is not unlimited historical trash. |
| Replay / idempotence | Recover unfinished durable intents by inspecting objects and completing/restoring work / repeated recovery has the same safe outcome. Recovery must not depend on clean shutdown. |
| Index rebuild / migration / compaction | Reconstruct untrusted metadata under independent verified identity / restartable schema transition / reclaim index storage. Each needs bounded memory, disk reserve and a documented interruption strategy. |
| Orphan sweep | Target independent bounded cleanup of proven owned abandoned artifacts, even when their source directory etag never changes. Unknown lookalikes and future formats are not automatically disposable. |

## Runtime, resources and delivery

| Term | Meaning |
| --- | --- |
| Runtime controller / dependency circuit | Target owner of scheduling, cancellation, retries and phase / shared cooldown for a failed server or storage domain. Item failures also have bounded persistent cooldowns; retries must not multiply across layers. |
| `starting` / `recovering` / `syncing` / `idle` | Target runtime phases for initialization, replay/rebuild, active reconciliation and no currently active work. `idle` with unresolved work is not current. |
| `waiting` / `blocked` | Target recoverable dependency delay with next probe / unsafe identity, unsupported configuration or required external correction. Useful safe probes continue; ordinary recovery needs no acknowledgement. |
| Retry-After / backoff | Server-directed retry delay, in seconds or HTTP-date form / bounded jittered spacing of retries. A longer server delay is respected and push cannot bypass it. |
| Watchdog / health | Progress-aware detection of internal hangs / separate liveness, dependency readiness and mirror freshness. External outage or intentional throttling alone must not cause restart. Kernel-stalled I/O may require host recovery. |
| Admission / reservation | Target permission to start bounded work / accounting held for its resources, including aggregate replacement bytes/inodes and recovery headroom. Per-worker free-space checks are not aggregate reservations. |
| HTTP-request / TCP-connection limit | Target ceiling on active requests, including HTTP/2 streams / connecting, active and idle sockets across DAV, OCS, push and reconnect/dial races. Idle pool size alone is not a total connection limit. |
| Memory budget / Go soft limit / hard limit | Total service planning envelope / runtime GC pressure target / supervisor-enforced allocation boundary. Charged memory includes relevant runtime/kernel/file-cache costs; the Go limit is not an RSS cap. |
| Automatic parallelism / explicit ceiling | Target allocation-aware CPU/worker/request/socket operation / optional maximum. One logical core is the minimum acceptance allocation, not a fixed default CPU cap or one-thread promise. |
| Aggregate bandwidth cap / audit sub-limit | Optional target inbound-plus-outbound application-byte rate across all work / additional audit-only ceiling within the same aggregate budget. Unlimited by default; protocol/DNS/retransmission overhead needs host shaping for strict link-rate control. |
| Token bucket / burst | Rate-control budget replenished over time / maximum immediately available allowance, shared process-wide rather than per worker. Used for target bandwidth and encoded log-byte limits. |
| Bounded diagnostics | Target finite-size status, failure samples, log aggregation keys/messages/queues and emission/retention budgets. Suppression is counted in status; paths/URLs/accounts are not unbounded metrics labels. |
| CAP envelope / minimum profile | Required combined 4 TiB live mirror, 200,000 small files plus directories/large files up to 4 GiB, within 256 MiB and one logical CPU core without swap. Acceptance target, not a PoC benchmark result. |
| KiB / MiB / GiB / TiB | Binary byte units: powers of 1024. Production capacity intentionally uses binary units; marketed decimal disk capacity is not equivalent. |
| Development/integration stack | Target isolated Docker Compose Nextcloud/ncsync environment runnable on macOS Docker Desktop with disposable fixtures, readiness and fault checks. Not production deployment packaging. |
| Supervisor / app | Host/container lifecycle manager / Home Assistant Supervisor-managed package (formerly add-on), or RouterOS platform packaging terminology. RouterOS and Home Assistant do not imply Docker Compose support. |
| Stage / execution step | Major refactor work group / bounded user-invoked unit with an ID such as `2.1`. A session executes only its selected step and stops; a stage is not permission to run all its steps. |
| Validation gate / handoff | Evidence required to finish an execution step or cumulative stage / recorded contracts, results, limitations and resume point for a new session. Finishing code alone does not pass a gate; passing does not authorize the next step. |
| Maintenance-free | Automatic safe recovery when a transient cause clears, with truthful status for unresolved conditions. Not a guarantee of historical recovery or repair while the process/host is not running. |
