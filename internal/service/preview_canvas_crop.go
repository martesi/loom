package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"path/filepath"
	"strings"
	"syscall"

	"loom/internal/media"

	xdraw "golang.org/x/image/draw"
)

// CanvasCrop coordinates are exact pixels in the oriented source. The caller
// retains the LOD poster until the validated, visible crop arrives.
type CanvasCrop struct {
	Rect       image.Rectangle
	SourceSize image.Point
	OutputSize image.Point
}

var ErrCanvasCropBounds = errors.New("invalid visible Canvas crop geometry")
var ErrCanvasCropSourceSize = errors.New("visible Canvas crop source dimensions changed")

func (c CanvasCrop) valid() bool {
	// Storage caps apply to one visible crop, not to effective Canvas zoom.
	// Larger physical destinations use multiple visible crops.
	return c.SourceSize.X > 0 && c.SourceSize.Y > 0 &&
		c.SourceSize.X <= lightboxJPEGPlatformAxis && c.SourceSize.Y <= lightboxJPEGPlatformAxis &&
		!c.Rect.Empty() && c.Rect.In(image.Rectangle{Max: c.SourceSize}) &&
		validPreviewDimensions(c.OutputSize.X, c.OutputSize.Y)
}

// LookupCanvasCrop decodes a verified still to a detached visible
// region. It never changes the repository, enters the poster cache, or
// grants file-action access.
func (s *PreviewSession) LookupCanvasCrop(ctx context.Context, r PreviewRequest, crop CanvasCrop) (PreviewResult, error) {
	return s.LookupCanvasCropWithJPEGDecoder(ctx, r, crop, nil)
}

// CanvasJPEGDecoder consumes read-only detached bytes, a bounded oriented
// crop and the verified EXIF orientation. It must return detached exact-size
// RGBA pixels, or nil on refusal. It must not retain the input or access files.
type CanvasJPEGDecoder func(context.Context, []byte, CanvasCrop, int) (*image.RGBA, error)

// LookupCanvasCropWithJPEGDecoder tries optional platform acceleration for
// verified unprofiled JPEGs, then keeps the existing bounded Go fallback.
func (s *PreviewSession) LookupCanvasCropWithJPEGDecoder(ctx context.Context, r PreviewRequest, crop CanvasCrop, decoder CanvasJPEGDecoder) (PreviewResult, error) {
	var output *image.RGBA
	var accelerated canvasCropAcceleration
	if decoder != nil {
		accelerated = func(ctx context.Context, data []byte, orientation int) (bool, error) {
			pixels, err := decoder(ctx, data, crop, orientation)
			if err != nil || pixels == nil {
				return false, err
			}
			if !validCanvasCropRGBA(pixels, crop.OutputSize) {
				return false, errInvalidPreviewImage
			}
			output = pixels
			return true, nil
		}
	}
	result, err := s.lookupVerifiedCanvasCrop(ctx, r, crop.valid(), func(work context.Context, data []byte, ext string) error {
		return decodeCanvasCropSource(work, data, ext, crop, accelerated, func(_ context.Context, src image.Image) error {
			output = drawCanvasCrop(src, crop)
			return nil
		})
	})
	if err == nil && result.Outcome == PreviewReady {
		result.Image = output
	}
	return result, err
}

type canvasCropAcceleration func(context.Context, []byte, int) (bool, error)

func validCanvasCropRGBA(output *image.RGBA, size image.Point) bool {
	return output != nil && output.Bounds() == (image.Rectangle{Max: size}) &&
		output.Stride == 4*size.X && len(output.Pix) == 4*size.X*size.Y
}

