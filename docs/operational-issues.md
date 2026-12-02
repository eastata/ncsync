# Classified operational issues

Possible real-life issues that can affect ncsync, grouped for later architecture
review. Each entry describes a scenario and its possible impact, without choosing
a solution or defining requirements.

## Scope

- Raspberry Pi with NVMe storage is the primary deployment. Attached USB disks
  are included only for major failure cases.
- ncsync is the only expected writer of local mirror data and private state;
  consumers have read-only access.
- The source is an ordinary SaaS Nextcloud deployment with optional Client Push.
  Server misconfigurations are included where they can cause significant data
  loss, corruption or incorrect source selection.
- Configuration can change between application restarts.
- A full local rebuild and re-sync is an available last resort. It does not
  recover content already lost or corrupted on the server.

## 1. Hardware, power and storage

| ID | Possible issue | Possible service impact |
| --- | --- | --- |
| H01 | Power loss, brownout or host reset during a download, file replacement, deletion or state write. | Incomplete operations, lost recent writes, and disagreement between mirror contents and recorded progress. |
| H02 | NVMe controller or PCIe link resets; an adapter connection fails; the SSD disappears under load. | Failed or stalled I/O, interrupted transfers, or a volume becoming read-only. |
| H03 | SSD wear, bad sectors or filesystem damage affects content, partial downloads or state. | Unreadable files, corrupt bytes, or incorrect decisions based on damaged state; unchanged remote metadata can leave local damage unnoticed. |
| H04 | ncsync starts before the NVMe mount is ready, or the mount disappears. | Writes land on the boot disk beneath the mount point; the real mirror becomes hidden or appears empty. |
| H05 | A replacement or unrelated disk is mounted at the previous destination path. | Old state is associated with missing or unrelated files; downloads may be skipped or cleanup may affect the wrong data. |
| H06 | Downloads, old and replacement files, partials, metadata, state compaction, logs or image extraction exhaust bytes, inodes or quota. | Downloads, publication, deletion bookkeeping or state persistence fail at different stages. |
| H07 | Thermal throttling, insufficient power or competing host workloads slow the Pi or NVMe. | Growing sync lag, repeated timeouts and wasted retries despite functioning hardware. |
| H08 | A USB disk disconnects or repeatedly resets because of power, cable or enclosure failure. | Lost storage access, interrupted writes and delayed remounting; the mount-point path may remain present. |

## 2. SaaS server issues and significant misconfigurations

| ID | Possible issue | Possible service impact |
| --- | --- | --- |
| S01 | Provider maintenance, overload, temporary locks or rate limiting returns 429, 5xx or 423 responses. | Updates stop temporarily; repeated retries can prolong the incident or waste bandwidth. |
| S02 | An app password is revoked or rotated, an account is disabled, or access policy changes. | Authentication or authorization fails and the mirror becomes stale. |
| S03 | A provider or reverse-proxy change directs DAV requests to a login page, wrong endpoint or different origin. | Unrelated responses can be mistaken for source content; authenticated redirects can expose credentials if handled incorrectly. |
| S04 | A DAV listing is truncated, malformed, omits children, or includes failed child/property statuses. | Existing files can appear deleted; incomplete work can be recorded as successfully reconciled. |
| S05 | Provider caching or metadata faults leave etags unchanged for changed data, omit metadata, or report inconsistent sizes/checksums. | Updates are missed, verification fails repeatedly, or incorrect content is accepted. |
| S06 | A proxy or server mishandles Range requests, serves stale bytes or transforms a response unexpectedly. | Resumed downloads combine versions, use incorrect offsets, or repeatedly restart. |
| S07 | A provider storage incident makes a populated folder appear empty in a successful DAV response. | An apparently valid listing can trigger unintended local mass deletion. |
| S08 | A provider restores an older server backup, resurrects deleted paths or reuses previous metadata. | Local state no longer describes source history; older or restored content may be skipped or misidentified. |
| S09 | Client Push is unavailable, misadvertised or silently stops delivering events while connected. | The process remains running but stops discovering source changes. |

## 3. Network, DNS, TLS and time

