# Native cached-preview UI boundary

Assets, Canvas, and Lightbox read existing private WebP cache entries on Linux
and Windows. They do not generate previews or read original image content.
Unsupported platforms show a placeholder. Windows rejects reparse paths and
ambiguous file entries. Opening a repository can migrate SQLite. The selected
repository is trusted when it opens; Linux also trusts mounts and procfs.
Rescan to detect source changes that preserve size and modification time.

The inspector and selected Assets card share the same cached bitmap. Other
cards show the media type and availability without requesting a preview.
The selected asset and Canvas posters share one preview session and worker.
Canvas requests up to 12 intersecting placed cards, reads only cached 320px
posters, and shrinks accepted pixels off the UI thread to at most 160px on the
long side. Missing, offscreen, and unsupported-platform cards keep their text.
A changed Canvas snapshot, another page, or Lightbox opening cancels Canvas
demand; stale results cannot publish.

The worker admits one active lookup and keeps at most one completed lookup
waiting for UI dispatch. The service limits
encoded cache reads to its existing cap and decoded RGBA pixels to its existing
dimension and byte limits. The selected preview retains one fixed 384×384 RGBA bitmap buffer
(589,824 bytes) for the window and copies each accepted image into that buffer
on the UI thread. Results are fit inside the buffer without changing bitmap
dimensions. Session close cancels work and drains it after the UI loop; a
filesystem, SQLite, or image decoder operation may not stop immediately.
Failed lookups and retired-session close errors are logged immediately as
sanitized operation and category labels. Shutdown reporting stores only fixed
counters for failure categories and critical cleanup/session-close operations;
it does not retain error values, messages, or paths. Its memory use stays fixed
as the window lifetime grows. The shutdown result also joins command-owner
barrier and operation failures.

These are preview-owned CPU buffer and result bounds only. They do not bound
total GPU/driver memory, renderer copies, or renderer cleanup timing. No claim
is made that GPU resources release immediately when the window closes. Native
GPU upload behavior and canvas rendering parity remain unverified.
