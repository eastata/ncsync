# Operational architecture review

Review date: 2026-12-01. Scope: every case in
[operational issues](operational-issues.md), against inspected PoC source and
tests. This is a design review, not a claim that the proposed remedies exist.
Requirement IDs refer to [requirements](requirements.md); implementation direction
is in [production architecture](production-architecture.md).

## Assessment

The PoC cannot yet meet the maintenance-free goal. Useful building blocks are
streamed downloads, idle timeouts, coalesced push hints/reconnect, size/checksum
checks and version-bound large-file checkpoints. Production requires replacing
the pass/state/publication foundation: error visibility, durable ownership and
operation replay, volume binding, independent reconciliation/audits, bounded work
and status-driven recovery cannot be inferred from those building blocks.

Evidence references used below:

- **M:** `cmd/ncsync/main.go`, `loop.go`: startup/exit, stderr logger, serial passes,
  fixed pass retry, optional etag reconciliation and push-required behavior.
- **C:** `internal/config/config.go`, `.env.example`: environment-only config,
  deletion enabled, reconciliation disabled by default, minimal path validation.
- **D:** `internal/dav/client.go`: standard redirect behavior, finite transport
  retries without jitter, integer-only capped Retry-After, in-memory XML and
  omission of failed properties/entries; range validation is stronger than listing
  validation. Full non-resumable GETs do not bind the listed version.
- **Y:** `internal/syncer/syncer.go`: etag-pruned recursion, per-child goroutines,
  cheap local stat only in listed folders, immediate `RemoveAll`, pre-download type
  removal, per-error/per-deletion logs and directory commit after removal failures.
- **T:** `internal/syncer/download.go`, `partial.go`: scoped resumable checkpoints,
  prefix digests, range checks, sibling artifacts and lazy cleanup. Completion
  publication does not sync destination directories.
- **S:** `internal/state/store.go`, `lock_*.go`: entire index in RAM, state-path
  lock, permissive corrupt-line replay, map-order compaction, ignored background
  flush/sync failures, no source/volume ownership header or operation journal.
- **K:** `Dockerfile`, `docker-compose.yml`: portable image and Docker restart/
  retained-log limits; no mount identity, status probe or platform packages.

Each acceptance check below is **required future evidence**, not an existing test.
Run injections with isolated owned fixtures. For recoverable conditions, restore
the dependency and assert automatic convergence, preserved complete content,
truthful status and bounded resources without restarting the application manually.

## 1. Hardware, power and storage

| Case | Current assessment | Required outcome and acceptance check |
| --- | --- | --- |
| H01 | Y/T/S: checkpoint durability is partial; ordinary publication and state do not form a crash protocol. | DATA3, DATA6: kill/power-cut at every write/sync/rename/removal/commit boundary; replay must retain or restore a complete object and finish/retry, never skip lost content. |
| H02 | M/Y: I/O errors reach some pass failures; no volume reattachment controller. | DATA1, REC1–3, RES2: fault/disconnect NVMe, including read-only remount; pause mutation, reacquire verified volume/handles and resume after recovery. Test kernel stalls at host level too. |
| H03 | Y/S: unchanged etags hide damaged local bytes; corrupt state lines can be skipped. | DATA5–6: corrupt same-size/mtime local bytes, checkpoint and state separately; independent scrubs repair content, invalid checkpoints restart, untrusted state rebuilds without destructive ownership guesses. |
| H04 | Y/S create directories; K bind paths do not establish mounted storage. | DATA1, CFG5: start with mount absent and remove it while running; assert zero writes to underlying boot directory and recovery only on the expected mount. |
| H05 | C/S bind by paths, not disk/mirror identity. | DATA1, CFG3: mount unrelated/replacement disk at identical path; remain blocked without mutation; restore expected disk and recover. Intentional new disk needs enrollment. |
| H06 | Y/T/S lack aggregate capacity admission and recovery reserve. | RES2, RES4: exhaust bytes, inodes and quota separately during staging, commit and compaction; preserve old content and replay evidence, reclaim only owned disposable work, resume after capacity returns. |
| H07 | C has worker limits/soft memory control; no host-load budget or fair maintenance. | REC3, RES3: throttle CPU/I/O and compete with host workload; healthy slow transfers survive, bounded work yields and lag is visible rather than provoking restart storms. |
| H08 | Same unguarded mount behavior as H02/H04; path existence is not readiness. | DATA1, REC1, CFG5: USB disconnect/reconnect and repeated reset through actual container mappings; no fallback writes, finite probe cadence, fresh verified handles and automatic recovery after remount. |

