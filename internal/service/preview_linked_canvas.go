package service

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"strings"
)

var linkedCanvasDecodeSlot = make(chan struct{}, 1)

// LookupCanvasRendition may generate a missing tier from a verified, registered
// linked still on the native Canvas. Pixels never enter the shared cache or a
// file action; the caller owns the normal Canvas bitmap lifetime.
func (s *PreviewSession) LookupCanvasRendition(ctx context.Context, r PreviewRequest) (PreviewResult, error) {
	if _, err := previewCacheName(r.ImageID, r.Tier, "0000000000000000"); err != nil {
		return makePreviewResult(r, nil, "", previewFailed, false, err)
	}
	return s.lookupPosterRendition(ctx, r, !r.IsVideo)
}

func posterLongEdge(result PreviewResult) int {
	if result.Image == nil {
		return 0
	}
	return max(result.Image.Bounds().Dx(), result.Image.Bounds().Dy())
}

func (s *PreviewSession) lookupLinkedCanvasStill(ctx context.Context, r PreviewRequest, warm PreviewResult) (PreviewResult, bool, error) {
	result, _ := makePreviewResult(r, nil, "", previewMiss, false, nil)
	p := s.inner
	work, cancel := context.WithTimeout(ctx, stillRenditionDeadline)
	stop := context.AfterFunc(p.ctx, cancel)
	defer cancel()
	defer stop()
	admissionFailure := func(err error, handled bool) (PreviewResult, bool, error) {
		switch {
		case p.ctx.Err() != nil || ctx.Err() != nil:
			result.Outcome = PreviewCanceled
			return result, handled, errors.Join(err, p.ctx.Err(), ctx.Err())
		case work.Err() == context.DeadlineExceeded:
			result.Outcome = PreviewFailed
			return result, handled, work.Err()
		case err == errPreviewSessionBusy:
			result.Outcome = PreviewBusy
			return result, handled, err
		}
		failed, err := scannedPNGError(result, err)
		return failed, handled, err
	}
	if err := p.admit(work); err != nil {
		return admissionFailure(err, false)
	}
	admitted := true
	release := func() {
		if admitted {
			<-previewSessionGlobalSlots
			<-p.slots
			p.work.Done()
			admitted = false
		}
	}
	defer release()
	link, err := p.snapshotLightboxLink(work, r, nil)
	if err != nil {
		result, err = scannedPNGError(result, err)
		return result, false, err
	}
	ext := strings.ToLower(filepath.Ext(link.row.path))
	if !nativeStillRenditionFormat(ext) {
		return result, false, nil
	}
	if warm.Outcome == PreviewReady && warm.Revision == link.token {
		// A full-tier cache already won above. Consider a smaller cache sufficient
		// only with known original dimensions for this exact catalog revision.
		var sourceLongEdge int
		err := p.repo.DB.QueryRowContext(work, `SELECT max(COALESCE(width, 0), COALESCE(height, 0))
			FROM images WHERE id = ? AND file_path = ? AND source_revision = ? AND source_fingerprint = ?`,
			r.ImageID, link.row.path, link.row.revision, link.row.fingerprint).Scan(&sourceLongEdge)
		if err == nil && sourceLongEdge > 0 && posterLongEdge(warm) >= min(r.Tier, sourceLongEdge) {
			if err := work.Err(); err != nil {
				result, err = scannedPNGError(result, err)
				return result, true, err
			}
			return warm, true, nil
		}
	}
	if err := work.Err(); err != nil {
		return admissionFailure(err, true)
	}
	releaseDecode := func() {
		release()
		<-linkedCanvasDecodeSlot
	}
	select {
	case linkedCanvasDecodeSlot <- struct{}{}:
		defer releaseDecode()
	default:
		// Another window is decoding. Keep this visible job queued, but don't
		// hold repository/global admissions while waiting for the one decoder.
		release()
		select {
		case linkedCanvasDecodeSlot <- struct{}{}:
			defer releaseDecode()
		case <-work.Done():
			return admissionFailure(work.Err(), true)
		}
		if err := p.admit(work); err != nil {
			return admissionFailure(err, true)
		}
		admitted = true
	}
	var pixels image.Image
	var decodeFailure PreviewDiagnostic
	err = p.withVerifiedLinkedStill(work, r, link, scannedPNGByteLimit, func(data []byte) error {
		var err error
		pixels, err = decodeNativeStillRendition(work, data, ext, r.Tier, true)
		if err == nil && pixels == nil {
			pixels = tryLargePortableJPEG(work, data, ext, func(original image.Image) image.Image {
				return resizeLargeVisibleJPEG(work, original, r.Tier)
			})
			err = work.Err()
		}
		if err == nil && pixels == nil {
			decodeFailure = nativeDecodeFailure("linked_decode", link.row.path, data)
		}
		return err
	})
	var cleanup *renditionCleanupError
	switch {
	case errors.As(err, &cleanup):
		result.Outcome, result.CleanupFailed = PreviewFailed, true
		result.Diagnostic = PreviewDiagnostic{stage: "linked_source", decoder: "none", cause: "cleanup"}
		return result, true, err
	case ctx.Err() != nil || p.ctx.Err() != nil:
		result.Outcome = PreviewCanceled
		return result, true, errors.Join(ctx.Err(), p.ctx.Err())
	case work.Err() == context.DeadlineExceeded:
		result.Outcome = PreviewFailed
		result.Diagnostic = PreviewDiagnostic{stage: "linked_rendition", decoder: previewDiagnosticCodec(link.row.path), cause: "deadline"}
		return result, true, work.Err()
	case err == LightboxOriginalByteLimit || err == LightboxOriginalDecode:
		result.Diagnostic = originalPreviewDiagnostic(lightboxOriginalIssue(err), link.row.path)
		return result, true, nil
	case err != nil:
		result, err = scannedPNGError(result, err)
		result.Diagnostic = PreviewDiagnostic{stage: "linked_source", decoder: "none", cause: originalPreviewDiagnostic(lightboxOriginalIssue(err), "").cause}
		return result, true, err
	case pixels == nil:
		result.Outcome = PreviewFailed
		result.Diagnostic = decodeFailure
		return result, true, errInvalidPreviewImage
	}
	result.Image, result.Outcome, result.Revision = pixels, PreviewReady, link.token
	return result, true, nil
}
