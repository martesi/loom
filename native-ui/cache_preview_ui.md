# Native cached-preview UI boundary

Assets, Canvas, and Lightbox read existing private WebP cache entries on Linux
and Windows. The selected Assets card can display an uncached still PNG from
Rescan or an unchanged native Picker Copy. Link imports, compressed text,
international text (iTXt), and embedded profiles are excluded. FFmpeg writes no cache entry or report.
Only Lightbox reads a full original for the current unchanged Picker Copy PNG.
It verifies source identity before and after decode; the published slide must
still match. Ineligible images use the existing cache. It reads at most 8 MiB
of original bytes and admits at most 4 Mi pixels at 8 bits per channel. It
keeps one presented bitmap, with no new cache entries or encoder process.
Other cards never read original image content.
Unsupported platforms show a placeholder. Windows rejects reparse paths and
ambiguous file entries. Opening a repository can migrate SQLite. The selected
repository is trusted when it opens; Linux also trusts mounts and procfs.
Rescan to detect source changes that preserve size and modification time.

The inspector and selected Assets card share the same cached bitmap.
Unselected Assets cards and placed Canvas cards share up to 12 visible poster
slots, one surface at a time. The selected asset gets priority on the same
worker. Cards read only cached 320px posters and resize them off the UI
thread to at most 160px on the long side. Missing, offscreen, and
unsupported-platform cards keep their text. Scrolling or panning removes
hidden cards. Catalog, filter, folder, page, or Lightbox changes cancel
obsolete lookups and discard their results.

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