## 2. SaaS server issues and significant misconfigurations

| Case | Current assessment | Required outcome and acceptance check |
| --- | --- | --- |
| S01 | D retries 429/502–504; 423/500 reach pass retry; no shared circuit or jitter. | REC1–2: inject 423/429/500/503 and seconds/date Retry-After; enforce shared cooldown and bounded traffic, keep status degraded, recover automatically. |
| S02 | M makes first-pass 401 fatal; credentials load only at startup. | REC1, CFG1/3: revoke then rotate secret file and restore account/access; preserve data and identity, slow probes reload credentials and recover without a manual restart. |
| S03 | D uses default redirects and accepts 200 GET without source-version binding on disposable path; push discovery has stronger redirect controls. | DATA1/4, CFG2: reject DAV origin/downgrade/login redirects and wrong endpoint responses; test with a second origin that no credentials arrive and no login page is published. Content type alone is not proof. |
| S04 | D rejects XML decode errors but silently skips bad/out-of-root entries and failed propstats. | DEL1, REC5: truncate XML and supply well-formed partial/error listings, duplicate names and missing required properties; no absence/deletion or completed-generation commit; retry affected scope. |
| S05 | Y prunes by etag; size/checksum verification applies only to downloads. | DATA4–5: change bytes with unchanged metadata, omit validators and report conflicting lengths/checksums; byte audit discovers hidden change, inconsistency never publishes as verified, unrelated files progress. |
| S06 | D/T validate ranges, etags and identity encoding; ignored Range restarts; disposable path is weaker. | DATA4, REC5: wrong offset/total/tag, transformed/stale response and ignored Range; never mix versions, fall back only safely, apply cooldown to repeatedly bad server behavior. |
| S07 | Y immediately removes recorded children after a successful empty listing. | DEL1–2/4: transient empty root/subtree triggers persisted hold, not removal; reappearance cancels candidates. A consistently empty source eventually follows the explicit delayed policy; independent backup covers historical loss. |
| S08 | Y/S old etags/completion may hide a restored history; no audit generations. | DATA1/5, DEL2: restore old source tree/reused metadata; forced enumeration and byte audits converge to the selected source, reset suspect evidence and expose regression/uncertainty rather than assume monotonic IDs. |
| S09 | M/C allow indefinitely healthy push with no reconciliation; optional reconcile still prunes by etag. | REC4: silently drop all events while heartbeats continue; polling/full enumeration discover changes within their budgets and stale coverage is visible. |

## 3. Network, DNS, TLS and time

| Case | Current assessment | Required outcome and acceptance check |
| --- | --- | --- |
| N01 | D has finite request retries; push reconnects; M retries passes at fixed delay. | REC1–2/4: interrupt network/routes mid-transfer and restore; fresh transport/push catch-up and scheduled reconciliation converge without request storms. |
| N02 | D uses Go dialer/normal resolver; DNS/dual-stack recovery not validated end to end. | REC2–3: DNS failure, address change and blackholed IPv6 with working IPv4; bounded dials and fresh resolution recover without caching the outage indefinitely. |
| N03 | D body-idle/header/connect timeouts and push heartbeat provide useful bounds. | REC3, CFG5: blackhole established connections/headers and simulate half-open sockets; workers become reusable, checkpoints survive, controller stays responsive; watchdog distinguishes internal hang from dependency wait. |
| N04 | T resumes only eligible known-size strong-etag files. | DATA4, REC3/5: multi-hour low-rate transfer with repeated disconnects; verified checkpoints make net progress without total-duration expiry or starving small files. No-range/weak-validator fallback must report reduced resumability. |
| N05 | TLS verification defaults on; M/D retry behavior lacks explicit persistent status. | REC1–2, CFG2: expired chain/wrong time followed by correction; remain secure, slow probes recover with no insecure fallback or log flood. Trust-store updates use documented deployment mechanism. |
| N06 | M/push use Go timers; persisted safety deadlines are not designed. | REC3, DEL2: jump clock forward/backward across retries, restart and deletion holds; no immediate destructive expiry, negative freshness or retry burst; expose uncertain ages until revalidated. |
| N07 | Push/M coalesce hints and reconnect catch-up; no independent default safety scan. | REC4–5, RES3: duplicate/burst/reorder/drop events, including during a long pass; bounded queue, fair follow-up and full reconciliation recover all changes. |

