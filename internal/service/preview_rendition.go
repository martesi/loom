package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"loom/internal/media"
	"loom/internal/store"
)

const maxStagedVideoRenditionBytes = 256 << 20

// OriginalJPEGDecoder decodes already verified, bounded JPEG bytes at full size.
type OriginalJPEGDecoder func(context.Context, []byte, int, int, int) image.Image

type stagedRenditionEncoder func(context.Context, string, string, int, bool) error
type stagedRenditionRenderer func(context.Context, string, string, int, bool) (image.Image, bool, error)

func renderEncodedPreview(encode stagedRenditionEncoder) stagedRenditionRenderer {
	return func(ctx context.Context, src, dst string, tier int, video bool) (image.Image, bool, error) {
		if err := encode(ctx, src, dst, tier, video); err != nil {
			if canceled := ctx.Err(); canceled != nil {
				return nil, false, canceled
			}
			return nil, false, err
		}
		img, err := decodeStagedRendition(ctx, dst)
		return img, err == nil, err
	}
}

func renderStagedPreview(ctx context.Context, src, dst string, tier int, video bool) (image.Image, bool, error) {
	if !video {
		img, err := decodeStagedStillPreview(ctx, src, tier)
		if err != nil {
			return nil, false, err
		}
		if img != nil {
			// Render the decoded pixels directly. Cache preparation is
			// optional and must never expose a failed or partial encoding.
			file, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				return img, false, ctx.Err()
			}
			encodeErr := encodeStillPreviewWebP(ctx, file, img)
			closeErr := file.Close()
			return img, encodeErr == nil && closeErr == nil, ctx.Err()
		}
	}
	return renderEncodedPreview((media.FFmpegProcessor{}).PreviewStaged)(ctx, src, dst, tier, video)
}

// LookupRendition is the native on-demand path. A disk cache miss can render
// from a verified local copy; corrupt cache entries never trigger generation.
func (s *PreviewSession) LookupRendition(ctx context.Context, r PreviewRequest) (PreviewResult, error) {
	return s.lookupRenditionFor(ctx, r, renderStagedPreview, nil, false, 0, nil)
}

// LookupLightboxRendition can show bounded original still pixels when the
// given displayed source and the current catalog row match.
func (s *PreviewSession) LookupLightboxRendition(ctx context.Context, r PreviewRequest, path string, revision int64, fingerprint string) (PreviewResult, error) {
	return s.LookupLightboxRenditionWithDecoder(ctx, r, path, revision, fingerprint, nil)
}

// LookupLightboxRenditionWithDecoder enables a native codec for a selected,
// verified JPEG outside the portable decoder's size budget.
func (s *PreviewSession) LookupLightboxRenditionWithDecoder(ctx context.Context, r PreviewRequest, path string, revision int64, fingerprint string, decoder OriginalJPEGDecoder) (result PreviewResult, err error) {
	if !r.IsVideo {
		defer func() {
			s.finishLightboxOriginal(ctx, &result, err)
			if result.OriginalIssue != "" && result.Diagnostic.stage == "" {
				result.Diagnostic = previewOriginalFailureDetail(result.OriginalIssue, err, path)
			}
		}()
		// Hold no ordinary preview slot while another original decode runs.
		// Busy is retried by the active Lightbox, not cached as a failure.
		if lightboxStillExtension(strings.ToLower(filepath.Ext(path))) {
			if err := ctx.Err(); err != nil {
				return PreviewResult{ImageID: r.ImageID, Tier: r.Tier, RequestID: r.RequestID, Version: r.Version, Outcome: PreviewCanceled}, err
			}
			select {
			case lightboxOriginalWork <- struct{}{}:
				defer func() { <-lightboxOriginalWork }()
			default:
				return PreviewResult{ImageID: r.ImageID, Tier: r.Tier, RequestID: r.RequestID, Version: r.Version, Outcome: PreviewBusy}, errPreviewSessionBusy
			}
		}
	}
	source := previewSnapshotRow{path: path, revision: revision, fingerprint: fingerprint}
	generation := s.inner.lightboxOriginals.selectSource(ctx, lightboxOriginalKey{r.ImageID, source})
	result, err = s.lookupRenditionFor(ctx, r, renderStagedPreview, &source, false, generation, decoder)
	if ctx.Err() == nil && result.Outcome != PreviewReady && result.Outcome != PreviewBusy && result.Outcome != PreviewCanceled {
		s.inner.lightboxOriginals.discard(generation)
	}
	// Only the bare refusal permits this fallback. A joined error may
	// include a failed handle close and must not turn into a cache hit.
	if r.IsVideo || result.Outcome != PreviewFailed || result.CleanupFailed || (err != errInvalidPreviewFile && err != syscall.ELOOP) {
		return result, err
	}
	if _, invalid := previewCacheName(r.ImageID, r.Tier, "0000000000000000"); invalid != nil {
		return result, err
	}
	if lightboxStillExtension(strings.ToLower(filepath.Ext(source.path))) {
		linked, linkedErr := s.lookupLinkedLightboxOriginal(ctx, r, source, decoder)
		if linked.Outcome == PreviewReady || linked.Outcome == PreviewBusy || linked.Outcome == PreviewCanceled || linked.CleanupFailed {
			return linked, linkedErr
		}
		result.OriginalIssue = lightboxOriginalIssue(linkedErr)
		result.Diagnostic = previewOriginalFailureDetail(result.OriginalIssue, linkedErr, path)
	} else {
		result.OriginalIssue = LightboxOriginalFormat
	}
	// Linux reports ELOOP when strict open rejects a final symlink whose raw
	// metadata lookup succeeded. That enables the proven original only,
	// not the separate legacy thumbnail fallback.
	if err != errInvalidPreviewFile {
		return result, err
	}
	// A linked thumbnail needs no access to the failed original. Keep the
	// requested slide identity, even though only the 320px cache is eligible.
	poster, posterErr := s.lookupLinkedPoster(ctx, r, &source)
	poster.OriginalIssue, poster.Diagnostic = result.OriginalIssue, result.Diagnostic
	if poster.Outcome == PreviewReady || poster.Outcome == PreviewBusy || poster.Outcome == PreviewCanceled || poster.CleanupFailed {
		return poster, posterErr
	}
	return result, err
}