func decodeCanvasCropSource(ctx context.Context, data []byte, ext string, crop CanvasCrop,
	accelerated canvasCropAcceleration, draw func(context.Context, image.Image) error,
) error {
	var platformErr error
	if accelerated != nil && (ext == ".jpg" || ext == ".jpeg") {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err == nil && cfg.Width > 0 && cfg.Height > 0 &&
			cfg.Width <= lightboxJPEGPlatformAxis && cfg.Height <= lightboxJPEGPlatformAxis &&
			cfg.Width <= lightboxJPEGPlatformPixels/cfg.Height && unprofiledJPEG(data) {
			orientation, err := media.JPEGOrientation(bytes.NewReader(data))
			if err == nil {
				size := image.Pt(cfg.Width, cfg.Height)
				if orientation >= 5 {
					size.X, size.Y = size.Y, size.X
				}
				if size != crop.SourceSize {
					return ErrCanvasCropSourceSize
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				var ready bool
				ready, platformErr = accelerated(ctx, data, orientation)
				var cleanup *renditionCleanupError
				if errors.As(platformErr, &cleanup) {
					return platformErr
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				if ready && platformErr == nil {
					return nil
				}
			}
		}
	}
	if crop.SourceSize.X > maxPreviewAxis || crop.SourceSize.Y > maxPreviewAxis {
		if ext == ".jpg" || ext == ".jpeg" {
			decoded, err := decodeCanvasLargeBaselineJPEG(ctx, data, crop.SourceSize)
			if err != nil {
				return err
			}
			if decoded != nil {
				return draw(ctx, decoded)
			}
		}
		return errors.Join(LightboxOriginalDecode, platformErr)
	}
	decoded := decodeCanvasCropStill(data, ext)
	if err := ctx.Err(); err != nil {
		return err
	}
	if decoded == nil {
		return LightboxOriginalDecode
	}
	if decoded.Bounds() != (image.Rectangle{Max: crop.SourceSize}) {
		return ErrCanvasCropSourceSize
	}
	if err := draw(ctx, decoded); err != nil {
		return err
	}
	return ctx.Err()
}

func (s *PreviewSession) lookupVerifiedCanvasCrop(ctx context.Context, r PreviewRequest, valid bool,
	render func(context.Context, []byte, string) error,
) (PreviewResult, error) {
	result, _ := makePreviewResult(r, nil, "", previewMiss, false, nil)
	if r.ImageID <= 0 || r.IsVideo || !valid {
		result.Outcome = PreviewFailed
		return result, ErrCanvasCropBounds
	}
	p := s.inner
	work, cancel := context.WithTimeout(ctx, stillRenditionDeadline)
	defer cancel()
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()
	failed := func(err error) (PreviewResult, error) {
		var cleanup *renditionCleanupError
		if errors.As(err, &cleanup) {
			result.Outcome, result.CleanupFailed = PreviewFailed, true
			result.Diagnostic = PreviewDiagnostic{stage: "canvas_crop", decoder: "none", cause: "cleanup"}
			return result, err
		}
		if canceled := errors.Join(ctx.Err(), p.ctx.Err()); canceled != nil {
			result.Outcome = PreviewCanceled
			return result, errors.Join(err, canceled)
		}
		if errors.Is(work.Err(), context.DeadlineExceeded) {
			result.Outcome = PreviewFailed
			return result, errors.Join(err, work.Err())
		}
		return scannedPNGError(result, err)
	}
	// Queue without consuming repository/global admission. The established
	// Canvas-to-large-JPEG order avoids a reverse lock dependency.
	select {
	case linkedCanvasDecodeSlot <- struct{}{}:
		defer func() { <-linkedCanvasDecodeSlot }()
	case <-work.Done():
		return failed(work.Err())
	}
	select {
	case largeLightboxJPEGSlot <- struct{}{}:
		defer func() { <-largeLightboxJPEGSlot }()
	case <-work.Done():
		return failed(work.Err())
	}
	if err := p.admit(work); err != nil {
		return failed(err)
	}
	defer func() { <-previewSessionGlobalSlots; <-p.slots; p.work.Done() }()
	epoch := nativePreviewCacheEpoch(p.repo.Path)
	var detail PreviewDiagnostic
	token, err := p.withVerifiedCanvasCropStill(work, r, func(data []byte, ext string) error {
		result := render(work, data, ext)
		if errors.Is(result, LightboxOriginalDecode) {
			detail = nativeDecodeFailure("canvas_crop", ext, data)
		}
		return result
	})
	result.Diagnostic = detail
	if err != nil {
		return failed(err)
	}
	if err := work.Err(); err != nil {
		return failed(err)
	}
	if nativePreviewCacheEpoch(p.repo.Path) != epoch {
		return failed(errPreviewSnapshotStale)
	}
	result.Outcome, result.Revision = PreviewReady, token
	return result, nil
}

func (p *previewSession) withVerifiedCanvasCropStill(ctx context.Context, r PreviewRequest, decode func([]byte, string) error) (string, error) {
	row, token, err := p.resolveRendition(ctx, r)
	if err == nil {
		var opened bool
		opened, err = p.withVerifiedRegularCanvasCrop(ctx, r, row, token, decode)
		if opened {
			return token, err
		}
	}
	// Link authorization has its own catalog, pinned handle and fingerprint
	// checks. Only a bare confinement refusal enables the alternate route.
	if err != errInvalidPreviewFile && err != syscall.ELOOP {
		return "", err
	}
	link, err := p.snapshotLightboxLink(ctx, r, nil)
	if err != nil {
		return "", err
	}
	ext := strings.ToLower(filepath.Ext(link.row.path))
	if err := p.withVerifiedLinkedStill(ctx, r, link, scannedPNGByteLimit, func(data []byte) error { return decode(data, ext) }); err != nil {
		return "", err
	}
	return link.token, nil
}

func (p *previewSession) withVerifiedRegularCanvasCrop(ctx context.Context, r PreviewRequest, row previewSnapshotRow, token string, decode func([]byte, string) error) (bool, error) {
	rel, err := filepath.Rel(p.root.path, row.path)
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	if err != nil || !filepath.IsLocal(rel) || rel == "." || strings.EqualFold(first, ".loom") {
		return false, errPreviewSnapshotInvalid
	}
	data, before, err := p.readSmallRenditionSource(rel, row, token, nil)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return true, err
	}
	if err := decode(data, strings.ToLower(filepath.Ext(row.path))); err != nil {
		return true, err
	}
	after, next, err := p.resolveRendition(ctx, r)
	if err != nil {
		return true, err
	}
	if after != row || next != token {
		return true, errPreviewSnapshotStale
	}
	if _, _, err := p.readSmallRenditionSource(rel, row, token, before); err != nil {
		return true, err
	}
	return true, ctx.Err()
}

func decodeCanvasCropStill(data []byte, ext string) image.Image {
	switch ext {
	case ".jpg", ".jpeg":
		if unprofiledJPEG(data) {
			return decodeOrientedJPEGWithinBudget(data, maxPreviewAxis*maxPreviewAxis)
		}
	case ".webp":
		// Keep color and geometry explicit: recognize only the pinned
		// compact sRGB profiles or verified identity EXIF; no animation.
		if len(data) > 20 && string(data[12:16]) == "VP8X" &&
			(data[20]&0x02 != 0 || data[20]&0x20 != 0 && !webpHasKnownSRGBProfile(data)) {
			return nil
		}
		return decodeLightboxWebP(data, min(maxPreviewPixels, maxPreviewDecodedBytes/4), true)
	case ".png":
		if pixels := decodeLightboxPNG(data); pixels != nil {
			return pixels
		}
	case ".avif":
		return media.DecodeAVIFStill(data)
	}
	return nil
}

func drawCanvasCrop(src image.Image, crop CanvasCrop) *image.RGBA {
	dst := image.NewRGBA(image.Rectangle{Max: crop.OutputSize})
	if crop.Rect.Size() == crop.OutputSize {
		draw.Draw(dst, dst.Bounds(), src, crop.Rect.Min, draw.Src)
		return dst
	}
	// Use the sharper kernel while its scratch buffer stays bounded. For
	// larger physical patches use bounded bilinear or split them at the caller.
	var scaler xdraw.Scaler = xdraw.ApproxBiLinear
	if int64(crop.OutputSize.X)*int64(crop.Rect.Dy())*32 <= 64<<20 {
		scaler = xdraw.CatmullRom
	}
	scaler.Scale(dst, dst.Bounds(), src, crop.Rect, draw.Src, nil)
	return dst
}