## 4. Remote content and directory changes

| Case | Current assessment | Required outcome and acceptance check |
| --- | --- | --- |
| R01 | Y supports mkdir and zero-byte GET, but recursion/tasks are not depth/width bounded. | RES1/3: empty files/dirs and trees at/over documented path/depth limits; preserve representable objects and isolate limits with incomplete coverage and bounded resources. |
| R02 | T binds resumable versions; Y disposable GET can accept different same-size bytes with no checksum. | DATA3–4: mutate same-size/mtime file between list/GET/range; require consistent version evidence or reduced-assurance retry, never mixed bytes or a false verified completion. |
| R03 | Y retries at pass scope; no persistent per-item cooldown/fair queue. | REC5: continuously mutate one large file beside stable updates; keep prior complete version, back off that item and complete the stable work. |
| R04 | Y implements new paths plus stale deletion, with no journaled rename transition. | DATA2–3, DEL2, RES1: rename subtrees/case/overwriting targets, inject crashes; do not retire old complete copy before replacement is ready, replay safely and detect local collisions. |
| R05 | Y immediately deletes recorded absent paths when enabled. | DEL1–3: delete/move out of root; enabled policy confirms absence and removes only owned data; disabled policy retains with truthful coverage, across restart. |
| R06 | Y removes old directory before download; ensureDir removes old file before creating directory. | DATA2–4: file↔directory and delete/recreate identity changes with interrupted preparation/publication; journal replacement, invalidate old descendants/checkpoints, preserve recoverable complete old data. |
| R07 | Root failure is an error, but no pinned source identity or explicit root-move policy. | DATA1, CFG3, DEL1: rename/remove root, then reuse old path with another folder; never infer empty source or silently follow/adopt another object; recover if expected root returns. |
| R08 | D may omit access failures; Y can confuse them with absence. | DEL1/3, REC5: unshare/deny listed children or GET, then restore; retain old data, mark scope inaccessible and automatically revisit; no deletion from permission-loss evidence. |
| R09 | Y commits listed self etag after child work without a scan-generation protocol. | REC4–5, DATA3, DEL1: mutate parents/children throughout traversal; record unresolved/dirty scope, require fresh absence evidence and converge when the tree settles. |
| R10 | Y skips encrypted dirs; skipping is not an explicit durable coverage/policy state. | DEL3, CFG4: accessible↔encrypted/skipped plus config change; retain existing complete data, surface exclusion and force reconsideration when accessible again. Do not claim E2EE decryption support. |
| R11 | Mirror faithfully propagates server corruption/deletion; checksums do not identify historical correctness. | DEL2/4, OBS1: inject mass changes/deletions; holds/status reflect impact without permanent approval wait; document and validate independent backup recovery separately from mirror convergence. |

## 5. Filenames, encoding and filesystem limitations

| Case | Current assessment | Required outcome and acceptance check |
| --- | --- | --- |
| F01 | D escapes request segments but href decoding/trimming lacks comprehensive round-trip validation. | RES1, DEL1, DATA2: round-trip spaces, punctuation, XML text, non-ASCII and literal `%2F`-looking names; preserve exact intended names without double decoding or aliasing. |
| F02 | Y assumes local pathname uniqueness; no capability/collision probe. | RES1, DATA2: case/normalization pairs on actual folding and nonfolding filesystems; distinct representable names work, collisions block affected entries without overwrite. |
| F03 | Y trims disposable temp basename; T uses long fixed sibling names; path limits still apply. | RES1–3: max-byte component/full path with multibyte text; opaque private staging avoids suffix expansion, unsupported final paths remain explicit item failures without repeated downloads. |
| F04 | Y rejects dot/empty/NUL segments, but no no-follow boundary; D silently ignores some hrefs and loses encoding distinctions. | DATA2, DEL1: malicious traversal/encoded separators/invalid encoding/foreign origin and symlink races; reject ambiguous listing, no escape, alias or deletion. |
| F05 | C permits state inside mirror; T/legacy cleanup recognizes sibling patterns rather than an isolated namespace. | DATA2, CFG1: remote names matching every internal artifact pattern remain content; reject state/mirror overlap and prove cleanup never removes unowned lookalikes. |
| F06 | C/Y do not validate filesystem semantics; ignored Chtimes can cause repeated downloads. | RES1, DATA3: file-size ceilings, timestamp precision and failed lock/rename/sync; adapt only documented nonessential mtime representation, reject unsafe durability semantics and isolate unsupported items. |
| F07 | M/S may exit on startup error; later mutations fail without a storage state machine. | REC1, RES2, CFG5: revoke write/rename/state permissions while reads still work, then restore correct mappings/UIDs; no false completion, bounded probes and automatic resumption. |