// PrefetchLightboxRendition warms the fallback cache, not original pixels.
// Owned Picker Copy PNGs keep their separate, stricter original proof.
func (s *PreviewSession) PrefetchLightboxRendition(ctx context.Context, r PreviewRequest, path string, revision int64, fingerprint string) (PreviewResult, error) {
	source := previewSnapshotRow{path: path, revision: revision, fingerprint: fingerprint}
	return s.lookupRenditionFor(ctx, r, renderStagedPreview, &source, true, 0, nil)
}

func (s *PreviewSession) lookupRendition(ctx context.Context, r PreviewRequest, encode stagedRenditionEncoder) (PreviewResult, error) {
	return s.lookupRenditionFor(ctx, r, renderEncodedPreview(encode), nil, false, 0, nil)
}

func (s *PreviewSession) lookupRenditionFor(ctx context.Context, r PreviewRequest, render stagedRenditionRenderer, original *previewSnapshotRow, prefetch bool, generation uint64, decoder OriginalJPEGDecoder) (result PreviewResult, err error) {
	if original == nil {
		result, err = s.Lookup(ctx, r)
		if result.Outcome != PreviewMiss || !errors.Is(err, os.ErrNotExist) {
			return result, err
		}
	} else {
		result = PreviewResult{ImageID: r.ImageID, Tier: r.Tier, IsVideo: r.IsVideo, RequestID: r.RequestID, Version: r.Version}
		if _, err := previewCacheName(r.ImageID, r.Tier, "0000000000000000"); err != nil {
			return result, err
		}
	}
	p := s.inner
	if err = p.admit(ctx); err != nil {
		if ctx.Err() != nil || p.ctx.Err() != nil {
			result.Outcome = PreviewCanceled
			return result, err
		}
		if err == errPreviewSessionBusy {
			result.Outcome = PreviewBusy
			return result, err
		}
		return scannedPNGError(result, err)
	}
	defer func() { <-previewSessionGlobalSlots; <-p.slots; p.work.Done() }()
	deadline := stillRenditionDeadline
	if r.IsVideo {
		deadline = videoRenditionDeadline
	}
	work, cancel := context.WithTimeout(ctx, deadline)
	stop := context.AfterFunc(p.ctx, cancel)
	defer cancel()
	defer stop()

	epoch := nativePreviewCacheEpoch(p.repo.Path)
	row, token, err := p.resolveRendition(work, r)
	if err != nil {
		return scannedPNGError(result, err)
	}
	if original != nil && row != *original {
		return scannedPNGError(result, errPreviewSnapshotStale)
	}
	if prefetch && strings.EqualFold(filepath.Ext(row.path), ".png") {
		if _, err := p.pickerCopyPathRow(work, r.ImageID); err == nil {
			return scannedPNGError(result, errPreviewSnapshotStale)
		} else if err != sql.ErrNoRows {
			return scannedPNGError(result, err)
		}
	}
	var pixels image.Image
	var animation *PreviewAnimation
	if original != nil && !prefetch {
		pixels, animation, err = p.lightboxOriginal(work, r, row, token, generation, decoder)
		var issue LightboxOriginalIssue
		if errors.As(err, &issue) {
			result.Diagnostic = previewOriginalFailureDetail(issue, err, row.path)
			result.OriginalIssue, err = issue, nil
		} else if err != nil {
			return scannedPNGError(result, err)
		}
	}
	fullDetail := pixels != nil
	key := renditionKey{r.ImageID, token, row.fingerprint, r.Tier, r.IsVideo, original != nil, epoch}
	if pixels == nil {
		p.mu.Lock()
		pixels = p.renditions.get(key)
		p.mu.Unlock()
	}
	if pixels == nil {
		if original != nil {
			img, revision, outcome, cleanupFailed, lookupErr := p.lookupRevisionAdmitted(work, r.ImageID, r.Tier, token, false)
			warm, warmErr := makePreviewResult(r, img, revision, outcome, cleanupFailed, lookupErr)
			switch {
			case warm.Outcome == PreviewReady:
				after, current, err := p.resolveRendition(work, r)
				if err != nil {
					return scannedPNGError(result, err)
				}
				if after != row || current != token {
					return scannedPNGError(result, errPreviewSnapshotStale)
				}
				pixels = warm.Image
			case warm.Outcome == PreviewMiss && errors.Is(warmErr, os.ErrNotExist):
				// Continue to the bounded rendition; do not decode originals for neighbors.
			default:
				warm.OriginalIssue, warm.Diagnostic = result.OriginalIssue, result.Diagnostic
				return warm, warmErr
			}
		}
		if pixels == nil {
			pixels, err = p.renderMissingRendition(work, r, row, token, epoch, render)
		}
		if err != nil {
			var cleanup *renditionCleanupError
			result.CleanupFailed = errors.As(err, &cleanup)
			if work.Err() == context.DeadlineExceeded && ctx.Err() == nil && p.ctx.Err() == nil {
				result.Outcome = PreviewFailed
				return result, err
			}
			return scannedPNGError(result, err)
		}
	}
	if err := errors.Join(work.Err(), p.ctx.Err()); err != nil {
		result.Outcome = PreviewCanceled
		return result, err
	}
	p.mu.Lock()
	if p.closing || work.Err() != nil {
		p.mu.Unlock()
		result.Outcome = PreviewCanceled
		return result, errors.Join(work.Err(), p.ctx.Err())
	}
	// Keep full-detail pixels owned by the selected slide and its clipboard
	// action. Only ordinary renditions enter the shared neighbor cache.
	if !fullDetail {
		p.renditions.put(key, pixels)
	}
	p.mu.Unlock()
	result.Outcome, result.Image, result.Revision, result.Animation = PreviewReady, pixels, token, animation
	return result, nil
}

