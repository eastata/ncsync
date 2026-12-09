# Prompt for a new OpenSpec planning session

Select the `openspec` primary agent, then paste:

---

Plan the smallest safe change to support files larger than 4 GiB in ncsync.
Planning only; stop before implementation.

Read:

1. `openspec/replanning/large-file-support/requirements.md` — replacement
   requirements and explicit scope/cost constraints.
2. `openspec/records/large-file-failed-approach/README.md` — cancellation,
   rollback scope and why the previous architecture failed.
3. `openspec/changes/large-file-state-foundation/reports/replan-handoff.md` —
   historical evidence only, not instructions to resume.

My ultimate goals:

- Files above 4 GiB work by default, including the reported
  41,690,460,664-byte example when actual resources permit.
- Implementation and ongoing service complexity must be as cheap as possible.

Start from the existing streaming transfer/staging/publisher/state pipeline.
Remove arbitrary payload caps, including hidden staging-admission/audit limits.
Retain integrity/framing/ownership checks, signed-int64 safety, fixed buffers,
capacity accounting and recovery headroom. Actual filesystem or process size
limits are ordinary informative operation errors handled by existing retry
paths, not a new service mode.

Prefer removing redundant whole-object staging-byte semaphore accounting while
keeping the existing capacity-reservation mechanism. Do not assume rolling
windows are necessary. Ensure unknown streams have bounded bookkeeping.
Let existing bounded cleanup process one over-budget eligible object so large
artifacts do not become permanent leaks.

Inspect error propagation through the actual bounded logger/CLI/status path;
make narrowly scoped corrections needed to expose size/capacity failures.
Preserve old published content, durable work, safe checkpoint handling and
truthful incomplete/success semantics.

Both old changes are abandoned. Do not resume their journals, inherit their
acceptance matrix wholesale, implement their delta specs, or treat them as
dependencies. No restricted mode, ignored-file ledger, schema upgrade, new
CLI/config/status surface, durable outbox, capability framework, new scheduler
or bespoke fixture infrastructure. Existing retry behavior is acceptable;
permanent skipping and small-file latency guarantees are out of scope.

Inspect relevant implementation and tests before choosing details. Produce
one cohesive new change with a small number of concrete tasks and focused
tests using existing seams. Do not create foundations to satisfy speculative
future requirements. Explain any departure from the simplest deletion/local-fix
approach with a concrete defect and a cost comparison.

Include boundary/overflow, known/unknown stream, resume, filesystem-error,
diagnostic-visibility and cleanup tests. Reuse Linux guarded-storage helpers
and distinguish sparse/metadata evidence from real byte-stream evidence.
Specify one opt-in real >4-GiB verification without adding an infrastructure
project or requiring tens of GiB in routine tests.

Update formal requirements for only the accepted replacement scope. Preserve
old documents as failed-approach records. Finish by stating the minimal design,
affected files, checks, remaining risks and explicitly excluded complexity.
Do not implement until I approve the plan.

---
