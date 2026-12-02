# Stage 5 — Independent maintenance and long-running recovery

**Session rule:** run only the selected ID, follow the
[overview](refactoring-plan.md) gates/handoff and **stop** afterward. Gate 4 must
pass before 5.1; later IDs require their predecessor's local gate.

## Context and boundaries

Load engine/repository/publisher/admission contracts and proposal audit/resource/
cleanup sections. Primary requirements: DATA5–6, RES2–4, OBS1–4; cases H03/H06–7,
S05/S08, N04, P01/P05, O01–5 plus policy/rebuild regressions. Use actual effective
profiles and scoped evidence, not speculative new scheduler/cache frameworks.
No platform packages or full-volume production support claims in this stage.

## 5.1 — Independent local scrub and remote byte audit

Implement bounded rotating local digest verification and unconditional remote
content reads with durable fair cursors/shared transfer/network budgets. Repairs
use normal validation/reservations/publisher. Keep incremental check, full scan,
local scrub and remote audit freshness separate. Proposed targets are 24-hour full
enumeration/30-day audits, measured against budgets; report missed/incomplete
coverage, not fake success. Source authority does not imply historical correctness;
metadata checks cannot replace remote bytes or an independent backup.

**Local validation:** same-size/mtime local corruption/missing files, remote byte
changes under unchanged metadata, inaccessible source and restart at cursor/repair
boundaries. Detection/repair needs no etag/push; prior complete data survives
failed repair. Coverage and shared limits remain truthful; low bandwidth may make
30-day coverage impossible. Real integration and standard checks pass. Write
handoff and **stop before 5.2**.

## 5.2 — Independent artifact reclamation

Sweep proven owned orphan staging/checkpoints, retired objects and abandoned scan/
diagnostic artifacts with persistent cursors and finite age/byte/inode budgets,
even in never-relisted directories. Preserve active/recoverable objects and unknown/
future formats. Use deterministic disposable eviction under pressure. Never reclaim
deletion-disabled mirror data for space or lose recovery evidence to free capacity.
Use the store/library maintenance facilities and existing ownership rules.

**Local validation:** cursor/checkpoint/reclamation crashes, long-unchanged dirs,
lookalikes/future formats, active transfer competition and disk/inode/quota pressure.
Bound cleanup memory/space, maintain recovery reserve and complete old content,
eventually handle owned abandoned work without repeatedly favoring first paths.
Real integration and standard checks pass; handoff and **stop before 5.3**.

## 5.3 — Fairness, resource scaling and outage soak

Integrate maintenance/rebuild/compaction with discovery, retries and normal
transfers under sustained backlog. Tune simple demand-filled caches/batches/coarse
admission at 256 MiB, default 1 GiB and above 1 GiB; no eager spare-memory fill,
fixed minimum cache/CPU cap or bypass of explicit restrictions. Complete watchdog
phase/progress handling for deliberate backoff, limiter waits and healthy slow I/O.
This is targeted integration/tuning of earlier components, not an engine redesign;
if their contracts fail, record the prerequisite repair and stop.

**Local validation:** simulated multi-day and wall-clock outage/recovery with
sustained new work/permanent failures. Measure bounded logs/artifacts/state/queues,
goroutines/threads/sockets/descriptors and progress in each work class. Memory/
charged dirty cache, CPU and I/O stay within minimum allocation without swap at
full index population during all maintenance modes. Unlimited and capped aggregate/
audit networking obey rate/burst/fairness; show useful demand-driven above-1-GiB
scaling on cache-sensitive work. Recovery needs no manual cleanup/restart. Standard
checks pass. Long-running/unavailable evidence keeps this step open with a resume ID.

## Cumulative gate 5 and stop

Verify 5.1–5.3 evidence with engine regressions: independent verification/repair,
restart-fair cursors, owned bounded reclamation, shared resource fairness and truthful
coverage/watchdog status during multi-day recovery. Record effective profiles,
soak/performance results and outstanding device/release evidence. Eligible next ID
**6.1**; write handoff and **stop; do not start stage 6**.