func (p *previewSession) resolveRendition(ctx context.Context, r PreviewRequest) (previewSnapshotRow, string, error) {
	unlock, ok := tryPreviewReadLocks(ctx, p.repo.Path, r.ImageID)
	if !ok {
		if err := ctx.Err(); err != nil {
			return previewSnapshotRow{}, "", err
		}
		return previewSnapshotRow{}, "", errPreviewSnapshotBusy
	}
	defer unlock()
	row, token, err := previewResolveSource(ctx, p.repo, p.root, r.ImageID, r.Tier)
	if err == nil && (!store.IsMediaFile(row.path) || store.IsVideoFile(row.path) != r.IsVideo) {
		err = errPreviewSnapshotInvalid
	}
	return row, token, err
}

func (p *previewSession) renderMissingRendition(ctx context.Context, r PreviewRequest, row previewSnapshotRow, token string, epoch uint64, render stagedRenditionRenderer) (pixels image.Image, err error) {
	rel, err := filepath.Rel(p.root.path, row.path)
	head, _, _ := strings.Cut(rel, string(filepath.Separator))
	if err != nil || !filepath.IsLocal(rel) || rel == "." || strings.EqualFold(head, ".loom") {
		return nil, errPreviewSnapshotInvalid
	}
	source, err := openRenditionSource(p.root, rel)
	if err != nil {
		return nil, markPreviewMissingPath(err)
	}
	defer func() {
		if closeErr := source.Close(); closeErr != nil {
			pixels, err = nil, joinRenditionErrors(err, closeErr)
		}
	}()
	before, err := source.Stat()
	if err != nil {
		return nil, err
	}
	if previewRevision(row.path, before.Size(), before.ModTime(), row.revision) != token {
		return nil, errPreviewSnapshotStale
	}
	// Still images are streamed to disk and bounded by the decoder, not by
	// their encoded size. Keep a spool limit for potentially long videos.
	if before.Size() <= 0 || r.IsVideo && before.Size() > maxStagedVideoRenditionBytes {
		return nil, errPreviewSnapshotStale
	}

	release, status := acquirePreviewSlot(ctx)
	if status != 0 {
		return nil, ctx.Err()
	}
	defer release()
	dir, err := os.MkdirTemp("", "loom-rendition-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if removeErr := os.RemoveAll(dir); removeErr != nil {
			pixels, err = nil, joinRenditionErrors(err, removeErr)
		}
	}()
	src := filepath.Join(dir, "source"+strings.ToLower(filepath.Ext(row.path)))
	dst := filepath.Join(dir, "preview.webp")
	staged, err := os.OpenFile(src, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	if err := joinRenditionErrors(copyVerifiedRenditionSource(ctx, staged, source, before, row.fingerprint), staged.Close()); err != nil {
		return nil, err
	}
	pixels, webpReady, err := render(ctx, src, dst, r.Tier, r.IsVideo)
	if err != nil {
		return nil, err
	}

	// Decode sees only the verified copy. Reopen the repository name with
	// the same handle rules and verify the current bytes and catalog revision.
	current, err := openRenditionSource(p.root, rel)
	if err != nil {
		return nil, markPreviewMissingPath(err)
	}
	if err := joinRenditionErrors(copyVerifiedRenditionSource(ctx, io.Discard, current, before, row.fingerprint), current.Close()); err != nil {
		return nil, err
	}
	unlock, ok := tryPreviewSourceLocks(ctx, p.repo.Path, r.ImageID)
	if !ok {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, errPreviewSnapshotBusy
	}
	defer unlock()
	if nativePreviewCacheEpoch(p.repo.Path) != epoch {
		return nil, errPreviewSnapshotStale
	}
	after, currentToken, err := previewResolveSource(ctx, p.repo, p.root, r.ImageID, r.Tier)
	if err != nil {
		return nil, err
	}
	if after != row || currentToken != token {
		return nil, errPreviewSnapshotStale
	}
	named, err := openRenditionSource(p.root, rel)
	if err != nil {
		return nil, markPreviewMissingPath(err)
	}
	info, statErr := named.Stat()
	if err := joinRenditionErrors(statErr, named.Close()); err != nil {
		return nil, err
	}
	if !samePreviewFileVersion(before, info) {
		return nil, errPreviewSnapshotStale
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if webpReady {
		p.persistNativeRendition(ctx, r, token, dst)
	}
	return pixels, ctx.Err()
}

func decodeStagedRendition(ctx context.Context, path string) (pixels image.Image, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			pixels, err = nil, joinRenditionErrors(err, closeErr)
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	data, err := readPreviewBytes(f, info.Size(), maxConfinedPreviewBytes)
	if err != nil {
		return nil, err
	}
	return decodePreviewWebP(ctx, data)
}

func copyVerifiedRenditionSource(ctx context.Context, dst io.Writer, src *os.File, expected os.FileInfo, fingerprint string) error {
	info, err := src.Stat()
	if err != nil {
		return err
	}
	if !samePreviewFileVersion(expected, info) {
		return errPreviewSnapshotStale
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, hash), io.LimitReader(renditionSourceReader{ctx, src}, expected.Size()+1))
	if err != nil {
		return err
	}
	after, err := src.Stat()
	if err != nil {
		return err
	}
	if n != expected.Size() || !samePreviewFileVersion(expected, after) || hex.EncodeToString(hash.Sum(nil)) != fingerprint {
		return errPreviewSnapshotStale
	}
	return ctx.Err()
}

type renditionSourceReader struct {
	ctx context.Context
	src io.Reader
}

func (r renditionSourceReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

// Keep an expected stale/cancel error intact unless a cleanup error occurred.
func joinRenditionErrors(err, cleanup error) error {
	if cleanup == nil {
		return err
	}
	return errors.Join(err, &renditionCleanupError{cleanup})
}

type renditionCleanupError struct{ error }

func (e *renditionCleanupError) Unwrap() error { return e.error }