## 6. Process crashes and persistent state

| Case | Current assessment | Required outcome and acceptance check |
| --- | --- | --- |
| P01 | T verifies checkpoint prefix; Y disposable orphans/state tail are less controlled. | DATA3–4, RES4: SIGKILL/OOM at payload/checkpoint writes; resume only verified durable bytes and independently sweep proven owned orphans. |
| P02 | Y/T rename then buffered state; namespace/data durability ordering is incomplete. | DATA3: crash before/after publication and state commit with reordered/lost writes; replay inspects intent/digests and never trusts state ahead of durable bytes. |
| P03 | Y destructive transitions lack intents; S compacts in map order. | DATA3/6, CFG4: crash during every deletion/type change/compaction step; recover an intact state generation and complete or restore journaled transitions. |
| P04 | S ignores background flush/sync; M ignores Close return. | DATA3, OBS1: inject write/flush/sync/close failures after content success; surface persistent degraded status, stop completion commits and recover from durable intent after storage returns. |
| P05 | S skips corrupt lines; missing state starts empty without independent identity evidence. | DATA1/6: missing/truncated/middle-corrupt/restored index; validate descriptor, rebuild/reverify bytes, preserve unproven files and block only identity ambiguity. |
| P06 | Signal cancellation exists; forced-stop recovery is not proven for all transitions. | REC3, DATA3, CFG5: SIGTERM then SIGKILL before grace expiry in transfer/publication/maintenance; next supervised start safely resumes, no dependence on clean Close. |
| P07 | S locks state pathname only; distinct state files bypass exclusion. | DATA2: start same/overlapping destination through different state paths and bind aliases; at most one writer and no changes by rejected instance. |
| P08 | K persists two bind paths but does not bind mappings to identity. | DATA1/6, CFG5: recreate with lost state, empty/wrong destination and remapped control volume; reverify/rebuild only under expected identity, never skip missing files or mutate unrelated volume. |

## 7. Configuration changes, upgrades and restarts

| Case | Current assessment | Required outcome and acceptance check |
| --- | --- | --- |
| C01 | Only partial scope includes source; S completion/ownership does not. | CFG3, DATA1: change URL/account/root with old destination/index; block unsafe reuse and require explicit re-enrollment, while secret-only rotation resumes same mirror. |
| C02 | State path and destination are independent C strings; T path scope is not volume proof. | DATA1/6, CFG3: copy state/change mounts/paths; refuse mismatched identity, or revalidate under explicit rebinding; copied completion never skips absent data. |
| C03 | Root etag shortcut can ignore new deletion policy; enabling can remove many retained files immediately. | DEL2–3: toggle policy with unchanged etags and pending candidates, restart; disable cancels, enable forces enumeration and fresh grace without mass immediate removal. |
| C04 | T checkpoint match includes some metadata; no general policy-generation invalidation. | CFG4, DEL3, DATA4: change E2EE/verification/resume/threshold; re-enumerate exclusions, reverify where needed and clean only incompatible owned partials without treating old verification as stronger than it was. |
| C05 | C permits reconciliation=0 and required push without ongoing fallback. | REC4, CFG1–2: reject continuous configs that remove discovery safety; change schedules/push mode and verify full enumeration still runs despite silent notification loss. |
| C06 | C checks individual ranges, not memory/worker/timeout relationships. | CFG1, RES3, REC3: exercise valid-but-unsustainable budgets; reject contradictory profiles before mutations, bound actual RSS/FD/work and retain slow-transfer progress under supported settings. |
| C07 | M exits on malformed config/initial auth; NC_ONCE can silently end service successfully. | CFG1–2/5, REC1: invalid config yields secret-free check failure and supervisor backoff; service mode cannot become one-shot accidentally; corrected config restarts under supervisor, secret file corrects live. |
| C08 | S log lacks schema/migration contract; T preserves some future-version manifests. | CFG4, DATA6: kill every migration step and attempt unsupported downgrade; old/new complete generations remain recoverable, no rewrite by older binary, documented rollback/rebuild works. |
| C09 | K supplies restart policy only for Docker; no real platform enrollment/boot checks. | CFG5: validate images/permissions/mounts and reboot/crash recovery per supported supervisor. Wrong architecture or disabled startup must be caught by deployment validation; application self-repair is impossible while absent. |

