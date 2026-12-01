# Vocabulary

| Term | Meaning |
| --- | --- |
| Source / remote | The Nextcloud account and selected server-side folder, authoritative for mirrored content. |
| Destination / mirror | The local tree receiving server content; never a source of uploads. |
| Sync root | The selected remote folder; an empty relative path denotes its root. |
| Sync pass | One serialized attempt to check and reconcile changes below the root. |
| WebDAV / PROPFIND | Nextcloud's HTTP file protocol and metadata-listing request. Depth 0 asks for the item; Depth 1 also asks for direct children. |
| ETag | Server-provided change validator. Directory etags are used for pruning; a strong quoted HTTP ETag is required for range resume. ETags are not content checksums. |
| Client Push / `notify_push` | Optional Nextcloud WebSocket notification service; its messages are best-effort hints to run a normal sync pass. |
| Poll / reconciliation | Periodic sync checks used respectively without healthy push and, optionally, as a safety check while push is healthy. |
| State / journal | ncsync's persistent records and in-memory index of processed remote entries; separate from Nextcloud desktop client state. |
| Commit | Recording an entry's processed metadata in state. Distinguish buffered state writes from durable storage. |
| Partial / checkpoint | An owned temporary payload and manifest with a durable byte offset and prefix hash for resuming an eligible download. |
| Publish | Rename a complete validated temporary payload into its destination. Atomic visibility and power-loss durability are distinct. |
| Local drift / local-only | A local change to mirrored content / a local item not tracked as a remote entry. A local-only item within a remotely deleted recorded directory can be removed with that directory. |
| E2EE | Nextcloud end-to-end encryption; encrypted folders are skipped by default. |
| App | On Home Assistant, a Supervisor-managed container package (formerly an add-on); on RouterOS, terminology may refer to a container or an app. Neither implies Docker Compose support. |
| Maintenance-free | Automatic safe recovery when a transient cause clears, with actionable status for conditions that cannot resolve themselves. |
