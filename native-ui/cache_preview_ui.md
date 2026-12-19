# Native rendition boundary

Assets, Canvas, and Lightbox reuse validated WebP previews on Linux and Windows.
On a cache miss, FFmpeg can render supported media from a private temporary copy.
The renderer gets neither the repository path nor external inputs. The app
checks the copy against the scanned SHA-256, then checks the original bytes,
file identity, and catalog revision again before accepting the result.
A corrupt cache is a failure, not permission to reread the source.
The app removes the temporary files and leaves the repository cache unchanged.

The byte limit for a staged source is 256 MiB; the existing image dimension and
decoded byte limits still apply. Linux generation requires a regular,
single-link file without symlinks or mount crossings. Windows uses handles
relative to the opened root and rejects reparse points and extra hard links.
The selected repository is trusted during open. Rescan to detect changes
that preserve size and modification time after an earlier image was cached.

The selected image takes priority over visible posters; Lightbox suspends
the underlying work. The viewer can prefetch the adjacent slides after the
current image. Owned Picker Copy PNGs use their direct provenance check
instead. The app cancels old work on navigation, switch, or close.
Each session retains at most 32 MiB of decoded cold renditions, keyed by image,
source revision, tier, and media type. Each worker waits for one UI dispatch
at a time and limits bitmap updates to 60 per second. Assets scaling and
Canvas poster scaling run off the UI thread. The existing 384px Assets
display buffer is reused.

Canvas keeps at most 12 visible posters. Visible cards request a higher tier
after their projection settles. The selected card goes first. Lightbox can
display small, verified PNG, JPEG, and WebP images at full size on cache misses.
The renderer handles files that require an EXIF transform. Save original does not use the
preview pixels; Copy preview copies the displayed pixels.

These bounds cover preview-owned buffers, not all renderer or GPU allocations.
A decoder or filesystem call can delay shutdown. The worker drains accepted
work and reports cleanup failures.

New WebP previews are written to the OS user cache, under
`loom/renditions/<repository-key>/thumbs`. The key includes the repository
directory's identity. Older `.loom/thumbs` entries remain readable and
are not rewritten. Clearing the preview cache removes both sets.
