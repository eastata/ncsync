# Step 4.1 — Streaming validated DAV observations

Selected step: **4.1**; status: **passed local gate**. Stage 4 cumulative gate
and production acceptance remain open.

## Scope delivered

- Replaced whole-document XML decoding with `Client.ListTo`, a token-streaming
  DAV multistatus parser that sends each validated response to a caller-owned
  provisional observation sink. `List` remains a bounded slice adapter for the
  disconnected PoC engine and returns no entries when a listing fails.
- Enforced fixed limits: 32 MiB response, 16,384 entries, 4 KiB per captured
  field and path, 8 MiB aggregate path bytes, and 32 XML nesting levels.
- Validated status lines and successful required `DAV:resourcetype` properties.
  Failed optional properties (including checksums) and absent optional metadata
  remain metadata gaps; malformed, failed-required, missing-required,
  truncated, out-of-scope, or over-limit listings return errors.
- Validated href origin, configured root, one-time URL decoding, expected depth,
  traversal/control/separator rules, duplicate paths, alternate-href aliases,
  Unicode case folding and NFC normalization collisions. Legal spaces, percent
  signs, Unicode, XML text characters, and literal `%2F`-looking names round-trip.
- Added local HTTP fixtures and updated the as-is architecture. Reviewed the root
  README and examples; no CLI/user-facing behavior changed because the replacement
  engine remains disconnected.

## Contracts and recovery

- Only a `nil` return from `ListTo` means the full listing was syntactically and
  semantically accepted. The callback can have stored provisional entries before
  a later error; callers must leave their scan incomplete and must not commit
  coverage or absence from those entries. Callback/storage errors also abort the
  listing.
- `DAV:resourcetype` is required to distinguish files and collections. ETag,
  length, modification time, checksum, file ID, permissions and encryption
  metadata remain optional source metadata; unsupported/failed optional checksum
  retrieval alone does not invalidate a complete listing.
- URL segments are decoded once by `net/url`; encoded slash/backslash and decoded
  traversal are rejected. Duplicate hrefs resolving to one local path and case/
  normalization-equivalent local paths invalidate the listing rather than
  selecting one spelling.
- The Unicode normalization/case-fold check uses pinned `golang.org/x/text`
  v0.44.0. That module requires `golang.org/x/sync` v0.25.0; the module pin was
  updated accordingly. No persistent state format changed.
- The compatibility `List` API now rejects malformed/partial listings that the
  old parser could silently skip. The replacement reconciler should use `ListTo`
  with an open provisional repository scan; no production caller has been wired
  in this step.

## Local evidence and remaining acceptance

Focused fixtures cover malformed/truncated XML; response and propstat failures;
required-property absence/failure; optional checksum failure and metadata gaps;
foreign/out-of-root hrefs; wrong depth; traversal and encoded separators;
duplicate and aliased hrefs; case and composed/decomposed Unicode collisions;
legal name round-trips; callback writes followed by a later error; and wide,
deep, oversized-field and oversized-response bounds.

This is local deterministic parser evidence only. `DEL1` and the parser portions
of `REC3`, `RES1`, and `RES3` have focused local fixtures; production evidence
remains pending. `REC2`, `REC4–5`, `DATA4`, `DEL2–4`, `RES5–7` and their mapped
operational cases are not passed by this step. In particular, there is no real
Nextcloud/proxy interoperability run, production repository caller, destination
filesystem collision probe, constrained-resource RSS measurement, or evidence
that a SaaS server's successful listing is truthful. The existing evidence map
continues to own acceptance by requirement, case and environment.

## Validation

Host: macOS arm64; pinned Go 1.27.4 and golangci-lint 2.15.0.

| Check | Result |
| --- | --- |
| `go test ./internal/dav` | Passed, including limit and href/status fixtures. |
| `make check` | Passed: pinned linter (0 issues), `go vet ./...`, `go test -race ./...`. |
| `git diff --check` | Passed after the handoff/progress edits. |

No real Nextcloud, target Linux filesystem or device acceptance was run.

## Handoff

- **Selected step/status:** 4.1, passed local gate. Stage 4 cumulative gate remains
  open.
- **Scope delivered:** bounded streaming parser/callback, strict href/property/
  status validation, focused fixtures, dependency pins and as-is architecture
  update (`internal/dav/list.go`, `client.go`, DAV tests, `go.mod`, `go.sum`,
  `docs/architecture.md`).
- **Remaining/blocker:** no remaining 4.1 local checkpoint. Source-to-repository
  scan lifecycle integration belongs to 4.2; real-server and device acceptance
  remain pending under their mapped owners.
- **Recovery/compatibility:** provisional callback writes are not completion
  evidence unless the entire `ListTo` call succeeds. No state format changed;
  preserve unfinished scans and do not commit their absence/coverage.
- **Next invocation:** **4.2**, only when explicitly started by the user.
- **STOP: no further execution step ran in this session.**