| ID | Possible issue | Possible service impact |
| --- | --- | --- |
| N01 | WAN outage, router reboot, interface restart or route/address change interrupts connectivity. | Active requests and push sessions fail; changes accumulate while disconnected. |
| N02 | DNS resolution fails or returns stale addresses; IPv6 is advertised but unusable. | New connections fail or remain delayed despite other connectivity being available. |
| N03 | Packet loss, path-MTU problems, NAT idle expiry or half-open connections stall requests without closing them. | Workers and connections remain occupied, potentially stopping further progress. |
| N04 | Low bandwidth, high latency or frequent short interruptions makes a large download take hours. | Repeated transfer restarts consume bandwidth without ever completing the file. |
| N05 | A certificate expires, a provider changes its certificate chain, or the host clock is wrong before time synchronization. | TLS verification prevents connection; the mirror remains stale. |
| N06 | The host clock jumps during operation. | Wall-clock-based retry timing, timestamps and freshness reporting can become misleading. |
| N07 | Push events are lost, duplicated, delayed or delivered in bursts after reconnection. | Changes can be missed or redundant work can overwhelm the scheduler if events are treated as an ordered change log. |

## 4. Remote content and directory changes

| ID | Possible issue | Possible service impact |
| --- | --- | --- |
| R01 | New empty directories, zero-byte files or deeply nested trees appear. | Empty objects can be omitted; deep traversal can exceed practical path or resource limits. |
| R02 | A file changes while it is listed, downloaded or resumed, including changes that preserve size or mtime. | Metadata and downloaded bytes describe different versions; a resumed payload can mix versions. |
| R03 | A file changes continuously faster than it can be downloaded. | That item never settles and repeated attempts consume resources needed by other work. |
| R04 | Files or subtrees are renamed or moved within the selected root, including case-only renames and replacement of existing names. | Old and new paths coexist temporarily, collide locally, or lose the last complete local copy during an interrupted transition. |
| R05 | Objects are deleted or moved outside the selected root. | Local copies need a policy-dependent outcome; absence can be confused with a temporary access failure. |
| R06 | A path is deleted and recreated as another object, or changes between file and directory. | Old descendants, state records or partial downloads conflict with the new object. |
| R07 | The configured remote root is renamed, moved, deleted or becomes inaccessible. | The selected source stops resolving; a missing source can be mistaken for an empty tree. |
| R08 | A shared folder is unshared or loses read access; a listed file cannot be downloaded. | The visible source shrinks without an actual content deletion, or a subtree remains permanently incomplete. |
| R09 | The tree changes between parent and child requests. | A traversal contains a mixture of moments in time: listed objects vanish, new children are missed, and parent metadata may not describe completed child work. |
| R10 | An end-to-end encrypted folder appears, or an existing folder changes between accessible and skipped/encrypted content. | Mirror coverage changes and existing local copies may be incorrectly retained, removed or counted as current. |
| R11 | Another server client bulk-deletes or corrupts source data, including ransomware damage. | Valid synchronization propagates source damage; transfer checksums and a full re-sync do not recover the previous content. |

## 5. Filenames, encoding and filesystem limitations

These scenarios depend on the actual Linux destination filesystem; Windows or
macOS naming restrictions do not automatically apply.

| ID | Possible issue | Possible service impact |
| --- | --- | --- |
| F01 | Names contain spaces, `+`, `%`, `#`, `?`, XML-sensitive characters, non-ASCII text or literal percent-encoded-looking strings. | Incorrect escaping, decoding or trimming addresses the wrong object or creates a different local name. |
| F02 | Remote names differ only by case or Unicode normalization on a filesystem that folds those differences. | Distinct source objects collide and one can overwrite or hide another. |
| F03 | A component or full path exceeds local byte limits; a valid basename leaves no room for a temporary-file suffix. | A file can be listed and downloaded but cannot be staged or published locally. |
| F04 | A malformed DAV href contains traversal components, encoded separators, NUL, invalid text encoding or an out-of-root path. | Path decoding can alias another object, escape the destination or target the wrong file for deletion. |
| F05 | A remote filename resembles an internal temporary/manifest name, or state is configured inside the mirrored namespace. | Content and internal metadata collide; cleanup or synchronization overwrites the wrong object. |
| F06 | The destination cannot represent a file size or timestamp, has coarse mtime precision, or lacks expected rename, locking or sync behavior. | Permanent per-file failures, repeated unnecessary downloads, or broken publication and restart assumptions. FAT32's file-size ceiling is one example. |
| F07 | A remount, UID/GID change, permissions change or container mapping removes required access. | Reading may still succeed while creating, renaming, deleting or persisting state fails. |