## 8. Scale, resource pressure and hidden loss of progress

| Case | Current assessment | Required outcome and acceptance check |
| --- | --- | --- |
| O01 | D decodes all XML; S indexes entire tree; Y spawns per-child goroutines. | RES3, DEL1: millions of entries/wide directories and oversized fields/XML; disk-backed batched work stays within measured memory envelope, limit rejection never commits incomplete absence evidence. |
| O02 | Semaphores bound requests, not total goroutines/queue/index size. | RES3, CFG1: low FD/memory limits with concurrent traversal/transfers/reconnect; admission stays bounded, avoids cascading failure and respects shared-host profile. |
| O03 | Y retries whole dirty branches; no persistent fair per-item scheduling. | REC5, RES3, OBS1: sustained incoming work plus one permanent failure; stable items complete, failing item cools down and backlog/oldest work/freshness remain truthful. |
| O04 | K rotates Docker logs, but M/Y/push emit recurring/per-item logs; T cleanup is traversal-dependent. | OBS2–4, RES4, REC2: multi-day outage, flapping, high-cardinality failures and restarts; assert emitted/retained bytes, artifact age/space, index and queues remain bounded; recover without manual cleanup. |
| O05 | No status interface; socket readiness and pass/root-etag success can hide incomplete coverage. | OBS1, REC4–5, CFG5: stuck item, hidden local corruption, lost push and dependency outage; liveness remains distinct from freshness, status identifies incomplete work and watchdog restarts only demonstrable internal failure. |

## Existing verification and remaining evidence

Inspected tests cover mock-DAV sync scenarios, authentication, strong-etag/range
metadata validation, state persistence/torn-tail replay and same-state-path locking,
checkpoint prefix validation, resume after session recreation,
ignored Range fallback, push discovery/redirection/timeouts, WebSocket liveness,
scheduler coalescing/fallback and push-to-sync integration. They are useful
regressions, not proof of the acceptance rows above. State tests do not exercise
failed syncs, operation ordering or crash-safe compaction. There is no isolated
real Nextcloud Compose test stack.

### Required scale and resource profile

Apply the [CAP envelope](requirements.md#cap--supported-workload-and-minimum-allocation)
to performance evaluation and all applicable acceptance cases: up to 4 TiB live
data, a population of 200,000 small files across folders plus large files up to
4 GiB, with only 256 MiB and one logical CPU core allocated. These requirements
apply together, not as independent best-case demonstrations. In particular,
H06/H07, N03/N04, F03/F06, P01/P03/P05, C06 and O01–O05 must exercise the bounded
minimum-resource profile and its concurrent maintenance/recovery work.

RES5–7 define optional memory/bandwidth configuration and shared worker/request/
socket defaults. The production proposal's
[performance evaluation](production-architecture.md#minimum-resource-profile-and-performance-evaluation)
defines full-envelope measurements and bandwidth-derived duration bounds. Existing
mock tests are not evidence that the PoC can mirror that volume/population within
the minimum allocation or enforce the proposed bandwidth/TCP limits.
The default memory budget is 1 GiB and bandwidth is unlimited; 256 MiB remains
a required explicit supported setting. Include optional rate caps and effective
demand-driven use of memory above 1 GiB in performance validation.
CPU/worker/request/socket settings default to allocation-aware automatic operation,
with no fixed application restriction unless configured. Validate both automatic
scaling and explicit ceilings; the one-core minimum is not a default CPU cap.

Highest-priority release blockers are volume/source ownership and confinement,
durable publication/state error handling, listing/deletion safety, independent
discovery/audits and bounded resources/diagnostics. Follow the staged gates in the
proposal; record automated and actual-device evidence per case before claiming
maintenance-free production operation. Logs should explain exceptional diagnosis,
not provide the trigger or instructions for routine recovery.