## 6. Process crashes and persistent state

| ID | Possible issue | Possible service impact |
| --- | --- | --- |
| P01 | SIGKILL, OOM kill or a runtime crash interrupts a download or checkpoint update. | Partial data and checkpoint metadata disagree or orphaned files remain. |
| P02 | A crash occurs after file publication but before recording completion, or after recording progress before file data is durable. | State and contents disagree; valid work is repeated or missing/corrupt content is incorrectly skipped. |
| P03 | A crash interrupts subtree deletion, file/directory replacement or state compaction. | Restart sees a partially applied transition or an incomplete state generation. |
| P04 | A state write, flush, sync or close fails after content operations succeed. | Apparent success is not durable; subsequent restarts lose progress or make incorrect reconciliation decisions. |
| P05 | State is missing, truncated, corrupt or restored from a different time than the mirror. | Recorded identity, ownership and completion no longer match local contents. |
| P06 | Shutdown cancellation occurs during active work and the supervisor forcibly kills the process after its grace period. | Recovery begins from an unclean shutdown even though a graceful stop was requested. |
| P07 | A supervisor accidentally starts two instances against the same destination, possibly with separate state paths. | Concurrent writes and deletion race even when each individual state file is locked. |
| P08 | Container recreation loses ephemeral state or changes persistent-volume mappings. | Old data is paired with new state, or old state describes an empty or unrelated destination. |

## 7. Configuration changes, upgrades and restarts

| ID | Possible issue | Possible service impact |
| --- | --- | --- |
| C01 | The server URL, account or selected remote path changes while destination and state are reused. | Previous source identity, deletion ownership, etags and partials are applied to a different source. |
| C02 | Destination or state location changes independently, including copied state or changed mount mappings. | Recorded files appear complete in a location where they are missing or belong to another mirror. |
| C03 | Remote deletion changes from disabled to enabled, or vice versa. | Retained files may be removed in bulk; unchanged directory metadata can delay application of the new policy. |
| C04 | Encryption exclusions, checksum verification, resume support or resume thresholds change. | Previous exclusions, verification history and partial files no longer match the active configuration. |
| C05 | Push, polling or reconciliation settings change. | A previously refreshed mirror can stop discovering changes or remain stale after lost notifications. |
| C06 | Valid but unsuitable concurrency, memory or timeout values are applied. | OOM kills, repeated timeouts, excessive load or sustained lack of progress. |
| C07 | Configuration is malformed, credentials are outdated or one-shot mode is accidentally enabled. | Startup fails, authentication remains blocked, or continuous service exits after one pass. |
| C08 | An upgrade or downgrade changes state/checkpoint formats or leaves a partially completed migration. | Existing progress is unreadable or incorrectly interpreted; rollback may not restore a usable state. |
| C09 | An image update has the wrong architecture, required mappings/permissions disappear, or automatic startup/restart is disabled. | The service fails to start or remains stopped after a crash or reboot. |

## 8. Scale, resource pressure and hidden loss of progress

| ID | Possible issue | Possible service impact |
| --- | --- | --- |
| O01 | A very wide directory, millions of entries or an unexpectedly large DAV response exceeds available memory. | Parsing, queued tasks or the state index causes excessive memory use or process termination. |
| O02 | Transfers, traversal or reconnects exhaust file descriptors, connections, goroutines or host memory. | Failures cascade and shared router or Home Assistant workloads can be impaired. |
| O03 | Source changes arrive faster than the device can synchronize, or one failing item is retried on every pass. | Backlog grows indefinitely or one object prevents otherwise useful progress. |
| O04 | A prolonged outage produces growing logs, retries and abandoned partial downloads. | The initial outage becomes a second capacity, flash-wear or resource-exhaustion incident. |
| O05 | Process health, an open push socket or successful individual requests mask incomplete reconciliation. | A stale or partially broken mirror appears healthy and the problem remains unnoticed during unattended operation. |
